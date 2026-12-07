package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	myui "github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"

	"github.com/lllll081926i/imageflow-go/internal/batch"
	"github.com/lllll081926i/imageflow-go/internal/capabilities"
	"github.com/lllll081926i/imageflow-go/internal/engine"
)

// ConvertTool is the format-conversion page.
type ConvertTool struct {
	format      string
	quality     float64
	resize      int // 0 none, 1 percent, 2 pixels
	percent     float64
	width       float64
	height      float64
	maintain    bool
	keepMeta    bool
	icoSizes    string
	initialised bool
}

func (t *ConvertTool) ID() string      { return ToolConvert }
func (t *ConvertTool) Name() string    { return "格式转换" }
func (t *ConvertTool) Icon() *myui.SVG { return lucide.RefreshCw() }

func (t *ConvertTool) ensure() {
	if t.format == "" {
		t.format = "png"
	}
	if t.quality == 0 {
		t.quality = 92
	}
	if t.percent == 0 {
		t.percent = 100
	}
	if t.icoSizes == "" {
		t.icoSizes = "16,32,48,256"
	}
	if !t.initialised {
		// The original app keeps the aspect ratio locked until the user unlocks
		// it, so a zero-value tool must not silently stretch images.
		t.maintain = true
		t.initialised = true
	}
}

// convertFormats is the converter's format ladder. It is derived from the runtime
// capability table, so a format can never appear on the page without an encoder and
// the settings page's 编解码能力 list cannot disagree with this menu.
var convertFormats = capabilities.EncoderFormats()

func (t *ConvertTool) Panel(c *myui.Context, a *App) {
	t.ensure()
	sectionCard(c, "输出格式", func() {
		labels := make([]string, len(convertFormats))
		for i, f := range convertFormats {
			labels[i] = strings.ToUpper(f)
			if f == "webp" {
				labels[i] = "WebP"
			}
		}
		selected := indexOf(convertFormats, t.format)
		choiceGrid(c, &selected, labels, 4)
		if selected >= 0 && selected < len(convertFormats) {
			t.format = convertFormats[selected]
		}
		if engine.QualityFormats[t.format] {
			revealBlock(c, "convert-quality", func() {
				sliderRow(c, "质量", &t.quality, 1, 100, 1, "%.0f")
			})
		}
		if !capabilities.SupportsExt(t.format).Encode {
			warnAlert(c, "当前格式不支持输出")
		}
		if t.format == "ico" {
			revealBlock(c, "convert-ico", func() {
				labeledText(c, "ICO 尺寸（逗号分隔）", &t.icoSizes, "16,32,48,256")
			})
		}
	})

	sectionCard(c, "尺寸", func() {
		selected := t.resize
		segmented(c, &selected, []string{"不缩放", "百分比", "像素"})
		t.resize = selected
		switch t.resize {
		case 1:
			revealBlock(c, "convert-resize-percent", func() {
				sliderRow(c, "缩放比例", &t.percent, 1, 500, 1, "%.0f%%")
			})
		case 2:
			revealBlock(c, "convert-resize-pixels", func() {
				numberPair(c, "宽度", &t.width, 0, 16000, 1, "高度", &t.height, 0, 16000, 1)
				switchField(c, &t.maintain, "锁定宽高比")
			})
		}
	})

	sectionCard(c, "高级", func() {
		switchField(c, &t.keepMeta, "保留 EXIF / XMP（JPG / PNG / WebP）")
	})
}

func (t *ConvertTool) PreviewCaption(a *App) string {
	caption := strings.ToUpper(t.format)
	if engine.QualityFormats[t.format] {
		caption += fmt.Sprintf(" · q%d", int(t.quality))
	}
	return caption
}

func (t *ConvertTool) Run(a *App) {
	t.ensure()
	// 控件字段由 UI 线程每帧读写，而闭包在 worker goroutine 中运行；必须在启动
	// goroutine 前把闭包会读到的 t.* 字段全部快照成局部值，否则会产生数据竞争。
	format := t.format
	quality, maintain, keepMeta := t.quality, t.maintain, t.keepMeta
	resize, percent, width, height := t.resize, t.percent, t.width, t.height
	icoSizes := t.icoSizes
	a.runFileBatch("转换", "convert", extOf(format), func(_ context.Context, _ int, item batch.Item, out string) engine.Result {
		spec := engine.ConvertRequest{
			InputPath:    item.Path,
			OutputPath:   out,
			Format:       format,
			Quality:      int(quality),
			MaintainAR:   maintain,
			KeepMetadata: keepMeta,
		}
		switch resize {
		case 1:
			spec.ResizeMode = "percent"
			spec.ScalePercent = percent
		case 2:
			// "fit" keeps the aspect ratio, "exact" stretches to both numbers.
			// Passing "fit" unconditionally made the aspect switch a no-op. With
			// only one side given there is nothing to stretch, so fit still
			// derives the other side.
			spec.Width = int(width)
			spec.Height = int(height)
			if maintain || spec.Width <= 0 || spec.Height <= 0 {
				spec.ResizeMode = "fit"
			} else {
				spec.ResizeMode = "exact"
			}
		}
		if format == "ico" {
			spec.IcoSizes = parseIcoSizes(icoSizes)
		}
		return engine.Convert(spec)
	})
}

func parseIcoSizes(text string) []int {
	var out []int
	for _, part := range strings.Split(text, ",") {
		var v int
		if _, err := fmt.Sscanf(strings.TrimSpace(part), "%d", &v); err == nil && v >= 8 && v <= 512 {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		out = []int{16, 32, 48, 256}
	}
	return out
}

func indexOf(list []string, value string) int {
	for i, v := range list {
		if strings.EqualFold(v, value) {
			return i
		}
	}
	return 0
}

// ResizeTool is the standalone resize page: one scale, or a list of preset
// boxes generated in one run.
type ResizeTool struct {
	mode      int
	percent   float64
	edge      float64
	format    string
	quality   float64
	preset    string
	fit       int
	presetBG  myui.Color
	presetHex string
}

func (t *ResizeTool) ID() string      { return ToolResize }
func (t *ResizeTool) Name() string    { return "尺寸调整" }
func (t *ResizeTool) Icon() *myui.SVG { return lucide.Scaling() }

func (t *ResizeTool) ensure() {
	if t.percent == 0 {
		t.percent = 100
	}
	if t.edge == 0 {
		t.edge = 1920
	}
	if t.quality == 0 {
		t.quality = 95
	}
	if t.preset == "" {
		t.preset = "1024x512, 256x128, 64x16"
	}
	if t.presetHex == "" {
		t.presetHex = "#FFFFFF"
		t.presetBG = colorOf(t.presetHex)
	}
}

var presetFits = []string{"等比留白", "等比裁切", "拉伸填满"}

func (t *ResizeTool) Panel(c *myui.Context, a *App) {
	t.ensure()
	sectionCard(c, "缩放方式", func() {
		selected := t.mode
		segmented(c, &selected, []string{"百分比", "长边", "短边", "多尺寸"})
		t.mode = selected
		switch selected {
		case 0:
			revealBlock(c, "resize-percent", func() {
				sliderRow(c, "缩放比例", &t.percent, 1, 500, 1, "%.0f%%")
			})
		case 1, 2:
			revealBlock(c, "resize-edge", func() {
				labeledNumber(c, "目标边长（像素）", &t.edge, 16, 16000, 16, "1920")
			})
		case 3:
			revealBlock(c, "resize-presets", func() {
				sizes := engine.ParsePresetSizes(t.preset)
				labeledField(c, "目标尺寸（多个用逗号分隔）", func() {
					textFieldState(c, &t.preset, "1024x512, 256x128, 64x16", len(sizes) == 0)
				})
				if len(sizes) == 0 {
					warnAlert(c, "没有解析出有效尺寸")
				} else {
					myui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
						for _, size := range sizes {
							statusPill(c, size.String(), styles(c).Brand)
						}
					})
				}
				labeledSegmented(c, "图片与目标比例不一致时", &t.fit, presetFits)
				if t.fit == 0 {
					before := t.presetBG
					hexColorField(c, "留白颜色", &t.presetBG)
					if t.presetBG != before {
						t.presetHex = hexOf(t.presetBG)
					}
				}
			})
		}
	})
	sectionCard(c, "输出", func() {
		opts := []string{"原格式", "jpg", "png", "webp", "avif"}
		idx := 0
		if t.format != "" {
			idx = indexOf(opts, t.format)
		}
		selected := idx
		segmented(c, &selected, opts)
		if selected == 0 {
			t.format = ""
		} else if selected < len(opts) {
			t.format = opts[selected]
		}
		if qualityRelevant(a, t.format) && !(t.mode == 3 && t.format == "") {
			revealBlock(c, "resize-quality", func() {
				sliderRow(c, "质量", &t.quality, 1, 100, 1, "%.0f")
			})
		}
	})
}

func (t *ResizeTool) PreviewCaption(a *App) string {
	if t.mode == 3 {
		return fmt.Sprintf("%d 个尺寸", len(engine.ParsePresetSizes(t.preset)))
	}
	return "缩放结果"
}

func (t *ResizeTool) Run(a *App) {
	t.ensure()
	if t.mode == 3 {
		sizes := engine.ParsePresetSizes(t.preset)
		if len(sizes) == 0 {
			a.SetStatus("目标尺寸为空")
			a.SetRunning(false)
			return
		}
		modes := []string{"contain", "cover", "stretch"}
		mode := "contain"
		if t.fit >= 0 && t.fit < len(modes) {
			mode = modes[t.fit]
		}
		format := t.format
		if format == "" {
			format = "png"
		}
		presetHex, quality := t.presetHex, t.quality
		a.runDirBatch("多尺寸", "_sizes", func(_ context.Context, _ int, item batch.Item, dir string) engine.Result {
			return engine.ResizeToPresets(engine.PresetRequest{
				InputPath:    item.Path,
				OutputDir:    dir,
				BaseName:     baseNameOf(item.Path),
				Sizes:        sizes,
				Mode:         mode,
				Background:   presetHex,
				OutputFormat: format,
				Quality:      int(quality),
			})
		})
		return
	}
	format, quality := t.format, t.quality
	percent, edge, modeVal := t.percent, t.edge, t.mode
	a.runOutputBatch("调整", func(index int, item batch.Item) (string, engine.Result) {
		ext := extOf(format)
		if format == "" {
			ext = strings.TrimPrefix(strings.ToLower(itemPathExt(item.Path)), ".")
			if ext == "" {
				ext = "png"
			}
		}
		out, skipped := a.outputPathFor(item, "resize", ext, index+1)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(_ context.Context, index int, item batch.Item, out string) engine.Result {
		mode := "percent"
		value := percent
		switch modeVal {
		case 1:
			mode = "long_edge"
			value = edge
		case 2:
			mode = "short_edge"
			value = edge
		}
		return engine.Resize(engine.ResizeRequest{
			InputPath:    item.Path,
			OutputPath:   out,
			Mode:         mode,
			Value:        value,
			OutputFormat: format,
			Quality:      int(quality),
		})
	})
}

// GridTool is the grid-cutter page.
type GridTool struct {
	grid    int
	format  string
	quality float64
}

func (t *GridTool) ID() string      { return ToolGrid }
func (t *GridTool) Name() string    { return "宫格切图" }
func (t *GridTool) Icon() *myui.SVG { return lucide.Grid3X3() }

func (t *GridTool) ensure() {
	if t.grid == 0 {
		t.grid = 3
	}
	if t.format == "" {
		t.format = "png"
	}
	if t.quality == 0 {
		t.quality = 95
	}
}

func (t *GridTool) Panel(c *myui.Context, a *App) {
	t.ensure()
	sectionCard(c, "切分", func() {
		// The ladder starts at 2×2, so the index is the grid size less two.
		selected := t.grid - 2
		if selected < 0 {
			selected = 0
		}
		segmented(c, &selected, []string{"2×2", "3×3", "4×4", "5×5"})
		t.grid = selected + 2
	})
	sectionCard(c, "输出", func() {
		opts := []string{"png", "jpg", "webp"}
		selected := indexOf(opts, t.format)
		segmented(c, &selected, opts)
		if selected < len(opts) {
			t.format = opts[selected]
		}
		if qualityRelevant(a, t.format) {
			sliderRow(c, "质量", &t.quality, 1, 100, 1, "%.0f")
		}
	})
}

func (t *GridTool) PreviewCaption(a *App) string {
	return fmt.Sprintf("%d×%d 宫格", t.grid, t.grid)
}

func (t *GridTool) Run(a *App) {
	t.ensure()
	grid, format, quality := t.grid, t.format, t.quality
	a.runDirBatch("切图", "_grid", func(_ context.Context, _ int, item batch.Item, dir string) engine.Result {
		return engine.CutGrid(engine.GridRequest{
			InputPath:    item.Path,
			OutputDir:    dir,
			GridSize:     grid,
			OutputFormat: format,
			Quality:      int(quality),
			BaseName:     baseNameOf(item.Path),
		})
	})
}

// LayoutTool is the free rows×cols layout page.
type LayoutTool struct {
	rows    int
	cols    int
	square  bool
	format  string
	quality float64
}

func (t *LayoutTool) ID() string      { return ToolLayoutPage }
func (t *LayoutTool) Name() string    { return "图片布局" }
func (t *LayoutTool) Icon() *myui.SVG { return lucide.LayoutGrid() }

func (t *LayoutTool) ensure() {
	if t.rows == 0 {
		t.rows = 3
	}
	if t.cols == 0 {
		t.cols = 3
	}
	if t.format == "" {
		t.format = "png"
	}
	if t.quality == 0 {
		t.quality = 95
	}
}

func (t *LayoutTool) Panel(c *myui.Context, a *App) {
	t.ensure()
	sectionCard(c, "网格", func() {
		grid2(c, func() {
			myui.Column(c).Gap(5).Children(func() {
				label(c, "行")
				rf := float64(t.rows)
				numberField(c, &rf, 1, 50, 1, "3")
				t.rows = int(rf)
			})
			myui.Column(c).Gap(5).Children(func() {
				label(c, "列")
				cf := float64(t.cols)
				numberField(c, &cf, 1, 50, 1, "3")
				t.cols = int(cf)
			})
		})
		switchField(c, &t.square, "先裁成正方形再切分")
	})
	sectionCard(c, "输出", func() {
		opts := []string{"png", "jpg", "webp"}
		selected := indexOf(opts, t.format)
		segmented(c, &selected, opts)
		if selected < len(opts) {
			t.format = opts[selected]
		}
		if qualityRelevant(a, t.format) {
			sliderRow(c, "质量", &t.quality, 1, 100, 1, "%.0f")
		}
	})
}

func (t *LayoutTool) PreviewCaption(a *App) string {
	return fmt.Sprintf("%d 行 × %d 列", t.rows, t.cols)
}

func (t *LayoutTool) Run(a *App) {
	t.ensure()
	square, rows, cols, format, quality := t.square, t.rows, t.cols, t.format, t.quality
	a.runDirBatch("布局", "_layout", func(_ context.Context, _ int, item batch.Item, dir string) engine.Result {
		mode := "cover"
		if square {
			mode = "square"
		}
		return engine.Split(engine.SplitRequest{
			InputPath:    item.Path,
			OutputDir:    dir,
			Rows:         rows,
			Cols:         cols,
			Mode:         mode,
			OutputFormat: format,
			Quality:      int(quality),
			BaseName:     baseNameOf(item.Path),
		})
	})
}

// StitchTool is the long-image stitching page.
type StitchTool struct {
	vertical   int
	target     float64
	gap        float64
	background string
	borderMode bool
	border     float64
	format     string
	quality    float64
	argb       myui.Color
	// initialised guards the border width: the slider offers 0 (no border), so
	// writing the default whenever it read 0 stopped the user from turning the
	// border off.
	initialised bool
}

func (t *StitchTool) ID() string      { return ToolStitch }
func (t *StitchTool) Name() string    { return "长图拼接" }
func (t *StitchTool) Icon() *myui.SVG { return lucide.Rows3() }

func (t *StitchTool) ensure() {
	if t.format == "" {
		t.format = "png"
	}
	if t.quality == 0 {
		t.quality = 95
	}
	if !t.initialised {
		t.border = 40
		t.initialised = true
	}
	if t.background == "" {
		t.background = "#FFFFFF"
	}
	if t.argb == (myui.Color{}) {
		t.argb = colorOf(t.background)
	}
}

func (t *StitchTool) Panel(c *myui.Context, a *App) {
	t.ensure()
	sectionCard(c, "方向与尺寸", func() {
		selected := t.vertical
		segmented(c, &selected, []string{"竖向拼接", "横向拼接"})
		t.vertical = selected
		grid2(c, func() {
			myui.Column(c).Gap(5).Children(func() {
				if t.vertical == 0 {
					label(c, "统一宽度（0 = 自动）")
				} else {
					label(c, "统一高度（0 = 自动）")
				}
				numberField(c, &t.target, 0, 16000, 16, "自动")
			})
			myui.Column(c).Gap(5).Children(func() {
				label(c, "间距")
				numberField(c, &t.gap, 0, 500, 1, "0")
			})
		})
		myui.Column(c).Gap(5).Children(func() {
			label(c, "背景色")
			before := t.argb
			colorField(c, &t.argb)
			if t.argb != before {
				t.background = hexOf(t.argb)
			}
		})
	})
	sectionCard(c, "边框", func() {
		switchField(c, &t.borderMode, "单张图加边框")
		if t.borderMode {
			revealBlock(c, "stitch-border", func() {
				sliderRow(c, "边框宽度", &t.border, 0, 200, 1, "%.0f px")
			})
		}
	})
	sectionCard(c, "输出", func() {
		opts := []string{"png", "jpg", "webp"}
		selected := indexOf(opts, t.format)
		segmented(c, &selected, opts)
		if selected < len(opts) {
			t.format = opts[selected]
		}
		if qualityRelevant(a, t.format) {
			revealBlock(c, "stitch-quality", func() {
				sliderRow(c, "质量", &t.quality, 1, 100, 1, "%.0f")
			})
		}
	})
}

func (t *StitchTool) PreviewCaption(a *App) string {
	return fmt.Sprintf("%d 张", a.Session.Len())
}

func (t *StitchTool) Run(a *App) {
	t.ensure()
	rows := a.Session.Snapshot()
	if len(rows) == 0 {
		a.SetStatus("先添加图片")
		return
	}
	a.SetRunning(true)
	cancel := a.beginWholeList()
	rows = a.Session.Snapshot()
	// 裸 goroutine 同样要先把 t.* 快照成局部值，避免与 UI 线程并发读写产生数据竞争。
	vertical, format := t.vertical, t.format
	gap, background, borderMode, border := t.gap, t.background, t.borderMode, t.border
	target, quality := t.target, t.quality
	go func() {
		defer a.finishRun()
		if cancel.Cancelled() {
			a.endWholeList(cancel, rows)
			return
		}
		paths := make([]string, 0, len(rows))
		for _, r := range rows {
			paths = append(paths, r.Path)
		}
		direction := "vertical"
		if vertical == 1 {
			direction = "horizontal"
		}
		ext := extOf(format)
		out, skipped := a.outputPathFor(rows[0], "stitch", ext, 1)
		if skipped {
			if a.endWholeList(cancel, rows) {
				return
			}
			a.SetStatus("拼接已跳过：目标文件已存在")
			for i := range rows {
				a.Session.SetItemStatus(rows[i], "skipped", "目标已存在", "")
			}
			a.Invalidate()
			return
		}
		req := engine.StitchRequest{
			InputPaths:   paths,
			OutputPath:   out,
			Direction:    direction,
			Gap:          int(gap),
			Background:   background,
			BorderMode:   borderMode,
			Border:       int(border),
			OutputFormat: format,
			Quality:      int(quality),
		}
		if direction == "vertical" {
			req.TargetWidth = int(target)
		} else {
			req.TargetHeight = int(target)
		}
		res := engine.StitchContext(cancel, req)
		if a.endWholeList(cancel, rows, res) {
			return
		}
		if res.Success {
			a.SetStatus(fmt.Sprintf("拼接完成：%d 张，%d×%d", res.Count, res.Width, res.Height))
			for i := range rows {
				a.Session.SetItemStatus(rows[i], "ok", "", res.OutputPath)
			}
			a.SetProgress(100, a.StatusLine())
		} else {
			a.SetStatus("拼接失败：" + res.Error)
			for i := range rows {
				a.Session.SetItemStatus(rows[i], "failed", res.Error, "")
			}
			a.SetProgress(0, a.StatusLine())
		}
		if res.Success && a.Session.SettingsSnapshot().OpenOutputOnComplete {
			a.openCompletedPath(res.OutputPath)
		}
		a.Invalidate()
	}()
}

// WatermarkTool is the batch watermark page.
type WatermarkTool struct {
	text      string
	fontName  string
	sizeMode  int
	fontSize  float64
	color     myui.Color
	colorHex  string
	opacity   float64
	rotation  float64
	position  string
	margin    float64
	tiled     bool
	tileGapX  float64
	tileGapY  float64
	stroke    float64
	strokeCol myui.Color
	strokeHex string
	shadow    bool
	quality   float64
	// initialised guards the fields whose zero value is a legitimate setting, so a
	// later choice of 0 is not overwritten with the default on the next frame.
	// The margin is one: 0 puts the watermark flush against the edge.
	initialised bool
}

func (t *WatermarkTool) ID() string      { return ToolWatermark }
func (t *WatermarkTool) Name() string    { return "批量水印" }
func (t *WatermarkTool) Icon() *myui.SVG { return lucide.Stamp() }

func (t *WatermarkTool) ensure() {
	if !t.initialised && t.text == "" {
		t.text = "ImageFlow"
	}
	if t.fontName == "" {
		// The original panel offered a fixed family list and started on 微软雅黑,
		// which AvailableFonts resolves to the first installed candidate.
		t.fontName = defaultFontFamily()
	}
	if t.fontSize == 0 {
		t.fontSize = 32
	}
	if t.opacity == 0 {
		t.opacity = 60
	}
	if t.position == "" {
		t.position = "br"
	}
	if t.colorHex == "" {
		t.colorHex = "#FFFFFF"
	}
	if t.color == (myui.Color{}) {
		t.color = colorOf(t.colorHex)
	}
	if t.strokeHex == "" {
		t.strokeHex = "#000000"
	}
	if t.strokeCol == (myui.Color{}) {
		t.strokeCol = colorOf(t.strokeHex)
	}
	if t.quality == 0 {
		t.quality = 95
	}
	if t.tileGapX == 0 {
		t.tileGapX = 120
	}
	if t.tileGapY == 0 {
		t.tileGapY = 120
	}
	if !t.initialised {
		// Only the first frame seeds the margin: the slider offers 0, so writing
		// the default whenever the value is 0 made flush-to-edge unreachable.
		t.margin = 24
		t.initialised = true
	}
}

func (t *WatermarkTool) Panel(c *myui.Context, a *App) {
	t.ensure()
	sectionCard(c, "文字", func() {
		myui.Column(c).Gap(5).Children(func() {
			label(c, "内容（支持换行）")
			multiLine(c, &t.text, 3, 6, "输入水印文字")
		})
		myui.Column(c).Gap(5).Children(func() {
			label(c, "字体")
			selectField(c, &t.fontName, fontOptions())
		})
		myui.Column(c).Gap(5).Children(func() {
			label(c, "字号模式")
			selected := t.sizeMode
			segmented(c, &selected, []string{"像素", "百分比"})
			t.sizeMode = selected
		})
		myui.Column(c).Gap(5).Children(func() {
			label(c, "字号")
			numberField(c, &t.fontSize, 6, 512, 1, "32")
		})
	})

	sectionCard(c, "样式", func() {
		grid2(c, func() {
			myui.Column(c).Gap(5).Children(func() {
				label(c, "颜色")
				before := t.color
				colorField(c, &t.color)
				if t.color != before {
					t.colorHex = hexOf(t.color)
				}
			})
			myui.Column(c).Gap(5).Children(func() {
				label(c, "描边颜色")
				before := t.strokeCol
				colorField(c, &t.strokeCol)
				if t.strokeCol != before {
					t.strokeHex = hexOf(t.strokeCol)
				}
			})
		})
		sliderRow(c, "不透明度", &t.opacity, 1, 100, 1, "%.0f%%")
		grid2(c, func() {
			sliderRow(c, "旋转", &t.rotation, -180, 180, 1, "%.0f°")
			sliderRow(c, "描边宽度", &t.stroke, 0, 20, 1, "%.0f")
		})
		switchField(c, &t.shadow, "投影")
	})

	sectionCard(c, "位置", func() {
		anchorSectionRow(c, styles(c), t.position, func(position string) { t.position = position })
		sliderRow(c, "边距", &t.margin, 0, 500, 1, "%.0f px")
		switchField(c, &t.tiled, "平铺重复")
		if t.tiled {
			revealBlock(c, "watermark-tiled", func() {
				grid2(c, func() {
					sliderRow(c, "横向间隔", &t.tileGapX, 16, 600, 1, "%.0f")
					sliderRow(c, "纵向间隔", &t.tileGapY, 16, 600, 1, "%.0f")
				})
			})
		}
	})

	if qualityRelevant(a, "") {
		sectionCard(c, "输出", func() {
			sliderRow(c, "质量", &t.quality, 1, 100, 1, "%.0f")
		})
	}
}

func positionGlyph(p string) string {
	switch p {
	case "tl":
		return "↖"
	case "tc":
		return "↑"
	case "tr":
		return "↗"
	case "cl":
		return "←"
	case "c":
		return "·"
	case "cr":
		return "→"
	case "bl":
		return "↙"
	case "bc":
		return "↓"
	default:
		return "↘"
	}
}

func anchorPosition(index int) string {
	if index < 0 || index >= len(engine.CropAnchors) {
		return "c"
	}
	return engine.CropAnchors[index]
}

func anchorPicker(c *myui.Context, selected string, onSelect func(string)) {
	st := styles(c)
	names := []string{"左上", "上中", "右上", "左中", "居中", "右中", "左下", "下中", "右下"}
	myui.Grid(c).Width(138).Columns(3).Gap(5).Children(func() {
		for index, position := range engine.CropAnchors {
			c.Key(position)
			active := position == selected
			button := myui.ButtonBase(c).FillWidth().Height(32).Radius(st.RadiusControl).
				Label(names[index]).Tooltip(names[index]).Cursor(myui.CursorPointer).
				FocusRingColor(st.Brand).Transition(motion(springTap))
			color := st.TextSub
			switch {
			case active:
				button.Gradient(st.Brand, st.BrandGradientTo, 90).
					Shadow(0, 2, 6, 0, st.BrandGlow)
				color = myui.RGB(255, 255, 255)
			case button.Hovered():
				button.Background(st.CardHover).Border(1, st.Brand)
				color = st.Text
			default:
				button.Background(st.Recessed).Border(1, st.Divider)
			}
			button = pressFeedback(button, button.Pressed(), 0.96)
			button.Center().Children(func() {
				myui.Text(c, positionGlyph(position)).FontSize(13).TextColor(color)
			})
			button.OnClick(func() { onSelect(position) })
		}
	})
}

func anchorLabel(pos string) string {
	names := []string{"左上", "上中", "右上", "左中", "居中", "右中", "左下", "下中", "右下"}
	for i, key := range engine.CropAnchors {
		if key == pos && i < len(names) {
			return names[i]
		}
	}
	return "居中"
}

func anchorSectionRow(c *myui.Context, st style, selected string, onSelect func(string)) {
	myui.Row(c).FillWidth().Gap(14).AlignItems(myui.Center).Children(func() {
		anchorPicker(c, selected, onSelect)
		myui.Column(c).Grow(1).Gap(6).AlignItems(myui.Start).Children(func() {
			myui.Text(c, "对齐锚点").FontSize(11.5).TextColor(st.TextDim)
			statusPill(c, anchorLabel(selected), st.Brand)
		})
	})
}

func (t *WatermarkTool) PreviewCaption(a *App) string {
	return truncate(strings.SplitN(t.text, "\n", 2)[0], 18)
}

func (t *WatermarkTool) Run(a *App) {
	t.ensure()
	request := t.request()
	a.runOutputBatch("水印", func(index int, item batch.Item) (string, engine.Result) {
		ext := strings.TrimPrefix(strings.ToLower(itemPathExt(item.Path)), ".")
		if ext == "" {
			ext = "png"
		}
		out, skipped := a.outputPathFor(item, "watermark", ext, index+1)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(_ context.Context, index int, item batch.Item, out string) engine.Result {
		req := request
		req.InputPath, req.OutputPath = item.Path, out
		return engine.Watermark(req)
	})
}

func (t *WatermarkTool) request() engine.WatermarkRequest {
	sizeMode := "px"
	if t.sizeMode == 1 {
		sizeMode = "percent"
	}
	return engine.WatermarkRequest{
		Text: t.text, FontName: t.fontName, SizeMode: sizeMode,
		FontSize: int(t.fontSize), Color: t.colorHex, Opacity: int(t.opacity),
		Rotation: int(t.rotation), Position: t.position, Margin: int(t.margin),
		Tiled: t.tiled, TileGapX: int(t.tileGapX), TileGapY: int(t.tileGapY),
		StrokeWide: int(t.stroke), StrokeColr: t.strokeHex, Shadow: t.shadow, Quality: int(t.quality),
	}
}

// PaletteTool extracts colours.
type PaletteTool struct {
	swatchHeight float64
	count        float64
	includeText  bool
	format       string
	initialised  bool
}

func (t *PaletteTool) ID() string      { return ToolPalette }
func (t *PaletteTool) Name() string    { return "色彩提取" }
func (t *PaletteTool) Icon() *myui.SVG { return lucide.Pipette() }

func (t *PaletteTool) ensure() {
	if t.swatchHeight == 0 {
		t.swatchHeight = 96
	}
	if t.count == 0 {
		t.count = 10
	}
	if t.format == "" {
		t.format = "png"
	}
	if !t.initialised {
		// The original palette panel labels every swatch with its HEX value.
		t.includeText = true
		t.initialised = true
	}
}

func (t *PaletteTool) Panel(c *myui.Context, a *App) {
	t.ensure()
	sectionCard(c, "色板", func() {
		sliderRow(c, "色块高度", &t.swatchHeight, 24, 600, 4, "%.0f px")
		sliderRow(c, "色块数量", &t.count, 2, 16, 1, "%.0f 个")
		switchField(c, &t.includeText, "在色块上标注 HEX")
		opts := []string{"png", "jpg"}
		selected := indexOf(opts, t.format)
		segmented(c, &selected, opts)
		if selected < len(opts) {
			t.format = opts[selected]
		}
	})
}

func (t *PaletteTool) PreviewCaption(a *App) string { return "色板" }

func (t *PaletteTool) Run(a *App) {
	t.ensure()
	format, swatchHeight, includeText, count := t.format, t.swatchHeight, t.includeText, t.count
	a.runOutputBatch("取色", func(index int, item batch.Item) (string, engine.Result) {
		ext := extOf(format)
		out, skipped := a.outputPathFor(item, "palette", ext, index+1)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(_ context.Context, index int, item batch.Item, out string) engine.Result {
		res, palette := engine.ExtractPalette(engine.PaletteRequest{
			InputPath:    item.Path,
			OutputPath:   out,
			SwatchHeight: int(swatchHeight),
			IncludeText:  includeText,
			OutputFormat: format,
			Colors:       int(count),
		})
		if res.Success {
			res.Message = palette.ThemeColor
			if img, err := engine.PaletteImage(
				append([]string{palette.ThemeColor}, palette.Colors...), 96,
			); err == nil {
				a.SetPreview(img)
			}
		}
		return res
	})
}

// PDFTool builds a PDF from the list.
type PDFTool struct {
	layout   string
	rows     float64
	cols     float64
	pageSize string
	margin   float64
	title    string
	author   string
	// orientation is 0 for portrait and 1 for landscape. A bool could not
	// distinguish "not chosen yet" from "landscape", and the original tool
	// defaults to portrait, so a bool defaulting to false silently rotated
	// every page.
	orientation int
	fitMode     string
	password    string
	// initialised guards the margin: 0 is a legitimate value (no margin), so the
	// default must be seeded once instead of on every frame.
	initialised bool
}

var paperOptions = []string{"A4", "A3", "A5", "Letter", "Legal", "B5", "B4", "Tabloid"}

func (t *PDFTool) ID() string      { return ToolPDF }
func (t *PDFTool) Name() string    { return "转 PDF" }
func (t *PDFTool) Icon() *myui.SVG { return lucide.FileText() }

func (t *PDFTool) ensure() {
	if t.layout == "" {
		t.layout = "single"
	}
	if t.pageSize == "" {
		t.pageSize = "A4"
	}
	if !t.initialised {
		t.margin = 36
		t.initialised = true
	}
	if t.rows == 0 {
		t.rows = 2
	}
	if t.cols == 0 {
		t.cols = 2
	}
	if t.fitMode == "" {
		t.fitMode = "contain"
	}
}

func (t *PDFTool) Panel(c *myui.Context, a *App) {
	t.ensure()
	sectionCard(c, "版式", func() {
		layouts := []string{"单页", "两栏", "2×2", "3×3", "自定义"}
		keys := []string{"single", "two", "2x2", "3x3", "custom"}
		selected := indexOf(keys, t.layout)
		segmented(c, &selected, layouts)
		if selected < len(keys) {
			t.layout = keys[selected]
		}
		if t.layout == "custom" {
			revealBlock(c, "pdf-custom-grid", func() {
				grid2(c, func() {
					myui.Column(c).Gap(5).Children(func() {
						label(c, "行")
						numberField(c, &t.rows, 1, 10, 1, "2")
					})
					myui.Column(c).Gap(5).Children(func() {
						label(c, "列")
						numberField(c, &t.cols, 1, 10, 1, "2")
					})
				})
			})
		}
		grid2(c, func() {
			myui.Column(c).Gap(5).Children(func() {
				label(c, "纸张")
				selectField(c, &t.pageSize, paperOptions)
			})
			myui.Column(c).Gap(5).Children(func() {
				label(c, "边距（pt）")
				numberField(c, &t.margin, 0, 200, 4, "36")
			})
		})
		orientation := t.orientation
		segmented(c, &orientation, []string{"纵向", "横向"})
		t.orientation = orientation
		fitKeys := []string{"contain", "cover"}
		sel := indexOf(fitKeys, t.fitMode)
		segmented(c, &sel, []string{"完整显示", "裁切填满"})
		if sel < len(fitKeys) {
			t.fitMode = fitKeys[sel]
		}
	})

	sectionCard(c, "元数据与加密", func() {
		grid2(c, func() {
			myui.Column(c).Gap(5).Children(func() {
				label(c, "标题")
				textField(c, &t.title, "可选")
			})
			myui.Column(c).Gap(5).Children(func() {
				label(c, "作者")
				textField(c, &t.author, "可选")
			})
		})
		myui.Column(c).Gap(5).Children(func() {
			label(c, "打开密码（留空不加密）")
			input := myui.TextInput(c, &t.password).Password().Label("打开密码").
				FillWidth().Height(38).PaddingX(12).Radius(styles(c).RadiusControl).FontSize(13).Placeholder("可选")
			styleFieldInput(c, input, false)
		})
	})
}

func (t *PDFTool) PreviewCaption(a *App) string {
	// The caption is read by a person, so it uses the same wording as the panel
	// instead of the internal request key: "A4 · single" was a leaked enum.
	layout := "单页"
	for i, key := range []string{"single", "two", "2x2", "3x3", "custom"} {
		if key == t.layout {
			layout = []string{"单页", "两栏", "2×2", "3×3", "自定义"}[i]
			break
		}
	}
	return t.pageSize + " · " + layout
}

func (t *PDFTool) Run(a *App) {
	t.ensure()
	rows := a.Session.Snapshot()
	if len(rows) == 0 {
		a.SetStatus("先添加图片")
		return
	}
	a.SetRunning(true)
	cancel := a.beginWholeList()
	rows = a.Session.Snapshot()
	// 裸 goroutine 同样要先把 t.* 快照成局部值，避免与 UI 线程并发读写产生数据竞争。
	layout, pageSize := t.layout, t.pageSize
	customRows, customCols := t.rows, t.cols
	margin, title, author := t.margin, t.title, t.author
	orientation, fitMode, password := t.orientation, t.fitMode, t.password
	go func() {
		defer a.finishRun()
		if cancel.Cancelled() {
			a.endWholeList(cancel, rows)
			return
		}
		paths := make([]string, 0, len(rows))
		for _, r := range rows {
			paths = append(paths, r.Path)
		}
		out, skipped := a.outputPathFor(rows[0], "document", "pdf", 1)
		if skipped {
			if a.endWholeList(cancel, rows) {
				return
			}
			a.SetStatus("PDF 已跳过：目标文件已存在")
			for i := range rows {
				a.Session.SetItemStatus(rows[i], "skipped", "目标已存在", "")
			}
			a.Invalidate()
			return
		}
		res := engine.GeneratePDFContext(cancel, engine.PDFRequest{
			ImagePaths: paths,
			OutputPath: out,
			Layout:     layout,
			CustomRows: int(customRows),
			CustomCols: int(customCols),
			PageSize:   pageSize,
			Margin:     margin,
			Title:      title,
			Author:     author,
			Landscape:  orientation == 1,
			FitMode:    fitMode,
			UserPasswd: password,
		})
		if a.endWholeList(cancel, rows, res) {
			return
		}
		if res.Success {
			a.SetStatus(fmt.Sprintf("PDF 已生成：%d 张图片", res.Count))
			for i := range rows {
				a.Session.SetItemStatus(rows[i], "ok", "", res.OutputPath)
			}
			a.SetProgress(100, a.StatusLine())
		} else {
			a.SetStatus("PDF 生成失败：" + res.Error)
			for i := range rows {
				a.Session.SetItemStatus(rows[i], "failed", res.Error, "")
			}
			a.SetProgress(0, a.StatusLine())
		}
		if res.Success && a.Session.SettingsSnapshot().OpenOutputOnComplete {
			a.openCompletedPath(res.OutputPath)
		}
		a.Invalidate()
	}()
}

// GIFTool handles animated images.
type GIFTool struct {
	action     int
	loop       float64
	speed      float64
	quality    float64
	width      float64
	height     float64
	frameStart float64
	frameEnd   float64
	maintain   bool
	format     string
	// sourceFPS 是 MP4 抽样帧率，对 GIF/APNG/WebP 无意义。
	sourceFPS float64
	// videoMaxSide 是视频转 GIF 的最长边上限（像素），0 表示不限。
	//
	// 单独一个字段而不是复用 width/height：那两个是「缩放」动作的用户输入，
	// 视频转 GIF 时的尺寸限制是另一个语义：它保护体积，不改变用户对“缩放”
	// 动作的设置。
	videoMaxSide float64
	// videoCache 记录已探过的视频，避免每帧重开文件。key 是「路径+修改时间」。
	videoCache    engine.MP4Info
	videoCacheKey string
	initialised   bool
}

func (t *GIFTool) ID() string { return ToolGIF }

// hasVideoInput 报告当前队列里是否有视频。
//
// 只看有没一项是视频：批量混入视频与动图时，页面按「有视频」处理，输出格式也
// 被限成 GIF——混着导出两种容器会让目录里一半是 .gif 一半是 .webp。
func (t *GIFTool) hasVideoInput(a *App) bool {
	for _, item := range a.Session.Snapshot() {
		if isVideoPath(item.Path) {
			return true
		}
	}
	return false
}

// videoDimensions 返回视频转 GIF 时应使用的目标尺寸。
//
// 最长边超过 t.videoMaxSide 时等比缩到该值；上限为 0 或视频本来就小则原尺寸。
// 返回 maintain=true，让引擎按等比计算另一边。
//
// 必须按 path 自己探测：批量混入朝向不同的视频时，若照队列里第一个视频的朝向
// 决定限制宽还是高，纵向视频会被放大（实测 1080×1920 在限制 360 时变成
// 360×640，最长边 640，而用户以为限的是 360）。
func (t *GIFTool) videoDimensions(path string, a *App) (width, height float64, maintain bool) {
	limit := t.videoMaxSide
	if limit <= 0 {
		return 0, 0, true
	}
	// 优先用这一项自己的元数据；没缓存到当前项时才回退（避免每项都重新开文件）。
	info := t.videoInfoFor(path, a)
	if info.Width <= 0 || info.Height <= 0 {
		// 探测失败：不猜尺寸，交给引擎用原尺寸。
		return 0, 0, true
	}
	longest := max(info.Width, info.Height)
	if float64(longest) <= limit {
		return 0, 0, true
	}
	if info.Width >= info.Height {
		return limit, 0, true
	}
	return 0, limit, true
}

// videoOutputSize 返回预计的输出尺寸与体积，供界面显示。
//
// 体积是估算，不是承诺：它只能告诉用户「换帧率/最长边会大概变多少」，否则滑杆
// 就是瞎调。系数由实测拟合（480×510 / 58 帧 ≈ 3.4 MB @ 12fps）。GIF 体积与帧数、
// 像素面积都近似成正比。
func (t *GIFTool) videoOutputSize(a *App) string {
	info := t.videoInfo(a)
	if info.Width <= 0 || info.Height <= 0 {
		return ""
	}
	width, height := info.Width, info.Height
	if limit := t.videoMaxSide; limit > 0 {
		longest := float64(max(width, height))
		if longest > limit {
			scale := limit / longest
			width = int(float64(width) * scale)
			height = int(float64(height) * scale)
		}
	}
	fps := t.sourceFPS
	if fps <= 0 {
		fps = 12
	}
	frames := int(info.Duration * fps)
	if frames <= 0 {
		frames = info.Frames
	}
	// 经验系数：字节 ≈ 像素数 × 帧数 × 0.26。
	//
	// 实测三点拟合：480×510×58 → 3.35 MB（0.247）、384×408×73 → 2.78 MB
	// （0.255）、312×332×73 → 1.98 MB（0.275）。取 0.26 居中，宁高勿低：
	// 估算偏大时用户会主动调小，偏小则导出后才发现超体积。
	estimate := float64(width) * float64(height) * float64(frames) * 0.26
	size := fmt.Sprintf("%d×%d · 约 %d 帧 · 约 %.1f MB",
		width, height, frames, estimate/(1<<20))
	// 帧数超过像素预算时引擎会直接拒绝。必须在滑杆旁就提示，而不是等用户点了
	// 「开始」才看到报错：预算由输出尺寸决定，用户不知道这层关系。
	if cap := engine.VideoFrameCap(width, height); frames > cap {
		size += fmt.Sprintf(" · 超出上限 %d 帧，请降低帧率", cap)
	}
	return size
}

// videoInfo 返回（并缓存）选中视频的元数据。
//
// 缓存键带修改时间：用户在外部重新编码了同一个文件时，缓存必须失效，否则界面会
// 一直显示旧的帧数与尺寸。
//
// 没有选中项时回退到队列里第一个视频：导入单个视频后用户一般不会先点一下再调
// 参数，信息区空着会让人不知道当前调的是多大的东西。
func (t *GIFTool) videoInfo(a *App) engine.MP4Info {
	path := a.selectedPreviewPath()
	if path != "" && isVideoPath(path) {
		return t.videoInfoFor(path, a)
	}
	for _, item := range a.Session.Snapshot() {
		if isVideoPath(item.Path) {
			return t.videoInfoFor(item.Path, a)
		}
	}
	return engine.MP4Info{}
}

// videoInfoFor 返回指定视频的元数据，带单槽缓存。
//
// 单槽：批量时每项各查一次，缓存只对「同一项在邻近两帧里被问两次」有意义
// （界面重绘就属于这种），不需要整队列的缓存。
func (t *GIFTool) videoInfoFor(path string, a *App) engine.MP4Info {
	key := path
	if info, err := os.Stat(path); err == nil {
		key = fmt.Sprintf("%s|%d|%d", path, info.Size(), info.ModTime().UnixNano())
	}
	if key == t.videoCacheKey {
		return t.videoCache
	}
	info, err := engine.ProbeMP4(path)
	t.videoCacheKey = key
	if err != nil {
		t.videoCache = engine.MP4Info{}
		return t.videoCache
	}
	t.videoCache = info
	return info
}

// isVideoPath 判断一个路径是不是 GIF 页能读的视频。
func isVideoPath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v", ".mov":
		return true
	}
	return false
}
func (t *GIFTool) Name() string    { return "GIF 工具" }
func (t *GIFTool) Icon() *myui.SVG { return lucide.Film() }

var gifActions = []string{"视频转 GIF", "倒放", "变速", "压缩", "缩放", "导出帧"}
var gifActionKeys = []string{"video", "reverse", "change_speed", "compress", "resize", "export_frames"}

func (t *GIFTool) ensure() {
	if t.action < 0 || t.action >= len(gifActions) {
		t.action = 1 // 默认停在「倒放」：选 GIF 进来时空图不适用，选视频时页面会自己切过去。
	}
	if t.speed == 0 {
		t.speed = 1
	}
	if t.quality == 0 {
		t.quality = 80
	}
	if t.format == "" {
		t.format = "gif"
	}
	if t.width == 0 {
		t.width = 480
	}
	if t.sourceFPS == 0 {
		t.sourceFPS = 12
	}
	if t.videoMaxSide == 0 {
		// 默认限到 360。
		//
		// 依据是体积与像素面积的平方关系：同一段 480×510 / 7.2 秒的视频，
		// 不缩放转 12 fps 得到 4.7 MB，限到 360 后约 2.5 MB，限到 240 后约
		// 1.1 MB。而 GIF 的典型去处（聊天、表情包、社交平台）宽度本来就在
		// 320–480，超过的部分会被再缩一次——体积却已经按原尺寸付了。
		//
		// 源视频本来就小于这个值时缩放不会发生，不会损分辨率。
		t.videoMaxSide = 360
	}
	if !t.initialised {
		// Resizing an animation must keep its aspect ratio by default, as the
		// original GIF panel did.
		t.maintain = true
		t.initialised = true
	}
}

func (t *GIFTool) Panel(c *myui.Context, a *App) {
	t.ensure()
	// 选的是视频时强制「视频转 GIF」：视频只出现在 GIF 页里，其它动作对它的语义
	// 都是「把视频当动图处理」，用户没理由手动切过去。
	videoSource := t.hasVideoInput(a)
	if videoSource {
		t.action = 0
	}
	sectionCard(c, "操作", func() {
		selected := t.action
	if !videoSource {
		choiceGrid(c, &selected, gifActions, 3)
		t.action = selected
	} else {
			statusPill(c, "视频转 GIF", styles(c).Brand)
		}
		switch gifActionKeys[selected] {
		case "video":
			revealBlock(c, "gif-video", func() {
				sliderRow(c, "帧率", &t.sourceFPS, 5, 30, 1, "%.0f fps")
				sliderRow(c, "最长边", &t.videoMaxSide, 160, 1280, 80, "%.0f px")
				info := t.videoInfo(a)
				if info.Frames > 0 {
					metricRow(c, styles(c), "源视频",
						fmt.Sprintf("%d×%d · %d 帧 · %.1f 秒 · %s",
							info.Width, info.Height, info.Frames, info.Duration, info.Codec))
					if out := t.videoOutputSize(a); out != "" {
						metricRow(c, styles(c), "输出", out)
					}
				}
				// GIF 的帧延迟只有 10 ms 精度，超过约 50 fps 存不下；30 已经够。
				myui.Text(c, "GIF 限 256 色，高帧率将增大文件体积").
					FontSize(11).TextColor(styles(c).TextDim)
			})
		case "change_speed":
			revealBlock(c, "gif-speed", func() {
				sliderRow(c, "倍速", &t.speed, 0.1, 5, 0.1, "%.1f×")
			})
		case "compress":
			revealBlock(c, "gif-compress", func() {
				sliderRow(c, "质量", &t.quality, 1, 100, 1, "%.0f")
			})
		case "resize":
			revealBlock(c, "gif-resize", func() {
				grid2(c, func() {
					myui.Column(c).Gap(5).Children(func() {
						label(c, "宽度")
						numberField(c, &t.width, 16, 4096, 16, "480")
					})
					myui.Column(c).Gap(5).Children(func() {
						label(c, "高度")
						numberField(c, &t.height, 0, 4096, 16, "自动")
					})
				})
				switchField(c, &t.maintain, "锁定比例")
			})
		case "export_frames":
			revealBlock(c, "gif-frames", func() {
				grid2(c, func() {
					myui.Column(c).Gap(5).Children(func() {
						label(c, "起始帧（从 0 计）")
						numberField(c, &t.frameStart, 0, 9999, 1, "0")
					})
					myui.Column(c).Gap(5).Children(func() {
						label(c, "结束帧（不含，0 = 末尾）")
						numberField(c, &t.frameEnd, 0, 9999, 1, "0")
					})
				})
				if t.frameEnd > 0 && t.frameEnd <= t.frameStart {
					warnAlert(c, "结束帧必须大于起始帧")
				}
			})
		}
		// 导出帧 writes still PNGs, so neither the loop count nor the container
		// applies; showing them promised settings the action cannot honour.
		if gifActionKeys[selected] != "export_frames" {
			myui.Column(c).Gap(5).Children(func() {
				label(c, "循环次数（0 = 无限）")
				numberField(c, &t.loop, 0, 100, 1, "0")
			})
		}
	})

	if gifActionKeys[t.action] == "export_frames" {
		return
	}

	sectionCard(c, "输出格式", func() {
		opts := capabilities.AnimationTargets()
		// 视频输入只能输出 GIF。APNG/WebP 目前不支持从视频生成：
		// 它们需要逐帧调色板与自有封装，而我们只验证了 GIF 这一条链。
		if videoSource {
			opts = []string{"gif"}
		}
		labels := make([]string, len(opts))
		for i, target := range opts {
			labels[i] = strings.ToUpper(target)
		}
		selected := indexOf(opts, t.format)
		segmented(c, &selected, labels)
		if selected >= 0 && selected < len(opts) {
			t.format = opts[selected]
		}
	})
}

func (t *GIFTool) PreviewCaption(a *App) string {
	t.ensure()
	return gifActions[t.action]
}

func (t *GIFTool) Run(a *App) {
	t.ensure()
	action := gifActionKeys[t.action]
	if action == "export_frames" {
		frameStart, frameEnd := t.frameStart, t.frameEnd
		if frameEnd > 0 && frameEnd <= frameStart {
			a.finishRun()
			a.SetStatus("结束帧必须大于起始帧")
			return
		}
		a.runOutputBatch("导出帧", func(index int, item batch.Item) (string, engine.Result) {
			dir, skipped := a.outputDirectoryFor(item, "_frames")
			if skipped {
				return "", engine.Skip("目标目录已存在")
			}
			return dir, engine.OK()
		}, func(_ context.Context, index int, item batch.Item, dir string) engine.Result {
			return engine.RunGIF(engine.GIFRequest{
				Action:       "export_frames",
				InputPath:    item.Path,
				OutputDir:    dir,
				OutputFormat: "png",
				Quality:      95,
				SourceFPS:    int(t.sourceFPS),
				FrameStart:   int(frameStart),
				FrameEnd:     int(frameEnd),
			})
		})
		return
	}
	format, speed, quality := t.format, t.speed, t.quality
	width, height, maintain, loop := t.width, t.height, t.maintain, t.loop
	sourceFPS := int(t.sourceFPS)
	a.runOutputBatch("动图处理", func(index int, item batch.Item) (string, engine.Result) {
		ext := extOf(format)
		out, skipped := a.outputPathFor(item, action, ext, index+1)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(_ context.Context, index int, item batch.Item, out string) engine.Result {
		// 视频转 GIF 默认限制最长边。
		//
		// 体积几乎与像素面积成正比（实测同一视频：480×510 为 3.9 MB，
		// 384×408 为 2.8 MB，312×332 为 2.0 MB），而 GIF 本来就只有 256 色，
		// 很少需要全分辨率。不限制时一段 1080p 视频能转出几十 MB，完全不能用。
		// 用户在下方滑杆里可以改回全尺寸。
		if isVideoPath(item.Path) {
			width, height, maintain = t.videoDimensions(item.Path, a)
		}
		return engine.RunGIF(engine.GIFRequest{
			Action:       action,
			InputPath:    item.Path,
			OutputPath:   out,
			OutputFormat: format,
			SpeedFactor:  speed,
			Quality:      int(quality),
			Width:        int(width),
			Height:       int(height),
			MaintainAR:   maintain,
			SourceFPS:    sourceFPS,
			Loop:         int(loop),
			// The panel always owns the loop count: 0 means 无限, so the value must
			// be written even when it is zero.
			ApplyLoop: true,
		})
	})
}

// RichTextTool renders structured content to an image.
type RichTextTool struct {
	initialised bool
	width       float64
	padding     float64
	fontSize    float64
	lineHeight  float64
	theme       string
	fontName    string
	background  myui.Color
	bgHex       string
	textColor   myui.Color
	textHex     string
	headingCol  myui.Color
	headingHex  string
	accentCol   myui.Color
	accentHex   string
	heading     string
	body        string
	quote       string
	listItems   string
	imagePath   string
	imagePct    float64
}

func (t *RichTextTool) ID() string      { return ToolRichText }
func (t *RichTextTool) Name() string    { return "富文本制图" }
func (t *RichTextTool) Icon() *myui.SVG { return lucide.Type() }

func (t *RichTextTool) ensure() {
	if t.initialised {
		return
	}
	t.initialised = true
	if t.width == 0 {
		t.width = 800
	}
	if t.padding == 0 {
		t.padding = 48
	}
	if t.fontSize == 0 {
		t.fontSize = 18
	}
	if t.lineHeight == 0 {
		t.lineHeight = 1.6
	}
	if t.bgHex == "" {
		t.bgHex = "#FFFFFF"
	}
	if t.background == (myui.Color{}) {
		t.background = colorOf(t.bgHex)
	}
	if t.textHex == "" {
		t.textHex = "#1F2937"
	}
	if t.textColor == (myui.Color{}) {
		t.textColor = colorOf(t.textHex)
	}
	if t.headingHex == "" {
		t.headingHex = "#111827"
	}
	if t.headingCol == (myui.Color{}) {
		t.headingCol = colorOf(t.headingHex)
	}
	if t.accentHex == "" {
		t.accentHex = "#007AFF"
	}
	if t.accentCol == (myui.Color{}) {
		t.accentCol = colorOf(t.accentHex)
	}
	if t.heading == "" {
		t.heading = "ImageFlow"
	}
	if t.body == "" {
		t.body = "记录灵感，分享此刻。"
	}
	if t.imagePct == 0 {
		t.imagePct = 100
	}
	if t.fontName == "" {
		t.fontName = defaultFontFamily()
	}
}

func (t *RichTextTool) Panel(c *myui.Context, a *App) {
	t.ensure()
	st := styles(c)
	sectionCard(c, "内容", func() {
		myui.Column(c).Gap(5).Children(func() {
			label(c, "标题")
			textField(c, &t.heading, "标题")
		})
		myui.Column(c).Gap(5).Children(func() {
			label(c, "正文")
			multiLine(c, &t.body, 3, 6, "")
		})
		myui.Column(c).Gap(5).Children(func() {
			label(c, "引用")
			textField(c, &t.quote, "可选")
		})
		myui.Column(c).Gap(5).Children(func() {
			label(c, "列表（每行一项）")
			multiLine(c, &t.listItems, 3, 6, "")
		})
		myui.Column(c).Gap(5).Children(func() {
			label(c, "配图路径（可选）")
			myui.Row(c).FillWidth().Gap(8).AlignItems(myui.Center).Children(func() {
				myui.Box(c).Grow(1).MinWidth(0).Children(func() {
					textField(c, &t.imagePath, "一张图片的完整路径")
				})
				a.ghostButton(c, st, "选择", lucide.Image(), func() {
					a.pickImageInto(&t.imagePath, nil)
				})
			})
		})
		if t.imagePath != "" {
			sliderRow(c, "配图宽度", &t.imagePct, 10, 100, 5, "%.0f%%")
		}
	})

	sectionCard(c, "排版", func() {
		numberPair(c, "画布宽度", &t.width, 200, 4000, 20, "内边距", &t.padding, 16, 400, 4)
		grid2(c, func() {
			labeledNumber(c, "字号", &t.fontSize, 10, 120, 1, "18")
			sliderRow(c, "行高", &t.lineHeight, 1.2, 2.5, 0.1, "%.1f")
		})
		labeledSelect(c, "字体", &t.fontName, fontOptions())
	})

	sectionCard(c, "配色", func() {
		themes := engine.RichTextThemes
		selected := indexOf(engine.RichTextThemeKeys, t.theme)
		segmented(c, &selected, themes)
		if selected >= 0 && selected < len(engine.RichTextThemeKeys) && t.theme != engine.RichTextThemeKeys[selected] {
			t.theme = engine.RichTextThemeKeys[selected]
			t.applyRichTextTheme()
		}
		grid2(c, func() {
			before := t.background
			hexColorField(c, "背景", &t.background)
			if t.background != before {
				t.bgHex = hexOf(t.background)
			}
			before = t.textColor
			hexColorField(c, "正文", &t.textColor)
			if t.textColor != before {
				t.textHex = hexOf(t.textColor)
			}
		})
		grid2(c, func() {
			before := t.headingCol
			hexColorField(c, "标题", &t.headingCol)
			if t.headingCol != before {
				t.headingHex = hexOf(t.headingCol)
			}
			before = t.accentCol
			hexColorField(c, "强调", &t.accentCol)
			if t.accentCol != before {
				t.accentHex = hexOf(t.accentCol)
			}
		})
	})
}

func (t *RichTextTool) PreviewCaption(a *App) string { return "富文本画布" }

// fontOptions lists the font families this machine can actually render with, so
// the selector never offers a family the engine would have to substitute.
func fontOptions() []string {
	families := engine.AvailableFonts()
	if len(families) == 0 {
		return []string{"系统默认"}
	}
	return families
}

// defaultFontFamily is the family a fresh panel starts on: the platform's
// preferred installed family, so a Chinese watermark does not open on Arial.
func defaultFontFamily() string {
	return engine.PreferredFont()
}

// richTextPalettes maps the theme keys to the four colour wells the panel edits.
var richTextPalettes = map[string][4]string{
	"":      {"#FFFFFF", "#1F2937", "#111827", "#007AFF"},
	"dark":  {"#111827", "#E5E7EB", "#F9FAFB", "#60A5FA"},
	"sepia": {"#FDF6E3", "#57534E", "#3C3836", "#C17E3F"},
	"ocean": {"#ECF6FF", "#1E3A5F", "#0C284A", "#0284C7"},
}

// applyRichTextTheme copies the theme's colours into the editable fields, so the
// colour wells and the rendered canvas never disagree.
func (t *RichTextTool) applyRichTextTheme() {
	pal, ok := richTextPalettes[t.theme]
	if !ok {
		return
	}
	t.bgHex, t.textHex, t.headingHex, t.accentHex = pal[0], pal[1], pal[2], pal[3]
	t.background = colorOf(t.bgHex)
	t.textColor = colorOf(t.textHex)
	t.headingCol = colorOf(t.headingHex)
	t.accentCol = colorOf(t.accentHex)
}

func (t *RichTextTool) blocks() []engine.RichTextBlock {
	out := []engine.RichTextBlock{{Type: "heading", Level: 1, Text: t.heading}}
	if t.body != "" {
		out = append(out, engine.RichTextBlock{Type: "paragraph", Text: t.body})
	}
	if t.quote != "" {
		out = append(out, engine.RichTextBlock{Type: "quote", Text: t.quote})
	}
	if t.listItems != "" {
		var items []string
		for _, line := range strings.Split(t.listItems, "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				items = append(items, line)
			}
		}
		if len(items) > 0 {
			out = append(out, engine.RichTextBlock{Type: "list", Items: items})
		}
	}
	if strings.TrimSpace(t.imagePath) != "" {
		out = append(out, engine.RichTextBlock{
			Type: "image", Path: strings.TrimSpace(t.imagePath), WidthPercent: t.imagePct,
		})
	}
	return out
}

func (t *RichTextTool) Run(a *App) {
	t.ensure()
	request := t.request()
	if a.Session.Len() == 0 {
		if a.outputFolder() == "" {
			a.finishRun()
			a.SetStatus("先选择输出文件夹")
			return
		}
		cancel := a.beginWholeList()
		anchor := filepath.Join(a.outputFolder(), "richtext.png")
		out, skipped := a.outputPathFor(batch.Item{Path: anchor}, "richtext", "png", 1)
		if skipped {
			if !a.endWholeList(cancel, nil) {
				a.SetStatus("制图已跳过：目标文件已存在")
			}
			a.finishRun()
			return
		}
		request.OutputPath = out
		go func() {
			defer a.finishRun()
			if cancel.Cancelled() {
				a.endWholeList(cancel, nil)
				return
			}
			result := engine.RenderRichTextContext(cancel, request)
			if a.endWholeList(cancel, nil, result) {
				return
			}
			a.reportWhole(result, ToolRichText)
			if result.Success && a.Session.SettingsSnapshot().OpenOutputOnComplete {
				a.openCompletedPath(result.OutputPath)
			}
		}()
		return
	}
	a.runFileBatch("制图", "richtext", "png", func(ctx context.Context, _ int, _ batch.Item, out string) engine.Result {
		req := request
		req.OutputPath = out
		return engine.RenderRichTextContext(ctx, req)
	})
}

func (t *RichTextTool) request() engine.RichTextRequest {
	return engine.RichTextRequest{
		Blocks: t.blocks(), OutputFormat: "png", Width: int(t.width), Padding: int(t.padding),
		Background: t.bgHex, TextColor: t.textHex, HeadingColor: t.headingHex, AccentColor: t.accentHex,
		FontSize: int(t.fontSize), LineHeight: t.lineHeight, Family: t.fontName,
	}
}

func gifActionIndex(key string) int {
	for i, candidate := range gifActionKeys {
		if candidate == key {
			return i
		}
	}
	return 0
}

type CompressTool struct {
	format   int
	quality  float64
	lossless bool
}

var compressionFormats = []string{"auto", "jpg", "png", "webp", "avif"}

func (t *CompressTool) ID() string      { return ToolCompress }
func (t *CompressTool) Name() string    { return "图片压缩" }
func (t *CompressTool) Icon() *myui.SVG { return lucide.Minimize2() }
func (t *CompressTool) ensure() {
	if t.quality == 0 {
		t.quality = 80
	}
	if t.format < 0 || t.format >= len(compressionFormats) {
		t.format = 0
	}
}

func (t *CompressTool) Panel(c *myui.Context, a *App) {
	t.ensure()
	sectionCard(c, "压缩设置", func() {
		segmented(c, &t.format, []string{"原格式", "JPG", "PNG", "WebP", "AVIF"})
		if t.format == 3 {
			revealBlock(c, "compress-webp-lossless", func() {
				switchField(c, &t.lossless, "WebP 无损压缩")
			})
		}
		if t.format != 2 && !(t.format == 3 && t.lossless) && (t.format != 0 || qualityRelevant(a, "")) {
			revealBlock(c, "compress-quality", func() {
				sliderRow(c, "质量", &t.quality, 1, 100, 1, "%.0f")
			})
		}
	})
}

func (t *CompressTool) PreviewCaption(a *App) string {
	if t.format == 2 || (t.format == 3 && t.lossless) || (t.format == 0 && !qualityRelevant(a, "")) {
		return "保持尺寸 · 无损压缩"
	}
	return fmt.Sprintf("保持尺寸 · 质量 %.0f", t.quality)
}

func (t *CompressTool) Run(a *App) {
	t.ensure()
	format, quality, lossless := compressionFormats[t.format], int(t.quality), t.format == 3 && t.lossless
	a.runOutputBatch("压缩", func(index int, item batch.Item) (string, engine.Result) {
		ext := engine.CompressionFormat(item.Path, format)
		if ext == "" {
			return "", engine.Fail("BAD_INPUT", "不支持的图片格式，请使用 JPG / PNG / WebP / AVIF")
		}
		out, skipped := a.outputPathFor(item, "compress", ext, index+1)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(_ context.Context, _ int, item batch.Item, out string) engine.Result {
		return engine.Compress(engine.CompressRequest{
			InputPath: item.Path, OutputPath: out, Format: format, Quality: quality, Lossless: lossless,
		})
	})
}

func qualityRelevant(a *App, format string) bool {
	if format != "" {
		return engine.QualityFormats[format]
	}
	rows := a.Session.Snapshot()
	if len(rows) == 0 {
		return true
	}
	for _, row := range rows {
		if engine.QualityFormats[strings.TrimPrefix(strings.ToLower(filepath.Ext(row.Path)), ".")] {
			return true
		}
	}
	return false
}
