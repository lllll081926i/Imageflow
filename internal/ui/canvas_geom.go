package ui

import (
	"image"
	"math"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// bitmapSlot caches a single GPU Bitmap and updates it in-place when src changes.
type bitmapSlot struct {
	bmp *myui.Bitmap
	src image.Image
}

func (b *bitmapSlot) get(img image.Image) *myui.Bitmap {
	if img == nil {
		b.bmp = nil
		b.src = nil
		return nil
	}
	if img != b.src {
		if b.bmp != nil {
			b.bmp.Update(img)
		} else {
			b.bmp = myui.NewBitmap(img)
		}
		b.src = img
	}
	return b.bmp
}

func (b *bitmapSlot) clear() {
	b.bmp = nil
	b.src = nil
}

// canvasHandleID identifies which handle or interior region of a box is being dragged.
type canvasHandleID int

const (
	handleNone canvasHandleID = iota
	handleMove
	handleNW
	handleN
	handleNE
	handleE
	handleSE
	handleS
	handleSW
	handleW
)

// hitBoxHandles tests the 8 handles (or 4 corners if cornersOnly) and interior of box in screen coords.
func hitBoxHandles(px, py float32, box myui.Rect, tol float32, cornersOnly bool) canvasHandleID {
	near := func(ax, ay float32) bool {
		return math.Abs(float64(px-ax)) <= float64(tol) && math.Abs(float64(py-ay)) <= float64(tol)
	}
	x0, y0 := box.X, box.Y
	x1, y1 := box.X+box.W, box.Y+box.H
	xm, ym := (x0+x1)/2, (y0+y1)/2

	switch {
	case near(x0, y0):
		return handleNW
	case near(x1, y0):
		return handleNE
	case near(x1, y1):
		return handleSE
	case near(x0, y1):
		return handleSW
	}
	if !cornersOnly {
		switch {
		case near(xm, y0):
			return handleN
		case near(x1, ym):
			return handleE
		case near(xm, y1):
			return handleS
		case near(x0, ym):
			return handleW
		}
	}
	if px >= x0 && px <= x1 && py >= y0 && py <= y1 {
		return handleMove
	}
	return handleNone
}

// drawScrimAround paints a darkened overlay around keep inside outer.
func drawScrimAround(p *myui.Painter, outer, keep myui.Rect, scrim s.Color) {
	if keep.Y > outer.Y {
		p.Fill(myui.Rect{X: outer.X, Y: outer.Y, W: outer.W, H: keep.Y - outer.Y}, scrim, 0)
	}
	bottom := keep.Y + keep.H
	if bottom < outer.Y+outer.H {
		p.Fill(myui.Rect{X: outer.X, Y: bottom, W: outer.W, H: outer.Y + outer.H - bottom}, scrim, 0)
	}
	if keep.X > outer.X {
		p.Fill(myui.Rect{X: outer.X, Y: keep.Y, W: keep.X - outer.X, H: keep.H}, scrim, 0)
	}
	right := keep.X + keep.W
	if right < outer.X+outer.W {
		p.Fill(myui.Rect{X: right, Y: keep.Y, W: outer.X + outer.W - right, H: keep.H}, scrim, 0)
	}
}

// drawRuleOfThirds draws a 3x3 composition grid inside r.
func drawRuleOfThirds(p *myui.Painter, r myui.Rect, line s.Color) {
	for _, f := range []float32{1.0 / 3.0, 2.0 / 3.0} {
		p.Fill(myui.Rect{X: r.X + r.W*f, Y: r.Y, W: 1, H: r.H}, line, 0)
		p.Fill(myui.Rect{X: r.X, Y: r.Y + r.H*f, W: r.W, H: 1}, line, 0)
	}
}

// drawCornerHandles paints crisp square drag handles at corners (and optional edge midpoints).
func drawCornerHandles(p *myui.Painter, r myui.Rect, fill, stroke s.Color, edgeMidpoints bool) {
	const hs float32 = 8
	half := hs / 2
	pts := [][2]float32{
		{r.X, r.Y}, {r.X + r.W, r.Y}, {r.X + r.W, r.Y + r.H}, {r.X, r.Y + r.H},
	}
	if edgeMidpoints {
		pts = append(pts,
			[2]float32{r.X + r.W/2, r.Y},
			[2]float32{r.X + r.W, r.Y + r.H/2},
			[2]float32{r.X + r.W/2, r.Y + r.H},
			[2]float32{r.X, r.Y + r.H/2},
		)
	}
	for _, pt := range pts {
		hr := myui.Rect{X: pt[0] - half, Y: pt[1] - half, W: hs, H: hs}
		p.Fill(hr, fill, 2)
		p.Border(hr, stroke, 1.5, 2)
	}
}
