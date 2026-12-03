package onnxrt

import (
	"sync"
	"unsafe"
)

// Session 是一个已加载的模型。它不是并发安全的：同一个会话上的两次 Run 必须
// 串行，因为输入张量的内容会被就地读写。调用方要并发时请各自持有会话或自行加锁。
type Session struct {
	rt      *Runtime
	handle  uintptr
	options uintptr

	inputName  *byte
	outputName *byte
	inputDims  []int64
	outputDims []int64
	inputRank  int
	// signature 是唯一的输入名与输出名，按 C 字符串UTF-8 直接保存一份。
	// ORT 分配器返回的指针只在会话存活期间有效，而 Run 每次都要用；保存副本
	// 可以把这份生命周期依赖降到只剩会话本身。
	inputNameText  []byte
	outputNameText []byte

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

// OpenSession 加载模型文件并读取它的输入输出描述。
func (rt *Runtime) OpenSession(modelPath string, intraOpThreads int) (*Session, error) {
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
	if intraOpThreads > 0 {
		status := call(apiField(rt.api, idxSetIntraOpNumThreads), session.options, uintptr(intraOpThreads))
		if err := rt.statusError(status, "设置线程数失败"); err != nil {
			session.destroy()
			return nil, err
		}
	}
	status := call(apiField(rt.api, idxSetGraphOptimization), session.options, graphOptimizationAll)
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
	name, dims, err := s.tensorSignature(0, true)
	if err != nil {
		return err
	}
	s.inputNameText, s.inputDims = name, dims
	name, dims, err = s.tensorSignature(0, false)
	if err != nil {
		return err
	}
	s.outputNameText, s.outputDims = name, dims
	s.inputRank = len(s.inputDims)
	if s.inputRank != 4 {
		return newError(CodeModelFailed, "模型输入秩为 %d，只支持 NCHW 四维输入", s.inputRank)
	}
	// 名称副本只用于拼一个 NUL 结尾的 C 字符串；拼完就可以丢掉原 slice，否则每个
	// 会话都会多持有两份字节切片（只有一个模型时无关紧要，缓存里堆三四个就有意义了）。
	s.inputName = cStringPtr(cStringHead(s.inputNameText))
	s.outputName = cStringPtr(cStringHead(s.outputNameText))
	s.inputNameText, s.outputNameText = nil, nil
	return nil
}

// cStringHead 去掉末尾的 NUL，供 cStringPtr 重新拼一个。
func cStringHead(data []byte) string {
	if n := len(data); n > 0 && data[n-1] == 0 {
		return string(data[:n-1])
	}
	return string(data)
}

// tensorSignature 读出第 index 个输入或输出名与形状，名称以 NUL 结尾的副本返回。
func (s *Session) tensorSignature(index int, input bool) ([]byte, []int64, error) {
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
		return nil, nil, err
	}
	// 立刻复制一份 NUL 结尾的文本：C 侧指针只保证在会话存活期间有效，而后续
	// 读取形状可能再次分配内存。
	name := append([]byte(cString(*nameBox)), 0)
	typeInfo := new(uintptr)
	status = call(apiField(rt.api, typeFn), s.handle, uintptr(index), scope.out(typeInfo))
	if err := rt.statusError(status, "读取张量类型失败"); err != nil {
		return nil, nil, err
	}
	defer call(apiField(rt.api, idxReleaseTypeInfo), *typeInfo)
	shapeInfo := new(uintptr)
	status = call(apiField(rt.api, idxCastTypeInfoToTensor), *typeInfo, scope.out(shapeInfo))
	if err := rt.statusError(status, "张量不是稠密张量"); err != nil {
		return nil, nil, err
	}
	// CastTypeInfoToTensorInfo 返回的是 OrtTypeInfo 内部的指针，不单独释放。
	rank := new(uint64)
	status = call(apiField(rt.api, idxGetDimensionsCount), *shapeInfo, scope.out(rank))
	if err := rt.statusError(status, "读取张量秩失败"); err != nil {
		return nil, nil, err
	}
	dims, pointer := scope.int64Buffer(int(*rank))
	if *rank > 0 {
		status = call(apiField(rt.api, idxGetDimensions), *shapeInfo, pointer, uintptr(*rank))
		if err := rt.statusError(status, "读取张量形状失败"); err != nil {
			return nil, nil, err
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
//
// 输入长度必须等于形状声明的元素数。形状由调用方给出，这样同一个会话既能跑模型
// 固定的 320×320，也能跑更小的局部裁切。
func (s *Session) Run(input []float32, dims []int64) ([]float32, []int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, nil, newError(CodeClosed, "会话已释放")
	}
	rt := s.rt
	if len(dims) != 4 {
		return nil, nil, newError(CodeShapeMismatch, "输入维度必须是 4 维，收到 %d 维", len(dims))
	}
	expected := int64(1)
	for _, d := range dims {
		if d <= 0 {
			return nil, nil, newError(CodeShapeMismatch, "输入维度必须为正数，收到 %v", dims)
		}
		expected *= d
	}
	if int64(len(input)) != expected {
		return nil, nil, newError(CodeShapeMismatch,
			"输入元素数为 %d，与形状 %v 要求的 %d 不一致", len(input), dims, expected)
	}

	// 一次推理期间交给 C 的全部内存都由 arena 持有，直到 Run 返回。
	scope := newArena()
	defer releaseArena(scope)

	// 先临时用 probe 的写法验证张量构造：dims 与 outDims 都复制到独立 slice。
	outDims := s.expectedOutputDims(dims)
	inputTensor := new(uintptr)
	status := call(apiField(rt.api, idxCreateTensorAsValue), *rt.allocator,
		scope.int64s(dims), uintptr(len(dims)), 1, scope.out(inputTensor))
	if err := rt.statusError(status, "创建输入张量失败"); err != nil {
		return nil, nil, err
	}
	defer call(apiField(rt.api, idxReleaseValue), *inputTensor)
	dataPointer := new(unsafe.Pointer)
	status = call(apiField(rt.api, idxGetTensorMutableData), *inputTensor, scope.out(dataPointer))
	if err := rt.statusError(status, "获取输入缓冲失败"); err != nil {
		return nil, nil, err
	}
	if len(input) > 0 {
		copy(unsafe.Slice((*float32)(*dataPointer), len(input)), input)
	}

	// 输出张量同样先由 ORT 分配，Run 会就地写入。
	outputTensor := new(uintptr)
	status = call(apiField(rt.api, idxCreateTensorAsValue), *rt.allocator,
		scope.int64s(outDims), uintptr(len(outDims)), 1, scope.out(outputTensor))
	if err := rt.statusError(status, "创建输出张量失败"); err != nil {
		return nil, nil, err
	}
	defer call(apiField(rt.api, idxReleaseValue), *outputTensor)

	// Run 的参数与已验收的调用形态逐字一致：四个单元素数组各自独立分配。
	inputNames := new([1]uintptr)
	outputNames := new([1]uintptr)
	inputs := new([1]uintptr)
	outputs := new([1]uintptr)
	inputNames[0] = uintptr(unsafe.Pointer(s.inputName))
	outputNames[0] = uintptr(unsafe.Pointer(s.outputName))
	inputs[0], outputs[0] = *inputTensor, *outputTensor
	// Run 的参数顺序必须严格按头文件：input_names, inputs, input_len,
	// output_names, output_names_len, outputs。退出名称数组与长度数组写反会让
	// ORT 把一个 OrtValue* 当成 size_t 去分配，直接报 bad allocation。
	status = call(apiField(rt.api, idxRun), s.handle, 0,
		uintptr(unsafe.Pointer(inputNames)), uintptr(unsafe.Pointer(inputs)), 1,
		uintptr(unsafe.Pointer(outputNames)), 1, uintptr(unsafe.Pointer(outputs)))
	if err := rt.statusError(status, "推理失败"); err != nil {
		return nil, nil, err
	}
	shape, count, pointer, err := s.readOutput(outputs[0])
	if err != nil {
		return nil, nil, err
	}
	flat := unsafe.Slice((*float32)(pointer), int(count))
	return append([]float32(nil), flat...), shape, nil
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
	if s.handle != 0 {
		call(apiField(rt.api, idxReleaseSession), s.handle)
		s.handle = 0
	}
	if s.options != 0 {
		call(apiField(rt.api, idxReleaseSessionOptions), s.options)
		s.options = 0
	}
}


// debugRun 打开后会在 Run 前打印实际传给 ORT 的参数。
var debugRun = true



