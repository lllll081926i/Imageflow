package engine

import (
	"image"
	"math"
)

type FilterRequest struct {
	Kind     string  `json:"kind"`
	Strength float64 `json:"strength"`
	Amount   float64 `json:"amount"`
	Radius   float64 `json:"radius"`
	Levels   int     `json:"levels"`
	Angle    float64 `json:"angle"`
}

type FilterKind struct {
	Key    string
	Label  string
	Group  string
	Params string
}

var FilterCatalog = []FilterKind{
	{Key: "grayscale", Label: "黑白", Group: "基础"},
	{Key: "invert", Label: "反相", Group: "基础"},
	{Key: "sepia", Label: "复古", Group: "基础"},
	{Key: "warm", Label: "暖色", Group: "基础"},
	{Key: "cool", Label: "冷色", Group: "基础"},
	{Key: "grain", Label: "胶片颗粒", Group: "纹理", Params: "amount"},
	{Key: "vignette", Label: "暗角", Group: "纹理", Params: "amount"},
	{Key: "blur", Label: "高斯模糊", Group: "算法", Params: "radius"},
	{Key: "motion", Label: "运动模糊", Group: "算法", Params: "radius"},
	{Key: "sharpen", Label: "锐化", Group: "算法", Params: "amount"},
	{Key: "emboss", Label: "浮雕", Group: "算法"},
	{Key: "edges", Label: "边缘检测", Group: "算法"},
	{Key: "sketch", Label: "素描", Group: "算法"},
	{Key: "pixelate", Label: "像素化", Group: "算法", Params: "radius"},
	{Key: "posterize", Label: "减色", Group: "风格", Params: "levels"},
}

func FilterLabel(key string) string {
	for _, k := range FilterCatalog {
		if k.Key == key {
			return k.Label
		}
	}
	return key
}

func ApplyFilter(src image.Image, req FilterRequest) image.Image {
	if src == nil {
		return nil
	}
	strength := clampF(req.Strength, 0, 100) / 100
	if strength <= 0 {
		return src
	}
	filtered := runFilter(src, req)
	if strength >= 1 {
		return filtered
	}
	return blendImages(src, filtered, strength)
}

func runFilter(src image.Image, req FilterRequest) image.Image {
	switch req.Kind {
	case "grayscale":
		return mapNRGBA(src, func(r, g, b uint8) (uint8, uint8, uint8) {
			l := luma8(r, g, b)
			return l, l, l
		})
	case "invert":
		var lut [256]uint8
		for i := range lut {
			lut[i] = uint8(255 - i)
		}
		return applyRGBLUT(src, &lut, &lut, &lut)
	case "sepia":
		return mapNRGBA(src, func(r, g, b uint8) (uint8, uint8, uint8) {
			ri, gi, bi := int(r), int(g), int(b)
			return clampU8((101*ri + 197*gi + 48*bi + 128) >> 8),
				clampU8((89*ri + 176*gi + 43*bi + 128) >> 8),
				clampU8((70*ri + 137*gi + 34*bi + 128) >> 8)
		})
	case "warm":
		var rL, gL, bL [256]uint8
		for i := 0; i < 256; i++ {
			rL[i] = clampTo8(float64(i) * 1.10)
			gL[i] = clampTo8(float64(i) * 1.02)
			bL[i] = clampTo8(float64(i) * 0.88)
		}
		return applyRGBLUT(src, &rL, &gL, &bL)
	case "cool":
		var rL, gL, bL [256]uint8
		for i := 0; i < 256; i++ {
			rL[i] = clampTo8(float64(i) * 0.88)
			gL[i] = uint8(i)
			bL[i] = clampTo8(float64(i) * 1.12)
		}
		return applyRGBLUT(src, &rL, &gL, &bL)
	case "grain":
		return grainFilter(src, clampF(req.Amount, 0, 100)/100)
	case "vignette":
		return vignetteFilter(src, clampF(req.Amount, 0, 100)/100)
	case "blur":
		return boxBlur(src, int(clampF(req.Radius, 1, 64)))
	case "motion":
		return motionBlur(src, int(clampF(req.Radius, 1, 64)), req.Angle)
	case "sharpen":
		return sharpenFilter(src, clampF(req.Amount, 0, 100)/100)
	case "emboss":
		return embossFilter(src)
	case "edges":
		return edgeFilter(src, false)
	case "sketch":
		return edgeFilter(src, true)
	case "pixelate":
		return pixelateFilter(src, int(clampF(req.Radius, 2, 128)))
	case "posterize":
		levels := req.Levels
		if levels < 2 || levels > 32 {
			levels = 6
		}
		return posterizeFilter(src, levels)
	}
	return src
}

func applyRGBLUT(src image.Image, rL, gL, bL *[256]uint8) *image.NRGBA {
	s := asNRGBA(src)
	w, h := s.Bounds().Dx(), s.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sr := s.Pix[y*s.Stride:]
			dr := dst.Pix[y*dst.Stride:]
			for x := 0; x < w; x++ {
				o := x * 4
				dr[o+0] = rL[sr[o+0]]
				dr[o+1] = gL[sr[o+1]]
				dr[o+2] = bL[sr[o+2]]
				dr[o+3] = sr[o+3]
			}
		}
	})
	return dst
}

func mapNRGBA(src image.Image, fn func(r, g, b uint8) (uint8, uint8, uint8)) *image.NRGBA {
	s := asNRGBA(src)
	w, h := s.Bounds().Dx(), s.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sr := s.Pix[y*s.Stride:]
			dr := dst.Pix[y*dst.Stride:]
			for x := 0; x < w; x++ {
				o := x * 4
				dr[o+0], dr[o+1], dr[o+2] = fn(sr[o+0], sr[o+1], sr[o+2])
				dr[o+3] = sr[o+3]
			}
		}
	})
	return dst
}

func blendImages(base, top image.Image, k float64) *image.NRGBA {
	a := asNRGBA(base)
	b := asNRGBA(top)
	w, h := a.Bounds().Dx(), a.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	w2 := int(clampF(k, 0, 1)*256 + 0.5)
	w1 := 256 - w2
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			ar := a.Pix[y*a.Stride:]
			br := b.Pix[y*b.Stride:]
			dr := dst.Pix[y*dst.Stride:]
			for x := 0; x < w*4; x++ {
				dr[x] = uint8((int(ar[x])*w1 + int(br[x])*w2 + 128) >> 8)
			}
		}
	})
	return dst
}

func grainFilter(src image.Image, amount float64) *image.NRGBA {
	s := asNRGBA(src)
	w, h := s.Bounds().Dx(), s.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	scale := amount * 48
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			state := uint32(0x9E3779B9) ^ uint32(y+1)*0x85EBCA6B
			sr := s.Pix[y*s.Stride:]
			dr := dst.Pix[y*dst.Stride:]
			for x := 0; x < w; x++ {
				state = state*1664525 + 1013904223
				n := int((float64(state>>16)/65535.0*2 - 1) * scale)
				o := x * 4
				dr[o+0] = clampU8(int(sr[o+0]) + n)
				dr[o+1] = clampU8(int(sr[o+1]) + n)
				dr[o+2] = clampU8(int(sr[o+2]) + n)
				dr[o+3] = sr[o+3]
			}
		}
	})
	return dst
}

func vignetteFilter(src image.Image, amount float64) *image.NRGBA {
	s := asNRGBA(src)
	w, h := s.Bounds().Dx(), s.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	cx, cy := float64(w)/2, float64(h)/2
	maxR2 := cx*cx + cy*cy
	if maxR2 == 0 {
		maxR2 = 1
	}
	invMaxR2 := 1.2 * amount / maxR2
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			dy := float64(y) - cy
			dy2 := dy * dy
			sr := s.Pix[y*s.Stride:]
			dr := dst.Pix[y*dst.Stride:]
			for x := 0; x < w; x++ {
				dx := float64(x) - cx
				d2 := dx*dx + dy2
				k := 1 - d2*invMaxR2
				if k < 0 {
					k = 0
				}
				ki := int(k*256 + 0.5)
				o := x * 4
				dr[o+0] = uint8((int(sr[o+0]) * ki) >> 8)
				dr[o+1] = uint8((int(sr[o+1]) * ki) >> 8)
				dr[o+2] = uint8((int(sr[o+2]) * ki) >> 8)
				dr[o+3] = sr[o+3]
			}
		}
	})
	return dst
}

func motionBlur(src image.Image, radius int, angle float64) *image.NRGBA {
	s := asNRGBA(src)
	if radius < 1 {
		return cloneNRGBA(s)
	}
	w, h := s.Bounds().Dx(), s.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	rad := angle * math.Pi / 180
	dx, dy := math.Cos(rad), math.Sin(rad)
	type step struct{ ox, oy int }
	steps := make([]step, 0, 2*radius+1)
	for t := -radius; t <= radius; t++ {
		steps = append(steps, step{int(float64(t)*dx + 0.5), int(float64(t)*dy + 0.5)})
	}
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			dr := dst.Pix[y*dst.Stride:]
			for x := 0; x < w; x++ {
				var sr, sg, sb, sa, n int
				for _, st := range steps {
					sx, sy := x+st.ox, y+st.oy
					if sx < 0 || sy < 0 || sx >= w || sy >= h {
						continue
					}
					off := sy*s.Stride + sx*4
					sr += int(s.Pix[off+0])
					sg += int(s.Pix[off+1])
					sb += int(s.Pix[off+2])
					sa += int(s.Pix[off+3])
					n++
				}
				if n > 0 {
					o := x * 4
					dr[o+0] = uint8(sr / n)
					dr[o+1] = uint8(sg / n)
					dr[o+2] = uint8(sb / n)
					dr[o+3] = uint8(sa / n)
				}
			}
		}
	})
	return dst
}

// sharpenFilter applies a single-pass 3x3 unsharp mask directly over Pix.
func sharpenFilter(src image.Image, amount float64) *image.NRGBA {
	s := asNRGBA(src)
	w, h := s.Bounds().Dx(), s.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	if w <= 0 || h <= 0 {
		return dst
	}
	k := clampF(amount, 0, 1) * 1.5
	ki := int(k*256 + 0.5)
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			ym := max(0, y-1)
			yp := min(h-1, y+1)
			rM := s.Pix[ym*s.Stride:]
			r0 := s.Pix[y*s.Stride:]
			rP := s.Pix[yp*s.Stride:]
			dr := dst.Pix[y*dst.Stride:]
			for x := 0; x < w; x++ {
				xm := max(0, x-1) * 4
				x0 := x * 4
				xp := min(w-1, x+1) * 4
				for ch := 0; ch < 3; ch++ {
					blur := (int(rM[xm+ch]) + int(rM[x0+ch]) + int(rM[xp+ch]) +
						int(r0[xm+ch]) + int(r0[x0+ch]) + int(r0[xp+ch]) +
						int(rP[xm+ch]) + int(rP[x0+ch]) + int(rP[xp+ch])) / 9
					v := int(r0[x0+ch])
					dr[x0+ch] = clampU8(v + (((v - blur) * ki) >> 8))
				}
				dr[x0+3] = r0[x0+3]
			}
		}
	})
	return dst
}

func embossFilter(src image.Image) *image.NRGBA {
	s := asNRGBA(src)
	w, h := s.Bounds().Dx(), s.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			r0 := s.Pix[y*s.Stride:]
			dr := dst.Pix[y*dst.Stride:]
			for x := 0; x < w; x++ {
				var a1, a2 int = 128, 128
				if x > 0 && y > 0 {
					o := (y-1)*s.Stride + (x-1)*4
					a1 = int(luma8(s.Pix[o], s.Pix[o+1], s.Pix[o+2]))
				}
				if x+1 < w && y+1 < h {
					o := (y+1)*s.Stride + (x+1)*4
					a2 = int(luma8(s.Pix[o], s.Pix[o+1], s.Pix[o+2]))
				}
				l := clampU8(128 + a2 - a1)
				o := x * 4
				dr[o+0], dr[o+1], dr[o+2], dr[o+3] = l, l, l, r0[o+3]
			}
		}
	})
	return dst
}

func edgeFilter(src image.Image, invertOut bool) *image.NRGBA {
	s := asNRGBA(src)
	w, h := s.Bounds().Dx(), s.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	lumas := make([]uint8, w*h)
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sr := s.Pix[y*s.Stride:]
			lr := lumas[y*w:]
			for x := 0; x < w; x++ {
				o := x * 4
				lr[x] = luma8(sr[o+0], sr[o+1], sr[o+2])
			}
		}
	})
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sr := s.Pix[y*s.Stride:]
			dr := dst.Pix[y*dst.Stride:]
			if y > 0 && y+1 < h && w > 2 {
				rm := lumas[(y-1)*w:]
				r0 := lumas[y*w:]
				rp := lumas[(y+1)*w:]
				for x := 1; x < w-1; x++ {
					tl, tc, tr := int(rm[x-1]), int(rm[x]), int(rm[x+1])
					ml, mr := int(r0[x-1]), int(r0[x+1])
					bl, bc, br := int(rp[x-1]), int(rp[x]), int(rp[x+1])
					gx := -tl + tr - 2*ml + 2*mr - bl + br
					gy := -tl - 2*tc - tr + bl + 2*bc + br
					l := clampU8(int(math.Sqrt(float64(gx*gx+gy*gy)) + 0.5))
					if invertOut {
						l = 255 - l
					}
					o := x * 4
					dr[o+0], dr[o+1], dr[o+2], dr[o+3] = l, l, l, sr[o+3]
				}
			}
			// Borders (and narrow images).
			at := func(px, py int) int {
				if px < 0 || py < 0 || px >= w || py >= h {
					return 0
				}
				return int(lumas[py*w+px])
			}
			for x := 0; x < w; x++ {
				if y > 0 && y+1 < h && x > 0 && x+1 < w {
					x = w - 2
					continue
				}
				gx := -at(x-1, y-1) + at(x+1, y-1) - 2*at(x-1, y) + 2*at(x+1, y) - at(x-1, y+1) + at(x+1, y+1)
				gy := -at(x-1, y-1) - 2*at(x, y-1) - at(x+1, y-1) + at(x-1, y+1) + 2*at(x, y+1) + at(x+1, y+1)
				l := clampU8(int(math.Sqrt(float64(gx*gx+gy*gy)) + 0.5))
				if invertOut {
					l = 255 - l
				}
				o := x * 4
				dr[o+0], dr[o+1], dr[o+2], dr[o+3] = l, l, l, sr[o+3]
			}
		}
	})
	return dst
}

func pixelateFilter(src image.Image, block int) *image.NRGBA {
	dst := cloneNRGBA(src)
	b := dst.Bounds()
	_ = pixelateRegion(dst, 0, 0, float64(b.Dx()), float64(b.Dy()), block)
	return dst
}

func posterizeFilter(src image.Image, levels int) *image.NRGBA {
	levels = max(2, levels)
	step := 255.0 / float64(levels-1)
	var lut [256]uint8
	for i := 0; i < 256; i++ {
		q := math.Floor(float64(i)/step + 0.5)
		lut[i] = clampTo8(q * step)
	}
	return applyRGBLUT(src, &lut, &lut, &lut)
}
