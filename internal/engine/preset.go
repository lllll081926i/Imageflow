package engine

// preset.go generates one copy of an image per target size.
//
// The workflow it serves is "I need this photo at 1024×512, 256×128 and 64×16
// for the same page": one source, several boxes, each copy scaled to fit its box
// without distortion. A box's aspect ratio is a constraint on the canvas, not on
// the picture, so the result is letterboxed onto the requested background when
// the two ratios differ — that is what makes a 3:2 photo usable in a 8:1 banner
// without cropping the subject.

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/disintegration/imaging"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/output"
)

// PresetSize is one target box.
type PresetSize struct {
	Width  int
	Height int
}

// String is the label the UI and the file names use: "1024x512".
func (p PresetSize) String() string {
	return fmt.Sprintf("%dx%d", p.Width, p.Height)
}

// PresetRequest asks for one copy per size.
type PresetRequest struct {
	InputPath    string          `json:"input_path"`
	OutputDir    string          `json:"output_dir"`
	BaseName     string          `json:"base_name"`
	Sizes        []PresetSize    `json:"sizes"`
	Mode         string          `json:"mode"` // contain | cover | stretch
	Background   string          `json:"background"`
	OutputFormat string          `json:"output_format"`
	Quality      int             `json:"quality"`
	Context      context.Context `json:"-"`
}

// ParsePresetSizes reads a list of boxes written as "1024x512, 256x128, 64x16".
//
// The separators people actually type are accepted: x, X, ×, * and , or ;. A
// bare number is read as a square. Duplicates are dropped, and the order the
// user wrote is kept, because that is the order the files appear in.
func ParsePresetSizes(text string) []PresetSize {
	out := make([]PresetSize, 0, 4)
	seen := map[PresetSize]bool{}
	fields := strings.FieldsFunc(text, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == ' '
	})
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		lower := strings.ToLower(field)
		lower = strings.ReplaceAll(lower, "×", "x")
		lower = strings.ReplaceAll(lower, "*", "x")
		parts := strings.Split(lower, "x")
		var size PresetSize
		if len(parts) == 1 {
			n, err := strconv.Atoi(strings.TrimSpace(parts[0]))
			if err != nil || n <= 0 {
				continue
			}
			size = PresetSize{Width: n, Height: n}
		} else if len(parts) == 2 {
			w, errW := strconv.Atoi(strings.TrimSpace(parts[0]))
			h, errH := strconv.Atoi(strings.TrimSpace(parts[1]))
			if errW != nil || errH != nil || w <= 0 || h <= 0 {
				continue
			}
			size = PresetSize{Width: w, Height: h}
		} else {
			continue
		}
		if size.Width > output.MaxOutputSide || size.Height > output.MaxOutputSide {
			continue
		}
		if seen[size] {
			continue
		}
		seen[size] = true
		out = append(out, size)
	}
	return out
}

// ResizeToPresets writes one copy of the input per requested size.
func ResizeToPresets(req PresetRequest) Result {
	ctx := req.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if contextDone(ctx) {
		return cancelResult()
	}
	if strings.TrimSpace(req.InputPath) == "" || strings.TrimSpace(req.OutputDir) == "" {
		return Fail("BAD_INPUT", "缺少输入路径或输出目录")
	}
	sizes := req.Sizes
	if len(sizes) == 0 {
		return Fail("PRESET_NO_SIZES", "没有可用的目标尺寸")
	}
	if len(sizes) > 12 {
		return Fail("PRESET_TOO_MANY", "一次最多生成 12 个尺寸")
	}
	format := normalizeFormat(req.OutputFormat)
	if format == "" {
		format = "png"
	}
	opened, err := codec.OpenContext(ctx, req.InputPath)
	if err != nil {
		if contextDone(ctx) {
			return cancelResult()
		}
		return Fail("READ_FAILED", err.Error())
	}
	if contextDone(ctx) {
		return cancelResult()
	}
	if err := os.MkdirAll(req.OutputDir, 0o755); err != nil {
		return Fail("WRITE_FAILED", err.Error())
	}
	base := strings.TrimSpace(req.BaseName)
	if base == "" {
		base = strings.TrimSuffix(filepath.Base(req.InputPath), filepath.Ext(req.InputPath))
	}
	quality := req.Quality
	if quality <= 0 {
		quality = 95
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "contain"
	}
	bg := hexToColor(req.Background, 255)
	if strings.TrimSpace(req.Background) == "" {
		bg = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	}

	src := opened.Image
	type job struct {
		size   PresetSize
		target string
	}
	jobs := make([]job, len(sizes))
	written := make([]string, len(sizes))
	for i, size := range sizes {
		if err := output.CheckSize(size.Width, size.Height); err != nil {
			return Fail("OUTPUT_TOO_LARGE", size.String()+": "+err.Error())
		}
		name := fmt.Sprintf("%s_%s.%s", base, size.String(), canonicalExt(format))
		target, err := uniquePath(filepath.Join(req.OutputDir, name))
		if err != nil {
			return Fail("WRITE_FAILED", err.Error())
		}
		jobs[i] = job{size: size, target: target}
		written[i] = target
	}
	workers := min(len(jobs), runtime.GOMAXPROCS(0))
	var (
		mu       sync.Mutex
		firstErr error
		nextIdx  int
		wg       sync.WaitGroup
	)
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				if firstErr != nil || nextIdx >= len(jobs) {
					mu.Unlock()
					return
				}
				if contextDone(ctx) {
					if firstErr == nil {
						firstErr = ctx.Err()
					}
					mu.Unlock()
					return
				}
				j := jobs[nextIdx]
				nextIdx++
				mu.Unlock()
				canvas := fitImage(src, j.size.Width, j.size.Height, mode, bg, imaging.Lanczos)
				if err := codec.SaveContext(ctx, canvas, j.target, codec.SaveOptions{Quality: quality, MetadataSource: req.InputPath}); err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
					return
				}
			}
		}()
	}
	wg.Wait()
	if contextDone(ctx) {
		return cancelResult()
	}
	if firstErr != nil {
		return Fail("WRITE_FAILED", firstErr.Error())
	}
	last := sizes[len(sizes)-1]
	out := OK()
	out.OutputDir = req.OutputDir
	out.Outputs = written
	out.Count = len(written)
	out.Width = last.Width
	out.Height = last.Height
	return out
}
