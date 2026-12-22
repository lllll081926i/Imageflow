package engine

// edit.go is the basic-editing engine behind the 基础编辑 page.
//
// The page is deliberately small: rotation, flip, canvas, border, corners, shadow,
// opacity and the two basic tone tools. Professional colour lives in the 专业调色
// page and annotation lives in 图片标注, which is what keeps this one simple enough
// to stay predictable.

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"path/filepath"
	"strings"

	"github.com/disintegration/imaging"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/output"
)

// EditRequest is one basic-edit render.
type EditRequest struct {
	InputPath  string `json:"input_path"`
	OutputPath string `json:"output_path"`

	// Rotation is a right angle: 0, 90, 180 or 270.
	Rotation int  `json:"rotation"`
	FlipH    bool `json:"flip_h"`
	FlipV    bool `json:"flip_v"`
	// Angle is an arbitrary rotation in degrees. AngleMode decides what happens to
	// the corners it exposes.
	Angle     float64 `json:"angle"`
	AngleMode string  `json:"angle_mode"`

	// CanvasW and CanvasH resize the canvas. Zero keeps the current size on that
	// axis. Anchor places the picture inside the new canvas.
	CanvasW int    `json:"canvas_w"`
	CanvasH int    `json:"canvas_h"`
	Anchor  string `json:"anchor"`
	// Background fills the added canvas and any transparent corner. Empty keeps
	// transparency, which only a format with alpha can carry.
	Background string `json:"background"`

	Border      int    `json:"border"`
	BorderColor string `json:"border_color"`
	// Radius rounds the corners, in percent of the short side.
	Radius int `json:"radius"`
	// Shadow spreads a soft shadow under the picture.
	Shadow bool `json:"shadow"`
	// Opacity is 0..100.
	Opacity int `json:"opacity"`

	Blur      int     `json:"blur"`
	Sharpen   float64 `json:"sharpen"`
	Grayscale bool    `json:"grayscale"`
	Invert    bool    `json:"invert"`

	OutputFormat string `json:"output_format"`
	Quality      int    `json:"quality"`
	// Context cancels a job in flight; nil means no cancellation.
	Context context.Context `json:"-"`
}

// BasicEdit applies the request to one image.
func BasicEdit(req EditRequest) Result {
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
	img, err := RenderEdit(opened.Image, req)
	if err != nil {
		return Fail("EDIT_FAILED", err.Error())
	}
	if contextDone(ctx) {
		return cancelResult()
	}
	target, format := resolveTarget(req.OutputPath, req.OutputFormat, "png")
	if format == "" {
		format = normalizeFormat(strings.TrimPrefix(filepath.Ext(req.OutputPath), "."))
	}
	quality := req.Quality
	if quality <= 0 {
		quality = 95
	}
	opts := codec.SaveOptions{Quality: quality, MetadataSource: req.InputPath}
	if format == "jpg" || format == "jpeg" {
		// Composite transparency onto the user's chosen background color before JPEG export
		// without falsely tagging unconverted wide-gamut pixels as sRGB.
		if strings.TrimSpace(req.Background) != "" && !imageIsOpaque(img) {
			img = compositeOnto(img, colorOrDefault(req.Background, color.NRGBA{R: 255, G: 255, B: 255, A: 255}))
		}
	}
	if err := codec.SaveContext(ctx, img, target, opts); err != nil {
		if contextDone(ctx) {
			return cancelResult()
		}
		return Fail("WRITE_FAILED", err.Error())
	}
	res := OK()
	res.OutputPath = target
	res.Width = img.Bounds().Dx()
	res.Height = img.Bounds().Dy()
	return withSizes(res, req.InputPath, target)
}

// RenderEdit applies the request and returns the picture, for the preview.
func RenderEdit(src image.Image, req EditRequest) (image.Image, error) {
	if src == nil {
		return nil, fmt.Errorf("缺少输入图像")
	}
	img := src
	// Right-angle rotation and flip first: they are lossless and everything after
	// works on the already-oriented picture.
	switch ((req.Rotation % 360) + 360) % 360 {
	case 90:
		img = imaging.Rotate90(img)
	case 180:
		img = imaging.Rotate180(img)
	case 270:
		img = imaging.Rotate270(img)
	}
	if req.FlipH {
		img = imaging.FlipH(img)
	}
	if req.FlipV {
		img = imaging.FlipV(img)
	}
	if req.Angle != 0 {
		angle := math.Mod(req.Angle, 360)
		if strings.EqualFold(req.AngleMode, "crop") {
			img = rotateAndCrop(img, angle)
		} else {
			img = imaging.Rotate(img, angle, color.NRGBA{})
		}
	}

	// Canvas resize, with the picture placed at the anchor.
	b := img.Bounds()
	cw, ch := b.Dx(), b.Dy()
	if req.CanvasW > 0 {
		cw = req.CanvasW
	}
	if req.CanvasH > 0 {
		ch = req.CanvasH
	}
	if cw != b.Dx() || ch != b.Dy() {
		if err := output.CheckSize(cw, ch); err != nil {
			return nil, err
		}
		canvas := image.NewNRGBA(image.Rect(0, 0, cw, ch))
		bg := markColor(req.Background)
		if strings.TrimSpace(req.Background) == "" {
			bg = color.NRGBA{}
		}
		draw.Draw(canvas, canvas.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
		ox, oy := anchorPos(req.Anchor, cw, ch, b.Dx(), b.Dy(), 0)
		draw.Draw(canvas, image.Rect(ox, oy, ox+b.Dx(), oy+b.Dy()), img, b.Min, draw.Over)
		img = canvas
	}

	if border := clampInt(req.Border, 0, 400); border > 0 {
		img = addBorder(img, border, markColor(req.BorderColor))
	}
	if radius := clampInt(req.Radius, 0, 50); radius > 0 {
		img = roundCorners(img, radius, req.Background)
	}
	if req.Shadow {
		img = addShadow(img, max(6, img.Bounds().Dy()/40))
	}
	if opacity := clampInt(req.Opacity, 0, 100); opacity < 100 {
		img = applyOpacity(img, float64(opacity)/100)
	}
	if blur := clampInt(req.Blur, 0, 64); blur > 0 {
		img = imaging.Blur(img, float64(blur))
	}
	if req.Sharpen > 0 {
		img = ApplyFilter(img, FilterRequest{Kind: "sharpen", Strength: 100, Amount: clampF(req.Sharpen, 0, 100)})
	}
	if req.Grayscale {
		img = ApplyFilter(img, FilterRequest{Kind: "grayscale", Strength: 100})
	}
	if req.Invert {
		img = ApplyFilter(img, FilterRequest{Kind: "invert", Strength: 100})
	}
	if err := output.CheckImage(img); err != nil {
		return nil, err
	}
	return img, nil
}

// rotateAndCrop rotates and crops to the largest inscribed rectangle with zero transparent corners.
func rotateAndCrop(src image.Image, angle float64) image.Image {
	sb := src.Bounds()
	sw, sh := float64(sb.Dx()), float64(sb.Dy())
	rotated := imaging.Rotate(src, angle, color.NRGBA{})
	rb := rotated.Bounds()
	rw, rh := rb.Dx(), rb.Dy()
	if sw <= 0 || sh <= 0 || rw <= 0 || rh <= 0 {
		return rotated
	}
	rad := math.Abs(angle) * math.Pi / 180
	// Normalize into [0, pi/2] by symmetry.
	rad = math.Mod(rad, math.Pi)
	if rad > math.Pi/2 {
		rad = math.Pi - rad
	}
	sinA, cosA := math.Sin(rad), math.Cos(rad)
	if sinA < 1e-6 {
		return rotated
	}
	// Exact largest axis-aligned rectangle of same aspect/maximum area inside rotated (sw x sh).
	longSide, shortSide := sw, sh
	widthIsLonger := sw >= sh
	if !widthIsLonger {
		longSide, shortSide = sh, sw
	}
	var cropW, cropH float64
	if shortSide <= 2*sinA*cosA*longSide {
		x := 0.5 * shortSide
		if widthIsLonger {
			cropW = x / sinA
			cropH = x / cosA
		} else {
			cropW = x / cosA
			cropH = x / sinA
		}
	} else {
		cos2A := cosA*cosA - sinA*sinA
		cropW = (sw*cosA - sh*sinA) / cos2A
		cropH = (sh*cosA - sw*sinA) / cos2A
	}
	cw := clamp(int(math.Floor(cropW)), 1, rw)
	ch := clamp(int(math.Floor(cropH)), 1, rh)
	ox := (rw - cw) / 2
	oy := (rh - ch) / 2
	return imaging.Crop(rotated, image.Rect(ox, oy, ox+cw, oy+ch))
}

func addBorder(src image.Image, width int, col color.NRGBA) image.Image {
	b := src.Bounds()
	w, h := b.Dx()+width*2, b.Dy()+width*2
	if err := output.CheckSize(w, h); err != nil {
		return src
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), &image.Uniform{col}, image.Point{}, draw.Src)
	draw.Draw(out, image.Rect(width, width, width+b.Dx(), width+b.Dy()), src, b.Min, draw.Over)
	return out
}

func addShadow(src image.Image, spread int) image.Image {
	b := src.Bounds()
	bw, bh := b.Dx(), b.Dy()
	w, h := bw+spread*2, bh+spread*2
	if err := output.CheckSize(w, h); err != nil {
		return src
	}
	s := asNRGBA(src)
	alpha := make([]uint8, bw*bh)
	for y := 0; y < bh; y++ {
		row := s.Pix[y*s.Stride:]
		dst := alpha[y*bw:]
		for x := 0; x < bw; x++ {
			dst[x] = row[x*4+3]
		}
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	off := spread + spread/3
	drawAlphaShadow(out, alpha, bw, bh, off, off, max(2, spread/2), 0.35)
	draw.Draw(out, image.Rect(spread, spread, spread+bw, spread+bh), src, b.Min, draw.Over)
	return out
}
