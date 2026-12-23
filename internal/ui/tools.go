package ui

import (
	"context"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"

	"github.com/lllll081926i/imageflow-go/internal/batch"
	"github.com/lllll081926i/imageflow-go/internal/capabilities"
	"github.com/lllll081926i/imageflow-go/internal/engine"
	"github.com/lllll081926i/imageflow-go/internal/history"
)

// ConvertTool is the format-conversion page.
type ConvertTool struct {
	format      string
	quality     float64
	resize      int // 0 none, 1 percent, 2 pixels, 3 long edge
	percent     float64
	width       float64
	height      float64
	longEdge    float64
	maintain    bool
	keepMeta    bool
	lossless    bool
	svgScale    int // 0=1x, 1=2x, 2=3x, 3=4x
	bgColor     s.Color
	bgHex       string
	icoSizes    string
	initialised bool
}

func (t *ConvertTool) ID() string         { return ToolConvert }
func (t *ConvertTool) Name() string       { return "格式转换" }
func (t *ConvertTool) Icon() *icons.Glyph { return icons.RefreshCw() }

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
	if t.longEdge == 0 {
		t.longEdge = 1920
	}
	if t.bgHex == "" {
		t.bgHex = "#FFFFFF"
		t.bgColor = colorOf(t.bgHex)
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

func (t *ConvertTool) Panel(a *App) {
	t.ensure()
	sectionCard("输出格式", func() {
		labels := make([]string, len(convertFormats))
		for i, f := range convertFormats {
			labels[i] = strings.ToUpper(f)
			if f == "webp" {
				labels[i] = "WebP"
			}
		}
		selected := max(0, indexOf(convertFormats, t.format))
		choiceGridOn(&selected, labels, 4, func(i int) {
			if i >= 0 && i < len(convertFormats) {
				t.format = convertFormats[i]
			}
		})
		myui.Dynamic(func() {
			_ = a.panelRev()
			if engine.QualityFormats[t.format] {
				revealBlock("convert-quality", func() {
					sliderRow("质量", &t.quality, 1, 100, 1, "%.0f")
				})
			}
			if !capabilities.SupportsExt(t.format).Encode {
				warnAlert("当前格式不支持输出")
			}
			if t.format == "ico" {
				revealBlock("convert-ico", func() {
					labeledText("ICO 尺寸", &t.icoSizes, "16,32,48,256")
				})
			}
		})
	})

	sectionCard("尺寸", func() {
		segmentedOn(&t.resize, []string{"不缩放", "百分比", "像素", "长边"}, nil)
		myui.Dynamic(func() {
			_ = a.panelRev()
			switch t.resize {
			case 1:
				revealBlock("convert-resize-percent", func() {
					sliderRow("缩放比例", &t.percent, 1, 500, 1, "%.0f%%")
				})
			case 2:
				revealBlock("convert-resize-pixels", func() {
					numberPair("宽度", &t.width, 0, 16000, 1, "高度", &t.height, 0, 16000, 1)
					switchField(&t.maintain, "锁定宽高比")
				})
			case 3:
				revealBlock("convert-resize-long", func() {
					labeledNumber("长边 (px)", &t.longEdge, 16, 16000, 16, "1920")
				})
			}
		})
	})

	sectionCard("高级", func() {
		myui.Show(func() bool { _ = a.panelRev(); return t.format == "webp" }, func() {
			revealBlock("convert-webp-lossless", func() {
				switchField(&t.lossless, "无损编码")
			})
		})
		myui.Show(func() bool { _ = a.panelRev(); return t.format == "jpg" || t.format == "bmp" }, func() {
			revealBlock("convert-bg", func() {
				labeledColorFieldOn("透明底色", &t.bgColor, func(_ s.Color, h string) { t.bgHex = h })
			})
		})
		myui.Show(func() bool {
			_ = a.itemsRevSig.Get()
			for _, item := range a.Session.Snapshot() {
				if strings.EqualFold(filepath.Ext(item.Path), ".svg") {
					return true
				}
			}
			return false
		}, func() {
			label("SVG 渲染倍率")
			segmented(&t.svgScale, []string{"1×", "2×", "3×", "4×"})
		})
		switchField(&t.keepMeta, "保留元数据")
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
	format := t.format
	quality, maintain, keepMeta, lossless := t.quality, t.maintain, t.keepMeta, t.lossless
	svgScales := []float64{1, 2, 3, 4}
	svgScale := svgScales[t.svgScale%len(svgScales)]
	resize, percent, width, height, longEdge := t.resize, t.percent, t.width, t.height, t.longEdge
	bgHex := t.bgHex
	icoSizes := t.icoSizes
	a.runFileBatch("转换", "convert", extOf(format), func(ctx context.Context, _ int, item batch.Item, out string) engine.Result {
		spec := engine.ConvertRequest{
			InputPath:    item.Path,
			OutputPath:   out,
			Format:       format,
			Quality:      int(quality),
			Lossless:     lossless && format == "webp",
			SVGScale:     svgScale,
			MaintainAR:   maintain,
			KeepMetadata: keepMeta,
			Background:   bgHex,
			Context:      ctx,
		}
		switch resize {
		case 1:
			spec.ResizeMode = "percent"
			spec.ScalePercent = percent
		case 2:
			spec.Width = int(width)
			spec.Height = int(height)
			if maintain || spec.Width <= 0 || spec.Height <= 0 {
				spec.ResizeMode = "fit"
			} else {
				spec.ResizeMode = "exact"
			}
		case 3:
			spec.ResizeMode = "long_edge"
			spec.LongEdge = int(longEdge)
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
	noUpscale bool
	filter    int // 0=Lanczos, 1=CatmullRom, 2=双线性, 3=邻近像素
	format    string
	quality   float64
	preset    string
	fit       int
	presetBG  s.Color
	presetHex string
}

func (t *ResizeTool) ID() string         { return ToolResize }
func (t *ResizeTool) Name() string       { return "尺寸调整" }
func (t *ResizeTool) Icon() *icons.Glyph { return icons.Scaling() }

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

func (t *ResizeTool) Panel(a *App) {
	t.ensure()
	sectionCard("缩放方式", func() {
		choiceGrid(&t.mode, []string{"百分比", "长边", "短边", "多尺寸", "宽度", "高度"}, 3)
		myui.Dynamic(func() {
			_ = a.panelRev()
			switch t.mode {
			case 0:
				revealBlock("resize-percent", func() {
					sliderRow("缩放比例", &t.percent, 1, 500, 1, "%.0f%%")
				})
			case 1, 2, 4, 5:
				lbl := "目标边长 (px)"
				if t.mode == 4 {
					lbl = "目标宽度 (px)"
				} else if t.mode == 5 {
					lbl = "目标高度 (px)"
				}
				revealBlock("resize-edge", func() {
					labeledNumber(lbl, &t.edge, 16, 16000, 16, "1920")
				})
			case 3:
				revealBlock("resize-presets", func() {
					sizes := engine.ParsePresetSizes(t.preset)
					labeledField("目标尺寸", func() {
						textFieldState(&t.preset, "1024x512, 256x128, 64x16", len(sizes) == 0)
					})
					myui.Dynamic(func() {
						_ = a.panelRev()
						_ = a.itemsRevSig.Get()
						parsed := engine.ParsePresetSizes(t.preset)
						if len(parsed) == 0 {
							warnAlert("请输入有效尺寸")
						} else {
							myui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
								for _, size := range parsed {
									statusPill(size.String(), styles().Brand)
								}
							})
							items := a.Session.Snapshot()
							if len(items) > 0 {
								format := t.format
								if format == "" {
									format = "png"
								}
								metricRow(styles(), "预计输出", fmt.Sprintf("%d 个文件", len(items)*len(parsed)))
								metricRow(styles(), "首个文件", fmt.Sprintf("%s_%s.%s", baseNameOf(items[0].Path), parsed[0].String(), extOf(format)))
							}
						}
					})
					labeledSegmented("适配方式", &t.fit, presetFits)
					myui.Dynamic(func() {
						_ = a.panelRev()
						if t.fit == 0 {
							labeledColorFieldOn("留白颜色", &t.presetBG, func(_ s.Color, h string) { t.presetHex = h })
						}
					})
				})
			}
		})
		myui.Show(func() bool { _ = a.panelRev(); return t.mode != 3 }, func() {
			revealBlock("resize-options", func() {
				switchField(&t.noUpscale, "不放大原图")
				labeledSegmented("缩放算法", &t.filter, []string{"精细", "锐利", "平滑", "像素风"})
				myui.Dynamic(func() {
					_ = a.panelRev()
					_ = a.previewRevSig.Get()
					if img := a.SourcePreview(); img != nil {
						sw, sh := img.Bounds().Dx(), img.Bounds().Dy()
						if row, ok := a.Session.ItemByPath(a.selectedPreviewPath()); ok && row.Width > 0 && row.Height > 0 {
							sw, sh = row.Width, row.Height
						}
						tw, th := t.predictSize(sw, sh)
						if tw > 0 && th > 0 {
							metricRow(styles(), "预计尺寸", fmt.Sprintf("%d × %d → %d × %d", sw, sh, tw, th))
						}
					}
				})
			})
		})
	})
	sectionCard("输出", func() {
		opts := []string{"原格式", "jpg", "png", "webp", "avif"}
		selected := 0
		if t.format != "" {
			selected = max(0, indexOf(opts, t.format))
		}
		segmentedOn(&selected, opts, func(i int) {
			if i == 0 {
				t.format = ""
			} else if i < len(opts) {
				t.format = opts[i]
			}
		})
		myui.Dynamic(func() {
			_ = a.panelRev()
			_ = a.itemsRevSig.Get()
			if qualityRelevant(a, t.format) && !(t.mode == 3 && t.format == "") {
				revealBlock("resize-quality", func() {
					sliderRow("质量", &t.quality, 1, 100, 1, "%.0f")
				})
			}
		})
	})
}

func (t *ResizeTool) predictSize(sw, sh int) (int, int) {
	if sw <= 0 || sh <= 0 {
		return 0, 0
	}
	var scale float64
	switch t.mode {
	case 0:
		scale = t.percent / 100.0
	case 1:
		scale = t.edge / float64(max(sw, sh))
	case 2:
		scale = t.edge / float64(min(sw, sh))
	case 4:
		scale = t.edge / float64(sw)
	case 5:
		scale = t.edge / float64(sh)
	default:
		return sw, sh
	}
	if t.noUpscale && scale > 1 {
		scale = 1
	}
	return max(1, int(float64(sw)*scale+0.5)), max(1, int(float64(sh)*scale+0.5))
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
		a.runDirBatch("多尺寸", "_sizes", func(ctx context.Context, _ int, item batch.Item, dir string) engine.Result {
			return engine.ResizeToPresets(engine.PresetRequest{
				Context:      ctx,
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
	noUpscale := t.noUpscale
	filterNames := []string{"lanczos", "catmullrom", "linear", "nearest"}
	filterName := filterNames[t.filter%len(filterNames)]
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
	}, func(ctx context.Context, index int, item batch.Item, out string) engine.Result {
		mode := "percent"
		value := percent
		switch modeVal {
		case 1:
			mode = "long_edge"
			value = edge
		case 2:
			mode = "short_edge"
			value = edge
		case 4:
			mode = "width"
			value = edge
		case 5:
			mode = "height"
			value = edge
		}
		return engine.Resize(engine.ResizeRequest{
			Context:      ctx,
			InputPath:    item.Path,
			OutputPath:   out,
			Mode:         mode,
			Value:        value,
			OutputFormat: format,
			Quality:      int(quality),
			NoUpscale:    noUpscale,
			Filter:       filterName,
		})
	})
}

// GridTool is the grid-cutter page.
type GridTool struct {
	grid    int
	format  string
	quality float64
}

func (t *GridTool) ID() string         { return ToolGrid }
func (t *GridTool) Name() string       { return "宫格切图" }
func (t *GridTool) Icon() *icons.Glyph { return icons.Grid3X3() }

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

func (t *GridTool) Panel(a *App) {
	t.ensure()
	sectionCard("切分", func() {
		compactGhostButton(styles(), "自定义行列", icons.LayoutGrid(), func() { a.openTool(a.toolIndex(ToolLayoutPage)) })
		// The ladder starts at 2×2, so the index is the grid size less two.
		selected := max(0, t.grid-2)
		segmentedOn(&selected, []string{"2×2", "3×3", "4×4", "5×5"}, func(i int) {
			t.grid = i + 2
		})
	})
	sectionCard("输出", func() {
		opts := []string{"png", "jpg", "webp"}
		selected := max(0, indexOf(opts, t.format))
		segmentedOn(&selected, opts, func(i int) {
			if i >= 0 && i < len(opts) {
				t.format = opts[i]
			}
		})
		myui.Dynamic(func() {
			_ = a.panelRev()
			if qualityRelevant(a, t.format) {
				sliderRow("质量", &t.quality, 1, 100, 1, "%.0f")
			}
		})
	})
}

func (t *GridTool) PreviewCaption(a *App) string {
	return fmt.Sprintf("%d×%d 宫格", t.grid, t.grid)
}

func (t *GridTool) Run(a *App) {
	t.ensure()
	grid, format, quality := t.grid, t.format, t.quality
	a.runDirBatch("切图", "_grid", func(ctx context.Context, _ int, item batch.Item, dir string) engine.Result {
		return engine.CutGrid(engine.GridRequest{
			Context:      ctx,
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

func (t *LayoutTool) ID() string         { return ToolLayoutPage }
func (t *LayoutTool) Name() string       { return "图片布局" }
func (t *LayoutTool) Icon() *icons.Glyph { return icons.LayoutGrid() }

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

func (t *LayoutTool) Panel(a *App) {
	t.ensure()
	sectionCard("自定义切图", func() {
		compactGhostButton(styles(), "等分宫格", icons.Grid3X3(), func() { a.openTool(a.toolIndex(ToolGrid)) })
		grid2(func() {
			myui.Column().Style(s.Gap(5)).Children(func() {
				label("行")
				rf := float64(t.rows)
				numberField(&rf, 1, 50, 1, "3")
				myui.Watch(func() int { return a.panelRev() }, func(_, _ int) {
					t.rows = int(rf)
				})
			})
			myui.Column().Style(s.Gap(5)).Children(func() {
				label("列")
				cf := float64(t.cols)
				numberField(&cf, 1, 50, 1, "3")
				myui.Watch(func() int { return a.panelRev() }, func(_, _ int) {
					t.cols = int(cf)
				})
			})
		})
		switchField(&t.square, "先裁成正方形再切分")
	})
	sectionCard("输出", func() {
		opts := []string{"png", "jpg", "webp"}
		selected := max(0, indexOf(opts, t.format))
		segmentedOn(&selected, opts, func(i int) {
			if i >= 0 && i < len(opts) {
				t.format = opts[i]
			}
		})
		myui.Dynamic(func() {
			_ = a.panelRev()
			if qualityRelevant(a, t.format) {
				sliderRow("质量", &t.quality, 1, 100, 1, "%.0f")
			}
		})
	})
}

func (t *LayoutTool) PreviewCaption(a *App) string {
	return fmt.Sprintf("%d 行 × %d 列", t.rows, t.cols)
}

func (t *LayoutTool) Run(a *App) {
	t.ensure()
	square, rows, cols, format, quality := t.square, t.rows, t.cols, t.format, t.quality
	a.runDirBatch("布局", "_layout", func(ctx context.Context, _ int, item batch.Item, dir string) engine.Result {
		mode := "cover"
		if square {
			mode = "square"
		}
		return engine.Split(engine.SplitRequest{
			Context:      ctx,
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
	vertical     int
	target       float64
	gap          float64
	background   string
	borderMode   bool
	border       float64
	smartOverlap bool
	keepSeams    map[[2]string]bool
	trimHeader   float64
	trimFooter   float64
	format       string
	quality      float64
	argb         s.Color
	initialised  bool
}

func (t *StitchTool) ID() string         { return ToolStitch }
func (t *StitchTool) Name() string       { return "长图拼接" }
func (t *StitchTool) Icon() *icons.Glyph { return icons.Rows3() }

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
	if t.argb == (s.Color{}) {
		t.argb = colorOf(t.background)
	}
}

func (t *StitchTool) Panel(a *App) {
	t.ensure()
	sectionCard("方向与尺寸", func() {
		segmentedOn(&t.vertical, []string{"竖向拼接", "横向拼接"}, nil)
		myui.Show(func() bool { _ = a.panelRev(); return t.vertical == 0 && !t.borderMode }, func() {
			revealBlock("stitch-smart-overlap", func() {
				switchField(&t.smartOverlap, "滚动截图自动去重")
				myui.Show(func() bool { _ = a.panelRev(); return t.smartOverlap }, func() {
					numberPair("忽略顶栏 (px)", &t.trimHeader, 0, 400, 4, "忽略底栏 (px)", &t.trimFooter, 0, 400, 4)
					myui.Dynamic(func() {
						_ = a.itemsRevSig.Get()
						rows := a.Session.Snapshot()
						if len(rows) < 2 {
							return
						}
						compactGhostButton(styles(), "逐条设置接缝", icons.ChevronDown(), nil).Menu(func(menu *myui.Menu) {
							for i := 1; i < len(rows); i++ {
								pair := [2]string{rows[i-1].Path, rows[i].Path}
								menu.Item(fmt.Sprintf("自动去重 %d → %d · %s", i, i+1, rows[i].Name)).Checked(!t.keepSeams[pair]).OnClick(func() {
									if t.keepSeams == nil {
										t.keepSeams = map[[2]string]bool{}
									}
									t.keepSeams[pair] = !t.keepSeams[pair]
									a.bumpPanel()
								})
							}
						})
					})

				})
			})
		})
		grid2(func() {
			myui.Column().Style(s.Gap(5)).Children(func() {
				myui.Text(func() string {
					_ = a.panelRev()
					if t.vertical == 0 {
						return "统一宽度"
					}
					return "统一高度"
				}).Style(s.FontSize(12), s.TextColor(styles().TextSub))
				numberField(&t.target, 0, 16000, 16, "自动")
			})
			myui.Column().Style(s.Gap(5)).Children(func() {
				label("间距")
				numberField(&t.gap, 0, 500, 1, "0")
			})
		})
		myui.Column().Style(s.Gap(5)).Children(func() {
			label("背景色")
			before := t.argb
			colorField(&t.argb)
			myui.Watch(func() int { return a.panelRev() }, func(_, _ int) {
				if t.argb != before {
					before = t.argb
					t.background = hexOf(t.argb)
				}
			})
		})
	})
	sectionCard("边框", func() {
		switchField(&t.borderMode, "单张图加边框")
		myui.Show(func() bool { _ = a.panelRev(); return t.borderMode }, func() {
			revealBlock("stitch-border", func() {
				sliderRow("边框宽度", &t.border, 0, 200, 1, "%.0f px")
			})
		})
	})
	sectionCard("输出", func() {
		opts := []string{"png", "jpg", "webp"}
		selected := max(0, indexOf(opts, t.format))
		segmentedOn(&selected, opts, func(i int) {
			if i >= 0 && i < len(opts) {
				t.format = opts[i]
			}
		})
		myui.Dynamic(func() {
			_ = a.panelRev()
			if qualityRelevant(a, t.format) {
				revealBlock("stitch-quality", func() {
					sliderRow("质量", &t.quality, 1, 100, 1, "%.0f")
				})
			}
		})
	})
}

func (t *StitchTool) seamExceptions(rows []batch.Item) []bool {
	flags := make([]bool, max(0, len(rows)-1))
	for i := range flags {
		flags[i] = t.keepSeams[[2]string{rows[i].Path, rows[i+1].Path}]
	}
	return flags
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
	seams := t.seamExceptions(rows)
	smartOverlap, trimHeader, trimFooter := t.smartOverlap, int(t.trimHeader), int(t.trimFooter)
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
			SmartOverlap: smartOverlap, KeepSeams: seams,
			TrimHeaderPx: trimHeader,
			TrimFooterPx: trimFooter,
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
	wmType    int // 0=文字水印, 1=图片/SVG Logo
	logoPath  string
	logoScale float64
	text      string
	fontName  string
	bold      bool
	align     int // 0=左, 1=中, 2=右
	sizeMode  int
	fontSize  float64
	color     s.Color
	colorHex  string
	opacity   float64
	rotation  float64
	position  string
	margin    float64
	tiled     bool
	tileGapX  float64
	tileGapY  float64
	stroke    float64
	strokeCol s.Color
	strokeHex string
	shadow    bool
	quality   float64
	// initialised guards the fields whose zero value is a legitimate setting, so a
	// later choice of 0 is not overwritten with the default on the next frame.
	// The margin is one: 0 puts the watermark flush against the edge.
	initialised bool
}

func (t *WatermarkTool) ID() string         { return ToolWatermark }
func (t *WatermarkTool) Name() string       { return "批量水印" }
func (t *WatermarkTool) Icon() *icons.Glyph { return icons.Stamp() }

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
	if t.color == (s.Color{}) {
		t.color = colorOf(t.colorHex)
	}
	if t.strokeHex == "" {
		t.strokeHex = "#000000"
	}
	if t.strokeCol == (s.Color{}) {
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
	if t.logoScale == 0 {
		t.logoScale = 18
	}
	if !t.initialised {
		// Only the first frame seeds the margin: the slider offers 0, so writing
		// the default whenever the value is 0 made flush-to-edge unreachable.
		t.margin = 24
		t.initialised = true
	}
}

func (t *WatermarkTool) Panel(a *App) {
	t.ensure()
	st := styles()
	sectionCard("水印内容", func() {
		segmented(&t.wmType, []string{"文字", "图片 Logo"})
		myui.Show(func() bool { _ = a.panelRev(); return t.wmType == 1 }, func() {
			revealBlock("wm-logo", func() {
				myui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					myui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
						textField(&t.logoPath, "选择 Logo 图片")
					})
					a.ghostButton(st, "选择", icons.FolderOpen(), func() {
						a.pickImageInto(&t.logoPath, func() { a.syncPanelControls(); a.bumpPanel() })
					})
				})
				sliderRow("Logo 宽度", &t.logoScale, 4, 80, 1, "%.0f%%")
			})
		})
		myui.Show(func() bool { _ = a.panelRev(); return t.wmType == 0 }, func() {
			revealBlock("wm-text", func() {
				myui.Column().Style(s.Gap(5)).Tooltip("支持变量：{filename} {date} {dims} {index}").Children(func() {
					label("文字")
					multiLine(&t.text, 3, 6, "输入水印文字")
				})
				myui.Column().Style(s.Gap(5)).Children(func() {
					label("字体")
					selectField(&t.fontName, fontOptions())
				})
				switchField(&t.bold, "加粗")
				labeledSegmented("多行对齐", &t.align, []string{"左齐", "中齐", "右齐"})
				myui.Column().Style(s.Gap(5)).Children(func() {
					myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						label("字号")
						myui.Spacer().Style(s.Grow(1))
						myui.Show(func() bool { _ = a.itemsRevSig.Get(); return a.Session.Len() > 0 }, func() {
							compactGhostButton(st, "适配当前图", icons.Maximize2(), func() {
								path := a.selectedPreviewPath()
								idx, row := a.previewBatchItem(path)
								if row.Width <= 0 || row.Height <= 0 {
									return
								}
								req := t.request()
								req.InputPath, req.BatchIndex = path, idx
								text := engine.WatermarkPreviewText(req, row.Width, row.Height)
								if strings.TrimSpace(text) == "" {
									a.SetStatus("请先输入水印文字")
									return
								}
								size, margin, ok := fitWatermarkText(req, text, row.Width, row.Height)
								if !ok {
									a.SetStatus("文字超出图片，请缩短文字或减小描边")
									return
								}
								t.sizeMode, t.fontSize, t.margin = 0, float64(size), float64(margin)
								a.syncPanelControls()
								a.toolState.scheduleSave(a, t)
								a.SetStatus("已按当前图调整字号和边距，批量导出沿用此设置")
							})
						})
					})
					grid2(func() {
						segmented(&t.sizeMode, []string{"像素", "百分比"})
						myui.DynamicOn(func() int { _ = a.panelRev(); return t.sizeMode }, func(unit int) {
							if unit == 1 {
								numberField(&t.fontSize, 1, 100, 1, "宽度百分比")
							} else {
								numberField(&t.fontSize, 6, 512, 1, "32")
							}
						})
					})
				})
			})
		})
	})

	sectionCard("样式", func() {
		grid2(func() {
			myui.Column().Style(s.Gap(5)).Children(func() {
				label("颜色")
				colorFieldOn(&t.color, func(_ s.Color, h string) { t.colorHex = h })
			})
			myui.Column().Style(s.Gap(5)).Children(func() {
				label("描边颜色")
				colorFieldOn(&t.strokeCol, func(_ s.Color, h string) { t.strokeHex = h })
			})
		})
		sliderRow("不透明度", &t.opacity, 1, 100, 1, "%.0f%%")
		grid2(func() {
			sliderRow("旋转", &t.rotation, -180, 180, 1, "%.0f°")
			sliderRow("描边宽度", &t.stroke, 0, 20, 1, "%.0f")
		})
		switchField(&t.shadow, "投影")
	})

	sectionCard("位置", func() {
		anchorSectionRow(styles(), t.position, func(position string) { t.position = position })
		sliderRow("边距", &t.margin, 0, 500, 1, "%.0f px")
		switchField(&t.tiled, "平铺重复")
		myui.Show(func() bool { _ = a.panelRev(); return t.tiled }, func() {
			revealBlock("watermark-tiled", func() {
				grid2(func() {
					sliderRow("横向间隔", &t.tileGapX, 16, 600, 1, "%.0f")
					sliderRow("纵向间隔", &t.tileGapY, 16, 600, 1, "%.0f")
				})
			})
		})
	})

	myui.Dynamic(func() {
		_ = a.itemsRevSig.Get()
		if qualityRelevant(a, "") {
			sectionCard("输出", func() {
				sliderRow("质量", &t.quality, 1, 100, 1, "%.0f")
			})
		}
	})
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

func anchorPicker(selected string, onSelect func(string)) {
	st := styles()
	names := []string{"左上", "上中", "右上", "左中", "居中", "右中", "左下", "下中", "右下"}
	selSig := myui.NewSignal(selected)
	notify := onScopeChanged()
	myui.Box().Style(s.Width(138), s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(5)).Children(func() {
		for index, pos := range engine.CropAnchors {
			position := pos
			labelName := names[index]
			button := myui.ButtonBase().Key(position).Style(
				s.Width(s.Fill),
				s.Height(32),
				s.Radius(st.RadiusControl),
				s.Cursor(s.CursorPointer),
				s.Align(s.Center),
				s.Justify(s.Center),
				motionAttr(springTapAttr),
				s.Pressed(s.Scale(0.96)),
				s.Dynamic(func() s.Attr {
					if selSig.Get() == position {
						return s.Of(
							myui.GradientFill(myui.LinearGradient{From: st.Brand, To: st.BrandGradientTo, Angle: 90}),
							s.Shadow(s.BoxShadow{X: 0, Y: 2, Blur: 6, Spread: 0, Color: st.BrandGlow}),
						)
					}
					return s.Of(
						s.Background(st.Recessed),
						s.BorderWidth(1),
						s.BorderColor(st.Divider),
						s.Hover(s.Background(st.CardHover), s.BorderColor(st.Brand)),
					)
				}),
			).Label(labelName).Tooltip(labelName).FocusRingColor(st.Brand)
			button.Children(func() {
				myui.Text(positionGlyph(position)).Style(
					s.FontSize(13),
					s.TextColor(func() s.Color {
						if selSig.Get() == position {
							return s.RGB(255, 255, 255)
						}
						return st.TextSub
					}),
				)
			})
			button.OnClick(func() {
				selSig.Set(position)
				if onSelect != nil {
					onSelect(position)
				}
				notify()
			})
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

func anchorSectionRow(st style, selected string, onSelect func(string)) {
	selSig := myui.NewSignal(selected)
	myui.Row().Style(s.Width(s.Fill), s.Gap(14), s.Align(s.Center)).Children(func() {
		anchorPicker(selected, func(pos string) {
			selSig.Set(pos)
			if onSelect != nil {
				onSelect(pos)
			}
		})
		myui.Column().Style(s.Grow(1), s.Gap(6), s.Align(s.Start)).Children(func() {
			myui.Text("对齐锚点").Style(s.FontSize(11.5), s.TextColor(st.TextDim))
			myui.DynamicOn(selSig.Get, func(pos string) {
				statusPill(anchorLabel(pos), st.Brand)
			})
		})
	})
}

// 在图内为旋转、描边和边距留出空间，使用与导出相同的字体度量。
func fitWatermarkText(req engine.WatermarkRequest, text string, w, h int) (int, int, bool) {
	margin := min(500, min(w, h)/24)
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	angle := float64(req.Rotation) * math.Pi / 180
	sn, cs := math.Abs(math.Sin(angle)), math.Abs(math.Cos(angle))
	fits := func(size int) bool {
		face, err := engine.FontFace(req.FontName, size, 72, req.Bold)
		if err != nil {
			return false
		}
		var widest float32
		for _, line := range lines {
			widest = max(widest, engine.MeasureText(line, face))
		}
		bw := float64(widest) + float64(req.StrokeWide*4+8)
		bh := float64(engine.MeasureHeight(face))*1.15*float64(len(lines)) + float64(req.StrokeWide*4+8)
		return bw*cs+bh*sn <= float64(w-2*margin) && bh*cs+bw*sn <= float64(h-2*margin)
	}
	lo, hi := 5, max(6, min(512, min(w, h)/10))
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if fits(mid) {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo, margin, lo >= 6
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
	}, func(ctx context.Context, index int, item batch.Item, out string) engine.Result {
		req := request
		req.InputPath, req.OutputPath = item.Path, out
		req.BatchIndex = index + 1
		req.Context = ctx
		return engine.Watermark(req)
	})
}

func (t *WatermarkTool) request() engine.WatermarkRequest {
	sizeMode := "px"
	if t.sizeMode == 1 {
		sizeMode = "percent"
	}
	aligns := []string{"left", "center", "right"}
	text := t.text
	logoPath := ""
	if t.wmType == 1 {
		text = ""
		logoPath = t.logoPath
	}
	return engine.WatermarkRequest{
		Text: text, FontName: t.fontName, SizeMode: sizeMode,
		FontSize: int(t.fontSize), Color: t.colorHex, Opacity: int(t.opacity),
		Rotation: int(t.rotation), Position: t.position, Margin: int(t.margin),
		Tiled: t.tiled, TileGapX: int(t.tileGapX), TileGapY: int(t.tileGapY),
		StrokeWide: int(t.stroke), StrokeColr: t.strokeHex, Shadow: t.shadow,
		Bold: t.bold, Align: aligns[t.align%len(aligns)],
		LogoPath: logoPath, LogoScalePct: t.logoScale,
		Quality: int(t.quality),
	}
}

// PaletteTool extracts colours.
type PaletteTool struct {
	name         string
	swatchHeight float64
	count        float64
	includeText  bool
	format       string
	initialised  bool
	liveJob      studioJob[engine.PaletteResult]
}

func (t *PaletteTool) ID() string         { return ToolPalette }
func (t *PaletteTool) Name() string       { return "色彩提取" }
func (t *PaletteTool) Icon() *icons.Glyph { return icons.Pipette() }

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

func (t *PaletteTool) Panel(a *App) {
	t.ensure()
	st := styles()
	cb := myui.Current().Clipboard()

	sectionCard("实时配色", func() {
		textField(&t.name, "色板名称，用于 CSS 和文件名（可选）")
		myui.Dynamic(func() {
			_ = a.previewRevSig.Get()
			_ = a.panelRev()
			_ = t.liveJob.changed()
			img := a.SourcePreview()
			if img == nil {
				myui.Text("未选择图片").Style(s.FontSize(11.5), s.TextColor(st.TextDim))
				return
			}
			a.previewMu.Lock()
			ver := a.previewVersion
			a.previewMu.Unlock()
			cnt := int(t.count)
			key := fmt.Sprintf("pal-%d-%d", ver, cnt)
			pr, busy, _ := t.liveJob.request(a, key, func(context.Context) (engine.PaletteResult, error) {
				return engine.ExtractColorsFromImage(img, cnt), nil
			})
			if busy && pr.ThemeColor == "" {
				myui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					loadingIcon(13, st.Brand)
					myui.Text("提取中…").Style(s.FontSize(11.5), s.TextColor(st.TextSub))
				})
				return
			}
			if pr.ThemeColor == "" {
				return
			}
			all := append([]string{pr.ThemeColor}, pr.Colors...)
			myui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(4, s.Fr(1))), s.Gap(6)).Children(func() {
				for idx, hexVal := range all {
					h := hexVal
					c := colorOf(h)
					fg := s.RGB(255, 255, 255)
					if int(c.R)*299+int(c.G)*587+int(c.B)*114 > 155000 {
						fg = s.RGB(20, 22, 26)
					}
					btn := myui.ButtonBase().Key(fmt.Sprintf("pal-swatch-%d-%s", idx, h)).Style(
						s.Width(s.Fill), s.Height(34), s.Radius(st.RadiusPill),
						s.Background(c), s.BorderWidth(1), s.BorderColor(st.Divider),
						s.Justify(s.Center), s.Align(s.Center), s.Cursor(s.CursorPointer),
						s.Hover(s.Scale(1.04), s.Shadow(s.BoxShadow{X: 0, Y: 3, Blur: 8, Spread: 0, Color: st.CardShadow})),
						motionPressedScale(0.94), motionAttr(springTapAttr),
					).Label("复制 " + h).Tooltip("点击复制，右键应用颜色").ContextMenu(func(m *myui.Menu) {
						m.Item("用作文字水印颜色").OnClick(func() {
							t := a.Tools[a.toolIndex(ToolWatermark)].(*WatermarkTool)
							t.ensure()
							t.color, t.colorHex, t.wmType = c, h, 0
							a.toolState.scheduleSave(a, t)
							a.openTool(a.toolIndex(ToolWatermark))
						})
						m.Item("用作截图背景").OnClick(func() {
							t := a.Tools[a.toolIndex(ToolScreenshot)].(*ScreenshotTool)
							t.ensure()
							t.bg1, t.bg1Hex, t.useGrad = c, h, false
							a.toolState.scheduleSave(a, t)
							a.openTool(a.toolIndex(ToolScreenshot))
						})
					}).OnClick(func() {
						cb.SetText(h)
						a.SetStatus("已复制 " + h)
					})
					btn.Children(func() {
						myui.Text(h).Style(s.FontSize(10), s.FontWeight(600), s.TextColor(fg), s.NoWrap(true))
					})
				}
			})
			myui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				compactGhostButton(st, "复制 HEX", icons.ClipboardCopy(), func() {
					cb.SetText(strings.Join(all, ", "))
					a.SetStatus("已复制全部 HEX 色值")
				})
				compactGhostButton(st, "复制 CSS", icons.Code(), func() {
					var sb strings.Builder
					sb.WriteString(":root {\n")
					prefix := t.palettePrefix()
					for i, h := range all {
						fmt.Fprintf(&sb, "  --%s-%d: %s;\n", prefix, i+1, h)
					}
					sb.WriteString("}")
					cb.SetText(sb.String())
					a.SetStatus("已复制 CSS 变量")
				})
			})
		})
	})

	sectionCard("导出色卡", func() {
		sliderRow("色块高度", &t.swatchHeight, 24, 600, 4, "%.0f px")
		sliderRow("色块数量", &t.count, 2, 16, 1, "%.0f 个")
		switchField(&t.includeText, "标注色值")
		opts := []string{"png", "jpg"}
		selected := max(0, indexOf(opts, t.format))
		segmentedOn(&selected, opts, func(i int) {
			if i >= 0 && i < len(opts) {
				t.format = opts[i]
			}
		})
	})
}

func (t *PaletteTool) palettePrefix() string {
	var prefix []rune
	for _, r := range strings.TrimSpace(t.name) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
			prefix = append(prefix, r)
		case len(prefix) > 0 && prefix[len(prefix)-1] != '-':
			prefix = append(prefix, '-')
		}
		if len(prefix) >= 32 {
			break
		}
	}
	if name := strings.TrimRight(string(prefix), "-"); name != "" {
		return name
	}
	return "color"
}

func (t *PaletteTool) PreviewCaption(a *App) string { return "色板" }

func (t *PaletteTool) Run(a *App) {
	t.ensure()
	prefix := ""
	if strings.TrimSpace(t.name) != "" {
		prefix = t.palettePrefix() + "-"
	}
	format, swatchHeight, includeText, count := t.format, t.swatchHeight, t.includeText, t.count
	a.runOutputBatch("取色", func(index int, item batch.Item) (string, engine.Result) {
		ext := extOf(format)
		out, skipped := a.outputPathWithPrefix(item, "palette", ext, index+1, prefix)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(ctx context.Context, index int, item batch.Item, out string) engine.Result {
		res, palette := engine.ExtractPalette(engine.PaletteRequest{
			Context:      ctx,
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
				a.setStudioPreview(ToolPalette, img)
			}
		}
		return res
	})
}

// PDFTool builds a PDF from the list or losslessly extracts embedded images from a PDF.
type PDFTool struct {
	mode        int // 0=图片转 PDF, 1=提取 PDF 图片
	extractPDF  string
	layout      string
	rows        float64
	cols        float64
	pageSize    string
	margin      float64
	title       string
	author      string
	orientation int
	fitMode     string
	password    string
	quality     float64
	initialised bool
}

var paperOptions = []string{"A4", "自适应", "A3", "A5", "Letter", "Legal", "B5", "B4", "Tabloid"}

func (t *PDFTool) ID() string         { return ToolPDF }
func (t *PDFTool) Name() string       { return "转 PDF" }
func (t *PDFTool) Icon() *icons.Glyph { return icons.FileText() }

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
	if t.quality == 0 {
		t.quality = 90
	}
}

func (t *PDFTool) Panel(a *App) {
	t.ensure()
	st := styles()
	sectionCard("模式", func() {
		segmented(&t.mode, []string{"图片转 PDF", "提取 PDF 图片"})
	})
	myui.Show(func() bool { _ = a.panelRev(); return t.mode == 1 }, func() {
		revealBlock("pdf-extract-card", func() {
			sectionCard("PDF 文档", func() {
				myui.Dynamic(func() {
					_ = a.panelRev()
					fileRowActions(st, "来源文件", pathLabel(t.extractPDF, "未选择"), []rowAction{
						{Label: "选择", Icon: icons.FolderOpen(), OnClick: func() {
							a.pickPDFInto(&t.extractPDF, func() { a.syncPanelControls(); a.bumpPanel() })
						}},
					})
				})
			})
		})
	})
	myui.Show(func() bool { _ = a.panelRev(); return t.mode == 0 }, func() {
		sectionCard("版式", func() {
			layouts := []string{"单页", "两栏", "2×2", "3×3", "自定义"}
			keys := []string{"single", "two", "2x2", "3x3", "custom"}
			selected := max(0, indexOf(keys, t.layout))
			segmentedOn(&selected, layouts, func(i int) {
				if i >= 0 && i < len(keys) {
					t.layout = keys[i]
				}
			})
			myui.Show(func() bool { _ = a.panelRev(); return t.layout == "custom" }, func() {
				revealBlock("pdf-custom-grid", func() {
					grid2(func() {
						myui.Column().Style(s.Gap(5)).Children(func() {
							label("行")
							numberField(&t.rows, 1, 10, 1, "2")
						})
						myui.Column().Style(s.Gap(5)).Children(func() {
							label("列")
							numberField(&t.cols, 1, 10, 1, "2")
						})
					})
				})
			})
			grid2(func() {
				myui.Column().Style(s.Gap(5)).Children(func() {
					label("纸张")
					selectField(&t.pageSize, paperOptions)
				})
				myui.Column().Style(s.Gap(5)).Children(func() {
					label("边距 (pt)")
					numberField(&t.margin, 0, 200, 4, "36")
				})
			})
			segmentedOn(&t.orientation, []string{"纵向", "横向"}, nil)
			fitKeys := []string{"contain", "cover"}
			sel := max(0, indexOf(fitKeys, t.fitMode))
			segmentedOn(&sel, []string{"完整显示", "裁切填满"}, func(i int) {
				if i >= 0 && i < len(fitKeys) {
					t.fitMode = fitKeys[i]
				}
			})
		})

		sectionCard("元数据与加密", func() {
			sliderRow("图片质量", &t.quality, 40, 100, 1, "%.0f")
			grid2(func() {
				myui.Column().Style(s.Gap(5)).Children(func() {
					label("标题")
					textField(&t.title, "可选")
				})
				myui.Column().Style(s.Gap(5)).Children(func() {
					label("作者")
					textField(&t.author, "可选")
				})
			})
			myui.Column().Style(s.Gap(5)).Children(func() {
				label("文档密码")
				pwSig := bindControlSignal(&t.password)
				notify := onScopeChanged()
				input := myui.TextInput(pwSig).Password(true).
					Placeholder("可选").Label("打开密码").
					Style(s.Width(s.Fill), s.Height(38), s.Padding(0, 12, 0, 12), s.Radius(styles().RadiusControl), s.FontSize(13), fieldStyleAttr(styles(), false)).
					FocusRing(false)
				input.OnChange(func() {
					t.password = pwSig.Peek()
					notify()
				})
			})
		})
	})
}

func (t *PDFTool) PreviewCaption(a *App) string {
	if t.mode == 1 {
		return "提取 PDF 图片"
	}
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
	if t.mode == 1 {
		pdfPath := strings.TrimSpace(t.extractPDF)
		if pdfPath == "" {
			a.SetStatus("先选择 PDF 文档")
			a.finishRun()
			return
		}
		a.SetRunning(true)
		cancel := a.beginWholeList()
		go func() {
			defer a.finishRun()
			base := strings.TrimSuffix(filepath.Base(pdfPath), filepath.Ext(pdfPath))
			outRoot := a.outputFolder()
			if outRoot == "" {
				outRoot = filepath.Dir(pdfPath)
			}
			outDir, skipped := a.reserveOutput(filepath.Join(outRoot, base+"_images"), a.Session.SettingsSnapshot())
			if skipped {
				a.SetStatus("提取已跳过：目标目录已存在")
				a.Invalidate()
				return
			}
			res := engine.ExtractPDFImagesContext(cancel, pdfPath, outDir)
			if a.endWholeList(cancel, nil, res) {
				return
			}
			if res.Success {
				a.SetStatus(res.Message)
				if len(res.Outputs) > 0 {
					a.rememberOutput(ToolPDF, res.Outputs...)
				} else {
					a.rememberOutput(ToolPDF, outDir)
				}
				a.SetProgress(100, a.StatusLine())
				if a.Session.SettingsSnapshot().OpenOutputOnComplete {
					a.openCompletedPath(outDir)
				}
			} else {
				a.SetStatus("提取失败：" + res.Error)
				a.SetProgress(0, a.StatusLine())
			}
			a.Invalidate()
		}()
		return
	}
	rows := a.Session.Snapshot()
	if len(rows) == 0 {
		a.SetStatus("先添加图片")
		a.finishRun()
		return
	}
	a.SetRunning(true)
	cancel := a.beginWholeList()
	rows = a.Session.Snapshot()
	// 裸 goroutine 同样要先把 t.* 快照成局部值，避免与 UI 线程并发读写产生数据竞争。
	layout, pageSize := t.layout, t.pageSize
	customRows, customCols := t.rows, t.cols
	margin, title, author := t.margin, t.title, t.author
	orientation, fitMode, password, quality := t.orientation, t.fitMode, t.password, int(t.quality)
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
			Quality:    quality,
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
	sourceFPS     float64
	videoMaxSide  float64
	startSec      float64
	endSec        float64
	volumeJob     studioJob[int64]
	videoCacheMu  sync.Mutex
	videoCache    engine.MP4Info
	videoCacheKey string
	timeline      gifTimelineState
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
	return t.dimensionsForLimit(path, a, t.videoMaxSide)
}
func (t *GIFTool) dimensionsForLimit(path string, a *App, limit float64) (width, height float64, maintain bool) {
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
			width = max(1, int(float64(width)*scale+0.5))
			height = max(1, int(float64(height)*scale+0.5))
		}
	}
	fps := t.sourceFPS
	if fps <= 0 {
		fps = 12
	}
	effDur := info.Duration
	if t.endSec > 0 && t.endSec < effDur {
		effDur = t.endSec
	}
	if t.startSec > 0 && t.startSec < effDur {
		effDur -= t.startSec
	}
	frames := int(effDur * fps)
	if frames <= 0 {
		frames = info.Frames
	}
	size := fmt.Sprintf("%d×%d · 约 %d 帧", width, height, frames)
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
	t.videoCacheMu.Lock()
	if key == t.videoCacheKey {
		cached := t.videoCache
		t.videoCacheMu.Unlock()
		return cached
	}
	t.videoCacheMu.Unlock()
	info, err := engine.ProbeMP4(path)
	t.videoCacheMu.Lock()
	t.videoCacheKey = key
	if err != nil {
		t.videoCache = engine.MP4Info{}
		t.videoCacheMu.Unlock()
		return engine.MP4Info{}
	}
	t.videoCache = info
	t.videoCacheMu.Unlock()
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
func (t *GIFTool) Name() string       { return "GIF 工具" }
func (t *GIFTool) Icon() *icons.Glyph { return icons.Film() }

var gifActions = []string{"视频转 GIF", "倒放", "往返", "变速", "压缩", "缩放", "多图合成", "导出帧"}
var gifActionKeys = []string{"video", "reverse", "boomerang", "change_speed", "compress", "resize", "create", "export_frames"}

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

func (t *GIFTool) Panel(a *App) {
	t.ensure()
	hasVideoFn := func() bool {
		_ = a.itemsRevSig.Get()
		return t.hasVideoInput(a)
	}
	if hasVideoFn() {
		t.action = 0
	}
	myui.Watch(hasVideoFn, func(isVideo, _ bool) {
		if isVideo && t.action != 0 {
			t.action = 0
			a.syncPanelControls()
		}
	})
	sectionCard("操作", func() {
		myui.DynamicOn(hasVideoFn, func(videoSource bool) {
			if !videoSource {
				choiceGrid(&t.action, gifActions, 3)
			} else {
				statusPill("视频转 GIF", styles().Brand)
			}
		})
		myui.Dynamic(func() {
			_ = a.panelRev()
			_ = a.itemsRevSig.Get()
			_ = a.previewPathSig.Get()
			actionKey := gifActionKeys[t.action]
			if t.hasVideoInput(a) {
				actionKey = "video"
			}
			switch actionKey {
			case "video":
				revealBlock("gif-video", func() {
					sliderRow("帧率", &t.sourceFPS, 5, 30, 1, "%.0f fps")
					sliderRow("最长边", &t.videoMaxSide, 160, 1280, 40, "%.0f px")
					numberPair("起始 (秒)", &t.startSec, 0, 3600, 0.5, "结束 (秒)", &t.endSec, 0, 3600, 0.5)
					info := t.videoInfo(a)
					if info.Frames > 0 {
						metricRow(styles(), "源视频",
							fmt.Sprintf("%d×%d · %d 帧 · %.1f 秒 · %s",
								info.Width, info.Height, info.Frames, info.Duration, info.Codec))
						if out := t.videoOutputSize(a); out != "" {
							metricRow(styles(), "输出", out)
							if !strings.Contains(out, "超出") {
								_ = t.volumeJob.changed()
								path := a.selectedPreviewPath()
								if !isVideoPath(path) {
									for _, row := range a.Session.Snapshot() {
										if isVideoPath(row.Path) {
											path = row.Path
											break
										}
									}
								}
								w, h, _ := t.videoDimensions(path, a)
								start, end, fps, q := t.startSec, t.endSec, int(t.sourceFPS), int(t.quality)
								t.videoCacheMu.Lock()
								key := fmt.Sprintf("%s/%g/%g/%g/%g/%d/%d", t.videoCacheKey, w, h, start, end, fps, q)
								t.videoCacheMu.Unlock()
								n, busy, err := t.volumeJob.request(a, key, func(ctx context.Context) (int64, error) {
									select {
									case <-ctx.Done():
										return 0, ctx.Err()
									case <-time.After(300 * time.Millisecond):
									}
									return engine.EstimateVideoGIFBytes(ctx, path, fps, int(w), int(h), q, start, end)
								})
								label := "正在估算…"
								if err != nil {
									label = "无法估算"
								} else if !busy {
									label = fmt.Sprintf("约 %.2f MB", float64(n)/(1<<20))
								}
								metricRow(styles(), "选区体积", label)
							}

						}
					}
				})
			case "create":
				revealBlock("gif-create", func() {
					sliderRow("帧率", &t.sourceFPS, 1, 30, 1, "%.0f fps")
					sliderRow("最长边", &t.videoMaxSide, 0, 2048, 8, "%.0f px")
					sliderRow("质量", &t.quality, 1, 100, 1, "%.0f")
				})
			case "change_speed":
				revealBlock("gif-speed", func() {
					sliderRow("倍速", &t.speed, 0.1, 5, 0.1, "%.1f×")
				})
			case "compress":
				revealBlock("gif-compress", func() {
					sliderRow("质量", &t.quality, 1, 100, 1, "%.0f")
				})
			case "resize":
				revealBlock("gif-resize", func() {
					grid2(func() {
						myui.Column().Style(s.Gap(5)).Children(func() {
							label("宽度")
							numberField(&t.width, 16, 4096, 16, "480")
						})
						myui.Column().Style(s.Gap(5)).Children(func() {
							label("高度")
							numberField(&t.height, 0, 4096, 16, "自动")
						})
					})
					switchField(&t.maintain, "锁定比例")
				})
			case "export_frames":
				revealBlock("gif-frames", func() {
					grid2(func() {
						myui.Column().Style(s.Gap(5)).Children(func() {
							label("起始帧")
							numberField(&t.frameStart, 0, 9999, 1, "0")
						})
						myui.Column().Style(s.Gap(5)).Children(func() {
							label("结束帧")
							numberField(&t.frameEnd, 0, 9999, 1, "末尾")
						})
					})
					myui.Show(func() bool {
						_ = a.panelRev()
						return t.frameEnd > 0 && t.frameEnd <= t.frameStart
					}, func() {
						warnAlert("结束帧必须大于起始帧")
					})
				})
			}
			// 导出帧 writes still PNGs, so neither the loop count nor the container applies.
			if actionKey != "export_frames" {
				myui.Column().Style(s.Gap(5)).Children(func() {
					label("循环次数")
					numberField(&t.loop, 0, 100, 1, "无限")
				})
			}
		})
	})

	myui.Show(func() bool {
		_ = a.panelRev()
		_ = a.itemsRevSig.Get()
		return t.hasVideoInput(a) || gifActionKeys[t.action] != "export_frames"
	}, func() {
		sectionCard("输出格式", func() {
			myui.DynamicOn(hasVideoFn, func(videoSource bool) {
				opts := capabilities.AnimationTargets()
				// 视频输入只能输出 GIF。
				if videoSource {
					opts = []string{"gif"}
					t.format = "gif"
				}
				labels := make([]string, len(opts))
				for i, target := range opts {
					labels[i] = strings.ToUpper(target)
				}
				selected := max(0, indexOf(opts, t.format))
				segmentedOn(&selected, labels, func(i int) {
					if i >= 0 && i < len(opts) {
						t.format = opts[i]
					}
				})
			})
		})
	})
}

func (t *GIFTool) PreviewCaption(a *App) string {
	t.ensure()
	return gifActions[t.action]
}

func (t *GIFTool) Run(a *App) {
	t.ensure()
	action := gifActionKeys[t.action]
	if t.hasVideoInput(a) {
		action = "video"
	}
	if action == "create" {
		rows := a.Session.Snapshot()
		if len(rows) < 2 {
			a.finishRun()
			a.SetStatus("多图合成动图至少需要 2 张图片")
			return
		}
		a.SetRunning(true)
		cancel := a.beginWholeList()
		format, quality, loop := t.format, int(t.quality), int(t.loop)
		fps, maxSide := int(t.sourceFPS), int(t.videoMaxSide)
		go func() {
			defer a.finishRun()
			paths := make([]string, len(rows))
			for i, r := range rows {
				paths[i] = r.Path
			}
			out, skipped := a.outputPathFor(rows[0], "animated", extOf(format), 1)
			if skipped {
				if !a.endWholeList(cancel, rows) {
					a.SetStatus("动图合成已跳过：目标文件已存在")
				}
				return
			}
			res := engine.CreateAnimationFromImages(cancel, paths, out, format, fps, maxSide, quality, loop)
			if a.endWholeList(cancel, rows, res) {
				return
			}
			if res.Success {
				a.SetStatus(res.Message)
				for i := range rows {
					a.Session.SetItemStatus(rows[i], "ok", "", res.OutputPath)
				}
				a.SetProgress(100, a.StatusLine())
			} else {
				a.SetStatus("动图合成失败：" + res.Error)
				for i := range rows {
					a.Session.SetItemStatus(rows[i], "failed", res.Error, "")
				}
			}
			a.Invalidate()
		}()
		return
	}
	if action == "export_frames" {
		fps := int(t.sourceFPS)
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
		}, func(ctx context.Context, index int, item batch.Item, dir string) engine.Result {
			return engine.RunGIF(engine.GIFRequest{
				Action:       "export_frames",
				InputPath:    item.Path,
				OutputDir:    dir,
				OutputFormat: "png",
				Context:      ctx,
				Quality:      95,
				SourceFPS:    fps,
				FrameStart:   int(frameStart),
				FrameEnd:     int(frameEnd),
			})
		})
		return
	}
	format, speed, quality := t.format, t.speed, t.quality
	if action == "video" {
		format = "gif"
	}
	width, height, maintain, loop := t.width, t.height, t.maintain, t.loop
	videoLimit := t.videoMaxSide
	sourceFPS := int(t.sourceFPS)
	startSec, endSec := t.startSec, t.endSec
	frameStart, frameEnd := int(t.frameStart), int(t.frameEnd)
	a.runOutputBatch("动图处理", func(index int, item batch.Item) (string, engine.Result) {
		ext := extOf(format)
		out, skipped := a.outputPathFor(item, action, ext, index+1)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(ctx context.Context, index int, item batch.Item, out string) engine.Result {
		w, h, keepAR := width, height, maintain
		if isVideoPath(item.Path) {
			w, h, keepAR = t.dimensionsForLimit(item.Path, a, videoLimit)
		}
		return engine.RunGIF(engine.GIFRequest{
			Action:       action,
			InputPath:    item.Path,
			OutputPath:   out,
			OutputFormat: format,
			SpeedFactor:  speed,
			Quality:      int(quality),
			Width:        int(w),
			Height:       int(h),
			MaintainAR:   keepAR,
			SourceFPS:    sourceFPS,
			StartSec:     startSec,
			Context:      ctx,
			EndSec:       endSec,
			FrameStart:   frameStart,
			FrameEnd:     frameEnd,
			Loop:         int(loop),
			ApplyLoop:    true,
		})
	})
}

// RichTextTool renders structured content to an image.
type RichTextTool struct {
	initialised bool
	inputMode   int // 0=表单, 1=Markdown 一键排版
	markdown    string
	width       float64
	padding     float64
	fontSize    float64
	lineHeight  float64
	theme       string
	fontName    string
	background  s.Color
	bgHex       string
	textColor   s.Color
	textHex     string
	headingCol  s.Color
	headingHex  string
	accentCol   s.Color
	accentHex   string
	heading     string
	body        string
	quote       string
	listItems   string
	imagePath   string
	imagePct    float64
	steps       *history.Stack[richTextParams]
}

func (t *RichTextTool) ID() string         { return ToolRichText }
func (t *RichTextTool) Name() string       { return "富文本制图" }
func (t *RichTextTool) Icon() *icons.Glyph { return icons.Type() }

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
	if t.background == (s.Color{}) {
		t.background = colorOf(t.bgHex)
	}
	if t.textHex == "" {
		t.textHex = "#1F2937"
	}
	if t.textColor == (s.Color{}) {
		t.textColor = colorOf(t.textHex)
	}
	if t.headingHex == "" {
		t.headingHex = "#111827"
	}
	if t.headingCol == (s.Color{}) {
		t.headingCol = colorOf(t.headingHex)
	}
	if t.accentHex == "" {
		t.accentHex = "#007AFF"
	}
	if t.accentCol == (s.Color{}) {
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
	if t.markdown == "" {
		t.markdown = "# 标题示例\n\n在这里输入正文内容，自动换行排版。\n\n> 支持引用、列表、分割线与代码块。\n\n- 要点一\n- 要点二\n\n---\n\n```\nhello world\n```"
	}
	if t.fontName == "" {
		t.fontName = defaultFontFamily()
	}
}

func (t *RichTextTool) Panel(a *App) {
	t.ensure()
	st := styles()
	if st.Dark && t.applyDarkDefault(true) {
		a.previewMu.Lock()
		if a.studioToolID == ToolRichText {
			a.studioOutput = nil
		}
		a.previewMu.Unlock()
	}
	sectionCard("内容", func() {
		segmented(&t.inputMode, []string{"表单", "Markdown"})
		myui.Show(func() bool { _ = a.panelRev(); return t.inputMode == 1 }, func() {
			revealBlock("rt-markdown", func() {
				myui.Column().Style(s.Gap(5)).Tooltip("支持 # 标题、> 引用、- 列表、--- 分割线、``` 代码块").Children(func() {
					label("Markdown 内容")
					multiLine(&t.markdown, 8, 16, "# 标题\n\n正文段落")
				})
			})
		})
		myui.Show(func() bool { _ = a.panelRev(); return t.inputMode == 0 }, func() {
			revealBlock("rt-form", func() {
				myui.Column().Style(s.Gap(5)).Children(func() {
					label("标题")
					textField(&t.heading, "标题")
				})
				myui.Column().Style(s.Gap(5)).Children(func() {
					label("正文")
					multiLine(&t.body, 3, 6, "")
				})
				myui.Column().Style(s.Gap(5)).Children(func() {
					label("引用")
					textField(&t.quote, "可选")
				})
				myui.Column().Style(s.Gap(5)).Children(func() {
					label("列表")
					multiLine(&t.listItems, 3, 6, "每行一项")
				})
			})
		})
		myui.Column().Style(s.Gap(5)).Children(func() {
			label("配图")
			myui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				myui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					textField(&t.imagePath, "可选")
				})
				a.ghostButton(st, "选择", icons.Image(), func() {
					a.pickImageInto(&t.imagePath, nil)
				})
			})
		})
		myui.Show(func() bool { _ = a.panelRev(); return t.imagePath != "" }, func() {
			sliderRow("配图宽度", &t.imagePct, 10, 100, 5, "%.0f%%")
		})
	})

	sectionCard("排版", func() {
		numberPair("画布宽度", &t.width, 200, 4000, 20, "内边距", &t.padding, 16, 400, 4)
		grid2(func() {
			labeledNumber("字号", &t.fontSize, 10, 120, 1, "18")
			sliderRow("行高", &t.lineHeight, 1.2, 2.5, 0.1, "%.1f")
		})
		labeledSelect("字体", &t.fontName, fontOptions())
	})

	sectionCard("配色", func() {
		themes := engine.RichTextThemes
		selected := max(0, indexOf(engine.RichTextThemeKeys, t.theme))
		segmentedOn(&selected, themes, func(i int) {
			if i >= 0 && i < len(engine.RichTextThemeKeys) && t.theme != engine.RichTextThemeKeys[i] {
				t.theme = engine.RichTextThemeKeys[i]
				t.applyRichTextTheme()
				a.syncPanelControls()
			}
		})
		grid2(func() {
			labeledColorFieldOn("背景", &t.background, func(_ s.Color, h string) { t.bgHex = h })
			labeledColorFieldOn("正文", &t.textColor, func(_ s.Color, h string) { t.textHex = h })
		})
		grid2(func() {
			labeledColorFieldOn("标题", &t.headingCol, func(_ s.Color, h string) { t.headingHex = h })
			labeledColorFieldOn("强调", &t.accentCol, func(_ s.Color, h string) { t.accentHex = h })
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
// applyDarkDefault switches the default white paper to the dark palette when
// the dark UI is active. It reports whether the palette changed.
func (t *RichTextTool) applyDarkDefault(dark bool) bool {
	if !dark || t.theme != "" || !strings.EqualFold(t.bgHex, "#FFFFFF") {
		return false
	}
	t.theme = "dark"
	t.applyRichTextTheme()
	return true
}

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
	var out []engine.RichTextBlock
	if t.inputMode == 1 {
		out = engine.ParseMarkdownBlocks(t.markdown)
	} else {
		out = []engine.RichTextBlock{{Type: "heading", Level: 1, Text: t.heading}}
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

type compressEstimate struct {
	preview image.Image
	path    string
	version uint64
	inSize  int64
	outSize int64
	outFmt  string
}

type CompressTool struct {
	format   int
	quality  float64
	lossless bool
	lossyPNG bool
	targetKB float64
	estJob   studioJob[compressEstimate]
}

var compressionFormats = []string{"auto", "jpg", "png", "webp", "avif", "smallest"}

func (t *CompressTool) ID() string         { return ToolCompress }
func (t *CompressTool) Name() string       { return "图片压缩" }
func (t *CompressTool) Icon() *icons.Glyph { return icons.Minimize2() }
func (t *CompressTool) ensure() {
	if t.quality == 0 {
		t.quality = 80
	}
	if t.format < 0 || t.format >= len(compressionFormats) {
		t.format = 0
	}
}

func (t *CompressTool) Panel(a *App) {
	t.ensure()
	sectionCard("压缩设置", func() {
		choiceGrid(&t.format, []string{"原格式", "JPG", "PNG", "WebP", "AVIF", "自动最小"}, 3)
		myui.Show(func() bool { _ = a.panelRev(); return t.format == 3 }, func() {
			revealBlock("compress-webp-lossless", func() {
				switchField(&t.lossless, "无损压缩")
			})
		})
		myui.Show(func() bool { _ = a.panelRev(); return t.format == 2 || t.format == 0 }, func() {
			revealBlock("compress-png-lossy", func() {
				switchField(&t.lossyPNG, "PNG 有损压缩")
			})
		})
		myui.Show(func() bool {
			_ = a.panelRev()
			_ = a.itemsRevSig.Get()
			return !(t.format == 2 && !t.lossyPNG) && !(t.format == 3 && t.lossless) && (t.format != 0 || t.lossyPNG || qualityRelevant(a, ""))
		}, func() {
			revealBlock("compress-quality", func() {
				sliderRow("质量", &t.quality, 1, 100, 1, "%.0f")
				labeledNumber("体积上限 (KB)", &t.targetKB, 0, 50000, 10, "不限")
				st := styles()
				presets := []struct {
					label string
					kb    float64
				}{{"不限", 0}, {"100 KB", 100}, {"200 KB", 200}, {"500 KB", 500}, {"1 MB", 1024}}
				myui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(5, s.Fr(1))), s.Gap(5)).Children(func() {
					for _, pr := range presets {
						entry := pr
						activeFn := func() bool {
							_ = a.panelRev()
							return t.targetKB == entry.kb
						}
						btn := myui.ButtonBase().Key("cmp-kb-"+entry.label).Style(
							s.Width(s.Fill), s.Height(26), s.Radius(st.RadiusPill),
							s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
							s.BorderWidth(1),
							s.Dynamic(func() s.Attr {
								if activeFn() {
									return s.Of(s.Background(st.BrandSoft), s.BorderColor(st.Brand))
								}
								return s.Of(s.Background(st.Recessed), s.BorderColor(st.Divider))
							}),
							motionPressedScale(0.95), motionAttr(springTapAttr),
						).Label("上限 " + entry.label).OnClick(func() {
							t.targetKB = entry.kb
							a.syncPanelControls()
							a.bumpPanel()
						})
						btn.Children(func() {
							myui.Text(entry.label).Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(func() s.Color {
								if activeFn() {
									return st.BrandText
								}
								return st.TextSub
							}), s.NoWrap(true))
						})
					}
				})
			})
		})
		myui.Dynamic(func() {
			_ = a.panelRev()
			_ = a.previewPathSig.Get()
			_ = a.itemsRevSig.Get()
			_ = t.estJob.changed()
			st := styles()
			path := a.selectedPreviewPath()
			if path == "" {
				rows := a.Session.Snapshot()
				if len(rows) > 0 {
					path = rows[0].Path
				}
			}
			if path == "" || engine.CompressionFormat(path, compressionFormats[t.format]) == "" {
				return
			}
			fmtName := compressionFormats[t.format]
			q := int(t.quality)
			lossless := t.format == 3 && t.lossless
			lossyPNG := t.lossyPNG
			targetKB := int(t.targetKB)
			if (fmtName == "png" && !lossyPNG) || (fmtName == "webp" && lossless) || (fmtName == "auto" && engine.CompressionFormat(path, "auto") == "png" && !lossyPNG) {
				targetKB = 0
			}
			a.previewMu.Lock()
			version := a.previewVersion
			a.previewMu.Unlock()
			key := fmt.Sprintf("est|%s|%s|%d|%t|%t|%d|%d", path, fmtName, q, lossless, lossyPNG, targetKB, version)
			est, busy, estimateErr := t.estJob.request(a, key, func(ctx context.Context) (compressEstimate, error) {
				// 220ms debounce so dragging quality sliders cancels cleanly without encoding intermediate ticks.
				select {
				case <-time.After(220 * time.Millisecond):
				case <-ctx.Done():
					return compressEstimate{}, ctx.Err()
				}
				preview, inSize, outSize, actualFmt, err := engine.CompressionPreview(ctx, engine.CompressRequest{
					InputPath: path,
					Format:    fmtName,
					Quality:   q,
					Lossless:  lossless,
					LossyPNG:  lossyPNG,
					TargetKB:  targetKB,
				})
				if err != nil {
					return compressEstimate{}, err
				}
				return compressEstimate{
					preview: preview, path: path, version: version,
					inSize:  inSize,
					outSize: outSize,
					outFmt:  strings.ToUpper(actualFmt),
				}, nil
			})
			if busy {
				myui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					loadingIcon(12, st.Brand)
					myui.Text("估算体积…").Style(s.FontSize(11), s.TextColor(st.TextDim))
				})
				return
			}
			if estimateErr != nil {
				warnAlert("无法估算体积 · " + estimateErr.Error())
				return
			}
			if est.inSize > 0 && est.outSize > 0 {
				summary := engine.FormatSizeChange(est.inSize, est.outSize)
				if fmtName == "smallest" && est.outFmt != "" {
					summary += " · " + est.outFmt
				}
				metricRow(st, "预计体积", summary)
				if targetKB > 0 && est.outSize > int64(targetKB)*1024 {
					warnAlert("预计超过体积上限，请降低画质或缩小尺寸")
				}
			}
		})
	})
}

func (t *CompressTool) PreviewCaption(a *App) string {
	isLosslessMode := (t.format == 2 && !t.lossyPNG) || (t.format == 3 && t.lossless) || (t.format == 0 && !t.lossyPNG && !qualityRelevant(a, ""))
	if isLosslessMode {
		return "无损压缩"
	}
	if t.targetKB > 0 {
		return fmt.Sprintf("上限 %.0f KB", t.targetKB)
	}
	if t.format == 5 {
		return fmt.Sprintf("自动最小 · q%.0f", t.quality)
	}
	return fmt.Sprintf("质量 %.0f", t.quality)
}

func (t *CompressTool) Run(a *App) {
	t.ensure()
	format, quality, lossless := compressionFormats[t.format], int(t.quality), t.format == 3 && t.lossless
	lossyPNG, targetKB := t.lossyPNG, int(t.targetKB)
	if (format == "png" && !lossyPNG) || (format == "webp" && lossless) {
		targetKB = 0
	}
	conflict := string(a.Session.SettingsSnapshot().ConflictStrategy)
	a.runOutputBatch("压缩", func(index int, item batch.Item) (string, engine.Result) {
		ext := engine.CompressionFormat(item.Path, format)
		if ext == "" {
			return "", engine.Fail("BAD_INPUT", "不支持的图片格式，请使用 JPG / PNG / WebP / AVIF")
		}
		if ext == "smallest" {
			ext = "webp"
		}
		out, skipped := a.outputPathFor(item, "compress", ext, index+1)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(ctx context.Context, _ int, item batch.Item, out string) engine.Result {
		effectiveTargetKB := targetKB
		if format == "auto" && engine.CompressionFormat(item.Path, "auto") == "png" && !lossyPNG {
			effectiveTargetKB = 0
		}
		return engine.Compress(engine.CompressRequest{
			Context:   ctx,
			InputPath: item.Path, OutputPath: out, Format: format, Quality: quality,
			Lossless: lossless, LossyPNG: lossyPNG, TargetKB: effectiveTargetKB,
			ConflictStrategy: conflict,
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
