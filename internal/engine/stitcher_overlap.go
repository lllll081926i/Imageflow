package engine

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"

	"github.com/disintegration/imaging"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/output"
)

// stitchStripProfile holds downsampled interior row luma + horizontal gradient profiles for fast overlap search.
type stitchStripProfile struct {
	w, h   int
	cols   int
	luma   []uint8   // h * cols
	grad   []uint8   // h * cols
	energy []float64 // per-row horizontal texture energy
}

func buildRowProfile(img *image.NRGBA) stitchStripProfile {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	// Exclude rightmost 5% to avoid scrollbars breaking overlap matches.
	xMin := max(0, w*2/100)
	xMax := max(xMin+1, w*95/100)
	span := xMax - xMin
	cols := min(96, max(16, span/4))
	prof := stitchStripProfile{
		w: w, h: h, cols: cols,
		luma:   make([]uint8, h*cols),
		grad:   make([]uint8, h*cols),
		energy: make([]float64, h),
	}
	for y := range h {
		row := img.Pix[y*img.Stride:]
		off := y * cols
		var prev uint8
		var eSum float64
		for c := range cols {
			sx := xMin + c*span/cols
			o := sx * 4
			l := uint8((77*int(row[o+0]) + 150*int(row[o+1]) + 29*int(row[o+2])) >> 8)
			prof.luma[off+c] = l
			if c > 0 {
				d := int(l) - int(prev)
				if d < 0 {
					d = -d
				}
				prof.grad[off+c] = uint8(d)
				eSum += float64(d)
			}
			prev = l
		}
		prof.energy[y] = eSum / float64(max(1, cols-1))
	}
	return prof
}

func rowSAD(a, b stitchStripProfile, ya, yb int) float64 {
	if ya < 0 || ya >= a.h || yb < 0 || yb >= b.h || a.cols != b.cols {
		return 255
	}
	oa, ob := ya*a.cols, yb*b.cols
	var sum int
	for c := range a.cols {
		d := int(a.luma[oa+c]) - int(b.luma[ob+c])
		if d < 0 {
			d = -d
		}
		sum += d
	}
	return float64(sum) / float64(a.cols)
}

// detectStickyChrome finds contiguous identical header/footer rows (status bar / nav bar) shared across two screenshots.
func detectStickyChrome(a, b stitchStripProfile) (headerPx, footerPx int) {
	maxHead := min(a.h, b.h) * 16 / 100
	for y := 0; y < maxHead; y++ {
		if rowSAD(a, b, y, y) <= 3.5 {
			headerPx = y + 1
		} else {
			break
		}
	}
	// Reject uniform blank top margins as sticky chrome (require some texture in the detected header).
	if headerPx > 0 {
		var maxE float64
		for y := range headerPx {
			if a.energy[y] > maxE {
				maxE = a.energy[y]
			}
		}
		if maxE < 2.0 {
			headerPx = 0
		}
	}

	maxFoot := min(a.h, b.h) * 16 / 100
	for k := 0; k < maxFoot; k++ {
		if rowSAD(a, b, a.h-1-k, b.h-1-k) <= 3.5 {
			footerPx = k + 1
		} else {
			break
		}
	}
	if footerPx > 0 {
		var maxE float64
		for k := range footerPx {
			if a.energy[a.h-1-k] > maxE {
				maxE = a.energy[a.h-1-k]
			}
		}
		if maxE < 2.0 {
			footerPx = 0
		}
	}
	return headerPx, footerPx
}

// detectVerticalOverlap finds how many pixels of the top of B (after skipping trimHeadB)
// duplicate the bottom of A (after trimming trimFootA). Returns overlap height in pixels (0 if no confident match).
func detectVerticalOverlap(a, b stitchStripProfile, trimFootA, trimHeadB int) int {
	effHA := a.h - trimFootA
	effHB := b.h - trimHeadB
	if effHA < 40 || effHB < 40 {
		return 0
	}
	minOv := max(20, min(effHA, effHB)/25)
	maxOv := min(effHA-16, effHB-16)
	maxOv = min(maxOv, min(effHA, effHB)*80/100)
	if maxOv <= minOv {
		return 0
	}

	// Pick a high-texture template band near the top of B's content area.
	bandH := clamp(min(effHA, effHB)/8, 24, 72)
	searchTopB := min(effHB-bandH, max(bandH, effHB/4))
	bestBandY := trimHeadB
	bestBandE := -1.0
	for y := trimHeadB; y <= trimHeadB+searchTopB-bandH; y += 2 {
		var e float64
		for k := 0; k < bandH; k += 2 {
			e += b.energy[y+k]
		}
		if e > bestBandE {
			bestBandE = e
			bestBandY = y
		}
	}
	// If the top band is completely blank/flat, avoid false matches.
	if bestBandE/float64(max(1, bandH/2)) < 1.2 {
		return 0
	}

	relB := bestBandY - trimHeadB
	scoreBand := func(yA int) float64 {
		var sum float64
		n := 0
		for k := 0; k < bandH; k += 2 {
			sum += rowSAD(a, b, yA+k, bestBandY+k)
			n++
		}
		return sum / float64(max(1, n))
	}

	// Coarse pass across candidate overlap heights.
	type cand struct {
		ov    int
		score float64
	}
	var top [3]cand
	for i := range top {
		top[i].score = math.MaxFloat64
	}
	for ov := minOv; ov <= maxOv; ov += 2 {
		yA := effHA - ov + relB
		if yA < 0 || yA+bandH > effHA {
			continue
		}
		sc := scoreBand(yA)
		for i := range top {
			if sc < top[i].score {
				for j := len(top) - 1; j > i; j-- {
					top[j] = top[j-1]
				}
				top[i] = cand{ov: ov, score: sc}
				break
			}
		}
	}

	// Fine pass + full-overlap multi-row verification.
	bestOv := 0
	bestScore := 11.5 // strict normalized SAD threshold out of 255
	for _, c := range top {
		if c.score > 18.0 {
			continue
		}
		for ov := max(minOv, c.ov-3); ov <= min(maxOv, c.ov+3); ov++ {
			samples := min(24, max(8, ov/6))
			var sum float64
			var tex float64
			for s := range samples {
				off := s * (ov - 1) / max(1, samples-1)
				ya := effHA - ov + off
				yb := trimHeadB + off
				sum += rowSAD(a, b, ya, yb)
				tex += a.energy[ya]
			}
			avg := sum / float64(samples)
			avgTex := tex / float64(samples)
			if avg < bestScore && avgTex >= 0.8 {
				bestScore = avg
				bestOv = ov
			}
		}
	}
	return bestOv
}

// stitchSmartVertical decodes and stitches vertical scroll screenshots while removing sticky chrome
// and overlapping strips between consecutive frames.
func stitchSmartVertical(ctx context.Context, paths []string, req StitchRequest, bg color.NRGBA, target string, quality int) (Result, *image.NRGBA, []int) {
	imgs := make([]*image.NRGBA, 0, len(paths))
	targetW := req.TargetWidth
	for _, p := range paths {
		if ctx.Err() != nil {
			return Fail("CANCELLED", "已取消"), nil, nil
		}
		opened, err := codec.OpenSRGB(p)
		if err != nil {
			return Fail("READ_FAILED", err.Error()), nil, nil
		}
		img := asNRGBA(opened.Image)
		if targetW <= 0 {
			targetW = img.Bounds().Dx()
		}
		if img.Bounds().Dx() != targetW {
			nh := max(1, int(float64(img.Bounds().Dy())*float64(targetW)/float64(img.Bounds().Dx())+0.5))
			img = asNRGBA(imaging.Resize(img, targetW, nh, imaging.Lanczos))
		}
		imgs = append(imgs, img)
	}
	if len(imgs) == 0 {
		return Fail("STITCH_NO_INPUT", "没有输入图像"), nil, nil
	}

	profs := make([]stitchStripProfile, len(imgs))
	for i, img := range imgs {
		profs[i] = buildRowProfile(img)
	}

	type sliceSpec struct {
		topCrop    int
		bottomCrop int
		overlap    int
	}
	specs := make([]sliceSpec, len(imgs))
	overlaps := make([]int, max(0, len(imgs)-1))
	for i := 1; i < len(imgs); i++ {
		if i <= len(req.KeepSeams) && req.KeepSeams[i-1] {
			continue
		}
		headAuto, footAuto := detectStickyChrome(profs[i-1], profs[i])
		trimHead := req.TrimHeaderPx
		if trimHead <= 0 {
			trimHead = headAuto
		}
		trimFoot := req.TrimFooterPx
		if trimFoot <= 0 {
			trimFoot = footAuto
		}
		ov := detectVerticalOverlap(profs[i-1], profs[i], trimFoot, trimHead)
		overlaps[i-1] = ov
		if ov > 0 {
			specs[i-1].bottomCrop = max(specs[i-1].bottomCrop, trimFoot)
			specs[i].topCrop = max(specs[i].topCrop, trimHead+ov)
			specs[i].overlap = ov
		}
	}

	totalH := 0
	for i, img := range imgs {
		h := img.Bounds().Dy() - specs[i].topCrop - specs[i].bottomCrop
		if h < 1 {
			specs[i].topCrop, specs[i].bottomCrop = 0, 0
			h = img.Bounds().Dy()
		}
		totalH += h
	}
	if err := output.CheckSize(targetW, totalH); err != nil {
		return Fail("STITCH_TOO_LARGE", err.Error()), nil, nil
	}

	final := image.NewNRGBA(image.Rect(0, 0, targetW, totalH))
	draw.Draw(final, final.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
	var seams []int
	curY := 0
	for i, img := range imgs {
		if i > 0 && req.PreviewSeams != nil {
			seams = append(seams, curY)
		}
		b := img.Bounds()
		y0 := b.Min.Y + specs[i].topCrop
		y1 := b.Max.Y - specs[i].bottomCrop
		segH := y1 - y0
		draw.Draw(final, image.Rect(0, curY, targetW, curY+segH), img, image.Point{X: b.Min.X, Y: y0}, draw.Over)
		curY += segH
	}

	if target == "" {
		if req.PreviewSeams != nil {
			req.PreviewSeams(seams)
		}
		res := OK()
		res.Width, res.Height, res.Count = targetW, totalH, len(imgs)
		return res, final, overlaps
	}
	if err := codec.SaveContext(ctx, final, target, codec.SaveOptions{Quality: quality, SRGB: true}); err != nil {
		if ctx.Err() != nil {
			return Fail("CANCELLED", "已取消"), nil, nil
		}
		return Fail("WRITE_FAILED", err.Error()), nil, nil
	}
	totalTrim := 0
	for _, ov := range overlaps {
		totalTrim += ov
	}
	out := OK()
	out.OutputPath = target
	out.Width, out.Height, out.Count = targetW, totalH, len(imgs)
	if info, err := os.Stat(target); err == nil {
		out.OutputSize = info.Size()
	}
	if totalTrim > 0 {
		out.Message = fmt.Sprintf("智能去重拼接完成（去除 %d px 重叠）", totalTrim)
	}
	return out, final, overlaps
}

// RenderStitchPreview produces a downscaled stitched preview image (and detected overlaps when SmartOverlap is on).
func RenderStitchPreview(ctx context.Context, req StitchRequest, maxWidth int) (image.Image, []int, error) {
	paths := cleanPaths(req.InputPaths)
	if len(paths) == 0 {
		return nil, nil, fmt.Errorf("缺少输入图像")
	}
	if maxWidth <= 0 {
		maxWidth = 640
	}
	previewReq := req
	previewReq.OutputPath = ""
	if previewReq.TargetWidth <= 0 || previewReq.TargetWidth > maxWidth {
		previewReq.TargetWidth = maxWidth
	}
	bg := hexToColor(req.Background, 255)
	if req.Background == "" {
		bg = color.NRGBA{255, 255, 255, 255}
	}
	if req.SmartOverlap && !req.BorderMode && req.Direction != "horizontal" && len(paths) >= 2 {
		res, img, ovs := stitchSmartVertical(ctx, paths, previewReq, bg, "", 85)
		if !res.Success {
			return nil, nil, fmt.Errorf("%s", res.Error)
		}
		return img, ovs, nil
	}
	// Quick lightweight preview for normal stitch (capped to first 12 images for responsiveness).
	if len(paths) > 12 {
		paths = paths[:12]
	}
	horiz := req.Direction == "horizontal"
	gap := clampInt(req.Gap, 0, 120)
	imgs := make([]image.Image, 0, len(paths))
	totalW, totalH := 0, 0
	for _, p := range paths {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		opened, err := codec.OpenSRGB(p)
		if err != nil {
			continue
		}
		im := opened.Image
		b := im.Bounds()
		if horiz {
			th := min(maxWidth/2, b.Dy())
			tw := max(1, b.Dx()*th/max(1, b.Dy()))
			im = imaging.Resize(im, tw, th, imaging.Linear)
			totalW += tw
			if th > totalH {
				totalH = th
			}
		} else {
			tw := min(maxWidth, b.Dx())
			th := max(1, b.Dy()*tw/max(1, b.Dx()))
			im = imaging.Resize(im, tw, th, imaging.Linear)
			if tw > totalW {
				totalW = tw
			}
			totalH += th
		}
		imgs = append(imgs, im)
	}
	if len(imgs) == 0 {
		return nil, nil, fmt.Errorf("无法读取预览图")
	}
	if horiz {
		totalW += gap * (len(imgs) - 1)
	} else {
		totalH += gap * (len(imgs) - 1)
	}
	if totalW > 4000 || totalH > 8000 {
		totalW = min(totalW, 4000)
		totalH = min(totalH, 8000)
	}
	out := image.NewNRGBA(image.Rect(0, 0, max(1, totalW), max(1, totalH)))
	draw.Draw(out, out.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
	cur := 0
	for _, im := range imgs {
		b := im.Bounds()
		if horiz {
			draw.Draw(out, image.Rect(cur, 0, cur+b.Dx(), b.Dy()), im, b.Min, draw.Over)
			cur += b.Dx() + gap
		} else {
			draw.Draw(out, image.Rect(0, cur, b.Dx(), cur+b.Dy()), im, b.Min, draw.Over)
			cur += b.Dy() + gap
		}
	}
	return out, nil, nil
}
