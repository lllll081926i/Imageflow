package ui

import (
	"context"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"

	"github.com/lllll081926i/imageflow-go/internal/batch"
	"github.com/lllll081926i/imageflow-go/internal/engine"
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
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			seen[p] = true
			outputs = append(outputs, p)
		}
	}
	if independent != "" {
		tryAdd(independent)
	}
	if len(outputs) == 0 && owned {
		for _, r := range a.Session.Snapshot() {
			if r.Status == "ok" {
				tryAdd(r.Output)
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
	outputs := a.queueableOutputs()
	if len(outputs) == 0 {
		a.SetStatus("没有可送入队列的产出图片")
		return
	}
	a.clearInputs()
	a.AddPaths(outputs)
	if a.Window == nil {
		a.selectPreview(outputs[0])
		a.SetStatus(fmt.Sprintf("已将 %d 个结果送入队列，可切换下一工具继续处理", len(outputs)))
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
		segmented(&t.mode, []string{"无损脱敏", "EXIF 摄影边框"})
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
				warnAlert("该格式不支持无损剥离，将重新编码为同格式（Quality 95），画质可能变化")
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
	a.runOutputBatch("无损脱敏", func(index int, item batch.Item) (string, engine.Result) {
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
	initialised bool
	threshold   float64
	scanJob     studioJob[engine.DedupeReport]
	scanVersion uint64
}

func (t *DedupeTool) ID() string         { return ToolDedupe }
func (t *DedupeTool) Name() string       { return "重复图查重" }
func (t *DedupeTool) Icon() *icons.Glyph { return icons.Layers() }

func (t *DedupeTool) ensure() {
	if t.initialised {
		return
	}
	t.initialised = true
	t.threshold = 6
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
	key := fmt.Sprintf("dedupe-%d-%d-%d", t.scanVersion, len(paths), maxHamming)
	a.SetStatus(fmt.Sprintf("正在扫描 %d 张图片…", len(paths)))
	_, _, _ = t.scanJob.request(a, key, func(ctx context.Context) (engine.DedupeReport, error) {
		rep, err := engine.FindDuplicates(ctx, paths, maxHamming)
		if err == nil {
			a.post(func() {
				if rep.Duplicates == 0 {
					a.SetStatus(fmt.Sprintf("扫描完成（%d 张），未发现重复图片", rep.TotalScanned))
				} else {
					a.SetStatus(fmt.Sprintf("发现 %d 组共 %d 张冗余图片（可省 %s）", len(rep.Groups), rep.Duplicates, humanSize(rep.ReclaimBytes)))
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
			metricRow(st, "可省空间", humanSize(rep.ReclaimBytes))

			if rep.Duplicates == 0 {
				stateAlert("未发现重复图片", st.Success, icons.CircleCheck())
				return
			}
			a.ghostButton(st, "移除冗余项", icons.Trash2(), func() {
				removed := 0
				curPreview := a.selectedPreviewPath()
				previewRemoved := false
				for _, g := range rep.Groups {
					for _, it := range g.Items {
						if !it.Recommend {
							if a.Session.RemovePath(it.Path) >= 0 {
								removed++
								if it.Path == curPreview {
									previewRemoved = true
								}
							}
						}
					}
				}
				if previewRemoved {
					rows := a.Session.Snapshot()
					if len(rows) > 0 {
						a.selectPreview(rows[0].Path)
					} else {
						a.SetPreview(nil)
						a.syncPreview()
					}
				}
				t.scanJob.reset()
				a.syncItems()
				a.SetStatus(fmt.Sprintf("已移除 %d 张冗余图片", removed))
				a.Invalidate()
			}).Tooltip("仅保留每组推荐原图")
			for gi, g := range rep.Groups {
				if gi >= 30 {
					myui.Textf("另有 %d 组", len(rep.Groups)-30).Style(s.FontSize(11), s.TextColor(st.TextDim))
					break
				}
				grp := g
				groupLabel := fmt.Sprintf("第 %d 组（%d 张）", gi+1, len(grp.Items))
				if grp.Exact {
					groupLabel += " · 相同"
				} else {
					groupLabel += " · 相似"
				}
				sectionBox(groupLabel, func() {
					for _, item := range grp.Items {
						it := item
						row := myui.ButtonBase().Style(
							s.Width(s.Fill),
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
						})
						row.Children(func() {
							if it.Recommend {
								statusPill("保留", st.Success)
							} else if it.Exact {
								statusPill("相同", st.Danger)
							} else {
								statusPill("相似", st.Warning)
							}
							myui.Text(filepath.Base(it.Path)).
								Style(s.Grow(1), s.MinWidth(0), s.FontSize(11.5), s.TextColor(st.Text), s.SingleLine(true)).
								Tooltip(it.Path)
							myui.Text(fmt.Sprintf("%d×%d · %s", it.Width, it.Height, humanSize(it.FileSize))).
								Style(s.NoShrink(true), s.FontSize(10.5), s.TextColor(st.TextDim), s.NoWrap(true))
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
