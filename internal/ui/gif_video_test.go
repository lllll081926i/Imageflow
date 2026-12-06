package ui

// GIF 页视频转 GIF 的界面层审计测试。

import (
	"os"
	"path/filepath"
	"testing"
)

// TestVideoDimensionsUsesOwnPath 验证「最长边」是按当前项自己的朝向算的。
//
// 这条测试的由来：videoDimensions 接收 path 却没用它，实际调 videoInfo(a)
// 取「选中项或队列里第一个视频」。批量混入朝向不同的视频时，纵向视频会按第一个
// 横向视频的朝向被限制，结果最长边被放大到 640（期望 360）。
func TestVideoDimensionsUsesOwnPath(t *testing.T) {
	path := os.Getenv("IMAGEFLOW_TEST_VIDEO")
	if path == "" {
		t.Skip("需要 IMAGEFLOW_TEST_VIDEO")
	}
	app := newTestApp(t)
	defer app.CancelStudioWork()
	tool := useTool(t, app, "GIF 工具").(*GIFTool)
	tool.ensure()
	tool.videoMaxSide = 360

	width, height, maintain := tool.videoDimensions(path, app)
	if !maintain {
		t.Fatal("应保持等比")
	}
	// 这条路径必须针对传入的文件的真实尺寸给出限制，不能是 0,0。
	if width == 0 && height == 0 {
		t.Fatalf("没有按 %s 算出尺寸限制（返回 0,0）", filepath.Base(path))
	}
	longest := max(width, height)
	if longest != 360 {
		t.Fatalf("最长边限制为 %.0f，期望 360", longest)
	}
}

// TestVideoDimensionsScalesToLongestSide 验证限制作用于最长边而不是固定宽。
//
// 源视频是纵向（宽 < 高），限制必须落在高上。若固定限宽，纵向视频的高度不受控。
func TestVideoDimensionsScalesToLongestSide(t *testing.T) {
	path := os.Getenv("IMAGEFLOW_TEST_VIDEO")
	if path == "" {
		t.Skip("需要 IMAGEFLOW_TEST_VIDEO")
	}
	app := newTestApp(t)
	defer app.CancelStudioWork()
	tool := useTool(t, app, "GIF 工具").(*GIFTool)
	tool.ensure()
	tool.videoMaxSide = 360

	info := tool.videoInfoFor(path, app)
	if info.Width <= 0 || info.Height <= 0 {
		t.Skip("探测失败，跳过")
	}
	width, height, _ := tool.videoDimensions(path, app)
	if info.Height > info.Width {
		// 纵向：应限高
		if height != 360 || width != 0 {
			t.Fatalf("%dx%d 是纵向视频，应限高，实得 width=%.0f height=%.0f",
				info.Width, info.Height, width, height)
		}
	} else if width != 360 || height != 0 {
		t.Fatalf("%dx%d 是横向视频，应限宽，实得 width=%.0f height=%.0f",
			info.Width, info.Height, width, height)
	}
}

// TestVideoDimensionsNoUpscale 验证本来就小于上限的视频不会被放大。
func TestVideoDimensionsNoUpscale(t *testing.T) {
	path := os.Getenv("IMAGEFLOW_TEST_VIDEO")
	if path == "" {
		t.Skip("需要 IMAGEFLOW_TEST_VIDEO")
	}
	app := newTestApp(t)
	defer app.CancelStudioWork()
	tool := useTool(t, app, "GIF 工具").(*GIFTool)
	tool.ensure()
	// 设一个很大的上限：视频必然小于它
	tool.videoMaxSide = 4000
	width, height, _ := tool.videoDimensions(path, app)
	if width != 0 || height != 0 {
		t.Fatalf("上限大于源尺寸时不应缩放，实得 %.0f x %.0f", width, height)
	}
}

// TestVideoMaxSideDefaults 验证默认最长边是 360（体积与清晰度的折中）。
func TestVideoMaxSideDefaults(t *testing.T) {
	app := newTestApp(t)
	defer app.CancelStudioWork()
	tool := useTool(t, app, "GIF 工具").(*GIFTool)
	tool.ensure()
	if tool.videoMaxSide != 360 {
		t.Fatalf("默认最长边为 %.0f，期望 360", tool.videoMaxSide)
	}
	if tool.sourceFPS != 12 {
		t.Fatalf("默认帧率为 %.0f，期望 12", tool.sourceFPS)
	}
}

// TestVideoActionForcedFromNonVideoInput 验证非视频输入时不会被误锁到视频动作。
func TestNonVideoInputKeepsOtherActions(t *testing.T) {
	app := newTestApp(t)
	defer app.CancelStudioWork()
	seedInputs(t, app, 1) // 普通图片
	tool := useTool(t, app, "GIF 工具").(*GIFTool)
	tool.ensure()
	if tool.hasVideoInput(app) {
		t.Fatal("普通图片被判定成视频输入")
	}
}
