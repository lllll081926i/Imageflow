package engine

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sync"
)

type AlignMode string

const (
	AlignNone    AlignMode = "none"
	AlignStretch AlignMode = "stretch"
	AlignFit     AlignMode = "fit"
)

type CompareRequest struct {
	Reference image.Image
	Result    image.Image
	Align     AlignMode
}

type CompareResult struct {
	Width, Height   int
	Align           AlignMode
	Computable      bool
	Reason          string
	PSNR            float64
	SSIM            float64
	MaxChannelDelta int
	MeanDelta       float64
}

type preparedCompare struct {
	refFull *image.NRGBA
	resFull *image.NRGBA
	ref     *image.NRGBA
	res     *image.NRGBA
	resMeta CompareResult
}

func prepareCompare(req CompareRequest) preparedCompare {
	align := req.Align
	if align == "" {
		align = AlignNone
	}
	if req.Reference == nil || req.Result == nil {
		return preparedCompare{resMeta: CompareResult{Align: align, Reason: "缺少参考图或结果图"}}
	}
	ref := asNRGBA(req.Reference)
	res := asNRGBA(req.Result)
	rb, sb := ref.Bounds(), res.Bounds()
	if rb.Empty() || sb.Empty() {
		return preparedCompare{resMeta: CompareResult{Align: align, Reason: "图像为空"}}
	}
	refFull := ref
	resFull := res
	if rb.Dx() != sb.Dx() || rb.Dy() != sb.Dy() {
		switch align {
		case AlignNone:
			return preparedCompare{resMeta: CompareResult{
				Width: rb.Dx(), Height: rb.Dy(), Align: align,
				Reason: fmt.Sprintf("尺寸不同（%d×%d 与 %d×%d），未指定对齐方式时不计算指标",
					rb.Dx(), rb.Dy(), sb.Dx(), sb.Dy()),
			}}
		case AlignStretch, AlignFit:
			res = resampleLike(res, rb.Dx(), rb.Dy(), align)
			resFull = res
			if align == AlignFit {
				scale := min(float64(rb.Dx())/float64(sb.Dx()), float64(rb.Dy())/float64(sb.Dy()))
				width := max(1, int(float64(sb.Dx())*scale+0.5))
				height := max(1, int(float64(sb.Dy())*scale+0.5))
				left, top := (rb.Dx()-width)/2, (rb.Dy()-height)/2
				region := image.Rect(left, top, left+width, top+height)
				ref = asNRGBA(ref.SubImage(region))
				res = asNRGBA(res.SubImage(region))
				rb = ref.Bounds()
			}
		default:
			return preparedCompare{resMeta: CompareResult{Align: align, Reason: "未知的对齐方式"}}
		}
	}
	w, h := rb.Dx(), rb.Dy()
	if w == 0 || h == 0 {
		return preparedCompare{resMeta: CompareResult{Width: w, Height: h, Align: align, Reason: "图像为空"}}
	}
	return preparedCompare{
		refFull: refFull,
		resFull: resFull,
		ref:     ref,
		res:     res,
		resMeta: CompareResult{Width: w, Height: h, Align: align, Computable: true},
	}
}

func comparePrepared(p preparedCompare) CompareResult {
	out := p.resMeta
	if !out.Computable {
		return out
	}
	w, h := out.Width, out.Height
	ref, res := p.ref, p.res

	var mu sync.Mutex
	var sumSq, sumAbs float64
	maxDelta := 0
	parallelRows(h, w*h, func(y0, y1 int) {
		var lSq, lAbs float64
		lMax := 0
		for y := y0; y < y1; y++ {
			ar := ref.Pix[y*ref.Stride:]
			br := res.Pix[y*res.Stride:]
			for x := 0; x < w; x++ {
				o := x * 4
				for ch := 0; ch < 3; ch++ {
					d := int(ar[o+ch]) - int(br[o+ch])
					ad := d
					if ad < 0 {
						ad = -ad
					}
					if ad > lMax {
						lMax = ad
					}
					lAbs += float64(ad)
					lSq += float64(d * d)
				}
			}
		}
		mu.Lock()
		sumSq += lSq
		sumAbs += lAbs
		if lMax > maxDelta {
			maxDelta = lMax
		}
		mu.Unlock()
	})

	n := float64(w * h * 3)
	mse := sumSq / n
	out.MaxChannelDelta = maxDelta
	out.MeanDelta = sumAbs / n
	if mse == 0 {
		out.PSNR = math.Inf(1)
	} else {
		out.PSNR = 10 * math.Log10(255*255/mse)
	}
	out.SSIM = ssim(ref, res)
	return out
}

func Compare(req CompareRequest) CompareResult {
	return comparePrepared(prepareCompare(req))
}

func (r CompareResult) SSIMUnavailable() string {
	if r.Computable {
		return ""
	}
	return r.Reason
}

func ssim(a, b *image.NRGBA) float64 {
	w, h := a.Bounds().Dx(), a.Bounds().Dy()
	const win = 8
	if w < win || h < win {
		return ssimWindow(a, b, 0, 0, w, h)
	}
	ny := h / win
	nx := w / win
	var mu sync.Mutex
	var total float64
	windows := 0
	parallelRows(ny, w*h, func(wy0, wy1 int) {
		var lt float64
		lw := 0
		for wy := wy0; wy < wy1; wy++ {
			oy := wy * win
			for wx := 0; wx < nx; wx++ {
				ox := wx * win
				v, ok := ssimWindowOK(a, b, ox, oy, win, win)
				if ok {
					lt += v
					lw++
				}
			}
		}
		mu.Lock()
		total += lt
		windows += lw
		mu.Unlock()
	})
	if windows == 0 {
		return ssimWindow(a, b, 0, 0, w, h)
	}
	return total / float64(windows)
}

func ssimWindow(a, b *image.NRGBA, ox, oy, ww, wh int) float64 {
	v, ok := ssimWindowOK(a, b, ox, oy, ww, wh)
	if !ok {
		return 1
	}
	return v
}

func ssimWindowOK(a, b *image.NRGBA, ox, oy, ww, wh int) (float64, bool) {
	if ww <= 0 || wh <= 0 {
		return 0, false
	}
	const c1 = 6.5025
	const c2 = 58.5225
	var sumA, sumB, sumAA, sumBB, sumAB float64
	for y := oy; y < oy+wh; y++ {
		ar := a.Pix[y*a.Stride+ox*4:]
		br := b.Pix[y*b.Stride+ox*4:]
		for x := 0; x < ww; x++ {
			o := x * 4
			va := 0.299*float64(ar[o+0]) + 0.587*float64(ar[o+1]) + 0.114*float64(ar[o+2])
			vb := 0.299*float64(br[o+0]) + 0.587*float64(br[o+1]) + 0.114*float64(br[o+2])
			sumA += va
			sumB += vb
			sumAA += va * va
			sumBB += vb * vb
			sumAB += va * vb
		}
	}
	n := float64(ww * wh)
	meanA, meanB := sumA/n, sumB/n
	varA := sumAA/n - meanA*meanA
	varB := sumBB/n - meanB*meanB
	cov := sumAB/n - meanA*meanB
	num := (2*meanA*meanB + c1) * (2*cov + c2)
	den := (meanA*meanA + meanB*meanB + c1) * (varA + varB + c2)
	if den == 0 {
		return 0, false
	}
	return num / den, true
}

func lumaOf(c color.NRGBA) float64 {
	return 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
}

func DiffImage(req CompareRequest, gain float64) (image.Image, CompareResult) {
	prep := prepareCompare(req)
	res := comparePrepared(prep)
	if !res.Computable {
		return nil, res
	}
	if gain <= 0 {
		gain = 1
	}
	ref, other := prep.refFull, prep.resFull
	w, h := ref.Bounds().Dx(), ref.Bounds().Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			ar := ref.Pix[y*ref.Stride:]
			br := other.Pix[y*other.Stride:]
			dr := out.Pix[y*out.Stride:]
			for x := 0; x < w; x++ {
				o := x * 4
				for ch := 0; ch < 3; ch++ {
					d := int(ar[o+ch]) - int(br[o+ch])
					if d < 0 {
						d = -d
					}
					dr[o+ch] = clampTo8(float64(d) * gain)
				}
				dr[o+3] = 255
			}
		}
	})
	return out, res
}

func HeatmapImage(req CompareRequest) (image.Image, CompareResult) {
	prep := prepareCompare(req)
	res := comparePrepared(prep)
	if !res.Computable {
		return nil, res
	}
	ref, other := prep.refFull, prep.resFull
	w, h := ref.Bounds().Dx(), ref.Bounds().Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	scale := float64(max(1, res.MaxChannelDelta))
	invScale := 1 / (3 * scale)
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			ar := ref.Pix[y*ref.Stride:]
			br := other.Pix[y*other.Stride:]
			dr := out.Pix[y*out.Stride:]
			for x := 0; x < w; x++ {
				o := x * 4
				d0 := int(ar[o+0]) - int(br[o+0])
				d1 := int(ar[o+1]) - int(br[o+1])
				d2 := int(ar[o+2]) - int(br[o+2])
				if d0 < 0 {
					d0 = -d0
				}
				if d1 < 0 {
					d1 = -d1
				}
				if d2 < 0 {
					d2 = -d2
				}
				t := clampF(float64(d0+d1+d2)*invScale, 0, 1)
				dr[o+0] = clampTo8(255 * min(1.0, t*2))
				dr[o+1] = clampTo8(255 * max(0.0, t*2-1))
				dr[o+2] = 0
				dr[o+3] = 255
			}
		}
	})
	return out, res
}

func resampleLike(src *image.NRGBA, w, h int, align AlignMode) *image.NRGBA {
	if align == AlignFit {
		sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
		scale := min(float64(w)/float64(sw), float64(h)/float64(sh))
		tw, th := max(1, int(float64(sw)*scale+0.5)), max(1, int(float64(sh)*scale+0.5))
		fitted := resizeNearest(src, tw, th)
		out := image.NewNRGBA(image.Rect(0, 0, w, h))
		dx, dy := (w-tw)/2, (h-th)/2
		rowBytes := tw * 4
		for y := 0; y < th; y++ {
			so := y * fitted.Stride
			do := (dy+y)*out.Stride + dx*4
			copy(out.Pix[do:do+rowBytes], fitted.Pix[so:so+rowBytes])
		}
		return out
	}
	return resizeNearest(src, w, h)
}

func resizeNearest(src *image.NRGBA, w, h int) *image.NRGBA {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	if sw == 0 || sh == 0 || w < 1 || h < 1 {
		return image.NewNRGBA(image.Rect(0, 0, max(w, 1), max(h, 1)))
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	xIdx := make([]int, w)
	for x := 0; x < w; x++ {
		xIdx[x] = (x * sw / w) * 4
	}
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sy := y * sh / h
			sr := src.Pix[sy*src.Stride:]
			dr := out.Pix[y*out.Stride:]
			for x := 0; x < w; x++ {
				so := xIdx[x]
				do := x * 4
				dr[do+0] = sr[so+0]
				dr[do+1] = sr[so+1]
				dr[do+2] = sr[so+2]
				dr[do+3] = sr[so+3]
			}
		}
	})
	return out
}
