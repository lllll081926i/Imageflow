package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/icons"
)

func (a *App) queueToolbar(st style) {
	size := myui.Current().Size()
	busy := func() bool { return a.runningSig.Get() || a.importingSig.Get() }
	wide := func() bool { return size.Get().Width >= 1380 }
	layouts := []string{"列表", "网格", "紧凑"}
	myui.Row().Style(s.Width(s.Fill), s.Gap(5), s.Align(s.Center), s.Wrap(true)).Children(func() {
		filterScope := &controlScope{onChange: func() { a.fileFilterSig.Set(a.fileFilter) }}
		myui.Watch(a.fileFilterSig.Get, func(_, _ int) { filterScope.syncAll() })
		filters := []string{"全部", "失败", "完成", "待处理"}
		w := float32(182)
		if a.ActiveTool().ID() == ToolCompress {
			filters = append(filters, "超限")
			w = 216
		}
		myui.Box().Key("file-filter").Style(s.Width(w)).Children(func() {
			defer beginControlScope(filterScope)()
			segmentedSwitchCompact(&a.fileFilter, filters)
		})
		myui.Spacer().Style(s.Grow(1))
		myui.Show(wide, func() {
			myui.Box().Key("file-layout").Style(s.Width(132)).Children(func() {
				defer beginControlScope(&controlScope{onChange: func() { a.fileLayoutSig.Set(a.fileLayout) }})()
				segmentedSwitchCompact(&a.fileLayout, layouts)
			})
		})
		compactGhostButton(st, "管理", icons.ChevronDown(), nil).Menu(func(m *myui.Menu) {
			if !wide() {
				for i, v := range layouts {
					m.Item(v).Checked(a.fileLayout == i).OnClick(func() { a.fileLayout = i; a.fileLayoutSig.Set(i) })
				}
				m.Separator()
			}
			for _, item := range []struct{ label, key string }{{"按名称排序", "name"}, {"按体积排序", "size"}, {"反转顺序", "reverse"}} {
				m.Item(item.label).OnClick(func() {
					if a.IsRunning() || a.IsImporting() {
						return
					}
					a.Session.Sort(item.key)
					a.syncItems()
					a.SetStatus("已" + item.label)
				})
			}
		}).Tooltip("切换视图或调整队列顺序")
		compactGhostButton(st, "添加", icons.Plus(), nil).Menu(func(m *myui.Menu) {
			m.Item("添加文件").OnClick(a.pickFiles)
			m.Item("添加文件夹").OnClick(a.pickDirectory)
		}).Disabled(busy)
	})
	myui.DynamicOn(func() string {
		_ = a.itemsRevSig.Get()
		return fmt.Sprint(a.fileFilterSig.Get(), "/", a.failedInputCount(), "/", len(a.browserInputRows()))
	}, func(_ string) {
		n, failed := len(a.browserInputRows()), a.failedInputCount()
		each := toolSupportsSingleExport(a.ActiveTool())
		if a.fileFilter == 0 && (!each || failed == 0) {
			return
		}
		myui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
			if a.fileFilter != 0 {
				myui.Textf("显示 %d / %d", n, a.Session.Len()).Style(s.TextColor(st.TextSub), s.FontSize(11))
				compactGhostButton(st, "清除筛选", icons.X(), func() { a.fileFilter = 0; a.fileFilterSig.Set(0); a.syncPanelControls() })
			}
			myui.Spacer().Style(s.Grow(1))
			if each && failed > 0 && (a.fileFilter == 0 || a.fileFilter == 1) {
				compactGhostButton(st, fmt.Sprintf("重试失败(%d)", failed), icons.RefreshCw(), a.retryFailed).Disabled(busy)
			} else if each && n > 0 && a.fileFilter != 0 {
				compactGhostButton(st, "仅处理筛选结果", icons.Play(), a.startFiltered).Disabled(busy)
			}
		})
	})
}

func (a *App) pdfDropArea(st style, t *PDFTool) {
	update := func() { a.syncPanelControls(); a.bumpPanel() }
	myui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(12), s.Background(st.Section), s.Radius(st.RadiusPanel), s.Margin(8, 16, 16, 16)).Label("拖放区").OnFileDrop(func(files []string) {
		if len(files) != 1 || !strings.EqualFold(filepath.Ext(files[0]), ".pdf") {
			a.SetStatus("请选择一个 PDF 文档")
			return
		}
		t.extractPDF = files[0]
		update()
	}).Children(func() {
		icons.View(icons.FileText()).Style(s.Width(38), s.Height(38), s.TextColor(st.Brand))
		myui.Text(func() string { _ = a.panelRev(); return pathLabel(t.extractPDF, "拖入一个 PDF 文档") }).Style(s.FontSize(14), s.TextColor(st.Text), s.SingleLine(true))
		a.ghostButton(st, "浏览 PDF", icons.FolderOpen(), func() { a.pickPDFInto(&t.extractPDF, update) })
	})
}
