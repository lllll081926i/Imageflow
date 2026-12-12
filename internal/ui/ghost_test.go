package ui

import (
	"testing"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// TestGhostButtonUsesSurfaceInDarkMode guards a regression where the small
// secondary buttons rendered as white blocks with near-white text in the dark
// theme, because their surface was painted after the theme switch.
func TestGhostButtonUsesSurfaceInDarkMode(t *testing.T) {
	view := func() {
		applyBrandThemeForTest(true)
		st := styles()
		myui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20), s.Background(st.Card)).Children(func() {
			(&App{}).ghostButton(st, "选择输出位置", nil, func() {})
		})
	}
	img := renderForTest(view, 240, 90)
	// Sample the button body, away from its border and glyph.
	c := img.RGBAAt(40, 45)
	if luminanceOf(c) > 120 {
		t.Fatalf("ghost button surface is too light in dark mode: %+v", c)
	}
}
