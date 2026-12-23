package ui

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/engine"
)

func TestQueuePartialRunAndNavigation(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	inputs := seedInputs(t, a, 3)
	waitForPreview(t, a, inputs[0])
	tt := myui.NewTesterWith(a.View, 960, 620, myui.TesterOptions{ReduceMotion: true})
	tt.Frame()
	a.Start()
	waitForRun(t, a)
	assertAllOK(t, a)
	before := a.queueableOutputs()
	a.selectPreview(inputs[1])
	waitForPreview(t, a, inputs[1])
	a.StartSingle()
	waitForRun(t, a)
	assertAllOK(t, a)
	after := a.queueableOutputs()
	if len(after) != 3 || after[0] != before[0] || after[2] != before[2] {
		t.Fatalf("单图重导影响其他行 %v", after)
	}
	a.Sync()
	tt.Frame()
	if err := tt.Click("完成"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.browserInputRows()) != 3 || a.fileFilter == 0 {
		t.Fatal("完成筛选未生效")
	}
	a.openTool(a.toolIndex(ToolCrop))
	tt.Frame()
	if a.fileFilter != 0 || len(a.browserInputRows()) != 3 {
		t.Fatal("跨页保留了筛选")
	}
}

func TestQueueLiveRetryAndFilter(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	inputs := seedInputs(t, a, 2)
	waitForPreview(t, a, inputs[0])
	tt := myui.NewTesterWith(a.View, 1440, 900, myui.TesterOptions{ReduceMotion: true})
	tt.Frame()
	if err := os.Rename(inputs[1], inputs[1]+".bak"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(a.actionLabel()); err != nil {
		t.Fatal(err)
	}
	waitForRun(t, a)
	a.Sync()
	tt.Frame()
	tt.Frame()
	if !tt.HasText("重试失败(1)") {
		t.Fatalf("失败后没有重试入口 %v", statuses(a))
	}
	if err := os.Rename(inputs[1]+".bak", inputs[1]); err != nil {
		t.Fatal(err)
	}
	a.fileFilter = 2
	a.fileFilterSig.Set(2)
	a.startFiltered()
	waitForRun(t, a)
	if a.failedInputCount() != 1 {
		t.Fatal("筛选运行误处理失败项")
	}
	a.retryFailed()
	waitForRun(t, a)
	assertAllOK(t, a)
}

func TestQueueGridAtomicReplacement(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	seedInputs(t, a, 1)
	grid := useTool(t, a, "宫格切图").(*GridTool)
	grid.ensure()
	grid.grid = 3
	input := a.Session.Snapshot()[0]
	a.Start()
	waitForRun(t, a)
	outputs := a.queueableOutputs()
	if len(outputs) != 9 {
		t.Fatalf("切片数量 %d", len(outputs))
	}
	last := outputs[8]
	if err := os.Rename(last, last+".bak"); err != nil {
		t.Fatal(err)
	}
	a.sendOutputsToQueue()
	if a.Session.Len() != 1 || a.Session.Snapshot()[0].Path != input.Path {
		t.Fatal("缺少结果时覆盖原队列")
	}
	if err := os.Rename(last+".bak", last); err != nil {
		t.Fatal(err)
	}
	a.sendOutputsToQueue()
	area := 0
	for _, r := range a.Session.Snapshot() {
		area += r.Width * r.Height
	}
	if a.Session.Len() != 9 || area != input.Width*input.Height || len(a.queueableOutputs()) != 0 {
		t.Fatalf("队列数量 %d，切片总面积 %d", a.Session.Len(), area)
	}
}

func TestRecipeExactZeroAndPreviewScope(t *testing.T) {
	p := &PipelineTool{}
	if err := p.ImportParams([]byte("{}")); err != nil || p.trimTol != 10 || p.ssRadius != 14 {
		t.Fatal("缺失参数没有恢复默认值")
	}
	p.ensure()
	p.ssEnabled = true
	p.ssRadius = 0
	p.trimTol = 0
	p.cropEnabled = true
	p.cropAnchor = "tl"
	raw, err := json.Marshal(p.config())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.ImportParams(raw); err != nil {
		t.Fatal(err)
	}
	p.previewStep = 2
	c := p.previewConfig()
	if c.ScreenshotEnabled || !c.CropEnabled || c.CropAnchor != "tl" || !p.config().ScreenshotEnabled || p.ssRadius != 0 || p.trimTol != 0 {
		t.Fatalf("分步预览改变配置 %+v", p.config())
	}
	d := &DedupeTool{}
	if err := d.ImportParams([]byte("{\"threshold\":0}")); err != nil {
		t.Fatal(err)
	}
	param, _ := d.ExportParams()
	if param.(dedupeParams).Threshold != 0 {
		t.Fatal("查重阈值被重置")
	}
}

func TestPreciseZoomAndGIFDefaults(t *testing.T) {
	factor := func(delta float32) float64 { return zoomFactor(myui.ScrollEvent{DY: delta, Precise: true}) }
	if math.Abs(math.Pow(factor(-1), 10)-factor(-10)) > 1e-8 || factor(-1) > 1.01 {
		t.Fatal("精细滚动不连续")
	}
	a := newTestApp(t)
	defer a.CancelStudioWork()
	tool := useTool(t, a, "GIF 工具").(*GIFTool)
	tool.ensure()
	tt := myui.NewTester(a.View, 960, 620)
	tt.Frame()
	if tool.videoMaxSide != 360 {
		t.Fatalf("最长边变为 %g", tool.videoMaxSide)
	}
}

func TestDedupeSelectionAndUndo(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	paths := seedInputs(t, a, 2)
	d := useTool(t, a, "重复图查重").(*DedupeTool)
	d.scanned = a.Session.Snapshot()
	rep := engine.DedupeReport{Groups: []engine.DedupeGroup{{Items: []engine.DedupeItem{{Path: paths[0], Recommend: true}, {Path: paths[1]}}}}}
	if len(d.removalPaths(rep)) != 0 {
		t.Fatal("相似图默认移出")
	}
	d.keep = map[int]string{0: paths[1]}
	d.removeDuplicates(a, rep)
	if a.Session.Len() != 1 || a.Session.Snapshot()[0].Path != paths[1] {
		t.Fatal("保留图选择无效")
	}
	tt := myui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("撤销移出"); err != nil {
		t.Fatal(err)
	}
	if a.Session.Len() != 2 || a.Session.Snapshot()[0].Path != paths[0] {
		t.Fatal("撤销顺序错误")
	}
}

func TestPDFPreviewNavigationAndQuickTools(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	a.Settings.HomePinned = []string{ToolPDF}
	a.rememberTool(a.toolIndex(ToolGrid))
	if !slices.Equal(a.quickTools()[:2], []string{ToolPDF, ToolGrid}) {
		t.Fatal("快捷顺序错误")
	}
	inputs := seedInputs(t, a, 5)
	waitForPreview(t, a, inputs[0])
	pdf := useTool(t, a, "转 PDF").(*PDFTool)
	pdf.ensure()
	pdf.layout = "custom"
	pdf.rows = 2
	pdf.cols = 2
	tt := myui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("下一页"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectedPreviewPath() != inputs[4] || !tt.HasText("第 2 / 2 页") {
		t.Fatalf("拼版翻页错误 %s", a.selectedPreviewPath())
	}
}

func TestStudioPortableProject(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	path := seedInputs(t, a, 1)[0]
	dir := t.TempDir()
	file := filepath.Join(dir, "画布.iflow")
	layer := engine.CanvasLayer{Visible: true, Kind: engine.LayerImage, Path: path, W: 120, H: 90, Opacity: 1}
	snap := studioSnapshot{Width: 400, Height: 300, BgHex: "#FFFFFF", Layers: []engine.CanvasLayer{layer, layer}}
	if err := saveStudioProject(context.Background(), file, snap); err != nil {
		t.Fatal(err)
	}
	if snap.Layers[0].Path != path {
		t.Fatal("保存改变了原图层")
	}
	if err := os.Rename(path, path+".bak"); err != nil {
		t.Fatal(err)
	}
	got, err := loadStudioProject(context.Background(), file, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Layers[0].Path == path || got.Layers[0].Path != got.Layers[1].Path {
		t.Fatal("工程未复用内置素材")
	}
	again, err := loadStudioProject(context.Background(), file, dir)
	if err != nil || again.Layers[0].Path != got.Layers[0].Path {
		t.Fatal("重复打开工程未复用素材", err)
	}
	if _, err := engine.RenderCanvas(engine.CanvasRequest{Layers: got.Layers, Width: 400, Height: 300}); err != nil {
		t.Fatal(err)
	}
}

func TestCompressionPreviewEncoding(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	path := seedInputs(t, a, 1)[0]
	req := engine.CompressRequest{InputPath: path, OutputPath: filepath.Join(t.TempDir(), "out.jpg"), Format: "jpg", Quality: 43}
	preview, _, n, format, err := engine.CompressionPreview(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	engine.Compress(req)
	st, err := os.Stat(req.OutputPath)
	if err != nil {
		t.Fatal(err)
	}
	if format != "jpg" || st.Size() != n || preview == nil {
		t.Fatalf("编码预览和导出不一致 %s %d %d", format, n, st.Size())
	}
}

func TestIndividualCropAndSeams(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	inputs := seedInputs(t, a, 2)
	waitForPreview(t, a, inputs[0])
	crop := useTool(t, a, "图片裁剪").(*CropTool)
	crop.ensure()
	crop.individual = true
	crop.frames = map[string][4]float64{inputs[0]: {0, 0, .5, 1}, inputs[1]: {0, 0, 1, .5}}
	a.Start()
	waitForRun(t, a)
	assertAllOK(t, a)
	outputs := a.queueableOutputs()
	w0, h0, _, e0 := probeInput(outputs[0])
	w1, h1, _, e1 := probeInput(outputs[1])
	if e0 != nil || e1 != nil || w0 >= w1 || h0 <= h1 {
		t.Fatalf("逐图裁剪结果 %d×%d 和 %d×%d", w0, h0, w1, h1)
	}
	var seams []int
	img, ovs, err := engine.RenderStitchPreview(context.Background(), engine.StitchRequest{InputPaths: inputs, SmartOverlap: true, KeepSeams: []bool{true}, PreviewSeams: func(ys []int) { seams = ys }}, 120)
	if err != nil || len(ovs) != 1 || ovs[0] != 0 || len(seams) != 1 || seams[0] != 90 || img.Bounds().Dy() != 180 {
		t.Fatalf("关闭去重后接缝异常 %v %v %v", seams, ovs, err)
	}
}

func TestExplicitSliderValueSurvivesMount(t *testing.T) {
	v := 377.0
	tt := myui.NewTester(func() { sliderRow("最长边", &v, 160, 1280, 40, "%.0f px") }, 420, 140)
	tt.Frame()
	if v != 377 {
		t.Fatalf("挂载改变了原参数 %g", v)
	}
}

func TestPaletteNameAndFiles(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	seedInputs(t, a, 1)
	pal := useTool(t, a, "色彩提取").(*PaletteTool)
	pal.name = " 湖畔 / 晚霞 "
	if pal.palettePrefix() != "湖畔-晚霞" {
		t.Fatal(pal.palettePrefix())
	}
	a.Start()
	waitForRun(t, a)
	assertAllOK(t, a)
	if outputs := a.queueableOutputs(); len(outputs) != 1 || !strings.HasPrefix(filepath.Base(outputs[0]), "湖畔-晚霞-") {
		t.Fatalf("导出文件缺少色板名 %v", outputs)
	}
	data, err := pal.ExportParams()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	var restored PaletteTool
	if err = restored.ImportParams(raw); err != nil || restored.name != pal.name {
		t.Fatal("色板名未恢复", err)
	}
}

func TestAnalysisQueueSwitchAndLateResult(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	paths := seedInputs(t, a, 3)
	waitForPreview(t, a, paths[0])
	page := useTool(t, a, "图像分析").(*AnalysisTool)
	tt := myui.NewTester(a.View, 1440, 900)
	tt.Frame()
	waitInspection(t, tt, func() bool { return page.busy })
	for _, path := range paths[1:] {
		a.selectPreview(path)
		a.Sync()
		tt.Frame()
	}
	waitInspection(t, tt, func() bool { return page.busy })
	if page.path != paths[2] || page.sample == nil {
		t.Fatalf("分析未跟随队列 %s", page.path)
	}
	page.analyse(a, paths[1])
	a.openTool(a.toolIndex(ToolCompress))
	a.SetStatus("检查压缩")
	waitInspection(t, tt, func() bool { return page.busy })
	if a.StatusLine() != "检查压缩" {
		t.Fatal(a.StatusLine())
	}
}
