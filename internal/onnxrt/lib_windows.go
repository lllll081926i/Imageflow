//go:build windows

package onnxrt

import (
	"syscall"
	"unsafe"
)

// openLibrary 用 Windows 的 LoadLibrary 加载动态库。
//
// purego.Dlopen 在 Windows 上不存在：它的文档明确要求 Windows 使用
// syscall.LoadLibrary 或 x/sys/windows。
func openLibrary(path string) (uintptr, error) {
	handle, err := syscall.LoadLibrary(path)
	if err != nil {
		return 0, err
	}
	return uintptr(handle), nil
}

func librarySymbol(handle uintptr, name string) (uintptr, error) {
	return syscall.GetProcAddress(syscall.Handle(handle), name)
}

func closeLibrary(handle uintptr) {
	if handle != 0 {
		_ = syscall.FreeLibrary(syscall.Handle(handle))
	}
}

// platformPathPtr 返回 ORT 期望的路径指针：Windows 是 wchar_t*。
func platformPathPtr(path string) (unsafe.Pointer, error) {
	pointer, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	return unsafe.Pointer(pointer), nil
}
