package engine

import (
	"fmt"
	"image"
	"image/color"
	"strings"
)

// AnalysisSummary renders a plain-text report of an analysis result for copying.
func AnalysisSummary(res AnalysisResult) string {
	if res.Width == 0 || res.Height == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "尺寸：%d × %d\n", res.Width, res.Height)
	fmt.Fprintf(&b, "平均亮度：%.1f\n", res.MeanLuma)
	fmt.Fprintf(&b, "过曝像素：%d\n", res.OverexposedPixels)
	fmt.Fprintf(&b, "纯黑像素：%d\n", res.UnderexposedPixels)
	fmt.Fprintf(&b, "半透明像素：%d\n", res.TransparentPixels)
	if res.UniqueColors < 0 {
		b.WriteString("不同颜色数：100 万+\n")
	} else {
		fmt.Fprintf(&b, "不同颜色数：%d\n", res.UniqueColors)
	}
	if res.Sampled {
		b.WriteString("取样：已按步长抽样\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// AnalysisCSV renders per-bin histograms for the enabled channels (mask bits:
// 1 luma, 2 red, 4 green, 8 blue, 16 alpha).
func AnalysisCSV(res AnalysisResult, mask uint8) string {
	var b strings.Builder
	b.WriteString("bin,luma,red,green,blue,alpha\n")
	for i := 0; i < 256; i++ {
		col := func(bit uint8, h Histogram) int {
			if mask&bit == 0 {
				return 0
			}
			return int(h[i])
		}
		fmt.Fprintf(&b, "%d,%d,%d,%d,%d,%d\n", i,
			col(1, res.Luma), col(2, res.Red), col(4, res.Green), col(8, res.Blue), col(16, res.Alpha))
	}
	return b.String()
}

// HistogramImage draws the enabled histogram channels on a dark canvas suitable
// for exporting from the analysis page.
func HistogramImage(res AnalysisResult, logY bool, mask uint8, width, height int) image.Image {
	if width < 16 {
		width = 16
	}
	if height < 16 {
		height = 16
	}
	bg := color.NRGBA{R: 24, G: 24, B: 27, A: 255}
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for i := 0; i+4 <= len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = bg.R, bg.G, bg.B, bg.A
	}
	type series struct {
		bit  uint8
		data Histogram
		col  color.NRGBA
	}
	all := []series{
		{1, res.Luma, color.NRGBA{R: 245, G: 245, B: 247, A: 255}},
		{2, res.Red, color.NRGBA{R: 239, G: 68, B: 68, A: 255}},
		{4, res.Green, color.NRGBA{R: 34, G: 197, B: 94, A: 255}},
		{8, res.Blue, color.NRGBA{R: 59, G: 130, B: 246, A: 255}},
		{16, res.Alpha, color.NRGBA{R: 156, G: 163, B: 175, A: 255}},
	}
	active := make([]series, 0, len(all))
	peak := 0
	for _, s := range all {
		if mask&s.bit == 0 {
			continue
		}
		d := s.data
		if logY {
			d = d.LogScaled()
		}
		if p := int(d.HistogramPeak()); p > peak {
			peak = p
		}
		s.data = d
		active = append(active, s)
	}
	if peak <= 0 {
		return img
	}
	top, bottom := 8, height-8
	innerH := bottom - top
	if innerH <= 0 {
		return img
	}
	binW := float64(width) / 256.0
	for _, s := range active {
		for bin := 0; bin < 256; bin++ {
			h := int(float64(s.data[bin])/float64(peak)*float64(innerH) + 0.5)
			if h <= 0 {
				continue
			}
			x0 := int(float64(bin) * binW)
			x1 := max(x0+1, int(float64(bin+1)*binW+0.5))
			if x1 > width {
				x1 = width
			}
			for x := x0; x < x1; x++ {
				for y := bottom - h; y < bottom; y++ {
					if y < 0 || y >= height {
						continue
					}
					// 半透明叠加，让多通道重叠时仍能分辨。
					o := y*img.Stride + x*4
					a := float64(s.col.A) * 0.55 / 255.0
					img.Pix[o] = blendByte(bg.R, s.col.R, a)
					img.Pix[o+1] = blendByte(bg.G, s.col.G, a)
					img.Pix[o+2] = blendByte(bg.B, s.col.B, a)
				}
			}
		}
	}
	return img
}

func blendByte(dst, src uint8, k float64) uint8 {
	v := float64(dst)*(1-k) + float64(src)*k
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v + 0.5)
}
