// Command imageflow-batch runs one engine over a set of inputs from the
// command line. It exists so the same code paths the UI calls can be verified
// on real files, in CI and from a script, without a window.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/lllll081926i/imageflow-go/internal/batch"
	"github.com/lllll081926i/imageflow-go/internal/collage"
	"github.com/lllll081926i/imageflow-go/internal/engine"
	"github.com/lllll081926i/imageflow-go/internal/paths"
)

type report struct {
	Tool    string               `json:"tool"`
	Results []engine.Result      `json:"results"`
	Dedupe  *engine.DedupeReport `json:"dedupe,omitempty"`
	OK      int                  `json:"ok"`
	Failed  int                  `json:"failed"`
}

var toolNames = []string{
	"convert", "resize", "grid", "layout", "stitch",
	"watermark", "palette", "pdf", "gif", "richtext",
	"compress", "collage", "pipeline", "metadata", "dedupe",
}

// errSkipConflict signals that a target exists and the conflict strategy is skip.
var errSkipConflict = errors.New("目标文件已存在，已按设置跳过")

func validTool(name string) bool {
	for _, n := range toolNames {
		if name == n {
			return true
		}
	}
	return false
}

func main() {
	tool := flag.String("tool", "convert", "convert|compress|resize|grid|layout|collage|stitch|watermark|palette|pdf|gif|richtext|pipeline|metadata|dedupe")
	outDir := flag.String("out", "", "output directory (default: a temp dir)")
	format := flag.String("format", "png", "output format for convert/resize/grid/layout/collage")
	quality := flag.Int("quality", 90, "quality for lossy formats")
	lossless := flag.Bool("lossless", false, "无损压缩（仅 PNG / WebP 输出）")
	targetKB := flag.Int("target-kb", 0, "目标体积上限（KB，0 不限；压缩工具使用）")
	conflict := flag.String("conflict", "rename", "同名冲突策略：rename|skip|overwrite")
	concurrency := flag.Int("concurrency", min(max(runtime.NumCPU(), 1), 64), "并发任务数（1-64）")
	grid := flag.Int("grid", 3, "grid size for the grid cutter")
	rows := flag.Int("rows", 2, "rows for the layout tool")
	cols := flag.Int("cols", 2, "columns for the layout tool")
	preset := flag.String("preset", "", "collage template id (3-t1b2); empty takes the first one matching the input count")
	aspect := flag.String("aspect", "1:1", "collage canvas ratio, e.g. 16:9 or 210:297")
	longEdge := flag.Int("long-edge", 1600, "collage canvas long edge in pixels")
	gap := flag.Int("gap", 0, "collage/stitch gap in pixels (0 = seamless)")
	margin := flag.Int("margin", 0, "collage or PDF margin in pixels/points")
	radius := flag.Int("radius", 0, "collage cell corner radius in pixels (0 = seamless)")
	seam := flag.Bool("seam", false, "collage with a visible seam: sets -gap 10 and -radius 8 unless given")
	background := flag.String("background", "#FFFFFF", "collage/stitch/PDF background colour")
	watermark := flag.String("watermark", "", "collage tiled watermark text")
	text := flag.String("text", "ImageFlow", "watermark or rich-text heading")
	theme := flag.String("theme", "", "rich-text theme: \"\", dark, sepia or ocean")
	image := flag.String("image", "", "rich-text image block path")
	action := flag.String("action", "probe", "GIF action: probe|reverse|boomerang|change_speed|compress|resize|video|export_frames")
	speed := flag.Float64("speed", 1.5, "speed factor for the change_speed GIF action")
	frameStart := flag.Int("frame-start", 0, "first frame to export (0-based)")
	frameEnd := flag.Int("frame-end", 0, "frame to stop exporting at (0 = all)")
	sourceFPS := flag.Int("source-fps", 12, "fps sampled from video for the video GIF action")
	videoMaxSide := flag.Int("video-max-side", 360, "longest side of the video GIF output in pixels")
	startSec := flag.Float64("start-sec", 0, "clip start in seconds for the video GIF action")
	endSec := flag.Float64("end-sec", 0, "clip end in seconds for the video GIF action (0 = end)")
	resizeMode := flag.String("resize-mode", "long_edge", "resize mode: percent|long_edge|short_edge|width|height")
	resizeValue := flag.Float64("resize-value", 640, "resize value for percent/long_edge/short_edge")
	width := flag.Int("width", 0, "target width for resize width mode (overrides -resize-value)")
	height := flag.Int("height", 0, "target height for resize height mode (overrides -resize-value)")
	noUpscale := flag.Bool("no-upscale", false, "resize: never upscale")
	resample := flag.String("resample", "lanczos", "resize filter: lanczos|catmullrom|linear|nearest")
	layoutMode := flag.String("layout-mode", "cover", "layout mode: cover|square")
	stitchDirection := flag.String("stitch-direction", "vertical", "stitch direction: vertical|horizontal")
	smartOverlap := flag.Bool("smart-overlap", false, "stitch: remove overlapping content automatically")
	trimHeader := flag.Int("trim-header", 0, "stitch: remove fixed header pixels from the top")
	trimFooter := flag.Int("trim-footer", 0, "stitch: remove fixed footer pixels from the bottom")
	pdfLayout := flag.String("pdf-layout", "2x2", "PDF layout: single|2|2x2|3x3|4x4|custom")
	pageSize := flag.String("page-size", "A4", "PDF page size: A4|A3|A5|Letter|Legal|B5|B4|Tabloid|自适应")
	landscape := flag.Bool("landscape", false, "PDF landscape orientation")
	author := flag.String("author", "", "PDF author")
	password := flag.String("password", "", "PDF open password")
	pageNumbers := flag.Bool("page-numbers", false, "PDF page numbers")
	recipe := flag.String("recipe", "ecommerce", "pipeline recipe: ecommerce|blog|social_shot|privacy_share")
	dedupeThreshold := flag.Int("threshold", 6, "dedupe max dHash hamming distance (0-20)")
	jsonOut := flag.Bool("json", false, "print the report as JSON")
	flag.Parse()
	if *tool == "compress" {
		var formatSet, qualitySet bool
		flag.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "format":
				formatSet = true
			case "quality":
				qualitySet = true
			}
		})
		if !formatSet {
			*format = "auto"
		}
		if !qualitySet {
			*quality = 80
		}
	}

	// Validate the tool before creating any output directory. An unknown name
	// used to fall through to the per-file switch, so it created (and leaked) a
	// temp directory before finally reporting the error.
	if !validTool(*tool) {
		fmt.Fprintf(os.Stderr, "unknown tool %q\n", *tool)
		flag.Usage()
		os.Exit(2)
	}

	inputs := flag.Args()
	if len(inputs) == 0 {
		fmt.Fprintln(os.Stderr, "usage: imageflow-batch [flags] <input>...")
		os.Exit(2)
	}

	expanded := paths.Expand(inputs)
	if len(expanded.Files) == 0 {
		fmt.Fprintln(os.Stderr, "no supported inputs found")
		os.Exit(2)
	}
	files := make([]string, 0, len(expanded.Files))
	for _, f := range expanded.Files {
		files = append(files, f.Path)
	}

	dir := *outDir
	if dir == "" {
		tmp, err := os.MkdirTemp("", "imageflow-batch-*")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		dir = tmp
		// The files are the result, so the directory is intentionally kept.
		// It must be printed: in -json mode no output path reveals its root.
		fmt.Fprintln(os.Stderr, "output directory:", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	rep := report{Tool: *tool}
	if *concurrency < 1 || *concurrency > 64 {
		fmt.Fprintln(os.Stderr, "-concurrency 必须在 1–64 之间")
		os.Exit(2)
	}
	strategy := strings.ToLower(strings.TrimSpace(*conflict))
	switch strategy {
	case "rename", "skip", "overwrite":
	default:
		fmt.Fprintln(os.Stderr, "-conflict 只能是 rename、skip 或 overwrite")
		os.Exit(2)
	}
	var reservations paths.OutputReservations
	reserve := func(name string) (string, error) {
		base := filepath.Join(dir, name)
		resolved, exists, err := reservations.Reserve(base, strategy)
		if err != nil {
			return "", err
		}
		if strategy == "skip" && exists {
			return "", errSkipConflict
		}
		return resolved, nil
	}

	// Stitch, PDF, collage, dedupe and pipeline? Pipeline runs per file; the
	// whole-list tools consume every input in one pass, so they run once and the
	// per-file loop must not repeat them.
	wholeList := *tool == "stitch" || *tool == "pdf" || *tool == "collage" || *tool == "dedupe"
	if wholeList {
		var res engine.Result
		if *tool == "dedupe" {
			report, err := engine.FindDuplicates(context.Background(), files, *dedupeThreshold)
			if err != nil {
				res = engine.Fail("DEDUPE_FAILED", err.Error())
			} else {
				rep.Dedupe = &report
				res = engine.OK()
				res.Count = report.Duplicates
				res.Message = fmt.Sprintf("扫描 %d 张，%d 组重复，冗余 %d 张，可回收 %s",
					report.TotalScanned, len(report.Groups), report.Duplicates, engine.FormatBytes(report.ReclaimBytes))
			}
		}
		switch *tool {
		case "stitch":
			target, err := reserve("stitched." + staticExtension(*format))
			if errors.Is(err, errSkipConflict) {
				res = engine.Skip(err.Error())
				break
			}
			if err != nil {
				res = engine.Fail("OUTPUT_PATH", err.Error())
				break
			}
			res = engine.Stitch(engine.StitchRequest{
				InputPaths:   files,
				OutputPath:   target,
				Direction:    *stitchDirection,
				Gap:          *gap,
				Background:   *background,
				OutputFormat: *format,
				Quality:      *quality,
				SmartOverlap: *smartOverlap,
				TrimHeaderPx: *trimHeader,
				TrimFooterPx: *trimFooter,
			})
		case "pdf":
			target, err := reserve("document.pdf")
			if errors.Is(err, errSkipConflict) {
				res = engine.Skip(err.Error())
				break
			}
			if err != nil {
				res = engine.Fail("OUTPUT_PATH", err.Error())
				break
			}
			res = engine.GeneratePDF(engine.PDFRequest{
				ImagePaths: files,
				OutputPath: target,
				Layout:     *pdfLayout,
				CustomRows: int(*rows),
				CustomCols: int(*cols),
				PageSize:   *pageSize,
				Landscape:  *landscape,
				FitMode:    "contain",
				Margin: func() float64 {
					if *margin == 0 {
						return 36
					}
					return float64(*margin)
				}(),
				Title:       *text,
				Author:      *author,
				UserPasswd:  *password,
				PageNumbers: *pageNumbers,
				Quality:     *quality,
			})
		case "collage":
			if *seam {
				// The seamless collage is the default, as it is in the panel: a seamed
				// one only asks for the gap and the corners when -seam is given.
				if *gap == 0 {
					*gap = 10
				}
				if *radius == 0 {
					*radius = 8
				}
			}
			res = collageFromFlags(files, reserve, *format, *quality, *preset, *aspect,
				*longEdge, *gap, *margin, *radius, *background, *watermark)
		}
		rep.Results = append(rep.Results, res)
		if res.Success {
			rep.OK++
		} else {
			rep.Failed++
		}
		files = nil
	}

	if len(files) > 0 {
		perFileResults := make([]engine.Result, len(files))
		jobs := make([]batch.Job, len(files))
		for i, in := range files {
			base := strings.TrimSuffix(filepath.Base(in), filepath.Ext(in))
			candidate, gifFormat := batchDestination(*tool, *format, *action, in, base)
			if *tool == "pipeline" {
				if cfg, ok := pipelineRecipe(*recipe); ok {
					ext := engine.CompressionFormat(in, cfg.OutputFormat)
					if ext == "" || ext == "smallest" {
						ext = "webp"
					}
					candidate = base + "_flow." + ext
				} else {
					candidate = base + "_flow.png"
				}
			}
			if *tool == "metadata" {
				ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(in)), ".")
				if ext == "" {
					ext = "png"
				}
				candidate = base + "_clean." + ext
			}
			var target string
			var reserveErr error
			if candidate != "" {
				target, reserveErr = reserve(candidate)
			}
			idx, inputPath := i, in
			jobs[i] = func(_ *batch.Cancel) error {
				if errors.Is(reserveErr, errSkipConflict) {
					perFileResults[idx] = engine.Skip(reserveErr.Error())
					return nil
				}
				if reserveErr != nil {
					perFileResults[idx] = engine.Fail("OUTPUT_PATH", reserveErr.Error())
					return reserveErr
				}
				var res engine.Result
				switch *tool {
				case "compress":
					if target == "" {
						res = engine.Fail("BAD_INPUT", "图片压缩支持 JPG、PNG、WebP、AVIF")
						break
					}
					res = engine.Compress(engine.CompressRequest{
						InputPath: inputPath, OutputPath: target,
						Format: *format, Quality: *quality, Lossless: *lossless,
						TargetKB: *targetKB, ConflictStrategy: strategy,
					})
				case "convert":
					if engine.OutputExtension(*format) == "" {
						res = engine.Fail("BAD_INPUT", "未知的输出格式")
						break
					}
					res = engine.Convert(engine.ConvertRequest{
						InputPath: inputPath, OutputPath: target,
						Format: *format, Quality: *quality,
					})
				case "resize":
					req := engine.ResizeRequest{
						InputPath: inputPath, OutputPath: target,
						Mode: *resizeMode, Value: *resizeValue,
						OutputFormat: *format, Quality: *quality,
						NoUpscale: *noUpscale, Filter: *resample,
					}
					if *resizeMode == "width" && *width > 0 {
						req.Value = float64(*width)
					} else if *resizeMode == "height" && *height > 0 {
						req.Value = float64(*height)
					}
					res = engine.Resize(req)
				case "grid":
					res = engine.CutGrid(engine.GridRequest{
						InputPath: inputPath, OutputDir: target, GridSize: *grid,
						OutputFormat: *format, Quality: *quality, BaseName: base,
					})
				case "layout":
					res = engine.Split(engine.SplitRequest{
						InputPath: inputPath, OutputDir: target, Rows: *rows, Cols: *cols,
						Mode: *layoutMode, OutputFormat: *format, Quality: *quality, BaseName: base,
					})
				case "watermark":
					res = engine.Watermark(engine.WatermarkRequest{
						InputPath: inputPath, OutputPath: target, Text: *text,
						FontSize: 48, Color: "#FFFFFF", Opacity: 80, Position: "br", Quality: *quality,
					})
				case "palette":
					var pr engine.PaletteResult
					res, pr = engine.ExtractPalette(engine.PaletteRequest{
						InputPath: inputPath, OutputPath: target, SwatchHeight: 96, IncludeText: true,
					})
					if res.Success {
						res.Message = pr.ThemeColor
					}
				case "gif":
					request := engine.GIFRequest{
						Action: *action, InputPath: inputPath, SpeedFactor: *speed,
						Quality: *quality, FrameStart: *frameStart, FrameEnd: *frameEnd,
						SourceFPS: *sourceFPS, Width: *videoMaxSide, Height: *videoMaxSide, MaintainAR: true,
						StartSec: *startSec, EndSec: *endSec,
					}
					if *action == "export_frames" {
						request.OutputDir = target
						request.OutputFormat = "png"
					} else if *action != "probe" && *action != "get_frame_count" {
						request.OutputPath = target
						request.OutputFormat = gifFormat
					}
					if *action != "video" {
						request.Width, request.Height, request.MaintainAR = 0, 0, false
					}
					res = engine.RunGIF(request)
				case "richtext":
					blocks := []engine.RichTextBlock{
						{Type: "heading", Level: 1, Text: *text},
						{Type: "paragraph", Text: "在 Go 与 Lobe 组件上重写的原生图像工作台。"},
						{Type: "list", Items: []string{"格式转换", "批量水印", "转 PDF"}},
					}
					if *image != "" {
						blocks = append(blocks, engine.RichTextBlock{
							Type: "image", Path: *image, WidthPercent: 60,
						})
					}
					res = engine.RenderRichText(engine.RichTextRequest{
						Blocks: blocks, OutputPath: target, Width: 800, Padding: 48,
						FontSize: 18, LineHeight: 1.6, Theme: *theme,
					})
				case "pipeline":
					cfg, ok := pipelineRecipe(*recipe)
					if !ok {
						res = engine.Fail("BAD_INPUT", "未知的 pipeline 配方："+*recipe)
						break
					}
					if *targetKB > 0 {
						cfg.TargetKB = *targetKB
					}
					res = engine.RunPipeline(context.Background(), inputPath, target, cfg, idx+1, strategy)
				case "metadata":
					res = engine.StripMetadataLosslessContext(context.Background(), inputPath, target)
				default:
					fmt.Fprintf(os.Stderr, "tool %q has no per-file job\n", *tool)
					os.Exit(2)
				}
				perFileResults[idx] = res
				return nil
			}
		}
		batch.Run(jobs, *concurrency, nil, nil)
		for _, res := range perFileResults {
			rep.Results = append(rep.Results, res)
			switch {
			case res.Success && res.Skipped:
				rep.OK++
			case res.Success:
				rep.OK++
			default:
				rep.Failed++
			}
		}
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	} else {
		for _, r := range rep.Results {
			if r.Success {
				target := r.OutputPath
				if target == "" {
					target = r.OutputDir
				}
				fmt.Printf("ok   %-40s %s\n", target, describe(r))
			} else {
				fmt.Printf("FAIL [%s] %s\n", r.ErrorCode, r.Error)
			}
		}
		fmt.Printf("\n%d ok, %d failed\n", rep.OK, rep.Failed)
	}
	if rep.Failed > 0 {
		os.Exit(1)
	}
}

// collageFromFlags composes a collage from command-line flags.
//
// The template defaults to the first preset that takes exactly as many pictures
// as the command was given: a batch script should not have to name a layout, and
// the alternative — one full-canvas slot with the rest wrapped — is rarely what
// the caller wanted.
func collageFromFlags(files []string, reserve func(string) (string, error), format string, quality int, presetID, aspect string,
	longEdge, gap, margin, radius int, background, watermark string) engine.Result {
	rects, id := collageSkeleton(len(files), presetID)
	cells := make([]engine.CollageCell, len(rects))
	for i := 0; i < len(files) && i < len(cells); i++ {
		cells[i] = engine.CollageCell{Path: files[i]}
	}
	ratio, ok := collage.ParseAspect(aspect)
	if !ok {
		if known, found := collage.AspectByID(aspect); found {
			ratio = known
		} else {
			ratio = collage.Aspect{ID: "1:1", W: 1, H: 1}
		}
	}
	target, err := reserve("collage_" + id + "." + staticExtension(format))
	if errors.Is(err, errSkipConflict) {
		return engine.Skip(err.Error())
	}
	if err != nil {
		return engine.Fail("OUTPUT_PATH", err.Error())
	}
	req := engine.CollageRequest{
		Cells:        cells,
		Rects:        rects,
		OutputPath:   target,
		AspectW:      ratio.W,
		AspectH:      ratio.H,
		LongEdge:     longEdge,
		MarginTop:    margin,
		MarginRight:  margin,
		MarginBottom: margin,
		MarginLeft:   margin,
		Gap:          gap,
		Radius:       radius,
		Background:   background,
		Fit:          engine.CollageCover,
		Quality:      quality,
		Format:       format,
	}
	if watermark != "" {
		req.Watermark = engine.CollageWatermark{
			Enabled: true, Text: watermark, Size: 28, Opacity: 0.25, Angle: -30, Density: 1,
		}
	}
	res := engine.Collage(req)
	if res.Success {
		res.Message = fmt.Sprintf("%s · %d 格", id, len(rects))
	}
	return res
}

// collageSkeleton resolves the template and its cells; it falls back to the
// largest template when no named one matches.
func collageSkeleton(count int, presetID string) ([]collage.Rect, string) {
	if presetID != "" {
		if preset, ok := collage.PresetByID(presetID); ok && len(preset.Cells) > 0 {
			return preset.Cells, preset.ID
		}
	}
	if list := collage.PresetsFor(count); len(list) > 0 {
		return list[0].Cells, list[0].ID
	}
	best := collage.Presets[0]
	for _, p := range collage.Presets {
		if p.Count() > best.Count() {
			best = p
		}
	}
	return best.Cells, best.ID
}

func pipelineRecipe(name string) (engine.PipelineConfig, bool) {
	for _, recipe := range engine.BuiltinPipelineRecipes {
		if recipe.Key == name {
			return recipe.Config, true
		}
	}
	return engine.PipelineConfig{}, false
}

func describe(r engine.Result) string {
	parts := []string{}
	if r.Width > 0 && r.Height > 0 {
		parts = append(parts, fmt.Sprintf("%dx%d", r.Width, r.Height))
	}
	if r.Count > 0 {
		parts = append(parts, fmt.Sprintf("%d items", r.Count))
	}
	if r.OutputSize > 0 {
		parts = append(parts, fmt.Sprintf("%d B", r.OutputSize))
	}
	if r.Message != "" {
		parts = append(parts, r.Message)
	}
	return strings.Join(parts, "  ")
}

func staticExtension(format string) string {
	if ext := engine.OutputExtension(format); ext != "" {
		return ext
	}
	return "png"
}

func batchDestination(tool, format, action, input, base string) (string, string) {
	switch tool {
	case "convert", "resize":
		return base + "." + staticExtension(format), ""
	case "compress":
		if ext := engine.CompressionFormat(input, format); ext != "" {
			return base + "_compressed." + ext, ""
		}
	case "grid", "layout":
		return base + "_" + tool, ""
	case "watermark":
		return base + "_wm.png", ""
	case "palette":
		return base + "_palette.png", ""
	case "richtext":
		return base + "_rich.png", ""
	case "gif":
		switch action {
		case "export_frames":
			return base + "_frames", ""
		case "probe":
			return "", ""
		}
		switch strings.ToLower(format) {
		case "png", "apng":
			return base + "_anim.apng", "apng"
		case "webp":
			return base + "_anim.webp", "webp"
		default:
			return base + "_anim.gif", "gif"
		}
	}
	return "", ""
}
