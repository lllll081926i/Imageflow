package onnxrt

import (
	"sync"
	"unsafe"
)

// arena 保存一次 C 调用期间交给对端的全部内存。
//
// 为什么必须做这一步：把 &slice[0] 经 unsafe.Pointer 转成 uintptr 之后再传给函数，
// 逃逸分析看不到任何指针引用，切片会被判成栈分配。随后 call() 内部发生一次真实
// 调用，同一段栈被复用，对端读到的就是被覆盖过的内容。实测表现为 ONNX Runtime
// 读到错误的张量形状并抛出 std::bad_alloc（OrtErrorCode 6），或者直接访问冲突。
//
// 只把对象放进一个局部 struct 的 field 并不能解决问题：该 struct 自己不逃逸时，
// field 里的切片仍会被判成栈分配。因此 arena 从 sync.Pool 取用——Pool 是逃逸点，
// 它持有的 arena 一定在堆上，登记进其中的缓冲也一定在堆上。
type arena struct {
	keep []any
}

var arenaPool = sync.Pool{New: func() any { return new(arena) }}

// newArena 取一个清空的 arena。
func newArena() *arena {
	a := arenaPool.Get().(*arena)
	a.keep = a.keep[:0]
	return a
}

// releaseArena 清空登记并归还。必须在所有 C 调用结束之后调用。
func releaseArena(a *arena) {
	if a == nil {
		return
	}
	for i := range a.keep {
		a.keep[i] = nil
	}
	a.keep = a.keep[:0]
	arenaPool.Put(a)
}

// out 登记一个出参指针并返回它的地址。
func (a *arena) out(value any) uintptr {
	a.keep = append(a.keep, value)
	return uintptr(pointerTo(value))
}

// int64s 把形状数组复制到堆并返回其首地址。
func (a *arena) int64s(values []int64) uintptr {
	box := make([]int64, len(values))
	copy(box, values)
	a.keep = append(a.keep, box)
	if len(box) == 0 {
		return 0
	}
	return uintptr(unsafe.Pointer(&box[0]))
}

// int64Buffer 分配一个长度为 count 的堆上 int64 缓冲，返回切片与首地址。
func (a *arena) int64Buffer(count int) ([]int64, uintptr) {
	box := make([]int64, count)
	a.keep = append(a.keep, box)
	if count == 0 {
		return box, 0
	}
	return box, uintptr(unsafe.Pointer(&box[0]))
}

// hold 登记一个需要活到调用结束的对象。
func (a *arena) hold(value any) {
	a.keep = append(a.keep, value)
}

// cstring 把文本转成堆上的 C 字符串并登记。
func (a *arena) cstring(text string) *byte {
	pointer := cStringPtr(text)
	a.keep = append(a.keep, pointer)
	return pointer
}

// pointerTo 取出指针型对象的地址。只接受本包实际用到的出参类型，其它类型返回 0，
// 这样漏登记会表现为一次明确的失败，而不是静默写坏内存。
func pointerTo(value any) unsafe.Pointer {
	switch typed := value.(type) {
	case *uintptr:
		return unsafe.Pointer(typed)
	case *uint64:
		return unsafe.Pointer(typed)
	case *int64:
		return unsafe.Pointer(typed)
	case **byte:
		return unsafe.Pointer(typed)
	case *unsafe.Pointer:
		return unsafe.Pointer(typed)
	case *[1]uintptr:
		return unsafe.Pointer(typed)
	}
	return nil
}
