package engine

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"strings"

	"github.com/disintegration/imaging"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/output"
)

// Result is the envelope every engine returns to the UI and the batch runner.
type Result struct {
	Success    bool     `json:"success"`
	Error      string   `json:"error,omitempty"`
	ErrorCode  string   `json:"error_code,omitempty"`
	OutputPath string   `json:"output_path,omitempty"`
	OutputDir  string   `json:"output_dir,omitempty"`
	Outputs    []string `json:"outputs,omitempty"`
	Width      int      `json:"width,omitempty"`
	Height     int      `json:"height,omitempty"`
	InputSize  int64    `json:"input_size,omitempty"`
	OutputSize int64    `json:"output_size,omitempty"`
	Count      int      `json:"count,omitempty"`
	Warning    string   `json:"warning,omitempty"`
	Message    string   `json:"message,omitempty"`
	Skipped    bool     `json:"skipped,omitempty"`
}

func Fail(code, message string) Result {
	return Result{Success: false, ErrorCode: code, Error: message}
}

func OK() Result { return Result{Success: true} }

func Skip(reason string) Result {
	return Result{Success: true, Skipped: true, Message: reason}
}

// SaveImage writes an already encoded image to path.
func SaveImage(img image.Image, path string) error {
	return codec.Save(img, path, codec.SaveOptions{Quality: 95})
}

func writeBytes(target string, data []byte) error {
	return output.Atomic(target, func(f *os.File) error {
		_, err := f.Write(data)
		return err
	})
}

func resizeImage(img image.Image, w, h int) image.Image {
	if w <= 0 && h <= 0 {
		return img
	}
	if w <= 0 {
		return imaging.Resize(img, 0, h, imaging.Lanczos)
	}
	if h <= 0 {
		return imaging.Resize(img, w, 0, imaging.Lanczos)
	}
	return imaging.Resize(img, w, h, imaging.Lanczos)
}

func defaultQuality(q, fallback int) int {
	if q <= 0 {
		return fallback
	}
	return q
}

func resolveTarget(outPath, format, fallback string) (string, string) {
	f := normalizeFormat(format)
	if f == "" {
		f = normalizeFormat(strings.TrimPrefix(filepath.Ext(outPath), "."))
	}
	if f == "" {
		f = fallback
	}
	if f == "" {
		return outPath, ""
	}
	return ensureExtension(outPath, f), f
}

func colorOrDefault(hex string, def color.NRGBA) color.NRGBA {
	if strings.TrimSpace(hex) == "" {
		return def
	}
	return hexToColor(hex, def.A)
}

// anchorPos places a w×h item inside a cw×ch canvas with optional margin.
func anchorPos(anchor string, cw, ch, w, h, margin int) (int, int) {
	var x, y int
	switch strings.ToLower(strings.TrimSpace(anchor)) {
	case "tl":
		x, y = margin, margin
	case "tc":
		x, y = (cw-w)/2, margin
	case "tr":
		x, y = cw-w-margin, margin
	case "cl":
		x, y = margin, (ch-h)/2
	case "c", "center":
		x, y = (cw-w)/2, (ch-h)/2
	case "cr":
		x, y = cw-w-margin, (ch-h)/2
	case "bl":
		x, y = margin, ch-h-margin
	case "bc":
		x, y = (cw-w)/2, ch-h-margin
	case "br":
		x, y = cw-w-margin, ch-h-margin
	default:
		x, y = (cw-w)/2, (ch-h)/2
	}
	return max(0, x), max(0, y)
}

// fillBackground fills canvas with hex (or defaultHex if empty), then covers
// with imgPath if set, optionally dimmed by dim (0..100).
func fillBackground(canvas *image.NRGBA, hex string, def color.NRGBA, imgPath string, dim float64) error {
	base := colorOrDefault(hex, def)
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{base}, image.Point{}, draw.Src)
	if strings.TrimSpace(imgPath) == "" {
		return nil
	}
	opened, err := codec.OpenSRGB(imgPath)
	if err != nil {
		return fmt.Errorf("背景图读取失败：%w", err)
	}
	b := canvas.Bounds()
	filled := imaging.Fill(opened.Image, b.Dx(), b.Dy(), imaging.Center, imaging.Lanczos)
	draw.Draw(canvas, b, filled, filled.Bounds().Min, draw.Src)
	if mask := clamp(dim, 0, 100) / 100; mask > 0 {
		ink := image.NewUniform(color.NRGBA{A: uint8(mask * 255)})
		draw.Draw(canvas, b, ink, image.Point{}, draw.Over)
	}
	return nil
}

// fitImage places src into a w×h canvas using contain, cover, or stretch.
func fitImage(src image.Image, w, h int, mode string, bg color.NRGBA, filter imaging.ResampleFilter) *image.NRGBA {
	w = max(1, w)
	h = max(1, h)
	canvas := image.NewNRGBA(image.Rect(0, 0, w, h))
	if bg.A > 0 {
		draw.Draw(canvas, canvas.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
	}
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "stretch":
		scaled := imaging.Resize(src, w, h, filter)
		draw.Draw(canvas, canvas.Bounds(), scaled, scaled.Bounds().Min, draw.Over)
	case "cover":
		filled := imaging.Fill(src, w, h, imaging.Center, filter)
		draw.Draw(canvas, canvas.Bounds(), filled, filled.Bounds().Min, draw.Over)
	default: // contain
		inner := imaging.Fit(src, w, h, filter)
		dx := (w - inner.Bounds().Dx()) / 2
		dy := (h - inner.Bounds().Dy()) / 2
		draw.Draw(canvas, image.Rect(dx, dy, dx+inner.Bounds().Dx(), dy+inner.Bounds().Dy()), inner, inner.Bounds().Min, draw.Over)
	}
	return canvas
}

func saveResult(ctx context.Context, img image.Image, target string, opts codec.SaveOptions, inPath string) Result {
	if err := output.CheckImage(img); err != nil {
		return Fail("OUTPUT_TOO_LARGE", err.Error())
	}
	if err := codec.SaveContext(ctx, img, target, opts); err != nil {
		return Fail("WRITE_FAILED", err.Error())
	}
	out := OK()
	out.OutputPath = target
	out.Width = img.Bounds().Dx()
	out.Height = img.Bounds().Dy()
	if inPath != "" {
		return withSizes(out, inPath, target)
	}
	return out
}
