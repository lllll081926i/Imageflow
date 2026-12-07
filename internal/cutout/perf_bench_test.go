package cutout

import (
	"image"
	"testing"
)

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
	spec := Spec{Name: "silueta", Side: side}
	opts := Options{Feather: 2, Despill: 30}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := Apply(src, mask, spec, side, opts)
		_ = coverageNRGBA(res)
	}
}
