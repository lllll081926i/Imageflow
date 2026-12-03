package onnxrt

import (
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
)

// syscallN 按 C 调用约定调用函数指针。
//
// 不能用 syscall.SyscallN 代替：它在 Windows 上走的是平台系统调用路径，对 6 个
// 以上参数不做正确的栈布局，实测会在 Run 处直接跳到无效地址。purego 内部用汇编
// 入口做调用约定转换，且 purego 本身已是本项目的直接依赖。
func syscallN(fn uintptr, args ...uintptr) uintptr {
	result, _, _ := purego.SyscallN(fn, args...)
	return result
}

// cStringPtr 返回指向 text 的 C 字符串指针。
//
// 返回的指针指向 Go 堆上的切片底层数组；只要调用方持有该指针，GC 就会把数组
// 留在原地。切片的栈分配风险由调用方通过把指针存进堆对象规避（见包注释约束 3）。
func cStringPtr(text string) *byte {
	buffer := make([]byte, len(text)+1)
	copy(buffer, text)
	pointer := &buffer[0]
	// 让编译器确认 buffer 必须存活到本函数返回之后。
	runtime.KeepAlive(buffer)
	return pointer
}

// wideStringPtr 返回平台约定的路径指针。
//
// Windows 的 ORT_TSTR 是 wchar_t*，其它平台是 char*。传错类型时 ORT 会把路径当成
// 乱码，报 "File doesn't exist"。
func wideStringPtr(path string) (unsafe.Pointer, error) {
	return platformPathPtr(path)
}
