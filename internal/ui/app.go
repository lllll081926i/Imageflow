// Package ui is the MyGo native interface of ImageFlow.
package ui

import (
	"context"
	"fmt"
	"image"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	mygostyle "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"

	"github.com/lllll081926i/imageflow-go/internal/appcache"
	"github.com/lllll081926i/imageflow-go/internal/batch"
	"github.com/lllll081926i/imageflow-go/internal/brand"
	"github.com/lllll081926i/imageflow-go/internal/engine"
	"github.com/lllll081926i/imageflow-go/internal/paths"
	"github.com/lllll081926i/imageflow-go/internal/settings"
	"github.com/lllll081926i/imageflow-go/internal/thumbs"
)

// Tool is one page of the workbench.
type Tool interface {
	// ID is the tool's stable identifier. It survives a rename, a reorder and an
	// insertion, and it is what the saved sidebar order stores: an index would be
	// reinterpreted as soon as a page is added.
	ID() string
	// Name is the label in the side navigation and the page title.
	Name() string
	// Icon is the nav glyph.
	Icon() *icons.Glyph
	// Panel builds the tool's parameters.
	Panel(a *App)
	// PreviewCaption describes what the preview will hold, shown in the preview
	// header. The preview itself is drawn once, by the input card.
	PreviewCaption(a *App) string
	// Run starts the batch for the current parameters.
	Run(a *App)
}

// previewWidget is implemented by a tool whose preview is more than one picture:
// a collage, for instance, composes several inputs and receives pointer input.
// The input card asks for it instead of drawing the shared single-file preview.
type previewWidget interface {
	// PreviewPanel draws the tool's own preview inside the input card. The
	// Element it builds is the whole preview area; the tool sizes it itself.
	PreviewPanel(a *App)
}

// App is the whole interface state.
//
// The batch goroutine updates Status, Progress, ProgressText and Running from
// outside the UI thread, so those four are guarded by mu; the view reads them
// through signals synchronized via Sync / post.
type App struct {
	clipboardCache appcache.Session
	cacheJob       studioJob[appcache.Report]
	sourceTestJob  studioJob[string]
	sourceTestSeq  int
	cacheVersion   uint64
	cacheNextScan  time.Time
	cacheCleaning  atomic.Bool
	mu             sync.Mutex
	Session        *batch.Session
	Thumbs         *thumbs.Cache
	Window         *mygo.Window

	Active       int
	ShowSettings bool
	// ShowHome draws the landing page instead of a tool. It is the app's start
	// state: twenty-five rows in a column is a list to read, not a place to start.
	ShowHome bool
	// searchQuery 保存首页工具搜索，不改变侧栏导航。
	searchQuery string
	// collapsedGroups holds the sidebar groups the user folded away, keyed by
	// group. A missing key means open.
	collapsedGroups map[string]bool
	Tools           []Tool

	Status        string
	Progress      float32
	ProgressText  string
	Running       bool
	canvasOutputs map[string]string
	rowResultTool string

	// planMu guards planned, the output paths already reserved by the batch in
	// flight, so two rows never resolve to the same file name.
	planMu     sync.Mutex
	planned    paths.OutputReservations
	fileThumbs fileThumbnailCache

	// previewMu 保护预览图像、选中路径与请求版本；previewFocus 仅由界面线程使用。
	lastPreview         image.Image
	previewBitmap       *myui.Bitmap
	previewBitmapSrc    image.Image
	previewView         previewViewport
	previewMu           sync.Mutex
	previewPath         string
	previewRevealPath   string
	previewVersion      uint64
	previewLoading      bool
	previewFocusPending bool
	previewLoadMu       sync.Mutex
	previewFocus        myui.Element
	homeSearchFocus     myui.Element
	lastPageKey         string
	lastPagePos         int
	pageEnter           mygostyle.Attr
	pageEnterY          float32
	fileLayout          int
	fileSelection       int
	fileFilter          int
	fileFilterSig       *myui.Signal[int]
	retryFailedOnly     bool
	// scrollStates remembers each page's scroll container position so switching
	// tools or opening settings and returning restores where the reader was.
	// Created and read on the UI thread only, like the rest of the view state.
	scrollStates        map[string]*myui.ScrollState
	studioPreview       studioJob[image.Image]
	studioOutput        image.Image
	studioSourceVersion uint64
	studioToolID        string
	studioPreviewError  string
	studioPreviewBusy   bool
	toolState           toolStateStore
	singleItemPath      string

	// quitting is set when the user asked to quit, so the close handler stops
	// hiding the window. quitWithoutTray makes close quit outright, for a
	// desktop with no tray entry to restore a hidden window from.
	quitting        bool
	quitWithoutTray bool

	// update holds the state of the last update check, and lastUpdate the found
	// release so Install can use it.
	update     updateState
	lastUpdate interface {
		Install(ctx context.Context, progress func(int64, int64)) error
	}

	// Settings holds the editable copy shown in the settings page, owned by the UI
	// thread. Background goroutines (a dialog, a drop) never write it: they record
	// their result in Session.Settings under that struct's lock, and the next frame
	// pulls the recent-folder lists across in applyPendingSettings.
	Settings      settings.Settings
	settingsBase  settings.Settings
	importMu      sync.Mutex
	importWorkMu  sync.Mutex
	importCancel  context.CancelFunc
	importContext context.Context
	importPending int

	// railCollapsed hides the tool labels and narrows the rail, as the original
	// sidebar's 收起侧栏 action did. The width animates, so the cards beside it
	// slide instead of jumping.
	railCollapsed bool

	// savedFlash and savedUntil drive the settings page's "已保存" note, which
	// fades out on its own instead of sitting there until the next save.
	savedFlash string
	savedUntil time.Time
	savedTimer *time.Timer

	// pendingPicker holds paths chosen by background file dialogs. A dialog
	// goroutine must never write a panel field directly: that field is bound to
	// a TextInput the UI thread reads every frame. The UI thread drains this
	// map in applyPendingSettings.
	pickerMu      sync.Mutex
	pendingPicker map[*string]string
	// pendingDone holds the completion callbacks queued with those paths. They run
	// on the UI thread after the fields are applied, so a page starts its work on
	// the value it can actually see.
	pendingDone []func()

	// collage saves the拼图 page's parameters in the background. The UI thread
	// hands a snapshot to collageMu, and a single timer writes it, so a slider
	// drag does not turn into one file write per frame.
	collageMu      sync.Mutex
	collagePending *settings.Collage
	collageTimer   *time.Timer
	collageSig     string

	// railOrder is the sidebar's row order: position → index into Tools. It is a
	// permutation, so a tool keeps its identity, its page and its selection while
	// only its position changes. Zero length means "the natural order".
	railOrder []int
	// railOrderIDs is the same order as stable identifiers. It is the persistent
	// form; railOrder is the per-frame index form derived from it.
	railOrderIDs []string
	// railDragPos and railDragFromPos are ordinals among the *visible* tool rows.
	// A group header is not a row: a drag moves a tool past other tools, and the
	// group standing between them is a label, not a slot.
	railDragPos     int
	railDragFromPos int
	// railRevealTool asks the rail to scroll one row into view on the next frame.
	// Selecting a page from the landing page or from a search result must bring its
	// row into sight, otherwise the sidebar shows a selection nobody can see.
	railRevealTool int
	// windowWidth is the frame's window width, read once per frame. The rail's
	// auto-collapse rule reads it, so the app answers the question instead of every
	// caller measuring the window again.
	windowWidth float32
	// railRowsCache and railRowsKeyValue memoise the row table for one frame shape.
	railRowsCache    []railRow
	railRowsKeyValue string
	// The long-press and drag state. railPressTool is the tool whose row is being
	// pressed; railDragTool is the one lifted, which is set once the press has
	// lasted long enough to be a drag.
	railPressTool  int
	railPressAt    time.Time
	railPressMoved float32
	railPressGrabY float32
	railPressListY float32
	railDragTool   int
	railDragFrom   int
	railDragTo     int
	railDragY      float32
	// railSuppressClick swallows the click the engine reports for the release that
	// ended a reorder drag, so dropping a row does not also switch to its page.
	railSuppressClick bool

	// Reactive signals driving MyGo 1.0 views. Lazily initialized by ensureSignals.
	sigOnce          sync.Once
	activeSig        *myui.Signal[int]
	showSettingsSig  *myui.Signal[bool]
	showHomeSig      *myui.Signal[bool]
	searchQuerySig   *myui.Signal[string]
	railCollapsedSig *myui.Signal[bool]
	fileLayoutSig    *myui.Signal[int]
	railOrderRev     *myui.Signal[int]
	railDragRev      *myui.Signal[int]
	panelRevSig      *myui.Signal[int]
	settingsRevSig   *myui.Signal[int]
	itemsRevSig      *myui.Signal[uint64]
	previewPathSig   *myui.Signal[string]
	previewRevSig    *myui.Signal[uint64]
	statusSig        *myui.Signal[string]
	savedFlashSig    *myui.Signal[string]
	runningSig       *myui.Signal[bool]
	importingSig     *myui.Signal[bool]
	progressSig      *myui.Signal[float32]
	progressLabelSig *myui.Signal[string]
	updateSig        *myui.Signal[uint64]
	railRevealSig    *myui.Signal[int]
	reducedMotionSig *myui.Signal[bool]
	lastPillY        float32
	hasLastPillY     bool
	postUI           func(func())
	// postMu guards posted and postUI: posts may come from background
	// goroutines while the view mounts or a test swaps windows.
	postMu sync.Mutex
	posted []func()
	// darkMode mirrors the mounted view's theme so background-safe helpers
	// (such as the rich-text preview request) can pick the dark default
	// without touching the UI runtime outside a render.
	darkMode            atomic.Bool
	railLongPressCancel func()
	activePanelScope    *controlScope
}

// applyPendingSettings copies the folder history a background goroutine recorded
// into the editable settings. It runs on the UI thread and leaves unsaved edits to
// the other fields alone.
func (a *App) applyPendingSettings() {
	// Drain dialog results on the UI thread before the controls read their
	// bound fields, so no background goroutine writes view state directly.
	a.pickerMu.Lock()
	picked := len(a.pendingPicker) > 0
	for dst, path := range a.pendingPicker {
		*dst = path
	}
	clear(a.pendingPicker)
	done := a.pendingDone
	a.pendingDone = nil
	a.pickerMu.Unlock()
	// The completion callbacks run after every field was applied, so a page that
	// reloads a picture on selection reads the path it just received.
	for _, fn := range done {
		fn()
	}
	// A new background picture changes the collage preview, which is keyed by its
	// inputs: dropping the key here is what makes the next frame recompose.
	if picked {
		if tool, ok := a.ActiveTool().(*CollageTool); ok && tool != nil {
			tool.previewKey = ""
		}
	}
	// Slot replacements chosen by a double click come through their own queue on
	// the tool, because they are keyed by slot rather than by a bound field.
	if tool, ok := a.ActiveTool().(*CollageTool); ok && tool != nil {
		a.pickerMu.Lock()
		for cell, path := range tool.pendingCells {
			if tool.overrides == nil {
				tool.overrides = map[int]string{}
			}
			tool.overrides[cell] = path
			tool.previewKey = ""
		}
		clear(tool.pendingCells)
		a.pickerMu.Unlock()
	}

	a.Session.Mu.Lock()
	recentIn := append([]string(nil), a.Session.Settings.RecentInputDirs...)
	recentOut := append([]string(nil), a.Session.Settings.RecentOutputDirs...)
	outDir := a.Session.Settings.DefaultOutputDir
	a.Session.Mu.Unlock()
	a.Settings.RecentInputDirs = recentIn
	a.Settings.RecentOutputDirs = recentOut
	if a.Settings.DefaultOutputDir == a.settingsBase.DefaultOutputDir {
		a.Settings.DefaultOutputDir = outDir
	}
	a.settingsBase.DefaultOutputDir = outDir
	a.settingsBase.RecentInputDirs = append([]string(nil), recentIn...)
	a.settingsBase.RecentOutputDirs = append([]string(nil), recentOut...)
}

// collageSignature summarises a collage snapshot, so an unchanged frame does not
// schedule a settings write.
func collageSignature(c settings.Collage) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d|%s|%v|%d|%d|%v|", c.GroupCount, c.PresetID, c.UseCustom, c.GridCols, c.GridRows, c.GridParents)
	fmt.Fprintf(&b, "%s|%s|%d|%d,%d,%d,%d|%d|%d|%d|%d|", c.AspectID, c.CustomRatio, c.LongEdge,
		c.MarginTop, c.MarginRight, c.MarginBottom, c.MarginLeft, c.Seam, c.Gap, c.Radius, c.Fit)
	fmt.Fprintf(&b, "%s|%d|%d|%d|%d|", c.Background, c.BackgroundDim, c.Mode, c.Format, c.Quality)
	fmt.Fprintf(&b, "%v|%s|%d|%.3f|%.1f|%d|", c.Watermark, c.WatermarkText, c.WatermarkSize,
		c.WatermarkOpacity, c.WatermarkAngle, c.WatermarkDensity)
	for _, m := range c.Marks {
		fmt.Fprintf(&b, "%+v;", m)
	}
	return b.String()
}

// SetStatus records a status line from any goroutine.
func (a *App) SetStatus(text string) {
	a.mu.Lock()
	a.Status = text
	a.mu.Unlock()
	if a.statusSig != nil {
		a.post(func() {
			if a.statusSig != nil {
				cur := a.StatusLine()
				if a.statusSig.Peek() != cur {
					a.statusSig.Set(cur)
				}
			}
		})
	}
}

// SaveCollage schedules a write of the collage page's parameters.
//
// The values are copied on the UI thread and written by a single debounced timer
// 600 ms later: every slider drag or drag of a cell changes them dozens of times a
// second, and one file write per frame would make a cheap edit expensive.
func (a *App) SaveCollage(c settings.Collage) {
	a.collageMu.Lock()
	// A signature check keeps a frame that changed nothing from scheduling a
	// write; equality is by value, so two identical snapshots skip the timer.
	sig := collageSignature(c)
	if sig == a.collageSig {
		a.collageMu.Unlock()
		return
	}
	a.collageSig = sig
	copyOf := c
	copyOf.Marks = append([]settings.CollageMark(nil), c.Marks...)
	copyOf.GridParents = append([]int(nil), c.GridParents...)
	a.collagePending = &copyOf
	if a.collageTimer != nil {
		a.collageTimer.Stop()
	}
	a.collageTimer = time.AfterFunc(600*time.Millisecond, a.flushCollage)
	a.collageMu.Unlock()
}

// flushCollage writes the pending collage parameters, if any.
//
// It may run from the debounce timer's goroutine, so it only writes Session
// (which owns its own lock). App.Settings and settingsBase are UI-thread state:
// writing them here raced with Sync/SaveSettings. persistSettings merges by
// comparing fields against settingsBase, so a collage left untouched on the
// settings page never overwrites what this function stored.
func (a *App) flushCollage() {
	a.collageMu.Lock()
	pending := a.collagePending
	a.collagePending = nil
	a.collageTimer = nil
	a.collageMu.Unlock()
	if pending == nil {
		return
	}
	value := *pending
	if err := a.Session.UpdateSettings(func(next *settings.Settings) {
		next.Collage = value
	}); err != nil {
		a.SetStatus("保存拼图设置失败：" + err.Error())
		a.Invalidate()
		return
	}
}

// FlushCollage writes the pending collage parameters now, for shutdown.
func (a *App) FlushCollage() {
	for _, tool := range a.Tools {
		if c, ok := tool.(*CollageTool); ok && c.initialised {
			c.persist(a)
		}
	}
	a.collageMu.Lock()
	if a.collageTimer != nil {
		a.collageTimer.Stop()
	}
	a.collageMu.Unlock()
	a.flushCollage()
}

// flashSettingsSaved shows a short note in the save bar. It clears itself after
// a moment, and asks for the repaint that removes it.
func (a *App) flashSettingsSaved(text string) {
	const lifetime = 2400 * time.Millisecond
	a.mu.Lock()
	a.savedFlash = text
	a.savedUntil = time.Now().Add(lifetime)
	// Reuse one timer. Independent AfterFunc callbacks used to let an older
	// save erase a newer note before its own deadline.
	if a.savedTimer != nil {
		a.savedTimer.Stop()
	}
	a.savedTimer = time.AfterFunc(lifetime, func() {
		a.mu.Lock()
		// A callback that was already running when a newer flash reset the
		// timer must leave that newer note alone.
		if !time.Now().Before(a.savedUntil) {
			a.savedFlash = ""
			a.savedTimer = nil
		}
		a.mu.Unlock()
		a.Invalidate()
	})
	a.mu.Unlock()
}

// SettingsSavedFlash is the note the save bar shows, empty once it expired.
func (a *App) SettingsSavedFlash() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if time.Now().After(a.savedUntil) {
		return ""
	}
	return a.savedFlash
}

// StatusLine returns the current status line.
func (a *App) StatusLine() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.Status
}

// SetProgress records the batch progress from any goroutine.
func (a *App) SetProgress(percent float32, text string) {
	a.mu.Lock()
	a.Progress = percent
	a.ProgressText = text
	a.mu.Unlock()
	if a.progressSig != nil || a.progressLabelSig != nil {
		a.post(func() {
			pct, plabel := a.ProgressState()
			if a.progressSig != nil && a.progressSig.Peek() != pct {
				a.progressSig.Set(pct)
			}
			if a.progressLabelSig != nil && a.progressLabelSig.Peek() != plabel {
				a.progressLabelSig.Set(plabel)
			}
		})
	}
}

// ProgressState returns the progress percentage and its caption.
func (a *App) ProgressState() (float32, string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.Progress, a.ProgressText
}

// SetRunning marks the shell as busy or idle.
func (a *App) SetRunning(on bool) {
	a.mu.Lock()
	a.Running = on
	a.mu.Unlock()
	if a.runningSig != nil {
		a.post(func() {
			if a.runningSig != nil && a.runningSig.Peek() != on {
				a.runningSig.Set(on)
			}
		})
	}
}

// IsRunning reports whether a batch is in flight.
func (a *App) IsRunning() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.Running
}

// SetPreview replaces the previewed image.
func (a *App) SetPreview(img image.Image) {
	a.previewMu.Lock()
	a.previewVersion++
	a.previewLoading = false
	if img == nil {
		a.previewPath = ""
		a.previewRevealPath = ""
		a.previewFocusPending = false
		a.studioOutput = nil
		a.studioToolID = ""
		a.previewBitmap = nil
		a.previewBitmapSrc = nil
		a.previewView.sourceBitmap = nil
		a.previewView.sourceBitmapSrc = nil
	}
	a.lastPreview = img
	a.previewMu.Unlock()
}

// Preview returns the previewed image, if any.
func (a *App) Preview() image.Image {
	a.previewMu.Lock()
	defer a.previewMu.Unlock()
	if tool := a.ActiveTool(); tool != nil && tool.ID() == a.studioToolID && a.studioSourceVersion == a.previewVersion && a.studioOutput != nil {
		return a.studioOutput
	}
	return a.lastPreview
}

// SourcePreview returns the raw unedited source preview image.
func (a *App) SourcePreview() image.Image {
	a.previewMu.Lock()
	defer a.previewMu.Unlock()
	return a.lastPreview
}

// hasRawPreview checks whether a source preview is loaded without reading ActiveTool across goroutines.
func (a *App) hasRawPreview() bool {
	a.previewMu.Lock()
	defer a.previewMu.Unlock()
	return a.lastPreview != nil
}

// setStudioPreview stores a tool-specific processed preview without overwriting the shared source image.
func (a *App) setStudioPreview(toolID string, img image.Image) {
	a.previewMu.Lock()
	a.studioOutput = img
	a.studioToolID = toolID
	a.studioSourceVersion = a.previewVersion
	a.studioPreviewError = ""
	a.studioPreviewBusy = false
	a.previewMu.Unlock()
	a.syncPreview()
}

// NewApp builds the application shell with every tool registered.
func NewApp(s settings.Settings) *App {
	engine.SetExtraFontFiles(s.CustomFonts)
	a := &App{
		Session:      batch.NewSession(s),
		Thumbs:       thumbs.New(),
		Settings:     s,
		Status:       "拖入图片或文件夹开始",
		ProgressText: "",
		// The app opens on the landing page: twenty-five rows in a column is a list
		// to read, not a place to start, and a first-time user has no reason to know
		// which row they want.
		ShowHome: true,
		// -1 means "no drag": the zero value would name tool 0 as the row being
		// carried, and every frame would draw it lifted.
		railDragTool:   -1,
		railDragFrom:   -1,
		railDragTo:     -1,
		railPressTool:  -1,
		railRevealTool: -1,
	}
	a.Tools = []Tool{
		&ConvertTool{},
		&ResizeTool{},
		&CropTool{},
		&GridTool{},
		&LayoutTool{},
		&CollageTool{},
		&StitchTool{},
		&WatermarkTool{},
		&PaletteTool{},
		&IconTool{},
		&PDFTool{},
		&GIFTool{},
		&RichTextTool{},
		&CompressTool{},
		// The pages below are the增量 deliveries of the v2.0 plan: they append to
		// the existing list so no existing row moves until the user reorders it.
		&EditTool{},
		&CollageStudioTool{},
		&AnnotateTool{},
		&ScreenshotTool{},
		&GradeTool{},
		&FilterTool{},
		&CompareTool{},
		&AnalysisTool{},
		&PixelTool{},
		&EmoteTool{},
		&UpscaleTool{engine: s.AIEnginePath, models: s.AIModelsDir},
		&CutoutTool{},
		&MetadataTool{},
		&DedupeTool{},
		&PipelineTool{},
	}
	a.settingsBase = a.Session.SettingsSnapshot()
	// The row order is validated against the tool list, so it is seeded only after
	// that list exists: seeding it first repaired every stored permutation to the
	// natural order.
	//
	// A file written by v3.1.0 stores legacy indexes; those are migrated to
	// identifiers once, here, so the user's arrangement survives the upgrade and
	// every later save writes identifiers only.
	if len(s.RailOrderIDs) == 0 && len(s.RailOrder) > 0 {
		a.railOrderIDs = migrateRailOrderIDs(s.RailOrder)
		a.Settings.RailOrderIDs = append([]string(nil), a.railOrderIDs...)
		a.Settings.RailOrder = nil
	} else {
		a.railOrderIDs = append([]string(nil), s.RailOrderIDs...)
	}
	// The folded sections are restored before the first frame, so the sidebar opens
	// the way the user left it.
	a.collapsedGroups = map[string]bool{}
	for _, key := range s.RailCollapsedGroups {
		if _, known := groupByKey(key); known {
			a.collapsedGroups[key] = true
		}
	}
	a.ensureRailOrder()
	// Fill each tool's defaults up front, so the panel and the batch runner agree
	// even when the page has not been drawn yet.
	for _, tool := range a.Tools {
		if init, ok := tool.(interface{ ensure() }); ok {
			init.ensure()
		}
	}
	// The collage page's parameters live in the settings file; seed the tool from
	// them so a restored template is what the first frame draws and exports.
	if s.Collage.GroupCount > 0 {
		if tool, ok := a.toolByNameInternal("图片拼图").(*CollageTool); ok && tool != nil {
			tool.applyPersisted(s.Collage)
		}
	}
	a.toolState.loadAll(a, s)
	return a
}

// Tool identifiers. A tool's identifier is permanent: it is what a saved sidebar
// order stores, so renaming a page or renaming a label never reinterprets a
// stored arrangement.
const (
	ToolConvert    = "convert"
	ToolResize     = "resize"
	ToolCrop       = "crop"
	ToolGrid       = "grid"
	ToolLayoutPage = "layout"
	ToolCollage    = "collage"
	ToolStitch     = "stitch"
	ToolWatermark  = "watermark"
	ToolPalette    = "palette"
	ToolIcon       = "icon"
	ToolPDF        = "pdf"
	ToolGIF        = "gif"
	ToolRichText   = "richtext"
	ToolCompress   = "compress"

	ToolEdit       = "edit"
	ToolStudio     = "studio"
	ToolAnnotate   = "annotate"
	ToolScreenshot = "screenshot"
	ToolGrade      = "grade"
	ToolFilter     = "filter"
	ToolCompare    = "compare"
	ToolAnalysis   = "analysis"
	ToolPixel      = "pixel"
	ToolEmote      = "emote"
	ToolUpscale    = "upscale"
	ToolCutout     = "cutout"
	ToolMetadata   = "metadata"
	ToolDedupe     = "dedupe"
	ToolPipeline   = "pipeline"
)

// toolByNameInternal finds a registered tool by its label without a *testing.T.
func (a *App) toolByNameInternal(name string) Tool {
	for _, tool := range a.Tools {
		if tool.Name() == name {
			return tool
		}
	}
	return nil
}

// ensureSignals initializes the reactive signals used by the 1.0 view tree.
func (a *App) ensureSignals() {
	a.sigOnce.Do(func() {
		a.activeSig = myui.NewSignal(a.Active)
		a.showSettingsSig = myui.NewSignal(a.ShowSettings)
		a.showHomeSig = myui.NewSignal(a.ShowHome)
		a.searchQuerySig = myui.NewSignal(a.searchQuery)
		a.railCollapsedSig = myui.NewSignal(a.railCollapsed)
		a.fileLayoutSig = myui.NewSignal(a.fileLayout)
		a.fileFilterSig = myui.NewSignal(a.fileFilter)
		a.railOrderRev = myui.NewSignal(0)
		a.railDragRev = myui.NewSignal(0)
		a.panelRevSig = myui.NewSignal(0)
		a.settingsRevSig = myui.NewSignal(0)
		a.itemsRevSig = myui.NewSignal(uint64(0))
		a.previewPathSig = myui.NewSignal(a.selectedPreviewPath())
		a.previewRevSig = myui.NewSignal(uint64(0))
		a.statusSig = myui.NewSignal(a.StatusLine())
		a.savedFlashSig = myui.NewSignal(a.SettingsSavedFlash())
		a.runningSig = myui.NewSignal(a.IsRunning())
		a.importingSig = myui.NewSignal(a.IsImporting())
		pct, plabel := a.ProgressState()
		a.progressSig = myui.NewSignal(pct)
		a.progressLabelSig = myui.NewSignal(plabel)
		a.updateSig = myui.NewSignal(uint64(0))
		a.railRevealSig = myui.NewSignal(a.railRevealTool)
		a.reducedMotionSig = myui.NewSignal(a.Settings.UIReducedMotion)
	})
}

func (a *App) post(fn func()) {
	if fn == nil {
		return
	}
	// The queue belongs to App, not to whichever view mounted last: a post sent
	// while the previous target is being replaced must still run on the next
	// frame instead of being stranded in a queue nobody drains again.
	a.postMu.Lock()
	a.posted = append(a.posted, fn)
	ui, window := a.postUI, a.Window
	a.postMu.Unlock()
	if ui != nil {
		ui(a.drainPosted)
		return
	}
	if window != nil {
		window.Update(a.drainPosted)
		return
	}
	// No mounted UI target (e.g. a headless test): keep the callback queued
	// until View mounts or a test drains it on its own goroutine. Running
	// reactive updates from a worker here would race with the UI runtime.
}

// drainPosted runs every queued post on the UI thread, in order.
func (a *App) drainPosted() {
	a.postMu.Lock()
	list := a.posted
	a.posted = nil
	a.postMu.Unlock()
	for _, fn := range list {
		fn()
	}
}

func (a *App) panelRev() int {
	a.ensureSignals()
	return a.panelRevSig.Get()
}

func (a *App) bumpPanel() {
	a.ensureSignals()
	a.panelRevSig.Set(a.panelRevSig.Peek() + 1)
}

func (a *App) bumpRailDrag() {
	a.ensureSignals()
	a.railDragRev.Set(a.railDragRev.Peek() + 1)
}

func (a *App) bumpRailOrder() {
	a.ensureSignals()
	a.railOrderRev.Set(a.railOrderRev.Peek() + 1)
}

func (a *App) syncItems() {
	a.ensureSignals()
	a.itemsRevSig.Set(a.itemsRevSig.Peek() + 1)
}

func (a *App) syncPreview() {
	a.ensureSignals()
	if p := a.selectedPreviewPath(); p != a.previewPathSig.Peek() {
		a.previewPathSig.Set(p)
	}
	a.previewRevSig.Set(a.previewRevSig.Peek() + 1)
}

func (a *App) syncPanelControls() {
	a.activePanelScope.syncAll()
	a.bumpPanel()
}

func (a *App) scrollState(key string) *myui.ScrollState {
	if a.scrollStates == nil {
		a.scrollStates = make(map[string]*myui.ScrollState)
	}
	state := a.scrollStates[key]
	if state == nil {
		state = myui.NewScrollState()
		a.scrollStates[key] = state
	}
	return state
}

// Sync pushes current plain Go state into reactive signals on the UI thread.
func (a *App) Sync() {
	a.ensureSignals()
	a.applyPendingSettings()
	motionReduced = a.Settings.UIReducedMotion

	a.pickerMu.Lock()
	pending := a.pendingDone
	a.pendingDone = nil
	a.pickerMu.Unlock()
	for _, fn := range pending {
		if fn != nil {
			fn()
		}
	}

	if a.Active != a.activeSig.Peek() {
		a.activeSig.Set(a.Active)
	}
	if a.ShowSettings != a.showSettingsSig.Peek() {
		a.showSettingsSig.Set(a.ShowSettings)
	}
	if a.ShowHome != a.showHomeSig.Peek() {
		a.showHomeSig.Set(a.ShowHome)
	}
	if a.searchQuery != a.searchQuerySig.Peek() {
		a.searchQuerySig.Set(a.searchQuery)
	}
	if a.railCollapsed != a.railCollapsedSig.Peek() {
		a.railCollapsedSig.Set(a.railCollapsed)
	}
	if a.fileLayout != a.fileLayoutSig.Peek() {
		a.fileLayoutSig.Set(a.fileLayout)
	}
	if a.fileFilter != a.fileFilterSig.Peek() {
		a.fileFilterSig.Set(a.fileFilter)
	}
	if a.Settings.UIReducedMotion != a.reducedMotionSig.Peek() {
		a.reducedMotionSig.Set(a.Settings.UIReducedMotion)
	}
	if s := a.StatusLine(); s != a.statusSig.Peek() {
		a.statusSig.Set(s)
	}
	if sf := a.SettingsSavedFlash(); sf != a.savedFlashSig.Peek() {
		a.savedFlashSig.Set(sf)
	}
	if r := a.IsRunning(); r != a.runningSig.Peek() {
		a.runningSig.Set(r)
	}
	if imp := a.IsImporting(); imp != a.importingSig.Peek() {
		a.importingSig.Set(imp)
	}
	pct, plabel := a.ProgressState()
	if pct != a.progressSig.Peek() {
		a.progressSig.Set(pct)
	}
	if plabel != a.progressLabelSig.Peek() {
		a.progressLabelSig.Set(plabel)
	}
	if p := a.selectedPreviewPath(); p != a.previewPathSig.Peek() {
		a.previewPathSig.Set(p)
	}
	if a.railRevealTool != a.railRevealSig.Peek() {
		a.railRevealSig.Set(a.railRevealTool)
	}
	a.settingsRevSig.Set(a.settingsRevSig.Peek() + 1)
	a.itemsRevSig.Set(a.itemsRevSig.Peek() + 1)
	a.previewRevSig.Set(a.previewRevSig.Peek() + 1)
	a.updateSig.Set(a.updateSig.Peek() + 1)
	a.activePanelScope.syncAll()
	a.bumpPanel()
}

// View is the root view handed to the window.
//
// The shell is three floating cards over the window's own background: the tool
// rail, the input area and the settings panel. The window keeps its native title
// bar, so the app draws no second one.
func (a *App) View() {
	// Seed root signals from current fields at mount time so mutations made before
	// opening a window or Tester (e.g. ShowSettings/Active after AddPaths) are never stale.
	a.sigOnce = sync.Once{}
	// Scroll memories belong to the mounted view like its signals do: a new
	// mount (or a test swapping testers) starts fresh instead of sharing live
	// ScrollState objects with the previous window.
	a.scrollStates = nil
	a.ensureSignals()
	c := myui.Current()
	a.postMu.Lock()
	a.postUI = c.Post
	a.postMu.Unlock()
	// Drain callbacks left over from a previous mount after this mount is
	// installed, so signal writes stay out of the build's reactive owner.
	c.Post(a.drainPosted)
	c.SetThemes(brandTheme(false), brandTheme(true))
	// Let the engine's own transitions (hover states, scroll glides, Enter/Exit)
	// follow the app's 减弱动效 switch and the desktop's reduced-motion preference.
	// Without this, engine-level motion only followed the desktop and the app's
	// setting had to be re-implemented at every call site.
	applyMotionSetting := func(reduced bool) {
		if reduced {
			c.SetMotion(myui.MotionReduced)
		} else {
			c.SetMotion(myui.MotionSystem)
		}
	}
	applyMotionSetting(a.Settings.UIReducedMotion)
	myui.Watch(func() bool { return a.reducedMotionSig.Get() }, func(reduced, previous bool) {
		if reduced != previous {
			applyMotionSetting(reduced)
		}
	})
	myui.Shortcut(myui.Cmd, myui.KeyK, func() {
		if !a.ShowHome {
			a.ShowHome = true
			a.ShowSettings = false
			a.Sync()
			a.post(func() { a.homeSearchFocus.Focus() })
			return
		}
		a.homeSearchFocus.Focus()
	})
	sizeReader := c.Size()
	myui.Watch(func() float32 { return sizeReader.Get().Width }, func(w, _ float32) {
		a.windowWidth = w
	})

	myui.DynamicOn(func() bool { return c.Theme().Dark }, func(dark bool) {
		// Set the frame theme before building child styles.
		a.darkMode.Store(dark)
		motionReduced = a.Settings.UIReducedMotion
		st := newStyle(dark)

		myui.Column().Style(
			mygostyle.Width(mygostyle.Fill),
			mygostyle.Height(mygostyle.Fill),
			mygostyle.Background(st.Shell),
			mygostyle.Padding(0, 16, 16, 16),
		).Children(func() {
			root := myui.Row().Style(
				mygostyle.Width(mygostyle.Fill),
				mygostyle.Grow(1),
				mygostyle.Gap(16),
				mygostyle.Align(mygostyle.Stretch),
			)
			railTargetFn := func() float32 {
				w := sizeReader.Get().Width
				if a.railCollapsedSig.Get() || (w > 0 && w < railAutoCollapseWidth) {
					return railCollapsedWidth
				}
				return railWidth
			}
			var railWidthFn func() float32
			if a.Settings.UIReducedMotion {
				railWidthFn = railTargetFn
			} else {
				railWidthAnim := myui.AnimateTo(railTargetFn, railWidthSpring)
				railWidthFn = func() float32 {
					if a.reducedMotionSig.Get() {
						return railTargetFn()
					}
					return railWidthAnim.Get()
				}
			}
			root.Children(func() {
				a.rail(st, railWidthFn)
				pageBox := myui.Row().Style(
					mygostyle.Grow(1),
					mygostyle.Height(mygostyle.Fill),
					mygostyle.Align(mygostyle.Stretch),
				)
				pageBox.Children(func() {
					myui.Dynamic(func() {
						showSettings := a.showSettingsSig.Get()
						showHome := a.showHomeSig.Get()
						activeIdx := a.activeSig.Get()
						curKey := a.pageKeyOf(showSettings, showHome, activeIdx)
						enterAttr := a.nextPageEnterAttr(curKey, showSettings, showHome, activeIdx)
						page := myui.Row().Style(
							mygostyle.Width(mygostyle.Fill),
							mygostyle.Height(mygostyle.Fill),
							mygostyle.Gap(16),
							mygostyle.Align(mygostyle.Stretch),
							motionAttr(mygostyle.Of(myui.Animate(&pageSwap))),
							enterAttr,
						).Key(curKey)
						page.Children(func() {
							if showSettings {
								a.settingsPage(st)
								return
							}
							if showHome {
								a.homePage(st)
								return
							}
							tool := a.ActiveTool()
							if tool == nil {
								return
							}
							a.inputCard(st)
							a.settingsCard(st, tool)
						})
					})
				})
			})
		})
	})
}

// pageKey names what the content area is showing. Changing it is what makes the
// page hand over with an animation instead of swapping in place.
func (a *App) pageKey() string {
	return a.pageKeyOf(a.ShowSettings, a.ShowHome, a.Active)
}

func (a *App) pageKeyOf(showSettings, showHome bool, active int) string {
	if showSettings {
		return "page-settings"
	}
	if showHome {
		return "page-home"
	}
	return fmt.Sprintf("page-tool-%d", active)
}

var pageSwapCurve = myui.Animation{
	Spring: myui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0.08},
	Oklab:  true,
}

var pageSwap = myui.Transition{
	Animation: pageSwapCurve,
	Opacity:   true,
	Pose:      true,
	Shadow:    true,
}

func (a *App) nextPageEnterAttr(curKey string, showSettings, showHome bool, active int) mygostyle.Attr {
	if curKey != a.lastPageKey || a.lastPageKey == "" {
		a.pageEnter = a.computePageEnter(curKey, active)
		a.lastPageKey = curKey
		if !showHome && !showSettings {
			a.lastPagePos = a.railToolOrdinal(active)
		}
	}
	return a.pageEnter
}

func (a *App) computePageEnter(curKey string, active int) mygostyle.Attr {
	if a.lastPageKey == "" {
		a.pageEnterY = 0
		return mygostyle.Enter(mygostyle.Opacity(0.72))
	}
	switch {
	case curKey == "page-settings":
		a.pageEnterY = 14
		return mygostyle.Enter(mygostyle.Y(14), mygostyle.Opacity(0.38), mygostyle.Scale(0.992))
	case curKey == "page-home":
		a.pageEnterY = 0
		return mygostyle.Enter(mygostyle.X(-18), mygostyle.Opacity(0.38), mygostyle.Scale(0.992))
	case a.lastPageKey == "page-home":
		a.pageEnterY = 0
		return mygostyle.Enter(mygostyle.X(18), mygostyle.Opacity(0.38), mygostyle.Scale(0.992))
	case a.lastPageKey == "page-settings":
		a.pageEnterY = -12
		return mygostyle.Enter(mygostyle.Y(-12), mygostyle.Opacity(0.38), mygostyle.Scale(0.992))
	default:
		nextPos := a.railToolOrdinal(active)
		if nextPos > a.lastPagePos {
			a.pageEnterY = 14
			return mygostyle.Enter(mygostyle.Y(14), mygostyle.Opacity(0.38), mygostyle.Scale(0.992))
		}
		if nextPos < a.lastPagePos {
			a.pageEnterY = -14
			return mygostyle.Enter(mygostyle.Y(-14), mygostyle.Opacity(0.38), mygostyle.Scale(0.992))
		}
		a.pageEnterY = 12
		return mygostyle.Enter(mygostyle.Y(12), mygostyle.Opacity(0.38), mygostyle.Scale(0.992))
	}
}

// railCollapsedAuto reports whether a window of the given width renders the rail as
// the icon strip. The rule lives here so a test can assert the behaviour instead of
// copying the threshold.
func (a *App) railCollapsedAuto() bool {
	return a.railCollapsed || (a.windowWidth > 0 && a.windowWidth < railAutoCollapseWidth)
}

// railTargetWidth is where the rail's spring is headed: railWidth open, railCollapsedWidth closed.
func (a *App) railTargetWidth() float32 {
	if a.railCollapsed {
		return railCollapsedWidth
	}
	return railWidth
}

// railWidth and railCollapsedWidth are the rail's two resting widths. The open
// rail is measured from what its content needs: a 32 DIP icon plate, 11 of gap
// and the longest label (「富文本制图」). 216 leaves that label room without the
// 16 DIP of slack the previous 232 showed as dead space beside every row.
const (
	railWidth          = 216
	railCollapsedWidth = 72
	// railAutoCollapseWidth is the window width below which the rail shows as the
	// icon strip: 216 + 420 of cards leaves nothing for the preview under this.
	railAutoCollapseWidth = 1080
	// railItemPadding is the row's inner x padding. It is the same in both states
	// on purpose: the plate then sits on the same pixel whether the rail is open
	// or collapsed, and only the label changes beside it. The value is what
	// centres the 32 DIP plate in the collapsed strip (72 - 2*12 padding = 48 of
	// content, so 8 + 32 leaves 8 on the other side).
	railItemPadding = 8
	// The labels fade across a width interval instead of switching on at a
	// threshold. A boolean cut made every label vanish in one frame in the middle
	// of the collapse, out of step with the rail that was still narrowing.
	railLabelFadeFrom = railCollapsedWidth + 24
	railLabelFadeTo   = railWidth - 8
	// railRowHeight and railRowGap describe the tool rows. The selection pill lives
	// in the list's own coordinate space and is positioned with Absolute, so it
	// needs the same numbers the layout uses: a constant that drifted would park
	// the pill between two rows.
	railRowHeight = 48
	railRowGap    = 2
)

// smoothSpringEase starts with zero initial acceleration for calm visual launch,
// then lands with a subtle, Apple-like elastic settle.
func smoothSpringEase(t float32) float32 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	// Quintic smootherstep launch blended with a gentle damped overshoot near arrival.
	t2 := t * t
	t3 := t2 * t
	u := t3 * (t*(6*t-15) + 10)
	overshoot := (1 - t) * t3 * (2*t - 1) * 0.45
	return u + overshoot
}

// railPillCurve glides calmly off its previous row and settles elastically onto the destination.
var railPillCurve = myui.Animation{
	Duration: 340 * time.Millisecond,
	Ease:     smoothSpringEase,
	Oklab:    true,
}

// railWidthSpring is critically damped (zero bounce) so collapsing the sidebar never wobbles the window.
var railWidthSpring = myui.Animation{
	Spring: myui.SpringOptions{Duration: 300 * time.Millisecond, Bounce: 0},
	Oklab:  true,
}

// applyBrandTheme points the frame theme's accent at the brand colour.
//
// Every built-in widget (switch, slider, checkbox, focus ring, text selection)
// reads these tokens, so one assignment here is what keeps the whole window on
// the single brand blue instead of a near-black default.
func brandTheme(dark bool) *myui.Theme {
	st := newStyle(dark)
	base := myui.LightTheme()
	if st.Dark {
		base = myui.DarkTheme()
	}
	base.Accent = st.Brand
	base.AccentHover = st.BrandHover
	base.AccentPressed = st.BrandDeep
	base.AccentText = mygostyle.RGB(255, 255, 255)
	base.Focus = mygostyle.RGBA(st.Brand.R, st.Brand.G, st.Brand.B, 0.90)
	base.FocusRingWidth = 2
	base.FocusRingOffset = 1
	base.Selection = mygostyle.RGBA(st.Brand.R, st.Brand.G, st.Brand.B, 0.24)
	base.Background = st.Shell
	base.Text = st.Text
	base.TextMuted = st.TextSub
	base.Border = st.Divider
	base.Surface = st.Recessed
	base.SurfaceHover = st.CardHover
	base.SurfacePressed = st.Recessed
	base.Scrollbar = st.TextDim
	// With InactiveAccent left zero, MyGo greys every filled control while it
	// believes the window is not the active one, which is what made switches,
	// sliders and progress bars grey until the pointer entered. This app has one
	// accent in every window state, so the two are pinned to the same blue.
	base.InactiveAccent = st.Brand
	base.Success = st.Success
	base.Warning = st.Warning
	base.Danger = st.Danger
	// A control radius of 8 is tighter than this system's 12, which
	// made inputs and switches read as a different app's widgets.
	base.Radius = st.RadiusControl
	return base
}

func applyBrandTheme(st style) {
	myui.Current().SetTheme(brandTheme(st.Dark))
}

// statusLabel is the header's one-line state: what the batch is doing, or 就绪.
func (a *App) statusLabel() string {
	if a.IsRunning() {
		percent, _ := a.ProgressState()
		return fmt.Sprintf("处理中 %d%%", int(percent))
	}
	if a.Session.Len() == 0 {
		return "待添加"
	}
	return "就绪"
}

// statusTint colours that state: brand while working, muted otherwise.
func (a *App) statusTint(st style) mygostyle.Color {
	if a.IsRunning() {
		return st.Brand
	}
	return st.TextDim
}

// rail is the tool navigation card: bare coloured icons, one gradient pill for
// the active tool, exactly as the original sidebar. It collapses to a strip of
// icons, which is the original's 收起侧栏 action.
// rail draws the vertical tool card on the left.
func (a *App) rail(st style, widthFn func() float32) {
	rail := myui.Column().Style(
		mygostyle.Width(widthFn),
		mygostyle.NoShrink(true),
		mygostyle.Height(mygostyle.Fill),
		mygostyle.Padding(10, 12, 10, 12),
		mygostyle.Gap(0),
		mygostyle.Radius(st.RadiusCard),
		mygostyle.Background(st.Sidebar),
		mygostyle.BorderWidth(1),
		mygostyle.BorderColor(st.Divider),
		mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 2, Blur: 12, Spread: 0, Color: mygostyle.RGBA(0, 0, 0, 0.04)}),
		mygostyle.Overflow(mygostyle.Clip),
	).Key("rail").Label("工具卡")

	labelAlphaFn := func() float32 { return railLabelAlpha(widthFn()) }

	rail.Children(func() {
		myui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.Overflow(mygostyle.Clip)).Children(func() {
			myui.ScrollView().Key("rail-scroll").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Scrollbars(false).Children(func() {
				myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(2, 0, 12, 0)).Children(func() {
					a.railList(st, labelAlphaFn)
				})
			})
			// Soft bottom fade keeps scrolled rows from slicing harshly against the footer divider.
			myui.Row().Style(
				mygostyle.Width(mygostyle.Fill),
				mygostyle.Height(22),
				mygostyle.Position(mygostyle.Absolute),
				mygostyle.Bottom(0),
				mygostyle.Left(0),
				mygostyle.ZIndex(2),
				myui.GradientFill(myui.LinearGradient{From: mygostyle.RGBA(st.Sidebar.R, st.Sidebar.G, st.Sidebar.B, 0), To: st.Sidebar, Angle: 180}),
			).IgnoreInput(true)
		})

		myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(2), mygostyle.Padding(2, 0, 6, 0)).Children(func() {
			myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(1), mygostyle.Background(st.DividerTop), mygostyle.Margin(0, 4, 6, 4))
			a.homeEntry(st, labelAlphaFn)
			a.railFooterItem(st, "rail-settings", icons.Settings(), "全局设置", func() bool {
				return a.showSettingsSig.Get()
			}, labelAlphaFn, func() {
				a.ShowSettings = !a.ShowSettings
				a.ShowHome = false
				a.Sync()
			})
			myui.DynamicOn(a.railCollapsedSig.Get, func(collapsed bool) {
				icon := icons.PanelLeft()
				label := "收起侧栏"
				if collapsed {
					icon = icons.PanelLeftOpen()
					label = "展开侧栏"
				}
				a.railFooterItem(st, "rail-collapse", icon, label, nil, labelAlphaFn, func() {
					a.railCollapsed = !a.railCollapsed
					a.Sync()
				})
			})
		})
	})
}

// railLabelAlpha maps the animated rail width to how visible the row labels are.
// It reaches 0 before the label would have no room, and 1 only near full width.
func railLabelAlpha(width float32) float32 {
	if width <= railLabelFadeFrom {
		return 0
	}
	if width >= railLabelFadeTo {
		return 1
	}
	return (width - railLabelFadeFrom) / (railLabelFadeTo - railLabelFadeFrom)
}

func (a *App) railList(st style, labelAlphaFn func() float32) {
	sizeReader := myui.Current().Size()
	railLayoutKey := myui.NewMemo(func() string {
		rev := a.railOrderRev.Get()
		collapsed := a.railCollapsedSig.Get()
		w := sizeReader.Get().Width
		auto := collapsed || (w > 0 && w < railAutoCollapseWidth)
		if w > 0 {
			a.windowWidth = w
		}
		return fmt.Sprintf("%d|%t", rev, auto)
	})
	railRowsRebuildKey := myui.NewMemo(func() string {
		rev := a.railOrderRev.Get()
		collapsed := a.railCollapsedSig.Get()
		w := sizeReader.Get().Width
		auto := collapsed || (w > 0 && w < railAutoCollapseWidth)
		hasFoldedGroup := false
		for _, g := range toolGroups {
			if !a.groupExpanded(g.Key) {
				hasFoldedGroup = true
				break
			}
		}
		if hasFoldedGroup && auto {
			return fmt.Sprintf("%d|auto-unfold", rev)
		}
		return fmt.Sprintf("%d", rev)
	})
	list := myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(railRowGap))
	list.Children(func() {
		visibleFn := func() bool {
			return !a.showSettingsSig.Get() && !a.showHomeSig.Get()
		}
		pillTargetY := func() float32 {
			_ = railLayoutKey.Get()
			if !visibleFn() {
				if a.hasLastPillY {
					return a.lastPillY
				}
				if y := a.railToolRowY(a.activeSig.Get()); y >= 0 {
					return y
				}
				return 0
			}
			if y := a.railToolRowY(a.activeSig.Get()); y >= 0 {
				a.lastPillY = y
				a.hasLastPillY = true
				return y
			}
			if a.hasLastPillY {
				return a.lastPillY
			}
			return 0
		}
		pillTargetAlpha := func() float32 {
			_ = railLayoutKey.Get()
			if !visibleFn() {
				return 0
			}
			if a.railToolRowY(a.activeSig.Get()) >= 0 {
				return 1
			}
			return 0
		}
		var pillTopFn func() float32
		var pillAlphaFn func() float32
		if a.Settings.UIReducedMotion {
			pillTopFn = pillTargetY
			pillAlphaFn = pillTargetAlpha
		} else {
			pillY := myui.AnimateTo(pillTargetY, railPillCurve)
			pillAlpha := myui.AnimateTo(pillTargetAlpha, shellCurve)
			pillTopFn = func() float32 {
				if a.reducedMotionSig.Get() {
					return pillTargetY()
				}
				return pillY.Get()
			}
			pillAlphaFn = func() float32 {
				if a.reducedMotionSig.Get() {
					return pillTargetAlpha()
				}
				return pillAlpha.Get()
			}
		}
		myui.Row().Style(
			mygostyle.Width(mygostyle.Fill),
			mygostyle.Height(railRowHeight),
			mygostyle.Radius(st.RadiusControl),
			mygostyle.Position(mygostyle.Absolute),
			mygostyle.Top(pillTopFn),
			mygostyle.Left(0),
			mygostyle.ZIndex(-1),
			myui.GradientFill(myui.LinearGradient{From: st.Brand, To: st.BrandGradientTo, Angle: 90, Oklab: true}),
			mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 4, Blur: 12, Spread: 0, Color: st.BrandGlow}),
			myui.LiveOpacity(pillAlphaFn),
		).Key("rail-pill").Label("选中指示")

		myui.DynamicOn(railRowsRebuildKey.Get, func(_ string) {
			rows := a.railRows()
			for _, row := range rows {
				if row.Header {
					a.railGroupHeader(st, row.Group, labelAlphaFn)
					continue
				}
				tool := a.Tools[row.Tool]
				toolIdx := row.Tool
				selectAlphaFn := func() float32 {
					if a.activeSig.Get() == toolIdx && !a.showSettingsSig.Get() && !a.showHomeSig.Get() {
						return pillAlphaFn()
					}
					return 0
				}
				a.railItem(st, row, tool, labelAlphaFn, selectAlphaFn)
			}
		})
	})
}

func (a *App) railGroupHeader(st style, key string, labelAlphaFn func() float32) {
	group, ok := groupByKey(key)
	if !ok {
		return
	}
	open := a.groupExpanded(key)
	myui.Show(func() bool { return labelAlphaFn() > 0.02 }, func() {
		row := myui.ButtonBase().Key("rail-group-"+key).Style(
			mygostyle.Width(mygostyle.Fill),
			mygostyle.Height(railHeaderHeight),
			mygostyle.Gap(6),
			mygostyle.Align(mygostyle.Center),
			mygostyle.Justify(mygostyle.Start),
			mygostyle.PaddingX(railItemPadding),
			mygostyle.Radius(st.RadiusPill),
			mygostyle.Cursor(mygostyle.CursorPointer),
			mygostyle.Background(func() mygostyle.Color {
				_ = a.activeSig.Get()
				_ = a.showHomeSig.Get()
				_ = a.showSettingsSig.Get()
				if !open && !a.ShowHome && !a.ShowSettings && a.ActiveTool() != nil && toolGroupKey(a.ActiveTool()) == key {
					return st.BrandSoft
				}
				return mygostyle.Color{}
			}),
			mygostyle.Hover(mygostyle.Background(st.Recessed)),
			motionPressedScale(0.985),
			motionAttr(springTapAttr),
			myui.LiveOpacity(labelAlphaFn),
		).Label(group.Label).Expanded(open).FocusRingColor(st.Brand).FocusRingOffset(1)
		row.Children(func() {
			icons.View(group.Icon()).Style(mygostyle.Width(12), mygostyle.Height(12), mygostyle.TextColor(st.TextDim))
			myui.Text(group.Label).Style(mygostyle.FontSize(11), mygostyle.FontWeight(600), mygostyle.LetterSpacing(0.2), mygostyle.TextColor(st.TextDim), mygostyle.NoWrap(true))
			myui.Spacer().Style(mygostyle.Grow(1))
			icon := icons.ChevronDown()
			if !open {
				icon = icons.ChevronRight()
			}
			chev := icons.View(icon).Style(mygostyle.Width(12), mygostyle.Height(12), mygostyle.TextColor(st.TextDim))
			if !motionReduced {
				chev.ContentTransition(fadeMotion)
			}
		})
		row.OnClick(func() {
			a.toggleGroup(key)
			a.bumpRailOrder()
		})
	})
}

func mixColor(from, to mygostyle.Color, k float32) mygostyle.Color {
	k = max(float32(0), min(float32(1), k))
	ch := func(a, b uint8) uint8 {
		return uint8(float32(a) + (float32(b)-float32(a))*k + 0.5)
	}
	return mygostyle.RGBA(
		ch(from.R, to.R),
		ch(from.G, to.G),
		ch(from.B, to.B),
		float32(ch(from.A, to.A))/255.0,
	)
}

func (a *App) railItem(st style, row railRow, tool Tool, labelAlphaFn, selectAlphaFn func() float32) {
	toolIndex := row.Tool
	rest := row.Y

	targetYFn := func() float32 {
		_ = a.railDragRev.Get()
		if a.railDragTool == toolIndex {
			return a.railDragY
		}
		if a.railDragTool >= 0 {
			from, to := a.railDragFromPos, a.railDragTo
			pos := a.railToolOrdinal(toolIndex)
			pitch := float32(railRowHeight + railRowGap)
			switch {
			case pos < 0:
			case pos == from:
				return rest + float32(to-from)*pitch
			case from < to && pos > from && pos <= to:
				return rest - pitch
			case from > to && pos >= to && pos < from:
				return rest + pitch
			}
		}
		return rest
	}
	animY := myui.AnimateTo(targetYFn, railReorderSpring)

	item := myui.ButtonBase().Key(railRowKey(toolIndex)+"-row").
		Style(
			mygostyle.Width(mygostyle.Fill),
			mygostyle.Height(railRowHeight),
			mygostyle.Gap(11),
			mygostyle.Align(mygostyle.Center),
			mygostyle.Justify(mygostyle.Start),
			mygostyle.PaddingX(railItemPadding),
			mygostyle.Radius(st.RadiusControl),
			mygostyle.Cursor(mygostyle.CursorPointer),
			mygostyle.Y(func() float32 {
				_ = a.railDragRev.Get()
				if a.railDragTool == toolIndex {
					return a.railDragY - rest
				}
				return animY.Get() - rest
			}),
			mygostyle.Dynamic(func() mygostyle.Attr {
				_ = a.railDragRev.Get()
				if a.railDragTool == toolIndex {
					return mygostyle.Of(
						mygostyle.ZIndex(3),
						mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 8, Blur: 20, Spread: 0, Color: mygostyle.RGBA(0, 0, 0, 0.22)}),
						mygostyle.Background(st.Card),
						mygostyle.BorderWidth(1),
						mygostyle.BorderColor(st.Divider),
						mygostyle.Scale(1.04),
					)
				}
				if a.activeSig.Get() == toolIndex && !a.showSettingsSig.Get() && !a.showHomeSig.Get() {
					return mygostyle.Of(
						mygostyle.ZIndex(0),
						mygostyle.Pressed(mygostyle.Background(st.DividerTop)),
					)
				}
				return mygostyle.Of(
					mygostyle.ZIndex(0),
					mygostyle.Hover(mygostyle.Background(st.Recessed)),
					mygostyle.Pressed(mygostyle.Background(st.DividerTop)),
				)
			}),
			motionPressedScale(0.985),
			motionAttr(springTapAttr),
		).
		Group().
		Label(tool.Name()).
		Tooltip(func() string {
			if labelAlphaFn() <= 0.02 {
				return tool.Name()
			}
			return ""
		}).
		FocusRingColor(st.Brand).FocusRingOffset(1)

	item.Children(func() {
		myui.Row().Style(
			mygostyle.Width(featurePlateSize),
			mygostyle.Height(featurePlateSize),
			mygostyle.Radius(st.RadiusPill),
			mygostyle.Justify(mygostyle.Center),
			mygostyle.Align(mygostyle.Center),
			mygostyle.Background(func() mygostyle.Color {
				return mixColor(featureTintPlate(toolIndex, st), mygostyle.RGBA(255, 255, 255, 56.0/255.0), selectAlphaFn())
			}),
			motionAttr(mygostyle.Of(
				myui.Animate(&myui.Transition{Animation: elasticSpring, Pose: true, Colors: true}),
				mygostyle.GroupHover(mygostyle.Scale(1.08)),
			)),
		).Children(func() {
			if icon := tool.Icon(); icon != nil {
				icons.View(icon).Style(
					mygostyle.Width(17),
					mygostyle.Height(17),
					mygostyle.TextColor(func() mygostyle.Color {
						return mixColor(featureTint(toolIndex, st), mygostyle.RGB(255, 255, 255), selectAlphaFn())
					}),
				)
			}
		})
		myui.Text(tool.Name()).Style(
			mygostyle.FontSize(13.5),
			mygostyle.NoWrap(true),
			myui.LiveOpacity(labelAlphaFn),
			mygostyle.TextColor(func() mygostyle.Color {
				return mixColor(st.Text, mygostyle.RGB(255, 255, 255), selectAlphaFn())
			}),
			mygostyle.Dynamic(func() mygostyle.Attr {
				if selectAlphaFn() > 0.5 {
					return mygostyle.FontWeight(600)
				}
				return mygostyle.FontWeight(500)
			}),
		)
	})
	a.railRowGesture(item, toolIndex)
	myui.Watch(func() int { return a.railRevealSig.Get() }, func(v, _ int) {
		if v == toolIndex {
			item.ScrollIntoView(myui.ScrollIntoViewOptions{Animation: &myui.Smooth})
			a.railRevealTool = -1
		}
	})
	item.OnClick(func() {
		if a.railSuppressClick {
			a.railSuppressClick = false
		} else {
			a.Active = toolIndex
			a.ShowSettings = false
			a.ShowHome = false
			a.searchQuery = ""
			a.Sync()
		}
	})
}

func (a *App) railRowGesture(item myui.Element, toolIndex int) {
	var pressing bool
	var lastWinY float32
	item.OnPointer(func(ev myui.PointerEvent) {
		if ev.Button != 0 && ev.Kind != myui.PointerMove {
			return
		}
		switch ev.Kind {
		case myui.PointerPress:
			pressing = true
			lastWinY = ev.Window.Y
			a.beginRailPress(toolIndex, ev.Y)
		case myui.PointerMove:
			if !pressing || a.railPressTool != toolIndex {
				return
			}
			dy := ev.Window.Y - lastWinY
			lastWinY = ev.Window.Y
			a.railPressMoved += absFloat32(dy)
			if a.railDragTool == toolIndex {
				a.railDragY += dy
				lastPos := a.railToolCount() - 1
				maxY := a.railDragYOfOrdinal(lastPos)
				minY := a.railDragYOfOrdinal(0)
				if a.railDragY < minY {
					a.railDragY = minY
				}
				if a.railDragY > maxY {
					a.railDragY = maxY
				}
				if next := a.railDragTargetFromPointer(); next != a.railDragTo {
					a.railDragTo = next
				}
				a.bumpRailDrag()
			}
		case myui.PointerRelease, myui.PointerCancel:
			if !pressing {
				return
			}
			pressing = false
			if a.railDragTool != toolIndex {
				a.resetRailPress()
				return
			}
			a.commitRailDrag()
			a.railSuppressClick = true
			a.bumpRailOrder()
			a.bumpRailDrag()
		}
	})
}

func (a *App) railFooterItem(st style, key string, icon *icons.Glyph, text string, activeFn func() bool, labelAlphaFn func() float32, onClick func()) {
	var highlightFn func() float32
	if activeFn == nil {
		highlightFn = func() float32 { return 0 }
	} else if a.Settings.UIReducedMotion {
		highlightFn = func() float32 {
			if activeFn() {
				return 1
			}
			return 0
		}
	} else {
		highlight := myui.AnimateTo(func() float32 {
			if activeFn() {
				return 1
			}
			return 0
		}, shellCurve)
		highlightFn = func() float32 {
			if a.reducedMotionSig.Get() {
				if activeFn() {
					return 1
				}
				return 0
			}
			return highlight.Get()
		}
	}

	item := myui.ButtonBase().Key(key).Style(
		mygostyle.Width(mygostyle.Fill),
		mygostyle.Height(44),
		mygostyle.Gap(11),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Justify(mygostyle.Start),
		mygostyle.PaddingX(railItemPadding),
		mygostyle.Radius(st.RadiusControl),
		mygostyle.Cursor(mygostyle.CursorPointer),
		mygostyle.Dynamic(func() mygostyle.Attr {
			if highlightFn() < 0.5 {
				return mygostyle.Hover(mygostyle.Background(st.Recessed))
			}
			return mygostyle.Attr{}
		}),
		mygostyle.Pressed(mygostyle.Background(st.DividerTop)),
		motionPressedScale(0.985),
		motionAttr(springTapAttr),
	).Label(text).Tooltip(func() string {
		if labelAlphaFn() <= 0.02 {
			return text
		}
		return ""
	}).FocusRingColor(st.Brand).FocusRingOffset(1)

	item.Children(func() {
		if activeFn != nil {
			myui.Row().Style(
				mygostyle.Width(mygostyle.Fill),
				mygostyle.Height(mygostyle.Fill),
				mygostyle.Position(mygostyle.Absolute),
				mygostyle.Radius(st.RadiusControl),
				mygostyle.ZIndex(-1),
				myui.LiveOpacity(highlightFn),
				myui.GradientFill(myui.LinearGradient{From: st.Brand, To: st.BrandGradientTo, Angle: 90, Oklab: true}),
			).Key(key + "-highlight")
		}

		myui.Row().Style(
			mygostyle.Width(featurePlateSize),
			mygostyle.Height(featurePlateSize),
			mygostyle.Justify(mygostyle.Center),
			mygostyle.Align(mygostyle.Center),
		).Children(func() {
			icons.View(icon).Style(
				mygostyle.Width(19),
				mygostyle.Height(19),
				mygostyle.TextColor(func() mygostyle.Color {
					return mixColor(st.TextSub, mygostyle.RGB(255, 255, 255), highlightFn())
				}),
			)
		})
		myui.Text(text).Style(
			mygostyle.FontSize(13.5),
			mygostyle.NoWrap(true),
			myui.LiveOpacity(labelAlphaFn),
			mygostyle.TextColor(func() mygostyle.Color {
				return mixColor(st.Text, mygostyle.RGB(255, 255, 255), highlightFn())
			}),
			mygostyle.Dynamic(func() mygostyle.Attr {
				if highlightFn() > 0.5 {
					return mygostyle.FontWeight(600)
				}
				return mygostyle.FontWeight(500)
			}),
		)
		if key == "rail-settings" {
			myui.Dynamic(func() {
				_ = a.updateSig.Get()
				if badge := a.updateBadge(); badge != "" {
					myui.Spacer().Style(mygostyle.Grow(1))
					myui.Row().Style(myui.LiveOpacity(labelAlphaFn)).Children(func() {
						statusPill(badge, st.Brand)
					})
				}
			})
		}
	})
	item.OnClick(onClick)
}

func (a *App) inputCard(st style) {
	c := myui.Current()
	cb := c.Clipboard()
	sizeReader := c.Size()

	card := myui.Column().Style(
		mygostyle.Grow(1),
		mygostyle.Height(mygostyle.Fill),
		mygostyle.Radius(st.RadiusCard),
		mygostyle.Background(st.Card),
		mygostyle.BorderWidth(1),
		mygostyle.BorderColor(st.Divider),
		mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 2, Blur: 12, Spread: 0, Color: mygostyle.RGBA(0, 0, 0, 0.04)}),
		mygostyle.Overflow(mygostyle.Clip),
	).Key("input-card").Label("输入卡").Focusable().Ref(&a.previewFocus)

	tool := a.ActiveTool()
	if upscaleTool, ok := tool.(*UpscaleTool); ok {
		myui.Shortcut(myui.Cmd, myui.KeyV, func() { upscaleTool.pasteClipboard(a, cb) })
	} else {
		myui.Shortcut(myui.Cmd, myui.KeyV, func() { a.pasteClipboardImage(cb) })
	}
	myui.Shortcut(myui.Cmd, myui.KeyC, func() {
		if img := a.Preview(); img != nil {
			a.copyImageToClipboard(img, cb)
		}
	})
	if _, ownPreview := tool.(previewWidget); !ownPreview || a.Session.Len() == 0 {
		card = card.
			OnShortcut(0, myui.KeyLeft, func() { a.movePreview(-1) }).
			OnShortcut(0, myui.KeyUp, func() { a.movePreview(-1) }).
			OnShortcut(0, myui.KeyRight, func() { a.movePreview(1) }).
			OnShortcut(0, myui.KeyDown, func() { a.movePreview(1) })
	}
	myui.Watch(func() uint64 { return a.previewRevSig.Get() }, func(_, _ uint64) {
		a.previewMu.Lock()
		focus := a.previewFocusPending
		a.previewFocusPending = false
		a.previewMu.Unlock()
		if focus {
			a.previewFocus.Focus()
		}
	})
	myui.Watch(func() int {
		_ = a.itemsRevSig.Get()
		_ = a.previewRevSig.Get()
		return a.panelRev()
	}, func(_, _ int) {
		if toolPreviewMode(tool.ID()) != previewNone {
			a.requestStudioPreview(tool)
		}
	})

	card.Children(func() {
		a.inputHeader(st)
		myui.Dynamic(func() {
			_ = a.studioPreview.changed()
			a.previewMu.Lock()
			errText, errTool := a.studioPreviewError, a.studioToolID
			a.previewMu.Unlock()
			if errText != "" && errTool == tool.ID() {
				warnAlert("预览失败：" + errText)
			}
		})
		kindMemo := myui.NewMemo(func() string {
			_ = a.itemsRevSig.Get()
			if toolPreviewMode(tool.ID()) == previewNone {
				return "none"
			}
			if widget, ok := tool.(previewWidget); ok && widget != nil {
				hasOwnContent := a.Session.Len() > 0 || tool.ID() == ToolCompare || tool.ID() == ToolStudio
				if at, ok := tool.(*AnalysisTool); ok && at.sample != nil {
					hasOwnContent = true
				}
				if hasOwnContent {
					return "widget"
				}
			}
			_ = a.previewRevSig.Get()
			_ = a.studioPreview.changed()
			if a.Preview() != nil {
				return "image"
			}
			return "empty"
		})
		myui.DynamicOn(kindMemo.Get, func(kind string) {
			switch kind {
			case "none":
				myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.Padding(4, 16, 12, 16), mygostyle.Overflow(mygostyle.Clip), mygostyle.Align(mygostyle.Stretch)).Children(func() {
					a.dropArea(st)
				})
			case "widget":
				widget, _ := tool.(previewWidget)
				myui.Row().Style(
					mygostyle.Width(mygostyle.Fill),
					mygostyle.Grow(1),
					mygostyle.MinHeight(0),
					mygostyle.Padding(6, 16, 0, 16),
					mygostyle.Overflow(mygostyle.Clip),
					mygostyle.Align(mygostyle.Stretch),
					motionAttr(springSoftAttr),
				).Label("预览边界").Key(fmt.Sprintf("preview-%d", a.Active)).Children(func() {
					widget.PreviewPanel(a)
				})
				if tool.ID() != ToolStudio || a.Session.Len() > 0 {
					myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(8, 16, 12, 16), mygostyle.Align(mygostyle.Stretch)).Children(func() {
						a.dropAreaCompact(st)
					})
				}
			case "image":
				compact := toolPreviewMode(tool.ID()) == previewCompact
				heightAttr := mygostyle.Grow(1)
				if compact {
					heightAttr = mygostyle.Height(func() float32 {
						return min(224, sizeReader.Get().Height*.27)
					})
				}
				preview := myui.Row().Style(
					mygostyle.Width(mygostyle.Fill),
					heightAttr,
					mygostyle.MinHeight(0),
					mygostyle.Padding(6, 16, 0, 16),
					mygostyle.Overflow(mygostyle.Clip),
					mygostyle.Align(mygostyle.Stretch),
					motionAttr(springSoftAttr),
				).Label("预览边界").Key(fmt.Sprintf("preview-%d", a.Active))
				preview.Children(func() {
					myui.Dynamic(func() {
						_ = a.previewRevSig.Get()
						_ = a.studioPreview.changed()
						img := a.Preview()
						if img == nil {
							return
						}
						caption := tool.PreviewCaption(a)
						a.previewArea(st, img, caption)
					})
				})
				if (tool.ID() == ToolRichText || tool.ID() == ToolStudio) && a.Session.Len() == 0 {
					return
				}
				filesAttrs := []mygostyle.Attr{mygostyle.Width(mygostyle.Fill), mygostyle.Padding(8, 16, 12, 16), mygostyle.Align(mygostyle.Stretch)}
				if compact {
					filesAttrs = append(filesAttrs, mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.Overflow(mygostyle.Clip))
				}
				files := myui.Row().Style(filesAttrs...)
				files.Children(func() {
					if compact {
						a.dropArea(st)
					} else {
						a.dropAreaCompact(st)
					}
				})
			default:
				myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Grow(1), mygostyle.Padding(4, 16, 12, 16), mygostyle.Align(mygostyle.Stretch)).Children(func() {
					a.dropArea(st)
				})
			}
		})
	})
}

type previewMode uint8

const (
	previewLarge previewMode = iota
	previewCompact
	previewNone
)

func toolPreviewMode(toolID string) previewMode {
	switch toolID {
	case ToolPDF:
		return previewNone
	case ToolConvert, ToolResize, ToolCompress, ToolIcon, ToolGrid, ToolLayoutPage, ToolStitch, ToolPalette:
		return previewCompact
	default:
		return previewLarge
	}
}

func (a *App) dropAreaCompact(st style) {
	area := myui.Column().Style(
		mygostyle.Width(mygostyle.Fill),
		mygostyle.Height(func() mygostyle.Length {
			if a.fileLayoutSig.Get() == 1 {
				return mygostyle.Px(184)
			}
			return mygostyle.Px(156)
		}),
		mygostyle.MinHeight(0),
		mygostyle.Gap(4),
		mygostyle.Padding(6, 8, 6, 8),
		mygostyle.Overflow(mygostyle.Clip),
		mygostyle.Radius(st.RadiusPanel),
		mygostyle.BorderWidth(1),
		mygostyle.BorderColor(st.DividerTop),
		mygostyle.Background(st.Section),
	).Label("拖放区").OnFileDrop(func(files []string) {
		a.AddPaths(files)
	})
	area.Children(func() {
		myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Wrap(true), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
			myui.Text(func() string {
				_ = a.itemsRevSig.Get()
				_ = a.activeSig.Get()
				return fmt.Sprintf("%d 个文件", len(a.visibleInputRows()))
			}).Style(mygostyle.FontSize(11), mygostyle.FontWeight(500), mygostyle.TextColor(st.TextDim))
			myui.Spacer().Style(mygostyle.Grow(1))
			myui.Box().Style(mygostyle.Width(132)).Key("file-layout").Children(func() {
				scope := &controlScope{onChange: func() { a.fileLayoutSig.Set(a.fileLayout) }}
				defer beginControlScope(scope)()
				segmentedSwitchCompact(&a.fileLayout, []string{"列表", "网格", "紧凑"})
			})
			compactGhostButton(st, "添加更多", icons.Plus(), a.pickFiles)
			compactGhostButton(st, "选择文件夹", icons.FolderOpen(), a.pickDirectory)
		})
		a.fileBrowser(st, nil)
	})
}

func (a *App) inputHeader(st style) {
	c := myui.Current()
	cb := c.Clipboard()
	sizeReader := c.Size()
	myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(46), mygostyle.Wrap(true), mygostyle.Padding(8, 16), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).
		Children(func() {
			tool := a.ActiveTool()
			isCanvasTool := tool != nil && (tool.ID() == ToolRichText || tool.ID() == ToolStudio)
			titleFn := func() string {
				_ = a.itemsRevSig.Get()
				if isCanvasTool && a.Session.Len() == 0 {
					return "画布"
				}
				return "输入项"
			}
			myui.Text(titleFn).Style(mygostyle.FontSize(14), mygostyle.FontWeight(600), mygostyle.TextColor(st.Text), mygostyle.NoWrap(true))
			myui.Show(func() bool { return titleFn() == "输入项" }, func() {
				myui.Row().Style(mygostyle.Height(20), mygostyle.Padding(0, 7, 0, 7), mygostyle.Radius(999), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center), mygostyle.Background(st.Recessed)).Children(func() {
					myui.Text(func() string {
						_ = a.itemsRevSig.Get()
						return fmt.Sprintf("%d", a.Session.Len())
					}).Style(mygostyle.FontSize(11), mygostyle.FontWeight(600), mygostyle.TextColor(st.TextSub))
				})
			})
			myui.Spacer().Style(mygostyle.Grow(1))
			myui.Show(func() bool { w := sizeReader.Get().Width; return w == 0 || w >= 1160 }, func() {
				outTip := func() string {
					_ = a.settingsRevSig.Get()
					if dir := a.outputFolder(); dir != "" {
						return "输出目录：" + dir
					}
					return "默认输出到源文件同目录"
				}
				myui.Row().Style(mygostyle.Height(26), mygostyle.Padding(0, 9, 0, 9), mygostyle.Radius(999), mygostyle.Align(mygostyle.Center), mygostyle.Gap(5), mygostyle.Background(st.Recessed), mygostyle.BorderWidth(1), mygostyle.BorderColor(st.DividerTop)).Tooltip(outTip).Children(func() {
					icons.View(icons.Folder()).Style(mygostyle.Width(11), mygostyle.Height(11), mygostyle.TextColor(st.TextDim))
					myui.Text(func() string {
						_ = a.settingsRevSig.Get()
						if dir := a.outputFolder(); dir != "" {
							return truncate(filepath.Base(dir), 14)
						}
						return "原目录"
					}).Style(mygostyle.FontSize(11), mygostyle.TextColor(st.TextSub), mygostyle.NoWrap(true))
				})
			})
			a.ghostButtonState(st, "选择输出位置", icons.FolderOpen(), false, false, a.pickOutputDirectory).
				Disabled(func() bool { return a.runningSig.Get() })
			if upscaleTool, ok := tool.(*UpscaleTool); ok {
				a.ghostButtonState(st, "粘贴图片", icons.ClipboardPaste(), false, false, func() { upscaleTool.pasteClipboard(a, cb) }).
					Disabled(func() bool { return a.runningSig.Get() })
			} else {
				myui.Show(func() bool { w := sizeReader.Get().Width; return w == 0 || w >= 1200 }, func() {
					a.ghostButtonState(st, "粘贴", icons.ClipboardPaste(), false, false, func() { a.pasteClipboardImage(cb) }).
						Disabled(func() bool { return a.runningSig.Get() }).Tooltip("从剪贴板导入图片 (Ctrl+V)")
				})
			}
			myui.Show(func() bool { _ = a.itemsRevSig.Get(); return a.Session.Len() > 0 }, func() {
				a.ghostButtonState(st, "清空", icons.Trash2(), false, false, a.clearInputs).
					Disabled(func() bool { return a.runningSig.Get() })
			})
		})
}

func ghostButtonOf(st style, text string, icon *icons.Glyph, onClick func()) myui.Element {
	return ghostButtonOfState(st, text, icon, false, false, onClick)
}

func (a *App) ghostButton(st style, text string, icon *icons.Glyph, onClick func()) myui.Element {
	return ghostButtonOfState(st, text, icon, false, false, onClick)
}

func (a *App) ghostButtonState(st style, text string, icon *icons.Glyph, disabled, loading bool, onClick func()) myui.Element {
	return ghostButtonOfState(st, text, icon, disabled, loading, onClick)
}

func (a *App) previewArea(st style, img image.Image, caption string) {
	a.renderInteractivePreview(st, img, caption)
}

func (a *App) dropArea(st style) {
	dragging := myui.NewSignal(false)
	hasItems := func() bool {
		_ = a.itemsRevSig.Get()
		_ = a.activeSig.Get()
		return len(a.visibleInputRows()) > 0
	}
	hasItemsPeek := func() bool {
		return len(a.visibleInputRows()) > 0
	}
	var areaEl myui.Element
	area := myui.Column().Ref(&areaEl).Style(
		mygostyle.Width(mygostyle.Fill),
		mygostyle.Height(mygostyle.Fill),
		mygostyle.Grow(1),
		mygostyle.MinHeight(0),
		mygostyle.Overflow(mygostyle.Clip),
		mygostyle.Radius(st.RadiusPanel),
		mygostyle.Dynamic(func() mygostyle.Attr {
			drag := dragging.Get()
			nonEmpty := hasItems()
			switch {
			case drag && nonEmpty:
				return mygostyle.Of(mygostyle.Padding(8, 10, 8, 10), mygostyle.Gap(6), mygostyle.BorderWidth(1), mygostyle.BorderColor(st.Brand), mygostyle.Background(st.BrandSoft))
			case drag:
				return mygostyle.Of(mygostyle.Padding(16), mygostyle.Gap(10), mygostyle.BorderWidth(1), mygostyle.BorderColor(st.Brand), mygostyle.Background(st.BrandSoft))
			case nonEmpty:
				return mygostyle.Of(mygostyle.Padding(8, 10, 8, 10), mygostyle.Gap(6), mygostyle.BorderWidth(1), mygostyle.BorderColor(st.Divider), mygostyle.Background(st.Recessed))
			default:
				return mygostyle.Of(mygostyle.Padding(16), mygostyle.Gap(10))
			}
		}),
		springSoftAttr,
	).Label("拖放区").
		OnFileDragOver(func(over bool) { dragging.Set(over) }).
		OnFileDrop(func(files []string) { a.AddPaths(files) }).
		OnClick(func() {
			if !hasItemsPeek() {
				a.pickFiles()
			}
		})

	myui.Effect(func() {
		_ = dragging.Get()
		_ = hasItems()
		areaEl.Repaint()
	})

	area.Draw(func(p *myui.Painter, r myui.Rect) {
		if !hasItemsPeek() && !dragging.Peek() {
			dashedFrame(p, myui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: r.W - 1, H: r.H - 1},
				st.RadiusPanel, 1.5, st.Divider)
		}
	})

	area.Children(func() {
		myui.Show(func() bool { return !hasItems() }, func() {
			empty := myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center))
			empty.Children(func() {
				myui.Row().Style(
					mygostyle.Width(64),
					mygostyle.Height(64),
					mygostyle.Radius(999),
					mygostyle.Justify(mygostyle.Center),
					mygostyle.Align(mygostyle.Center),
					mygostyle.Background(st.BrandSoft),
					mygostyle.BorderWidth(1),
					mygostyle.BorderColor(mygostyle.RGBA(st.Brand.R, st.Brand.G, st.Brand.B, 0.22)),
					mygostyle.Dynamic(func() mygostyle.Attr {
						if dragging.Get() {
							return mygostyle.Of(mygostyle.Y(-3), mygostyle.Scale(1.08))
						}
						return mygostyle.Attr{}
					}),
					motionAttr(myui.Animate(&myui.Transition{Animation: hoverPose, Pose: true})),
				).Children(func() {
					icons.View(icons.Upload()).Style(mygostyle.Width(26), mygostyle.Height(26), mygostyle.TextColor(st.Brand))
				})
				myui.Text(func() string {
					if dragging.Get() {
						return "松开以添加"
					}
					return workflowFor(a.ActiveTool()).input
				}).Style(mygostyle.FontSize(13.5), mygostyle.FontWeight(500), mygostyle.TextColor(st.TextSub))
				myui.Row().Style(mygostyle.Gap(8), mygostyle.Padding(2, 0, 2, 0)).Children(func() {
					a.ghostButton(st, "添加文件", icons.Plus(), a.pickFiles)
					a.ghostButton(st, "添加文件夹", icons.FolderOpen(), a.pickDirectory)
				})
				myui.Text("JPG · PNG · WebP · AVIF · HEIC · GIF").
					Style(mygostyle.FontSize(11), mygostyle.TextColor(st.TextDim))
			})
		})
		myui.Show(hasItems, func() {
			myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Wrap(true), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
				cntText := myui.Text(func() string {
					_ = a.itemsRevSig.Get()
					_ = a.activeSig.Get()
					_ = a.fileFilterSig.Get()
					total := len(a.visibleInputRows())
					shown := len(a.browserInputRows())
					if shown != total {
						return fmt.Sprintf("%d / %d 个文件", shown, total)
					}
					return fmt.Sprintf("%d 个文件", total)
				}).Style(mygostyle.FontSize(11), mygostyle.FontWeight(500), mygostyle.TextColor(st.TextDim))
				if !motionReduced {
					cntText.ContentTransition(numericMotion)
				}
				myui.Spacer().Style(mygostyle.Grow(1))
				compactGhostButton(st, "按名", icons.ArrowDown(), func() {
					a.Session.Sort("name")
					a.syncItems()
					a.SetStatus("已按名称排序")
				}).Disabled(func() bool { return a.runningSig.Get() || a.importingSig.Get() })
				compactGhostButton(st, "按体积", icons.ArrowDown(), func() {
					a.Session.Sort("size")
					a.syncItems()
					a.SetStatus("已按体积排序")
				}).Disabled(func() bool { return a.runningSig.Get() || a.importingSig.Get() })
				compactGhostButton(st, "倒序", icons.ArrowLeftRight(), func() {
					a.Session.Sort("reverse")
					a.syncItems()
					a.SetStatus("已翻转顺序")
				}).Disabled(func() bool { return a.runningSig.Get() || a.importingSig.Get() })
				myui.Box().Style(mygostyle.Width(132)).Key("file-layout").Children(func() {
					scope := &controlScope{onChange: func() { a.fileLayoutSig.Set(a.fileLayout) }}
					defer beginControlScope(scope)()
					segmentedSwitchCompact(&a.fileLayout, []string{"列表", "网格", "紧凑"})
				})
				myui.Box().Style(mygostyle.Width(196)).Key("file-filter").Children(func() {
					scope := &controlScope{onChange: func() { a.fileFilterSig.Set(a.fileFilter) }}
					defer beginControlScope(scope)()
					segmentedSwitchCompact(&a.fileFilter, []string{"全部", "失败", "完成", "待处理"})
				})
				if failed := a.failedInputCount(); failed > 0 {
					compactGhostButton(st, fmt.Sprintf("重试失败(%d)", failed), icons.RefreshCw(), a.retryFailed).Disabled(func() bool {
						return a.runningSig.Get() || a.importingSig.Get()
					})
				}
				compactGhostButton(st, "添加更多", icons.Plus(), a.pickFiles)
			})
			a.fileBrowser(st, nil)
		})
	})
}

func (a *App) settingsCard(st style, tool Tool) {
	c := myui.Current()
	sizeReader := c.Size()
	panelPadFn := func() float32 {
		if w := sizeReader.Get().Width; w > 0 && w < 1080 {
			return 14
		}
		return 16
	}
	headerPadAttr := mygostyle.Dynamic(func() mygostyle.Attr {
		pad := panelPadFn()
		return mygostyle.Padding(10, pad, 10, pad)
	})
	bodyPadAttr := mygostyle.Dynamic(func() mygostyle.Attr {
		return mygostyle.Padding(panelPadFn())
	})
	card := myui.Column().Style(
		mygostyle.Width(func() float32 {
			if w := sizeReader.Get().Width; w > 0 && w < 1080 {
				return 384
			}
			return 420
		}),
		mygostyle.Height(mygostyle.Fill),
		mygostyle.Radius(st.RadiusCard),
		mygostyle.Background(st.Card),
		mygostyle.BorderWidth(1),
		mygostyle.BorderColor(st.Divider),
		mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 2, Blur: 12, Spread: 0, Color: mygostyle.RGBA(0, 0, 0, 0.04)}),
		mygostyle.Overflow(mygostyle.Clip),
	).Label("参数卡")
	myui.Shortcut(myui.Cmd, myui.KeyEnter, func() {
		if a.IsRunning() || a.IsImporting() {
			return
		}
		_, _, disabled, action := a.pageAction(tool)
		if !disabled && action != nil {
			action()
		}
	})
	switch current := tool.(type) {
	case *EditTool:
		myui.Shortcut(myui.Cmd, myui.KeyZ, func() {
			if current.steps != nil {
				if prev, ok := current.steps.Undo(); ok {
					current.apply(prev)
					a.syncPanelControls()
					a.Invalidate()
				}
			}
		})
		myui.Shortcut(myui.Cmd|myui.Shift, myui.KeyZ, func() {
			if current.steps != nil {
				if next, ok := current.steps.Redo(); ok {
					current.apply(next)
					a.syncPanelControls()
					a.Invalidate()
				}
			}
		})
	case *AnnotateTool:
		myui.Shortcut(myui.Cmd, myui.KeyZ, func() {
			if current.steps != nil {
				if prev, ok := current.steps.Undo(); ok {
					current.marks = append([]engine.AnnotateMark(nil), prev...)
					current.selected = len(current.marks) - 1
					current.bumpMarks(a)
					a.syncPanelControls()
					a.Invalidate()
				}
			}
		})
		myui.Shortcut(myui.Cmd|myui.Shift, myui.KeyZ, func() {
			if current.steps != nil {
				if next, ok := current.steps.Redo(); ok {
					current.marks = append([]engine.AnnotateMark(nil), next...)
					current.selected = len(current.marks) - 1
					current.bumpMarks(a)
					a.syncPanelControls()
					a.Invalidate()
				}
			}
		})
	case *CollageStudioTool:
		myui.Shortcut(myui.Cmd, myui.KeyZ, func() {
			if current.canvas.steps != nil {
				if prev, ok := current.canvas.steps.Undo(); ok {
					current.applyStudioSnapshot(prev)
					a.syncPanelControls()
					a.Invalidate()
				}
			}
		})
		myui.Shortcut(myui.Cmd|myui.Shift, myui.KeyZ, func() {
			if current.canvas.steps != nil {
				if next, ok := current.canvas.steps.Redo(); ok {
					current.applyStudioSnapshot(next)
					a.syncPanelControls()
					a.Invalidate()
				}
			}
		})
	case *GradeTool:
		myui.Shortcut(myui.Cmd, myui.KeyZ, func() {
			if current.steps != nil {
				if prev, ok := current.steps.Undo(); ok {
					current.applyParams(prev)
					a.syncPanelControls()
					a.Invalidate()
				}
			}
		})
		myui.Shortcut(myui.Cmd|myui.Shift, myui.KeyZ, func() {
			if current.steps != nil {
				if next, ok := current.steps.Redo(); ok {
					current.applyParams(next)
					a.syncPanelControls()
					a.Invalidate()
				}
			}
		})
	}
	if ht, ok := tool.(historyTool); ok {
		myui.Shortcut(myui.Cmd, myui.KeyZ, func() {
			if ht.CanUndo() {
				ht.Undo(a)
				a.syncPanelControls()
				a.Invalidate()
			}
		})
		myui.Shortcut(myui.Cmd|myui.Shift, myui.KeyZ, func() {
			if ht.CanRedo() {
				ht.Redo(a)
				a.syncPanelControls()
				a.Invalidate()
			}
		})
	}
	presetBarOpen := myui.NewSignal(false)
	card.Children(func() {
		myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(52), headerPadAttr, mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
			myui.Row().Style(mygostyle.Width(28), mygostyle.Height(28), mygostyle.Radius(st.RadiusPill), mygostyle.NoShrink(true), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center), mygostyle.Background(featureTintPlate(a.Active, st))).Children(func() {
				if icon := tool.Icon(); icon != nil {
					icons.View(icon).Style(mygostyle.Width(15), mygostyle.Height(15), mygostyle.TextColor(featureTint(a.Active, st)))
				}
			})
			myui.Text(tool.Name()).Style(mygostyle.FontSize(14), mygostyle.FontWeight(600), mygostyle.TextColor(st.Text), mygostyle.NoWrap(true))
			myui.Spacer().Style(mygostyle.Grow(1))
			myui.Dynamic(func() {
				_ = a.panelRev()
				_ = a.itemsRevSig.Get()
				_ = a.previewRevSig.Get()
				if toolPreviewMode(tool.ID()) != previewNone && a.Preview() != nil {
					return
				}
				if caption := strings.TrimSpace(tool.PreviewCaption(a)); caption != "" {
					myui.Row().Style(mygostyle.NoShrink(true), mygostyle.Padding(3, 8, 3, 8), mygostyle.Radius(999), mygostyle.Background(st.Recessed), mygostyle.BorderWidth(1), mygostyle.BorderColor(st.DividerTop)).Tooltip(caption).TooltipFollowsPointer().Children(func() {
						myui.Text(truncate(caption, 20)).Style(mygostyle.FontSize(10.5), mygostyle.FontWeight(500), mygostyle.TextColor(st.TextSub), mygostyle.NoWrap(true))
					})
				}
			})
			a.toolState.renderHeaderActions(a, st, tool, presetBarOpen)
			a.renderHistoryActions(st, tool)
		})
		myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(1), mygostyle.Background(st.DividerTop))
		a.toolState.renderPresetBar(a, st, tool, presetBarOpen)
		myui.ScrollView().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Grow(1), motionAttr(springSoftAttr)).
			TrackScroll(a.scrollState("panel-" + tool.ID())).
			Key(fmt.Sprintf("panel-%d", a.Active)).Children(func() {
			myui.Column().Style(mygostyle.Width(mygostyle.Fill), bodyPadAttr, mygostyle.Gap(12)).Children(func() {
				scope := &controlScope{onChange: func() {
					if h, ok := tool.(historyTool); ok {
						h.RecordHistory()
					}
					a.bumpPanel()
					a.toolState.scheduleSave(a, tool)
				}}
				a.activePanelScope = scope
				setFallbackControlScope(scope)
				myui.OnCleanup(func() {
					if a.activePanelScope == scope {
						a.activePanelScope = nil
					}
				})
				func() {
					defer beginControlScope(scope)()
					tool.Panel(a)
				}()
				if h, ok := tool.(historyTool); ok {
					h.RecordHistory()
				}
			})
		})
		a.actionBar(st)
	})
}

func (a *App) operationFeedback(st style) {
	myui.Dynamic(func() {
		text := a.statusSig.Get()
		if text == "" || text == "拖入图片或文件夹开始" {
			return
		}
		tint := st.TextSub
		icon := icons.Info()
		kind := "info"
		busy := strings.Contains(text, "正在")
		switch {
		case strings.Contains(text, "失败"):
			tint = st.Danger
			icon = icons.CircleX()
			kind = "error"
		case busy:
			tint = st.Brand
			kind = "busy"
		case strings.Contains(text, "没有找到") || strings.Contains(text, "先添加") || strings.Contains(text, "为空"):
			tint = st.Warning
			icon = icons.TriangleAlert()
			kind = "warn"
		case strings.Contains(text, "完成") || strings.Contains(text, "已保存") ||
			strings.Contains(text, "已更新") || strings.Contains(text, "已生成") ||
			strings.Contains(text, "已添加") || strings.Contains(text, "已清空"):
			tint = st.Success
			icon = icons.CircleCheck()
			kind = "ok"
		}
		bg := st.Section
		border := st.DividerTop
		if kind != "info" {
			bg = mygostyle.RGBA(tint.R, tint.G, tint.B, 20.0/255.0)
			border = mygostyle.RGBA(tint.R, tint.G, tint.B, 42.0/255.0)
		}
		row := myui.Row().Style(
			mygostyle.Width(mygostyle.Fill),
			mygostyle.MinHeight(30),
			mygostyle.Padding(6, 10, 6, 10),
			mygostyle.Gap(7),
			mygostyle.Align(mygostyle.Center),
			mygostyle.Radius(st.RadiusPill),
			mygostyle.Background(bg),
			mygostyle.BorderWidth(1),
			mygostyle.BorderColor(border),
			motionAttr(springSoftAttr),
		).Key("op-feedback-" + kind).Role(myui.RoleStatus).Label(text).Tooltip(text)
		row.Children(func() {
			if busy {
				loadingIcon(13, tint)
			} else {
				icons.View(icon).Style(mygostyle.Width(13), mygostyle.Height(13), mygostyle.NoShrink(true), mygostyle.TextColor(tint))
			}
			myui.Text(text).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.FontSize(11.5), mygostyle.TextColor(tint), mygostyle.SingleLine(true))
		})
	})
}

func (a *App) actionBar(st style) {
	myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(1), mygostyle.Background(st.DividerTop))
	myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(10), mygostyle.Padding(12, 16, 14, 16)).Children(func() {
		myui.Show(func() bool {
			return a.runningSig.Get() || a.importingSig.Get() || a.progressSig.Get() > 0
		}, func() {
			myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(5)).Children(func() {
				track := myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(5), mygostyle.Radius(999), mygostyle.Background(st.Recessed))
				pctAnim := myui.AnimateTo(func() float32 {
					return max(float32(2), min(float32(100), a.progressSig.Get()))
				}, smoothCurve)
				track.Children(func() {
					myui.Row().Style(
						mygostyle.Height(5),
						mygostyle.Radius(999),
						myui.GradientFill(myui.LinearGradient{From: st.Brand, To: st.BrandGradientTo, Angle: 90}),
						mygostyle.Width(func() mygostyle.Length { return mygostyle.Percent(pctAnim.Get()) }),
					)
				})
				myui.Show(func() bool { return a.progressLabelSig.Get() != "" }, func() {
					myui.Text(a.progressLabelSig).Style(mygostyle.FontSize(11), mygostyle.TextColor(st.TextDim), mygostyle.SingleLine(true))
				})
				myui.Dynamic(func() {
					_ = a.progressSig.Get()
					_ = a.runningSig.Get()
					if tool, ok := a.ActiveTool().(*UpscaleTool); ok && a.IsRunning() {
						if name, percent, _ := tool.runState.snapshot(); name != "" {
							progress := fmt.Sprintf("%s · %d%%", name, percent)
							myui.Text(progress).Style(mygostyle.FontSize(11), mygostyle.TextColor(st.TextSub), mygostyle.SingleLine(true)).Tooltip(progress)
						}
					}
				})
			})
		})
		a.operationFeedback(st)

		myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
			myui.Dynamic(func() {
				importing := a.importingSig.Get()
				running := a.runningSig.Get() || importing
				_ = a.panelRev()
				_ = a.itemsRevSig.Get()
				_ = a.statusSig.Get()
				if running {
					cancelLabel := "停止处理"
					if importing {
						cancelLabel = "取消导入"
					}
					run := myui.ButtonBase().Style(
						mygostyle.Grow(1),
						mygostyle.Height(46),
						mygostyle.Radius(st.RadiusControl),
						mygostyle.Gap(8),
						mygostyle.Justify(mygostyle.Center),
						mygostyle.Align(mygostyle.Center),
						mygostyle.Cursor(mygostyle.CursorPointer),
						mygostyle.BorderWidth(1),
						mygostyle.BorderColor(st.Divider),
						mygostyle.Background(st.Recessed),
						mygostyle.Hover(mygostyle.Background(mygostyle.RGBA(st.Danger.R, st.Danger.G, st.Danger.B, 0.10)), mygostyle.BorderColor(st.Danger)),
						mygostyle.Pressed(mygostyle.Background(st.DividerTop), mygostyle.BorderColor(st.Danger)),
						motionPressedScale(0.98),
						motionAttr(springTapAttr),
					).Label(cancelLabel)
					run.Children(func() {
						icons.View(icons.X()).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(st.Danger))
						myui.Text(cancelLabel).Style(mygostyle.FontSize(14), mygostyle.FontWeight(600), mygostyle.TextColor(st.Text))
					})
					run.OnClick(func() {
						a.Cancel()
					})
					return
				}
				tool := a.ActiveTool()
				label, icon, disabled, action := a.pageAction(tool)
				primaryButton(st, label, icon, disabled, false, action).
					Style(mygostyle.Grow(1), mygostyle.Height(46))
				if !disabled && a.Session.Len() > 1 && a.selectedPreviewPath() != "" && toolSupportsSingleExport(tool) {
					singleBtn := myui.ButtonBase().Style(
						mygostyle.NoShrink(true),
						mygostyle.Width(46), mygostyle.Height(46),
						mygostyle.Radius(st.RadiusControl),
						mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center),
						mygostyle.Cursor(mygostyle.CursorPointer),
						mygostyle.Background(st.Recessed),
						mygostyle.BorderWidth(1), mygostyle.BorderColor(st.Divider),
						mygostyle.Hover(mygostyle.Background(st.CardHover), mygostyle.BorderColor(st.Brand)),
						motionPressedScale(0.95), motionAttr(springTapAttr),
					).Label("仅导出当前图").Tooltip("仅导出当前预览的图片").OnClick(func() {
						a.StartSingle()
					})
					singleBtn.Children(func() {
						icons.View(icons.FileOutput()).Style(mygostyle.Width(17), mygostyle.Height(17), mygostyle.TextColor(st.TextSub))
					})
				}
				if a.completedOutputPath() != "" {
					if len(a.queueableOutputs()) > 0 {
						a.ghostButton(st, "送入队列", icons.ArrowUpRight(), a.sendOutputsToQueue).Tooltip("将结果图载入输入队列，切到下一工具继续处理")
					}
					a.ghostButton(st, "查看结果", icons.FolderOpen(), a.openCompletedOutput)
				}
			})
		})
	})
}

// ActiveTool returns the tool whose page is showing.
func (a *App) ActiveTool() Tool {
	if a.Active < 0 || a.Active >= len(a.Tools) {
		return nil
	}
	return a.Tools[a.Active]
}

// Invalidate asks the window for a new frame and synchronizes 1.0 signals on the UI thread.
func (a *App) Invalidate() {
	a.post(func() {
		a.Sync()
		if a.Window != nil {
			a.Window.Invalidate()
		}
	})
}

// hexOf turns a UI colour into the "#RRGGBB" form the engines take.
func hexOf(c mygostyle.Color) string {
	return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
}

// colorOf parses "#RRGGBB" into a UI colour.
func colorOf(value string) mygostyle.Color {
	value = strings.TrimSpace(value)
	if value == "" {
		return mygostyle.RGB(0, 122, 255)
	}
	return mygostyle.Hex(value)
}

const (
	projectRepoURL   = brand.RepoURL
	projectRepoLabel = brand.RepoLabel

	logoHomeSize  = 36
	logoAboutSize = 40
	logoBadgeSize = 32
)

func logoImage(size int) image.Image { return brand.Mark(size) }
func iconImage(size int) image.Image { return brand.Mark(size) }
func iconPNG(size int) []byte        { return brand.PNG(size) }

var (
	logoBitmaps  sync.Map
	trayIconOnce sync.Once
	trayIconData []byte
)

func logoBitmap(size int) *myui.Bitmap {
	if cached, ok := logoBitmaps.Load(size); ok {
		return cached.(*myui.Bitmap)
	}
	mark := iconImage(size)
	if mark == nil {
		return nil
	}
	bitmap, _ := logoBitmaps.LoadOrStore(size, myui.NewBitmap(mark))
	return bitmap.(*myui.Bitmap)
}

func trayIconPNG() []byte {
	trayIconOnce.Do(func() {
		if data := iconPNG(logoBadgeSize); data != nil {
			trayIconData = data
		}
	})
	return trayIconData
}
