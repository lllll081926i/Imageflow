package ui

import (
	"fmt"
	"image"
	"math"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"
)

// 接缝坐标仅供预览叠加，导出时保留原始画面。
type stitchPreview struct {
	image.Image
	seams []int
}

type previewViewport struct {
	zoom             float64 // 1.0 = fit, up to 8.0 (target; wheel and double click move it)
	viewZoom         float64 // zoom shown on screen; follows zoom with previewZoomSpring
	centerX          float64
	centerY          float64
	split            float64
	splitMode        bool
	splitReady       bool
	showOriginal     bool
	draggingSplit    bool
	splitOffset      float32
	panning          bool
	lastX, lastY     float32
	lastPath         string
	lastTool         string
	sourceBitmap     *myui.Bitmap
	sourceBitmapSrc  image.Image
	stageHandle      myui.Element
	zoomAnim         *myui.Animated
	anchorX, anchorY float64
}

func (v *previewViewport) ensure() {
	if v.zoom < 1 {
		v.zoom = 1
	}
	if (v.centerX == 0 && v.centerY == 0) || v.split < 0 || v.split > 1 {
		v.split = 0.5
	}
	if v.centerX == 0 && v.centerY == 0 {
		v.centerX, v.centerY = 0.5, 0.5
	}
}

func (v *previewViewport) resetView() {
	v.zoom = 1
	v.anchorX, v.anchorY = 0, 0
	v.centerX, v.centerY = 0.5, 0.5
	v.draggingSplit = false
	v.panning = false
}

func (v *previewViewport) syncContext(path, toolID string) {
	if v.lastPath != path || v.lastTool != toolID {
		v.splitReady = false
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
	next := min(8.0, max(1.0, v.zoom*zoomFactor(ev)))
	if math.Abs(next-1) < 1e-7 {
		next = 1
	}
	if next == v.zoom {
		return false
	}
	v.centerX += v.anchorX * (1/v.zoom - 1/next)
	v.centerY += v.anchorY * (1/v.zoom - 1/next)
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
			if v.zoom > 1.0001 {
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
			if ev.X < rect.X || ev.Y < rect.Y || ev.X > rect.X+rect.W || ev.Y > rect.Y+rect.H {
				return false
			}
			boundary := rect.X + rect.W*float32(v.split)
			if v.zoom <= 1.01 || math.Abs(float64(ev.X-boundary)) <= 28 {
				v.draggingSplit = true
				v.splitOffset = dividerOffset(ev.X, rect, v.split)
				v.split = dividerPosition(ev.X, v.splitOffset, rect)
				return true
			}
		}
		if v.zoom > 1.0001 && (ev.Button == 0 || ev.Button == 1 || ev.Button == 2) {
			v.panning = true
			v.lastX, v.lastY = ev.X, ev.Y
			return true
		}
	case myui.PointerMove:
		if v.draggingSplit {
			v.split = dividerPosition(ev.X, v.splitOffset, rect)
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
	// 长图分页仅改变视窗。保持复制和导出的原始分辨率。
	page := myui.NewSignal(0)
	pageCount := 1
	if toolID == ToolRichText {
		b := img.Bounds()
		if b.Dy() > b.Dx()*2 {
			pageCount = (b.Dy() + b.Dx()*2 - 1) / (b.Dx() * 2)
		}
	}

	src := a.SourcePreview()
	cut, isCut := a.ActiveTool().(*CutoutTool)
	editing := isCut && cut.editor.mode != 0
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
	if isCut && !cut.editor.maskOnly && !editing && (cut.autoTrim || cut.idPreset != 0 || cut.shadow || cut.outlineWidth > 0) {
		canSplit = false
	}
	if editing {
		canSplit = false
	}
	if !canSplit {
		v.splitMode = false
		if isCut {
			v.splitReady = false
		}
	} else if toolID == ToolCutout && !v.splitReady {
		v.splitReady = true
		v.splitMode = true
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
	setZoom := zoomAnim.Set
	v.zoomAnim = zoomAnim
	v.viewZoom = v.zoom
	viewRev := myui.NewSignal(0)
	zoomText := myui.NewSignal(v.zoom)
	bumpToolbar := func() {
		zoomText.Set(v.zoom)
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
	).Label("图片预览").Ref(&boxHandle).OnClick(func() {
		if canOriginal {
			boxHandle.Focus()
		} else {
			a.previewFocus.Focus()
		}
	})

	imgW, imgH := img.Bounds().Dx(), img.Bounds().Dy()
	holdingOriginal := false
	if canOriginal {
		box.Focusable().OnKey(func(ev myui.KeyEvent) bool {
			if ev.Key != myui.KeySpace {
				return false
			}
			holdingOriginal = true
			repaintStage()
			return true
		}).OnKeyUp(func(ev myui.KeyEvent) bool {
			if ev.Key != myui.KeySpace {
				return false
			}
			holdingOriginal = false
			repaintStage()
			return true
		}).OnFocusLeave(func() { holdingOriginal = false; repaintStage() })
	}
	box.OnScroll(func(ev myui.ScrollEvent) bool {
		if editing && cut.editor.pending != nil {
			return true
		}
		bb, sb := boxHandle.Bounds(), v.stageHandle.Bounds()
		v.anchorX, v.anchorY = zoomAnchor(ev.X+bb.X-sb.X, ev.Y+bb.Y-sb.Y, previewFitRect(myui.Rect{W: sb.W, H: sb.H}, imgW, imgH))
		if v.onScroll(ev) {
			setZoom(float32(v.zoom))
			zoomText.Set(v.zoom)
			return true
		}
		return false
	})
	box.OnPointer(func(ev myui.PointerEvent) {
		if ev.Kind == myui.PointerPress {
			if canOriginal {
				boxHandle.Focus()
			} else {
				a.previewFocus.Focus()
			}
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
		if editing && canOriginal && !v.showOriginal && !holdingOriginal && !v.panning && cut.editor.pointer(a, localEv, rect, v.visibleRegion()) {
			repaintStage()
			return
		}
		if v.onPointer(localEv, rect, canSplit) {
			if v.zoom != prevZoom {
				setZoom(float32(v.zoom))
				bumpToolbar()
			} else {
				repaintStage()
			}
		}
	})

	box.Children(func() {
		if pageCount > 1 {
			myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
				compactGhostButton(st, "上一段", nil, func() { page.Set(max(0, page.Peek()-1)) }).Disabled(func() bool { return page.Get() == 0 })
				myui.Text(func() string {
					if page.Get() == 0 {
						return "整张长图"
					}
					return fmt.Sprintf("第 %d / %d 段", page.Get(), pageCount)
				}).Style(s.FontSize(12), s.TextColor(st.TextSub))
				compactGhostButton(st, "下一段", nil, func() { page.Set(min(pageCount, page.Peek()+1)) }).Disabled(func() bool { return page.Get() == pageCount })
				compactGhostButton(st, "整图", nil, func() { page.Set(0) })
			})
			myui.Watch(page.Get, func(_, _ int) { v.resetView(); setZoom(1); zoomText.Set(1); repaintStage() })
		}
		myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			icons.View(icons.Image()).Style(s.Width(13), s.Height(13), s.NoShrink(true), s.TextColor(st.TextDim))
			size := myui.Current().Size()
			narrow := func() bool {
				w := size.Get().Width
				return w > 0 && w < 1230
			}
			if toolPreviewMode(toolID) == previewCompact && a.expandedPreview != nil {
				myui.DynamicOn(a.expandedPreview.Get, func(expanded bool) {
					label := "展开"
					if expanded {
						label = "收起"
					}
					glyph := icons.Maximize2()
					if expanded {
						glyph = icons.Minimize2()
					}
					previewToolChip(st, label, glyph, expanded, "调整预览区域大小", func() { a.expandedPreview.Set(!expanded) })
				})
			} else {
				myui.Show(func() bool { return !narrow() || caption == "" }, func() {
					myui.Text("预览").Style(s.FontSize(11), s.FontWeight(500), s.TextColor(st.TextSub), s.NoWrap(true))
				})
			}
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

			myui.ButtonBase().Label("重置视图").Tooltip("恢复适应窗口").Style(s.Height(21), s.Width(49), s.NoShrink(true), s.Justify(s.Center), s.Radius(6), s.Background(st.BrandSoft), s.Align(s.Center), s.Cursor(s.CursorPointer), motionAttr(springTapAttr)).OnClick(func() { v.resetView(); setZoom(1); zoomText.Set(1); repaintStage() }).Children(func() {
				myui.Text(func() string { return fmt.Sprintf("%.0f%%", zoomText.Get()*100) }).Style(s.FontSize(11), s.TextColor(st.BrandText))
			})
			myui.Dynamic(func() {
				_ = viewRev.Get()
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
					previewToolChip(st, "原图", icons.Eye(), v.showOriginal, "切换原图，聚焦预览后按住空格临时查看", func() {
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
			myui.DynamicOn(narrow, func(small bool) {
				if small {
					myui.ButtonBase().Label("复制预览").Tooltip("复制预览 (Ctrl+C)").Style(s.Width(24), s.Height(21), s.Justify(s.Center), s.Align(s.Center), s.Radius(6), s.Background(st.Card), s.Cursor(s.CursorPointer), s.Hover(s.Background(st.BrandSoft)), motionAttr(springTapAttr), motionPressedScale(.96)).OnClick(func() { a.copyImageToClipboard(img, cb) }).Children(func() {
						icons.View(icons.ClipboardCopy()).Style(s.Width(12), s.Height(12), s.TextColor(st.TextSub))
					})
					return
				}
				previewToolChip(st, "复制预览", icons.ClipboardCopy(), false, "复制当前预览分辨率的图片 (Ctrl+C)", func() {
					a.copyImageToClipboard(img, cb)
				})
			})
			myui.Row().Style(s.NoShrink(true), s.Padding(2, 7, 2, 7), s.Radius(6), s.Background(st.Card), s.BorderWidth(1), s.BorderColor(st.DividerTop)).Children(func() {
				w, h := b.Dx(), b.Dy()
				if isCut && cut.preview != nil && cut.preview.image == img {
					w, h = cut.preview.width, cut.preview.height
				}
				myui.Textf("%d × %d", w, h).Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(st.TextSub), s.NoWrap(true))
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

		hover := dividerHover(stage)
		stage.Draw(func(p *myui.Painter, bounds myui.Rect) {
			p.Fill(bounds, st.Recessed, 0)
			if resultBmp == nil || imgW <= 0 || imgH <= 0 {
				return
			}
			region := v.visibleRegion()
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
				drawCheckerboard(p, target, st.Dark)
				p.ImageRegion(bmp, srcRect, target, myui.ImageOptions{})
				p.Border(target, st.DividerTop, 1, 0)
			}

			if canOriginal && (v.showOriginal || holdingOriginal) && sourceBmp != nil {
				sw, sh := sourceBmp.Size()
				drawBmpIn(sourceBmp, previewFitRect(bounds, sw, sh))
				return
			}
			rect := previewFitRect(bounds, imgW, imgH)
			if i := page.Peek(); i > 0 {
				fraction := 1 / float32(pageCount)
				rect = previewFitRect(bounds, imgW, max(1, imgH/pageCount))
				region.Y = (float32(i-1) + region.Y) * fraction
				region.H *= fraction
			}
			if rect.W <= 0 || rect.H <= 0 {
				return
			}
			if canSplit && v.splitMode && sourceBmp != nil {
				boundary := rect.X + rect.W*float32(v.split)
				if v.split > 0 {
					p.Clip(myui.Rect{X: rect.X, Y: rect.Y, W: boundary - rect.X, H: rect.H}, 0, func() { drawBmpIn(sourceBmp, rect) })
				}
				if v.split < 1 {
					p.Clip(myui.Rect{X: boundary, Y: rect.Y, W: rect.X + rect.W - boundary, H: rect.H}, 0, func() {
						drawBmpIn(resultBmp, rect)
					})
				}
				label := "处理后"
				if toolID == ToolCutout {
					label = "抠图后"
					if cut.editor.maskOnly {
						label = "蒙版"
					}
				}
				drawImageDivider(p, st, rect, boundary, hover.Peek(), v.draggingSplit, label)
				return
			}
			drawBmpIn(resultBmp, rect)
			if editing {
				cut.editor.draw(p, rect, region)
			}
			a.drawSliceGuides(p, rect, region, imgW, imgH)
			if stitched, ok := img.(*stitchPreview); ok {
				for _, y := range stitched.seams {
					yy := rect.Y + (float32(y)/float32(imgH)-region.Y)*rect.H/region.H
					if yy > rect.Y && yy < rect.Y+rect.H {
						p.Line(rect.X, yy, rect.X+rect.W, yy, 3, s.RGBA(255, 255, 255, .8))
						p.Line(rect.X, yy, rect.X+rect.W, yy, 1, st.Brand)
					}
				}
			}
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

func (v *previewViewport) visibleRegion() myui.Rect {
	z := v.viewZoom
	if z < 1 {
		z = v.zoom
	}
	offset := 1/v.zoom - 1/z
	return normalizedRegion(v.centerX+offset*v.anchorX, v.centerY+offset*v.anchorY, z)
}

// 缩放按累计位移计算，同一手势拆分为多次事件时保持目标倍率一致。
func zoomFactor(ev myui.ScrollEvent) float64 {
	delta := ev.DY
	if delta == 0 && !ev.Precise {
		delta = ev.DX
	}
	return math.Pow(1.16, -float64(delta)/40)
}

func zoomAnchor(x, y float32, r myui.Rect) (float64, float64) {
	if r.W <= 0 || r.H <= 0 || x < r.X || y < r.Y || x > r.X+r.W || y > r.Y+r.H {
		return 0, 0
	}
	return float64((x-r.X)/r.W) - .5, float64((y-r.Y)/r.H) - .5
}

// 仅绘制可见网格，不改动原图和导出像素。
func (a *App) drawSliceGuides(p *myui.Painter, rect, region myui.Rect, w, h int) {
	var rows, cols int
	var square bool
	switch t := a.ActiveTool().(type) {
	case *GridTool:
		rows, cols = t.grid, t.grid
	case *LayoutTool:
		rows, cols, square = t.rows, t.cols, t.square
	default:
		return
	}
	if rows < 1 || cols < 1 || region.W <= 0 || region.H <= 0 {
		return
	}
	x0, y0, sw, sh := 0, 0, w, h
	if square {
		sw = min(w, h)
		sh = sw
		x0 = (w - sw) / 2
		y0 = (h - sh) / 2
	}
	x := func(i int) float32 { return rect.X + (float32(x0+i*sw/cols)/float32(w)-region.X)*rect.W/region.W }
	y := func(i int) float32 { return rect.Y + (float32(y0+i*sh/rows)/float32(h)-region.Y)*rect.H/region.H }
	ink := s.RGBA(13, 24, 46, 0.74)
	white := s.RGB(255, 255, 255)
	p.Clip(rect, 0, func() {
		for r := 0; r < rows; r++ {
			for c := 0; c < cols; c++ {
				cell := myui.Rect{X: x(c), Y: y(r), W: x(c+1) - x(c), H: y(r+1) - y(r)}
				if cell.X+cell.W <= rect.X || cell.Y+cell.H <= rect.Y || cell.X >= rect.X+rect.W || cell.Y >= rect.Y+rect.H {
					continue
				}
				p.Border(cell, ink, 2, 0)
				p.Border(cell, white, 0.8, 0)
				if cell.W >= 52 && cell.H >= 36 {
					tag := myui.Rect{X: cell.X + 5, Y: cell.Y + 5, W: 35, H: 18}
					p.Fill(tag, ink, 5)
					layout := p.ShapeText(fmt.Sprintf("%02d", r*cols+c+1), s.FontSize(11), 32)
					p.TextColored(layout, tag.X+5, tag.Y+2, white, nil)
				}
			}
		}
	})
}
