package ui

import (
	"context"
	"fmt"
	"image"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"

	"github.com/lllll081926i/imageflow-go/internal/batch"
	"github.com/lllll081926i/imageflow-go/internal/engine"
	"github.com/lllll081926i/imageflow-go/internal/paths"
)

// ---------------------------------------------------------------------------
// 全局剪贴板互通与工作流串联（全工具共享）
// ---------------------------------------------------------------------------

// copyImageToClipboard encodes img as PNG and writes it to the system clipboard.
func (a *App) copyImageToClipboard(img image.Image, cb myui.Clipboard) {
	if img == nil {
		a.SetStatus("当前没有可复制的预览图")
		return
	}
	raw, err := encodeClipboardPNG(img)
	if err != nil {
		a.SetStatus("复制失败：" + err.Error())
		return
	}
	cb.SetData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, raw))))
	b := img.Bounds()
	a.SetStatus(fmt.Sprintf("已复制到剪贴板（%d × %d）", b.Dx(), b.Dy()))
}

// pasteClipboardImage reads an image from the system clipboard and adds it to the active queue.
func (a *App) pasteClipboardImage(cb myui.Clipboard) {
	if a.IsRunning() || a.IsImporting() || a.cacheCleaning.Load() {
		a.SetStatus("当前正在处理，请稍后再粘贴")
		return
	}
	data := cb.Data(transfer.PNG)
	if _, ok := data.Preferred(transfer.PNG); !ok {
		a.SetStatus("剪贴板里没有图片")
		return
	}
	raw, err := data.Read(transfer.PNG)
	if err != nil || len(raw) == 0 || len(raw) > 128<<20 {
		a.SetStatus("无法读取剪贴板图片，或图片超过 128 MiB")
		return
	}
	root := a.Session.SettingsSnapshot().AIModelsDir
	go func() {
		saved, err := a.clipboardCache.Use(root, func(dir string) (string, error) {
			return saveClipboardInput(context.Background(), dir, raw)
		})
		if err != nil {
			a.post(func() { a.SetStatus("读取剪贴板图片失败：" + err.Error()) })
			return
		}
		a.post(func() {
			a.AddPaths([]string{saved})
			if a.Window == nil {
				a.selectPreview(saved)
				a.SetStatus("已从剪贴板导入图片")
			}
		})
	}()
}

func isQueueableImagePath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".png", ".webp", ".avif", ".gif", ".bmp", ".tif", ".tiff", ".ico", ".heic", ".heif", ".svg", ".apng":
		return true
	}
	return false
}

// queueableOutputs returns valid image outputs produced by the currently active tool.
func (a *App) queueableOutputs() []string {
	tool := a.ActiveTool()
	if tool == nil {
		return nil
	}
	a.mu.Lock()
	independent := a.canvasOutputs[tool.ID()]
	owned := a.rowResultTool == tool.ID()
	a.mu.Unlock()

	var outputs []string
	seen := map[string]bool{}
	tryAdd := func(p string) {
		if p == "" || seen[p] || !isQueueableImagePath(p) {
			return
		}
		seen[p] = true
		outputs = append(outputs, p)
	}
	for _, path := range independent {
		tryAdd(path)
	}
	if len(outputs) == 0 && owned {
		for _, r := range a.Session.Snapshot() {
			if r.Status == "ok" {
				for _, path := range r.OutputFiles() {
					tryAdd(path)
				}
			}
		}
	}
	return outputs
}

// sendOutputsToQueue loads the most recent completed outputs back into the input queue
// so the user can chain tools seamlessly without manually re-importing files.
func (a *App) sendOutputsToQueue() {
	if a.IsRunning() || a.IsImporting() {
		return
	}
	owner := a.ActiveTool().ID()
	outputs := a.queueableOutputs()
	if len(outputs) == 0 {
		a.SetStatus("没有可送入队列的产出图片")
		return
	}

	a.importMu.Lock()
	if a.importPending > 0 || a.cacheCleaning.Load() {
		a.importMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.importContext, a.importCancel, a.importPending = ctx, cancel, 1
	a.importMu.Unlock()
	a.syncImporting()
	a.SetStatus("正在检查输出文件…")
	original := a.Session.Snapshot()
	work := func() {
		files := paths.ExpandContext(ctx, outputs).Files
		lookup := make(map[string]paths.InputFile, len(files))
		for _, f := range files {
			lookup[f.Path] = f
		}
		staged := make([]batch.Item, 0, len(outputs))
		err := batch.Execute(func(_ *batch.Cancel) error {
			for _, p := range outputs {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				f, ok := lookup[p]
				if !ok {
					return fmt.Errorf("找不到 %s", filepath.Base(p))
				}
				w, h, format, e := probeInput(p)
				if e != nil {
					return fmt.Errorf("无法读取 %s", f.Name)
				}
				it := batch.Item{Path: f.Path, Name: f.Name, Size: f.Size, ModTimeNS: f.ModTimeNS, Width: w, Height: h, Format: format}
				if info, e := a.Thumbs.Get(p, f.ModTimeNS, f.Size); e == nil {
					it.Thumb = string(info.Data)
				}
				staged = append(staged, it)
			}
			return nil
		}, nil)
		commit := func() {
			a.importMu.Lock()
			if ctx != a.importContext {
				a.importMu.Unlock()
				return
			}
			a.importPending--
			alone := a.importPending == 0
			a.importMu.Unlock()
			a.syncImporting()
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				a.SetStatus("替换失败，原队列已保留 · " + err.Error())
				return
			}
			if !alone || a.IsRunning() || !a.Session.ReplaceIfUnchanged(original, staged) {
				a.SetStatus("队列已变化，已取消替换")
				return
			}
			a.mu.Lock()
			delete(a.canvasOutputs, owner)
			a.rowResultTool = ""
			a.mu.Unlock()
			a.fileFilter = 0
			a.fileThumbs = fileThumbnailCache{}
			a.SetPreview(nil)
			a.selectPreview(outputs[0])
			a.SetStatus(fmt.Sprintf("已载入 %d 张结果", len(outputs)))
			a.Sync()
		}
		if a.Window == nil {
			commit()
		} else {
			a.post(commit)
		}
	}
	if a.Window == nil {
		work()
	} else {
		go work()
	}
}

// ---------------------------------------------------------------------------
// 工具 #27：EXIF / 隐私脱敏（无损剥离 EXIF / GPS / XMP / 注释）
// ---------------------------------------------------------------------------

type MetadataTool struct {
	inspectJob studioJob[engine.MetadataReport]
	scanJob    studioJob[engine.MetadataScan]
	scanSeq    int
	scanned    bool
	lastPath   string
	mode       int // 0=无损脱敏, 1=EXIF 摄影边框
	frameDark  bool
}

func (t *MetadataTool) ID() string         { return ToolMetadata }
func (t *MetadataTool) Name() string       { return "EXIF / 隐私脱敏" }
func (t *MetadataTool) Icon() *icons.Glyph { return icons.Lock() }

func (t *MetadataTool) Panel(a *App) {
	st := styles()
	a.ensureSignals()

	sectionCard("模式", func() {
		segmented(&t.mode, []string{"隐私脱敏", "EXIF 摄影边框"})
		myui.Dynamic(func() {
			_ = a.itemsRevSig.Get()
			_ = a.panelRev()
			if t.mode != 0 {
				return
			}
			rows := a.Session.Snapshot()
			if len(rows) == 0 {
				return
			}
			n := 0
			for _, it := range rows {
				if metadataLosslessFormat(it.Path) {
					n++
				}
			}
			metricRow(st, "处理方式", fmt.Sprintf("无损 %d 张 · 重新编码 %d 张", n, len(rows)-n))
		})
		myui.Show(func() bool { _ = a.panelRev(); return t.mode == 1 }, func() {
			revealBlock("meta-frame-opts", func() {
				switchField(&t.frameDark, "暗色边框")
			})
		})
	})

	sectionCard("当前图片元数据", func() {
		myui.Dynamic(func() {
			_ = a.previewRevSig.Get()
			_ = a.itemsRevSig.Get()
			_ = t.inspectJob.changed()
			path := a.selectedPreviewPath()
			if path == "" {
				rows := a.Session.Snapshot()
				if len(rows) > 0 {
					path = rows[0].Path
				}
			}
			if path == "" {
				myui.Text("未选择图片").
					Style(s.FontSize(12), s.TextColor(st.TextDim))
				return
			}
			rep, busy, err := t.inspectJob.request(a, path, func(context.Context) (engine.MetadataReport, error) {
				return engine.InspectMetadata(path)
			})
			if busy {
				myui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					loadingIcon(14, st.Brand)
					myui.Text("读取中…").Style(s.FontSize(12), s.TextColor(st.TextSub))
				})
				return
			}
			if err != nil {
				warnAlert("读取失败：" + err.Error())
				return
			}
			if rep.HasGPS {
				stateAlert(fmt.Sprintf("含 GPS 定位（%.4f, %.4f）", rep.GPSLat, rep.GPSLon), st.Danger, icons.TriangleAlert())
			} else if rep.HasEXIF || rep.HasXMP {
				label := "含 EXIF 元数据"
				if rep.HasXMP && !rep.HasEXIF {
					label = "含 XMP 元数据"
				} else if rep.HasXMP {
					label = "含 EXIF / XMP 元数据"
				}
				stateAlert(label, st.Warning, icons.Info())
			} else {
				stateAlert("无敏感元数据", st.Success, icons.CircleCheck())
			}
			if t.mode == 0 && !metadataLosslessFormat(path) {
				warnAlert("该格式不支持无损剥离，将重新编码为同格式（质量 95），画质可能变化")
			}
			metricRow(st, "文件", filepath.Base(rep.Path))
			if rep.Width > 0 && rep.Height > 0 {
				metricRow(st, "分辨率", fmt.Sprintf("%d × %d", rep.Width, rep.Height))
			}
			metricRow(st, "体积", humanSize(rep.FileSize))
			if rep.Make != "" || rep.Model != "" {
				metricRow(st, "设备", strings.TrimSpace(rep.Make+" "+rep.Model))
			}
			if rep.Lens != "" {
				metricRow(st, "镜头", rep.Lens)
			}
			if rep.DateTime != "" {
				metricRow(st, "拍摄时间", rep.DateTime)
			}
			shot := strings.TrimSpace(strings.Join([]string{rep.FocalLength, rep.FNumber, rep.Exposure, rep.ISO}, " · "))
			shot = strings.Trim(shot, " ·")
			if shot != "" {
				metricRow(st, "曝光", shot)
			}
			if rep.Software != "" {
				metricRow(st, "软件", rep.Software)
			}
			if rep.HasXMP {
				metricRow(st, "XMP", "存在（脱敏时一并清除）")
			}
		})
	})

	sectionCard("队列隐私预检", func() {
		myui.Dynamic(func() {
			_ = a.itemsRevSig.Get()
			_ = t.scanJob.changed()
			_ = a.panelRev()
			scan, busy, err := t.scanJob.snapshot()
			if busy {
				myui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					loadingIcon(14, st.Brand)
					myui.Text("正在扫描队列…").Style(s.FontSize(12), s.TextColor(st.TextSub))
				})
			} else if t.scanned && err != nil {
				warnAlert("扫描失败：" + err.Error())
			} else if t.scanned {
				switch {
				case scan.Cancelled:
					warnAlert(fmt.Sprintf("扫描已取消，仅检查了 %d / %d 张，结果不完整", scan.Scanned, scan.Total))
				case scan.Total == 0:
					myui.Text("队列为空").Style(s.FontSize(12), s.TextColor(st.TextDim))
				case len(scan.Risky) == 0 && scan.Unreadable == 0:
					stateAlert(fmt.Sprintf("已扫描 %d 张：未发现 EXIF / XMP / GPS 元数据", scan.Total), st.Success, icons.CircleCheck())
				default:
					text := fmt.Sprintf("已扫描 %d 张：含 EXIF %d，XMP %d，GPS %d", scan.Total, scan.EXIF, scan.XMP, scan.GPS)
					if scan.Unreadable > 0 {
						text += fmt.Sprintf("，无法读取 %d", scan.Unreadable)
					}
					tint := st.Warning
					icon := icons.Info()
					if scan.GPS > 0 {
						tint = st.Danger
						icon = icons.TriangleAlert()
					}
					stateAlert(text, tint, icon)
				}
			}
			a.ghostButtonState(st, "扫描队列", icons.ScanEye(), busy, busy, func() {
				if a.IsImporting() {
					return
				}
				rows := a.Session.Snapshot()
				paths := make([]string, len(rows))
				for i, row := range rows {
					paths[i] = row.Path
				}
				t.scanSeq++
				t.scanned = true
				key := fmt.Sprintf("scan-%d", t.scanSeq)
				t.scanJob.request(a, key, func(ctx context.Context) (engine.MetadataScan, error) {
					return engine.ScanMetadata(ctx, paths), nil
				})
				a.bumpPanel()
			})
		})
	})
}

// metadataLosslessFormat reports whether the lossless container strip covers ext.
func metadataLosslessFormat(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".png", ".apng", ".webp":
		return true
	}
	return false
}

func (t *MetadataTool) PreviewCaption(a *App) string {
	if t.mode == 1 {
		return "EXIF 摄影边框"
	}
	return "EXIF 检视"
}

func (t *MetadataTool) Run(a *App) {
	if t.mode == 1 {
		dark := t.frameDark
		a.runFileBatch("摄影边框", "frame", "jpg", func(ctx context.Context, _ int, item batch.Item, out string) engine.Result {
			return engine.ExportExifFrameContext(ctx, item.Path, out, dark)
		})
		return
	}
	a.runOutputBatch("脱敏", func(index int, item batch.Item) (string, engine.Result) {
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(item.Path), "."))
		switch ext {
		case "mp4", "m4v", "mov":
			return "", engine.Fail("BAD_INPUT", "脱敏工具仅支持图片文件")
		case "jpg", "jpeg", "png", "webp", "bmp", "tif", "tiff", "avif":
			// Preserve original container extension for lossless strip or format-matched save.
		default:
			ext = "png"
		}
		out, skipped := a.outputPathFor(item, "clean", ext, index+1)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(ctx context.Context, _ int, item batch.Item, out string) engine.Result {
		return engine.StripMetadataLosslessContext(ctx, item.Path, out)
	})
}

// ---------------------------------------------------------------------------
// 工具 #28：相似与重复图查重（SHA-256 精确查重 + 64-bit dHash 视觉相似聚类）
// ---------------------------------------------------------------------------

type DedupeTool struct {
	initialised           bool
	threshold             float64
	scanJob               studioJob[engine.DedupeReport]
	scanVersion           uint64
	scanned               []batch.Item
	keep                  map[int]string
	excluded              map[int]bool
	page                  int
	undoBefore, undoAfter []batch.Item
	previousPreview       string
}

func (t *DedupeTool) ID() string         { return ToolDedupe }
func (t *DedupeTool) Name() string       { return "重复图查重" }
func (t *DedupeTool) Icon() *icons.Glyph { return icons.Layers() }

func (t *DedupeTool) ensure() {
	if t.initialised {
		return
	}
	t.initialised = true
	if t.threshold == 0 {
		t.threshold = 6
	}
}

func (t *DedupeTool) startScan(a *App) {
	rows := a.Session.Snapshot()
	if len(rows) < 2 {
		a.SetStatus("请至少添加 2 张图片后再查重")
		return
	}
	paths := make([]string, len(rows))
	for i, r := range rows {
		paths[i] = r.Path
	}
	maxHamming := int(t.threshold)
	t.scanVersion++
	t.scanned = rows
	t.keep = map[int]string{}
	t.excluded = map[int]bool{}
	t.page = 0
	key := fmt.Sprintf("dedupe-%d-%d-%d", t.scanVersion, len(paths), maxHamming)
	a.SetStatus(fmt.Sprintf("正在扫描 %d 张图片…", len(paths)))
	_, _, _ = t.scanJob.request(a, key, func(ctx context.Context) (engine.DedupeReport, error) {
		rep, err := engine.FindDuplicates(ctx, paths, maxHamming)
		if err == nil {
			a.post(func() {
				if rep.Duplicates == 0 {
					a.SetStatus(fmt.Sprintf("扫描完成（%d 张），未发现重复图片", rep.TotalScanned))
				} else {
					a.SetStatus(fmt.Sprintf("发现 %d 组共 %d 张冗余图片（合计 %s）", len(rep.Groups), rep.Duplicates, humanSize(rep.ReclaimBytes)))
				}
				a.Invalidate()
			})
		}
		return rep, err
	})
}

func (t *DedupeTool) Panel(a *App) {
	t.ensure()
	st := styles()
	a.ensureSignals()

	sectionCard("灵敏度", func() {
		sliderRow("相似容差", &t.threshold, 0, 16, 1, "%.0f")
	})

	sectionCard("结果", func() {
		myui.Dynamic(func() {
			_ = t.scanJob.changed()
			_ = a.panelRev()
			if t.undoBefore != nil {
				a.ghostButton(st, "撤销移出", icons.Undo2(), func() {
					if !a.IsRunning() && !a.IsImporting() && a.Session.ReplaceIfUnchanged(t.undoAfter, t.undoBefore) {
						a.selectPreview(t.previousPreview)
						t.undoBefore = nil
						t.undoAfter = nil
						t.scanJob.reset()
						a.Sync()
						a.SetStatus("已恢复原队列")
					} else {
						a.SetStatus("队列已变化，无法撤销移出")
					}
				}).Disabled(func() bool { return a.runningSig.Get() || a.importingSig.Get() })
			}
			_ = a.itemsRevSig.Get()
			rep, busy, err := t.scanJob.snapshot()
			if busy {
				myui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					loadingIcon(14, st.Brand)
					myui.Text("正在查重…").Style(s.FontSize(12), s.TextColor(st.TextSub))
				})
				return
			}
			if err != nil {
				warnAlert("查重失败：" + err.Error())
				return
			}
			if rep.TotalScanned == 0 {
				myui.Text("暂无结果").
					Style(s.FontSize(12), s.TextColor(st.TextDim))
				return
			}
			metricRow(st, "已扫描", fmt.Sprintf("%d 张", rep.TotalScanned))
			metricRow(st, "重复组", fmt.Sprintf("%d 组", len(rep.Groups)))
			metricRow(st, "冗余文件", fmt.Sprintf("%d 张", rep.Duplicates))
			metricRow(st, "推荐移出文件合计", humanSize(rep.ReclaimBytes))
			if rep.Duplicates == 0 {
				stateAlert("未发现重复图片", st.Success, icons.CircleCheck())
				return
			}
			remove := t.removalPaths(rep)
			a.ghostButton(st, fmt.Sprintf("从队列移出 %d 张", len(remove)), icons.Trash2(), func() { t.removeDuplicates(a, rep) }).Disabled(func() bool { return len(remove) == 0 || a.runningSig.Get() || a.importingSig.Get() }).Tooltip("仅移出已选组中的冗余项，磁盘文件保持不变")
			const perPage = 6
			pages := (len(rep.Groups) + perPage - 1) / perPage
			if pages > 1 {
				myui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					compactGhostButton(st, "上一页", nil, func() { t.page--; a.bumpPanel() }).Disabled(t.page <= 0)
					myui.Textf("%d / %d", t.page+1, pages).Style(s.TextColor(st.TextSub))
					compactGhostButton(st, "下一页", nil, func() { t.page++; a.bumpPanel() }).Disabled(t.page+1 >= pages)
				})
			}
			for gi := t.page * perPage; gi < min((t.page+1)*perPage, len(rep.Groups)); gi++ {
				g := rep.Groups[gi]
				grp := g
				groupLabel := fmt.Sprintf("第 %d 组（%d 张）", gi+1, len(grp.Items))
				if grp.Exact {
					groupLabel += " · 相同"
				} else {
					groupLabel += " · 相似"
				}
				sectionBox(groupLabel, func() {
					selected := myui.NewSignal(!t.excluded[gi] && (grp.Exact || t.keep[gi] != ""))
					myui.Switch(selected, "处理本组").OnChange(func() {
						t.excluded[gi] = !selected.Peek()
						if selected.Peek() && t.keep[gi] == "" {
							t.keep[gi] = grp.Items[0].Path
						}
						a.bumpPanel()
					})
					for _, item := range grp.Items {
						it := item
						myui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Center)).Children(func() {
							row := myui.ButtonBase().Style(
								s.Grow(1), s.MinWidth(0),
								s.Padding(6, 8, 6, 8),
								s.Radius(st.RadiusPill),
								s.Align(s.Center),
								s.Gap(6),
								s.Cursor(s.CursorPointer),
								s.Hover(s.Background(st.CardHover)),
								motionAttr(springTapAttr),
								motionPressedScale(0.985),
							).Label("查看 " + filepath.Base(it.Path)).OnClick(func() {
								a.selectPreview(it.Path)
							}).Tooltip("点击预览，右键设为保留图").ContextMenu(func(m *myui.Menu) {
								m.Item("保留这张").OnClick(func() { t.keep[gi] = it.Path; t.excluded[gi] = false; a.bumpPanel() })
							})
							row.Children(func() {
								a.thumbBoxSize(st, &batch.Item{Path: it.Path, Name: filepath.Base(it.Path), Thumb: t.thumb(a, it.Path)}, 28)
								if t.keep[gi] == it.Path || t.keep[gi] == "" && it.Recommend {
									statusPill("保留", st.Success)
								} else if it.Exact {
									statusPill("相同", st.Danger)
								} else {
									statusPill("相似", st.Warning)
								}
								myui.Text(filepath.Base(it.Path)).
									Style(s.Grow(1), s.MinWidth(0), s.FontSize(11.5), s.TextColor(st.Text), s.SingleLine(true)).
									Tooltip(it.Path)
								myui.Text(fmt.Sprintf("%d×%d", it.Width, it.Height)).Tooltip(humanSize(it.FileSize)).
									Style(s.NoShrink(true), s.FontSize(10.5), s.TextColor(st.TextDim), s.NoWrap(true))
							})
							compactGhostButton(st, "保留", nil, func() { t.keep[gi] = it.Path; t.excluded[gi] = false; a.bumpPanel() }).Label("保留 " + filepath.Base(it.Path))
						})
					}
				})
			}
		})
	})
}

func (t *DedupeTool) PreviewCaption(a *App) string { return "重复与相似图查重" }

func (t *DedupeTool) Run(a *App) {
	defer a.finishRun()
	t.ensure()
	t.startScan(a)
}

func (t *DedupeTool) thumb(a *App, path string) string {
	it, _ := a.Session.ItemByPath(path)
	return it.Thumb
}

func (t *DedupeTool) removalPaths(rep engine.DedupeReport) map[string]bool {
	result := map[string]bool{}
	for i, group := range rep.Groups {
		keep := t.keep[i]
		if t.excluded[i] || (!group.Exact && keep == "") {
			continue
		}
		if keep == "" {
			for _, it := range group.Items {
				if it.Recommend {
					keep = it.Path
					break
				}
			}
		}
		if keep == "" {
			continue
		}
		for _, it := range group.Items {
			if it.Path != keep {
				result[it.Path] = true
			}
		}
	}
	return result
}

func (t *DedupeTool) removeDuplicates(a *App, rep engine.DedupeReport) {
	if a.IsRunning() || a.IsImporting() {
		return
	}
	remove := t.removalPaths(rep)
	rows := a.Session.Snapshot()
	next := make([]batch.Item, 0, len(rows))
	for _, it := range rows {
		if !remove[it.Path] {
			next = append(next, it)
		}
	}
	if len(next) == 0 || len(next) == len(rows) || !a.Session.ReplaceIfUnchanged(t.scanned, next) {
		a.SetStatus("队列已变化，请重新查重")
		return
	}
	t.previousPreview = a.selectedPreviewPath()
	t.undoBefore, t.undoAfter = rows, a.Session.Snapshot()
	if remove[t.previousPreview] {
		a.selectPreview(next[0].Path)
	}
	t.scanJob.reset()
	a.SetStatus(fmt.Sprintf("已从队列移出 %d 张，磁盘文件未变", len(rows)-len(next)))
	a.Sync()
}
