package ui

// tools_cutout.go 是「智能抠图」页。
//
// 它与 AI 高清放大的关系是并列的：两者都是可选组件，未安装时页面给出可行动的一键
// 下载，其余工具不受影响。两者共用同一个模型目录与下载设置，但不共用清单——
// 抠图的动态库与模型各自记录摘要。

import (
	"context"
	"fmt"
	"image"
	"maps"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"

	"github.com/lllll081926i/imageflow-go/internal/batch"
	"github.com/lllll081926i/imageflow-go/internal/cutout"
	"github.com/lllll081926i/imageflow-go/internal/engine"
)

// CutoutTool 是智能抠图页。
type CutoutTool struct {
	editor maskEditor
	// model 是注册表里的稳定标识。
	model string
	// feather 是边缘羽化半径，单位原图像素。
	feather float64
	// despill 是去色溢出强度 0–100。
	despill float64
	// threshold 是蒙版二值化分界，0 表示保留软边。
	threshold float64
	// advanced 控制高级参数是否展开。默认收起：多数用户只需要「羽化」一个滑块。
	advanced bool
	// initialised 保证默认值只写一次：羽化 0 与「未初始化」必须能区分开。
	initialised bool

	// state 缓存安装状态，避免每帧读文件系统。
	state       cutout.State
	stateKey    string
	stateLoaded bool

	// 下载任务：动态库与模型各自一个，互不阻塞。
	libraryDownload  studioJob[string]
	libraryVersion   uint64
	libraryApplied   uint64
	modelDownload    studioJob[string]
	modelVersion     uint64
	modelApplied     uint64
	downloadProgress modelDownloadProgress
	downloadStage    string
	downloadSpec     cutout.Spec
	downloadDir      string

	// probe 是预览任务：参数变化后重新推理。跳跃先经过 key 比较，相同参数不会重跑。
	probe        studioJob[cutoutPreviewResult]
	probeVersion uint64
	probeApplied uint64
	preview      *cutoutPreviewResult
	previewBusy  bool
	previewErr   string
	previewKey   string

	// 纯 Go 后期换底与证件照造型参数（复用 lastPreviewMask 毫秒级刷新，无需重跑 ONNX）。
	bgMode       int // 0=透明, 1=纯色, 2=渐变
	bgColor      s.Color
	bgHex        string
	bgToColor    s.Color
	bgToHex      string
	idPreset     int // 0=原尺寸, 1=1寸, 2=2寸, 3=电商方图
	printSheet   bool
	autoTrim     bool
	outlineWidth float64
	outlineColor s.Color
	outlineHex   string
	shadow       bool
	outFormat    int // 0=png, 1=jpg, 2=webp (only active when bgMode > 0)
}

// cutoutPreviewResult 是一次预览的产物。
//
// image 是可以在画布上直接画的 image.Image；界面只在覆盖率与尺寸上做判断，
// 不持有 myui 的任何跨帧对象。
type cutoutPreviewResult struct {
	image    image.Image
	coverage float64
	width    int
	height   int
}

func (t *CutoutTool) ID() string         { return ToolCutout }
func (t *CutoutTool) Name() string       { return "智能抠图" }
func (t *CutoutTool) Icon() *icons.Glyph { return icons.Scissors() }

func (t *CutoutTool) ensure() {
	if t.model == "" {
		t.model = cutout.DefaultModel().Name
	}
	if !t.initialised {
		t.editor.size = 4
		defaults := cutout.DefaultOptions()
		t.feather = defaults.Feather
		t.despill = defaults.Despill
		t.bgHex = "#438EDB"
		t.bgColor = colorOf(t.bgHex)
		t.bgToHex = "#FFFFFF"
		t.bgToColor = colorOf(t.bgToHex)
		t.outlineHex = "#FFFFFF"
		t.outlineColor = colorOf(t.outlineHex)
		t.initialised = true
	}
}

func (t *CutoutTool) styleOptions() engine.CutoutStyleOptions {
	modes := []string{"transparent", "solid", "gradient"}
	presets := []string{"", "1inch", "2inch", "square"}
	outlineHex := t.outlineHex
	if outlineHex == "" {
		outlineHex = "#FFFFFF"
	}
	return engine.CutoutStyleOptions{
		BackgroundMode: modes[t.bgMode%len(modes)],
		BackgroundHex:  t.bgHex,
		BackgroundTo:   t.bgToHex,
		IDPhotoPreset:  presets[t.idPreset%len(presets)],
		PrintSheet:     t.printSheet && (t.idPreset == 1 || t.idPreset == 2),
		AutoTrim:       t.autoTrim,
		OutlineWidth:   int(t.outlineWidth),
		OutlineHex:     outlineHex,
		Shadow:         t.shadow,
	}
}

// spec 返回当前选中的模型规格。
func (t *CutoutTool) spec() (cutout.Spec, bool) { return cutout.Find(t.model) }

// Panel 绘制参数区。
func (t *CutoutTool) Panel(a *App) {
	t.ensure()
	st := styles()
	type previewWatch struct {
		path       string
		rev, items uint64
	}
	myui.Watch(func() previewWatch {
		return previewWatch{a.previewPathSig.Get(), t.libraryDownload.changed() + t.modelDownload.changed() + t.probe.changed() + uint64(a.panelRev()) + uint64(a.settingsRevSig.Get()), a.itemsRevSig.Get()}
	}, func(_, _ previewWatch) {
		t.refreshState(a)
		t.applyDownloads(a)
		t.applyPreview(a)
	})

	sectionCard("抠图场景", func() {
		models := cutout.Downloadable()
		if len(models) == 0 {
			warnAlert("当前版本没有可下载的抠图模型")
			return
		}
		// 按档位分组展示：用户选模型时想的是「要多快」或「要多准」，而不是模型
		// 文件名。每组一行分段控件，档位名在前，模型名在后。
		for _, tier := range []cutout.Tier{cutout.TierLight, cutout.TierBalanced, cutout.TierQuality, cutout.TierFine, cutout.TierPortrait} {
			group := cutout.ByTier(tier)
			if len(group) == 0 {
				continue
			}
			labels := make([]string, 0, len(group))
			for _, spec := range group {
				labels = append(labels, spec.Label)
			}
			// 一档只有一个模型时，分段控件会画成一个孤零零的按钮，看起来像占位。
			// 单模型按场景选择，右侧保留模型名。
			if len(group) == 1 {
				spec := group[0]
				activeFn := func() bool {
					_ = a.panelRev()
					return spec.Name == t.model
				}
				button := myui.ButtonBase().Style(
					s.Width(s.Fill),
					s.Height(34),
					s.Radius(st.RadiusControl),
					s.Cursor(s.CursorPointer),
					s.Padding(0, 12, 0, 12),
					s.BorderWidth(1),
					motionPressedScale(0.985),
					motionAttr(springTapAttr),
					s.Dynamic(func() s.Attr {
						if activeFn() {
							return s.Of(s.Background(st.BrandSoft), s.BorderColor(st.Brand))
						}
						return s.Of(
							s.Background(st.Recessed),
							s.BorderColor(st.Divider),
							s.Hover(s.Background(st.CardHover), s.BorderColor(st.Brand)),
						)
					}),
				).Tooltip(tier.Label() + " · " + spec.Purpose)
				button.OnClick(func() {
					t.model = spec.Name
					a.bumpPanel()
				})
				button.Children(func() {
					myui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						scene := map[cutout.Tier]string{cutout.TierLight: "批量商品图", cutout.TierBalanced: "通用照片", cutout.TierQuality: "复杂边缘", cutout.TierFine: "超精细轮廓", cutout.TierPortrait: "人物肖像"}[tier]
						myui.Text(scene).Style(
							s.FontSize(12.5),
							s.FontWeight(600),
							s.TextColor(func() s.Color {
								if activeFn() {
									return st.BrandText
								}
								return st.Text
							}),
						)
						myui.Spacer().Style(s.Grow(1))
						myui.Text(spec.Label).Style(s.FontSize(11.5), s.TextColor(st.TextDim))
					})
				})
				continue
			}
			// 只有当当前模型属于这一档时，本行才显示为选中项；否则给 -1。
			row := -1
			for index, spec := range group {
				if spec.Name == t.model {
					row = index
				}
			}
			myui.Column().Style(s.Gap(5)).Children(func() {
				label(tier.Label() + " · " + group[0].Purpose)
				segmentedOn(&row, labels, func(chosen int) {
					if chosen >= 0 && chosen < len(group) {
						t.model = group[chosen].Name
					}
				})
			})
			myui.Watch(func() int { return a.panelRev() }, func(_, _ int) {
				next := -1
				for i, spec := range group {
					if spec.Name == t.model {
						next = i
						break
					}
				}
				if row != next {
					row = next
					a.activePanelScope.syncAll()
				}
			})
		}
		myui.Dynamic(func() {
			_ = a.panelRev()
			_ = t.libraryDownload.changed()
			_ = t.modelDownload.changed()
			_ = a.settingsRevSig.Get()
			spec, _ := t.spec()
			t.statusCard(a, st, spec)
		})
	})

	sectionCard("边缘", func() {
		myui.Dynamic(func() {
			_ = t.probe.changed()
			_ = a.panelRev()
			_ = a.previewPathSig.Get()
			if t.previewErr != "" {
				warnAlert(t.previewErr)
			} else if t.previewBusy {
				myui.Text("正在生成蒙版…").Style(s.FontSize(11), s.TextColor(st.TextSub))
			}
		})
		t.editor.controls(a, st)
		sliderRow("羽化", &t.feather, 0, 4, 0.5, "%.1f px")
		switchField(&t.advanced, "高级选项")
		myui.Show(func() bool { _ = a.panelRev(); return t.advanced }, func() {
			revealBlock("cutout-advanced", func() {
				sliderRow("边缘去色", &t.despill, 0, 100, 5, "%.0f%%")
				sliderRow("二值化阈值", &t.threshold, 0, 255, 1, "%.0f")
				myui.Show(func() bool { _ = a.panelRev(); return t.threshold > 0 }, func() {
					warnAlert("非零阈值会硬化边缘")
				})
			})
		})
	})

	sectionCard("换底与造型", func() {
		segmented(&t.bgMode, []string{"透明", "纯色", "渐变"})
		myui.Show(func() bool { _ = a.panelRev(); return t.bgMode > 0 }, func() {
			revealBlock("cutout-bg-colors", func() {
				// 证件照一键底色预设
				idColors := []struct{ label, hex string }{
					{"证件蓝", "#438EDB"}, {"证件红", "#D92121"}, {"纯白", "#FFFFFF"}, {"深灰", "#1F2937"},
				}
				myui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(4, s.Fr(1))), s.Gap(6)).Children(func() {
					for _, ic := range idColors {
						entry := ic
						btn := myui.ButtonBase().Key("cutout-bg-"+entry.label).Style(
							s.Width(s.Fill), s.Height(28), s.Radius(st.RadiusPill),
							s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
							s.Background(colorOf(entry.hex)), s.BorderWidth(1), s.BorderColor(st.Divider),
							motionPressedScale(0.95), motionAttr(springTapAttr),
						).Label(entry.label).OnClick(func() {
							t.bgHex = entry.hex
							t.bgColor = colorOf(entry.hex)
							a.syncPanelControls()
							a.bumpPanel()
						})
						btn.Children(func() {
							fg := s.RGB(255, 255, 255)
							if entry.hex == "#FFFFFF" {
								fg = s.RGB(31, 41, 55)
							}
							myui.Text(entry.label).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(fg))
						})
					}
				})
				colorFieldOn(&t.bgColor, func(_ s.Color, h string) { t.bgHex = h })
				myui.Show(func() bool { _ = a.panelRev(); return t.bgMode == 2 }, func() {
					colorFieldOn(&t.bgToColor, func(_ s.Color, h string) { t.bgToHex = h })
				})
			})
		})
		segmented(&t.idPreset, []string{"原尺寸", "1寸证件", "2寸证件", "电商方图"})
		myui.Show(func() bool { _ = a.panelRev(); return t.idPreset == 1 || t.idPreset == 2 }, func() {
			revealBlock("cutout-print-sheet", func() {
				switchField(&t.printSheet, "6 寸冲印排版")
			})
		})
		switchField(&t.autoTrim, "裁去透明边")
		switchField(&t.shadow, "柔和投影")
		sliderRow("贴纸白边", &t.outlineWidth, 0, 20, 1, "%.0f px")
		myui.Show(func() bool { _ = a.panelRev(); return t.outlineWidth > 0 }, func() {
			revealBlock("cutout-outline-col", func() {
				labeledColorFieldOn("描边颜色", &t.outlineColor, func(_ s.Color, h string) { t.outlineHex = h })
			})
		})
	})

	sectionCard("输出", func() {
		myui.Dynamic(func() {
			_ = a.panelRev()
			if t.bgMode == 0 {
				metricRow(st, "格式", "PNG（透明）")
				return
			}
			segmented(&t.outFormat, []string{"PNG", "JPG", "WebP"})
		})
	})
}

// statusCard 画安装状态与一键下载。
func (t *CutoutTool) statusCard(a *App, st style, spec cutout.Spec) {
	if spec.Name == "ben3" {
		myui.Text("建议预留 5 GB 可用内存").Style(s.FontSize(11), s.TextColor(st.TextSub))
		compactGhostButton(st, "查看 DINOv3 使用限制", icons.Info(), func() {
			if err := mygo.Shell.OpenExternal("https://github.com/facebookresearch/dinov3/blob/6876159a11b4df116f30f667f8c9888617df0751/LICENSE.md"); err != nil {
				a.SetStatus(err.Error())
			}
		})
	}
	library, libraryErr := cutout.LibraryFor()
	_, libraryBusy, libraryErrDownload := t.libraryDownload.snapshot()
	_, modelBusy, modelErr := t.modelDownload.snapshot()
	ready := t.state.LibraryReady && t.state.Models[spec.Name]

	switch {
	case libraryErr != nil:
		warnAlert(libraryErr.Error())
		return
	case ready:
		metricRow(st, "状态", "已就绪")
		metricRow(st, "模型大小", fmt.Sprintf("%.1f MB", float64(spec.Size)/(1<<20)))
		return
	}

	metricRow(st, "状态", "组件未安装")
	metricRow(st, "所需下载", t.downloadSummary(spec, library))

	// 进度：下载中显示阶段与已接收字节，结束后由 applyDownloads 清空。
	if libraryBusy || modelBusy {
		received := t.downloadProgress.received.Load()
		total := t.downloadProgress.total.Load()
		message := fmt.Sprintf("%s：%s", t.downloadStage, humanSize(received))
		if total > 0 {
			message += " / " + humanSize(total)
		}
		myui.Text(message).Style(s.FontSize(11), s.TextColor(st.TextSub))
		compactGhostButton(st, "取消下载", icons.X(), func() {
			t.libraryDownload.cancelRequest()
			t.modelDownload.cancelRequest()
		})
		return
	}

	myui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		caption := "一键下载"
		if libraryErrDownload != nil || (modelErr != nil && t.downloadSpec.Name == spec.Name) {
			caption = "重试下载"
		}
		a.ghostButton(st, caption, icons.Download(), func() { t.download("", a, spec) })
	})
}

// downloadSummary 是一行「要下载什么」。
func (t *CutoutTool) downloadSummary(spec cutout.Spec, library cutout.Library) string {
	parts := make([]string, 0, 2)
	if !t.state.LibraryReady {
		parts = append(parts, fmt.Sprintf("运行库 %.0f MB", float64(library.Size)/(1<<20)))
	}
	if !t.state.Models[spec.Name] {
		parts = append(parts, fmt.Sprintf("模型 %.0f MB", float64(spec.Size)/(1<<20)))
	}
	if len(parts) == 0 {
		return "无"
	}
	return strings.Join(parts, " + ")
}

// libraryPath 返回动态库的安装路径。
func (t *CutoutTool) libraryPath(a *App) string {
	library, err := cutout.LibraryFor()
	if err != nil {
		return ""
	}
	return cutout.LibraryPath(a.Settings.AIModelsDir, library)
}

// modelPath 返回所选模型的安装路径。
func (t *CutoutTool) modelPath(a *App, spec cutout.Spec) string {
	return cutout.ModelPath(a.Settings.AIModelsDir, spec.Name)
}

// download 启动一次「一键下载」：把运行库与模型一次装完。
//
// 行为与 AI 高清放大页对齐：用户只点一次，且不需要选路径、不需要手动导入清单。
// 内部仍然分两步（先运行库后模型），因为模型会话依赖运行库；但对外是一个动作，
// 且断在哪一步就在那一步继续。
func (t *CutoutTool) download(_ string, a *App, spec cutout.Spec) {
	modelsDir := a.Settings.AIModelsDir
	if strings.TrimSpace(modelsDir) == "" {
		a.SetStatus("未配置模型目录")
		return
	}
	// 与 AI 高清放大、缓存清理共用同一条互斥规则：批处理、清理进行中不启动
	// 下载，否则解包与写盘会互相踩。
	if a.IsRunning() || a.cacheCleaning.Load() {
		a.SetStatus("正在处理或清理，请稍后下载")
		return
	}
	if _, busy, _ := t.libraryDownload.snapshot(); busy {
		return
	}
	if _, busy, _ := t.modelDownload.snapshot(); busy {
		return
	}
	// 已全部就位时不再重复下载；重新下载要由用户先删目录，与 upscale 口径一致。
	if t.state.LibraryReady && t.state.Models[spec.Name] {
		a.SetStatus("组件已就绪")
		return
	}
	options := cutout.DownloadOptions{
		Source:    a.Settings.AIModelSource,
		Mirror:    a.Settings.AIModelMirror,
		ProxyMode: a.Settings.AIModelProxyMode,
		ProxyURL:  a.Settings.AIModelProxyURL,
	}
	// 从第一步开始：applyDownloads 会在运行库装好后自动接着装模型。
	t.downloadSpec, t.downloadDir = spec, modelsDir
	t.downloadStage = "正在下载 ONNX Runtime"
	t.downloadProgress = modelDownloadProgress{}
	t.libraryVersion++
	version := t.libraryVersion
	libraryPath := ""
	if t.state.LibraryReady {
		libraryPath = t.libraryPath(a)
	}
	t.libraryDownload.request(a, fmt.Sprint(version), func(ctx context.Context) (string, error) {
		if libraryPath != "" {
			return libraryPath, nil
		}
		return cutout.DownloadLibrary(ctx, modelsDir, options, t.reportProgress(a))
	})
}

// reportProgress 返回交给下载器的进度回调。
func (t *CutoutTool) reportProgress(a *App) func(int64, int64) {
	var lastTick atomic.Int64
	return func(received, total int64) {
		if total > 0 {
			t.downloadProgress.total.Store(total)
		}
		t.downloadProgress.received.Store(received)
		now := time.Now().UnixNano()
		prev := lastTick.Load()
		if now-prev >= int64(80*time.Millisecond) && lastTick.CompareAndSwap(prev, now) {
			a.post(func() { a.bumpPanel() })
		}
	}
}

// applyDownloads 处理下载进度。运行库装好后自动接着下载模型，所以对外只是一个
// 「一键下载」动作。
//
// 链式两步不能合并成一个 goroutine：两步都是独立的 studioJob，各有取消与过期
// 语义；在这里衔接可以复用同一套取消，也能在运行库失败时准确停在第一步。
func (t *CutoutTool) applyDownloads(a *App) {
	path, busy, err := t.libraryDownload.snapshot()
	if t.libraryVersion != t.libraryApplied && !busy {
		t.libraryApplied = t.libraryVersion
		switch {
		case err != nil:
			a.SetStatus("运行库下载失败：" + err.Error())
		case path != "":
			t.stateLoaded = false
			spec := t.downloadSpec
			if t.downloadDir != a.Settings.AIModelsDir {
				a.SetStatus("模型目录已更改，请重新下载")
				return
			}
			// 运行库到位后立刻接着下模型，用户不必再点一次。
			t.state.LibraryReady = true
			if !t.state.Models[spec.Name] {
				t.downloadStage = "正在下载 " + spec.Label
				t.downloadProgress = modelDownloadProgress{}
				t.modelVersion++
				version := t.modelVersion
				name := spec.Name
				options := t.downloadOptions(a)
				modelsDir := a.Settings.AIModelsDir
				t.modelDownload.request(a, fmt.Sprint(version), func(ctx context.Context) (string, error) {
					return cutout.DownloadModel(ctx, modelsDir, name, options, t.reportProgress(a))
				})
			}
		}
	}
	modelPath, modelBusy, modelErr := t.modelDownload.snapshot()
	if t.modelVersion != t.modelApplied && !modelBusy {
		t.modelApplied = t.modelVersion
		if modelErr != nil {
			a.SetStatus("模型下载失败：" + modelErr.Error())
		} else if modelPath != "" {
			t.stateLoaded = false
			// 模型刚换过，旧会话必须失效；否则新文件会被旧会话继续使用。
			t.previewKey = ""
			a.SetStatus("抠图组件已就绪")
		}
	}
}

// downloadOptions 把设置页的下载源与代理翻成下载器参数。
func (t *CutoutTool) downloadOptions(a *App) cutout.DownloadOptions {
	return cutout.DownloadOptions{
		Source:    a.Settings.AIModelSource,
		Mirror:    a.Settings.AIModelMirror,
		ProxyMode: a.Settings.AIModelProxyMode,
		ProxyURL:  a.Settings.AIModelProxyURL,
	}
}

// refreshState 按需重读安装状态。键里带上模型目录，用户改目录后自动刷新。
func (t *CutoutTool) refreshState(a *App) {
	key := a.Settings.AIModelsDir
	if t.stateLoaded && t.stateKey == key {
		return
	}
	t.state = cutout.Inspect(key)
	t.stateKey = key
	t.stateLoaded = true
}

// PreviewCaption 是预览区上方的短说明。
func (t *CutoutTool) PreviewCaption(a *App) string {
	spec, ok := t.spec()
	if !ok {
		return "抠图结果"
	}
	if t.preview != nil {
		return fmt.Sprintf("%s · 主体 %.0f%%", spec.Label, t.preview.coverage*100)
	}
	if !t.state.LibraryReady || !t.state.Models[spec.Name] {
		return "组件未安装"
	}
	return spec.Label
}

// applyPreview 在参数或图片变化时重新推理。
//
// key 只能含真正影响输出的因素。旧实现把 probeVersion 拼进了 key，而它每帧
// 自增，于是每帧都算作「参数变了」，预览任务从不命中缓存，推理一直重跑——
// 拖一下滑块能卡成幻灯片。
//
// 刷新安装状态是必要的：下载完成后的第一帧必须看到 ready 从 false 变 true。
func (t *CutoutTool) applyPreview(a *App) {
	t.refreshState(a)
	spec, ok := t.spec()
	if !ok {
		return
	}
	libraryPath := t.libraryPath(a)
	modelPath := t.modelPath(a, spec)
	// 三个条件缺一不可：动态库就位、模型就位、当前选中了一张图。
	ready := libraryPath != "" && t.state.LibraryReady && t.state.Models[spec.Name]
	source := a.selectedPreviewPath()
	styleOpts := t.styleOptions()
	_, item := a.previewBatchItem(source)
	id := editID(item)
	if t.editor.id != id {
		t.editor.id = id
		t.editor.pending = nil
		t.preview = nil
	}
	strokes := t.editor.edits[id]
	maskOnly := t.editor.maskOnly
	if maskOnly || t.editor.mode != 0 {
		styleOpts = engine.CutoutStyleOptions{}
	}
	key := fmt.Sprintf("%s|%s|%s|%.3f|%.1f|%.0f|%t|%#v",
		source, libraryPath, modelPath, t.feather, t.despill, t.threshold, ready, styleOpts)
	key += fmt.Sprintf("|%d|%d|%t|%d", item.Size, item.ModTimeNS, maskOnly, t.editor.revision)

	// key 只决定「要不要开一个新任务」。取结果必须每帧都做：旧实现在 key 相同时
	// 直接返回，于是任务完成后永远没有人去读它的结果——预览永远停在「正在计算」。
	if key != t.previewKey {
		t.previewKey = key
		t.previewErr = ""
		if !ready || source == "" {
			t.probe.reset()
			a.setStudioPreview(ToolCutout, nil)
			t.preview, t.previewErr = nil, ""
			t.previewBusy = false
			return
		}
		if t.preview == nil {
			a.setStudioPreview(ToolCutout, nil)
		}
		feather, despill, threshold := t.feather, t.despill, int(t.threshold)
		if _, _, err := t.probe.request(a, key, func(ctx context.Context) (cutoutPreviewResult, error) {
			image, coverage, previewErr := engine.CutoutPreview(ctx, engine.CutoutRequest{
				Strokes:     strokes,
				InputPath:   source,
				LibraryPath: libraryPath,
				ModelPath:   modelPath,
				ModelName:   spec.Name,
				Feather:     feather,
				Despill:     despill,
				Threshold:   threshold,
				Style:       styleOpts,
			})
			if previewErr != nil {
				return cutoutPreviewResult{}, previewErr
			}
			bounds := image.Bounds()
			image = fitForPreview(image)
			if maskOnly {
				image = alphaView(image)
			}
			return cutoutPreviewResult{
				image:    image,
				coverage: coverage,
				width:    bounds.Dx(),
				height:   bounds.Dy(),
			}, nil
		}); err != nil {
			t.preview, t.previewErr = nil, err.Error()
			return
		}
	}
	if !ready || source == "" {
		return
	}

	// 每帧都把任务当前的状态同步到页面上。
	result, busy, err := t.probe.snapshot()
	t.previewBusy = busy
	if err != nil {
		t.previewErr = err.Error()
		t.preview = nil
		a.setStudioPreview(ToolCutout, nil)
		return
	}
	if result.image != nil {
		t.previewErr = ""
		t.preview = &result
		a.setStudioPreview(ToolCutout, result.image)
	}
}

// Run 是「开始处理」。输出固定为透明 PNG。
func (t *CutoutTool) Run(a *App) {
	t.ensure()
	spec, ok := t.spec()
	if !ok {
		a.SetStatus("先选择抠图模型")
		a.finishRun()
		return
	}
	libraryPath := t.libraryPath(a)
	t.refreshState(a)
	if libraryPath == "" || !t.state.LibraryReady {
		a.SetStatus("先下载 ONNX Runtime 组件")
		a.finishRun()
		return
	}
	if !t.state.Models[spec.Name] {
		a.SetStatus("先下载抠图模型")
		a.finishRun()
		return
	}
	modelPath := t.modelPath(a, spec)
	// 抠图是内存与算力密集的推理，批处理固定并发 1：多个会话同时跑会把内存峰值
	// 推向不可控，而串行在整批上并不慢多少。
	request := engine.CutoutRequest{
		LibraryPath: libraryPath,
		ModelPath:   modelPath,
		ModelName:   spec.Name,
		Feather:     t.feather,
		Despill:     t.despill,
		Threshold:   int(t.threshold),
		Style:       t.styleOptions(),
	}
	ext := "png"
	if t.bgMode > 0 {
		exts := []string{"png", "jpg", "webp"}
		ext = exts[t.outFormat%len(exts)]
	}
	edits := maps.Clone(t.editor.edits)
	a.runOutputBatchWithConcurrency("抠图", 1, func(index int, item batch.Item) (string, engine.Result) {
		out, skipped := a.outputPathFor(item, "cutout", ext, index+1)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(ctx context.Context, _ int, item batch.Item, out string) engine.Result {
		one := request
		one.Strokes = edits[editID(item)]
		one.InputPath, one.OutputPath = item.Path, out
		return engine.CutoutContext(ctx, one)
	})
}
