package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// 验证界面使用的选区抽样估算。
func TestAuditVolumeEstimate(t *testing.T) {
	anim, err := LoadAnimationContext(context.Background(), testVideo(t), 12)
	if err != nil {
		t.Fatal(err)
	}
	// 与界面默认一致：最长边 360。源视频 480×510 是纵向，限高。
	if err := resizeFrames(anim, GIFRequest{Height: 360}); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "est.gif")
	if err := writeGIF(anim, target, 80); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	size, err := EstimateVideoGIFBytes(context.Background(), testVideo(t), 12, 0, 360, 80, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	estimate := float64(size)
	deviation := (float64(st.Size()) - estimate) / estimate * 100
	fmt.Printf("%dx%d %d 帧  实际 %.2f MB  估算 %.2f MB  偏差 %+.0f%%\n",
		anim.Width, anim.Height, len(anim.Frames),
		float64(st.Size())/(1<<20), estimate/(1<<20), deviation)
	// 宁高勿低：估算偏大会让用户主动调小，偏小则导出后才发现超体积。
	// 允许 -10% 到 +40%。
	if deviation < -10 || deviation > 40 {
		t.Fatalf("估算偏差 %+.0f%% 超出 -10%% 到 +40%%", deviation)
	}
}
