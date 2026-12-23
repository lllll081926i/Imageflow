package ui

import (
	"fmt"
	"math"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"

	"github.com/lllll081926i/imageflow-go/internal/engine"
)

// cropCanvasState isolates interactive drag-to-crop state from CropTool's form parameters.
type cropCanvasState struct {
	useRect    bool
	freeform   bool
	showGrid   bool
	gridInit   bool
	rectX      float64
	rectY      float64
	rectW      float64
	rectH      float64
	lastRatioK string
	lastSource string

	drag       canvasHandleID
	startX     float32
	startY     float32
	origX      float64
	origY      float64
	origW      float64
	origH      float64
	handle     myui.Element
	bmp        bitmapSlot
	toolbarRev *myui.Signal[uint64]
}

func (c *cropCanvasState) ensure() {
	if !c.gridInit {
		c.showGrid = true
		c.gridInit = true
	}
	if c.rectW <= 0 || c.rectH <= 0 {
		c.rectX, c.rectY, c.rectW, c.rectH = 0, 0, 1, 1
	}
}

func (c *cropCanvasState) syncFromRatio(rw, rh int, anchor string, srcW, srcH int, force bool) {
	c.ensure()
	if srcW <= 0 || srcH <= 0 {
		return
	}
	key := fmt.Sprintf("%d:%d|%s|%dx%d", rw, rh, anchor, srcW, srcH)
	if !force && c.useRect && c.lastRatioK == key {
		return
	}
	c.lastRatioK = key
	if c.freeform && !force {
		return
	}
	if rw <= 0 || rh <= 0 {
		c.rectX, c.rectY, c.rectW, c.rectH = 0, 0, 1, 1
		return
	}
	target := float64(rw) / float64(rh)
	srcAspect := float64(srcW) / float64(srcH)
	var cw, ch float64
	if srcAspect > target {
		ch = 1.0
		cw = (target / srcAspect)
	} else {
		cw = 1.0
		ch = (srcAspect / target)
	}
	cw = max(0.05, min(1.0, cw))
	ch = max(0.05, min(1.0, ch))

	var cx, cy float64
	switch anchor {
	case "tl", "cl", "bl":
		cx = 0
	case "tr", "cr", "br":
		cx = 1 - cw
	default:
		cx = (1 - cw) / 2
	}
	switch anchor {
	case "tl", "tc", "tr":
		cy = 0
	case "bl", "bc", "br":
		cy = 1 - ch
	default:
		cy = (1 - ch) / 2
	}
	c.rectX, c.rectY, c.rectW, c.rectH = cx, cy, cw, ch
}

func (c *cropCanvasState) applyDrag(ev myui.PointerEvent, imgRect myui.Rect, srcW, srcH int, lockedAspect float64) bool {
	if imgRect.W <= 0 || imgRect.H <= 0 || srcW <= 0 || srcH <= 0 {
		return false
	}
	const minNorm = 0.04
	switch ev.Kind {
	case myui.PointerPress:
		if ev.Button != 0 {
			return false
		}
		box := myui.Rect{
			X: imgRect.X + float32(c.rectX)*imgRect.W,
			Y: imgRect.Y + float32(c.rectY)*imgRect.H,
			W: float32(c.rectW) * imgRect.W,
			H: float32(c.rectH) * imgRect.H,
		}
		hit := hitBoxHandles(ev.X, ev.Y, box, 12, false)
		if hit == handleNone {
			return false
		}
		c.drag = hit
		c.startX, c.startY = ev.X, ev.Y
		c.origX, c.origY, c.origW, c.origH = c.rectX, c.rectY, c.rectW, c.rectH
		return true

	case myui.PointerMove:
		if c.drag == handleNone {
			return false
		}
		dx := float64(ev.X-c.startX) / float64(imgRect.W)
		dy := float64(ev.Y-c.startY) / float64(imgRect.H)
		if c.drag == handleMove {
			c.rectX = max(0, min(1-c.origW, c.origX+dx))
			c.rectY = max(0, min(1-c.origH, c.origY+dy))
			c.useRect = true
			return true
		}

		x0, y0 := c.origX, c.origY
		x1, y1 := c.origX+c.origW, c.origY+c.origH
		switch c.drag {
		case handleNW:
			x0 = max(0, min(x1-minNorm, x0+dx))
			y0 = max(0, min(y1-minNorm, y0+dy))
		case handleN:
			y0 = max(0, min(y1-minNorm, y0+dy))
		case handleNE:
			x1 = min(1, max(x0+minNorm, x1+dx))
			y0 = max(0, min(y1-minNorm, y0+dy))
		case handleE:
			x1 = min(1, max(x0+minNorm, x1+dx))
		case handleSE:
			x1 = min(1, max(x0+minNorm, x1+dx))
			y1 = min(1, max(y0+minNorm, y1+dy))
		case handleS:
			y1 = min(1, max(y0+minNorm, y1+dy))
		case handleSW:
			x0 = max(0, min(x1-minNorm, x0+dx))
			y1 = min(1, max(y0+minNorm, y1+dy))
		case handleW:
			x0 = max(0, min(x1-minNorm, x0+dx))
		}

		if lockedAspect > 0 {
			// Preserve aspect ratio in source-pixel space: (w*srcW) / (h*srcH) == lockedAspect.
			normRatio := lockedAspect * float64(srcH) / float64(srcW)
			nw, nh := x1-x0, y1-y0
			switch c.drag {
			case handleN, handleS:
				nw = nh * normRatio
				cx := (c.origX + c.origX + c.origW) / 2
				x0 = max(0, min(1-nw, cx-nw/2))
				x1 = x0 + nw
				if x1 > 1 {
					x1 = 1
					nw = x1 - x0
					nh = nw / normRatio
					if c.drag == handleN {
						y0 = y1 - nh
					} else {
						y1 = y0 + nh
					}
				}
			case handleE, handleW:
				nh = nw / normRatio
				cy := (c.origY + c.origY + c.origH) / 2
				y0 = max(0, min(1-nh, cy-nh/2))
				y1 = y0 + nh
				if y1 > 1 {
					y1 = 1
					nh = y1 - y0
					nw = nh * normRatio
					if c.drag == handleW {
						x0 = x1 - nw
					} else {
						x1 = x0 + nw
					}
				}
			default:
				// Corner drags anchor the opposite corner.
				if math.Abs(dx) >= math.Abs(dy) {
					nh = nw / normRatio
				} else {
					nw = nh * normRatio
				}
				switch c.drag {
				case handleNW:
					maxW, maxH := c.origX+c.origW, c.origY+c.origH
					if nw > maxW {
						nw = maxW
						nh = nw / normRatio
					}
					if nh > maxH {
						nh = maxH
						nw = nh * normRatio
					}
					x0, y0 = x1-nw, y1-nh
				case handleNE:
					maxW, maxH := 1-c.origX, c.origY+c.origH
					if nw > maxW {
						nw = maxW
						nh = nw / normRatio
					}
					if nh > maxH {
						nh = maxH
						nw = nh * normRatio
					}
					x1, y0 = x0+nw, y1-nh
				case handleSW:
					maxW, maxH := c.origX+c.origW, 1-c.origY
					if nw > maxW {
						nw = maxW
						nh = nw / normRatio
					}
					if nh > maxH {
						nh = maxH
						nw = nh * normRatio
					}
					x0, y1 = x1-nw, y0+nh
				case handleSE:
					maxW, maxH := 1-c.origX, 1-c.origY
					if nw > maxW {
						nw = maxW
						nh = nw / normRatio
					}
					if nh > maxH {
						nh = maxH
						nw = nh * normRatio
					}
					x1, y1 = x0+nw, y0+nh
				}
			}
		}

		c.rectX = max(0, min(1-minNorm, x0))
		c.rectY = max(0, min(1-minNorm, y0))
		c.rectW = max(minNorm, min(1-c.rectX, x1-c.rectX))
		c.rectH = max(minNorm, min(1-c.rectY, y1-c.rectY))
		c.useRect = true
		return true

	case myui.PointerRelease, myui.PointerCancel:
		if c.drag != handleNone {
			c.drag = handleNone
			return true
		}
	}
	return false
}

// PreviewPanel renders an interactive drag-to-crop viewport directly over the uncropped source image.
func (t *CropTool) PreviewPanel(a *App) {
	t.ensure()
	t.canvas.ensure()
	st := styles()
	if t.canvas.toolbarRev == nil {
		t.canvas.toolbarRev = myui.NewSignal(uint64(0))
	}
	bumpToolbar := func() {
		t.canvas.toolbarRev.Set(t.canvas.toolbarRev.Peek() + 1)
		t.canvas.handle.Repaint()
	}

	myui.Watch(func() uint64 {
		return uint64(a.panelRev()) + a.previewRevSig.Get()
	}, func(_, _ uint64) {
		src := a.SourcePreview()
		if src == nil {
			return
		}
		path := a.selectedPreviewPath()
		sourceChanged := path != t.canvas.lastSource
		if sourceChanged {
			if t.individual && t.canvas.lastSource != "" && t.canvas.useRect {
				if t.frames == nil {
					t.frames = map[string][4]float64{}
				}
				t.frames[t.canvas.lastSource] = [4]float64{t.canvas.rectX, t.canvas.rectY, t.canvas.rectW, t.canvas.rectH}
			}
			t.canvas.lastSource = path
			t.canvas.useRect = false
		}
		r := t.ratioValue()
		t.canvas.syncFromRatio(r.W, r.H, anchorPosition(t.anchor), src.Bounds().Dx(), src.Bounds().Dy(), sourceChanged)
		if f, ok := t.frames[path]; ok && t.individual && sourceChanged {
			t.canvas.rectX, t.canvas.rectY, t.canvas.rectW, t.canvas.rectH = f[0], f[1], f[2], f[3]
			t.canvas.useRect = true
		}
		t.canvas.handle.Repaint()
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
			icons.View(icons.Crop()).Style(s.Width(13), s.Height(13), s.NoShrink(true), s.TextColor(st.TextDim))
			myui.Text("裁剪").Style(s.FontSize(11), s.FontWeight(500), s.TextColor(st.TextSub), s.NoWrap(true))
			myui.Spacer().Style(s.Grow(1))
			myui.Dynamic(func() {
				_ = t.canvas.toolbarRev.Get()
				_ = a.panelRev()
				_ = a.previewRevSig.Get()
				previewToolChip(st, "自由", icons.Maximize2(), t.canvas.freeform, "自由比例拖动裁剪框", func() {
					t.canvas.freeform = !t.canvas.freeform
					if !t.canvas.freeform {
						if src := a.SourcePreview(); src != nil {
							r := t.ratioValue()
							t.canvas.syncFromRatio(r.W, r.H, anchorPosition(t.anchor), src.Bounds().Dx(), src.Bounds().Dy(), true)
						}
					}
					bumpToolbar()
				})
				previewToolChip(st, "网格", icons.Grid3x3(), t.canvas.showGrid, "显示三分参考线", func() {
					t.canvas.showGrid = !t.canvas.showGrid
					bumpToolbar()
				})
				previewToolChip(st, "复位", icons.RotateCcw(), false, "重置裁剪框", func() {
					t.canvas.useRect = false
					delete(t.frames, t.canvas.lastSource)
					if src := a.SourcePreview(); src != nil {
						r := t.ratioValue()
						t.canvas.syncFromRatio(r.W, r.H, anchorPosition(t.anchor), src.Bounds().Dx(), src.Bounds().Dy(), true)
					}
					bumpToolbar()
				})
				if src := a.SourcePreview(); src != nil {
					sb := src.Bounds()
					cw := max(1, int(t.canvas.rectW*float64(sb.Dx())+0.5))
					ch := max(1, int(t.canvas.rectH*float64(sb.Dy())+0.5))
					cb := myui.Current().Clipboard()
					previewToolChip(st, "复制", icons.ClipboardCopy(), false, "复制裁剪结果 (Ctrl+C)", func() {
						if out, err := engine.RenderCropImage(src, t.request()); err == nil && out != nil {
							a.copyImageToClipboard(out, cb)
						}
					})
					myui.Row().Style(s.NoShrink(true), s.Padding(2, 7, 2, 7), s.Radius(6), s.Background(st.Card), s.BorderWidth(1), s.BorderColor(st.DividerTop)).Children(func() {
						myui.Textf("%d × %d", cw, ch).Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(st.TextSub), s.NoWrap(true))
					})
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

		stage.OnPointer(func(ev myui.PointerEvent) {
			src := a.SourcePreview()
			if src == nil {
				return
			}
			sb := src.Bounds()
			bounds := t.canvas.handle.Bounds()
			imgRect := previewFitRect(myui.Rect{W: bounds.W, H: bounds.H}, sb.Dx(), sb.Dy())
			var lockedAspect float64
			if !t.canvas.freeform {
				r := t.ratioValue()
				if r.W > 0 && r.H > 0 {
					lockedAspect = float64(r.W) / float64(r.H)
				}
			}
			if t.canvas.applyDrag(ev, imgRect, sb.Dx(), sb.Dy(), lockedAspect) {
				if ev.Kind == myui.PointerRelease {
					t.RecordHistory()
					bumpToolbar()
				} else {
					t.canvas.handle.Repaint()
				}
			}
		})

		stage.Draw(func(p *myui.Painter, bounds myui.Rect) {
			drawCheckerboard(p, bounds, st.Dark)
			src := a.SourcePreview()
			if src == nil {
				return
			}
			sb := src.Bounds()
			r := t.ratioValue()
			t.canvas.syncFromRatio(r.W, r.H, anchorPosition(t.anchor), sb.Dx(), sb.Dy(), false)
			imgRect := previewFitRect(bounds, sb.Dx(), sb.Dy())
			if imgRect.W <= 0 || imgRect.H <= 0 {
				return
			}
			bmp := t.canvas.bmp.get(src)
			if bmp != nil {
				bw, bh := bmp.Size()
				p.ImageRegion(bmp, myui.Rect{W: float32(bw), H: float32(bh)}, imgRect, myui.ImageOptions{})
			}
			cropRect := myui.Rect{
				X: imgRect.X + float32(t.canvas.rectX)*imgRect.W,
				Y: imgRect.Y + float32(t.canvas.rectY)*imgRect.H,
				W: float32(t.canvas.rectW) * imgRect.W,
				H: float32(t.canvas.rectH) * imgRect.H,
			}
			drawScrimAround(p, imgRect, cropRect, s.RGBA(0, 0, 0, 0.50))
			if t.canvas.showGrid {
				drawRuleOfThirds(p, cropRect, s.RGBA(255, 255, 255, 0.45))
			}
			p.Border(cropRect, s.RGB(255, 255, 255), 1.5, 0)
			p.Border(myui.Rect{X: cropRect.X - 1, Y: cropRect.Y - 1, W: cropRect.W + 2, H: cropRect.H + 2}, st.Brand, 1, 0)
			drawCornerHandles(p, cropRect, s.RGB(255, 255, 255), st.Brand, true)
		})
	})
}
