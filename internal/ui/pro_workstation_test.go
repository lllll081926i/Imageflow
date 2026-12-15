package ui

import (
	"os"
	"path/filepath"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/engine"
	"github.com/lllll081926i/imageflow-go/internal/settings"
)

func TestToolPersistenceAndPresetsRoundTrip(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()

	ct := useTool(t, a, "图片压缩").(*CompressTool)
	ct.format = 3 // WebP
	ct.quality = 68
	ct.targetKB = 250
	if !a.toolState.savePreset(a, ct, "博客WebP") {
		t.Fatal("savePreset failed")
	}
	a.toolState.scheduleSave(a, ct)
	a.toolState.flush(a)

	// Reload a brand-new App from persisted settings.
	reloaded := NewApp(settings.Load())
	defer reloaded.CancelStudioWork()
	ct2 := useTool(t, reloaded, "图片压缩").(*CompressTool)
	if ct2.format != 3 || ct2.quality != 68 || ct2.targetKB != 250 {
		t.Fatalf("persisted tool params not restored: format=%d q=%.0f kb=%.0f", ct2.format, ct2.quality, ct2.targetKB)
	}

	// Reset and re-apply named preset.
	ct2.ResetDefaults()
	if ct2.quality != 80 || ct2.targetKB != 0 {
		t.Fatalf("ResetDefaults failed: q=%.0f kb=%.0f", ct2.quality, ct2.targetKB)
	}
	list := reloaded.toolState.presetsFor(reloaded, ToolCompress)
	if len(list) != 1 || list[0].Name != "博客WebP" {
		t.Fatalf("presets mismatch: %+v", list)
	}
	if err := ct2.ImportParams(list[0].Params); err != nil {
		t.Fatal(err)
	}
	if ct2.quality != 68 || ct2.targetKB != 250 {
		t.Fatalf("preset apply failed: q=%.0f kb=%.0f", ct2.quality, ct2.targetKB)
	}
}

func TestInteractiveCropAndStudioUndo(t *testing.T) {
	// Crop drag in locked aspect & freeform modes.
	var cs cropCanvasState
	cs.syncFromRatio(1, 1, "c", 400, 200, true)
	if cs.rectW < 0.49 || cs.rectW > 0.51 || cs.rectH < 0.99 {
		t.Fatalf("1:1 crop on 400x200 got %+v", cs)
	}
	imgRect := myui.Rect{X: 0, Y: 0, W: 400, H: 200}
	cs.applyDrag(myui.PointerEvent{Kind: myui.PointerPress, Button: 0, X: 200, Y: 100}, imgRect, 400, 200, 1.0)
	cs.applyDrag(myui.PointerEvent{Kind: myui.PointerMove, X: 240, Y: 100}, imgRect, 400, 200, 1.0)
	cs.applyDrag(myui.PointerEvent{Kind: myui.PointerRelease, X: 240, Y: 100}, imgRect, 400, 200, 1.0)
	if !cs.useRect || cs.rectX <= 0.25 {
		t.Fatalf("crop drag move did not shift rectX: %+v", cs)
	}

	// Studio canvas hit-test, snap, and undo/redo.
	a := newTestApp(t)
	defer a.CancelStudioWork()
	st := useTool(t, a, "自由布局").(*CollageStudioTool)
	st.ensure()
	st.ensureHistory()
	st.addLayer(engine.LayerShape)
	if len(st.layers) != 1 {
		t.Fatal("expected 1 layer")
	}
	if st.hitTestLayer(st.width/2, st.height/2) != 0 {
		t.Fatal("hitTestLayer missed centered shape")
	}
	if prev, ok := st.canvas.steps.Undo(); !ok {
		t.Fatal("studio undo unavailable")
	} else {
		st.applyStudioSnapshot(prev)
	}
	if len(st.layers) != 0 {
		t.Fatalf("undo did not restore 0 layers, got %d", len(st.layers))
	}
}

func TestPipelineToolAndSingleItemExport(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	paths := seedInputs(t, a, 3)

	// PipelineTool end-to-end single-item export on selected second image.
	useTool(t, a, "批量工作流")
	a.selectPreview(paths[1])
	a.StartSingle()
	waitForRun(t, a)

	okCount := 0
	for _, r := range a.Session.Snapshot() {
		if r.Status == "ok" && r.Output != "" {
			if _, err := os.Stat(r.Output); err != nil {
				t.Fatalf("pipeline output missing: %v", err)
			}
			okCount++
		}
	}
	if okCount != 1 {
		t.Fatalf("StartSingle expected exactly 1 exported item out of 3, got %d", okCount)
	}
	_ = filepath.Base(paths[1])
}
