package ui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/history"
	"github.com/lllll081926i/imageflow-go/internal/icons"
)

// historyTool is implemented by parameter-editing tools that keep an undo/redo
// stack of their parameter snapshots. The header renders undo/redo buttons and
// settingsCard registers Ctrl/Cmd+Z shortcuts for every such tool.
type historyTool interface {
	CanUndo() bool
	Undo(a *App)
	CanRedo() bool
	Redo(a *App)
	RecordHistory()
}

// screenshotSnapshot is the parameter state of the screenshot beautifier.
type screenshotSnapshot struct {
	Padding       float64 `json:"padding"`
	Radius        float64 `json:"radius"`
	FrameRadius   float64 `json:"frame_radius"`
	Shadow        float64 `json:"shadow"`
	ShadowOpacity float64 `json:"shadow_opacity"`
	Border        float64 `json:"border"`
	BorderHex     string  `json:"border_hex"`
	Bg1Hex        string  `json:"bg1_hex"`
	Bg2Hex        string  `json:"bg2_hex"`
	UseGrad       bool    `json:"use_grad"`
	Gradient      float64 `json:"gradient"`
	WindowStyle   int     `json:"window_style"`
	WindowTitle   string  `json:"window_title"`
	Aspect        int     `json:"aspect"`
	Format        int     `json:"format"`
}

// cropSnapshot is the parameter state of the crop tool, including an active
// freeform rectangle.
type cropSnapshot struct {
	Ratio         int     `json:"ratio"`
	CustomText    string  `json:"custom_text"`
	Anchor        int     `json:"anchor"`
	Scale         int     `json:"scale"`
	OutWidth      float64 `json:"out_width"`
	OutHeight     float64 `json:"out_height"`
	Radius        float64 `json:"radius"`
	TransparentBG bool    `json:"transparent_bg"`
	AutoTrim      bool    `json:"auto_trim"`
	TrimTolerance float64 `json:"trim_tolerance"`
	BgHex         string  `json:"bg_hex"`
	Format        string  `json:"format"`
	Quality       float64 `json:"quality"`
	UseRect       bool    `json:"use_rect"`
	RectX         float64 `json:"rect_x"`
	RectY         float64 `json:"rect_y"`
	RectW         float64 `json:"rect_w"`
	RectH         float64 `json:"rect_h"`
}

func filterSnapshotOf(t *FilterTool) filterParams {
	return filterParams{Kind: t.kind, Strength: t.strength, Amount: t.amount, Radius: t.radius, Angle: t.angle, Levels: t.levels, Format: t.format}
}

func (t *FilterTool) applyFilterSnapshot(p filterParams) {
	t.kind, t.strength, t.amount, t.radius, t.angle, t.levels, t.format = p.Kind, p.Strength, p.Amount, p.Radius, p.Angle, p.Levels, p.Format
	t.initialised = true
	t.ensure()
}

func (t *FilterTool) ensureHistory() {
	t.ensure()
	if t.steps == nil {
		t.steps = history.New[filterParams](50)
		t.steps.Reset(filterSnapshotOf(t))
	}
}

func (t *FilterTool) RecordHistory() {
	t.ensureHistory()
	t.steps.PushIfChanged(filterSnapshotOf(t), func(a, b filterParams) bool { return a == b })
}
func (t *FilterTool) CanUndo() bool { t.ensureHistory(); return t.steps.CanUndo() }
func (t *FilterTool) CanRedo() bool { t.ensureHistory(); return t.steps.CanRedo() }
func (t *FilterTool) Undo(a *App) {
	t.ensureHistory()
	if p, ok := t.steps.Undo(); ok {
		t.applyFilterSnapshot(p)
	}
}
func (t *FilterTool) Redo(a *App) {
	t.ensureHistory()
	if p, ok := t.steps.Redo(); ok {
		t.applyFilterSnapshot(p)
	}
}

func pixelSnapshotOf(t *PixelTool) pixelParams {
	return pixelParams{
		Width: t.width, Height: t.height, Fit: t.fit, Colors: t.colors, Gray: t.gray,
		Strict: t.strict, BlackHex: t.blackHex, WhiteHex: t.whiteHex, TrueBit: t.trueBit,
		Dither: t.dither, Strength: t.strength, Threshold: t.threshold, Invert: t.invert,
		BgHex: t.bgHex, Format: t.format, PalettePreset: t.palettePreset, ExportScale: t.exportScale,
	}
}

func (t *PixelTool) applyPixelSnapshot(p pixelParams) {
	t.width, t.height, t.fit, t.colors, t.gray = p.Width, p.Height, p.Fit, p.Colors, p.Gray
	t.strict, t.blackHex, t.whiteHex, t.trueBit = p.Strict, p.BlackHex, p.WhiteHex, p.TrueBit
	t.dither, t.strength, t.threshold, t.invert = p.Dither, p.Strength, p.Threshold, p.Invert
	t.bgHex, t.format, t.palettePreset, t.exportScale = p.BgHex, p.Format, p.PalettePreset, p.ExportScale
	t.initialised = true
	t.ensure()
}

func (t *PixelTool) ensureHistory() {
	t.ensure()
	if t.steps == nil {
		t.steps = history.New[pixelParams](50)
		t.steps.Reset(pixelSnapshotOf(t))
	}
}

func (t *PixelTool) RecordHistory() {
	t.ensureHistory()
	t.steps.PushIfChanged(pixelSnapshotOf(t), func(a, b pixelParams) bool { return a == b })
}
func (t *PixelTool) CanUndo() bool { t.ensureHistory(); return t.steps.CanUndo() }
func (t *PixelTool) CanRedo() bool { t.ensureHistory(); return t.steps.CanRedo() }
func (t *PixelTool) Undo(a *App) {
	t.ensureHistory()
	if p, ok := t.steps.Undo(); ok {
		t.applyPixelSnapshot(p)
	}
}
func (t *PixelTool) Redo(a *App) {
	t.ensureHistory()
	if p, ok := t.steps.Redo(); ok {
		t.applyPixelSnapshot(p)
	}
}

func (t *RichTextTool) paramsSnapshot() richTextParams {
	t.ensure()
	return richTextParams{
		InputMode: t.inputMode, Markdown: t.markdown, Width: t.width, Padding: t.padding,
		FontSize: t.fontSize, LineHeight: t.lineHeight, Theme: t.theme, FontName: t.fontName,
		BgHex: t.bgHex, TextHex: t.textHex, HeadingHex: t.headingHex, AccentHex: t.accentHex,
		Heading: t.heading, Body: t.body, Quote: t.quote, ListItems: t.listItems,
		ImagePath: t.imagePath, ImagePct: t.imagePct,
	}
}

func (t *RichTextTool) applyRichTextSnapshot(p richTextParams) {
	t.inputMode, t.markdown, t.width, t.padding = p.InputMode, p.Markdown, p.Width, p.Padding
	t.fontSize, t.lineHeight, t.theme, t.fontName = p.FontSize, p.LineHeight, p.Theme, p.FontName
	t.bgHex, t.textHex, t.headingHex, t.accentHex = p.BgHex, p.TextHex, p.HeadingHex, p.AccentHex
	t.heading, t.body, t.quote, t.listItems = p.Heading, p.Body, p.Quote, p.ListItems
	t.imagePath, t.imagePct = p.ImagePath, p.ImagePct
	t.background, t.textColor = colorOf(t.bgHex), colorOf(t.textHex)
	t.headingCol, t.accentCol = colorOf(t.headingHex), colorOf(t.accentHex)
	t.initialised = true
}

func (t *RichTextTool) ensureHistory() {
	if t.steps == nil {
		t.steps = history.New[richTextParams](50)
		t.steps.Reset(t.paramsSnapshot())
	}
}

func (t *RichTextTool) RecordHistory() {
	t.ensureHistory()
	t.steps.PushIfChanged(t.paramsSnapshot(), func(a, b richTextParams) bool { return a == b })
}
func (t *RichTextTool) CanUndo() bool { t.ensureHistory(); return t.steps.CanUndo() }
func (t *RichTextTool) CanRedo() bool { t.ensureHistory(); return t.steps.CanRedo() }
func (t *RichTextTool) Undo(a *App) {
	t.ensureHistory()
	if p, ok := t.steps.Undo(); ok {
		t.applyRichTextSnapshot(p)
	}
}
func (t *RichTextTool) Redo(a *App) {
	t.ensureHistory()
	if p, ok := t.steps.Redo(); ok {
		t.applyRichTextSnapshot(p)
	}
}

func (t *ScreenshotTool) snapshot() screenshotSnapshot {
	t.ensure()
	return screenshotSnapshot{
		Padding: t.padding, Radius: t.radius, FrameRadius: t.frameRadius, Shadow: t.shadow,
		ShadowOpacity: t.shadowOpacity, Border: t.border, BorderHex: t.borderHex,
		Bg1Hex: t.bg1Hex, Bg2Hex: t.bg2Hex, UseGrad: t.useGrad, Gradient: t.gradient,
		WindowStyle: t.windowStyle, WindowTitle: t.windowTitle, Aspect: t.aspect, Format: t.format,
	}
}

func (t *ScreenshotTool) applySnapshot(p screenshotSnapshot) {
	t.padding, t.radius, t.frameRadius, t.shadow = p.Padding, p.Radius, p.FrameRadius, p.Shadow
	t.shadowOpacity, t.border, t.borderHex = p.ShadowOpacity, p.Border, p.BorderHex
	t.bg1Hex, t.bg2Hex, t.useGrad, t.gradient = p.Bg1Hex, p.Bg2Hex, p.UseGrad, p.Gradient
	t.windowStyle, t.windowTitle, t.aspect, t.format = p.WindowStyle, p.WindowTitle, p.Aspect, p.Format
	t.bg1, t.bg2 = colorOf(t.bg1Hex), colorOf(t.bg2Hex)
	t.initialised = true
}

func (t *ScreenshotTool) ensureHistory() {
	if t.steps == nil {
		t.steps = history.New[screenshotSnapshot](50)
		t.steps.Reset(t.snapshot())
	}
}

func (t *ScreenshotTool) RecordHistory() {
	t.ensureHistory()
	t.steps.PushIfChanged(t.snapshot(), func(a, b screenshotSnapshot) bool { return a == b })
}
func (t *ScreenshotTool) CanUndo() bool { t.ensureHistory(); return t.steps.CanUndo() }
func (t *ScreenshotTool) CanRedo() bool { t.ensureHistory(); return t.steps.CanRedo() }
func (t *ScreenshotTool) Undo(a *App) {
	t.ensureHistory()
	if p, ok := t.steps.Undo(); ok {
		t.applySnapshot(p)
	}
}
func (t *ScreenshotTool) Redo(a *App) {
	t.ensureHistory()
	if p, ok := t.steps.Redo(); ok {
		t.applySnapshot(p)
	}
}

func (t *CropTool) snapshot() cropSnapshot {
	t.ensure()
	return cropSnapshot{
		Ratio: t.ratio, CustomText: t.customText, Anchor: t.anchor, Scale: t.scale,
		OutWidth: t.outWidth, OutHeight: t.outHeight, Radius: t.radius,
		TransparentBG: t.transparentBG, AutoTrim: t.autoTrim, TrimTolerance: t.trimTolerance,
		BgHex: t.bgHex, Format: t.format, Quality: t.quality,
		UseRect: t.canvas.useRect, RectX: t.canvas.rectX, RectY: t.canvas.rectY,
		RectW: t.canvas.rectW, RectH: t.canvas.rectH,
	}
}

func (t *CropTool) applySnapshot(p cropSnapshot) {
	t.ratio, t.customText, t.anchor, t.scale = p.Ratio, p.CustomText, p.Anchor, p.Scale
	t.outWidth, t.outHeight, t.radius = p.OutWidth, p.OutHeight, p.Radius
	t.transparentBG, t.autoTrim, t.trimTolerance = p.TransparentBG, p.AutoTrim, p.TrimTolerance
	t.bgHex, t.format, t.quality = p.BgHex, p.Format, p.Quality
	t.background = colorOf(t.bgHex)
	t.canvas.useRect = p.UseRect
	t.canvas.rectX, t.canvas.rectY, t.canvas.rectW, t.canvas.rectH = p.RectX, p.RectY, p.RectW, p.RectH
}

func (t *CropTool) ensureHistory() {
	if t.steps == nil {
		t.steps = history.New[cropSnapshot](50)
		t.steps.Reset(t.snapshot())
	}
}

func (t *CropTool) RecordHistory() {
	t.ensureHistory()
	t.steps.PushIfChanged(t.snapshot(), func(a, b cropSnapshot) bool { return a == b })
}
func (t *CropTool) CanUndo() bool { t.ensureHistory(); return t.steps.CanUndo() }
func (t *CropTool) CanRedo() bool { t.ensureHistory(); return t.steps.CanRedo() }
func (t *CropTool) Undo(a *App) {
	t.ensureHistory()
	if p, ok := t.steps.Undo(); ok {
		t.applySnapshot(p)
	}
}
func (t *CropTool) Redo(a *App) {
	t.ensureHistory()
	if p, ok := t.steps.Redo(); ok {
		t.applySnapshot(p)
	}
}

var _ historyTool = (*FilterTool)(nil)
var _ historyTool = (*PixelTool)(nil)
var _ historyTool = (*RichTextTool)(nil)
var _ historyTool = (*ScreenshotTool)(nil)
var _ historyTool = (*CropTool)(nil)

// renderHistoryActions draws undo/redo buttons in the settings card header for
// history-enabled tools that do not already have their own history panel.
func (a *App) renderHistoryActions(st style, tool Tool) {
	ht, ok := tool.(historyTool)
	if !ok {
		return
	}
	btn := func(label string, icon *icons.Glyph, enabled bool, onClick func()) {
		b := myui.ButtonBase().Style(
			s.NoShrink(true),
			s.Width(26), s.Height(26),
			s.Radius(st.RadiusPill),
			s.Justify(s.Center), s.Align(s.Center),
			s.Cursor(s.CursorPointer),
			s.Background(st.Recessed),
			s.BorderWidth(1), s.BorderColor(st.DividerTop),
			s.Hover(s.Background(st.CardHover), s.BorderColor(st.Brand)),
			motionPressedScale(0.92),
			motionAttr(springTapAttr),
			s.Disabled(s.Cursor(s.CursorNotAllowed)),
		).Label(label).Disabled(!enabled)
		if enabled && onClick != nil {
			b.OnClick(onClick)
		}
		b.Tooltip(fmt.Sprintf("%s (Ctrl+Z)", label))
		b.Children(func() {
			icons.View(icon).Style(s.Width(13), s.Height(13), s.TextColor(st.TextSub))
		})
	}
	myui.Dynamic(func() {
		_ = a.panelRev()
		myui.Row().Style(s.Gap(4), s.NoShrink(true)).Children(func() {
			btn("撤销", icons.Undo2(), ht.CanUndo(), func() {
				ht.Undo(a)
				a.syncPanelControls()
				a.Invalidate()
			})
			btn("重做", icons.Redo2(), ht.CanRedo(), func() {
				ht.Redo(a)
				a.syncPanelControls()
				a.Invalidate()
			})
		})
	})
}
