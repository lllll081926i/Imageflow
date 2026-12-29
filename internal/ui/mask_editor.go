package ui

import (
	"image"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/batch"
	"github.com/lllll081926i/imageflow-go/internal/cutout"
	"github.com/lllll081926i/imageflow-go/internal/icons"
)

type maskImageID struct {
	path           string
	size, modified int64
}

func editID(item batch.Item) maskImageID { return maskImageID{item.Path, item.Size, item.ModTimeNS} }

type maskEditor struct {
	id       maskImageID
	mode     int
	size     float64
	maskOnly bool
	pending  *cutout.Stroke
	edits    map[maskImageID][]cutout.Stroke
	revision uint64
}

func (e *maskEditor) controls(a *App, st style) {
	segmentedOn(&e.mode, []string{"查看", "保留", "擦除"}, func(mode int) {
		e.pending = nil
		a.previewView.showOriginal = false
		a.previewView.splitMode = mode == 0
		a.syncPreview()
	})
	myui.Show(func() bool { _ = a.panelRev(); return e.mode != 0 }, func() {
		sliderRow("笔刷直径", &e.size, 1, 20, 1, "%.0f%%")
		myui.Text("在原始画幅修整，导出时应用换底与造型").Style(s.FontSize(11), s.TextColor(st.TextSub))
	})
	myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		compactGhostButton(st, "撤销一笔", icons.RotateCcw(), func() {
			if lines := e.edits[e.id]; len(lines) > 0 {
				e.edits[e.id] = lines[: len(lines)-1 : len(lines)-1]
				e.revision++
				a.bumpPanel()
			}
		}).Disabled(func() bool { _ = a.panelRev(); _ = a.previewPathSig.Get(); return len(e.edits[e.id]) == 0 })
		myui.Spacer().Style(s.Grow(1))
		myui.Dynamic(func() {
			_ = a.panelRev()
			previewToolChip(st, "蒙版", icons.Eye(), e.maskOnly, "查看黑白蒙版，仅影响预览", func() {
				e.maskOnly = !e.maskOnly
				a.bumpPanel()
			})
		})
	})
}

func alphaView(img image.Image) image.Image {
	b := img.Bounds()
	out := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := range b.Dy() {
		for x := range b.Dx() {
			_, _, _, alpha := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			out.Pix[y*out.Stride+x] = byte(alpha >> 8)
		}
	}
	return out
}

// 拖动中只画笔迹，松开后再用原图重算后处理。已提交的笔迹只读，导出可安全复用。
func (e *maskEditor) pointer(a *App, ev myui.PointerEvent, r, region myui.Rect) bool {
	if e.mode == 0 || r.W <= 0 || r.H <= 0 {
		return false
	}
	if ev.Kind == myui.PointerPress {
		if ev.Button != 0 || ev.X < r.X || ev.X > r.X+r.W || ev.Y < r.Y || ev.Y > r.Y+r.H {
			return false
		}
		e.pending = &cutout.Stroke{Erase: e.mode == 2, Radius: e.size / 200}
	}
	if e.pending == nil {
		return false
	}
	switch ev.Kind {
	case myui.PointerPress, myui.PointerMove, myui.PointerRelease:
		x := min(1, max(0, (ev.X-r.X)/r.W))
		y := min(1, max(0, (ev.Y-r.Y)/r.H))
		pt := cutout.Point{X: float64(region.X + x*region.W), Y: float64(region.Y + y*region.H)}
		pts := e.pending.Points
		if len(pts) == 0 || pts[len(pts)-1] != pt {
			e.pending.Points = append(pts, pt)
		}
		if ev.Kind == myui.PointerRelease {
			if e.edits == nil {
				e.edits = make(map[maskImageID][]cutout.Stroke)
			}
			e.edits[e.id] = append(e.edits[e.id], *e.pending)
			e.pending = nil
			e.revision++
			a.bumpPanel()
		}
	case myui.PointerCancel:
		e.pending = nil
	}
	return true
}

func (e *maskEditor) draw(p *myui.Painter, r, region myui.Rect) {
	if e.pending == nil || region.W <= 0 {
		return
	}
	ink := s.RGBA(14, 179, 128, .7)
	if e.pending.Erase {
		ink = s.RGBA(247, 75, 83, .7)
	}
	radius := max(.5, float32(e.pending.Radius)*min(r.W, r.H)/region.W)
	p.Clip(r, 0, func() {
		var path myui.Path
		for i, pt := range e.pending.Points {
			x := r.X + (float32(pt.X)-region.X)*r.W/region.W
			y := r.Y + (float32(pt.Y)-region.Y)*r.H/region.H
			if i == 0 {
				path.MoveTo(x, y)
				if len(e.pending.Points) == 1 {
					p.Fill(myui.Rect{X: x - radius, Y: y - radius, W: 2 * radius, H: 2 * radius}, ink, radius)
				}
			} else {
				path.LineTo(x, y)
			}
		}
		if len(e.pending.Points) > 1 {
			p.StrokePath(&path, 2*radius, ink)
		}
	})
}
