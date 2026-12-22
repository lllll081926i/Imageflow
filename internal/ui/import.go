package ui

import (
	"context"
	"fmt"
	"image"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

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
	a.syncImporting()
}

func (a *App) syncImporting() {
	if a.importingSig == nil {
		return
	}
	a.post(func() {
		if a.importingSig != nil {
			imp := a.IsImporting()
			if a.importingSig.Peek() != imp {
				a.importingSig.Set(imp)
			}
		}
	})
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
	a.syncImporting()
	inputs := append([]string(nil), raw...)
	a.SetStatus("正在导入图片…")
	go func() {
		var failed atomic.Int64
		defer func() {
			publish(func() {
				a.importMu.Lock()
				if a.importContext == ctx {
					a.importPending--
				}
				pending := a.importPending
				a.importMu.Unlock()
				a.syncImporting()
				a.syncItems()
				if ctx.Err() == nil && pending == 0 {
					if n := failed.Load(); n > 0 {
						a.SetStatus(fmt.Sprintf("导入完成：%d 张，跳过 %d 项", a.Session.Len(), n))
					} else {
						a.SetStatus(fmt.Sprintf("导入完成：%d 张", a.Session.Len()))
					}
				}
			})
		}()
		a.importWorkMu.Lock()
		defer a.importWorkMu.Unlock()
		if ctx.Err() != nil {
			return
		}
		type importedItem struct {
			file    paths.InputFile
			width   int
			height  int
			format  string
			thumb   string
			preview image.Image
		}
		if err := batch.Execute(func(_ *batch.Cancel) error {
			expanded := paths.ExpandContext(ctx, inputs)
			failed.Add(int64(len(expanded.Skipped)))
			if ctx.Err() != nil || len(expanded.Files) == 0 {
				return nil
			}
			for _, dir := range expanded.InputDirs {
				if ctx.Err() == nil {
					a.rememberInputDir(dir)
				}
			}

			workers := min(4, max(1, runtime.NumCPU()))
			if len(expanded.Files) < workers {
				workers = len(expanded.Files)
			}
			var previewClaimed atomic.Bool
			if a.hasRawPreview() {
				previewClaimed.Store(true)
			}

			jobs := make(chan paths.InputFile, len(expanded.Files))
			for _, f := range expanded.Files {
				jobs <- f
			}
			close(jobs)

			results := make(chan importedItem, min(64, len(expanded.Files)))
			var wg sync.WaitGroup
			wg.Add(workers)
			for w := 0; w < workers; w++ {
				go func() {
					defer wg.Done()
					for file := range jobs {
						if ctx.Err() != nil {
							return
						}
						width, height, format, err := probeInput(file.Path)
						if err != nil {
							failed.Add(1)
							continue
						}
						thumb := ""
						if info, err := a.Thumbs.Get(file.Path, file.ModTimeNS, file.Size); err == nil {
							thumb = string(info.Data)
						}
						var preview image.Image
						if !isVideoPath(file.Path) && !previewClaimed.Swap(true) {
							if thumb, err := codec.OpenThumbnail(file.Path, maxPreviewEdge); err == nil {
								preview = thumb
							} else {
								previewClaimed.Store(false)
							}
						}
						results <- importedItem{
							file: file, width: width, height: height,
							format: format, thumb: thumb, preview: preview,
						}
					}
				}()
			}
			go func() {
				wg.Wait()
				close(results)
			}()

			flushBatch := func(pending []importedItem) {
				if len(pending) == 0 {
					return
				}
				items := pending
				publish(func() {
					if ctx.Err() != nil {
						return
					}
					for _, it := range items {
						a.Session.AddOrUpdate(it.file, it.width, it.height, it.format, it.thumb)
						if a.Preview() == nil && it.preview != nil {
							a.setInitialPreview(it.file.Path, it.preview)
						}
					}
					a.syncItems()
					a.SetStatus(fmt.Sprintf("正在导入：已添加 %d 张", a.Session.Len()))
				})
			}

			var batchBuf []importedItem
			lastFlush := time.Now()
			for item := range results {
				if ctx.Err() != nil {
					break
				}
				batchBuf = append(batchBuf, item)
				if len(batchBuf) >= 16 || time.Since(lastFlush) >= 50*time.Millisecond {
					flushBatch(batchBuf)
					batchBuf = nil
					lastFlush = time.Now()
				}
			}
			flushBatch(batchBuf)
			return nil
		}, nil); err != nil {
			failed.Add(1)
		}
	}()
}

// probeInput 读取一个输入的尺寸与格式。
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
