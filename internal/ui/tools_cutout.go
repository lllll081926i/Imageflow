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
	"strings"

	myui "github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"

	"github.com/lllll081926i/imageflow-go/internal/batch"
	"github.com/lllll081926i/imageflow-go/internal/cutout"
	"github.com/lllll081926i/imageflow-go/internal/engine"
)

// CutoutTool 是智能抠图页。
type CutoutTool struct {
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
	libraryDownload studioJob[string]
	libraryVersion  uint64
	libraryApplied  uint64
	modelDownload   studioJob[string]
	modelVersion    uint64
	modelApplied    uint64
	downloadProgress modelDownloadProgress
	downloadStage    string

	// probe 是预览任务：参数变化后重新推理。跳跃先经过 key 比较，相同参数不会重跑。
	probe        studioJob[cutoutPreviewResult]
	probeVersion uint64
	probeApplied uint64
	preview      *cutoutPreviewResult
	previewBusy  bool
	previewErr   string
	previewKey   string
	// verifiedModel 记住已通过哈希校验的模型路径，避免每张图重算一遍。
	verifiedModel string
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

func (t *CutoutTool) ID() string      { return ToolCutout }
func (t *CutoutTool) Name() string    { return "智能抠图" }
func (t *CutoutTool) Icon() *myui.SVG { return lucide.Scissors() }

func (t *CutoutTool) ensure() {
	if t.model == "" {
		t.model = cutout.DefaultModel().Name
	}
	if !t.initialised {
		defaults := cutout.DefaultOptions()
		t.feather = defaults.Feather
		t.despill = defaults.Despill
		t.initialised = true
	}
}

// spec 返回当前选中的模型规格。
func (t *CutoutTool) spec() (cutout.Spec, bool) { return cutout.Find(t.model) }

// Panel 绘制参数区。
func (t *CutoutTool) Panel(c *myui.Context, a *App) {
	t.ensure()
	t.refreshState(a)
	t.applyDownloads(a)
	st := styles(c)
	t.applyPreview(a)

	sectionCard(c, "模型", func() {
		models := cutout.Downloadable()
		if len(models) == 0 {
			warnAlert(c, "当前版本没有可下载的抠图模型")
			return
		}
		// 按档位分组展示：用户选模型时想的是「要多快」或「要多准」，而不是模型
		// 文件名。每组一行分段控件，档位名在前，模型名在后。
		current, _ := t.spec()
		for _, tier := range []cutout.Tier{cutout.TierLight, cutout.TierBalanced, cutout.TierQuality, cutout.TierPortrait} {
			group := cutout.ByTier(tier)
			if len(group) == 0 {
				continue
			}
			labels := make([]string, 0, len(group))
			for _, spec := range group {
				labels = append(labels, spec.Label)
			}
			// 一档只有一个模型时，分段控件会画成一个孤零零的按钮，看起来像占位。
			// 这种情况改成一行可点选的卡片：左档位名右模型名，选中时用品牌色描边。
			if len(group) == 1 {
				spec := group[0]
				active := spec.Name == current.Name
				card := myui.ButtonBase(c).FillWidth().Height(34).Radius(st.RadiusControl).
					Cursor(myui.CursorPointer).PaddingX(12).
					Tooltip(tier.Label() + " · " + spec.Purpose)
				switch {
				case active:
					card = card.Background(st.BrandSoft).Border(1, st.Brand)
				case card.Hovered():
					card = card.Background(st.CardHover).Border(1, st.Brand)
				default:
					card = card.Background(st.Recessed).Border(1, st.Divider)
				}
				tint := st.Text
				if active {
					tint = st.BrandText
				}
				button := card
				button.OnClick(func() { t.model = spec.Name })
				button.Children(func() {
					myui.Row(c).FillWidth().Gap(8).AlignItems(myui.Center).Children(func() {
						myui.Text(c, tier.Label()).FontSize(11.5).TextColor(st.TextDim)
						myui.Text(c, spec.Label).FontSize(12.5).FontWeight(600).TextColor(tint)
					})
				})
				continue
			}
			// 只有当当前模型属于这一档时，本行才显示为选中项；否则给 -1。
			//
			// 不能每行都默认选第 0 个：那样最后一个非空档位会在每一帧里把模型改回
			// 自己，用户选了其他档位也会被抢回去。
			selected := -1
			for index, spec := range group {
				if spec.Name == current.Name {
					selected = index
				}
			}
			row := selected
			chosen := -1
			myui.Column(c).Gap(5).Children(func() {
				label(c, tier.Label()+" · "+group[0].Purpose)
				segmented(c, &row, labels)
				// 控件写回 row；只有用户真正点了（row 与 selected 不同且 row 合法）
				// 才切换模型。
				if row >= 0 && row < len(group) && row != selected {
					chosen = row
				}
			})
			if chosen >= 0 {
				t.model = group[chosen].Name
				current, _ = t.spec()
			}
		}
		spec, _ := t.spec()
		if spec.Note != "" {
			myui.Text(c, spec.Note).FontSize(11).TextColor(st.TextDim)
		}
		t.statusCard(c, a, st, spec)
	})

	sectionCard(c, "边缘", func() {
		sliderRow(c, "羽化", &t.feather, 0, 4, 0.5, "%.1f px")
		switchField(c, &t.advanced, "高级选项（去白边与阈值）")
		if t.advanced {
			revealBlock(c, "cutout-advanced", func() {
				sliderRow(c, "去白边", &t.despill, 0, 100, 5, "%.0f%%")
				sliderRow(c, "二值化阈值", &t.threshold, 0, 255, 1, "%.0f")
				if t.threshold > 0 {
					warnAlert(c, "开启阈值将二值化边缘，可能损失发丝细节")
				}
			})
		}
	})

	sectionCard(c, "输出", func() {
		metricRow(c, st, "格式", "PNG（透明）")
		if t.preview != nil {
			metricRow(c, st, "主体占比", fmt.Sprintf("%.0f%%", t.preview.coverage*100))
		}
	})
}

// statusCard 画安装状态与一键下载。
func (t *CutoutTool) statusCard(c *myui.Context, a *App, st style, spec cutout.Spec) {
	library, libraryErr := cutout.LibraryFor()
	_, libraryBusy, _ := t.libraryDownload.snapshot()
	_, modelBusy, _ := t.modelDownload.snapshot()
	ready := t.state.LibraryReady && t.state.Models[spec.Name]

	switch {
	case libraryErr != nil:
		warnAlert(c, libraryErr.Error())
		return
	case ready:
		metricRow(c, st, "状态", "已就绪")
		metricRow(c, st, "ONNX Runtime", t.state.LibraryVersion)
		metricRow(c, st, "模型大小", fmt.Sprintf("%.1f MB", float64(spec.Size)/(1<<20)))
		return
	}

	metricRow(c, st, "状态", "组件未安装")
	metricRow(c, st, "所需下载", t.downloadSummary(spec, library))

	// 进度：下载中显示阶段与已接收字节，结束后由 applyDownloads 清空。
	if libraryBusy || modelBusy {
		received := t.downloadProgress.received.Load()
		total := t.downloadProgress.total.Load()
		message := fmt.Sprintf("%s：%.1f MiB", t.downloadStage, float64(received)/(1<<20))
		if total > 0 {
			message += fmt.Sprintf(" / %.1f MiB", float64(total)/(1<<20))
		}
		myui.Text(c, message).FontSize(11).TextColor(st.TextSub)
		return
	}

	myui.Row(c).FillWidth().Gap(8).Children(func() {
		a.ghostButton(c, st, "一键下载", lucide.Download(), func() { t.download("", a, spec) })
	})
	// 只提示「落在 models/<档位模型>」，不拼绝对路径：在窄参数栏里绝对路径会折成
	// 三四行。用户自定义了模型目录时，这行提示仍然准确（相对位置不变）。
	myui.Text(c, "安装到 models/"+spec.Name).FontSize(11).TextColor(st.TextDim)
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
	t.downloadStage = "正在下载 ONNX Runtime"
	t.downloadProgress = modelDownloadProgress{}
	t.libraryVersion++
	version := t.libraryVersion
	_ = options
	t.libraryDownload.request(a, fmt.Sprint(version), func(ctx context.Context) (string, error) {
		return cutout.DownloadLibrary(ctx, modelsDir, t.downloadOptions(a), t.reportProgress())
	})
}

// reportProgress 返回交给下载器的进度回调。
func (t *CutoutTool) reportProgress() func(int64, int64) {
	return func(received, total int64) {
		if total > 0 {
			t.downloadProgress.total.Store(total)
		}
		t.downloadProgress.received.Store(received)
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
			spec, _ := t.spec()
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
					return cutout.DownloadModel(ctx, modelsDir, name, options, t.reportProgress())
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
			t.verifiedModel = ""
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
	key := fmt.Sprintf("%s|%s|%s|%.3f|%.1f|%.0f|%t",
		source, libraryPath, modelPath, t.feather, t.despill, t.threshold, ready)

	// key 只决定「要不要开一个新任务」。取结果必须每帧都做：旧实现在 key 相同时
	// 直接返回，于是任务完成后永远没有人去读它的结果——预览永远停在「正在计算」。
	if key != t.previewKey {
		t.previewKey = key
		if !ready || source == "" {
			t.preview, t.previewErr = nil, ""
			t.previewBusy = false
			return
		}
		if _, _, err := t.probe.request(a, key, func(ctx context.Context) (cutoutPreviewResult, error) {
			image, coverage, previewErr := engine.CutoutPreview(ctx, engine.CutoutRequest{
				InputPath:   source,
				LibraryPath: libraryPath,
				ModelPath:   modelPath,
				ModelName:   spec.Name,
				Feather:     t.feather,
				Despill:     t.despill,
				Threshold:   int(t.threshold),
			})
			if previewErr != nil {
				return cutoutPreviewResult{}, previewErr
			}
			bounds := image.Bounds()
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
		return
	}
	if result.image != nil {
		t.previewErr = ""
		t.preview = &result
		a.SetPreview(result.image)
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
	if err := cutout.Verify(a.Settings.AIModelsDir, spec); err != nil {
		a.SetStatus(err.Error())
		a.finishRun()
		return
	}
	// 抠图是内存与算力密集的推理，批处理固定并发 1：多个会话同时跑会把内存峰值
	// 推向不可控，而串行在整批上并不慢多少。
	request := engine.CutoutRequest{
		LibraryPath: libraryPath,
		ModelPath:   modelPath,
		ModelName:   spec.Name,
		Feather:     t.feather,
		Despill:     t.despill,
		Threshold:   int(t.threshold),
	}
	a.runOutputBatchWithConcurrency("抠图", 1, func(index int, item batch.Item) (string, engine.Result) {
		out, skipped := a.outputPathFor(item, "cutout", "png", index+1)
		if skipped {
			return "", engine.Skip("目标已存在")
		}
		return out, engine.OK()
	}, func(ctx context.Context, _ int, item batch.Item, out string) engine.Result {
		one := request
		one.InputPath, one.OutputPath = item.Path, out
		return engine.CutoutContext(ctx, one)
	})
}


