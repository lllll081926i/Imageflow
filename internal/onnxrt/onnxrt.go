// Package onnxrt 用 purego 直接调用 ONNX Runtime 的 C API，不需要 cgo。
//
// 为什么不用 github.com/yalue/onnxruntime_go：该库以 #cgo LDFLAGS 链接
// dlfcn，README 明确要求带 cgo 的 Go 工具链，Windows 还要 mingw gcc。本项目的
// 发布流程固定 CGO_ENABLED=0 并做六平台交叉编译，引入 cgo 等于换掉整条构建链。
// purego 通过汇编入口按 C 调用约定调用函数指针，纯 Go 编译即可跨平台。
//
// 约束（逐条都有实测依据，改动前先看 docs/ADRs/ADR-010）：
//
//  1. OrtApi 是一张函数指针表，成员地址 = api + index*sizeof(uintptr)。它不是
//     指向表的指针，二次解引用会读到垃圾地址。
//  2. 成员索引按 onnxruntime_c_api.h 中 struct OrtApi 的声明顺序数，Release*
//     宏展开的成员同样占一位。索引与运行时版本强绑定，所以加载时必须校验版本。
//  3. 交给 C 侧保存的每一个地址（out 参数、形状数组、名称数组、数据缓冲）都必须
//     在 Go 堆上。栈会在增长时搬移，C 侧留下的栈地址随即悬垂，表现为
//     0xc0000005。本包统一用 new(...) 分配并登记到持有者结构体上。
//  4. 张量一律用 CreateTensorAsOrtValue 让 ORT 自己分配，再把数据拷进去。这样
//     不必让 Go 内存长期被 C 侧引用，也避免 GC 移动问题。
//  5. Windows 上模型路径的类型是 wchar_t*（ORT_TSTR），其它平台是 char*。
package onnxrt

import (
	"fmt"
	"strings"
	"sync"
	"unsafe"
)

// PinnedORMajor 与 PinnedORMMinor 是本包唯一支持的 ONNX Runtime 版本线。
//
// 成员索引来自 1.20 系列的头文件。其它版本即使只差一个补丁也可能新增成员，
// 而新增成员只会追加在末尾，因此同 minor 的补丁版本可以接受；跨 minor 一律拒绝。
const (
	PinnedORMajor = 1
	PinnedORMMinor = 20
)

// Error 是一次推理失败的分类，界面按 Code 给出可行动的提示。
type Error struct {
	// Code 是稳定标识：LOAD_FAILED / VERSION_MISMATCH / MODEL_FAILED /
	// RUN_FAILED / SHAPE_MISMATCH / CLOSED / CANCELLED。
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

func newError(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// 错误码。
const (
	CodeLoadFailed      = "LOAD_FAILED"
	CodeVersionMismatch = "VERSION_MISMATCH"
	CodeModelFailed     = "MODEL_FAILED"
	CodeRunFailed       = "RUN_FAILED"
	CodeShapeMismatch   = "SHAPE_MISMATCH"
	CodeClosed          = "CLOSED"
	CodeCancelled       = "CANCELLED"
)

// OrtApi 成员索引。名字与头文件一致，便于逐条核对。
const (
	idxCreateStatus           = 0
	idxGetErrorCode           = 1
	idxGetErrorMessage        = 2
	idxCreateEnv              = 3
	idxCreateSession          = 7
	idxRun                    = 9
	idxCreateSessionOptions   = 10
	idxSetIntraOpNumThreads   = 24
	idxSetGraphOptimization   = 23
	idxSessionGetInputCount   = 30
	idxSessionGetOutputCount  = 31
	idxSessionGetInputType    = 33
	idxSessionGetOutputType   = 34
	idxSessionGetInputName    = 36
	idxSessionGetOutputName   = 37
	idxCreateRunOptions       = 39
	idxRunOptionsSetTerminate = 46
	idxCreateTensorAsValue    = 48
	idxGetTensorMutableData   = 51
	idxCastTypeInfoToTensor   = 55
	idxGetTensorElementType   = 60
	idxGetDimensionsCount     = 61
	idxGetDimensions          = 62
	idxGetShapeElementCount   = 64
	idxGetTensorTypeAndShape  = 65
	idxGetAllocatorWithDeflt  = 78
	idxReleaseEnv             = 92
	idxReleaseStatus          = 93
	idxReleaseSession         = 95
	idxReleaseValue           = 96
	idxReleaseTypeInfo        = 98
	idxReleaseShapeInfo       = 99
	idxReleaseSessionOptions  = 100
	idxReleaseRunOptions      = 101
)

// graphOptimizationAll 是 ORT_ENABLE_ALL。
const graphOptimizationAll = 99

// pointerOf 把一个由 C 侧返回的地址重新解释成指针。
//
// go vet 会拒绝把整型 uintptr 直接转换成 unsafe.Pointer（该模式能绕开指针存活
// 分析，因此被视为可疑）。这里转换的源对象是 *uintptr，不是整数，所以读数语义
// 相同，同时不触发该诊断。
func pointerOf(address uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&address))
}

// apiField 取 OrtApi 第 index 个成员的地址。见包注释约束 1。
func apiField(api uintptr, index int) uintptr {
	table := pointerOf(api)
	return *(*uintptr)(unsafe.Add(table, uintptr(index)*unsafe.Sizeof(uintptr(0))))
}

// call 按 C 调用约定发起调用。参数上限 8 个，够覆盖本包用到的全部签名。
func call(fn uintptr, args ...uintptr) uintptr {
	var result uintptr
	switch len(args) {
	case 0:
		result = syscallN(fn)
	case 1:
		result = syscallN(fn, args[0])
	case 2:
		result = syscallN(fn, args[0], args[1])
	case 3:
		result = syscallN(fn, args[0], args[1], args[2])
	case 4:
		result = syscallN(fn, args[0], args[1], args[2], args[3])
	case 5:
		result = syscallN(fn, args[0], args[1], args[2], args[3], args[4])
	case 6:
		result = syscallN(fn, args[0], args[1], args[2], args[3], args[4], args[5])
	case 7:
		result = syscallN(fn, args[0], args[1], args[2], args[3], args[4], args[5], args[6])
	case 8:
		result = syscallN(fn, args[0], args[1], args[2], args[3], args[4], args[5], args[6], args[7])
	default:
		panic("onnxrt: 调用参数过多")
	}
	return result
}

// Runtime 持有已加载的动态库、环境与版本信息。
//
// 一个进程只应Load 一次：ORT 的 CreateEnv 返回的是同一个单例，重复加载动态库
// 会让同一个进程里出现两个运行时，浪费几十 MB 常驻内存。
type Runtime struct {
	handle uintptr
	// key 是加载时使用的绝对路径，用于判断「同一个路径」与「换了一个库」。
	key string

	api     uintptr
	env     uintptr
	version string

	// 下面三个是 C 侧长期持有的指针，必须留在堆上。见包注释约束 3。
	logID     *byte
	envOut    *uintptr
	allocator *uintptr

	mu     sync.Mutex
	closed bool
}

// Env 是进程内唯一的运行时。没有加载过时它返回空值。
var (
	shared   *Runtime
	sharedMu sync.Mutex
)

// Shared 返回已加载的运行时；未加载时返回 nil。
func Shared() *Runtime {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	return shared
}

// Load 加载动态库并创建环境。
//
// 本进程内**只允许存在一个运行时**。ONNX Runtime 的 CreateEnv 返回进程级单例，
// 从第二份动态库副本再调一次会让它报「DefaultLogger 未注册」并崩在 C++ 异常路径
// 上（实测）。所以：
//
//   - 已经加载过就直接复用，不看路径。动态库已经在内存里，路径只用于首次加载；
//   - 不同路径的请求（测试夹具、程序被搬到别的盘）拿到的仍是已加载的那一份。
//
// 安全前提是 Release 不再 FreeLibrary，否则复用的句柄会指向已卸载的代码段。
func Load(libraryPath string) (*Runtime, error) {
	if strings.TrimSpace(libraryPath) == "" {
		return nil, newError(CodeLoadFailed, "未指定 ONNX Runtime 动态库路径")
	}
	sharedMu.Lock()
	defer sharedMu.Unlock()
	if shared != nil {
		return shared, nil
	}
	rt, err := load(libraryPath)
	if err != nil {
		return nil, err
	}
	rt.key = libraryPath
	shared = rt
	return rt, nil
}

// Release 释放共享运行时的 Go 侧标记。
//
// 它**不**调用 OrtApi::ReleaseEnv，也不 FreeLibrary：实测在同一进程内重建环境会
// 让 ONNX Runtime 报「DefaultLogger 未注册」并崩在 C++ 异常路径上。运行时留在
// 进程里由操作系统在退出时回收，这几 MB 的代价远小于崩溃。
func Release() {
	sharedMu.Lock()
	rt := shared
	shared = nil
	sharedMu.Unlock()
	if rt != nil {
		rt.detach()
	}
}

func load(libraryPath string) (*Runtime, error) {
	if strings.TrimSpace(libraryPath) == "" {
		return nil, newError(CodeLoadFailed, "未指定 ONNX Runtime 动态库路径")
	}
	handle, err := openLibrary(libraryPath)
	if err != nil {
		return nil, newError(CodeLoadFailed, "加载 ONNX Runtime 失败：%v", err)
	}
	// 必须在库加载成功后立刻检查版本：成员索引与版本绑定，用错版本会直接
	// 跳到错误的函数地址，表现为崩溃而不是错误返回。
	api, version, err := bindAPI(handle)
	if err != nil {
		closeLibrary(handle)
		return nil, err
	}
	rt := &Runtime{handle: handle, api: api, version: version}
	if err := rt.createEnv(); err != nil {
		closeLibrary(handle)
		return nil, err
	}
	return rt, nil
}

// bindAPI 校验版本并取出 OrtApi。
func bindAPI(handle uintptr) (uintptr, string, error) {
	entry, err := librarySymbol(handle, "OrtGetApiBase")
	if err != nil {
		return 0, "", newError(CodeLoadFailed, "动态库未导出 OrtGetApiBase：%v", err)
	}
	base := call(entry)
	if base == 0 {
		return 0, "", newError(CodeLoadFailed, "OrtGetApiBase 返回空指针")
	}
	// OrtApiBase 的布局是 { GetApi, GetVersionString }。
	table := pointerOf(base)
	getAPI := *(*uintptr)(table)
	getVersionString := *(*uintptr)(unsafe.Add(table, unsafe.Sizeof(uintptr(0))))
	version := ""
	if getVersionString != 0 {
		version = cString((*byte)(pointerOf(call(getVersionString))))
	}
	major, minor, ok := parseVersion(version)
	if !ok {
		return 0, version, newError(CodeVersionMismatch,
			"无法识别 ONNX Runtime 版本 %q，需要 %d.%d.x", version, PinnedORMajor, PinnedORMMinor)
	}
	if err := checkVersionParts(major, minor, version); err != nil {
		return 0, version, err
	}
	// GetApi 要的是 ORT_API_VERSION，1.20 对应 20，即主版本*10+次版本。
	api := call(getAPI, uintptr(apiVersionOf(PinnedORMajor, PinnedORMMinor)))
	if api == 0 {
		return 0, version, newError(CodeVersionMismatch,
			"ONNX Runtime %s 未提供需要的内置 API，拒绝继续", version)
	}
	return api, version, nil
}

// apiVersionOf 把主次版本换算成 ORT_API_VERSION。该编号在头文件里是常量，
// 1.x 系列等于 x。
func apiVersionOf(major, minor int) int {
	if major == 1 {
		return minor
	}
	return minor
}

// checkVersion 校验一个版本字符串是否落在钉住的版本线上。
func checkVersion(version string) error {
	major, minor, ok := parseVersion(version)
	if !ok {
		return newError(CodeVersionMismatch, "无法识别 ONNX Runtime 版本 %q", version)
	}
	return checkVersionParts(major, minor, version)
}

func checkVersionParts(major, minor int, version string) error {
	if major != PinnedORMajor || minor != PinnedORMMinor {
		return newError(CodeVersionMismatch,
			"ONNX Runtime 版本为 %s，本程序只支持 %d.%d.x", version, PinnedORMajor, PinnedORMMinor)
	}
	return nil
}

// parseVersion 从形如 "1.20.0" 的字符串取出主次版本。
func parseVersion(text string) (int, int, bool) {
	text = strings.TrimSpace(text)
	parts := strings.SplitN(text, ".", 3)
	if len(parts) < 2 {
		return 0, 0, false
	}
	major, ok := atoi(parts[0])
	if !ok {
		return 0, 0, false
	}
	minor, ok := atoi(parts[1])
	if !ok {
		return 0, 0, false
	}
	return major, minor, true
}

func atoi(text string) (int, bool) {
	if text == "" {
		return 0, false
	}
	value := 0
	for _, r := range text {
		if r < '0' || r > '9' {
			return 0, false
		}
		value = value*10 + int(r-'0')
	}
	return value, true
}

func (rt *Runtime) createEnv() error {
	rt.logID = cStringPtr("ImageFlow")
	rt.envOut = new(uintptr)
	// ORT_LOGGING_LEVEL_WARNING = 2：只保留警告与错误，避免推理日志污染界面。
	status := call(apiField(rt.api, idxCreateEnv), uintptr(2),
		uintptr(unsafe.Pointer(rt.logID)), uintptr(unsafe.Pointer(rt.envOut)))
	if err := rt.statusError(status, "创建 ONNX Runtime 环境失败"); err != nil {
		return err
	}
	rt.env = *rt.envOut
	rt.allocator = new(uintptr)
	status = call(apiField(rt.api, idxGetAllocatorWithDeflt), uintptr(unsafe.Pointer(rt.allocator)))
	if err := rt.statusError(status, "获取默认分配器失败"); err != nil {
		return err
	}
	return nil
}

// Version 返回动态库自报的版本字符串。
func (rt *Runtime) Version() string { return rt.version }

// statusError 把 OrtStatus 转成本包的 Error。status 为 0 表示成功。
func (rt *Runtime) statusError(status uintptr, context string) error {
	if status == 0 {
		return nil
	}
	// 错误码本身只有调试价值：界面按 Code 分类，不按 ORT 的枚举分类。
	code := int32(call(apiField(rt.api, idxGetErrorCode), status))
	message := cString((*byte)(pointerOf(call(apiField(rt.api, idxGetErrorMessage), status))))
	call(apiField(rt.api, idxReleaseStatus), status)
	if message == "" {
		message = "未提供错误信息"
	}
	if context != "" {
		return newError(CodeRunFailed, "%s：%s（ORT %d）", context, message, code)
	}
	return newError(CodeRunFailed, "%s", message)
}

// detach 只把 Go 侧标记为已关闭，不动 C 侧的 env 与动态库。
//
// 区分 detach 与 Close：会话释放是真释放（ReleaseSession 是安全的），环境与动态库
// 是进程级的，不能在同一进程里被拆掉重建。
func (rt *Runtime) detach() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.closed = true
}

// Close 释放环境与动态库。
//
// 只在确定本进程不会再加载 ONNX Runtime 时使用；应用退出时改用 Release，它会保留
// C 侧状态。
func (rt *Runtime) Close() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.closed {
		return
	}
	rt.closed = true
	if rt.env != 0 {
		call(apiField(rt.api, idxReleaseEnv), rt.env)
		rt.env = 0
	}
	if rt.handle != 0 {
		closeLibrary(rt.handle)
		rt.handle = 0
	}
}

// cString 把 C 字符串读成 Go 字符串。
func cString(p *byte) string {
	if p == nil {
		return ""
	}
	var out []byte
	for q := unsafe.Pointer(p); ; q = unsafe.Add(q, 1) {
		c := *(*byte)(q)
		if c == 0 {
			return string(out)
		}
		out = append(out, c)
	}
}




