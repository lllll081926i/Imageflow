package ui

import (
	"image"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/engine"
)

// 分别检查空队列下右栏的标题、参数、底部操作，防止其中任何一块直接跳到终帧。
func TestParameterCardHandover(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := newTestApp(t)
		defer a.CancelStudioWork()
		a.openTool(a.toolIndex(ToolConvert))
		tt := myui.NewTesterWith(a.View, 1440, 848, myui.TesterOptions{Dark: dark})
		tt.Advance(time.Second)
		card, ok := tt.Find("参数卡")
		if !ok {
			t.Fatal("缺少参数卡")
		}
		before := tt.Image()
		if err := tt.Click("尺寸调整"); err != nil {
			t.Fatal(err)
		}
		frames := make([]*image.RGBA, 15)
		for i := range frames {
			if r, ok := tt.Find("参数卡"); !ok || r != card {
				t.Fatalf("第 %d 帧参数卡跳动 %v -> %v", i, card, r)
			}
			frames[i] = tt.Image()
			tt.Frame()
		}
		tt.Advance(time.Second)
		after := tt.Image()
		x, y := int(card.X), int(card.Y)
		right, bottom := x+int(card.W), y+int(card.H)
		for _, area := range []image.Rectangle{
			image.Rect(x, y, right, y+53),
			image.Rect(x, y+53, right, bottom-74),
			image.Rect(x, bottom-74, right, bottom),
		} {
			total := frameDifference(before, after, area)
			if total == 0 {
				t.Fatalf("区域 %v 没有切换工具", area)
			}
			prev := before
			for i, frame := range frames {
				step := frameDifference(prev, frame, area)
				if step*3 > total || i == 0 && step*10 > total {
					t.Fatalf("区域 %v 第 %d 帧突变 %d/%d", area, i, step, total)
				}
				prev = frame
			}
			if frameDifference(prev, after, area) != 0 {
				t.Fatalf("区域 %v 过渡结束后仍有变化", area)
			}
		}
		// 在上一次过渡尚未结束时反复点击，共用的预设按钮应始终清晰。
		preset, ok := tt.Find("参数预设")
		if !ok {
			t.Fatal("缺少参数预设按钮")
		}
		button := image.Rect(int(preset.X), int(preset.Y), int(preset.X+preset.W), int(preset.Y+preset.H))
		for i := range 8 {
			if err := tt.Click([]string{"格式转换", "尺寸调整"}[i%2]); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if frameDifference(tt.Image(), after, button) > button.Dx()*button.Dy()*3 {
				t.Fatalf("快速切换时第 %d 次点击后预设按钮闪动", i+1)
			}
		}
		tt.Advance(time.Second)
		if frameDifference(tt.Image(), after, image.Rect(x, y, right, bottom)) != 0 {
			t.Fatal("连续切换后参数卡仍有旧内容")
		}
	}
}

func frameDifference(a, b *image.RGBA, r image.Rectangle) int {
	diff := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			u, v := a.RGBAAt(x, y), b.RGBAAt(x, y)
			diff += int(max(u.R, v.R)-min(u.R, v.R)) + int(max(u.G, v.G)-min(u.G, v.G)) + int(max(u.B, v.B)-min(u.B, v.B))
		}
	}
	return diff
}

func TestToolSwitchKeepsWorkspaceStable(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := newTestApp(t)
		paths := seedInputs(t, a, 4)
		waitForPreview(t, a, paths[0])
		a.openTool(a.toolIndex(ToolConvert))
		tt := myui.NewTester(a.View, 1280, 800)
		tt.SetDark(dark)
		for range 45 {
			tt.Frame()
		}
		region, ok := tt.Find("预览图像")
		if !ok {
			t.Fatal("缺少原图")
		}
		base := tt.Image()
		x, y := int(region.X+region.W/2), int(region.Y+region.H/2)
		if err := tt.Click("尺寸调整"); err != nil {
			t.Fatal(err)
		}
		for i := range 16 {
			tt.Frame()
			got, ok := tt.Find("预览图像")
			if !ok || got != region {
				t.Fatalf("第 %d 帧同类工具切换时预览跳动 %v -> %v", i, region, got)
			}
			frame := tt.Image()
			for _, dx := range []int{-20, 0, 20} {
				if frame.RGBAAt(x+dx, y) != base.RGBAAt(x+dx, y) {
					t.Fatalf("第 %d 帧预览闪动", i)
				}
			}
		}
		a.openTool(a.toolIndex(ToolCrop))
		prev := region.H
		changes := 0
		for i := range 24 {
			tt.Frame()
			r, ok := tt.Find("预览边界")
			if !ok || r.H+1 < prev {
				t.Fatalf("第 %d 帧切换到裁剪时预览区域回跳 %v -> %v", i, prev, r.H)
			}
			if r.H > prev+1 {
				changes++
			}
			prev = r.H
		}
		if changes < 4 || prev < region.H+100 {
			t.Fatalf("预览高度没有渐变 %d %v", changes, prev)
		}
		a.CancelStudioWork()
	}
}

func TestCompareDirectDrop(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	paths := seedInputs(t, a, 3)
	tool := useTool(t, a, "图片对比").(*CompareTool)
	tt := myui.NewTester(a.View, 960, 620)
	tt.Frame()
	if err := tt.Click("对比前两张"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tool.reference != paths[0] || tool.result != paths[1] {
		t.Fatal("没有使用前两张图")
	}
	for i, label := range []string{"放入参考图", "放入结果图"} {
		area, ok := tt.Find(label)
		if !ok || !tt.DropFiles(area.Center(), paths[2-i*2]) {
			t.Fatalf("无法拖放到%s", label)
		}
		tt.Frame()
	}
	waitInspection(t, tt, func() bool { return tool.busy })
	if tool.reference != paths[2] || tool.result != paths[0] || !tool.metrics.Computable {
		t.Fatalf("对比对象或指标未更新 %v", tool.err)
	}
}

func TestPDFPickAndResize(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	paths := seedInputs(t, a, 4)
	waitForPreview(t, a, paths[0])
	tool := useTool(t, a, "转 PDF").(*PDFTool)
	tool.ensure()
	tool.layout, tool.rows, tool.cols = "custom", 2, 2
	tt := myui.NewTester(a.View, 960, 620)
	tt.Frame()
	area, ok := tt.Find("PDF 拼版预览")
	if !ok {
		t.Fatal("缺少 PDF 拼版")
	}
	layout := engine.PDFPageLayout(engine.PDFRequest{PageSize: tool.pageSize, Layout: tool.layout, Margin: tool.margin, CustomRows: 2, CustomCols: 2}, 120, 90)
	page, _ := pdfPreviewPage(layout, area)
	tt.ClickAt(myui.Point{X: page.X + page.W*.75, Y: page.Y + page.H*.75})
	tt.Frame()
	if a.selectedPreviewPath() != paths[3] {
		t.Fatal("点击右下格未选中第四张")
	}
	if err := tt.Click("展开"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	larger, _ := tt.Find("PDF 拼版预览")
	if larger.H <= area.H {
		t.Fatal("PDF 预览未展开")
	}
}

func TestWatermarkFitText(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	inputs := seedInputs(t, a, 1)
	waitForPreview(t, a, inputs[0])
	tool := useTool(t, a, "批量水印").(*WatermarkTool)
	tt := myui.NewTester(a.View, 1440, 900)
	for range 30 {
		tt.Frame()
	}
	if err := tt.Click("适配当前图"); err != nil {
		t.Fatal(err)
	}
	if tool.fontSize < 6 || tool.fontSize > 12 || tool.margin > 4 {
		t.Fatalf("未适配小图 %g %g", tool.fontSize, tool.margin)
	}
	req := tool.request()
	req.Rotation = 45
	s, _, ok := fitWatermarkText(req, "ImageFlow\n123", 500, 400)
	if !ok || s < 6 {
		t.Fatal("未适配多行文字")
	}
}

func TestWatermarkPreviewScale(t *testing.T) {
	req := engine.WatermarkRequest{FontSize: 48, Margin: 24, StrokeWide: 4, TileGapX: 120, TileGapY: 90}
	scaled := scaledWatermarkPreview(req, 3200, 1600)
	if scaled.FontSize != 24 || scaled.Margin != 12 || scaled.StrokeWide != 2 || scaled.TileGapX != 60 || scaled.TileGapY != 45 {
		t.Fatalf("像素参数未随预览缩放 %+v", scaled)
	}
	req.SizeMode = "percent"
	if scaledWatermarkPreview(req, 3200, 1600).FontSize != 48 {
		t.Fatal("百分比字号重复缩放")
	}
}

func TestWorkspaceMotionInterrupted(t *testing.T) {
	for _, reduced := range []bool{true, false} {
		a := newTestApp(t)
		paths := seedInputs(t, a, 4)
		waitForPreview(t, a, paths[0])
		a.openTool(a.toolIndex(ToolConvert))
		tt := myui.NewTesterWith(a.View, 960, 620, myui.TesterOptions{ReduceMotion: reduced})
		tt.Frame()
		for _, id := range []string{ToolCrop, ToolGrid, ToolCompare, ToolStitch, ToolFilter, ToolConvert} {
			a.openTool(a.toolIndex(id))
			tt.Frame()
			for _, label := range []string{"输入卡", "参数卡", "图片列表", "预览边界"} {
				if r, ok := tt.Find(label); !ok || r.W <= 0 || r.H <= 0 {
					t.Fatalf("切换到 %s 时丢失 %s", id, label)
				}
			}
			if reduced && a.pageEnterY != 0 {
				t.Fatal("系统要求减少动态效果时图标仍在滑动")
			}
			tt.Advance(40 * time.Millisecond)
		}
		tt.Advance(time.Second)
		if len(tt.DisposedMemos()) > 0 {
			t.Fatal(tt.DisposedMemos())
		}
		a.CancelStudioWork()
	}
}
