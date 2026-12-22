package engine

import (
	"image"
	"strings"
	"testing"
)

func TestAnalysisExportHelpers(t *testing.T) {
	res := AnalysisResult{Width: 120, Height: 90, MeanLuma: 128.5, OverexposedPixels: 3, UnderexposedPixels: 4, TransparentPixels: 5, UniqueColors: 1000}
	res.Luma[128] = 50
	res.Red[100] = 20
	res.Alpha[255] = 80

	summary := AnalysisSummary(res)
	for _, want := range []string{"120 × 90", "128.5", "过曝像素：3", "半透明像素：5", "不同颜色数：1000"} {
		if !strings.Contains(summary, want) {
			t.Errorf("summary missing %q:\n%s", want, summary)
		}
	}
	if AnalysisSummary(AnalysisResult{}) != "" {
		t.Error("empty result summary should be empty")
	}

	csv := AnalysisCSV(res, 0x1F)
	if !strings.HasPrefix(csv, "bin,luma,red,green,blue,alpha\n") {
		t.Fatalf("unexpected CSV header: %q", strings.SplitN(csv, "\n", 2)[0])
	}
	if !strings.Contains(csv, "128,50,0,0,0,0\n") {
		t.Error("CSV missing luma bin 128")
	}
	if !strings.Contains(csv, "255,0,0,0,0,80\n") {
		t.Error("CSV missing alpha bin 255")
	}
	masked := AnalysisCSV(res, 0x02)
	if !strings.Contains(masked, "100,0,20,0,0,0\n") {
		t.Error("masked CSV missing red bin 100")
	}

	img := HistogramImage(res, false, 0x1F, 320, 120).(*image.NRGBA)
	if img.Bounds().Dx() != 320 || img.Bounds().Dy() != 120 {
		t.Fatalf("histogram size = %v", img.Bounds())
	}
	changed := false
	bg := img.NRGBAAt(0, 0)
	for y := 0; y < 120 && !changed; y++ {
		for x := 0; x < 320; x++ {
			if img.NRGBAAt(x, y) != bg {
				changed = true
				break
			}
		}
	}
	if !changed {
		t.Error("histogram image is blank")
	}
}
