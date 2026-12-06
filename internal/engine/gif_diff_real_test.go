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
	for i, frame := range played {
		gap := worstChannelGap(frame, anim.Frames[i].Image)
		if gap > worstOverall {
			worstOverall = gap
		}
	}
	fmt.Printf("%d 帧 %dx%d，差分回放 vs 源帧，最差通道差 = %d（容差 %d）\n",
		len(played), anim.Width, anim.Height, worstOverall, gifDiffTolerance)

	// 容差 6 + 调色板量化（8 位通道 256 色，最坏约 32）。
	if worstOverall > gifDiffTolerance+32 {
		t.Fatalf("回放与源帧相差 %d 级，超过容差 + 量化误差", worstOverall)
	}
}
