package colorprofile

import (
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"math"
	"runtime"
	"sync"
)

type contextType = context.Context

type Chromaticities struct{ White, Red, Green, Blue [2]float64 }
type Encoding struct {
	Primaries Chromaticities
	Transfer  uint16
	Gamma     float64
}

var SRGBPrimaries = Chromaticities{[2]float64{.3127, .3290}, [2]float64{.64, .33}, [2]float64{.30, .60}, [2]float64{.15, .06}}

// CICP 使用 ITU-T H.273 的原色及传递函数编号。
func CICP(primaries, transfer uint16) (Encoding, error) {
	e := Encoding{Primaries: SRGBPrimaries, Transfer: transfer}
	switch primaries {
	case 1, 2:
	case 9:
		e.Primaries = Chromaticities{[2]float64{.3127, .329}, [2]float64{.708, .292}, [2]float64{.170, .797}, [2]float64{.131, .046}}
	case 12:
		e.Primaries = Chromaticities{[2]float64{.3127, .329}, [2]float64{.68, .32}, [2]float64{.265, .69}, [2]float64{.15, .06}}
	case 11:
		e.Primaries = Chromaticities{[2]float64{.314, .351}, [2]float64{.68, .32}, [2]float64{.265, .69}, [2]float64{.15, .06}}
	case 5:
		e.Primaries = Chromaticities{[2]float64{.3127, .329}, [2]float64{.64, .33}, [2]float64{.29, .60}, [2]float64{.15, .06}}
	case 6, 7:
		e.Primaries = Chromaticities{[2]float64{.3127, .329}, [2]float64{.630, .340}, [2]float64{.310, .595}, [2]float64{.155, .070}}
	default:
		return e, fmt.Errorf("无效或保留的 CICP 原色编号 %d", primaries)
	}
	switch transfer {
	case 1, 2, 4, 5, 6, 8, 13, 14, 15, 16, 17, 18:
	default:
		return e, fmt.Errorf("无效或保留的 CICP 传递函数 %d", transfer)
	}
	return e, nil
}

type matrix [3][3]float64

func (a matrix) vec(v [3]float64) (r [3]float64) {
	for i := range 3 {
		for j := range 3 {
			r[i] += a[i][j] * v[j]
		}
	}
	return
}
func (a matrix) mul(b matrix) (r matrix) {
	for i := range 3 {
		for j := range 3 {
			for k := range 3 {
				r[i][j] += a[i][k] * b[k][j]
			}
		}
	}
	return
}
func (a matrix) inverse() (matrix, error) {
	d := a[0][0]*(a[1][1]*a[2][2]-a[1][2]*a[2][1]) - a[0][1]*(a[1][0]*a[2][2]-a[1][2]*a[2][0]) + a[0][2]*(a[1][0]*a[2][1]-a[1][1]*a[2][0])
	if math.Abs(d) < 1e-10 || math.IsNaN(d) || math.IsInf(d, 0) {
		return matrix{}, fmt.Errorf("色彩原色矩阵不可逆")
	}
	var r matrix
	for i := range 3 {
		for j := range 3 {
			r[j][i] = (a[(i+1)%3][(j+1)%3]*a[(i+2)%3][(j+2)%3] - a[(i+1)%3][(j+2)%3]*a[(i+2)%3][(j+1)%3]) / d
		}
	}
	return r, nil
}
func xyz(xy [2]float64) ([3]float64, error) {
	if xy[0] < 0 || xy[1] <= 0 || xy[0]+xy[1] > 1.00001 || math.IsNaN(xy[0]+xy[1]) {
		return [3]float64{}, fmt.Errorf("无效的色彩色度坐标")
	}
	return [3]float64{xy[0] / xy[1], 1, (1 - xy[0] - xy[1]) / xy[1]}, nil
}
func rgbMatrix(c Chromaticities) (matrix, error) {
	w, err := xyz(c.White)
	if err != nil {
		return matrix{}, err
	}
	var m matrix
	for j, xy := range [][2]float64{c.Red, c.Green, c.Blue} {
		v, err := xyz(xy)
		if err != nil {
			return m, err
		}
		for i := range 3 {
			m[i][j] = v[i]
		}
	}
	inv, err := m.inverse()
	if err != nil {
		return m, err
	}
	scale := inv.vec(w)
	for i := range 3 {
		for j := range 3 {
			m[i][j] *= scale[j]
		}
	}
	return m, nil
}
func conversionMatrix(c Chromaticities) (matrix, error) {
	src, err := rgbMatrix(c)
	if err != nil {
		return matrix{}, err
	}
	dst, err := rgbMatrix(SRGBPrimaries)
	if err != nil {
		return matrix{}, err
	}
	inv, err := dst.inverse()
	if err != nil {
		return matrix{}, err
	}
	bradford := matrix{{.8951, .2664, -.1614}, {-.7502, 1.7135, .0367}, {.0389, -.0685, 1.0296}}
	binv, _ := bradford.inverse()
	w1, err := xyz(c.White)
	if err != nil {
		return matrix{}, err
	}
	w2, _ := xyz(SRGBPrimaries.White)
	s, d := bradford.vec(w1), bradford.vec(w2)
	var scale matrix
	for i := range 3 {
		if math.Abs(s[i]) < 1e-9 {
			return matrix{}, fmt.Errorf("无效的色彩白点")
		}
		scale[i][i] = d[i] / s[i]
	}
	return inv.mul(binv.mul(scale.mul(bradford))).mul(src), nil
}

func (e Encoding) linear(v float64) float64 {
	if e.Gamma > 0 {
		return math.Pow(v, 1/e.Gamma)
	}
	switch e.Transfer {
	case 16:
		const m1 = 2610.0 / 16384
		const m2 = 2523.0 / 32
		const c1 = 3424.0 / 4096
		const c2 = 2413.0 / 128
		const c3 = 2392.0 / 128
		p := math.Pow(v, 1/m2)
		return 10000 * math.Pow(math.Max(p-c1, 0)/(c2-c3*p), 1/m1)
	case 18:
		const a = .17883277
		const b = 1 - 4*a
		const c = .55991073
		if v <= .5 {
			return v * v / 3
		}
		return (math.Exp((v-c)/a) + b) / 12
	case 1, 6, 14, 15:
		if v < .081 {
			return v / 4.5
		}
		return math.Pow((v+.099)/1.099, 1/.45)
	case 4:
		return math.Pow(v, 2.2)
	case 5:
		return math.Pow(v, 2.8)
	case 8:
		return v
	case 17:
		return math.Pow(v, 2.6)
	default:
		if v <= .04045 {
			return v / 12.92
		}
		return math.Pow((v+.055)/1.055, 2.4)
	}
}
var (
	srgbLUTOnce sync.Once
	srgbLUT     [65536]uint16
)

func initSRGBLUT() {
	for i := range srgbLUT {
		v := float64(i) / 65535
		if v <= .0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - .055
		}
		srgbLUT[i] = uint16(math.Round(v * 65535))
	}
}

func srgbEncode(v float64) uint16 {
	srgbLUTOnce.Do(initSRGBLUT)
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 65535
	}
	return srgbLUT[int(v*65535+0.5)]
}

func parallelRowsCP(h, total int, fn func(y0, y1 int)) {
	workers := runtime.GOMAXPROCS(0)
	if workers <= 1 || total < 32768 || h < 8 {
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

// DecodeEncoding 将 PNG / CICP 描述的像素转换到 sRGB。HDR 输出为 SDR。
func DecodeEncoding(img image.Image, e Encoding) (image.Image, error) {
	if e.Gamma < 0 || math.IsNaN(e.Gamma) || math.IsInf(e.Gamma, 0) {
		return nil, fmt.Errorf("无效的 PNG 伽马")
	}
	m, err := conversionMatrix(e.Primaries)
	if err != nil {
		return nil, err
	}
	srgbLUTOnce.Do(initSRGBLUT)
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewNRGBA64(image.Rect(0, 0, w, h))
	if w <= 0 || h <= 0 {
		return out, nil
	}
	hdr := e.Transfer == 16 || e.Transfer == 18

	var curve16 *[65536]float64
	var curve8 [256]float64
	_, isNRGBA := img.(*image.NRGBA)
	_, isRGBA := img.(*image.RGBA)
	_, isYCbCr := img.(*image.YCbCr)
	eightBit := isNRGBA || isRGBA || isYCbCr
	if eightBit {
		for i := range curve8 {
			curve8[i] = e.linear(float64(i) / 255)
		}
	} else {
		curve16 = new([65536]float64)
		for i := range curve16 {
			curve16[i] = e.linear(float64(i) / 65535)
		}
	}

	readPixel := func(x, y int) (r, g, bl float64, a uint16) {
		switch s := img.(type) {
		case *image.NRGBA:
			so := s.PixOffset(b.Min.X+x, b.Min.Y+y)
			return curve8[s.Pix[so+0]], curve8[s.Pix[so+1]], curve8[s.Pix[so+2]], uint16(s.Pix[so+3]) * 257
		case *image.RGBA:
			so := s.PixOffset(b.Min.X+x, b.Min.Y+y)
			pa := s.Pix[so+3]
			pr, pg, pb := s.Pix[so+0], s.Pix[so+1], s.Pix[so+2]
			if pa > 0 && pa < 255 {
				ia := uint32(pa)
				pr = uint8(min(255, (uint32(pr)*255+ia/2)/ia))
				pg = uint8(min(255, (uint32(pg)*255+ia/2)/ia))
				pb = uint8(min(255, (uint32(pb)*255+ia/2)/ia))
			}
			return curve8[pr], curve8[pg], curve8[pb], uint16(pa) * 257
		case *image.YCbCr:
			sx, sy := b.Min.X+x, b.Min.Y+y
			pr, pg, pb := color.YCbCrToRGB(s.Y[s.YOffset(sx, sy)], s.Cb[s.COffset(sx, sy)], s.Cr[s.COffset(sx, sy)])
			return curve8[pr], curve8[pg], curve8[pb], 65535
		case *image.NRGBA64:
			c := s.NRGBA64At(b.Min.X+x, b.Min.Y+y)
			return curve16[c.R], curve16[c.G], curve16[c.B], c.A
		default:
			c := straightPixel(img, b.Min.X+x, b.Min.Y+y)
			return curve16[c.R], curve16[c.G], curve16[c.B], c.A
		}
	}

	peak := 203.0
	if hdr {
		var peakMu sync.Mutex
		parallelRowsCP(h, w*h, func(y0, y1 int) {
			lPeak := 203.0
			for y := y0; y < y1; y++ {
				for x := 0; x < w; x++ {
					cr, cg, cb, ca := readPixel(x, y)
					if ca == 0 {
						continue
					}
					v := m.vec([3]float64{cr, cg, cb})
					lum := .2126*v[0] + .7152*v[1] + .0722*v[2]
					if e.Transfer == 18 && lum > 0 {
						lum *= 1000 * math.Pow(lum, .2)
					}
					if lum > lPeak {
						lPeak = lum
					}
				}
			}
			peakMu.Lock()
			if lPeak > peak {
				peak = lPeak
			}
			peakMu.Unlock()
		})
	}

	white := min(10000.0, peak) / 203
	invWhite2 := 1 / (white * white)
	parallelRowsCP(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			dRow := out.Pix[y*out.Stride:]
			for x := 0; x < w; x++ {
				cr, cg, cb, ca := readPixel(x, y)
				v := m.vec([3]float64{cr, cg, cb})
				if e.Transfer == 18 {
					ly := max(0.0, .2126*v[0]+.7152*v[1]+.0722*v[2])
					s := 1000 * math.Pow(ly, .2)
					v[0] *= s
					v[1] *= s
					v[2] *= s
				}
				if hdr {
					lum := max(0.0, .2126*v[0]+.7152*v[1]+.0722*v[2]) / 203
					if lum > 0 {
						s := (1 + lum*invWhite2) / (1 + lum) / 203
						v[0] *= s
						v[1] *= s
						v[2] *= s
					} else {
						v[0], v[1], v[2] = 0, 0, 0
					}
					maxv := max(v[0], v[1], v[2])
					if maxv > 1 {
						invMax := 1 / maxv
						v[0] *= invMax
						v[1] *= invMax
						v[2] *= invMax
					}
				}
				o := x * 8
				binary.BigEndian.PutUint16(dRow[o+0:], srgbEncode(v[0]))
				binary.BigEndian.PutUint16(dRow[o+2:], srgbEncode(v[1]))
				binary.BigEndian.PutUint16(dRow[o+4:], srgbEncode(v[2]))
				binary.BigEndian.PutUint16(dRow[o+6:], ca)
			}
		}
	})
	return out, nil
}
