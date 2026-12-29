package cutout

import (
	"context"
	"image"
	"os"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/onnxrt"
)

// 共享引擎缓存。
//
// 为什么需要它：预览每改一次参数就要跑一次推理，而加载模型要几百毫秒。把加载
// 结果缓存起来，拖动羽化滑块才可能做到即时反馈。
//
// 同一个引擎上的 Run 必须串行（ONNX Runtime 的输入张量会被就地读写），所以缓存
// 里的引擎自带一把运行锁。预览与批处理同时访问时，批处理会等预览那一次结束，
// 而不是互相踩。
type sharedEntry struct {
	engine *Engine
	// runMu 序列化同一引擎上的推理。
	runMu sync.Mutex
	// users 记录正在使用该引擎的调用方数量，归零且空闲超过预算时才释放。
	users int
}

var (
	sharedMu       sync.Mutex
	sharedEntryMap = map[string]*sharedEntry{}
)

// cacheKey 把库路径与模型路径拼成缓存键。
func cacheKey(libraryPath, modelPath string) string {
	return libraryPath + "\x00" + modelPath
}

// acquireShared 取一个可用的共享引擎，必要时加载。
//
// 缓存的 key 带上两个文件的修改时间与大小：用户重新下载或手动替换模型后，旧的
// 会话必须失效。只按路径缓存会让新文件继续被旧会话使用，用户看到的是「下载了
// 但效果没变」。
func acquireShared(libraryPath, modelPath string, spec Spec) (*sharedEntry, error) {
	stamp := fileStamp(libraryPath) + "/" + fileStamp(modelPath)
	key := cacheKey(libraryPath, modelPath) + "\x00" + spec.Name + "\x00" + spec.SHA256 + "\x00" + stamp
	sharedMu.Lock()
	entry, ok := sharedEntryMap[key]
	if ok {
		entry.users++
		sharedMu.Unlock()
		return entry, nil
	}
	sharedMu.Unlock()
	// 加载放在锁外：它要几百毫秒，不能阻塞其它模型的获取。
	engine, err := Open(libraryPath, modelPath, spec)
	if err != nil {
		return nil, err
	}
	sharedMu.Lock()
	defer sharedMu.Unlock()
	if existing, ok := sharedEntryMap[key]; ok {
		// 两路并发加载了同一个模型：保留先到的，丢掉这次的。
		engine.Close()
		existing.users++
		return existing, nil
	}
	// 只保留一个模型会话（同时淘汰旧版本与其它模型空闲实例）。
	for oldKey, oldEntry := range sharedEntryMap {
		if oldKey == key || oldEntry.users > 0 {
			continue
		}
		delete(sharedEntryMap, oldKey)
		oldEntry.engine.Close()
	}
	entry = &sharedEntry{engine: engine, users: 1}
	sharedEntryMap[key] = entry
	return entry, nil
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

// releaseShared 归还共享引擎。没有使用者时保留实例，供下一次预览命中缓存。
func releaseShared(entry *sharedEntry) {
	if entry == nil {
		return
	}
	sharedMu.Lock()
	if entry.users > 0 {
		entry.users--
	}
	sharedMu.Unlock()
}

// CloseShared 释放全部共享引擎。应用退出时调用。
//
// 必须先停掉所有可能还在用的后台任务才能调它：onnxrt.Release 会把动态库卸掉，
// 此时另一次 Run 会直接访问已卸载的代码段（实测为 0xc0000005）。所以：
//  1. 等正在进行的使用者归零，最多等一段时间；
//  2. 超时就不卸库，宁可从进程退出时由系统回收，也不能崩。
func CloseShared() {
	lastPreviewMask.mu.Lock()
	lastPreviewMask.source = nil
	lastPreviewMask.mask = nil
	lastPreviewMask.inputPath = ""
	lastPreviewMask.mu.Unlock()
	deadline := time.Now().Add(5 * time.Second)
	for {
		sharedMu.Lock()
		busy := false
		for _, entry := range sharedEntryMap {
			if entry.users > 0 {
				busy = true
				break
			}
		}
		if !busy || time.Now().After(deadline) {
			entries := make([]*sharedEntry, 0, len(sharedEntryMap))
			for key, entry := range sharedEntryMap {
				entries = append(entries, entry)
				delete(sharedEntryMap, key)
			}
			sharedMu.Unlock()
			for _, entry := range entries {
				entry.runMu.Lock()
				entry.engine.Close()
				entry.runMu.Unlock()
			}
			if !busy {
				onnxrt.Release()
			}
			return
		}
		sharedMu.Unlock()
		time.Sleep(20 * time.Millisecond)
	}
}

// SharedModels 返回当前已加载到内存的模型名，供设置页的缓存统计使用。
func SharedModels() []string {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	names := make([]string, 0, len(sharedEntryMap))
	for _, entry := range sharedEntryMap {
		names = append(names, entry.engine.spec.Name)
	}
	sort.Strings(names)
	return names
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

// 同一时间只允许一次文件推理。预览进行时点击导出，等待后直接复用它的蒙版。
var fileInference = make(chan struct{}, 1)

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
	select {
	case fileInference <- struct{}{}:
		defer func() { <-fileInference }()
	case <-ctx.Done():
		return nil, newError(CodeCancelled, "已取消")
	}
	if err := ctx.Err(); err != nil {
		return nil, newError(CodeCancelled, "已取消")
	}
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
		cachedSpec := lastPreviewMask.spec
		lastPreviewMask.mu.Unlock()
		result := Apply(src, mask, cachedSpec, side, options)
		return &Result{Image: result, Side: side, Coverage: coverageNRGBA(result)}, nil
	}
	lastPreviewMask.mu.Unlock()

	opened, err := codec.OpenSRGBContext(ctx, inputPath)
	if err != nil {
		if ctx.Err() != nil {
			return nil, newError(CodeCancelled, "已取消")
		}
		return nil, newError(CodeInputFailed, "读取图片失败：%v", err)
	}
	entry, err := acquireShared(libraryPath, modelPath, spec)
	if err != nil {
		return nil, err
	}
	defer releaseShared(entry)
	entry.runMu.Lock()
	mask, err := entry.engine.infer(ctx, opened.Image)
	entry.runMu.Unlock()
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
	result := Apply(opened.Image, mask, spec, spec.Side, options)
	return &Result{Image: result, Side: spec.Side, Coverage: coverageNRGBA(result)}, nil
}

// ProcessShared 用共享引擎处理一张已解码的图。
func ProcessShared(ctx context.Context, libraryPath, modelPath string, spec Spec, source image.Image, options Options) (*Result, error) {
	entry, err := acquireShared(libraryPath, modelPath, spec)
	if err != nil {
		return nil, err
	}
	defer releaseShared(entry)
	entry.runMu.Lock()
	defer entry.runMu.Unlock()
	return entry.engine.Process(ctx, source, options)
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
