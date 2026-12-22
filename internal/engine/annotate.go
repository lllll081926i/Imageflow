package engine

// annotate.go draws the annotation layer of the 图片标注 page.
//
// Two things separate this from a drawing demo. First, every annotation is a
// value in a list, so the layer can be rebuilt from the source on every preview
// and exported at full resolution. Second, the opaque cover mode really destroys
// the pixels: the export composites the cover onto the source and re-encodes, so
// the file that leaves the app carries no hidden copy of what was covered. A blur
// or a mosaic is offered too, but the page labels it as aesthetic, not as
// redaction, and the engine records which kind each mark is.

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	"github.com/disintegration/imaging"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/output"
)

// AnnotateKind names one drawing tool.
const (
	AnnotateRect      = "rect"
	AnnotateEllipse   = "ellipse"
	AnnotateArrow     = "arrow"
	AnnotateLine      = "line"
	AnnotateFree      = "free"
	AnnotateText      = "text"
	AnnotateNumber    = "number"
	AnnotateHighlight = "highlight"
	AnnotateMosaic    = "mosaic"
	AnnotateBlur      = "blur"
	// AnnotateCover is the irreversible redaction: an opaque filled rectangle.
	AnnotateCover = "cover"
)

// AnnotateMark is one annotation, in source-image pixels.
//
// Coordinates are pixels rather than fractions because an annotation is authored
// on one picture; the preview scales them down for drawing, and the export scales
// them back up, so a mark lands on the same feature in both.
type AnnotateMark struct {
	Kind string `json:"kind"`
	// X1,Y1 is the start point; X2,Y2 the end point or the opposite corner.
	X1 float64 `json:"x1"`
	Y1 float64 `json:"y1"`
	X2 float64 `json:"x2"`
	Y2 float64 `json:"y2"`
	// Points is the free-hand path, used by AnnotateFree.
	Points []AnnotatePoint `json:"points,omitempty"`
	// Text is the label of a text or number mark.
	Text string `json:"text,omitempty"`
	// Color is #RRGGBB.
	Color string `json:"color,omitempty"`
	// Width is the stroke width in pixels of the source image.
	Width int `json:"width,omitempty"`
	// Size is the font size of a text mark.
	Size int `json:"size,omitempty"`
	// Fill asks a rect or ellipse to be filled instead of outlined.
	Fill bool `json:"fill,omitempty"`
	// Strength is the mosaic block size or the blur radius.
	Strength int `json:"strength,omitempty"`
}

// AnnotatePoint is one free-hand vertex.
type AnnotatePoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// AnnotateRequest is one annotation export.
type AnnotateRequest struct {
	InputPath  string         `json:"input_path"`
	OutputPath string         `json:"output_path"`
	Marks      []AnnotateMark `json:"marks"`
	Quality    int            `json:"quality"`
	// Context cancels a job in flight; nil means no cancellation.
	Context context.Context `json:"-"`
	// StripMetadata clears EXIF/XMP: a redacted screenshot must not carry the
	// original's metadata back.
	StripMetadata bool `json:"strip_metadata"`
}

// SafeKinds are the mark kinds that irreversibly destroy the pixels under them.
var SafeKinds = map[string]bool{AnnotateCover: true}

// IsIrreversible reports whether a mark kind is a real redaction.
func IsIrreversible(kind string) bool { return SafeKinds[kind] }

// AnnotateImage draws the marks onto a copy of img and returns the flattened
// result. It never mutates img.
func AnnotateImage(img image.Image, marks []AnnotateMark) (image.Image, error) {
	return AnnotateImageContext(context.Background(), img, marks)
}

// AnnotateImageContext draws all marks on a copy of img, stopping between marks
// when ctx is canceled.
func AnnotateImageContext(ctx context.Context, img image.Image, marks []AnnotateMark) (image.Image, error) {
	if img == nil {
		return nil, fmt.Errorf("缺少输入图像")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
	for i, m := range marks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := drawMark(out, m); err != nil {
			return nil, fmt.Errorf("第 %d 个标注：%w", i+1, err)
		}
	}
	return out, ctx.Err()
}

// drawMark paints one mark, dispatching on its kind.
func drawMark(canvas *image.NRGBA, m AnnotateMark) error {
	kind := strings.ToLower(strings.TrimSpace(m.Kind))
	col := markColor(m.Color)
	width := float64(m.Width)
	if width <= 0 {
		width = 4
	}
	x1, y1 := m.X1, m.Y1
	x2, y2 := m.X2, m.Y2
	switch kind {
	case AnnotateRect:
		if m.Fill {
			fillRect(canvas, x1, y1, x2, y2, col)
			return nil
		}
		drawThickLine(canvas, x1, y1, x2, y1, width, col)
		drawThickLine(canvas, x2, y1, x2, y2, width, col)
		drawThickLine(canvas, x2, y2, x1, y2, width, col)
		drawThickLine(canvas, x1, y2, x1, y1, width, col)
	case AnnotateEllipse:
		if m.Fill {
			fillEllipse(canvas, x1, y1, x2, y2, col)
			return nil
		}
		drawEllipseOutline(canvas, int(x1), int(y1), int(x2), int(y2), width, col)
	case AnnotateArrow:
		drawArrow(canvas, int(x1), int(y1), int(x2), int(y2), width, col)
	case AnnotateLine:
		drawThickLine(canvas, x1, y1, x2, y2, width, col)
	case AnnotateFree:
		drawFreehand(canvas, m.Points, width, col)
	case AnnotateText:
		return drawTextMark(canvas, m, col)
	case AnnotateNumber:
		drawBadge(canvas, x1, y1, m, col)
	case AnnotateHighlight:
		// A translucent band behind the content: it marks without hiding.
		hl := col
		hl.A = 90
		fillRect(canvas, x1, y1, x2, y2, hl)
	case AnnotateMosaic:
		return pixelateRegion(canvas, x1, y1, x2, y2, clampInt(m.Strength, 2, 128))
	case AnnotateBlur:
		return blurRegion(canvas, x1, y1, x2, y2, clampInt(m.Strength, 1, 64))
	case AnnotateCover:
		fillRect(canvas, x1, y1, x2, y2, col)
	default:
		return fmt.Errorf("未知的标注类型 %q", m.Kind)
	}
	return nil
}

// markColor parses the mark colour, defaulting to the app's alarm red.
func markColor(hex string) color.NRGBA {
	if strings.TrimSpace(hex) == "" {
		return color.NRGBA{R: 239, G: 68, B: 68, A: 255}
	}
	return hexToColor(hex, 255)
}

// fillRect paints an opaque or translucent axis-aligned rectangle.
func fillRect(canvas *image.NRGBA, x1, y1, x2, y2 float64, col color.NRGBA) {
	rect := normalizedRect(x1, y1, x2, y2)
	rect = rect.Intersect(canvas.Bounds())
	if rect.Empty() {
		return
	}
	draw.Draw(canvas, rect, &image.Uniform{col}, image.Point{}, draw.Over)
}

// fillEllipse paints a filled ellipse inscribed in the two corners.
func fillEllipse(canvas *image.NRGBA, x1, y1, x2, y2 float64, col color.NRGBA) {
	rect := normalizedRect(x1, y1, x2, y2)
	cx := float64(rect.Min.X+rect.Max.X) / 2
	cy := float64(rect.Min.Y+rect.Max.Y) / 2
	rx := float64(rect.Dx()) / 2
	ry := float64(rect.Dy()) / 2
	if rx < 1 || ry < 1 {
		return
	}
	b := canvas.Bounds()
	for y := max(b.Min.Y, int(cy-ry)); y < min(b.Max.Y, int(cy+ry)+1); y++ {
		for x := max(b.Min.X, int(cx-rx)); x < min(b.Max.X, int(cx+rx)+1); x++ {
			dx := (float64(x) + 0.5 - cx) / rx
			dy := (float64(y) + 0.5 - cy) / ry
			if dx*dx+dy*dy <= 1 {
				blendPixel(canvas, x, y, col, 255)
			}
		}
	}
}

// normalizedRect orders the two corners and rounds them into pixels.
func normalizedRect(x1, y1, x2, y2 float64) image.Rectangle {
	xa, xb := x1, x2
	if xa > xb {
		xa, xb = xb, xa
	}
	ya, yb := y1, y2
	if ya > yb {
		ya, yb = yb, ya
	}
	return image.Rect(int(math.Floor(xa)), int(math.Floor(ya)),
		int(math.Ceil(xb)), int(math.Ceil(yb)))
}

// drawFreehand paints a polyline through the recorded points.
func drawFreehand(canvas *image.NRGBA, pts []AnnotatePoint, width float64, col color.NRGBA) {
	if len(pts) == 0 {
		return
	}
	if len(pts) == 1 {
		fillDisc(canvas, pts[0].X, pts[0].Y, width/2, col)
		return
	}
	for i := 1; i < len(pts); i++ {
		drawThickLine(canvas, pts[i-1].X, pts[i-1].Y, pts[i].X, pts[i].Y, width, col)
	}
}

// drawTextMark paints a label with a contrasting outline so it stays readable over
// any picture.
func drawTextMark(canvas *image.NRGBA, m AnnotateMark, col color.NRGBA) error {
	size := m.Size
	if size <= 0 {
		size = clampInt(canvas.Bounds().Dy()/18, 12, 96)
	}
	text := strings.TrimSpace(m.Text)
	if text == "" {
		text = "文字"
	}
	_, err := DrawText(canvas, text, float32(m.X1), float32(m.Y1)+float32(size), TextOptions{
		Family: "", Size: size, Color: col, Bold: true,
		Stroke: max(1, size/18), StrokeCol: color.NRGBA{A: 150},
	})
	return err
}

// drawBadge paints a numbered circle for the sequence-number tool.
func drawBadge(canvas *image.NRGBA, x, y float64, m AnnotateMark, col color.NRGBA) {
	radius := float64(m.Size)
	if radius <= 0 {
		radius = 18
	}
	radius = clampF(radius, 8, 120)
	fillDisc(canvas, x, y, radius, col)
	label := strings.TrimSpace(m.Text)
	if label == "" {
		label = "1"
	}
	face, err := FontFace("", int(radius*1.15), 72, true)
	if err != nil {
		return
	}
	width := MeasureText(label, face)
	DrawText(canvas, label, float32(x)-width/2, float32(y)+float32(radius*0.4), TextOptions{
		Family: "", Size: int(radius * 1.15), Color: color.NRGBA{R: 255, G: 255, B: 255, A: 255}, Bold: true,
	})
}

func pixelateRegion(canvas *image.NRGBA, x1, y1, x2, y2 float64, block int) error {
	rect := normalizedRect(x1, y1, x2, y2).Intersect(canvas.Bounds())
	if rect.Empty() || block < 1 {
		return nil
	}
	for by := rect.Min.Y; by < rect.Max.Y; by += block {
		maxY := min(by+block, rect.Max.Y)
		for bx := rect.Min.X; bx < rect.Max.X; bx += block {
			maxX := min(bx+block, rect.Max.X)
			var sr, sg, sb, sa, n int
			for y := by; y < maxY; y++ {
				row := canvas.Pix[y*canvas.Stride+bx*4:]
				for x := 0; x < (maxX-bx)*4; x += 4 {
					sr += int(row[x+0])
					sg += int(row[x+1])
					sb += int(row[x+2])
					sa += int(row[x+3])
					n++
				}
			}
			if n == 0 {
				continue
			}
			ar, ag, ab, aa := uint8(sr/n), uint8(sg/n), uint8(sb/n), uint8(sa/n)
			for y := by; y < maxY; y++ {
				row := canvas.Pix[y*canvas.Stride+bx*4:]
				for x := 0; x < (maxX-bx)*4; x += 4 {
					row[x+0], row[x+1], row[x+2], row[x+3] = ar, ag, ab, aa
				}
			}
		}
	}
	return nil
}

// blurRegion blurs one rectangle in place using a 3*radius padded ROI so
// borders stay seamless without blurring the entire canvas.
func blurRegion(canvas *image.NRGBA, x1, y1, x2, y2 float64, radius int) error {
	b := canvas.Bounds()
	rect := normalizedRect(x1, y1, x2, y2).Intersect(b)
	if rect.Empty() || radius < 1 {
		return nil
	}
	pad := radius * 3
	roi := rect.Inset(-pad).Intersect(b)
	patch := image.NewNRGBA(image.Rect(0, 0, roi.Dx(), roi.Dy()))
	rowBytes := roi.Dx() * 4
	for y := 0; y < roi.Dy(); y++ {
		so := canvas.PixOffset(roi.Min.X, roi.Min.Y+y)
		do := y * patch.Stride
		copy(patch.Pix[do:do+rowBytes], canvas.Pix[so:so+rowBytes])
	}
	blurred := boxBlur(patch, radius)
	ox, oy := rect.Min.X-roi.Min.X, rect.Min.Y-roi.Min.Y
	copyBytes := rect.Dx() * 4
	for y := 0; y < rect.Dy(); y++ {
		so := (oy+y)*blurred.Stride + ox*4
		do := canvas.PixOffset(rect.Min.X, rect.Min.Y+y)
		copy(canvas.Pix[do:do+copyBytes], blurred.Pix[so:so+copyBytes])
	}
	return nil
}

// Annotate renders the marks and writes the file.
func Annotate(req AnnotateRequest) Result {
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
	opened, err := codec.OpenSRGBContext(ctx, req.InputPath)
	if err != nil {
		if contextDone(ctx) {
			return cancelResult()
		}
		return Fail("READ_FAILED", err.Error())
	}
	if err := output.CheckImage(opened.Image); err != nil {
		return Fail("OUTPUT_TOO_LARGE", err.Error())
	}
	out, err := AnnotateImageContext(ctx, opened.Image, req.Marks)
	if err != nil {
		if contextDone(ctx) {
			return cancelResult()
		}
		return Fail("ANNOTATE_FAILED", err.Error())
	}
	quality := req.Quality
	if quality <= 0 {
		quality = 95
	}
	opts := codec.SaveOptions{Quality: quality}
	if req.StripMetadata {
		opts.StripMeta = true
	} else {
		opts.MetadataSource = req.InputPath
	}
	if err := codec.SaveContext(ctx, out, req.OutputPath, opts); err != nil {
		if contextDone(ctx) {
			return cancelResult()
		}
		return Fail("WRITE_FAILED", err.Error())
	}
	res := OK()
	res.OutputPath = req.OutputPath
	res.Width = out.Bounds().Dx()
	res.Height = out.Bounds().Dy()
	res.Count = len(req.Marks)
	return res
}

// screenshot.go is the screenshot-beautifier core, kept in the same file group as
// the annotation layer because both compose a decorated canvas around a picture.

// ScreenshotRequest decorates one screenshot.
type ScreenshotRequest struct {
	InputPath  string `json:"input_path"`
	OutputPath string `json:"output_path"`

	// Padding is the frame's margin around the picture, in canvas pixels.
	Padding int `json:"padding"`
	// Radius rounds both the picture's corners and, when FrameRadius is set, the
	// outer frame.
	Radius      int `json:"radius"`
	FrameRadius int `json:"frame_radius"`
	// ShadowDistance spreads a soft drop shadow under the picture.
	ShadowDistance int     `json:"shadow_distance"`
	ShadowOpacity  float64 `json:"shadow_opacity"`
	// BorderWidth draws a hairline around the picture.
	BorderWidth int    `json:"border_width"`
	BorderColor string `json:"border_color"`

	// Background is the frame fill: a colour, a gradient pair, or a picture.
	Background      string  `json:"background"`
	BackgroundTo    string  `json:"background_to"`
	GradientAngle   float64 `json:"gradient_angle"`
	BackgroundImage string  `json:"background_image"`

	// AspectW and AspectH, when both are positive, letterbox the decorated frame
	// into that ratio instead of hugging the picture.
	AspectW, AspectH float64

	// WindowStyle adds optional desktop/browser window chrome above the screenshot:
	// "" (none), "macos" (light traffic lights), "macos_dark", or "browser".
	WindowStyle string `json:"window_style,omitempty"`
	WindowTitle string `json:"window_title,omitempty"`

	Quality int `json:"quality"`
	// Context cancels a job in flight; nil means no cancellation.
	Context context.Context `json:"-"`
}

// RenderScreenshot builds the decorated canvas in memory.
func RenderScreenshot(img image.Image, req ScreenshotRequest) (image.Image, error) {
	if img == nil {
		return nil, fmt.Errorf("缺少输入图像")
	}
	if contextDone(req.Context) {
		return nil, req.Context.Err()
	}
	b := img.Bounds()
	if err := output.CheckSize(b.Dx(), b.Dy()); err != nil {
		return nil, err
	}
	pad := clampInt(req.Padding, 0, 400)
	radius := clampInt(req.Radius, 0, 200)
	frameRadius := clampInt(req.FrameRadius, 0, 200)
	shadow := clampInt(req.ShadowDistance, 0, 120)
	border := clampInt(req.BorderWidth, 0, 40)

	chromeH := 0
	winStyle := strings.ToLower(strings.TrimSpace(req.WindowStyle))
	if winStyle == "macos" || winStyle == "macos_dark" || winStyle == "browser" {
		chromeH = clamp(b.Dx()/28, 32, 46)
	}

	innerW, innerH := b.Dx(), b.Dy()+chromeH
	// The shadow needs room on all four sides, otherwise it is clipped by the
	// canvas edge and reads as a cut-off band.
	shadowPad := shadow * 2
	canvasW := innerW + (pad+shadowPad)*2
	canvasH := innerH + (pad+shadowPad)*2
	if req.AspectW > 0 && req.AspectH > 0 {
		target := req.AspectW / req.AspectH
		current := float64(canvasW) / float64(canvasH)
		if current < target {
			wantW := int(float64(canvasH) * target)
			canvasW = wantW
		} else if current > target {
			wantH := int(float64(canvasW) / target)
			canvasH = wantH
		}
	}
	if err := output.CheckSize(canvasW, canvasH); err != nil {
		return nil, err
	}
	canvas := image.NewNRGBA(image.Rect(0, 0, canvasW, canvasH))
	if err := paintFrameBackground(canvas, req); err != nil {
		return nil, err
	}
	if frameRadius > 0 {
		roundCanvas(canvas, frameRadius)
	}

	px := (canvasW - innerW) / 2
	py := (canvasH - innerH) / 2

	if shadow > 0 {
		opacity := req.ShadowOpacity
		if opacity <= 0 {
			opacity = 0.22
		}
		if opacity > 1 {
			opacity /= 100
		}
		drawSoftShadow(canvas, px, py, innerW, innerH, radius, shadow, opacity)
	}

	picture := image.NewNRGBA(image.Rect(0, 0, innerW, innerH))
	if chromeH > 0 {
		drawWindowChrome(picture, innerW, chromeH, winStyle, req.WindowTitle)
	}
	draw.Draw(picture, image.Rect(0, chromeH, innerW, innerH), img, b.Min, draw.Src)
	if radius > 0 {
		picture = roundedNRGBA(picture, radius)
	}
	draw.Draw(canvas, image.Rect(px, py, px+innerW, py+innerH), picture, image.Point{}, draw.Over)

	if border > 0 {
		col := markColor(req.BorderColor)
		if strings.TrimSpace(req.BorderColor) == "" {
			col = color.NRGBA{R: 229, G: 231, B: 235, A: 255}
		}
		if radius > 0 {
			drawRoundedRectOutline(canvas, px, py, px+innerW, py+innerH, float64(radius), float64(border), col)
		} else {
			drawRectOutline(canvas, px, py, px+innerW, py+innerH, float64(border), col)
		}
	}
	return canvas, nil
}

func drawWindowChrome(dst *image.NRGBA, w, h int, style, title string) {
	dark := style == "macos_dark"
	bg := color.NRGBA{R: 245, G: 245, B: 247, A: 255}
	div := color.NRGBA{R: 226, G: 228, B: 232, A: 255}
	txtCol := color.NRGBA{R: 96, G: 102, B: 112, A: 255}
	if dark {
		bg = color.NRGBA{R: 42, G: 43, B: 48, A: 255}
		div = color.NRGBA{R: 62, G: 64, B: 70, A: 255}
		txtCol = color.NRGBA{R: 186, G: 190, B: 198, A: 255}
	}
	fillRect(dst, 0, 0, float64(w), float64(h), bg)
	fillRect(dst, 0, float64(h-1), float64(w), float64(h), div)

	// macOS traffic-light buttons
	dotR := max(4.5, float64(h)*0.16)
	cy := float64(h) / 2
	dots := []color.NRGBA{
		{255, 95, 86, 255},
		{255, 189, 46, 255},
		{39, 201, 63, 255},
	}
	startX := float64(h) * 0.55
	gap := dotR * 3.1
	for i, c := range dots {
		cx := startX + float64(i)*gap
		fillEllipse(dst, cx-dotR, cy-dotR, cx+dotR, cy+dotR, c)
	}

	if style == "browser" && w > 240 {
		pillW := min(float64(w)*0.48, 360)
		pillH := float64(h) * 0.58
		pillX := (float64(w) - pillW) / 2
		pillY := (float64(h) - pillH) / 2
		pill := image.NewNRGBA(image.Rect(0, 0, int(pillW), int(pillH)))
		fillRect(pill, 0, 0, pillW, pillH, color.NRGBA{255, 255, 255, 255})
		maskRoundedCorners(pill, pillH/2, color.NRGBA{})
		drawRoundedRectOutline(pill, 0, 0, int(pillW), int(pillH), pillH/2, 1, div)
		draw.Draw(dst, image.Rect(int(pillX), int(pillY), int(pillX)+int(pillW), int(pillY)+int(pillH)), pill, image.Point{}, draw.Over)
		if strings.TrimSpace(title) == "" {
			title = "imageflow.app"
		}
	}
	if t := strings.TrimSpace(title); t != "" {
		fontSize := max(11, int(float64(h)*0.36+0.5))
		fontMu.Lock()
		face, ferr := FontFace("", fontSize, 72, false)
		var tw float32
		if ferr == nil {
			tw = measureLocked(t, face)
		}
		fontMu.Unlock()
		if ferr == nil && tw > 0 {
			tx := (float32(w) - tw) / 2
			ty := float32(h)*0.5 + float32(fontSize)*0.36
			_, _ = DrawText(dst, t, tx, ty, TextOptions{
				Size:  fontSize,
				Color: txtCol,
			})
		}
	}
}

// drawRoundedRectOutline renders a smooth SDF stroke along a rounded rectangle.
func drawRoundedRectOutline(dst *image.NRGBA, x1, y1, x2, y2 int, radius, width float64, col color.NRGBA) {
	if width <= 0 || x2 <= x1 || y2 <= y1 {
		return
	}
	rw, rh := float64(x2-x1), float64(y2-y1)
	r := math.Min(radius, math.Min(rw, rh)/2)
	halfW := rw / 2
	halfH := rh / 2
	cx := float64(x1) + halfW
	cy := float64(y1) + halfH
	bx := halfW - r
	by := halfH - r
	halfStroke := width / 2

	b := dst.Bounds()
	pad := int(math.Ceil(halfStroke)) + 1
	minX := max(b.Min.X, x1-pad)
	maxX := min(b.Max.X, x2+pad)
	minY := max(b.Min.Y, y1-pad)
	maxY := min(b.Max.Y, y2+pad)

	for y := minY; y < maxY; y++ {
		dy := math.Abs(float64(y)+0.5-cy) - by
		qy := max(dy, 0)
		for x := minX; x < maxX; x++ {
			dx := math.Abs(float64(x)+0.5-cx) - bx
			qx := max(dx, 0)
			dist := math.Hypot(qx, qy) + min(max(dx, dy), 0) - r
			band := math.Abs(dist) - halfStroke
			if band < 0.75 {
				cov := clampF(0.75-band, 0, 1)
				if cov > 0 {
					blendPixel(dst, x, y, col, uint8(cov*255+0.5))
				}
			}
		}
	}
}

// paintFrameBackground fills the frame with a colour, a gradient or a picture.
func paintFrameBackground(canvas *image.NRGBA, req ScreenshotRequest) error {
	b := canvas.Bounds()
	if strings.TrimSpace(req.BackgroundImage) != "" {
		opened, err := codec.OpenSRGB(req.BackgroundImage)
		if err != nil {
			return fmt.Errorf("背景图读取失败：%w", err)
		}
		filled := imaging.Fill(opened.Image, b.Dx(), b.Dy(), imaging.Center, imaging.Lanczos)
		draw.Draw(canvas, b, filled, filled.Bounds().Min, draw.Src)
		return nil
	}
	from := markColor(req.Background)
	if strings.TrimSpace(req.Background) == "" {
		from = color.NRGBA{R: 245, G: 245, B: 247, A: 255}
	}
	if strings.TrimSpace(req.BackgroundTo) == "" {
		draw.Draw(canvas, b, &image.Uniform{from}, image.Point{}, draw.Src)
		return nil
	}
	to := markColor(req.BackgroundTo)
	fillLinearGradient(canvas, from, to, req.GradientAngle)
	return nil
}

func fillLinearGradient(canvas *image.NRGBA, from, to color.NRGBA, angle float64) {
	b := canvas.Bounds()
	w, h := b.Dx(), b.Dy()
	rad := angle * math.Pi / 180
	dx, dy := math.Cos(rad), math.Sin(rad)
	projMax := math.Abs(float64(w)*dx) + math.Abs(float64(h)*dy)
	if projMax == 0 {
		draw.Draw(canvas, b, &image.Uniform{from}, image.Point{}, draw.Src)
		return
	}
	invMax := 1 / projMax
	dr, dg, db, da := float64(to.R)-float64(from.R), float64(to.G)-float64(from.G), float64(to.B)-float64(from.B), float64(to.A)-float64(from.A)
	fr, fg, fb, fa := float64(from.R), float64(from.G), float64(from.B), float64(from.A)
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row := canvas.Pix[y*canvas.Stride:]
			base := float64(y) * dy
			for x := 0; x < w; x++ {
				proj := float64(x)*dx + base
				if proj < 0 {
					proj += projMax
				}
				t := clampF(proj*invMax, 0, 1)
				o := x * 4
				row[o+0] = clampTo8(fr + dr*t)
				row[o+1] = clampTo8(fg + dg*t)
				row[o+2] = clampTo8(fb + db*t)
				row[o+3] = clampTo8(fa + da*t)
			}
		}
	})
}

func drawSoftShadow(canvas *image.NRGBA, x, y, w, h, radius, distance int, opacity float64) {
	if w <= 0 || h <= 0 || opacity <= 0 {
		return
	}
	mask := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 3; i < len(mask.Pix); i += 4 {
		mask.Pix[i] = 255
	}
	if radius > 0 {
		maskRoundedCorners(mask, float64(min(radius, min(w, h)/2)), color.NRGBA{})
	}
	alpha := make([]uint8, w*h)
	for i := 0; i < w*h; i++ {
		alpha[i] = mask.Pix[i*4+3]
	}
	drawAlphaShadow(canvas, alpha, w, h, x, y+distance/2, max(2, distance), opacity)
}

func roundedNRGBA(src *image.NRGBA, radius int) *image.NRGBA {
	if src == nil || radius <= 0 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	maskRoundedCorners(src, float64(clamp(radius, 0, min(w, h)/2)), color.NRGBA{})
	return src
}

func roundCanvas(canvas *image.NRGBA, radius int) {
	if canvas == nil || radius <= 0 {
		return
	}
	w, h := canvas.Bounds().Dx(), canvas.Bounds().Dy()
	maskRoundedCorners(canvas, float64(clamp(radius, 0, min(w, h)/2)), color.NRGBA{})
}

// Screenshot renders and writes the decorated screenshot.
func Screenshot(req ScreenshotRequest) Result {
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
	opened, err := codec.OpenSRGBContext(ctx, req.InputPath)
	if err != nil {
		if contextDone(ctx) {
			return cancelResult()
		}
		return Fail("READ_FAILED", err.Error())
	}
	if contextDone(ctx) {
		return cancelResult()
	}
	req.Context = ctx
	out, err := RenderScreenshot(opened.Image, req)
	if err != nil {
		if contextDone(ctx) {
			return cancelResult()
		}
		return Fail("SCREENSHOT_FAILED", err.Error())
	}
	if contextDone(ctx) {
		return cancelResult()
	}
	quality := req.Quality
	if quality <= 0 {
		quality = 95
	}
	if err := codec.SaveContext(ctx, out, req.OutputPath, codec.SaveOptions{Quality: quality, SRGB: true}); err != nil {
		if contextDone(ctx) {
			return cancelResult()
		}
		return Fail("WRITE_FAILED", err.Error())
	}
	res := OK()
	res.OutputPath = req.OutputPath
	res.Width = out.Bounds().Dx()
	res.Height = out.Bounds().Dy()
	return res
}
