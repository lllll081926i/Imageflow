package ui

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/disintegration/imaging"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/cutout"
)

func TestCutoutDividerDrag(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	seedInputs(t, a, 1)
	a.openTool(a.toolIndex(ToolCutout))
	tool := a.ActiveTool().(*CutoutTool)
	tool.ensure()
	src := imaging.New(400, 240, color.NRGBA{R: 245, A: 255})
	out := image.NewNRGBA(src.Bounds())
	a.previewMu.Lock()
	a.lastPreview = src
	a.previewMu.Unlock()
	test := myui.NewTester(func() { a.renderInteractivePreview(styles(), out, "抠图") }, 800, 520)
	test.Advance(400 * time.Millisecond)
	view := &a.previewView
	if !view.splitMode || view.split != .5 {
		t.Fatalf("默认对比未启用 %v %v", view.splitMode, view.split)
	}
	r := previewFitRect(view.stageHandle.Bounds(), 400, 240)
	point := func(x float32) myui.Point { return myui.Point{X: r.X + r.W*x, Y: r.Y + r.H*.45} }
	red := func(x float32) bool {
		pt := point(x)
		v := color.NRGBAModel.Convert(test.Image().At(int(pt.X), int(pt.Y))).(color.NRGBA)
		return v.R > 210 && v.G < 40
	}
	if !red(.2) || red(.8) {
		t.Fatal("分屏像素错误，透明结果中不能透出原图")
	}
	grip := point(.5)
	grip.X += 9
	test.Press(grip, 0)
	if view.split != .5 {
		t.Fatal("抓取手柄边缘时分隔线跳位")
	}
	test.MoveTo(point(.9))
	if !red(.8) || view.split < .88 {
		t.Fatalf("分隔线没有跟随鼠标 %.2f", view.split)
	}
	test.Release(point(.9))
	test.Advance(500 * time.Millisecond)
	if test.Animating() {
		t.Fatal("拖动结束后动画未停止")
	}
}

func TestCutoutBrushUsesZoomAndDoesNotCrossImages(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	e := maskEditor{mode: 2, size: 6, id: maskImageID{path: "a"}}
	r := myui.Rect{X: 10, Y: 10, W: 200, H: 100}
	region := normalizedRegion(.6, .5, 2)
	for _, ev := range []myui.PointerEvent{{Kind: myui.PointerPress, X: 110, Y: 60}, {Kind: myui.PointerRelease, X: 180, Y: 60}} {
		if !e.pointer(a, ev, r, region) {
			t.Fatal("笔刷没有响应")
		}
	}
	lines := e.edits[e.id]
	if len(lines) != 1 || !lines[0].Erase || len(lines[0].Points) != 2 || lines[0].Points[0].X < .599 || lines[0].Points[0].X > .601 {
		t.Fatalf("缩放后的笔迹位置不正确 %+v", lines)
	}
	e.id = maskImageID{path: "b"}
	if len(e.edits[e.id]) != 0 {
		t.Fatal("笔迹串图")
	}
}

func TestMaskAlphaView(t *testing.T) {
	im := image.NewNRGBA(image.Rect(10, 20, 12, 21))
	im.SetNRGBA(11, 20, color.NRGBA{R: 255, A: 76})
	mask := alphaView(im)
	if color.GrayModel.Convert(mask.At(1, 0)).(color.Gray).Y != 76 {
		t.Fatal("蒙版视图改变了透明度")
	}
	if s, ok := cutout.Find("ben3"); !ok || s.Output != cutout.OutputUnitRange || s.Normalization != cutout.NormalizeSimple || s.Side != 1024 {
		t.Fatal("BEN3 单蒙版模型规格错误")
	}
}
