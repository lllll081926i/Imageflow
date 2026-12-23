package engine

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/disintegration/imaging"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/output"
)

// WatermarkRequest is the watermark tool payload.
type WatermarkRequest struct {
	InputPath  string `json:"input_path"`
	OutputPath string `json:"output_path"`
	Text       string `json:"text"`
	FontName   string `json:"font_name"`
	SizeMode   string `json:"size_mode"`
	FontSize   int    `json:"font_size"`
	Color      string `json:"color"`
	Opacity    int    `json:"opacity"`
	Rotation   int    `json:"rotation"`
	Position   string `json:"position"`
	Margin     int    `json:"margin"`
	Tiled      bool   `json:"tiled"`
	TileGapX   int    `json:"tile_gap_x"`
	TileGapY   int    `json:"tile_gap_y"`
	StrokeWide int    `json:"stroke_width"`
	StrokeColr string `json:"stroke_color"`
	Shadow     bool   `json:"shadow"`
	Bold       bool   `json:"bold,omitempty"`
	Align      string `json:"align,omitempty"` // "left", "center", "right"
	// LogoPath stamps an image/SVG logo instead of (or alongside) text when non-empty.
	LogoPath     string  `json:"logo_path,omitempty"`
	LogoScalePct float64 `json:"logo_scale_pct,omitempty"` // percentage of base image width (default 18%)
	BatchIndex   int     `json:"batch_index,omitempty"`
	Quality      int     `json:"quality"`
	OutputForm   string  `json:"output_format"`
	// Context cancels a job in flight; nil means no cancellation.
	Context context.Context `json:"-"`
}

var watermarkPositions = map[string]bool{
	"tl": true, "tc": true, "tr": true,
	"cl": true, "c": true, "cr": true,
	"bl": true, "bc": true, "br": true,
}

// Watermark stamps a text or image/SVG logo watermark onto one image.
func Watermark(req WatermarkRequest) Result {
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
	if strings.TrimSpace(req.Text) == "" && strings.TrimSpace(req.LogoPath) == "" {
		return Fail("WM_NO_TEXT", "水印内容为空")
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
	req.Text = expandWatermarkTokens(req.Text, req.InputPath, opened.Width, opened.Height, req.BatchIndex)
	layer, result := renderWatermarkImage(opened.Image, req)
	if !result.Success {
		return result
	}
	if contextDone(ctx) {
		return cancelResult()
	}
	format := normalizeFormat(req.OutputForm)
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
	if err := codec.SaveContext(ctx, layer, target, codec.SaveOptions{Quality: quality, MetadataSource: req.InputPath}); err != nil {
		if contextDone(ctx) {
			return cancelResult()
		}
		return Fail("WRITE_FAILED", err.Error())
	}
	out := OK()
	out.OutputPath = target
	out.Width = layer.Bounds().Dx()
	out.Height = layer.Bounds().Dy()
	return withSizes(out, req.InputPath, target)
}

func RenderWatermarkImage(base image.Image, req WatermarkRequest) (image.Image, error) {
	img, result := renderWatermarkImage(base, req)
	if !result.Success {
		return nil, errors.New(result.Error)
	}
	return img, nil
}

// WatermarkPreviewText 使用原图元数据展开预览中的动态字段。
func WatermarkPreviewText(req WatermarkRequest, width, height int) string {
	return expandWatermarkTokens(req.Text, req.InputPath, width, height, req.BatchIndex)
}

func expandWatermarkTokens(text, inputPath string, w, h, idx int) string {
	if !strings.Contains(text, "{") {
		return text
	}
	now := time.Now()
	base := strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath))
	seq := idx
	if seq <= 0 {
		seq = 1
	}
	return strings.NewReplacer(
		"{filename}", base,
		"{date}", now.Format("2006-01-02"),
		"{time}", now.Format("15:04:05"),
		"{dims}", fmt.Sprintf("%dx%d", w, h),
		"{index}", fmt.Sprintf("%d", seq),
	).Replace(text)
}

func renderWatermarkImage(base image.Image, req WatermarkRequest) (image.Image, Result) {
	text := strings.TrimSpace(req.Text)
	logoPath := strings.TrimSpace(req.LogoPath)
	if text == "" && logoPath == "" {
		return nil, Fail("WM_NO_TEXT", "水印内容为空")
	}
	position := strings.ToLower(strings.TrimSpace(req.Position))
	if !watermarkPositions[position] {
		position = "br"
	}

	if base == nil {
		return nil, Fail("BAD_INPUT", "缺少水印底图")
	}
	b := base.Bounds()
	if err := output.CheckImage(base); err != nil {
		return nil, Fail("OUTPUT_TOO_LARGE", err.Error())
	}

	opacity := req.Opacity
	if opacity <= 0 {
		opacity = 60
	}
	opacity = clampInt(opacity, 1, 100)
	alpha := uint8(float64(opacity) / 100 * 255)

	layer := image.NewNRGBA(b)
	draw.Draw(layer, b, base, b.Min, draw.Src)

	size := req.FontSize
	if size <= 0 {
		size = 32
	}
	if strings.EqualFold(req.SizeMode, "percent") {
		size = max(8, int(float64(b.Dx())*float64(req.FontSize)/100))
	}
	size = clampInt(size, 6, 512)

	margin := req.Margin
	if margin < 0 {
		margin = size / 2
	}

	var stamp *image.NRGBA
	if logoPath != "" {
		openedLogo, err := codec.OpenSRGB(logoPath)
		if err != nil {
			return nil, Fail("WM_LOGO_FAILED", "Logo 图片读取失败: "+err.Error())
		}
		pct := req.LogoScalePct
		if pct <= 0 {
			pct = 18
		}
		pct = clampF(pct, 2, 90)
		targetW := max(8, int(float64(b.Dx())*pct/100.0+0.5))
		lb := openedLogo.Image.Bounds()
		targetH := max(8, int(float64(lb.Dy())*float64(targetW)/float64(max(1, lb.Dx()))+0.5))
		if err := output.CheckSize(targetW, targetH); err != nil {
			return nil, Fail("OUTPUT_TOO_LARGE", err.Error())
		}
		resizedLogo := imaging.Resize(openedLogo.Image, targetW, targetH, imaging.Lanczos)
		stamp = applyOpacity(resizedLogo, float64(opacity)/100.0)
	} else {
		style := TextOptions{
			Family: req.FontName,
			Size:   size,
			Bold:   req.Bold,
			Color:  hexToColor(req.Color, alpha),
			Stroke: clampInt(req.StrokeWide, 0, 20),
			StrokeCol: color.NRGBA{
				R: hexToColor(req.StrokeColr, 255).R,
				G: hexToColor(req.StrokeColr, 255).G,
				B: hexToColor(req.StrokeColr, 255).B,
				A: uint8(math.Min(255, float64(alpha)+60)),
			},
			Shadow:    req.Shadow,
			ShadowCol: color.NRGBA{R: 0, G: 0, B: 0, A: uint8(math.Min(160, float64(alpha)))},
		}

		lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
		face, ferr := FontFace(req.FontName, size, 72, req.Bold)
		if ferr != nil {
			return nil, Fail("FONT_FAILED", ferr.Error())
		}
		lineHeight := MeasureHeight(face) * 1.15
		lineW := make([]float32, len(lines))
		blockW := float32(0)
		for i, line := range lines {
			w := MeasureText(line, face)
			lineW[i] = w
			if w > blockW {
				blockW = w
			}
		}
		blockH := lineHeight * float32(len(lines))
		if err := output.CheckSize(int(blockW)+style.Stroke*4+8, int(blockH)+style.Stroke*4+8); err != nil {
			return nil, Fail("OUTPUT_TOO_LARGE", err.Error())
		}
		stamp = image.NewNRGBA(image.Rect(0, 0, int(blockW)+style.Stroke*4+8, int(blockH)+style.Stroke*4+8))
		align := strings.ToLower(strings.TrimSpace(req.Align))
		for i, line := range lines {
			x := float32(style.Stroke*2 + 4)
			if align == "center" {
				x += (blockW - lineW[i]) / 2
			} else if align == "right" {
				x += blockW - lineW[i]
			}
			y := float32(style.Stroke*2+4) + float32(i)*lineHeight + float32(size)
			if _, err := DrawText(stamp, line, x, y, style); err != nil {
				return nil, Fail("FONT_FAILED", err.Error())
			}
		}
	}

	rotation := float64(clampInt(req.Rotation, -180, 180))
	if rotation != 0 {
		stamp = imaging.Rotate(stamp, rotation, color.NRGBA{})
	}

	if req.Tiled {
		gapX := req.TileGapX
		if gapX <= 0 {
			gapX = int(stamp.Bounds().Dx()) + size
		}
		gapY := req.TileGapY
		if gapY <= 0 {
			gapY = int(stamp.Bounds().Dy()) + size
		}
		tileStamp(layer, stamp, max(16, gapX), max(16, gapY))
	} else {
		x, y := anchorPos(position, b.Dx(), b.Dy(), stamp.Bounds().Dx(), stamp.Bounds().Dy(), margin)
		x += b.Min.X
		y += b.Min.Y
		draw.Draw(layer, image.Rect(x, y, x+stamp.Bounds().Dx(), y+stamp.Bounds().Dy()), stamp, image.Point{}, draw.Over)
	}

	return layer, OK()
}

// PaletteRequest extracts a colour palette from one image.
type PaletteRequest struct {
	InputPath    string          `json:"input_path"`
	OutputPath   string          `json:"output_path"`
	SwatchHeight int             `json:"swatch_height"`
	IncludeText  bool            `json:"include_hex_text"`
	OutputFormat string          `json:"output_format"`
	Colors       int             `json:"colors"`
	Context      context.Context `json:"-"`
}

// PaletteResult carries the extracted colours back to the UI.
type PaletteResult struct {
	ThemeColor string   `json:"theme_color"`
	Colors     []string `json:"colors"`
}
