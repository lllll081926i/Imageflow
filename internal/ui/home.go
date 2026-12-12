package ui

// home.go is the landing page.
//
// Twenty-five rows in a column is a list to read, not a place to start. The landing
// page answers "what can this app do" with the four things a user actually needs at
// that moment: a search box, the tools they open most, the tools grouped by task,
// and the state of the optional components. It shows the same groups, in the same
// order, as the sidebar — one information architecture, two ways into it.

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/cutout"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
)

// homeFavourites is the quick row: the pages an ordinary user opens to get one task
// done. It is a fixed list rather than a frequency counter on purpose — a counter
// with no data would show an arbitrary six, and inventing one is worse than
// choosing six that cover the common jobs.
var homeFavourites = []string{
	ToolCompress, ToolConvert, ToolCrop, ToolCollage, ToolScreenshot, ToolGrade,
}

// homePage is the landing view.
func (a *App) homePage(st style) {
	a.ensureSignals()
	c := myui.Current()
	sizeReader := c.Size()
	colsAttr := s.Dynamic(func() s.Attr {
		n := 3
		if w := sizeReader.Get().Width; w > 0 && w < 1180 {
			n = 2
		}
		return s.Columns(s.Repeat(n, s.Fr(1)))
	})

	myui.Watch(func() string { return a.searchQuerySig.Get() }, func(q, _ string) {
		a.searchQuery = q
	})

	card := myui.Column().Style(
		s.Grow(1),
		s.Height(s.Fill),
		s.Radius(st.RadiusCard),
		s.Background(st.Card),
		s.BorderWidth(1),
		s.BorderColor(st.Divider),
		s.Shadow(s.BoxShadow{X: 0, Y: 2, Blur: 12, Spread: 0, Color: s.RGBA(0, 0, 0, 0.04)}),
		s.Overflow(s.Clip),
	).Label("首页").Key("home")
	myui.Shortcut(myui.Cmd, myui.KeyK, func() { a.homeSearchFocus.Focus() })
	myui.Shortcut(0, myui.KeyEscape, func() {
		if a.searchQuerySig.Peek() != "" {
			a.searchQuery = ""
			a.searchQuerySig.Set("")
		}
	})
	card.Children(func() {
		myui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			myui.Column().Style(s.Width(s.Fill), s.Padding(22, 24, 24, 24), s.Gap(18)).Children(func() {
				a.homeHeader(st)
				a.homeSearch(st)
				hasQuery := func() bool { return strings.TrimSpace(a.searchQuerySig.Get()) != "" }
				myui.Show(hasQuery, func() {
					a.homeSearchResults(st, colsAttr)
				})
				myui.Show(func() bool { return !hasQuery() }, func() {
					a.homeFavouriteRow(st, colsAttr)
					a.homeGroups(st, colsAttr)
					a.homeComponentState(st)
				})
			})
		})
	})
}

// homeHeader 显示产品名称与工具数量。
func (a *App) homeHeader(st style) {
	myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
		if mark := logoBitmap(logoHomeSize); mark != nil {
			myui.Image(mark).Fit(myui.Contain).Style(s.Width(logoHomeSize), s.Height(logoHomeSize))
		}
		myui.Column().Style(s.Gap(2)).Children(func() {
			myui.Text("ImageFlow").Style(s.FontSize(22), s.FontWeight(700), s.TextColor(st.Text))
			myui.Text("一站式本地图像处理工作台").Style(s.FontSize(12), s.TextColor(st.TextSub))
		})
		myui.Spacer().Style(s.Grow(1))
		statusPill(fmt.Sprintf("%d 个工具", len(a.Tools)), st.Brand)
	})
}

// homeSearch 仅搜索首页工具卡片。
func (a *App) homeSearch(st style) {
	focused := myui.NewSignal(false)
	row := myui.Row().Style(
		s.Width(s.Fill),
		s.Height(46),
		s.Padding(0, 14, 0, 14),
		s.Gap(10),
		s.Align(s.Center),
		s.Radius(st.RadiusControl),
		s.BorderWidth(1),
		s.Dynamic(func() s.Attr {
			if focused.Get() {
				return s.Of(
					s.Background(st.Card),
					s.BorderColor(st.Brand),
					s.Shadow(s.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 2, Color: s.RGBA(st.Brand.R, st.Brand.G, st.Brand.B, 0.14)}),
				)
			}
			return s.Of(
				s.Background(st.Recessed),
				s.BorderColor(st.Divider),
				s.Hover(s.BorderColor(st.TextDim)),
			)
		}),
	)
	row.Children(func() {
		myui.Icon(lucide.Search()).Style(
			s.Width(17),
			s.Height(17),
			s.TextColor(func() s.Color {
				if focused.Get() {
					return st.Brand
				}
				return st.TextDim
			}),
		)
		myui.TextInput(a.searchQuerySig).
			Placeholder("搜索工具名称或关键词（如 压缩、遮盖、拼图）").
			Style(
				s.Grow(1),
				s.Height(42),
				s.BorderWidth(0),
				s.BorderColor(s.RGBA(0, 0, 0, 0)),
				s.Background(s.RGBA(0, 0, 0, 0)),
				s.FontSize(14),
				s.PlaceholderColor(st.TextDim),
			).
			FocusRing(false).
			Ref(&a.homeSearchFocus).
			OnFocus(func(on bool) { focused.Set(on) })

		hasQuery := func() bool { return strings.TrimSpace(a.searchQuerySig.Get()) != "" }
		myui.Show(hasQuery, func() {
			a.ghostButton(st, "清除", lucide.X(), func() {
				a.searchQuery = ""
				a.searchQuerySig.Set("")
			})
		})
		myui.Show(func() bool { return !hasQuery() }, func() {
			myui.Row().Style(s.Padding(3, 7, 3, 7), s.Radius(6), s.Background(st.Card), s.BorderWidth(1), s.BorderColor(st.Divider)).Children(func() {
				myui.Text("Ctrl+K").Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(st.TextDim))
			})
		})
	})
}

// homeSearchResults lists the tools a query matches, ranked.
func (a *App) homeSearchResults(st style, colsAttr s.Attr) {
	myui.Dynamic(func() {
		_ = a.searchQuerySig.Get()
		matches := a.matchedTools()
		if len(matches) == 0 {
			stateAlert("没有匹配的工具", st.Warning, lucide.Info())
			return
		}
		myui.Textf("找到 %d 个工具", len(matches)).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(st.TextSub))
		myui.Box().Style(s.Width(s.Fill), colsAttr, s.GapX(14), s.GapY(14)).Children(func() {
			for _, idx := range matches {
				a.homeToolCard(st, idx)
			}
		})
	})
}

// homeFavouriteRow is the quick row of the six most common jobs.
func (a *App) homeFavouriteRow(st style, colsAttr s.Attr) {
	sectionTitleWithHint(st, "常用", "高频日常任务直达", len(homeFavourites))
	myui.Box().Style(s.Width(s.Fill), colsAttr, s.GapX(14), s.GapY(14)).Children(func() {
		for _, id := range homeFavourites {
			idx := a.toolIndex(id)
			if idx < 0 {
				continue
			}
			a.homeToolCard(st, idx)
		}
	})
}

// homeGroups renders every group with its tools, matching the sidebar's sections.
func (a *App) homeGroups(st style, colsAttr s.Attr) {
	myui.DynamicOn(a.railOrderRev.Get, func(_ int) {
		for _, group := range toolGroups {
			tools := a.toolsInGroup(group.Key)
			if len(tools) == 0 {
				continue
			}
			sectionTitleIcon(st, group.Icon(), group.Label, group.Hint, len(tools))
			myui.Box().Style(s.Width(s.Fill), colsAttr, s.GapX(14), s.GapY(14)).Children(func() {
				for _, idx := range tools {
					a.homeToolCard(st, idx)
				}
			})
		}
	})
}

// toolsInGroup lists one group's tools in the saved sidebar order.
func (a *App) toolsInGroup(key string) []int {
	out := make([]int, 0, 8)
	for _, idx := range a.railOrderSnapshot() {
		if idx < 0 || idx >= len(a.Tools) {
			continue
		}
		if toolGroupKey(a.Tools[idx]) == key {
			out = append(out, idx)
		}
	}
	return out
}

func (a *App) homeColumns() int {
	if a.windowWidth > 0 && a.windowWidth < 1180 {
		return 2
	}
	return 3
}

// homeToolCard 显示可点击的工具图标、名称与用途摘要。
func (a *App) homeToolCard(st style, idx int) {
	tool := a.Tools[idx]
	hovered := myui.NewSignal(false)
	card := myui.ButtonBase().Key("home-card-"+tool.ID()).Style(
		s.Width(s.Fill),
		s.MinHeight(132),
		s.Padding(16, 18, 16, 18),
		s.Gap(10),
		s.Radius(st.RadiusPanel),
		s.Direction(s.Vertical),
		s.Align(s.Start),
		s.Background(st.Card),
		s.BorderWidth(1),
		s.BorderColor(st.Divider),
		s.Cursor(s.CursorPointer),
		s.Hover(
			s.Background(st.CardHover),
			s.BorderColor(st.Brand),
			s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 16, Spread: 0, Color: s.RGBA(0, 0, 0, 0.07)}),
		),
		motionAttr(s.Hover(s.Y(-2.5), s.Scale(1.01))),
		s.Pressed(
			s.Background(st.Recessed),
			s.BorderColor(st.BrandDeep),
		),
		motionPressedScale(0.985),
		motionAttr(springTapAttr),
	).Group().Label(tool.Name()).
		FocusRingColor(st.Brand).FocusRingOffset(2).
		OnHover(func(in bool) { hovered.Set(in) })
	card.Children(func() {
		myui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			myui.Row().Style(
				s.Width(40), s.Height(40), s.NoShrink(true),
				s.Radius(st.RadiusControl), s.Justify(s.Center), s.Align(s.Center),
				s.Background(featureTintPlate(idx, st)),
				motionAttr(s.Of(
					myui.Animate(&myui.Transition{Animation: elasticSpring, Pose: true, Colors: true}),
					s.GroupHover(s.Scale(1.08), s.Rotate(-3)),
				)),
			).Children(func() {
				if icon := tool.Icon(); icon != nil {
					myui.Icon(icon).Style(s.Width(21), s.Height(21), s.TextColor(featureTint(idx, st)))
				}
			})
			myui.Spacer().Style(s.Grow(1))
			myui.Icon(lucide.ArrowUpRight()).Style(
				s.Width(15),
				s.Height(15),
				s.TextColor(func() s.Color {
					if hovered.Get() {
						return st.Brand
					}
					return st.Divider
				}),
			)
		})
		myui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			myui.Text(tool.Name()).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(st.Text), s.SingleLine(true))
			if summary := toolSummary[tool.ID()]; summary != "" {
				myui.Text(summary).Style(s.FontSize(11.5), s.LineHeight(1.45), s.TextColor(st.TextSub))
			}
		})
	})
	card.OnClick(func() {
		a.openTool(idx)
	})
}

// openTool switches to a page. The landing page closes, the search clears, and the
// sidebar's group for that page opens, so the user can see where they landed.
func (a *App) openTool(idx int) {
	if idx < 0 || idx >= len(a.Tools) {
		return
	}
	if a.Active != idx && a.Active >= 0 && a.Active < len(a.Tools) && a.Tools[a.Active].ID() == ToolCutout {
		// 离开智能抠图页时释放缓存的大分辨率源图与蒙版，降低常驻内存。
		cutout.ClearPreviewCache()
	}
	a.Active = idx
	a.ShowHome = false
	a.ShowSettings = false
	a.searchQuery = ""
	group := toolGroupKey(a.Tools[idx])
	if a.collapsedGroups[group] {
		a.collapsedGroups[group] = false
		a.persistCollapsedGroups()
		a.bumpRailOrder()
	}
	a.railRevealTool = idx
	a.Sync()
	a.Invalidate()
}

// homeComponentState states, on the landing page, whether the optional AI component
// is installed. It is the honest counterpart of the AI card below it: a user who
// clicks 放大 and finds "组件未安装" should have been told here first.
func (a *App) homeComponentState(st style) {
	myui.Dynamic(func() {
		_ = a.panelRev()
		_ = a.settingsRevSig.Get()
		upscaleTint := st.TextDim
		upscaleText := "AI 高清放大：尚未检查"
		cutoutTint := st.TextDim
		cutoutText := "智能抠图：未检查"
		for _, tool := range a.Tools {
			switch page := tool.(type) {
			case *UpscaleTool:
				if page.env.Available {
					upscaleTint = st.Success
					upscaleText = "AI 高清放大：引擎可用"
				} else if page.detected {
					upscaleText = "AI 高清放大：未就绪"
					if page.busy {
						upscaleText = "AI 高清放大：正在检查"
					}
				}
			case *CutoutTool:
				readyModels := 0
				for _, ok := range page.state.Models {
					if ok {
						readyModels++
					}
				}
				switch {
				case page.state.LibraryReady && readyModels > 0:
					cutoutTint = st.Success
					cutoutText = fmt.Sprintf("智能抠图：已就绪（%d 个模型）", readyModels)
				case page.state.LibraryReady:
					cutoutTint = st.Warning
					cutoutText = "智能抠图：缺少模型"
				case readyModels > 0:
					cutoutTint = st.Warning
					cutoutText = "智能抠图：缺少运行库"
				default:
					cutoutText = "智能抠图：未安装"
				}
			}
		}
		myui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Padding(10, 14, 10, 14), s.Gap(10), s.Align(s.Center), s.Radius(st.RadiusControl), s.Background(st.Section), s.BorderWidth(1), s.BorderColor(st.DividerTop)).Children(func() {
			myui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
				myui.Icon(lucide.Sparkles()).Style(s.Width(14), s.Height(14), s.TextColor(upscaleTint))
				myui.Text(upscaleText).Style(s.FontSize(11.5), s.TextColor(st.TextSub))
			})
			myui.Row().Style(s.Width(1), s.Height(12), s.Background(st.Divider))
			myui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
				myui.Icon(lucide.Scissors()).Style(s.Width(14), s.Height(14), s.TextColor(cutoutTint))
				myui.Text(cutoutText).Style(s.FontSize(11.5), s.TextColor(st.TextSub))
			})
			myui.Spacer().Style(s.Grow(1))
			a.ghostButton(st, "AI 放大", lucide.ArrowUpRight(), func() { a.openTool(a.toolIndex(ToolUpscale)) })
			a.ghostButton(st, "智能抠图", lucide.ArrowUpRight(), func() { a.openTool(a.toolIndex(ToolCutout)) })
		})
	})
}

// upscaleAvailable reports whether the AI page found a usable engine. It reads the
// page's own cached probe so the landing page never spawns a process.
func (a *App) upscaleAvailable() bool {
	for _, tool := range a.Tools {
		if page, ok := tool.(*UpscaleTool); ok {
			return page.env.Available
		}
	}
	return false
}

// sectionTitleWithHint 显示分组标题与副标题。
func sectionTitleWithHint(st style, title, hint string, count int) {
	myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		myui.Row().Style(s.Width(3), s.Height(14), s.Radius(2), s.Background(st.Brand))
		myui.Text(title).Style(s.FontSize(14), s.FontWeight(700), s.TextColor(st.Text))
		if hint != "" {
			myui.Text(hint).Style(s.FontSize(11.5), s.TextColor(st.TextDim), s.SingleLine(true))
		}
		myui.Spacer().Style(s.Grow(1))
		if count > 0 {
			myui.Textf("%d 项", count).Style(s.FontSize(11), s.TextColor(st.TextDim))
		}
	})
}

// sectionTitleIcon is the same heading with a glyph, used for the group sections.
func sectionTitleIcon(st style, icon *myui.SVG, title, hint string, count int) {
	myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9), s.Padding(4, 0, 0, 0)).Children(func() {
		myui.Row().Style(s.Width(28), s.Height(28), s.Radius(st.RadiusPill), s.Justify(s.Center), s.Align(s.Center), s.Background(st.BrandSoft)).Children(func() {
			myui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(st.Brand))
		})
		myui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
			myui.Text(title).Style(s.FontSize(14), s.FontWeight(700), s.TextColor(st.Text))
			if hint != "" {
				myui.Text(hint).Style(s.FontSize(11), s.TextColor(st.TextDim), s.SingleLine(true))
			}
		})
		if count > 0 {
			myui.Textf("%d 项", count).Style(s.FontSize(11), s.TextColor(st.TextDim))
		}
	})
}

// homeEntry is the sidebar's route back to the landing page.
func (a *App) homeEntry(st style, labelAlphaFn func() float32) {
	a.railFooterItem(st, "rail-home", lucide.House(), "首页", func() bool {
		return a.showHomeSig.Get() && !a.showSettingsSig.Get()
	}, labelAlphaFn, func() {
		a.ShowHome = true
		a.ShowSettings = false
		a.searchQuery = ""
		a.Sync()
	})
}
