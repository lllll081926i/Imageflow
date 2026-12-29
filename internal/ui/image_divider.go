package ui

import (
	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// 保留按下位置与分屏线的距离，抓住边缘时手柄不会跳位。
func dividerOffset(x float32, r myui.Rect, split float64) float32 {
	delta := x - (r.X + r.W*float32(split))
	if delta < -16 || delta > 16 {
		return 0
	}
	return delta
}

func dividerPosition(x, offset float32, r myui.Rect) float64 {
	if x <= r.X {
		return 0
	}
	if x >= r.X+r.W {
		return 1
	}
	return min(1, max(0, float64((x-r.X-offset)/r.W)))
}

func dividerHover(el myui.Element) *myui.Animated {
	amount := myui.NewAnimated(0, controlCurve)
	el.OnHover(func(in bool) {
		if in {
			amount.Set(1)
		} else {
			amount.Set(0)
		}
	})
	myui.Watch(amount.Get, func(_, _ float32) { el.Repaint() })
	return amount
}

func drawImageDivider(p *myui.Painter, st style, r myui.Rect, x float32, hover float32, drag bool, after string) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	white := s.RGB(255, 255, 255)
	ink := s.RGBA(14, 23, 43, .74)
	p.Fill(myui.Rect{X: x - 2, Y: r.Y, W: 4, H: r.H}, s.RGBA(10, 20, 40, .27), 0)
	p.Fill(myui.Rect{X: x - 1, Y: r.Y, W: 2, H: r.H}, white, 0)
	if r.H > 92 {
		tag := func(left float32, text string) {
			w := float32(20 + len([]rune(text))*12)
			box := myui.Rect{X: left, Y: r.Y + 12, W: w, H: 24}
			p.Fill(box, ink, 12)
			p.TextColored(p.ShapeText(text, s.FontSize(12), w), left+10, box.Y+4, white, nil)
		}
		if x-r.X > 76 {
			tag(r.X+12, "原图")
		}
		w := float32(20 + len([]rune(after))*12)
		if r.X+r.W-x > w+30 {
			tag(r.X+r.W-12-w, after)
		}
	}
	if r.H < 40 || r.W < 44 {
		return
	}
	// 命中区独立于把手宽度，缩放后也保留两侧的抓取余量。
	radius := float32(12) + hover
	height := min(r.H-6, 60+4*hover)
	y := r.Y + r.H/2
	h := myui.Rect{X: x - radius, Y: y - height/2, W: radius * 2, H: height}
	p.Shadow(h, radius, 0, 2, 9, 0, s.RGBA(7, 17, 44, .28))
	p.Shadow(h, radius, 0, 0, 2, 0, s.RGBA(7, 17, 44, .18))
	top, bottom, arrow := white, s.RGB(239, 244, 255), st.BrandDeep
	rim := s.RGBA(255, 255, 255, .94)
	if st.Dark {
		top, bottom, arrow = s.RGB(58, 64, 83), s.RGB(31, 36, 51), white
		rim = s.RGBA(255, 255, 255, .58)
	}
	if drag {
		top, bottom, arrow = st.Brand, st.BrandGradientTo, white
	}
	p.FillGradient(h, myui.LinearGradient{From: top, To: bottom, Angle: 180}, radius)
	p.Border(h, rim, 1, radius)
	for _, side := range []float32{-1, 1} {
		tip := x + side*(7+hover)
		var chevron myui.Path
		chevron.MoveTo(tip-side*3.3, y-3.6).LineTo(tip, y).LineTo(tip-side*3.3, y+3.6)
		p.StrokePath(&chevron, 1.8, arrow)
		if height >= 54 {
			cy := y + side*(height/2-12)
			p.Fill(myui.Rect{X: x - 1, Y: cy - 4, W: 2, H: 8}, s.RGBA(arrow.R, arrow.G, arrow.B, .24), 1)
		}
	}
}
