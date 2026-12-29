package ui

import (
	"fmt"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	ui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"
)

const lakeHeight = 260

var lakeTitles = [...]string{"日光", "晚霞", "星夜"}

var expressionCurve = ui.Animation{Duration: 185 * time.Millisecond, Ease: ui.EaseInOut}

const greetingDuration = 1600 * time.Millisecond

func lakeSceneAt(now time.Time) int {
	switch hour := now.Hour(); {
	case hour >= 6 && hour < 17:
		return 0
	case hour >= 17 && hour < 19:
		return 1
	default:
		return 2
	}
}

func (a *App) homePostcard(st style, h *homeSearch) {
	a.homePostcardAt(st, h, time.Now)
}

// 限制角色宽度，给搜索区和纸船留出独立的命中范围。
func friendScale(r ui.Rect) float32 { return min(r.H/lakeHeight, r.W/852) }

const friendCenter = .798
const boatCenter = .551

func (a *App) homePostcardAt(st style, h *homeSearch, now func() time.Time) {
	current := now()
	initial := lakeSceneAt(current)
	selected := ui.NewSignal(initial)
	scene := ui.NewAnimated(float32(initial), ui.Animation{Duration: 1200 * time.Millisecond, Ease: ui.EaseInOut})
	x := ui.NewAnimated(0, controlCurve)
	y := ui.NewAnimated(0, controlCurve)
	bounce := ui.NewAnimated(0, smoothCurve)
	tilt := ui.NewAnimated(0, smoothCurve)
	size := ui.Current().Size()
	ctx := ui.Current()
	reduced := func() bool { return ctx.Preferences().ReduceMotion }
	var cancel func()
	var schedule func(time.Time)
	schedule = func(clock time.Time) {
		cancel = ctx.After(time.Minute-clock.Sub(clock.Truncate(time.Minute)), func() {
			clock := now()
			next := lakeSceneAt(clock)
			if next != selected.Peek() {
				selected.Set(next)
				if reduced() {
					scene.Jump(float32(next))
				} else {
					// 跨午夜或反向调时时，走相邻两种色板之间的短路径。
					value := scene.Peek()
					target := float32(next)
					value -= 3 * float32(math.Round(float64(value-target)/3))
					scene.Jump(value)
					scene.Set(target)
				}
			}
			schedule(clock)
		})
	}
	schedule(current)

	var from, to friendFace
	blend := ui.NewAnimated(1, expressionCurve)
	response := ui.NewSignal("")
	look := ui.NewSignal(a.homeOutfit)
	outfit := ui.NewMemo(func() int {
		if id := look.Get(); id != 0 {
			return id
		}
		return selected.Get() + 1
	})
	var banner ui.Element
	var reset func()
	ui.OnCleanup(func() {
		cancel()
		if reset != nil {
			reset()
		}
	})
	express := func(mood friendMood) {
		from, to = from.toward(to, blend.Peek()), friendFaces[mood]
		if reduced() {
			blend.Jump(1)
			banner.Repaint()
			return
		}
		blend.Jump(0)
		blend.Set(1)
	}
	var effect friendEffect
	var hit friendMood
	nextGreeting := friendHappy
	lastHit := friendIdle
	repeats := 0
	var lastTouch time.Time
	respond := func(mood friendMood, fx friendEffect, message string) {
		if reset != nil {
			reset()
		}
		effect = fx
		lastTouch = ctx.Now()
		response.Set(message)
		express(mood)
		banner.Repaint()
		reset = ctx.After(greetingDuration, func() {
			response.Set("")
			express(friendIdle)
		})
		if reduced() {
			return
		}
		amplitude := float32(1)
		switch mood {
		case friendCozy, friendSleepy:
			amplitude = -.38
		case friendWinkLeft, friendWinkRight, friendShy:
			amplitude = .48
		case friendPout:
			amplitude = .24
		}
		bounce.Play([]ui.Keyframe{
			{At: 0, Value: bounce.Peek()},
			{At: 95 * time.Millisecond, Value: -.22 * amplitude, Ease: ui.EaseOut},
			{At: 295 * time.Millisecond, Value: amplitude, Ease: ui.EaseOut},
			{At: 515 * time.Millisecond, Value: -.055 * amplitude, Ease: ui.EaseInOut},
			{At: 680 * time.Millisecond, Value: 0, Ease: ui.EaseOut},
		})
	}
	greet := func() {
		mood := hit
		hit = friendIdle
		if mood == friendIdle {
			mood = nextGreeting
			nextGreeting++
			if nextGreeting > friendCurious {
				nextGreeting = friendHappy
			}
			lastHit = friendIdle
		} else {
			if lastHit == mood && ctx.Now().Sub(lastTouch) < greetingDuration {
				repeats++
			} else {
				repeats = 0
			}
			lastHit = mood
			mood = repeatMood(mood, repeats)
		}
		reaction := friendReactions[mood]
		if mood == friendHappy {
			reaction.text = [...]string{"今天也要开心呀！", "一起看晚霞吧！", "今晚有颗星给你！"}[selected.Peek()]
		}
		respond(mood, reaction.fx, reaction.text)
	}
	start := ctx.Now()
	dragging := ui.NewSignal(false)
	var photo *ui.Bitmap
	// 仅在预览或队列变化时读取已有缩略图，重绘时不解码原图。
	ui.Effect(func() {
		path := a.previewPathSig.Get()
		_ = a.itemsRevSig.Get()
		photo = nil
		if path != "" {
			if item, ok := a.Session.ItemByPath(path); ok {
				photo = a.fileThumbs.bitmap(&item)
			}
		}
		if banner.Valid() {
			banner.Repaint()
		}
	})
	lastCount := a.Session.Len()
	ui.Watch(a.itemsRevSig.Get, func(uint64, uint64) {
		total := a.Session.Len()
		if total > lastCount && banner.Valid() && ctx.Now().Sub(lastTouch) > greetingDuration {
			respond(friendCheer, fxStars, "收到新照片啦！")
		}
		lastCount = total
	})
	wrap := ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Height(func() float32 {
		height := size.Get().Height
		return max(210, min(height*.51, height-345, 520))
	}), s.Radius(st.RadiusCard), s.Overflow(s.Clip), s.Align(s.Center))
	wrap.OnFileDragOver(dragging.Set).OnFileDrop(func(files []string) { a.AddPaths(files) }).OnPointerMove(func(px, py float32) {
		if reduced() {
			return
		}
		r := wrap.Bounds()
		if r.W <= 0 || r.H <= 0 {
			return
		}
		x.Set(max(-1, min(1, (px/r.W-friendCenter)*4)))
		y.Set(max(-1, min(1, (py/r.H-.56)*2)))
	}).OnHover(func(inside bool) {
		if !inside {
			x.Set(0)
			y.Set(0)
		}
	})
	wrap.Children(func() {
		banner = ui.ButtonBase().Key("home-postcard").Label("和看板娘打招呼").FocusRingColor(st.Brand).Style(
			s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill), s.Cursor(s.CursorPointer)).
			OnHover(func(on bool) {
				if on && !reduced() {
					tilt.Set(1)
				} else {
					tilt.Set(0)
				}
			}).
			OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerRelease && ev.Button == 0 {
					hit = friendHit(banner.Bounds(), ev.X, ev.Y, x.Peek(), bounce.Peek(), tilt.Peek())
				}
			}).OnClick(greet)
		ui.Effect(func() {
			scene.Get()
			x.Get()
			y.Get()
			tilt.Get()
			bounce.Get()
			blend.Get()
			outfit.Get()
			if banner.Valid() {
				banner.Repaint()
			}
		})
		banner.Draw(func(p *ui.Painter, r ui.Rect) {
			if r.W < 1 || r.H < 1 {
				return
			}
			k := r.H / lakeHeight
			frame := friendFrame{face: from.toward(to, blend.Peek()), outfit: outfit.Peek(), scale: friendScale(r) / k, photo: photo}
			if !p.ReduceMotion() {
				frame.seconds = p.Now().Sub(start).Seconds()
				if age := p.Now().Sub(lastTouch); age >= 0 && age < greetingDuration {
					frame.fx = effect
					frame.progress = float32(age) / float32(greetingDuration)
				}
				// 空闲时仅更新插画，交互期间按显示器刷新率绘制。
				if frame.fx != fxNone {
					p.AnimationFrame()
				} else {
					p.RepaintAfter(time.Second / 30)
				}
			}
			p.Clip(r, st.RadiusCard, func() {
				p.Transform(ui.Scaling(k, k).Then(ui.Translation(r.X, r.Y)), func() {
					drawLake(p, r.W/k, st.Dark, scene.Peek(), x.Peek(), y.Peek(), tilt.Peek(), bounce.Peek(), frame)
				})
			})
		})
		ui.ButtonBase().Label("摇一摇纸船").Style(s.Position(s.Absolute), s.Left(s.Percent(50)), s.Width(s.Percent(10)), s.Top(s.Percent(68)), s.Height(s.Percent(25)), s.Cursor(s.CursorPointer), s.Radius(16)).
			OnClick(func() { respond(friendHappy, fxBoat, "小船出发啦！") })
		ui.Box().Style(s.Width(s.Percent(4))).IgnoreInput(true)
		ui.Column().Style(s.Width(s.Percent(48)), s.Gap(func() float32 { return min(26, size.Get().Height*.025) })).Children(func() {
			ui.Text("今天想做点什么？").Style(s.FontSize(func() float32 { return min(44, max(28, size.Get().Width*.026)) }), s.FontWeight(700), s.TextColor(func() s.Color {
				if st.Dark || selected.Get() == 2 {
					return s.Hex("#f5f8ff")
				}
				if selected.Get() == 1 {
					return s.Hex("#402e5b")
				}
				return s.Hex("#193961")
			}), motionAttr(springSoftAttr))
			a.homeSearchField(st, h)
			ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
				primaryButton(st, "打开图片", icons.Plus(), false, false, a.pickFiles).Disabled(a.runningSig.Get)
				ghostButtonSized(st, "打开工程", icons.FolderOpen(), false, false, 42, 16, 16, 13.5, func() {
					if idx := a.toolIndex(ToolStudio); idx >= 0 {
						studio := a.Tools[idx].(*CollageStudioTool)
						studio.ensure()
						studio.projectAction(a, false, nil)
					}
				}).Style(s.Radius(st.RadiusControl))
				ui.Text(func() string {
					_ = a.itemsRevSig.Get()
					if a.importingSig.Get() {
						return "正在导入…"
					}
					if n := a.Session.Len(); n > 0 {
						return fmt.Sprintf("已选 %d 张", n)
					}
					return "或直接拖入图片"
				}).Style(s.SingleLine(true), s.FontSize(12.5), s.TextColor(func() s.Color {
					if st.Dark || selected.Get() == 2 {
						return s.Hex("#f2f6ff")
					}
					return s.Hex("#39486a")
				}))
			})
		})
		ui.Show(func() bool { return response.Get() != "" }, func() {
			ui.Row().Style(s.Position(s.Absolute), s.Left(s.Percent(54)), s.Top(s.Percent(31)), s.Padding(9, 14),
				s.Radius(16), s.Background(st.Card), s.Shadow(s.BoxShadow{Y: 4, Blur: 12, Color: st.CardShadow}),
				motionAttr(s.Of(ui.Animate(&pageSwap), s.Enter(s.Y(8), s.Opacity(0)), s.Exit(s.Y(-4), s.Opacity(0))))).IgnoreInput(true).Children(func() {
				ui.Text(response.Get).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(st.BrandText), s.NoWrap(true))
			})
		})
		ui.ButtonBase().Label("看板娘装扮").Tooltip(func() string { return lakeTitles[selected.Get()] + " · " + friendLooks[outfit.Get()] }).
			Style(s.Position(s.Absolute), s.Top(16), s.Right(18), s.Width(36), s.Height(36), s.Radius(18), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
				s.Background(s.RGBA(st.Card.R, st.Card.G, st.Card.B, .82)), s.Hover(s.Background(st.Card)), motionAttr(springTapAttr), motionPressedScale(.95)).
			Menu(func(m *ui.Menu) {
				for id, label := range friendLooks {
					m.Item(label).Checked(look.Peek() == id).OnClick(func() {
						a.homeOutfit = id
						look.Set(id)
						respond(friendLaugh, fxStars, "换好啦！")
					})
				}
			}).Children(func() { icons.View(icons.Palette()).Style(s.Width(18), s.Height(18), s.TextColor(st.BrandText)) })
		ui.Show(dragging.Get, func() {
			ui.Row().Style(s.Position(s.Absolute), s.Left(6), s.Top(6), s.Right(6), s.Bottom(6),
				s.Align(s.Center), s.Justify(s.Center), s.Radius(st.RadiusCard), s.Background(s.RGBA(st.Card.R, st.Card.G, st.Card.B, .9)), s.BorderColor(st.Brand), s.BorderWidth(2), homeEnter()).
				IgnoreInput(true).Children(func() {
				ui.Text("松开以添加图片").Style(s.FontSize(20), s.FontWeight(600), s.TextColor(st.BrandText))
			})
		})
	})
}

type lakePalette struct{ sky, haze, light, back, front, water, deep, shore, grass, flowers s.Color }

var lakeColors = []lakePalette{
	{s.Hex("#77c3ff"), s.Hex("#ecfcff"), s.Hex("#ffed95"), s.Hex("#9ebcf6"), s.Hex("#6c91d9"), s.Hex("#8fe5f3"), s.Hex("#4596ec"), s.Hex("#315ca5"), s.Hex("#50bcaf"), s.Hex("#ffed91")},
	{s.Hex("#bcafff"), s.Hex("#ffe1bc"), s.Hex("#fff5cb"), s.Hex("#ed9fab"), s.Hex("#b079ae"), s.Hex("#ffc3a8"), s.Hex("#ad78bd"), s.Hex("#664481"), s.Hex("#c87198"), s.Hex("#ffd687")},
	{s.Hex("#152454"), s.Hex("#7d83d7"), s.Hex("#ffefc9"), s.Hex("#5459ab"), s.Hex("#343d86"), s.Hex("#697dd9"), s.Hex("#253f8b"), s.Hex("#15275d"), s.Hex("#386899"), s.Hex("#b6eaff")},
}

func lakeMix(t float32) lakePalette {
	for t < 0 {
		t += 3
	}
	i := int(t)
	a, b := lakeColors[i%3], lakeColors[(i+1)%3]
	k := t - float32(i)
	return lakePalette{mixColor(a.sky, b.sky, k), mixColor(a.haze, b.haze, k), mixColor(a.light, b.light, k), mixColor(a.back, b.back, k), mixColor(a.front, b.front, k), mixColor(a.water, b.water, k), mixColor(a.deep, b.deep, k), mixColor(a.shore, b.shore, k), mixColor(a.grass, b.grass, k), mixColor(a.flowers, b.flowers, k)}
}

func dot(p *ui.Painter, x, y, r float32, c s.Color) {
	p.Fill(ui.Rect{X: x - r, Y: y - r, W: r * 2, H: r * 2}, c, r)
}

var paperSail = ui.MustParsePath("M-23 -5 L0 -32 L19 -5Z")
var paperFold = ui.MustParsePath("M0 -32 L0 -4 L19 -5Z")
var paperHull = ui.MustParsePath("M-38 -15 L0 -5 L38 -15 L21 3 L-20 3Z")
var paperBend = ui.MustParsePath("M-38 -15 L0 -5 L-20 3Z")
var glint = ui.MustParsePath("M0 -11 Q1 -1 9 0 Q1 1 0 11 Q-1 1 -9 0 Q-1 -1 0 -11Z")
var puff = ui.MustParsePath("M0 0 Q-2 -10 15 -10 C19 -34 49 -31 54 -14 Q72 -19 75 -6 Q88 -7 90 0Z")

func drawLake(p *ui.Painter, w float32, dark bool, t, gx, gy, tilt, jump float32, frame friendFrame) {
	c := lakeMix(t)
	glass := mixColor(c.haze, s.Hex("#ffffff"), .54)
	night := max(float32(0), 1-float32(math.Abs(math.Remainder(float64(t)-2, 3))))
	if dark {
		glass = s.Hex("#202e54")
	} else {
		glass = mixColor(glass, s.Hex("#172957"), night)
	}
	white := s.RGB(255, 255, 255)
	r := ui.Rect{W: w, H: 260}
	p.FillGradient(r, ui.LinearGradient{From: c.sky, To: c.haze, Angle: 180, End: .60}, 0)
	wave := func(period, offset float64) float32 {
		return float32(math.Sin(frame.seconds*2*math.Pi/period + offset))
	}
	sunX := w*.602 + gx*3
	sunY := float32(51+12*math.Cos(float64(t-1)*math.Pi*2/3)) + gy*2
	dot(p, sunX, sunY, 45+wave(6, 0)*3, s.RGBA(255, 250, 222, .17))
	dot(p, sunX, sunY, 33, s.RGBA(255, 251, 224, .3))
	dot(p, sunX, sunY, 25, c.light)
	for i, v := range [][3]float32{{.31, 64, .95}, {.55, 90, .62}, {.84, 45, .7}, {.935, 97, 1.2}, {.37, 99, .48}} {
		p.Transform(ui.Scaling(v[2], v[2]).Then(ui.Translation(w*v[0]-gx*float32(4+i)+wave(31, float64(i))*19, v[1])), func() { p.FillPath(puff, s.RGBA(255, 255, 255, .48-.32*night)) })
	}
	for i := 0; i < 18; i++ {
		x, y := w*float32((i*67+3)%100)/100, float32(14+(i*43)%98)
		k := float32(.24) + float32(i%4)*.08 + max(0, jump)*.28 + wave(4.6, float64(i)*1.4)*.12
		p.Transform(ui.Scaling(k, k).Then(ui.Translation(x+gx*3, y+gy*3)), func() { p.FillPath(glint, white) })
	}
	for i, col := range []s.Color{c.back, c.front} {
		shift := float32(i) * 19
		var mountain ui.Path
		mountain.MoveTo(-20, 169)
		for j := 0; j <= 16; j++ {
			px := w*float32(j)/16 - gx*(3+float32(i)*4)
			py := float32(97+(j*31+i*27)%43) + shift
			mountain.LineTo(px, py)
		}
		mountain.LineTo(w+20, 115).LineTo(w+20, 170).Close()
		p.FillPath(&mountain, col)
	}
	p.FillGradient(ui.Rect{Y: 157, W: w, H: 104}, ui.LinearGradient{From: c.water, To: c.deep, Angle: 180}, 0)
	for i := 0; i < 27; i++ {
		px := w*float32((i*41+13)%100)/100 + gx*6 + wave(6, float64(i))*7
		py := float32(161 + (i*13)%88)
		p.Fill(ui.Rect{X: px, Y: py, W: float32(14 + (i*17)%51), H: 2}, s.RGBA(255, 255, 255, .42), 1)
	}
	for i := 0; i < 9; i++ {
		length := float32(8+(i*19)%41) + wave(3.6, float64(i))*6
		p.Fill(ui.Rect{X: sunX - length/2 + float32((i*7)%13) - 6, Y: 161 + float32(i)*6, W: length, H: 2.6}, c.light, 2)
	}
	var shore ui.Path
	shore.MoveTo(w*.58, 263).QuadTo(w*.67, 203, w*.74, 221).QuadTo(w*.94, 228, w+10, 153).LineTo(w+10, 265).Close()
	p.FillPath(&shore, c.shore)
	for i := 0; i < 13; i++ {
		x := w*(.9+float32(i)*.01) - gx*9
		y := float32(181-(i*23)%42) - float32(i)*3
		var tree ui.Path
		tree.MoveTo(x, y).LineTo(x-17, y+49).LineTo(x-9, y+46).LineTo(x-25, y+83).LineTo(x+25, y+83).LineTo(x+9, y+46).LineTo(x+17, y+49).Close()
		p.FillPath(&tree, c.shore)
	}
	p.FillGradient(r, ui.LinearGradient{From: glass, To: s.RGBA(glass.R, glass.G, glass.B, 0), Angle: 90, Start: .17, End: .57}, 0)
	sway := wave(7.3, 0)
	boatX, boatY := w*boatCenter+gx*4+sway*5, 218+gy*2-2*wave(3.6, 0)
	frame.drawBoat(p, boatX, boatY, sway, c)
	frame.draw(p, w*friendCenter, c, gx, gy, tilt, jump)
	for i := 0; i < 35; i++ {
		px := w*(.62+float32((i*37)%39)/100) - gx*12
		py := float32(244 + (i*i*7+i*13)%22)
		if px > w*.65 && px < w*.91 {
			py += 20
		}
		radius := float32(8 + (i*i*7+i*3)%17)
		dot(p, px, py, radius, mixColor(c.grass, c.shore, float32(i%4)/4))
		if i%3 == 0 {
			x, y := px, py-radius
			for j := 0; j < 5; j++ {
				a := float64(j) * math.Pi * .4
				dot(p, x+float32(math.Cos(a))*4, y+float32(math.Sin(a))*4, 3.4, white)
			}
			dot(p, x, y, 3, c.flowers)
		}
	}
}
