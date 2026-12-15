package engine

// cutout.go 是「智能抠图」页的引擎入口。
//
// 它只做三件事：把界面参数翻译成 cutout 包的请求、调用推理、把结果装进统一的
// Result 信封。其余（预处理、后处理、写盘原子性）都在 internal/cutout 里。

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"os"
	"strings"

	"github.com/disintegration/imaging"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/cutout"
)

// CutoutStyleOptions configures pure-Go post-cutout styling (background, ID photo framing,
// auto-trim, sticker outline, and drop shadow) without re-running ONNX inference.
type CutoutStyleOptions struct {
	BackgroundMode string // "transparent", "solid", "gradient"
	BackgroundHex  string
	BackgroundTo   string
	IDPhotoPreset  string // "", "1inch" (295x413), "2inch" (413x579), "square" (800x800)
	AutoTrim       bool
	OutlineWidth   int
	OutlineHex     string
	Shadow         bool
	PrintSheet     bool // 排版为 6 寸冲印相纸（1800×1200 @ 300DPI，1寸 8张 / 2寸 4张）
}

// StyleCutoutImage applies background replacement, auto-trim, sticker outline, shadow, and ID framing.
func StyleCutoutImage(src image.Image, opts CutoutStyleOptions) *image.NRGBA {
	if src == nil {
		return nil
	}
	cur := asNRGBA(src)
	if opts.AutoTrim {
		cur = asNRGBA(AutoTrimImage(cur, 4))
	}
	if opts.OutlineWidth > 0 {
		outCol := colorOrDefault(opts.OutlineHex, color.NRGBA{255, 255, 255, 255})
		cur = addStickerOutline(cur, clamp(opts.OutlineWidth, 1, 24), outCol)
	}
	if opts.Shadow {
		b := cur.Bounds()
		w, h := b.Dx(), b.Dy()
		pad := clamp(max(w, h)/28, 12, 48)
		canvas := image.NewNRGBA(image.Rect(0, 0, w+pad*2, h+pad*2))
		mask := make([]uint8, w*h)
		for y := range h {
			row := cur.Pix[y*cur.Stride:]
			mr := mask[y*w:]
			for x := range w {
				mr[x] = row[x*4+3]
			}
		}
		drawAlphaShadow(canvas, mask, w, h, pad, pad+pad/4, max(4, pad/2), 0.30)
		draw.Draw(canvas, image.Rect(pad, pad, pad+w, pad+h), cur, b.Min, draw.Over)
		cur = canvas
	}

	// Optional ID-photo / e-commerce framing dimensions.
	var targetW, targetH int
	switch strings.ToLower(strings.TrimSpace(opts.IDPhotoPreset)) {
	case "1inch":
		targetW, targetH = 295, 413
	case "2inch":
		targetW, targetH = 413, 579
	case "square":
		targetW, targetH = 800, 800
	}
	if targetW > 0 && targetH > 0 {
		fitted := imaging.Fit(cur, targetW*90/100, targetH*92/100, imaging.Lanczos)
		fb := fitted.Bounds()
		framed := image.NewNRGBA(image.Rect(0, 0, targetW, targetH))
		ox := (targetW - fb.Dx()) / 2
		oy := targetH - fb.Dy() // align portrait shoulders flush to bottom
		if opts.IDPhotoPreset == "square" {
			oy = (targetH - fb.Dy()) / 2
		}
		draw.Draw(framed, image.Rect(ox, oy, ox+fb.Dx(), oy+fb.Dy()), fitted, fb.Min, draw.Over)
		cur = framed
	}

	mode := strings.ToLower(strings.TrimSpace(opts.BackgroundMode))
	if mode == "solid" || mode == "gradient" {
		b := cur.Bounds()
		bg := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		c1 := colorOrDefault(opts.BackgroundHex, color.NRGBA{255, 255, 255, 255})
		if mode == "gradient" {
			c2 := colorOrDefault(opts.BackgroundTo, color.NRGBA{67, 142, 219, 255})
			h := max(1, b.Dy()-1)
			for y := range b.Dy() {
				t := float64(y) / float64(h)
				row := bg.Pix[y*bg.Stride:]
				r := uint8(float64(c1.R)*(1-t) + float64(c2.R)*t + 0.5)
				g := uint8(float64(c1.G)*(1-t) + float64(c2.G)*t + 0.5)
				bl := uint8(float64(c1.B)*(1-t) + float64(c2.B)*t + 0.5)
				for x := range b.Dx() {
					o := x * 4
					row[o+0], row[o+1], row[o+2], row[o+3] = r, g, bl, 255
				}
			}
		} else {
			fillRect(bg, 0, 0, float64(b.Dx()), float64(b.Dy()), c1)
		}
		draw.Draw(bg, bg.Bounds(), cur, b.Min, draw.Over)
		cur = bg
	}
	if opts.PrintSheet {
		preset := strings.ToLower(strings.TrimSpace(opts.IDPhotoPreset))
		if preset == "1inch" || preset == "2inch" {
			return layoutIDPhotoSheet(cur, preset)
		}
	}
	return cur
}

// layoutIDPhotoSheet tiles 1-inch (2x4=8) or 2-inch (2x2=4) ID photos onto a standard 6-inch
// 300-DPI photo print canvas (1800x1200) with subtle light-gray cut guides.
func layoutIDPhotoSheet(photo *image.NRGBA, preset string) *image.NRGBA {
	const sheetW, sheetH = 1800, 1200
	sheet := image.NewNRGBA(image.Rect(0, 0, sheetW, sheetH))
	fillRect(sheet, 0, 0, sheetW, sheetH, color.NRGBA{255, 255, 255, 255})
	cols, rows := 4, 2
	if preset == "2inch" {
		cols, rows = 2, 2
	}
	pw, ph := photo.Bounds().Dx(), photo.Bounds().Dy()
	gap := 36
	totalW := cols*pw + (cols-1)*gap
	totalH := rows*ph + (rows-1)*gap
	startX := (sheetW - totalW) / 2
	startY := (sheetH - totalH) / 2
	guide := color.NRGBA{210, 214, 220, 255}
	for r := range rows {
		for c := range cols {
			x := startX + c*(pw+gap)
			y := startY + r*(ph+gap)
			draw.Draw(sheet, image.Rect(x, y, x+pw, y+ph), photo, photo.Bounds().Min, draw.Src)
			// Subtle 1px crop outline around each photo.
			fillRect(sheet, float64(x-1), float64(y-1), float64(x+pw+1), float64(y), guide)
			fillRect(sheet, float64(x-1), float64(y+ph), float64(x+pw+1), float64(y+ph+1), guide)
			fillRect(sheet, float64(x-1), float64(y), float64(x), float64(y+ph), guide)
			fillRect(sheet, float64(x+pw), float64(y), float64(x+pw+1), float64(y+ph), guide)
		}
	}
	return sheet
}

// CutoutRequest 是一次抠图请求。
type CutoutRequest struct {
	InputPath  string
	OutputPath string
	// LibraryPath 是 onnxruntime 动态库。
	LibraryPath string
	// ModelPath 是模型文件。
	ModelPath string
	// ModelName 是注册表里的稳定标识，决定预处理与后处理方式。
	ModelName string
	// Feather 是边缘羽化半径（原图像素）。
	Feather float64
	// Despill 是去色溢出强度 0–100。
	Despill float64
	// Threshold 是蒙版二值化分界，0 表示保留软边。
	Threshold int
	// Style 配置纯 Go 换底、证件照尺寸、自动裁边、贴纸白边与投影（可选）。
	Style CutoutStyleOptions
	// Preview 为真时不写盘。
	Preview bool
}

func (s CutoutStyleOptions) active() bool {
	return s.AutoTrim || s.OutlineWidth > 0 || s.Shadow || s.IDPhotoPreset != "" ||
		s.BackgroundMode == "solid" || s.BackgroundMode == "gradient" || s.PrintSheet
}

// Cutout 执行一次抠图，输出透明 PNG。
func Cutout(request CutoutRequest) Result { return CutoutContext(context.Background(), request) }

// CutoutContext 是可取消版本。
func CutoutContext(ctx context.Context, request CutoutRequest) Result {
	spec, ok := cutout.Find(request.ModelName)
	if !ok {
		return Fail("BAD_REQUEST", "未知抠图模型："+request.ModelName)
	}
	if request.InputPath == "" {
		return Fail("BAD_REQUEST", "缺少输入图片")
	}
	if !request.Preview && request.OutputPath == "" {
		return Fail("BAD_REQUEST", "缺少输出路径")
	}
	options := cutout.Options{
		Feather:   request.Feather,
		Despill:   request.Despill,
		Threshold: request.Threshold,
	}
	if request.Preview {
		result, processErr := cutout.PreviewFileShared(ctx, request.LibraryPath, request.ModelPath, spec, request.InputPath, options)
		if processErr != nil {
			return cutoutFailure(processErr)
		}
		return Result{Success: true, Width: result.Image.Bounds().Dx(), Height: result.Image.Bounds().Dy(),
			Message: cutoutMessage(result.Coverage)}
	}
	if request.Style.active() {
		opened, oerr := codec.OpenSRGB(request.InputPath)
		if oerr != nil {
			return Fail("READ_FAILED", oerr.Error())
		}
		result, err := cutout.ProcessShared(ctx, request.LibraryPath, request.ModelPath, spec, opened.Image, options)
		if err != nil {
			return cutoutFailure(err)
		}
		styled := StyleCutoutImage(result.Image, request.Style)
		if err := codec.Save(styled, request.OutputPath, codec.SaveOptions{Quality: 95, SRGB: true}); err != nil {
			return Fail("WRITE_FAILED", err.Error())
		}
		info, statErr := os.Stat(request.OutputPath)
		if statErr != nil {
			return Fail("OUTPUT_FAILED", "结果文件未生成："+statErr.Error())
		}
		return Result{
			Success:    true,
			OutputPath: request.OutputPath,
			Width:      styled.Bounds().Dx(),
			Height:     styled.Bounds().Dy(),
			OutputSize: info.Size(),
			Message:    cutoutMessage(result.Coverage),
		}
	}
	result, err := cutout.ProcessFileShared(ctx, request.LibraryPath, request.ModelPath, spec, request.InputPath, request.OutputPath, options)
	if err != nil {
		return cutoutFailure(err)
	}
	info, statErr := os.Stat(request.OutputPath)
	if statErr != nil {
		return Fail("OUTPUT_FAILED", "结果文件未生成："+statErr.Error())
	}
	return Result{
		Success:    true,
		OutputPath: request.OutputPath,
		Width:      result.Image.Bounds().Dx(),
		Height:     result.Image.Bounds().Dy(),
		OutputSize: info.Size(),
		Message:    cutoutMessage(result.Coverage),
	}
}

// CutoutPreview 只做推理，不写盘，供界面画布使用。
func CutoutPreview(ctx context.Context, request CutoutRequest) (image.Image, float64, error) {
	request.Preview = true
	spec, ok := cutout.Find(request.ModelName)
	if !ok {
		return nil, 0, cutoutError("BAD_REQUEST", "未知抠图模型："+request.ModelName)
	}
	result, err := cutout.PreviewFileShared(ctx, request.LibraryPath, request.ModelPath, spec, request.InputPath, cutout.Options{
		Feather: request.Feather, Despill: request.Despill, Threshold: request.Threshold,
	})
	if err != nil {
		return nil, 0, err
	}
	img := result.Image
	if request.Style.active() {
		img = StyleCutoutImage(img, request.Style)
	}
	return img, result.Coverage, nil
}

// cutoutFailure 把 cutout 包的分类错误翻译成引擎信封。
func cutoutFailure(err error) Result {
	if typed, ok := err.(*cutout.Error); ok {
		return Fail(typed.Code, typed.Message)
	}
	return Fail("ENGINE_FAILED", err.Error())
}

// cutoutError 构造一个带码的普通错误，供预览路径使用。
func cutoutError(code, message string) error { return &cutout.Error{Code: code, Message: message} }

// cutoutMessage 是写进结果行的简短说明。
//
// 覆盖率极端时明确提示：全透明或全不透明的输出通常是「模型没认出主体」，让用户
// 换一个模型或换一张图，比让他自己去猜要快得多。
func cutoutMessage(coverage float64) string {
	switch {
	case coverage < 0.01:
		return "主体占比接近 0，模型可能未识别到主体"
	case coverage > 0.98:
		return "整张图几乎都被保留，模型可能未分离出背景"
	default:
		return ""
	}
}

