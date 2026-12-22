package ui

import (
	"testing"

	myui "github.com/egoist/mygo/ui"

	"github.com/lllll081926i/imageflow-go/internal/cutout"
)

// TestCutoutPageRendersWithoutComponents 固定「基础包无组件仍可用」这条约束：
// 页面必须能画出来，并明确告知需要下载，而不是崩溃或显示空白。
func TestCutoutPageRendersWithoutComponents(t *testing.T) {
	app := newTestApp(t)
	defer app.CancelStudioWork()
	seedInputs(t, app, 1)
	app.openTool(app.toolIndex(ToolCutout))
	tester := myui.NewTester(app.View, 1440, 900)
	tester.Frame()
	if !tester.HasText("智能抠图") {
		t.Fatal("页面标题缺失")
	}
	if _, err := cutout.LibraryFor(); err != nil {
		// 仅登记了 Windows 运行库；其它平台应明确提示暂不支持，而不是要求下载。
		if !tester.HasText("暂无可下载") {
			t.Fatalf("不支持的平台未说明原因：%v", tester.Texts())
		}
		return
	}
	// 测试环境的模型目录是空的，状态必须是「组件未安装」。
	if !tester.HasText("组件未安装") {
		t.Fatal("未安装组件时没有给出明确状态")
	}
	if !tester.HasText("一键下载") {
		t.Fatal("未安装组件时没有提供一键下载入口")
	}
	if !tester.HasText("PNG（透明）") {
		t.Fatal("输出格式说明缺失")
	}
}

// TestCutoutRunRefusesWithoutComponents 固定运行前的前置校验：
// 组件缺失时必须停下来并说明原因，不能进入批处理。
func TestCutoutRunRefusesWithoutComponents(t *testing.T) {
	app := newTestApp(t)
	defer app.CancelStudioWork()
	seedInputs(t, app, 1)
	tool := useTool(t, app, "智能抠图").(*CutoutTool)
	tool.stateLoaded = false
	tool.refreshState(app)
	app.Start()
	if app.IsRunning() {
		t.Fatal("组件缺失时仍进入了批处理")
	}
	if status := app.StatusLine(); status == "" {
		t.Fatal("没有给出跳过原因")
	}
}

// TestCutoutDefaultsAreSeededOnce 固定默认值只写一次：
// 把羽化拖到 0 之后，下一帧不能又被写回 1。
func TestCutoutDefaultsAreSeededOnce(t *testing.T) {
	app := newTestApp(t)
	defer app.CancelStudioWork()
	tool := useTool(t, app, "智能抠图").(*CutoutTool)
	if tool.feather != 1 {
		t.Fatalf("默认羽化为 %v，期望 1", tool.feather)
	}
	tool.feather = 0
	tester := myui.NewTester(app.View, 1440, 900)
	tester.Frame()
	if tool.feather != 0 {
		t.Fatalf("羽化 0 被默认值覆盖成 %v", tool.feather)
	}
}

// TestCutoutFeedsFeatureTintLadder 固定每页一色：
// 新增页面必须有自己的色板条目，否则会与 AI 高清放大同色。
func TestCutoutFeedsFeatureTintLadder(t *testing.T) {
	app := newTestApp(t)
	defer app.CancelStudioWork()
	st := newStyle(false)
	upscaleIndex := app.toolIndex(ToolUpscale)
	cutoutIndex := app.toolIndex(ToolCutout)
	if upscaleIndex < 0 || cutoutIndex < 0 {
		t.Fatal("页面未注册")
	}
	if featureTint(upscaleIndex, st) == featureTint(cutoutIndex, st) {
		t.Fatal("智能抠图与 AI 高清放大用了同一个图标色")
	}
}

// TestCutoutIsSearchable 固定搜索能命中关键词。
func TestCutoutIsSearchable(t *testing.T) {
	app := newTestApp(t)
	defer app.CancelStudioWork()
	app.searchQuery = "去背景"
	found := false
	for _, index := range app.matchedTools() {
		if app.Tools[index].ID() == ToolCutout {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("搜索「去背景」找不到智能抠图")
	}
}
