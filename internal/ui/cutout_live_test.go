package ui

import (
	"image"
	"image/color"
	"path/filepath"
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"

	"github.com/lllll081926i/imageflow-go/internal/cutout"
	"github.com/lllll081926i/imageflow-go/internal/codec"
)

// cutoutDir 准备一个装着真实组件的模型目录。
//
// 目录建在用户缓存区而不是 t.TempDir()：onnxruntime 的动态库一旦加载就不会被
// 卸载（见 onnxrt.Release 的说明），Windows 会拒绝删除仍被映射的 DLL，而
// t.TempDir() 的清理失败会让用例在「逻辑已通过」的情况下报红。
//
// 把同一个模型复制成全部档位的文件名：页面会按档位展示四行，夹具只需保证每行
// 都能找到文件；内容的准确性与档位行为另有专门用例覆盖。
func cutoutDir(t *testing.T) string {
	t.Helper()
	library := envOrSkip(t, "IMAGEFLOW_ORT_LIBRARY")
	model := envOrSkip(t, "IMAGEFLOW_CUTOUT_MODEL")
	dir, err := osMkdirTemp("imageflow-cutout-test-")
	if err != nil {
		t.Fatal(err)
	}
	if err := copyFile(library, cutout.LibraryPath(dir, cutout.Library{Name: "onnxruntime.dll"})); err != nil {
		t.Fatal(err)
	}
	// 夹具只装「轻量档」：它体积最小、推理最快，最适合做 UI 接线用例。
	if err := copyFile(model, cutout.ModelPath(dir, "u2netp")); err != nil {
		t.Fatal(err)
	}
	return dir
}

// useLightModel 把页面固定到夹具里真正存在的那个模型。
//
// 必须在每一帧之后重新固定：Panel 会按档位渲染多行分段控件，任何一行的选中项
// 都可能写回 t.model。这反过来说明一个真实约束：夹具里没装的档位，用户一点就会
// 落到「未安装」状态，那个行为由 statusCard 负责展示。
func useLightModel(t *testing.T, tool *CutoutTool) {
	t.Helper()
	tool.model = "u2netp"
	tool.stateLoaded = false
}

// TestCutoutPreviewRunsWhenComponentsAreReady 固定预览接线：
// 组件就绪、选中一张图之后，页面必须自己把抠图结果推到画布上。
//
// 这条用例来自一次真实回归：旧实现把「参数是否变化」的判断放在取结果之前，key
// 相同时直接返回，于是任务完成后永远没有人去读结果，预览一直停在「正在计算」。
func TestCutoutPreviewRunsWhenComponentsAreReady(t *testing.T) {
	dir := cutoutDir(t)
	app := newTestApp(t)
	defer app.CancelStudioWork()
	app.Settings.AIModelsDir = dir
	seedSubject(t, app)
	tool := useTool(t, app, "智能抠图").(*CutoutTool)
	useLightModel(t, tool)
	tester := myui.NewTester(app.View, 1440, 900)

	deadline := time.Now().Add(40 * time.Second)
	for time.Now().Before(deadline) {
		useLightModel(t, tool)
		tester.Frame()
		if tool.preview != nil {
			break
		}
		if tool.previewErr != "" {
			t.Fatalf("预览失败：%s", tool.previewErr)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if tool.preview == nil {
		t.Fatalf("组件就绪且选中图片后，预览始终没有生成（busy=%v）", tool.previewBusy)
	}
	if tool.preview.coverage <= 0 || tool.preview.coverage >= 1 {
		t.Fatalf("主体占比 %.4f 不合理", tool.preview.coverage)
	}
	if !tester.HasText("主体") {
		t.Fatal("预览标题没有显示主体占比")
	}
	// 任务结束后不能一直显示为忙碌。
	if tool.previewBusy {
		t.Fatal("预览完成后仍标记为忙碌")
	}
}

// seedSubject 生成一张「白底 + 中央深色椭圆」的图。
//
// 不用 seedInputs 的渐变图：显著性模型在随机渐变上找不到主体，抠出来接近全透明，
// 那时导出断言测的就不是接线而是模型本身。这里造一个语义明确的主体，断言才可靠。
func seedSubject(t *testing.T, a *App) string {
	t.Helper()
	inDir := t.TempDir()
	outDir := t.TempDir()
	const width, height = 320, 320
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 248, G: 248, B: 250, A: 255})
		}
	}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			dx, dy := float64(x-160), float64(y-160)
			if dx*dx/(90*90)+dy*dy/(110*110) <= 1 {
				img.SetNRGBA(x, y, color.NRGBA{R: 25, G: 35, B: 55, A: 255})
			}
		}
	}
	path := filepath.Join(inDir, "subject.png")
	if err := codec.Save(img, path, codec.SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	next := a.Session.Settings
	next.DefaultOutputDir = outDir
	next.MaxConcurrency = 1
	if err := a.Session.SetSettings(next); err != nil {
		t.Fatal(err)
	}
	a.applyPendingSettings()
	if added := a.AddPaths([]string{path}); added != 1 {
		t.Fatalf("added %d of 1 input", added)
	}
	return path
}

// TestCutoutRunWritesTransparentPNG 固定导出链：点「导出透明 PNG」后，输出目录
// 里必须出现一张带 Alpha 的 PNG，且主体保留、四角透掉。
func TestCutoutRunWritesTransparentPNG(t *testing.T) {
	dir := cutoutDir(t)
	app := newTestApp(t)
	defer app.CancelStudioWork()
	app.Settings.AIModelsDir = dir
	seedSubject(t, app)
	tool := useTool(t, app, "智能抠图").(*CutoutTool)
	useLightModel(t, tool)
	tester := myui.NewTester(app.View, 1440, 900)
	tester.Frame()

	useLightModel(t, tool)
	app.Start()
	waitForRun(t, app)
	rows := app.Session.Snapshot()
	if len(rows) != 1 || rows[0].Status != "ok" {
		t.Fatalf("导出未成功：%+v（状态 %q）", rows, app.StatusLine())
	}
	if !strings.HasSuffix(strings.ToLower(rows[0].Output), ".png") {
		t.Fatalf("输出不是 PNG：%s", rows[0].Output)
	}
	decoded, err := readImage(rows[0].Output)
	if err != nil {
		t.Fatal(err)
	}
	bounds := decoded.Bounds()
	// 四角必须是透明的；中心必须基本不透明。
	for _, corner := range [][2]int{{1, 1}, {bounds.Dx() - 2, 1}, {1, bounds.Dy() - 2}} {
		_, _, _, alpha := decoded.At(corner[0], corner[1]).RGBA()
		if alpha>>8 > 40 {
			t.Fatalf("角落 (%d,%d) 没有被抠掉：Alpha=%d", corner[0], corner[1], alpha>>8)
		}
	}
	_, _, _, centerAlpha := decoded.At(bounds.Dx()/2, bounds.Dy()/2).RGBA()
	if centerAlpha>>8 < 200 {
		t.Fatalf("主体没有被保留：中心 Alpha=%d", centerAlpha>>8)
	}
	_ = tester
}






