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
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"
	"github.com/lllll081926i/imageflow-go/internal/output"
	"github.com/lllll081926i/imageflow-go/internal/settings"
	"github.com/lllll081926i/imageflow-go/internal/upscale"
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

func (t *UpscaleTool) PreviewPanel(a *App) {
	a.ensureSignals()
	st := styles()
	myui.Watch(func() uint64 { return t.clipboardImport.changed() }, func(_, _ uint64) {
		t.applyClipboard(a)
	})
	myui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.MinHeight(0),
		s.Overflow(s.Clip),
		s.Gap(8),
		s.Padding(8),
		s.Radius(st.RadiusPanel),
		s.Background(st.Recessed),
	).Children(func() {
		myui.Dynamic(func() {
			_ = a.panelRev()
			_ = a.runningSig.Get()
			if t.skipPreview {
				myui.Spacer().Style(s.Grow(1))
				myui.Text("已跳过结果预览").Style(s.FontSize(12), s.TextColor(st.TextDim))
				a.ghostButton(st, "恢复预览", icons.Image(), func() {
					t.skipPreview = false
					a.syncPanelControls()
				})
				myui.Spacer().Style(s.Grow(1))
				return
			}
			path := a.previewPathSig.Get()
			if t.comparisonPath != path {
				t.comparisonPath = path
				t.draggingComparison, t.panningComparison = false, false
				t.resetComparison()
			}
			var result upscaleResult
			if value, ok := t.results.Load(path); ok {
				result = value.(upscaleResult)
			}
			_ = a.previewRevSig.Get()
			a.previewMu.Lock()
			version := a.previewVersion
			a.previewMu.Unlock()
			key := fmt.Sprintf("%s/%d/%s/%d", path, version, result.report.OutputPath, result.report.Elapsed)
			pair, busy, err := t.resultPreview.request(a, key, func(ctx context.Context) (upscalePair, error) {
				return loadUpscalePair(ctx, path, result)
			})
			_ = t.resultPreview.changed()
			if busy {
				myui.Text("正在读取预览").Style(s.FontSize(11), s.TextColor(st.TextDim))
			}
			if err != nil {
				warnAlert(err.Error())
			}
			if pair.before == nil {
				myui.Spacer().Style(s.Grow(1))
				return
			}
			if t.zoom < 100 {
				t.resetComparison()
			}
			zoomSig := myui.NewSignal(t.zoom)
			displayZoom := myui.NewAnimated(float32(t.zoom/100), previewZoomSpring)
			var anchorX, anchorY float64
			myui.Watch(displayZoom.Get, func(_, _ float32) { t.comparisonHandle.Repaint() })
			heading := "原图"
			if pair.after != nil {
				heading = fmt.Sprintf("%d × %d → %d × %d", pair.width, pair.height, result.report.Width, result.report.Height)
			}
			myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				myui.Text(heading).Style(s.Grow(1), s.MinWidth(0), s.FontSize(11), s.TextColor(st.TextSub), s.SingleLine(true)).Tooltip(heading)
				if pair.after != nil {
					myui.Dynamic(func() {
						statusPill(fmt.Sprintf("%.0f%%", zoomSig.Get()), st.Brand)
					})
				}
			})
			canvasAttrs := []s.Attr{
				s.Width(s.Fill),
				s.Grow(1),
				s.MinHeight(0),
				s.Overflow(s.Clip),
				s.Radius(st.RadiusControl),
				s.Background(st.Shell),
				s.BorderWidth(1),
				s.BorderColor(st.Divider),
			}
			if pair.after != nil {
				canvasAttrs = append(canvasAttrs, s.Cursor(s.CursorResizeEW))
			}
			canvas := myui.Box().Style(canvasAttrs...).
				Focusable().Label("AI 对比画布").Ref(&t.comparisonHandle).
				OnShortcut(0, myui.KeyLeft, func() { a.movePreview(-1) }).
				OnShortcut(0, myui.KeyRight, func() { a.movePreview(1) })
			if pair.after != nil {
				canvas = canvas.Tooltip("拖动对比 · 滚轮缩放 · 右键平移 · 双击复位")
			}
			canvas.OnScroll(func(ev myui.ScrollEvent) bool {
				bounds := t.comparisonHandle.Bounds()
				rect := previewFitRect(myui.Rect{W: bounds.W, H: bounds.H}, pair.width, pair.height)
				if rect.W <= 0 || rect.H <= 0 {
					return false
				}
				old := t.zoom
				t.comparisonScroll(ev)
				ax, ay := zoomAnchor(ev.X, ev.Y, rect)
				anchorX, anchorY = ax, ay
				half := 50 / t.zoom
				t.centerX = max(half, min(1-half, t.centerX+ax*(100/old-100/t.zoom)))
				t.centerY = max(half, min(1-half, t.centerY+ay*(100/old-100/t.zoom)))
				zoomSig.Set(t.zoom)
				displayZoom.Set(float32(t.zoom / 100))
				t.comparisonHandle.Repaint()
				return true
			})
			canvas.OnPointer(func(ev myui.PointerEvent) {
				bounds := t.comparisonHandle.Bounds()
				rect := previewFitRect(myui.Rect{W: bounds.W, H: bounds.H}, pair.width, pair.height)
				if pair.after == nil && ev.Button == 0 && ev.Kind == myui.PointerPress && ev.Clicks < 2 {
					return
				}
				if t.comparisonPointer(ev, rect) {
					if t.zoom != zoomSig.Peek() {
						anchorX, anchorY = 0, 0
						displayZoom.Set(float32(t.zoom / 100))
					}
					zoomSig.Set(t.zoom)
					t.comparisonHandle.Repaint()
				}
			})
			hover := dividerHover(canvas)
			canvas.Draw(func(painter *myui.Painter, bounds myui.Rect) {
				zoom, split := max(1, float64(displayZoom.Peek())), t.split
				offset := 100/t.zoom - 1/zoom
				rect := previewFitRect(bounds, pair.width, pair.height)
				region := normalizedRegion(t.centerX+offset*anchorX, t.centerY+offset*anchorY, zoom)
				draw := func(bitmap *myui.Bitmap, source myui.Rect, target myui.Rect) {
					if bitmap == nil {
						bitmap = pair.before
					}
					width, height := bitmap.Size()
					painter.ImageRegion(bitmap, myui.Rect{X: source.X * float32(width), Y: source.Y * float32(height), W: source.W * float32(width), H: source.H * float32(height)}, target, myui.ImageOptions{})
				}
				drawCheckerboard(painter, rect, st.Dark)
				if pair.after == nil {
					draw(pair.before, region, rect)
					return
				}
				boundary := rect.X + rect.W*float32(split)
				if split > 0 {
					painter.Clip(myui.Rect{X: rect.X, Y: rect.Y, W: boundary - rect.X, H: rect.H}, 0, func() { draw(pair.before, region, rect) })
				}
				if split < 1 {
					painter.Clip(myui.Rect{X: boundary, Y: rect.Y, W: rect.X + rect.W - boundary, H: rect.H}, 0, func() { draw(pair.after, region, rect) })
				}
				drawImageDivider(painter, st, rect, boundary, hover.Peek(), t.draggingComparison && !t.panningComparison, "放大后")
			})
		})
	})
}

func loadUpscalePair(ctx context.Context, path string, result upscaleResult) (upscalePair, error) {
	if ctx.Err() != nil || path == "" {
		return upscalePair{}, ctx.Err()
	}
	before, err := openSRGBContext(ctx, path)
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
	after, err := openSRGBContext(ctx, result.report.OutputPath)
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
	t.draggingComparison, t.panningComparison = false, false
	t.zoom, t.split, t.centerX, t.centerY = 100, .5, .5, .5
}

func (t *UpscaleTool) comparisonScroll(ev myui.ScrollEvent) {
	if ev.Precise {
		t.zoom = max(100, min(1000, t.zoom*zoomFactor(ev)))
		return
	}
	t.zoom = max(100, min(1000, t.zoom-float64(ev.DY)*2))
}

func (t *UpscaleTool) comparisonPointer(event myui.PointerEvent, rect myui.Rect) bool {
	if rect.W <= 0 || rect.H <= 0 {
		return false
	}
	x, y := math.Max(0, math.Min(1, float64((event.X-rect.X)/rect.W))), math.Max(0, math.Min(1, float64((event.Y-rect.Y)/rect.H)))
	switch event.Kind {
	case myui.PointerPress:
		if event.X < rect.X || event.Y < rect.Y || event.X > rect.X+rect.W || event.Y > rect.Y+rect.H {
			return false
		}
		if event.Button == 0 && event.Clicks == 2 {
			t.resetComparison()
			return true
		}
		t.draggingComparison, t.panningComparison = true, event.Button != 0
		t.pointerX, t.pointerY = x, y
		if !t.panningComparison {
			t.splitOffset = dividerOffset(event.X, rect, t.split)
			t.split = dividerPosition(event.X, t.splitOffset, rect)
		}
		return true
	case myui.PointerMove:
		if t.draggingComparison {
			if t.panningComparison {
				half := 50 / t.zoom
				t.centerX = max(half, min(1-half, t.centerX-(x-t.pointerX)/(t.zoom/100)))
				t.centerY = max(half, min(1-half, t.centerY-(y-t.pointerY)/(t.zoom/100)))
			} else {
				t.split = dividerPosition(event.X, t.splitOffset, rect)
			}
			t.pointerX, t.pointerY = x, y
		}
		return t.draggingComparison
	case myui.PointerRelease, myui.PointerCancel:
		if !t.draggingComparison {
			return false
		}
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

func (t *UpscaleTool) primaryAction(a *App) (string, *icons.Glyph, bool, func()) {
	if pending := t.pendingComponent(a); pending != "" {
		return pending, icons.Activity(), true, a.Start
	}
	if t.componentBlock() != "" {
		status := t.selectedModelStatus()
		if t.canDownloadModel() && (!status.Installed || (status.HashOK && !t.env.Available)) {
			return "下载 AI 组件", icons.Download(), false, func() {
				t.startModelDownload(a, a.Settings.AIModelSource)
			}
		}
		return "重新检测 AI 组件", icons.RotateCcw(), false, func() { t.detected = false }
	}
	if a.Session.Len() == 0 {
		return "选择要放大的图片", icons.FolderOpen(), false, a.pickFiles
	}
	return "放大图片", icons.Sparkles(), false, a.Start
}

func (t *UpscaleTool) pasteClipboard(a *App, cb myui.Clipboard) {
	if a.IsRunning() || a.cacheCleaning.Load() {
		return
	}
	data := cb.Data(transfer.PNG)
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

func (t *UpscaleTool) advancedPanel(a *App, st style) {
	myui.Watch(func() uint64 { return t.modelImport.changed() }, func(_, _ uint64) {
		imported, importing, importErr := t.modelImport.snapshot()
		if t.importVersion != t.importApplied && !importing {
			t.importApplied = t.importVersion
			if importErr == nil && imported.Name != "" {
				t.downloadModel, t.modelName, t.detected = imported.Name, imported.Name, false
				a.SetStatus("已导入本地模型：" + imported.Name)
				a.syncPanelControls()
				a.Invalidate()
			}
		}
	})
	myui.Dynamic(func() {
		_ = a.panelRev()
		icon := icons.ChevronDown()
		if t.advanced {
			icon = icons.ChevronUp()
		}
		a.ghostButton(st, "高级选项", icon, func() {
			t.advanced = !t.advanced
			a.bumpPanel()
		})
	})
	myui.Show(func() bool { _ = a.panelRev(); return t.advanced }, func() {
		revealBlock("upscale-advanced-panel", func() {
			sectionCard("推理设置", func() {
				sliderRow("分块大小", &t.tile, 0, 512, 32, "%.0f")
				switchField(&t.tta, "画质增强 (TTA)")
				labeledText("指定显卡", &t.gpuIDs, "自动")
			})
			sectionCard("自定义模型", func() {
				index := t.importScale - 2
				if index < 0 || index > 2 {
					index = 2
				}
				labeledSegmentedOn("模型原生倍率", &index, []string{"2×", "3×", "4×"}, func(v int) {
					t.importScale = v + 2
				})
				myui.Dynamic(func() {
					_ = t.modelDownload.changed()
					_ = t.modelImport.changed()
					_ = a.runningSig.Get()
					_, importing, importErr := t.modelImport.snapshot()
					_, downloading, _ := t.modelDownload.snapshot()
					a.ghostButtonState(st, "导入自定义模型", icons.FolderOpen(), importing || downloading || a.IsRunning(), false, func() { t.chooseCustomModel(a) })
					if importing {
						a.ghostButton(st, "取消导入", icons.X(), t.modelImport.cancelRequest)
					}
					if importErr != nil {
						warnAlert(importErr.Error())
					}
				})
			})
			sectionCard("偏好", func() {
				switchField(&t.skipPreview, "跳过结果预览")
				switchField(&t.notifyComplete, "完成通知")
				a.ghostButtonState(st, "重置 AI 参数", icons.RotateCcw(), false, false, func() {
					t.applyPreferences(settings.DefaultUpscale())
					t.persistPreferences(a)
					a.syncPanelControls()
				}).Disabled(func() bool { return a.runningSig.Get() })
			})
			myui.Dynamic(func() {
				_ = a.progressSig.Get()
				_ = a.runningSig.Get()
				_, _, lines := t.runState.snapshot()
				if len(lines) > 0 {
					sectionCard("推理日志", func() {
						for _, line := range lines {
							myui.Text(line).Style(s.FontSize(10), s.TextColor(st.TextDim), s.SingleLine(true)).Tooltip(line)
						}
					})
				}
			})
			myui.Dynamic(func() {
				_ = a.settingsRevSig.Get()
				_ = a.runningSig.Get()
				stats := a.Session.SettingsSnapshot().UpscaleStats
				if stats.Images > 0 {
					sectionCard("本地统计", func() {
						metricRow(st, "已处理", fmt.Sprintf("%d 张", stats.Images))
						metricRow(st, "批量 / 双重", fmt.Sprintf("%d / %d 张", stats.BatchImages, stats.DoubleImages))
						metricRow(st, "平均耗时", (time.Duration(stats.TotalMillis/max(1, stats.Images)) * time.Millisecond).Round(time.Millisecond).String())
						metricRow(st, "上次耗时", (time.Duration(stats.LastMillis) * time.Millisecond).Round(time.Millisecond).String())
						metricRow(st, "上次使用", stats.LastUsed)
					})
				}
			})
		})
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
