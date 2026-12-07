package engine

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"testing"

	"github.com/lllll081926i/imageflow-go/internal/png1bit"
)

func benchNRGBA(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			off := y*img.Stride + x*4
			img.Pix[off+0] = uint8((x * 255) / max(1, w-1))
			img.Pix[off+1] = uint8((y * 255) / max(1, h-1))
			img.Pix[off+2] = uint8(((x ^ y) * 3) & 255)
			img.Pix[off+3] = 255
		}
	}
	return img
}

func BenchmarkGrade(b *testing.B) {
	src := benchNRGBA(1280, 720)
	params := GradeParams{
		Exposure:    0.65,
		Brightness:  12,
		Contrast:    18,
		Highlights:  -20,
		Shadows:     25,
		Whites:      10,
		Blacks:      -8,
		Saturation:  15,
		Vibrance:    20,
		Temperature: 10,
		Tint:        -5,
		InputBlack:  4,
		InputGamma:  1.12,
		InputWhite:  248,
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = Grade(src, params)
	}
}

func BenchmarkFilterBlur(b *testing.B) {
	src := benchNRGBA(1280, 720)
	req := FilterRequest{Kind: "blur", Strength: 100, Radius: 6}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = ApplyFilter(src, req)
	}
}

func BenchmarkFilterVignette(b *testing.B) {
	src := benchNRGBA(1280, 720)
	req := FilterRequest{Kind: "vignette", Strength: 100, Amount: 65}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = ApplyFilter(src, req)
	}
}

func BenchmarkFilterEdge(b *testing.B) {
	src := benchNRGBA(1280, 720)
	req := FilterRequest{Kind: "edges", Strength: 100}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = ApplyFilter(src, req)
	}
}

func BenchmarkFilterSharpen(b *testing.B) {
	src := benchNRGBA(1280, 720)
	req := FilterRequest{Kind: "sharpen", Strength: 100, Amount: 60}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = ApplyFilter(src, req)
	}
}

func BenchmarkBlurRegion(b *testing.B) {
	src := benchNRGBA(1600, 900)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = blurRegion(src, 200, 200, 320, 280, 10)
	}
}

func BenchmarkRoundCorners(b *testing.B) {
	src := benchNRGBA(1600, 900)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = roundCorners(src, 5, "")
	}
}

func BenchmarkCompare(b *testing.B) {
	ref := benchNRGBA(1280, 720)
	res := benchNRGBA(1280, 720)
	res.Pix[100] ^= 0x10
	req := CompareRequest{Reference: ref, Result: res, Align: AlignNone}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = Compare(req)
	}
}

func BenchmarkAnalyze(b *testing.B) {
	src := benchNRGBA(1280, 720)
	req := AnalysisRequest{Image: src, MaxSamples: 0}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = Analyze(req)
	}
}

func BenchmarkRenderPixelArt(b *testing.B) {
	src := benchNRGBA(1280, 720)
	req := PixelRequest{
		Width: 160, Height: 90, FitMode: "contain",
		Colors: 16, Dither: DitherFloyd, Strength: 85,
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _, _, _ = RenderPixelArt(src, req)
	}
}

func BenchmarkPNG1BitFromImage(b *testing.B) {
	src := benchNRGBA(1280, 720)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = png1bit.FromImage(src, 128, false, color.NRGBA{255, 255, 255, 255})
	}
}

func BenchmarkGIFToPalettedFrames(b *testing.B) {
	frames := make([]Frame, 8)
	for i := range frames {
		frames[i] = Frame{Image: benchNRGBA(320, 240), Delay: 80}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		pal := make([]*image.Paletted, len(frames))
		delays := make([]int, len(frames))
		for idx, f := range frames {
			pal[idx] = toPaletted(f.Image, 128)
			delays[idx] = 8
		}
		var buf bytes.Buffer
		_ = gif.EncodeAll(&buf, &gif.GIF{Image: pal, Delay: delays})
	}
}
