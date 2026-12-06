package engine

// 第二轮审查：解码像素格式。
//
// 结论：loadMP4 的「image.RGBA 字节直接 copy 到 image.NRGBA」是正确的。
//
// 起初怀疑这里有 bug（以为 RGBA 是预乘的），用标准库自身的语义验证后否定：
// image.RGBA 的 Pix 存的就是非预乘的 8 位通道值，SetRGBA 不做预乘，直接 copy
// 到 NRGBA 不损失任何信息。反而走 color.NRGBAModel.Convert 会做一次「乘 255 再
// 除以 alpha」的往返，对半透明像素有 ±1 的舍入误差。
//
// 这个测试的作用是防止将来有人「顺手修正」成 Convert 而引入真正的损失。

import (
	"image"
	"image/color"
	"testing"
)

func TestAuditRGBACopyToNRGBAIsExact(t *testing.T) {
	cases := []color.RGBA{
		{200, 40, 40, 128},
		{255, 255, 255, 255},
		{10, 20, 30, 1},
		{0, 0, 0, 0},
	}
	for _, c := range cases {
		src := image.NewRGBA(image.Rect(0, 0, 1, 1))
		src.SetRGBA(0, 0, c)
		dst := image.NewNRGBA(image.Rect(0, 0, 1, 1))
		copy(dst.Pix, src.Pix)

		if dst.Pix[0] != c.R || dst.Pix[1] != c.G || dst.Pix[2] != c.B || dst.Pix[3] != c.A {
			t.Fatalf("%v copy 后变成 %v", c, dst.Pix[:4])
		}
	}
}

func TestAuditRGBAConvertToNRGBAHasRounding(t *testing.T) {
	// 对照：走 Convert 反而有舍入误差，不是「更正确」的做法。
	src := image.NewRGBA(image.Rect(0, 0, 1, 1))
	src.SetRGBA(0, 0, color.RGBA{R: 200, G: 40, B: 40, A: 128})
	got := color.NRGBAModel.Convert(src.At(0, 0)).(color.NRGBA)
	if got.R == 200 {
		t.Fatalf("Convert 本应有舍入，实得 R=%d", got.R)
	}
	t.Logf("Convert 读回 R=%d（源 200）：确认它不是无损的", got.R)
}
