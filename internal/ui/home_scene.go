package ui

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	ui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"
)

var lakeTitles = [...]string{"把晴天装进相框", "捡一片橘子晚霞", "今晚，星星很近"}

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

func (a *App) homePostcard(st style) {
	a.homePostcardAt(st, time.Now)
}

// 按本地时钟整分校准，系统休眠或手动调时后不累计偏差。
func (a *App) homePostcardAt(st style, now func() time.Time) {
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
	response := ui.NewSignal(friendIdle)
	var banner ui.Element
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
	var hit friendMood
	nextGreeting := friendHappy
	var reset func()
	ui.OnCleanup(func() {
		cancel()
		if reset != nil {
			reset()
		}
	})
	banner = ui.ButtonBase().Group().Key("home-postcard").Label("和看板娘打招呼").FocusRingColor(st.Brand).FocusRingOffset(3).Style(
		s.Width(s.Fill), s.Height(func() float32 {
			if size.Get().Height < 720 {
				return 204
			}
			return 258
		}),
		s.Radius(20), s.Overflow(s.Clip), s.Cursor(s.CursorPointer), s.Align(s.Center), s.Justify(s.Start),
		s.Padding(0, 32), s.Background(st.Recessed))
	banner.OnPointerMove(func(px, py float32) {
		if reduced() {
			return
		}
		r := banner.Bounds()
		if r.W <= 0 || r.H <= 0 {
			return
		}
		x.Set(max(-1, min(1, (px/r.W-.76)*3)))
		y.Set(max(-1, min(1, (py/r.H-.52)*2)))
	}).OnHover(func(inside bool) {
		if reduced() {
			return
		}
		if inside {
			tilt.Set(1)
		} else {
			x.Set(0)
			y.Set(0)
			tilt.Set(0)
		}
	}).OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerRelease && ev.Button == 0 {
			hit = friendHit(banner.Bounds(), ev.X, ev.Y, x.Peek(), bounce.Peek(), tilt.Peek())
		}
	}).OnClick(func() {
		if reset != nil {
			reset()
		}
		mood := hit
		hit = friendIdle
		if mood == friendIdle {
			// 点击问候按钮和键盘激活都能看到全部表情。
			mood = nextGreeting
			nextGreeting++
			if nextGreeting > friendLaugh {
				nextGreeting = friendHappy
			}
			response.Set(friendHappy)
		} else {
			response.Set(mood)
		}
		express(mood)
		reset = ctx.After(greetingDuration, func() {
			response.Set(friendIdle)
			express(friendIdle)
		})
		if reduced() {
			return
		}
		amplitude := float32(1)
		switch mood {
		case friendCozy:
			amplitude = -.36
		case friendWinkLeft, friendWinkRight:
			amplitude = .48
		}
		bounce.Play([]ui.Keyframe{
			{At: 0, Value: bounce.Peek()},
			{At: 95 * time.Millisecond, Value: -.22 * amplitude, Ease: ui.EaseOut},
			{At: 295 * time.Millisecond, Value: amplitude, Ease: ui.EaseOut},
			{At: 515 * time.Millisecond, Value: -.055 * amplitude, Ease: ui.EaseInOut},
			{At: 680 * time.Millisecond, Value: 0, Ease: ui.EaseOut},
		})
	})
	ui.Effect(func() {
		scene.Get()
		x.Get()
		y.Get()
		tilt.Get()
		bounce.Get()
		blend.Get()
		if banner.Valid() {
			banner.Repaint()
		}
	})
	banner.Draw(func(p *ui.Painter, r ui.Rect) {
		if r.W < 1 || r.H < 1 {
			return
		}
		p.Clip(r, 20, func() {
			k := r.H / 260
			p.Transform(ui.Scaling(k, k).Then(ui.Translation(r.X, r.Y)), func() {
				drawLake(p, r.W/k, st.Dark, scene.Peek(), x.Peek(), y.Peek(), tilt.Peek(), bounce.Peek(), from.toward(to, blend.Peek()))
			})
		})
	})
	banner.Children(func() {
		myColor := s.Hex("#233966")
		if st.Dark {
			myColor = s.Hex("#f3f7ff")
		}
		ui.Column().Style(s.Gap(14), s.Align(s.Start)).Children(func() {
			ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
				icons.View(icons.Image()).Style(s.Width(16), s.Height(16), s.TextColor(myColor))
				ui.Text(func() string {
					return "湖畔相册   ·   " + [...]string{"日光", "晚霞", "星夜"}[selected.Get()]
				}).Style(s.FontSize(12), s.LetterSpacing(.6), s.FontWeight(600), s.TextColor(myColor))
			})
			ui.DynamicOn(selected.Get, func(i int) {
				ui.Text(lakeTitles[i]).Style(s.FontSize(func() float32 {
					if size.Get().Width < 1200 {
						return 26
					}
					return 32
				}), s.FontWeight(700), s.TextColor(myColor), motionAttr(s.Of(ui.Animate(&pageSwap), s.Enter(s.Y(4), s.Opacity(.45)))))
			})
			ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Row().Style(s.Padding(9, 16), s.Gap(8), s.Radius(20), s.Align(s.Center), s.Background(st.Card), s.Shadow(s.BoxShadow{Y: 3, Blur: 9, Color: s.RGBA(17, 52, 108, .10)}), motionAttr(springTapAttr), motionAttr(s.GroupHover(s.Y(-2)))).Children(func() {
					icons.View(icons.Sparkles()).Style(s.Width(14), s.Height(14), s.TextColor(st.BrandText))
					ui.Text("打个招呼").Style(s.FontSize(13), s.FontWeight(600), s.TextColor(st.BrandText))
				})
				ui.Show(func() bool { return response.Get() != friendIdle }, func() {
					ui.Text(func() string {
						switch response.Get() {
						case friendCozy:
							return "再摸一下嘛～"
						case friendWinkLeft, friendWinkRight:
							return "好痒呀！"
						case friendSurprised:
							return "咦？怎么啦？"
						case friendLaugh:
							return "咔嚓，合个影！"
						}
						return [...]string{"今天也要开心呀！", "一起看晚霞吧！", "今晚有颗星给你！"}[selected.Get()]
					}).Style(
						s.FontSize(13), s.FontWeight(600), s.TextColor(myColor), s.NoWrap(true),
						motionAttr(s.Of(ui.Animate(&pageSwap), s.Enter(s.X(-5), s.Opacity(0)), s.Exit(s.Y(-3), s.Opacity(0)))))
				})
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

func drawLake(p *ui.Painter, w float32, dark bool, t, gx, gy, tilt, jump float32, face friendFace) {
	c := lakeMix(t)
	glass := mixColor(c.haze, s.Hex("#ffffff"), .54)
	if dark {
		glass = s.Hex("#202e54")
	}
	white := s.RGB(255, 255, 255)
	r := ui.Rect{W: w, H: 260}
	p.FillGradient(r, ui.LinearGradient{From: c.sky, To: c.haze, Angle: 180, End: .60}, 0)
	sunX := w*.524 + gx*3
	sunY := float32(65+15*math.Cos(float64(t-1)*math.Pi*2/3)) + gy*2
	dot(p, sunX, sunY, 45, s.RGBA(255, 250, 222, .17))
	dot(p, sunX, sunY, 33, s.RGBA(255, 251, 224, .3))
	dot(p, sunX, sunY, 25, c.light)
	for i, v := range [][3]float32{{.31, 64, .95}, {.55, 90, .62}, {.84, 45, .7}, {.935, 97, 1.2}, {.37, 99, .48}} {
		p.Transform(ui.Scaling(v[2], v[2]).Then(ui.Translation(w*v[0]-gx*float32(4+i), v[1])), func() { p.FillPath(puff, s.RGBA(255, 255, 255, .50)) })
	}
	for i := 0; i < 18; i++ {
		x, y := w*float32((i*67+3)%100)/100, float32(14+(i*43)%98)
		k := float32(.24) + float32(i%4)*.08 + max(0, jump)*.28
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
		px := w*float32((i*41+13)%100)/100 + gx*6
		py := float32(161 + (i*13)%88)
		p.Fill(ui.Rect{X: px, Y: py, W: float32(14 + (i*17)%51), H: 2}, s.RGBA(255, 255, 255, .42), 1)
	}
	for i := 0; i < 9; i++ {
		length := float32(8 + (i*19)%41)
		p.Fill(ui.Rect{X: sunX - length/2 + float32((i*7)%13) - 6, Y: 161 + float32(i)*6, W: length, H: 2.6}, c.light, 2)
	}
	// 折纸船和倒影随视差轻轻摆动。
	boatX, boatY := w*.414+gx*15, 200+gy*2-3*jump
	p.Transform(ui.Rotation(gx*4+tilt*3-2).Around(boatX, boatY), func() {
		p.Fill(ui.Rect{X: boatX - 28, Y: boatY + 7, W: 66, H: 3}, s.RGBA(255, 255, 255, .65), 2)
		p.Transform(ui.Translation(boatX, boatY), func() {
			p.FillPath(paperSail, white)
			p.FillPath(paperFold, c.back)
			p.FillPath(paperHull, white)
			p.FillPath(paperBend, c.haze)
		})
	})
	var shore ui.Path
	shore.MoveTo(w*.40, 263).QuadTo(w*.62, 203, w*.74, 221).QuadTo(w*.94, 228, w+10, 153).LineTo(w+10, 265).Close()
	p.FillPath(&shore, c.shore)
	for i := 0; i < 13; i++ {
		x := w*(.9+float32(i)*.01) - gx*9
		y := float32(181-(i*23)%42) - float32(i)*3
		var tree ui.Path
		tree.MoveTo(x, y).LineTo(x-17, y+49).LineTo(x-9, y+46).LineTo(x-25, y+83).LineTo(x+25, y+83).LineTo(x+9, y+46).LineTo(x+17, y+49).Close()
		p.FillPath(&tree, c.shore)
	}
	p.FillGradient(r, ui.LinearGradient{From: glass, To: s.RGBA(glass.R, glass.G, glass.B, 0), Angle: 90, Start: .16, End: .56}, 0)
	cx := w*.765 + gx*5
	p.Transform(ui.Translation(cx-150, 5-9*jump-2*tilt), func() { drawLogoFriend(p, c, gx, gy, tilt, jump, face) })
	for i := 0; i < 35; i++ {
		px := w*(.48+float32((i*37)%53)/100) - gx*12
		py := float32(244 + (i*i*7+i*13)%22)
		if px > w*.65 && px < w*.86 {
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
