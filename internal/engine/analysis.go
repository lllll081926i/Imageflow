package engine

import (
	"image"
	"image/color"
	"math"
	"sync"
)

type Histogram [256]int

func (h Histogram) Total() int {
	n := 0
	for _, v := range h {
		n += v
	}
	return n
}

type AnalysisRequest struct {
	Image      image.Image
	MaxSamples int
}

type AnalysisResult struct {
	Width, Height          int
	SampledPixels          int
	Sampled                bool
	Red, Green, Blue       Histogram
	Luma, Alpha            Histogram
	OverexposedPixels      int
	UnderexposedPixels     int
	TransparentPixels      int
	FullyTransparentPixels int
	MeanLuma               float64
	MeanAlpha              float64
	UniqueColors           int
	Opaque                 bool
	HasAlpha               bool
}

var colorBitsetPool = sync.Pool{
	New: func() any {
		return new([1 << 18]uint64)
	},
}

func Analyze(req AnalysisRequest) AnalysisResult {
	if req.Image == nil {
		return AnalysisResult{}
	}
	b := req.Image.Bounds()
	w, h := b.Dx(), b.Dy()
	out := AnalysisResult{Width: w, Height: h, Opaque: true}
	total := w * h
	if total == 0 {
		return out
	}
	stride := 1
	if req.MaxSamples > 0 && total > req.MaxSamples {
		stride = max(1, int(math.Ceil(math.Sqrt(float64(total)/float64(req.MaxSamples)))))
		out.Sampled = true
	}

	src := asNRGBA(req.Image)
	var lumaSum, alphaSum float64
	unique := 0
	uniqueOverflow := false

	var bs *[1 << 18]uint64
	var smallColors map[uint32]struct{}
	if total/max(1, stride*stride) < 16384 {
		smallColors = make(map[uint32]struct{}, 1024)
	} else {
		bs = colorBitsetPool.Get().(*[1 << 18]uint64)
		clear(bs[:])
		defer colorBitsetPool.Put(bs)
	}

	for y := 0; y < h; y += stride {
		row := src.Pix[y*src.Stride:]
		for x := 0; x < w; x += stride {
			o := x * 4
			r, g, bl, a := row[o+0], row[o+1], row[o+2], row[o+3]
			out.Red[r]++
			out.Green[g]++
			out.Blue[bl]++
			out.Alpha[a]++
			luma := int(luma8(r, g, bl))
			out.Luma[luma]++
			lumaSum += float64(luma)
			alphaSum += float64(a)
			out.SampledPixels++
			if luma == 255 && r == 255 && g == 255 && bl == 255 {
				out.OverexposedPixels++
			}
			if r == 0 && g == 0 && bl == 0 {
				out.UnderexposedPixels++
			}
			if a < 255 {
				out.TransparentPixels++
				out.Opaque = false
				out.HasAlpha = true
				if a == 0 {
					out.FullyTransparentPixels++
				}
			}
			if !uniqueOverflow {
				key := uint32(r)<<16 | uint32(g)<<8 | uint32(bl)
				if smallColors != nil {
					if _, ok := smallColors[key]; !ok {
						smallColors[key] = struct{}{}
						unique++
						if unique >= 1<<20 {
							uniqueOverflow = true
						}
					}
				} else {
					word := key >> 6
					mask := uint64(1) << (key & 63)
					if bs[word]&mask == 0 {
						bs[word] |= mask
						unique++
						if unique >= 1<<20 {
							uniqueOverflow = true
						}
					}
				}
			}
		}
	}
	if out.SampledPixels > 0 {
		out.MeanLuma = lumaSum / float64(out.SampledPixels)
		out.MeanAlpha = alphaSum / float64(out.SampledPixels)
	}
	if uniqueOverflow {
		out.UniqueColors = -1
	} else {
		out.UniqueColors = unique
	}
	return out
}

func (h Histogram) HistogramPeak() int {
	peak := 0
	for _, v := range h {
		if v > peak {
			peak = v
		}
	}
	return peak
}

func (h Histogram) LogScaled() Histogram {
	var out Histogram
	for i, v := range h {
		if v <= 0 {
			continue
		}
		out[i] = int(math.Log10(float64(v)+1) * 1000)
	}
	return out
}

func SamplePixel(img image.Image, x, y int) (color.NRGBA, bool) {
	if img == nil {
		return color.NRGBA{}, false
	}
	b := img.Bounds()
	if x < b.Min.X || y < b.Min.Y || x >= b.Max.X || y >= b.Max.Y {
		return color.NRGBA{}, false
	}
	return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA), true
}

func ContrastRatio(a, b color.NRGBA) float64 {
	la := relativeLuminance(a)
	lb := relativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func relativeLuminance(c color.NRGBA) float64 {
	channel := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(c.R) + 0.7152*channel(c.G) + 0.0722*channel(c.B)
}
