package ui

import (
	"context"
	"fmt"
	"image"
	"log"
	"math"
	"sync"

	"github.com/disintegration/imaging"
	myui "github.com/egoist/mygo/ui"

	"github.com/lllll081926i/imageflow-go/internal/batch"
	"github.com/lllll081926i/imageflow-go/internal/cutout"
	"github.com/lllll081926i/imageflow-go/internal/engine"
)

type studioJob[Value any] struct {
	mu       sync.Mutex
	work     sync.Mutex
	key      string
	revision uint64
	value    Value
	err      error
	busy     bool
	closed   bool
	cancel   context.CancelFunc
	rev      *myui.Signal[uint64]
}

func (job *studioJob[Value]) ensureRev() *myui.Signal[uint64] {
	job.mu.Lock()
	if job.rev == nil {
		job.rev = myui.NewSignal(uint64(0))
	}
	sig := job.rev
	job.mu.Unlock()
	return sig
}

func (job *studioJob[Value]) changed() uint64 {
	return job.ensureRev().Get()
}

func (job *studioJob[Value]) bumpDirect() {
	job.mu.Lock()
	sig := job.rev
	job.mu.Unlock()
	if sig != nil {
		sig.Set(sig.Peek() + 1)
	}
}

func (job *studioJob[Value]) bump(a *App) {
	job.mu.Lock()
	sig := job.rev
	job.mu.Unlock()
	if sig == nil {
		return
	}
	update := func() { sig.Set(sig.Peek() + 1) }
	if a != nil {
		a.post(update)
		return
	}
	update()
}

func (job *studioJob[Value]) request(a *App, key string, run func(context.Context) (Value, error)) (Value, bool, error) {
	return job.requestWithApply(a, key, run, nil)
}

func (job *studioJob[Value]) requestWithApply(a *App, key string, run func(context.Context) (Value, error), onApply func(Value, error)) (Value, bool, error) {
	job.mu.Lock()
	defer job.mu.Unlock()
	if job.rev == nil {
		job.rev = myui.NewSignal(uint64(0))
	}
	if key == job.key || job.closed {
		return job.value, job.busy, job.err
	}
	if job.cancel != nil {
		job.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	job.cancel = cancel
	job.key, job.busy, job.err = key, true, nil
	job.revision++
	revision := job.revision
	var empty Value
	job.value = empty
	window := a.Window
	go func() {
		job.work.Lock()
		defer job.work.Unlock()
		var value Value
		err := ctx.Err()
		if err == nil {
			err = batch.Execute(func(_ *batch.Cancel) error {
				var err error
				value, err = run(ctx)
				return err
			}, nil)
		}
		applied := false
		job.mu.Lock()
		if job.revision == revision && !job.closed {
			if ctx.Err() != nil && err != nil {
				err = ctx.Err()
			}
			job.value, job.err, job.busy, job.cancel = value, err, false, nil
			applied = true
		}
		job.mu.Unlock()
		publish := func() {
			if applied && onApply != nil {
				job.mu.Lock()
				stillCurrent := job.revision == revision && !job.closed
				job.mu.Unlock()
				if stillCurrent {
					onApply(value, err)
				}
			}
			job.bumpDirect()
			a.bumpPanel()
			a.syncPreview()
			if window != nil {
				window.Invalidate()
			}
		}
		if window != nil {
			window.Update(publish)
		} else {
			a.post(publish)
		}
	}()
	return job.value, true, nil
}

func (job *studioJob[Value]) stop() {
	job.mu.Lock()
	if job.cancel != nil {
		job.cancel()
	}
	job.closed, job.busy = true, false
	job.mu.Unlock()
	// Drain any active worker so open file handles are closed before callers clean up temp dirs.
	job.work.Lock()
	job.work.Unlock()
}

func (job *studioJob[Value]) cancelRequest() {
	job.mu.Lock()
	defer job.mu.Unlock()
	if job.busy && job.cancel != nil {
		job.cancel()
		job.err = context.Canceled
	}
}

func (job *studioJob[Value]) reset() {
	job.mu.Lock()
	if job.cancel != nil {
		job.cancel()
	}
	var empty Value
	job.key = ""
	job.value = empty
	job.err = nil
	job.busy = false
	job.cancel = nil
	job.revision++
	sig := job.rev
	job.mu.Unlock()
	if sig != nil {
		sig.Set(sig.Peek() + 1)
	}
}

func (job *studioJob[Value]) snapshot() (Value, bool, error) {
	job.mu.Lock()
	defer job.mu.Unlock()
	return job.value, job.busy, job.err
}

func (a *App) publishStudio(publish func()) {
	a.post(publish)
}

func (a *App) requestStudioPreview(tool Tool) {
	if tool == nil {
		return
	}
	a.previewMu.Lock()
	source, version, loading := a.lastPreview, a.previewVersion, a.previewLoading
	a.previewMu.Unlock()
	if loading && tool.ID() != ToolRichText && tool.ID() != ToolStudio {
		return
	}
	var params any
	var render func(context.Context) (image.Image, error)
	switch current := tool.(type) {
	case *CropTool:
		current.ensure()
		req := current.request()
		if longest := max(req.ScaledWidth, req.ScaledHeight); longest > 2048 {
			req.ScaledWidth = max(1, req.ScaledWidth*2048/longest)
			req.ScaledHeight = max(1, req.ScaledHeight*2048/longest)
		}
		params = req
		render = func(context.Context) (image.Image, error) {
			preview := source
			if preview != nil && max(preview.Bounds().Dx(), preview.Bounds().Dy()) > 2048 {
				preview = imaging.Fit(preview, 2048, 2048, imaging.Lanczos)
			}
			return engine.RenderCropImage(preview, req)
		}
	case *IconTool:
		req := current.previewRequest()
		params = req
		render = func(context.Context) (image.Image, error) { return engine.RenderIconPreview(source, req) }
	case *MetadataTool:
		if current.mode == 1 {
			path := a.selectedPreviewPath()
			if path == "" {
				if rows := a.Session.Snapshot(); len(rows) > 0 {
					path = rows[0].Path
				}
			}
			dark := current.frameDark
			params = struct {
				Path string
				Dark bool
			}{path, dark}
			render = func(context.Context) (image.Image, error) {
				rep, _ := engine.InspectMetadata(path)
				return engine.RenderExifFrame(source, rep, dark)
			}
		} else {
			a.previewMu.Lock()
			if a.studioToolID == ToolMetadata {
				a.studioOutput = nil
				a.studioToolID = ""
				a.studioPreviewError = ""
				a.studioPreviewBusy = false
			}
			a.previewMu.Unlock()
		}
	case *StitchTool:
		rows := a.Session.Snapshot()
		if len(rows) >= 2 && !current.borderMode {
			paths := make([]string, len(rows))
			for i, r := range rows {
				paths[i] = r.Path
			}
			dir := "vertical"
			if current.vertical == 1 {
				dir = "horizontal"
			}
			req := engine.StitchRequest{
				InputPaths:  paths,
				Direction:   dir,
				Gap:         int(current.gap),
				Background:  current.background,
				TargetWidth: int(current.target), SmartOverlap: current.smartOverlap, KeepSeams: current.seamExceptions(rows),
				TrimHeaderPx: int(current.trimHeader),
				TrimFooterPx: int(current.trimFooter),
			}
			params = req
			render = func(ctx context.Context) (image.Image, error) {
				var seams []int
				req.PreviewSeams = func(ys []int) { seams = ys }
				img, _, err := engine.RenderStitchPreview(ctx, req, 640)
				if err == nil && len(seams) > 0 {
					return &stitchPreview{img, seams}, nil
				}
				return img, err
			}
		}
	case *PipelineTool:
		cfg := current.previewConfig()
		path := a.selectedPreviewPath()
		index, _ := a.previewBatchItem(path)
		params = struct {
			Config engine.PipelineConfig
			Index  int
		}{cfg, index}
		render = func(ctx context.Context) (image.Image, error) {
			return engine.RenderPipeline(ctx, source, cfg, path, index)
		}
	case *WatermarkTool:
		current.ensure()
		req := current.request()
		req.InputPath = a.selectedPreviewPath()
		idx, row := a.previewBatchItem(req.InputPath)
		req.BatchIndex = idx
		if row.Width > 0 && row.Height > 0 {
			req.Text = engine.WatermarkPreviewText(req, row.Width, row.Height)
			if source != nil {
				req = scaledWatermarkPreview(req, row.Width, source.Bounds().Dx())
			}
		}
		params = req
		render = func(context.Context) (image.Image, error) { return engine.RenderWatermarkImage(source, req) }
	case *RichTextTool:
		current.ensure()
		current.applyDarkDefault(a.darkMode.Load())
		req := current.request()
		params = req
		render = func(context.Context) (image.Image, error) { return engine.RenderRichTextImage(req) }
	case *AnnotateTool:
		marks := append([]engine.AnnotateMark(nil), current.marks...)
		if source != nil {
			marks = scaleAnnotateMarks(marks, current.previewW, current.previewH, source.Bounds().Dx(), source.Bounds().Dy())
		}
		for index := range marks {
			marks[index].Points = append([]engine.AnnotatePoint(nil), marks[index].Points...)
		}
		params = marks
		render = func(context.Context) (image.Image, error) { return engine.AnnotateImage(source, marks) }
	case *EditTool:
		req := current.request()
		params = req
		render = func(context.Context) (image.Image, error) { return engine.RenderEdit(source, req) }
	case *ScreenshotTool:
		req := current.request()
		params = req
		render = func(context.Context) (image.Image, error) { return engine.RenderScreenshot(source, req) }
	case *GradeTool:
		req := current.params()
		params = req
		render = func(context.Context) (image.Image, error) { return engine.Grade(source, req), nil }
	case *FilterTool:
		req := current.request()
		params = req
		render = func(context.Context) (image.Image, error) { return engine.ApplyFilter(source, req), nil }
	case *PixelTool:
		req := current.request()
		params = req
		render = func(context.Context) (image.Image, error) {
			result, _, _, err := engine.RenderPixelArt(source, req)
			return result, err
		}
	case *EmoteTool:
		req := current.request()
		params = req
		render = func(context.Context) (image.Image, error) { return engine.RenderEmote(source, req) }
	case *CollageStudioTool:
		current.ensure()
		if source == nil && len(current.layers) == 0 {
			return
		}
		req := engine.CanvasRequest{Width: int(current.width), Height: int(current.height), Background: current.bgHex,
			Layers: append([]engine.CanvasLayer(nil), current.layers...)}
		params = req
		render = func(context.Context) (image.Image, error) { return engine.RenderCanvas(req) }
	}
	if render == nil || source == nil && tool.ID() != ToolStudio && tool.ID() != ToolRichText {
		return
	}
	key := fmt.Sprintf("%s/%d/%#v", tool.ID(), version, params)
	toolID := tool.ID()
	applyResult := func(outImg image.Image, outErr error, isBusy bool) {
		a.previewMu.Lock()
		if isBusy && outImg == nil && a.studioSourceVersion == version && a.studioToolID == toolID {
			outImg = a.studioOutput
		}
		a.studioOutput, a.studioSourceVersion, a.studioToolID = outImg, version, toolID
		a.studioPreviewError, a.studioPreviewBusy = "", isBusy
		if outErr != nil {
			a.studioPreviewError = outErr.Error()
		}
		a.previewMu.Unlock()
		if current, ok := tool.(*CollageStudioTool); ok {
			current.preview, current.busy = outImg, isBusy
			current.previewErr = ""
			if outErr != nil {
				current.previewErr = outErr.Error()
			}
		}
	}
	img, busy, err := a.studioPreview.requestWithApply(a, key, render, func(outImg image.Image, outErr error) {
		applyResult(outImg, outErr, false)
	})
	applyResult(img, err, busy)
}

func (a *App) CancelStudioWork() {
	a.toolState.flush(a)
	a.cacheJob.stop()
	a.sourceTestJob.stop()
	a.filterSamples.stop()
	a.studioPreview.stop()
	for _, tool := range a.Tools {
		switch current := tool.(type) {
		case *CollageStudioTool:
			current.projectJob.stop()
		case *GradeTool:
			current.lutJob.stop()
		case *CompareTool:
			current.referencePreview.stop()
			current.resultPreview.stop()
		case *UpscaleTool:
			current.clipboardImport.stop()
			current.resultPreview.stop()
			current.flushPreferences(a)
			current.modelImport.stop()
			current.probe.stop()
			current.modelDownload.stop()
		case *CutoutTool:
			// 抠图的预览与下载都是后台任务；不 stop 会在退出时继续拿着会话。
			current.probe.stop()
			current.libraryDownload.stop()
			current.modelDownload.stop()
		case *MetadataTool:
			current.inspectJob.stop()
			current.scanJob.stop()
		case *DedupeTool:
			current.scanJob.stop()
		case *PaletteTool:
			current.liveJob.stop()
		case *CompressTool:
			current.estJob.stop()
		case *GIFTool:
			current.volumeJob.stop()
			current.timeline.stopAll()
		case *AnalysisTool:
			current.stopWork()
		}
	}
	if err := a.clipboardCache.Close(); err != nil {
		log.Printf("临时图片清理失败，下次启动重试：%v", err)
	}
	// ONNX Runtime 的环境与动态库按进程单例持有；这里最后一步释放。
	// CloseShared 内部会等使用中的推理结束，也会在等不到时选择不卸库，
	// 避免把动态库从正在跑推理的线程脚下抽走。
	cutout.CloseShared()
}

// 预览解码会缩小大图。按原图比例换算像素单位，导出参数保持原值。
func scaledWatermarkPreview(req engine.WatermarkRequest, original, preview int) engine.WatermarkRequest {
	if preview <= 0 || preview >= original {
		return req
	}
	scaled := func(n int) int { return int(math.Round(float64(n) * float64(preview) / float64(original))) }
	if req.SizeMode != "percent" {
		req.FontSize = max(6, scaled(req.FontSize))
	}
	req.Margin = scaled(req.Margin)
	req.StrokeWide = scaled(req.StrokeWide)
	req.TileGapX = max(1, scaled(req.TileGapX))
	req.TileGapY = max(1, scaled(req.TileGapY))
	return req
}

func (a *App) previewBatchItem(path string) (int, batch.Item) {
	for i, row := range a.Session.Snapshot() {
		if row.Path == path {
			return i + 1, row
		}
	}
	return 1, batch.Item{}
}

// 在后台为当前图片生成一组小样。选择滤镜和拖动强度不重新解码原图。
func (a *App) filterThumbnails() *myui.Signal[map[string]*myui.Bitmap] {
	thumbs := myui.NewSignalFunc(map[string]*myui.Bitmap{}, nil)
	var shown string
	var ready bool
	myui.Watch(func() [2]uint64 { return [2]uint64{a.previewRevSig.Get(), a.filterSamples.changed()} }, func(_, _ [2]uint64) {
		a.previewMu.Lock()
		src, version, loading := a.lastPreview, a.previewVersion, a.previewLoading
		a.previewMu.Unlock()
		if loading || src == nil {
			ready = false
			thumbs.Set(nil)
			return
		}
		key := fmt.Sprint(version)
		if shown == key && ready {
			return
		}
		if shown != key {
			thumbs.Set(nil)
		}
		shown = key
		ready = false
		publish := func(images map[string]image.Image, err error) {
			if err != nil {
				return
			}
			ready = true
			next := make(map[string]*myui.Bitmap, len(images))
			for k, v := range images {
				next[k] = myui.NewBitmap(v)
			}
			thumbs.Set(next)
		}
		samples, busy, err := a.filterSamples.request(a, key, func(ctx context.Context) (map[string]image.Image, error) {
			small := imaging.Fill(src, 88, 48, imaging.Center, imaging.Linear)
			result := map[string]image.Image{}
			for _, item := range engine.FilterCatalog {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				result[item.Key] = engine.ApplyFilterContext(ctx, small, engine.FilterRequest{Kind: item.Key, Strength: 100, Amount: 50, Radius: 3, Levels: 5})
			}
			return result, nil
		})
		if !busy {
			publish(samples, err)
		}
	})
	return thumbs
}
