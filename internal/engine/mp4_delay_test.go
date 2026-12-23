package engine

// 第二轮审查：GIF 帧延迟的取整。

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"
)

// TestVideoFrameDelaysPreserveDuration 固定：产物的总时长与视频一致。
//
// 修前的做法是每帧延迟恒为 100/fps（整数除法）。12 fps 得 8 cs，比真实间隔 8.33\n// 短 4%；15 fps 得 6 cs，短 10%。整段 GIF 因此比视频快，10 秒的视频提前 1 秒结束。
//
// 修后按相邻帧的时间戳算延迟：12 fps 得到 8,8,9,8,8,9…，总时长精确。
func TestVideoFrameDelaysPreserveDuration(t *testing.T) {
	path := testVideo(t)
	info, err := ProbeMP4(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, fps := range []int{12, 15} {
		anim, err := LoadAnimationContext(context.Background(), path, fps)
		if err != nil {
			t.Fatal(err)
		}
		total := 0
		for _, f := range anim.Frames {
			total += f.Delay
		}
		got := time.Duration(total) * time.Millisecond
		want := time.Duration(info.Duration * float64(time.Second))
		deviation := (float64(got) - float64(want)) / float64(want) * 100
		fmt.Printf("%2d fps  %3d 帧  GIF 时长 %v  视频时长 %v  偏差 %+.1f%%  延迟序列 %v…\n",
			fps, len(anim.Frames), got.Round(10*time.Millisecond), want.Round(10*time.Millisecond),
			deviation, delaysOf(anim, 6))
		// 末帧没有「下一帧」，沿用前一间隔，所以 GIF 比视频多停一拍（一个间隔）
		// 是正确行为。只有「比视频短」才是问题：说明整段被加速了。
		oneFrame := time.Second / time.Duration(fps)
		if diff := got - want; diff > oneFrame+20*time.Millisecond || diff < -20*time.Millisecond {
			t.Fatalf("%d fps 的 GIF 时长 %v 与视频 %v 相差 %v（应在 0 到一帧之间）", fps, got, want, diff)
		}
	}
}

func delaysOf(a *Animation, n int) []int {
	out := make([]int, 0, n)
	for i := 0; i < n && i < len(a.Frames); i++ {
		out = append(out, a.Frames[i].Delay)
	}
	return out
}

// TestDelaySequenceRoundsToTimestamps 固定：12 fps 的延迟序列必须含 9，不能全是 8。
//
// 全是 8 就回到了修前的行为：每帧少 0.33 cs，整段快 4%。
func TestDelaySequenceRoundsToTimestamps(t *testing.T) {
	anim, err := LoadAnimationContext(context.Background(), testVideo(t), 12)
	if err != nil {
		t.Fatal(err)
	}
	hasNine := false
	for _, f := range anim.Frames {
		if f.Delay == 90 {
			hasNine = true
			break
		}
	}
	if !hasNine {
		t.Fatal("12 fps 的延迟序列全是 80 ms：按时间戳取整没有生效")
	}
}

// TestSameFPSHasNoJitter 固定：目标帧率等于源帧率时一帧对一帧，延迟不抖。
//
// 源视频的解码时间戳间隔是 60/70 ms 交替（平均 66.7）。若严格要求 at >= 网格，
// 略早于网格的帧会被跳过、下一帧再补上，延迟出现 60,140,60,140 的抖动。
func TestSameFPSHasNoJitter(t *testing.T) {
	info, err := ProbeMP4(testVideo(t))
	if err != nil {
		t.Fatal(err)
	}
	fps := int(math.Round(float64(info.Frames) / info.Duration))
	anim, err := loadMP4(context.Background(), testVideo(t), fps, 0, 360)
	if err != nil {
		t.Fatal(err)
	}
	// 一帧对一帧：帧数应等于源帧数。
	if len(anim.Frames) != info.Frames {
		t.Fatalf("%d fps 应收满 %d 帧，实得 %d", fps, info.Frames, len(anim.Frames))
	}
	// 相邻延迟之差不得超过 20 ms（60,70,60,70 可以，60,140,60,140 不行）。
	for i := 1; i < len(anim.Frames); i++ {
		gap := anim.Frames[i].Delay - anim.Frames[i-1].Delay
		if gap > 20 || gap < -20 {
			t.Fatalf("第 %d 帧延迟 %d → %d，抖动过大", i-1, anim.Frames[i-1].Delay, anim.Frames[i].Delay)
		}
	}
}
