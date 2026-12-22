package ui

import (
	"reflect"
	"testing"

	"github.com/lllll081926i/imageflow-go/internal/settings"
)

// TestFlushCollageLeavesUISettingsAlone pins the concurrency contract: flushCollage
// runs from the debounce timer's goroutine, so it may only write Session. It used
// to also assign App.Settings.Collage and App.settingsBase.Collage without the UI
// thread's knowledge, which broke the "background goroutines never write
// App.Settings" rule and raced with Sync/SaveSettings.
func TestFlushCollageLeavesUISettingsAlone(t *testing.T) {
	a := newTestApp(t)
	uiValue := settings.Collage{PresetID: "ui-sentinel", GroupCount: 7}
	baseValue := settings.Collage{PresetID: "base-sentinel", GroupCount: 6}
	a.Settings.Collage = uiValue
	a.settingsBase.Collage = baseValue

	persisted := settings.Collage{PresetID: "flushed", GroupCount: 3, AspectID: "16:9"}
	a.SaveCollage(persisted)
	// Stop the real timer so the test runs the flush itself, like the timer would.
	a.collageMu.Lock()
	if a.collageTimer != nil {
		a.collageTimer.Stop()
		a.collageTimer = nil
	}
	a.collageMu.Unlock()
	a.flushCollage()

	if got := a.Session.SettingsSnapshot().Collage; got.PresetID != "flushed" || got.GroupCount != 3 || got.AspectID != "16:9" {
		t.Fatalf("Session.Collage = %+v, want the flushed snapshot", got)
	}
	if !reflect.DeepEqual(a.Settings.Collage, uiValue) {
		t.Errorf("flushCollage wrote App.Settings.Collage = %+v", a.Settings.Collage)
	}
	if !reflect.DeepEqual(a.settingsBase.Collage, baseValue) {
		t.Errorf("flushCollage wrote App.settingsBase.Collage = %+v", a.settingsBase.Collage)
	}
}
