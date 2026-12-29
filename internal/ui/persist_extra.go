package ui

import (
	"encoding/json"

	"github.com/lllll081926i/imageflow-go/internal/cutout"
	"github.com/lllll081926i/imageflow-go/internal/engine"
)

// 额外的参数持久化/命名预设支持：以下工具此前没有实现 persistableTool，
// 导致标题栏没有书签预设与恢复默认按钮，切换工具后参数也不保留。
// 每个类型只保存参数面板字段，不保存密码、任务或预览缓存；图像图层等
// 需要持久化的内容引用会按既有字段规则保存。

type gridParams struct {
	Grid    int     `json:"grid"`
	Format  string  `json:"format"`
	Quality float64 `json:"quality"`
}

func (t *GridTool) ExportParams() (any, error) {
	t.ensure()
	return gridParams{Grid: t.grid, Format: t.format, Quality: t.quality}, nil
}

func (t *GridTool) ImportParams(raw json.RawMessage) error {
	var p gridParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.grid, t.format, t.quality = p.Grid, p.Format, p.Quality
	t.ensure()
	return nil
}

func (t *GridTool) ResetDefaults() {
	*t = GridTool{}
	t.ensure()
}

type layoutParams struct {
	Rows    int     `json:"rows"`
	Cols    int     `json:"cols"`
	Square  bool    `json:"square"`
	Format  string  `json:"format"`
	Quality float64 `json:"quality"`
}

func (t *LayoutTool) ExportParams() (any, error) {
	t.ensure()
	return layoutParams{Rows: t.rows, Cols: t.cols, Square: t.square, Format: t.format, Quality: t.quality}, nil
}

func (t *LayoutTool) ImportParams(raw json.RawMessage) error {
	var p layoutParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.rows, t.cols, t.square, t.format, t.quality = p.Rows, p.Cols, p.Square, p.Format, p.Quality
	t.ensure()
	return nil
}

func (t *LayoutTool) ResetDefaults() {
	*t = LayoutTool{}
	t.ensure()
}

type pdfParams struct {
	Mode        int     `json:"mode"`
	Layout      string  `json:"layout"`
	Rows        float64 `json:"rows"`
	Cols        float64 `json:"cols"`
	PageSize    string  `json:"page_size"`
	Margin      float64 `json:"margin"`
	Title       string  `json:"title"`
	Author      string  `json:"author"`
	Orientation int     `json:"orientation"`
	FitMode     string  `json:"fit_mode"`
	Quality     float64 `json:"quality"`
}

func (t *PDFTool) ExportParams() (any, error) {
	t.ensure()
	return pdfParams{
		Mode: t.mode, Layout: t.layout, Rows: t.rows, Cols: t.cols, PageSize: t.pageSize,
		Margin: t.margin, Title: t.title, Author: t.author, Orientation: t.orientation,
		FitMode: t.fitMode, Quality: t.quality,
	}, nil
}

func (t *PDFTool) ImportParams(raw json.RawMessage) error {
	var p pdfParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.mode, t.layout, t.rows, t.cols, t.pageSize = p.Mode, p.Layout, p.Rows, p.Cols, p.PageSize
	t.margin, t.title, t.author, t.orientation = p.Margin, p.Title, p.Author, p.Orientation
	t.fitMode, t.quality = p.FitMode, p.Quality
	if t.rows == 0 {
		t.rows = 2
	}
	if t.cols == 0 {
		t.cols = 2
	}
	if t.pageSize == "" {
		t.pageSize = "A4"
	}
	if t.layout == "" {
		t.layout = "single"
	}
	if t.fitMode == "" {
		t.fitMode = "contain"
	}
	if t.quality == 0 {
		t.quality = 90
	}
	t.initialised = true
	return nil
}

func (t *PDFTool) ResetDefaults() {
	t.mode = 0
	t.layout = "single"
	t.rows, t.cols = 2, 2
	t.pageSize = "A4"
	t.margin = 36
	t.title, t.author = "", ""
	t.orientation = 0
	t.fitMode = "contain"
	t.quality = 90
	t.password = ""
	t.initialised = true
}

type iconParams struct {
	Padding      float64 `json:"padding"`
	Radius       float64 `json:"radius"`
	FitMode      int     `json:"fit_mode"`
	BgHex        string  `json:"bg_hex"`
	WithICO      bool    `json:"with_ico"`
	WithFav      bool    `json:"with_favicon"`
	WithSVG      bool    `json:"with_svg"`
	WithICNS     bool    `json:"with_icns"`
	WithManifest bool    `json:"with_manifest"`
	AppName      string  `json:"app_name"`
}

func (t *IconTool) ExportParams() (any, error) {
	t.ensure()
	return iconParams{
		Padding: t.padding, Radius: t.radius, FitMode: t.fitMode, BgHex: t.bgHex,
		WithICO: t.withICO, WithFav: t.withFav, WithSVG: t.withSVG,
		WithICNS: t.withICNS, WithManifest: t.withManifest, AppName: t.appName,
	}, nil
}

func (t *IconTool) ImportParams(raw json.RawMessage) error {
	var p iconParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.padding, t.radius, t.fitMode, t.bgHex = p.Padding, p.Radius, p.FitMode, p.BgHex
	t.withICO, t.withFav, t.withSVG = p.WithICO, p.WithFav, p.WithSVG
	t.withICNS, t.withManifest, t.appName = p.WithICNS, p.WithManifest, p.AppName
	t.background = colorOf(t.bgHex)
	t.initialised = true
	return nil
}

func (t *IconTool) ResetDefaults() {
	t.padding, t.radius, t.fitMode = 0, 0, 0
	t.bgHex = ""
	t.background = colorOf("")
	t.withICO, t.withFav, t.withSVG = true, true, true
	t.withICNS, t.withManifest, t.appName = false, false, ""
	t.initialised = true
}

type gifParams struct {
	Action       int     `json:"action"`
	Loop         float64 `json:"loop"`
	Speed        float64 `json:"speed"`
	Quality      float64 `json:"quality"`
	Width        float64 `json:"width"`
	Height       float64 `json:"height"`
	FrameStart   float64 `json:"frame_start"`
	FrameEnd     float64 `json:"frame_end"`
	Maintain     bool    `json:"maintain"`
	Format       string  `json:"format"`
	SourceFPS    float64 `json:"source_fps"`
	VideoMaxSide float64 `json:"video_max_side"`
	StartSec     float64 `json:"start_sec"`
	EndSec       float64 `json:"end_sec"`
}

func (t *GIFTool) ExportParams() (any, error) {
	t.ensure()
	return gifParams{
		Action: t.action, Loop: t.loop, Speed: t.speed, Quality: t.quality, Width: t.width,
		Height: t.height, FrameStart: t.frameStart, FrameEnd: t.frameEnd, Maintain: t.maintain,
		Format: t.format, SourceFPS: t.sourceFPS, VideoMaxSide: t.videoMaxSide,
		StartSec: t.startSec, EndSec: t.endSec,
	}, nil
}

func (t *GIFTool) ImportParams(raw json.RawMessage) error {
	var p gifParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.action, t.loop, t.speed, t.quality, t.width, t.height = p.Action, p.Loop, p.Speed, p.Quality, p.Width, p.Height
	t.frameStart, t.frameEnd, t.maintain, t.format = p.FrameStart, p.FrameEnd, p.Maintain, p.Format
	t.sourceFPS, t.videoMaxSide, t.startSec, t.endSec = p.SourceFPS, p.VideoMaxSide, p.StartSec, p.EndSec
	if t.action < 0 || t.action >= len(gifActions) {
		t.action = 1
	}
	if t.speed == 0 {
		t.speed = 1
	}
	if t.quality == 0 {
		t.quality = 80
	}
	if t.format == "" {
		t.format = "gif"
	}
	if t.width == 0 {
		t.width = 480
	}
	if t.sourceFPS == 0 {
		t.sourceFPS = 12
	}
	if t.videoMaxSide == 0 {
		t.videoMaxSide = 360
	}
	t.initialised = true
	return nil
}

func (t *GIFTool) ResetDefaults() {
	t.action, t.loop, t.speed, t.quality = 1, 0, 1, 80
	t.width, t.height = 480, 0
	t.frameStart, t.frameEnd = 0, 0
	t.maintain, t.format = true, "gif"
	t.sourceFPS, t.videoMaxSide = 12, 360
	t.startSec, t.endSec = 0, 0
	t.initialised = true
}

type richTextParams struct {
	InputMode  int     `json:"input_mode"`
	Markdown   string  `json:"markdown"`
	Width      float64 `json:"width"`
	Padding    float64 `json:"padding"`
	FontSize   float64 `json:"font_size"`
	LineHeight float64 `json:"line_height"`
	Theme      string  `json:"theme"`
	FontName   string  `json:"font_name"`
	BgHex      string  `json:"bg_hex"`
	TextHex    string  `json:"text_hex"`
	HeadingHex string  `json:"heading_hex"`
	AccentHex  string  `json:"accent_hex"`
	Heading    string  `json:"heading"`
	Body       string  `json:"body"`
	Quote      string  `json:"quote"`
	ListItems  string  `json:"list_items"`
	ImagePath  string  `json:"image_path"`
	ImagePct   float64 `json:"image_pct"`
}

func (t *RichTextTool) ExportParams() (any, error) {
	t.ensure()
	return richTextParams{
		InputMode: t.inputMode, Markdown: t.markdown, Width: t.width, Padding: t.padding,
		FontSize: t.fontSize, LineHeight: t.lineHeight, Theme: t.theme, FontName: t.fontName,
		BgHex: t.bgHex, TextHex: t.textHex, HeadingHex: t.headingHex, AccentHex: t.accentHex,
		Heading: t.heading, Body: t.body, Quote: t.quote, ListItems: t.listItems,
		ImagePath: t.imagePath, ImagePct: t.imagePct,
	}, nil
}

func (t *RichTextTool) ImportParams(raw json.RawMessage) error {
	var p richTextParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.inputMode, t.markdown, t.width, t.padding = p.InputMode, p.Markdown, p.Width, p.Padding
	t.fontSize, t.lineHeight, t.theme, t.fontName = p.FontSize, p.LineHeight, p.Theme, p.FontName
	t.bgHex, t.textHex, t.headingHex, t.accentHex = p.BgHex, p.TextHex, p.HeadingHex, p.AccentHex
	t.heading, t.body, t.quote, t.listItems = p.Heading, p.Body, p.Quote, p.ListItems
	t.imagePath, t.imagePct = p.ImagePath, p.ImagePct
	t.initialised = true
	t.background = colorOf(t.bgHex)
	t.textColor = colorOf(t.textHex)
	t.headingCol = colorOf(t.headingHex)
	t.accentCol = colorOf(t.accentHex)
	t.ensure()
	return nil
}

func (t *RichTextTool) ResetDefaults() {
	*t = RichTextTool{}
	t.ensure()
}

type emoteParams struct {
	Template      int     `json:"template"`
	Top           string  `json:"top"`
	Bottom        string  `json:"bottom"`
	Center        string  `json:"center"`
	Font          string  `json:"font"`
	Size          float64 `json:"size"`
	ColorHex      string  `json:"color_hex"`
	Stroke        float64 `json:"stroke"`
	StrokeHex     string  `json:"stroke_hex"`
	Shadow        bool    `json:"shadow"`
	BubbleHex     string  `json:"bubble_hex"`
	StickerBorder float64 `json:"sticker_border"`
	PlatformSize  int     `json:"platform_size"`
	Start         float64 `json:"start"`
	End           float64 `json:"end"`
	ApplyLoop     bool    `json:"apply_loop"`
	Loop          float64 `json:"loop"`
	Format        int     `json:"format"`
}

func (t *EmoteTool) ExportParams() (any, error) {
	t.ensure()
	return emoteParams{
		Template: t.template, Top: t.top, Bottom: t.bottom, Center: t.center, Font: t.font,
		Size: t.size, ColorHex: t.colorHex, Stroke: t.stroke, StrokeHex: t.strokeHex,
		Shadow: t.shadow, BubbleHex: t.bubbleHex, StickerBorder: t.stickerBorder,
		PlatformSize: t.platformSize, Start: t.start, End: t.end, ApplyLoop: t.applyLoop,
		Loop: t.loop, Format: t.format,
	}, nil
}

func (t *EmoteTool) ImportParams(raw json.RawMessage) error {
	var p emoteParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.template, t.top, t.bottom, t.center, t.font = p.Template, p.Top, p.Bottom, p.Center, p.Font
	t.size, t.colorHex, t.stroke, t.strokeHex = p.Size, p.ColorHex, p.Stroke, p.StrokeHex
	t.shadow, t.bubbleHex, t.stickerBorder = p.Shadow, p.BubbleHex, p.StickerBorder
	t.platformSize, t.start, t.end, t.applyLoop = p.PlatformSize, p.Start, p.End, p.ApplyLoop
	t.loop, t.format = p.Loop, p.Format
	t.color = colorOf(t.colorHex)
	t.strokeCol = colorOf(t.strokeHex)
	t.bubble = colorOf(t.bubbleHex)
	t.initialised = true
	t.ensure()
	return nil
}

func (t *EmoteTool) ResetDefaults() {
	*t = EmoteTool{}
	t.ensure()
}

type collageStudioParams struct {
	Width  float64              `json:"width"`
	Height float64              `json:"height"`
	Preset string               `json:"preset"`
	BgHex  string               `json:"bg_hex"`
	Step   float64              `json:"step"`
	Layers []engine.CanvasLayer `json:"layers,omitempty"`
}

func (t *CollageStudioTool) ExportParams() (any, error) {
	t.ensure()
	return collageStudioParams{
		Width: t.width, Height: t.height, Preset: t.preset, BgHex: t.bgHex, Step: t.step,
		Layers: append([]engine.CanvasLayer(nil), t.layers...),
	}, nil
}

func (t *CollageStudioTool) ImportParams(raw json.RawMessage) error {
	var p collageStudioParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.width, t.height, t.preset, t.bgHex, t.step = p.Width, p.Height, p.Preset, p.BgHex, p.Step
	t.bg = colorOf(t.bgHex)
	t.layers = append([]engine.CanvasLayer(nil), p.Layers...)
	if t.selected >= len(t.layers) {
		t.selected = len(t.layers) - 1
	}
	t.previewKey = ""
	t.ensure()
	return nil
}

func (t *CollageStudioTool) ResetDefaults() {
	t.width, t.height = 1200, 1200
	t.preset = ""
	t.bgHex = "#FFFFFF"
	t.bg = colorOf(t.bgHex)
	t.step = 10
	t.layers = nil
	t.selected = -1
	t.previewKey = ""
}

type paletteParams struct {
	Name         string  `json:"name,omitempty"`
	SwatchHeight float64 `json:"swatch_height"`
	Count        float64 `json:"count"`
	IncludeText  bool    `json:"include_text"`
	Format       string  `json:"format"`
}

func (t *PaletteTool) ExportParams() (any, error) {
	t.ensure()
	return paletteParams{Name: t.name, SwatchHeight: t.swatchHeight, Count: t.count, IncludeText: t.includeText, Format: t.format}, nil
}

func (t *PaletteTool) ImportParams(raw json.RawMessage) error {
	var p paletteParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.name = p.Name
	t.swatchHeight, t.count, t.includeText, t.format = p.SwatchHeight, p.Count, p.IncludeText, p.Format
	t.initialised = true
	t.ensure()
	return nil
}

func (t *PaletteTool) ResetDefaults() {
	t.name = ""
	t.swatchHeight, t.count, t.includeText, t.format = 96, 10, true, "png"
	t.initialised = true
}

type metadataParams struct {
	Mode      int  `json:"mode"`
	FrameDark bool `json:"frame_dark"`
}

func (t *MetadataTool) ExportParams() (any, error) {
	return metadataParams{Mode: t.mode, FrameDark: t.frameDark}, nil
}

func (t *MetadataTool) ImportParams(raw json.RawMessage) error {
	var p metadataParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.mode, t.frameDark = p.Mode, p.FrameDark
	return nil
}

func (t *MetadataTool) ResetDefaults() {
	t.mode, t.frameDark = 0, false
}

type dedupeParams struct {
	Threshold float64 `json:"threshold"`
}

func (t *DedupeTool) ExportParams() (any, error) {
	t.ensure()
	return dedupeParams{Threshold: t.threshold}, nil
}

func (t *DedupeTool) ImportParams(raw json.RawMessage) error {
	p := dedupeParams{Threshold: 6}
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.threshold = p.Threshold
	t.initialised = true
	t.ensure()
	return nil
}

func (t *DedupeTool) ResetDefaults() {
	t.threshold = 6
	t.initialised = true
}

type compareParams struct {
	Align    int     `json:"align"`
	Gain     float64 `json:"gain"`
	ShowDiff bool    `json:"show_diff"`
	ViewMode int     `json:"view_mode"`
}

func (t *CompareTool) ExportParams() (any, error) {
	t.ensure()
	return compareParams{Align: t.align, Gain: t.gain, ShowDiff: t.showDiff, ViewMode: t.viewMode}, nil
}

func (t *CompareTool) ImportParams(raw json.RawMessage) error {
	var p compareParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.align, t.gain, t.showDiff, t.viewMode = p.Align, p.Gain, p.ShowDiff, p.ViewMode
	t.ensure()
	return nil
}

func (t *CompareTool) ResetDefaults() {
	t.align, t.gain, t.showDiff, t.viewMode = 0, 2, false, 0
}

type analysisParams struct {
	LogY        bool  `json:"log_y"`
	ShowRGB     bool  `json:"show_rgb"`
	ChannelMask uint8 `json:"channel_mask"`
}

func (t *AnalysisTool) ExportParams() (any, error) {
	t.ensure()
	return analysisParams{LogY: t.logY, ShowRGB: t.showRGB, ChannelMask: t.channelMask}, nil
}

func (t *AnalysisTool) ImportParams(raw json.RawMessage) error {
	var p analysisParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.logY, t.showRGB, t.channelMask = p.LogY, p.ShowRGB, p.ChannelMask
	if t.channelMask == 0 {
		t.channelMask = 0x0F
	}
	t.initialised = true
	return nil
}

func (t *AnalysisTool) ResetDefaults() {
	t.logY = false
	t.showRGB = true
	t.channelMask = 0x0F
	t.initialised = true
}

type annotateParams struct {
	Tool     int     `json:"tool"`
	ColorHex string  `json:"color_hex"`
	Width    float64 `json:"width"`
	Text     string  `json:"text"`
	Size     float64 `json:"size"`
	Strength float64 `json:"strength"`
	Fill     bool    `json:"fill"`
}

func (t *AnnotateTool) ExportParams() (any, error) {
	t.ensure()
	return annotateParams{
		Tool: t.tool, ColorHex: t.colorHex, Width: t.width, Text: t.text,
		Size: t.size, Strength: t.strength, Fill: t.fill,
	}, nil
}

func (t *AnnotateTool) ImportParams(raw json.RawMessage) error {
	var p annotateParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.tool, t.colorHex, t.width, t.text = p.Tool, p.ColorHex, p.Width, p.Text
	t.size, t.strength, t.fill = p.Size, p.Strength, p.Fill
	t.color = colorOf(t.colorHex)
	t.ensure()
	return nil
}

func (t *AnnotateTool) ResetDefaults() {
	t.tool, t.colorHex, t.width, t.text = 0, "#EF4444", 4, ""
	t.color = colorOf(t.colorHex)
	t.size, t.strength, t.fill = 48, 12, false
}

type cutoutParams struct {
	Model        string  `json:"model"`
	Feather      float64 `json:"feather"`
	Despill      float64 `json:"despill"`
	Threshold    float64 `json:"threshold"`
	BgMode       int     `json:"bg_mode"`
	BgHex        string  `json:"bg_hex"`
	BgToHex      string  `json:"bg_to_hex"`
	IDPreset     int     `json:"id_preset"`
	PrintSheet   bool    `json:"print_sheet"`
	AutoTrim     bool    `json:"auto_trim"`
	OutlineWidth float64 `json:"outline_width"`
	OutlineHex   string  `json:"outline_hex"`
	Shadow       bool    `json:"shadow"`
	OutFormat    int     `json:"out_format"`
}

func (t *CutoutTool) ExportParams() (any, error) {
	t.ensure()
	return cutoutParams{
		Model: t.model, Feather: t.feather, Despill: t.despill, Threshold: t.threshold,
		BgMode: t.bgMode, BgHex: t.bgHex, BgToHex: t.bgToHex, IDPreset: t.idPreset,
		PrintSheet: t.printSheet, AutoTrim: t.autoTrim, OutlineWidth: t.outlineWidth,
		OutlineHex: t.outlineHex, Shadow: t.shadow, OutFormat: t.outFormat,
	}, nil
}

func (t *CutoutTool) ImportParams(raw json.RawMessage) error {
	var p cutoutParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	t.model, t.feather, t.despill, t.threshold = p.Model, p.Feather, p.Despill, p.Threshold
	t.bgMode, t.bgHex, t.bgToHex, t.idPreset = p.BgMode, p.BgHex, p.BgToHex, p.IDPreset
	t.printSheet, t.autoTrim, t.outlineWidth = p.PrintSheet, p.AutoTrim, p.OutlineWidth
	t.outlineHex, t.shadow, t.outFormat = p.OutlineHex, p.Shadow, p.OutFormat
	t.bgColor = colorOf(t.bgHex)
	t.bgToColor = colorOf(t.bgToHex)
	t.outlineColor = colorOf(t.outlineHex)
	t.initialised = true
	t.previewKey = ""
	t.ensure()
	return nil
}

func (t *CutoutTool) ResetDefaults() {
	t.editor = maskEditor{}
	t.model = ""
	t.feather = 0
	t.despill = 0
	t.threshold = 0
	t.advanced = false
	t.bgMode, t.idPreset, t.outFormat = 0, 0, 0
	t.printSheet, t.autoTrim, t.outlineWidth, t.shadow = false, false, 0, false
	t.bgHex, t.bgToHex, t.outlineHex = "", "", ""
	t.initialised = false
	t.previewKey = ""
	t.ensure()
}

var _ = cutout.DefaultModel
