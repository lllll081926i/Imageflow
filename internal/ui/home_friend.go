package ui

import (
	"math"

	s "github.com/egoist/mygo/style"
	ui "github.com/egoist/mygo/ui"
)

type friendEffect int

const (
	fxNone friendEffect = iota
	fxStars
	fxLove
	fxPhoto
	fxBoat
	fxSleep
	fxQuestion
)

type friendFrame struct {
	photo    *ui.Bitmap
	seconds  float64
	face     friendFace
	outfit   int
	scale    float32
	fx       friendEffect
	progress float32
}

var friendReactions = [...]struct {
	text string
	fx   friendEffect
}{
	friendHappy: {"嗨！", fxStars}, friendCozy: {"再摸一下嘛～", fxLove},
	friendWinkLeft: {"好痒呀！", fxStars}, friendWinkRight: {"被你发现啦！", fxStars},
	friendSurprised: {"咦？怎么啦？", fxQuestion}, friendLaugh: {"咔嚓，合个影！", fxPhoto},
	friendShy: {"脸颊要红啦…", fxLove}, friendPout: {"鼓起小脸！", fxNone},
	friendSleepy: {"让我眯一会儿…", fxSleep}, friendKiss: {"啾～", fxLove},
	friendCheer: {"这张我喜欢！", fxStars}, friendCurious: {"在看什么呀？", fxQuestion},
}

func repeatMood(m friendMood, n int) friendMood {
	switch m {
	case friendCozy:
		return [...]friendMood{m, friendSleepy, friendKiss}[n%3]
	case friendWinkLeft, friendWinkRight:
		return [...]friendMood{m, friendShy, friendPout, friendKiss}[n%4]
	case friendLaugh:
		return [...]friendMood{m, friendCheer, friendHappy}[n%3]
	case friendSurprised:
		return [...]friendMood{m, friendCurious, friendPout}[n%3]
	}
	return m
}

var friendLooks = [...]string{"跟随时段", "晴日雏菊", "晚霞蝴蝶结", "星夜月牙", "薄荷画家", "经典原色"}
var friendStyles = [...]struct{ accent, shadow s.Color }{
	1: {s.Hex("#719bf5"), s.Hex("#c3d7fb")},
	2: {s.Hex("#eb87a3"), s.Hex("#e8cddd")},
	3: {s.Hex("#8877df"), s.Hex("#c8c6f5")},
	4: {s.Hex("#44baa9"), s.Hex("#b8e5de")},
	5: {s.Hex("#779df4"), s.Hex("#c9d3f4")},
}
var (
	bow      = ui.MustParsePath("M0 0Q-36 -32 -26 5Q-24 23 0 0Q36 -32 26 5Q24 23 0 0Z")
	crescent = ui.MustParsePath("M4 -18 A19 19 0 1 0 19 8 Q-6 11 4 -18Z")
	beret    = ui.MustParsePath("M-59 5Q-82 -19 -30 -29C27 -46 74 -14 64 3Q62 9 51 11Q2 3 -55 10Z")
	heart    = ui.MustParsePath("M0 10C-28 -8 -5 -20 0 -8C6 -20 27 -8 0 10Z")
	question = ui.MustParsePath("M-7 -5Q-6 -15 3 -13Q12 -10 5 -2Q0 1 0 5M0 10V12")
	sleepZ   = ui.MustParsePath("M-7 -8 H7 L-7 8 H7")
)

func (f friendFrame) accessory(p *ui.Painter, accent, ink s.Color) {
	if f.outfit == 5 {
		return
	}
	p.Transform(ui.Rotation(-16).Then(ui.Translation(78, 102)), func() {
		switch f.outfit {
		case 1:
			for j := range 6 {
				v := float64(j) * math.Pi / 3
				dot(p, 11*float32(math.Cos(v)), 11*float32(math.Sin(v)), 8, s.Hex("#7593c8"))
			}
			for j := range 6 {
				v := float64(j) * math.Pi / 3
				dot(p, 11*float32(math.Cos(v)), 11*float32(math.Sin(v)), 6, s.Hex("#ffffff"))
			}
			dot(p, 0, 0, 8, s.Hex("#ffbe52"))
		case 2:
			p.FillPath(bow, accent)
			p.StrokePath(bow, 2.5, ink)
			dot(p, 0, 0, 8, ink)
			dot(p, 0, 0, 6, s.Hex("#ffe3a4"))
		case 3:
			p.FillPath(crescent, s.Hex("#ffdd79"))
			p.StrokePath(crescent, 2, ink)
			p.Transform(ui.Scaling(.55, .55).Then(ui.Translation(13, -9)), func() { p.FillPath(glimmer, s.Hex("#feb850")) })
		case 4:
			p.Transform(ui.Translation(49, -42), func() {
				p.Line(3, -32, 6, -43, 8, ink)
				p.FillPath(beret, accent)
				p.StrokePath(beret, 4, ink)
				p.Line(-47, 3, 46, 2, 4, s.Hex("#198e8a"))
				dot(p, 30, -12, 6, s.Hex("#ffec95"))
			})
		}
	})
}

func (f friendFrame) draw(p *ui.Painter, cx float32, c lakePalette, gx, gy, tilt, jump float32) {
	sec := f.seconds
	breath := float32(math.Sin(sec * 1.65))
	if f.fx == fxNone {
		phase := math.Mod(sec, 5.6)
		closed := max(0, 1-math.Abs(phase-3.8)/.1)
		f.face.left += float32(closed) * (.5 - f.face.left)
		f.face.right += float32(closed) * (.5 - f.face.right)
	}
	k := f.scale
	m := ui.Scaling(k, k).Then(ui.Translation(cx-150*k+gx*5*k, lakeHeight-(255+9*jump+2*tilt+1.9*breath)*k))
	p.Transform(m, func() {
		p.Transform(ui.Rotation(breath*.8).Around(150, 242), func() {
			f.drawLogoFriend(p, c, gx, gy, tilt+.15*breath, jump, f.face)
		})
		f.particles(p)
	})
}

func (f friendFrame) particles(p *ui.Painter) {
	if f.fx == fxNone || f.fx == fxBoat {
		return
	}
	for j := 0; j < 7; j++ {
		t := (f.progress - float32(j)*.034) * 1.42
		if t <= 0 || t >= 1 {
			continue
		}
		curve := float32(math.Sin(float64(t) * math.Pi))
		dir := float32(1 - 2*(j%2))
		x := 150 + dir*(108+float32(j%3)*9+curve*26)
		y := float32(127+j*17) - t*106
		k := (.48 + float32(j%3)*.17) * curve
		if f.fx == fxQuestion || f.fx == fxSleep {
			if j%2 != 0 || j > 4 {
				continue
			}
			x = 277 + float32(j)*3
			y = 119 + float32(j)*8 - t*98
		}
		p.Transform(ui.Scaling(k, k).Then(ui.Rotation(dir*(t*29-9))).Then(ui.Translation(x, y)), func() {
			switch f.fx {
			case fxLove:
				p.FillPath(heart, s.Hex("#ff7897"))
				p.StrokePath(heart, 1.5, s.Hex("#fff1eb"))
			case fxSleep:
				p.StrokePath(sleepZ, 4, s.Hex("#ffffff"))
			case fxQuestion:
				p.StrokePath(question, 4, s.Hex("#ffe988"))
			default:
				p.FillPath(glimmer, s.Hex("#ffe979"))
				p.StrokePath(glimmer, 2, s.Hex("#fffaf5"))
			}
		})
	}
}

func (f friendFrame) drawBoat(p *ui.Painter, x, y, sway float32, c lakePalette) {
	roll := 4 * sway
	if f.fx == fxBoat {
		t := f.progress
		for j := 0; j < 2; j++ {
			u := (t - .18*float32(j)) * 1.28
			if u < 0 || u >= 1 {
				continue
			}
			p.Transform(ui.Scaling(1, .21).Then(ui.Translation(x, y+6)), func() {
				radius := 15 + u*42
				p.Border(ui.Rect{X: -radius, Y: -radius, W: radius * 2, H: radius * 2}, s.RGBA(255, 255, 255, 1-u), 3, radius)
			})
		}
		roll += float32(math.Sin(float64(t)*math.Pi*5)) * 16 * (1 - t)
		y -= float32(math.Sin(float64(t)*math.Pi)) * 9
	}
	white := s.Hex("#ffffff")
	p.Transform(ui.Scaling(.82, .9).Then(ui.Rotation(roll)).Then(ui.Translation(x, y)), func() {
		p.Fill(ui.Rect{X: -30, Y: 7, W: 60, H: 3}, s.RGBA(255, 255, 255, .65), 2)
		p.FillPath(paperSail, white)
		p.FillPath(paperFold, c.back)
		p.FillPath(paperHull, white)
		p.FillPath(paperBend, c.haze)
	})
}
