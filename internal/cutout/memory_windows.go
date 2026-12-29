package cutout

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var globalMemoryStatusEx = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

// 只用可用物理内存，避免将分页文件当成推理余量。
func availableMemory() (uint64, bool) {
	var status struct {
		length, load                              uint32
		totalPhys, availPhys                      uint64
		totalPage, availPage                      uint64
		totalVirtual, availVirtual, availExtended uint64
	}
	status.length = uint32(unsafe.Sizeof(status))
	ok, _, _ := globalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&status)))
	return status.availPhys, ok != 0
}
