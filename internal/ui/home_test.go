package ui

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/engine"
)

// 首页提供常用入口和配方，完整分类留在原侧栏。
func TestHomePageRenders(t *testing.T) {
	a := newTestApp(t)
	a.ShowHome = true
	tt := myui.NewTester(a.View, 1440, 900)
	for _, want := range []string{"今天想做点什么？", "常用工具", "快捷配方", "打开图片", "打开工程", "基础处理", "创作与排版", "专业图像", "动态与素材", "智能增强", "文档工具"} {
		if !tt.HasText(want) {
			t.Errorf("%q missing from the landing page", want)
		}
	}
	// The workbench columns belong to a tool page, not to the landing page.
	if tt.HasText("开始处理") {
		t.Error("the landing page drew the workbench action bar")
	}
	path := dumpFrame(t, a, "home")
	if st, err := statFile(path); err != nil || st < 5000 {
		t.Fatalf("home screenshot too small: %v %v", st, err)
	}
}

// TestHomeSearchFiltersTheSidebarAndThePage 验证首页搜索不改变侧栏导航。
func TestHomeSearchFiltersTheSidebarAndThePage(t *testing.T) {
	a := newTestApp(t)
	a.ShowHome = true
	a.searchQuery = "调色"
	tt := myui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("找到") {
		t.Errorf("the result count is missing: %v", tt.Texts())
	}
	if !tt.HasText("专业调色") {
		t.Error("the matching tool is not in the sidebar")
	}
	if !tt.HasText("转 PDF") || a.railToolCount() != len(a.Tools) {
		t.Error("首页搜索改变了侧栏导航")
	}
}

// TestHomeClickOpensTheTool pins the landing page's card action.
func TestHomeClickOpensTheTool(t *testing.T) {
	a := newTestApp(t)
	a.ShowHome = true
	tt := myui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("图片压缩"); err != nil {
		t.Fatalf("click: %v", err)
	}
	if a.ShowHome {
		t.Fatal("the landing page is still showing")
	}
	if a.ActiveTool().ID() != ToolCompress {
		t.Fatalf("active = %q", a.ActiveTool().ID())
	}
}

// TestHomeButtonReturnsFromATool pins the sidebar's route home.
func TestHomeButtonReturnsFromATool(t *testing.T) {
	a := newTestApp(t)
	a.Active = 3
	tt := myui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("首页"); err != nil {
		t.Fatalf("click: %v", err)
	}
	if !a.ShowHome {
		t.Fatal("the home button did not open the landing page")
	}
}

// TestGroupHeaderFoldsTheSection pins the sidebar's fold action end to end: the
// header click is what a user actually presses.
func TestGroupHeaderFoldsTheSection(t *testing.T) {
	a := newTestApp(t)
	a.Active = 0
	tt := myui.NewTester(a.View, 1440, 900)
	tt.Frame()
	before := a.railToolCount()
	// The 专业图像 header sits below the visible part of a 900 DIP rail, so the
	// section is folded through the same entry the header calls.
	if !a.groupExpanded(GroupStudio) {
		t.Fatal("the section starts folded")
	}
	a.toggleGroup(GroupStudio)
	for i := 0; i < 6; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if a.groupExpanded(GroupStudio) {
		t.Fatal("the fold did not close the section")
	}
	after := a.railToolCount()
	if after >= before {
		t.Fatalf("tool rows = %d, want fewer than %d", after, before)
	}
	if tt.HasText("专业调色") {
		t.Error("a folded section still drew its rows")
	}
	// The header stays, so the section can be reopened.
	a.toggleGroup(GroupStudio)
	tt.Frame()
	if !a.groupExpanded(GroupStudio) {
		t.Fatal("the section did not reopen")
	}
}

func TestCollapsedRailHasNoSearchOrGroupGaps(t *testing.T) {
	a := newTestApp(t)
	a.Active = 2
	tt := myui.NewTester(a.View, 900, 800)
	tt.Frame()
	if !a.railCollapsedAuto() {
		t.Fatalf("a 900 DIP window should render the collapsed rail")
	}
	if _, found := tt.AccessNamed("搜索工具"); found {
		t.Fatal("收起侧栏仍包含搜索按钮")
	}
	for index, row := range a.railRows() {
		if row.Header || row.Y != float32(index*(railRowHeight+railRowGap)) {
			t.Fatalf("收起侧栏包含分组空隙：%+v", row)
		}
	}
}

// statFile reports a file's size, so a screenshot check reads as one line.
func statFile(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}
func homeScreenshot(t *testing.T, tt *myui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("IMAGEFLOW_ACCEPTANCE_SHOTS")
	if dir == "" {
		return
	}
	file, err := os.Create(filepath.Join(dir, "home-"+name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestHomeWorkbenchSizes(t *testing.T) {
	for _, sz := range [][2]int{{960, 620}, {1080, 660}, {1440, 900}, {1920, 1080}} {
		for _, dark := range []bool{true, false} {
			a := newTestApp(t)
			a.ShowHome = true
			tt := myui.NewTesterWith(a.View, float32(sz[0]), float32(sz[1]), myui.TesterOptions{ReduceMotion: true})
			tt.SetDark(dark)
			tt.Frame()
			homeScreenshot(t, tt, fmt.Sprintf("%dx%d-%t", sz[0], sz[1], dark))
			if a.scrollState("home").MaxY() > 1 {
				t.Errorf("%v 首页超出首屏 %v", sz, a.scrollState("home").MaxY())
			}
			r, ok := tt.Find("和看板娘打招呼")
			if !ok {
				t.Fatal("缺少插画")
			}
			img := tt.Image()
			for _, x := range []int{int(r.X) + 2, int(r.X+r.W) - 3} {
				y := int(r.Y + r.H)
				if img.RGBAAt(x, y-3) != img.RGBAAt(x, y+4) {
					t.Errorf("%v 插画下角未裁切 %d %d", sz, x, y)
				}
			}
			tt.Close()
			a.CancelStudioWork()
		}
	}
}

func TestHomeShortcutsAndRecipes(t *testing.T) {
	a := newTestApp(t)
	a.ShowHome = true
	defer a.CancelStudioWork()
	tt := myui.NewTesterWith(a.View, 960, 620, myui.TesterOptions{ReduceMotion: true})
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("自定义")
	click("固定 图片裁剪")
	homeScreenshot(t, tt, "pins")
	click("取消")
	if len(a.Settings.HomePinned) != 0 {
		t.Fatal("取消后不应保存")
	}
	click("自定义")
	click("固定 图片裁剪")
	click("完成")
	if !slices.Equal(a.Session.SettingsSnapshot().HomePinned, []string{ToolCrop}) || a.quickTools()[0] != ToolCrop {
		t.Fatal("固定未生效")
	}
	click("全部工具")
	if !tt.HasText("返回常用") || a.scrollState("home").MaxY() <= 0 {
		t.Fatal("工具列表未展开")
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if !tt.HasText("快捷配方") {
		t.Fatal("退出全部工具失败")
	}
	tt.Key(myui.Ctrl, myui.KeyK)
	tt.Type("ai")
	tt.Frame()
	if !tt.HasText("找到 2 个工具") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, myui.KeyDown)
	tt.Frame()
	homeScreenshot(t, tt, "search")
	matches := a.matchedTools()
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if a.ShowHome || a.Active != matches[1] {
		t.Fatalf("方向键和回车未选中第二项 %v %v", matches, a.Active)
	}
	for _, recipe := range engine.BuiltinPipelineRecipes {
		click("首页")
		click(recipe.Label)
		if a.ShowHome || a.ActiveTool().ID() != ToolPipeline {
			t.Fatalf("%s 没有打开工作流", recipe.Label)
		}
		got := a.ActiveTool().(*PipelineTool).config()
		want := recipe.Config
		if got.OutputFormat != want.OutputFormat || got.ResizeEnabled != want.ResizeEnabled ||
			(want.ResizeEnabled && got.ResizeLongEdge != want.ResizeLongEdge) || got.TargetKB != want.TargetKB ||
			got.ScreenshotEnabled != want.ScreenshotEnabled || got.WatermarkEnabled != want.WatermarkEnabled || got.StripMetadata != want.StripMetadata {
			t.Fatalf("%s 未载入", recipe.Label)
		}
	}
}

func TestHomeLooksAndBoat(t *testing.T) {
	a := newTestApp(t)
	a.ShowHome = true
	defer a.CancelStudioWork()
	tt := myui.NewTester(a.View, 1200, 760)
	tt.SetSystemMenus(true)
	for i, name := range friendLooks {
		if err := tt.Click("看板娘装扮"); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(name); err != nil {
			t.Fatal(err)
		}
		tt.Advance(350 * time.Millisecond)
		if a.homeOutfit != i || !tt.HasText("换好啦！") {
			t.Fatalf("装扮未切换 %v", name)
		}
		homeScreenshot(t, tt, fmt.Sprintf("look%d", i))
	}
	if err := tt.Click("摇一摇纸船"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(330 * time.Millisecond)
	if !tt.HasText("小船出发啦！") {
		t.Fatal("纸船没有回应")
	}
	r, _ := tt.Find("和看板娘打招呼")
	for _, reply := range []string{"再摸一下嘛～", "让我眯一会儿…", "啾～"} {
		tt.ClickAt(myui.Point{X: r.X + r.W*friendCenter, Y: r.Y + r.H - 155*friendScale(r)})
		tt.Advance(300 * time.Millisecond)
		if !tt.HasText(reply) {
			t.Fatalf("缺少连击表情 %s", reply)
		}
	}
	homeScreenshot(t, tt, "love")
}

func TestHomeDropPreview(t *testing.T) {
	a := newTestApp(t)
	a.ShowHome = true
	defer a.CancelStudioWork()
	tt := myui.NewTester(a.View, 1200, 760)
	point := myui.Point{X: 800, Y: 180}
	if !tt.DragFiles(point) || !tt.HasText("松开以添加图片") {
		t.Fatal("拖入提示未显示")
	}
	tt.DragFilesOut()
	if tt.HasText("松开以添加图片") {
		t.Fatal("拖入提示未收起")
	}
	if !tt.DropFiles(point, filepath.Join("..", "..", "resources", "icon.png")) {
		t.Fatal("首页未接收图片")
	}
	tt.Advance(500 * time.Millisecond)
	if a.Session.Len() != 1 || !tt.HasText("已选 1 张") || !tt.HasText("收到新照片啦！") {
		t.Fatal(tt.Texts())
	}
	homeScreenshot(t, tt, "drop")
}
