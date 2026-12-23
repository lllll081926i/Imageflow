package engine

import (
	"context"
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
	// Context cancels a job in flight; nil means no cancellation.
	Context context.Context `json:"-"`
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
	{Key: "duotone", Label: "双色调", Group: "风格", Params: "amount"},
	{Key: "chromatic", Label: "色差故障", Group: "风格", Params: "radius"},
	{Key: "bloom", Label: "柔光辉光", Group: "风格", Params: "amount"},
	{Key: "tiltshift", Label: "移轴虚化", Group: "纹理", Params: "radius"},
	{Key: "halftone", Label: "半调网点", Group: "风格", Params: "radius"},
	{Key: "film", Label: "胶片暖调", Group: "风格", Params: "amount"},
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
	return ApplyFilterContext(req.Context, src, req)
}

// ApplyFilterContext applies the filter and stops between stages when ctx is
// canceled, returning nil for the caller to treat as a cancelled job.
func ApplyFilterContext(ctx context.Context, src image.Image, req FilterRequest) image.Image {
	if src == nil || contextDone(ctx) {
		return nil
	}
	strength := clampF(req.Strength, 0, 100) / 100
	if strength <= 0 {
		return src
	}
	filtered := runFilter(src, req)
	if contextDone(ctx) {
		return nil
	}
	if strength >= 1 {
		return filtered
	}
	out := blendImages(src, filtered, strength)
	if contextDone(ctx) {
		return nil
	}
	return out
}

func runFilter(src image.Image, req FilterRequest) image.Image {
	switch req.Kind {
	case "grayscale", "bw":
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
	case "sepia", "vintage":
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
	case "duotone":
		return duotoneFilter(src, clampF(req.Amount, 0, 100)/100)
	case "chromatic":
		return chromaticAberrationFilter(src, int(clampF(req.Radius, 1, 32)))
	case "bloom":
		return bloomFilter(src, clampF(req.Amount, 0, 100)/100)
	case "tiltshift":
		return tiltShiftFilter(src, int(clampF(req.Radius, 2, 32)))
	case "halftone":
		return halftoneFilter(src, int(clampF(req.Radius, 3, 24)))
	case "film":
		return filmWarmFilter(src, clampF(req.Amount, 0, 100)/100)
	}
	return src
}

// duotoneFilter maps luminance onto a deep indigo-to-peach editorial gradient.
func duotoneFilter(src image.Image, boost float64) *image.NRGBA {
	if boost <= 0 {
		boost = 0.65
	}
	// Deep navy shadow -> vibrant coral/peach highlight.
	sr, sg, sb := 24.0, 28.0, 74.0
	hr, hg, hb := 252.0, 178.0, 128.0
	var rL, gL, bL [256]uint8
	gamma := 1.0 - (boost-0.5)*0.4
	for i := range 256 {
		t := math.Pow(float64(i)/255.0, gamma)
		rL[i] = clampTo8(sr + (hr-sr)*t)
		gL[i] = clampTo8(sg + (hg-sg)*t)
		bL[i] = clampTo8(sb + (hb-sb)*t)
	}
	s := asNRGBA(src)
	w, h := s.Bounds().Dx(), s.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sRow := s.Pix[y*s.Stride:]
			dRow := dst.Pix[y*dst.Stride:]
			for x := range w {
				o := x * 4
				l := luma8(sRow[o+0], sRow[o+1], sRow[o+2])
				dRow[o+0] = rL[l]
				dRow[o+1] = gL[l]
				dRow[o+2] = bL[l]
				dRow[o+3] = sRow[o+3]
			}
		}
	})
	return dst
}

// chromaticAberrationFilter shifts R and B horizontally in opposite directions for retro lens fringing.
func chromaticAberrationFilter(src image.Image, shift int) *image.NRGBA {
	s := asNRGBA(src)
	w, h := s.Bounds().Dx(), s.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	if w <= 0 || h <= 0 {
		return dst
	}
	shift = clamp(shift, 1, max(1, w/8))
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sRow := s.Pix[y*s.Stride:]
			dRow := dst.Pix[y*dst.Stride:]
			for x := range w {
				rx := clamp(x-shift, 0, w-1) * 4
				bx := clamp(x+shift, 0, w-1) * 4
				o := x * 4
				dRow[o+0] = sRow[rx+0]
				dRow[o+1] = sRow[o+1]
				dRow[o+2] = sRow[bx+2]
				dRow[o+3] = sRow[o+3]
			}
		}
	})
	return dst
}

// bloomFilter creates a dreamy Orton-style highlight glow via soft blur + screen blend.
func bloomFilter(src image.Image, amount float64) *image.NRGBA {
	if amount <= 0 {
		amount = 0.5
	}
	s := asNRGBA(src)
	w, h := s.Bounds().Dx(), s.Bounds().Dy()
	blurred := boxBlur(s, clamp(max(w, h)/80, 4, 24))
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	k := float32(amount * 0.72)
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sRow := s.Pix[y*s.Stride:]
			bRow := blurred.Pix[y*blurred.Stride:]
			dRow := dst.Pix[y*dst.Stride:]
			for x := range w {
				o := x * 4
				for c := range 3 {
					base := float32(sRow[o+c])
					glow := float32(bRow[o+c])
					screen := 255 - (255-base)*(255-glow)/255
					v := base + (screen-base)*k
					if v >= 255 {
						dRow[o+c] = 255
					} else {
						dRow[o+c] = uint8(v + 0.5)
					}
				}
				dRow[o+3] = sRow[o+3]
			}
		}
	})
	return dst
}

// tiltShiftFilter keeps a sharp horizontal focus band in the middle while blurring top and bottom.
func tiltShiftFilter(src image.Image, radius int) *image.NRGBA {
	s := asNRGBA(src)
	w, h := s.Bounds().Dx(), s.Bounds().Dy()
	blurred := boxBlur(s, clamp(radius, 2, 32))
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	cy := float64(h) * 0.5
	halfBand := float64(h) * 0.14
	fadeSpan := max(1.0, float64(h)*0.22)
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			dist := math.Abs(float64(y) - cy)
			k := clampF((dist-halfBand)/fadeSpan, 0, 1)
			// Smoothstep transition between sharp and blurred zones.
			k = k * k * (3 - 2*k)
			ki := int(k*256 + 0.5)
			inv := 256 - ki
			sRow := s.Pix[y*s.Stride:]
			bRow := blurred.Pix[y*blurred.Stride:]
			dRow := dst.Pix[y*dst.Stride:]
			for x := range w {
				o := x * 4
				dRow[o+0] = uint8((int(sRow[o+0])*inv + int(bRow[o+0])*ki + 128) >> 8)
				dRow[o+1] = uint8((int(sRow[o+1])*inv + int(bRow[o+1])*ki + 128) >> 8)
				dRow[o+2] = uint8((int(sRow[o+2])*inv + int(bRow[o+2])*ki + 128) >> 8)
				dRow[o+3] = sRow[o+3]
			}
		}
	})
	return dst
}

// halftoneFilter renders classic print-style monochrome dot screens.
func halftoneFilter(src image.Image, cell int) *image.NRGBA {
	s := asNRGBA(src)
	w, h := s.Bounds().Dx(), s.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	cell = clamp(cell, 3, 24)
	maxR := float64(cell) * 0.56
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			cy := (y/cell)*cell + cell/2
			if cy >= h {
				cy = h - 1
			}
			dy := float64(y - cy)
			dy2 := dy * dy
			cRow := s.Pix[cy*s.Stride:]
			sRow := s.Pix[y*s.Stride:]
			dRow := dst.Pix[y*dst.Stride:]
			for x := range w {
				cx := (x/cell)*cell + cell/2
				if cx >= w {
					cx = w - 1
				}
				co := cx * 4
				lum := float64(luma8(cRow[co+0], cRow[co+1], cRow[co+2])) / 255.0
				r := math.Sqrt(1-lum) * maxR
				dx := float64(x - cx)
				v := uint8(248)
				if dx*dx+dy2 <= r*r {
					v = 24
				}
				o := x * 4
				dRow[o+0], dRow[o+1], dRow[o+2], dRow[o+3] = v, v, v, sRow[o+3]
			}
		}
	})
	return dst
}

// filmWarmFilter emulates classic warm daylight color negative film (lifted blacks, warm highlights).
func filmWarmFilter(src image.Image, amount float64) *image.NRGBA {
	if amount <= 0 {
		amount = 0.7
	}
	var rL, gL, bL [256]uint8
	for i := range 256 {
		x := float64(i) / 255.0
		// Subtle S-curve with lifted blacks and creamy warm highlights.
		sc := x*x*(3-2*x)*0.35 + x*0.65
		r := (0.04 + sc*0.98) * 255
		g := (0.03 + sc*0.95) * 255
		b := (0.05 + sc*0.87) * 255
		rL[i] = clampTo8(float64(i) + (r-float64(i))*amount)
		gL[i] = clampTo8(float64(i) + (g-float64(i))*amount)
		bL[i] = clampTo8(float64(i) + (b-float64(i))*amount)
	}
	return applyRGBLUT(src, &rL, &gL, &bL)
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
	type step struct{ ox, oy, off int }
	steps := make([]step, 0, 2*radius+1)
	minOX, maxOX, minOY, maxOY := 0, 0, 0, 0
	for t := -radius; t <= radius; t++ {
		ox := int(float64(t)*dx + 0.5)
		oy := int(float64(t)*dy + 0.5)
		minOX, maxOX = min(minOX, ox), max(maxOX, ox)
		minOY, maxOY = min(minOY, oy), max(maxOY, oy)
		steps = append(steps, step{ox: ox, oy: oy, off: oy*s.Stride + ox*4})
	}
	invFull := divRecip24(len(steps))
	inX0, inX1 := max(0, -minOX), min(w, w-maxOX)
	inY0, inY1 := max(0, -minOY), min(h, h-maxOY)
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			dr := dst.Pix[y*dst.Stride:]
			rowOff := y * s.Stride
			innerRow := y >= inY0 && y < inY1 && inX0 < inX1
			for x := 0; x < w; x++ {
				if innerRow && x >= inX0 && x < inX1 {
					base := rowOff + x*4
					var sr, sg, sb, sa uint32
					for _, st := range steps {
						off := base + st.off
						sr += uint32(s.Pix[off+0])
						sg += uint32(s.Pix[off+1])
						sb += uint32(s.Pix[off+2])
						sa += uint32(s.Pix[off+3])
					}
					o := x * 4
					dr[o+0] = uint8((sr * invFull) >> 24)
					dr[o+1] = uint8((sg * invFull) >> 24)
					dr[o+2] = uint8((sb * invFull) >> 24)
					dr[o+3] = uint8((sa * invFull) >> 24)
					continue
				}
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
	const inv9 = 7282 // (sum * 7282) >> 16 == sum / 9 for all 0 <= sum <= 2295
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			ym := max(0, y-1)
			yp := min(h-1, y+1)
			rM := s.Pix[ym*s.Stride:]
			r0 := s.Pix[y*s.Stride:]
			rP := s.Pix[yp*s.Stride:]
			dr := dst.Pix[y*dst.Stride:]
			// Left edge x = 0
			{
				xp := min(w-1, 1) * 4
				for ch := range 3 {
					sum := int(rM[ch]) + int(rM[ch]) + int(rM[xp+ch]) +
						int(r0[ch]) + int(r0[ch]) + int(r0[xp+ch]) +
						int(rP[ch]) + int(rP[ch]) + int(rP[xp+ch])
					blur := (sum * inv9) >> 16
					v := int(r0[ch])
					dr[ch] = clampU8(v + (((v - blur) * ki) >> 8))
				}
				dr[3] = r0[3]
			}
			// Interior: x in [1, w-1) with no boundary clamps
			for x := 1; x < w-1; x++ {
				x0 := x * 4
				xm := x0 - 4
				xp := x0 + 4
				sum0 := int(rM[xm]) + int(rM[x0]) + int(rM[xp]) +
					int(r0[xm]) + int(r0[x0]) + int(r0[xp]) +
					int(rP[xm]) + int(rP[x0]) + int(rP[xp])
				v0 := int(r0[x0])
				dr[x0] = clampU8(v0 + (((v0 - ((sum0 * inv9) >> 16)) * ki) >> 8))

				sum1 := int(rM[xm+1]) + int(rM[x0+1]) + int(rM[xp+1]) +
					int(r0[xm+1]) + int(r0[x0+1]) + int(r0[xp+1]) +
					int(rP[xm+1]) + int(rP[x0+1]) + int(rP[xp+1])
				v1 := int(r0[x0+1])
				dr[x0+1] = clampU8(v1 + (((v1 - ((sum1 * inv9) >> 16)) * ki) >> 8))

				sum2 := int(rM[xm+2]) + int(rM[x0+2]) + int(rM[xp+2]) +
					int(r0[xm+2]) + int(r0[x0+2]) + int(r0[xp+2]) +
					int(rP[xm+2]) + int(rP[x0+2]) + int(rP[xp+2])
				v2 := int(r0[x0+2])
				dr[x0+2] = clampU8(v2 + (((v2 - ((sum2 * inv9) >> 16)) * ki) >> 8))
				dr[x0+3] = r0[x0+3]
			}
			// Right edge x = w-1
			if w > 1 {
				x0 := (w - 1) * 4
				xm := x0 - 4
				for ch := range 3 {
					sum := int(rM[xm+ch]) + int(rM[x0+ch]) + int(rM[x0+ch]) +
						int(r0[xm+ch]) + int(r0[x0+ch]) + int(r0[x0+ch]) +
						int(rP[xm+ch]) + int(rP[x0+ch]) + int(rP[x0+ch])
					blur := (sum * inv9) >> 16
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
	if w <= 0 || h <= 0 {
		return dst
	}
	fillLumaRow := func(py int, buf []uint8) {
		if py < 0 || py >= h {
			clear(buf)
			return
		}
		sr := s.Pix[py*s.Stride:]
		for x := range w {
			o := x * 4
			buf[x] = luma8(sr[o+0], sr[o+1], sr[o+2])
		}
	}
	parallelRows(h, w*h, func(y0, y1 int) {
		ring := make([]uint8, w*3)
		rPrev := ring[0:w]
		rCurr := ring[w : 2*w]
		rNext := ring[2*w : 3*w]
		fillLumaRow(y0-1, rPrev)
		fillLumaRow(y0, rCurr)
		for y := y0; y < y1; y++ {
			fillLumaRow(y+1, rNext)
			sr := s.Pix[y*s.Stride:]
			dr := dst.Pix[y*dst.Stride:]
			sobelMag := func(gx, gy int) uint8 {
				m2 := gx*gx + gy*gy
				var l uint8
				if m2 >= 65025 {
					l = 255
				} else {
					l = uint8(math.Sqrt(float64(m2)) + 0.5)
				}
				if invertOut {
					l = 255 - l
				}
				return l
			}
			// Left border x = 0
			{
				tr, mr, br := 0, 0, 0
				if w > 1 {
					tr, mr, br = int(rPrev[1]), int(rCurr[1]), int(rNext[1])
				}
				gx := tr + 2*mr + br
				gy := -2*int(rPrev[0]) - tr + 2*int(rNext[0]) + br
				l := sobelMag(gx, gy)
				dr[0], dr[1], dr[2], dr[3] = l, l, l, sr[3]
			}
			for x := 1; x < w-1; x++ {
				tl, tc, tr := int(rPrev[x-1]), int(rPrev[x]), int(rPrev[x+1])
				ml, mr := int(rCurr[x-1]), int(rCurr[x+1])
				bl, bc, br := int(rNext[x-1]), int(rNext[x]), int(rNext[x+1])
				gx := -tl + tr - 2*ml + 2*mr - bl + br
				gy := -tl - 2*tc - tr + bl + 2*bc + br
				l := sobelMag(gx, gy)
				o := x * 4
				dr[o+0], dr[o+1], dr[o+2], dr[o+3] = l, l, l, sr[o+3]
			}
			// Right border x = w-1
			if w > 1 {
				x := w - 1
				tl, tc := int(rPrev[x-1]), int(rPrev[x])
				ml := int(rCurr[x-1])
				bl, bc := int(rNext[x-1]), int(rNext[x])
				gx := -tl - 2*ml - bl
				gy := -tl - 2*tc + bl + 2*bc
				l := sobelMag(gx, gy)
				o := x * 4
				dr[o+0], dr[o+1], dr[o+2], dr[o+3] = l, l, l, sr[o+3]
			}
			rPrev, rCurr, rNext = rCurr, rNext, rPrev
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
