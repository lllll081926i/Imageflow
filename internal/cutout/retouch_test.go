package cutout

import (
	"bytes"
	"image"
	"testing"
)

func TestRetouchIsLocalAndReversible(t *testing.T) {
	source := image.NewNRGBA(image.Rect(0, 0, 100, 50))
	for i := 3; i < len(source.Pix); i += 4 {
		source.Pix[i] = 255
	}
	source.Pix[source.PixOffset(20, 25)+3] = 123
	mask := []byte{0, 0, 0, 0}
	strokes := []Stroke{{Points: []Point{{.1, .5}, {.9, .5}}, Radius: .1}, {Points: []Point{{.5, .5}}, Erase: true, Radius: .08}}
	r := Apply(source, mask, Spec{}, 2, Options{Strokes: strokes})
	if r.NRGBAAt(20, 25).A != 123 || r.NRGBAAt(70, 25).A != 255 || r.NRGBAAt(50, 25).A != 0 || r.NRGBAAt(10, 1).A != 0 {
		t.Fatal("保留、擦除或原图透明度错误")
	}
	if !bytes.Equal(mask, []byte{0, 0, 0, 0}) || Apply(source, mask, Spec{}, 2, Options{Strokes: strokes[:1]}).NRGBAAt(50, 25).A != 255 {
		t.Fatal("笔迹污染了原始蒙版")
	}
}
