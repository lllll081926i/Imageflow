package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"

	"github.com/lllll081926i/imageflow-go/internal/batch"
	"github.com/lllll081926i/imageflow-go/internal/engine"
)

// PipelineTool is the multi-step in-memory batch recipe workbench ("批量工作流").
type PipelineTool struct {
	initialised bool
	previewStep int
	autoTrim    bool
	trimTol     float64

	cropAnchor  string
	cropEnabled bool
	cropRatio   int // 0=1:1, 1=4:3, 2=3:4, 3=16:9, 4=9:16

	resizeEnabled   bool
	resizeLongEdge  float64
	resizeNoUpscale bool

	radiusPct float64

	filterEnabled  bool
	filterIdx      int
	filterStrength float64

	wmEnabled bool
	wmText    string
	wmPos     int // 0=br, 1=bl, 2=tr, 3=tl, 4=c
	wmOpacity float64

	ssEnabled bool
	ssPad     float64
	ssRadius  float64
	ssWin     int // 0=无, 1=macOS, 2=暗色 macOS

	outFormat int // 0=原格式, 1=JPG, 2=PNG, 3=WebP, 4=AVIF, 5=自动最小
	quality   float64
	targetKB  float64
	lossyPNG  bool
	stripMeta bool
}

var (
	pipelineRatios = []struct {
		label string
		w, h  int
	}{{"1:1", 1, 1}, {"4:3", 4, 3}, {"3:4", 3, 4}, {"16:9", 16, 9}, {"9:16", 9, 16}}
	pipelineFilters = []struct {
		key, label string
	}{{"film", "胶片"}, {"warm", "暖色"}, {"cool", "冷色"}, {"bw", "黑白"}, {"vintage", "复古"}, {"bloom", "柔光"}}
	pipelineWmPos = []struct {
		key, label string
	}{{"br", "右下"}, {"bl", "左下"}, {"tr", "右上"}, {"tl", "左上"}, {"c", "居中"}}
	pipelineWinKeys = []string{"", "macos", "macos_dark"}
)

func (t *PipelineTool) ID() string         { return ToolPipeline }
func (t *PipelineTool) Name() string       { return "批量工作流" }
func (t *PipelineTool) Icon() *icons.Glyph { return icons.Workflow() }

func (t *PipelineTool) ensure() {
	if t.initialised {
		return
	}
	t.initialised = true
	t.applyConfig(engine.BuiltinPipelineRecipes[0].Config)
}

func (t *PipelineTool) applyConfig(c engine.PipelineConfig) {
	t.previewStep = 0
	t.autoTrim = c.AutoTrim
	t.trimTol = float64(c.TrimTolerance)
	if t.trimTol < 0 {
		t.trimTol = 10
	}
	t.cropAnchor = c.CropAnchor
	if indexOf(engine.CropAnchors, t.cropAnchor) < 0 {
		t.cropAnchor = "c"
	}
	t.cropEnabled = c.CropEnabled
	t.cropRatio = 0
	for i, r := range pipelineRatios {
		if r.w == c.CropRatioW && r.h == c.CropRatioH {
			t.cropRatio = i
			break
		}
	}
	t.resizeEnabled = c.ResizeEnabled
	t.resizeLongEdge = float64(c.ResizeLongEdge)
	if t.resizeLongEdge <= 0 {
		t.resizeLongEdge = 1600
	}
	t.resizeNoUpscale = c.ResizeNoUpscale
	t.radiusPct = float64(c.RadiusPct)

	t.filterEnabled = c.FilterEnabled
	t.filterIdx = 0
	for i, f := range pipelineFilters {
		if f.key == c.FilterKind {
			t.filterIdx = i
			break
		}
	}
	t.filterStrength = c.FilterStrength
	if t.filterStrength <= 0 {
		t.filterStrength = 75
	}

	t.wmEnabled = c.WatermarkEnabled
	t.wmText = c.WatermarkText
	if t.wmText == "" {
		t.wmText = "ImageFlow"
	}
	t.wmPos = 0
	for i, p := range pipelineWmPos {
		if p.key == c.WatermarkPos {
			t.wmPos = i
			break
		}
	}
	t.wmOpacity = float64(c.WatermarkOpacity)
	if t.wmOpacity <= 0 {
		t.wmOpacity = 45
	}

	t.ssEnabled = c.ScreenshotEnabled
	t.ssPad = float64(c.ScreenshotPad)
	if t.ssPad <= 0 {
		t.ssPad = 48
	}
	t.ssRadius = float64(c.ScreenshotRadius)
	if t.ssRadius < 0 {
		t.ssRadius = 14
	}
	t.ssWin = max(0, indexOf(pipelineWinKeys, c.ScreenshotWindow))

	t.outFormat = max(0, indexOf(compressionFormats, c.OutputFormat))
	t.quality = float64(c.Quality)
	if t.quality <= 0 {
		t.quality = 85
	}
	t.targetKB = float64(c.TargetKB)
	t.lossyPNG = c.LossyPNG
	t.stripMeta = c.StripMetadata
}

func (t *PipelineTool) config() engine.PipelineConfig {
	t.ensure()
	r := pipelineRatios[t.cropRatio%len(pipelineRatios)]
	flt := pipelineFilters[t.filterIdx%len(pipelineFilters)]
	pos := pipelineWmPos[t.wmPos%len(pipelineWmPos)]
	return engine.PipelineConfig{
		AutoTrim:          t.autoTrim,
		TrimTolerance:     int(t.trimTol),
		CropEnabled:       t.cropEnabled,
		CropRatioW:        r.w,
		CropRatioH:        r.h,
		CropAnchor:        t.cropAnchor,
		ResizeEnabled:     t.resizeEnabled,
		ResizeLongEdge:    int(t.resizeLongEdge),
		ResizeNoUpscale:   t.resizeNoUpscale,
		RadiusPct:         int(t.radiusPct),
		FilterEnabled:     t.filterEnabled,
		FilterKind:        flt.key,
		FilterStrength:    t.filterStrength,
		WatermarkEnabled:  t.wmEnabled,
		WatermarkText:     t.wmText,
		WatermarkPos:      pos.key,
		WatermarkOpacity:  int(t.wmOpacity),
		ScreenshotEnabled: t.ssEnabled,
		ScreenshotPad:     int(t.ssPad),
		ScreenshotRadius:  int(t.ssRadius),
		ScreenshotWindow:  pipelineWinKeys[t.ssWin%len(pipelineWinKeys)],
		ScreenshotBG1:     "#6366F1",
		ScreenshotBG2:     "#EC4899",
		OutputFormat:      compressionFormats[t.outFormat%len(compressionFormats)],
		Quality:           int(t.quality),
		TargetKB:          int(t.targetKB),
		LossyPNG:          t.lossyPNG,
		StripMetadata:     t.stripMeta,
	}
}

func (t *PipelineTool) ExportParams() (any, error) {
	return t.config(), nil
}

func (t *PipelineTool) ImportParams(raw json.RawMessage) error {
	cfg := engine.PipelineConfig{TrimTolerance: 10, ScreenshotRadius: 14}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return err
	}
	t.initialised = true
	t.applyConfig(cfg)
	return nil
}

func (t *PipelineTool) ResetDefaults() {
	t.initialised = true
	t.applyConfig(engine.BuiltinPipelineRecipes[0].Config)
}

func (t *PipelineTool) Panel(a *App) {
	t.ensure()
	st := styles()

	sectionCard("常用配方", func() {
		myui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(6)).Children(func() {
			for _, rec := range engine.BuiltinPipelineRecipes {
				entry := rec
				btn := myui.ButtonBase().Key("pipe-rec-"+entry.Key).Style(
					s.Width(s.Fill), s.Height(32), s.Radius(st.RadiusPill),
					s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
					s.Background(st.Recessed), s.BorderWidth(1), s.BorderColor(st.Divider),
					s.Hover(s.Background(st.BrandSoft), s.BorderColor(st.Brand), s.Y(-1), s.Shadow(s.BoxShadow{X: 0, Y: 3, Blur: 8, Spread: 0, Color: st.CardShadow})),
					motionPressedScale(0.96), motionAttr(springTapAttr),
				).Label(entry.Label).OnClick(func() {
					t.applyConfig(entry.Config)
					a.syncPanelControls()
					a.bumpPanel()
					a.toolState.scheduleSave(a, t)
					a.SetStatus("已载入配方：" + entry.Label)
				})
				btn.Children(func() {
					myui.Text(entry.Label).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(st.Text))
				})
			}
		})
	})

	sectionCard("处理步骤", func() {
		myui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true)).Children(func() {
			myui.DynamicOn(func() int { _ = a.panelRev(); return t.previewStep }, func(step int) {
				names := []string{"最终效果", "去白边", "裁剪", "尺寸", "圆角", "滤镜", "水印", "美化"}
				compactGhostButton(st, "预览 · "+names[step], icons.ChevronDown(), nil).Menu(func(m *myui.Menu) {
					for i, name := range names {
						m.Item(name).Checked(step == i).OnClick(func() { t.previewStep = i; a.bumpPanel() })
					}
				}).Tooltip("仅预览到所选步骤，导出仍执行全部步骤")
			})
			compactGhostButton(st, "复用参数", icons.ChevronDown(), nil).Menu(func(m *myui.Menu) {
				for _, id := range []string{ToolCrop, ToolResize, ToolWatermark, ToolFilter} {
					tool := a.Tools[a.toolIndex(id)]
					m.Item(tool.Name()).OnClick(func() {
						if !t.reuse(tool) {
							a.SetStatus("当前参数与工作流不兼容")
							return
						}
						t.previewStep = 0
						a.syncPanelControls()
						a.bumpPanel()
						a.toolState.scheduleSave(a, t)
						a.SetStatus("已复用" + tool.Name() + "的兼容参数")
					})
				}
			})
		})
		switchField(&t.autoTrim, "自动裁去留白")
		myui.Show(func() bool { _ = a.panelRev(); return t.autoTrim }, func() {
			revealBlock("pipe-trim", func() {
				sliderRow("去边容差", &t.trimTol, 0, 60, 2, "%.0f")
			})
		})

		switchField(&t.cropEnabled, "按比例裁剪")
		myui.Show(func() bool { _ = a.panelRev(); return t.cropEnabled }, func() {
			revealBlock("pipe-crop", func() {
				labels := make([]string, len(pipelineRatios))
				for i, r := range pipelineRatios {
					labels[i] = r.label
				}
				segmented(&t.cropRatio, labels)
				myui.DynamicOn(func() string { _ = a.panelRev(); return t.cropAnchor }, func(anchor string) { anchorSectionRow(st, anchor, func(pos string) { t.cropAnchor = pos }) })
			})
		})

		switchField(&t.resizeEnabled, "限制长边尺寸")
		myui.Show(func() bool { _ = a.panelRev(); return t.resizeEnabled }, func() {
			revealBlock("pipe-resize", func() {
				labeledNumber("长边 (px)", &t.resizeLongEdge, 64, 8000, 32, "1600")
				switchField(&t.resizeNoUpscale, "不放大原图")
			})
		})

		sliderRow("圆角", &t.radiusPct, 0, 50, 1, "%.0f%%")

		switchField(&t.filterEnabled, "风格滤镜")
		myui.Show(func() bool { _ = a.panelRev(); return t.filterEnabled }, func() {
			revealBlock("pipe-filter", func() {
				labels := make([]string, len(pipelineFilters))
				for i, f := range pipelineFilters {
					labels[i] = f.label
				}
				choiceGrid(&t.filterIdx, labels, 3)
				sliderRow("强度", &t.filterStrength, 10, 100, 5, "%.0f%%")
			})
		})

		switchField(&t.wmEnabled, "文字水印")
		myui.Show(func() bool { _ = a.panelRev(); return t.wmEnabled }, func() {
			revealBlock("pipe-wm", func() {
				labeledText("水印文字", &t.wmText, "ImageFlow")
				labels := make([]string, len(pipelineWmPos))
				for i, p := range pipelineWmPos {
					labels[i] = p.label
				}
				segmented(&t.wmPos, labels)
				sliderRow("不透明度", &t.wmOpacity, 10, 100, 5, "%.0f%%")
			})
		})

		switchField(&t.ssEnabled, "截图美化外壳")
		myui.Show(func() bool { _ = a.panelRev(); return t.ssEnabled }, func() {
			revealBlock("pipe-ss", func() {
				segmented(&t.ssWin, []string{"无顶栏", "macOS", "暗色"})
				sliderRow("留白", &t.ssPad, 16, 160, 8, "%.0f px")
				sliderRow("圆角", &t.ssRadius, 0, 48, 2, "%.0f px")
			})
		})
	})

	sectionCard("输出与压缩", func() {
		choiceGrid(&t.outFormat, []string{"原格式", "JPG", "PNG", "WebP", "AVIF", "自动最小"}, 3)
		sliderRow("质量", &t.quality, 10, 100, 1, "%.0f")
		labeledNumber("体积上限 (KB)", &t.targetKB, 0, 50000, 10, "不限")
		myui.Show(func() bool { _ = a.panelRev(); return t.outFormat == 2 || t.outFormat == 0 }, func() {
			switchField(&t.lossyPNG, "PNG 有损压缩")
		})
		switchField(&t.stripMeta, "清除 EXIF 隐私元数据")
	})
}

func (t *PipelineTool) PreviewCaption(a *App) string {
	t.ensure()
	var steps []string
	if t.autoTrim {
		steps = append(steps, "去白边")
	}
	if t.cropEnabled {
		steps = append(steps, pipelineRatios[t.cropRatio%len(pipelineRatios)].label)
	}
	if t.resizeEnabled {
		steps = append(steps, fmt.Sprintf("%dpx", int(t.resizeLongEdge)))
	}
	if t.radiusPct > 0 {
		steps = append(steps, fmt.Sprintf("圆角 %.0f%%", t.radiusPct))
	}
	if t.filterEnabled {
		steps = append(steps, pipelineFilters[t.filterIdx%len(pipelineFilters)].label)
	}
	if t.wmEnabled {
		steps = append(steps, "水印")
	}
	if t.ssEnabled {
		steps = append(steps, "美化")
	}
	out := []string{"原格式", "JPG", "PNG", "WebP", "AVIF", "自动最小"}[t.outFormat]
	if t.targetKB > 0 {
		out += fmt.Sprintf(" ≤ %.0f KB", t.targetKB)
	}
	steps = append(steps, out)
	return strings.Join(steps, " → ")
}

func (t *PipelineTool) Run(a *App) {
	cfg := t.config()
	conflict := string(a.Session.SettingsSnapshot().ConflictStrategy)
	a.runOutputBatch("工作流", func(index int, item batch.Item) (string, engine.Result) {
		ext := engine.CompressionFormat(item.Path, cfg.OutputFormat)
		if ext == "" || ext == "smallest" {
			ext = "webp"
		}
		out, skipped := a.outputPathFor(item, "flow", ext, index+1)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(ctx context.Context, index int, item batch.Item, out string) engine.Result {
		return engine.RunPipeline(ctx, item.Path, out, cfg, index+1, conflict)
	})
}

func (t *PipelineTool) previewConfig() engine.PipelineConfig {
	cfg := t.config()
	step := t.previewStep
	if step == 0 {
		return cfg
	}
	if step < 7 {
		cfg.ScreenshotEnabled = false
	}
	if step < 6 {
		cfg.WatermarkEnabled = false
	}
	if step < 5 {
		cfg.FilterEnabled = false
	}
	if step < 4 {
		cfg.RadiusPct = 0
	}
	if step < 3 {
		cfg.ResizeEnabled = false
	}
	if step < 2 {
		cfg.CropEnabled = false
	}
	return cfg
}

func (t *PipelineTool) reuse(tool Tool) bool {
	switch src := tool.(type) {
	case *CropTool:
		src.ensure()
		r := src.ratioValue()
		for i, v := range pipelineRatios {
			if v.w == r.W && v.h == r.H {
				t.cropEnabled, t.cropRatio, t.cropAnchor = true, i, anchorPosition(src.anchor)
				t.radiusPct, t.autoTrim, t.trimTol = src.radius, src.autoTrim, src.trimTolerance
				return true
			}
		}
		return false
	case *ResizeTool:
		src.ensure()
		if src.mode != 1 || src.edge < 64 || src.edge > 8000 {
			return false
		}
		t.resizeEnabled = true
		t.resizeLongEdge = src.edge
		t.resizeNoUpscale = src.noUpscale
	case *WatermarkTool:
		src.ensure()
		if src.wmType != 0 || src.tiled || src.text == "" || src.opacity < 10 {
			return false
		}
		for i, pos := range pipelineWmPos {
			if src.position == pos.key {
				t.wmEnabled, t.wmText, t.wmPos, t.wmOpacity = true, src.text, i, src.opacity
				return true
			}
		}
		return false
	case *FilterTool:
		src.ensure()
		if src.strength < 10 {
			return false
		}
		for i, f := range pipelineFilters {
			if src.kind == f.key || (src.kind == "grayscale" && f.key == "bw") || (src.kind == "sepia" && f.key == "vintage") {
				t.filterEnabled, t.filterIdx, t.filterStrength = true, i, src.strength
				return true
			}
		}
		return false
	default:
		return false
	}
	return true
}
