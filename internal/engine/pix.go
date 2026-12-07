package engine

import (
	"cmp"
	"image"
	"image/color"
	"image/draw"
	"math"
	"runtime"
	"sync"
)

// parallelRows shards [0, h) across CPU workers when the image is large enough
// to amortize goroutine synchronization.
func parallelRows(h, totalPixels int, fn func(y0, y1 int)) {
	if h <= 0 {
		return
	}
	workers := runtime.GOMAXPROCS(0)
	if workers <= 1 || totalPixels < 65536 || h < 8 {
		fn(0, h)
		return
	}
	if workers > h {
		workers = h
	}
	var wg sync.WaitGroup
	wg.Add(workers)
	for worker := range workers {
		y0 := worker * h / workers
		y1 := (worker + 1) * h / workers
		go func() {
			defer wg.Done()
			fn(y0, y1)
		}()
	}
	wg.Wait()
}

// asNRGBA returns an origin-zero *image.NRGBA view of src, avoiding allocation
// when src already has that layout and using fast direct-Pix loops otherwise.
func asNRGBA(src image.Image) *image.NRGBA {
	if src == nil {
		return nil
	}
	if n, ok := src.(*image.NRGBA); ok && n.Rect.Min == (image.Point{}) {
		return n
	}
	return cloneNRGBA(src)
}

// cloneNRGBA copies src into a fresh origin-zero *image.NRGBA.
func cloneNRGBA(src image.Image) *image.NRGBA {
	if src == nil {
		return nil
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	if w <= 0 || h <= 0 {
		return dst
	}
	total := w * h
	switch s := src.(type) {
	case *image.NRGBA:
		rowBytes := w * 4
		parallelRows(h, total, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				so := s.PixOffset(b.Min.X, b.Min.Y+y)
				do := y * dst.Stride
				copy(dst.Pix[do:do+rowBytes], s.Pix[so:so+rowBytes])
			}
		})
	case *image.RGBA:
		parallelRows(h, total, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				so := s.PixOffset(b.Min.X, b.Min.Y+y)
				do := y * dst.Stride
				for x := 0; x < w; x++ {
					a := s.Pix[so+3]
					switch a {
					case 0:
					case 255:
						dst.Pix[do+0] = s.Pix[so+0]
						dst.Pix[do+1] = s.Pix[so+1]
						dst.Pix[do+2] = s.Pix[so+2]
						dst.Pix[do+3] = 255
					default:
						ia := uint32(a)
						dst.Pix[do+0] = uint8(min(255, (uint32(s.Pix[so+0])*255+ia/2)/ia))
						dst.Pix[do+1] = uint8(min(255, (uint32(s.Pix[so+1])*255+ia/2)/ia))
						dst.Pix[do+2] = uint8(min(255, (uint32(s.Pix[so+2])*255+ia/2)/ia))
						dst.Pix[do+3] = a
					}
					so += 4
					do += 4
				}
			}
		})
	case *image.YCbCr:
		parallelRows(h, total, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				sy := b.Min.Y + y
				do := y * dst.Stride
				for x := 0; x < w; x++ {
					sx := b.Min.X + x
					yi := s.YOffset(sx, sy)
					ci := s.COffset(sx, sy)
					r, g, bl := color.YCbCrToRGB(s.Y[yi], s.Cb[ci], s.Cr[ci])
					dst.Pix[do+0] = r
					dst.Pix[do+1] = g
					dst.Pix[do+2] = bl
					dst.Pix[do+3] = 255
					do += 4
				}
			}
		})
	case *image.Gray:
		parallelRows(h, total, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				so := s.PixOffset(b.Min.X, b.Min.Y+y)
				do := y * dst.Stride
				for x := 0; x < w; x++ {
					v := s.Pix[so+x]
					dst.Pix[do+0] = v
					dst.Pix[do+1] = v
					dst.Pix[do+2] = v
					dst.Pix[do+3] = 255
					do += 4
				}
			}
		})
	case *image.NRGBA64:
		parallelRows(h, total, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				so := s.PixOffset(b.Min.X, b.Min.Y+y)
				do := y * dst.Stride
				for x := 0; x < w; x++ {
					dst.Pix[do+0] = s.Pix[so+0]
					dst.Pix[do+1] = s.Pix[so+2]
					dst.Pix[do+2] = s.Pix[so+4]
					dst.Pix[do+3] = s.Pix[so+6]
					so += 8
					do += 4
				}
			}
		})
	default:
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	}
	return dst
}

func clamp[T cmp.Ordered](v, lo, hi T) T {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampU8(v int) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v)
}

func luma8(r, g, b uint8) uint8 {
	return uint8((77*int(r) + 150*int(g) + 29*int(b) + 128) >> 8)
}

func blendOver(pix []byte, off int, sr, sg, sb, sa uint8) {
	if sa == 0 {
		return
	}
	if sa == 255 {
		pix[off+0] = sr
		pix[off+1] = sg
		pix[off+2] = sb
		pix[off+3] = 255
		return
	}
	dr, dg, db, da := uint32(pix[off+0]), uint32(pix[off+1]), uint32(pix[off+2]), uint32(pix[off+3])
	a := uint32(sa)
	invA := 255 - a
	outA := a + (da*invA+127)/255
	if outA == 0 {
		pix[off+0], pix[off+1], pix[off+2], pix[off+3] = 0, 0, 0, 0
		return
	}
	pix[off+0] = uint8((uint32(sr)*a + dr*da*invA/255 + outA/2) / outA)
	pix[off+1] = uint8((uint32(sg)*a + dg*da*invA/255 + outA/2) / outA)
	pix[off+2] = uint8((uint32(sb)*a + db*da*invA/255 + outA/2) / outA)
	pix[off+3] = uint8(outA)
}

// maskRoundedCorners fills pixels outside the rounded rectangle in the four
// corner squares only, avoiding a full-image scan.
func maskRoundedCorners(dst *image.NRGBA, r float64, fill color.NRGBA) {
	if dst == nil || r <= 0 {
		return
	}
	w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
	if w <= 0 || h <= 0 {
		return
	}
	maxR := float64(min(w, h)) / 2
	if r > maxR {
		r = maxR
	}
	cr := int(math.Ceil(r))
	if cr <= 0 {
		return
	}
	r2 := r * r
	lx, ly := float64(w)-r, float64(h)-r
	set := func(x, y int) {
		off := y*dst.Stride + x*4
		dst.Pix[off+0] = fill.R
		dst.Pix[off+1] = fill.G
		dst.Pix[off+2] = fill.B
		dst.Pix[off+3] = fill.A
	}
	// Top-left and top-right corners.
	for y := 0; y < cr && y < h; y++ {
		cy := float64(y) + 0.5
		if cy < r {
			oy := cy - r
			oy2 := oy * oy
			for x := 0; x < cr && x < w; x++ {
				cx := float64(x) + 0.5
				if cx < r {
					ox := cx - r
					if ox*ox+oy2 > r2 {
						set(x, y)
					}
				}
			}
			for x := max(0, w-cr); x < w; x++ {
				cx := float64(x) + 0.5
				if cx > lx {
					ox := cx - lx
					if ox*ox+oy2 > r2 {
						set(x, y)
					}
				}
			}
		}
	}
	// Bottom-left and bottom-right corners.
	for y := max(0, h-cr); y < h; y++ {
		cy := float64(y) + 0.5
		if cy > ly {
			oy := cy - ly
			oy2 := oy * oy
			for x := 0; x < cr && x < w; x++ {
				cx := float64(x) + 0.5
				if cx < r {
					ox := cx - r
					if ox*ox+oy2 > r2 {
						set(x, y)
					}
				}
			}
			for x := max(0, w-cr); x < w; x++ {
				cx := float64(x) + 0.5
				if cx > lx {
					ox := cx - lx
					if ox*ox+oy2 > r2 {
						set(x, y)
					}
				}
			}
		}
	}
}

// boxBlur approximates a Gaussian blur via 3 separable passes with 2 ping-pong buffers.
func boxBlur(src image.Image, radius int) *image.NRGBA {
	cur := cloneNRGBA(src)
	if cur == nil || radius < 1 {
		return cur
	}
	w, h := cur.Bounds().Dx(), cur.Bounds().Dy()
	if w <= 0 || h <= 0 {
		return cur
	}
	tmp := image.NewNRGBA(image.Rect(0, 0, w, h))
	for range 3 {
		blurHoriz(cur, tmp, radius, w, h)
		blurVert(tmp, cur, radius, w, h)
	}
	return cur
}

func blurHoriz(src, dst *image.NRGBA, radius, w, h int) {
	span := 2*radius + 1
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sRow := src.Pix[y*src.Stride:]
			dRow := dst.Pix[y*dst.Stride:]
			var sr, sg, sb, sa int
			for i := -radius; i <= radius; i++ {
				cx := clamp(i, 0, w-1) * 4
				sr += int(sRow[cx+0])
				sg += int(sRow[cx+1])
				sb += int(sRow[cx+2])
				sa += int(sRow[cx+3])
			}
			for x := 0; x < w; x++ {
				do := x * 4
				dRow[do+0] = uint8(sr / span)
				dRow[do+1] = uint8(sg / span)
				dRow[do+2] = uint8(sb / span)
				dRow[do+3] = uint8(sa / span)
				ox := clamp(x-radius, 0, w-1) * 4
				ix := clamp(x+radius+1, 0, w-1) * 4
				sr += int(sRow[ix+0]) - int(sRow[ox+0])
				sg += int(sRow[ix+1]) - int(sRow[ox+1])
				sb += int(sRow[ix+2]) - int(sRow[ox+2])
				sa += int(sRow[ix+3]) - int(sRow[ox+3])
			}
		}
	})
}

// blurVert runs row-outer, column-inner within parallel horizontal bands so all
// memory accesses are sequential across scanlines.
func blurVert(src, dst *image.NRGBA, radius, w, h int) {
	span := 2*radius + 1
	workers := runtime.GOMAXPROCS(0)
	if workers <= 1 || w*h < 65536 || w < 16 {
		blurVertBand(src, dst, radius, w, h, 0, w, span)
		return
	}
	if workers > w/4 {
		workers = max(1, w/4)
	}
	var wg sync.WaitGroup
	wg.Add(workers)
	for worker := range workers {
		x0 := worker * w / workers
		x1 := (worker + 1) * w / workers
		go func() {
			defer wg.Done()
			blurVertBand(src, dst, radius, w, h, x0, x1, span)
		}()
	}
	wg.Wait()
}

func blurVertBand(src, dst *image.NRGBA, radius, w, h, x0, x1, span int) {
	bw := x1 - x0
	if bw <= 0 {
		return
	}
	sums := make([]int, bw*4)
	for i := -radius; i <= radius; i++ {
		sy := clamp(i, 0, h-1)
		sRow := src.Pix[sy*src.Stride+x0*4:]
		for j := 0; j < bw*4; j++ {
			sums[j] += int(sRow[j])
		}
	}
	for y := 0; y < h; y++ {
		dRow := dst.Pix[y*dst.Stride+x0*4:]
		for j := 0; j < bw*4; j++ {
			dRow[j] = uint8(sums[j] / span)
		}
		oy := clamp(y-radius, 0, h-1)
		iy := clamp(y+radius+1, 0, h-1)
		outRow := src.Pix[oy*src.Stride+x0*4:]
		inRow := src.Pix[iy*src.Stride+x0*4:]
		for j := 0; j < bw*4; j++ {
			sums[j] += int(inRow[j]) - int(outRow[j])
		}
	}
}

// alphaBoxBlur blurs a single-channel mask in 3 separable passes using 2 buffers.
func alphaBoxBlur(alpha []uint8, w, h, radius int) []uint8 {
	if w <= 0 || h <= 0 || radius < 1 {
		return alpha
	}
	cur := make([]uint8, w*h)
	copy(cur, alpha)
	tmp := make([]uint8, w*h)
	span := 2*radius + 1
	for range 3 {
		parallelRows(h, w*h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				sRow := cur[y*w:]
				dRow := tmp[y*w:]
				sum := 0
				for i := -radius; i <= radius; i++ {
					sum += int(sRow[clamp(i, 0, w-1)])
				}
				for x := 0; x < w; x++ {
					dRow[x] = uint8(sum / span)
					sum += int(sRow[clamp(x+radius+1, 0, w-1)]) - int(sRow[clamp(x-radius, 0, w-1)])
				}
			}
		})
		sums := make([]int, w)
		for i := -radius; i <= radius; i++ {
			sRow := tmp[clamp(i, 0, h-1)*w:]
			for x := 0; x < w; x++ {
				sums[x] += int(sRow[x])
			}
		}
		for y := 0; y < h; y++ {
			dRow := cur[y*w:]
			for x := 0; x < w; x++ {
				dRow[x] = uint8(sums[x] / span)
			}
			outRow := tmp[clamp(y-radius, 0, h-1)*w:]
			inRow := tmp[clamp(y+radius+1, 0, h-1)*w:]
			for x := 0; x < w; x++ {
				sums[x] += int(inRow[x]) - int(outRow[x])
			}
		}
	}
	return cur
}

// drawAlphaShadow blurs a 1-channel mask (downscaled 2x when large) and
// composites a black shadow onto dst at (ox, oy).
func drawAlphaShadow(dst *image.NRGBA, mask []uint8, mw, mh, ox, oy, radius int, opacity float64) {
	if dst == nil || mw <= 0 || mh <= 0 || opacity <= 0 {
		return
	}
	scale := 1
	bw, bh, br := mw, mh, max(1, radius)
	bMask := mask
	if mw >= 32 && mh >= 32 && br >= 2 {
		scale = 2
		bw = max(1, mw/2)
		bh = max(1, mh/2)
		br = max(1, br/2)
		bMask = make([]uint8, bw*bh)
		for y := 0; y < bh; y++ {
			sy := min(mh-1, y*2)
			sRow := mask[sy*mw:]
			dRow := bMask[y*bw:]
			for x := 0; x < bw; x++ {
				sx := min(mw-1, x*2)
				dRow[x] = sRow[sx]
			}
		}
	}
	blurred := alphaBoxBlur(bMask, bw, bh, br)
	dw, dh := dst.Bounds().Dx(), dst.Bounds().Dy()
	xStart := max(0, ox)
	yStart := max(0, oy)
	xEnd := min(dw, ox+mw)
	yEnd := min(dh, oy+mh)
	if xStart >= xEnd || yStart >= yEnd {
		return
	}
	parallelRows(yEnd-yStart, (xEnd-xStart)*(yEnd-yStart), func(ry0, ry1 int) {
		for y := yStart + ry0; y < yStart+ry1; y++ {
			my := y - oy
			dOff := y*dst.Stride + xStart*4
			if scale == 1 {
				mRow := blurred[my*bw:]
				for x := xStart; x < xEnd; x++ {
					a := mRow[x-ox]
					if a > 0 {
						sa := uint8(float64(a) * opacity)
						blendOver(dst.Pix, dOff, 0, 0, 0, sa)
					}
					dOff += 4
				}
				continue
			}
			fy := float64(my) * 0.5
			y0 := min(bh-1, int(fy))
			y1 := min(bh-1, y0+1)
			wy := fy - float64(y0)
			row0 := blurred[y0*bw:]
			row1 := blurred[y1*bw:]
			for x := xStart; x < xEnd; x++ {
				fx := float64(x-ox) * 0.5
				x0 := min(bw-1, int(fx))
				x1 := min(bw-1, x0+1)
				wx := fx - float64(x0)
				top := float64(row0[x0]) + (float64(row0[x1])-float64(row0[x0]))*wx
				bot := float64(row1[x0]) + (float64(row1[x1])-float64(row1[x0]))*wx
				a := top + (bot-top)*wy
				if a > 0.5 {
					sa := uint8(min(255.0, a*opacity))
					blendOver(dst.Pix, dOff, 0, 0, 0, sa)
				}
				dOff += 4
			}
		}
	})
}
