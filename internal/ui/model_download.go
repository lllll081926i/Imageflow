package ui

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"
	"github.com/lllll081926i/imageflow-go/internal/netdl"
	"github.com/lllll081926i/imageflow-go/internal/settings"
	"github.com/lllll081926i/imageflow-go/internal/upscale"
)

type modelDownloadProgress struct {
	received atomic.Int64
	total    atomic.Int64
}

func (a *App) modelDownloadSettings(st style, configuration *settings.Settings) {
	settingsSection(st, icons.Download(), "AI 模型下载", func() {
		myui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			label("默认下载源")
			sources := []string{"github", "mirror"}
			source := max(0, indexOf(sources, configuration.AIModelSource))
			segmentedOn(&source, []string{"普通 GitHub", "国内加速直连"}, func(i int) {
				configuration.AIModelSource = sources[max(0, min(len(sources)-1, i))]
			})
		})
		myui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			label("国内加速 HTTPS 前缀")
			textField(&configuration.AIModelMirror, upscale.DefaultModelMirror)
		})
		myui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			label("下载代理")
			modes := []string{"system", "custom", "direct"}
			mode := max(0, indexOf(modes, configuration.AIModelProxyMode))
			segmentedOn(&mode, []string{"系统代理", "自定义代理", "不使用代理"}, func(i int) {
				configuration.AIModelProxyMode = modes[max(0, min(len(modes)-1, i))]
			})
		})
		myui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			label("代理地址（默认端口 7890）")
			textField(&configuration.AIModelProxyURL, upscale.DefaultModelProxy)
		})
		myui.Dynamic(func() {
			_ = a.sourceTestJob.changed()
			_ = a.panelRev()
			result, busy, err := a.sourceTestJob.snapshot()
			if busy {
				myui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					loadingIcon(12, st.Brand)
					myui.Text("正在测试下载源与代理…").Style(s.FontSize(11), s.TextColor(st.TextSub))
				})
			} else if err != nil {
				warnAlert("下载源连接失败：" + err.Error())
			} else if result != "" {
				stateAlert(result, st.Success, icons.CircleCheck())
			}
			a.ghostButtonState(st, "测试下载源", icons.ScanEye(), busy, busy, func() {
				opts := upscale.DownloadOptions{
					Source: configuration.AIModelSource, Mirror: configuration.AIModelMirror,
					ProxyMode: configuration.AIModelProxyMode, ProxyURL: configuration.AIModelProxyURL,
				}
				a.sourceTestSeq++
				key := fmt.Sprintf("source-test-%d", a.sourceTestSeq)
				a.sourceTestJob.request(a, key, func(ctx context.Context) (string, error) {
					return testDownloadSource(ctx, opts)
				})
				a.bumpPanel()
			})
		})
	})
}

// testDownloadSource checks the configured download source through the configured
// proxy. Any 2xx/3xx answer counts as reachable.
func testDownloadSource(ctx context.Context, opts upscale.DownloadOptions) (string, error) {
	address, err := upscale.ProbeURL(opts)
	if err != nil {
		return "", err
	}
	client, err := netdl.NewClient(netdl.ProxyOptions{
		ProxyMode: opts.ProxyMode, ProxyURL: opts.ProxyURL, DefaultProxy: upscale.DefaultModelProxy,
	})
	if err != nil {
		return "", err
	}
	probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	status, err := netdl.Probe(probeCtx, client, address)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("连接成功（HTTP %d）", status), nil
}

func modelLabel(name string) string {
	for _, model := range upscale.UpscaylModels() {
		if model.Name == name && model.Purpose != "" {
			return name + "（" + model.Purpose + "）"
		}
	}
	return name
}

type modelChoice struct {
	Name  string
	Label string
}

func (t *UpscaleTool) modelChoices() []modelChoice {
	choices := make([]modelChoice, 0, 8)
	seen := make(map[string]bool, 8)
	add := func(name string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		choices = append(choices, modelChoice{Name: name, Label: modelLabel(name)})
	}
	for _, model := range upscale.DownloadableModels() {
		add(model.Name)
	}
	for _, model := range t.env.Models {
		add(model.Name)
	}
	add(t.downloadModel)
	return choices
}

func (t *UpscaleTool) applyModelDownload(a *App) {
	model, downloading, downloadErr := t.modelDownload.snapshot()
	if t.downloadVersion != t.downloadApplied && !downloading {
		t.downloadApplied = t.downloadVersion
		if downloadErr == nil && model.Name != "" {
			t.detected = false
			a.SetStatus("模型已下载并校验：" + model.Name)
		}
	}
}

func (t *UpscaleTool) nativeScale() int {
	if scale := t.selectedModelStatus().Scale; scale > 0 {
		return scale
	}
	for _, m := range upscale.DownloadableModels() {
		if m.Name == t.downloadModel {
			return m.Scale
		}
	}
	return 4
}

func (t *UpscaleTool) downloadPanel(a *App, st style) {
	sectionCard("AI 模型", func() {
		if t.downloadModel == "" {
			t.downloadModel = upscale.DownloadableModels()[0].Name
		}
		choices := t.modelChoices()
		labels := make([]string, 0, len(choices))
		for _, choice := range choices {
			labels = append(labels, choice.Label)
		}
		current := modelLabel(t.downloadModel)
		selectFieldOn(&current, labels, false, func(chosen string) {
			for _, choice := range choices {
				if choice.Label == chosen {
					t.downloadModel = choice.Name
					t.modelName = choice.Name
					break
				}
			}
			a.bumpPanel()
		})

		myui.Dynamic(func() {
			_ = a.panelRev()
			_ = t.modelDownload.changed()
			_ = t.modelImport.changed()
			_ = t.probe.changed()
			_ = a.runningSig.Get()
			t.modelName = t.downloadModel
			model, downloading, downloadErr := t.modelDownload.snapshot()
			_, importing, _ := t.modelImport.snapshot()
			state := "已就绪"
			if blocked := t.upscaleBlock(a); blocked != "" {
				state = blocked
			}
			canDownload := t.canDownloadModel()
			status := t.selectedModelStatus()
			if t.downloadModel == upscale.Nomos2x {
				myui.Text("NomosUni Compact · Philip Hofmann · CC BY 4.0").Style(s.FontSize(11), s.TextColor(st.TextSub))
			} else if t.nativeScale() > 2 && !a.IsRunning() && !downloading && !importing {
				_ = a.previewPathSig.Get()
				_ = a.itemsRevSig.Get()
				recommended := t.scale == 2 && !t.useCustomWidth
				if path := a.selectedPreviewPath(); path != "" {
					_, item := a.previewBatchItem(path)
					if item.Width > 0 && item.Height > 0 {
						custom := 0
						if t.useCustomWidth {
							custom = int(t.customWidth)
							recommended = custom <= 2*item.Width
						}
						_, _, originalErr := upscale.PlanSize(item.Width, item.Height, t.scale, custom, t.double, t.nativeScale())
						_, _, nativeErr := upscale.PlanSize(item.Width, item.Height, t.scale, custom, t.double, 2)
						recommended = (recommended || originalErr != nil) && nativeErr == nil
					}
				}
				if recommended {
					compactGhostButton(st, "切换到原生 2×，减少中间图开销", icons.Sparkles(), func() {
						current = modelLabel(upscale.Nomos2x)
						t.downloadModel, t.modelName = upscale.Nomos2x, upscale.Nomos2x
						a.syncPanelControls()
					})
				} else if t.downloadModel == "upscayl-standard-4x" {
					myui.Text("文字截图推荐 Remacri，插画推荐 Digital Art").Style(s.FontSize(11), s.TextColor(st.TextSub))
				}
			}
			disabled := downloading || importing || a.IsRunning() || !canDownload || status.Installed && status.HashOK && t.env.Available
			myui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(8)).Children(func() {
				caption := "一键下载"
				if downloadErr != nil && !errors.Is(downloadErr, context.Canceled) && model.Name == t.downloadModel {
					caption = "重试下载"
				}
				a.ghostButtonState(st, caption, icons.Download(), disabled, false, func() { t.startModelDownload(a, a.Settings.AIModelSource) })
				myui.Text(state).Style(s.FontSize(11), s.TextColor(st.TextSub))
				if downloading {
					a.ghostButtonState(st, "取消下载", icons.X(), errors.Is(downloadErr, context.Canceled), false, func() {
						t.modelDownload.cancelRequest()
						t.modelDownload.bump(a)
					})
				}
			})
			if size := upscale.ComponentBytes(t.downloadModel); size > 0 && !disabled {
				metricRow(st, "所需下载", humanSize(size))
			}
			if !downloading && !importing && !t.busy && status.Installed && !t.env.Available && t.env.Reason != "" {
				warnAlert(t.env.Reason)
			}
			if !upscale.ComponentDownloadSupported() {
				warnAlert("当前平台暂不支持本地 AI 放大")
			}
			if downloading {
				received, total := t.downloadProgress.received.Load(), t.downloadProgress.total.Load()
				message := "下载中 " + humanSize(received)
				if total > 0 {
					message += " / " + humanSize(total)
				}
				myui.Text(message).Style(s.FontSize(11), s.TextColor(st.TextSub))
			} else if errors.Is(downloadErr, context.Canceled) {
				myui.Text("下载已取消").Style(s.FontSize(11), s.TextColor(st.TextDim))
			} else if downloadErr != nil && model.Name == t.downloadModel {
				warnAlert("模型下载失败：" + downloadErr.Error())
			}
		})
	})
}

func (t *UpscaleTool) startModelDownload(a *App, source string) {
	if a.cacheCleaning.Load() {
		a.SetStatus("正在清理缓存，请稍后下载模型")
		return
	}
	_, downloading, _ := t.modelDownload.snapshot()
	_, importing, _ := t.modelImport.snapshot()
	if downloading || importing || a.IsRunning() || !t.canDownloadModel() {
		return
	}
	configuration := a.Settings
	root, name := t.models, t.downloadModel
	t.downloadVersion++
	t.downloadProgress.received.Store(0)
	t.downloadProgress.total.Store(0)
	options := upscale.DownloadOptions{Source: source, Mirror: configuration.AIModelMirror,
		ProxyMode: configuration.AIModelProxyMode, ProxyURL: configuration.AIModelProxyURL}
	progress := &t.downloadProgress
	t.modelDownload.request(a, fmt.Sprint(t.downloadVersion), func(ctx context.Context) (upscale.Model, error) {
		return upscale.DownloadComponent(ctx, root, name, options, func(received, total int64) {
			progress.received.Store(received)
			progress.total.Store(total)
			t.modelDownload.bump(a)
			a.Invalidate()
		})
	})
	t.modelDownload.bump(a)
}
