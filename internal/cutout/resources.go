package cutout

import (
	"runtime"

	"github.com/lllll081926i/imageflow-go/internal/onnxrt"
)

const gib = 1 << 30

func cpuLimit() int {
	return min(runtime.NumCPU(), runtime.GOMAXPROCS(0))
}

// 按逻辑线程数分为轻负载、均衡和高性能三档。最多用 12 个线程，给桌面留出调度空间。
func threadBudget(cpus int) int {
	switch {
	case cpus <= 4:
		return max(1, cpus/2)
	case cpus < 12:
		return cpus * 2 / 3
	default:
		return min(12, cpus*3/4)
	}
}

func sessionOptions(spec Spec, cpus int, available uint64, known bool) onnxrt.CPUOptions {
	opts := onnxrt.CPUOptions{Threads: threadBudget(cpus)}
	switch {
	case known && available < 2*gib:
		opts.Threads = max(1, min(4, cpus/2))
		opts.DisableArena = true
		opts.DisablePattern = true
	case !known || available < 4*gib:
		opts.Threads = min(opts.Threads, 8)
	}
	if spec.Side >= 1024 {
		// 大模型的临时张量可达数 GiB。关闭常驻内存池，余量充足时复用内存规划。
		opts.DisableArena = true
		opts.DisablePattern = !known || available < 5*gib || (spec.Name == "birefnet-lite" && available < 9*gib)
	}
	return opts
}

// 按实测工作集估算运行余量。每张图在模型加载后复查，避免批处理期间挤占桌面内存。
func checkMemory(spec Spec, opts onnxrt.CPUOptions, available uint64, known bool, loaded bool) error {
	if !known {
		return nil
	}
	var needed uint64
	switch spec.Name {
	case "birefnet-lite":
		needed = 6 * gib
		if !opts.DisablePattern {
			needed += gib
		}
	case "ben3":
		needed = 3 * gib
		if !opts.DisablePattern {
			needed += gib / 2
		}
	default:
		needed = gib
	}
	if loaded {
		needed -= gib / 2
	}
	if available < needed {
		return newError(CodeMemoryLow, "运行 %s 需要 %.1f GiB 可用内存，当前只有 %.1f GiB。请关闭部分程序后重试", spec.Label, float64(needed)/gib, float64(available)/gib)
	}
	return nil
}
