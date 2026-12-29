package ui

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/cutout"
	"github.com/lllll081926i/imageflow-go/internal/icons"
	"github.com/lllll081926i/imageflow-go/internal/settings"
)

var homeFavourites = []string{
	ToolCompress, ToolConvert, ToolResize, ToolCollage, ToolCutout, ToolWatermark,
}

// 查询和选中项只属于当前首页。切换结果时保留插画与输入焦点。
type homeSearch struct {
	all     *myui.Signal[bool]
	cursor  *myui.Signal[int]
	matches *myui.Memo[[]int]
	cards   []myui.Element
}

func (a *App) homePage(st style) {
	a.ensureSignals()
	size := myui.Current().Size()
	search := &homeSearch{all: myui.NewSignal(false), cursor: myui.NewSignal(0)}
	search.matches = myui.NewMemoFunc(func() []int {
		q := a.searchQuerySig.Get()
		if !search.all.Get() && strings.TrimSpace(q) == "" {
			return nil
		}
		_ = a.railOrderRev.Get()
		return a.matchHomeTools(q)
	}, func(x, y []int) bool { return (x == nil) == (y == nil) && slices.Equal(x, y) })
	scroll := a.scrollState("home")
	// 初次挂载由 TrackScroll 恢复滚动位置，仅在用户改变查询后回到顶部。
	previousQuery := a.searchQuerySig.Peek()
	myui.Watch(a.searchQuerySig.Get, func(q, _ string) {
		a.searchQuery = q
		if q == previousQuery {
			return
		}
		previousQuery = q
		search.cursor.Set(0)
		search.all.Set(false)
		scroll.ScrollTo(0, 0)
	})
	myui.Watch(search.all.Get, func(all, was bool) {
		if all != was {
			search.cursor.Set(0)
			scroll.ScrollTo(0, 0)
		}
	})
	edit := myui.NewSignal(false)
	ctx := myui.Current()
	initialStatus := true
	myui.Watch(a.statusSig.Get, func(message, _ string) {
		if initialStatus {
			initialStatus = false
			return
		}
		if strings.Contains(message, "失败") || strings.Contains(message, "跳过") || strings.HasPrefix(message, "最多固定") || strings.HasPrefix(message, "没有找到") {
			ctx.AddToast(myui.Toast{ID: "home-feedback", Title: message})
		}
	})
	myui.Column().Style(s.Grow(1), s.Height(s.Fill), s.Radius(st.RadiusCard), s.Background(st.Section),
		s.BorderWidth(1), s.BorderColor(st.Divider), s.Overflow(s.Clip)).Label("首页").Key("home").Children(func() {
		a.homePostcard(st, search)
		myui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).TrackScroll(scroll).Children(func() {
			myui.Column().Style(s.Width(s.Fill), s.Dynamic(func() s.Attr {
				sz := size.Get()
				pad := min(float32(56), sz.Width*.033)
				return s.Of(s.Padding(sz.Height*.025, pad), s.Gap(sz.Height*.026))
			})).Children(func() {
				myui.Show(func() bool { return search.matches.Get() != nil }, func() {
					a.homeSearchResults(st, search)
				}, func() {
					myui.Column().Style(s.Width(s.Fill), s.Gap(10), homeEnter()).Children(func() {
						homeHeading(st, "常用工具", func() {
							homeLink(st, "自定义", icons.SlidersHorizontal(), func() { edit.Set(true) })
							homeLink(st, "全部工具", icons.ChevronRight(), func() { search.all.Set(true); a.homeSearchFocus.Focus() })
						})
						a.homeFavouriteRow(st)
					})
					a.homeRecipes(st)
				})
			})
		})
	})
	a.homePinDialog(st, edit)
}

func homeEnter() s.Attr {
	return motionAttr(s.Of(myui.Animate(&pageSwap), s.Enter(s.Y(6), s.Opacity(.38))))
}

func homeHeading(st style, title string, actions func()) {
	myui.Row().Style(s.Width(s.Fill), s.Height(30), s.Align(s.Center), s.Gap(10)).Children(func() {
		myui.Text(title).Style(s.FontSize(18), s.FontWeight(700), s.TextColor(st.Text))
		myui.Spacer().Style(s.Grow(1))
		actions()
	})
}

func homeLink(st style, text string, glyph *icons.Glyph, click func()) {
	btn := myui.ButtonBase().Label(text).Style(s.Height(30), s.Gap(6), s.Align(s.Center), s.Padding(0, 7), s.Cursor(s.CursorPointer), s.Radius(8),
		s.Hover(s.Background(st.BrandSoft)), motionAttr(springTapAttr), motionPressedScale(.97)).OnClick(click)
	btn.Children(func() {
		myui.Text(text).Style(s.FontSize(13), s.TextColor(st.BrandText), s.FontWeight(500))
		icons.View(glyph).Style(s.Width(15), s.Height(15), s.TextColor(st.BrandText))
	})
}

func (a *App) homeSearchField(st style, h *homeSearch) {
	size := myui.Current().Size()
	focused := myui.NewSignal(false)
	myui.Row().Style(s.Width(s.Fill), s.Height(func() float32 { return min(62, max(48, size.Get().Height*.066)) }), s.Align(s.Center), s.Padding(0, 12, 0, 7),
		s.Radius(15), s.Background(st.Card), s.BorderWidth(1.5), s.BorderColor(func() s.Color {
			if focused.Get() {
				return st.Brand
			}
			return st.Card
		}),
		s.Shadow(s.BoxShadow{Y: 5, Blur: 16, Color: s.RGBA(15, 42, 95, .13)}), motionAttr(springTapAttr)).Children(func() {
		field := myui.SearchField(a.searchQuerySig)
		field.Placeholder("搜索工具，试试「改大小」或「打码」").OnSubmit(func() {
			rows := h.matches.Peek()
			if i := h.cursor.Peek(); i < len(rows) {
				a.openTool(rows[i])
			}
		}).OnTextKey(func(k myui.TextKey) bool {
			if k.Mods != 0 {
				return false
			}
			if k.Key == myui.KeyEscape && h.all.Peek() {
				h.all.Set(false)
				return true
			}
			if k.Key != myui.KeyDown && k.Key != myui.KeyUp {
				return false
			}
			n := len(h.cards)
			if n == 0 || len(h.matches.Peek()) != n {
				return false
			}
			delta := 1
			if k.Key == myui.KeyUp {
				delta = -1
			}
			i := (h.cursor.Peek() + delta + n) % n
			h.cursor.Set(i)
			h.cards[i].ScrollIntoView(myui.ScrollIntoViewOptions{NearestContainer: true})
			return true
		})
		field.Style(s.Grow(1), s.Height(42), s.FontSize(15), s.TextColor(st.Text), s.PlaceholderColor(st.TextDim), s.BorderWidth(0), s.Background(st.Card)).
			FocusRing(false).Label("搜索工具").Ref(&a.homeSearchFocus).OnFocus(func(on bool) { focused.Set(on) })
		myui.Show(func() bool { return a.searchQuerySig.Get() == "" }, func() {
			myui.Text("Ctrl+K").Style(s.Padding(4, 7), s.Radius(6), s.FontSize(11), s.TextColor(st.TextSub), s.Background(st.Recessed), s.BorderWidth(1), s.BorderColor(st.Divider))
		})
	})
}

func (a *App) homeSearchResults(st style, h *homeSearch) {
	size := myui.Current().Size()
	myui.OnCleanup(func() { h.cards = nil })
	myui.Column().Style(s.Width(s.Fill), s.Gap(10), homeEnter()).Children(func() {
		myui.Dynamic(func() {
			rows := h.matches.Get()
			h.cards = make([]myui.Element, len(rows))
			title := fmt.Sprintf("找到 %d 个工具", len(rows))
			if h.all.Get() {
				title = "全部工具"
			}
			homeHeading(st, title, func() {
				if len(rows) > 0 {
					myui.Text("↑ ↓ 选择　Enter 打开").Style(s.FontSize(12), s.TextColor(st.TextSub))
				}
				homeLink(st, "返回常用", icons.X(), func() { a.searchQuerySig.Set(""); h.all.Set(false) })
			})
			if len(rows) == 0 {
				stateAlert("没有匹配的工具", st.Warning, icons.Info())
				return
			}
			myui.Box().Style(s.Width(s.Fill), s.Gap(12), s.Dynamic(func() s.Attr {
				n := 3
				if size.Get().Width < 1180 {
					n = 2
				}
				return s.Columns(s.Repeat(n, s.Fr(1)))
			})).Children(func() {
				for i, idx := range rows {
					h.cards[i] = a.homeToolCard(st, idx, func() bool { return h.cursor.Get() == i })
				}
			})
		})
	})
}

func (a *App) rememberTool(idx int) {
	id := a.Tools[idx].ID()
	a.recentTools = append([]string{id}, slices.DeleteFunc(a.recentTools, func(s string) bool { return s == id })...)
	a.recentTools = a.recentTools[:min(6, len(a.recentTools))]
}

func (a *App) quickTools() []string {
	var ids []string
	for _, group := range [][]string{a.Settings.HomePinned, a.recentTools, homeFavourites} {
		for _, id := range group {
			if a.toolIndex(id) >= 0 && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
			if len(ids) == 6 {
				return ids
			}
		}
	}
	return ids
}

func (a *App) saveHomePins(ids []string) bool {
	if err := a.Session.UpdateSettings(func(next *settings.Settings) { next.HomePinned = slices.Clone(ids) }); err != nil {
		a.SetStatus("保存常用工具失败：" + err.Error())
		return false
	}
	a.Settings.HomePinned = slices.Clone(ids)
	a.settingsBase.HomePinned = slices.Clone(ids)
	a.bumpRailOrder()
	return true
}

func (a *App) pinMenu(item myui.Element, id string) {
	item.ContextMenu(func(m *myui.Menu) {
		label := "固定到常用"
		if slices.Contains(a.Settings.HomePinned, id) {
			label = "取消固定"
		}
		m.Item(label).OnClick(func() {
			list := slices.Clone(a.Settings.HomePinned)
			if i := slices.Index(list, id); i >= 0 {
				list = slices.Delete(list, i, i+1)
			} else {
				if len(list) >= 6 {
					a.SetStatus("最多固定 6 项，请先取消一项")
					return
				}
				list = append(list, id)
			}
			a.saveHomePins(list)
		})
	})
}

func (a *App) homePinDialog(st style, open *myui.Signal[bool]) {
	size := myui.Current().Size()
	myui.Dialog(open, func(panel myui.Element) {
		panel.Style(s.Width(550), s.Gap(14), s.Padding(22), s.Background(st.Card), s.Radius(20), homeEnter()).Label("自定义常用工具")
		draft := myui.NewSignalFunc(slices.Clone(a.Settings.HomePinned), slices.Equal[[]string])
		warning := myui.NewSignal("")
		myui.Text(func() string { return fmt.Sprintf("固定常用工具　%d / 6", len(draft.Get())) }).Style(s.FontSize(18), s.FontWeight(700), s.TextColor(st.Text))
		myui.Text(func() string {
			if msg := warning.Get(); msg != "" {
				return msg
			}
			return "空位自动补充最近使用和推荐工具"
		}).Style(s.FontSize(13), s.TextColor(st.TextSub))
		myui.ScrollView().Style(s.Width(s.Fill), s.Height(func() float32 { return min(450, size.Get().Height*.55) })).Children(func() {
			myui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(6), s.Padding(3)).Children(func() {
				for _, idx := range a.railOrderSnapshot() {
					tool := a.Tools[idx]
					id := tool.ID()
					checked := func() bool { return slices.Contains(draft.Get(), id) }
					myui.ButtonBase().Label("固定 "+tool.Name()).Style(s.Width(s.Fill), s.Height(44), s.Gap(9), s.Padding(0, 12), s.Align(s.Center), s.Radius(10), s.Cursor(s.CursorPointer),
						s.Background(func() s.Color {
							if checked() {
								return st.BrandSoft
							}
							return st.Section
						}), s.Hover(s.Background(st.Recessed)), motionAttr(springTapAttr), motionPressedScale(.98)).
						OnClick(func() {
							ids := slices.Clone(draft.Peek())
							warning.Set("")
							if i := slices.Index(ids, id); i >= 0 {
								ids = slices.Delete(ids, i, i+1)
							} else if len(ids) < 6 {
								ids = append(ids, id)
							} else {
								warning.Set("已固定 6 项，请先取消一项")
								return
							}
							draft.Set(ids)
						}).Children(func() {
						icons.View(tool.Icon()).Style(s.Width(17), s.Height(17), s.TextColor(featureTint(idx, st)))
						myui.Text(tool.Name()).Style(s.Grow(1), s.FontSize(13), s.TextColor(st.Text))
						myui.Show(checked, func() { icons.View(icons.Check()).Style(s.Width(16), s.Height(16), s.TextColor(st.Brand), homeEnter()) })
					})
				}
			})
		})
		myui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			homeLink(st, "恢复自动推荐", icons.Sparkles(), func() { draft.Set(nil); warning.Set("") })
			myui.Spacer().Style(s.Grow(1))
			ghostButtonOf(st, "取消", nil, func() { open.Set(false) })
			primaryButton(st, "完成", nil, false, false, func() {
				if a.saveHomePins(draft.Peek()) {
					open.Set(false)
				} else {
					warning.Set(a.StatusLine())
				}
			})
		})
	})
}

func (a *App) homeFavouriteRow(st style) {
	myui.DynamicOn(a.railOrderRev.Get, func(int) {
		myui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(6, s.Fr(1))), s.Gap(12)).Children(func() {
			for _, id := range a.quickTools() {
				a.homeToolCard(st, a.toolIndex(id), nil)
			}
		})
	})
}

func homeTile(st style) s.Attr {
	return s.Of(s.Width(s.Fill), s.Background(st.Card), s.BorderWidth(1), s.BorderColor(st.Divider), s.Radius(16), s.Gap(10), s.Align(s.Center), s.Cursor(s.CursorPointer),
		s.Hover(s.BorderColor(st.Brand), s.Shadow(s.BoxShadow{Y: 5, Blur: 15, Color: st.CardShadow})),
		motionAttr(s.Hover(s.Y(-2))), motionPressedScale(.975), motionAttr(springTapAttr))
}

func (a *App) homeToolCard(st style, idx int, selected func() bool) myui.Element {
	tool := a.Tools[idx]
	size := myui.Current().Size()
	tile := myui.ButtonBase().Group().Style(homeTile(st)).Label(tool.Name()).FocusRingColor(st.Brand).FocusRingOffset(2).OnClick(func() { a.openTool(idx) })
	a.pinMenu(tile, tool.ID())
	if selected == nil {
		tile.Key("quick-"+tool.ID()).Style(s.Height(func() float32 { return min(156, size.Get().Height*.141) }), s.Direction(s.Vertical), s.Justify(s.Center), s.Gap(8)).Tooltip(tool.Name() + " · " + toolSummary[tool.ID()])
	} else {
		tile.Key("home-card-"+tool.ID()).Style(s.Height(80), s.Justify(s.Start), s.Padding(0, 14), s.BorderColor(func() s.Color {
			if selected() {
				return st.Brand
			}
			return st.Divider
		}))
	}
	tile.Children(func() {
		side := func() float32 {
			if selected != nil {
				return 40
			}
			return min(56, max(36, size.Get().Height*.055))
		}
		myui.Row().Style(s.Width(side), s.Height(side), s.NoShrink(true), s.Radius(13), s.Justify(s.Center), s.Align(s.Center), s.Background(featureTintPlate(idx, st)),
			motionAttr(s.Of(myui.Animate(&myui.Transition{Animation: elasticSpring, Pose: true}), s.GroupHover(s.Scale(1.09), s.Rotate(-5))))).Children(func() {
			icons.View(tool.Icon()).Style(s.Width(22), s.Height(22), s.TextColor(featureTint(idx, st)))
		})
		myui.Column().Style(s.MinWidth(0), s.Gap(4)).Children(func() {
			myui.Text(tool.Name()).Style(s.FontSize(func() float32 {
				if size.Get().Width < 1200 {
					return 13
				}
				return 15
			}), s.FontWeight(600), s.TextColor(st.Text), s.SingleLine(true))
			if selected != nil {
				myui.Text(toolSummary[tool.ID()]).Style(s.FontSize(12), s.TextColor(st.TextSub), s.SingleLine(true))
			}
		})
	})
	return tile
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
	a.rememberTool(idx)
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

// homeEntry is the sidebar's route back to the landing page.
func (a *App) homeEntry(st style, labelAlphaFn func() float32) {
	a.railFooterItem(st, "rail-home", icons.House(), "首页", func() bool {
		return a.showHomeSig.Get() && !a.showSettingsSig.Get()
	}, labelAlphaFn, func() {
		a.ShowHome = true
		a.ShowSettings = false
		a.searchQuery = ""
		a.Sync()
	})
}
