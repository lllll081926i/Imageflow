package engine

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/disintegration/imaging"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/output"
)

// StitchRequest combines several images into one long image.
type StitchRequest struct {
	InputPaths   []string    `json:"input_paths"`
	OutputPath   string      `json:"output_path"`
	Direction    string      `json:"direction"`
	TargetWidth  int         `json:"target_width"`
	TargetHeight int         `json:"target_height"`
	Gap          int         `json:"gap"`
	Background   string      `json:"background"`
	BorderMode   bool        `json:"border_mode"`
	Border       int         `json:"border"`
	OutputFormat string      `json:"output_format"`
	Quality      int         `json:"quality"`
	KeepSeams    []bool      `json:"keep_seams,omitempty"`
	PreviewSeams func([]int) `json:"-"`
	SmartOverlap bool        `json:"smart_overlap,omitempty"`
	TrimHeaderPx int         `json:"trim_header_px,omitempty"`
	TrimFooterPx int         `json:"trim_footer_px,omitempty"`
}

// Stitch puts the inputs side by side or one under the other.
func Stitch(req StitchRequest) Result {
	return StitchContext(context.Background(), req)
}

// StitchContext 在各张图片处理前及输出前响应取消。
func StitchContext(ctx context.Context, req StitchRequest) Result {
	if ctx.Err() != nil {
		return Fail("CANCELLED", "已取消")
	}
	paths := cleanPaths(req.InputPaths)
	if len(paths) == 0 {
		return Fail("STITCH_NO_INPUT", "没有输入图像")
	}
	if strings.TrimSpace(req.OutputPath) == "" {
		return Fail("STITCH_BAD_REQUEST", "缺少输出路径")
	}
	direction := strings.ToLower(req.Direction)
	if direction != "horizontal" {
		direction = "vertical"
	}
	gap := clampInt(req.Gap, 0, 500)
	bg := hexToColor(req.Background, 255)
	if strings.TrimSpace(req.Background) == "" {
		bg = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	}
	format := normalizeFormat(req.OutputFormat)
	if format == "" {
		format = normalizeFormat(strings.TrimPrefix(filepath.Ext(req.OutputPath), "."))
	}
	if format == "" {
		format = "png"
	}
	target := ensureExtension(req.OutputPath, format)
	quality := req.Quality
	if quality <= 0 {
		quality = 95
	}

	// Frame mode: a single input is padded into a background frame.
	if req.BorderMode || len(paths) == 1 {
		opened, err := codec.OpenSRGB(paths[0])
		if err != nil {
			return Fail("READ_FAILED", err.Error())
		}
		border := req.Border
		if border < 0 {
			border = 0
		}
		// A negative width means "not set": 0 is a legitimate choice (a tight frame
		// with no visible border), and the panel's slider offers it.
		if border > 1000 {
			border = 1000
		}
		base := opened.Image
		w := base.Bounds().Dx() + border*2
		h := base.Bounds().Dy() + border*2
		if err := output.CheckSize(w, h); err != nil {
			return Fail("STITCH_TOO_LARGE", err.Error())
		}
		final := image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.Draw(final, final.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
		draw.Draw(final, image.Rect(border, border, border+base.Bounds().Dx(), border+base.Bounds().Dy()), base, base.Bounds().Min, draw.Over)
		if err := codec.SaveContext(ctx, final, target, codec.SaveOptions{Quality: quality, SRGB: true}); err != nil {
			if ctx.Err() != nil {
				return Fail("CANCELLED", "已取消")
			}
			return Fail("WRITE_FAILED", err.Error())
		}
		out := OK()
		out.OutputPath = target
		out.Width = w
		out.Height = h
		out.Count = 1
		out.Message = "frame"
		return out
	}

	if req.SmartOverlap && direction == "vertical" && len(paths) >= 2 {
		res, _, _ := stitchSmartVertical(ctx, paths, req, bg, target, quality)
		return res
	}

	type itemMeta struct {
		path string
		w    int
		h    int
	}
	metas := make([]itemMeta, len(paths))
	probeWorkers := min(len(paths), min(8, max(1, runtime.GOMAXPROCS(0))))
	var (
		mu      sync.Mutex
		nextIdx int
		failRes Result
		wg      sync.WaitGroup
	)
	// Phase 1: probe image dimensions only (zero full-resolution pixel retention).
	wg.Add(probeWorkers)
	for range probeWorkers {
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				if ctx.Err() != nil || failRes.Error != "" || nextIdx >= len(paths) {
					mu.Unlock()
					return
				}
				i := nextIdx
				nextIdx++
				mu.Unlock()
				p := paths[i]
				if _, err := os.Stat(p); err != nil {
					mu.Lock()
					if failRes.Error == "" {
						failRes = Fail("STITCH_INPUT_NOT_FOUND", "输入不存在: "+p)
					}
					mu.Unlock()
					return
				}
				w, h, _, err := codec.Probe(p)
				if err != nil || w <= 0 || h <= 0 {
					// Fall back to full open only if header probe cannot determine dimensions.
					opened, oerr := codec.OpenSRGB(p)
					if oerr != nil {
						mu.Lock()
						if failRes.Error == "" {
							failRes = Fail("READ_FAILED", oerr.Error())
						}
						mu.Unlock()
						return
					}
					b := opened.Image.Bounds()
					w, h = b.Dx(), b.Dy()
				}
				metas[i] = itemMeta{path: p, w: w, h: h}
			}
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return Fail("CANCELLED", "已取消")
	}
	if failRes.Error != "" {
		return failRes
	}

	targetLen := req.TargetHeight
	if direction == "vertical" {
		targetLen = req.TargetWidth
	}
	if targetLen <= 0 {
		lengths := make([]int, len(metas))
		for i, it := range metas {
			if direction == "vertical" {
				lengths[i] = it.w
			} else {
				lengths[i] = it.h
			}
		}
		targetLen = median(lengths)
	}
	targetLen = clamp(targetLen, 1, output.MaxOutputSide)

	type placement struct {
		path         string
		rect         image.Rectangle
		w, h         int
		origW, origH int
	}
	placements := make([]placement, len(metas))
	total := 0
	maxCross := 0
	cursor := 0
	for i, it := range metas {
		var sw, sh int
		var rect image.Rectangle
		if direction == "vertical" {
			sw = targetLen
			sh = max(1, int(float64(it.h)*float64(targetLen)/float64(it.w)))
			rect = image.Rect(0, cursor, sw, cursor+sh)
			cursor += sh + gap
			total += sh
			maxCross = max(maxCross, sw)
		} else {
			sh = targetLen
			sw = max(1, int(float64(it.w)*float64(targetLen)/float64(it.h)))
			rect = image.Rect(cursor, 0, cursor+sw, sh)
			cursor += sw + gap
			total += sw
			maxCross = max(maxCross, sh)
		}
		placements[i] = placement{path: it.path, rect: rect, w: sw, h: sh, origW: it.w, origH: it.h}
	}
	along := total + gap*(len(placements)-1)

	canvasW, canvasH := along, maxCross
	if direction == "vertical" {
		canvasW, canvasH = maxCross, along
	}
	if err := output.CheckSize(canvasW, canvasH); err != nil {
		return Fail("STITCH_TOO_LARGE", err.Error())
	}

	final := image.NewNRGBA(image.Rect(0, 0, canvasW, canvasH))
	draw.Draw(final, final.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)

	// Phase 2: stream decode -> resize -> composite into disjoint canvas rects (bounded concurrency to cap RSS).
	streamWorkers := min(len(placements), min(4, max(1, runtime.GOMAXPROCS(0))))
	nextIdx = 0
	wg.Add(streamWorkers)
	for range streamWorkers {
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				if ctx.Err() != nil || failRes.Error != "" || nextIdx >= len(placements) {
					mu.Unlock()
					return
				}
				i := nextIdx
				nextIdx++
				mu.Unlock()
				pl := placements[i]
				opened, err := codec.OpenSRGB(pl.path)
				if err != nil {
					mu.Lock()
					if failRes.Error == "" {
						failRes = Fail("READ_FAILED", err.Error())
					}
					mu.Unlock()
					return
				}
				img := opened.Image
				b := img.Bounds()
				if b.Dx() != pl.w || b.Dy() != pl.h {
					img = imaging.Resize(img, pl.w, pl.h, imaging.Lanczos)
				}
				// Disjoint destination rects allow lock-free parallel compositing onto final.
				draw.Draw(final, pl.rect, img, img.Bounds().Min, draw.Over)
			}
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return Fail("CANCELLED", "已取消")
	}
	if failRes.Error != "" {
		return failRes
	}
	if err := codec.SaveContext(ctx, final, target, codec.SaveOptions{Quality: quality, SRGB: true}); err != nil {
		if ctx.Err() != nil {
			return Fail("CANCELLED", "已取消")
		}
		return Fail("WRITE_FAILED", err.Error())
	}
	out := OK()
	out.OutputPath = target
	out.Width = canvasW
	out.Height = canvasH
	out.Count = len(placements)
	out.Message = direction
	return out
}

func cleanPaths(paths []string) []string {
	out := make([]string, 0, len(paths))
	seen := map[string]bool{}
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func median(values []int) int {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]int(nil), values...)
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0 && sorted[j] < sorted[j-1]; j-- {
			sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
		}
	}
	return sorted[len(sorted)/2]
}
