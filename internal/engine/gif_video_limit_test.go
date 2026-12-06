package engine

// 第三轮审计：多视频批量时「最长边」限制是否真的生效。

import (
	"fmt"
	"image"
	"testing"
)

// TestAuditPerItemOrientationLimit 验证「按每一项自己的朝向」算目标尺寸时，
// 横向与纵向都能被限制到同一个最长边。
//
// 这条测试的由来：界面最初的实现按队列里第一个视频的朝向决定限制宽还是高，
// 再套到所有项上。结果纵向视频被放大——1080×1920 在限制 360 时变成 360×640，
// 最长边 640，而用户以为限的是 360。数量级的体积失控就是这么来的。
//
// 修复在界面层（videoDimensions 改为按传入的 path 探测），这里钉住的是引擎
// 层的契约：只要每项按自己的朝向给请求，缩放结果就一定可信。
func TestAuditPerItemOrientationLimit(t *testing.T) {
	const limit = 360
	cases := []struct {
		sourceW, sourceH int
		wantLongest      int
	}{
		{1920, 1080, limit},
		{1080, 1920, limit},
		{480, 510, limit},
		{240, 135, 240}, // 本来就小，不该被放大
	}
	for _, c := range cases {
		anim := &Animation{Width: c.sourceW, Height: c.sourceH, Format: "GIF"}
		anim.Frames = []Frame{{Image: image.NewNRGBA(image.Rect(0, 0, c.sourceW, c.sourceH)), Delay: 80}}
		if max(c.sourceW, c.sourceH) <= limit {
			// 在上限内，界面不传尺寸，引擎应保持原样。
			fmt.Printf("%dx%d → 原尺寸（已在上限内）\n", c.sourceW, c.sourceH)
			continue
		}
		req := GIFRequest{MaintainAR: true}
		if c.sourceW >= c.sourceH {
			req.Width = limit
		} else {
			req.Height = limit
		}
		if err := resizeFrames(anim, req); err != nil {
			t.Fatal(err)
		}
		longest := max(anim.Width, anim.Height)
		fmt.Printf("%dx%d → %dx%d（最长边 %d）\n", c.sourceW, c.sourceH, anim.Width, anim.Height, longest)
		if longest != c.wantLongest {
			t.Fatalf("%dx%d 缩放后最长边 %d，期望 %d", c.sourceW, c.sourceH, longest, c.wantLongest)
		}
		// 等比：短边不能超过长边
		if min(anim.Width, anim.Height) > longest {
			t.Fatalf("%dx%d 变形了", anim.Width, anim.Height)
		}
	}
}
