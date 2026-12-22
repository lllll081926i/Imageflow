package ui

import "testing"

// TestExtraToolsUndoRedo pins the new parameter-history tools: a recorded edit
// can be undone back to the prior snapshot and redone.
func TestExtraToolsUndoRedo(t *testing.T) {
	app := newTestApp(t)

	filter := &FilterTool{}
	filter.RecordHistory()
	filter.strength = 42
	filter.RecordHistory()
	if !filter.CanUndo() {
		t.Fatal("FilterTool 没有记录历史")
	}
	filter.Undo(app)
	if filter.strength == 42 {
		t.Fatal("FilterTool 撤销未恢复参数")
	}
	filter.Redo(app)
	if filter.strength != 42 {
		t.Fatalf("FilterTool 重做后 strength=%v，want 42", filter.strength)
	}

	pixel := &PixelTool{}
	pixel.RecordHistory()
	pixel.colors = 16
	pixel.RecordHistory()
	pixel.Undo(app)
	if pixel.colors == 16 {
		t.Fatal("PixelTool 撤销未恢复参数")
	}
	pixel.Redo(app)
	if pixel.colors != 16 {
		t.Fatalf("PixelTool 重做后 colors=%v，want 16", pixel.colors)
	}

	rich := &RichTextTool{}
	rich.RecordHistory()
	rich.width = 1280
	rich.RecordHistory()
	rich.Undo(app)
	if rich.width == 1280 {
		t.Fatal("RichTextTool 撤销未恢复宽度")
	}
	rich.Redo(app)
	if rich.width != 1280 {
		t.Fatalf("RichTextTool 重做后宽度=%v，want 1280", rich.width)
	}

	shot := &ScreenshotTool{}
	shot.RecordHistory()
	shot.padding = 120
	shot.RecordHistory()
	shot.Undo(app)
	if shot.padding == 120 {
		t.Fatal("ScreenshotTool 撤销未恢复内边距")
	}
	shot.Redo(app)
	if shot.padding != 120 {
		t.Fatalf("ScreenshotTool 重做后内边距=%v，want 120", shot.padding)
	}

	crop := &CropTool{}
	crop.RecordHistory()
	crop.radius = 18
	crop.RecordHistory()
	crop.Undo(app)
	if crop.radius == 18 {
		t.Fatal("CropTool 撤销未恢复圆角")
	}
	crop.Redo(app)
	if crop.radius != 18 {
		t.Fatalf("CropTool 重做后圆角=%v，want 18", crop.radius)
	}
}
