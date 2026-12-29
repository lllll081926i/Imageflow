package cutout

import (
	"context"
	"image"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/onnxrt"
)

// 预览和批处理共用一条可取消的队列。整个进程只保留一个共享会话，
// 切换模型时先释放旧会话，避免两个大模型的峰值叠加。
var (
	inferenceSlot = make(chan struct{}, 1)
	sharedMu      sync.Mutex
	sharedKey     string
	sharedEngine  *Engine
)

func beginInference(ctx context.Context) error {
	select {
	case inferenceSlot <- struct{}{}:
		if ctx.Err() == nil {
			return nil
		}
		endInference()
	case <-ctx.Done():
	}
	return newError(CodeCancelled, "已取消")
}

func endInference() { <-inferenceSlot }

// cacheKey 把库路径与模型路径拼成缓存键。
func cacheKey(libraryPath, modelPath string) string {
	return libraryPath + "\x00" + modelPath
}

// acquireShared 仅在持有推理名额时调用。模型文件更新后重新加载。
func acquireShared(libraryPath, modelPath string, spec Spec) (*Engine, error) {
	stamp := fileStamp(libraryPath) + "/" + fileStamp(modelPath)
	key := cacheKey(libraryPath, modelPath) + "\x00" + spec.Name + "\x00" + spec.SHA256 + "\x00" + stamp
	sharedMu.Lock()
	current, currentKey := sharedEngine, sharedKey
	sharedMu.Unlock()
	if current != nil && currentKey == key && current.spec == spec && current.cpu.Threads <= threadBudget(cpuLimit()) {
		// 批处理中其他程序可能占用内存。高峰配置放不下时释放会话，按新余量重选。
		if current.cpu.DisablePattern {
			return current, nil
		}
		available, known := availableMemory()
		if checkMemory(spec, current.cpu, available, known, true) == nil {
			return current, nil
		}
	}
	closeIdleEngine()
	engine, err := Open(libraryPath, modelPath, spec)
	if err != nil {
		return nil, err
	}
	sharedMu.Lock()
	sharedEngine, sharedKey = engine, key
	sharedMu.Unlock()
	return engine, nil
}

// closeIdleEngine 释放会话时不占用设置页读取模型列表所需的锁。
func closeIdleEngine() {
	sharedMu.Lock()
	old := sharedEngine
	sharedEngine, sharedKey = nil, ""
	sharedMu.Unlock()
	if old != nil {
		old.Close()
	}
}

// fileStamp 返回一个文件的修改时间与大小，作为缓存失效的依据。读不到时返回空串，
// 让 Open 自己去报错。
func fileStamp(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return strconv.FormatInt(info.ModTime().UnixNano(), 10) + ":" + strconv.FormatInt(info.Size(), 10)
}

// CloseShared 在退出时等待正在运行的任务，超时则由系统回收会话。
func CloseShared() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if beginInference(ctx) != nil {
		return
	}
	defer endInference()
	ClearPreviewCache()
	closeIdleEngine()
	onnxrt.Release()
}

// SharedModels 返回当前已加载到内存的模型名，供设置页的缓存统计使用。
func SharedModels() []string {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	if sharedEngine == nil {
		return nil
	}
	return []string{sharedEngine.spec.Name}
}

// previewMaskCache 缓存最近一次预览的解码原图与模型原始蒙版，避免拖动羽化/去白边/阈值滑块时重解图和重跑 ONNX 推理。
type previewMaskCache struct {
	mu         sync.Mutex
	inputPath  string
	inputStamp string
	modelKey   string
	source     image.Image
	mask       []uint8
	side       int
	spec       Spec
}

var lastPreviewMask previewMaskCache

// ClearPreviewCache 释放缓存的抠图预览源图与蒙版，避免离开工具后常驻大图像内存。
func ClearPreviewCache() {
	lastPreviewMask.mu.Lock()
	lastPreviewMask.inputPath = ""
	lastPreviewMask.inputStamp = ""
	lastPreviewMask.modelKey = ""
	lastPreviewMask.source = nil
	lastPreviewMask.mask = nil
	lastPreviewMask.side = 0
	lastPreviewMask.mu.Unlock()
}

// PreviewFileShared 预览或滑块微调时复用最近一次推理蒙版与解码原图，仅重跑轻量化后处理。
func PreviewFileShared(ctx context.Context, libraryPath, modelPath string, spec Spec, inputPath string, options Options) (*Result, error) {
	return fileShared(ctx, libraryPath, modelPath, spec, inputPath, options, true)
}

// ExportFileShared 优先读预览缓存，批处理中的其他图片不挤掉当前选中图片。
func ExportFileShared(ctx context.Context, libraryPath, modelPath string, spec Spec, inputPath string, options Options) (*Result, error) {
	return fileShared(ctx, libraryPath, modelPath, spec, inputPath, options, false)
}

func fileShared(ctx context.Context, libraryPath, modelPath string, spec Spec, inputPath string, options Options, preview bool) (*Result, error) {
	if err := beginInference(ctx); err != nil {
		return nil, err
	}
	defer endInference()
	if err := spec.runnable(); err != nil {
		return nil, newError(CodeModelInvalid, "%s", err.Error())
	}
	inStamp := fileStamp(inputPath)
	mKey := cacheKey(libraryPath, modelPath) + "\x00" + fileStamp(libraryPath) + "\x00" + fileStamp(modelPath)

	lastPreviewMask.mu.Lock()
	if inStamp != "" &&
		lastPreviewMask.inputPath == inputPath &&
		lastPreviewMask.inputStamp == inStamp &&
		lastPreviewMask.modelKey == mKey && lastPreviewMask.spec == spec &&
		lastPreviewMask.source != nil &&
		len(lastPreviewMask.mask) >= spec.Side*spec.Side {
		src := lastPreviewMask.source
		mask := lastPreviewMask.mask
		side := lastPreviewMask.side
		lastPreviewMask.mu.Unlock()
		return applyResult(src, mask, side, options), nil
	}
	lastPreviewMask.mu.Unlock()

	opened, err := codec.OpenSRGBContext(ctx, inputPath)
	if err != nil {
		if ctx.Err() != nil {
			return nil, newError(CodeCancelled, "已取消")
		}
		return nil, newError(CodeInputFailed, "读取图片失败：%v", err)
	}
	engine, err := acquireShared(libraryPath, modelPath, spec)
	if err != nil {
		return nil, err
	}
	mask, err := engine.infer(ctx, opened.Image)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, newError(CodeCancelled, "已取消")
	}
	if preview && inStamp != "" && inStamp == fileStamp(inputPath) {
		lastPreviewMask.mu.Lock()
		lastPreviewMask.inputPath = inputPath
		lastPreviewMask.inputStamp = inStamp
		lastPreviewMask.modelKey = mKey
		lastPreviewMask.source = opened.Image
		lastPreviewMask.mask = mask
		lastPreviewMask.side = spec.Side
		lastPreviewMask.spec = spec
		lastPreviewMask.mu.Unlock()
	}
	return applyResult(opened.Image, mask, spec.Side, options), nil
}

// ProcessShared 用共享引擎处理一张已解码的图。
func ProcessShared(ctx context.Context, libraryPath, modelPath string, spec Spec, source image.Image, options Options) (*Result, error) {
	if err := beginInference(ctx); err != nil {
		return nil, err
	}
	defer endInference()
	engine, err := acquireShared(libraryPath, modelPath, spec)
	if err != nil {
		return nil, err
	}
	return engine.Process(ctx, source, options)
}

// ProcessFileShared 用共享引擎处理一个文件并写出透明 PNG。
func ProcessFileShared(ctx context.Context, libraryPath, modelPath string, spec Spec, inputPath, outputPath string, options Options) (*Result, error) {
	result, err := ExportFileShared(ctx, libraryPath, modelPath, spec, inputPath, options)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, newError(CodeCancelled, "已取消")
	}
	if err := codec.SaveContext(ctx, result.Image, outputPath, codec.SaveOptions{Quality: 100, SRGB: true}); err != nil {
		if ctx.Err() != nil {
			return nil, newError(CodeCancelled, "已取消")
		}
		return nil, newError(CodeOutputFailed, "写入结果失败：%v", err)
	}
	return result, nil
}
