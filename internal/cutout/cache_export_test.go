package cutout

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/lllll081926i/imageflow-go/internal/codec"
)

func TestExportReusesMaskAndRejectsChangedInputs(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "source.png")
	input := image.NewNRGBA(image.Rect(0, 0, 20, 20))
	for i := 3; i < len(input.Pix); i += 4 {
		input.Pix[i] = 255
	}
	if err := codec.Save(input, src, codec.SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	spec, _ := Find("u2netp")
	ctx := context.Background()
	library, model := filepath.Join(dir, "test.dll"), filepath.Join(dir, "model.onnx")
	for _, f := range []string{library, model} {
		if err := os.WriteFile(f, []byte{1}, 0600); err != nil {
			t.Fatal(err)
		}
	}
	// 只提供命中的原始蒙版，任何重复推理都会因没有真实模型而失败。
	ClearPreviewCache()
	defer ClearPreviewCache()
	lastPreviewMask.mu.Lock()
	lastPreviewMask.inputPath = src
	lastPreviewMask.inputStamp = fileStamp(src)
	lastPreviewMask.modelKey = cacheKey(library, model) + "\x00" + fileStamp(library) + "\x00" + fileStamp(model)
	lastPreviewMask.spec = spec
	lastPreviewMask.side = spec.Side
	lastPreviewMask.source = input
	lastPreviewMask.mask = make([]byte, spec.Side*spec.Side)
	lastPreviewMask.mu.Unlock()
	opts := Options{Strokes: []Stroke{{Radius: .2, Points: []Point{{.5, .5}}}}}
	out := filepath.Join(dir, "result.png")
	r, err := ProcessFileShared(ctx, library, model, spec, src, out, opts)
	if err != nil {
		t.Fatal(err)
	}
	if r.Image.NRGBAAt(10, 10).A != 255 {
		t.Fatal("导出时未应用笔迹")
	}
	fresh, err := ExportFileShared(ctx, library, model, spec, src, Options{})
	if err != nil || fresh.Image.NRGBAAt(10, 10).A != 0 {
		t.Fatal("导出污染了原始蒙版")
	}
	if err := os.WriteFile(src, []byte{1, 2}, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ExportFileShared(ctx, library, model, spec, src, opts); err == nil {
		t.Fatal("输入改变后仍在使用旧蒙版")
	}
}
