package ui

import (
	"fmt"
	"image"
	"math"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"
)

// previewViewport holds zoom, pan, and before/after split state for the shared preview stage.
type previewViewport struct {
	zoom            float64 // 1.0 = fit, up to 8.0 (target; wheel and double click move it)
	viewZoom        float64 // zoom shown on screen; follows zoom with previewZoomSpring
	centerX         float64
	centerY         float64
	split           float64
	splitMode       bool
	showOriginal    bool
	draggingSplit   bool
	panning         bool
	lastX, lastY    float32
	lastPath        string
	lastTool        string
	sourceBitmap    *myui.Bitmap
	sourceBitmapSrc image.Image
	stageHandle     myui.Element
	zoomAnim        *myui.Animated
}

func (v *previewViewport) ensure() {
	if v.zoom < 1 {
		v.zoom = 1
	}
	if v.split <= 0 || v.split >= 1 {
		v.split = 0.5
	}
	if v.centerX == 0 && v.centerY == 0 {
		v.centerX, v.centerY = 0.5, 0.5
	}
}

func (v *previewViewport) resetView() {
	v.zoom = 1
	v.centerX, v.centerY = 0.5, 0.5
	v.draggingSplit = false
	v.panning = false
}

func (v *previewViewport) syncContext(path, toolID string) {
	if v.lastPath != path || v.lastTool != toolID {
		v.lastPath = path
		v.lastTool = toolID
		v.resetView()
		v.splitMode = false
		v.showOriginal = false
		v.split = 0.5
	}
}

func (v *previewViewport) clampCenter() {
	if v.zoom <= 1 {
		v.centerX, v.centerY = 0.5, 0.5
		return
	}
	half := 0.5 / v.zoom
	v.centerX = max(half, min(1-half, v.centerX))
	v.centerY = max(half, min(1-half, v.centerY))
}

func (v *previewViewport) onScroll(ev myui.ScrollEvent) bool {
	v.ensure()
	delta := ev.DY
	if delta == 0 {
		delta = ev.DX
	}
	if delta == 0 {
		return false
	}
	factor := math.Pow(1.16, -float64(delta)/40.0)
	if ev.DY < 0 {
		factor = max(factor, 1.12)
	} else {
		factor = min(factor, 1.0/1.12)
	}
	next := max(1.0, min(8.0, v.zoom*factor))
	if math.Abs(next-1.0) < 0.04 {
		next = 1.0
	}
	if next == v.zoom {
		return false
	}
	v.zoom = next
	v.clampCenter()
	return true
}

func (v *previewViewport) onPointer(ev myui.PointerEvent, rect myui.Rect, canSplit bool) bool {
	v.ensure()
	if rect.W <= 0 || rect.H <= 0 {
		return false
	}
	switch ev.Kind {
	case myui.PointerPress:
		if ev.Clicks >= 2 && ev.Button == 0 {
			if v.zoom > 1.01 {
				v.resetView()
			} else {
				v.zoom = 2.0
				v.centerX = max(0.0, min(1.0, float64(ev.X-rect.X)/float64(rect.W)))
				v.centerY = max(0.0, min(1.0, float64(ev.Y-rect.Y)/float64(rect.H)))
				v.clampCenter()
			}
			return true
		}
		if canSplit && v.splitMode && ev.Button == 0 {
			boundary := rect.X + rect.W*float32(v.split)
			if v.zoom <= 1.01 || math.Abs(float64(ev.X-boundary)) <= 28 {
				v.draggingSplit = true
				v.split = max(0.04, min(0.96, float64(ev.X-rect.X)/float64(rect.W)))
				return true
			}
		}
		if v.zoom > 1.01 && (ev.Button == 0 || ev.Button == 1 || ev.Button == 2) {
			v.panning = true
			v.lastX, v.lastY = ev.X, ev.Y
			return true
		}
	case myui.PointerMove:
		if v.draggingSplit {
			v.split = max(0.04, min(0.96, float64(ev.X-rect.X)/float64(rect.W)))
			return true
		}
		if v.panning {
			dx := float64(ev.X-v.lastX) / float64(rect.W) / v.zoom
			dy := float64(ev.Y-v.lastY) / float64(rect.H) / v.zoom
			v.lastX, v.lastY = ev.X, ev.Y
			v.centerX -= dx
			v.centerY -= dy
			v.clampCenter()
			return true
		}
	case myui.PointerRelease, myui.PointerCancel:
		if v.draggingSplit || v.panning {
			v.draggingSplit = false
			v.panning = false
			return true
		}
	}
	return false
}

func (a *App) ensurePreviewBitmaps(img, src image.Image) (resultBmp, sourceBmp *myui.Bitmap) {
	if img != a.previewBitmapSrc {
		if a.previewBitmap != nil {
			a.previewBitmap.Update(img)
		} else {
			a.previewBitmap = myui.NewBitmap(img)
		}
		a.previewBitmapSrc = img
	}
	resultBmp = a.previewBitmap
	if src != nil && src != img {
		if src != a.previewView.sourceBitmapSrc {
			if a.previewView.sourceBitmap != nil {
				a.previewView.sourceBitmap.Update(src)
			} else {
				a.previewView.sourceBitmap = myui.NewBitmap(src)
			}
			a.previewView.sourceBitmapSrc = src
		}
		sourceBmp = a.previewView.sourceBitmap
	}
	return resultBmp, sourceBmp
}

func (a *App) renderInteractivePreview(st style, img image.Image, caption string) {
	v := &a.previewView
	v.ensure()
	toolID := ""
	if tool := a.ActiveTool(); tool != nil {
		toolID = tool.ID()
	}
	v.syncContext(a.selectedPreviewPath(), toolID)

	src := a.SourcePreview()
	canOriginal := src != nil && src != img && toolID != ToolStudio && toolID != ToolRichText
	canSplit := false
	if canOriginal {
		sb := src.Bounds()
		ib := img.Bounds()
		if sb.Dx() > 0 && sb.Dy() > 0 && ib.Dx() > 0 && ib.Dy() > 0 {
			srcAspect := float64(sb.Dx()) / float64(sb.Dy())
			imgAspect := float64(ib.Dx()) / float64(ib.Dy())
			canSplit = math.Abs(srcAspect-imgAspect) < 0.02*max(srcAspect, imgAspect)
		}
	}
	if !canOriginal {
		v.showOriginal = false
	}
	if !canSplit {
		v.splitMode = false
	}

	resultBmp, sourceBmp := a.ensurePreviewBitmaps(img, src)
	if !canOriginal {
		v.sourceBitmap = nil
		v.sourceBitmapSrc = nil
		sourceBmp = nil
	}
	// The zoomed picture follows the target through an animated value, so wheel
	// steps and double clicks glide at display cadence instead of jumping. The
	// animated value belongs to this mounted stage; a rebuild starts from the
	// current target.
	zoomAnim := myui.NewAnimated(float32(v.zoom), previewZoomSpring)
	v.zoomAnim = zoomAnim
	v.viewZoom = v.zoom
	viewRev := myui.NewSignal(0)
	bumpToolbar := func() {
		viewRev.Set(viewRev.Peek() + 1)
		v.stageHandle.Repaint()
	}
	repaintStage := func() {
		v.stageHandle.Repaint()
	}
	myui.Watch(zoomAnim.Get, func(z, _ float32) {
		v.viewZoom = float64(z)
		repaintStage()
	})

	var boxHandle myui.Element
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
	).Label("图片预览").Ref(&boxHandle).OnClick(func() { a.previewFocus.Focus() })

	imgW, imgH := img.Bounds().Dx(), img.Bounds().Dy()
	box.OnScroll(func(ev myui.ScrollEvent) bool {
		prevZoom := v.zoom
		if v.onScroll(ev) {
			zoomAnim.Set(float32(v.zoom))
			if (prevZoom > 1.01) != (v.zoom > 1.01) || math.Abs(v.zoom-prevZoom) >= 0.01 {
				bumpToolbar()
			} else {
				repaintStage()
			}
			return true
		}
		return false
	})
	box.OnPointer(func(ev myui.PointerEvent) {
		if ev.Kind == myui.PointerPress {
			a.previewFocus.Focus()
		}
		bb := boxHandle.Bounds()
		sb := v.stageHandle.Bounds()
		if sb.W <= 0 || sb.H <= 0 {
			return
		}
		localEv := ev
		localEv.X = ev.X - (sb.X - bb.X)
		localEv.Y = ev.Y - (sb.Y - bb.Y)
		if ev.Kind == myui.PointerPress && (localEv.X < 0 || localEv.Y < 0 || localEv.X > sb.W || localEv.Y > sb.H) {
			return
		}
		prevZoom := v.zoom
		rect := previewFitRect(myui.Rect{W: sb.W, H: sb.H}, imgW, imgH)
		if v.onPointer(localEv, rect, canSplit) {
			if v.zoom != prevZoom {
				zoomAnim.Set(float32(v.zoom))
				bumpToolbar()
			} else {
				repaintStage()
			}
		}
	})

	box.Children(func() {
		myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			icons.View(icons.Image()).Style(s.Width(13), s.Height(13), s.NoShrink(true), s.TextColor(st.TextDim))
			myui.Text("预览").Style(s.FontSize(11), s.FontWeight(500), s.TextColor(st.TextSub), s.NoWrap(true))
			a.previewMu.Lock()
			loading := a.previewLoading
			updating := a.studioPreviewBusy && a.studioToolID == toolID
			a.previewMu.Unlock()
			if loading {
				myui.Text("加载中…").Style(s.FontSize(11), s.TextColor(st.TextDim), s.NoWrap(true))
			} else if updating {
				myui.Text("更新中…").Style(s.FontSize(11), s.TextColor(st.TextDim), s.NoWrap(true))
			}
			if caption != "" {
				myui.Row().Style(s.Width(1), s.Height(10), s.NoShrink(true), s.Background(st.Divider), s.Margin(0, 2, 0, 2))
				myui.Text(caption).Style(s.Grow(1), s.MinWidth(0), s.FontSize(11), s.TextColor(st.TextDim), s.SingleLine(true)).Tooltip(caption).TooltipFollowsPointer()
			} else {
				myui.Spacer().Style(s.Grow(1))
			}

			myui.Dynamic(func() {
				_ = viewRev.Get()
				if v.zoom > 1.01 {
					previewToolChip(st, fmt.Sprintf("%.0f%%", v.zoom*100), nil, true, "双击或点击复位 100%", func() {
						v.resetView()
						zoomAnim.Set(1)
						bumpToolbar()
					})
				}
				if canSplit {
					previewToolChip(st, "对比", icons.Columns2(), v.splitMode, "拖动分屏对比原图与结果", func() {
						v.splitMode = !v.splitMode
						if v.splitMode {
							v.showOriginal = false
						}
						bumpToolbar()
					})
				}
				if canOriginal {
					previewToolChip(st, "原图", icons.Eye(), v.showOriginal, "切换查看原图", func() {
						v.showOriginal = !v.showOriginal
						if v.showOriginal {
							v.splitMode = false
						}
						bumpToolbar()
					})
				}
			})

			b := img.Bounds()
			cb := myui.Current().Clipboard()
			previewToolChip(st, "复制", icons.ClipboardCopy(), false, "复制 (Ctrl+C)", func() {
				a.copyImageToClipboard(img, cb)
			})
			myui.Row().Style(s.NoShrink(true), s.Padding(2, 7, 2, 7), s.Radius(6), s.Background(st.Card), s.BorderWidth(1), s.BorderColor(st.DividerTop)).Children(func() {
				myui.Textf("%d × %d", b.Dx(), b.Dy()).Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(st.TextSub), s.NoWrap(true))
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
			s.Dynamic(func() s.Attr {
				_ = viewRev.Get()
				if canSplit && v.splitMode {
					return s.Cursor(s.CursorResizeEW)
				}
				if v.zoom > 1.01 {
					return s.Cursor(s.CursorGrab)
				}
				return s.Attr{}
			}),
		).Label("预览图像").Ref(&v.stageHandle)

		stage.Draw(func(p *myui.Painter, bounds myui.Rect) {
			drawCheckerboard(p, bounds, st.Dark)
			if resultBmp == nil || imgW <= 0 || imgH <= 0 {
				return
			}
			displayZoom := v.viewZoom
			if displayZoom < 1 {
				displayZoom = v.zoom
			}
			region := normalizedRegion(v.centerX, v.centerY, displayZoom)
			drawBmpIn := func(bmp *myui.Bitmap, target myui.Rect) {
				if bmp == nil || target.W <= 0 || target.H <= 0 {
					return
				}
				bw, bh := bmp.Size()
				if bw <= 0 || bh <= 0 {
					return
				}
				srcRect := myui.Rect{
					X: region.X * float32(bw),
					Y: region.Y * float32(bh),
					W: region.W * float32(bw),
					H: region.H * float32(bh),
				}
				p.ImageRegion(bmp, srcRect, target, myui.ImageOptions{})
			}

			if canOriginal && v.showOriginal && sourceBmp != nil {
				sw, sh := sourceBmp.Size()
				drawBmpIn(sourceBmp, previewFitRect(bounds, sw, sh))
				return
			}
			rect := previewFitRect(bounds, imgW, imgH)
			if rect.W <= 0 || rect.H <= 0 {
				return
			}
			if canSplit && v.splitMode && sourceBmp != nil {
				drawBmpIn(sourceBmp, rect)
				boundary := rect.X + rect.W*float32(v.split)
				p.Clip(myui.Rect{X: boundary, Y: rect.Y, W: rect.X + rect.W - boundary, H: rect.H}, 0, func() {
					drawBmpIn(resultBmp, rect)
				})
				p.Fill(myui.Rect{X: boundary - 1, Y: rect.Y, W: 2, H: rect.H}, st.Brand, 0)
				handle := myui.Rect{X: boundary - 13, Y: rect.Y + rect.H/2 - 18, W: 26, H: 36}
				p.Fill(myui.Rect{X: handle.X, Y: handle.Y + 2, W: handle.W, H: handle.H}, s.RGBA(0, 0, 0, 0.20), 13)
				p.Fill(handle, st.Card, 13)
				p.Border(handle, st.Brand, 1.5, 13)
				for _, dx := range []float32{-3.5, 0, 3.5} {
					p.Fill(myui.Rect{X: boundary + dx - 0.75, Y: handle.Y + 11, W: 1.5, H: 14}, st.Brand, 1)
				}
				return
			}
			drawBmpIn(resultBmp, rect)
		})
	})
}

func previewToolChip(st style, text string, icon *icons.Glyph, active bool, tip string, onClick func()) {
	bg := st.Card
	border := st.DividerTop
	fg := st.TextSub
	if active {
		bg = st.BrandSoft
		border = st.Brand
		fg = st.BrandText
	}
	btn := myui.ButtonBase().Style(
		s.NoShrink(true),
		s.Padding(2, 7, 2, 7),
		s.Radius(6),
		s.Gap(4),
		s.Align(s.Center),
		s.Cursor(s.CursorPointer),
		s.Background(bg),
		s.BorderWidth(1),
		s.BorderColor(border),
		s.Hover(s.Background(st.Recessed), s.BorderColor(st.Brand), s.Shadow(s.BoxShadow{X: 0, Y: 2, Blur: 6, Spread: 0, Color: st.CardShadow})),
		motionPressedScale(0.95),
		motionAttr(springTapAttr),
	).Label(text).OnClick(onClick)
	if tip != "" {
		btn.Tooltip(tip)
	}
	btn.Children(func() {
		if icon != nil {
			icons.View(icon).Style(s.Width(11), s.Height(11), s.NoShrink(true), s.TextColor(fg))
		}
		myui.Text(text).Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(fg), s.NoWrap(true))
	})
}
