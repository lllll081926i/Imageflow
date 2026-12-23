package ui

// segmented.go is the design system's switch: a recessed track with a raised
// pill that slides between segments.

import (
	"time"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// segmentSlide is the physical spring the indicator rides between segments.
var segmentSlide = myui.Animation{
	Spring: myui.SpringOptions{Duration: 180 * time.Millisecond, Bounce: 0.04},
	Oklab:  true,
}

// segmentCellMotion fades label color/opacity while the indicator slides, so the
// text never snaps between selected and resting states.
var segmentCellMotion = myui.Animate(&myui.Transition{Animation: controlCurve, Colors: true, Opacity: true})

// segmentedSwitch draws the switch and reports the chosen index.
func segmentedSwitch(selected *int, options []string) {
	segmentedSwitchSized(selected, options, nil, 30, 3, 12)
}

func segmentedSwitchCompact(selected *int, options []string) {
	segmentedSwitchSized(selected, options, nil, 22, 2, 11)
}

func segmentedSwitchOn(selected *int, options []string, onSelect func(int)) {
	segmentedSwitchSized(selected, options, onSelect, 30, 3, 12)
}

func segmentedSwitchSized(selected *int, options []string, onSelect func(int), cellHeight, pad, fontSize float32) {
	options = formatLabels(options)
	st := styles()
	if len(options) == 0 {
		return
	}
	if *selected < -1 || *selected >= len(options) {
		*selected = 0
	}

	selSig := bindControlSignal(selected)
	notify := onScopeChanged()
	var trackEl myui.Element
	posAnim := myui.AnimateTo(func() float32 {
		v := selSig.Get()
		if v < 0 {
			return 0
		}
		return float32(v)
	}, segmentSlide)

	myui.Effect(func() {
		v := selSig.Get()
		target := float32(max(0, v))
		if motionReduced {
			posAnim.Jump(target)
		} else {
			posAnim.Get()
		}
		if trackEl.Valid() {
			trackEl.Repaint()
		}
	})

	track := myui.Row().Ref(&trackEl).Style(
		s.Width(s.Fill),
		s.Padding(pad),
		s.Radius(st.RadiusControl),
		s.Background(st.Recessed),
	).Label(func() string {
		idx := selSig.Get()
		if idx >= 0 && idx < len(options) {
			return options[idx]
		}
		return ""
	})

	track.Draw(func(p *myui.Painter, r myui.Rect) {
		if selSig.Peek() < 0 {
			return
		}
		n := float32(len(options))
		pill := (r.W - pad*2) / n
		if pill <= 0 {
			return
		}
		cur := float32(selSig.Peek())
		if !motionReduced {
			cur = posAnim.Peek()
		}
		x := r.X + pad + cur*pill
		pillRect := myui.Rect{X: x, Y: r.Y + pad, W: pill, H: r.H - pad*2}
		p.Shadow(pillRect, st.RadiusPill, 0, 1, 3, 0, s.RGBA(0, 0, 0, 0.08))
		p.Fill(pillRect, st.Card, st.RadiusPill)
		p.Border(pillRect, st.Divider, 1, st.RadiusPill)
	})

	track.Children(func() {
		for i, option := range options {
			index := i
			cell := myui.ButtonBase().Style(
				s.Grow(1),
				s.Height(cellHeight),
				s.Radius(st.RadiusPill),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Cursor(s.CursorPointer),
				s.Dynamic(func() s.Attr {
					if selSig.Get() == index {
						return s.Attr{}
					}
					return s.Of(
						s.Hover(s.Opacity(0.85)),
						s.Pressed(s.Opacity(0.65)),
					)
				}),
				motionAttr(segmentCellMotion),
			).Label(option).FocusRingColor(st.Brand).FocusRingOffset(1)

			cell.Children(func() {
				myui.Text(option).Style(
					s.FontSize(fontSize),
					s.NoWrap(true),
					s.Dynamic(func() s.Attr {
						if selSig.Get() == index {
							return s.Of(s.FontWeight(600), s.TextColor(st.Text))
						}
						return s.Of(s.FontWeight(500), s.TextColor(st.TextSub))
					}),
					motionAttr(segmentCellMotion),
				)
			})
			cell.OnClick(func() {
				*selected = index
				selSig.Set(index)
				if onSelect != nil {
					onSelect(index)
				}
				notify()
			})
		}
	})
}

func formatLabels(options []string) []string {
	out := append([]string(nil), options...)
	for i, x := range out {
		switch x {
		case "jpg", "jpeg", "JPEG":
			out[i] = "JPG"
		case "png":
			out[i] = "PNG"
		case "webp", "WEBP":
			out[i] = "WebP"
		case "avif":
			out[i] = "AVIF"
		case "tiff":
			out[i] = "TIFF"
		case "bmp":
			out[i] = "BMP"
		case "ico":
			out[i] = "ICO"
		case "gif":
			out[i] = "GIF"
		case "apng":
			out[i] = "APNG"
		}
	}
	return out
}
