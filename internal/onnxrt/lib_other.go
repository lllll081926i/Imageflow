//go:build !windows

package onnxrt

import (
	"unsafe"

	"github.com/ebitengine/purego"
)

// openLibrary 用 dlopen 加载动态库。RTLD_NOW|RTLD_LOCAL 与 ORT 文档给出的用法一致：
// 立刻解析全部符号，且不把 ORT 的符号暴露给其它库。
func openLibrary(path string) (uintptr, error) {
	return purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
}

func librarySymbol(handle uintptr, name string) (uintptr, error) {
	return purego.Dlsym(handle, name)
}

func closeLibrary(handle uintptr) {
	if handle != 0 {
		_ = purego.Dlclose(handle)
	}
}

// platformPathPtr 返回 ORT 期望的路径指针：非 Windows 是 char*。
func platformPathPtr(path string) (unsafe.Pointer, error) {
	return unsafe.Pointer(cStringPtr(path)), nil
}
