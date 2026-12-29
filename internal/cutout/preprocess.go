package cutout

import (
	"image"
	"image/color"
	"math"
	"strconv"
	"sync"
)

// Input 是喂给模型的一个张量：NCHW 的 float32 数据与形状。
type Input struct {
	Data   []float32
	Dims   []int64
	Width  int
	Height int
}

var (
	normMean = [3]float32{0.485, 0.456, 0.406}
	normStd  = [3]float32{0.229, 0.224, 0.225}
)

func parallelRows(n int, fn func(start, end int)) {
	parallelChunks(n, 16, fn)
}

func parallelChunks(n, grain int, fn func(start, end int)) {
	if n <= 0 {
		return
	}
	workers := min(n/grain, threadBudget(cpuLimit()))
	if workers <= 1 {
		fn(0, n)
		return
	}
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		start := w * n / workers
		end := (w + 1) * n / workers
		go func() {
			defer wg.Done()
			fn(start, end)
		}()
	}
	wg.Wait()
}

type sampleCoord struct {
	i0, i1 int
	f      float32
}

func buildCoords(dstLen, srcLen int) []sampleCoord {
	coords := make([]sampleCoord, dstLen)
	maxIdx := srcLen - 1
	scale := float64(srcLen) / float64(dstLen)
	for i := 0; i < dstLen; i++ {
		pos := (float64(i)+0.5)*scale - 0.5
		if pos < 0 {
			pos = 0
		} else if maxPos := float64(maxIdx); pos > maxPos {
			pos = maxPos
		}
		i0 := int(pos)
		i1 := i0 + 1
		if i1 > maxIdx {
			i1 = maxIdx
		}
		coords[i] = sampleCoord{i0: i0, i1: i1, f: float32(pos - float64(i0))}
	}
	return coords
}

// prepare 把一张图融合成模型输入：单次并行遍历完成双线性缩放、白底合成、NCHW 排布与标准化。
func prepare(img image.Image, spec Spec, side int) Input {
	data := make([]float32, 3*side*side)
	prepareInto(img, spec, side, data)
	return Input{Data: data, Dims: []int64{1, 3, int64(side), int64(side)}, Width: side, Height: side}
}

func prepareInto(img image.Image, spec Spec, side int, data []float32) {
	plane := side * side
	bounds := img.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	if srcW <= 0 || srcH <= 0 || side <= 0 {
		clear(data)
		return
	}
	xs := buildCoords(side, srcW)
	ys := buildCoords(side, srcH)
	rBase, gBase, bBase := 0, plane, 2*plane
	ox, oy := bounds.Min.X, bounds.Min.Y

	rowMax := make([]float32, side)
	switch src := img.(type) {
	case *image.NRGBA:
		parallelRows(side, func(startY, endY int) {
			for y := startY; y < endY; y++ {
				cy := ys[y]
				row0 := (oy+cy.i0-src.Rect.Min.Y)*src.Stride - src.Rect.Min.X*4
				row1 := (oy+cy.i1-src.Rect.Min.Y)*src.Stride - src.Rect.Min.X*4
				fy := cy.f
				fy0 := 1 - fy
				rowOff := y * side
				var lmax float32
				for x := 0; x < side; x++ {
					cx := xs[x]
					fx := cx.f
					fx0 := 1 - fx
					i00 := row0 + (ox+cx.i0)*4
					i10 := row0 + (ox+cx.i1)*4
					i01 := row1 + (ox+cx.i0)*4
					i11 := row1 + (ox+cx.i1)*4
					w00, w10, w01, w11 := fx0*fy0, fx*fy0, fx0*fy, fx*fy
					a00, a10, a01, a11 := src.Pix[i00+3], src.Pix[i10+3], src.Pix[i01+3], src.Pix[i11+3]
					var rf, gf, bf float32
					if a00&a10&a01&a11 == 255 {
						rf = (float32(src.Pix[i00])*w00 + float32(src.Pix[i10])*w10 + float32(src.Pix[i01])*w01 + float32(src.Pix[i11])*w11) * (1.0 / 255.0)
						gf = (float32(src.Pix[i00+1])*w00 + float32(src.Pix[i10+1])*w10 + float32(src.Pix[i01+1])*w01 + float32(src.Pix[i11+1])*w11) * (1.0 / 255.0)
						bf = (float32(src.Pix[i00+2])*w00 + float32(src.Pix[i10+2])*w10 + float32(src.Pix[i01+2])*w01 + float32(src.Pix[i11+2])*w11) * (1.0 / 255.0)
					} else {
						rf, gf, bf = blendBilinearNRGBA(
							src.Pix[i00], src.Pix[i00+1], src.Pix[i00+2], a00,
							src.Pix[i10], src.Pix[i10+1], src.Pix[i10+2], a10,
							src.Pix[i01], src.Pix[i01+1], src.Pix[i01+2], a01,
							src.Pix[i11], src.Pix[i11+1], src.Pix[i11+2], a11,
							w00, w10, w01, w11,
						)
					}
					idx := rowOff + x
					data[rBase+idx] = rf
					data[gBase+idx] = gf
					data[bBase+idx] = bf
					if m := max(rf, max(gf, bf)); m > lmax {
						lmax = m
					}
				}
				rowMax[y] = lmax
			}
		})
	case *image.RGBA:
		parallelRows(side, func(startY, endY int) {
			for y := startY; y < endY; y++ {
				cy := ys[y]
				row0 := (oy+cy.i0-src.Rect.Min.Y)*src.Stride - src.Rect.Min.X*4
				row1 := (oy+cy.i1-src.Rect.Min.Y)*src.Stride - src.Rect.Min.X*4
				fy := cy.f
				fy0 := 1 - fy
				rowOff := y * side
				var lmax float32
				for x := 0; x < side; x++ {
					cx := xs[x]
					fx := cx.f
					fx0 := 1 - fx
					i00 := row0 + (ox+cx.i0)*4
					i10 := row0 + (ox+cx.i1)*4
					i01 := row1 + (ox+cx.i0)*4
					i11 := row1 + (ox+cx.i1)*4
					w00, w10, w01, w11 := fx0*fy0, fx*fy0, fx0*fy, fx*fy
					a00, a10, a01, a11 := src.Pix[i00+3], src.Pix[i10+3], src.Pix[i01+3], src.Pix[i11+3]
					var rf, gf, bf float32
					if a00&a10&a01&a11 == 255 {
						rf = (float32(src.Pix[i00])*w00 + float32(src.Pix[i10])*w10 + float32(src.Pix[i01])*w01 + float32(src.Pix[i11])*w11) * (1.0 / 255.0)
						gf = (float32(src.Pix[i00+1])*w00 + float32(src.Pix[i10+1])*w10 + float32(src.Pix[i01+1])*w01 + float32(src.Pix[i11+1])*w11) * (1.0 / 255.0)
						bf = (float32(src.Pix[i00+2])*w00 + float32(src.Pix[i10+2])*w10 + float32(src.Pix[i01+2])*w01 + float32(src.Pix[i11+2])*w11) * (1.0 / 255.0)
					} else {
						r0, g0, b0, a0 := unpremul8(src.Pix[i00], src.Pix[i00+1], src.Pix[i00+2], a00)
						r1, g1, b1, a1 := unpremul8(src.Pix[i10], src.Pix[i10+1], src.Pix[i10+2], a10)
						r2, g2, b2, a2 := unpremul8(src.Pix[i01], src.Pix[i01+1], src.Pix[i01+2], a01)
						r3, g3, b3, a3 := unpremul8(src.Pix[i11], src.Pix[i11+1], src.Pix[i11+2], a11)
						rf, gf, bf = blendBilinearNRGBA(r0, g0, b0, a0, r1, g1, b1, a1, r2, g2, b2, a2, r3, g3, b3, a3, w00, w10, w01, w11)
					}
					idx := rowOff + x
					data[rBase+idx] = rf
					data[gBase+idx] = gf
					data[bBase+idx] = bf
					if m := max(rf, max(gf, bf)); m > lmax {
						lmax = m
					}
				}
				rowMax[y] = lmax
			}
		})
	case *image.YCbCr:
		parallelRows(side, func(startY, endY int) {
			for y := startY; y < endY; y++ {
				cy := ys[y]
				sy0, sy1 := oy+cy.i0, oy+cy.i1
				fy := cy.f
				fy0 := 1 - fy
				rowOff := y * side
				var lmax float32
				for x := 0; x < side; x++ {
					cx := xs[x]
					sx0, sx1 := ox+cx.i0, ox+cx.i1
					fx := cx.f
					fx0 := 1 - fx
					w00, w10, w01, w11 := fx0*fy0, fx*fy0, fx0*fy, fx*fy
					yi := src.YOffset(sx0, sy0)
					ci := src.COffset(sx0, sy0)
					r0, g0, b0 := color.YCbCrToRGB(src.Y[yi], src.Cb[ci], src.Cr[ci])
					yi = src.YOffset(sx1, sy0)
					ci = src.COffset(sx1, sy0)
					r1, g1, b1 := color.YCbCrToRGB(src.Y[yi], src.Cb[ci], src.Cr[ci])
					yi = src.YOffset(sx0, sy1)
					ci = src.COffset(sx0, sy1)
					r2, g2, b2 := color.YCbCrToRGB(src.Y[yi], src.Cb[ci], src.Cr[ci])
					yi = src.YOffset(sx1, sy1)
					ci = src.COffset(sx1, sy1)
					r3, g3, b3 := color.YCbCrToRGB(src.Y[yi], src.Cb[ci], src.Cr[ci])
					rf := (float32(r0)*w00 + float32(r1)*w10 + float32(r2)*w01 + float32(r3)*w11) * (1.0 / 255.0)
					gf := (float32(g0)*w00 + float32(g1)*w10 + float32(g2)*w01 + float32(g3)*w11) * (1.0 / 255.0)
					bf := (float32(b0)*w00 + float32(b1)*w10 + float32(b2)*w01 + float32(b3)*w11) * (1.0 / 255.0)
					idx := rowOff + x
					data[rBase+idx] = rf
					data[gBase+idx] = gf
					data[bBase+idx] = bf
					if m := max(rf, max(gf, bf)); m > lmax {
						lmax = m
					}
				}
				rowMax[y] = lmax
			}
		})
	default:
		parallelRows(side, func(startY, endY int) {
			for y := startY; y < endY; y++ {
				cy := ys[y]
				sy0, sy1 := oy+cy.i0, oy+cy.i1
				fy := cy.f
				fy0 := 1 - fy
				rowOff := y * side
				var lmax float32
				for x := 0; x < side; x++ {
					cx := xs[x]
					sx0, sx1 := ox+cx.i0, ox+cx.i1
					fx := cx.f
					fx0 := 1 - fx
					w00, w10, w01, w11 := fx0*fy0, fx*fy0, fx0*fy, fx*fy
					c00 := pixelNRGBA(img, sx0, sy0)
					c10 := pixelNRGBA(img, sx1, sy0)
					c01 := pixelNRGBA(img, sx0, sy1)
					c11 := pixelNRGBA(img, sx1, sy1)
					rf, gf, bf := blendBilinearNRGBA(
						c00.R, c00.G, c00.B, c00.A,
						c10.R, c10.G, c10.B, c10.A,
						c01.R, c01.G, c01.B, c01.A,
						c11.R, c11.G, c11.B, c11.A,
						w00, w10, w01, w11,
					)
					idx := rowOff + x
					data[rBase+idx] = rf
					data[gBase+idx] = gf
					data[bBase+idx] = bf
					if m := max(rf, max(gf, bf)); m > lmax {
						lmax = m
					}
				}
				rowMax[y] = lmax
			}
		})
	}

	invMax := float32(1)
	if spec.Normalization == NormalizeU2Net {
		var maximum float32
		for _, v := range rowMax {
			if v > maximum {
				maximum = v
			}
		}
		if maximum > 0 {
			invMax = 1 / maximum
		}
	}
	invStd := [3]float32{1 / normStd[0], 1 / normStd[1], 1 / normStd[2]}
	parallelRows(side, func(startY, endY int) {
		for c := 0; c < 3; c++ {
			base := c * plane
			scale := invMax * invStd[c]
			offset := -normMean[c] * invStd[c]
			start := base + startY*side
			end := base + endY*side
			planeSlice := data[start:end]
			for i, v := range planeSlice {
				planeSlice[i] = v*scale + offset
			}
		}
	})
}

func unpremul8(r, g, b, a uint8) (uint8, uint8, uint8, uint8) {
	if a == 255 {
		return r, g, b, 255
	}
	if a == 0 {
		return 0, 0, 0, 0
	}
	aa := uint32(a)
	return uint8(min(uint32(r)*255/aa, 255)), uint8(min(uint32(g)*255/aa, 255)), uint8(min(uint32(b)*255/aa, 255)), a
}

func normalize(data []float32, side int, mode Normalization) {
	plane := side * side
	invMax := float32(1)
	if mode == NormalizeU2Net {
		var maximum float32
		for _, value := range data {
			if value > maximum {
				maximum = value
			}
		}
		if maximum > 0 {
			invMax = 1 / maximum
		}
	}
	for c := 0; c < 3; c++ {
		base := c * plane
		scale := invMax / normStd[c]
		offset := -normMean[c] / normStd[c]
		for i := 0; i < plane; i++ {
			data[base+i] = data[base+i]*scale + offset
		}
	}
}

func pixelRGB(img image.Image, x, y int) (uint8, uint8, uint8) {
	switch source := img.(type) {
	case *image.NRGBA:
		index := source.PixOffset(x, y)
		a := uint32(source.Pix[index+3])
		if a == 0 {
			return 255, 255, 255
		}
		if a == 255 {
			return source.Pix[index], source.Pix[index+1], source.Pix[index+2]
		}
		return uint8((uint32(source.Pix[index])*a + 255*(255-a)) / 255),
			uint8((uint32(source.Pix[index+1])*a + 255*(255-a)) / 255),
			uint8((uint32(source.Pix[index+2])*a + 255*(255-a)) / 255)
	}
	r, g, b, a := img.At(x, y).RGBA()
	if a == 0 {
		return 255, 255, 255
	}
	alpha := uint32(a >> 8)
	return uint8((uint32(uint8(r>>8))*alpha + 255*(255-alpha)) / 255),
		uint8((uint32(uint8(g>>8))*alpha + 255*(255-alpha)) / 255),
		uint8((uint32(uint8(b>>8))*alpha + 255*(255-alpha)) / 255)
}

func blendBilinearNRGBA(
	r0, g0, b0, a0, r1, g1, b1, a1, r2, g2, b2, a2, r3, g3, b3, a3 uint8,
	w00, w10, w01, w11 float32,
) (float32, float32, float32) {
	a := float32(a0)*w00 + float32(a1)*w10 + float32(a2)*w01 + float32(a3)*w11
	if a <= 0 {
		return 1, 1, 1
	}
	r := float32(r0)*w00 + float32(r1)*w10 + float32(r2)*w01 + float32(r3)*w11
	g := float32(g0)*w00 + float32(g1)*w10 + float32(g2)*w01 + float32(g3)*w11
	b := float32(b0)*w00 + float32(b1)*w10 + float32(b2)*w01 + float32(b3)*w11
	if a >= 254.5 {
		return min(r*(1.0/255.0), 1), min(g*(1.0/255.0), 1), min(b*(1.0/255.0), 1)
	}
	alpha := a * (1.0 / 255.0)
	white := 1 - alpha
	return min(r*(1.0/255.0)*alpha+white, 1), min(g*(1.0/255.0)*alpha+white, 1), min(b*(1.0/255.0)*alpha+white, 1)
}

// pixelNRGBA 以非预乘形式读一个像素。
func pixelNRGBA(img image.Image, x, y int) color.NRGBA {
	if source, ok := img.(*image.NRGBA); ok {
		index := source.PixOffset(x, y)
		return color.NRGBA{R: source.Pix[index], G: source.Pix[index+1], B: source.Pix[index+2], A: source.Pix[index+3]}
	}
	r, g, b, a := img.At(x, y).RGBA()
	if a == 0 {
		return color.NRGBA{}
	}
	return color.NRGBA{
		R: uint8(uint32(r) * 0xffff / a >> 8),
		G: uint8(uint32(g) * 0xffff / a >> 8),
		B: uint8(uint32(b) * 0xffff / a >> 8),
		A: uint8(a >> 8),
	}
}

// maskFromOutput 把模型输出解成 0–255 的灰度蒙版，尺寸为 side×side。
func maskFromOutput(spec Spec, output []float32, side int) ([]uint8, error) {
	plane := side * side
	if len(output) < plane {
		return nil, &OutputError{Got: len(output), Want: plane}
	}
	mask := make([]uint8, plane)
	parallelRows(side, func(startY, endY int) {
		start := startY * side
		end := endY * side
		switch spec.Output {
		case OutputUnitRange:
			for i := start; i < end; i++ {
				mask[i] = unitToByte(float64(output[i]))
			}
		case OutputSigmoid:
			for i := start; i < end; i++ {
				mask[i] = unitToByte(1 / (1 + math.Exp(-float64(output[i]))))
			}
		}
	})
	return mask, nil
}

func unitToByte(value float64) uint8 {
	if value <= 0 {
		return 0
	}
	if value >= 1 {
		return 255
	}
	return uint8(math.Round(value * 255))
}

// OutputError 表示模型输出与规格不符。
type OutputError struct {
	Got  int
	Want int
}

func (e *OutputError) Error() string {
	return "模型输出元素数为 " + strconv.Itoa(e.Got) + "，至少需要 " + strconv.Itoa(e.Want)
}
