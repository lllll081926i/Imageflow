package engine

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/lllll081926i/imageflow-go/internal/codec"
)

func TestProFiltersAndAutoGrade(t *testing.T) {
	src := benchNRGBA(64, 48)
	for _, kind := range []string{"duotone", "chromatic", "bloom", "tiltshift", "halftone", "film"} {
		out := ApplyFilter(src, FilterRequest{Kind: kind, Strength: 85, Amount: 65, Radius: 6})
		if out == nil || out.Bounds().Dx() != 64 || out.Bounds().Dy() != 48 {
			t.Fatalf("filter %s produced invalid output", kind)
		}
	}
	p := AutoGradeParams(src)
	graded := Grade(src, p)
	if graded == nil || graded.Bounds().Dx() != 64 {
		t.Fatal("AutoGradeParams failed to render")
	}
}

func TestCompressTargetKBAndLossyPNG(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "in.png")
	src := benchNRGBA(320, 240)
	if err := codec.Save(src, in, codec.SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	outPNG := filepath.Join(dir, "out_lossy.png")
	res := Compress(CompressRequest{InputPath: in, OutputPath: outPNG, Format: "png", Quality: 70, LossyPNG: true})
	if !res.Success || res.OutputSize == 0 {
		t.Fatalf("lossy PNG compress failed: %+v", res)
	}
	outKB := filepath.Join(dir, "out_target.jpg")
	resKB := Compress(CompressRequest{InputPath: in, OutputPath: outKB, Format: "jpg", TargetKB: 12})
	if !resKB.Success || resKB.OutputSize > 12*1024 {
		t.Fatalf("target KB compress failed: size=%d res=%+v", resKB.OutputSize, resKB)
	}
	outSmall := filepath.Join(dir, "out_smallest.webp")
	resSmall := Compress(CompressRequest{InputPath: in, OutputPath: outSmall, Format: "smallest", Quality: 75})
	if !resSmall.Success || resSmall.OutputSize == 0 {
		t.Fatalf("smallest format compress failed: %+v", resSmall)
	}
}

func TestMetadataStripLosslessAndDedupe(t *testing.T) {
	dir := t.TempDir()
	img := benchNRGBA(80, 60)
	a := filepath.Join(dir, "a.png")
	b := filepath.Join(dir, "b.png")
	c := filepath.Join(dir, "c.png")
	if err := codec.Save(img, a, codec.SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(a)
	if err := os.WriteFile(b, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	// Distinct image
	other := image.NewNRGBA(image.Rect(0, 0, 80, 60))
	for y := range 60 {
		for x := range 80 {
			if x < 40 {
				other.SetNRGBA(x, y, color.NRGBA{250, 20, 20, 255})
			} else {
				other.SetNRGBA(x, y, color.NRGBA{20, 20, 250, 255})
			}
		}
	}
	if err := codec.Save(other, c, codec.SaveOptions{}); err != nil {
		t.Fatal(err)
	}

	cleaned := filepath.Join(dir, "cleaned.png")
	stripRes := StripMetadataLossless(a, cleaned)
	if !stripRes.Success {
		t.Fatalf("strip metadata failed: %+v", stripRes)
	}
	rep, err := InspectMetadata(cleaned)
	if err != nil || rep.Width != 80 || rep.Height != 60 {
		t.Fatalf("inspect metadata failed: %+v err=%v", rep, err)
	}

	drep, err := FindDuplicates(context.Background(), []string{a, b, c}, 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(drep.Groups) != 1 || drep.Duplicates != 1 {
		t.Fatalf("expected 1 duplicate group with 1 redundant item, got %+v", drep)
	}
}

func TestPixelCustomInkICNSAndMarkdownRichText(t *testing.T) {
	dir := t.TempDir()
	src := benchNRGBA(64, 64)
	in := filepath.Join(dir, "src.png")
	if err := codec.Save(src, in, codec.SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	// Custom 2-color 1-bit PNG ink + hardware palette + export scale
	out1bit := filepath.Join(dir, "ink.png")
	pr := Pixelate(PixelRequest{
		InputPath: in, OutputPath: out1bit, Width: 32, Height: 32,
		StrictBlackWhite: true, TrueBitDepth: true, Black: "#112233", White: "#FFEEDD", Invert: true,
	})
	if !pr.Success || pr.BitDepth != 1 {
		t.Fatalf("custom ink 1-bit pixel failed: %+v", pr)
	}
	gb, _, _, err := RenderPixelArt(src, PixelRequest{
		Width: 32, Height: 32, PalettePreset: "gameboy", ExportScale: 2, Dither: DitherBayer, Strength: 60,
	})
	if err != nil || gb.Bounds().Dx() != 64 || gb.Bounds().Dy() != 64 {
		t.Fatalf("gameboy 2x pixel failed: err=%v", err)
	}

	// ICNS + manifest generation
	iconDir := filepath.Join(dir, "icons")
	ir := BuildIconSet(IconRequest{
		InputPath: in, OutputDir: iconDir, Sizes: []int{16, 32, 64, 128, 256, 512},
		WithICNS: true, WithManifest: true,
	})
	if !ir.Success {
		t.Fatalf("BuildIconSet failed: %+v", ir)
	}
	icnsBytes, err := os.ReadFile(filepath.Join(iconDir, "icon.icns"))
	if err != nil || !bytes.HasPrefix(icnsBytes, []byte("icns")) {
		t.Fatalf("invalid icns header: err=%v len=%d", err, len(icnsBytes))
	}

	// Markdown RichText + Screenshot Window Chrome + Cutout Styling
	blocks := ParseMarkdownBlocks("# Title\n\nHello world.\n\n> Quote\n\n- A\n- B\n\n---\n\n```\ncode()\n```")
	if len(blocks) != 6 {
		t.Fatalf("ParseMarkdownBlocks count = %d, want 6", len(blocks))
	}
	rtImg, err := RenderRichTextImage(RichTextRequest{Blocks: blocks, Width: 480, Padding: 24, FontSize: 16})
	if err != nil || rtImg == nil {
		t.Fatalf("RenderRichTextImage markdown failed: %v", err)
	}
	ssImg, err := RenderScreenshot(src, ScreenshotRequest{
		Padding: 24, Radius: 12, BorderWidth: 2, WindowStyle: "macos_dark", WindowTitle: "Demo",
	})
	if err != nil || ssImg.Bounds().Dy() <= 64+48 {
		t.Fatalf("RenderScreenshot window chrome failed: err=%v", err)
	}
	styled := StyleCutoutImage(src, CutoutStyleOptions{
		BackgroundMode: "solid", BackgroundHex: "#438EDB", IDPhotoPreset: "1inch", OutlineWidth: 3, Shadow: true,
	})
	if styled == nil || styled.Bounds().Dx() != 295 || styled.Bounds().Dy() != 413 {
		t.Fatalf("StyleCutoutImage 1inch failed: %v", styled.Bounds())
	}
}

func TestAuditFixesRegressions(t *testing.T) {
	dir := t.TempDir()

	// 1. Screenshot macOS chrome must draw traffic light red dot (not degenerate ellipse).
	src := benchNRGBA(160, 100)
	ss, err := RenderScreenshot(src, ScreenshotRequest{Padding: 16, Radius: 10, WindowStyle: "macos", WindowTitle: "Demo"})
	if err != nil {
		t.Fatal(err)
	}
	ssNRGBA := asNRGBA(ss)
	foundRedDot := false
	for y := 0; y < ssNRGBA.Bounds().Dy(); y++ {
		for x := 0; x < ssNRGBA.Bounds().Dx(); x++ {
			c := ssNRGBA.NRGBAAt(x, y)
			if c.R > 240 && c.G < 110 && c.B < 100 && c.A > 200 {
				foundRedDot = true
				break
			}
		}
		if foundRedDot {
			break
		}
	}
	if !foundRedDot {
		t.Fatal("macOS window chrome missing red traffic-light dot")
	}

	// 2. drawAlphaShadow on opaque mask must feather outside the original bounds.
	shadowCanvas := image.NewNRGBA(image.Rect(0, 0, 120, 120))
	solidMask := make([]uint8, 40*40)
	for i := range solidMask {
		solidMask[i] = 255
	}
	drawAlphaShadow(shadowCanvas, solidMask, 40, 40, 40, 40, 8, 0.5)
	if shadowCanvas.NRGBAAt(36, 60).A == 0 {
		t.Fatal("drawAlphaShadow did not feather outward past opaque mask edge")
	}

	// 3. CreateAnimationFromImages with format="apng" must produce .apng, not downgrade to .gif.
	f1 := filepath.Join(dir, "f1.png")
	f2 := filepath.Join(dir, "f2.png")
	if err := codec.Save(src, f1, codec.SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := codec.Save(src, f2, codec.SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	apngOut := filepath.Join(dir, "anim.apng")
	ar := CreateAnimationFromImages(context.Background(), []string{f1, f2}, apngOut, "apng", 5, 0, 80, 0)
	if !ar.Success || filepath.Ext(ar.OutputPath) != ".apng" {
		t.Fatalf("CreateAnimationFromImages apng failed: %+v", ar)
	}

	// 4. CropBox pure AutoTrim (RatioW=0, RatioH=0) must succeed.
	trimIn := filepath.Join(dir, "trim.png")
	padded := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	for y := 10; y < 30; y++ {
		for x := 10; x < 30; x++ {
			padded.SetNRGBA(x, y, color.NRGBA{200, 50, 50, 255})
		}
	}
	if err := codec.Save(padded, trimIn, codec.SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	tr := CropBox(CropRequest{InputPath: trimIn, OutputPath: filepath.Join(dir, "trimmed.png"), AutoTrim: true})
	if !tr.Success || tr.Width != 20 || tr.Height != 20 {
		t.Fatalf("CropBox pure AutoTrim failed: %+v", tr)
	}

	// 5. Truncated PNG metadata stripping must fail (fall back) instead of writing corrupted bytes.
	if _, serr := stripPNGMetadata([]byte{137, 80, 78, 71, 13, 10, 26, 10}); serr == nil {
		t.Fatal("stripPNGMetadata accepted PNG missing IEND")
	}

	// 6. computeDHash must distinguish two different transparent black silhouettes.
	silA := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	silB := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 8; y < 56; y++ {
		for x := 8; x < 24; x++ {
			silA.SetNRGBA(x, y, color.NRGBA{0, 0, 0, 255})
		}
		for x := 40; x < 56; x++ {
			silB.SetNRGBA(x, y, color.NRGBA{0, 0, 0, 255})
		}
	}
	if computeDHash(silA) == computeDHash(silB) {
		t.Fatal("computeDHash collapsed distinct transparent black silhouettes to same hash")
	}

	// 7. Compress smallest must never overwrite input file even when OutputPath matches InputPath.
	inWebP := filepath.Join(dir, "same.webp")
	if err := codec.Save(src, inWebP, codec.SaveOptions{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	overRes := Compress(CompressRequest{InputPath: inWebP, OutputPath: inWebP, Format: "smallest", Quality: 70})
	if overRes.Success && overRes.OutputPath == inWebP {
		t.Fatalf("Compress smallest overwrote input file: %+v", overRes)
	}
}
