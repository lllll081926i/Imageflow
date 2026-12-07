package colorprofile

import (
	"image"
	"testing"
)

func BenchmarkDecodeEncoding(b *testing.B) {
	img := image.NewNRGBA(image.Rect(0, 0, 1280, 720))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i+0] = uint8(i)
		img.Pix[i+1] = uint8(i >> 3)
		img.Pix[i+2] = uint8(i >> 5)
		img.Pix[i+3] = 255
	}
	enc, _ := CICP(9, 16)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = DecodeEncoding(img, enc)
	}
}
