package engine

import (
	"context"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/lllll081926i/imageflow-go/internal/codec"
)

// testExifTIFF builds a little-endian TIFF EXIF block with Make/Model/Orientation
// and GPS latitude/longitude, matching the bare TIFF payload PNG eXIf and WebP
// EXIF chunks carry.
func testExifTIFF() []byte {
	b := make([]byte, 176)
	le := binary.LittleEndian
	copy(b[0:2], "II")
	le.PutUint16(b[2:4], 42)
	le.PutUint32(b[4:8], 8) // IFD0 at offset 8

	// IFD0: 4 entries, sorted by tag.
	le.PutUint16(b[8:10], 4)
	entry := func(off int, tag, typ uint16, count, value uint32) {
		le.PutUint16(b[off:off+2], tag)
		le.PutUint16(b[off+2:off+4], typ)
		le.PutUint32(b[off+4:off+8], count)
		le.PutUint32(b[off+8:off+12], value)
	}
	entry(10, 0x010F, 2, 6, 62) // Make -> "Canon\0" at 62
	entry(22, 0x0110, 2, 6, 68) // Model -> "EOS R\0" at 68
	entry(34, 0x0112, 3, 1, 1)  // Orientation SHORT inline = 1
	entry(46, 0x8825, 4, 1, 74) // GPS IFD pointer -> 74
	le.PutUint32(b[58:62], 0)   // no next IFD
	copy(b[62:68], "Canon\x00")
	copy(b[68:74], "EOS R\x00")

	// GPS IFD at 74: 4 entries.
	le.PutUint16(b[74:76], 4)
	gps := func(off int, tag, typ uint16, count uint32, value [4]byte) {
		le.PutUint16(b[off:off+2], tag)
		le.PutUint16(b[off+2:off+4], typ)
		le.PutUint32(b[off+4:off+8], count)
		copy(b[off+8:off+12], value[:])
	}
	gps(76, 0x0001, 2, 2, [4]byte{'N', 0, 0, 0})
	gps(88, 0x0002, 5, 3, [4]byte{128, 0, 0, 0})
	gps(100, 0x0003, 2, 2, [4]byte{'E', 0, 0, 0})
	gps(112, 0x0004, 5, 3, [4]byte{152, 0, 0, 0})
	le.PutUint32(b[124:128], 0)

	// Rationals: latitude 31/1, 14/1, 0/1; longitude 121/1, 28/1, 0/1.
	rat := func(off int, num, den uint32) {
		le.PutUint32(b[off:off+4], num)
		le.PutUint32(b[off+4:off+8], den)
	}
	rat(128, 31, 1)
	rat(136, 14, 1)
	rat(144, 0, 1)
	rat(152, 121, 1)
	rat(160, 28, 1)
	rat(168, 0, 1)
	return b
}

func testMetadataPNGChunk(kind string, payload []byte) []byte {
	out := make([]byte, len(payload)+12)
	binary.BigEndian.PutUint32(out, uint32(len(payload)))
	copy(out[4:], kind)
	copy(out[8:], payload)
	binary.BigEndian.PutUint32(out[len(out)-4:], crc32.ChecksumIEEE(out[4:len(out)-4]))
	return out
}

func TestInspectMetadataReadsPNGAndWebPExif(t *testing.T) {
	dir := t.TempDir()
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	img.SetNRGBA(0, 0, color.NRGBA{R: 200, A: 255})

	// PNG: insert eXIf after IHDR.
	basePNG := filepath.Join(dir, "base.png")
	if err := codec.Save(img, basePNG, codec.SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	rawPNG, err := os.ReadFile(basePNG)
	if err != nil {
		t.Fatal(err)
	}
	exif := testExifTIFF()
	withPNG := append(append(append([]byte(nil), rawPNG[:33]...), testMetadataPNGChunk("eXIf", exif)...), rawPNG[33:]...)
	pngPath := filepath.Join(dir, "gps.png")
	if err := os.WriteFile(pngPath, withPNG, 0o600); err != nil {
		t.Fatal(err)
	}
	rep, err := InspectMetadata(pngPath)
	if err != nil {
		t.Fatalf("InspectMetadata PNG: %v", err)
	}
	checkExif := func(name string, rep MetadataReport) {
		t.Helper()
		if !rep.HasEXIF || !rep.HasGPS {
			t.Fatalf("%s: HasEXIF=%v HasGPS=%v, want true/true (%+v)", name, rep.HasEXIF, rep.HasGPS, rep)
		}
		if rep.Make != "Canon" || rep.Model != "EOS R" {
			t.Fatalf("%s: make/model = %q/%q, want Canon/EOS R", name, rep.Make, rep.Model)
		}
		if math.Abs(rep.GPSLat-31.2333) > 0.01 || math.Abs(rep.GPSLon-121.4667) > 0.01 {
			t.Fatalf("%s: GPS = %.4f, %.4f, want ~31.2333, ~121.4667", name, rep.GPSLat, rep.GPSLon)
		}
	}
	checkExif("PNG", rep)

	// WebP: insert EXIF chunk right after WEBP header, update RIFF size.
	baseWebP := filepath.Join(dir, "base.webp")
	if err := codec.Save(img, baseWebP, codec.SaveOptions{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	rawWebP, err := os.ReadFile(baseWebP)
	if err != nil {
		t.Fatal(err)
	}
	payload := append([]byte(nil), exif...)
	if len(payload)%2 == 1 {
		payload = append(payload, 0)
	}
	riffChunk := make([]byte, 8+len(payload))
	copy(riffChunk, "EXIF")
	binary.LittleEndian.PutUint32(riffChunk[4:8], uint32(len(payload)))
	copy(riffChunk[8:], payload)
	withWebP := append(append(append([]byte(nil), rawWebP[:12]...), riffChunk...), rawWebP[12:]...)
	binary.LittleEndian.PutUint32(withWebP[4:8], uint32(len(withWebP)-8))
	webpPath := filepath.Join(dir, "gps.webp")
	if err := os.WriteFile(webpPath, withWebP, 0o600); err != nil {
		t.Fatal(err)
	}
	wrep, werr := InspectMetadata(webpPath)
	if werr != nil {
		t.Fatalf("InspectMetadata WebP: %v", werr)
	}
	checkExif("WebP", wrep)

	// A clean file should report neither EXIF nor GPS.
	clean, err := InspectMetadata(basePNG)
	if err != nil {
		t.Fatal(err)
	}
	if clean.HasEXIF || clean.HasGPS || clean.HasXMP {
		t.Fatalf("clean PNG reported metadata: %+v", clean)
	}

	// scan aggregates both risky files and the clean one.
	scan := ScanMetadata(context.Background(), []string{pngPath, webpPath, basePNG})
	if scan.Total != 3 || scan.EXIF != 2 || scan.GPS != 2 || scan.Unreadable != 0 {
		t.Fatalf("ScanMetadata = %+v, want total 3, EXIF 2, GPS 2", scan)
	}
	if len(scan.Risky) != 2 {
		t.Fatalf("Risky = %d, want 2", len(scan.Risky))
	}
}
