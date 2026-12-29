package onnxrt

import (
	"context"
	"runtime"
	"slices"
	"sync"
	"unsafe"
)

// Session 持有一个模型。会话锁将推理、张量读写和释放操作串行化。
type Session struct {
	rt      *Runtime
	handle  uintptr
	options uintptr

	inputName  *byte
	outputName *byte
	inputDims  []int64
	outputDims []int64
	inputRank  int

	// 复用的输入/输出 OrtValue 张量及其对应形状，避免每次推理反复 CreateTensorAsOrtValue / ReleaseValue。
	inputTensor  uintptr
	outputTensor uintptr
	cachedInDims []int64
	cachedOutDim []int64

	mu     sync.Mutex
	closed bool
}

// ModelInfo 描述加载后的模型输入输出，预处理按它决定缩放与形状。
type ModelInfo struct {
	// InputName 与 OutputName 是模型自己声明的张量名。
	InputName  string
	OutputName string
	// InputDims 为模型输入形状。含 -1 的维度是动态维度：调用方必须自行填充，
	// 常见情况是批次维固定 1、空间维固定模型尺寸。
	InputDims  []int64
	OutputDims []int64
	// InputRank 是输入张量的秩，通常是 4（NCHW）。
	InputRank int
}

// CPUOptions 控制单个模型会话的并行度和临时内存复用。
type CPUOptions struct {
	Threads        int
	DisableArena   bool
	DisablePattern bool
}

// OpenSession 加载模型文件并读取它的输入输出描述。
func (rt *Runtime) OpenSession(modelPath string, intraOpThreads int) (*Session, error) {
	return rt.OpenCPUSession(modelPath, CPUOptions{Threads: intraOpThreads})
}

// OpenCPUSession 为桌面推理创建独立线程池，空闲工作线程休眠。
func (rt *Runtime) OpenCPUSession(modelPath string, opts CPUOptions) (*Session, error) {
	rt.mu.Lock()
	closed := rt.closed
	rt.mu.Unlock()
	if closed {
		return nil, newError(CodeClosed, "ONNX Runtime 已释放，需要重新加载")
	}
	// 模型路径在 Windows 上是 wchar_t*，别的平台是 char*，所以走 wideStringPtr。
	path, err := wideStringPtr(modelPath)
	if err != nil {
		return nil, newError(CodeModelFailed, "模型路径无效：%v", err)
	}
	scope := newArena()
	defer releaseArena(scope)
	scope.hold(path)
	session := &Session{rt: rt}
	if status := call(apiField(rt.api, idxCreateSessionOptions), scope.out(&session.options)); status != 0 {
		return nil, rt.statusError(status, "创建会话选项失败")
	}
	if opts.Threads > 0 {
		status := call(apiField(rt.api, idxSetIntraOpNumThreads), session.options, uintptr(opts.Threads))
		if err := rt.statusError(status, "设置线程数失败"); err != nil {
			session.destroy()
			return nil, err
		}
	}
	status := call(apiField(rt.api, idxAddSessionConfigEntry), session.options,
		uintptr(unsafe.Pointer(scope.cstring("session.intra_op.allow_spinning"))),
		uintptr(unsafe.Pointer(scope.cstring("0"))))
	if err := rt.statusError(status, "关闭工作线程自旋失败"); err != nil {
		session.destroy()
		return nil, err
	}
	if opts.DisableArena {
		status = call(apiField(rt.api, idxDisableCpuMemArena), session.options)
		if err := rt.statusError(status, "关闭推理内存池失败"); err != nil {
			session.destroy()
			return nil, err
		}
	}
	if opts.DisablePattern {
		status = call(apiField(rt.api, idxDisableMemPattern), session.options)
		if err := rt.statusError(status, "关闭张量内存规划失败"); err != nil {
			session.destroy()
			return nil, err
		}
	}
	status = call(apiField(rt.api, idxSetGraphOptimization), session.options, graphOptimizationAll)
	if err := rt.statusError(status, "启用图优化失败"); err != nil {
		session.destroy()
		return nil, err
	}
	status = call(apiField(rt.api, idxCreateSession),
		rt.env, uintptr(path), session.options, scope.out(&session.handle))
	if err := rt.statusError(status, "加载模型失败"); err != nil {
		session.destroy()
		return nil, err
	}
	if err := session.readSignature(); err != nil {
		session.destroy()
		return nil, err
	}
	// 会话选项只在创建会话时需要，建好后就没用了。BiRefNet-lite 这类 224 MB 的模型
	// 在共享缓存里会常驻好几份，白白多占一份选项是没意义的开销。
	if session.options != 0 {
		call(apiField(rt.api, idxReleaseSessionOptions), session.options)
		session.options = 0
	}
	return session, nil
}

// readSignature 读出模型唯一的输入与输出名以及它们声明的形状。
func (s *Session) readSignature() error {
	rt := s.rt
	scope := newArena()
	defer releaseArena(scope)
	inputCount, outputCount := new(uint64), new(uint64)
	status := call(apiField(rt.api, idxSessionGetInputCount), s.handle, scope.out(inputCount))
	if err := rt.statusError(status, "读取输入数量失败"); err != nil {
		return err
	}
	status = call(apiField(rt.api, idxSessionGetOutputCount), s.handle, scope.out(outputCount))
	if err := rt.statusError(status, "读取输出数量失败"); err != nil {
		return err
	}
	// 抠图模型固定单输入；多输入模型（例如带提示的 SAM 解码器）由上层用专门
	// 的接口处理，这里先明确拒绝，避免静默只喂第一个输入。
	if *inputCount != 1 {
		return newError(CodeModelFailed, "模型有 %d 个输入，抠图推理需要单输入模型", *inputCount)
	}
	if *outputCount < 1 {
		return newError(CodeModelFailed, "模型没有输出")
	}
	inName, dims, err := s.tensorSignature(0, true)
	if err != nil {
		return err
	}
	s.inputDims = dims
	outName, dims, err := s.tensorSignature(0, false)
	if err != nil {
		return err
	}
	s.outputDims = dims
	s.inputRank = len(s.inputDims)
	if s.inputRank != 4 {
		return newError(CodeModelFailed, "模型输入秩为 %d，只支持 NCHW 四维输入", s.inputRank)
	}
	s.inputName = cStringPtr(inName)
	s.outputName = cStringPtr(outName)
	return nil
}

// tensorSignature 读出第 index 个输入或输出名与形状，并用默认分配器释放 C 字符串避免泄漏。
func (s *Session) tensorSignature(index int, input bool) (string, []int64, error) {
	rt := s.rt
	scope := newArena()
	defer releaseArena(scope)
	nameBox := new(*byte)
	nameFn, typeFn := idxSessionGetInputName, idxSessionGetInputType
	if !input {
		nameFn, typeFn = idxSessionGetOutputName, idxSessionGetOutputType
	}
	status := call(apiField(rt.api, nameFn), s.handle, uintptr(index),
		*rt.allocator, scope.out(nameBox))
	if err := rt.statusError(status, "读取张量名失败"); err != nil {
		return "", nil, err
	}
	name := cString(*nameBox)
	if *nameBox != nil {
		_ = rt.statusError(call(apiField(rt.api, idxAllocatorFree), *rt.allocator, uintptr(unsafe.Pointer(*nameBox))), "")
	}
	typeInfo := new(uintptr)
	status = call(apiField(rt.api, typeFn), s.handle, uintptr(index), scope.out(typeInfo))
	if err := rt.statusError(status, "读取张量类型失败"); err != nil {
		return "", nil, err
	}
	defer call(apiField(rt.api, idxReleaseTypeInfo), *typeInfo)
	shapeInfo := new(uintptr)
	status = call(apiField(rt.api, idxCastTypeInfoToTensor), *typeInfo, scope.out(shapeInfo))
	if err := rt.statusError(status, "张量不是稠密张量"); err != nil {
		return "", nil, err
	}
	// CastTypeInfoToTensorInfo 返回的是 OrtTypeInfo 内部的指针，不单独释放。
	rank := new(uint64)
	status = call(apiField(rt.api, idxGetDimensionsCount), *shapeInfo, scope.out(rank))
	if err := rt.statusError(status, "读取张量秩失败"); err != nil {
		return "", nil, err
	}
	dims, pointer := scope.int64Buffer(int(*rank))
	if *rank > 0 {
		status = call(apiField(rt.api, idxGetDimensions), *shapeInfo, pointer, uintptr(*rank))
		if err := rt.statusError(status, "读取张量形状失败"); err != nil {
			return "", nil, err
		}
	}
	return name, append([]int64(nil), dims...), nil
}

// Info 返回模型签名。
func (s *Session) Info() ModelInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return ModelInfo{
		InputName:  cString(s.inputName),
		OutputName: cString(s.outputName),
		InputDims:  append([]int64(nil), s.inputDims...),
		OutputDims: append([]int64(nil), s.outputDims...),
		InputRank:  s.inputRank,
	}
}

// Run 用给定的 NCHW 浮点输入跑一次推理，返回输出张量。
func (s *Session) Run(input []float32, dims []int64) ([]float32, []int64, error) {
	return s.RunContext(context.Background(), input, dims)
}

// RunContext 运行一次支持取消的推理。当 ctx 可取消且被触发时通过 RunOptionsSetTerminate 终止 ORT 推理。
func (s *Session) RunContext(ctx context.Context, input []float32, dims []int64) ([]float32, []int64, error) {
	var output []float32
	var shape []int64
	err := s.RunWithBuffers(ctx, dims, len(input), func(dst []float32) error {
		copy(dst, input)
		return nil
	}, func(src []float32, outDims []int64) error {
		output, shape = slices.Clone(src), outDims
		return nil
	})
	return output, shape, err
}

func validateInput(dims []int64, count int) error {
	if len(dims) != 4 {
		return newError(CodeShapeMismatch, "输入维度必须是 4 维，收到 %d 维", len(dims))
	}
	expected := int64(1)
	for _, d := range dims {
		if d <= 0 || d > int64(^uint(0)>>1)/4/expected {
			return newError(CodeShapeMismatch, "输入形状无效或超出地址空间：%v", dims)
		}
		expected *= d
	}
	if int64(count) != expected {
		return newError(CodeShapeMismatch,
			"输入元素数为 %d，与形状 %v 要求的 %d 不一致", count, dims, expected)
	}
	return nil
}

// RunWithBuffers 在会话锁内借用 ORT 张量。fill 必须写满输入，consume 只读输出。
// 回调返回前必须结束所有读写，不得保存张量切片或重入会话。
func (s *Session) RunWithBuffers(ctx context.Context, dims []int64, countIn int,
	fill func([]float32) error, consume func([]float32, []int64) error) error {
	if err := validateInput(dims, countIn); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return newError(CodeCancelled, "已取消")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return newError(CodeCancelled, "已取消")
	}
	if s.closed {
		return newError(CodeClosed, "会话已释放")
	}
	rt := s.rt
	scope := newArena()
	defer releaseArena(scope)

	outDims := s.expectedOutputDims(dims)
	if err := s.ensureTensors(scope, dims, outDims); err != nil {
		return err
	}
	dataPointer := new(unsafe.Pointer)
	status := call(apiField(rt.api, idxGetTensorMutableData), s.inputTensor, scope.out(dataPointer))
	if err := rt.statusError(status, "获取输入缓冲失败"); err != nil {
		return err
	}
	if err := fill(unsafe.Slice((*float32)(*dataPointer), countIn)); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return newError(CodeCancelled, "已取消")
	}

	inputNames := new([1]uintptr)
	outputNames := new([1]uintptr)
	inputs := new([1]uintptr)
	outputs := new([1]uintptr)
	scope.hold(inputNames)
	scope.hold(outputNames)
	scope.hold(inputs)
	scope.hold(outputs)
	inputNames[0] = uintptr(unsafe.Pointer(s.inputName))
	outputNames[0] = uintptr(unsafe.Pointer(s.outputName))
	inputs[0], outputs[0] = s.inputTensor, s.outputTensor

	var runOpts uintptr
	var cancelDone chan struct{}
	var cancelWG sync.WaitGroup
	if ctx.Done() != nil {
		optsOut := new(uintptr)
		status = call(apiField(rt.api, idxCreateRunOptions), scope.out(optsOut))
		if err := rt.statusError(status, "创建运行选项失败"); err != nil {
			return err
		}
		runOpts = *optsOut
		defer call(apiField(rt.api, idxReleaseRunOptions), runOpts)
		cancelDone = make(chan struct{})
		cancelWG.Add(1)
		go func(opts uintptr) {
			defer cancelWG.Done()
			select {
			case <-ctx.Done():
				if status := call(apiField(rt.api, idxRunOptionsSetTerminate), opts); status != 0 {
					call(apiField(rt.api, idxReleaseStatus), status)
				}
			case <-cancelDone:
			}
		}(runOpts)
	}

	status = call(apiField(rt.api, idxRun), s.handle, runOpts,
		uintptr(unsafe.Pointer(inputNames)), uintptr(unsafe.Pointer(inputs)), 1,
		uintptr(unsafe.Pointer(outputNames)), 1, uintptr(unsafe.Pointer(outputs)))
	if cancelDone != nil {
		close(cancelDone)
		cancelWG.Wait()
	}
	runtime.KeepAlive(s)
	if ctx.Err() != nil {
		if status != 0 {
			call(apiField(rt.api, idxReleaseStatus), status)
		}
		return newError(CodeCancelled, "已取消")
	}
	if err := rt.statusError(status, "推理失败"); err != nil {
		return err
	}
	shape, count, pointer, err := s.readOutput(outputs[0])
	if err != nil {
		return err
	}
	flat := unsafe.Slice((*float32)(pointer), int(count))
	return consume(flat, shape)
}

func (s *Session) ensureTensors(scope *arena, dims, outDims []int64) error {
	rt := s.rt
	if s.inputTensor == 0 || !slices.Equal(s.cachedInDims, dims) {
		if s.inputTensor != 0 {
			call(apiField(rt.api, idxReleaseValue), s.inputTensor)
			s.inputTensor = 0
		}
		inT := new(uintptr)
		status := call(apiField(rt.api, idxCreateTensorAsValue), *rt.allocator,
			scope.int64s(dims), uintptr(len(dims)), 1, scope.out(inT))
		if err := rt.statusError(status, "创建输入张量失败"); err != nil {
			return err
		}
		s.inputTensor = *inT
		s.cachedInDims = slices.Clone(dims)
	}
	if s.outputTensor == 0 || !slices.Equal(s.cachedOutDim, outDims) {
		if s.outputTensor != 0 {
			call(apiField(rt.api, idxReleaseValue), s.outputTensor)
			s.outputTensor = 0
		}
		outT := new(uintptr)
		status := call(apiField(rt.api, idxCreateTensorAsValue), *rt.allocator,
			scope.int64s(outDims), uintptr(len(outDims)), 1, scope.out(outT))
		if err := rt.statusError(status, "创建输出张量失败"); err != nil {
			return err
		}
		s.outputTensor = *outT
		s.cachedOutDim = slices.Clone(outDims)
	}
	return nil
}

// expectedOutputDims 推断输出形状：保留批次与通道维，空间维取输入的空间维。
func (s *Session) expectedOutputDims(inputDims []int64) []int64 {
	out := make([]int64, len(s.outputDims))
	copy(out, s.outputDims)
	if len(out) != 4 {
		// 输出不是四维时退回 1×1×H×W，这与全部内置抠图模型一致。
		return []int64{1, 1, inputDims[2], inputDims[3]}
	}
	if out[0] <= 0 {
		out[0] = 1
	}
	if out[1] <= 0 {
		out[1] = 1
	}
	if out[2] <= 0 {
		out[2] = inputDims[2]
	}
	if out[3] <= 0 {
		out[3] = inputDims[3]
	}
	return out
}

// readOutput 读取输出张量的形状与数据指针。
func (s *Session) readOutput(value uintptr) ([]int64, int64, unsafe.Pointer, error) {
	rt := s.rt
	scope := newArena()
	defer releaseArena(scope)
	shapeInfo := new(uintptr)
	status := call(apiField(rt.api, idxGetTensorTypeAndShape), value, scope.out(shapeInfo))
	if err := rt.statusError(status, "读取输出形状失败"); err != nil {
		return nil, 0, nil, err
	}
	defer call(apiField(rt.api, idxReleaseShapeInfo), *shapeInfo)
	rank := new(uint64)
	status = call(apiField(rt.api, idxGetDimensionsCount), *shapeInfo, scope.out(rank))
	if err := rt.statusError(status, "读取输出秩失败"); err != nil {
		return nil, 0, nil, err
	}
	buffer, pointer := scope.int64Buffer(int(*rank))
	if *rank > 0 {
		status = call(apiField(rt.api, idxGetDimensions), *shapeInfo, pointer, uintptr(*rank))
		if err := rt.statusError(status, "读取输出维度失败"); err != nil {
			return nil, 0, nil, err
		}
	}
	count := new(uint64)
	status = call(apiField(rt.api, idxGetShapeElementCount), *shapeInfo, scope.out(count))
	if err := rt.statusError(status, "读取输出元素数失败"); err != nil {
		return nil, 0, nil, err
	}
	dataPointer := new(unsafe.Pointer)
	status = call(apiField(rt.api, idxGetTensorMutableData), value, scope.out(dataPointer))
	if err := rt.statusError(status, "获取输出缓冲失败"); err != nil {
		return nil, 0, nil, err
	}
	return append([]int64(nil), buffer...), int64(*count), *dataPointer, nil
}

// Close 释放会话。
func (s *Session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	s.destroy()
}

// destroy 释放 C 侧资源，不做关闭标记，供构造失败路径与 Close 共用。
func (s *Session) destroy() {
	rt := s.rt
	if s.inputTensor != 0 {
		call(apiField(rt.api, idxReleaseValue), s.inputTensor)
		s.inputTensor = 0
	}
	if s.outputTensor != 0 {
		call(apiField(rt.api, idxReleaseValue), s.outputTensor)
		s.outputTensor = 0
	}
	if s.handle != 0 {
		call(apiField(rt.api, idxReleaseSession), s.handle)
		s.handle = 0
	}
	if s.options != 0 {
		call(apiField(rt.api, idxReleaseSessionOptions), s.options)
		s.options = 0
	}
}
