package ui

import (
	"fmt"
	"math"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"

	"github.com/lllll081926i/imageflow-go/internal/engine"
	"github.com/lllll081926i/imageflow-go/internal/history"
)

type studioSnapshot struct {
	Width    float64
	Height   float64
	BgHex    string
	Layers   []engine.CanvasLayer
	Selected int
}

// studioCanvasState isolates interactive layer selection, drag/resize, snap guides, and undo history.
type studioCanvasState struct {
	steps     *history.Stack[studioSnapshot]
	handle    myui.Element
	bmp       bitmapSlot
	drag      canvasHandleID
	startX    float32
	startY    float32
	origLayer engine.CanvasLayer
	snapX     *float64
	snapY     *float64
	histRev   *myui.Signal[uint64]
}

func (t *CollageStudioTool) snapshotStudio() studioSnapshot {
	return studioSnapshot{
		Width:    t.width,
		Height:   t.height,
		BgHex:    t.bgHex,
		Layers:   append([]engine.CanvasLayer(nil), t.layers...),
		Selected: t.selected,
	}
}

func studioSnapshotsEqual(a, b studioSnapshot) bool {
	if a.Width != b.Width || a.Height != b.Height || a.BgHex != b.BgHex || len(a.Layers) != len(b.Layers) {
		return false
	}
	for i := range a.Layers {
		if a.Layers[i] != b.Layers[i] {
			return false
		}
	}
	return true
}

func (t *CollageStudioTool) ensureHistory() {
	if t.canvas.steps == nil {
		t.canvas.steps = history.New[studioSnapshot](60)
		t.canvas.steps.Push(t.snapshotStudio())
	}
}

func (t *CollageStudioTool) recordHistory() {
	t.ensureHistory()
	t.canvas.steps.PushIfChanged(t.snapshotStudio(), studioSnapshotsEqual)
	if t.canvas.histRev != nil {
		t.canvas.histRev.Set(t.canvas.histRev.Peek() + 1)
	}
}

func (t *CollageStudioTool) applyStudioSnapshot(snap studioSnapshot) {
	t.width = snap.Width
	t.height = snap.Height
	t.bgHex = snap.BgHex
	t.bg = colorOf(snap.BgHex)
	t.layers = append([]engine.CanvasLayer(nil), snap.Layers...)
	t.selected = snap.Selected
	if t.selected >= len(t.layers) {
		t.selected = len(t.layers) - 1
	}
	t.previewKey = ""
	if t.canvas.histRev != nil {
		t.canvas.histRev.Set(t.canvas.histRev.Peek() + 1)
	}
}

func (t *CollageStudioTool) hitTestLayer(cx, cy float64) int {
	for i := len(t.layers) - 1; i >= 0; i-- {
		l := t.layers[i]
		if !l.Visible || l.Locked {
			continue
		}
		px, py := cx, cy
		if l.Rotation != 0 {
			mx, my := l.X+l.W/2, l.Y+l.H/2
			rad := -l.Rotation * math.Pi / 180
			cosR, sinR := math.Cos(rad), math.Sin(rad)
			dx, dy := cx-mx, cy-my
			px = mx + dx*cosR - dy*sinR
			py = my + dx*sinR + dy*cosR
		}
		if px >= l.X && px <= l.X+l.W && py >= l.Y && py <= l.Y+l.H {
			return i
		}
	}
	return -1
}

func (t *CollageStudioTool) snapMove(x, y, w, h, thresh float64) (float64, float64, *float64, *float64) {
	candX := []float64{0, t.width / 2, t.width}
	candY := []float64{0, t.height / 2, t.height}
	for i, l := range t.layers {
		if i == t.selected || !l.Visible {
			continue
		}
		candX = append(candX, l.X, l.X+l.W/2, l.X+l.W)
		candY = append(candY, l.Y, l.Y+l.H/2, l.Y+l.H)
	}
	var gx, gy *float64
	baseX, baseY := x, y
	bestDX := thresh
	for _, target := range candX {
		for _, edge := range []float64{baseX, baseX + w/2, baseX + w} {
			if d := math.Abs(edge - target); d < bestDX {
				bestDX = d
				x = baseX + target - edge
				v := target
				gx = &v
			}
		}
	}
	bestDY := thresh
	for _, target := range candY {
		for _, edge := range []float64{baseY, baseY + h/2, baseY + h} {
			if d := math.Abs(edge - target); d < bestDY {
				bestDY = d
				y = baseY + target - edge
				v := target
				gy = &v
			}
		}
	}
	return x, y, gx, gy
}

// PreviewPanel renders the interactive direct-manipulation free-layout canvas.
func (t *CollageStudioTool) PreviewPanel(a *App) {
	t.ensure()
	t.ensureHistory()
	st := styles()
	if t.canvas.histRev == nil {
		t.canvas.histRev = myui.NewSignal(uint64(0))
	}

	myui.Watch(func() uint64 {
		return a.previewRevSig.Get() + a.studioPreview.changed() + uint64(a.panelRev())
	}, func(_, _ uint64) {
		t.canvas.handle.Repaint()
	})

	box := myui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Grow(1),
		s.Padding(8, 10, 8, 10),
		s.Gap(6),
		s.MinHeight(0),
		s.Overflow(s.Clip),
		s.Radius(st.RadiusPanel),
		s.Background(st.Section),
		s.BorderWidth(1),
		s.BorderColor(st.DividerTop),
	).Label("图片预览")

	box.Children(func() {
		myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			icons.View(icons.Layers()).Style(s.Width(13), s.Height(13), s.NoShrink(true), s.TextColor(st.TextDim))
			myui.Text("画布").Style(s.FontSize(11), s.FontWeight(500), s.TextColor(st.TextSub), s.NoWrap(true))
			myui.Spacer().Style(s.Grow(1))
			myui.Dynamic(func() {
				_ = t.canvas.histRev.Get()
				_ = a.panelRev()
				if t.canvas.steps != nil && t.canvas.steps.CanUndo() {
					previewToolChip(st, "撤销", icons.Undo2(), false, "撤销 (Ctrl+Z)", func() {
						if prev, ok := t.canvas.steps.Undo(); ok {
							t.applyStudioSnapshot(prev)
							a.syncPanelControls()
							a.bumpPanel()
							a.Invalidate()
						}
					})
				}
				if t.canvas.steps != nil && t.canvas.steps.CanRedo() {
					previewToolChip(st, "重做", icons.Redo2(), false, "重做 (Ctrl+Shift+Z)", func() {
						if next, ok := t.canvas.steps.Redo(); ok {
							t.applyStudioSnapshot(next)
							a.syncPanelControls()
							a.bumpPanel()
							a.Invalidate()
						}
					})
				}
				cb := myui.Current().Clipboard()
				if t.preview != nil {
					previewToolChip(st, "复制", icons.ClipboardCopy(), false, "复制画布 (Ctrl+C)", func() {
						a.copyImageToClipboard(t.preview, cb)
					})
				}
				myui.Row().Style(s.NoShrink(true), s.Padding(2, 7, 2, 7), s.Radius(6), s.Background(st.Card), s.BorderWidth(1), s.BorderColor(st.DividerTop)).Children(func() {
					myui.Textf("%d × %d", int(t.width), int(t.height)).Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(st.TextSub), s.NoWrap(true))
				})
			})
		})

		stage := myui.Box().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.MinHeight(0),
			s.Overflow(s.Clip),
			s.Radius(st.RadiusControl),
			s.Background(st.Shell),
			s.BorderWidth(1),
			s.BorderColor(st.Divider),
			s.Cursor(s.CursorPointer),
		).Focusable().Label("预览图像").Ref(&t.canvas.handle)

		stage.OnKey(func(ev myui.KeyEvent) bool {
			if t.selected < 0 || t.selected >= len(t.layers) {
				return false
			}
			if ev.Key == myui.KeyEscape {
				t.selected = -1
				t.canvas.handle.Repaint()
				a.bumpPanel()
				return true
			}
			if t.layers[t.selected].Locked {
				return false
			}
			step := t.step
			if step <= 0 {
				step = 10
			}
			if ev.Mods&myui.Shift != 0 {
				step = 1
			}
			switch ev.Key {
			case myui.KeyLeft:
				t.layers[t.selected].X -= step
			case myui.KeyRight:
				t.layers[t.selected].X += step
			case myui.KeyUp:
				t.layers[t.selected].Y -= step
			case myui.KeyDown:
				t.layers[t.selected].Y += step
			case myui.KeyDelete, myui.KeyBackspace:
				t.removeLayer(t.selected)
			default:
				return false
			}
			t.recordHistory()
			t.previewKey = ""
			a.syncPanelControls()
			a.bumpPanel()
			t.canvas.handle.Repaint()
			return true
		})

		stage.OnPointer(func(ev myui.PointerEvent) {
			bounds := t.canvas.handle.Bounds()
			rect := previewFitRect(myui.Rect{W: bounds.W, H: bounds.H}, int(t.width), int(t.height))
			if rect.W <= 0 || rect.H <= 0 || t.width <= 0 || t.height <= 0 {
				return
			}
			scaleX := float64(rect.W) / t.width
			scaleY := float64(rect.H) / t.height
			toCanvas := func(sx, sy float32) (float64, float64) {
				return float64(sx-rect.X) / scaleX, float64(sy-rect.Y) / scaleY
			}

			switch ev.Kind {
			case myui.PointerPress:
				if ev.Button != 0 {
					return
				}
				t.canvas.handle.Focus()
				// Test selected layer's corner handles first.
				if t.selected >= 0 && t.selected < len(t.layers) && t.layers[t.selected].Visible && !t.layers[t.selected].Locked {
					l := t.layers[t.selected]
					box := myui.Rect{
						X: rect.X + float32(l.X*scaleX),
						Y: rect.Y + float32(l.Y*scaleY),
						W: float32(l.W * scaleX),
						H: float32(l.H * scaleY),
					}
					hit := hitBoxHandles(ev.X, ev.Y, box, 10, true)
					if hit != handleNone {
						t.canvas.drag = hit
						t.canvas.startX, t.canvas.startY = ev.X, ev.Y
						t.canvas.origLayer = l
						t.canvas.handle.Repaint()
						return
					}
				}
				cx, cy := toCanvas(ev.X, ev.Y)
				idx := t.hitTestLayer(cx, cy)
				t.selected = idx
				if idx >= 0 {
					t.canvas.drag = handleMove
					t.canvas.startX, t.canvas.startY = ev.X, ev.Y
					t.canvas.origLayer = t.layers[idx]
				}
				a.syncPanelControls()
				a.bumpPanel()
				t.canvas.handle.Repaint()

			case myui.PointerMove:
				if t.canvas.drag == handleNone || t.selected < 0 || t.selected >= len(t.layers) {
					return
				}
				dx := float64(ev.X-t.canvas.startX) / scaleX
				dy := float64(ev.Y-t.canvas.startY) / scaleY
				orig := t.canvas.origLayer
				l := &t.layers[t.selected]
				const minSize = 16.0
				switch t.canvas.drag {
				case handleMove:
					nx, ny, gx, gy := t.snapMove(orig.X+dx, orig.Y+dy, orig.W, orig.H, 7.0/max(0.01, scaleX))
					l.X, l.Y = math.Round(nx), math.Round(ny)
					t.canvas.snapX, t.canvas.snapY = gx, gy
				case handleSE:
					l.W = math.Round(max(minSize, orig.W+dx))
					l.H = math.Round(max(minSize, orig.H+dy))
				case handleNW:
					nw := max(minSize, orig.W-dx)
					nh := max(minSize, orig.H-dy)
					l.X = math.Round(orig.X + orig.W - nw)
					l.Y = math.Round(orig.Y + orig.H - nh)
					l.W, l.H = math.Round(nw), math.Round(nh)
				case handleNE:
					nh := max(minSize, orig.H-dy)
					l.W = math.Round(max(minSize, orig.W+dx))
					l.Y = math.Round(orig.Y + orig.H - nh)
					l.H = math.Round(nh)
				case handleSW:
					nw := max(minSize, orig.W-dx)
					l.X = math.Round(orig.X + orig.W - nw)
					l.W = math.Round(nw)
					l.H = math.Round(max(minSize, orig.H+dy))
				}
				t.canvas.handle.Repaint()

			case myui.PointerRelease, myui.PointerCancel:
				if t.canvas.drag != handleNone {
					t.canvas.drag = handleNone
					t.canvas.snapX, t.canvas.snapY = nil, nil
					t.recordHistory()
					t.previewKey = ""
					a.syncPanelControls()
					a.bumpPanel()
					t.canvas.handle.Repaint()
				}
			}
		})

		stage.Draw(func(p *myui.Painter, bounds myui.Rect) {
			drawCheckerboard(p, bounds, st.Dark)
			rect := previewFitRect(bounds, int(t.width), int(t.height))
			if rect.W <= 0 || rect.H <= 0 || t.width <= 0 || t.height <= 0 {
				return
			}
			img := t.preview
			if img == nil {
				img = a.Preview()
			}
			if img != nil {
				if bmp := t.canvas.bmp.get(img); bmp != nil {
					bw, bh := bmp.Size()
					p.ImageRegion(bmp, myui.Rect{W: float32(bw), H: float32(bh)}, rect, myui.ImageOptions{})
				}
			} else if st.Dark && len(t.layers) == 0 {
				p.Fill(rect, st.Card, 0)
			} else {
				p.Fill(rect, colorOf(t.bgHex), 0)
			}
			p.Border(rect, st.Divider, 1, 0)

			scaleX := float64(rect.W) / t.width
			scaleY := float64(rect.H) / t.height
			if t.canvas.snapX != nil {
				sx := rect.X + float32(*t.canvas.snapX*scaleX)
				p.Fill(myui.Rect{X: sx, Y: rect.Y, W: 1, H: rect.H}, st.Brand, 0)
			}
			if t.canvas.snapY != nil {
				sy := rect.Y + float32(*t.canvas.snapY*scaleY)
				p.Fill(myui.Rect{X: rect.X, Y: sy, W: rect.W, H: 1}, st.Brand, 0)
			}
			if t.selected >= 0 && t.selected < len(t.layers) && t.layers[t.selected].Visible {
				l := t.layers[t.selected]
				box := myui.Rect{
					X: rect.X + float32(l.X*scaleX),
					Y: rect.Y + float32(l.Y*scaleY),
					W: float32(l.W * scaleX),
					H: float32(l.H * scaleY),
				}
				borderCol := st.Brand
				if l.Locked {
					borderCol = st.Warning
				}
				p.Border(box, borderCol, 1.5, 0)
				if !l.Locked {
					drawCornerHandles(p, box, s.RGB(255, 255, 255), st.Brand, false)
				}
			}
		})
	})
}

func (t *CollageStudioTool) formatLayerTooltip() string {
	if t.selected < 0 || t.selected >= len(t.layers) {
		return ""
	}
	l := t.layers[t.selected]
	return fmt.Sprintf("(%d, %d) %d×%d", int(l.X), int(l.Y), int(l.W), int(l.H))
}
