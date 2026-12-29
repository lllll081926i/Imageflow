package ui

// tools_studio.go holds the pages the v2.0 plan adds: basic editing, the free
// layout canvas, annotation, screenshot decoration, grading, filters, comparison,
// analysis, pixel art, stickers and the optional AI upscaler.
//
// Each page follows the same shape as the original fourteen: a Panel that edits the
// page's own parameters, an optional PreviewPanel for a page that composes its own
// picture, and a Run that drives the engine through the shared batch runner. None of
// them invents a second preview path or a second output path.

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"

	"github.com/lllll081926i/imageflow-go/internal/batch"
	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/engine"
	"github.com/lllll081926i/imageflow-go/internal/history"
	"github.com/lllll081926i/imageflow-go/internal/output"
	"github.com/lllll081926i/imageflow-go/internal/settings"
	"github.com/lllll081926i/imageflow-go/internal/upscale"
)

// ---------------------------------------------------------------------------
// 基础编辑
// ---------------------------------------------------------------------------

// editSnapshot is one undoable step of the basic-edit page. Keeping the parameters
// in a comparable struct is what lets the page skip a duplicate push and lets the
// stack compare two steps cheaply.
type editSnapshot struct {
	Rotation  int
	FlipH     bool
	FlipV     bool
	Angle     float64
	AngleMode int
	CanvasW   float64
	CanvasH   float64
	Anchor    int
	BgHex     string
	Border    float64
	BorderHex string
	Radius    float64
	Shadow    bool
	Opacity   float64
	Blur      float64
	Sharpen   float64
	Grayscale bool
	Invert    bool
}

// EditTool is the 基础编辑 page.
type EditTool struct {
	rotation  int
	flipH     bool
	flipV     bool
	angle     float64
	angleMode int
	canvasW   float64
	canvasH   float64
	anchor    int
	bg        mygostyle.Color
	bgHex     string
	border    float64
	borderCol mygostyle.Color
	borderHex string
	radius    float64
	shadow    bool
	opacity   float64
	blur      float64
	sharpen   float64
	grayscale bool
	invert    bool
	format    int

	steps *history.Stack[editSnapshot]
	// initialised guards the defaults whose zero value is a real setting.
	initialised bool
}

func (t *EditTool) ID() string         { return ToolEdit }
func (t *EditTool) Name() string       { return "基础编辑" }
func (t *EditTool) Icon() *icons.Glyph { return icons.SlidersHorizontal() }

func (t *EditTool) ensure() {
	// The defaults come first: the history's baseline entry is the page's opening
	// state, so a default written after the baseline would be recorded as the user's
	// first edit and the page would open on "第 2 / 2 步" with 撤销 enabled.
	if !t.initialised {
		// Both values have a legitimate zero: 0% opacity and 0 px border are
		// choices. Writing the default whenever the field read zero made them
		// unreachable, so the default is seeded once.
		t.opacity = 100
		t.initialised = true
	}
	if t.bgHex == "" {
		t.bgHex = "#FFFFFF"
		t.bg = colorOf(t.bgHex)
	}
	if t.borderHex == "" {
		t.borderHex = "#E5E7EB"
		t.borderCol = colorOf(t.borderHex)
	}
	if t.steps == nil {
		t.steps = history.New[editSnapshot](40)
		t.steps.Reset(t.snapshot())
	}
}

// snapshot captures the current parameters.
func (t *EditTool) snapshot() editSnapshot {
	return editSnapshot{
		Rotation: t.rotation, FlipH: t.flipH, FlipV: t.flipV,
		Angle: t.angle, AngleMode: t.angleMode,
		CanvasW: t.canvasW, CanvasH: t.canvasH, Anchor: t.anchor, BgHex: t.bgHex,
		Border: t.border, BorderHex: t.borderHex, Radius: t.radius,
		Shadow: t.shadow, Opacity: t.opacity, Blur: t.blur, Sharpen: t.sharpen,
		Grayscale: t.grayscale, Invert: t.invert,
	}
}

// apply copies a snapshot back into the page.
func (t *EditTool) apply(s editSnapshot) {
	t.rotation, t.flipH, t.flipV = s.Rotation, s.FlipH, s.FlipV
	t.angle, t.angleMode = s.Angle, s.AngleMode
	t.canvasW, t.canvasH, t.anchor = s.CanvasW, s.CanvasH, s.Anchor
	t.bgHex, t.bg = s.BgHex, colorOf(s.BgHex)
	t.border, t.borderHex = s.Border, s.BorderHex
	t.borderCol = colorOf(s.BorderHex)
	t.radius, t.shadow, t.opacity = s.Radius, s.Shadow, s.Opacity
	t.blur, t.sharpen = s.Blur, s.Sharpen
	t.grayscale, t.invert = s.Grayscale, s.Invert
}

// record stores a step, but only when it differs from the current one: a frame
// that changed nothing must not grow the history.
func (t *EditTool) record() {
	t.ensure()
	t.steps.PushIfChanged(t.snapshot(), func(a, b editSnapshot) bool { return a == b })
}

func (t *EditTool) Panel(a *App) {
	t.ensure()
	st := styles()
	scope, restoreScope := ensurePanelScope(a)
	defer restoreScope()
	sectionCard("历史", func() {
		myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
			myui.Dynamic(func() {
				_ = a.panelRev()
				t.bgHex = hexOf(t.bg)
				t.borderHex = hexOf(t.borderCol)
				t.record()
				step, total := t.steps.Position()
				labelText := "尚未编辑"
				if total > 0 {
					labelText = fmt.Sprintf("第 %d / %d 步", step, total)
				}
				myui.Text(labelText).Style(mygostyle.FontSize(12), mygostyle.TextColor(st.TextSub))
				myui.Spacer().Style(mygostyle.Grow(1))
				a.ghostButtonState(st, "撤销", icons.Undo2(), !t.steps.CanUndo(), false, func() {
					if prev, ok := t.steps.Undo(); ok {
						t.apply(prev)
						a.syncPanelControls()
						a.bumpPanel()
						a.Invalidate()
					}
				})
				a.ghostButtonState(st, "重做", icons.Redo2(), !t.steps.CanRedo(), false, func() {
					if next, ok := t.steps.Redo(); ok {
						t.apply(next)
						a.syncPanelControls()
						a.bumpPanel()
						a.Invalidate()
					}
				})
				a.ghostButton(st, "复位", icons.RotateCcw(), func() {
					t.apply(editSnapshot{Opacity: 100, BgHex: "#FFFFFF", BorderHex: "#E5E7EB"})
					t.record()
					a.syncPanelControls()
					a.bumpPanel()
					a.Invalidate()
				})
			})
		})
	})

	sectionCard("旋转与翻转", func() {
		labels := []string{"0°", "90°", "180°", "270°"}
		clampRot := func(deg int) int {
			idx := deg / 90
			if idx < 0 || idx >= len(labels) {
				return 0
			}
			return idx
		}
		rotIdx := clampRot(t.rotation)
		if scope != nil {
			scope.addSyncer(func() {
				rotIdx = clampRot(t.rotation)
			})
		}
		segmentedOn(&rotIdx, labels, func(v int) {
			t.rotation = v * 90
		})
		grid2(func() {
			switchField(&t.flipH, "左右镜像")
			switchField(&t.flipV, "上下翻转")
		})
		sliderRow("任意角度", &t.angle, -180, 180, 1, "%.0f°")
		segmented(&t.angleMode, []string{"扩展画布", "裁去空白"})
	})

	sectionCard("画布", func() {
		myui.DynamicOn(func() bool { _ = a.panelRev(); return t.canvasW == 0 && t.canvasH == 0 }, func(original bool) {
			if original {
				metricRow(st, "画布", "原尺寸")
			}
		})
		numberPair("宽度 (px)", &t.canvasW, 0, 16000, 8, "高度 (px)", &t.canvasH, 0, 16000, 8)
		compactGhostButton(st, "恢复原尺寸", icons.RotateCcw(), func() { t.canvasW, t.canvasH = 0, 0; a.syncPanelControls(); a.toolState.scheduleSave(a, t) })
		labeledField("图片位置", func() {
			myui.DynamicOn(func() int { _ = a.panelRev(); return t.anchor }, func(anc int) {
				anchorSectionRow(st, anchorPosition(anc), func(position string) {
					t.anchor = indexOf(engine.CropAnchors, position)
					a.bumpPanel()
				})
			})
		})
		labeledColorFieldOn("空白填充色", &t.bg, func(_ mygostyle.Color, h string) { t.bgHex = h })
	})

	sectionCard("描边与圆角", func() {
		sliderRow("边框宽度", &t.border, 0, 200, 1, "%.0f px")
		myui.Show(func() bool { _ = a.panelRev(); return t.border > 0 }, func() {
			restore := beginControlScope(scope)
			defer restore()
			revealBlock("edit-border-color", func() {
				labeledColorFieldOn("边框颜色", &t.borderCol, func(_ mygostyle.Color, h string) { t.borderHex = h })
			})
		})
		sliderRow("圆角", &t.radius, 0, 50, 1, "%.0f%%")
		switchField(&t.shadow, "投影")
		sliderRow("不透明度", &t.opacity, 0, 100, 1, "%.0f%%")
	})

	sectionCard("基础调整", func() {
		sliderRow("模糊半径", &t.blur, 0, 32, 1, "%.0f px")
		sliderRow("锐化强度", &t.sharpen, 0, 100, 1, "%.0f")
		switchField(&t.grayscale, "灰度")
		switchField(&t.invert, "反相")
	})

	sectionCard("输出", func() {
		opts := []string{"png", "jpg", "webp"}
		segmented(&t.format, opts)
		myui.Show(func() bool { _ = a.panelRev(); return t.format == 1 }, func() {
			warnAlert("JPG 不支持透明，将填充背景色")
		})
	})
}

func (t *EditTool) PreviewCaption(a *App) string {
	parts := make([]string, 0, 4)
	if t.rotation != 0 {
		parts = append(parts, fmt.Sprintf("旋转 %d°", t.rotation))
	}
	if t.canvasW > 0 || t.canvasH > 0 {
		parts = append(parts, "改画布")
	}
	if t.radius > 0 {
		parts = append(parts, "圆角")
	}
	if len(parts) == 0 {
		return "原图"
	}
	return strings.Join(parts, " · ")
}

func (t *EditTool) request() engine.EditRequest {
	t.ensure()
	format := []string{"png", "jpg", "webp"}[t.format%3]
	angleModes := []string{"expand", "crop"}
	return engine.EditRequest{
		Rotation: t.rotation, FlipH: t.flipH, FlipV: t.flipV,
		Angle: t.angle, AngleMode: angleModes[t.angleMode%2],
		CanvasW: int(t.canvasW), CanvasH: int(t.canvasH),
		Anchor:     engine.CropAnchors[t.anchor%len(engine.CropAnchors)],
		Background: t.bgHex,
		Border:     int(t.border), BorderColor: t.borderHex, Radius: int(t.radius),
		Shadow: t.shadow, Opacity: int(t.opacity),
		Blur: int(t.blur), Sharpen: t.sharpen,
		Grayscale: t.grayscale, Invert: t.invert,
		OutputFormat: format,
	}
}

func (t *EditTool) Run(a *App) {
	req := t.request()
	format := req.OutputFormat
	a.runOutputBatch("基础编辑", func(index int, item batch.Item) (string, engine.Result) {
		out, skipped := a.outputPathFor(item, "edit", extOf(format), index+1)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(ctx context.Context, index int, item batch.Item, out string) engine.Result {
		one := req
		one.InputPath, one.OutputPath = item.Path, out
		one.Context = ctx
		return engine.BasicEdit(one)
	})
}

// ---------------------------------------------------------------------------
// 图片布局（自由画布）
// ---------------------------------------------------------------------------

// CollageStudioTool is the free-layer canvas page. It is a separate page from the
// batch collage: that one composes a template over many inputs, this one positions
// a few layers on one canvas.
type CollageStudioTool struct {
	width      float64
	height     float64
	preset     string
	bg         mygostyle.Color
	bgHex      string
	layers     []engine.CanvasLayer
	selected   int
	step       float64
	previewKey string
	preview    image.Image
	previewErr string
	busy       bool
	canvas     studioCanvasState
	projectJob studioJob[studioSnapshot]
}

func (t *CollageStudioTool) ID() string         { return ToolStudio }
func (t *CollageStudioTool) Name() string       { return "自由布局" }
func (t *CollageStudioTool) Icon() *icons.Glyph { return icons.Layers() }

func (t *CollageStudioTool) ensure() {
	if t.width == 0 {
		t.width = 1200
	}
	if t.height == 0 {
		t.height = 1200
	}
	if t.bgHex == "" {
		t.bgHex = "#FFFFFF"
		t.bg = colorOf(t.bgHex)
	}
	if t.step == 0 {
		t.step = 10
	}
	if t.selected >= len(t.layers) {
		t.selected = len(t.layers) - 1
	}
}

func (t *CollageStudioTool) Panel(a *App) {
	t.ensure()
	st := styles()
	scope := activeControlScope
	layersRev := myui.NewSignal(0)
	selectedSig := myui.NewSignal(t.selected)
	myui.Watch(func() int { _ = a.panelRev(); return t.selected }, func(i, _ int) { selectedSig.Set(i) })
	if t.canvas.histRev == nil {
		t.canvas.histRev = myui.NewSignal(uint64(0))
	}
	myui.Watch(t.canvas.histRev.Get, func(_, _ uint64) { layersRev.Set(layersRev.Peek() + 1) })
	var syncActiveLayer func()
	bumpLayers := func() {
		t.previewKey = ""
		selectedSig.Set(t.selected)
		layersRev.Set(layersRev.Peek() + 1)
		a.bumpPanel()
	}
	myui.Watch(func() int { return a.panelRev() }, func(_, _ int) {
		t.bgHex = hexOf(t.bg)
		t.previewKey = ""
		if syncActiveLayer != nil {
			syncActiveLayer()
		}
	})

	sectionCard("画布", func() {
		myui.Row().Style(mygostyle.Gap(6)).Children(func() {
			compactGhostButton(st, "打开工程", icons.FolderOpen(), func() { t.projectAction(a, false, bumpLayers) })
			compactGhostButton(st, "保存工程", icons.FileText(), func() { t.projectAction(a, true, bumpLayers) }).Tooltip("打包画布、图层和图片素材")
		})
		grid2(func() {
			myui.Column().Style(mygostyle.Gap(5)).Children(func() {
				label("宽度")
				numberField(&t.width, 64, 6000, 10, "1200")
			})
			myui.Column().Style(mygostyle.Gap(5)).Children(func() {
				label("高度")
				numberField(&t.height, 64, 6000, 10, "1200")
			})
		})
		labeledColorFieldOn("背景色", &t.bg, func(_ mygostyle.Color, h string) { t.bgHex = h })
		labels := make([]string, 0, len(engine.CanvasPresets)+1)
		keys := make([]string, 0, len(engine.CanvasPresets)+1)
		labels = append(labels, "自定义")
		keys = append(keys, "")
		for _, p := range engine.CanvasPresets {
			labels = append(labels, p.Label)
			keys = append(keys, p.Key)
		}
		idx := indexOf(keys, t.preset)
		choiceGridOn(&idx, labels, 3, func(chosen int) {
			if chosen > 0 && chosen < len(keys) && keys[chosen] != t.preset {
				t.preset = keys[chosen]
				t.applyPreset(keys[chosen])
				bumpLayers()
			} else if chosen == 0 {
				t.preset = ""
				t.previewKey = ""
			}
		})
	})

	sectionCard("图层", func() {
		myui.DynamicOn(layersRev.Get, func(int) {
			if len(t.layers) == 0 {
				myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(10), mygostyle.Radius(st.RadiusPill), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Background(st.Recessed), mygostyle.BorderWidth(1), mygostyle.BorderColor(st.DividerTop)).Children(func() {
					icons.View(icons.Layers()).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(st.TextDim))
					myui.Text("暂无图层").Style(mygostyle.FontSize(11.5), mygostyle.TextColor(st.TextSub))
				})
			}
			for i := range t.layers {
				index := i
				layer := &t.layers[i]
				row := myui.ButtonBase().Key(fmt.Sprintf("studio-layer-%d", i)).Style(
					mygostyle.Width(mygostyle.Fill),
					mygostyle.Height(34),
					mygostyle.Padding(0, 8, 0, 8),
					mygostyle.Radius(st.RadiusControl),
					mygostyle.Align(mygostyle.Center),
					mygostyle.Gap(8),
					mygostyle.Cursor(mygostyle.CursorPointer),
					motionAttr(springTapAttr),
					mygostyle.Pressed(mygostyle.Scale(0.985)),
					mygostyle.Dynamic(func() mygostyle.Attr {
						if selectedSig.Get() == index {
							return mygostyle.Of(
								mygostyle.Background(st.BrandSoft),
								mygostyle.BorderWidth(1),
								mygostyle.BorderColor(st.Brand),
							)
						}
						return mygostyle.Of(
							mygostyle.Background(st.Recessed),
							mygostyle.BorderWidth(1),
							mygostyle.BorderColor(st.DividerTop),
							mygostyle.Hover(
								mygostyle.Background(st.CardHover),
								mygostyle.BorderColor(st.Divider),
							),
						)
					}),
				).Label(layerLabel(*layer))
				row.Children(func() {
					myui.Dynamic(func() {
						_ = a.panelRev()
						fullName := layerLabel(*layer)
						icons.View(layerIcon(*layer)).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.NoShrink(true), mygostyle.TextColor(featureTint(a.Active, st)))
						myui.Text(fullName).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.FontSize(12), mygostyle.TextColor(st.Text), mygostyle.SingleLine(true)).Tooltip(fullName)
						if layer.Locked {
							icons.View(icons.Lock()).Style(mygostyle.Width(12), mygostyle.Height(12), mygostyle.NoShrink(true), mygostyle.TextColor(st.TextDim))
						}
						if !layer.Visible {
							icons.View(icons.EyeOff()).Style(mygostyle.Width(12), mygostyle.Height(12), mygostyle.NoShrink(true), mygostyle.TextColor(st.TextDim))
						}
					})
				})
				row.OnClick(func() {
					t.selected = index
					selectedSig.Set(index)
					a.bumpPanel()
				})
			}
		})
		myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Wrap(true), mygostyle.Gap(6)).Children(func() {
			a.ghostButton(st, "加图片", icons.ImagePlus(), func() {
				t.addLayer(engine.LayerImage)
				t.layers[t.selected].Path = a.selectedPreviewPath()
				bumpLayers()
			})
			a.ghostButton(st, "加文字", icons.Type(), func() {
				t.addLayer(engine.LayerText)
				bumpLayers()
			})
			a.ghostButton(st, "加形状", icons.Square(), func() {
				t.addLayer(engine.LayerShape)
				bumpLayers()
			})
		})
	})

	myui.Dynamic(func() {
		sel := selectedSig.Get()
		_ = layersRev.Get()
		if sel < 0 || sel >= len(t.layers) {
			syncActiveLayer = nil
			return
		}
		restore := beginControlScope(scope)
		defer restore()
		layer := &t.layers[sel]
		opacity := layer.Opacity * 100
		if opacity <= 0 {
			opacity = 100
		}
		radius := float64(layer.Radius)
		size := float64(layer.FontSize)
		stroke := float64(layer.StrokeWidth)
		textCol := colorOf(layer.Color)
		fillCol := colorOf(layer.Fill)
		strokeCol := colorOf(layer.Stroke)
		syncActiveLayer = func() {
			layer.Opacity = opacity / 100
			switch layer.Kind {
			case engine.LayerImage:
				layer.Radius = int(radius)
			case engine.LayerText:
				layer.FontSize = int(size)
				layer.Color = hexOf(textCol)
			case engine.LayerShape:
				layer.Fill = hexOf(fillCol)
				layer.StrokeWidth = int(stroke)
				layer.Stroke = hexOf(strokeCol)
			}
		}

		sectionCard("选中图层", func() {
			t.alignMenu(a, st, bumpLayers)
			grid2(func() {
				myui.Column().Style(mygostyle.Gap(5)).Children(func() {
					label("X")
					numberField(&layer.X, -6000, 6000, 1, "0")
				})
				myui.Column().Style(mygostyle.Gap(5)).Children(func() {
					label("Y")
					numberField(&layer.Y, -6000, 6000, 1, "0")
				})
			})
			grid2(func() {
				myui.Column().Style(mygostyle.Gap(5)).Children(func() {
					label("宽")
					numberField(&layer.W, 1, 6000, 1, "400")
				})
				myui.Column().Style(mygostyle.Gap(5)).Children(func() {
					label("高")
					numberField(&layer.H, 1, 6000, 1, "400")
				})
			})
			sliderRow("旋转", &layer.Rotation, -180, 180, 1, "%.0f°")
			sliderRowOn("不透明度", &opacity, 1, 100, 1, "%.0f%%", func(v float64) {
				layer.Opacity = v / 100
			})
			switchField(&layer.Locked, "锁定图层")
			switchField(&layer.Visible, "显示图层")
			switch layer.Kind {
			case engine.LayerImage:
				myui.Column().Style(mygostyle.Gap(5)).Children(func() {
					label("图片路径")
					myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
						myui.Box().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
							textField(&layer.Path, "选择一张图片")
						})
						a.ghostButton(st, "选择", icons.FolderOpen(), func() {
							a.pickImageInto(&layer.Path, func() {
								t.previewKey = ""
								a.syncPanelControls()
								a.bumpPanel()
							})
						})
					})
				})
				fits := []string{"cover", "contain", "stretch"}
				fitIdx := indexOf(fits, layer.Fit)
				segmentedOn(&fitIdx, []string{"裁切填满", "等比留白", "拉伸"}, func(v int) {
					layer.Fit = fits[v]
				})
				sliderRowOn("圆角", &radius, 0, 200, 1, "%.0f px", func(v float64) {
					layer.Radius = int(v)
				})
			case engine.LayerText:
				myui.Column().Style(mygostyle.Gap(5)).Children(func() {
					label("文字")
					multiLine(&layer.Text, 2, 5, "输入文字")
				})
				myui.Column().Style(mygostyle.Gap(5)).Children(func() {
					label("字体")
					selectField(&layer.Font, fontOptions())
				})
				sliderRowOn("字号", &size, 8, 200, 1, "%.0f", func(v float64) {
					layer.FontSize = int(v)
				})
				switchField(&layer.Bold, "加粗")
				myui.Column().Style(mygostyle.Gap(5)).Children(func() {
					label("颜色")
					colorFieldOn(&textCol, func(_ mygostyle.Color, h string) { layer.Color = h })
				})
				aligns := []string{"left", "center", "right"}
				alignIdx := indexOf(aligns, layer.Align)
				segmentedOn(&alignIdx, []string{"左对齐", "居中", "右对齐"}, func(v int) {
					layer.Align = aligns[v]
				})
			case engine.LayerShape:
				shapes := []string{engine.ShapeRect, engine.ShapeEllipse, engine.ShapeLine}
				shapeIdx := indexOf(shapes, layer.Shape)
				segmentedOn(&shapeIdx, []string{"矩形", "椭圆", "直线"}, func(v int) {
					layer.Shape = shapes[v]
				})
				myui.Column().Style(mygostyle.Gap(5)).Children(func() {
					label("填充")
					colorFieldOn(&fillCol, func(_ mygostyle.Color, h string) { layer.Fill = h })
				})
				sliderRowOn("描边宽度", &stroke, 0, 40, 1, "%.0f px", func(v float64) { layer.StrokeWidth = int(v) })
				myui.Show(func() bool { _ = a.panelRev(); return stroke > 0 }, func() {
					restore := beginControlScope(scope)
					defer restore()
					myui.Column().Style(mygostyle.Gap(5)).Children(func() {
						label("描边颜色")
						colorFieldOn(&strokeCol, func(_ mygostyle.Color, h string) { layer.Stroke = h })
					})
				})
			}
			myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Wrap(true), mygostyle.Gap(6)).Children(func() {
				a.ghostButtonState(st, "上移一层", icons.ArrowUp(), t.selected >= len(t.layers)-1, false, func() {
					t.moveLayer(t.selected, 1)
					bumpLayers()
				})
				a.ghostButtonState(st, "下移一层", icons.ArrowDown(), t.selected <= 0, false, func() {
					t.moveLayer(t.selected, -1)
					bumpLayers()
				})
				a.ghostButtonState(st, "删除", icons.Trash2(), t.selected < 0, false, func() {
					t.removeLayer(t.selected)
					bumpLayers()
				})
			})
		})
	})
	t.previewKey = ""
}

func (t *CollageStudioTool) PreviewCaption(a *App) string {
	return fmt.Sprintf("%d 个图层 · %d×%d", len(t.layers), int(t.width), int(t.height))
}

// request renders the current composition into t.preview.
func (t *CollageStudioTool) request(a *App) {
	a.requestStudioPreview(t)
}

func (t *CollageStudioTool) applyPreset(key string) {
	for _, p := range engine.CanvasPresets {
		if p.Key == key {
			t.layers = p.Build(int(t.width), int(t.height))
			t.selected = -1
			t.recordHistory()
			return
		}
	}
}

func (t *CollageStudioTool) addLayer(kind string) {
	t.ensure()
	layer := engine.CanvasLayer{
		Kind: kind, Visible: true, Opacity: 1,
		X: t.width / 4, Y: t.height / 4, W: t.width / 2, H: t.height / 2,
	}
	switch kind {
	case engine.LayerText:
		layer.Text = "输入文字"
		layer.FontSize = int(t.height / 16)
		layer.Font = defaultFontFamily()
		layer.Color = "#111827"
		layer.Align = "center"
		layer.H = layer.H / 3
	case engine.LayerShape:
		layer.Shape = engine.ShapeRect
		layer.Fill = "#007AFF"
	}
	t.layers = append(t.layers, layer)
	t.selected = len(t.layers) - 1
	t.recordHistory()
}

// moveLayer changes one layer's position in the stack, towards the front when
// direction is positive.
func (t *CollageStudioTool) moveLayer(index, direction int) {
	to := index + direction
	if index < 0 || index >= len(t.layers) || to < 0 || to >= len(t.layers) {
		return
	}
	t.layers[index], t.layers[to] = t.layers[to], t.layers[index]
	t.selected = to
	t.recordHistory()
}

func (t *CollageStudioTool) removeLayer(index int) {
	if index < 0 || index >= len(t.layers) {
		return
	}
	t.layers = append(t.layers[:index], t.layers[index+1:]...)
	t.selected = len(t.layers) - 1
	t.recordHistory()
}

// layerRadius is unused while the slider binds to a local copy; keep the helper out
// of the build until a caller needs it.

func layerLabel(layer engine.CanvasLayer) string {
	if strings.TrimSpace(layer.Name) != "" {
		return layer.Name
	}
	switch layer.Kind {
	case engine.LayerText:
		return "文字：" + truncate(layer.Text, 12)
	case engine.LayerShape:
		switch layer.Shape {
		case engine.ShapeRect:
			return "形状：矩形"
		case engine.ShapeEllipse:
			return "形状：椭圆"
		case engine.ShapeLine:
			return "形状：直线"
		}
		return "形状"
	}
	if layer.Path != "" {
		return filepath.Base(layer.Path)
	}
	return "图层"
}

func layerIcon(layer engine.CanvasLayer) *icons.Glyph {
	switch layer.Kind {
	case engine.LayerText:
		return icons.Type()
	case engine.LayerShape:
		return icons.Square()
	}
	return icons.Image()
}

func (t *CollageStudioTool) Run(a *App) {
	t.ensure()
	if len(t.layers) == 0 {
		a.finishRun()
		a.SetStatus("还没有图层")
		return
	}
	layers := append([]engine.CanvasLayer(nil), t.layers...)
	width, height, bg := int(t.width), int(t.height), t.bgHex
	if a.Session.Len() > 0 {
		a.runOutputBatch("布局", func(index int, row batch.Item) (string, engine.Result) {
			out, skipped := a.outputPathFor(row, "layout", "png", index+1)
			if skipped {
				return "", engine.Skip("目标已存在")
			}
			return out, engine.OK()
		}, func(ctx context.Context, _ int, _ batch.Item, out string) engine.Result {
			return engine.LayoutContext(ctx, engine.CanvasRequest{
				Width: width, Height: height, Background: bg, Layers: layers, OutputPath: out,
			})
		})
		return
	}
	if a.outputFolder() == "" {
		a.finishRun()
		a.SetStatus("先选择输出文件夹")
		return
	}
	cancel := a.beginWholeList()
	anchor := filepath.Join(a.outputFolder(), "layout.png")
	out, skipped := a.outputPathFor(batch.Item{Path: anchor}, "layout", "png", 1)
	if skipped {
		a.endWholeList(cancel, nil)
		a.finishRun()
		a.SetStatus("布局已跳过：目标文件已存在")
		return
	}
	go func() {
		defer a.finishRun()
		if cancel.Cancelled() {
			a.endWholeList(cancel, nil)
			return
		}
		res := engine.LayoutContext(cancel, engine.CanvasRequest{
			Width: width, Height: height, Background: bg, Layers: layers, OutputPath: out,
		})
		if a.endWholeList(cancel, nil, res) {
			return
		}
		a.reportWhole(res, ToolStudio)
		if res.Success && a.Session.SettingsSnapshot().OpenOutputOnComplete {
			a.openCompletedPath(res.OutputPath)
		}
	}()
}

// reportWhole records a single-file result that is not attached to one input row.
func (a *App) reportWhole(res engine.Result, toolID string) {
	if !res.Success {
		a.SetStatus("处理失败：" + res.Error)
		a.SetProgress(0, "")
		a.Invalidate()
		return
	}
	if res.Skipped {
		a.SetStatus("已跳过：" + res.Message)
		a.SetProgress(0, "")
		a.Invalidate()
		return
	}
	a.rememberOutput(toolID, res.OutputPath)
	a.SetStatus("已生成：" + filepath.Base(res.OutputPath))
	a.SetProgress(100, "")
	a.Invalidate()
}

// ---------------------------------------------------------------------------
// 图片标注
// ---------------------------------------------------------------------------

// AnnotateTool is the annotation page. It draws its own preview because the marks
// are placed on the picture, not on a form.
type AnnotateTool struct {
	tool            int
	color           mygostyle.Color
	colorHex        string
	width           float64
	text            string
	size            float64
	strength        float64
	fill            bool
	marks           []engine.AnnotateMark
	selected        int
	dragging        bool
	steps           *history.Stack[[]engine.AnnotateMark]
	canvasHandle    myui.Element
	canvasBitmap    *myui.Bitmap
	canvasBitmapSrc image.Image
	previewW        int
	previewH        int
	toolSig         *myui.Signal[int]
	marksSig        *myui.Signal[uint64]
	checked         map[string]bool
}

func (t *AnnotateTool) toolSignal() *myui.Signal[int] {
	if t.toolSig == nil {
		t.toolSig = myui.NewSignal(t.tool)
	}
	return t.toolSig
}

func (t *AnnotateTool) marksSignal() *myui.Signal[uint64] {
	if t.marksSig == nil {
		t.marksSig = myui.NewSignal(uint64(0))
	}
	return t.marksSig
}

func (t *AnnotateTool) bumpMarks(a *App) {
	t.checked = nil
	sig := t.marksSignal()
	sig.Set(sig.Peek() + 1)
	if a != nil {
		a.Invalidate()
	}
}

func (t *AnnotateTool) ID() string         { return ToolAnnotate }
func (t *AnnotateTool) Name() string       { return "图片标注" }
func (t *AnnotateTool) Icon() *icons.Glyph { return icons.PenTool() }

// `annotateTools` is the page's toolbar, in order.
//
// The icon is a function, not a value: a MyGo element or SVG is built per frame, so
// a table that cached one would hand a stale element to the next frame.
var annotateTools = []struct {
	Key   string
	Label string
	Icon  func() *icons.Glyph
}{
	{engine.AnnotateRect, "矩形", icons.Square},
	{engine.AnnotateEllipse, "圆形", icons.Circle},
	{engine.AnnotateArrow, "箭头", icons.MoveUpRight},
	{engine.AnnotateLine, "直线", icons.Minus},
	{engine.AnnotateFree, "画笔", icons.Pencil},
	{engine.AnnotateText, "文字", icons.Type},
	{engine.AnnotateNumber, "编号", icons.CircleDot},
	{engine.AnnotateHighlight, "高亮", icons.Highlighter},
	{engine.AnnotateMosaic, "马赛克", icons.Grid3X3},
	{engine.AnnotateBlur, "模糊", icons.Droplets},
	{engine.AnnotateCover, "安全遮盖", icons.EyeOff},
}

func (t *AnnotateTool) ensure() {
	if t.colorHex == "" {
		t.colorHex = "#EF4444"
		t.color = colorOf(t.colorHex)
	}
	if t.width == 0 {
		t.width = 4
	}
	if t.size == 0 {
		t.size = 48
	}
	if t.strength == 0 {
		t.strength = 12
	}
	if t.steps == nil {
		t.steps = history.New[[]engine.AnnotateMark](50)
		t.steps.Reset(nil)
	}
}

// marksEqual compares two mark lists by value. A history step stores the whole list,
// which is small: an annotation is four numbers and a label, not a picture.
func marksEqual(a, b []engine.AnnotateMark) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Kind != b[i].Kind || a[i].X1 != b[i].X1 || a[i].Y1 != b[i].Y1 ||
			a[i].X2 != b[i].X2 || a[i].Y2 != b[i].Y2 || a[i].Text != b[i].Text ||
			a[i].Color != b[i].Color || a[i].Width != b[i].Width ||
			a[i].Size != b[i].Size || a[i].Strength != b[i].Strength || a[i].Fill != b[i].Fill {
			return false
		}
		if len(a[i].Points) != len(b[i].Points) {
			return false
		}
		for j := range a[i].Points {
			if a[i].Points[j] != b[i].Points[j] {
				return false
			}
		}
	}
	return true
}

// record stores the current mark list as one history step.
func (t *AnnotateTool) record() {
	snapshot := make([]engine.AnnotateMark, len(t.marks))
	copy(snapshot, t.marks)
	t.steps.PushIfChanged(snapshot, marksEqual)
}

func (t *AnnotateTool) Panel(a *App) {
	t.ensure()
	st := styles()
	scope := activeControlScope
	toolSig := t.toolSignal()
	myui.Watch(func() int { return a.panelRev() }, func(_, _ int) {
		if toolSig.Peek() != t.tool {
			toolSig.Set(t.tool)
		}
	})
	marksSig := t.marksSignal()
	myui.Dynamic(func() {
		_ = marksSig.Get()
		_ = a.previewRevSig.Get()
		_ = a.itemsRevSig.Get()
		_ = a.panelRev()
		if len(t.marks) == 0 || a.Session.Len() < 2 {
			return
		}
		sensitive := false
		for _, mark := range t.marks {
			if mark.Kind == engine.AnnotateCover || mark.Kind == engine.AnnotateMosaic || mark.Kind == engine.AnnotateBlur {
				sensitive = true
			}
		}
		if !sensitive {
			return
		}
		items := a.Session.Snapshot()
		count := 0
		for _, it := range items {
			if t.checked[it.Path] {
				count++
			}
		}
		path := a.selectedPreviewPath()
		sectionCard("逐张检查遮盖", func() {
			metricRow(st, "已检查", fmt.Sprintf("%d / %d", count, len(items)))
			myui.Text("整批按相同相对位置遮盖。位置不同时，请仅导出当前图。").Style(mygostyle.FontSize(12), mygostyle.TextColor(st.TextSub))
			if count != len(items) {
				compactGhostButton(st, "确认并看下一张", icons.CircleCheck(), func() {
					if t.checked == nil {
						t.checked = map[string]bool{}
					}
					t.checked[path] = true
					for _, it := range items {
						if !t.checked[it.Path] {
							a.selectPreview(it.Path)
							break
						}
					}
					a.bumpPanel()
				}).Disabled(func() bool {
					_ = a.previewRevSig.Get()
					a.previewMu.Lock()
					defer a.previewMu.Unlock()
					return a.previewLoading || a.studioPreviewBusy || a.studioPreviewError != "" || a.lastPreview == nil
				})
			}
		})
	})
	sectionCard("工具", func() {
		myui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Columns(mygostyle.Repeat(4, mygostyle.Fr(1))), mygostyle.Gap(6)).Children(func() {
			for i, tool := range annotateTools {
				index := i
				entry := tool
				btn := myui.ButtonBase().Key("annotate-tool-"+entry.Key).Style(
					mygostyle.Width(mygostyle.Fill),
					mygostyle.Height(46),
					mygostyle.Radius(st.RadiusControl),
					mygostyle.Justify(mygostyle.Center),
					mygostyle.Align(mygostyle.Center),
					mygostyle.Gap(2),
					mygostyle.Cursor(mygostyle.CursorPointer),
					motionAttr(springTapAttr),
					mygostyle.Pressed(mygostyle.Scale(0.96)),
					mygostyle.Dynamic(func() mygostyle.Attr {
						if toolSig.Get() == index {
							return mygostyle.Of(
								mygostyle.Background(st.BrandSoft),
								mygostyle.BorderWidth(1),
								mygostyle.BorderColor(st.Brand),
							)
						}
						return mygostyle.Of(
							mygostyle.Background(st.Recessed),
							mygostyle.BorderWidth(1),
							mygostyle.BorderColor(st.Divider),
							mygostyle.Hover(
								mygostyle.Background(st.CardHover),
								mygostyle.BorderColor(st.Brand),
							),
						)
					}),
				).Label(entry.Label)
				textStyle := mygostyle.Dynamic(func() mygostyle.Attr {
					if toolSig.Get() == index {
						return mygostyle.TextColor(st.Brand)
					}
					return mygostyle.Of(
						mygostyle.TextColor(st.TextSub),
						mygostyle.Hover(mygostyle.TextColor(st.Text)),
					)
				})
				btn.Children(func() {
					icons.View(entry.Icon()).Style(mygostyle.Width(15), mygostyle.Height(15), textStyle)
					myui.Text(entry.Label).Style(mygostyle.FontSize(10), mygostyle.FontWeight(500), mygostyle.NoWrap(true), textStyle)
				})
				btn.OnClick(func() {
					t.tool = index
					toolSig.Set(index)
					a.bumpPanel()
				})
			}
		})
		myui.Show(func() bool {
			kind := annotateTools[toolSig.Get()%len(annotateTools)].Key
			return kind == engine.AnnotateMosaic || kind == engine.AnnotateBlur
		}, func() {
			warnAlert("隐私遮挡请使用「安全遮盖」")
		})
	})

	sectionCard("样式", func() {
		myui.Column().Style(mygostyle.Gap(5)).Children(func() {
			label("颜色")
			colorField(&t.color)
		})
		myui.Watch(func() int { return a.panelRev() }, func(_, _ int) {
			t.colorHex = hexOf(t.color)
		})
		myui.DynamicOn(toolSig.Get, func(toolIdx int) {
			restore := beginControlScope(scope)
			defer restore()
			kind := annotateTools[toolIdx%len(annotateTools)].Key
			if kind != engine.AnnotateMosaic && kind != engine.AnnotateBlur {
				sliderRow("线宽", &t.width, 1, 40, 1, "%.0f px")
			}
			if kind == engine.AnnotateText || kind == engine.AnnotateNumber {
				myui.Column().Style(mygostyle.Gap(5)).Children(func() {
					label("文字")
					textField(&t.text, "标注内容")
				})
				sliderRow("字号", &t.size, 10, 200, 1, "%.0f")
			}
			if kind == engine.AnnotateMosaic || kind == engine.AnnotateBlur {
				sliderRow("强度", &t.strength, 2, 64, 1, "%.0f")
			}
			if kind == engine.AnnotateRect || kind == engine.AnnotateEllipse {
				switchField(&t.fill, "填充")
			}
		})
	})

	sectionCard("标注列表", func() {
		myui.DynamicOn(marksSig.Get, func(uint64) {
			if len(t.marks) == 0 {
				myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(10), mygostyle.Radius(st.RadiusPill), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Background(st.Recessed), mygostyle.BorderWidth(1), mygostyle.BorderColor(st.DividerTop)).Children(func() {
					icons.View(icons.PenTool()).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(st.TextDim))
					myui.Text("暂无标注").Style(mygostyle.FontSize(11.5), mygostyle.TextColor(st.TextSub))
				})
			}
			for i, m := range t.marks {
				index := i
				mark := m
				row := myui.ButtonBase().Key(fmt.Sprintf("annotate-mark-%d", i)).Style(
					mygostyle.Width(mygostyle.Fill),
					mygostyle.Height(30),
					mygostyle.Padding(0, 8, 0, 8),
					mygostyle.Radius(st.RadiusPill),
					mygostyle.Align(mygostyle.Center),
					mygostyle.Gap(6),
					mygostyle.Cursor(mygostyle.CursorPointer),
					motionAttr(springTapAttr),
					mygostyle.Dynamic(func() mygostyle.Attr {
						if t.selected == index {
							return mygostyle.Of(
								mygostyle.Background(st.BrandSoft),
								mygostyle.BorderWidth(1),
								mygostyle.BorderColor(st.Brand),
							)
						}
						return mygostyle.Of(
							mygostyle.Hover(mygostyle.Background(st.CardHover)),
						)
					}),
				).Label(mark.Kind)
				row.Children(func() {
					myui.Textf("%d. %s", index+1, annotateKindLabel(mark.Kind)).
						Style(mygostyle.FontSize(11.5), mygostyle.TextColor(st.Text), mygostyle.SingleLine(true))
					myui.Spacer().Style(mygostyle.Grow(1))
					if engine.IsIrreversible(mark.Kind) {
						statusPill("不可逆", st.Success)
					}
				})
				row.OnClick(func() {
					t.selected = index
					marksSig.Set(marksSig.Peek() + 1)
				})
			}
			myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Wrap(true), mygostyle.Gap(6)).Children(func() {
				a.ghostButtonState(st, "删除选中", icons.Trash2(), t.selected < 0 || t.selected >= len(t.marks), false, func() {
					if t.selected >= 0 && t.selected < len(t.marks) {
						t.marks = append(t.marks[:t.selected], t.marks[t.selected+1:]...)
						t.selected = -1
						t.record()
						t.bumpMarks(a)
					}
				})
				a.ghostButtonState(st, "清空", icons.Eraser(), len(t.marks) == 0, false, func() {
					t.marks = nil
					t.selected = -1
					t.record()
					t.bumpMarks(a)
				})
				a.ghostButtonState(st, "撤销", icons.Undo2(), !t.steps.CanUndo(), false, func() {
					if prev, ok := t.steps.Undo(); ok {
						t.marks = append([]engine.AnnotateMark(nil), prev...)
						t.selected = len(t.marks) - 1
						t.bumpMarks(a)
					}
				})
				a.ghostButtonState(st, "重做", icons.Redo2(), !t.steps.CanRedo(), false, func() {
					if next, ok := t.steps.Redo(); ok {
						t.marks = append([]engine.AnnotateMark(nil), next...)
						t.selected = len(t.marks) - 1
						t.bumpMarks(a)
					}
				})
			})
		})
	})
}

// annotateKindLabel names an annotation kind. One label table serves the collage
// page's four mark types and the annotation toolbar's eleven, so the same mark never
// reads differently in two places.
func annotateKindLabel(kind string) string {
	switch kind {
	case "text":
		return "文字"
	case "arrow":
		return "箭头"
	case "rect":
		return "矩形"
	case "ellipse":
		return "椭圆"
	}
	for _, tool := range annotateTools {
		if tool.Key == kind {
			return tool.Label
		}
	}
	return kind
}

func (t *AnnotateTool) PreviewCaption(a *App) string {
	return fmt.Sprintf("%d 个标注", len(t.marks))
}

// PreviewPanel draws the picture with the marks and takes pointer input to place
// new ones.
func (t *AnnotateTool) PreviewPanel(a *App) {
	t.ensure()
	a.ensureSignals()
	st := styles()
	toolSig := t.toolSignal()
	hasImg := func() bool {
		_ = a.previewRevSig.Get()
		return a.Preview() != nil
	}
	myui.Show(hasImg, func() {
		box := myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Padding(12), mygostyle.Gap(8), mygostyle.Radius(st.RadiusPanel), mygostyle.MinHeight(0), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(st.Section), mygostyle.BorderWidth(1), mygostyle.BorderColor(st.DividerTop)).Label("标注预览区")
		box.Children(func() {
			myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Gap(6)).Children(func() {
				icons.View(icons.PenTool()).Style(mygostyle.Width(13), mygostyle.Height(13), mygostyle.TextColor(st.TextDim))
				myui.Text(func() string {
					return annotateKindLabel(annotateTools[toolSig.Get()%len(annotateTools)].Key)
				}).Style(mygostyle.FontSize(11), mygostyle.TextColor(st.TextSub))
				myui.Spacer().Style(mygostyle.Grow(1))
				myui.Text(func() string {
					_ = a.previewRevSig.Get()
					img := a.Preview()
					if img == nil {
						return ""
					}
					return fmt.Sprintf("%d × %d", img.Bounds().Dx(), img.Bounds().Dy())
				}).Style(mygostyle.FontSize(11), mygostyle.TextColor(st.TextDim))
			})
			myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.Overflow(mygostyle.Clip), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center)).Children(func() {
				// 永久挂载画布：拖动标注时不因 previewRev 拆毁重建，保证 pointer capture 与零重复 Bitmap 分配。
				canvas := myui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.MinWidth(0), mygostyle.MinHeight(0), mygostyle.Radius(st.RadiusControl), mygostyle.Background(st.Shell), mygostyle.BorderWidth(1), mygostyle.BorderColor(st.Divider), mygostyle.Overflow(mygostyle.Clip), mygostyle.Cursor(mygostyle.CursorCrosshair)).Focusable().FocusRingColor(st.Brand).FocusRingOffset(2).
					Label("标注画布").Ref(&t.canvasHandle)
				canvas.Draw(func(p *myui.Painter, r myui.Rect) {
					drawCheckerboard(p, r, st.Dark)
				})
				canvas.OnPointer(func(ev myui.PointerEvent) {
					img := a.Preview()
					if img != nil && t.pointer(a, ev, img) {
						t.bumpMarks(a)
					}
				})
				canvas.Children(func() {
					myui.Dynamic(func() {
						_ = a.previewRevSig.Get()
						img := a.Preview()
						if img == nil {
							return
						}
						if img != t.canvasBitmapSrc {
							if t.canvasBitmap != nil {
								t.canvasBitmap.Update(img)
							} else {
								t.canvasBitmap = myui.NewBitmap(img)
							}
							t.canvasBitmapSrc = img
						}
						myui.Image(t.canvasBitmap).Fit(myui.Contain).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
					})
				})
			})
		})
	})
}

// pointer places and sizes marks in source-pixel coordinates.
func (t *AnnotateTool) pointer(a *App, ev myui.PointerEvent, img image.Image) bool {
	bounds := t.canvasHandle.Bounds()
	if bounds.W <= 0 || bounds.H <= 0 {
		return false
	}
	rect := previewFitRect(myui.Rect{X: 0, Y: 0, W: bounds.W, H: bounds.H},
		img.Bounds().Dx(), img.Bounds().Dy())
	toSource := func(x, y float32) (float64, float64) {
		if rect.W <= 0 || rect.H <= 0 {
			return 0, 0
		}
		return clampFloat64(float64((x-rect.X)/rect.W), 0, 1) * float64(img.Bounds().Dx()),
			clampFloat64(float64((y-rect.Y)/rect.H), 0, 1) * float64(img.Bounds().Dy())
	}
	kind := annotateTools[t.tool%len(annotateTools)].Key
	switch ev.Kind {
	case myui.PointerPress:
		if ev.Button != 0 || ev.X < rect.X || ev.X > rect.X+rect.W || ev.Y < rect.Y || ev.Y > rect.Y+rect.H {
			return false
		}
		if t.previewW != img.Bounds().Dx() || t.previewH != img.Bounds().Dy() {
			t.marks = scaleAnnotateMarks(t.marks, t.previewW, t.previewH, img.Bounds().Dx(), img.Bounds().Dy())
		}
		t.previewW, t.previewH = img.Bounds().Dx(), img.Bounds().Dy()
		x, y := toSource(ev.X, ev.Y)
		mark := engine.AnnotateMark{
			Kind: kind, X1: x, Y1: y, X2: x, Y2: y,
			Color: t.colorHex, Width: int(t.width), Size: int(t.size),
			Text: t.text, Fill: t.fill, Strength: int(t.strength),
		}
		if kind == engine.AnnotateFree {
			mark.Points = []engine.AnnotatePoint{{X: x, Y: y}}
		}
		if kind == engine.AnnotateNumber && mark.Text == "" {
			numCount := 0
			for _, m := range t.marks {
				if m.Kind == engine.AnnotateNumber {
					numCount++
				}
			}
			mark.Text = fmt.Sprint(numCount + 1)
		}
		t.marks = append(t.marks, mark)
		t.selected = len(t.marks) - 1
		t.dragging = true
		return true
	case myui.PointerMove:
		if !t.dragging || len(t.marks) == 0 {
			return false
		}
		x, y := toSource(ev.X, ev.Y)
		last := &t.marks[len(t.marks)-1]
		if last.Kind == engine.AnnotateFree {
			last.Points = append(last.Points, engine.AnnotatePoint{X: x, Y: y})
		} else {
			last.X2, last.Y2 = x, y
		}
		return true
	case myui.PointerRelease, myui.PointerCancel:
		if !t.dragging {
			return false
		}
		t.dragging = false
		// A click without a drag gets a default size, so a stamp or a text label
		// appears where the user pressed instead of being invisible.
		if len(t.marks) > 0 {
			last := &t.marks[len(t.marks)-1]
			if last.Kind != engine.AnnotateFree && last.Kind != engine.AnnotateText && last.Kind != engine.AnnotateNumber {
				if math.Abs(last.X2-last.X1) < 4 && math.Abs(last.Y2-last.Y1) < 4 {
					last.X2 = math.Min(float64(img.Bounds().Dx()), last.X1+float64(img.Bounds().Dx())/6)
					last.Y2 = math.Min(float64(img.Bounds().Dy()), last.Y1+float64(img.Bounds().Dy())/8)
				}
			}
		}
		t.record()
		a.Invalidate()
		return true
	}
	return false
}

func scaleAnnotateMarks(marks []engine.AnnotateMark, prevW, prevH, origW, origH int) []engine.AnnotateMark {
	if prevW <= 0 || prevH <= 0 || origW <= 0 || origH <= 0 || (prevW == origW && prevH == origH) {
		return marks
	}
	sx := float64(origW) / float64(prevW)
	sy := float64(origH) / float64(prevH)
	sAvg := (sx + sy) * 0.5
	out := make([]engine.AnnotateMark, len(marks))
	for i, m := range marks {
		m.X1 *= sx
		m.Y1 *= sy
		m.X2 *= sx
		m.Y2 *= sy
		if m.Width > 0 {
			m.Width = max(1, int(math.Round(float64(m.Width)*sAvg)))
		}
		if m.Size > 0 {
			m.Size = max(8, int(math.Round(float64(m.Size)*sAvg)))
		}
		if m.Strength > 0 {
			m.Strength = max(2, int(math.Round(float64(m.Strength)*sAvg)))
		}
		if len(m.Points) > 0 {
			pts := make([]engine.AnnotatePoint, len(m.Points))
			for j, pt := range m.Points {
				pts[j] = engine.AnnotatePoint{X: pt.X * sx, Y: pt.Y * sy}
			}
			m.Points = pts
		}
		out[i] = m
	}
	return out
}

func (t *AnnotateTool) Run(a *App) {
	t.ensure()
	marks := append([]engine.AnnotateMark(nil), t.marks...)
	prevW, prevH := t.previewW, t.previewH
	if prevW <= 0 || prevH <= 0 {
		if p := a.Preview(); p != nil {
			prevW, prevH = p.Bounds().Dx(), p.Bounds().Dy()
		}
	}
	a.runOutputBatch("标注", func(index int, item batch.Item) (string, engine.Result) {
		ext := strings.TrimPrefix(strings.ToLower(itemPathExt(item.Path)), ".")
		if ext == "" {
			ext = "png"
		}
		out, skipped := a.outputPathFor(item, "annotate", ext, index+1)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(ctx context.Context, index int, item batch.Item, out string) engine.Result {
		itemW, itemH := item.Width, item.Height
		if itemW <= 0 || itemH <= 0 {
			if pw, ph, _, perr := codec.Probe(item.Path); perr == nil {
				itemW, itemH = pw, ph
			}
		}
		scaled := scaleAnnotateMarks(marks, prevW, prevH, itemW, itemH)
		return engine.Annotate(engine.AnnotateRequest{
			InputPath: item.Path, OutputPath: out, Marks: scaled, StripMetadata: true,
			Context: ctx,
		})
	})
}

// ---------------------------------------------------------------------------
// 截图美化
// ---------------------------------------------------------------------------

// ScreenshotTool decorates a screenshot with a frame.
type ScreenshotTool struct {
	initialised   bool
	padding       float64
	radius        float64
	frameRadius   float64
	shadow        float64
	shadowOpacity float64
	border        float64
	borderHex     string
	bg1           mygostyle.Color
	bg1Hex        string
	bg2           mygostyle.Color
	bg2Hex        string
	useGrad       bool
	gradient      float64
	windowStyle   int
	windowTitle   string
	aspect        int
	format        int
	steps         *history.Stack[screenshotSnapshot]
}

var screenshotWindowStyles = []struct {
	Label string
	Key   string
}{
	{"无顶栏", ""},
	{"macOS 亮", "macos"},
	{"macOS 暗", "macos_dark"},
	{"浏览器", "browser"},
}

var screenshotGradPresets = []struct {
	Label    string
	From, To string
	Angle    float64
}{
	{"霜白", "#F5F5F7", "#E5E7EB", 135},
	{"日落", "#FF7E5F", "#FEB47B", 135},
	{"极光", "#38BDF8", "#818CF8", 135},
	{"紫韵", "#8B5CF6", "#EC4899", 135},
	{"海洋", "#0EA5E9", "#14B8A6", 135},
	{"曜石", "#1F2937", "#111827", 135},
	{"桃粉", "#FB7185", "#FBBF24", 135},
	{"薄荷", "#34D399", "#3B82F6", 135},
}

func (t *ScreenshotTool) ID() string         { return ToolScreenshot }
func (t *ScreenshotTool) Name() string       { return "截图美化" }
func (t *ScreenshotTool) Icon() *icons.Glyph { return icons.MonitorSmartphone() }

var screenshotAspects = []struct {
	Label string
	W, H  float64
}{{"自动", 0, 0}, {"1:1", 1, 1}, {"4:3", 4, 3}, {"16:9", 16, 9}, {"9:16", 9, 16}, {"3:2", 3, 2}}

func (t *ScreenshotTool) ensure() {
	if !t.initialised {
		t.padding = 72
		t.radius = 18
		t.shadowOpacity = 22
		t.gradient = 135
		t.initialised = true
	}
	if t.shadowOpacity <= 0 {
		t.shadowOpacity = 22
	}
	if t.bg1Hex == "" {
		t.bg1Hex = "#F5F5F7"
		t.bg1 = colorOf(t.bg1Hex)
	}
	if t.bg2Hex == "" {
		t.bg2Hex = "#E5E7EB"
		t.bg2 = colorOf(t.bg2Hex)
	}
	if t.borderHex == "" {
		t.borderHex = "#E5E7EB"
	}
}

func (t *ScreenshotTool) Panel(a *App) {
	t.ensure()
	scope := activeControlScope
	borderCol := colorOf(t.borderHex)
	myui.Watch(func() int { return a.panelRev() }, func(_, _ int) {
		t.bg1Hex = hexOf(t.bg1)
		t.bg2Hex = hexOf(t.bg2)
		t.borderHex = hexOf(borderCol)
	})
	sectionCard("窗口装饰", func() {
		winLabels := make([]string, len(screenshotWindowStyles))
		for i, w := range screenshotWindowStyles {
			winLabels[i] = w.Label
		}
		segmented(&t.windowStyle, winLabels)
		myui.Show(func() bool { _ = a.panelRev(); return t.windowStyle > 0 }, func() {
			restore := beginControlScope(scope)
			defer restore()
			revealBlock("screenshot-win-title", func() {
				labeledText("窗口标题", &t.windowTitle, "可选")
			})
		})
	})

	sectionCard("画布", func() {
		sliderRow("留白", &t.padding, 0, 400, 4, "%.0f px")
		sliderRow("图片圆角", &t.radius, 0, 120, 1, "%.0f px")
		sliderRow("外框圆角", &t.frameRadius, 0, 120, 1, "%.0f px")
		labels := make([]string, 0, len(screenshotAspects))
		for _, aspect := range screenshotAspects {
			labels = append(labels, aspect.Label)
		}
		choiceGrid(&t.aspect, labels, 3)
	})

	sectionCard("背景", func() {
		st := styles()
		myui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Columns(mygostyle.Repeat(4, mygostyle.Fr(1))), mygostyle.Gap(6)).Children(func() {
			for _, preset := range screenshotGradPresets {
				p := preset
				btn := myui.ButtonBase().Key("ss-grad-"+p.Label).Style(
					mygostyle.Width(mygostyle.Fill),
					mygostyle.Height(30),
					mygostyle.Radius(st.RadiusPill),
					mygostyle.Align(mygostyle.Center),
					mygostyle.Justify(mygostyle.Center),
					mygostyle.Cursor(mygostyle.CursorPointer),
					myui.GradientFill(myui.LinearGradient{From: colorOf(p.From), To: colorOf(p.To), Angle: float32(p.Angle), Oklab: true}),
					mygostyle.BorderWidth(1),
					mygostyle.BorderColor(st.Divider),
					motionPressedScale(0.95),
					motionAttr(springTapAttr),
				).Label(p.Label).OnClick(func() {
					t.useGrad = true
					t.bg1Hex, t.bg2Hex = p.From, p.To
					t.bg1, t.bg2 = colorOf(p.From), colorOf(p.To)
					t.gradient = p.Angle
					a.syncPanelControls()
					a.bumpPanel()
				})
				btn.Children(func() {
					fg := mygostyle.RGB(255, 255, 255)
					if p.Label == "霜白" {
						fg = mygostyle.RGB(31, 41, 55)
					}
					myui.Text(p.Label).Style(mygostyle.FontSize(10.5), mygostyle.FontWeight(600), mygostyle.TextColor(fg))
				})
			}
		})
		switchField(&t.useGrad, "使用渐变")
		labeledColorFieldOn("起始色", &t.bg1, func(_ mygostyle.Color, h string) { t.bg1Hex = h })
		myui.Show(func() bool { _ = a.panelRev(); return t.useGrad }, func() {
			restore := beginControlScope(scope)
			defer restore()
			revealBlock("screenshot-grad", func() {
				labeledColorFieldOn("结束色", &t.bg2, func(_ mygostyle.Color, h string) { t.bg2Hex = h })
				sliderRow("渐变角度", &t.gradient, 0, 360, 5, "%.0f°")
			})
		})
	})

	sectionCard("高级设置", func() {
		detail := myui.NewSignal(false)
		compactGhostButton(styles(), "阴影与描边", icons.ChevronDown(), func() { detail.Set(!detail.Peek()) })
		myui.Show(detail.Get, func() {
			defer beginControlScope(scope)()
			sliderRow("阴影扩散", &t.shadow, 0, 80, 1, "%.0f px")
			myui.Show(func() bool { _ = a.panelRev(); return t.shadow > 0 }, func() {
				restore := beginControlScope(scope)
				defer restore()
				revealBlock("screenshot-shadow-op", func() {
					sliderRow("阴影浓度", &t.shadowOpacity, 5, 70, 1, "%.0f%%")
				})
			})

			sliderRow("描边宽度", &t.border, 0, 20, 1, "%.0f px")
			myui.Show(func() bool { _ = a.panelRev(); return t.border > 0 }, func() {
				restore := beginControlScope(scope)
				defer restore()
				revealBlock("screenshot-border-color", func() {
					labeledColorFieldOn("颜色", &borderCol, func(_ mygostyle.Color, h string) { t.borderHex = h })
				})
			})
		})
	})

	sectionCard("输出", func() {
		segmented(&t.format, []string{"png", "jpg", "webp"})
	})
}

func (t *ScreenshotTool) PreviewCaption(a *App) string {
	return fmt.Sprintf("留白 %.0f px · 圆角 %.0f px", t.padding, t.radius)
}

func (t *ScreenshotTool) request() engine.ScreenshotRequest {
	t.ensure()
	aspect := screenshotAspects[t.aspect%len(screenshotAspects)]
	win := screenshotWindowStyles[t.windowStyle%len(screenshotWindowStyles)].Key
	req := engine.ScreenshotRequest{
		Padding: int(t.padding), Radius: int(t.radius), FrameRadius: int(t.frameRadius),
		ShadowDistance: int(t.shadow), ShadowOpacity: t.shadowOpacity / 100.0,
		BorderWidth: int(t.border), BorderColor: t.borderHex,
		Background: t.bg1Hex, GradientAngle: t.gradient,
		AspectW: aspect.W, AspectH: aspect.H,
		WindowStyle: win, WindowTitle: t.windowTitle,
	}
	if t.useGrad {
		req.BackgroundTo = t.bg2Hex
	}
	return req
}

func (t *ScreenshotTool) Run(a *App) {
	req := t.request()
	format := []string{"png", "jpg", "webp"}[t.format%3]
	a.runOutputBatch("截图美化", func(index int, item batch.Item) (string, engine.Result) {
		out, skipped := a.outputPathFor(item, "screenshot", extOf(format), index+1)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(ctx context.Context, index int, item batch.Item, out string) engine.Result {
		one := req
		one.InputPath, one.OutputPath = item.Path, out
		one.Context = ctx
		return engine.Screenshot(one)
	})
}

// ---------------------------------------------------------------------------
// 专业调色
// ---------------------------------------------------------------------------

// GradeTool is the professional grading page.
type GradeTool struct {
	lutJob        studioJob[*engine.LUT3D]
	initialised   bool
	appliedPreset int
	preset        int
	exposure      float64
	brightness    float64
	contrast      float64
	highlights    float64
	shadows       float64
	whites        float64
	blacks        float64
	saturation    float64
	vibrance      float64
	temperature   float64
	tint          float64
	inputBlack    float64
	inputGamma    float64
	inputWhite    float64
	curveMiddle   float64
	curveLowY     float64
	curveHighY    float64
	lutPath       string
	lutStrength   float64
	lut           *engine.LUT3D
	lutErr        string
	format        int
	steps         *history.Stack[engine.GradeParams]
}

func (t *GradeTool) ID() string         { return ToolGrade }
func (t *GradeTool) Name() string       { return "专业调色" }
func (t *GradeTool) Icon() *icons.Glyph { return icons.Wand2() }

func (t *GradeTool) ensure() {
	if !t.initialised {
		t.inputWhite = 255
		t.inputGamma = 1
		t.curveMiddle = 128
		t.curveLowY = 0
		t.curveHighY = 255
		t.lutStrength = 100
		t.initialised = true
	}
	if t.steps == nil {
		t.steps = history.New[engine.GradeParams](60)
		t.steps.Reset(t.params())
	}
}

// params assembles the engine parameter set from the panel fields.
func (t *GradeTool) params() engine.GradeParams {
	t.ensure()
	p := engine.GradeParams{
		Exposure: t.exposure, Brightness: t.brightness, Contrast: t.contrast,
		Highlights: t.highlights, Shadows: t.shadows, Whites: t.whites, Blacks: t.blacks,
		Saturation: t.saturation, Vibrance: t.vibrance,
		Temperature: t.temperature, Tint: t.tint,
		InputBlack: t.inputBlack, InputGamma: t.inputGamma, InputWhite: t.inputWhite,
	}
	if t.curveMiddle != 128 || t.curveLowY != 0 || t.curveHighY != 255 {
		p.Curve = engine.Curve{Points: []engine.CurvePoint{
			{X: 0, Y: t.curveLowY}, {X: 128, Y: t.curveMiddle}, {X: 255, Y: t.curveHighY},
		}}
	}
	if t.lut != nil {
		p.LUT, p.LUTStrength = t.lut, t.lutStrength
	}
	return p
}

func (t *GradeTool) Panel(a *App) {
	t.ensure()
	st := styles()
	scope := activeControlScope
	lutRev := myui.NewSignal(0)
	sectionCard("预设", func() {
		labels := make([]string, 0, len(engine.GradePresets))
		for _, p := range engine.GradePresets {
			labels = append(labels, p.Label)
		}
		choiceGridOn(&t.preset, labels, 4, func(chosen int) {
			if chosen != t.appliedPreset && chosen >= 0 && chosen < len(engine.GradePresets) {
				t.appliedPreset = chosen
				t.applyPreset(engine.GradePresets[chosen].Params)
				a.syncPanelControls()
			}
		})
	})

	sectionCard("曝光与对比", func() {
		sliderRow("曝光", &t.exposure, -3, 3, 0.05, "%.2f")
		sliderRow("亮度", &t.brightness, -100, 100, 1, "%.0f")
		sliderRow("对比度", &t.contrast, -100, 100, 1, "%.0f")
	})

	sectionCard("明暗区域", func() {
		sliderRow("高光", &t.highlights, -100, 100, 1, "%.0f")
		sliderRow("阴影", &t.shadows, -100, 100, 1, "%.0f")
		sliderRow("白色", &t.whites, -100, 100, 1, "%.0f")
		sliderRow("黑色", &t.blacks, -100, 100, 1, "%.0f")
	})

	sectionCard("颜色", func() {
		sliderRow("饱和度", &t.saturation, -100, 100, 1, "%.0f")
		sliderRow("自然饱和度", &t.vibrance, -100, 100, 1, "%.0f")
		sliderRow("色温", &t.temperature, -100, 100, 1, "%.0f")
		sliderRow("色调", &t.tint, -100, 100, 1, "%.0f")
	})

	sectionCard("色阶与曲线", func() {
		sliderRow("输入黑点", &t.inputBlack, 0, 200, 1, "%.0f")
		sliderRow("输入 Gamma", &t.inputGamma, 0.2, 3, 0.05, "%.2f")
		sliderRow("输入白点", &t.inputWhite, 60, 255, 1, "%.0f")
		sliderRow("曲线中点", &t.curveMiddle, 0, 255, 1, "%.0f")
	})

	sectionCard("LUT", func() {
		myui.Dynamic(func() {
			_ = lutRev.Get()
			_ = t.lutJob.changed()
			restore := beginControlScope(scope)
			defer restore()
			lutLabel := "未导入 .cube 文件"
			lutTint := st.TextDim
			if strings.TrimSpace(t.lutPath) != "" {
				lutLabel = truncate(filepath.Base(t.lutPath), 22)
				lutTint = st.TextSub
			}
			myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				myui.Text(lutLabel).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.FontSize(11.5), mygostyle.TextColor(lutTint), mygostyle.SingleLine(true)).Tooltip(t.lutPath)
				a.ghostButton(st, "导入 .cube", icons.Upload(), func() {
					a.pickLUT(&t.lutPath, func() {
						t.lut = nil
						t.lutErr = ""
						lutRev.Set(lutRev.Peek() + 1)
						a.bumpPanel()
						a.Invalidate()
					})
				})
				if t.lutPath != "" {
					a.ghostButton(st, "清除", icons.Eraser(), func() {
						t.lutPath = ""
						t.lut = nil
						t.lutErr = ""
						lutRev.Set(lutRev.Peek() + 1)
						a.bumpPanel()
					})
				}
			})
			if t.lutPath != "" {
				path := t.lutPath
				lut, busy, err := t.lutJob.request(a, path, func(context.Context) (*engine.LUT3D, error) { return engine.LoadLUT(path) })
				if busy {
					myui.Text("正在读取 LUT").Style(mygostyle.FontSize(11), mygostyle.TextColor(st.TextDim))
				} else {
					t.lut, t.lutErr = lut, ""
					if err != nil {
						t.lutErr = err.Error()
					}
				}
			}
			if t.lutErr != "" {
				warnAlert(t.lutErr)
			}
			if t.lut != nil {
				myui.Textf("%d³ 表 · %s", t.lut.Size, t.lut.Title).
					Style(mygostyle.Width(mygostyle.Fill), mygostyle.FontSize(10.5), mygostyle.TextColor(st.TextDim), mygostyle.SingleLine(true)).
					Tooltip(t.lut.Title)
				sliderRow("强度", &t.lutStrength, 0, 100, 1, "%.0f%%")
			}
		})
	})

	sectionCard("历史", func() {
		myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
			myui.Dynamic(func() {
				_ = a.panelRev()
				t.steps.PushIfChanged(t.params(), gradeParamsEqual)
				step, total := t.steps.Position()
				myui.Textf("第 %d / %d 步", step, total).Style(mygostyle.FontSize(12), mygostyle.TextColor(st.TextSub))
				myui.Spacer().Style(mygostyle.Grow(1))
				a.ghostButtonState(st, "撤销", icons.Undo2(), !t.steps.CanUndo(), false, func() {
					if prev, ok := t.steps.Undo(); ok {
						t.applyParams(prev)
						a.syncPanelControls()
						a.bumpPanel()
						a.Invalidate()
					}
				})
				a.ghostButtonState(st, "重做", icons.Redo2(), !t.steps.CanRedo(), false, func() {
					if next, ok := t.steps.Redo(); ok {
						t.applyParams(next)
						a.syncPanelControls()
						a.bumpPanel()
						a.Invalidate()
					}
				})
				a.ghostButton(st, "自动调色", icons.Sparkles(), func() {
					if img := a.SourcePreview(); img != nil {
						t.preset = 0
						t.appliedPreset = -1
						t.applyParams(engine.AutoGradeParams(img))
						a.syncPanelControls()
						a.bumpPanel()
						a.Invalidate()
					}
				})
				a.ghostButton(st, "复位", icons.RotateCcw(), func() {
					t.preset = 0
					t.appliedPreset = -1
					t.applyParams(engine.GradeParams{})
					a.syncPanelControls()
					a.bumpPanel()
					a.Invalidate()
				})
			})
		})
	})

	sectionCard("输出", func() {
		segmented(&t.format, []string{"png", "jpg", "webp"})
	})
}

// applyPreset copies a built-in look into the editable fields.
func (t *GradeTool) applyPreset(p engine.GradeParams) {
	t.applyParams(p)
}

// applyParams copies a parameter set into the panel fields.
func (t *GradeTool) applyParams(p engine.GradeParams) {
	t.exposure, t.brightness, t.contrast = p.Exposure, p.Brightness, p.Contrast
	t.highlights, t.shadows = p.Highlights, p.Shadows
	t.whites, t.blacks = p.Whites, p.Blacks
	t.saturation, t.vibrance = p.Saturation, p.Vibrance
	t.temperature, t.tint = p.Temperature, p.Tint
	t.inputBlack, t.inputGamma, t.inputWhite = p.InputBlack, p.InputGamma, p.InputWhite
	if p.InputGamma == 0 {
		t.inputGamma = 1
	}
	if p.InputWhite == 0 {
		t.inputWhite = 255
	}
	t.curveLowY = 0
	t.curveMiddle = 128
	t.curveHighY = 255
	for _, pt := range p.Curve.Points {
		switch pt.X {
		case 0:
			t.curveLowY = pt.Y
		case 128:
			t.curveMiddle = pt.Y
		case 255:
			t.curveHighY = pt.Y
		}
	}
}

// gradeParamsEqual compares two parameter sets. The LUT is compared by identity,
// which is right: two parameters that reference the same table grade the same.
func gradeParamsEqual(a, b engine.GradeParams) bool {
	if a.Exposure != b.Exposure || a.Brightness != b.Brightness || a.Contrast != b.Contrast ||
		a.Highlights != b.Highlights || a.Shadows != b.Shadows ||
		a.Whites != b.Whites || a.Blacks != b.Blacks ||
		a.Saturation != b.Saturation || a.Vibrance != b.Vibrance ||
		a.Temperature != b.Temperature || a.Tint != b.Tint ||
		a.InputBlack != b.InputBlack || a.InputGamma != b.InputGamma || a.InputWhite != b.InputWhite {
		return false
	}
	if (a.LUT == nil) != (b.LUT == nil) || a.LUTStrength != b.LUTStrength {
		return false
	}
	if len(a.Curve.Points) != len(b.Curve.Points) {
		return false
	}
	for i := range a.Curve.Points {
		if a.Curve.Points[i] != b.Curve.Points[i] {
			return false
		}
	}
	return true
}

func (t *GradeTool) PreviewCaption(a *App) string {
	name := engine.GradePresets[t.clampPreset()].Label
	if !t.params().Identity() {
		name = "已调整"
	}
	return name
}

func (t *GradeTool) clampPreset() int {
	if t.preset < 0 || t.preset >= len(engine.GradePresets) {
		return 0
	}
	return t.preset
}

func (t *GradeTool) Run(a *App) {
	t.ensure()
	params := t.params()
	format := []string{"png", "jpg", "webp"}[t.format%3]
	a.runOutputBatch("调色", func(index int, item batch.Item) (string, engine.Result) {
		out, skipped := a.outputPathFor(item, "grade", extOf(format), index+1)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(ctx context.Context, index int, item batch.Item, out string) engine.Result {
		opened, err := openSRGBContext(ctx, item.Path)
		if err != nil {
			if ctx.Err() != nil {
				return engine.Fail("CANCELLED", "已取消")
			}
			return engine.Fail("READ_FAILED", err.Error())
		}
		localParams := params
		localParams.Context = ctx
		img, gradeErr := engine.GradeContext(ctx, opened, localParams)
		if gradeErr != nil {
			return engine.Fail("CANCELLED", "已取消")
		}
		if err := saveImageContext(ctx, img, out, 95); err != nil {
			if ctx.Err() != nil {
				return engine.Fail("CANCELLED", "已取消")
			}
			return engine.Fail("WRITE_FAILED", err.Error())
		}
		res := engine.OK()
		res.OutputPath = out
		res.Width = img.Bounds().Dx()
		res.Height = img.Bounds().Dy()
		return res
	})
}

// ---------------------------------------------------------------------------
// 滤镜效果
// ---------------------------------------------------------------------------

// FilterTool is the filter library page.
type FilterTool struct {
	kind     string
	strength float64
	amount   float64
	radius   float64
	levels   float64
	angle    float64
	format   int
	// initialised guards the strength default, because 0 is a real value.
	initialised bool
	steps       *history.Stack[filterParams]
}

func (t *FilterTool) ID() string         { return ToolFilter }
func (t *FilterTool) Name() string       { return "滤镜效果" }
func (t *FilterTool) Icon() *icons.Glyph { return icons.Sparkles() }

func (t *FilterTool) ensure() {
	if t.kind == "" {
		t.kind = "grayscale"
	}
	if !t.initialised && t.amount == 0 {
		t.amount = 50
	}
	if !t.initialised {
		// 0 is a legitimate strength (it means "leave the picture alone"), so the
		// default is seeded once instead of whenever the value reads zero. Writing
		// it every frame made 0% unreachable: the slider snapped back to 100.
		t.strength = 100
		t.initialised = true
	}
	if t.radius == 0 {
		t.radius = 4
	}
	if t.levels == 0 {
		t.levels = 6
	}
}

func (t *FilterTool) Panel(a *App) {
	t.ensure()
	st := styles()
	scope := activeControlScope
	kindSig := myui.NewSignal(t.kind)
	thumbs := a.filterThumbnails()
	sectionCard("滤镜库", func() {
		groups := []string{"基础", "纹理", "算法", "风格"}
		for _, group := range groups {
			items := make([]engine.FilterKind, 0, 4)
			for _, k := range engine.FilterCatalog {
				if k.Group == group {
					items = append(items, k)
				}
			}
			if len(items) == 0 {
				continue
			}
			label(group)
			// Four per row in a uniform grid so lone items on a partial row never stretch full-width.
			myui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Columns(mygostyle.Repeat(4, mygostyle.Fr(1))), mygostyle.Gap(6)).Children(func() {
				for _, item := range items {
					key := item.Key
					name := item.Label
					btn := myui.ButtonBase().Key("filter-"+key).Style(
						mygostyle.Width(mygostyle.Fill),
						mygostyle.Height(func() float32 {
							if thumbs.Get()[key] != nil {
								return 65
							}
							return 33
						}), mygostyle.Direction(mygostyle.Vertical), mygostyle.Gap(4), mygostyle.Padding(4),
						mygostyle.Radius(st.RadiusControl),
						mygostyle.Justify(mygostyle.Center),
						mygostyle.Align(mygostyle.Center),
						mygostyle.Cursor(mygostyle.CursorPointer),
						motionAttr(springTapAttr),
						mygostyle.Pressed(mygostyle.Scale(0.97)),
						mygostyle.Dynamic(func() mygostyle.Attr {
							if kindSig.Get() == key {
								return mygostyle.Of(
									myui.GradientFill(myui.LinearGradient{From: st.Brand, To: st.BrandGradientTo, Angle: 90}),
									mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 2, Blur: 6, Spread: 0, Color: st.BrandGlow}),
								)
							}
							return mygostyle.Of(
								mygostyle.Background(st.Recessed),
								mygostyle.BorderWidth(1),
								mygostyle.BorderColor(st.Divider),
								mygostyle.Hover(
									mygostyle.Background(st.CardHover),
									mygostyle.BorderColor(st.Brand),
								),
							)
						}),
					).Label(name)
					btn.Children(func() {
						myui.DynamicOn(func() *myui.Bitmap { return thumbs.Get()[key] }, func(img *myui.Bitmap) {
							if img != nil {
								myui.Image(img).Fit(myui.Cover).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(36), mygostyle.Radius(6))
							}
						})
						myui.Text(name).Style(
							mygostyle.FontSize(11),
							mygostyle.NoWrap(true),
							mygostyle.Dynamic(func() mygostyle.Attr {
								if kindSig.Get() == key {
									return mygostyle.Of(mygostyle.FontWeight(mygostyle.Weight(600)), mygostyle.TextColor(mygostyle.RGB(255, 255, 255)))
								}
								return mygostyle.Of(
									mygostyle.FontWeight(mygostyle.Weight(500)),
									mygostyle.TextColor(st.TextSub),
									mygostyle.Hover(mygostyle.TextColor(st.Text)),
								)
							}),
						)
					})
					btn.OnClick(func() {
						t.kind = key
						kindSig.Set(key)
						a.bumpPanel()
					})
				}
			})
		}
	})

	sectionCard("参数", func() {
		sliderRow("强度", &t.strength, 0, 100, 1, "%.0f%%")
		myui.DynamicOn(kindSig.Get, func(kind string) {
			restore := beginControlScope(scope)
			defer restore()
			switch kind {
			case "grain", "sharpen", "duotone", "film":
				sliderRow("幅度", &t.amount, 0, 100, 1, "%.0f")
			case "vignette":
				sliderRow("暗角", &t.amount, 0, 100, 1, "%.0f")
			case "chromatic":
				sliderRow("色差偏移", &t.radius, 1, 24, 1, "%.0f px")
			case "bloom":
				sliderRow("辉光半径", &t.radius, 1, 32, 1, "%.0f px")
				sliderRow("辉光强度", &t.amount, 0, 100, 1, "%.0f")
			case "tiltshift":
				sliderRow("虚化半径", &t.radius, 1, 32, 1, "%.0f px")
				sliderRow("焦点范围", &t.amount, 10, 90, 2, "%.0f%%")
			case "halftone":
				sliderRow("网点大小", &t.radius, 2, 24, 1, "%.0f px")
			case "blur", "pixelate":
				sliderRow("半径", &t.radius, 1, 64, 1, "%.0f px")
			case "motion":
				sliderRow("半径", &t.radius, 1, 64, 1, "%.0f px")
				sliderRow("角度", &t.angle, 0, 360, 5, "%.0f°")
			case "posterize":
				sliderRow("色阶数", &t.levels, 2, 16, 1, "%.0f")
			}
		})
	})

	sectionCard("输出", func() {
		segmented(&t.format, []string{"png", "jpg", "webp"})
	})
}

func (t *FilterTool) PreviewCaption(a *App) string {
	return fmt.Sprintf("%s · 强度 %.0f%%", engine.FilterLabel(t.kind), t.strength)
}

func (t *FilterTool) request() engine.FilterRequest {
	t.ensure()
	return engine.FilterRequest{
		Kind: t.kind, Strength: t.strength, Amount: t.amount,
		Radius: t.radius, Levels: int(t.levels), Angle: t.angle,
	}
}

func (t *FilterTool) Run(a *App) {
	req := t.request()
	format := []string{"png", "jpg", "webp"}[t.format%3]
	a.runOutputBatch("滤镜", func(index int, item batch.Item) (string, engine.Result) {
		out, skipped := a.outputPathFor(item, "filter", extOf(format), index+1)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(ctx context.Context, index int, item batch.Item, out string) engine.Result {
		opened, err := openSRGBContext(ctx, item.Path)
		if err != nil {
			if ctx.Err() != nil {
				return engine.Fail("CANCELLED", "已取消")
			}
			return engine.Fail("READ_FAILED", err.Error())
		}
		localReq := req
		localReq.Context = ctx
		img := engine.ApplyFilterContext(ctx, opened, localReq)
		if img == nil && ctx.Err() != nil {
			return engine.Fail("CANCELLED", "已取消")
		}
		if err := saveImageContext(ctx, img, out, 95); err != nil {
			if ctx.Err() != nil {
				return engine.Fail("CANCELLED", "已取消")
			}
			return engine.Fail("WRITE_FAILED", err.Error())
		}
		res := engine.OK()
		res.OutputPath = out
		res.Width = img.Bounds().Dx()
		res.Height = img.Bounds().Dy()
		return res
	})
}

// ---------------------------------------------------------------------------
// 图片对比
// ---------------------------------------------------------------------------

// CompareTool is the shared comparison page. Its page state is the pair of paths
// and the alignment mode; the metrics are recomputed on demand, not every frame.
type CompareTool struct {
	referencePreview studioJob[image.Image]
	resultPreview    studioJob[image.Image]
	reference        string
	result           string
	align            int
	gain             float64
	showDiff         bool
	viewMode         int // 0=结果图, 1=差异图, 2=热力图
	metrics          engine.CompareResult
	diff             image.Image
	heatmap          image.Image
	busy             bool
	err              string
	revSig           *myui.Signal[uint64]
	tileBitmaps      map[string]*compareBitmapSlot
}

type compareBitmapSlot struct {
	src image.Image
	bmp *myui.Bitmap
}

func (t *CompareTool) cachedBitmap(key string, img image.Image) *myui.Bitmap {
	if t.tileBitmaps == nil {
		t.tileBitmaps = map[string]*compareBitmapSlot{}
	}
	slot := t.tileBitmaps[key]
	if slot == nil {
		slot = &compareBitmapSlot{}
		t.tileBitmaps[key] = slot
	}
	if slot.src != img {
		if slot.bmp != nil {
			slot.bmp.Update(img)
		} else {
			slot.bmp = myui.NewBitmap(img)
		}
		slot.src = img
	}
	return slot.bmp
}

func (t *CompareTool) revSignal() *myui.Signal[uint64] {
	if t.revSig == nil {
		t.revSig = myui.NewSignal(uint64(0))
	}
	return t.revSig
}

func (t *CompareTool) changed() uint64 {
	return t.revSignal().Get()
}

func (t *CompareTool) bump(a *App) {
	sig := t.revSignal()
	update := func() { sig.Set(sig.Peek() + 1) }
	if a != nil {
		a.post(update)
		return
	}
	update()
}

func (t *CompareTool) ID() string         { return ToolCompare }
func (t *CompareTool) Name() string       { return "图片对比" }
func (t *CompareTool) Icon() *icons.Glyph { return icons.ScanEye() }

var compareAligns = []engine.AlignMode{engine.AlignNone, engine.AlignStretch, engine.AlignFit}

func (t *CompareTool) ensure() {
	if t.align < 0 || t.align >= len(compareAligns) {
		t.align = 0
	}
	if t.gain == 0 {
		t.gain = 2
	}
}

func (t *CompareTool) Panel(a *App) {
	t.ensure()
	a.ensureSignals()
	st := styles()
	scope := activeControlScope
	lastGain := t.gain
	myui.Watch(func() int { return a.panelRev() }, func(_, _ int) {
		if t.gain != lastGain {
			lastGain = t.gain
			t.recompute(a)
		}
	})
	sectionCard("对比对象", func() {
		myui.Dynamic(func() {
			_ = a.itemsRevSig.Get()
			_ = t.changed()
			rows := a.Session.Snapshot()
			fileRowActions(st,
				"参考图", pathLabel(t.reference, "未选择"),
				[]rowAction{
					{Label: "用首张", Icon: icons.Image(), OnClick: func() {
						if len(rows) > 0 {
							t.reference = rows[0].Path
							t.recompute(a)
						}
					}},
					{Label: "选择", Icon: icons.FolderOpen(), OnClick: func() {
						a.pickImageInto(&t.reference, func() { t.recompute(a) })
					}},
				})
			fileRowActions(st,
				"结果图", pathLabel(t.result, "未选择"),
				[]rowAction{
					{Label: "用第二张", Icon: icons.Image(), OnClick: func() {
						if len(rows) > 1 {
							t.result = rows[1].Path
							t.recompute(a)
						}
					}},
					{Label: "选择", Icon: icons.FolderOpen(), OnClick: func() {
						a.pickImageInto(&t.result, func() { t.recompute(a) })
					}},
				})
		})
		myui.Column().Style(mygostyle.Gap(5)).Children(func() {
			label("对齐方式")
			segmentedOn(&t.align, []string{"不对齐", "拉伸对齐", "等比适配"}, func(int) {
				t.recompute(a)
			})
		})
		myui.Dynamic(func() {
			_ = t.changed()
			myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8)).Children(func() {
				missing := t.reference == "" || t.result == ""
				a.ghostButtonState(st, "交换两图", icons.ArrowLeftRight(), missing, false, func() {
					t.reference, t.result = t.result, t.reference
					t.recompute(a)
				})
				a.ghostButtonState(st, "计算指标", icons.Activity(), missing || t.busy, false, func() { t.recompute(a) })
			})
		})
	})

	sectionCard("指标", func() {
		myui.Dynamic(func() {
			_ = t.changed()
			restore := beginControlScope(scope)
			defer restore()
			if t.busy {
				myui.Text("正在计算…").Style(mygostyle.FontSize(11), mygostyle.TextColor(st.TextDim))
				return
			}
			if t.err != "" {
				warnAlert(t.err)
			}
			if !t.metrics.Computable {
				if t.metrics.Reason != "" {
					if strings.Contains(t.metrics.Reason, "尺寸不同") {
						warnAlert("尺寸不同，请选「等比适配」保留比例，或选「拉伸对齐」填满画面")
					} else {
						warnAlert(t.metrics.Reason)
					}
				} else {
					myui.Text("选择两张图片后计算").Style(mygostyle.FontSize(11.5), mygostyle.TextColor(st.TextDim))
				}
				return
			}
			metricRow(st, "PSNR", psnrText(t.metrics))
			metricRow(st, "SSIM", fmt.Sprintf("%.4f", t.metrics.SSIM))
			metricRow(st, "最大通道差", fmt.Sprintf("%d", t.metrics.MaxChannelDelta))
			metricRow(st, "平均通道差", fmt.Sprintf("%.2f", t.metrics.MeanDelta))
			metricRow(st, "对齐方式", compareAlignLabel(t.metrics.Align))
			sliderRow("差异放大", &t.gain, 1, 10, 1, "%.0f×")
			segmentedOn(&t.viewMode, []string{"结果图", "差异图", "热力图"}, func(v int) {
				t.showDiff = v == 1
			})
			a.ghostButton(st, "导出差异图 PNG", icons.Download(), func() {
				var targetImg image.Image
				suffix := "compare-diff.png"
				if t.viewMode == 2 && t.heatmap != nil {
					targetImg = t.heatmap
					suffix = "compare-heatmap.png"
				} else if t.diff != nil {
					targetImg = t.diff
				}
				if targetImg == nil {
					a.SetStatus("请先计算对比指标")
					return
				}
				dir := a.outputFolder()
				if dir == "" {
					dir = filepath.Dir(t.reference)
				}
				a.resetPlan()
				outPath, skipped := a.reserveOutput(filepath.Join(dir, suffix), a.Session.SettingsSnapshot())
				if skipped {
					a.SetStatus("对比图已跳过：目标已存在")
					return
				}
				if err := codec.Save(targetImg, outPath, codec.SaveOptions{Quality: 95, SRGB: true}); err != nil {
					a.SetStatus("导出对比图失败：" + err.Error())
					return
				}
				a.rememberOutput(ToolCompare, outPath)
				a.SetStatus("对比图已保存：" + filepath.Base(outPath))
				a.Invalidate()
			})
		})
	})
}

// pathLabel names a file for a one-line readout, saying so when none was chosen yet.
func pathLabel(path, empty string) string {
	if strings.TrimSpace(path) == "" {
		return empty
	}
	return truncate(filepath.Base(path), 22)
}

// rowAction is one secondary action on a file row.
type rowAction struct {
	Label   string
	Icon    *icons.Glyph
	OnClick func()
}

// fileRowActions is the labelled file row the pages that pick their own sources
// share: a caption, the chosen file's name, and the row's actions.
//
// The name goes in its own box under the caption rather than beside the buttons: a
// path and two buttons in one 420 DIP row left the label squeezed to nothing, and a
// squeezed file name is exactly the information the row exists to show.
func fileRowActions(st style, caption, value string, actions []rowAction) {
	myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6)).Children(func() {
		myui.Text(caption).Style(mygostyle.FontSize(12), mygostyle.FontWeight(500), mygostyle.TextColor(st.TextSub))
		myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
			myui.Row().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Overflow(mygostyle.Clip), mygostyle.Height(32), mygostyle.Padding(0, 10, 0, 10), mygostyle.Radius(st.RadiusControl), mygostyle.Align(mygostyle.Center), mygostyle.Background(st.Recessed), mygostyle.BorderWidth(1), mygostyle.BorderColor(st.Divider)).Tooltip(value).Children(func() {
				myui.Text(value).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.FontSize(11.5), mygostyle.TextColor(st.TextSub), mygostyle.SingleLine(true))
			})
			for _, action := range actions {
				action := action
				ghostButtonOf(st, action.Label, action.Icon, action.OnClick)
			}
		})
	})
}

func metricRow(st style, name, value string) {
	myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(24), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
		myui.Text(name).Style(mygostyle.NoShrink(true), mygostyle.NoWrap(true), mygostyle.FontSize(11.5), mygostyle.TextColor(st.TextDim))
		myui.Spacer().Style(mygostyle.Grow(1))
		myui.Text(value).Style(mygostyle.MinWidth(0), mygostyle.FontSize(11.5), mygostyle.FontWeight(600), mygostyle.TextColor(st.Text), mygostyle.SingleLine(true)).Tooltip(value)
	})
}

func psnrText(r engine.CompareResult) string {
	if !r.Computable {
		return "—"
	}
	if r.MaxChannelDelta == 0 {
		return "∞ dB（完全一致）"
	}
	return fmt.Sprintf("%.2f dB", r.PSNR)
}

func compareAlignLabel(mode engine.AlignMode) string {
	switch mode {
	case engine.AlignStretch:
		return "拉伸对齐"
	case engine.AlignFit:
		return "等比适配"
	default:
		return "不对齐"
	}
}

// recompute loads both pictures and measures them off the UI thread.
func (t *CompareTool) recompute(a *App) {
	t.ensure()
	t.metrics = engine.CompareResult{}
	t.diff, t.heatmap = nil, nil
	t.err = ""
	if t.busy {
		t.bump(a)
		return
	}
	ref, res := t.reference, t.result
	if ref == "" || res == "" {
		t.err = "需要两张图片"
		t.bump(a)
		return
	}
	align := compareAligns[t.align%len(compareAligns)]
	gain := t.gain
	t.busy = true
	t.bump(a)
	go func() {
		refImg, err := openSRGB(ref)
		var resImg image.Image
		if err == nil {
			resImg, err = openSRGB(res)
		}
		req := engine.CompareRequest{Reference: refImg, Result: resImg, Align: align}
		var metrics engine.CompareResult
		var diff, heat image.Image
		if err == nil {
			metrics = engine.Compare(req)
			if metrics.Computable {
				diff, _ = engine.DiffImage(req, gain)
				heat, _ = engine.HeatmapImage(req)
			}
		}
		publish := func() {
			t.busy = false
			if ref != t.reference || res != t.result || align != compareAligns[t.align%len(compareAligns)] || gain != t.gain {
				t.recompute(a)
				return
			}
			if err != nil {
				t.err = err.Error()
			} else if !metrics.Computable {
				t.err = metrics.Reason
			} else {
				t.err = ""
			}
			t.metrics = metrics
			t.diff = diff
			t.heatmap = heat
			t.bump(a)
			a.Invalidate()
		}
		a.publishStudio(publish)
	}()
}

func (t *CompareTool) PreviewCaption(a *App) string {
	if t.reference == "" || t.result == "" {
		return "选择两张图片"
	}
	return "对比结果"
}

// PreviewPanel shows the two pictures; the diff replaces the result when asked.
func (t *CompareTool) PreviewPanel(a *App) {
	t.ensure()
	a.ensureSignals()
	st := styles()
	box := myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Padding(12), mygostyle.Gap(8), mygostyle.Radius(st.RadiusPanel), mygostyle.MinHeight(0), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(st.Recessed)).Label("对比区")
	box.Children(func() {
		myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Gap(6)).Children(func() {
			icons.View(icons.ScanEye()).Style(mygostyle.Width(13), mygostyle.Height(13), mygostyle.TextColor(st.TextDim))
			myui.Text("图片对比").Style(mygostyle.FontSize(11), mygostyle.TextColor(st.TextSub))
			myui.Show(func() bool { _ = a.itemsRevSig.Get(); return a.Session.Len() >= 2 }, func() {
				previewToolChip(st, "对比前两张", icons.Columns2(), false, "使用队列前两张图片计算指标", func() {
					rows := a.Session.Snapshot()
					if len(rows) >= 2 {
						t.reference, t.result = rows[0].Path, rows[1].Path
						t.recompute(a)
					}
				})
			})
			myui.Spacer().Style(mygostyle.Grow(1))
			myui.Show(func() bool { _ = t.changed(); return t.busy }, func() {
				loadingIcon(12, st.Brand)
			})
		})
		grid := myui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.Overflow(mygostyle.Clip), mygostyle.Columns(mygostyle.Repeat(2, mygostyle.Fr(1))), mygostyle.GapX(8)).Children(func() {
			myui.Dynamic(func() {
				_ = t.changed()
				_ = a.panelRev()
				t.showTile(a, st, "参考图", t.reference, &t.referencePreview)
				if (t.viewMode == 2) && t.heatmap != nil {
					t.showImage(st, "误差热力图", t.heatmap)
				} else if (t.viewMode == 1 || t.showDiff) && t.diff != nil {
					t.showImage(st, "差异图", t.diff)
				} else {
					t.showTile(a, st, "结果图", t.result, &t.resultPreview)
				}
			})
		})
		_ = grid
	})
}

// showTile loads and shows one path in a letterboxed box.
func (t *CompareTool) showTile(a *App, st style, caption, path string, job *studioJob[image.Image]) {
	dest := &t.result
	if job == &t.referencePreview {
		dest = &t.reference
	}
	over := myui.NewSignal(false)
	myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.MinHeight(0), mygostyle.Overflow(mygostyle.Clip), mygostyle.Gap(6), mygostyle.Radius(st.RadiusControl), mygostyle.Background(st.Card), mygostyle.BorderWidth(1), mygostyle.BorderColor(st.Divider), mygostyle.Padding(8),
		motionAttr(springCardMotionAttr), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.Hover(mygostyle.BorderColor(st.Brand)),
		mygostyle.Dynamic(func() mygostyle.Attr {
			if over.Get() {
				return mygostyle.Of(mygostyle.BorderColor(st.Brand), mygostyle.Background(st.BrandSoft))
			}
			return mygostyle.Attr{}
		})).Label("放入" + caption).Tooltip("点击选择或拖入" + caption).OnClick(func() {
		a.pickImageInto(dest, func() { t.recompute(a) })
	}).OnFileDragOver(over.Set).OnFileDrop(func(paths []string) {
		if len(paths) != 1 || !isQueueableImagePath(paths[0]) {
			a.SetStatus("请拖入一张图片")
			return
		}
		*dest = paths[0]
		t.recompute(a)
	}).Children(func() {
		myui.Text(caption).Style(mygostyle.FontSize(10.5), mygostyle.FontWeight(500), mygostyle.TextColor(st.TextSub))
		if path == "" {
			myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Grow(1), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center), mygostyle.Gap(6), mygostyle.Radius(st.RadiusPill), mygostyle.Background(st.Recessed)).Children(func() {
				icons.View(icons.Image()).Style(mygostyle.Width(22), mygostyle.Height(22), mygostyle.TextColor(st.TextDim))
				myui.Text("点击选择或拖入图片").Style(mygostyle.FontSize(11), mygostyle.TextColor(st.TextDim))
			})
			return
		}
		img, busy, err := job.request(a, path, func(context.Context) (image.Image, error) { return loadPreviewImage(path) })
		_ = job.changed()
		if img != nil {
			myui.Image(t.cachedBitmap(caption, img)).Fit(myui.Contain).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.Overflow(mygostyle.Clip), mygostyle.Radius(st.RadiusPill))
		} else if busy {
			myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Grow(1), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center), mygostyle.Gap(6)).Children(func() {
				loadingIcon(18, st.Brand)
				myui.Text("正在读取").Style(mygostyle.FontSize(11), mygostyle.TextColor(st.TextDim))
			})
		} else if err != nil {
			myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Grow(1), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center)).Children(func() {
				myui.Text("无法读取").Style(mygostyle.FontSize(11), mygostyle.TextColor(st.Danger))
			})
		}
	})
}

// showImage shows an already-decoded picture in a labelled box.
func (t *CompareTool) showImage(st style, caption string, img image.Image) {
	myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.MinHeight(0), mygostyle.Overflow(mygostyle.Clip), mygostyle.Gap(6), mygostyle.Radius(st.RadiusControl), mygostyle.Background(st.Card), mygostyle.BorderWidth(1), mygostyle.BorderColor(st.Divider), mygostyle.Padding(8), motionAttr(springCardMotionAttr)).Children(func() {
		myui.Text(caption).Style(mygostyle.FontSize(10.5), mygostyle.FontWeight(500), mygostyle.TextColor(st.TextSub))
		myui.Image(t.cachedBitmap(caption, img)).Fit(myui.Contain).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.Overflow(mygostyle.Clip), mygostyle.Radius(st.RadiusPill))
	})
}

func (t *CompareTool) Run(a *App) {
	defer a.finishRun()
	t.ensure()
	if t.busy {
		a.SetStatus("正在计算指标，请稍后导出")
		return
	}
	// The comparison page writes its own report as a text file, which is the one
	// artefact that belongs to it: the metrics are the result.
	if !t.metrics.Computable {
		a.SetStatus("先计算指标")
		return
	}
	dir := a.outputFolder()
	if dir == "" {
		dir = filepath.Dir(t.reference)
	}
	a.resetPlan()
	path, skipped := a.reserveOutput(filepath.Join(dir, "compare-report.txt"), a.Session.SettingsSnapshot())
	if skipped {
		a.SetStatus("对比报告已跳过：目标已存在")
		return
	}
	report := fmt.Sprintf(
		"参考图：%s\n结果图：%s\n尺寸：%d×%d\n对齐：%s\nPSNR：%s\nSSIM：%.4f\n最大通道差：%d\n平均通道差：%.2f\n",
		t.reference, t.result, t.metrics.Width, t.metrics.Height, compareAlignLabel(t.metrics.Align),
		psnrText(t.metrics), t.metrics.SSIM, t.metrics.MaxChannelDelta, t.metrics.MeanDelta)
	if err := output.Atomic(path, func(file *os.File) error { _, err := file.WriteString(report); return err }); err != nil {
		a.SetStatus("写入报告失败：" + err.Error())
		return
	}
	a.rememberOutput(ToolCompare, path)
	a.SetStatus("对比报告已保存：" + filepath.Base(path))
	a.SetProgress(100, "")
}

// ---------------------------------------------------------------------------
// 图像分析
// ---------------------------------------------------------------------------

type AnalysisTool struct {
	sample      image.Image
	result      engine.AnalysisResult
	path        string
	logY        bool
	showRGB     bool
	channelMask uint8
	canvas      analysisCanvasState
	workMu      sync.Mutex
	closed      bool
	probeX      float64
	probeY      float64
	busy        bool
	err         string
	initialised bool
	revSig      *myui.Signal[uint64]
}

func (t *AnalysisTool) revSignal() *myui.Signal[uint64] {
	if t.revSig == nil {
		t.revSig = myui.NewSignal(uint64(0))
	}
	return t.revSig
}

func (t *AnalysisTool) changed() uint64 {
	return t.revSignal().Get()
}

func (t *AnalysisTool) bump(a *App) {
	sig := t.revSignal()
	update := func() { sig.Set(sig.Peek() + 1) }
	if a != nil {
		a.post(update)
		return
	}
	update()
}

func (t *AnalysisTool) ID() string         { return ToolAnalysis }
func (t *AnalysisTool) Name() string       { return "图像分析" }
func (t *AnalysisTool) Icon() *icons.Glyph { return icons.ChartNoAxesColumn() }

func (t *AnalysisTool) ensure() {
	if !t.initialised {
		t.showRGB = true
		t.channelMask = 0x0F // Luma | R | G | B
		t.initialised = true
	}
}

func (t *AnalysisTool) Panel(a *App) {
	t.ensure()
	a.ensureSignals()
	st := styles()
	scope := activeControlScope
	maskSig := myui.NewSignal(t.channelMask)
	sectionCard("取样", func() {
		myui.Dynamic(func() {
			_ = t.changed()
			fileRowActions(st, "图片来源", pathLabel(t.path, "尚未选择图片"), []rowAction{
				{Label: "分析选中", Icon: icons.Image(), OnClick: func() {
					if path := a.selectedPreviewPath(); path != "" {
						t.analyse(a, path)
					}
				}},
				{Label: "选择", Icon: icons.FolderOpen(), OnClick: func() {
					a.pickImageInto(&t.path, func() { t.analyse(a, t.path) })
				}},
			})
		})
		switchField(&t.logY, "对数纵轴")
	})

	sectionCard("直方图", func() {
		myui.Dynamic(func() {
			_ = t.changed()
			_ = a.panelRev()
			mask := maskSig.Get()
			if t.busy {
				myui.Text("正在分析…").Style(mygostyle.FontSize(11), mygostyle.TextColor(st.TextDim))
				return
			}
			if t.err != "" {
				warnAlert(t.err)
				return
			}
			if t.result.Width == 0 {
				myui.Text("未选择图片").Style(mygostyle.FontSize(11.5), mygostyle.TextColor(st.TextDim))
				return
			}
			type channelEntry struct {
				bit  uint8
				name string
				tint mygostyle.Color
				hist engine.Histogram
			}
			channels := []channelEntry{
				{1 << 0, "亮度", st.Text, t.result.Luma},
				{1 << 1, "R", mygostyle.RGB(239, 68, 68), t.result.Red},
				{1 << 2, "G", mygostyle.RGB(34, 197, 94), t.result.Green},
				{1 << 3, "B", mygostyle.RGB(59, 130, 246), t.result.Blue},
			}
			if t.result.HasAlpha {
				channels = append(channels, channelEntry{1 << 4, "A", st.TextSub, t.result.Alpha})
			}
			myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Wrap(true), mygostyle.Gap(6)).Children(func() {
				for _, ch := range channels {
					entry := ch
					active := mask&entry.bit != 0
					bg := st.Recessed
					border := st.Divider
					dotOpacity := float32(0.35)
					txtColor := st.TextSub
					if active {
						bg = Tint(entry.tint, 0.16)
						border = entry.tint
						dotOpacity = 1
						txtColor = st.Text
					}
					btn := myui.ButtonBase().Key("hist-ch-"+entry.name).Style(
						mygostyle.Height(26),
						mygostyle.Padding(0, 10, 0, 10),
						mygostyle.Radius(999),
						mygostyle.Align(mygostyle.Center),
						mygostyle.Gap(5),
						mygostyle.Cursor(mygostyle.CursorPointer),
						mygostyle.Background(bg),
						mygostyle.BorderWidth(1),
						mygostyle.BorderColor(border),
						motionAttr(springTapAttr),
					).Label(entry.name)
					btn.OnClick(func() {
						t.channelMask ^= entry.bit
						maskSig.Set(t.channelMask)
					})
					btn.Children(func() {
						myui.Row().Style(
							mygostyle.Width(7),
							mygostyle.Height(7),
							mygostyle.Radius(4),
							mygostyle.Background(entry.tint),
							mygostyle.Opacity(dotOpacity),
						)
						myui.Text(entry.name).Style(mygostyle.FontSize(11), mygostyle.FontWeight(500), mygostyle.TextColor(txtColor))
					})
				}
			})

			type series struct {
				data engine.Histogram
				tint mygostyle.Color
				peak int
			}
			var activeSeries []series
			globalPeak := 0
			for _, ch := range channels {
				if mask&ch.bit == 0 {
					continue
				}
				d := ch.hist
				if t.logY {
					d = d.LogScaled()
				}
				pk := d.HistogramPeak()
				if pk > globalPeak {
					globalPeak = pk
				}
				activeSeries = append(activeSeries, series{data: d, tint: ch.tint, peak: pk})
			}
			myui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(120), mygostyle.Radius(st.RadiusControl), mygostyle.Background(st.Recessed), mygostyle.BorderWidth(1), mygostyle.BorderColor(st.DividerTop), mygostyle.Overflow(mygostyle.Clip)).
				Draw(func(p *myui.Painter, r myui.Rect) {
					if globalPeak <= 0 || len(activeSeries) == 0 || r.W <= 0 || r.H <= 0 {
						return
					}
					padY := float32(4)
					availH := r.H - padY
					binW := r.W / 256
					for _, s := range activeSeries {
						fill := Tint(s.tint, 0.28)
						capTint := Tint(s.tint, 0.85)
						for bin := 0; bin < 256; bin++ {
							h := float32(s.data[bin]) / float32(globalPeak) * availH
							if h <= 0.4 {
								continue
							}
							x := r.X + float32(bin)*binW
							y := r.Y + r.H - h
							w := max(binW, float32(1))
							p.Fill(myui.Rect{X: x, Y: y, W: w, H: h}, fill, 0)
							p.Fill(myui.Rect{X: x, Y: y, W: w, H: 1.5}, capTint, 0)
						}
					}
				})
		})
	})

	sectionCard("像素取样", func() {
		myui.Dynamic(func() {
			_ = t.changed()
			restore := beginControlScope(scope)
			defer restore()
			if t.busy || t.err != "" {
				return
			}
			if t.result.Width == 0 {
				myui.Text("未选择图片").Style(mygostyle.FontSize(11.5), mygostyle.TextColor(st.TextDim))
				return
			}
			maxX := float64(t.result.Width - 1)
			maxY := float64(t.result.Height - 1)
			if t.probeX > maxX {
				t.probeX = maxX
			}
			if t.probeY > maxY {
				t.probeY = maxY
			}
			sliderRow("X", &t.probeX, 0, maxX, 1, "%.0f")
			sliderRow("Y", &t.probeY, 0, maxY, 1, "%.0f")
			myui.Dynamic(func() {
				_ = a.panelRev()
				img := t.sample
				if img == nil {
					return
				}
				if probe, ok := engine.SamplePixel(img, int(t.probeX), int(t.probeY)); ok {
					myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Gap(8)).Children(func() {
						myui.Box().Style(
							mygostyle.Width(24), mygostyle.Height(24), mygostyle.NoShrink(true),
							mygostyle.Radius(st.RadiusPill),
							mygostyle.Background(mygostyle.RGBA(probe.R, probe.G, probe.B, 1)),
							mygostyle.BorderWidth(1), mygostyle.BorderColor(st.Divider),
						)
						myui.Textf("X %.0f   Y %.0f    ·    RGBA(%d, %d, %d, %d)",
							t.probeX, t.probeY, probe.R, probe.G, probe.B, probe.A).
							Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.FontSize(11), mygostyle.TextColor(st.TextSub), mygostyle.SingleLine(true))
					})
					metricRow(st, "白底对比度",
						fmt.Sprintf("%.2f:1", engine.ContrastRatio(probe, color.NRGBA{R: 255, G: 255, B: 255, A: 255})))
				}
			})
		})
	})

	sectionCard("统计", func() {
		myui.Dynamic(func() {
			_ = t.changed()
			if t.result.Width == 0 {
				return
			}
			metricRow(st, "尺寸", fmt.Sprintf("%d × %d", t.result.Width, t.result.Height))
			metricRow(st, "平均亮度", fmt.Sprintf("%.1f", t.result.MeanLuma))
			metricRow(st, "过曝像素", fmt.Sprintf("%d", t.result.OverexposedPixels))
			metricRow(st, "纯黑像素", fmt.Sprintf("%d", t.result.UnderexposedPixels))
			metricRow(st, "半透明像素", fmt.Sprintf("%d", t.result.TransparentPixels))
			unique := fmt.Sprintf("%d", t.result.UniqueColors)
			if t.result.UniqueColors < 0 {
				unique = "100 万+"
			}
			metricRow(st, "不同颜色数", unique)
			myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Wrap(true), mygostyle.Gap(8)).Children(func() {
				cb := myui.Current().Clipboard()
				a.ghostButton(st, "复制摘要", icons.ClipboardCopy(), func() {
					cb.SetText(engine.AnalysisSummary(t.result))
					a.SetStatus("已复制统计摘要")
				})
				a.ghostButton(st, "导出直方图 PNG", icons.Download(), func() {
					src := t.path
					if src == "" {
						src = "analysis.png"
					}
					out, skipped := a.outputPathFor(batch.Item{Path: src}, "analysis", "png", 1)
					if skipped {
						a.SetStatus("目标文件已存在，已按设置跳过")
						return
					}
					img := engine.HistogramImage(t.result, t.logY, t.channelMask, 1280, 480)
					if err := codec.Save(img, out, codec.SaveOptions{Quality: 95, SRGB: true}); err != nil {
						a.SetStatus("导出直方图失败：" + err.Error())
						return
					}
					a.SetStatus("已导出直方图：" + filepath.Base(out))
				})
				a.ghostButton(st, "导出 CSV", icons.Download(), func() {
					src := t.path
					if src == "" {
						src = "analysis.png"
					}
					out, skipped := a.outputPathFor(batch.Item{Path: src}, "analysis", "csv", 2)
					if skipped {
						a.SetStatus("目标文件已存在，已按设置跳过")
						return
					}
					csv := engine.AnalysisCSV(t.result, t.channelMask)
					if err := output.Atomic(out, func(f *os.File) error { _, err := f.WriteString(csv); return err }); err != nil {
						a.SetStatus("导出 CSV 失败：" + err.Error())
						return
					}
					a.SetStatus("已导出统计 CSV：" + filepath.Base(out))
				})
			})
		})
	})
}

func (t *AnalysisTool) stopWork() {
	t.workMu.Lock()
	t.closed = true
	t.workMu.Unlock()
}

// analyse measures one picture off the UI thread.
func (t *AnalysisTool) analyse(a *App, path string) {
	if path == "" {
		return
	}
	t.workMu.Lock()
	if t.closed {
		t.workMu.Unlock()
		return
	}
	t.workMu.Unlock()
	t.path = path
	t.err = ""
	t.result = engine.AnalysisResult{}
	t.sample = nil
	active := func() bool { return a.ActiveTool() == t && !a.ShowHome && !a.ShowSettings }
	if active() {
		a.SetStatus("正在分析：" + filepath.Base(path))
	}
	if t.busy {
		t.bump(a)
		return
	}
	t.busy = true
	t.bump(a)
	go func() {
		t.workMu.Lock()
		if t.closed {
			t.workMu.Unlock()
			return
		}
		t.workMu.Unlock()
		img, err := openSRGB(path)
		var res engine.AnalysisResult
		if err == nil {
			res = engine.Analyze(engine.AnalysisRequest{Image: img, MaxSamples: 4_000_000})
		}
		publish := func() {
			t.workMu.Lock()
			closed := t.closed
			t.workMu.Unlock()
			if closed {
				return
			}
			t.busy = false
			if path != t.path {
				t.analyse(a, t.path)
				return
			}
			if err != nil {
				t.err = err.Error()
				if active() {
					a.SetStatus("分析失败：" + err.Error())
				}
			} else {
				t.err = ""
				t.result = res
				t.sample = img
				if active() {
					a.SetStatus("已分析：" + filepath.Base(path))
				}
			}
			t.bump(a)
			a.Invalidate()
		}
		a.publishStudio(publish)
	}()
}

func (t *AnalysisTool) PreviewCaption(a *App) string {
	return "直方图与统计"
}

func (t *AnalysisTool) Run(a *App) {
	defer a.finishRun()
	if t.path == "" {
		t.path = a.selectedPreviewPath()
	}
	if t.path == "" {
		a.SetStatus("先选择一张图片")
		return
	}
	t.analyse(a, t.path)
}

// ---------------------------------------------------------------------------
// 像素画 / 点阵图
// ---------------------------------------------------------------------------

// PixelTool is the pixel-art page.
type PixelTool struct {
	initialised   bool
	appliedPreset int
	preset        int
	width         float64
	height        float64
	fit           int
	colors        int
	gray          bool
	strict        bool
	trueBit       bool
	dither        int
	strength      float64
	threshold     float64
	invert        bool
	blackHex      string
	whiteHex      string
	bgHex         string
	palettePreset int // 0=自适应, 1=Game Boy, 2=PICO-8, 3=三色墨水屏
	exportScale   int // 0=1x, 1=2x, 2=4x, 3=8x
	format        int
	steps         *history.Stack[pixelParams]
}

func (t *PixelTool) ID() string         { return ToolPixel }
func (t *PixelTool) Name() string       { return "像素画 / 点阵" }
func (t *PixelTool) Icon() *icons.Glyph { return icons.Grid2X2() }

var pixelPresets = []struct {
	Label string
	W, H  int
}{{"400×300", 400, 300}, {"4:5", 400, 500}, {"1:1", 512, 512}, {"16:9", 640, 360}, {"自定义", 0, 0}}

func (t *PixelTool) ensure() {
	if t.width == 0 {
		t.width = 400
	}
	if t.height == 0 {
		t.height = 300
	}
	if t.colors == 0 {
		t.colors = 2
	}
	if !t.initialised {
		t.strength = 100
		t.threshold = 128
		t.strict, t.gray = true, true
		t.initialised = true
	}
	if t.blackHex == "" {
		t.blackHex = "#000000"
	}
	if t.whiteHex == "" {
		t.whiteHex = "#FFFFFF"
	}
	if t.bgHex == "" {
		t.bgHex = "#FFFFFF"
	}
}

func (t *PixelTool) Panel(a *App) {
	t.ensure()
	scope := activeControlScope
	mode := 2
	syncMode := func() {
		mode = 2
		if t.strict {
			mode = 0
		} else if t.gray && t.palettePreset == 0 {
			mode = 1
		}
	}
	syncMode()
	scope.addSyncer(syncMode)
	sectionCard("色彩模式", func() {
		segmentedOn(&mode, []string{"严格黑白", "灰阶", "彩色"}, func(i int) {
			t.strict, t.gray = i == 0, i != 2
			if i != 2 {
				t.palettePreset = 0
			}
			if i != 0 {
				t.trueBit = false
			}
			a.syncPanelControls()
		})
	})
	levels := float64(t.colors)
	if scope != nil {
		scope.addSyncer(func() {
			levels = float64(t.colors)
		})
	}
	blackCol := colorOf(t.blackHex)
	whiteCol := colorOf(t.whiteHex)
	bgCol := colorOf(t.bgHex)
	sectionCard("预设", func() {
		labels := make([]string, 0, len(pixelPresets))
		for _, p := range pixelPresets {
			labels = append(labels, p.Label)
		}
		choiceGridOn(&t.preset, labels, 3, func(chosen int) {
			if chosen >= 0 && chosen < len(pixelPresets) {
				t.appliedPreset = chosen
				p := pixelPresets[chosen]
				if p.W > 0 {
					t.width, t.height = float64(p.W), float64(p.H)
				}

				a.syncPanelControls()
			}
		})
	})

	sectionCard("尺寸与适配", func() {
		grid2(func() {
			myui.Column().Style(mygostyle.Gap(5)).Children(func() {
				label("宽度")
				numberField(&t.width, 8, 4000, 8, "400")
			})
			myui.Column().Style(mygostyle.Gap(5)).Children(func() {
				label("高度")
				numberField(&t.height, 8, 4000, 8, "300")
			})
		})
		segmented(&t.fit, []string{"裁切填满", "等比留白", "拉伸"})
		myui.Show(func() bool { _ = a.panelRev(); return t.width*4 > 4000 && t.height*4 > 4000 }, func() {
			warnAlert("目标尺寸较大时预览会变慢")
		})
	})

	sectionCard("颜色与抖动", func() {
		myui.Show(func() bool { _ = a.panelRev(); return !t.strict }, func() {
			restore := beginControlScope(scope)
			defer restore()
			revealBlock("pixel-multicolor", func() {
				myui.Show(func() bool { _ = a.panelRev(); return !t.gray }, func() {
					defer beginControlScope(scope)()
					segmented(&t.palettePreset, []string{"自适应", "Game Boy", "PICO-8", "三色墨水"})
				})
				myui.Show(func() bool { _ = a.panelRev(); return t.palettePreset == 0 }, func() {
					restore2 := beginControlScope(scope)
					defer restore2()
					sliderRowOn("色数", &levels, 2, 64, 1, "%.0f", func(v float64) { t.colors = int(v) })

				})
			})
		})
		sliderRow("强度", &t.strength, 0, 100, 1, "%.0f%%")
		labels := make([]string, 0, len(engine.DitherLabels))
		labels = append(labels, engine.DitherLabels...)
		choiceGrid(&t.dither, labels, 2)
		sliderRow("亮度阈值", &t.threshold, 0, 255, 1, "%.0f")
		switchField(&t.invert, "反相")
	})

	myui.Show(func() bool { _ = a.panelRev(); return t.strict }, func() {
		defer beginControlScope(scope)()
		sectionCard("黑白编码", func() {
			switchField(&t.trueBit, "1-bit PNG")
			myui.Show(func() bool { _ = a.panelRev(); return t.trueBit && !t.strict }, func() {
				warnAlert("1-bit 编码需要严格黑/白模式")
			})
			myui.Column().Style(mygostyle.Gap(5)).Children(func() {
				label("黑色")
				colorFieldOn(&blackCol, func(_ mygostyle.Color, h string) { t.blackHex = h })
			})
			myui.Column().Style(mygostyle.Gap(5)).Children(func() {
				label("白色")
				colorFieldOn(&whiteCol, func(_ mygostyle.Color, h string) { t.whiteHex = h })
			})
		})

	})
	sectionCard("透明合成与输出", func() {
		myui.Column().Style(mygostyle.Gap(5)).Children(func() {
			label("透明像素先合成到")
			colorFieldOn(&bgCol, func(_ mygostyle.Color, h string) { t.bgHex = h })
		})
		myui.Column().Style(mygostyle.Gap(5)).Children(func() {
			label("锐利放大倍率（像素分享）")
			segmented(&t.exportScale, []string{"1×", "2×", "4×", "8×"})
		})
		segmented(&t.format, []string{"png", "gif", "webp"})
		myui.Show(func() bool { _ = a.panelRev(); return t.trueBit && t.format != 0 }, func() {
			warnAlert("1-bit 编码只能写 PNG")
		})
	})
}

func (t *PixelTool) PreviewCaption(a *App) string {
	mode := "多色"
	if t.strict {
		mode = "严格黑白"
	} else if t.gray {
		mode = "灰阶"
	}
	return fmt.Sprintf("%d×%d · %s", int(t.width), int(t.height), mode)
}

func (t *PixelTool) request() engine.PixelRequest {
	t.ensure()
	fitModes := []string{"cover", "contain", "stretch"}
	palKeys := []string{"", "gameboy", "pico8", "eink3"}
	scales := []int{1, 2, 4, 8}
	return engine.PixelRequest{
		Width: int(t.width), Height: int(t.height), FitMode: fitModes[t.fit%3],
		Colors: t.colors, Gray: t.gray, StrictBlackWhite: t.strict,
		Black: t.blackHex, White: t.whiteHex, TrueBitDepth: t.trueBit,
		Dither:   engine.DitherModes[t.dither%len(engine.DitherModes)],
		Strength: t.strength, Threshold: int(t.threshold), Invert: t.invert,
		Background:    t.bgHex,
		PalettePreset: palKeys[t.palettePreset%len(palKeys)],
		ExportScale:   scales[t.exportScale%len(scales)],
	}
}

func (t *PixelTool) Run(a *App) {
	req := t.request()
	format := []string{"png", "gif", "webp"}[t.format%3]
	a.runOutputBatch("像素化", func(index int, item batch.Item) (string, engine.Result) {
		out, skipped := a.outputPathFor(item, "pixel", extOf(format), index+1)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(ctx context.Context, index int, item batch.Item, out string) engine.Result {
		one := req
		one.InputPath, one.OutputPath = item.Path, out
		one.Context = ctx
		res := engine.Pixelate(one)
		if res.Success && res.BitDepth == 1 {
			res.Message = "1-bit PNG"
		}
		return res.Result
	})
}

// ---------------------------------------------------------------------------
// 表情包制作
// ---------------------------------------------------------------------------

// EmoteTool is the sticker page.
type EmoteTool struct {
	initialised   bool
	template      int
	top           string
	bottom        string
	center        string
	font          string
	size          float64
	color         mygostyle.Color
	colorHex      string
	stroke        float64
	strokeCol     mygostyle.Color
	strokeHex     string
	shadow        bool
	bubble        mygostyle.Color
	bubbleHex     string
	stickerBorder float64
	platformSize  int // 0=原尺寸, 1=微信240, 2=Telegram512, 3=Discord320
	start         float64
	end           float64
	applyLoop     bool
	loop          float64
	format        int
}

func (t *EmoteTool) ID() string         { return ToolEmote }
func (t *EmoteTool) Name() string       { return "表情包制作" }
func (t *EmoteTool) Icon() *icons.Glyph { return icons.SmilePlus() }

var emoteTemplates = []struct {
	Label string
	Key   string
}{
	{"上下字幕", engine.EmoteTopBottom},
	{"居中大字", engine.EmoteCenter},
	{"对话气泡", engine.EmoteBubble},
	{"白边配文", engine.EmoteTopBar},
}

func (t *EmoteTool) ensure() {
	if !t.initialised {
		t.bottom = "ImageFlow"
		t.stroke = 3
		t.initialised = true
	}
	if t.colorHex == "" {
		t.colorHex = "#FFFFFF"
		t.color = colorOf(t.colorHex)
	}
	if t.strokeHex == "" {
		t.strokeHex = "#000000"
		t.strokeCol = colorOf(t.strokeHex)
	}
	if t.bubbleHex == "" {
		t.bubbleHex = "#FFFFFF"
		t.bubble = colorOf(t.bubbleHex)
	}
	if t.font == "" {
		t.font = defaultFontFamily()
	}
}

func (t *EmoteTool) Panel(a *App) {
	t.ensure()
	scope := activeControlScope
	templateSig := myui.NewSignal(t.template)
	myui.Watch(func() int { return a.panelRev() }, func(_, _ int) {
		t.bubbleHex = hexOf(t.bubble)
		t.colorHex = hexOf(t.color)
		t.strokeHex = hexOf(t.strokeCol)
	})
	sectionCard("模板", func() {
		labels := make([]string, 0, len(emoteTemplates))
		for _, tpl := range emoteTemplates {
			labels = append(labels, tpl.Label)
		}
		segmentedOn(&t.template, labels, func(v int) {
			templateSig.Set(v)
		})
		myui.DynamicOn(templateSig.Get, func(idx int) {
			restore := beginControlScope(scope)
			defer restore()
			key := emoteTemplates[idx%len(emoteTemplates)].Key
			switch key {
			case engine.EmoteTopBottom:
				myui.Column().Style(mygostyle.Gap(5)).Children(func() {
					label("上字幕")
					textField(&t.top, "可选")
				})
				myui.Column().Style(mygostyle.Gap(5)).Children(func() {
					label("下字幕")
					textField(&t.bottom, "可选")
				})
			case engine.EmoteCenter:
				myui.Column().Style(mygostyle.Gap(5)).Children(func() {
					label("居中文字")
					textField(&t.center, "输入文字")
				})
			case engine.EmoteBubble:
				myui.Column().Style(mygostyle.Gap(5)).Children(func() {
					label("气泡文字")
					textField(&t.center, "输入台词")
				})
				myui.Column().Style(mygostyle.Gap(5)).Children(func() {
					label("气泡底色")
					colorFieldOn(&t.bubble, func(_ mygostyle.Color, h string) { t.bubbleHex = h })
				})
			case engine.EmoteTopBar:
				myui.Column().Style(mygostyle.Gap(5)).Children(func() {
					label("顶部配文")
					textField(&t.top, "输入顶部配文")
				})
				myui.Column().Style(mygostyle.Gap(5)).Children(func() {
					label("顶栏底色")
					colorFieldOn(&t.bubble, func(_ mygostyle.Color, h string) { t.bubbleHex = h })
				})
			}
		})
	})

	sectionCard("文字与贴纸样式", func() {
		myui.Column().Style(mygostyle.Gap(5)).Children(func() {
			label("字体")
			selectField(&t.font, fontOptions())
		})
		sliderRow("字号", &t.size, 0, 140, 2, "%.0f")
		myui.Column().Style(mygostyle.Gap(5)).Children(func() {
			label("填充色")
			colorFieldOn(&t.color, func(_ mygostyle.Color, h string) { t.colorHex = h })
		})
		myui.Column().Style(mygostyle.Gap(5)).Children(func() {
			label("描边色")
			colorFieldOn(&t.strokeCol, func(_ mygostyle.Color, h string) { t.strokeHex = h })
		})
		sliderRow("文字描边", &t.stroke, 0, 20, 1, "%.0f")
		sliderRow("贴纸白边", &t.stickerBorder, 0, 24, 1, "%.0f px")
		switchField(&t.shadow, "投影")
	})

	sectionCard("动图帧区间", func() {
		grid2(func() {
			myui.Column().Style(mygostyle.Gap(5)).Children(func() {
				label("起始帧")
				numberField(&t.start, 0, 9999, 1, "0")
			})
			myui.Column().Style(mygostyle.Gap(5)).Children(func() {
				label("结束帧")
				numberField(&t.end, 0, 9999, 1, "末帧")
			})
		})
		switchField(&t.applyLoop, "设置循环次数")
		myui.Show(func() bool { _ = a.panelRev(); return t.applyLoop }, func() {
			restore := beginControlScope(scope)
			defer restore()
			revealBlock("emote-loop", func() {
				myui.Column().Style(mygostyle.Gap(5)).Children(func() {
					label("循环次数（0 = 无限）")
					numberField(&t.loop, 0, 100, 1, "0")
				})
			})
		})
	})

	sectionCard("尺寸与输出", func() {
		myui.Column().Style(mygostyle.Gap(5)).Children(func() {
			label("最长边 (px)")
			segmented(&t.platformSize, []string{"原尺寸", "微信 240", "TG 512", "DC 320"})
		})
		segmented(&t.format, []string{"gif", "apng", "webp", "png", "jpg"})
		myui.Dynamic(func() {
			_ = a.panelRev()
			var hint string
			switch t.platformSize {
			case 1:
				hint = "微信表情建议使用 240 × 240 px 方图。上传前请核对文件大小。"
			case 2:
				hint = "Telegram 静态贴纸需一边为 512 px，使用 PNG 或 WebP，最大 512 KB。"
			case 3:
				hint = "Discord 贴纸需 320 × 320 px，最大 512 KB。"
			default:
				return
			}
			myui.Text(hint).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(styles().TextSub))
		})
	})
}

func (t *EmoteTool) PreviewCaption(a *App) string {
	return emoteTemplates[t.template%len(emoteTemplates)].Label
}

func (t *EmoteTool) request() engine.EmoteRequest {
	t.ensure()
	maxSides := []int{0, 240, 512, 320}
	return engine.EmoteRequest{
		Template: emoteTemplates[t.template%len(emoteTemplates)].Key,
		TopText:  t.top, BottomText: t.bottom, CenterText: t.center,
		Font: t.font, FontSize: int(t.size), Color: t.colorHex,
		Stroke: int(t.stroke), StrokeColor: t.strokeHex, Shadow: t.shadow,
		BubbleColor:   t.bubbleHex,
		StickerBorder: int(t.stickerBorder),
		MaxSide:       maxSides[t.platformSize%len(maxSides)],
		FrameStart:    int(t.start), FrameEnd: int(t.end),
		Loop: int(t.loop), ApplyLoop: t.applyLoop,
	}
}

func (t *EmoteTool) Run(a *App) {
	req := t.request()
	formats := []string{"gif", "apng", "webp", "png", "jpg"}
	format := formats[t.format%len(formats)]
	a.runOutputBatch("表情制作", func(index int, item batch.Item) (string, engine.Result) {
		out, skipped := a.outputPathFor(item, "emote", extOf(format), index+1)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(ctx context.Context, index int, item batch.Item, out string) engine.Result {
		one := req
		one.InputPath, one.OutputPath = item.Path, out
		one.OutputFormat = format
		return engine.Emote(ctx, one)
	})
}

// ---------------------------------------------------------------------------
// AI 高清放大
// ---------------------------------------------------------------------------

// UpscaleTool is the optional AI page. Everything on it degrades to an explanation
// when the component is absent: the core build must stay fully usable.
type UpscaleTool struct {
	clipboardImport                       studioJob[string]
	pasteVersion                          uint64
	pasteApplied                          uint64
	results                               sync.Map
	runState                              upscaleRunState
	resultPreview                         studioJob[upscalePair]
	comparisonHandle                      myui.Element
	comparisonPath                        string
	splitOffset                           float32
	zoom, split, centerX, centerY         float64
	draggingComparison, panningComparison bool
	pointerX, pointerY                    float64
	preferencesLoaded                     bool
	preferencesMu                         sync.Mutex
	preferencesTimer                      *time.Timer
	lastPreferences                       settings.Upscale
	pendingPreferences                    *settings.Upscale
	gpuIDs                                string
	skipPreview                           bool
	notifyComplete                        bool
	advanced                              bool
	modelImport                           studioJob[upscale.Model]
	importVersion                         uint64
	importApplied                         uint64
	importScale                           int
	double                                bool
	customWidth                           float64
	useCustomWidth                        bool
	compression                           float64
	modelDownload                         studioJob[upscale.Model]
	downloadVersion                       uint64
	downloadApplied                       uint64
	downloadProgress                      modelDownloadProgress
	downloadModel                         string
	modelName                             string
	probe                                 studioJob[upscale.Environment]
	probeVersion                          uint64
	initialised                           bool
	env                                   upscale.Environment
	detected                              bool
	engine                                string
	models                                string
	model                                 int
	scale                                 int
	tile                                  float64
	tta                                   bool
	gpu                                   float64
	format                                int
	busy                                  bool
}

func (t *UpscaleTool) ID() string         { return ToolUpscale }
func (t *UpscaleTool) Name() string       { return "AI 高清放大" }
func (t *UpscaleTool) Icon() *icons.Glyph { return icons.Sparkles() }

func (t *UpscaleTool) ensure() {
	if !t.initialised {
		t.gpu = -1
		t.initialised = true
	}
	if t.scale == 0 {
		t.scale = 4
	}
}

func (t *UpscaleTool) Panel(a *App) {
	t.ensure()
	a.ensureSignals()
	t.loadPreferences(a)
	t.applyClipboard(a)
	t.applyModelDownload(a)
	st := styles()
	scope := activeControlScope

	runProbe := func() {
		t.models = a.Settings.AIModelsDir
		if t.downloadModel == "" {
			t.downloadModel = upscale.UpscaylModels()[0].Name
		}
		t.engine = upscale.EnginePathForModel(t.models, upscale.UpscaylModels()[0])
		if !t.detected {
			t.detected = true
			t.probeVersion++
		}
		enginePath, modelsRoot := t.engine, t.models
		env, probing, _ := t.probe.request(a, fmt.Sprintf("%d/%s/%s", t.probeVersion, enginePath, modelsRoot),
			func(ctx context.Context) (upscale.Environment, error) {
				return upscale.DetectContext(ctx, enginePath, modelsRoot), nil
			})
		t.busy = probing
		if !probing {
			t.env = env
		}
	}
	runProbe()
	myui.Watch(func() uint64 { return t.clipboardImport.changed() }, func(_, _ uint64) {
		t.applyClipboard(a)
	})
	myui.Watch(func() uint64 { return t.modelDownload.changed() }, func(_, _ uint64) {
		t.applyModelDownload(a)
		runProbe()
	})
	myui.Watch(func() uint64 { return t.modelImport.changed() }, func(_, _ uint64) {
		runProbe()
	})
	myui.Watch(func() uint64 { return t.probe.changed() }, func(_, _ uint64) {
		runProbe()
	})
	myui.Watch(func() int { return a.settingsRevSig.Get() }, func(_, _ int) {
		runProbe()
	})

	t.downloadPanel(a, st)

	sectionCard("放大尺寸", func() {
		switchField(&t.double, "双重放大")
		switchField(&t.useCustomWidth, "按输出宽度")
		type scaleMode struct {
			custom bool
			dbl    bool
		}
		factor := float64(t.scale)
		if scope != nil {
			scope.addSyncer(func() {
				factor = float64(t.scale)
			})
		}
		myui.Watch(func() int { return a.panelRev() }, func(_, _ int) {
			t.scale = int(factor)
			t.persistPreferences(a)
		})
		myui.DynamicOn(func() scaleMode {
			_ = a.panelRev()
			return scaleMode{custom: t.useCustomWidth, dbl: t.double}
		}, func(m scaleMode) {
			restore := beginControlScope(scope)
			defer restore()
			if !m.custom || m.dbl {
				caption := "放大倍率"
				if m.dbl && m.custom {
					caption = "首轮倍率"
				} else if m.dbl {
					caption = "每轮倍率"
				}
				sliderRow(caption, &factor, 1, 16, 1, "%.0f×")
			}
			if m.custom {
				if t.customWidth < 1 {
					t.customWidth = 1920
				}
				label("输出宽度（px）")
				numberField(&t.customWidth, 1, 16000, 1, "1920")
			}
		})
		myui.Dynamic(func() {
			_ = a.panelRev()
			_ = a.previewPathSig.Get()
			_ = a.itemsRevSig.Get()
			if path := a.selectedPreviewPath(); path != "" {
				for _, item := range a.Session.Snapshot() {
					if item.Path != path || item.Width <= 0 || item.Height <= 0 {
						continue
					}
					customWidth := 0
					if t.useCustomWidth {
						customWidth = int(t.customWidth)
					}
					native := t.nativeScale()
					width, height, err := upscale.PlanSize(item.Width, item.Height, int(factor), customWidth, t.double, native)
					if err != nil {
						warnAlert(err.Error())
					} else {
						metricRow(st, "选中图片预计输出", fmt.Sprintf("%d × %d px", width, height))
					}
					break
				}
			}
		})
	})

	sectionCard("输出", func() {
		segmented(&t.format, []string{"png", "jpg", "webp"})
		sliderRow("压缩", &t.compression, 0, 100, 1, "%.0f%%")
	})
	t.advancedPanel(a, st)
	t.persistPreferences(a)
}

func (t *UpscaleTool) PreviewCaption(a *App) string {
	if !t.env.Available {
		return "组件未安装"
	}
	return fmt.Sprintf("本地推理 · %d×", t.scale)
}

func (t *UpscaleTool) Run(a *App) {
	t.ensure()
	t.loadPreferences(a)
	t.persistPreferences(a)
	if blocked := t.upscaleBlock(a); blocked != "" {
		a.SetStatus(blocked)
		a.finishRun()
		return
	}
	modelName := t.downloadModel
	format := []string{"png", "jpg", "webp"}[t.format%3]
	req := upscale.Request{EnginePath: t.engine, ModelsRoot: t.models, Model: modelName,
		Scale: t.scale, Tile: int(t.tile), TTA: t.tta, GPU: int(t.gpu), Format: format,
		Double: t.double, Compression: int(t.compression), GPUs: t.gpuIDs}
	if t.useCustomWidth {
		req.CustomWidth = int(t.customWidth)
	}
	batchSize := a.Session.Len()
	native := t.nativeScale()
	t.runState.start("")
	a.runOutputBatchWithConcurrency("AI 放大", 1, func(index int, item batch.Item) (string, engine.Result) {
		if item.Width > 0 && item.Height > 0 {
			if _, _, err := upscale.PlanSize(item.Width, item.Height, req.Scale, req.CustomWidth, req.Double, native); err != nil {
				return "", engine.Fail("BAD_REQUEST", err.Error())
			}
		}
		out, skipped := a.outputPathFor(item, "upscale", extOf(format), index+1)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(ctx context.Context, index int, item batch.Item, out string) engine.Result {
		one := req
		one.InputPath, one.OutputPath = item.Path, out
		info, statErr := os.Stat(item.Path)
		if statErr != nil {
			return engine.Fail("INPUT_MISSING", statErr.Error())
		}
		t.results.Delete(item.Path)
		t.runState.start(fmt.Sprintf("%d/%d · %s", index+1, batchSize, item.Name))
		a.Invalidate()
		one.Progress = func(percent int, line string) {
			if t.runState.record(percent, line) {
				a.Invalidate()
			}
		}
		report, err := upscale.Run(ctx, one)
		if err != nil {
			code := "ENGINE_FAILED"
			if e, ok := err.(*upscale.Error); ok {
				code = e.Code
			}
			return engine.Fail(code, err.Error())
		}
		res := engine.OK()
		t.runState.record(100, "")
		t.results.Store(item.Path, upscaleResult{report: *report, sourceSize: info.Size(), sourceMod: info.ModTime().UnixNano()})
		statsErr := a.Session.UpdateSettings(func(next *settings.Settings) {
			next.UpscaleStats.Images++
			if batchSize > 1 {
				next.UpscaleStats.BatchImages++
			}
			if req.Double {
				next.UpscaleStats.DoubleImages++
			}
			next.UpscaleStats.LastMillis = report.Elapsed.Milliseconds()
			next.UpscaleStats.TotalMillis += report.Elapsed.Milliseconds()
			next.UpscaleStats.LastUsed = time.Now().Format("2006-01-02 15:04")
		})
		if statsErr != nil {
			report.Warnings = append(report.Warnings, "本地统计保存失败："+statsErr.Error())
		}
		res.OutputPath = out
		res.Width, res.Height = report.Width, report.Height
		if len(report.Warnings) > 0 {
			res.Warning = strings.Join(report.Warnings, "；")
		}
		res.Message = report.Model
		return res
	})
}
