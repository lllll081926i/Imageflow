package ui

// tools_extra.go adds the two tools the reference toolbox had and this one did
// not: a crop tool with ratio presets, and an icon bundle generator.

import (
	"context"
	"fmt"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"

	"github.com/lllll081926i/imageflow-go/internal/batch"
	"github.com/lllll081926i/imageflow-go/internal/engine"
	"github.com/lllll081926i/imageflow-go/internal/history"
)

// CropTool cuts every input to one aspect ratio.
type CropTool struct {
	ratio         int
	customText    string
	anchor        int
	scale         int
	outWidth      float64
	outHeight     float64
	radius        float64
	transparentBG bool
	autoTrim      bool
	trimTolerance float64
	background    s.Color
	bgHex         string
	format        string
	quality       float64
	canvas        cropCanvasState
	frames        map[string][4]float64
	individual    bool
	steps         *history.Stack[cropSnapshot]
}

func (t *CropTool) ID() string         { return ToolCrop }
func (t *CropTool) Name() string       { return "图片裁剪" }
func (t *CropTool) Icon() *icons.Glyph { return icons.Crop() }

func (t *CropTool) ensure() {
	if t.customText == "" {
		t.customText = "5:4"
	}
	if t.outWidth == 0 {
		t.outWidth = 1024
	}
	if t.outHeight == 0 {
		t.outHeight = 1024
	}
	if t.quality == 0 {
		t.quality = 95
	}
	if t.format == "" {
		t.format = "png"
	}
	if t.bgHex == "" {
		t.bgHex = "#FFFFFF"
		t.background = colorOf(t.bgHex)
	}
}

// ratio is the ratio the panel currently resolves to.
func (t *CropTool) ratioValue() engine.CropRatio {
	if t.ratio >= 0 && t.ratio < len(engine.CropRatios) {
		return engine.CropRatios[t.ratio]
	}
	if parsed, ok := engine.ParseCropRatio(t.customText); ok {
		return parsed
	}
	return engine.CropRatios[0]
}

func (t *CropTool) Panel(a *App) {
	t.ensure()
	sectionCard("裁剪比例", func() {
		labels := make([]string, 0, len(engine.CropRatios)+1)
		for _, ratio := range engine.CropRatios {
			labels = append(labels, ratio.Label())
		}
		labels = append(labels, "自定义")
		if t.ratio < 0 || t.ratio >= len(labels) {
			t.ratio = 0
		}
		choiceGrid(&t.ratio, labels, 3)
		myui.Show(func() bool { _ = a.panelRev(); return t.ratio == len(engine.CropRatios) }, func() {
			myui.Column().Style(s.Gap(5)).Children(func() {
				label("自定义比例")
				_, valid := engine.ParseCropRatio(t.customText)
				textFieldState(&t.customText, "5:4", !valid)
			})
			myui.Show(func() bool {
				_ = a.panelRev()
				_, valid := engine.ParseCropRatio(t.customText)
				return !valid
			}, func() {
				warnAlert("比例格式无效，使用 1:1")
			})
		})
	})

	sectionCard("取景位置", func() {
		myui.Show(func() bool { _ = a.itemsRevSig.Get(); return a.Session.Len() > 1 }, func() {
			switchField(&t.individual, "逐张取景")
			myui.Text(func() string {
				_ = a.panelRev()
				_ = a.itemsRevSig.Get()
				if t.individual {
					return "每张图单独保留手动裁剪框"
				}
				return fmt.Sprintf("当前取景应用到全部 %d 张", a.Session.Len())
			}).Style(s.FontSize(11), s.TextColor(styles().TextSub))
		})
		anchorSectionRow(styles(), anchorPosition(t.anchor), func(position string) {
			t.anchor = indexOf(engine.CropAnchors, position)
		})
		switchField(&t.autoTrim, "自动裁去留白")
		myui.Show(func() bool { _ = a.panelRev(); return t.autoTrim }, func() {
			revealBlock("crop-autotrim-tol", func() {
				sliderRow("去边容差", &t.trimTolerance, 0, 60, 2, "%.0f")
			})
		})
	})

	sectionCard("输出尺寸", func() {
		segmentedOn(&t.scale, []string{"原尺寸", "固定尺寸"}, nil)
		myui.Show(func() bool { _ = a.panelRev(); return t.scale == 1 }, func() {
			revealBlock("crop-fixed-size", func() {
				numberPair("宽", &t.outWidth, 8, 16000, 8, "高", &t.outHeight, 8, 16000, 8)
			})
		})
		sliderRow("圆角", &t.radius, 0, 50, 1, "%.0f%%")
		myui.Show(func() bool { _ = a.panelRev(); return t.radius > 0 }, func() {
			revealBlock("crop-radius-bg", func() {
				switchField(&t.transparentBG, "透明背景")
				myui.Show(func() bool { _ = a.panelRev(); return !t.transparentBG }, func() {
					labeledColorFieldOn("圆角外颜色", &t.background, func(_ s.Color, h string) { t.bgHex = h })
				})
			})
		})
		opts := []string{"png", "jpg", "webp"}
		selected := max(0, indexOf(opts, t.format))
		segmentedOn(&selected, opts, func(i int) {
			if i >= 0 && i < len(opts) {
				t.format = opts[i]
			}
		})
		myui.Show(func() bool { _ = a.panelRev(); return t.format != "png" }, func() {
			revealBlock("crop-quality", func() {
				sliderRow("质量", &t.quality, 1, 100, 1, "%.0f")
			})
		})
	})
}

func (t *CropTool) PreviewCaption(a *App) string {
	return t.ratioValue().Label() + " 裁剪"
}

func (t *CropTool) Run(a *App) {
	t.ensure()
	request := t.request()
	individual := t.individual
	frames := make(map[string][4]float64, len(t.frames))
	for k, v := range t.frames {
		frames[k] = v
	}
	if individual && t.canvas.useRect {
		frames[t.canvas.lastSource] = [4]float64{request.RectX, request.RectY, request.RectW, request.RectH}
	}
	a.runFileBatch("裁剪", "crop", extOf(request.OutputFormat), func(ctx context.Context, _ int, item batch.Item, out string) engine.Result {
		req := request
		if individual {
			f, ok := frames[item.Path]
			req.UseRect = ok
			req.RectX, req.RectY, req.RectW, req.RectH = f[0], f[1], f[2], f[3]
		}
		req.InputPath, req.OutputPath = item.Path, out
		req.Context = ctx
		return engine.CropBox(req)
	})
}

func (t *CropTool) request() engine.CropRequest {
	ratio := t.ratioValue()
	anchor := "c"
	if t.anchor >= 0 && t.anchor < len(engine.CropAnchors) {
		anchor = engine.CropAnchors[t.anchor]
	}
	bg := t.bgHex
	if t.transparentBG {
		bg = ""
	}
	req := engine.CropRequest{
		RatioW: ratio.W, RatioH: ratio.H, Anchor: anchor,
		Radius: int(t.radius), Background: bg, OutputFormat: t.format, Quality: int(t.quality),
		AutoTrim: t.autoTrim, TrimTolerance: int(t.trimTolerance),
	}
	if t.canvas.useRect {
		req.UseRect = true
		req.RectX, req.RectY, req.RectW, req.RectH = t.canvas.rectX, t.canvas.rectY, t.canvas.rectW, t.canvas.rectH
	}
	if t.scale == 1 {
		req.ScaledWidth, req.ScaledHeight = int(t.outWidth), int(t.outHeight)
	}
	return req
}

// IconTool generates an application icon bundle.
type IconTool struct {
	padding      float64
	radius       float64
	fitMode      int // 0=cover, 1=contain
	background   s.Color
	bgHex        string
	withICO      bool
	withFav      bool
	withSVG      bool
	withICNS     bool
	withManifest bool
	appName      string
	initialised  bool
}

func (t *IconTool) ID() string         { return ToolIcon }
func (t *IconTool) Name() string       { return "图标生成" }
func (t *IconTool) Icon() *icons.Glyph { return icons.AppWindow() }

func (t *IconTool) ensure() {
	// An application icon wants a transparent background by default: a white
	// square shows as a white plate on a dock or taskbar. A chosen colour is what
	// the 填充色 field is for.
	if !t.initialised {
		t.bgHex = ""
		t.withICO = true
		t.withFav = true
		t.withSVG = true
		t.initialised = true
	}
}

func (t *IconTool) Panel(a *App) {
	t.ensure()
	st := styles()
	sectionCard("画布", func() {
		segmented(&t.fitMode, []string{"裁切填满", "等比留白"})
		sliderRow("内边距", &t.padding, 0, 30, 1, "%.0f%%")
		sliderRow("圆角", &t.radius, 0, 50, 1, "%.0f%%")
		myui.Dynamic(func() {
			_ = a.panelRev()
			if t.padding > 0 || t.radius > 0 || t.fitMode == 1 {
				if t.bgHex == "" {
					myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						myui.Text("背景色").Style(s.FontSize(12), s.TextColor(st.TextSub))
						myui.Spacer().Style(s.Grow(1))
						statusPill("透明", st.TextDim)
					})
					myui.Row().Style(s.Width(s.Fill)).Children(func() {
						a.ghostButton(st, "选择颜色", icons.Palette(), func() {
							t.bgHex = "#FFFFFF"
							t.background = colorOf(t.bgHex)
							a.bumpPanel()
						})
					})
				} else {
					labeledColorFieldOn("背景色", &t.background, func(_ s.Color, h string) { t.bgHex = h })
					myui.Row().Style(s.Width(s.Fill)).Children(func() {
						a.ghostButton(st, "设为透明", icons.Eraser(), func() {
							t.bgHex = ""
							t.background = s.Color{}
							a.bumpPanel()
						})
					})
				}
			}
		})
	})
	sectionCard("输出文件", func() {
		// The ladder wraps four to a row: sixteen pills in one row run off the
		// panel, which is what the first version did.
		rows := (len(engine.IconLadder) + 3) / 4
		for r := 0; r < rows; r++ {
			myui.Row().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
				for i := r * 4; i < r*4+4 && i < len(engine.IconLadder); i++ {
					myui.Row().Style(s.Grow(1), s.Height(25), s.Radius(styles().RadiusPill), s.Justify(s.Center), s.Align(s.Center), s.Background(styles().Recessed), s.BorderWidth(1), s.BorderColor(styles().DividerTop)).Children(func() {
						myui.Textf("%d", engine.IconLadder[i]).
							Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(styles().TextSub), s.NoWrap(true))
					})
				}
			})
		}
		switchRow(styles(), "icon.ico", &t.withICO)
		switchRow(styles(), "favicon.ico", &t.withFav)
		switchRow(styles(), "icon.svg", &t.withSVG)
		switchRow(styles(), "icon.icns (macOS)", &t.withICNS)
		switchRow(styles(), "site.webmanifest (PWA)", &t.withManifest)
		myui.Show(func() bool { _ = a.panelRev(); return t.withManifest }, func() {
			revealBlock("icon-manifest-name", func() {
				labeledText("应用名称", &t.appName, "App")
			})
		})
	})
}

func (t *IconTool) PreviewCaption(a *App) string { return "图标预览" }

func (t *IconTool) previewRequest() engine.IconRequest {
	t.ensure()
	fit := "cover"
	if t.fitMode == 1 {
		fit = "contain"
	}
	return engine.IconRequest{
		Padding:    int(t.padding),
		Radius:     int(t.radius),
		Background: t.bgHex,
		FitMode:    fit,
	}
}

func (t *IconTool) Run(a *App) {
	t.ensure()
	padding, radius, bg := int(t.padding), int(t.radius), t.bgHex
	withICO, withFav, withSVG := t.withICO, t.withFav, t.withSVG
	withICNS, withManifest, appName := t.withICNS, t.withManifest, t.appName
	fit := "cover"
	if t.fitMode == 1 {
		fit = "contain"
	}
	a.runDirBatch("图标", "_icons", func(ctx context.Context, _ int, item batch.Item, dir string) engine.Result {
		return engine.BuildIconSet(engine.IconRequest{
			Context:      ctx,
			InputPath:    item.Path,
			OutputDir:    dir,
			Padding:      padding,
			Radius:       radius,
			Background:   bg,
			FitMode:      fit,
			AppName:      appName,
			Sizes:        engine.IconLadder,
			WithICO:      withICO,
			WithFavicon:  withFav,
			WithSVG:      withSVG,
			WithICNS:     withICNS,
			WithManifest: withManifest,
		})
	})
}
