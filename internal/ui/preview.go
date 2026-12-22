package ui

import (
	"image"

	"github.com/disintegration/imaging"

	"github.com/lllll081926i/imageflow-go/internal/batch"
	"github.com/lllll081926i/imageflow-go/internal/codec"
)

// maxPreviewEdge 限制 UI 预览与实时工作台源图的最长边，避免 24–64MP 原图常驻数百 MB 并拖慢滑块预览。
// 正式导出仍直接读取磁盘原图，不影响输出分辨率与画质。
const maxPreviewEdge = 1600

func fitForPreview(img image.Image) image.Image {
	if img == nil {
		return nil
	}
	b := img.Bounds()
	if b.Dx() <= maxPreviewEdge && b.Dy() <= maxPreviewEdge {
		return img
	}
	return imaging.Fit(img, maxPreviewEdge, maxPreviewEdge, imaging.Linear)
}

func (a *App) selectedPreviewPath() string {
	a.previewMu.Lock()
	defer a.previewMu.Unlock()
	return a.previewPath
}

func (a *App) beginPreview(path string) uint64 {
	rows := a.Session.Snapshot()
	a.previewMu.Lock()
	for _, row := range rows {
		if row.Path == path {
			a.previewPath = path
			a.previewRevealPath = path
			break
		}
	}
	a.previewVersion++
	a.previewLoading = true
	a.previewFocusPending = true
	version := a.previewVersion
	a.previewMu.Unlock()
	a.syncPreview()
	return version
}

func (a *App) finishPreview(version uint64, img image.Image, err error) {
	a.previewMu.Lock()
	if version != a.previewVersion {
		a.previewMu.Unlock()
		return
	}
	a.lastPreview = img
	a.previewLoading = false
	a.previewMu.Unlock()
	if err != nil {
		a.SetStatus("预览失败：" + err.Error())
	}
	a.post(func() {
		a.syncPreview()
		a.Invalidate()
	})
}

func (a *App) setInitialPreview(path string, img image.Image) {
	img = fitForPreview(img)
	changed := false
	a.previewMu.Lock()
	if a.previewPath == "" && a.lastPreview == nil && !a.previewLoading {
		a.previewPath = path
		a.previewRevealPath = path
		a.lastPreview = img
		a.previewVersion++
		a.previewFocusPending = true
		changed = true
	}
	a.previewMu.Unlock()
	if changed {
		a.post(func() { a.syncPreview() })
	}
}

func (a *App) selectPreview(path string) {
	found := false
	for _, row := range a.Session.Snapshot() {
		if row.Path == path {
			found = true
			break
		}
	}
	if !found {
		return
	}
	a.previewMu.Lock()
	unchanged := a.previewPath == path && (a.previewLoading || a.lastPreview != nil)
	a.previewMu.Unlock()
	if unchanged {
		return
	}
	version := a.beginPreview(path)
	a.Invalidate()
	go func() {
		// 串行解码，只处理最新请求，限制快速按键时的解码内存。
		a.previewLoadMu.Lock()
		defer a.previewLoadMu.Unlock()
		a.previewMu.Lock()
		current := version == a.previewVersion
		a.previewMu.Unlock()
		if !current {
			return
		}
		var img image.Image
		err := batch.Execute(func(_ *batch.Cancel) error {
			// 预览只以最长边 1600 显示：让解码阶段就缩放，避免 24–64MP 原图先完整
			// 解码再缩小造成的内存峰值与切图卡顿。OpenThumbnail 同时完成方向与色彩
			// 配置归一化。
			thumb, err := codec.OpenThumbnail(path, maxPreviewEdge)
			if err == nil {
				img = thumb
			}
			return err
		}, nil)
		a.finishPreview(version, img, err)
	}()
}

func (a *App) movePreview(delta int) {
	rows := a.Session.Snapshot()
	if len(rows) == 0 {
		return
	}
	path := a.selectedPreviewPath()
	index := 0
	for i, row := range rows {
		if row.Path == path {
			index = i
			break
		}
	}
	next := max(0, min(len(rows)-1, index+delta))
	if rows[next].Path != path {
		a.selectPreview(rows[next].Path)
	}
}
