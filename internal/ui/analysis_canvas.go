package ui

import (
	"fmt"
	"image"
	"image/color"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"

	"github.com/lllll081926i/imageflow-go/internal/engine"
)

// analysisCanvasState isolates interactive eyedropper and clipping-mask preview state.
type analysisCanvasState struct {
	showOver   bool
	showUnder  bool
	dragging   bool
	handle     myui.Element
	bmp        bitmapSlot
	previewImg image.Image
	previewSrc image.Image
	maskSrc    image.Image
	maskImg    image.Image
	maskFlags  uint8
	rev        *myui.Signal[uint64]
}

func (c *analysisCanvasState) displayImage(sample image.Image) image.Image {
	if sample == nil {
		return nil
	}
	if sample != c.previewSrc {
		c.previewImg = fitForPreview(sample)
		c.previewSrc = sample
		c.maskSrc = nil
		c.maskImg = nil
	}
	var flags uint8
	if c.showOver {
		flags |= 1
	}
	if c.showUnder {
		flags |= 2
	}
	if flags == 0 {
		return c.previewImg
	}
	if c.maskSrc != c.previewImg || c.maskFlags != flags || c.maskImg == nil {
		c.maskImg = engine.RenderClippingMask(c.previewImg, c.showOver, c.showUnder)
		c.maskSrc = c.previewImg
		c.maskFlags = flags
	}
	return c.maskImg
}

// PreviewPanel renders an interactive eyedropper + overexposure/underexposure clipping canvas.
func (t *AnalysisTool) PreviewPanel(a *App) {
	st := styles()
	if t.canvas.rev == nil {
		t.canvas.rev = myui.NewSignal(uint64(0))
	}
	bump := func() {
		t.canvas.rev.Set(t.canvas.rev.Peek() + 1)
		t.canvas.handle.Repaint()
	}

	// 首次挂载交给首帧处理，避免覆盖从对话框选取的独立图片。
	mounted := false
	myui.Watch(func() string { return a.previewPathSig.Get() }, func(path, _ string) {
		if !mounted {
			mounted = true
			return
		}
		if a.ActiveTool() == t && !a.ShowHome && !a.ShowSettings && path != "" && path != t.path {
			t.analyse(a, path)
		}
	})
	myui.Watch(func() uint64 { return t.changed() + uint64(a.panelRev()) }, func(_, _ uint64) {
		t.canvas.handle.Repaint()
	})
	// Trigger initial analysis after the page has actually presented a frame in
	// the active window. Doing it during view build started background work even
	// for stale windows rebuilt during synchronization.
	myui.AfterFrame(func() {
		if a.ActiveTool() != t || t.path != "" || t.busy {
			return
		}
		if path := a.selectedPreviewPath(); path != "" {
			t.analyse(a, path)
		}
	})

	box := myui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Grow(1),
		s.Padding(8, 10, 8, 10),
		s.Gap(6),
		s.MinHeight(0),
		s.Overflow(s.Clip),
		s.Radius(st.RadiusPanel),
		s.Background(st.Section),
		s.BorderWidth(1),
		s.BorderColor(st.DividerTop),
	).Label("图片预览")

	box.Children(func() {
		myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			icons.View(icons.Pipette()).Style(s.Width(13), s.Height(13), s.NoShrink(true), s.TextColor(st.TextDim))
			myui.Text("取色").Style(s.FontSize(11), s.FontWeight(500), s.TextColor(st.TextSub), s.NoWrap(true))
			myui.Spacer().Style(s.Grow(1))
			myui.Dynamic(func() {
				_ = t.canvas.rev.Get()
				_ = t.changed()
				_ = a.panelRev()
				previewToolChip(st, "过曝", icons.Sun(), t.canvas.showOver, "高亮显示纯白过曝区域", func() {
					t.canvas.showOver = !t.canvas.showOver
					bump()
				})
				previewToolChip(st, "纯黑", icons.Moon(), t.canvas.showUnder, "高亮显示纯黑欠曝区域", func() {
					t.canvas.showUnder = !t.canvas.showUnder
					bump()
				})
				if t.sample != nil {
					if probe, ok := engine.SamplePixel(t.sample, int(t.probeX), int(t.probeY)); ok {
						hexStr := fmt.Sprintf("#%02X%02X%02X", probe.R, probe.G, probe.B)
						cb := myui.Current().Clipboard()
						chip := myui.ButtonBase().Style(
							s.NoShrink(true),
							s.Padding(2, 7, 2, 5),
							s.Radius(6),
							s.Gap(5),
							s.Align(s.Center),
							s.Cursor(s.CursorPointer),
							s.Background(st.Card),
							s.BorderWidth(1), s.BorderColor(st.DividerTop),
							s.Hover(s.BorderColor(st.Brand)),
							motionPressedScale(0.96), motionAttr(springTapAttr),
						).Label("复制 " + hexStr).Tooltip("点击复制 " + hexStr).OnClick(func() {
							cb.SetText(hexStr)
							a.SetStatus("已复制 " + hexStr)
						})
						chip.Children(func() {
							myui.Box().Style(s.Width(11), s.Height(11), s.Radius(3), s.Background(s.RGB(probe.R, probe.G, probe.B)), s.BorderWidth(1), s.BorderColor(st.Divider))
							myui.Text(hexStr).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(st.TextSub), s.NoWrap(true))
						})
					}
				}
			})
		})

		stage := myui.Box().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.MinHeight(0),
			s.Overflow(s.Clip),
			s.Radius(st.RadiusControl),
			s.Background(st.Shell),
			s.BorderWidth(1),
			s.BorderColor(st.Divider),
			s.Cursor(s.CursorCrosshair),
		).Label("预览图像").Ref(&t.canvas.handle)

		pickAt := func(ev myui.PointerEvent) {
			if t.sample == nil {
				return
			}
			sb := t.sample.Bounds()
			bounds := t.canvas.handle.Bounds()
			rect := previewFitRect(myui.Rect{W: bounds.W, H: bounds.H}, sb.Dx(), sb.Dy())
			if rect.W <= 0 || rect.H <= 0 {
				return
			}
			nx := max(0.0, min(1.0, float64(ev.X-rect.X)/float64(rect.W)))
			ny := max(0.0, min(1.0, float64(ev.Y-rect.Y)/float64(rect.H)))
			t.probeX = float64(min(sb.Dx()-1, max(0, int(nx*float64(sb.Dx())))))
			t.probeY = float64(min(sb.Dy()-1, max(0, int(ny*float64(sb.Dy())))))
			a.syncPanelControls()
			bump()
		}

		stage.OnPointer(func(ev myui.PointerEvent) {
			switch ev.Kind {
			case myui.PointerPress:
				if ev.Button == 0 {
					t.canvas.dragging = true
					pickAt(ev)
				}
			case myui.PointerMove:
				if t.canvas.dragging {
					pickAt(ev)
				}
			case myui.PointerRelease, myui.PointerCancel:
				t.canvas.dragging = false
			}
		})

		stage.Draw(func(p *myui.Painter, bounds myui.Rect) {
			drawCheckerboard(p, bounds, st.Dark)
			disp := t.canvas.displayImage(t.sample)
			if disp == nil {
				return
			}
			db := disp.Bounds()
			rect := previewFitRect(bounds, db.Dx(), db.Dy())
			if rect.W <= 0 || rect.H <= 0 {
				return
			}
			if bmp := t.canvas.bmp.get(disp); bmp != nil {
				bw, bh := bmp.Size()
				p.ImageRegion(bmp, myui.Rect{W: float32(bw), H: float32(bh)}, rect, myui.ImageOptions{})
			}
			if t.sample != nil {
				sb := t.sample.Bounds()
				if sb.Dx() > 0 && sb.Dy() > 0 {
					cx := rect.X + float32(t.probeX/float64(sb.Dx()))*rect.W
					cy := rect.Y + float32(t.probeY/float64(sb.Dy()))*rect.H
					ringCol := s.RGB(255, 255, 255)
					if probe, ok := engine.SamplePixel(t.sample, int(t.probeX), int(t.probeY)); ok {
						if lumaBright(probe) {
							ringCol = s.RGB(20, 22, 26)
						}
					}
					p.Fill(myui.Rect{X: cx - 10, Y: cy - 0.75, W: 20, H: 1.5}, ringCol, 0)
					p.Fill(myui.Rect{X: cx - 0.75, Y: cy - 10, W: 1.5, H: 20}, ringCol, 0)
					p.Border(myui.Rect{X: cx - 7, Y: cy - 7, W: 14, H: 14}, st.Brand, 1.5, 7)
				}
			}
		})
	})
}

func lumaBright(c color.NRGBA) bool {
	return int(c.R)*299+int(c.G)*587+int(c.B)*114 > 170000
}
