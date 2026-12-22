package engine

// cropbox.go crops to a ratio without a drag rectangle.
//
// A batch tool cannot ask the user to draw a box on forty photos, so this one
// takes a ratio, an anchor and a size: it cuts the largest (or requested) box of
// that ratio at the chosen corner or centre, then optionally scales the result to
// exact pixels and rounds its corners. The ratio ladder is the one every product
// team asks for: 1:1, 4:3, 3:2, 16:9, 21:9 and their portrait turns.

import (
	"context"
	"errors"
	"image"
	"image/color"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/disintegration/imaging"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/output"
)

// CropRatio is one aspect ratio written as "16:9".
type CropRatio struct {
	W int
	H int
}

// CropRatios is the ladder the panel offers, in the order it shows them.
var CropRatios = []CropRatio{
	{W: 1, H: 1}, {W: 4, H: 3}, {W: 3, H: 4}, {W: 3, H: 2},
	{W: 2, H: 3}, {W: 16, H: 9}, {W: 9, H: 16}, {W: 21, H: 9}, {W: 4, H: 5},
}

// CropAnchors names the nine places the box can sit inside the source.
var CropAnchors = []string{"tl", "tc", "tr", "cl", "c", "cr", "bl", "bc", "br"}

// String is the label the panel and the file names use: "16x9".
func (r CropRatio) String() string {
	return strconv.Itoa(r.W) + "x" + strconv.Itoa(r.H)
}

// Label is the human form: "16:9".
func (r CropRatio) Label() string {
	return strconv.Itoa(r.W) + ":" + strconv.Itoa(r.H)
}

// CropRequest is the crop tool payload.
type CropRequest struct {
	InputPath  string `json:"input_path"`
	OutputPath string `json:"output_path"`
	RatioW     int    `json:"ratio_w"`
	RatioH     int    `json:"ratio_h"`
	Anchor     string `json:"anchor"`
	// ScaledWidth and ScaledHeight, when both are positive, resize the crop to
	// exactly that box; zero keeps the crop's own pixels.
	ScaledWidth  int `json:"scaled_width"`
	ScaledHeight int `json:"scaled_height"`
	// Radius rounds the result's corners, in percent of its short side.
	Radius        int     `json:"radius"`
	Background    string  `json:"background"`
	OutputFormat  string  `json:"output_format"`
	Quality       int     `json:"quality"`
	AutoTrim      bool    `json:"auto_trim,omitempty"`
	TrimTolerance int     `json:"trim_tolerance,omitempty"`
	UseRect       bool    `json:"use_rect,omitempty"`
	RectX         float64 `json:"rect_x,omitempty"`
	RectY         float64 `json:"rect_y,omitempty"`
	RectW         float64 `json:"rect_w,omitempty"`
	RectH         float64 `json:"rect_h,omitempty"`
	// Context cancels a job in flight; nil means no cancellation.
	Context context.Context `json:"-"`
}

// CropBox cuts one image to a ratio and optionally scales it.
func CropBox(req CropRequest) Result {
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
	if !req.AutoTrim && !req.UseRect && (req.RatioW <= 0 || req.RatioH <= 0) {
		return Fail("CROP_BAD_RATIO", "裁剪比例无效")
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
	cropped, err := RenderCropImage(opened.Image, req)
	if err != nil {
		return Fail("OUTPUT_TOO_LARGE", err.Error())
	}
	if contextDone(ctx) {
		return cancelResult()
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
	if err := codec.SaveContext(ctx, cropped, target, codec.SaveOptions{Quality: quality, MetadataSource: req.InputPath}); err != nil {
		if contextDone(ctx) {
			return cancelResult()
		}
		return Fail("WRITE_FAILED", err.Error())
	}
	out := OK()
	out.OutputPath = target
	out.Width = cropped.Bounds().Dx()
	out.Height = cropped.Bounds().Dy()
	return withSizes(out, req.InputPath, target)
}

func RenderCropImage(source image.Image, req CropRequest) (image.Image, error) {
	if source == nil {
		return nil, errors.New("裁剪图片无效")
	}
	working := source
	if req.AutoTrim {
		working = AutoTrimImage(working, req.TrimTolerance)
	}
	if req.UseRect {
		b := working.Bounds()
		sw, sh := b.Dx(), b.Dy()
		x0 := clampInt(int(clampF(req.RectX, 0, 1)*float64(sw)+0.5), 0, max(0, sw-1))
		y0 := clampInt(int(clampF(req.RectY, 0, 1)*float64(sh)+0.5), 0, max(0, sh-1))
		rw := clampInt(int(clampF(req.RectW, 0, 1)*float64(sw)+0.5), 1, sw-x0)
		rh := clampInt(int(clampF(req.RectH, 0, 1)*float64(sh)+0.5), 1, sh-y0)
		working = imaging.Crop(working, image.Rect(b.Min.X+x0, b.Min.Y+y0, b.Min.X+x0+rw, b.Min.Y+y0+rh))
	} else if req.RatioW > 0 && req.RatioH > 0 {
		working = cropToRatio(working, req.RatioW, req.RatioH, req.Anchor)
	} else if !req.AutoTrim {
		return nil, errors.New("裁剪比例无效")
	}
	cropped := working
	if req.ScaledWidth > 0 && req.ScaledHeight > 0 {
		if err := output.CheckSize(req.ScaledWidth, req.ScaledHeight); err != nil {
			return nil, err
		}
		cropped = imaging.Resize(cropped, req.ScaledWidth, req.ScaledHeight, imaging.Lanczos)
	}
	if err := output.CheckImage(cropped); err != nil {
		return nil, err
	}
	if radius := clampInt(req.Radius, 0, 50); radius > 0 {
		cropped = roundCorners(cropped, radius, req.Background)
	}
	return cropped, nil
}

// AutoTrimImage trims uniform solid-color or transparent borders around an image.
func AutoTrimImage(src image.Image, tolerance int) image.Image {
	if src == nil {
		return nil
	}
	s := asNRGBA(src)
	w, h := s.Bounds().Dx(), s.Bounds().Dy()
	if w <= 2 || h <= 2 {
		return s
	}
	tol := clamp(tolerance, 0, 80)
	// Reference pixel is top-left corner: if transparent, trim alpha==0; else trim colors within tol.
	refR, refG, refB, refA := int(s.Pix[0]), int(s.Pix[1]), int(s.Pix[2]), int(s.Pix[3])
	trimAlpha := refA <= tol
	isBorder := func(off int) bool {
		a := int(s.Pix[off+3])
		if trimAlpha {
			return a <= tol
		}
		if a <= tol {
			return true
		}
		dr := int(s.Pix[off+0]) - refR
		dg := int(s.Pix[off+1]) - refG
		db := int(s.Pix[off+2]) - refB
		if dr < 0 {
			dr = -dr
		}
		if dg < 0 {
			dg = -dg
		}
		if db < 0 {
			db = -db
		}
		return dr <= tol && dg <= tol && db <= tol
	}
	minY := 0
	for minY < h {
		rowOff := minY * s.Stride
		all := true
		for x := range w {
			if !isBorder(rowOff + x*4) {
				all = false
				break
			}
		}
		if !all {
			break
		}
		minY++
	}
	if minY >= h {
		return s
	}
	maxY := h - 1
	for maxY > minY {
		rowOff := maxY * s.Stride
		all := true
		for x := range w {
			if !isBorder(rowOff + x*4) {
				all = false
				break
			}
		}
		if !all {
			break
		}
		maxY--
	}
	minX := 0
	for minX < w {
		all := true
		for y := minY; y <= maxY; y++ {
			if !isBorder(y*s.Stride + minX*4) {
				all = false
				break
			}
		}
		if !all {
			break
		}
		minX++
	}
	maxX := w - 1
	for maxX > minX {
		all := true
		for y := minY; y <= maxY; y++ {
			if !isBorder(y*s.Stride + maxX*4) {
				all = false
				break
			}
		}
		if !all {
			break
		}
		maxX--
	}
	if minX == 0 && minY == 0 && maxX == w-1 && maxY == h-1 {
		return s
	}
	return imaging.Crop(s, image.Rect(minX, minY, maxX+1, maxY+1))
}

func cropToRatio(src image.Image, rw, rh int, anchor string) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	boxW, boxH := w, h
	if w*rh > h*rw {
		boxW = max(1, h*rw/rh)
	} else {
		boxH = max(1, w*rh/rw)
	}
	ox, oy := anchorPos(anchor, w, h, boxW, boxH, 0)
	return imaging.Crop(src, image.Rect(b.Min.X+ox, b.Min.Y+oy, b.Min.X+ox+boxW, b.Min.Y+oy+boxH))
}

func roundCorners(img image.Image, radiusPercent int, background string) image.Image {
	canvas := cloneNRGBA(img)
	w, h := canvas.Bounds().Dx(), canvas.Bounds().Dy()
	r := float64(min(w, h)) * float64(radiusPercent) / 100
	if r <= 0 {
		return canvas
	}
	fill := color.NRGBA{}
	if strings.TrimSpace(background) != "" {
		fill = hexToColor(background, 255)
	}
	maskRoundedCorners(canvas, r, fill)
	return canvas
}

// ParseCropRatio reads "16:9", "16x9" or "16/9".
func ParseCropRatio(text string) (CropRatio, bool) {
	fields := strings.FieldsFunc(text, func(r rune) bool {
		return r == ':' || r == 'x' || r == 'X' || r == '×' || r == '/' || r == '*'
	})
	if len(fields) != 2 {
		return CropRatio{}, false
	}
	w, errW := strconv.Atoi(strings.TrimSpace(fields[0]))
	h, errH := strconv.Atoi(strings.TrimSpace(fields[1]))
	if errW != nil || errH != nil || w <= 0 || h <= 0 || w > 999 || h > 999 {
		return CropRatio{}, false
	}
	return CropRatio{W: w, H: h}, true
}
