package engine

// cropbox.go crops to a ratio without a drag rectangle.
//
// A batch tool cannot ask the user to draw a box on forty photos, so this one
// takes a ratio, an anchor and a size: it cuts the largest (or requested) box of
// that ratio at the chosen corner or centre, then optionally scales the result to
// exact pixels and rounds its corners. The ratio ladder is the one every product
// team asks for: 1:1, 4:3, 3:2, 16:9, 21:9 and their portrait turns.

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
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
	Radius       int    `json:"radius"`
	Background   string `json:"background"`
	OutputFormat string `json:"output_format"`
	Quality      int    `json:"quality"`
}

// CropBox cuts one image to a ratio and optionally scales it.
func CropBox(req CropRequest) Result {
	if strings.TrimSpace(req.InputPath) == "" || strings.TrimSpace(req.OutputPath) == "" {
		return Fail("BAD_INPUT", "缺少输入或输出路径")
	}
	if req.RatioW <= 0 || req.RatioH <= 0 {
		return Fail("CROP_BAD_RATIO", "裁剪比例无效")
	}
	opened, err := codec.Open(req.InputPath)
	if err != nil {
		return Fail("READ_FAILED", err.Error())
	}
	cropped, err := RenderCropImage(opened.Image, req)
	if err != nil {
		return Fail("OUTPUT_TOO_LARGE", err.Error())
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
	if err := codec.Save(cropped, target, codec.SaveOptions{Quality: quality, MetadataSource: req.InputPath}); err != nil {
		return Fail("WRITE_FAILED", err.Error())
	}
	out := OK()
	out.OutputPath = target
	out.Width = cropped.Bounds().Dx()
	out.Height = cropped.Bounds().Dy()
	return withSizes(out, req.InputPath, target)
}

func RenderCropImage(source image.Image, req CropRequest) (image.Image, error) {
	if source == nil || req.RatioW <= 0 || req.RatioH <= 0 {
		return nil, errors.New("裁剪图片或比例无效")
	}
	if req.ScaledWidth > 0 && req.ScaledHeight > 0 {
		if err := output.CheckSize(req.ScaledWidth, req.ScaledHeight); err != nil {
			return nil, err
		}
	}
	cropped := cropToRatio(source, req.RatioW, req.RatioH, req.Anchor)
	if req.ScaledWidth > 0 && req.ScaledHeight > 0 {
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
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	canvas := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(canvas, canvas.Bounds(), img, b.Min, draw.Src)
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
