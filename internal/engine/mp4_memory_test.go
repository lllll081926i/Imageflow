package engine

// 第五轮审计：解码期的内存峰值与资源释放。

import (
	"context"
	"fmt"
	"runtime"
	"testing"
)

// TestAuditDecodeMemoryPeak 量出解码一段视频的真实堆峰值。
//
// 关注点：loadMP4 的旧实现从不调用 picture.Release()，解码器的内部帧缓冲会一直
// 留到函数返回。如果引用计数复活了池中的 Picture，峰值会随帧数线性增长。
func TestAuditDecodeMemoryPeak(t *testing.T) {
	path := testVideo(t)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)

	anim, err := LoadAnimationContext(context.Background(), path, 12)
	if err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)

	perFrame := anim.Width * anim.Height * 4
	frames := len(anim.Frames)
	expected := int64(perFrame * frames)
	got := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	fmt.Printf("%d 帧 %dx%d\n", frames, anim.Width, anim.Height)
	fmt.Printf("仅帧缓冲的理论值 = %d MB\n", expected/(1<<20))
	fmt.Printf("实测堆增量     = %d MB\n", got/(1<<20))
	fmt.Printf("HeapSys = %d MB, TotalAlloc = %d MB, NumGC = %d\n",
		after.HeapSys/(1<<20), after.TotalAlloc/(1<<20), after.NumGC)

	// 帧缓冲是必须的。超出它 2 倍以上说明解码器缓冲没释放。
	if got > expected*2 {
		t.Fatalf("堆增量 %d MB 超过帧缓冲理论值 %d MB 的两倍，疑似 Picture 未释放",
			got/(1<<20), expected/(1<<20))
	}
}

// TestAuditRepeatedDecodeNoLeak 连续解码多次，检查是否线性增长。
func TestAuditRepeatedDecodeNoLeak(t *testing.T) {
	path := testVideo(t)
	var base runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&base)
	for i := 0; i < 3; i++ {
		anim, err := LoadAnimationContext(context.Background(), path, 8)
		if err != nil {
			t.Fatal(err)
		}
		if len(anim.Frames) == 0 {
			t.Fatal("没有帧")
		}
		// 主动丢弃，让 GC 有明确的机会回收
		anim.Frames = nil
		anim = nil
		runtime.GC()
	}
	var end runtime.MemStats
	runtime.ReadMemStats(&end)
	fmt.Printf("3 轮解码后：HeapAlloc %d MB → %d MB\n",
		base.HeapAlloc/(1<<20), end.HeapAlloc/(1<<20))
	growth := int64(end.HeapAlloc) - int64(base.HeapAlloc)
	if growth > 128<<20 {
		t.Fatalf("3 轮解码后堆增长 %d MB，疑似泄漏", growth/(1<<20))
	}
}
