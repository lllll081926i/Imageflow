package ui

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/collage"
)

// TestCollageShiftDragSwapsCells pins the canvas cell reorder gesture: holding
// Shift while dragging from one cell to another swaps their pictures and framing
// for both preview and export, while a plain drag keeps adjusting framing.
func TestCollageShiftDragSwapsCells(t *testing.T) {
	a := newTestApp(t)
	paths := seedInputs(t, a, 2)
	tool := useTool(t, a, "图片拼图").(*CollageTool)
	tool.presetID = "2-h"
	tool.seam = collageSeamless
	tool.frames[0] = collageFrame{Scale: 1.5, OffsetX: 0.2}
	tt := myui.NewTester(a.View, 1440, 900)
	waitForCollagePreview(t, tool, tt)

	box, ok := tt.AccessNamed("拼图画布")
	if !ok {
		t.Fatalf("no canvas: %v", tt.Texts())
	}
	cw, ch := collage.CanvasSize(tool.aspect().W, tool.aspect().H, 1000)
	fit := previewFitRect(myui.Rect{X: box.Bounds.X, Y: box.Bounds.Y, W: box.Bounds.W, H: box.Bounds.H}, cw, ch)
	px := collage.Layout(tool.blocks(), cw, ch, tool.margins(), tool.effectiveGap())
	if len(px) < 2 {
		t.Fatalf("expected 2 cell rects, got %d", len(px))
	}
	center := func(cell collage.RectPx) myui.Point {
		return myui.Point{
			X: fit.X + float32(cell.X+cell.W/2)*fit.W/float32(cw),
			Y: fit.Y + float32(cell.Y+cell.H/2)*fit.H/float32(ch),
		}
	}
	from, to := center(px[0]), center(px[1])

	tt.HoldModifiers(myui.Shift)
	tt.Press(from, myui.Shift)
	tt.Frame()
	if !tool.reordering {
		t.Fatal("Shift 按压未进入换序状态")
	}
	if tool.dragCell >= 0 {
		t.Error("Shift 按压不应同时开始取景拖动")
	}
	tt.MoveTo(to)
	tt.Frame()
	tt.Release(to)
	tt.Frame()
	tt.HoldModifiers(0)

	rows := a.Session.Snapshot()
	cells := tool.applyFrames(cellsFor(rows, tool.slotCount()))
	if cells[0].Path != paths[1] || cells[1].Path != paths[0] {
		t.Fatalf("换序后路径 = %q, %q，want %q, %q", cells[0].Path, cells[1].Path, paths[1], paths[0])
	}
	if cells[1].Scale != 1.5 || cells[1].OffsetX != 0.2 {
		t.Fatalf("取景未随格子交换：scale=%v offsetX=%v", cells[1].Scale, cells[1].OffsetX)
	}
	if tool.reordering {
		t.Error("松开后仍处于换序状态")
	}
}
