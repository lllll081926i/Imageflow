package engine

// gif_alpha_test.go 固定 LUT 的 alpha 语义。
//
// 这是 2026-12 审计中发现的一个真 bug：为提速引入的 5-5-5 位 LUT 用 RGB 做键，
// 不含 alpha。同一 RGB 桶里若先出现透明像素，整桶都会被判成透明。
//
// 受害路径不是罕见的：一张「RGB 恒定、alpha 从左到右渐变」的抗锯齿边缘，被转成
// GIF 时所有像素都落在同一个 RGB 桶里，结果整帧实色区域被抹成透明（实测 32 列
// 全部透明）。反过来，实色先入桶时透明像素会被判成实色，播放器里显出色块。

import (
	"image"
	"image/color"
	"image/gif"
	"os"
	"testing"
)

// writeIndexedGIF 造一个带透明像素的 GIF 输入，供透明度回归测试使用。
//
// GIF 只有「全透明 / 全不透明」两种 alpha，所以这里用索引 0 作透明键，并用棋盘
// 分布保证每个色都出现。
func writeIndexedGIF(t *testing.T, path string) {
	t.Helper()
	palette := color.Palette{
		color.NRGBA{},                           // 索引 0：透明键
		color.NRGBA{R: 255, G: 0, B: 0, A: 255}, // 红
		color.NRGBA{R: 0, G: 255, B: 0, A: 255}, // 绿
		color.NRGBA{R: 0, G: 0, B: 255, A: 255}, // 蓝
	}
	const w, h, n = 8, 8, 3
	out := &gif.GIF{LoopCount: 0}
	for i := 0; i < n; i++ {
		frame := image.NewPaletted(image.Rect(0, 0, w, h), palette)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				frame.SetColorIndex(x, y, uint8((x+y+i)%4))
			}
		}
		out.Image = append(out.Image, frame)
		out.Delay = append(out.Delay, 10)
	}
	out.Config = image.Config{ColorModel: palette, Width: w, Height: h}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := gif.EncodeAll(file, out); err != nil {
		t.Fatal(err)
	}
}

// TestLUTKeepsTransparencyWhenTransparentComesFirst 复现最坏顺序：透明像素先入桶。
func TestLUTKeepsTransparencyWhenTransparentComesFirst(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 1))
	// 四个像素的 RGB 都落在同一个 5-5-5 桶里（相差不超过 7）。
	img.SetNRGBA(0, 0, color.NRGBA{R: 120, G: 60, B: 200, A: 0})
	img.SetNRGBA(1, 0, color.NRGBA{R: 121, G: 61, B: 201, A: 255})
	img.SetNRGBA(2, 0, color.NRGBA{R: 122, G: 62, B: 202, A: 255})
	img.SetNRGBA(3, 0, color.NRGBA{R: 120, G: 62, B: 199, A: 255})

	paletted := toPaletted(img, 64)
	index := paletted.Pix[paletted.PixOffset(0, 0)]
	if _, _, _, a := paletted.Palette[index].RGBA(); a != 0 {
		t.Fatalf("透明像素被 LUT 判成了实色")
	}
	for x := 1; x < 4; x++ {
		index := paletted.Pix[paletted.PixOffset(x, 0)]
		if _, _, _, a := paletted.Palette[index].RGBA(); a == 0 {
			t.Fatalf("x=%d 的实色像素被判成了透明（索引 %d）", x, index)
		}
	}
}

// TestLUTKeepsTransparencyWhenOpaqueComesFirst 复现反顺序：实色先入桶。
func TestLUTKeepsTransparencyWhenOpaqueComesFirst(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	img.SetNRGBA(0, 0, color.NRGBA{R: 120, G: 60, B: 200, A: 255})
	img.SetNRGBA(1, 0, color.NRGBA{R: 121, G: 61, B: 201, A: 0})
	img.SetNRGBA(2, 0, color.NRGBA{R: 122, G: 62, B: 202, A: 0})

	paletted := toPaletted(img, 64)
	if index := paletted.Pix[paletted.PixOffset(0, 0)]; func() bool {
		_, _, _, a := paletted.Palette[index].RGBA()
		return a == 0
	}() {
		t.Fatal("实色像素被判成了透明")
	}
	for x := 1; x < 3; x++ {
		index := paletted.Pix[paletted.PixOffset(x, 0)]
		if _, _, _, a := paletted.Palette[index].RGBA(); a != 0 {
			t.Fatalf("x=%d 的透明像素被判成了实色", x)
		}
	}
}

// TestSemiTransparentGradientKeepsBothHalves 是最贴近真实素材的形态。
//
// 抗锯齿边缘的特征：RGB 恒定，只有 alpha 渐变。全部像素落在同一个 RGB 桶里，
// 是 LUT alpha 碰撞的最坏输入。
func TestSemiTransparentGradientKeepsBothHalves(t *testing.T) {
	const size = 32
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			alpha := uint8(x * 255 / (size - 1))
			i := img.PixOffset(x, y)
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 100, 140, 200, alpha
		}
	}
	paletted := toPaletted(img, 80)

	transparent, opaque := 0, 0
	for x := 0; x < size; x++ {
		index := paletted.Pix[paletted.PixOffset(x, size/2)]
		if _, _, _, a := paletted.Palette[index].RGBA(); a == 0 {
			transparent++
		} else {
			opaque++
		}
	}
	// 左半 alpha<128 应透明，右半应实色。
	if transparent == 0 {
		t.Fatal("整幅被抹成实色：透明区域消失了")
	}
	if opaque == 0 {
		t.Fatal("整幅被抹成透明：实色区域消失了")
	}
}

// TestReencodeGIFPreservesTransparency 走完整链路：GIF → 压缩 → GIF。
func TestReencodeGIFPreservesTransparency(t *testing.T) {
	dir := t.TempDir()
	src := dir + "/src.gif"
	dst := dir + "/dst.gif"
	writeIndexedGIF(t, src)

	result := RunGIF(GIFRequest{
		Action:       "compress",
		InputPath:    src,
		OutputPath:   dst,
		OutputFormat: "gif",
		Quality:      80,
		ApplyLoop:    true,
	})
	if !result.Success {
		t.Fatalf("压缩失败：%s", result.Error)
	}
	played, _ := playGIF(t, dst)
	if len(played) == 0 {
		t.Fatal("产物没有帧")
	}
	transparent, opaque := 0, 0
	for y := 0; y < played[0].Bounds().Dy(); y++ {
		for x := 0; x < played[0].Bounds().Dx(); x++ {
			if played[0].Pix[played[0].PixOffset(x, y)+3] == 0 {
				transparent++
			} else {
				opaque++
			}
		}
	}
	if transparent == 0 || opaque == 0 {
		t.Fatalf("透明/实色没有被保留：透明 %d，实色 %d", transparent, opaque)
	}
}
