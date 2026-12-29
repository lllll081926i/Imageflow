package cutout

import (
	"context"
	"image"
	"testing"
)

func TestDesktopThreadBudget(t *testing.T) {
	for cpus := 1; cpus <= 256; cpus++ {
		for _, free := range []uint64{gib, 3 * gib, 8 * gib} {
			got := sessionOptions(DefaultModel(), cpus, free, true).Threads
			if got < 1 || got > 12 || got > max(1, 3*cpus/4) {
				t.Fatalf("%d 个逻辑线程，剩余 %d GiB，分配了 %d 个线程", cpus, free/gib, got)
			}
		}
	}
	for cpus, want := range map[int]int{1: 1, 2: 1, 4: 2, 8: 5, 12: 9, 16: 12, 32: 12} {
		if got := threadBudget(cpus); got != want {
			t.Errorf("%d 个逻辑线程分配了 %d 个，期望 %d", cpus, got, want)
		}
	}
}

func TestSessionMemoryPolicy(t *testing.T) {
	spec, _ := Find("birefnet-lite")
	compact := sessionOptions(spec, 16, 7*gib, true)
	if !compact.DisableArena || !compact.DisablePattern || checkMemory(spec, compact, 7*gib, true, false) != nil {
		t.Fatal("高精度模型未采用节省内存的配置")
	}
	if err := checkMemory(spec, compact, 4*gib, true, true); err == nil || err.(*Error).Code != CodeMemoryLow {
		t.Fatal("批处理中可用内存下降时应拒绝下一张高精度推理")
	}
	if opts := sessionOptions(spec, 16, 12*gib, true); !opts.DisableArena || opts.DisablePattern {
		t.Fatal("内存充足时应复用张量内存规划")
	}
	if opts := sessionOptions(spec, 16, 0, false); opts.Threads > 8 || !opts.DisablePattern || checkMemory(spec, opts, 0, false, false) != nil {
		t.Fatal("无法读取内存时应保守运行")
	}
	if opts := sessionOptions(DefaultModel(), 16, gib, true); opts.Threads > 4 || !opts.DisableArena {
		t.Fatal("低内存下应收紧小模型的线程和内存预算")
	}
}

func TestSharedInferenceCancellation(t *testing.T) {
	if err := beginInference(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer endInference()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ProcessShared(ctx, "", "", DefaultModel(), nil, Options{}); err == nil || err.(*Error).Code != CodeCancelled {
		t.Fatalf("等待推理时取消失败，得到 %v", err)
	}
}

func TestCoverageUsesCompositedAlpha(t *testing.T) {
	rect := image.Rect(1, 3, 390, 104)
	rgba, nrgba := image.NewRGBA(rect), image.NewNRGBA(rect)
	for i := 3; i < len(rgba.Pix); i += 4 {
		rgba.Pix[i], nrgba.Pix[i] = uint8(i/4), uint8(i/4)
	}
	for _, src := range []image.Image{rgba, nrgba, image.NewYCbCr(rect, image.YCbCrSubsampleRatio420), image.NewGray(rect)} {
		r := applyResult(src, []byte{255, 127, 0, 128}, 2, DefaultOptions())
		var alpha []byte
		for i := 3; i < len(r.Image.Pix); i += 4 {
			alpha = append(alpha, r.Image.Pix[i])
		}
		if want := Coverage(alpha); want != r.Coverage || want == 0 || want == 1 {
			t.Errorf("%T 结果占比为 %f，期望 %f", src, r.Coverage, want)
		}
	}
}
