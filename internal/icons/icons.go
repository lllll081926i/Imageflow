// Package icons exposes the application's icon set as Kubai Icons line glyphs.
//
// The names keep the API the UI was written against (FolderOpen, RotateCcw,
// ...) while every glyph is drawn from Kubai Icons (https://icons.kubai.design/),
// MIT licensed; see internal/kubai/LICENSE and internal/kubai/licenses/.
package icons

import (
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/lllll081926i/imageflow-go/internal/kubai"
)

// Glyph is one Kubai line icon definition shared by all of its views.
type Glyph = kubai.Icon

// FolderOpen returns the FolderOpen glyph.
func FolderOpen() *Glyph { return kubai.FolderOpen() }

// RotateCcw returns the RotateCcw glyph.
func RotateCcw() *Glyph { return kubai.RotateCcw() }

// Trash2 returns the Trash glyph.
func Trash2() *Glyph { return kubai.Trash() }

// Image returns the Image glyph.
func Image() *Glyph { return kubai.Image() }

// Download returns the Download glyph.
func Download() *Glyph { return kubai.Download() }

// X returns the X glyph.
func X() *Glyph { return kubai.X() }

// Undo2 returns the Undo2 glyph.
func Undo2() *Glyph { return kubai.Undo2() }

// Type returns the Type glyph.
func Type() *Glyph { return kubai.Type() }

// Square returns the Square glyph.
func Square() *Glyph { return kubai.Square() }

// Sparkles returns the Sparkles glyph.
func Sparkles() *Glyph { return kubai.Sparkles() }

// Layers returns the Layers glyph.
func Layers() *Glyph { return kubai.Layers() }

// Info returns the Info glyph.
func Info() *Glyph { return kubai.Info() }

// ClipboardCopy returns the ClipboardCopy glyph.
func ClipboardCopy() *Glyph { return kubai.ClipboardCopy() }

// Activity returns the Activity glyph.
func Activity() *Glyph { return kubai.Activity() }

// CircleCheck returns the CircleCheck glyph.
func CircleCheck() *Glyph { return kubai.CircleCheck() }

// Redo2 returns the Redo2 glyph.
func Redo2() *Glyph { return kubai.Redo2() }

// RefreshCw returns the RotateCw glyph.
func RefreshCw() *Glyph { return kubai.RotateCw() }

// Eraser returns the Eraser glyph.
func Eraser() *Glyph { return kubai.Eraser() }

// ImagePlus returns the ImagePlus glyph.
func ImagePlus() *Glyph { return kubai.ImagePlus() }

// Plus returns the Plus glyph.
func Plus() *Glyph { return kubai.Plus() }

// LayoutTemplate returns the LayoutTemplate glyph.
func LayoutTemplate() *Glyph { return kubai.LayoutTemplate() }

// Grid3X3 returns the Grid3x3 glyph.
func Grid3X3() *Glyph { return kubai.Grid3x3() }

// Grid3x3 is the lower-case spelling some call sites use for the same glyph.
func Grid3x3() *Glyph { return kubai.Grid3x3() }

// Grid2X2 returns the Grid glyph.
func Grid2X2() *Glyph { return kubai.Grid() }

// PenTool returns the PenTool glyph.
func PenTool() *Glyph { return kubai.PenTool() }

// Film returns the Film glyph.
func Film() *Glyph { return kubai.Film() }

// FileText returns the FileText glyph.
func FileText() *Glyph { return kubai.FileText() }

// SlidersHorizontal returns the Sliders glyph.
func SlidersHorizontal() *Glyph { return kubai.Sliders() }

// TriangleAlert returns the TriangleAlert glyph.
func TriangleAlert() *Glyph { return kubai.TriangleAlert() }

// ArrowDown returns the ArrowDown glyph.
func ArrowDown() *Glyph { return kubai.ArrowDown() }

// CircleX returns the CircleX glyph.
func CircleX() *Glyph { return kubai.CircleX() }

// ChevronDown returns the ChevronDown glyph.
func ChevronDown() *Glyph { return kubai.ChevronDown() }

// Upload returns the Upload glyph.
func Upload() *Glyph { return kubai.Upload() }

// LayoutGrid returns the LayoutGrid glyph.
func LayoutGrid() *Glyph { return kubai.LayoutGrid() }

// Bookmark returns the Bookmark glyph.
func Bookmark() *Glyph { return kubai.Bookmark() }

// ClipboardPaste returns the ClipboardPaste glyph.
func ClipboardPaste() *Glyph { return kubai.ClipboardPaste() }

// Scaling returns the Scaling glyph.
func Scaling() *Glyph { return kubai.Scaling() }

// Circle returns the Circle glyph.
func Circle() *Glyph { return kubai.Circle() }

// ScanEye returns the ScanEye glyph.
func ScanEye() *Glyph { return kubai.ScanEye() }

// Crop returns the Crop glyph.
func Crop() *Glyph { return kubai.Crop() }

// Play returns the Play glyph.
func Play() *Glyph { return kubai.Play() }

// Settings returns the Settings glyph.
func Settings() *Glyph { return kubai.Settings() }

// Pipette returns the Pipette glyph.
func Pipette() *Glyph { return kubai.Pipette() }

// ArrowUpRight returns the ArrowUpRight glyph.
func ArrowUpRight() *Glyph { return kubai.ArrowUpRight() }

// FlipHorizontal returns the FoldHorizontal glyph.
func FlipHorizontal() *Glyph { return kubai.FoldHorizontal() }

// ArrowLeftRight returns the ArrowLeftRight glyph.
func ArrowLeftRight() *Glyph { return kubai.ArrowLeftRight() }

// MoveUpRight returns the MoveDiagonal glyph.
func MoveUpRight() *Glyph { return kubai.MoveDiagonal() }

// FileImage returns the FileImage glyph.
func FileImage() *Glyph { return kubai.FileImage() }

// EyeOff returns the EyeOff glyph.
func EyeOff() *Glyph { return kubai.EyeOff() }

// LoaderCircle returns the LoaderCircle glyph.
func LoaderCircle() *Glyph { return kubai.LoaderCircle() }

// Lock returns the Lock glyph.
func Lock() *Glyph { return kubai.Lock() }

// Wand2 returns the WandSparkles glyph.
func Wand2() *Glyph { return kubai.WandSparkles() }

// Stamp returns the Stamp glyph.
func Stamp() *Glyph { return kubai.Stamp() }

// Sun returns the Sun glyph.
func Sun() *Glyph { return kubai.Sun() }

// Scissors returns the Scissors glyph.
func Scissors() *Glyph { return kubai.Scissors() }

// AppWindow returns the AppWindow glyph.
func AppWindow() *Glyph { return kubai.AppWindow() }

// Search returns the Search glyph.
func Search() *Glyph { return kubai.Search() }

// SmilePlus returns the Smile glyph.
func SmilePlus() *Glyph { return kubai.Smile() }

// ArrowUp returns the ArrowUp glyph.
func ArrowUp() *Glyph { return kubai.ArrowUp() }

// Rows3 returns the Rows glyph.
func Rows3() *Glyph { return kubai.Rows() }

// Pencil returns the Pencil glyph.
func Pencil() *Glyph { return kubai.Pencil() }

// Maximize2 returns the Maximize glyph.
func Maximize2() *Glyph { return kubai.Maximize() }

// PanelLeft returns the PanelLeftClose glyph.
func PanelLeft() *Glyph { return kubai.PanelLeftClose() }

// CircleHelp returns the CircleHelp glyph.
func CircleHelp() *Glyph { return kubai.CircleHelp() }

// Code returns the Code glyph.
func Code() *Glyph { return kubai.Code() }

// Columns2 returns the Columns2 glyph.
func Columns2() *Glyph { return kubai.Columns2() }

// Dices returns the Dice glyph.
func Dices() *Glyph { return kubai.Dice() }

// ChevronUp returns the ChevronUp glyph.
func ChevronUp() *Glyph { return kubai.ChevronUp() }

// Droplets returns the Droplets glyph.
func Droplets() *Glyph { return kubai.Droplets() }

// ExternalLink returns the ExternalLink glyph.
func ExternalLink() *Glyph { return kubai.ExternalLink() }

// Eye returns the Eye glyph.
func Eye() *Glyph { return kubai.Eye() }

// FileOutput returns the FileOutput glyph.
func FileOutput() *Glyph { return kubai.FileOutput() }

// FlipVertical returns the FoldVertical glyph.
func FlipVertical() *Glyph { return kubai.FoldVertical() }

// Focus returns the Focus glyph.
func Focus() *Glyph { return kubai.Focus() }

// Folder returns the Folder glyph.
func Folder() *Glyph { return kubai.Folder() }

// ChevronRight returns the ChevronRight glyph.
func ChevronRight() *Glyph { return kubai.ChevronRight() }

// GitFork returns the GitFork glyph.
func GitFork() *Glyph { return kubai.GitFork() }

// Highlighter returns the Highlighter glyph.
func Highlighter() *Glyph { return kubai.Highlighter() }

// House returns the Home glyph.
func House() *Glyph { return kubai.Home() }

// Workflow returns the Workflow glyph.
func Workflow() *Glyph { return kubai.Workflow() }

// ChartNoAxesColumn returns the ChartColumnIncreasing glyph.
func ChartNoAxesColumn() *Glyph { return kubai.ChartColumnIncreasing() }

// Minimize2 returns the Minimize glyph.
func Minimize2() *Glyph { return kubai.Minimize() }

// Check returns the Check glyph.
func Check() *Glyph { return kubai.Check() }

// Minus returns the Minus glyph.
func Minus() *Glyph { return kubai.Minus() }

// MonitorSmartphone returns the MonitorSmartphone glyph.
func MonitorSmartphone() *Glyph { return kubai.MonitorSmartphone() }

// Moon returns the Moon glyph.
func Moon() *Glyph { return kubai.Moon() }

// MousePointerClick returns the MousePointerClick glyph.
func MousePointerClick() *Glyph { return kubai.MousePointerClick() }

// Palette returns the Palette glyph.
func Palette() *Glyph { return kubai.Palette() }

// PanelLeftOpen returns the PanelLeftOpen glyph.
func PanelLeftOpen() *Glyph { return kubai.PanelLeftOpen() }

// CircleDot returns the CircleDot glyph.
func CircleDot() *Glyph { return kubai.CircleDot() }

// silhouette is the paint passed to the runtime: MyGo draws an icon's SVG as a
// mask in the element's text color, so the colors the runtime writes never show.
var silhouette = kubai.Paint{Ink: "#000000", Light: "#000000", Fill: "#000000", Badge: "#000000"}

// svgCache keeps parsed SVG frames so resting glyphs (and repeated frames of an
// animation) reuse the same *ui.SVG, and with it the same glyph mask in the
// renderer. Parsing is the expensive part of a frame; a bounded table avoids
// reparsing the same markup for every icon on screen.
var svgCache struct {
	mu     sync.Mutex
	frames map[string]*ui.SVG
}

const svgCacheMax = 512

func parseSVG(markup string) *ui.SVG {
	svgCache.mu.Lock()
	if s := svgCache.frames[markup]; s != nil {
		svgCache.mu.Unlock()
		return s
	}
	svgCache.mu.Unlock()
	s := ui.MustParseSVG([]byte(markup))
	svgCache.mu.Lock()
	if svgCache.frames == nil || len(svgCache.frames) >= svgCacheMax {
		svgCache.frames = make(map[string]*ui.SVG, svgCacheMax)
	}
	svgCache.frames[markup] = s
	svgCache.mu.Unlock()
	return s
}

// View builds an icon element that plays its Kubai hover motion when the
// pointer enters it. Style it like ui.Icon: Width, Height and TextColor size
// and tint the glyph; the motion runs on the window's frame clock (so it keeps
// up with high-refresh displays) and follows the reduced-motion preference.
func View(g *Glyph) ui.Element {
	if g == nil {
		return ui.Icon((*ui.SVG)(nil))
	}
	var player kubai.Player
	player.Set(g, kubai.Outline, 2, false, true, time.Time{})
	rest, _ := player.Frame(time.Time{}, silhouette)
	frame := ui.NewSignal(parseSVG(string(rest)))
	el := ui.Icon(frame)

	var (
		hovered bool
		loop    *ui.FrameLoop
	)
	ctx := ui.Current()
	ui.OnCleanup(func() {
		if loop != nil {
			loop.Stop()
		}
	})
	run := func(f ui.Frame) bool {
		reduce := ui.Untrack(func() bool { return ctx.Preferences().ReduceMotion })
		player.Set(g, kubai.Outline, 2, hovered, reduce, f.Now)
		markup, more := player.Frame(f.Now, silhouette)
		frame.Set(parseSVG(string(markup)))
		return more
	}
	el.OnHover(func(in bool) {
		if in == hovered {
			return
		}
		hovered = in
		if loop == nil {
			loop = ui.OnFrame(run)
		} else {
			loop.Start()
		}
	})
	return el
}
