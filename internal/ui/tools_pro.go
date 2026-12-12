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
	"github.com/lobehub/lobe-mygo/pkg/lucide"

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
	lastPath   string
}

func (t *MetadataTool) ID() string      { return ToolMetadata }
func (t *MetadataTool) Name() string    { return "EXIF / 隐私脱敏" }
func (t *MetadataTool) Icon() *myui.SVG { return lucide.Lock() }

func (t *MetadataTool) Panel(a *App) {
	st := styles()
	a.ensureSignals()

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
				myui.Text("添加图片后将自动检视 EXIF、相机参数与 GPS 隐私风险。").
					Style(s.FontSize(12), s.TextColor(st.TextDim))
				return
			}
			rep, busy, err := t.inspectJob.request(a, path, func(context.Context) (engine.MetadataReport, error) {
				return engine.InspectMetadata(path)
			})
			if busy {
				myui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					loadingIcon(14, st.Brand)
					myui.Text("正在解析元数据…").Style(s.FontSize(12), s.TextColor(st.TextSub))
				})
				return
			}
			if err != nil {
				warnAlert("解析失败：" + err.Error())
				return
			}
			if rep.HasGPS {
				stateAlert(fmt.Sprintf("检测到 GPS 定位隐私（%.4f, %.4f），建议脱敏后再分享", rep.GPSLat, rep.GPSLon), st.Danger, lucide.TriangleAlert())
			} else if rep.HasEXIF {
				stateAlert("包含 EXIF 拍摄元数据，可执行无损隐私清理", st.Warning, lucide.Info())
			} else {
				stateAlert("未检测到敏感 EXIF / GPS 信息", st.Success, lucide.CircleCheck())
			}
			metricRow(st, "文件", truncate(filepath.Base(rep.Path), 24))
			if rep.Width > 0 && rep.Height > 0 {
				metricRow(st, "分辨率", fmt.Sprintf("%d × %d", rep.Width, rep.Height))
			}
			metricRow(st, "体积", humanSize(rep.FileSize))
			if rep.Make != "" || rep.Model != "" {
				metricRow(st, "相机设备", strings.TrimSpace(rep.Make+" "+rep.Model))
			}
			if rep.Lens != "" {
				metricRow(st, "镜头", truncate(rep.Lens, 24))
			}
			if rep.DateTime != "" {
				metricRow(st, "拍摄时间", rep.DateTime)
			}
			shot := strings.TrimSpace(strings.Join([]string{rep.FocalLength, rep.FNumber, rep.Exposure, rep.ISO}, " · "))
			shot = strings.Trim(shot, " ·")
			if shot != "" {
				metricRow(st, "曝光参数", shot)
			}
			if rep.Software != "" {
				metricRow(st, "编辑软件", truncate(rep.Software, 22))
			}
		})
	})

	sectionCard("无损脱敏说明", func() {
		myui.Text("直接剥离 JPEG APP1/IPTC/COM、PNG eXIf/tEXt/iTXt 与 WebP EXIF/XMP 元数据块，不重编码图像像素，100% 保持原始画质并保留 ICC 色彩配置。").
			Style(s.FontSize(11.5), s.TextColor(st.TextSub))
	})
}

func (t *MetadataTool) PreviewCaption(a *App) string { return "EXIF 与隐私检视" }

func (t *MetadataTool) Run(a *App) {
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
	}, func(_ context.Context, _ int, item batch.Item, out string) engine.Result {
		return engine.StripMetadataLossless(item.Path, out)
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

func (t *DedupeTool) ID() string      { return ToolDedupe }
func (t *DedupeTool) Name() string    { return "重复图查重" }
func (t *DedupeTool) Icon() *myui.SVG { return lucide.Layers() }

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
	a.SetStatus(fmt.Sprintf("正在扫描 %d 张图片的指纹与视觉哈希…", len(paths)))
	_, _, _ = t.scanJob.request(a, key, func(ctx context.Context) (engine.DedupeReport, error) {
		rep, err := engine.FindDuplicates(ctx, paths, maxHamming)
		if err == nil {
			a.post(func() {
				if rep.Duplicates == 0 {
					a.SetStatus(fmt.Sprintf("扫描完成（%d 张），未发现重复或相似图片", rep.TotalScanned))
				} else {
					a.SetStatus(fmt.Sprintf("发现 %d 组共 %d 张冗余图片（约可省 %s）", len(rep.Groups), rep.Duplicates, humanSize(rep.ReclaimBytes)))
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

	sectionCard("查重灵敏度", func() {
		sliderRow("视觉相似度容差（汉明距离）", &t.threshold, 0, 16, 1, "%.0f")
		myui.Text("0 = 仅精确一致或视觉完全相同；4–8 = 识别缩放、重新压缩与轻微裁剪后的相似图。").
			Style(s.FontSize(11), s.TextColor(st.TextDim))
	})

	sectionCard("查重结果", func() {
		myui.Dynamic(func() {
			_ = t.scanJob.changed()
			_ = a.itemsRevSig.Get()
			rep, busy, err := t.scanJob.snapshot()
			if busy {
				myui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					loadingIcon(14, st.Brand)
					myui.Text("正在并行计算 SHA-256 与感知哈希…").Style(s.FontSize(12), s.TextColor(st.TextSub))
				})
				return
			}
			if err != nil {
				warnAlert("查重失败：" + err.Error())
				return
			}
			if rep.TotalScanned == 0 {
				myui.Text("添加多张图片或文件夹后，点击下方“开始查重”即可聚类分组。").
					Style(s.FontSize(12), s.TextColor(st.TextDim))
				return
			}
			metricRow(st, "已扫描", fmt.Sprintf("%d 张", rep.TotalScanned))
			metricRow(st, "重复分组", fmt.Sprintf("%d 组", len(rep.Groups)))
			metricRow(st, "冗余文件", fmt.Sprintf("%d 张", rep.Duplicates))
			metricRow(st, "可释放空间", humanSize(rep.ReclaimBytes))

			if rep.Duplicates == 0 {
				stateAlert("队列中所有图片均互不重复", st.Success, lucide.CircleCheck())
				return
			}
			a.ghostButton(st, "从队列移除全部冗余项（仅留推荐原图）", lucide.Trash2(), func() {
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
				a.SetStatus(fmt.Sprintf("已从队列移除 %d 张冗余图片，仅保留每组最高画质原图", removed))
				a.Invalidate()
			})
			for gi, g := range rep.Groups {
				if gi >= 12 {
					myui.Textf("… 另有 %d 组重复图片", len(rep.Groups)-12).Style(s.FontSize(11), s.TextColor(st.TextDim))
					break
				}
				grp := g
				groupLabel := fmt.Sprintf("第 %d 组（%d 张）", gi+1, len(grp.Items))
				if grp.Exact {
					groupLabel += " · 完全相同"
				} else {
					groupLabel += " · 视觉相似"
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
								statusPill(fmt.Sprintf("距 %d", it.Distance), st.Warning)
							}
							myui.Text(truncate(filepath.Base(it.Path), 20)).
								Style(s.Grow(1), s.FontSize(11.5), s.TextColor(st.Text), s.SingleLine(true))
							myui.Text(fmt.Sprintf("%d×%d · %s", it.Width, it.Height, humanSize(it.FileSize))).
								Style(s.FontSize(10.5), s.TextColor(st.TextDim), s.NoWrap(true))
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
