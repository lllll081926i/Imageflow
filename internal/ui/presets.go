package ui

import (
	"bytes"
	"encoding/json"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"

	"github.com/lllll081926i/imageflow-go/internal/engine"
	"github.com/lllll081926i/imageflow-go/internal/settings"
)

// persistableTool is implemented by tools that support session parameter persistence,
// user-named presets, and one-click reset to defaults.
type persistableTool interface {
	ExportParams() (any, error)
	ImportParams(raw json.RawMessage) error
	ResetDefaults()
}

// toolStateStore encapsulates debounced per-tool parameter persistence and preset CRUD.
type toolStateStore struct {
	mu      sync.Mutex
	last    map[string]json.RawMessage
	pending map[string]json.RawMessage
	timer   *time.Timer
}

func (st *toolStateStore) loadAll(a *App, cfg settings.Settings) {
	if len(cfg.ToolParams) == 0 {
		return
	}
	st.mu.Lock()
	if st.last == nil {
		st.last = make(map[string]json.RawMessage, len(cfg.ToolParams))
	}
	st.mu.Unlock()
	for _, tool := range a.Tools {
		pt, ok := tool.(persistableTool)
		if !ok {
			continue
		}
		raw := cfg.ToolParams[tool.ID()]
		if len(raw) == 0 {
			continue
		}
		if err := pt.ImportParams(raw); err == nil {
			st.mu.Lock()
			st.last[tool.ID()] = append(json.RawMessage(nil), raw...)
			st.mu.Unlock()
		}
	}
}

func (st *toolStateStore) scheduleSave(a *App, tool Tool) {
	pt, ok := tool.(persistableTool)
	if !ok || tool == nil {
		return
	}
	val, err := pt.ExportParams()
	if err != nil {
		return
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return
	}
	id := tool.ID()
	st.mu.Lock()
	if st.last == nil {
		st.last = map[string]json.RawMessage{}
	}
	if bytes.Equal(st.last[id], raw) {
		st.mu.Unlock()
		return
	}
	if st.pending == nil {
		st.pending = map[string]json.RawMessage{}
	}
	st.pending[id] = raw
	if st.timer != nil {
		st.timer.Stop()
	}
	st.timer = time.AfterFunc(600*time.Millisecond, func() { st.flush(a) })
	st.mu.Unlock()
}

func (st *toolStateStore) flush(a *App) {
	st.mu.Lock()
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
	if len(st.pending) == 0 {
		st.mu.Unlock()
		return
	}
	batchMap := st.pending
	st.pending = nil
	st.mu.Unlock()

	if err := a.Session.UpdateSettings(func(next *settings.Settings) {
		if next.ToolParams == nil {
			next.ToolParams = make(map[string]json.RawMessage, len(batchMap))
		}
		for k, v := range batchMap {
			next.ToolParams[k] = append(json.RawMessage(nil), v...)
		}
	}); err == nil {
		st.mu.Lock()
		if st.last == nil {
			st.last = map[string]json.RawMessage{}
		}
		for k, v := range batchMap {
			st.last[k] = v
		}
		st.mu.Unlock()
	}
}

func (st *toolStateStore) presetsFor(a *App, toolID string) []settings.ToolPreset {
	snap := a.Session.SettingsSnapshot()
	return snap.ToolPresets[toolID]
}

func (st *toolStateStore) savePreset(a *App, tool Tool, name string) bool {
	pt, ok := tool.(persistableTool)
	if !ok {
		return false
	}
	name = strings.TrimSpace(name)
	if name == "" {
		a.SetStatus("请输入预设名称")
		return false
	}
	val, err := pt.ExportParams()
	if err != nil {
		return false
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return false
	}
	toolID := tool.ID()
	if err := a.Session.UpdateSettings(func(next *settings.Settings) {
		if next.ToolPresets == nil {
			next.ToolPresets = map[string][]settings.ToolPreset{}
		}
		list := next.ToolPresets[toolID]
		replaced := false
		for i := range list {
			if strings.EqualFold(list[i].Name, name) {
				list[i].Name = name
				list[i].Params = raw
				replaced = true
				break
			}
		}
		if !replaced {
			list = append(list, settings.ToolPreset{Name: name, Params: raw})
		}
		next.ToolPresets[toolID] = list
	}); err != nil {
		a.SetStatus("保存预设失败：" + err.Error())
		return false
	}
	a.SetStatus("已保存预设：" + name)
	if a.settingsRevSig != nil {
		a.settingsRevSig.Set(a.settingsRevSig.Peek() + 1)
	}
	return true
}

func (st *toolStateStore) deletePreset(a *App, toolID, name string) {
	_ = a.Session.UpdateSettings(func(next *settings.Settings) {
		list := next.ToolPresets[toolID]
		out := list[:0]
		for _, p := range list {
			if p.Name != name {
				out = append(out, p)
			}
		}
		if len(out) == 0 {
			delete(next.ToolPresets, toolID)
		} else {
			next.ToolPresets[toolID] = out
		}
	})
	if a.settingsRevSig != nil {
		a.settingsRevSig.Set(a.settingsRevSig.Peek() + 1)
	}
	a.SetStatus("已删除预设：" + name)
}

// renderHeaderActions draws compact Preset + Reset icon buttons inside settingsCard's header row.
func (st *toolStateStore) renderHeaderActions(a *App, theme style, tool Tool, openSig *myui.Signal[bool]) {
	pt, ok := tool.(persistableTool)
	if !ok {
		return
	}
	btnStyle := func(active bool) s.Attr {
		bg, border := theme.Recessed, theme.DividerTop
		if active {
			bg, border = theme.BrandSoft, theme.Brand
		}
		return s.Of(
			s.NoShrink(true),
			s.Width(26), s.Height(26),
			s.Radius(theme.RadiusPill),
			s.Justify(s.Center), s.Align(s.Center),
			s.Cursor(s.CursorPointer),
			s.Background(bg),
			s.BorderWidth(1), s.BorderColor(border),
			s.Hover(s.Background(theme.CardHover), s.BorderColor(theme.Brand)),
			motionPressedScale(0.92),
			motionAttr(springTapAttr),
		)
	}
	presetBtn := myui.ButtonBase().Group().Style(
		s.Dynamic(func() s.Attr { return btnStyle(openSig.Get()) }),
	).Label("参数预设").Tooltip("参数预设").OnClick(func() {
		openSig.Set(!openSig.Peek())
	})
	presetBtn.Children(func() {
		icons.View(icons.Bookmark()).Style(
			s.Width(13), s.Height(13),
			s.TextColor(func() s.Color {
				if openSig.Get() {
					return theme.Brand
				}
				return theme.TextSub
			}),
			motionAttr(s.Of(
				myui.Animate(&myui.Transition{Animation: elasticSpring, Pose: true, Colors: true}),
				s.GroupHover(s.Scale(1.12)),
			)),
		)
	})

	resetBtn := myui.ButtonBase().Group().Style(btnStyle(false)).
		Label("恢复默认参数").Tooltip("恢复默认参数").OnClick(func() {
		pt.ResetDefaults()
		a.syncPanelControls()
		a.bumpPanel()
		st.scheduleSave(a, tool)
		a.SetStatus("已恢复默认参数")
	})
	resetBtn.Children(func() {
		icons.View(icons.RotateCcw()).Style(
			s.Width(13), s.Height(13), s.TextColor(theme.TextSub),
			motionAttr(s.Of(
				myui.Animate(&myui.Transition{Animation: elasticSpring, Pose: true}),
				s.GroupHover(s.Rotate(-28), s.Scale(1.1)),
			)),
		)
	})
}

// renderPresetBar draws the collapsible preset picker & save bar when toggled open.
func (st *toolStateStore) renderPresetBar(a *App, theme style, tool Tool, openSig *myui.Signal[bool]) {
	pt, ok := tool.(persistableTool)
	if !ok {
		return
	}
	nameSig := myui.NewSignal("")
	myui.Show(openSig.Get, func() {
		revealBlock("preset-bar-"+tool.ID(), func() {
			myui.Column().Style(
				s.Width(s.Fill),
				s.Padding(10, 14, 10, 14),
				s.Gap(8),
				s.Background(theme.Section),
			).Children(func() {
				myui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
					myui.TextInput(nameSig).Placeholder("输入预设名…").Label("预设名称").
						Style(s.Grow(1), s.MinWidth(0), s.Height(30), s.Padding(0, 8, 0, 8), s.Radius(theme.RadiusPill), s.FontSize(12), fieldStyleAttr(theme, false)).
						FocusRing(false)
					compactGhostButton(theme, "保存", icons.Bookmark(), func() {
						if st.savePreset(a, tool, nameSig.Peek()) {
							nameSig.Set("")
						}
					})
				})
				myui.Dynamic(func() {
					_ = a.settingsRevSig.Get()
					list := st.presetsFor(a, tool.ID())
					if len(list) == 0 {
						myui.Text("暂无已存预设").Style(s.FontSize(11), s.TextColor(theme.TextDim))
						return
					}
					myui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
						for _, item := range list {
							entry := item
							myui.Row().Style(
								s.Radius(999),
								s.Background(theme.Card),
								s.BorderWidth(1), s.BorderColor(theme.Divider),
								s.Align(s.Center),
								s.Overflow(s.Clip),
								motionAttr(springSoftAttr),
							).Children(func() {
								applyBtn := myui.ButtonBase().Style(
									s.Padding(3, 8, 3, 9),
									s.Cursor(s.CursorPointer),
									s.Hover(s.Background(theme.BrandSoft)),
									motionPressedScale(0.95),
									motionAttr(springTapAttr),
								).Label("应用预设 " + entry.Name).OnClick(func() {
									if err := pt.ImportParams(entry.Params); err == nil {
										a.syncPanelControls()
										a.bumpPanel()
										st.scheduleSave(a, tool)
										a.SetStatus("已应用预设：" + entry.Name)
									}
								})
								applyBtn.Children(func() {
									myui.Text(entry.Name).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(theme.Text), s.NoWrap(true))
								})
								delBtn := myui.ButtonBase().Style(
									s.Padding(3, 6, 3, 4),
									s.Cursor(s.CursorPointer),
									s.Hover(s.Background(s.RGBA(theme.Danger.R, theme.Danger.G, theme.Danger.B, 0.12))),
									motionPressedScale(0.90),
									motionAttr(springTapAttr),
								).Label("删除预设 " + entry.Name).OnClick(func() {
									st.deletePreset(a, tool.ID(), entry.Name)
								})
								delBtn.Children(func() {
									icons.View(icons.X()).Style(s.Width(10), s.Height(10), s.TextColor(theme.TextDim))
								})
							})
						}
					})
				})
			})
		})
	})
}

// ---------------------------------------------------------------------------
// Per-tool persistableTool implementations (high cohesion, zero panel coupling)
// ---------------------------------------------------------------------------

// ConvertTool
type convertParams struct {
	Format   string  `json:"format"`
	Quality  float64 `json:"quality"`
	Resize   int     `json:"resize"`
	Percent  float64 `json:"percent"`
	Width    float64 `json:"width"`
	Height   float64 `json:"height"`
	LongEdge float64 `json:"long_edge"`
	Maintain bool    `json:"maintain"`
	KeepMeta bool    `json:"keep_meta"`
	Lossless bool    `json:"lossless"`
	SVGScale int     `json:"svg_scale"`
	BgHex    string  `json:"bg_hex"`
	IcoSizes string  `json:"ico_sizes"`
}

func (t *ConvertTool) ExportParams() (any, error) {
	t.ensure()
	return convertParams{
		Format: t.format, Quality: t.quality, Resize: t.resize, Percent: t.percent,
		Width: t.width, Height: t.height, LongEdge: t.longEdge, Maintain: t.maintain,
		KeepMeta: t.keepMeta, Lossless: t.lossless, SVGScale: t.svgScale, BgHex: t.bgHex, IcoSizes: t.icoSizes,
	}, nil
}

func (t *ConvertTool) ImportParams(raw json.RawMessage) error {
	var p convertParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.format, t.quality, t.resize, t.percent = p.Format, p.Quality, p.Resize, p.Percent
	t.width, t.height, t.longEdge, t.maintain = p.Width, p.Height, p.LongEdge, p.Maintain
	t.keepMeta, t.lossless, t.svgScale, t.icoSizes = p.KeepMeta, p.Lossless, p.SVGScale, p.IcoSizes
	if p.BgHex != "" {
		t.bgHex = p.BgHex
		t.bgColor = colorOf(p.BgHex)
	}
	t.initialised = true
	t.ensure()
	return nil
}

func (t *ConvertTool) ResetDefaults() {
	*t = ConvertTool{}
	t.ensure()
}

// ResizeTool
type resizeParams struct {
	Mode      int     `json:"mode"`
	Percent   float64 `json:"percent"`
	Edge      float64 `json:"edge"`
	NoUpscale bool    `json:"no_upscale"`
	Filter    int     `json:"filter"`
	Format    string  `json:"format"`
	Quality   float64 `json:"quality"`
	Preset    string  `json:"preset"`
	Fit       int     `json:"fit"`
	PresetHex string  `json:"preset_hex"`
}

func (t *ResizeTool) ExportParams() (any, error) {
	t.ensure()
	return resizeParams{
		Mode: t.mode, Percent: t.percent, Edge: t.edge, NoUpscale: t.noUpscale, Filter: t.filter,
		Format: t.format, Quality: t.quality, Preset: t.preset, Fit: t.fit, PresetHex: t.presetHex,
	}, nil
}

func (t *ResizeTool) ImportParams(raw json.RawMessage) error {
	var p resizeParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.mode, t.percent, t.edge, t.noUpscale, t.filter = p.Mode, p.Percent, p.Edge, p.NoUpscale, p.Filter
	t.format, t.quality, t.preset, t.fit = p.Format, p.Quality, p.Preset, p.Fit
	if p.PresetHex != "" {
		t.presetHex = p.PresetHex
		t.presetBG = colorOf(p.PresetHex)
	}
	t.ensure()
	return nil
}

func (t *ResizeTool) ResetDefaults() {
	*t = ResizeTool{}
	t.ensure()
}

// CompressTool
type compressParams struct {
	Format   int     `json:"format"`
	Quality  float64 `json:"quality"`
	Lossless bool    `json:"lossless"`
	LossyPNG bool    `json:"lossy_png"`
	TargetKB float64 `json:"target_kb"`
}

func (t *CompressTool) ExportParams() (any, error) {
	t.ensure()
	return compressParams{Format: t.format, Quality: t.quality, Lossless: t.lossless, LossyPNG: t.lossyPNG, TargetKB: t.targetKB}, nil
}

func (t *CompressTool) ImportParams(raw json.RawMessage) error {
	var p compressParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.format, t.quality, t.lossless, t.lossyPNG, t.targetKB = p.Format, p.Quality, p.Lossless, p.LossyPNG, p.TargetKB
	t.ensure()
	return nil
}

func (t *CompressTool) ResetDefaults() {
	t.format, t.quality, t.lossless, t.lossyPNG, t.targetKB = 0, 80, false, false, 0
}

// CropTool
type cropParams struct {
	Ratio         int     `json:"ratio"`
	CustomText    string  `json:"custom_text"`
	Anchor        int     `json:"anchor"`
	Scale         int     `json:"scale"`
	OutWidth      float64 `json:"out_width"`
	OutHeight     float64 `json:"out_height"`
	Radius        float64 `json:"radius"`
	TransparentBG bool    `json:"transparent_bg"`
	BgHex         string  `json:"bg_hex"`
	AutoTrim      bool    `json:"auto_trim"`
	TrimTolerance float64 `json:"trim_tolerance"`
	Format        string  `json:"format"`
	Quality       float64 `json:"quality"`
}

func (t *CropTool) ExportParams() (any, error) {
	t.ensure()
	return cropParams{
		Ratio: t.ratio, CustomText: t.customText, Anchor: t.anchor, Scale: t.scale,
		OutWidth: t.outWidth, OutHeight: t.outHeight, Radius: t.radius, TransparentBG: t.transparentBG,
		BgHex: t.bgHex, AutoTrim: t.autoTrim, TrimTolerance: t.trimTolerance, Format: t.format, Quality: t.quality,
	}, nil
}

func (t *CropTool) ImportParams(raw json.RawMessage) error {
	var p cropParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.frames = nil
	t.individual = false
	t.canvas.useRect = false
	t.ratio, t.customText, t.anchor, t.scale = p.Ratio, p.CustomText, p.Anchor, p.Scale
	t.outWidth, t.outHeight, t.radius, t.transparentBG = p.OutWidth, p.OutHeight, p.Radius, p.TransparentBG
	t.autoTrim, t.trimTolerance, t.format, t.quality = p.AutoTrim, p.TrimTolerance, p.Format, p.Quality
	if p.BgHex != "" {
		t.bgHex = p.BgHex
		t.background = colorOf(p.BgHex)
	}
	t.ensure()
	return nil
}

func (t *CropTool) ResetDefaults() {
	*t = CropTool{}
	t.ensure()
}

// WatermarkTool
type watermarkParams struct {
	WmType    int     `json:"wm_type"`
	Text      string  `json:"text"`
	FontName  string  `json:"font_name"`
	Bold      bool    `json:"bold"`
	Align     int     `json:"align"`
	SizeMode  int     `json:"size_mode"`
	FontSize  float64 `json:"font_size"`
	LogoScale float64 `json:"logo_scale"`
	ColorHex  string  `json:"color_hex"`
	StrokeHex string  `json:"stroke_hex"`
	Opacity   float64 `json:"opacity"`
	Rotation  float64 `json:"rotation"`
	Position  string  `json:"position"`
	Margin    float64 `json:"margin"`
	Tiled     bool    `json:"tiled"`
	TileGapX  float64 `json:"tile_gap_x"`
	TileGapY  float64 `json:"tile_gap_y"`
	Stroke    float64 `json:"stroke"`
	Shadow    bool    `json:"shadow"`
	Quality   float64 `json:"quality"`
}

func (t *WatermarkTool) ExportParams() (any, error) {
	t.ensure()
	return watermarkParams{
		WmType: t.wmType, Text: t.text, FontName: t.fontName, Bold: t.bold, Align: t.align,
		SizeMode: t.sizeMode, FontSize: t.fontSize, LogoScale: t.logoScale, ColorHex: t.colorHex,
		StrokeHex: t.strokeHex, Opacity: t.opacity, Rotation: t.rotation, Position: t.position,
		Margin: t.margin, Tiled: t.tiled, TileGapX: t.tileGapX, TileGapY: t.tileGapY,
		Stroke: t.stroke, Shadow: t.shadow, Quality: t.quality,
	}, nil
}

func (t *WatermarkTool) ImportParams(raw json.RawMessage) error {
	var p watermarkParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.wmType, t.text, t.fontName, t.bold, t.align = p.WmType, p.Text, p.FontName, p.Bold, p.Align
	t.sizeMode, t.fontSize, t.logoScale = p.SizeMode, p.FontSize, p.LogoScale
	t.opacity, t.rotation, t.position, t.margin = p.Opacity, p.Rotation, p.Position, p.Margin
	t.tiled, t.tileGapX, t.tileGapY, t.stroke, t.shadow, t.quality = p.Tiled, p.TileGapX, p.TileGapY, p.Stroke, p.Shadow, p.Quality
	if p.ColorHex != "" {
		t.colorHex = p.ColorHex
		t.color = colorOf(p.ColorHex)
	}
	if p.StrokeHex != "" {
		t.strokeHex = p.StrokeHex
		t.strokeCol = colorOf(p.StrokeHex)
	}
	t.ensure()
	return nil
}

func (t *WatermarkTool) ResetDefaults() {
	*t = WatermarkTool{}
	t.ensure()
}

// ScreenshotTool
type screenshotParams struct {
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

func (t *ScreenshotTool) ExportParams() (any, error) {
	t.ensure()
	return screenshotParams{
		Padding: t.padding, Radius: t.radius, FrameRadius: t.frameRadius, Shadow: t.shadow,
		ShadowOpacity: t.shadowOpacity, Border: t.border, BorderHex: t.borderHex, Bg1Hex: t.bg1Hex,
		Bg2Hex: t.bg2Hex, UseGrad: t.useGrad, Gradient: t.gradient, WindowStyle: t.windowStyle,
		WindowTitle: t.windowTitle, Aspect: t.aspect, Format: t.format,
	}, nil
}

func (t *ScreenshotTool) ImportParams(raw json.RawMessage) error {
	var p screenshotParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.padding, t.radius, t.frameRadius, t.shadow, t.shadowOpacity = p.Padding, p.Radius, p.FrameRadius, p.Shadow, p.ShadowOpacity
	t.border, t.useGrad, t.gradient, t.windowStyle, t.windowTitle, t.aspect, t.format = p.Border, p.UseGrad, p.Gradient, p.WindowStyle, p.WindowTitle, p.Aspect, p.Format
	if p.BorderHex != "" {
		t.borderHex = p.BorderHex
	}
	if p.Bg1Hex != "" {
		t.bg1Hex = p.Bg1Hex
		t.bg1 = colorOf(p.Bg1Hex)
	}
	if p.Bg2Hex != "" {
		t.bg2Hex = p.Bg2Hex
		t.bg2 = colorOf(p.Bg2Hex)
	}
	t.initialised = true
	t.ensure()
	return nil
}

func (t *ScreenshotTool) ResetDefaults() {
	*t = ScreenshotTool{}
	t.ensure()
}

// FilterTool
type filterParams struct {
	Kind     string  `json:"kind"`
	Strength float64 `json:"strength"`
	Amount   float64 `json:"amount"`
	Radius   float64 `json:"radius"`
	Angle    float64 `json:"angle"`
	Levels   float64 `json:"levels"`
	Format   int     `json:"format"`
}

func (t *FilterTool) ExportParams() (any, error) {
	t.ensure()
	return filterParams{
		Kind: t.kind, Strength: t.strength, Amount: t.amount, Radius: t.radius,
		Angle: t.angle, Levels: t.levels, Format: t.format,
	}, nil
}

func (t *FilterTool) ImportParams(raw json.RawMessage) error {
	var p filterParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.kind, t.strength, t.amount, t.radius, t.angle, t.levels, t.format = p.Kind, p.Strength, p.Amount, p.Radius, p.Angle, p.Levels, p.Format
	t.initialised = true
	t.ensure()
	return nil
}

func (t *FilterTool) ResetDefaults() {
	*t = FilterTool{}
	t.ensure()
}

// EditTool
func (t *EditTool) ExportParams() (any, error) {
	t.ensure()
	return t.snapshot(), nil
}

func (t *EditTool) ImportParams(raw json.RawMessage) error {
	var snap editSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return err
	}
	t.ensure()
	t.apply(snap)
	return nil
}

func (t *EditTool) ResetDefaults() {
	t.ensure()
	t.apply(editSnapshot{Opacity: 100, Anchor: 4, BgHex: "#FFFFFF", BorderHex: "#111827"})
}

// GradeTool
func (t *GradeTool) ExportParams() (any, error) {
	t.ensure()
	return t.params(), nil
}

func (t *GradeTool) ImportParams(raw json.RawMessage) error {
	var p engine.GradeParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.ensure()
	t.preset = 0
	t.appliedPreset = -1
	t.applyParams(p)
	return nil
}

func (t *GradeTool) ResetDefaults() {
	t.ensure()
	t.preset = 0
	t.appliedPreset = -1
	t.applyParams(engine.GradeParams{})
}

// PixelTool
type pixelParams struct {
	Width         float64 `json:"width"`
	Height        float64 `json:"height"`
	Fit           int     `json:"fit"`
	Colors        int     `json:"colors"`
	Gray          bool    `json:"gray"`
	Strict        bool    `json:"strict"`
	BlackHex      string  `json:"black_hex"`
	WhiteHex      string  `json:"white_hex"`
	TrueBit       bool    `json:"true_bit"`
	Dither        int     `json:"dither"`
	Strength      float64 `json:"strength"`
	Threshold     float64 `json:"threshold"`
	Invert        bool    `json:"invert"`
	BgHex         string  `json:"bg_hex"`
	Format        int     `json:"format"`
	PalettePreset int     `json:"palette_preset"`
	ExportScale   int     `json:"export_scale"`
}

func (t *PixelTool) ExportParams() (any, error) {
	t.ensure()
	return pixelParams{
		Width: t.width, Height: t.height, Fit: t.fit, Colors: t.colors, Gray: t.gray,
		Strict: t.strict, BlackHex: t.blackHex, WhiteHex: t.whiteHex, TrueBit: t.trueBit,
		Dither: t.dither, Strength: t.strength, Threshold: t.threshold, Invert: t.invert,
		BgHex: t.bgHex, Format: t.format, PalettePreset: t.palettePreset, ExportScale: t.exportScale,
	}, nil
}

func (t *PixelTool) ImportParams(raw json.RawMessage) error {
	var p pixelParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.width, t.height, t.fit, t.colors, t.gray = p.Width, p.Height, p.Fit, p.Colors, p.Gray
	t.strict, t.trueBit, t.dither, t.strength, t.threshold, t.invert = p.Strict, p.TrueBit, p.Dither, p.Strength, p.Threshold, p.Invert
	t.format, t.palettePreset, t.exportScale = p.Format, p.PalettePreset, p.ExportScale
	if p.BlackHex != "" {
		t.blackHex = p.BlackHex
	}
	if p.WhiteHex != "" {
		t.whiteHex = p.WhiteHex
	}
	if p.BgHex != "" {
		t.bgHex = p.BgHex
	}
	t.initialised = true
	t.ensure()
	return nil
}

func (t *PixelTool) ResetDefaults() {
	*t = PixelTool{}
	t.ensure()
}

// StitchTool
type stitchParams struct {
	Vertical     int     `json:"vertical"`
	Target       float64 `json:"target"`
	Gap          float64 `json:"gap"`
	Background   string  `json:"background"`
	BorderMode   bool    `json:"border_mode"`
	Border       float64 `json:"border"`
	SmartOverlap bool    `json:"smart_overlap"`
	TrimHeader   float64 `json:"trim_header"`
	TrimFooter   float64 `json:"trim_footer"`
	Format       string  `json:"format"`
	Quality      float64 `json:"quality"`
}

func (t *StitchTool) ExportParams() (any, error) {
	t.ensure()
	return stitchParams{
		Vertical: t.vertical, Target: t.target, Gap: t.gap, Background: t.background,
		BorderMode: t.borderMode, Border: t.border, SmartOverlap: t.smartOverlap,
		TrimHeader: t.trimHeader, TrimFooter: t.trimFooter, Format: t.format, Quality: t.quality,
	}, nil
}

func (t *StitchTool) ImportParams(raw json.RawMessage) error {
	var p stitchParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.vertical, t.target, t.gap, t.borderMode, t.border = p.Vertical, p.Target, p.Gap, p.BorderMode, p.Border
	t.smartOverlap, t.trimHeader, t.trimFooter = p.SmartOverlap, p.TrimHeader, p.TrimFooter
	t.format, t.quality = p.Format, p.Quality
	if p.Background != "" {
		t.background = p.Background
		t.argb = colorOf(p.Background)
	}
	t.ensure()
	return nil
}

func (t *StitchTool) ResetDefaults() {
	*t = StitchTool{}
	t.ensure()
}
