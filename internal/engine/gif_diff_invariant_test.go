package engine

// 第二轮审查：帧数上限的边界与透明索引的保证。

import (
	"fmt"
	"image"
	"testing"
)

// TestAuditTransparentIndexZeroAssumption 固定：toPaletted 无条件保留索引 0 为透明键。
//
// gif_diff.go 把「未变化」的像素写成索引 0。若某个调色板把实色放在索引 0，所有
// 未变化的像素都会被画成那种颜色，差分机制就变成「把静止区域涂成索引 0 的颜色」。
func TestAuditTransparentIndexZeroAssumption(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 180, 60, 90, 255
	}
	p := toPaletted(colorPaletteImage(img), 64)
	_, _, _, a0 := p.Palette[0].RGBA()
	if a0 != 0 {
		t.Fatalf("全实色图的索引 0 不透明（%v）：差分会把静止像素涂成实色", p.Palette[0])
	}
}

// TestAuditFrameCapAtSizeBoundary 固定：尺寸恰好在像素上限时，帧数上限不低于 2。
func TestAuditFrameCapAtSizeBoundary(t *testing.T) {
	for _, c := range []struct{ w, h int }{
		{4000, 3000},
		{4000, 3001},
		{3840, 2160},
	} {
		err := checkMP4Size(c.w, c.h)
		cap := mp4FrameCap(c.w, c.h)
		fmt.Printf("%5d×%-5d = %6d 万像素  过尺寸检查=%v  帧数上限=%d\n",
			c.w, c.h, c.w*c.h/10000, err == nil, cap)
		if cap < 2 {
			t.Fatalf("%dx%d 的帧数上限 %d < 2", c.w, c.h, cap)
		}
	}
}

// colorPaletteImage 是 toPaletted 的适配器：测试直接给 *image.NRGBA 即可。
func colorPaletteImage(img *image.NRGBA) image.Image { return img }
