package engine

// 第二轮审查：差分编码在真实视频上的回放保真度。

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
)

// TestAuditDiffPlaybackOnRealVideo 把真实视频转成 GIF 后回放，逐帧与源帧比较。
//
// 合成动画能钉住机制，但真实视频的颜色分布（大片近似色 + 局部运动）才是差分的
// 真实工作环境。这里用真实样本检查：回放结果不能偏离源帧超过容差 + 量化误差。
func TestAuditDiffPlaybackOnRealVideo(t *testing.T) {
	anim, err := LoadAnimationContext(context.Background(), testVideo(t), 8)
	if err != nil {
		t.Fatal(err)
	}
	if err := resizeFrames(anim, GIFRequest{Width: 240}); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "diff.gif")
	if err := writeGIFDiffContext(context.Background(), anim, target, 90); err != nil {
		t.Fatal(err)
	}
	played, _ := playGIF(t, target)
	if len(played) != len(anim.Frames) {
		t.Fatalf("帧数不符：解回 %d，源 %d 帧", len(played), len(anim.Frames))
	}

	worstOverall := 0
	var total int64
	for i, frame := range played {
		src := anim.Frames[i].Image
		baseline := toPaletted(src, gifColorsForQuality(90))
		if gap := worstChannelGap(frame, baseline); gap > gifDiffTolerance {
			t.Fatalf("第 %d 帧差分误差 %d", i, gap)
		}
		for y := 0; y < anim.Height; y++ {
			for x := 0; x < anim.Width; x++ {
				r, g, b, _ := frame.At(x, y).RGBA()
				sr, sg, sb, _ := src.At(x, y).RGBA()
				total += int64(channelGap(uint8(r>>8), uint8(sr>>8)) + channelGap(uint8(g>>8), uint8(sg>>8)) + channelGap(uint8(b>>8), uint8(sb>>8)))
			}
		}
		gap := worstChannelGap(frame, src)
		if gap > worstOverall {
			worstOverall = gap
		}
	}
	fmt.Printf("%d 帧 %dx%d，差分回放 vs 源帧，最差通道差 = %d（容差 %d）\n",
		len(played), anim.Width, anim.Height, worstOverall, gifDiffTolerance)

	// 量化误差与源图颜色分布有关，另测全片平均绝对通道误差。
	if mean := float64(total) / float64(len(played)*anim.Width*anim.Height*3); mean > 8 {
		t.Fatalf("平均通道误差 %.2f", mean)
	}
}
