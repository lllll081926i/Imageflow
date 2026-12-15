package engine

import (
	"image"
	"image/color"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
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

type colorBitset struct {
	bits       [1 << 18]atomic.Uint64
	dirtyPages [1 << 12]atomic.Uint32 // 1 bit per 64 words -> 4096 chunks of 64 words
}

func (b *colorBitset) clearDirty() {
	for p := range b.dirtyPages {
		if b.dirtyPages[p].Swap(0) == 0 {
			continue
		}
		base := p << 6
		for i := range 64 {
			b.bits[base+i].Store(0)
		}
	}
}

var colorBitsetPool = sync.Pool{
	New: func() any {
		return new(colorBitset)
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
	sampledRows := (h + stride - 1) / stride
	estSamples := sampledRows * ((w + stride - 1) / stride)

	// Fast serial path for small images.
	if estSamples < 16384 || runtime.GOMAXPROCS(0) <= 1 {
		var lumaSum, alphaSum int64
		smallColors := make(map[uint32]struct{}, min(estSamples, 1024))
		unique := 0
		uniqueOverflow := false
		for y := 0; y < h; y += stride {
			row := src.Pix[y*src.Stride:]
			for x := 0; x < w; x += stride {
				o := x * 4
				r, g, bl, a := row[o+0], row[o+1], row[o+2], row[o+3]
				out.Red[r]++
				out.Green[g]++
				out.Blue[bl]++
				out.Alpha[a]++
				luma := luma8(r, g, bl)
				out.Luma[luma]++
				lumaSum += int64(luma)
				alphaSum += int64(a)
				out.SampledPixels++
				if r == 255 && g == 255 && bl == 255 {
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
					if _, ok := smallColors[key]; !ok {
						smallColors[key] = struct{}{}
						unique++
						if unique >= 1<<20 {
							uniqueOverflow = true
						}
					}
				}
			}
		}
		if out.SampledPixels > 0 {
			out.MeanLuma = float64(lumaSum) / float64(out.SampledPixels)
			out.MeanAlpha = float64(alphaSum) / float64(out.SampledPixels)
		}
		if uniqueOverflow {
			out.UniqueColors = -1
		} else {
			out.UniqueColors = unique
		}
		return out
	}

	bs := colorBitsetPool.Get().(*colorBitset)
	defer func() {
		bs.clearDirty()
		colorBitsetPool.Put(bs)
	}()

	workers := min(runtime.GOMAXPROCS(0), sampledRows)
	type shard struct {
		red, green, blue, luma, alpha Histogram
		lumaSum, alphaSum             int64
		sampled, over, under          int
		trans, fullTrans              int
	}
	shards := make([]shard, workers)
	var uniqueCount atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for wi := range workers {
		r0 := wi * sampledRows / workers
		r1 := (wi + 1) * sampledRows / workers
		go func(idx, rowStart, rowEnd int) {
			defer wg.Done()
			st := &shards[idx]
			localUnique := int64(0)
			overflow := false
			for ri := rowStart; ri < rowEnd; ri++ {
				y := ri * stride
				row := src.Pix[y*src.Stride:]
				for x := 0; x < w; x += stride {
					o := x * 4
					r, g, bl, a := row[o+0], row[o+1], row[o+2], row[o+3]
					st.red[r]++
					st.green[g]++
					st.blue[bl]++
					st.alpha[a]++
					luma := luma8(r, g, bl)
					st.luma[luma]++
					st.lumaSum += int64(luma)
					st.alphaSum += int64(a)
					st.sampled++
					if r == 255 && g == 255 && bl == 255 {
						st.over++
					}
					if r == 0 && g == 0 && bl == 0 {
						st.under++
					}
					if a < 255 {
						st.trans++
						if a == 0 {
							st.fullTrans++
						}
					}
					if !overflow {
						key := uint32(r)<<16 | uint32(g)<<8 | uint32(bl)
						word := key >> 6
						mask := uint64(1) << (key & 63)
						if bs.bits[word].Load()&mask == 0 {
							if bs.bits[word].Or(mask)&mask == 0 {
								page := word >> 6
								if bs.dirtyPages[page].Load() == 0 {
									bs.dirtyPages[page].Store(1)
								}
								localUnique++
								if localUnique&0x3ff == 0 {
									if uniqueCount.Add(localUnique) >= 1<<20 {
										overflow = true
									}
									localUnique = 0
								}
							}
						}
					}
				}
			}
			if localUnique > 0 {
				uniqueCount.Add(localUnique)
			}
		}(wi, r0, r1)
	}
	wg.Wait()

	var lumaSum, alphaSum int64
	for i := range shards {
		st := &shards[i]
		for b := range 256 {
			out.Red[b] += st.red[b]
			out.Green[b] += st.green[b]
			out.Blue[b] += st.blue[b]
			out.Luma[b] += st.luma[b]
			out.Alpha[b] += st.alpha[b]
		}
		lumaSum += st.lumaSum
		alphaSum += st.alphaSum
		out.SampledPixels += st.sampled
		out.OverexposedPixels += st.over
		out.UnderexposedPixels += st.under
		out.TransparentPixels += st.trans
		out.FullyTransparentPixels += st.fullTrans
	}
	if out.TransparentPixels > 0 {
		out.Opaque = false
		out.HasAlpha = true
	}
	if out.SampledPixels > 0 {
		out.MeanLuma = float64(lumaSum) / float64(out.SampledPixels)
		out.MeanAlpha = float64(alphaSum) / float64(out.SampledPixels)
	}
	if u := uniqueCount.Load(); u >= 1<<20 {
		out.UniqueColors = -1
	} else {
		out.UniqueColors = int(u)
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

// RenderClippingMask returns a copy of src highlighting clipped pure-white highlights in red
// and pure-black shadows in cyan for quick exposure inspection.
func RenderClippingMask(src image.Image, showOver, showUnder bool) *image.NRGBA {
	if src == nil {
		return nil
	}
	base := asNRGBA(src)
	w, h := base.Bounds().Dx(), base.Bounds().Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	if !showOver && !showUnder {
		copy(out.Pix, base.Pix)
		return out
	}
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sr := base.Pix[y*base.Stride:]
			dr := out.Pix[y*out.Stride:]
			for x := range w {
				o := x * 4
				r, g, b, a := sr[o+0], sr[o+1], sr[o+2], sr[o+3]
				if a > 0 && showOver && r == 255 && g == 255 && b == 255 {
					dr[o+0], dr[o+1], dr[o+2], dr[o+3] = 255, 45, 85, 255
				} else if a > 0 && showUnder && r == 0 && g == 0 && b == 0 {
					dr[o+0], dr[o+1], dr[o+2], dr[o+3] = 0, 210, 255, 255
				} else {
					dr[o+0], dr[o+1], dr[o+2], dr[o+3] = r, g, b, a
				}
			}
		}
	})
	return out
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
