package engine

import (
	"bytes"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/lllll081926i/imageflow-go/internal/codec"
)

func TestInspectAndStripPNGXMPChunk(t *testing.T) {
	dir := t.TempDir()
	img := image.NewNRGBA(image.Rect(0, 0, 12, 12))
	img.SetNRGBA(0, 0, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
	base := filepath.Join(dir, "base.png")
	if err := codec.Save(img, base, codec.SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	xmp := []byte("XML:com.adobe.xmp\x00\x00\x00\x00\x00<x:xmpmeta xmlns:x=\"adobe:ns:meta/\"/>")
	chunk := testMetadataPNGChunk("iTXt", xmp)
	path := filepath.Join(dir, "xmp.png")
	if err := os.WriteFile(path, append(append(append([]byte(nil), raw[:33]...), chunk...), raw[33:]...), 0o600); err != nil {
		t.Fatal(err)
	}
	rep, err := InspectMetadata(path)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.HasXMP || rep.HasEXIF || rep.HasGPS {
		t.Fatalf("PNG XMP report = %+v, want HasXMP only", rep)
	}
	clean := filepath.Join(dir, "clean.png")
	res := StripMetadataLosslessContext(t.Context(), path, clean)
	if !res.Success {
		t.Fatalf("strip failed: %+v", res)
	}
	stripped, err := os.ReadFile(clean)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stripped, []byte("XML:com.adobe.xmp")) {
		t.Fatal("无损脱敏后仍残留 XMP iTXt 块")
	}
}
