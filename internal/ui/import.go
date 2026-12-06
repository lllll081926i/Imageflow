package ui

import (
	"context"
	"fmt"
	"image"

	"github.com/lllll081926i/imageflow-go/internal/batch"
	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/engine"
	"github.com/lllll081926i/imageflow-go/internal/paths"
)

// CancelImport 取消导入，并让窗口队列中尚未提交的旧结果失效。
func (a *App) CancelImport() {
	a.importMu.Lock()
	if a.importCancel != nil {
		a.importCancel()
	}
	a.importContext = nil
	a.importCancel = nil
	a.importPending = 0
	a.importMu.Unlock()
}

func (a *App) IsImporting() bool {
	a.importMu.Lock()
	defer a.importMu.Unlock()
	return a.importPending > 0
}

// ImportPaths 在后台遍历和解码，通过窗口更新提交结果。
func (a *App) ImportPaths(raw []string) {
	if a.cacheCleaning.Load() {
		a.SetStatus("正在清理缓存，请稍后添加图片")
		return
	}
	win := a.Window
	if win == nil {
		return
	}
	a.importPaths(raw, win.Update)
}

func (a *App) importPaths(raw []string, publish func(func())) {
	a.importMu.Lock()
	if a.importContext == nil || a.importContext.Err() != nil {
		a.importContext, a.importCancel = context.WithCancel(context.Background())
	}
	ctx := a.importContext
	a.importPending++
	a.importMu.Unlock()
	inputs := append([]string(nil), raw...)
	a.SetStatus("正在导入图片…")
	go func() {
		failed := 0
		defer func() {
			publish(func() {
				a.importMu.Lock()
				if a.importContext == ctx {
					a.importPending--
				}
				pending := a.importPending
				a.importMu.Unlock()
				if ctx.Err() == nil && pending == 0 {
					a.SetStatus(fmt.Sprintf("导入完成：%d 张，跳过 %d 项", a.Session.Len(), failed))
				}
			})
		}()
		a.importWorkMu.Lock()
		defer a.importWorkMu.Unlock()
		if ctx.Err() != nil {
			return
		}
		if err := batch.Execute(func(_ *batch.Cancel) error {
			expanded := paths.ExpandContext(ctx, inputs)
			failed += len(expanded.Skipped)
			if ctx.Err() != nil {
				return nil
			}
			for _, dir := range expanded.InputDirs {
				if ctx.Err() == nil {
					a.rememberInputDir(dir)
				}
			}
			previewPrepared := a.Preview() != nil
			for _, file := range expanded.Files {
				if ctx.Err() != nil {
					break
				}
				width, height, format, err := probeInput(file.Path)
				if err != nil {
					failed++
					continue
				}
				thumb := ""
				var preview image.Image
				if info, err := a.Thumbs.Get(file.Path, file.ModTimeNS, file.Size); err == nil {
					thumb = string(info.Data)
				}
				if !previewPrepared {
					if opened, err := codec.OpenSRGB(file.Path); err == nil {
						preview = opened.Image
						previewPrepared = true
					}
				}
				if ctx.Err() != nil {
					break
				}
				publish(func() {
					if ctx.Err() != nil {
						return
					}
					a.Session.Add([]paths.InputFile{file})
					rows := a.Session.Snapshot()
					for i, row := range rows {
						if paths.SamePath(row.Path, file.Path) {
							a.Session.SetMeta(i, width, height, format, thumb)
							break
						}
					}
					if a.Preview() == nil && preview != nil {
						a.setInitialPreview(file.Path, preview)
					}
					a.SetStatus(fmt.Sprintf("正在导入：已添加 %d 张", a.Session.Len()))
				})
			}
			return nil
		}, nil); err != nil {
			failed++
		}
	}()
}

// probeInput 读取一个输入的尺寸与格式。
//
// 视频走 engine 的容器探测：codec 只认识图片。视频项不生成缩略图也不做初始预览，
// 这是有意的——解码一帧要几十毫秒，导入一批视频时逐个解码会卡住列表。
func probeInput(path string) (width, height int, format string, err error) {
	if isVideoPath(path) {
		info, probeErr := engine.ProbeMP4(path)
		if probeErr != nil {
			return 0, 0, "", probeErr
		}
		return info.Width, info.Height, "MP4", nil
	}
	return codec.Probe(path)
}

