package ui

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/engine"
)

func (t *PDFTool) pagePreview(a *App, st style) {
	t.ensure()
	size := myui.Current().Size()
	height := myui.AnimateTo(func() float32 {
		h := size.Get().Height
		if a.expandedPreview.Get() {
			return min(h*.64, h-270)
		}
		return min(370, h*.39)
	}, myui.Animation{Duration: 200 * time.Millisecond, Ease: myui.EaseInOut})
	myui.Column().Style(s.Width(s.Fill), s.Height(height.Get), s.Padding(4, 16), s.Gap(6)).Children(func() {
		myui.Dynamic(func() {
			_ = a.panelRev()
			_ = a.itemsRevSig.Get()
			_ = a.previewRevSig.Get()
			items := a.Session.Snapshot()
			if len(items) == 0 {
				return
			}
			index := 0
			path := a.selectedPreviewPath()
			for i, it := range items {
				if it.Path == path {
					index = i
					break
				}
			}
			req := engine.PDFRequest{Layout: t.layout, CustomRows: int(t.rows), CustomCols: int(t.cols), PageSize: t.pageSize, Margin: t.margin, Landscape: t.orientation == 1, FitMode: t.fitMode}
			layout := engine.PDFPageLayout(req, items[index].Width, items[index].Height)
			count := layout.Rows * layout.Cols
			first := index / count * count
			last := min(first+count, len(items))
			myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				myui.Textf("第 %d / %d 页", index/count+1, (len(items)+count-1)/count).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(st.Text))
				myui.Text(fmt.Sprintf("%d × %d", layout.Rows, layout.Cols)).Style(s.FontSize(11), s.TextColor(st.TextSub))
				myui.Spacer().Style(s.Grow(1))
				myui.DynamicOn(a.expandedPreview.Get, func(expanded bool) {
					caption := "展开"
					if expanded {
						caption = "收起"
					}
					compactGhostButton(st, caption, nil, func() { a.expandedPreview.Set(!expanded) })
				})
				compactGhostButton(st, "上一页", nil, func() {
					if first > 0 {
						a.selectPreview(items[first-count].Path)
					}
				}).Disabled(first == 0)
				compactGhostButton(st, "下一页", nil, func() {
					if last < len(items) {
						a.selectPreview(items[last].Path)
					}
				}).Disabled(last == len(items))
			})
			bitmaps := make([]*myui.Bitmap, last-first)
			for i := first; i < last; i++ {
				bitmaps[i-first] = a.fileThumbs.bitmap(&items[i])
			}
			var area myui.Element
			area = myui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Radius(st.RadiusPanel), s.Background(st.Recessed), s.Overflow(s.Clip), s.Cursor(s.CursorPointer)).Label("PDF 拼版预览")
			area.OnPointer(func(e myui.PointerEvent) {
				if e.Kind != myui.PointerPress || e.Button != 0 {
					return
				}
				r := area.Bounds()
				r.X, r.Y = 0, 0
				page, scale := pdfPreviewPage(layout, r)
				if scale <= 0 {
					return
				}
				for i := first; i < last; i++ {
					box, _ := layout.Placement(i, items[i].Width, items[i].Height)
					x, y := float64((e.X-page.X)/scale), float64((e.Y-page.Y)/scale)
					if x >= box.X && x < box.X+box.W && y >= box.Y && y < box.Y+box.H {
						if i != index {
							a.selectPreview(items[i].Path)
						}
						return
					}
				}
			})
			area.Draw(func(p *myui.Painter, r myui.Rect) {
				page, scale := pdfPreviewPage(layout, r)
				if scale <= 0 {
					return
				}
				x, y := page.X, page.Y
				p.Shadow(page, 1, 0, 2, 5, 0, st.CardShadow)
				p.Fill(page, s.RGB(255, 255, 255), 1)
				toRect := func(b engine.PDFBox) myui.Rect {
					return myui.Rect{X: x + float32(b.X)*scale, Y: y + float32(b.Y)*scale, W: float32(b.W) * scale, H: float32(b.H) * scale}
				}
				for i := first; i < last; i++ {
					it := items[i]
					box, draw := layout.Placement(i, it.Width, it.Height)
					bmp := bitmaps[i-first]
					if bmp == nil {
						p.Fill(toRect(box), st.Divider, 0)
						continue
					}
					bw, bh := bmp.Size()
					p.Clip(toRect(box), 0, func() {
						p.ImageRegion(bmp, myui.Rect{W: float32(bw), H: float32(bh)}, toRect(draw), myui.ImageOptions{})
					})
					if i == index && last-first > 1 {
						p.Border(toRect(box), st.Brand, 1.5, 1)
					}
				}
			})
		})
	})
}

func pdfPreviewPage(layout engine.PDFLayout, r myui.Rect) (myui.Rect, float32) {
	scale := min((r.W-20)/float32(layout.Width), (r.H-16)/float32(layout.Height))
	w, h := float32(layout.Width)*scale, float32(layout.Height)*scale
	return myui.Rect{X: r.X + (r.W-w)/2, Y: r.Y + (r.H-h)/2, W: w, H: h}, scale
}
