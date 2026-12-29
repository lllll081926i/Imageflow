package ui

import (
	s "github.com/egoist/mygo/style"
	ui "github.com/egoist/mygo/ui"
)

// 沿用应用标志的猫耳、双发夹、翘发和照片。分层路径只解析一次。
var (
	catEar    = ui.MustParsePath("M54 119 Q20 53 40 39 Q54 27 120 59 L93 108Z")
	earLining = ui.MustParsePath("M60 100 Q39 55 49 52 Q62 47 98 65Z")
	backHair  = ui.MustParsePath("M59 120 C40 149 58 191 28 190 Q39 205 59 201 Q38 242 76 247 L245 244 Q266 225 245 201 Q262 205 276 190 C251 186 260 149 241 116Z")
	coat      = ui.MustParsePath("M62 285 Q63 192 151 191 Q239 192 240 285Z")
	faceShape = ui.MustParsePath("M68 142 C68 75 229 79 231 150 Q244 208 152 211 Q64 208 68 142Z")
	bangs     = ui.MustParsePath("M150 48 C208 43 252 87 252 137 Q252 160 267 166 Q257 173 240 172 Q234 190 212 195 Q225 178 221 143 Q195 129 173 98 Q176 123 160 149 Q136 141 121 109 Q117 132 132 143 Q100 135 95 116 Q80 137 81 163 Q82 185 102 193 Q70 194 61 170 Q45 177 32 163 C51 160 37 116 65 83 Q93 46 150 48Z")
	hairShade = ui.MustParsePath("M64 106 Q47 138 42 161 Q56 164 59 148 Q61 178 85 187 Q68 159 88 118 Q62 146 71 173 Q56 155 64 106 M111 90 Q111 118 123 136 Q99 120 111 90 M137 82 Q142 123 160 144 Q176 118 169 94 Q168 122 158 129 Q143 116 137 82 M223 99 Q257 155 224 184 Q243 145 223 99")
	hairShine = ui.MustParsePath("M71 103 Q84 73 112 66 L99 81 Q91 81 83 99Z M118 68 Q134 63 145 66 Q138 80 120 79Z M192 73 Q217 81 229 101 L210 94Z")
	flick     = ui.MustParsePath("M144 53 C102 29 146 -5 172 16 C148 7 136 40 152 51Z")
	paw       = ui.MustParsePath("M87 219 C69 213 59 235 71 246 Q83 257 99 240 Q107 222 87 219Z")
	glimmer   = ui.MustParsePath("M0 -14 Q2 -2 12 0 Q2 2 0 14 Q-2 2 -12 0 Q-2 -2 0 -14Z")
)

type friendMood int

const (
	friendIdle friendMood = iota
	friendHappy
	friendCozy
	friendWinkLeft
	friendWinkRight
	friendSurprised
	friendLaugh
	friendShy
	friendPout
	friendSleepy
	friendKiss
	friendCheer
	friendCurious
)

// 使用插画的 260 高度坐标系。左右以观看者视角为准。
func friendHit(r ui.Rect, px, py, gaze, jump, tilt float32) friendMood {
	if r.H <= 0 || px < 0 || px >= r.W || py < 0 || py >= r.H {
		return friendIdle
	}
	k := friendScale(r)
	x := (px-r.W*friendCenter)/k - gaze*5
	y := lakeHeight - (r.H-py)/k - (5 - 9*jump - 2*tilt)
	switch {
	case x < -115 || x > 115 || y < 12:
		return friendIdle
	case y < 137:
		return friendCozy
	case y >= 198 && x >= -82 && x <= 82:
		return friendLaugh
	case y > 205 || x < -80 || x > 80:
		return friendIdle
	case x < -23:
		return friendWinkLeft
	case x > 23:
		return friendWinkRight
	default:
		return friendSurprised
	}
}

// 各部位共用一个进度，连点时从当前表情接续。
type friendFace struct {
	left, right, curve, grin, round, blush, pout, kiss, brow float32
}

var friendFaces = [...]friendFace{
	friendIdle:      {},
	friendHappy:     {left: 1, right: 1, curve: -10, grin: .55, blush: .5},
	friendCozy:      {left: 1, right: 1, curve: 8, blush: 1},
	friendWinkLeft:  {left: 1, curve: -11, grin: .65, blush: .7},
	friendWinkRight: {right: 1, curve: -11, grin: .65, blush: .7},
	friendSurprised: {round: 1, blush: .35},
	friendLaugh:     {left: 1, right: 1, curve: -14, grin: 1, blush: 1},
	friendShy:       {left: .29, right: .29, blush: 1, brow: .8},
	friendPout:      {pout: 1, blush: .95, brow: -1, left: .18, right: .18},
	friendSleepy:    {left: 1, right: 1, curve: 5, round: .85},
	friendKiss:      {left: 1, right: 1, curve: -8, kiss: 1, blush: 1},
	friendCheer:     {left: .43, right: .43, grin: 1, blush: .9, brow: .45},
	friendCurious:   {left: .2, right: .05, round: .68, brow: 1},
}

func (f friendFace) toward(to friendFace, t float32) friendFace {
	mix := func(a, b float32) float32 { return a + (b-a)*t }
	return friendFace{
		left: mix(f.left, to.left), right: mix(f.right, to.right), curve: mix(f.curve, to.curve),
		grin: mix(f.grin, to.grin), round: mix(f.round, to.round), blush: mix(f.blush, to.blush), pout: mix(f.pout, to.pout), kiss: mix(f.kiss, to.kiss), brow: mix(f.brow, to.brow),
	}
}

func (f friendFace) draw(p *ui.Painter, ink s.Color, gx, gy float32) {
	black := s.RGB(0, 0, 0)
	for i, closed := range [...]float32{f.left, f.right} {
		side := float32(2*i - 1)
		x, y := 150+side*42+gx*5, 164+gy*4
		if f.brow != 0 {
			lift := f.brow * side * 4
			p.Line(x-6, 144-lift, x+6, 144+lift, 2, s.RGBA(ink.R, ink.G, ink.B, max(f.brow, -f.brow)))
		}
		w := 10 + 3*f.blush
		p.Fill(ui.Rect{X: 150 + side*55 - w + gx*2, Y: 177 + gy*2, W: 2 * w, H: 8 + 2*f.blush},
			mixColor(s.Hex("#ffc4cb"), s.Hex("#ff929f"), f.blush), 5)
		// 眼睛先眯成细线，再弯成弧线。惊讶时变圆，保留纯黑瞳色。
		bend := max(float32(0), closed*2-1)
		if bend == 0 {
			h := 4 + (20-5*f.round)*(1-2*closed)
			w := 14 + (6*f.round-1)*(1-2*closed)
			p.Fill(ui.Rect{X: x - w/2, Y: y - h/2, W: w, H: h}, black, min(w, h)/2)
		} else {
			var eye ui.Path
			eye.MoveTo(x-7, y).QuadTo(x, y+f.curve*bend, x+7, y)
			p.StrokePath(&eye, 4, black)
		}
	}
	x, y := 150+gx*3, 179+gy*2-3*f.grin
	w := 7 + 4*f.grin - 2*f.round - 3*f.kiss
	open := 14*f.grin + 15*f.round
	var mouth ui.Path
	mouth.MoveTo(x-w, y).QuadTo(x, y+7-open-14*f.pout-10*f.kiss, x+w, y)
	if f.kiss > 0 {
		mouth.QuadTo(x-6*f.kiss, y+3*f.kiss, x+w, y+6*f.kiss)
	}
	if open > 0 {
		mouth.QuadTo(x, y+7+open*.75, x-w, y).Close()
		p.FillPath(&mouth, s.Hex("#ff9aa6"))
	}
	p.StrokePath(&mouth, 2.5, ink)
}

func (frame friendFrame) drawLogoFriend(p *ui.Painter, c lakePalette, gx, gy, tilt, jump float32, face friendFace) {
	ink := s.Hex("#43578e")
	white := s.Hex("#fcfdff")
	look := friendStyles[frame.outfit]
	blue := look.accent
	shadow := look.shadow
	skin := s.Hex("#fff0ec")
	paint := func(path *ui.Path, fill s.Color) { p.FillPath(path, fill); p.StrokePath(path, 4, ink) }
	mirrored := func(fn func()) {
		fn()
		p.Transform(ui.Scaling(-1, 1).Then(ui.Translation(300, 0)), fn)
	}
	paint(backHair, shadow)
	paint(coat, blue)
	p.Transform(ui.Rotation(-6+gx*4+tilt*3-jump*5).Around(150, 180), func() {
		mirrored(func() {
			p.Transform(ui.Rotation(-tilt*5-8*jump).Around(78, 86), func() {
				paint(catEar, mixColor(blue, white, .46))
				p.FillPath(earLining, blue)
			})
		})
		paint(faceShape, skin)
		p.FillPathGradient(bangs, ui.LinearGradient{From: white, To: mixColor(shadow, white, .4), Angle: 155})
		p.StrokePath(bangs, 4, ink)
		p.FillPath(hairShade, shadow)
		p.FillPath(hairShine, white)
		p.Transform(ui.Rotation(12*gx+jump*20).Around(148, 53), func() { p.FillPath(flick, white) })
		for i := 0; i < 2; i++ {
			x, y := float32(180+10*i), float32(89+12*i)
			p.Transform(ui.Rotation(-34).Around(x, y), func() {
				pin := ui.Rect{X: x, Y: y, W: 33, H: 8}
				p.Fill(pin, blue, 4)
				p.Border(pin, s.Hex("#5373c3"), 1.4, 4)
			})
		}
		frame.accessory(p, blue, ink)
		face.draw(p, ink, gx, gy)
	})
	p.Transform(ui.Rotation(-7+7*jump+tilt*3).Around(150, 224).Then(ui.Translation(0, -5*tilt-4*jump)), func() {
		photo := ui.Rect{X: 79, Y: 196, W: 142, H: 103}
		p.Fill(photo, white, 16)
		p.Border(photo, ink, 4, 16)
		print := ui.Rect{X: 91, Y: 208, W: 118, H: 78}
		p.FillGradient(print, ui.LinearGradient{From: c.sky, To: c.haze, Angle: 180}, 9)
		dot(p, 175, 225, 10, c.light)
		var hills ui.Path
		hills.MoveTo(91, 260).LineTo(119, 230).QuadTo(123, 226, 128, 230).LineTo(156, 253).LineTo(179, 241).LineTo(209, 259).LineTo(209, 278).LineTo(91, 278).Close()
		p.FillPath(&hills, c.front)
		if frame.photo != nil {
			p.Clip(print, 9, func() { p.Image(frame.photo, print, ui.Cover) })
		}
		if frame.fx == fxPhoto {
			p.Fill(print, s.RGBA(255, 255, 255, max(0, 1-frame.progress*3)), 9)
		}
		mirrored(func() { paint(paw, skin) })
	})
	for _, d := range []float32{-1, 1} {
		k := .7 + tilt*.16 + jump*.32
		p.Transform(ui.Scaling(k, k).Then(ui.Translation(150+d*(130+6*jump), 119+d*34-8*jump)), func() {
			p.FillPath(glimmer, c.light)
			p.StrokePath(glimmer, 1.6, white)
		})
	}
}
