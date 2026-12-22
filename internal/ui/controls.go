package ui

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"
)

var (
	// 物理弹簧动效预设：全界面采用速度连续的解析弹簧 + Oklab 感知色彩插值。
	pressPose     = myui.Animation{Spring: myui.SpringOptions{Duration: 200 * time.Millisecond, Bounce: 0.16}, Oklab: true}
	hoverPose     = myui.Animation{Spring: myui.SpringOptions{Duration: 260 * time.Millisecond, Bounce: 0.14}, Oklab: true}
	snappySpring  = myui.Animation{Spring: myui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: 0.16}, Oklab: true}
	smoothCurve   = myui.Animation{Spring: myui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0.10}, Oklab: true}
	controlCurve  = myui.Animation{Spring: myui.SpringOptions{Duration: 220 * time.Millisecond, Bounce: 0.14}, Oklab: true}
	shellCurve    = myui.Animation{Spring: myui.SpringOptions{Duration: 340 * time.Millisecond, Bounce: 0.10}, Oklab: true}
	elasticSpring = myui.Animation{Spring: myui.SpringOptions{Duration: 380 * time.Millisecond, Bounce: 0.22}, Oklab: true}
	// 预览缩放用低回弹弹簧，避免放大图片时出现明显过冲。
	previewZoomSpring = myui.Animation{Spring: myui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: 0.10}, Oklab: true}

	springTapAttr = s.Of(
		myui.Animate(&myui.Transition{
			Animation: snappySpring,
			Colors:    true,
			Shadow:    true,
			Pose:      true,
		}),
	)
	springSoftAttr = s.Of(
		myui.Animate(&myui.Transition{
			Animation: smoothCurve,
			Colors:    true,
			Opacity:   true,
			Shadow:    true,
			Pose:      true,
		}),
		s.Enter(s.Y(6), s.Opacity(0), s.Scale(0.985)),
		s.Exit(s.Opacity(0), s.Y(-4), s.Scale(0.985)),
	)
	springListRowAttr = s.Of(
		myui.Animate(&myui.Transition{
			Animation: snappySpring,
			Colors:    true,
			Opacity:   true,
			Shadow:    true,
			Pose:      true,
			Position:  true,
		}),
		s.Enter(s.Y(8), s.Opacity(0), s.Scale(0.97)),
		s.Exit(s.Opacity(0), s.Y(-6), s.Scale(0.97)),
	)
	springCardMotionAttr = s.Of(
		myui.Animate(&myui.Transition{
			Animation: smoothCurve,
			Colors:    true,
			Opacity:   true,
			Shadow:    true,
			Pose:      true,
		}),
	)
	revealMotionAttr = s.Of(
		myui.Animate(&myui.Transition{
			Animation: smoothCurve,
			Opacity:   true,
			Shadow:    true,
			Pose:      true,
		}),
		s.Enter(s.Opacity(0), s.Y(6), s.Scale(0.985), s.Collapse(true)),
		s.Exit(s.Opacity(0), s.Y(-4), s.Collapse(true)),
	)
	numericMotion = myui.ContentTransition{Animation: snappySpring, Numeric: true}
	fadeMotion    = myui.ContentTransition{Animation: smoothCurve}
	// Inputs animate hover/focus colors and the focus shadow instead of snapping
	// between two resolved styles on the same frame.
	fieldFocusMotion = myui.Animate(&myui.Transition{Animation: controlCurve, Colors: true, Shadow: true})

	motionReduced bool
)

type syncerEntry struct {
	id int
	fn func()
}

type controlScope struct {
	nextID   int
	syncers  []syncerEntry
	onChange func()
}

var (
	activeControlScope   *controlScope
	fallbackControlScope *controlScope
)

func currentControlScope() *controlScope {
	if activeControlScope != nil {
		return activeControlScope
	}
	return fallbackControlScope
}

func setFallbackControlScope(scope *controlScope) {
	prev := fallbackControlScope
	fallbackControlScope = scope
	myui.OnCleanup(func() {
		if fallbackControlScope == scope {
			fallbackControlScope = prev
		}
	})
}

func ensurePanelScope(a *App) (*controlScope, func()) {
	if activeControlScope != nil {
		return activeControlScope, func() {}
	}
	scope := &controlScope{onChange: func() { a.bumpPanel() }}
	prevActive := a.activePanelScope
	a.activePanelScope = scope
	setFallbackControlScope(scope)
	myui.OnCleanup(func() {
		if a.activePanelScope == scope {
			a.activePanelScope = prevActive
		}
	})
	return scope, beginControlScope(scope)
}

func beginControlScope(scope *controlScope) func() {
	prev := activeControlScope
	activeControlScope = scope
	return func() { activeControlScope = prev }
}

func (c *controlScope) addSyncer(fn func()) {
	if c == nil || fn == nil {
		return
	}
	c.nextID++
	id := c.nextID
	c.syncers = append(c.syncers, syncerEntry{id: id, fn: fn})
	myui.OnCleanup(func() {
		for i, entry := range c.syncers {
			if entry.id == id {
				c.syncers = append(c.syncers[:i], c.syncers[i+1:]...)
				return
			}
		}
	})
}

func (c *controlScope) syncAll() {
	if c == nil || len(c.syncers) == 0 {
		return
	}
	snapshot := append([]syncerEntry(nil), c.syncers...)
	for _, entry := range snapshot {
		if entry.fn != nil {
			entry.fn()
		}
	}
}

func notifyControlChanged() {
	if scope := currentControlScope(); scope != nil && scope.onChange != nil {
		scope.onChange()
	}
}

func bindControlSignal[T comparable](ptr *T) *myui.Signal[T] {
	sig := myui.NewSignal(*ptr)
	if scope := currentControlScope(); scope != nil {
		scope.addSyncer(func() {
			if *ptr != sig.Peek() {
				sig.Set(*ptr)
			}
		})
	}
	return sig
}

func onScopeChanged() func() {
	scope := currentControlScope()
	return func() {
		if scope != nil && scope.onChange != nil {
			scope.onChange()
		}
	}
}

func motionAttr(attr s.Attr) s.Attr {
	if motionReduced {
		return s.Attr{}
	}
	return attr
}

func motionPressedScale(scale float32) s.Attr {
	if motionReduced {
		return s.Attr{}
	}
	return s.Pressed(s.Scale(scale))
}

func hoverPoseAttr(y, scale float32) s.Attr {
	if motionReduced {
		return s.Attr{}
	}
	return s.Of(
		myui.Animate(&myui.Transition{Animation: hoverPose, Pose: true, Colors: true, Shadow: true}),
		s.Hover(s.Y(y), s.Scale(scale)),
		s.Pressed(s.Scale(0.985)),
	)
}

func revealBlock(key string, body func()) {
	myui.Column().Key(key).Style(
		s.Width(s.Fill),
		s.Gap(10),
		s.Overflow(s.Clip),
		motionAttr(revealMotionAttr),
	).Children(body)
}

func label(text string) {
	st := styles()
	myui.Text(text).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(st.TextSub))
}

func labeledField(title string, body func()) {
	myui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		if title != "" {
			label(title)
		}
		body()
	})
}

func labeledText(title string, value *string, placeholder string) {
	labeledField(title, func() { textField(value, placeholder) })
}

func labeledNumber(title string, value *float64, lo, hi, step float64, placeholder string) {
	labeledField(title, func() { numberField(value, lo, hi, step, placeholder) })
}

func labeledMultiLine(title string, value *string, minRows, maxRows int, placeholder string) {
	labeledField(title, func() { multiLine(value, minRows, maxRows, placeholder) })
}

func labeledSelect(title string, selected *string, options []string) {
	labeledField(title, func() { selectField(selected, options) })
}

func labeledSegmented(title string, selected *int, options []string) {
	labeledField(title, func() { segmented(selected, options) })
}

func labeledSegmentedOn(title string, selected *int, options []string, onSelect func(int)) {
	labeledField(title, func() { segmentedOn(selected, options, onSelect) })
}

func numberPair(t1 string, v1 *float64, lo1, hi1, step1 float64, t2 string, v2 *float64, lo2, hi2, step2 float64) {
	grid2(func() {
		labeledNumber(t1, v1, lo1, hi1, step1, "")
		labeledNumber(t2, v2, lo2, hi2, step2, "")
	})
}

func hexColorField(title string, value *s.Color) {
	labeledField(title, func() { colorField(value) })
}

func labeledColorFieldOn(title string, value *s.Color, onChange func(s.Color, string)) {
	labeledField(title, func() { colorFieldOn(value, onChange) })
}

func pathPickerField(st style, title string, value *string, placeholder string, btnText string, onPick func()) {
	labeledField(title, func() {
		myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			myui.Box().Style(s.Grow(1)).Children(func() {
				textField(value, placeholder)
			})
			ghostButtonOfState(st, btnText, icons.FolderOpen(), false, false, onPick)
		})
	})
}

func fieldStyleAttr(st style, invalid bool) s.Attr {
	baseBorder := st.Divider
	hoverBorder := st.TextDim
	focusBorder := st.Brand
	focusShadow := s.RGBA(st.Brand.R, st.Brand.G, st.Brand.B, 0.14)
	if invalid {
		baseBorder = st.Danger
		hoverBorder = st.Danger
		focusBorder = st.Danger
		focusShadow = s.RGBA(st.Danger.R, st.Danger.G, st.Danger.B, 0.16)
	}
	return s.Of(
		s.PlaceholderColor(st.TextDim),
		s.Background(st.Recessed),
		s.BorderWidth(1),
		s.BorderColor(baseBorder),
		s.Hover(s.Background(st.Card), s.BorderColor(hoverBorder)),
		s.Focused(
			s.Background(st.Card),
			s.BorderColor(focusBorder),
			s.Shadow(s.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 2, Color: focusShadow}),
		),
		s.Disabled(
			s.Cursor(s.CursorNotAllowed),
			s.Background(st.Recessed),
			s.BorderColor(st.Divider),
			s.TextColor(st.TextDim),
		),
		motionAttr(fieldFocusMotion),
	)
}

func textField(value *string, placeholder string) {
	textFieldState(value, placeholder, false)
}

func textFieldState(value *string, placeholder string, invalid bool) {
	st := styles()
	sig := bindControlSignal(value)
	notify := onScopeChanged()
	el := myui.TextInput(sig).
		Placeholder(placeholder).
		Style(
			s.Width(s.Fill),
			s.Height(38),
			s.Padding(0, 12, 0, 12),
			s.Radius(st.RadiusControl),
			s.FontSize(13),
			fieldStyleAttr(st, invalid),
		).
		FocusRing(false).
		Invalid(invalid)
	el.OnChange(func() {
		*value = sig.Peek()
		notify()
	})
}

func numberField(value *float64, lo, hi, step float64, placeholder string) {
	st := styles()
	sig := bindControlSignal(value)
	notify := onScopeChanged()
	el := myui.NumberInput(sig, lo, hi, step).
		Label(placeholder).
		Style(
			s.Width(s.Fill),
			s.Height(38),
			s.Padding(0, 12, 0, 12),
			s.Radius(st.RadiusControl),
			s.FontSize(13),
			fieldStyleAttr(st, false),
		).
		FocusRing(false)
	el.OnChange(func() {
		*value = sig.Peek()
		notify()
	})
}

func multiLine(value *string, minRows, maxRows int, placeholder string) {
	st := styles()
	sig := bindControlSignal(value)
	notify := onScopeChanged()
	el := myui.TextArea(sig).
		Placeholder(placeholder).
		Lines(minRows, maxRows).
		Style(
			s.Width(s.Fill),
			s.MinHeight(float32(minRows)*20),
			s.Padding(10),
			s.Radius(st.RadiusControl),
			s.FontSize(13),
			fieldStyleAttr(st, false),
		).
		FocusRing(false)
	el.OnChange(func() {
		*value = sig.Peek()
		notify()
	})
}

func snapSliderValue(value *float64, lo, step float64) {
	if step > 0 {
		if snapped := lo + roundTo(*value-lo, step); snapped != *value {
			*value = snapped
		}
	}
}

func sliderWithSignal(sig *myui.Signal[float64], value *float64, lo, hi, step float64) {
	sliderWithSignalOn(sig, value, lo, hi, step, nil)
}

func sliderWithSignalOn(sig *myui.Signal[float64], value *float64, lo, hi, step float64, onChange func(float64)) {
	st := styles()
	notify := onScopeChanged()
	hovered := myui.NewSignal(false)
	pressed := myui.NewSignal(false)
	emphasis := myui.AnimateTo(func() float32 {
		if hovered.Get() || pressed.Get() {
			return 1
		}
		return 0
	}, controlCurve)

	var trackEl myui.Element
	track := myui.SliderBase(sig, lo, hi, myui.SliderOptions{Step: step}).
		Ref(&trackEl).
		Style(s.Width(s.Fill), s.Height(22), s.Padding(0, 8, 0, 8), s.Cursor(s.CursorPointer)).
		FocusRing(true).
		FocusRingColor(st.Brand).
		FocusRingOffset(2)

	track.OnHover(func(in bool) { hovered.Set(in) })
	track.OnPointer(func(ev myui.PointerEvent) {
		switch ev.Kind {
		case myui.PointerPress:
			pressed.Set(true)
		case myui.PointerRelease, myui.PointerCancel:
			pressed.Set(false)
		}
	})
	track.OnChange(func() {
		v := sig.Peek()
		*value = v
		if onChange != nil {
			onChange(v)
		}
		notify()
	})

	myui.Effect(func() {
		sig.Get()
		if motionReduced {
			hovered.Get()
			pressed.Get()
		} else {
			emphasis.Get()
		}
		if trackEl.Valid() {
			trackEl.Repaint()
		}
	})

	bipolar := lo < 0 && hi > 0
	track.Draw(func(p *myui.Painter, r myui.Rect) {
		knob := float32(15)
		frac := float32(0)
		if hi > lo {
			frac = float32((sig.Peek() - lo) / (hi - lo))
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
		emph := float32(0)
		if motionReduced {
			if hovered.Peek() || pressed.Peek() {
				emph = 1
			}
		} else {
			emph = emphasis.Peek()
		}
		dk := knob
		if !motionReduced {
			dk = knob + 1.8*emph
		}
		if emph > 0 {
			ring := 4.0 * emph
			p.Fill(myui.Rect{X: kx - dk/2 - ring, Y: cy - dk/2 - ring,
				W: dk + 2*ring, H: dk + 2*ring},
				s.RGBA(st.Brand.R, st.Brand.G, st.Brand.B, 0.18*emph), dk/2+ring)
		}
		p.Fill(myui.Rect{X: kx - dk/2, Y: cy - dk/2 + 1, W: dk, H: dk},
			s.RGBA(0, 0, 0, 0.16), dk/2)
		thumbFill := s.RGB(255, 255, 255)
		if st.Dark {
			thumbFill = s.RGB(244, 245, 248)
		}
		p.Fill(myui.Rect{X: kx - dk/2, Y: cy - dk/2, W: dk, H: dk}, thumbFill, dk/2)
		p.Border(myui.Rect{X: kx - dk/2, Y: cy - dk/2, W: dk, H: dk}, st.Brand, 1.5, dk/2)
	})
}

func slider(value *float64, lo, hi, step float64) {
	snapSliderValue(value, lo, step)
	sig := bindControlSignal(value)
	sliderWithSignal(sig, value, lo, hi, step)
}

func roundTo(v, step float64) float64 {
	return float64(int(v/step+0.5)) * step
}

func sliderRow(text string, value *float64, lo, hi, step float64, format string) {
	sliderRowOn(text, value, lo, hi, step, format, nil)
}

func sliderRowOn(text string, value *float64, lo, hi, step float64, format string, onChange func(float64)) {
	st := styles()
	snapSliderValue(value, lo, step)
	sig := bindControlSignal(value)
	myui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		myui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			myui.Text(text).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(st.TextSub))
			myui.Spacer().Style(s.Grow(1))
			myui.Row().Style(
				s.MinWidth(48),
				s.Padding(2, 8, 2, 8),
				s.Radius(6),
				s.Justify(s.Center),
				s.Align(s.Center),
				s.Background(st.Recessed),
				s.BorderWidth(1),
				s.BorderColor(st.DividerTop),
				motionAttr(springTapAttr),
			).Children(func() {
				valText := myui.Text(func() string {
					return fmt.Sprintf(format, sig.Get())
				}).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(st.Text), s.NoWrap(true))
				if !motionReduced {
					valText.ContentTransition(numericMotion)
				}
			})
		})
		sliderWithSignalOn(sig, value, lo, hi, step, onChange)
	})
}

func segmented(selected *int, options []string) {
	segmentedSwitch(selected, options)
}

func segmentedOn(selected *int, options []string, onSelect func(int)) {
	segmentedSwitchOn(selected, options, onSelect)
}

func choiceGrid(selected *int, options []string, columns int) {
	choiceGridOn(selected, options, columns, nil)
}

func choiceGridOn(selected *int, options []string, columns int, onSelect func(int)) {
	st := styles()
	selSig := bindControlSignal(selected)
	notify := onScopeChanged()
	myui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(columns, s.Fr(1))), s.Gap(6)).Children(func() {
		for index, option := range options {
			idx := index
			labelText := option
			btn := myui.ButtonBase().Key(labelText).Style(
				s.Width(s.Fill),
				s.Height(33),
				s.Radius(st.RadiusControl),
				s.Cursor(s.CursorPointer),
				s.Align(s.Center),
				s.Justify(s.Center),
				motionAttr(springTapAttr),
				motionPressedScale(0.97),
				s.Dynamic(func() s.Attr {
					if selSig.Get() == idx {
						return s.Of(
							myui.GradientFill(myui.LinearGradient{From: st.Brand, To: st.BrandGradientTo, Angle: 90, Oklab: true}),
							s.Shadow(s.BoxShadow{X: 0, Y: 2, Blur: 6, Spread: 0, Color: st.BrandGlow}),
						)
					}
					return s.Of(
						s.Background(st.Recessed),
						s.BorderWidth(1),
						s.BorderColor(st.Divider),
						s.Hover(s.Background(st.CardHover), s.BorderColor(st.Brand)),
						s.Pressed(s.Background(st.DividerTop), s.BorderColor(st.Brand)),
					)
				}),
			).Label(labelText).FocusRingColor(st.Brand)

			btn.Children(func() {
				myui.Text(labelText).Style(
					s.FontSize(12),
					s.NoWrap(true),
					s.Dynamic(func() s.Attr {
						if selSig.Get() == idx {
							return s.Of(s.FontWeight(600), s.TextColor(s.RGB(255, 255, 255)))
						}
						return s.Of(
							s.FontWeight(500),
							s.TextColor(st.TextSub),
							s.Hover(s.TextColor(st.Text)),
							s.Pressed(s.TextColor(st.Text)),
						)
					}),
				)
			})
			btn.OnClick(func() {
				*selected = idx
				selSig.Set(idx)
				if onSelect != nil {
					onSelect(idx)
				}
				notify()
			})
		}
	})
}

func selectField(selected *string, options []string) {
	selectFieldOn(selected, options, false, nil)
}

func selectFieldState(selected *string, options []string, disabled bool) {
	selectFieldOn(selected, options, disabled, nil)
}

func selectFieldOn(selected *string, options []string, disabled bool, onChange func(string)) {
	st := styles()
	sig := bindControlSignal(selected)
	notify := onScopeChanged()
	el := myui.Select(sig, options).
		Style(
			s.Width(s.Fill),
			s.Height(38),
			s.Padding(0, 12, 0, 12),
			s.Radius(st.RadiusControl),
			s.FontSize(13),
			fieldStyleAttr(st, false),
			motionAttr(springTapAttr),
		).
		FocusRing(false).
		Disabled(disabled)
	el.OnChange(func() {
		v := sig.Peek()
		*selected = v
		if onChange != nil {
			onChange(v)
		}
		notify()
	})
}

func switchField(on *bool, text string) {
	st := styles()
	sig := bindControlSignal(on)
	notify := onScopeChanged()
	row := myui.Row().Style(
		s.Width(s.Fill),
		s.Height(34),
		s.Gap(10),
		s.Padding(0, 8, 0, 8),
		s.Align(s.Center),
		s.Radius(st.RadiusPill),
		s.Cursor(s.CursorPointer),
		motionAttr(springTapAttr),
		s.Hover(s.Background(st.Recessed)),
		motionPressedScale(0.985),
	)
	row.Children(func() {
		myui.Switch(sig, text).Style(
			s.Width(s.Fill),
			s.Gap(10),
			s.FontSize(12),
			s.TextColor(st.TextSub),
		).OnChange(func() {
			*on = sig.Peek()
			notify()
		})
	})
}

func ghostButtonOfState(st style, text string, icon *icons.Glyph, disabled, loading bool, onClick func()) myui.Element {
	return ghostButtonSized(st, text, icon, disabled, loading, 32, 11, 13, 12, onClick)
}

func compactGhostButton(st style, text string, icon *icons.Glyph, onClick func()) myui.Element {
	return ghostButtonSized(st, text, icon, false, false, 26, 8, 12, 11.5, onClick)
}

func ghostButtonSized(st style, text string, icon *icons.Glyph, disabled, loading bool, height, padX, iconSize, fontSize float32, onClick func()) myui.Element {
	unavailable := disabled || loading
	btn := myui.ButtonBase().Style(
		s.Height(height),
		s.Padding(0, padX, 0, padX),
		s.Radius(st.RadiusPill),
		s.Gap(4),
		s.Align(s.Center),
		s.NoShrink(true),
		s.Cursor(s.CursorPointer),
		s.BorderWidth(1),
		s.BorderColor(st.Divider),
		s.Background(st.Card),
		motionAttr(springTapAttr),
		s.Hover(s.Background(st.Recessed), s.BorderColor(st.Brand)),
		s.Pressed(s.Background(st.DividerTop), s.BorderColor(st.BrandDeep)),
		motionPressedScale(0.97),
		s.Disabled(s.Cursor(s.CursorNotAllowed), s.Background(st.Recessed), s.BorderColor(st.Divider)),
	).Label(text).Disabled(unavailable)

	foreground, secondary := st.Text, st.TextSub
	if unavailable {
		foreground, secondary = st.TextDim, st.TextDim
	}
	btn.Children(func() {
		if loading {
			loadingIcon(iconSize, secondary)
		} else if icon != nil {
			icons.View(icon).Style(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true), s.TextColor(secondary))
		}
		myui.Text(text).Style(s.FontSize(fontSize), s.TextColor(foreground), s.NoWrap(true))
	})
	if !unavailable && onClick != nil {
		btn.OnClick(onClick)
	}
	return btn
}

func colorField(value *s.Color) {
	colorFieldOn(value, nil)
}

func colorFieldOn(value *s.Color, onChange func(s.Color, string)) {
	st := styles()
	colSig := myui.NewSignal(*value)
	hexSig := myui.NewSignal(hexOf(*value))
	invalidSig := myui.NewSignal(false)
	notify := onScopeChanged()
	if scope := currentControlScope(); scope != nil {
		scope.addSyncer(func() {
			if *value != colSig.Peek() {
				colSig.Set(*value)
				hexSig.Set(hexOf(*value))
				invalidSig.Set(false)
			}
		})
	}

	myui.Row().Style(s.Width(s.Fill), s.Height(38), s.Align(s.Center), s.Gap(8)).Children(func() {
		well := myui.ColorWell(colSig).Style(
			s.Width(58),
			s.Height(38),
			s.Justify(s.Center),
			s.Align(s.Center),
			s.Radius(st.RadiusControl),
			s.Background(st.Recessed),
			s.BorderWidth(1),
			s.BorderColor(st.Divider),
			motionAttr(springTapAttr),
			s.Hover(s.BorderColor(st.Brand)),
			motionPressedScale(0.96),
		)
		well.OnChange(func() {
			c := colSig.Peek()
			h := hexOf(c)
			*value = c
			hexSig.Set(h)
			invalidSig.Set(false)
			if onChange != nil {
				onChange(c, h)
			}
			notify()
		})

		input := myui.TextInput(hexSig).
			Placeholder("#RRGGBB").
			Style(
				s.Grow(1),
				s.Height(38),
				s.Padding(0, 10, 0, 10),
				s.Radius(st.RadiusControl),
				s.FontSize(12),
				motionAttr(springTapAttr),
				s.Dynamic(func() s.Attr {
					return fieldStyleAttr(st, invalidSig.Get())
				}),
			).
			FocusRing(false).
			Invalid(invalidSig)
		input.OnChange(func() {
			txt := hexSig.Peek()
			parsed, ok := parseHex(txt)
			invalidSig.Set(strings.TrimSpace(txt) != "" && !ok)
			if ok {
				*value = parsed
				colSig.Set(parsed)
				if onChange != nil {
					onChange(parsed, hexOf(parsed))
				}
				notify()
			}
		})
	})
}

func hexColorFieldOn(hexPtr *string, fallback s.Color, onChange func(string)) {
	col := colorOf(*hexPtr)
	if strings.TrimSpace(*hexPtr) == "" {
		col = fallback
	}
	if scope := currentControlScope(); scope != nil {
		scope.addSyncer(func() {
			if c, ok := parseHex(*hexPtr); ok {
				col = c
			}
		})
	}
	colorFieldOn(&col, func(_ s.Color, hex string) {
		*hexPtr = hex
		if onChange != nil {
			onChange(hex)
		}
	})
}

func parseHex(text string) (s.Color, bool) {
	v := strings.TrimPrefix(strings.TrimSpace(text), "#")
	switch len(v) {
	case 3:
		v = string([]byte{v[0], v[0], v[1], v[1], v[2], v[2]})
	case 6:
	default:
		return s.Color{}, false
	}
	var r, g, b uint8
	if _, err := fmt.Sscanf(v, "%02x%02x%02x", &r, &g, &b); err != nil {
		return s.Color{}, false
	}
	return s.RGB(r, g, b), true
}

func grid2(body func()) {
	myui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(2, s.Fr(1))), s.GapX(12), s.GapY(12)).Children(body)
}

func sectionBox(title string, body func()) {
	st := styles()
	myui.Column().Style(
		s.Width(s.Fill),
		s.Gap(10),
		s.Padding(12),
		s.Radius(st.RadiusPanel),
		s.BorderWidth(1),
		s.BorderColor(st.DividerTop),
		s.Background(st.Section),
		motionAttr(springCardMotionAttr),
		s.Hover(s.BorderColor(st.Divider)),
	).Children(func() {
		if title != "" {
			myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(7)).Children(func() {
				myui.Row().Style(s.Width(3), s.Height(11), s.Radius(2), s.Background(st.Brand), s.Opacity(0.85))
				myui.Text(title).Style(s.FontSize(12), s.FontWeight(600), s.LetterSpacing(0.1), s.TextColor(st.Text))
			})
		}
		body()
	})
}

func sectionCard(title string, body func()) {
	st := styles()
	card := myui.Column().Style(
		s.Width(s.Fill),
		s.Gap(12),
		s.Padding(14),
		s.Radius(st.RadiusPanel),
		s.BorderWidth(1),
		s.BorderColor(st.DividerTop),
		s.Background(st.Card),
		s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 4, Spread: 0, Color: st.CardShadow}),
		motionAttr(springCardMotionAttr),
		s.Hover(s.BorderColor(st.Divider)),
	)
	card.Children(func() {
		if title != "" {
			myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(7)).Children(func() {
				myui.Row().Style(s.Width(3), s.Height(11), s.Radius(2), s.Background(st.Brand), s.Opacity(0.85))
				myui.Text(title).Style(s.FontSize(12), s.FontWeight(600), s.LetterSpacing(0.1), s.TextColor(st.Text))
			})
		}
		body()
	})
}

func drawCheckerboard(p *myui.Painter, r myui.Rect, dark bool) {
	c1, c2 := s.RGB(255, 255, 255), s.RGB(239, 239, 242)
	if dark {
		c1, c2 = s.RGB(37, 37, 40), s.RGB(30, 30, 33)
	}
	p.Fill(r, c1, 0)
	const tile = float32(16)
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

func statusPill(text string, tint s.Color) {
	statusPillSized(text, tint, 3, 8, 11)
}

func statusPillCompact(text string, tint s.Color) {
	statusPillSized(text, tint, 1.5, 6, 10)
}

func statusPillSized(text string, tint s.Color, padY, padX, fontSize float32) {
	myui.Row().Style(
		s.NoShrink(true),
		s.Padding(padY, padX, padY, padX),
		s.Radius(999),
		s.Background(s.RGBA(tint.R, tint.G, tint.B, float32(26)/255)),
		motionAttr(springSoftAttr),
	).Children(func() {
		myui.Text(text).Style(s.FontSize(fontSize), s.FontWeight(600), s.TextColor(tint), s.NoWrap(true))
	})
}

func stateAlert(text string, tint s.Color, icon *icons.Glyph) {
	st := styles()
	myui.Row().Style(
		s.Width(s.Fill),
		s.Padding(10),
		s.Radius(st.RadiusPill),
		s.Gap(8),
		s.Align(s.Center),
		s.Background(s.RGBA(tint.R, tint.G, tint.B, float32(20)/255)),
		s.BorderWidth(1),
		s.BorderColor(s.RGBA(tint.R, tint.G, tint.B, float32(42)/255)),
		motionAttr(springSoftAttr),
	).Role(myui.RoleStatus).Label(text).Children(func() {
		icons.View(icon).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(tint))
		myui.Text(text).Style(s.Grow(1), s.MinWidth(0), s.FontSize(11.5), s.TextColor(tint))
	})
}

func warnAlert(text string) {
	stateAlert(text, styles().Warning, icons.TriangleAlert())
}

func loadingIcon(size float32, tint s.Color) {
	if motionReduced {
		icons.View(icons.LoaderCircle()).Style(s.Width(size), s.Height(size), s.TextColor(tint))
		return
	}
	rot := myui.Loop(900*time.Millisecond, myui.Linear)
	icons.View(icons.LoaderCircle()).Style(
		s.Width(size),
		s.Height(size),
		s.TextColor(tint),
		s.Dynamic(func() s.Attr {
			return s.Rotate(rot.Get() * 360)
		}),
	)
}

func primaryButton(st style, text string, icon *icons.Glyph, disabled, loading bool, onClick func()) myui.Element {
	unavailable := disabled || loading
	btn := myui.ButtonBase().Style(
		s.Height(42),
		s.Padding(0, 20, 0, 20),
		s.Radius(st.RadiusControl),
		s.Gap(7),
		s.Justify(s.Center),
		s.Align(s.Center),
		s.Cursor(s.CursorPointer),
		motionAttr(springTapAttr),
		myui.GradientFill(myui.LinearGradient{From: st.Brand, To: st.BrandGradientTo, Angle: 90, Oklab: true}),
		s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 12, Spread: 0, Color: st.BrandGlow}),
		s.Hover(
			myui.GradientFill(myui.LinearGradient{From: st.BrandHover, To: st.BrandGradientHov, Angle: 90, Oklab: true}),
			s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 16, Spread: 0, Color: st.BrandGlow}),
		),
		s.Pressed(
			myui.GradientFill(myui.LinearGradient{From: st.BrandDeep, To: st.BrandGradientTo, Angle: 90, Oklab: true}),
		),
		motionPressedScale(0.98),
		s.Disabled(
			s.Cursor(s.CursorNotAllowed),
			s.Background(st.Recessed),
			myui.GradientFill(myui.LinearGradient{From: st.Recessed, To: st.Recessed, Angle: 90}),
			s.BorderWidth(1),
			s.BorderColor(st.Divider),
			s.Shadow(s.BoxShadow{}),
		),
	).Label(text).Disabled(unavailable)

	foreground := s.RGB(255, 255, 255)
	if unavailable {
		foreground = mixColor(st.TextDim, st.TextSub, 0.35)
	}
	btn.Children(func() {
		if loading {
			loadingIcon(15, foreground)
		} else if icon != nil {
			icons.View(icon).Style(s.Width(15), s.Height(15), s.TextColor(foreground))
		}
		myui.Text(text).Style(s.FontSize(13.5), s.FontWeight(600), s.TextColor(foreground), s.NoWrap(true))
	})
	if !unavailable && onClick != nil {
		btn.OnClick(onClick)
	}
	return btn
}
