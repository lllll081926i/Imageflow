package cutout

import (
	"context"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"sync"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/onnxrt"
)

// Error 是一次抠图失败，Code 供界面给出可行动提示。
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

// 错误码。与 onnxrt 的分类保持同名，界面只需一套映射。
const (
	CodeEngineMissing   = "ENGINE_MISSING"
	CodeEngineFailed    = "ENGINE_FAILED"
	CodeModelMissing    = "MODEL_MISSING"
	CodeModelInvalid    = "MODEL_INVALID"
	CodeVersionMismatch = "VERSION_MISMATCH"
	CodeInputFailed     = "INPUT_FAILED"
	CodeOutputFailed    = "OUTPUT_FAILED"
	CodeCancelled       = "CANCELLED"
	CodeBadRequest      = "BAD_REQUEST"
	CodeMemoryLow       = "MEMORY_LOW"
)

func newError(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// Engine 持有一个模型会话和本次加载的资源配置。桌面预览和批处理共用一个会话。
type Engine struct {
	spec    Spec
	session *onnxrt.Session
	cpu     onnxrt.CPUOptions

	mu     sync.Mutex
	closed bool
}

// Open 加载模型并返回引擎。
//
// modelPath 是模型文件；libraryPath 是 onnxruntime 动态库。两者都由「一键下载」
// 安装到模型目录，缺失时返回可读的错误码而不是 panic。
func Open(libraryPath, modelPath string, spec Spec) (*Engine, error) {
	if err := spec.runnable(); err != nil {
		return nil, newError(CodeModelInvalid, "%s", err.Error())
	}
	if _, err := os.Stat(libraryPath); err != nil {
		return nil, newError(CodeEngineMissing, "未找到 ONNX Runtime 动态库：%s", filepath.Base(libraryPath))
	}
	if info, err := os.Stat(modelPath); err != nil {
		return nil, newError(CodeModelMissing, "未找到模型文件：%s", filepath.Base(modelPath))
	} else if info.Size() != spec.Size {
		return nil, newError(CodeModelInvalid,
			"模型文件大小为 %d 字节，规格要求 %d 字节，请重新下载", info.Size(), spec.Size)
	}
	if err := verifyModelFile(modelPath, spec); err != nil {
		return nil, err
	}
	runtime_, err := onnxrt.Load(libraryPath)
	if err != nil {
		return nil, translate(err)
	}
	available, known := availableMemory()
	cpu := sessionOptions(spec, cpuLimit(), available, known)
	if err := checkMemory(spec, cpu, available, known, false); err != nil {
		return nil, err
	}
	session, err := runtime_.OpenCPUSession(modelPath, cpu)
	if err != nil {
		return nil, translate(err)
	}
	return &Engine{spec: spec, session: session, cpu: cpu}, nil
}

// Close 释放会话。重复调用是安全的。
func (e *Engine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	e.closed = true
	if e.session != nil {
		e.session.Close()
	}
}

// Spec 返回该引擎使用的规格。
func (e *Engine) Spec() Spec { return e.spec }

// Result 是一次抠图的产物。
type Result struct {
	// Image 是带 Alpha 的结果图，尺寸与原图一致。
	Image *image.NRGBA
	// Side 是模型输入边长，调试与日志用。
	Side int
	// Coverage 是主体占画面的比例，0–1。
	Coverage float64
}

func (e *Engine) infer(ctx context.Context, source image.Image) ([]uint8, error) {
	if err := ctx.Err(); err != nil {
		return nil, newError(CodeCancelled, "已取消")
	}
	e.mu.Lock()
	closed := e.closed
	e.mu.Unlock()
	if closed {
		return nil, newError(CodeEngineFailed, "引擎已释放")
	}
	bounds := source.Bounds()
	if err := checkInputSize(bounds.Dx(), bounds.Dy()); err != nil {
		return nil, err
	}
	available, known := availableMemory()
	if err := checkMemory(e.spec, e.cpu, available, known, true); err != nil {
		return nil, err
	}
	side := e.spec.Side
	var mask []uint8
	err := e.session.RunWithBuffers(ctx, []int64{1, 3, int64(side), int64(side)}, 3*side*side,
		func(input []float32) error {
			prepareInto(source, e.spec, side, input)
			return nil
		}, func(output []float32, _ []int64) error {
			var err error
			mask, err = maskFromOutput(e.spec, output, side)
			return err
		})
	if _, ok := err.(*OutputError); ok {
		return nil, newError(CodeOutputFailed, "%s", err.Error())
	}
	if err != nil {
		return nil, translate(err)
	}
	if ctx.Err() != nil {
		return nil, newError(CodeCancelled, "已取消")
	}
	return mask, nil
}

// Process 对一张已解码的图执行抠图。
func (e *Engine) Process(ctx context.Context, source image.Image, options Options) (*Result, error) {
	mask, err := e.infer(ctx, source)
	if err != nil {
		return nil, err
	}
	return applyResult(source, mask, e.spec.Side, options), nil
}

// ProcessFile 解码一张图、执行抠图并写成透明 PNG。
//
// 输出始终是 PNG：抠图结果必须有 Alpha，JPEG 无法承载。写盘走 codec.Save，它内部
// 用原子写，失败或取消不会留下半个文件，也不会覆盖已存在的目标。
func (e *Engine) ProcessFile(ctx context.Context, inputPath, outputPath string, options Options) (*Result, error) {
	opened, err := codec.Open(inputPath)
	if err != nil {
		return nil, newError(CodeInputFailed, "读取图片失败：%v", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, newError(CodeCancelled, "已取消")
	}
	result, err := e.Process(ctx, opened.Image, options)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, newError(CodeCancelled, "已取消")
	}
	if err := codec.SaveContext(ctx, result.Image, outputPath, codec.SaveOptions{Quality: 100}); err != nil {
		return nil, newError(CodeOutputFailed, "写入结果失败：%v", err)
	}
	return result, nil
}

// translate 把 onnxrt 的错误翻译成本包的错误码。
//
// 分类必须准确：界面按码决定提示（"去下载组件"还是"换一张图"），把形状不符
// 统一报成引擎失败会让用户去重装动态库。
func translate(err error) error {
	if typed, ok := err.(*onnxrt.Error); ok {
		switch typed.Code {
		case onnxrt.CodeVersionMismatch:
			return newError(CodeVersionMismatch, "%s", typed.Message)
		case onnxrt.CodeModelFailed:
			return newError(CodeModelInvalid, "%s", typed.Message)
		case onnxrt.CodeLoadFailed:
			return newError(CodeEngineFailed, "%s", typed.Message)
		case onnxrt.CodeShapeMismatch:
			return newError(CodeInputFailed, "%s", typed.Message)
		case onnxrt.CodeClosed:
			return newError(CodeEngineFailed, "推理组件已释放，请重新选择图片")
		case onnxrt.CodeCancelled:
			return newError(CodeCancelled, "已取消")
		}
		return newError(CodeEngineFailed, "%s", typed.Message)
	}
	return newError(CodeEngineFailed, "%s", err.Error())
}
