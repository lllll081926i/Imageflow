package ui

import (
	"fmt"
	"image"
	"os"
	"strings"

	"github.com/egoist/mygo"
	mygostyle "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"

	"github.com/lllll081926i/imageflow-go/internal/batch"
	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/engine"
	"github.com/lllll081926i/imageflow-go/internal/paths"
	"github.com/lllll081926i/imageflow-go/internal/settings"
)

const fileThumbnailLimit = 128

type fileThumbnail struct {
	path   string
	data   string
	bitmap *myui.Bitmap
	stamp  uint64
}

type fileThumbnailCache struct {
	slots []fileThumbnail
	index map[string]int
	clock uint64
}

func (cache *fileThumbnailCache) bitmap(item *batch.Item) *myui.Bitmap {
	if item.Thumb == "" {
		return nil
	}
	cache.clock++
	if slot, found := cache.index[item.Path]; found && cache.slots[slot].data == item.Thumb {
		cache.slots[slot].stamp = cache.clock
		return cache.slots[slot].bitmap
	}
	bitmap, _ := myui.DecodeBitmap([]byte(item.Thumb))
	if cache.index == nil {
		cache.index = make(map[string]int, fileThumbnailLimit)
	}
	if slot, found := cache.index[item.Path]; found {
		cache.slots[slot] = fileThumbnail{path: item.Path, data: item.Thumb, bitmap: bitmap, stamp: cache.clock}
		return bitmap
	}
	if len(cache.slots) < fileThumbnailLimit {
		slot := len(cache.slots)
		cache.slots = append(cache.slots, fileThumbnail{path: item.Path, data: item.Thumb, bitmap: bitmap, stamp: cache.clock})
		cache.index[item.Path] = slot
		return bitmap
	}
	// Evict least-recently-used slot so fast scrolling does not thrash visible items.
	victim := 0
	oldest := cache.slots[0].stamp
	for i := 1; i < len(cache.slots); i++ {
		if cache.slots[i].stamp < oldest {
			oldest = cache.slots[i].stamp
			victim = i
		}
	}
	delete(cache.index, cache.slots[victim].path)
	cache.slots[victim] = fileThumbnail{path: item.Path, data: item.Thumb, bitmap: bitmap, stamp: cache.clock}
	cache.index[item.Path] = victim
	return bitmap
}

func (a *App) visibleInputRows() []batch.Item {
	items := a.Session.Snapshot()
	tool := a.ActiveTool()
	a.mu.Lock()
	owned := tool != nil && a.rowResultTool == tool.ID()
	a.mu.Unlock()
	if !owned {
		for index := range items {
			items[index].Status, items[index].Message, items[index].Output = "", "", ""
		}
	}
	return items
}

// fileRow draws one input row: thumbnail, name, format badge and size, status.
// Hover swaps the hairline for a tinted selection so the row reads as a dense
// list item, and the status column expands naturally so size deltas stay intact.
func (a *App) fileRow(st style, item *batch.Item, r myui.ListRow) {
	selectedColor := func() mygostyle.Color {
		if r.Selected() {
			return st.BrandSoft
		}
		return st.Card
	}
	borderColor := func() mygostyle.Color {
		if r.Selected() {
			return st.Brand
		}
		return st.DividerTop
	}
	row := myui.Row().Style(
		mygostyle.Width(mygostyle.Fill),
		mygostyle.Height(mygostyle.Fill),
		mygostyle.Gap(8),
		mygostyle.Padding(4, 8, 4, 6),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Radius(st.RadiusPill),
		mygostyle.Cursor(mygostyle.CursorPointer),
		mygostyle.BorderWidth(1),
		mygostyle.Background(selectedColor),
		mygostyle.BorderColor(borderColor),
		mygostyle.Dynamic(func() mygostyle.Attr {
			if r.Selected() {
				return mygostyle.Attr{}
			}
			return mygostyle.Hover(mygostyle.Background(st.CardHover), mygostyle.BorderColor(st.Divider))
		}),
		motionAttr(springTapAttr),
		motionPressedScale(0.99),
	).Label("预览 " + item.Name).
		OnClick(func() { a.selectBrowserPreview(item.Path) })
	row.Children(func() {
		a.thumbBox(st, item)
		myui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(1)).Children(func() {
			myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinWidth(0), mygostyle.Gap(5), mygostyle.Align(mygostyle.Center)).Children(func() {
				myui.Text(item.Name).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.FontSize(12.5), mygostyle.FontWeight(500), mygostyle.TextColor(st.Text), mygostyle.SingleLine(true)).Tooltip(item.Path).TooltipFollowsPointer()
				if item.Format != "" {
					myui.Row().Style(mygostyle.NoShrink(true), mygostyle.Padding(1, 4, 1, 4), mygostyle.Radius(4), mygostyle.Background(st.Recessed)).Children(func() {
						myui.Text(item.Format).Style(mygostyle.FontSize(9), mygostyle.FontWeight(600), mygostyle.TextColor(st.TextDim), mygostyle.NoWrap(true))
					})
				}
			})
			meta := fmt.Sprintf("%d × %d", item.Width, item.Height)
			if item.Size > 0 {
				meta += " · " + humanSize(item.Size)
			}
			myui.Text(meta).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(st.TextDim), mygostyle.SingleLine(true))
		})
		if item.Status != "" {
			tint := statusColor(item.Status, st)
			myui.Column().Style(
				mygostyle.NoShrink(true),
				mygostyle.MaxWidth(240),
				mygostyle.Overflow(mygostyle.Clip),
				mygostyle.Gap(2),
				mygostyle.Align(mygostyle.End),
			).Children(func() {
				statusPillCompact(statusLabel(item.Status), tint)
				if item.Message != "" {
					myui.Text(rowMessage(item)).Style(
						mygostyle.FontSize(10.5),
						mygostyle.FontWeight(500),
						mygostyle.TextColor(tint),
						mygostyle.SingleLine(true),
						mygostyle.NoWrap(true),
					).Tooltip(item.Message).TooltipFollowsPointer()
				}
			})
		}
		a.fileRemoveActionSize(st, item, 24, 13)
	})
}

func (a *App) selectBrowserPreview(path string) {
	a.selectPreview(path)
	a.previewMu.Lock()
	a.previewFocusPending = false
	a.previewMu.Unlock()
}

// browserInputRows returns the rows shown in the file browser after applying the
// queue status filter (0 全部, 1 失败/取消, 2 已完成/跳过, 3 未处理). Batch runs
// still operate on the full session, not just the filtered view.
func (a *App) browserInputRows() []batch.Item {
	items := a.visibleInputRows()
	filter := 0
	if a.fileFilterSig != nil {
		filter = a.fileFilterSig.Peek()
	} else {
		filter = a.fileFilter
	}
	if filter == 0 {
		return items
	}
	out := make([]batch.Item, 0, len(items))
	for _, item := range items {
		if matchesFilter(item, filter) {
			out = append(out, item)
		}
	}
	return out
}

func (a *App) failedInputCount() int {
	count := 0
	for _, item := range a.visibleInputRows() {
		if item.Status == "failed" || item.Status == "cancelled" {
			count++
		}
	}
	return count
}

// retryFailed starts the current tool again, restricted to failed/cancelled rows.
func (a *App) retryFailed() {
	if a.IsRunning() || a.IsImporting() {
		return
	}
	tool := a.ActiveTool()
	if tool == nil || !toolSupportsSingleExport(tool) {
		a.SetStatus("当前工具不支持仅重试失败项")
		return
	}
	if a.failedInputCount() == 0 {
		a.SetStatus("没有需要重试的失败项")
		return
	}
	a.mu.Lock()
	a.singleItemPath = ""
	a.retryFailedOnly = true
	a.mu.Unlock()
	a.Start()
}

func (a *App) fileBrowser(st style, _ []batch.Item) {
	a.ensureSignals()
	holder := myui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.Overflow(mygostyle.Clip))
	holder.Children(func() {
		myui.DynamicOn(a.fileLayoutSig.Get, func(layout int) {
			a.fileBrowserGrid(st, layout)
		})
	})
}

func (a *App) fileBrowserGrid(st style, layout int) {
	width, height, gap := float32(100000), float32(46), float32(4)
	if layout == 1 {
		width, height, gap = 116, 114, 5
	} else if layout == 2 {
		width, height, gap = 166, 42, 4
	}
	rowsSource := func() []batch.Item {
		_ = a.itemsRevSig.Get()
		_ = a.activeSig.Get()
		_ = a.fileFilterSig.Get()
		return a.browserInputRows()
	}
	grid := myui.GridView(
		rowsSource,
		func(item batch.Item) string { return item.Path },
		func(item batch.Item, r myui.ListRow) {
			r.Element().Style(
				mygostyle.Padding(0),
				mygostyle.Radius(st.RadiusPill),
				mygostyle.Background(mygostyle.RGBA(0, 0, 0, 0)),
			)
			rowItem := item
			if layout == 0 {
				a.fileRow(st, &rowItem, r)
				return
			}
			a.fileTile(st, layout, &rowItem, r)
		},
	).CellSize(width, height).
		Select(a.previewPathSig).
		ItemLabel(func(item batch.Item) string { return item.Name }).
		Reorder(func(moving []int, to int) {
			if !a.IsRunning() && !a.IsImporting() && a.fileFilter == 0 {
				a.reorderInputs(a.visibleInputRows(), moving, to)
			}
		}).
		Style(
			mygostyle.Width(mygostyle.Fill),
			mygostyle.Grow(1),
			mygostyle.MinHeight(0),
			mygostyle.Padding(0),
			mygostyle.Gap(gap),
			mygostyle.Overflow(mygostyle.Clip),
		).
		Label("图片列表")
	grid.Element.OnShortcut(0, myui.KeyDelete, func() {
		if !a.IsRunning() && !a.IsImporting() {
			a.removeByPath(a.selectedPreviewPath())
		}
	})
	myui.Watch(func() string { return a.previewPathSig.Get() }, func(path, prev string) {
		if path != "" && path != prev && path != a.selectedPreviewPath() {
			a.selectBrowserPreview(path)
		}
	})
	myui.Watch(func() uint64 { return a.previewRevSig.Get() }, func(_, _ uint64) {
		selected := a.selectedPreviewPath()
		if selected == "" {
			return
		}
		a.previewMu.Lock()
		reveal := a.previewRevealPath == selected
		if reveal {
			a.previewRevealPath = ""
		}
		a.previewMu.Unlock()
		if reveal {
			rows := a.browserInputRows()
			for i, row := range rows {
				if row.Path == selected {
					grid.ScrollTo(i, mygostyle.Center)
					break
				}
			}
		}
	})
}

func (a *App) fileTile(st style, layout int, item *batch.Item, r myui.ListRow) {
	selectedColor := func() mygostyle.Color {
		if r.Selected() {
			return st.BrandSoft
		}
		return st.Card
	}
	borderColor := func() mygostyle.Color {
		if r.Selected() {
			return st.Brand
		}
		return st.DividerTop
	}
	baseAttrs := []mygostyle.Attr{
		mygostyle.Width(mygostyle.Fill),
		mygostyle.Height(mygostyle.Fill),
		mygostyle.MinWidth(0),
		mygostyle.Overflow(mygostyle.Clip),
		mygostyle.Radius(st.RadiusPill),
		mygostyle.BorderWidth(1),
		mygostyle.Background(selectedColor),
		mygostyle.BorderColor(borderColor),
		mygostyle.Dynamic(func() mygostyle.Attr {
			if r.Selected() {
				return mygostyle.Attr{}
			}
			return mygostyle.Hover(mygostyle.Background(st.CardHover), mygostyle.BorderColor(st.Divider))
		}),
		mygostyle.Cursor(mygostyle.CursorPointer),
		motionAttr(springTapAttr),
		motionPressedScale(0.985),
	}
	if layout == 2 {
		tile := myui.Row().Style(append(baseAttrs, mygostyle.Padding(3, 5, 3, 4), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center))...).
			Label("预览 " + item.Name).Tooltip(item.Path).TooltipFollowsPointer().
			OnClick(func() { a.selectBrowserPreview(item.Path) })
		tile.Children(func() {
			a.thumbBoxSize(st, item, 32)
			myui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Overflow(mygostyle.Clip), mygostyle.Gap(1)).Children(func() {
				myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinWidth(0), mygostyle.Gap(3), mygostyle.Align(mygostyle.Center)).Children(func() {
					myui.Text(item.Name).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.FontSize(11), mygostyle.FontWeight(500), mygostyle.SingleLine(true), mygostyle.TextColor(st.Text))
					a.fileRemoveActionSize(st, item, 18, 11)
				})
				a.fileTileSubtitle(st, item)
			})
		})
		return
	}

	tile := myui.Column().Style(append(baseAttrs, mygostyle.Padding(4), mygostyle.Gap(3))...).
		Label("预览 " + item.Name).Tooltip(item.Path).TooltipFollowsPointer().
		OnClick(func() { a.selectBrowserPreview(item.Path) })
	tile.Children(func() {
		myui.Box().Style(
			mygostyle.Width(mygostyle.Fill),
			mygostyle.Grow(1),
			mygostyle.MinHeight(0),
			mygostyle.Radius(5),
			mygostyle.Background(st.Recessed),
			mygostyle.Overflow(mygostyle.Clip),
		).Children(func() {
			if bitmap := a.fileThumbs.bitmap(item); bitmap != nil {
				myui.Image(bitmap).Fit(myui.Contain).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill))
			} else {
				myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
					icons.View(icons.FileImage()).Style(mygostyle.Width(17), mygostyle.Height(17), mygostyle.TextColor(st.TextDim))
				})
			}
		})
		myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinWidth(0), mygostyle.Overflow(mygostyle.Clip), mygostyle.Gap(1)).Children(func() {
			myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinWidth(0), mygostyle.Gap(3), mygostyle.Align(mygostyle.Center)).Children(func() {
				myui.Text(item.Name).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.FontSize(10.5), mygostyle.FontWeight(500), mygostyle.SingleLine(true), mygostyle.TextColor(st.Text))
				a.fileRemoveActionSize(st, item, 20, 12)
			})
			a.fileTileSubtitle(st, item)
		})
	})
}

func (a *App) fileTileSubtitle(st style, item *batch.Item) {
	if item.Status != "" {
		text := rowMessage(item)
		if text == "" {
			text = statusLabel(item.Status)
		}
		myui.Text(text).Style(
			mygostyle.Width(mygostyle.Fill),
			mygostyle.FontSize(9.5),
			mygostyle.FontWeight(500),
			mygostyle.TextColor(statusColor(item.Status, st)),
			mygostyle.SingleLine(true),
		).Tooltip(statusTooltip(item))
		return
	}
	if item.Size > 0 {
		myui.Text(humanSize(item.Size)).Style(
			mygostyle.Width(mygostyle.Fill),
			mygostyle.FontSize(9.5),
			mygostyle.TextColor(st.TextDim),
			mygostyle.SingleLine(true),
		)
	}
}

func rowMessage(item *batch.Item) string {
	if item.Status == "failed" {
		msg := strings.ToLower(item.Message)
		for _, token := range []string{"cannot find the file", "cannot find the path", "no such file", "找不到指定的文件", "找不到指定的路径"} {
			if strings.Contains(msg, token) {
				return "找不到文件，请检查路径后重试"
			}
		}
		if strings.Contains(msg, "access is denied") || strings.Contains(msg, "permission denied") {
			return "无法访问文件，请检查读写权限"
		}
	}
	return item.Message
}

func statusTooltip(item *batch.Item) string {
	label := statusLabel(item.Status)
	if item.Message == "" {
		return label
	}
	if label == "" {
		return item.Message
	}
	return label + " · " + item.Message
}

func (a *App) thumbBox(st style, item *batch.Item) {
	a.thumbBoxSize(st, item, 36)
}

func (a *App) thumbBoxSize(st style, item *batch.Item, size float32) {
	box := myui.Row().Style(
		mygostyle.Width(size),
		mygostyle.Height(size),
		mygostyle.NoShrink(true),
		mygostyle.Radius(5),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Justify(mygostyle.Center),
		mygostyle.Background(st.Recessed),
		mygostyle.Overflow(mygostyle.Clip),
	)
	box.Children(func() {
		if bitmap := a.fileThumbs.bitmap(item); bitmap != nil {
			myui.Image(bitmap).Fit(myui.Contain).Style(mygostyle.Width(size), mygostyle.Height(size))
			return
		}
		icons.View(icons.FileImage()).Style(mygostyle.Width(size*0.36), mygostyle.Height(size*0.36), mygostyle.TextColor(st.TextDim))
	})
}

func (a *App) fileRemoveAction(st style, item *batch.Item) {
	a.fileRemoveActionSize(st, item, 24, 13)
}

func (a *App) fileRemoveActionSize(st style, item *batch.Item, boxSize, iconSize float32) {
	myui.ButtonBase().Style(
		mygostyle.Width(boxSize),
		mygostyle.Height(boxSize),
		mygostyle.NoShrink(true),
		mygostyle.Radius(5),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Justify(mygostyle.Center),
		mygostyle.Cursor(mygostyle.CursorPointer),
		mygostyle.TextColor(st.TextDim),
		mygostyle.Hover(
			mygostyle.Background(mygostyle.RGBA(st.Danger.R, st.Danger.G, st.Danger.B, 0.12)),
			mygostyle.TextColor(st.Danger),
		),
		mygostyle.Disabled(
			mygostyle.Cursor(mygostyle.CursorDefault),
			mygostyle.Opacity(0.45),
		),
		motionPressedScale(0.90),
		motionAttr(springTapAttr),
	).Label("移除 " + item.Name).
		Tooltip("从列表移除，不删除文件").
		Disabled(func() bool { return a.runningSig.Get() || a.importingSig.Get() }).
		OnClick(func() { a.removeByPath(item.Path) }).
		Children(func() {
			icons.View(icons.X()).Style(mygostyle.Width(iconSize), mygostyle.Height(iconSize))
		})
}

func (a *App) reorderInputs(items []batch.Item, moving []int, to int) {
	if a.IsRunning() || a.IsImporting() || to < 0 || to > len(items) || len(moving) == 0 {
		return
	}
	chosen := make(map[int]bool, len(moving))
	for _, index := range moving {
		if index < 0 || index >= len(items) {
			return
		}
		chosen[index] = true
	}
	order := make([]string, 0, len(items))
	for index := 0; index <= len(items); index++ {
		if index == to {
			for source, item := range items {
				if chosen[source] {
					order = append(order, item.Path)
				}
			}
		}
		if index < len(items) && !chosen[index] {
			order = append(order, items[index].Path)
		}
	}
	if a.Session.ReorderFiles(order) {
		a.SetStatus("图片顺序已更新")
		a.syncItems()
		a.Invalidate()
	}
}

func humanSize(bytes int64) string {
	return engine.FormatBytes(bytes)
}

func statusLabel(status string) string {
	switch status {
	case "ok":
		return "已完成"
	case "failed":
		return "失败"
	case "skipped":
		return "已跳过"
	case "cancelled":
		return "已取消"
	}
	return ""
}

func statusColor(status string, st style) mygostyle.Color {
	switch status {
	case "ok":
		return st.Success
	case "failed":
		return st.Danger
	case "cancelled":
		return st.Warning
	}
	return st.TextDim
}

func truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max-1]) + "…"
}

func (a *App) removeByPath(path string) {
	removed := a.Session.RemovePath(path)
	if removed >= 0 && a.selectedPreviewPath() == path {
		rows := a.Session.Snapshot()
		if len(rows) == 0 {
			a.SetPreview(nil)
		} else {
			a.selectPreview(rows[min(removed, len(rows)-1)].Path)
		}
	}
	a.syncItems()
	a.syncPreview()
	a.Invalidate()
}

func (a *App) clearInputs() {
	if a.IsRunning() {
		return
	}
	a.CancelImport()
	a.fileFilter = 0
	a.ensureSignals()
	a.fileFilterSig.Set(0)
	a.Session.Clear()
	a.fileThumbs = fileThumbnailCache{}
	a.SetPreview(nil)
	a.SetStatus("已清空")
	a.syncItems()
	a.syncPreview()
	a.Invalidate()
}

// AddPaths expands dropped or picked paths into the session.
func (a *App) AddPaths(raw []string) int {
	if a.cacheCleaning.Load() {
		a.SetStatus("正在清理缓存，请稍后添加图片")
		return 0
	}
	if a.Window != nil {
		a.ImportPaths(raw)
		return 0
	}
	expanded := paths.Expand(raw)
	for _, dir := range expanded.InputDirs {
		a.rememberInputDir(dir)
	}
	if len(expanded.Files) == 0 {
		a.SetStatus("没有找到可处理的图片")
		a.Invalidate()
		return 0
	}
	added := a.Session.Add(expanded.Files)
	// The rows are read through a snapshot: a drop or a dialog callback calls this
	// from a worker goroutine while the view thread is snapshotting the same
	// session, and ranging over Session.Items directly raced with both.
	rows := a.Session.Snapshot()
	a.loadMetaRows(rows)
	if added > 0 {
		a.SetStatus(fmt.Sprintf("已添加 %d 张", added))
	} else {
		a.SetStatus("这些文件已经在列表里")
	}
	if len(rows) > 0 && a.Preview() == nil {
		a.loadPreview(rows[0].Path)
	}
	a.syncItems()
	a.syncPreview()
	a.Invalidate()
	return added
}

// loadMetaRows probes the rows that still have no thumbnail. It takes a snapshot
// index map, because Add may have appended rows since the caller started.
func (a *App) loadMetaRows(rows []batch.Item) {
	for i := range rows {
		if rows[i].Thumb != "" && rows[i].Width > 0 {
			continue
		}
		a.loadMeta(i, rows[i].Path)
	}
}

// rememberInputDir pushes a dropped folder into the recent list the settings
// page summarises, capped and de-duplicated by the settings package. Only the
// shared Session copy is written here: a drop can arrive on a window callback,
// and the editable settings belong to the UI thread.
func (a *App) rememberInputDir(dir string) {
	if dir == "" {
		return
	}
	if err := a.Session.UpdateSettings(func(s *settings.Settings) { s.RecentInputDirs = settings.PushRecent(s.RecentInputDirs, dir) }); err != nil {
		a.SetStatus("保存输入历史失败：" + err.Error())
	}
}

// loadPreview decodes one file so the preview box has something to show before
// the first run.
func (a *App) loadPreview(path string) {
	version := a.beginPreview(path)
	opened, err := codec.OpenSRGB(path)
	var img image.Image
	if err == nil {
		img = opened.Image
	}
	a.finishPreview(version, img, err)
}

// loadMeta probes one file for its dimensions, format and thumbnail.
func (a *App) loadMeta(index int, path string) {
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	width, height, format, err := codec.Probe(path)
	if err != nil {
		return
	}
	thumb := ""
	if info, terr := a.Thumbs.Get(path, info.ModTime().UnixNano(), info.Size()); terr == nil {
		thumb = string(info.Data)
	}
	a.Session.SetMeta(index, width, height, format, thumb)
}

func (a *App) pickFiles() {
	if a.Window == nil {
		return
	}
	go func() {
		chosen, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   a.Window,
			Title:    "选择图片",
			Multiple: true,
			Filters: []mygo.FileFilter{{
				Name:       "图片",
				Extensions: paths.ImageExtensions,
				MIMETypes:  []string{"image/*"},
			}},
		})
		if err != nil || len(chosen) == 0 {
			return
		}
		a.AddPaths(chosen)
	}()
}

func (a *App) pickDirectory() {
	if a.Window == nil {
		return
	}
	go func() {
		chosen, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    a.Window,
			Title:     "选择文件夹",
			Directory: true,
		})
		if err != nil || len(chosen) == 0 {
			return
		}
		a.AddPaths(chosen)
	}()
}

// pickOutputDirectory lets the user override the default output folder.
func (a *App) pickOutputDirectory() {
	if a.Window == nil {
		return
	}
	go func() {
		chosen, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    a.Window,
			Title:     "选择输出文件夹",
			Directory: true,
		})
		if err != nil || len(chosen) == 0 {
			return
		}
		// Session.Settings is written under its lock by SetSettings; a plain
		// struct copy here raced with it. SettingsSnapshot is the locked copy.
		if serr := a.Session.UpdateSettings(func(next *settings.Settings) {
			next.DefaultOutputDir = chosen[0]
			next.RecentOutputDirs = settings.PushRecent(next.RecentOutputDirs, chosen[0])
		}); serr != nil {
			a.post(func() {
				a.SetStatus("保存输出目录失败：" + serr.Error())
				a.Invalidate()
			})
			return
		}
		// Session.Settings is the shared copy; the editable one follows on the UI
		// thread via applyPendingSettings.
		a.post(func() {
			a.SetStatus("输出目录已更新")
			a.applyPendingSettings()
			a.Invalidate()
		})
	}()
}

// clearRunIntent drops one-shot Start options when a run cannot be claimed, so
// a blocked retry or single-export never leaks into the next ordinary run.
func (a *App) clearRunIntent() {
	a.mu.Lock()
	a.singleItemPath = ""
	a.retryFailedOnly = false
	a.filteredOnly = false
	a.mu.Unlock()
}

// Start runs the active tool over every row.
func (a *App) Start() {
	if a.cacheCleaning.Load() {
		a.clearRunIntent()
		a.SetStatus("正在清理缓存，请稍后开始处理")
		return
	}
	if a.IsImporting() {
		a.clearRunIntent()
		a.SetStatus("正在导入图片，请等待导入完成")
		return
	}
	tool := a.ActiveTool()
	if tool == nil {
		a.clearRunIntent()
		return
	}
	if a.Session.Len() == 0 && !toolRunsWithoutList(tool) {
		a.clearRunIntent()
		a.SetStatus("先添加图片")
		return
	}
	// Claim the run atomically. Start is public and can also be reached from a
	// second-instance callback or a test; a second start would replace the
	// session's cancel token and let an older batch's completion overwrite the
	// new one's status and Running flag.
	a.mu.Lock()
	if a.Running {
		a.mu.Unlock()
		a.clearRunIntent()
		return
	}
	a.Running = true
	delete(a.canvasOutputs, tool.ID())
	a.mu.Unlock()
	a.post(func() {
		if a.runningSig != nil && !a.runningSig.Peek() {
			a.runningSig.Set(true)
		}
	})
	a.SetProgress(0, "准备中")
	tool.Run(a)
	a.clearRunIntent()
}

// StartSingle executes the active per-file tool only for the currently previewed item.
func (a *App) StartSingle() {
	path := a.selectedPreviewPath()
	if path == "" || !toolSupportsSingleExport(a.ActiveTool()) {
		a.SetStatus("请先选择要导出的图片")
		return
	}
	a.mu.Lock()
	a.retryFailedOnly = false
	a.singleItemPath = path
	a.mu.Unlock()
	a.Start()
}

func toolSupportsSingleExport(tool Tool) bool {
	if tool == nil {
		return false
	}
	switch tool.ID() {
	case ToolConvert, ToolResize, ToolCrop, ToolCompress, ToolEdit, ToolWatermark,
		ToolScreenshot, ToolGrade, ToolFilter, ToolPixel, ToolEmote, ToolCutout,
		ToolMetadata, ToolPipeline, ToolGrid, ToolLayoutPage, ToolPalette, ToolIcon, ToolAnnotate:
		return true
	}
	return false
}

func toolRunsWithoutList(tool Tool) bool {
	if tool == nil {
		return false
	}
	if pdf, ok := tool.(*PDFTool); ok && pdf.mode == 1 {
		return true
	}
	return tool.ID() == ToolCompare || tool.ID() == ToolAnalysis || tool.ID() == ToolStudio || tool.ID() == ToolRichText
}

// Cancel asks the running batch to stop taking new items.
func (a *App) Cancel() {
	a.CancelImport()
	a.Session.Mu.Lock()
	cancel := a.Session.Cancel
	a.Session.Mu.Unlock()
	if cancel != nil {
		cancel.Cancel()
		a.SetStatus("正在取消…")
	}
}

func failedRow(item batch.Item) bool { return item.Status == "failed" || item.Status == "cancelled" }
func matchesFilter(item batch.Item, filter int) bool {
	switch filter {
	case 1:
		return failedRow(item)
	case 2:
		return item.Status == "ok" || item.Status == "skipped"
	case 3:
		return item.Status == ""
	case 4:
		return item.Status == "ok" && strings.HasPrefix(item.Message, "未达到体积上限")
	}
	return true
}
func (a *App) startFiltered() {
	if a.fileFilter == 0 || !toolSupportsSingleExport(a.ActiveTool()) || a.IsRunning() || a.IsImporting() {
		return
	}
	a.mu.Lock()
	a.filteredOnly = true
	a.mu.Unlock()
	a.Start()
}
