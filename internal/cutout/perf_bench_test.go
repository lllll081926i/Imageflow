package cutout

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"testing"
)

// BenchmarkCutoutLive 对已加载的真实模型执行整条处理路径，绕过预览缓存和文件读写。
func BenchmarkCutoutLive(b *testing.B) {
	lib, dir := os.Getenv("IMAGEFLOW_ORT_LIBRARY"), os.Getenv("IMAGEFLOW_CUTOUT_MODEL_DIR")
	if lib == "" || dir == "" {
		b.Skip("未设置运行库和模型目录")
	}
	for _, spec := range Downloadable() {
		b.Run(spec.Name, func(b *testing.B) {
			path := filepath.Join(dir, spec.Name+".onnx")
			if _, err := os.Stat(path); os.IsNotExist(err) {
				b.Skip("未安装模型")
			}
			engine, err := Open(lib, path, spec)
			if err != nil {
				b.Fatal(err)
			}
			defer engine.Close()
			src := subjectImage(480, 360)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if _, err := engine.Process(ctx, src, DefaultOptions()); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := engine.Process(ctx, src, DefaultOptions()); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(engine.cpu.Threads), "线程")
		})
	}
}

func BenchmarkCutoutPrepareInto(b *testing.B) {
	src := benchSource(1280, 720)
	spec := DefaultModel()
	dst := make([]float32, 3*spec.Side*spec.Side)
	for b.Loop() {
		prepareInto(src, spec, spec.Side, dst)
	}
}

func benchSource(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			off := y*img.Stride + x*4
			img.Pix[off+0] = uint8((x * 255) / max(1, w-1))
			img.Pix[off+1] = uint8((y * 255) / max(1, h-1))
			img.Pix[off+2] = 180
			img.Pix[off+3] = 255
		}
	}
	return img
}

func BenchmarkCutoutPreprocess(b *testing.B) {
	src := benchSource(1280, 720)
	spec := Spec{Name: "silueta", Side: 320, Normalization: NormalizeU2Net}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = prepare(src, spec, 320)
	}
}

func BenchmarkCutoutPostprocessApply(b *testing.B) {
	src := benchSource(1600, 900)
	side := 320
	mask := make([]uint8, side*side)
	for y := 0; y < side; y++ {
		for x := 0; x < side; x++ {
			if (x-side/2)*(x-side/2)+(y-side/2)*(y-side/2) < (side/3)*(side/3) {
				mask[y*side+x] = 255
			}
		}
	}
	opts := Options{Feather: 2, Despill: 30}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = applyResult(src, mask, side, opts)
	}
}
