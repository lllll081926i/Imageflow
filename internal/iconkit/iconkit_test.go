package iconkit

import (
	"image"
	"testing"
)

func TestSourceRendersAllSizes(t *testing.T) {
	src, err := Source()
	if err != nil {
		t.Fatalf("Source: %v", err)
	}
	if got := MarkBounds(); !got.In(src.Bounds()) || got.Dx() != got.Dy() || got.Dx() <= 0 {
		t.Fatalf("MarkBounds = %v, want square inside %v", got, src.Bounds())
	}
	for _, size := range []int{16, 32, 64, 128} {
		img := RenderCorrected(src, size)
		if img == nil || img.Bounds().Dx() != size || img.Bounds().Dy() != size {
			t.Fatalf("RenderCorrected(%d) = %v", size, img)
		}
		opaque := 0
		for i := 3; i < len(img.Pix); i += 4 {
			if img.Pix[i] > 0 {
				opaque++
			}
		}
		if opaque == 0 {
			t.Fatalf("RenderCorrected(%d) produced a fully transparent icon", size)
		}
	}
	if Render(nil, 32) != nil || Render(src, 0) == nil {
		t.Fatal("Render invalid input handling mismatch")
	}
	if RenderCorrected(src, 32).Bounds().Dx() != 32 {
		t.Fatal("RenderCorrected lost size")
	}
}

func TestRoundMaskAndSharpenKeepBounds(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 200, 100, 50, 255
	}
	RoundMask(img, 0.25)
	if img.NRGBAAt(0, 0).A != 0 {
		t.Fatal("RoundMask 未清除圆角外的像素")
	}
	if img.NRGBAAt(16, 16).A == 0 {
		t.Fatal("RoundMask 清除了中心像素")
	}
	sharp := Sharpen(img, 0.5)
	if sharp.Bounds() != img.Bounds() {
		t.Fatalf("Sharpen bounds = %v, want %v", sharp.Bounds(), img.Bounds())
	}
}
