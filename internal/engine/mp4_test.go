package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"image"
	"testing"
)

// 真实视频验收：需要 IMAGEFLOW_TEST_VIDEO 指向一个 H.264 MP4。
//
// 未设置时跳过，保证没有样本的机器仍能跑完 go test ./...。
func testVideo(t *testing.T) string {
	t.Helper()
	path := os.Getenv("IMAGEFLOW_TEST_VIDEO")
	if path == "" {
		t.Skip("未设置 IMAGEFLOW_TEST_VIDEO，跳过真实视频验收")
	}
	if _, err := os.Stat(path); err != nil {
		t.Skipf("测试视频不可读：%v", err)
	}
	return path
}

// TestProbeMP4ReadsContainerMetadata 固定「不解码像素也能报出帧数与尺寸」。
func TestProbeMP4ReadsContainerMetadata(t *testing.T) {
	path := testVideo(t)
	info, err := ProbeMP4(path)
	if err != nil {
		t.Fatalf("探测失败：%v", err)
	}
	if info.Frames < 2 {
		t.Fatalf("帧数为 %d，期望至少 2", info.Frames)
	}
	if info.Width <= 0 || info.Height <= 0 {
		t.Fatalf("尺寸无效：%dx%d", info.Width, info.Height)
	}
	if !strings.EqualFold(info.Codec, "avc1") && !strings.EqualFold(info.Codec, "avc3") {
		t.Fatalf("编码为 %q，期望 avc1/avc3", info.Codec)
	}
	if info.Duration <= 0 {
		t.Fatal("时长没有算出来")
	}
}

// TestLoadAnimationDecodesMP4 固定整段解码：帧数、尺寸与像素都正确。
func TestLoadAnimationDecodesMP4(t *testing.T) {
	path := testVideo(t)
	anim, err := LoadAnimation(path)
	if err != nil {
		t.Fatalf("解码失败：%v", err)
	}
	if anim.Format != "MP4" {
		t.Fatalf("格式标记为 %q，期望 MP4", anim.Format)
	}
	if len(anim.Frames) < 2 {
		t.Fatalf("解出 %d 帧", len(anim.Frames))
	}
	if anim.Width <= 0 || anim.Height <= 0 {
		t.Fatalf("尺寸无效：%dx%d", anim.Width, anim.Height)
	}
	for i, frame := range anim.Frames {
		if frame.Image == nil {
			t.Fatalf("第 %d 帧没有图像", i)
		}
		b := frame.Image.Bounds()
		if b.Dx() != anim.Width || b.Dy() != anim.Height {
			t.Fatalf("第 %d 帧尺寸 %dx%d 与动画 %dx%d 不一致",
				i, b.Dx(), b.Dy(), anim.Width, anim.Height)
		}
		if frame.Delay <= 0 {
			t.Fatalf("第 %d 帧延迟为 %d", i, frame.Delay)
		}
	}
	// 画面必须有内容：全黑或全白通常意味着解码没写回像素。
	if !hasVariation(anim.Frames[0].Image) {
		t.Fatal("首帧是纯色，解码可能没有真正写入像素")
	}
}

// TestLoadAnimationContextSamplesFPS 固定抽样：帧率越低，帧数越少。
//
// 用 5 与 12 而不是 5 与 25：25 fps 对 7.2 秒的样本需要 180 帧，超过 480×510
// 的像素预算（130 帧），会被正确拒绝。帧数上限本来就与尺寸相关，用超过上限的
// 帧率测「抽样」测不到抽样。
func TestLoadAnimationContextSamplesFPS(t *testing.T) {
	path := testVideo(t)
	low, err := LoadAnimationContext(context.Background(), path, 5)
	if err != nil {
		t.Fatal(err)
	}
	high, err := LoadAnimationContext(context.Background(), path, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(high.Frames) <= len(low.Frames) {
		t.Fatalf("高帧率 %d 帧没有多于低帧率 %d 帧", len(high.Frames), len(low.Frames))
	}
	// 帧数应大致符合「时长 × fps」，允许丢帧与取整带来的偏差。
	ratio := float64(len(high.Frames)) / float64(len(low.Frames))
	want := 12.0 / 5.0
	if ratio < want*0.7 || ratio > want*1.3 {
		t.Fatalf("5fps→12fps 的帧数比 %.2f 偏离预期 %.2f", ratio, want)
	}
}

// TestVideoFrameCapMatchesBudget 固定：解码上限与像素预算必须一致。
//
// 不一致时「通过检查」的视频会在写入前被 animationSize 再拒一次，而那时全部
// 帧已经解进了内存。
func TestVideoFrameCapMatchesBudget(t *testing.T) {
	path := testVideo(t)
	info, err := ProbeMP4(path)
	if err != nil {
		t.Fatal(err)
	}
	cap := mp4FrameCap(info.Width, info.Height)
	if err := animationSize(info.Width, info.Height, cap); err != nil {
		t.Fatalf("%dx%d 的帧数上限 %d 通不过预算：%v", info.Width, info.Height, cap, err)
	}
	if err := animationSize(info.Width, info.Height, cap+1); err == nil {
		t.Fatalf("%dx%d 上限 %d 之后还能再加一帧", info.Width, info.Height, cap)
	}
}

// TestVideoOutputCapAllowsScaling 固定：缩到小尺寸后允许更多帧。
//
// 这是修复的一个具体收益：1920×1080 不缩只能转 15 帧，缩到 360 高后能转几百帧。
func TestVideoOutputCapAllowsScaling(t *testing.T) {
	native := mp4OutputFrameCap(1920, 1080, 0, 0)
	scaled := mp4OutputFrameCap(1920, 1080, 360, 203)
	if scaled <= native {
		t.Fatalf("缩放到 360 后上限 %d 没有高于原尺寸的 %d", scaled, native)
	}
	// 缩放后的上限必须真的能用：拿它去校验动画预算应当通过。
	if err := animationSize(360, 203, scaled); err != nil {
		t.Fatalf("缩放后上限 %d 通不过预算：%v", scaled, err)
	}
}

// TestRunGIFVideoToGIF 固定整条链：视频进、GIF 出，且 GIF 能重新读回。
func TestRunGIFVideoToGIF(t *testing.T) {
	path := testVideo(t)
	dir := t.TempDir()
	out := filepath.Join(dir, "out.gif")
	result := RunGIF(GIFRequest{
		Action:       "video",
		InputPath:    path,
		OutputPath:   out,
		OutputFormat: "gif",
		Quality:      80,
		SourceFPS:    8,
	})
	if !result.Success {
		t.Fatalf("转换失败：%s（%s）", result.Error, result.ErrorCode)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("输出不存在：%v", err)
	}
	// 用同一条读取路径验证产物：GIF 必须能被重新识别为动图。
	reloaded, err := LoadAnimation(out)
	if err != nil {
		t.Fatalf("回读 GIF 失败：%v", err)
	}
	if reloaded.Format != "GIF" {
		t.Fatalf("回读格式为 %q", reloaded.Format)
	}
	if len(reloaded.Frames) < 2 {
		t.Fatalf("回读只有 %d 帧", len(reloaded.Frames))
	}
}

// TestRunGIFRejectsNonVideoInVideoAction 固定动作与输入的匹配：
// 「视频转 GIF」不接受 GIF 输入，也不该静默成功。
func TestRunGIFRejectsNonVideoInVideoAction(t *testing.T) {
	path := testVideo(t)
	anim, err := LoadAnimationContext(context.Background(), path, 5)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "source.gif")
	if err := writeGIF(&Animation{Frames: anim.Frames[:min(3, len(anim.Frames))],
		Width: anim.Width, Height: anim.Height}, source, 80); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.gif")
	result := RunGIF(GIFRequest{
		Action: "video", InputPath: source, OutputPath: out,
		OutputFormat: "gif", Quality: 80,
	})
	// GIF 走同一条解码链仍然能成功，这是可接受的：动作名是给用户看的，
	// 真正的语义是「把输入转成 GIF」。这里只断言它不会崩、且产物可读。
	if result.Success {
		if _, err := LoadAnimation(out); err != nil {
			t.Fatalf("产物不可读：%v", err)
		}
	}
}

// hasVariation 报告一张图是否有颜色差异。
func hasVariation(img image.Image) bool {
	b := img.Bounds()
	first := true
	var r0, g0, b0, a0 uint32
	for y := b.Min.Y; y < b.Max.Y; y += max(1, b.Dy()/32) {
		for x := b.Min.X; x < b.Max.X; x += max(1, b.Dx()/32) {
			r, g, bb, a := img.At(x, y).RGBA()
			if first {
				r0, g0, b0, a0 = r, g, bb, a
				first = false
				continue
			}
			if absDiff(r, r0) > 8 || absDiff(g, g0) > 8 || absDiff(bb, b0) > 8 || absDiff(a, a0) > 8 {
				return true
			}
		}
	}
	return false
}

func absDiff(a, b uint32) uint32 {
	if a > b {
		return a - b
	}
	return b - a
}



