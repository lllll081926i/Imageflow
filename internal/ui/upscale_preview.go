package ui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"sync"
	"time"

	"github.com/disintegration/imaging"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/output"
	"github.com/lllll081926i/imageflow-go/internal/settings"
	"github.com/lllll081926i/imageflow-go/internal/upscale"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
)

type upscaleResult struct {
	report     upscale.Report
	sourceSize int64
	sourceMod  int64
}

type upscalePair struct {
	before        *myui.Bitmap
	after         *myui.Bitmap
	width, height int
}

type upscaleRunState struct {
	mu         sync.Mutex
	name       string
	percent    int
	lines      []string
	lastNotice time.Time
}

func (state *upscaleRunState) start(name string) {
	state.mu.Lock()
	defer state.mu.Unlock()
	state.name, state.percent, state.lines = name, 0, nil
}

func (state *upscaleRunState) record(percent int, line string) bool {
	state.mu.Lock()
	defer state.mu.Unlock()
	if percent >= 0 {
		state.percent = percent
	} else if line != "" {
		state.lines = append(state.lines, line)
		if len(state.lines) > 12 {
			state.lines = state.lines[len(state.lines)-12:]
		}
	}
	if time.Since(state.lastNotice) < 100*time.Millisecond {
		return false
	}
	state.lastNotice = time.Now()
	return true
}

func (state *upscaleRunState) snapshot() (string, int, []string) {
	state.mu.Lock()
	defer state.mu.Unlock()
	return state.name, state.percent, append([]string(nil), state.lines...)
}

func (t *UpscaleTool) PreviewPanel(c *myui.Context, a *App) {
	st := styles(c)
	path := a.selectedPreviewPath()
	if t.comparisonPath != path {
		t.comparisonPath = path
		t.draggingComparison, t.panningComparison = false, false
		t.resetComparison()
	}
	var result upscaleResult
	if value, ok := t.results.Load(path); ok {
		result = value.(upscaleResult)
	}
	myui.Column(c).Fill().MinHeight(0).Clip().Gap(8).Padding(8).Radius(st.RadiusPanel).Background(st.Recessed).Children(func() {
		if t.skipPreview {
			myui.Spacer(c).Grow(1)
			myui.Text(c, "已跳过结果预览").FontSize(12).TextColor(st.TextDim)
			a.ghostButton(c, st, "恢复预览", lucide.Image(), func() { t.skipPreview = false })
			myui.Spacer(c).Grow(1)
			return
		}
		a.previewMu.Lock()
		version := a.previewVersion
		a.previewMu.Unlock()
		key := fmt.Sprintf("%s/%d/%s/%d", path, version, result.report.OutputPath, result.report.Elapsed)
		pair, busy, err := t.resultPreview.request(a, key, func(ctx context.Context) (upscalePair, error) {
			return loadUpscalePair(ctx, path, result)
		})
		if busy {
			myui.Text(c, "正在读取预览").FontSize(11).TextColor(st.TextDim)
		}
		if err != nil {
			warnAlert(c, err.Error())
		}
		if pair.before == nil {
			myui.Spacer(c).Grow(1)
			return
		}
		if t.zoom < 100 {
			t.resetComparison()
		}
		zoom, split, centerX, centerY := t.zoom/100, t.split, t.centerX, t.centerY
		heading := "原图 · 放大后可滑动对比"
		if pair.after != nil {
			heading = fmt.Sprintf("左：原图 %d × %d  ·  右：结果 %d × %d", pair.width, pair.height, result.report.Width, result.report.Height)
		}
		myui.Row(c).FillWidth().AlignItems(myui.Center).Gap(8).Children(func() {
			myui.Text(c, heading).FontSize(11).TextColor(st.TextSub).SingleLine().Tooltip(heading)
			myui.Spacer(c).Grow(1)
			if pair.after != nil {
				statusPill(c, fmt.Sprintf("%.0f%%", t.zoom), st.Brand)
			}
		})
		canvas := myui.Box(c).FillWidth().Grow(1).MinHeight(0).Clip().
			Radius(st.RadiusControl).Background(st.Shell).Border(1, st.Divider).
			Focusable().Label("AI 对比画布").Bind(&t.comparisonHandle).
			OnShortcut(0, myui.KeyLeft, func() { a.movePreview(-1) }).
			OnShortcut(0, myui.KeyRight, func() { a.movePreview(1) })
		if pair.after != nil {
			canvas.Cursor(myui.CursorResizeEW).Tooltip("拖动对比分隔线；滚轮缩放；右键拖动平移；双击复位")
		}
		canvas.HandleInput(func(event myui.InputEvent) bool {
			bounds := t.comparisonHandle.Bounds(c)
			rect := previewFitRect(myui.Rect{W: bounds.W, H: bounds.H}, pair.width, pair.height)
			if pair.after == nil && event.Button == 0 && event.Kind == myui.InputPointerDown && event.Clicks < 2 {
				return false
			}
			return t.comparisonPointer(event, rect)
		})
		canvas.Draw(func(painter *myui.Painter, bounds myui.Rect) {
			rect := previewFitRect(bounds, pair.width, pair.height)
			region := normalizedRegion(centerX, centerY, zoom)
			draw := func(bitmap *myui.Bitmap, source myui.Rect, target myui.Rect) {
				if bitmap == nil {
					bitmap = pair.before
				}
				width, height := bitmap.Size()
				painter.ImageRegion(bitmap, myui.Rect{X: source.X * float32(width), Y: source.Y * float32(height), W: source.W * float32(width), H: source.H * float32(height)}, target, myui.ImageOptions{})
			}
			draw(pair.before, region, rect)
			if pair.after == nil {
				return
			}
			boundary := rect.X + rect.W*float32(split)
			painter.Clip(myui.Rect{X: boundary, Y: rect.Y, W: rect.W * (1 - float32(split)), H: rect.H}, 0, func() { draw(pair.after, region, rect) })
			painter.Fill(myui.Rect{X: boundary - 1, Y: rect.Y, W: 2, H: rect.H}, st.Brand, 0)
			handle := myui.Rect{X: boundary - 16, Y: rect.Y + rect.H/2 - 22, W: 32, H: 44}
			painter.Fill(myui.Rect{X: handle.X, Y: handle.Y + 2, W: handle.W, H: handle.H}, myui.RGBA(0, 0, 0, 0.22), 16)
			painter.Fill(handle, st.Card, 16)
			painter.Stroke(handle, st.Brand, 16, 1.5)
			for _, dx := range []float32{-4, 0, 4} {
				painter.Fill(myui.Rect{X: boundary + dx - 1, Y: handle.Y + 14, W: 2, H: 16}, st.Brand, 1)
			}
		})
		if pair.after != nil {
			canvas.Children(func() {
				myui.Row(c).FillWidth().Padding(8).Children(func() {
					statusPill(c, "原图", st.TextSub)
					myui.Spacer(c).Grow(1)
					statusPill(c, "放大后", st.Brand)
				})
			})
		}
	})
}

func loadUpscalePair(ctx context.Context, path string, result upscaleResult) (upscalePair, error) {
	if ctx.Err() != nil || path == "" {
		return upscalePair{}, ctx.Err()
	}
	before, err := loadPreviewImage(path)
	if err != nil {
		return upscalePair{}, err
	}
	pair := upscalePair{width: before.Bounds().Dx(), height: before.Bounds().Dy()}
	bitmap := func(source image.Image) *myui.Bitmap {
		if source.Bounds().Dx() > 2048 || source.Bounds().Dy() > 2048 {
			source = imaging.Fit(source, 2048, 2048, imaging.Lanczos)
		}
		return myui.NewBitmap(source)
	}
	pair.before = bitmap(before)
	if result.report.OutputPath == "" || ctx.Err() != nil {
		return pair, ctx.Err()
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() != result.sourceSize || info.ModTime().UnixNano() != result.sourceMod {
		return pair, fmt.Errorf("原图已变化，请重新处理")
	}
	after, err := loadPreviewImage(result.report.OutputPath)
	if err != nil {
		return pair, err
	}
	if ctx.Err() != nil {
		return upscalePair{}, ctx.Err()
	}
	pair.after = bitmap(after)
	return pair, nil
}

func normalizedRegion(centerX, centerY, zoom float64) myui.Rect {
	size := 1 / max(1, zoom)
	return myui.Rect{X: float32(max(0, min(1-size, centerX-size/2))), Y: float32(max(0, min(1-size, centerY-size/2))), W: float32(size), H: float32(size)}
}

func (t *UpscaleTool) resetComparison() {
	t.zoom, t.split, t.centerX, t.centerY = 100, .5, .5, .5
}

func (t *UpscaleTool) comparisonPointer(event myui.InputEvent, rect myui.Rect) bool {
	if rect.W <= 0 || rect.H <= 0 {
		return false
	}
	x, y := math.Max(0, math.Min(1, float64((event.X-rect.X)/rect.W))), math.Max(0, math.Min(1, float64((event.Y-rect.Y)/rect.H)))
	switch event.Kind {
	case myui.InputScroll:
		t.zoom = max(100, min(1000, t.zoom-float64(event.DY)*2))
		return true
	case myui.InputPointerDown:
		if event.Button == 0 && event.Clicks == 2 {
			t.resetComparison()
			return true
		}
		t.draggingComparison, t.panningComparison = true, event.Button != 0
		t.pointerX, t.pointerY = x, y
		if !t.panningComparison {
			t.split = x
		}
		return true
	case myui.InputPointerMove:
		if t.draggingComparison {
			if t.panningComparison {
				t.centerX = max(0, min(1, t.centerX-(x-t.pointerX)/(t.zoom/100)))
				t.centerY = max(0, min(1, t.centerY-(y-t.pointerY)/(t.zoom/100)))
			} else {
				t.split = x
			}
			t.pointerX, t.pointerY = x, y
		}
		return t.draggingComparison
	case myui.InputPointerUp:
		t.draggingComparison, t.panningComparison = false, false
		return true
	}
	return false
}

func (t *UpscaleTool) applyPreferences(value settings.Upscale) {
	value.Normalize()
	t.downloadModel, t.modelName = value.Model, value.Model
	t.scale, t.double = value.Scale, value.Double
	t.useCustomWidth, t.customWidth = value.UseCustomWidth, float64(value.CustomWidth)
	t.tile, t.tta, t.gpuIDs = float64(value.Tile), value.TTA, value.GPU
	t.format, t.compression, t.skipPreview = value.Format, float64(value.Compression), value.SkipPreview
	t.notifyComplete = value.NotifyComplete
}

func (t *UpscaleTool) preferences() settings.Upscale {
	return settings.Upscale{Model: t.downloadModel, Scale: t.scale, Double: t.double,
		UseCustomWidth: t.useCustomWidth, CustomWidth: int(t.customWidth), Tile: int(t.tile), TTA: t.tta,
		GPU: t.gpuIDs, Format: t.format, Compression: int(t.compression), SkipPreview: t.skipPreview, NotifyComplete: t.notifyComplete}
}

func (t *UpscaleTool) loadPreferences(a *App) {
	if t.preferencesLoaded {
		return
	}
	t.preferencesLoaded = true
	t.applyPreferences(a.Session.SettingsSnapshot().Upscale)
	t.lastPreferences = t.preferences()
}

func (t *UpscaleTool) persistPreferences(a *App) {
	value := t.preferences()
	t.preferencesMu.Lock()
	defer t.preferencesMu.Unlock()
	if value == t.lastPreferences {
		return
	}
	t.lastPreferences, t.pendingPreferences = value, &value
	if t.preferencesTimer != nil {
		t.preferencesTimer.Stop()
	}
	t.preferencesTimer = time.AfterFunc(600*time.Millisecond, func() { t.flushPreferences(a) })
}

func (t *UpscaleTool) flushPreferences(a *App) {
	t.preferencesMu.Lock()
	defer t.preferencesMu.Unlock()
	if t.preferencesTimer != nil {
		t.preferencesTimer.Stop()
		t.preferencesTimer = nil
	}
	if value := t.pendingPreferences; value != nil {
		t.pendingPreferences = nil
		if err := a.Session.UpdateSettings(func(next *settings.Settings) { next.Upscale = *value }); err != nil {
			a.SetStatus("保存 AI 参数失败：" + err.Error())
		}
	}
}

func (t *UpscaleTool) selectedModelStatus() upscale.ModelStatus {
	for _, status := range t.env.Models {
		if status.Name == t.downloadModel {
			return status
		}
	}
	return upscale.ModelStatus{}
}

func (t *UpscaleTool) canDownloadModel() bool {
	if t.models == "" || !upscale.ComponentDownloadSupported() {
		return false
	}
	for _, model := range upscale.UpscaylModels() {
		if model.Name == t.downloadModel {
			return true
		}
	}
	return false
}

func (t *UpscaleTool) pendingComponent(a *App) string {
	if _, downloading, err := t.modelDownload.snapshot(); downloading {
		if errors.Is(err, context.Canceled) {
			return "正在取消模型下载…"
		}
		return "正在下载模型…"
	}
	if _, importing, err := t.modelImport.snapshot(); importing {
		if errors.Is(err, context.Canceled) {
			return "正在取消模型导入…"
		}
		return "正在导入模型…"
	}
	if t.busy || !t.detected {
		return "正在检测 AI 组件…"
	}
	if a.cacheCleaning.Load() {
		return "正在清理缓存…"
	}
	return ""
}

func (t *UpscaleTool) upscaleBlock(a *App) string {
	if pending := t.pendingComponent(a); pending != "" {
		return pending
	}
	return t.componentBlock()
}

func (t *UpscaleTool) componentBlock() string {
	status := t.selectedModelStatus()
	switch {
	case !status.Installed:
		return "所选模型尚未安装"
	case !status.HashOK:
		return "所选模型校验失败"
	case !t.env.Available:
		return "本地推理引擎未就绪"
	default:
		return ""
	}
}

func (t *UpscaleTool) primaryAction(a *App) (string, *myui.SVG, bool, func()) {
	if pending := t.pendingComponent(a); pending != "" {
		return pending, lucide.Activity(), true, a.Start
	}
	if t.componentBlock() != "" {
		status := t.selectedModelStatus()
		if t.canDownloadModel() && (!status.Installed || (status.HashOK && !t.env.Available)) {
			return "下载 AI 组件", lucide.Download(), false, func() {
				t.startModelDownload(a, a.Settings.AIModelSource)
			}
		}
		return "重新检测 AI 组件", lucide.RotateCcw(), false, func() { t.detected = false }
	}
	if a.Session.Len() == 0 {
		return "选择要放大的图片", lucide.FolderOpen(), false, a.pickFiles
	}
	return "放大图片", lucide.Sparkles(), false, a.Start
}

func (t *UpscaleTool) pasteClipboard(a *App, services myui.Services) {
	if a.IsRunning() || a.cacheCleaning.Load() {
		return
	}
	data := services.ReadClipboardData(transfer.PNG)
	if _, ok := data.Preferred(transfer.PNG); !ok {
		a.SetStatus("剪贴板中没有图片")
		return
	}
	raw, err := data.Read(transfer.PNG)
	if err != nil || len(raw) == 0 || len(raw) > 128<<20 {
		a.SetStatus("无法读取剪贴板图片，或图片超过 128 MiB")
		return
	}
	t.pasteVersion++
	root := a.Settings.AIModelsDir
	t.clipboardImport.request(a, fmt.Sprint(t.pasteVersion), func(ctx context.Context) (string, error) {
		return a.clipboardCache.Use(root, func(directory string) (string, error) {
			return saveClipboardInput(ctx, directory, raw)
		})
	})
}

func saveClipboardInput(ctx context.Context, root string, raw []byte) (string, error) {
	configuration, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	if err := output.CheckSize(configuration.Width, configuration.Height); err != nil {
		return "", err
	}
	if _, err := png.Decode(bytes.NewReader(raw)); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", fmt.Errorf("剪贴板输入目录不可写：%w", err)
	}
	file, err := os.CreateTemp(root, "image-*.png")
	if err != nil {
		return "", err
	}
	path := file.Name()
	if err := file.Close(); err != nil {
		os.Remove(path)
		return "", err
	}
	if err := output.Atomic(path, func(file *os.File) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, err := file.Write(raw)
		return err
	}); err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

func (t *UpscaleTool) applyClipboard(a *App) {
	path, busy, err := t.clipboardImport.snapshot()
	if busy || t.pasteApplied == t.pasteVersion {
		return
	}
	t.pasteApplied = t.pasteVersion
	if err != nil {
		a.SetStatus("粘贴图片失败：" + err.Error())
	} else if path != "" {
		a.AddPaths([]string{path})
	}
}

func (t *UpscaleTool) advancedPanel(c *myui.Context, a *App, st style) {
	imported, importing, importErr := t.modelImport.snapshot()
	if t.importVersion != t.importApplied && !importing {
		t.importApplied = t.importVersion
		if importErr == nil && imported.Name != "" {
			t.downloadModel, t.modelName, t.detected = imported.Name, imported.Name, false
			a.SetStatus("已导入本地模型：" + imported.Name)
		}
	}
	icon := lucide.ChevronDown()
	if t.advanced {
		icon = lucide.ChevronUp()
	}
	a.ghostButton(c, st, "高级选项", icon, func() { t.advanced = !t.advanced })
	if !t.advanced {
		return
	}
	revealBlock(c, "upscale-advanced-panel", func() {
		sectionCard(c, "推理设置", func() {
			sliderRow(c, "Tile（0 = 自动）", &t.tile, 0, 512, 32, "%.0f")
			switchField(c, &t.tta, "启用 TTA（提升画质，耗时增加）")
			labeledText(c, "GPU ID", &t.gpuIDs, "自动，或 0,1")
		})
		sectionCard(c, "自定义模型", func() {
			index := t.importScale - 2
			if index < 0 || index > 2 {
				index = 2
			}
			labeledSegmented(c, "模型原生倍率", &index, []string{"2×", "3×", "4×"})
			t.importScale = index + 2
			_, downloading, _ := t.modelDownload.snapshot()
			a.ghostButtonState(c, st, "导入自定义模型", lucide.FolderOpen(), importing || downloading || a.IsRunning(), false, func() { t.chooseCustomModel(a) })
			if importing {
				a.ghostButton(c, st, "取消导入", lucide.X(), t.modelImport.cancelRequest)
			}
			if importErr != nil {
				warnAlert(c, importErr.Error())
			}
		})
		sectionCard(c, "偏好", func() {
			switchField(c, &t.skipPreview, "跳过结果预览")
			switchField(c, &t.notifyComplete, "完成通知")
			a.ghostButtonState(c, st, "重置 AI 参数", lucide.RotateCcw(), a.IsRunning(), false, func() {
				t.applyPreferences(settings.DefaultUpscale())
				t.persistPreferences(a)
			})
		})
		stats := a.Session.SettingsSnapshot().UpscaleStats
		_, _, lines := t.runState.snapshot()
		if len(lines) > 0 {
			sectionCard(c, "推理日志", func() {
				for _, line := range lines {
					myui.Text(c, line).FontSize(10).TextColor(st.TextDim).SingleLine().Tooltip(line)
				}
			})
		}
		if stats.Images > 0 {
			sectionCard(c, "本地统计", func() {
				metricRow(c, st, "已处理", fmt.Sprintf("%d 张", stats.Images))
				metricRow(c, st, "批量 / 双重", fmt.Sprintf("%d / %d 张", stats.BatchImages, stats.DoubleImages))
				metricRow(c, st, "平均耗时", (time.Duration(stats.TotalMillis/max(1, stats.Images)) * time.Millisecond).Round(time.Millisecond).String())
				metricRow(c, st, "上次耗时", (time.Duration(stats.LastMillis) * time.Millisecond).Round(time.Millisecond).String())
				metricRow(c, st, "上次使用", stats.LastUsed)
			})
		}
	})
}

func (t *UpscaleTool) chooseCustomModel(a *App) {
	window, scale, root := a.Window, t.importScale, t.models
	if window == nil {
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window,
			Title:   "仅导入可信来源的 NCNN 模型（同目录须有配对 .bin）",
			Filters: []mygo.FileFilter{{Name: "NCNN 参数", Extensions: []string{"param"}}}})
		if err != nil {
			a.SetStatus("选择模型失败：" + err.Error())
			return
		}
		if len(paths) == 0 {
			return
		}
		parameter := paths[0]
		a.publishStudio(func() {
			if a.cacheCleaning.Load() {
				a.SetStatus("正在清理缓存，请稍后导入模型")
				return
			}
			if a.IsRunning() {
				a.SetStatus("正在处理图片，请结束后重新导入模型")
				return
			}
			if _, downloading, _ := t.modelDownload.snapshot(); downloading {
				a.SetStatus("正在下载模型，请结束后重新导入模型")
				return
			}
			t.importVersion++
			t.modelImport.request(a, fmt.Sprint(t.importVersion), func(ctx context.Context) (upscale.Model, error) {
				return upscale.ImportLocalModel(ctx, root, parameter, scale)
			})
		})
	}()
}
