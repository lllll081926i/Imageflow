package engine

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/disintegration/imaging"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/output"
	"github.com/lllll081926i/imageflow-go/internal/svg"
)

// ConvertRequest mirrors the converter payload of the desktop API.
type ConvertRequest struct {
	InputPath    string  `json:"input_path"`
	OutputPath   string  `json:"output_path"`
	Format       string  `json:"format"`
	Quality      int     `json:"quality"`
	Width        int     `json:"width"`
	Height       int     `json:"height"`
	MaintainAR   bool    `json:"maintain_ar"`
	ResizeMode   string  `json:"resize_mode"`
	ScalePercent float64 `json:"scale_percent"`
	LongEdge     int     `json:"long_edge"`
	KeepMetadata bool    `json:"keep_metadata"`
	IcoSizes     []int   `json:"ico_sizes"`
	Lossless     bool    `json:"lossless,omitempty"`
	// Background fills transparent pixels when exporting opaque formats like JPG/BMP.
	Background string `json:"background,omitempty"`
	// SVGScale rasterizes SVG vectors directly at 1x/2x/3x/4x before saving (crisp vectors).
	SVGScale float64 `json:"svg_scale,omitempty"`
	// Context cancels a job in flight; nil means no cancellation.
	Context context.Context `json:"-"`
}

// Convert reads one image, applies the requested geometry and writes it out.
func Convert(req ConvertRequest) Result {
	ctx := req.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if contextDone(ctx) {
		return cancelResult()
	}
	if strings.TrimSpace(req.InputPath) == "" || strings.TrimSpace(req.OutputPath) == "" {
		return Fail("BAD_INPUT", "缺少输入或输出路径")
	}
	format := normalizeFormat(req.Format)
	if format == "" {
		format = normalizeFormat(strings.TrimPrefix(filepath.Ext(req.OutputPath), "."))
	}
	if format == "" {
		return Fail("BAD_INPUT", "未知的输出格式")
	}
	target := ensureExtension(req.OutputPath, format)

	var img image.Image
	if codec.IsSVG(req.InputPath) {
		size, serr := svg.SizeOf(req.InputPath)
		if serr != nil {
			return Fail("READ_FAILED", serr.Error())
		}
		tw, th := size.W, size.H
		if req.SVGScale > 1 {
			scale := clampF(req.SVGScale, 1, 8)
			tw = max(1, int(float64(tw)*scale+0.5))
			th = max(1, int(float64(th)*scale+0.5))
		}
		switch {
		case req.LongEdge > 0 && max(tw, th) > 0:
			if tw >= th {
				th = max(1, int(float64(th)*float64(req.LongEdge)/float64(tw)+0.5))
				tw = req.LongEdge
			} else {
				tw = max(1, int(float64(tw)*float64(req.LongEdge)/float64(th)+0.5))
				th = req.LongEdge
			}
		case req.Width > 0 && req.Height > 0:
			if req.MaintainAR {
				ratio := min(float64(req.Width)/float64(max(1, tw)), float64(req.Height)/float64(max(1, th)))
				tw = max(1, int(float64(tw)*ratio+0.5))
				th = max(1, int(float64(th)*ratio+0.5))
			} else {
				tw, th = req.Width, req.Height
			}
		case req.Width > 0:
			th = max(1, int(float64(th)*float64(req.Width)/float64(max(1, tw))+0.5))
			tw = req.Width
		case req.Height > 0:
			tw = max(1, int(float64(tw)*float64(req.Height)/float64(max(1, th))+0.5))
			th = req.Height
		case req.ScalePercent > 0 && req.ScalePercent != 100:
			tw = max(1, int(float64(tw)*req.ScalePercent/100+0.5))
			th = max(1, int(float64(th)*req.ScalePercent/100+0.5))
		}
		if err := output.CheckSize(tw, th); err != nil {
			return Fail("OUTPUT_TOO_LARGE", err.Error())
		}
		rendered, rerr := svg.Render(req.InputPath, tw, th)
		if rerr != nil {
			return Fail("READ_FAILED", rerr.Error())
		}
		img = rendered
	} else {
		opened, err := codec.OpenContext(ctx, req.InputPath)
		if err != nil {
			if contextDone(ctx) {
				return cancelResult()
			}
			return Fail("READ_FAILED", err.Error())
		}
		img = opened.Image
	}
	if contextDone(ctx) {
		return cancelResult()
	}

	if !codec.IsSVG(req.InputPath) {
		var err error
		img, err = applyResize(img, ResizeSpec{
			Mode:         req.ResizeMode,
			Width:        req.Width,
			Height:       req.Height,
			MaintainAR:   req.MaintainAR,
			ScalePercent: req.ScalePercent,
			LongEdge:     req.LongEdge,
		})
		if err != nil {
			if errors.Is(err, output.ErrSizeExceeded) {
				return Fail("OUTPUT_TOO_LARGE", err.Error())
			}
			return Fail("RESIZE_FAILED", err.Error())
		}
	}
	if err := output.CheckImage(img); err != nil {
		return Fail("OUTPUT_TOO_LARGE", err.Error())
	}
	if contextDone(ctx) {
		return cancelResult()
	}
	if (format == "jpg" || format == "jpeg" || format == "bmp") && strings.TrimSpace(req.Background) != "" && !imageIsOpaque(img) {
		img = compositeOnto(img, colorOrDefault(req.Background, color.NRGBA{R: 255, G: 255, B: 255, A: 255}))
	}

	quality := req.Quality
	if quality <= 0 {
		quality = 95
	}
	if err := codec.SaveContext(ctx, img, target, codec.SaveOptions{
		Quality:        quality,
		Lossless:       req.Lossless && format == "webp",
		IcoSizes:       req.IcoSizes,
		KeepMetadata:   req.KeepMetadata,
		MetadataSource: req.InputPath,
	}); err != nil {
		if contextDone(ctx) {
			return cancelResult()
		}
		return Fail("WRITE_FAILED", err.Error())
	}
	out := OK()
	out.OutputPath = target
	out.Width = img.Bounds().Dx()
	out.Height = img.Bounds().Dy()
	return withSizes(out, req.InputPath, target)
}

// ResizeSpec is the geometry the converter, resizer and stitcher share.
type ResizeSpec struct {
	Mode         string
	Width        int
	Height       int
	MaintainAR   bool
	ScalePercent float64
	LongEdge     int
}

func applyResize(img image.Image, spec ResizeSpec) (image.Image, error) {
	return applyResizeWithOptions(img, spec, false, "")
}

func applyResizeWithOptions(img image.Image, spec ResizeSpec, noUpscale bool, filterName string) (image.Image, error) {
	b := img.Bounds()
	w, h := float64(b.Dx()), float64(b.Dy())
	nw, nh := w, h
	box := func(maintain bool) {
		nw, nh = float64(spec.Width), float64(spec.Height)
		if !maintain {
			nw, nh = math.Max(1, nw), math.Max(1, nh)
			return
		}
		scale := math.Inf(1)
		if nw > 0 {
			scale = nw / w
		}
		if nh > 0 {
			scale = math.Min(scale, nh/h)
		}
		nw, nh = math.Max(1, math.Floor(w*scale)), math.Max(1, math.Floor(h*scale))
	}
	if math.IsNaN(spec.ScalePercent) || math.IsInf(spec.ScalePercent, 0) {
		return nil, fmt.Errorf("%w: 缩放比例无效", output.ErrSizeExceeded)
	}
	switch strings.ToLower(spec.Mode) {
	case "percent", "":
		if spec.ScalePercent > 0 && spec.ScalePercent != 100 {
			nw, nh = math.Max(1, math.Floor(w*spec.ScalePercent/100)), math.Max(1, math.Floor(h*spec.ScalePercent/100))
		} else if spec.Width > 0 || spec.Height > 0 {
			box(spec.MaintainAR)
		}
	case "width":
		if spec.Width > 0 {
			nw, nh = float64(spec.Width), math.Max(1, math.Floor(h*float64(spec.Width)/w+.5))
		}
	case "height":
		if spec.Height > 0 {
			nw, nh = math.Max(1, math.Floor(w*float64(spec.Height)/h+.5)), float64(spec.Height)
		}
	case "long_edge", "longedge":
		if spec.LongEdge > 0 {
			scale := float64(spec.LongEdge) / math.Max(w, h)
			nw, nh = math.Max(1, math.Floor(w*scale+.5)), math.Max(1, math.Floor(h*scale+.5))
		}
	case "short_edge", "shortedge":
		if spec.LongEdge > 0 {
			scale := float64(spec.LongEdge) / math.Min(w, h)
			nw, nh = math.Max(1, math.Floor(w*scale+.5)), math.Max(1, math.Floor(h*scale+.5))
		}
	case "fit":
		if spec.Width > 0 || spec.Height > 0 {
			box(true)
		}
	case "exact":
		if spec.Width > 0 && spec.Height > 0 {
			nw, nh = float64(spec.Width), float64(spec.Height)
		}
	}
	if noUpscale && (nw > w || nh > h) {
		return img, nil
	}
	if nw > output.MaxOutputSide || nh > output.MaxOutputSide || nw*nh > output.MaxOutputPixels {
		return nil, fmt.Errorf("%w: %.0fx%.0f", output.ErrSizeExceeded, nw, nh)
	}
	if err := output.CheckSize(int(nw), int(nh)); err != nil {
		return nil, err
	}
	if int(nw) == b.Dx() && int(nh) == b.Dy() {
		return img, nil
	}
	switch strings.ToLower(strings.TrimSpace(filterName)) {
	case "nearest":
		return imaging.Resize(img, int(nw), int(nh), imaging.NearestNeighbor), nil
	case "linear":
		return imaging.Resize(img, int(nw), int(nh), imaging.Linear), nil
	case "catmullrom":
		return imaging.Resize(img, int(nw), int(nh), imaging.CatmullRom), nil
	default:
		return codec.ResizePixels(img, int(nw), int(nh)), nil
	}
}

// ensureExtension forces the output path to carry the target format suffix.
//
// A source SVG named logo.svg already ends in .svg, which is not the encoder's
// suffix, so the path became logo_watermark.svg.png. The stem is trimmed before
// the suffix is appended, which keeps one extension on every path.
func ensureExtension(path, format string) string {
	want := "." + canonicalExt(format)
	have := strings.ToLower(filepath.Ext(path))
	if have == want {
		return path
	}
	if have == "" {
		return path + want
	}
	return strings.TrimSuffix(path, filepath.Ext(path)) + want
}

func canonicalExt(format string) string {
	switch format {
	case "jpeg":
		return "jpg"
	case "tif":
		return "tiff"
	}
	return format
}

func OutputExtension(format string) string {
	return canonicalExt(normalizeFormat(format))
}

func normalizeFormat(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "jpg", "jpeg":
		return "jpg"
	case "png":
		return "png"
	case "webp":
		return "webp"
	case "avif":
		return "avif"
	case "tiff", "tif":
		return "tiff"
	case "bmp":
		return "bmp"
	case "ico":
		return "ico"
	}
	return ""
}

func withSizes(r Result, input, outputPath string) Result {
	if st, err := os.Stat(input); err == nil {
		r.InputSize = st.Size()
	}
	if st, err := os.Stat(outputPath); err == nil {
		r.OutputSize = st.Size()
	}
	return r
}

// QualityFormats names the formats whose encoder honours a quality setting.
var QualityFormats = map[string]bool{"jpg": true, "jpeg": true, "webp": true, "avif": true}
