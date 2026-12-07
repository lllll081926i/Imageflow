package ui

import (
	"fmt"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
)

var (
	springTap = myui.ElementTransition{
		Animation: &snappySpring,
		Shadows:   true,
	}
	springSoft = myui.ElementTransition{
		Animation: &smoothCurve,
		Shadows:   true,
		Enter:     &myui.Motion{Y: 4, Opacity: 0.55, Scale: 0.995},
		Exit:      &myui.Motion{Opacity: 0},
	}
	revealMotion = myui.ElementTransition{
		Animation: &smoothCurve,
		Height:    true,
		Shadows:   true,
		Enter:     &myui.Motion{Opacity: 0, Collapse: true},
		Exit:      &myui.Motion{Opacity: 0, Collapse: true},
	}
	instantTransition = myui.ElementTransition{Duration: -1, Shadows: true}

	pressPose    = myui.Animation{Duration: 120 * time.Millisecond, Ease: myui.EaseOut}
	hoverPose    = myui.Animation{Duration: 160 * time.Millisecond, Ease: myui.EaseOut}
	snappySpring = myui.Animation{Spring: myui.SpringOptions{Duration: 180 * time.Millisecond, Bounce: 0.08}}
	smoothCurve  = myui.Animation{Duration: 200 * time.Millisecond, Ease: myui.EaseOut}
	controlCurve = myui.Animation{Duration: 140 * time.Millisecond, Ease: myui.EaseOut}
	shellCurve   = myui.Animation{Duration: 220 * time.Millisecond, Ease: myui.EaseInOut}

	motionReduced bool
)

func pressFeedback(e myui.Element, pressed bool, scale float32) myui.Element {
	if motionReduced {
		return e
	}
	pose := myui.Pose{}
	if pressed {
		pose.Scale = scale
	}
	return e.AnimatePose(pose, pressPose)
}

func hoverFeedback(e myui.Element, hovered bool, y, scale float32) myui.Element {
	if motionReduced {
		return e
	}
	pose := myui.Pose{}
	if hovered {
		pose.Y = y
		pose.Scale = scale
	}
	return e.AnimatePose(pose, hoverPose)
}

func revealBlock(c *myui.Context, key string, body func()) {
	myui.Column(c).FillWidth().Gap(10).Key(key).Clip().
		Transition(motion(revealMotion)).Children(body)
}

func motion(preset myui.ElementTransition) myui.ElementTransition {
	if motionReduced {
		return instantTransition
	}
	return preset
}

func label(c *myui.Context, text string) {
	st := styles(c)
	myui.Text(c, text).FontSize(12).FontWeight(500).TextColor(st.TextSub)
}

func labeledField(c *myui.Context, title string, body func()) {
	myui.Column(c).FillWidth().Gap(6).Children(func() {
		if title != "" {
			label(c, title)
		}
		body()
	})
}

func labeledText(c *myui.Context, title string, value *string, placeholder string) {
	labeledField(c, title, func() { textField(c, value, placeholder) })
}

func labeledNumber(c *myui.Context, title string, value *float64, lo, hi, step float64, placeholder string) {
	labeledField(c, title, func() { numberField(c, value, lo, hi, step, placeholder) })
}

func labeledMultiLine(c *myui.Context, title string, value *string, minRows, maxRows int, placeholder string) {
	labeledField(c, title, func() { multiLine(c, value, minRows, maxRows, placeholder) })
}

func labeledSelect(c *myui.Context, title string, selected *string, options []string) {
	labeledField(c, title, func() { selectField(c, selected, options) })
}

func labeledSegmented(c *myui.Context, title string, selected *int, options []string) {
	labeledField(c, title, func() { segmented(c, selected, options) })
}

func numberPair(c *myui.Context, t1 string, v1 *float64, lo1, hi1, step1 float64, t2 string, v2 *float64, lo2, hi2, step2 float64) {
	grid2(c, func() {
		labeledNumber(c, t1, v1, lo1, hi1, step1, "")
		labeledNumber(c, t2, v2, lo2, hi2, step2, "")
	})
}

func hexColorField(c *myui.Context, title string, value *myui.Color) {
	labeledField(c, title, func() { colorField(c, value) })
}

func emptyRowHint(c *myui.Context, text string) {
	myui.Text(c, text).FontSize(11.5).TextColor(styles(c).TextDim)
}

func pathPickerField(c *myui.Context, st style, title string, value *string, placeholder string, btnText string, onPick func()) {
	labeledField(c, title, func() {
		myui.Row(c).FillWidth().AlignItems(myui.Center).Gap(8).Children(func() {
			myui.Box(c).Grow(1).Children(func() {
				textField(c, value, placeholder)
			})
			ghostButtonOfState(c, st, btnText, lucide.FolderOpen(), false, false, onPick)
		})
	})
}

func textField(c *myui.Context, value *string, placeholder string) {
	textFieldState(c, value, placeholder, false)
}

func textFieldState(c *myui.Context, value *string, placeholder string, invalid bool) {
	input := myui.TextInput(c, value).FillWidth().Height(38).PaddingX(12).
		Radius(styles(c).RadiusControl).FontSize(13).Placeholder(placeholder)
	styleFieldInput(c, input, invalid)
}

func styleFieldInput(c *myui.Context, input myui.Element, invalid bool) {
	st := styles(c)
	input.FocusRing(false).PlaceholderColor(st.TextDim).Invalid(invalid)
	switch {
	case input.IsDisabled():
		input.Cursor(myui.CursorNotAllowed).Background(st.Recessed).
			Border(1, st.Divider).TextColor(st.TextDim)
	case invalid:
		input.Background(st.Card).Border(1, st.Danger)
		if input.Focused() {
			input.Shadow(0, 0, 0, 2, myui.RGBA(st.Danger.R, st.Danger.G, st.Danger.B, 0.16))
		}
	case input.Focused():
		input.Background(st.Card).Border(1, st.Brand).
			Shadow(0, 0, 0, 2, myui.RGBA(st.Brand.R, st.Brand.G, st.Brand.B, 0.14))
	case input.Hovered():
		input.Background(st.Card).Border(1, st.TextDim)
	default:
		input.Background(st.Recessed).Border(1, st.Divider)
	}
}

func numberField(c *myui.Context, value *float64, lo, hi, step float64, placeholder string) {
	input := myui.NumberInput(c, value, lo, hi, step).FillWidth().Height(38).PaddingX(12).
		Radius(styles(c).RadiusControl).FontSize(13).Placeholder(placeholder)
	styleFieldInput(c, input, false)
}

func multiLine(c *myui.Context, value *string, minRows, maxRows int, placeholder string) {
	input := myui.TextArea(c, value).FillWidth().MinHeight(float32(minRows)*20).
		Padding(10).Radius(styles(c).RadiusControl).FontSize(13).Placeholder(placeholder)
	styleFieldInput(c, input, false)
}

func slider(c *myui.Context, value *float64, lo, hi, step float64) {
	st := styles(c)
	if step > 0 {
		*value = lo + roundTo(*value-lo, step)
	}
	track := myui.SliderBase(c, value, lo, hi).FillWidth().Height(22).
		PaddingX(8).Cursor(myui.CursorPointer).FocusRing(true).
		FocusRingColor(st.Brand).FocusRingOffset(2)
	track.Step(step)
	emphasis := float32(0)
	if track.Hovered() || track.Pressed() {
		emphasis = 1
	}
	if !motionReduced {
		emphasis = track.AnimateTo("knob-emphasis", emphasis, controlCurve)
	}
	bipolar := lo < 0 && hi > 0
	track.Draw(func(p *myui.Painter, r myui.Rect) {
		knob := float32(15)
		frac := float32(0)
		if hi > lo {
			frac = float32((*value - lo) / (hi - lo))
		}
		frac = max(float32(0), min(float32(1), frac))
		trackW := r.W - knob
		h := float32(4)
		cy := r.Y + r.H/2
		tx := r.X + knob/2
		p.Fill(myui.Rect{X: tx, Y: cy - h/2, W: trackW, H: h}, st.Divider, h/2)
		if bipolar {
			zf := float32(-lo / (hi - lo))
			fMin, fMax := min(frac, zf), max(frac, zf)
			if w := trackW * (fMax - fMin); w > 0.5 {
				p.Fill(myui.Rect{X: tx + trackW*fMin, Y: cy - h/2, W: w, H: h}, st.Brand, h/2)
			}
			zx := tx + trackW*zf
			p.Fill(myui.Rect{X: zx - 0.75, Y: cy - 4, W: 1.5, H: 8}, st.TextDim, 0.75)
		} else {
			p.Fill(myui.Rect{X: tx, Y: cy - h/2, W: trackW * frac, H: h}, st.Brand, h/2)
		}
		kx := tx + trackW*frac
		if emphasis > 0 {
			ring := 3.5 * emphasis
			p.Fill(myui.Rect{X: kx - knob/2 - ring, Y: cy - knob/2 - ring,
				W: knob + 2*ring, H: knob + 2*ring},
				myui.RGBA(st.Brand.R, st.Brand.G, st.Brand.B, 0.16), knob/2+ring)
		}
		p.Fill(myui.Rect{X: kx - knob/2, Y: cy - knob/2 + 1, W: knob, H: knob},
			myui.RGBA(0, 0, 0, 0.16), knob/2)
		thumbFill := myui.RGB(255, 255, 255)
		if st.Dark {
			thumbFill = myui.RGB(244, 245, 248)
		}
		p.Fill(myui.Rect{X: kx - knob/2, Y: cy - knob/2, W: knob, H: knob}, thumbFill, knob/2)
		p.Stroke(myui.Rect{X: kx - knob/2, Y: cy - knob/2, W: knob, H: knob}, st.Brand, knob/2, 1.5)
	})
}

func roundTo(v, step float64) float64 {
	return float64(int(v/step+0.5)) * step
}

func sliderRow(c *myui.Context, text string, value *float64, lo, hi, step float64, format string) {
	st := styles(c)
	myui.Column(c).FillWidth().Gap(6).Children(func() {
		myui.Row(c).FillWidth().AlignItems(myui.Center).Children(func() {
			myui.Text(c, text).FontSize(12).FontWeight(500).TextColor(st.TextSub)
			myui.Spacer(c).Grow(1)
			readout := fmt.Sprintf(format, *value)
			myui.Row(c).MinWidth(48).PaddingX(8).PaddingY(2).Radius(6).
				Justify(myui.Center).AlignItems(myui.Center).
				Background(st.Recessed).Border(1, st.DividerTop).Children(func() {
				myui.Text(c, readout).FontSize(11).FontWeight(600).TextColor(st.Text).NoWrap()
			})
		})
		slider(c, value, lo, hi, step)
	})
}

func segmented(c *myui.Context, selected *int, options []string) {
	segmentedSwitch(c, selected, options)
}

func choiceGrid(c *myui.Context, selected *int, options []string, columns int) {
	st := styles(c)
	myui.Grid(c).FillWidth().Columns(columns).Gap(6).Children(func() {
		for index, option := range options {
			c.Key(option)
			active := *selected == index
			button := myui.ButtonBase(c).FillWidth().Height(33).Radius(st.RadiusControl).
				Label(option).Cursor(myui.CursorPointer).FocusRingColor(st.Brand).
				Transition(motion(springTap))
			color := st.TextSub
			switch {
			case active:
				button.Gradient(st.Brand, st.BrandGradientTo, 90).
					Shadow(0, 2, 6, 0, st.BrandGlow)
				color = myui.RGB(255, 255, 255)
			case button.Pressed():
				button.Background(st.DividerTop).Border(1, st.Brand)
				color = st.Text
			case button.Hovered():
				button.Background(st.CardHover).Border(1, st.Brand)
				color = st.Text
			default:
				button.Background(st.Recessed).Border(1, st.Divider)
			}
			button = pressFeedback(button, button.Pressed(), 0.975)
			button.Center().Children(func() {
				weight := 500
				if active {
					weight = 600
				}
				myui.Text(c, option).FontSize(12).FontWeight(weight).TextColor(color).NoWrap()
			})
			if button.Clicked() {
				*selected = index
			}
		}
	})
}

func selectField(c *myui.Context, selected *string, options []string) {
	selectFieldState(c, selected, options, false)
}

func selectFieldState(c *myui.Context, selected *string, options []string, disabled bool) {
	st := styles(c)
	input := myui.Select(c, selected, options).FillWidth().Height(38).PaddingX(12).
		Radius(st.RadiusControl).FontSize(13).Disabled(disabled)
	if disabled {
		input.Cursor(myui.CursorNotAllowed)
	}
	styleFieldInput(c, input, false)
}

func switchField(c *myui.Context, on *bool, text string) {
	st := styles(c)
	row := myui.Row(c).FillWidth().Height(34).Gap(10).PaddingX(8).
		AlignItems(myui.Center).Radius(st.RadiusPill).
		Cursor(myui.CursorPointer).Transition(motion(springTap))
	if row.Hovered() {
		row.Background(st.Recessed)
	}
	row.Children(func() {
		sw := myui.Switch(c, on).Label(text)
		myui.Text(c, text).FontSize(12).TextColor(st.TextSub).LabelledBy(sw)
	})
}

func ghostButtonOfState(c *myui.Context, st style, text string, icon *myui.SVG, disabled, loading bool, onClick func()) myui.Element {
	unavailable := disabled || loading
	btn := myui.ButtonBase(c).Height(32).PaddingX(11).Radius(st.RadiusPill).Gap(5).
		AlignItems(myui.Center).Cursor(myui.CursorPointer).Label(text).
		Transition(motion(springTap)).Border(1, st.Divider).Background(st.Card)
	switch {
	case unavailable:
		btn.Disabled(true).Cursor(myui.CursorNotAllowed).Background(st.Recessed)
	case btn.Pressed():
		btn.Background(st.DividerTop).Border(1, st.BrandDeep)
	case btn.Hovered():
		btn.Background(st.Recessed).Border(1, st.Brand)
	}
	if !unavailable {
		btn = pressFeedback(btn, btn.Pressed(), 0.98)
	}
	foreground, secondary := st.Text, st.TextSub
	if unavailable {
		foreground, secondary = st.TextDim, st.TextDim
	}
	btn.Children(func() {
		if loading {
			loadingIcon(c, 13, secondary)
		} else if icon != nil {
			myui.Icon(c, icon).Width(13).Height(13).TextColor(secondary)
		}
		myui.Text(c, text).FontSize(12).TextColor(foreground).NoWrap()
	})
	if !unavailable && btn.Clicked() && onClick != nil {
		onClick()
	}
	return btn
}

func colorField(c *myui.Context, value *myui.Color) {
	st := styles(c)
	row := myui.Row(c).FillWidth().Height(38).AlignItems(myui.Center).Gap(8)
	hex := myui.Local(row, "color-text", func() colorText { return colorText{} })
	hex.dst = value
	hex.sync()
	row.Children(func() {
		myui.ColorWell(c, value).Size(58, 38).Justify(myui.Center).
			AlignItems(myui.Center).Radius(st.RadiusControl).
			Background(st.Recessed).Border(1, st.Divider)
		input := myui.TextInput(c, &hex.value).Grow(1).Height(38).
			PaddingX(10).Radius(st.RadiusControl).FontSize(12).
			Placeholder("#RRGGBB").Tooltip("支持 #RGB 或 #RRGGBB")
		_, valid := parseHex(hex.value)
		styleFieldInput(c, input, strings.TrimSpace(hex.value) != "" && !valid)
		hex.sync()
	})
}

type colorText struct {
	dst   *myui.Color
	value string
	last  myui.Color
	ready bool
}

func (t *colorText) sync() {
	if !t.ready {
		t.value = hexOf(*t.dst)
		t.last = *t.dst
		t.ready = true
		return
	}
	if *t.dst != t.last {
		t.value = hexOf(*t.dst)
		t.last = *t.dst
		return
	}
	if parsed, ok := parseHex(t.value); ok {
		if parsed != *t.dst {
			*t.dst = parsed
			t.last = parsed
		}
		t.value = hexOf(*t.dst)
	}
}

func parseHex(text string) (myui.Color, bool) {
	v := strings.TrimPrefix(strings.TrimSpace(text), "#")
	switch len(v) {
	case 3:
		v = string([]byte{v[0], v[0], v[1], v[1], v[2], v[2]})
	case 6:
	default:
		return myui.Color{}, false
	}
	var r, g, b uint8
	if _, err := fmt.Sscanf(v, "%02x%02x%02x", &r, &g, &b); err != nil {
		return myui.Color{}, false
	}
	return myui.RGB(r, g, b), true
}

func grid2(c *myui.Context, body func()) {
	myui.Grid(c).FillWidth().Columns(2).GapX(12).GapY(12).Children(body)
}

func sectionBox(c *myui.Context, title string, body func()) {
	st := styles(c)
	myui.Column(c).FillWidth().Gap(10).Padding(12).Radius(st.RadiusPanel).
		Border(1, st.DividerTop).Background(st.Section).Children(func() {
		if title != "" {
			myui.Row(c).FillWidth().AlignItems(myui.Center).Gap(7).Children(func() {
				myui.Row(c).Width(3).Height(11).Radius(2).Background(st.Brand).Opacity(0.85)
				myui.Text(c, title).FontSize(12).FontWeight(600).
					LetterSpacing(0.1).TextColor(st.Text)
			})
		}
		body()
	})
}

func sectionCard(c *myui.Context, title string, body func()) {
	st := styles(c)
	card := myui.Column(c).FillWidth().Gap(12).Padding(14).Radius(st.RadiusPanel).
		Border(1, st.DividerTop).Background(st.Card).Shadow(0, 1, 4, 0, st.CardShadow)
	card.Children(func() {
		if title != "" {
			myui.Row(c).FillWidth().AlignItems(myui.Center).Gap(7).Children(func() {
				myui.Row(c).Width(3).Height(11).Radius(2).Background(st.Brand).Opacity(0.85)
				myui.Text(c, title).FontSize(12).FontWeight(600).
					LetterSpacing(0.1).TextColor(st.Text)
			})
		}
		body()
	})
}

func drawCheckerboard(p *myui.Painter, r myui.Rect, dark bool) {
	c1, c2 := myui.RGB(255, 255, 255), myui.RGB(239, 239, 242)
	if dark {
		c1, c2 = myui.RGB(37, 37, 40), myui.RGB(30, 30, 33)
	}
	p.Fill(r, c1, 0)
	const tile = float32(10)
	cols := int((r.W + tile - 1) / tile)
	rows := int((r.H + tile - 1) / tile)
	for row := 0; row < rows; row++ {
		y := r.Y + float32(row)*tile
		h := min(tile, r.Y+r.H-y)
		for col := row & 1; col < cols; col += 2 {
			x := r.X + float32(col)*tile
			w := min(tile, r.X+r.W-x)
			if w > 0 && h > 0 {
				p.Fill(myui.Rect{X: x, Y: y, W: w, H: h}, c2, 0)
			}
		}
	}
}

func statusPill(c *myui.Context, text string, tint myui.Color) {
	myui.Row(c).PaddingX(8).PaddingY(3).Radius(999).Background(
		myui.Color{R: tint.R, G: tint.G, B: tint.B, A: 26},
	).Transition(motion(springSoft)).Children(func() {
		myui.Text(c, text).FontSize(11).FontWeight(600).TextColor(tint)
	})
}

func stateAlert(c *myui.Context, text string, tint myui.Color, icon *myui.SVG) {
	st := styles(c)
	myui.Row(c).FillWidth().Padding(10).Radius(st.RadiusPill).Gap(8).
		AlignItems(myui.Center).Background(myui.Color{R: tint.R, G: tint.G, B: tint.B, A: 20}).
		Border(1, myui.Color{R: tint.R, G: tint.G, B: tint.B, A: 42}).
		Role(myui.RoleStatus).Label(text).Children(func() {
		myui.Icon(c, icon).Width(14).Height(14).TextColor(tint)
		myui.Text(c, text).FontSize(11.5).TextColor(tint)
	})
}

func warnAlert(c *myui.Context, text string) {
	stateAlert(c, text, styles(c).Warning, lucide.TriangleAlert())
}

func loadingIcon(c *myui.Context, size float32, tint myui.Color) {
	icon := myui.Icon(c, lucide.LoaderCircle()).Width(size).Height(size).TextColor(tint)
	if !motionReduced {
		icon.Rotate(icon.Loop("spin", 900*time.Millisecond, myui.Linear) * 360)
	}
}

func primaryButton(c *myui.Context, st style, text string, icon *myui.SVG, disabled, loading bool, onClick func()) myui.Element {
	unavailable := disabled || loading
	btn := myui.ButtonBase(c).Height(42).PaddingX(20).Radius(st.RadiusControl).Gap(7).
		Justify(myui.Center).AlignItems(myui.Center).Cursor(myui.CursorPointer).
		Label(text).Transition(motion(springTap))
	switch {
	case unavailable:
		btn.Disabled(true).Cursor(myui.CursorNotAllowed).Background(st.Recessed).
			Border(1, st.Divider)
	case btn.Pressed():
		btn.Gradient(st.BrandDeep, st.BrandGradientTo, 90)
	case btn.Hovered():
		btn.Gradient(st.BrandHover, st.BrandGradientHov, 90).
			Shadow(0, 4, 12, 0, st.BrandGlow)
	default:
		btn.Gradient(st.Brand, st.BrandGradientTo, 90).
			Shadow(0, 4, 12, 0, st.BrandGlow)
	}
	if !unavailable {
		btn = pressFeedback(btn, btn.Pressed(), 0.985)
	}
	foreground := myui.RGB(255, 255, 255)
	if unavailable {
		foreground = mixColor(st.TextDim, st.TextSub, 0.35)
	}
	btn.Children(func() {
		if loading {
			loadingIcon(c, 15, foreground)
		} else if icon != nil {
			myui.Icon(c, icon).Width(15).Height(15).TextColor(foreground)
		}
		myui.Text(c, text).FontSize(13.5).FontWeight(600).TextColor(foreground).NoWrap()
	})
	if !unavailable && btn.Clicked() && onClick != nil {
		onClick()
	}
	return btn
}
