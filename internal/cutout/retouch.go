package cutout

import "math"

// Stroke 使用原图归一化坐标，半径为短边的比例。笔迹不写入模型蒙版。
type Stroke struct {
	Points []Point
	Radius float64
	Erase  bool
}

type Point struct{ X, Y float64 }

func retouch(alpha []uint8, w, h int, strokes []Stroke) {
	for _, s := range strokes {
		r := s.Radius * float64(min(w, h))
		if !(r > 0 && s.Radius <= 1) {
			continue
		}
		var ax, ay float64
		for i, p := range s.Points {
			bx, by := p.X*float64(w), p.Y*float64(h)
			if i == 0 {
				ax, ay = bx, by
			}
			dx, dy := bx-ax, by-ay
			d2 := dx*dx + dy*dy
			// 只更新线段附近的像素，连续事件间距离较大时也不会断线。
			x0, x1 := max(0, int(min(ax, bx)-r-1)), min(w, int(max(ax, bx)+r+1))
			y0, y1 := max(0, int(min(ay, by)-r-1)), min(h, int(max(ay, by)+r+1))
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					px, py := float64(x)+.5-ax, float64(y)+.5-ay
					t := 0.0
					if d2 > 0 {
						t = min(1, max(0, (px*dx+py*dy)/d2))
					}
					ex, ey := px-t*dx, py-t*dy
					a := uint8(255*min(1, max(0, r+.5-math.Sqrt(ex*ex+ey*ey))) + .5)
					k := y*w + x
					if s.Erase {
						alpha[k] = min(alpha[k], 255-a)
					} else {
						alpha[k] = max(alpha[k], a)
					}
				}
			}
			ax, ay = bx, by
		}
	}
}
