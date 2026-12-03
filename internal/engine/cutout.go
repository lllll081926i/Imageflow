package engine

// cutout.go 是「智能抠图」页的引擎入口。
//
// 它只做三件事：把界面参数翻译成 cutout 包的请求、调用推理、把结果装进统一的
// Result 信封。其余（预处理、后处理、写盘原子性）都在 internal/cutout 里。

import (
	"context"
	"image"
	"os"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/cutout"
)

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
	// Preview 为真时不写盘。
	Preview bool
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
		opened, openErr := codec.Open(request.InputPath)
		if openErr != nil {
			return Fail("INPUT_FAILED", "读取图片失败："+openErr.Error())
		}
		result, processErr := cutout.ProcessShared(ctx, request.LibraryPath, request.ModelPath, spec, opened.Image, options)
		if processErr != nil {
			return cutoutFailure(processErr)
		}
		return Result{Success: true, Width: result.Image.Bounds().Dx(), Height: result.Image.Bounds().Dy(),
			Message: cutoutMessage(result.Coverage)}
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
	opened, err := codec.Open(request.InputPath)
	if err != nil {
		return nil, 0, cutoutError("INPUT_FAILED", "读取图片失败："+err.Error())
	}
	result, err := cutout.ProcessShared(ctx, request.LibraryPath, request.ModelPath, spec, opened.Image, cutout.Options{
		Feather: request.Feather, Despill: request.Despill, Threshold: request.Threshold,
	})
	if err != nil {
		return nil, 0, err
	}
	return result.Image, result.Coverage, nil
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

