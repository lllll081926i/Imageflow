// Package ui implements the MyGo native interface of ImageFlow.
//
// settings.go keeps the tool grouping in a scrolling, responsive form:
// two independent columns on wide windows, one column on narrow windows, with
// the save action pinned at the bottom.
package ui

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	mygostyle "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"

	"github.com/lllll081926i/imageflow-go/internal/batch"
	"github.com/lllll081926i/imageflow-go/internal/engine"
	"github.com/lllll081926i/imageflow-go/internal/paths"
	"github.com/lllll081926i/imageflow-go/internal/settings"
)

// settingsSection is one grouped block. The icon plate and title stay on their
// own row, so controls scan as a form rather than as an undifferentiated list.
func settingsSection(st style, icon *icons.Glyph, title string, body func()) myui.Element {
	card := myui.Column().Style(
		mygostyle.Width(mygostyle.Fill),
		mygostyle.Gap(9),
		mygostyle.Padding(12, 14, 12, 14),
		mygostyle.Radius(st.RadiusPanel),
		mygostyle.BorderWidth(1),
		mygostyle.BorderColor(st.Divider),
		mygostyle.Background(st.Card),
		motionAttr(springCardMotionAttr),
		mygostyle.Hover(
			mygostyle.BorderColor(st.BrandSoft),
			mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 4, Blur: 12, Spread: 0, Color: st.CardShadow}),
		),
	).Group().Label(title + "分组")
	card.Children(func() {
		myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Gap(9)).Children(func() {
			myui.Row().Style(
				mygostyle.Width(28), mygostyle.Height(28),
				mygostyle.Radius(st.RadiusPill), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center),
				mygostyle.Background(st.BrandSoft),
				motionAttr(mygostyle.Of(
					myui.Animate(&myui.Transition{Animation: elasticSpring, Pose: true, Colors: true}),
					mygostyle.GroupHover(mygostyle.Scale(1.08)),
				)),
			).Children(func() {
				icons.View(icon).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(st.Brand))
			})
			myui.Text(title).Style(mygostyle.FontSize(13.5), mygostyle.FontWeight(600), mygostyle.TextColor(st.Text))
		})
		body()
	})
	return card
}

// settingsPage is the whole settings view: a header, the sections, and the
// action bar. It fills the same region the tool pages do.
func (a *App) settingsPage(st style) {
	a.ensureSignals()
	c := myui.Current()
	s := &a.Settings
	sizeReader := c.Size()
	wideMemo := myui.NewMemo(func() bool { return sizeReader.Get().Width >= 1200 })
	compactMemo := myui.NewMemo(func() bool {
		w := sizeReader.Get().Width
		return w > 0 && w < 1080
	})
	pagePadFn := func() float32 {
		if compactMemo.Get() {
			return 12
		}
		return 14
	}
	restoreRev := myui.NewSignal(0)

	card := myui.Column().Style(
		mygostyle.Grow(1),
		mygostyle.Height(mygostyle.Fill),
		mygostyle.Radius(st.RadiusCard),
		mygostyle.Background(st.Card),
		mygostyle.BorderWidth(1),
		mygostyle.BorderColor(st.Divider),
		mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 2, Blur: 12, Spread: 0, Color: mygostyle.RGBA(0, 0, 0, 0.04)}),
		mygostyle.Overflow(mygostyle.Clip),
	).Label("设置卡")
	card.Children(func() {
		myui.Row().Style(
			mygostyle.Width(mygostyle.Fill),
			mygostyle.Height(54),
			mygostyle.Dynamic(func() mygostyle.Attr {
				p := float32(14)
				if compactMemo.Get() {
					p = 12
				}
				return mygostyle.Padding(0, p, 0, p)
			}),
			mygostyle.Gap(10),
			mygostyle.Align(mygostyle.Center),
		).Children(func() {
			myui.Row().Style(mygostyle.Width(32), mygostyle.Height(32), mygostyle.Radius(st.RadiusControl), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center), mygostyle.Background(st.BrandSoft)).Children(func() {
				icons.View(icons.Settings()).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(st.Brand))
			})
			myui.Column().Style(mygostyle.Gap(1)).Children(func() {
				myui.Text("全局设置").Style(mygostyle.FontSize(15.5), mygostyle.FontWeight(600), mygostyle.TextColor(st.Text))
			})
			myui.Spacer().Style(mygostyle.Grow(1))
		})
		myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(1), mygostyle.Background(st.DividerTop))

		myui.ScrollView().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Grow(1)).TrackScroll(a.scrollState("settings")).Children(func() {
			content := myui.Column().Style(
				mygostyle.Width(mygostyle.Fill),
				mygostyle.Dynamic(func() mygostyle.Attr {
					return mygostyle.Padding(pagePadFn())
				}),
				mygostyle.Gap(10),
			)
			content.Children(func() {
				myui.Dynamic(func() {
					_ = restoreRev.Get()
					wide := wideMemo.Get()
					scope := &controlScope{onChange: func() { a.bumpPanel() }}
					a.activePanelScope = scope
					setFallbackControlScope(scope)
					myui.OnCleanup(func() {
						if a.activePanelScope == scope {
							a.activePanelScope = nil
						}
					})
					defer beginControlScope(scope)()

					if wide {
						// Independent columns keep unrelated groups from forcing one another
						// downwards, while stretching their bottom cards so both columns align.
						myui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Columns(mygostyle.Repeat(2, mygostyle.Fr(1))), mygostyle.Gap(12), mygostyle.Align(mygostyle.Stretch)).Children(func() {
							myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Gap(10)).Label("输出设置").Children(func() {
								a.settingsNaming(st, s)
								a.settingsOutput(st, s)
								a.settingsFonts(st, s)
								a.cacheSection(st)
								a.aboutSection(st).Style(mygostyle.Grow(1))
							})
							myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Gap(10)).Label("应用设置").Children(func() {
								a.settingsBehaviour(st, s)
								a.modelDownloadSettings(st, s)
								a.updatesSection(st).Style(mygostyle.Grow(1))
							})
						})
						return
					}
					myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(10)).Label("设置单列").Children(func() {
						a.settingsNaming(st, s)
						a.settingsOutput(st, s)
						a.settingsFonts(st, s)
						a.cacheSection(st)
						a.aboutSection(st)
						a.settingsBehaviour(st, s)
						a.modelDownloadSettings(st, s)
						a.updatesSection(st)
					})
				})
			})
		})
		a.settingsSaveBar(st, compactMemo, func() {
			restoreRev.Set(restoreRev.Peek() + 1)
		})
	})
}

func (a *App) settingsNaming(st style, s *settings.Settings) {
	settingsSection(st, icons.FileText(), "输出命名", func() {
		grid2(func() {
			myui.Column().Style(mygostyle.Gap(5)).Children(func() {
				label("文件名前缀")
				textField(&s.OutputPrefix, "IF")
			})
			myui.Column().Style(mygostyle.Gap(5)).Children(func() {
				label("命名模板")
				textField(&s.OutputTemplate, "{prefix}{basename}")
			})
		})
	})
}
func (a *App) settingsOutput(st style, s *settings.Settings) {
	settingsSection(st, icons.FolderOpen(), "输出位置", func() {
		myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
			myui.Row().Style(
				mygostyle.Grow(1),
				mygostyle.MinWidth(0),
				mygostyle.Overflow(mygostyle.Clip),
				mygostyle.Height(38),
				mygostyle.Padding(0, 12, 0, 12),
				mygostyle.Radius(st.RadiusControl),
				mygostyle.Align(mygostyle.Center),
				mygostyle.BorderWidth(1),
				mygostyle.BorderColor(st.Divider),
				mygostyle.Background(st.Recessed),
			).Tooltip(func() string {
				_ = a.panelRev()
				_ = a.settingsRevSig.Get()
				if s.DefaultOutputDir != "" {
					return s.DefaultOutputDir
				}
				return "与源文件同目录"
			}).Children(func() {
				myui.Text(func() string {
					_ = a.panelRev()
					_ = a.settingsRevSig.Get()
					if s.DefaultOutputDir != "" {
						return s.DefaultOutputDir
					}
					return "与源文件同目录"
				}).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.FontSize(12.5), mygostyle.TextColor(st.TextSub), mygostyle.SingleLine(true))
			})
			a.ghostButton(st, "浏览", icons.FolderOpen(), a.pickOutputDirectory)
			myui.Show(func() bool {
				_ = a.panelRev()
				_ = a.settingsRevSig.Get()
				return s.DefaultOutputDir != ""
			}, func() {
				a.ghostButton(st, "还原", icons.RotateCcw(), func() {
					s.DefaultOutputDir = ""
					a.persistSettings()
				})
			})
		})

		switchRow(st, "保留源文件夹结构", &s.PreserveFolderStructure)

		myui.Column().Style(mygostyle.Gap(6)).Children(func() {
			label("同名文件")
			strategies := []string{"rename", "overwrite", "skip"}
			selected := max(0, indexOf(strategies, string(s.ConflictStrategy)))
			segmented(&selected, []string{"自动重命名", "直接覆盖", "跳过"})
			myui.Watch(func() int { return a.panelRev() }, func(_, _ int) {
				if selected >= 0 && selected < len(strategies) {
					s.ConflictStrategy = settings.ConflictStrategy(strategies[selected])
				}
			})
		})
	})
}

func (a *App) settingsBehaviour(st style, s *settings.Settings) {
	settingsSection(st, icons.SlidersHorizontal(), "并发与行为", func() {
		concurrency := float64(s.MaxConcurrency)
		sliderRow("并发任务数", &concurrency, 1, 32, 1, "%.0f 个")
		myui.Watch(func() int { return a.panelRev() }, func(_, _ int) {
			s.MaxConcurrency = int(concurrency)
		})

		myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(1), mygostyle.Background(st.Divider), mygostyle.Margin(2, 0, 2, 0))
		switchRow(st, "完成后打开输出目录", &s.OpenOutputOnComplete)
		switchRow(st, "启动时检查更新", &s.AutoCheckUpdates)
		switchRow(st, "记住窗口位置与大小", &s.RememberWindowState)
		switchRow(st, "后台运行", &s.BackgroundRunning)
	})
}

func (a *App) updatesSection(st style) myui.Element {
	return settingsSection(st, icons.Download(), "更新", func() {
		myui.Dynamic(func() {
			_ = a.updateSig.Get()
			state := a.UpdateState()
			switch {
			case state.Busy || state.Installing:
				text := "正在检查更新…"
				if state.Installing || state.Version != "" {
					text = "正在下载并安装更新…"
				}
				myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(34), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).
					Role(myui.RoleStatus).Children(func() {
					loadingIcon(14, st.Brand)
					myui.Text(text).Style(mygostyle.FontSize(12), mygostyle.TextColor(st.TextSub))
				})
			case state.Err != "":
				tint := st.TextSub
				icon := icons.Info()
				if state.Failed {
					tint = st.Danger
					icon = icons.CircleX()
				}
				myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(10)).Children(func() {
					stateAlert(state.Err, tint, icon)
					a.ghostButton(st, "重新检查", icons.RefreshCw(), func() {
						go a.CheckUpdates(true)
					}).Style(mygostyle.AlignSelf(mygostyle.End))
				})
			case state.Version != "":
				myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(10), mygostyle.Align(mygostyle.Center)).Children(func() {
					myui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(5)).Children(func() {
						myui.Row().Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
							statusPill("可更新", st.Brand)
							myui.Text("v"+state.Version).Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.TextColor(st.Text))
						})
						if state.Notes != "" {
							firstLine := strings.SplitN(state.Notes, "\n", 2)[0]
							myui.Text(firstLine).
								Style(mygostyle.Width(mygostyle.Fill), mygostyle.FontSize(11), mygostyle.TextColor(st.TextDim), mygostyle.SingleLine(true)).
								Tooltip(state.Notes)
						}
					})
					a.ghostButton(st, "立即更新", icons.Download(), a.InstallUpdate)
				})
			default:
				text := "尚未检查更新"
				tint := st.TextDim
				icon := icons.Info()
				if state.Checked {
					text = "已是最新版本"
					tint = st.Success
					icon = icons.CircleCheck()
				}
				myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(10), mygostyle.Align(mygostyle.Center)).Children(func() {
					myui.Row().Style(mygostyle.Grow(1), mygostyle.Gap(7), mygostyle.Align(mygostyle.Center)).Children(func() {
						icons.View(icon).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(tint))
						myui.Text(text).Style(mygostyle.FontSize(12), mygostyle.TextColor(st.TextSub))
					})
					a.ghostButton(st, "检查更新", icons.RefreshCw(), func() {
						go a.CheckUpdates(true)
					})
				})
			}
		})
	})
}

func (a *App) aboutSection(st style) myui.Element {
	return settingsSection(st, icons.CircleHelp(), "关于", func() {
		// The whole block is the action: a version line that happens to be
		// clickable is not discoverable, so the row shows the repo in words and
		// carries the pointer cursor and focus ring of a button.
		row := myui.ButtonBase().Style(
			mygostyle.Width(mygostyle.Fill),
			mygostyle.Padding(10),
			mygostyle.Radius(st.RadiusControl),
			mygostyle.Gap(12),
			mygostyle.Align(mygostyle.Center),
			mygostyle.Cursor(mygostyle.CursorPointer),
			mygostyle.Hover(mygostyle.Background(st.Recessed)),
			motionAttr(springTapAttr),
		).Label("打开项目主页").
			FocusRingColor(st.Brand).FocusRingOffset(2)
		row.Children(func() {
			if mark := logoBitmap(logoAboutSize); mark != nil {
				myui.Image(mark).Fit(myui.Contain).Style(mygostyle.Width(logoAboutSize), mygostyle.Height(logoAboutSize))
			}
			myui.Column().Style(mygostyle.Grow(1), mygostyle.Gap(3)).Children(func() {
				myui.Text(appVersionLabel()).Style(mygostyle.FontSize(13), mygostyle.FontWeight(600), mygostyle.TextColor(st.Text))
				myui.Row().Style(mygostyle.Gap(5), mygostyle.Align(mygostyle.Center)).Children(func() {
					icons.View(icons.GitFork()).Style(mygostyle.Width(13), mygostyle.Height(13), mygostyle.TextColor(st.TextDim))
					myui.Text(projectRepoLabel).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(st.TextDim), mygostyle.SingleLine(true))
				})
			})
			icons.View(icons.ExternalLink()).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(st.TextDim))
		})
		row.OnClick(func() {
			a.openProjectHome()
		})
	})
}

// openProjectHome opens the project's GitHub repository in the default browser.
func (a *App) openProjectHome() {
	if err := mygo.Shell.OpenExternal(projectRepoURL); err != nil {
		a.SetStatus("无法打开浏览器：" + err.Error())
		a.Invalidate()
	}
}

// switchRow is a labelled switch. The label says what the toggle does; a second
// line explaining it again was noise on a page that already has section headings.
func switchRow(st style, title string, on *bool) {
	sig := bindControlSignal(on)
	onChange := onScopeChanged()
	myui.Watch(sig.Get, func(v, _ bool) {
		if *on != v {
			*on = v
			onChange()
		}
	})
	row := myui.Row().Style(
		mygostyle.Width(mygostyle.Fill),
		mygostyle.MinHeight(36),
		mygostyle.Padding(0, 6, 0, 6),
		mygostyle.Radius(st.RadiusPill),
		mygostyle.Align(mygostyle.Center),
		mygostyle.Gap(12),
		mygostyle.Cursor(mygostyle.CursorPointer),
		mygostyle.Hover(mygostyle.Background(st.Recessed)),
		motionAttr(springTapAttr),
	)
	row.Children(func() {
		myui.Text(title).Style(mygostyle.FontSize(12.5), mygostyle.TextColor(st.Text))
		myui.Spacer().Style(mygostyle.Grow(1))
		myui.Switch(sig, title).Label(title).FocusRingColor(st.Brand).FocusRingOffset(2)
	})
}

// settingsSaveBar keeps feedback and actions in a stable pinned area. Narrow
// windows use two rows instead of squeezing the message between two buttons.
func (a *App) settingsSaveBar(st style, compactMemo *myui.Memo[bool], onRestore func()) {
	myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(1), mygostyle.Background(st.DividerTop))
	bar := myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(10), mygostyle.Padding(12, 16, 14, 16), mygostyle.Background(st.Card))
	bar.Children(func() {
		feedback := func() {
			myui.Dynamic(func() {
				saved := a.savedFlashSig.Get()
				if saved == "" {
					return
				}
				tint := st.Success
				icon := icons.CircleCheck()
				if strings.Contains(saved, "失败") {
					tint = st.Danger
					icon = icons.CircleX()
				}
				myui.Row().Style(
					mygostyle.Width(mygostyle.Fill),
					mygostyle.MinHeight(24),
					mygostyle.Gap(7),
					mygostyle.Align(mygostyle.Center),
					motionAttr(springSoftAttr),
				).Key("settings-saved-flash").
					Role(myui.RoleStatus).Label(saved).Tooltip(saved).Children(func() {
					icons.View(icon).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.NoShrink(true), mygostyle.TextColor(tint))
					myui.Text(saved).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.FontSize(11.5), mygostyle.TextColor(tint), mygostyle.SingleLine(true))
				})
			})
		}
		actions := func(compact bool) {
			attrs := []mygostyle.Attr{mygostyle.Gap(10), mygostyle.Align(mygostyle.Center)}
			if compact {
				attrs = append(attrs, mygostyle.Width(mygostyle.Fill))
			}
			myui.Row().Style(attrs...).Children(func() {
				restore := a.ghostButton(st, "还原默认值", icons.RotateCcw(), func() {
					a.Settings = settings.Default()
					a.persistSettings()
					if onRestore != nil {
						onRestore()
					}
				})
				save := primaryButton(st, "保存设置", icons.Check(), false, false, a.persistSettings)
				if compact {
					restore.Style(mygostyle.Grow(1))
					save.Style(mygostyle.Grow(1))
				}
			})
		}
		myui.DynamicOn(compactMemo.Get, func(compact bool) {
			if compact {
				feedback()
				actions(true)
				return
			}
			myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(14), mygostyle.Align(mygostyle.Center)).Children(func() {
				myui.Column().Style(mygostyle.Grow(1)).Children(feedback)
				actions(false)
			})
		})
	})
}

// appVersionLabel is the About line's title. The packaged build carries its own
// version (mygo.json), and a plain `go build` reports the Go package's, so the
// label never claims a number the binary was not built with.
func appVersionLabel() string {
	v := mygo.App.Version()
	if v == "" {
		return "ImageFlow"
	}
	return "ImageFlow " + v
}

func (a *App) persistSettings() {
	next := a.Settings
	if err := a.Session.MergeSettings(a.settingsBase, next); err != nil {
		a.SetStatus("保存失败：" + err.Error())
		a.flashSettingsSaved("保存失败，请重试")
	} else {
		a.Settings = a.Session.SettingsSnapshot()
		a.settingsBase = a.Settings
		engine.SetExtraFontFiles(a.Settings.CustomFonts)
		a.SetStatus("设置已保存")
		a.flashSettingsSaved("设置已保存")
	}
	a.Sync()
	a.Invalidate()
}

func (a *App) settingsFonts(st style, s *settings.Settings) {
	settingsSection(st, icons.Type(), "自定义字体", func() {
		myui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6)).Children(func() {
			myui.Dynamic(func() {
				_ = a.panelRev()
				if len(s.CustomFonts) == 0 {
					myui.Text("仅使用系统字体；可添加 TTF / OTF / TTC 字体文件").Style(mygostyle.FontSize(11), mygostyle.TextColor(st.TextDim))
					return
				}
				for i, path := range s.CustomFonts {
					idx, p := i, path
					myui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
						myui.Text(filepath.Base(p)).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.FontSize(12), mygostyle.TextColor(st.Text), mygostyle.SingleLine(true)).Tooltip(p)
						a.ghostButton(st, "移除", icons.X(), func() {
							if idx >= 0 && idx < len(s.CustomFonts) {
								s.CustomFonts = append(append([]string(nil), s.CustomFonts[:idx]...), s.CustomFonts[idx+1:]...)
							}
							a.bumpPanel()
						})
					})
				}
			})
			a.ghostButton(st, "添加字体文件", icons.Plus(), func() {
				a.pickFontFile(func(path string) {
					for _, existing := range s.CustomFonts {
						if existing == path {
							return
						}
					}
					s.CustomFonts = append(s.CustomFonts, path)
					a.bumpPanel()
				})
			})
		})
	})
}

// pickFontFile opens the native file dialog and runs done with the selected font
// on the UI thread once the path has been applied.
func (a *App) pickFontFile(done func(string)) {
	if a.Window == nil {
		return
	}
	var chosen string
	a.pickInto(&chosen, func() {
		if chosen != "" {
			done(chosen)
		}
	}, mygo.OpenDialogOptions{
		Title: "选择字体文件",
		Filters: []mygo.FileFilter{{
			Name:       "字体文件",
			Extensions: []string{"ttf", "otf", "ttc", "otc"},
		}},
	})
}

func outputDirFor(s settings.Settings, item batch.Item, suffix string) string {
	base := strings.TrimSuffix(filepath.Base(item.Path), filepath.Ext(item.Path))
	target := filepath.Join(batch.OutputDirFor(s, item.Path, item.RelPath), paths.SafeName(base+suffix))
	root := s.DefaultOutputDir
	if root == "" {
		root = batch.OutputDirFor(s, item.Path, "")
	}
	if err := paths.CheckContained(root, target); err != nil {
		return ""
	}
	return target
}

func baseNameOf(inputPath string) string {
	return strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath))
}

func itemPathExt(path string) string {
	return filepath.Ext(path)
}

func openPath(path string) {
	if path == "" {
		return
	}
	if st, err := os.Stat(path); err == nil && !st.IsDir() {
		mygo.Shell.ShowItemInFolder(path)
		return
	}
	mygo.Shell.OpenPath(path)
}
