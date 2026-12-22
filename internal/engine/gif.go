package engine

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/disintegration/imaging"
	"github.com/gen2brain/webp"
	"github.com/kettek/apng"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/output"
)

// Frame is one animation frame with its display duration in milliseconds.
type Frame struct {
	Image image.Image
	Delay int
}

// Animation is a decoded GIF/APNG/WebP animation.
type Animation struct {
	Frames []Frame
	Loop   int
	Format string
	Width  int
	Height int
}

// GIFRequest is the GIF tool payload.
type GIFRequest struct {
	Action       string  `json:"action"`
	InputPath    string  `json:"input_path"`
	OutputPath   string  `json:"output_path"`
	OutputDir    string  `json:"output_dir"`
	OutputFormat string  `json:"output_format"`
	FrameStart   int     `json:"frame_start"`
	FrameEnd     int     `json:"frame_end"`
	SpeedFactor  float64 `json:"speed_factor"`
	Quality      int     `json:"quality"`
	Width        int     `json:"width"`
	Height       int     `json:"height"`
	MaintainAR   bool    `json:"maintain_aspect"`
	// Loop is the animation's repeat count; ApplyLoop decides whether it is
	// written to the result.
	//
	// A plain int could not carry both meanings: 0 is a real value (loop
	// forever), so `if Loop != 0` made the panel's 0 = 无限 setting impossible to
	// apply — asking for an infinite loop kept the source's finite count.
	Loop      int  `json:"loop"`
	ApplyLoop bool `json:"apply_loop"`
	// SourceFPS 是 MP4 抽样的目标帧率。其它格式忽略它。
	//
	// 单独一个字段而不是复用 SpeedFactor：那个是「把时间轴拉快/拉慢」，会在后续
	// 动作里再乘一次；而抽样是「从连续视频里选哪些帧」。两者混用会让变速对 MP4
	// 计算两次。
	SourceFPS int     `json:"source_fps"`
	StartSec  float64 `json:"start_sec,omitempty"`
	EndSec    float64 `json:"end_sec,omitempty"`
	// Context cancels a GIF job in flight; nil means no cancellation.
	Context context.Context `json:"-"`
}

// LoadAnimationPreview loads an animated GIF/APNG/WebP downscaled to maxEdge for low-RAM UI scrubbing.
func LoadAnimationPreview(ctx context.Context, path string, maxEdge int) (*Animation, error) {
	anim, err := LoadAnimationContext(ctx, path, 0)
	if err != nil || anim == nil {
		return anim, err
	}
	if maxEdge > 0 && max(anim.Width, anim.Height) > maxEdge {
		tw, th := anim.Width, anim.Height
		if tw >= th {
			th = max(1, th*maxEdge/tw)
			tw = maxEdge
		} else {
			tw = max(1, tw*maxEdge/th)
			th = maxEdge
		}
		parallelFrames(len(anim.Frames), func(i int) {
			anim.Frames[i].Image = resizeImage(anim.Frames[i].Image, tw, th)
		})
		anim.Width, anim.Height = tw, th
	}
	return anim, nil
}

// isMP4Path 判断一个路径是否应按 MP4 处理。
//
// 按扩展名而不是文件头：GIF 页本来就按扩展名筛选输入，而名字不对的视频即使内容
// 真是 MP4，也不该静默当成动图输出。
func isMP4Path(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v", ".mov":
		return true
	}
	return false
}

// ProbeAnimation reports the frame count and canvas size without decoding pixels.
func ProbeAnimation(path string) (frames, width, height int, format string, err error) {
	if isMP4Path(path) {
		info, protoErr := ProbeMP4(path)
		if protoErr != nil {
			return 0, 0, 0, "", protoErr
		}
		return info.Frames, info.Width, info.Height, "MP4", nil
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, 0, "", err
	}
	defer f.Close()
	raw, err := readAnimation(f)
	if err != nil {
		return 0, 0, 0, "", err
	}
	frames, width, height, format, err = probeAnimationBytes(raw)
	if err != nil {
		return 0, 0, 0, "", err
	}
	if frames < 2 {
		return 0, 0, 0, "", fmt.Errorf("不是动图: %s 只有 %d 帧", format, frames)
	}
	return frames, width, height, format, nil
}

// LoadAnimation decodes any of the four supported animation containers.
func LoadAnimation(path string) (*Animation, error) {
	return LoadAnimationContext(context.Background(), path, mp4DefaultFPS)
}

// LoadAnimationContext 是可取消版本，并允许指定 MP4 的抽样帧率。
//
// MP4 是唯一需要参数的来源：GIF/APNG/WebP 的帧延迟写在文件里，而视频是连续的，
// 转成动图必须先决定「取哪些帧」。其余三种格式忽略 fps。
func LoadAnimationContext(ctx context.Context, path string, fps int) (*Animation, error) {
	if isMP4Path(path) {
		return loadMP4(ctx, path, fps, 0, 0)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rawInput, err := readAnimation(f)
	if err != nil {
		return nil, err
	}
	r := bytes.NewReader(rawInput)
	head := make([]byte, 16)
	n, _ := r.Read(head)
	head = head[:n]

	switch {
	case n >= 6 && (string(head[:6]) == "GIF87a" || string(head[:6]) == "GIF89a"):
		if _, err := r.Seek(0, 0); err != nil {
			return nil, err
		}
		g, err := gif.DecodeAll(r)
		if err != nil {
			return nil, err
		}
		// A file that claims GIF but carries a single frame is a still image; the
		// tool must reject it rather than "process" it as a one-frame animation.
		if len(g.Image) < 2 {
			return nil, fmt.Errorf("不是动图: GIF 只有 %d 帧", len(g.Image))
		}
		out := &Animation{Loop: g.LoopCount, Format: "GIF", Width: g.Config.Width, Height: g.Config.Height}
		composed := composeFrames(g.Image, g.Disposal, g.Config.Width, g.Config.Height)
		for i, frame := range composed {
			delay := 0
			if i < len(g.Delay) {
				delay = g.Delay[i] * 10
			}
			out.Frames = append(out.Frames, Frame{Image: frame, Delay: delay})
		}
		return out, nil
	case n >= 3 && head[0] == 0x89 && string(head[1:3]) == "PN":
		if !bytes.Contains(rawInput, []byte("acTL")) {
			return nil, fmt.Errorf("不是动图: PNG 缺少 acTL 块")
		}
		a, err := apng.DecodeAll(bytes.NewReader(rawInput))
		if err != nil {
			return nil, err
		}
		if len(a.Frames) < 2 {
			return nil, fmt.Errorf("不是动图: APNG 只有 %d 帧", len(a.Frames))
		}
		for _, frame := range a.Frames {
			if frame.Image == nil {
				return nil, fmt.Errorf("APNG 帧缺少图像数据")
			}
		}
		out := &Animation{Loop: int(a.LoopCount), Format: "APNG"}
		if len(a.Frames) > 0 {
			b := a.Frames[0].Image.Bounds()
			out.Width, out.Height = b.Dx(), b.Dy()
		}
		composed := composeAPNG(a.Frames, out.Width, out.Height)
		for i, frame := range composed {
			delay := 0
			if i < len(a.Frames) {
				delay = int(a.Frames[i].GetDelay() * 1000)
			}
			out.Frames = append(out.Frames, Frame{Image: frame, Delay: delay})
		}
		return out, nil
	case n >= 12 && string(head[0:4]) == "RIFF" && string(head[8:12]) == "WEBP":
		if !bytes.Contains(rawInput, []byte("ANIM")) {
			return nil, fmt.Errorf("不是动图: WebP 缺少 ANIM 块")
		}
		a, err := webp.DecodeAll(bytes.NewReader(rawInput))
		if err != nil {
			return nil, err
		}
		if len(a.Image) < 2 {
			return nil, fmt.Errorf("不是动图: WebP 只有 %d 帧", len(a.Image))
		}
		out := &Animation{Loop: int(a.LoopCount), Format: "WEBP"}
		for i, img := range a.Image {
			if out.Width == 0 {
				b := img.Bounds()
				out.Width, out.Height = b.Dx(), b.Dy()
			}
			delay := 0
			if i < len(a.Delay) {
				delay = a.Delay[i]
			}
			out.Frames = append(out.Frames, Frame{Image: img, Delay: delay})
		}
		return out, nil
	}
	return nil, fmt.Errorf("不是支持的动图格式")
}

// composeFrames flattens a GIF's optimised frames onto one running canvas.
//
// GIF encoders store each frame as only the rectangle that changed, and a
// disposal method tells the viewer what to do with that rectangle afterwards.
// Drawing every frame onto a fresh transparent canvas instead drops the pixels
// the previous frames left on screen, which shows up as holes in exported
// frames and in any re-encode.
func composeFrames(frames []*image.Paletted, disposals []byte, width, height int) []image.Image {
	out := make([]image.Image, 0, len(frames))
	canvas := image.NewNRGBA(image.Rect(0, 0, width, height))
	for i, frame := range frames {
		// Restore-to-previous needs the canvas as it was before this frame.
		var saved *image.NRGBA
		if i < len(disposals) && disposals[i] == gifDisposalPrevious {
			saved = cloneRect(canvas, frame.Bounds())
		}
		draw.Draw(canvas, frame.Bounds(), frame, frame.Bounds().Min, draw.Over)
		snapshot := image.NewNRGBA(canvas.Bounds())
		copy(snapshot.Pix, canvas.Pix)
		out = append(out, snapshot)

		switch {
		case i < len(disposals) && disposals[i] == gifDisposalBackground:
			// Clear the frame's rectangle back to transparent.
			draw.Draw(canvas, frame.Bounds(), &image.Uniform{color.NRGBA{}}, frame.Bounds().Min, draw.Src)
		case saved != nil:
			draw.Draw(canvas, saved.Bounds(), saved, saved.Bounds().Min, draw.Src)
		}
	}
	return out
}

const (
	gifDisposalNone       = 0
	gifDisposalBackground = 2
	gifDisposalPrevious   = 3
)

// composeAPNG flattens APNG frames the same way composeFrames does for GIF: a
// frame may carry only a sub-rectangle, and its dispose/blend operation decides
// what happens to the canvas afterwards.
func composeAPNG(frames []apng.Frame, width, height int) []image.Image {
	out := make([]image.Image, 0, len(frames))
	canvas := image.NewNRGBA(image.Rect(0, 0, width, height))
	for _, frame := range frames {
		if frame.Image == nil {
			continue
		}
		dst := image.Rect(
			frame.XOffset,
			frame.YOffset,
			frame.XOffset+frame.Image.Bounds().Dx(),
			frame.YOffset+frame.Image.Bounds().Dy(),
		)
		op := draw.Over
		var saved *image.NRGBA
		if frame.DisposeOp == apng.DISPOSE_OP_PREVIOUS {
			saved = cloneRect(canvas, dst)
		}
		if frame.BlendOp == apng.BLEND_OP_SOURCE {
			op = draw.Src
		}
		draw.Draw(canvas, dst, frame.Image, frame.Image.Bounds().Min, op)
		snapshot := image.NewNRGBA(canvas.Bounds())
		copy(snapshot.Pix, canvas.Pix)
		out = append(out, snapshot)

		if frame.DisposeOp == apng.DISPOSE_OP_BACKGROUND {
			draw.Draw(canvas, dst, &image.Uniform{color.NRGBA{}}, dst.Min, draw.Src)
		} else if saved != nil {
			draw.Draw(canvas, saved.Bounds(), saved, saved.Bounds().Min, draw.Src)
		}
	}
	return out
}

// cloneRect copies one rectangle of src into a new image at the same origin.
func cloneRect(src *image.NRGBA, rect image.Rectangle) *image.NRGBA {
	if rect.Empty() {
		return nil
	}
	dst := image.NewNRGBA(rect)
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		copy(
			dst.Pix[(y-rect.Min.Y)*dst.Stride:],
			src.Pix[(y-src.Rect.Min.Y)*src.Stride+(rect.Min.X-src.Rect.Min.X)*4:],
		)
	}
	return dst
}

// RunGIF dispatches one GIF tool action.
func RunGIF(req GIFRequest) Result {
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "get_frame_count", "probe":
		if req.InputPath == "" {
			return Fail("GIF_BAD_REQUEST", "缺少输入路径")
		}
		frames, w, h, format, err := ProbeAnimation(req.InputPath)
		if err != nil {
			return Fail("GIF_GET_FRAME_COUNT_FAILED", err.Error())
		}
		out := OK()
		out.Count = frames
		out.Width = w
		out.Height = h
		out.Message = format
		return out
	case "export_frames":
		return exportFrames(req)
	case "video":
		// 视频转 GIF：解码 + 抽样 + 缩放，然后写 GIF。
		//
		// 缩放不能省：体积近似与像素面积成正比，而视频动辄 1080p。不缩时
		// 一段十几秒的 1080p 视频能转出上百 MB 的 GIF。用户可通过 Width/
		// Height 改目标尺寸，0 表示原尺寸。
		return transformAnimation(req, func(a *Animation) error {
			if req.Width <= 0 && req.Height <= 0 {
				return nil
			}
			return resizeFrames(a, req)
		})
	case "", "reverse":
		return transformAnimation(req, func(a *Animation) error { reverseFrames(a); return nil })
	case "boomerang":
		return transformAnimation(req, func(a *Animation) error {
			if len(a.Frames) < 2 {
				return nil
			}
			extra := make([]Frame, 0, len(a.Frames)-2)
			for i := len(a.Frames) - 2; i >= 1; i-- {
				extra = append(extra, a.Frames[i])
			}
			totalFrames := len(a.Frames) + len(extra)
			if err := animationSize(a.Width, a.Height, totalFrames); err != nil {
				return err
			}
			a.Frames = append(a.Frames, extra...)
			return nil
		})
	case "change_speed":
		factor := req.SpeedFactor
		if factor <= 0 {
			factor = 1
		}
		return transformAnimation(req, func(a *Animation) error {
			for i := range a.Frames {
				d := int(float64(a.Frames[i].Delay) / factor)
				if d < 10 {
					d = 10
				}
				a.Frames[i].Delay = d
			}
			return nil
		})
	case "resize":
		return transformAnimation(req, func(a *Animation) error { return resizeFrames(a, req) })
	case "compress":
		// Re-encoding with a smaller palette is the compression: the writer
		// derives the colour count from req.Quality.
		return transformAnimation(req, func(a *Animation) error { return nil })
	}
	return Fail("GIF_BAD_REQUEST", "未知的操作: "+req.Action)
}

// CreateAnimationFromImages synthesizes an animated GIF/APNG/WebP from a list of still images.
func CreateAnimationFromImages(ctx context.Context, imagePaths []string, outputPath, format string, fps, maxEdge, quality, loop int) Result {
	paths := cleanPaths(imagePaths)
	if len(paths) < 2 {
		return Fail("GIF_BAD_REQUEST", "多图合成动图至少需要 2 张图片")
	}
	if strings.TrimSpace(outputPath) == "" {
		return Fail("GIF_BAD_REQUEST", "缺少输出路径")
	}
	if fps <= 0 {
		fps = 6
	}
	fps = clamp(fps, 1, 30)
	delayMS := max(20, 1000/fps)
	targetFmt := strings.ToLower(strings.TrimSpace(format))
	if targetFmt != "apng" && targetFmt != "webp" {
		targetFmt = "gif"
	}

	frames := make([]Frame, 0, len(paths))
	var canvasW, canvasH int
	for _, p := range paths {
		if ctx.Err() != nil {
			return Fail("CANCELLED", "已取消")
		}
		opened, err := codec.OpenSRGB(p)
		if err != nil {
			return Fail("READ_FAILED", fmt.Sprintf("%s: %v", filepath.Base(p), err))
		}
		img := opened.Image
		if canvasW == 0 {
			b := img.Bounds()
			canvasW, canvasH = b.Dx(), b.Dy()
			if maxEdge > 0 && max(canvasW, canvasH) > maxEdge {
				if canvasW >= canvasH {
					canvasH = max(1, canvasH*maxEdge/canvasW)
					canvasW = maxEdge
				} else {
					canvasW = max(1, canvasW*maxEdge/canvasH)
					canvasH = maxEdge
				}
			}
			if err := animationSize(canvasW, canvasH, len(paths)); err != nil {
				return Fail("GIF_TOO_LARGE", err.Error())
			}
		}
		b := img.Bounds()
		if b.Dx() != canvasW || b.Dy() != canvasH {
			img = fitImage(img, canvasW, canvasH, "contain", color.NRGBA{}, imaging.Lanczos)
		}
		frames = append(frames, Frame{Image: asNRGBA(img), Delay: delayMS})
	}
	anim := &Animation{Frames: frames, Width: canvasW, Height: canvasH, Loop: loop}
	target := ensureExtension(outputPath, targetFmt)
	if err := writeAnimationContext(ctx, anim, target, targetFmt, defaultQuality(quality, 80)); err != nil {
		if ctx.Err() != nil {
			return Fail("CANCELLED", "已取消")
		}
		return Fail("WRITE_FAILED", err.Error())
	}
	res := withSizes(OK(), paths[0], target)
	res.OutputPath, res.Width, res.Height, res.Count = target, canvasW, canvasH, len(frames)
	res.Message = fmt.Sprintf("已合成 %d 帧 %s 动图", len(frames), strings.ToUpper(targetFmt))
	return res
}

func reverseFrames(a *Animation) {
	for i, j := 0, len(a.Frames)-1; i < j; i, j = i+1, j-1 {
		a.Frames[i], a.Frames[j] = a.Frames[j], a.Frames[i]
	}
}

func resizeFrames(a *Animation, req GIFRequest) error {
	if req.Width <= 0 && req.Height <= 0 {
		return nil
	}
	w, h := req.Width, req.Height
	if req.MaintainAR {
		if w > 0 {
			h = 0
		} else if h > 0 {
			w = 0
		}
	}
	width, height := float64(w), float64(h)
	if w <= 0 {
		width = math.Max(1, math.Floor(float64(a.Width)*height/float64(a.Height)+0.5))
	}
	if h <= 0 {
		height = math.Max(1, math.Floor(float64(a.Height)*width/float64(a.Width)+0.5))
	}
	if width > output.MaxOutputSide || height > output.MaxOutputSide {
		return output.ErrSizeExceeded
	}
	if int(width) == a.Width && int(height) == a.Height {
		return nil
	}
	if err := animationSize(int(width), int(height), len(a.Frames)); err != nil {
		return err
	}
	parallelFrames(len(a.Frames), func(i int) {
		a.Frames[i].Image = resizeImage(a.Frames[i].Image, int(width), int(height))
	})
	b := a.Frames[0].Image.Bounds()
	a.Width, a.Height = b.Dx(), b.Dy()
	return nil
}

// loadAnimationFor 根据请求选择载入方式。
//
// MP4 需要目标帧率才能抽样，其它三种容器忽略这个参数。抽出一个函数而不是在
// 三个调用点各写一遍判断，是因为导出帧与转存也要用同一条规则。
//
// 输出尺寸也要传：MP4 的帧数上限取决于「最终留在内存里的帧有多大」，而它们会被
// 缩到 req.Width/req.Height。不传尺寸时 1920×1080 只能转 15 帧（按原尺寸的像素
// 预算算），而“缩到 360px 的 10 秒视频”本该完全可行。
func loadAnimationFor(req GIFRequest) (*Animation, error) {
	if isMP4Path(req.InputPath) {
		var outW, outH int
		if req.Action == "video" || req.Action == "resize" {
			outW, outH = req.Width, req.Height
			if req.MaintainAR {
				if outW > 0 {
					outH = 0
				} else if outH > 0 {
					outW = 0
				}
			}
		}
		return loadMP4Range(context.Background(), req.InputPath, req.SourceFPS, outW, outH, req.StartSec, req.EndSec)
	}
	return LoadAnimationContext(context.Background(), req.InputPath, req.SourceFPS)
}

// exportFrames 把动画逐帧写成静图。
func exportFrames(req GIFRequest) Result {
	ctx := req.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if contextDone(ctx) {
		return cancelResult()
	}
	if req.InputPath == "" || req.OutputDir == "" {
		return Fail("GIF_BAD_REQUEST", "缺少输入路径或输出目录")
	}
	animation, err := loadAnimationFor(req)
	if err != nil {
		return Fail("GIF_DECODE_FAILED", err.Error())
	}
	format := normalizeFormat(req.OutputFormat)
	if format == "" {
		format = "png"
	}
	start, end := req.FrameStart, req.FrameEnd
	if start < 0 {
		start = 0
	}
	if end <= 0 || end > len(animation.Frames) {
		end = len(animation.Frames)
	}
	if start >= end {
		return Fail("GIF_BAD_REQUEST", fmt.Sprintf("帧范围无效: %d-%d（共 %d 帧）", start, end, len(animation.Frames)))
	}
	if err := os.MkdirAll(req.OutputDir, 0o755); err != nil {
		return Fail("WRITE_FAILED", err.Error())
	}
	base := strings.TrimSuffix(filepath.Base(req.InputPath), filepath.Ext(req.InputPath))
	count := end - start
	targets := make([]string, count)
	for idx := range count {
		i := start + idx
		name := fmt.Sprintf("%s_frame_%04d.%s", base, i+1, canonicalExt(format))
		target, err := uniquePath(filepath.Join(req.OutputDir, name))
		if err != nil {
			return Fail("WRITE_FAILED", err.Error())
		}
		targets[idx] = target
	}
	quality := defaultQuality(req.Quality, 95)
	workers := min(count, runtime.GOMAXPROCS(0))
	var (
		mu       sync.Mutex
		firstErr error
		nextIdx  int
		wg       sync.WaitGroup
	)
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				if firstErr != nil || nextIdx >= count {
					mu.Unlock()
					return
				}
				if contextDone(ctx) {
					if firstErr == nil {
						firstErr = ctx.Err()
					}
					mu.Unlock()
					return
				}
				idx := nextIdx
				nextIdx++
				mu.Unlock()
				if err := codec.SaveContext(ctx, animation.Frames[start+idx].Image, targets[idx], codec.SaveOptions{Quality: quality, MetadataSource: req.InputPath}); err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
					return
				}
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return Fail("WRITE_FAILED", firstErr.Error())
	}
	out := OK()
	out.OutputDir = req.OutputDir
	out.Outputs = targets
	out.Count = len(targets)
	return out
}

func transformAnimation(req GIFRequest, mutation func(*Animation) error) Result {
	ctx := req.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if contextDone(ctx) {
		return cancelResult()
	}
	if req.InputPath == "" || req.OutputPath == "" {
		return Fail("GIF_BAD_REQUEST", "缺少输入或输出路径")
	}
	animation, err := loadAnimationFor(req)
	if err != nil {
		return Fail("GIF_DECODE_FAILED", err.Error())
	}
	if len(animation.Frames) == 0 {
		return Fail("GIF_NO_FRAMES", "没有可用的帧")
	}
	if req.FrameStart > 0 || (req.FrameEnd > 0 && req.FrameEnd < len(animation.Frames)) {
		start := clamp(req.FrameStart, 0, len(animation.Frames)-1)
		end := req.FrameEnd
		if end <= 0 || end > len(animation.Frames) {
			end = len(animation.Frames)
		}
		if end > start {
			animation.Frames = animation.Frames[start:end]
		}
	}
	if err := mutation(animation); err != nil {
		return Fail("OUTPUT_TOO_LARGE", err.Error())
	}
	if req.ApplyLoop {
		animation.Loop = req.Loop
	}
	format := strings.ToLower(strings.TrimSpace(req.OutputFormat))
	if format == "" {
		format = normalizeFormat(strings.TrimPrefix(filepath.Ext(req.OutputPath), "."))
	}
	if format == "" {
		format = "gif"
	}
	target := ensureExtension(req.OutputPath, format)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return Fail("WRITE_FAILED", err.Error())
	}
	if err := animationSize(animation.Width, animation.Height, len(animation.Frames)); err != nil {
		return Fail("OUTPUT_TOO_LARGE", err.Error())
	}
	if err := writeAnimationContext(ctx, animation, target, format, req.Quality); err != nil {
		if contextDone(ctx) {
			return cancelResult()
		}
		if strings.HasPrefix(err.Error(), "不支持") {
			return Fail("GIF_BAD_REQUEST", err.Error())
		}
		return Fail("WRITE_FAILED", err.Error())
	}
	out := OK()
	out.OutputPath = target
	out.Count = len(animation.Frames)
	out.Width = animation.Width
	out.Height = animation.Height
	if st, e := os.Stat(target); e == nil {
		out.OutputSize = st.Size()
	}
	return out
}

func writeAnimationContext(ctx context.Context, a *Animation, target, format string, quality int) error {
	switch format {
	case "gif":
		return writeGIFContext(ctx, a, target, quality)
	case "apng", "png":
		return writeAPNGContext(ctx, a, target)
	case "webp":
		return writeAnimatedWebPContext(ctx, a, target, quality)
	default:
		return fmt.Errorf("不支持的输出格式: %s", format)
	}
}

func parallelFrames(n int, fn func(i int)) {
	if n <= 0 {
		return
	}
	workers := min(n, runtime.GOMAXPROCS(0))
	if workers <= 1 || n < 2 {
		for i := range n {
			fn(i)
		}
		return
	}
	var next int
	var mu sync.Mutex
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				i := next
				next++
				mu.Unlock()
				if i >= n {
					return
				}
				fn(i)
			}
		}()
	}
	wg.Wait()
}

func loopValue(loop int) int {
	if loop < 0 {
		return 0
	}
	return loop
}

func writeGIF(a *Animation, target string, quality int) error {
	return writeGIFContext(context.Background(), a, target, quality)
}

const gifDiffMinFrames = 20

func writeGIFContext(ctx context.Context, a *Animation, target string, quality int) error {
	if len(a.Frames) > gifDiffMinFrames {
		return writeGIFDiffContext(ctx, a, target, quality)
	}
	colors := gifColorsForQuality(quality)
	paletted := make([]*image.Paletted, len(a.Frames))
	delays := make([]int, len(a.Frames))
	parallelFrames(len(a.Frames), func(i int) {
		if ctx.Err() != nil {
			return
		}
		paletted[i] = toPaletted(a.Frames[i].Image, colors)
		delays[i] = max(2, a.Frames[i].Delay/10)
	})
	if err := ctx.Err(); err != nil {
		return err
	}
	return writePalettedFrames(ctx, a, paletted, delays, target)
}

// writePalettedFrames 把已经索引化的帧写成 GIF。
//
// 单独抽出来是因为差分与整幅两条路径共用它：差分的帧可以带子矩形边界，不能
// 假定每帧都是整幅尺寸。
func writePalettedFrames(ctx context.Context, a *Animation, paletted []*image.Paletted, delays []int, target string) error {
	// Disposal 全为 0（None）：差分帧依赖上一帧的画面保留，一旦改成「恢复背景」
	// 就会把没重写的区域刷成背景色。
	out := &gif.GIF{
		Image:     paletted,
		Delay:     delays,
		LoopCount: loopValue(a.Loop),
		Config:    image.Config{ColorModel: paletted[0].Palette, Width: a.Width, Height: a.Height},
	}
	return codec.WriteAtomic(target, func(file *os.File) error {
		if err := gif.EncodeAll(animationWriter{ctx, file}, out); err != nil {
			return err
		}
		return ctx.Err()
	})
}

// gifColorsForQuality maps the tool's quality slider onto a palette size. GIF
// carries at most 256 entries and one of them is the transparent key, so the
// usable colour count runs from 8 to 255.
func gifColorsForQuality(quality int) int {
	if quality <= 0 {
		quality = 90
	}
	quality = clampInt(quality, 1, 100)
	return clampInt(8+(quality-1)*247/99, 8, 255)
}

func writeAPNG(a *Animation, target string) error {
	return writeAPNGContext(context.Background(), a, target)
}

func writeAPNGContext(ctx context.Context, a *Animation, target string) error {
	out := apng.APNG{LoopCount: uint(loopValue(a.Loop))}
	for _, frame := range a.Frames {
		if err := ctx.Err(); err != nil {
			return err
		}
		delayMs := frame.Delay
		if delayMs <= 0 {
			delayMs = 100
		}
		divisor, remainder := delayMs, 1000
		for remainder != 0 {
			divisor, remainder = remainder, divisor%remainder
		}
		numerator, denominator := delayMs/divisor, 1000/divisor
		if numerator > math.MaxUint16 {
			return fmt.Errorf("APNG 无法精确表示 %d 毫秒的帧延迟", delayMs)
		}
		out.Frames = append(out.Frames, apng.Frame{
			Image:            frame.Image,
			DelayNumerator:   uint16(numerator),
			DelayDenominator: uint16(denominator),
			DisposeOp:        apng.DISPOSE_OP_NONE,
			BlendOp:          apng.BLEND_OP_SOURCE,
		})
	}
	return codec.WriteAtomic(target, func(file *os.File) error {
		if err := apng.Encode(animationWriter{ctx, file}, out); err != nil {
			return err
		}
		return ctx.Err()
	})
}

func writeAnimatedWebP(a *Animation, target string, quality int) error {
	return writeAnimatedWebPContext(context.Background(), a, target, quality)
}

func writeAnimatedWebPContext(ctx context.Context, a *Animation, target string, quality int) error {
	if quality <= 0 {
		quality = 80
	}
	out := &webp.WEBP{LoopCount: int(loopValue(a.Loop))}
	for _, frame := range a.Frames {
		if err := ctx.Err(); err != nil {
			return err
		}
		d := frame.Delay
		if d <= 0 {
			d = 100
		}
		out.Image = append(out.Image, frame.Image)
		out.Delay = append(out.Delay, d)
	}
	return codec.WriteAtomic(target, func(w *os.File) error {
		if err := webp.EncodeAll(animationWriter{ctx, w}, out, webp.Options{Quality: quality, Method: 4}); err != nil {
			return err
		}
		return ctx.Err()
	})
}

type animationWriter struct {
	ctx    context.Context
	writer io.Writer
}

func (writer animationWriter) Write(data []byte) (int, error) {
	if err := writer.ctx.Err(); err != nil {
		return 0, err
	}
	return writer.writer.Write(data)
}

type palLUTCache struct {
	gen uint32
	tag [32768]uint32
	idx [32768]uint8
}

var palLUTPool = sync.Pool{New: func() any { return new(palLUTCache) }}

func adaptivePalette(img image.Image, colors int) color.Palette {
	b := img.Bounds()
	stride := max(1, int(math.Ceil(math.Sqrt(float64(b.Dx()*b.Dy())/16384))))
	samples, _ := medianCut(img, colors, stride, 16, false)
	if len(samples) == 0 {
		return webPalette
	}
	pal := make(color.Palette, 0, len(samples)+1)
	pal = append(pal, color.NRGBA{})
	for _, c := range samples {
		pal = append(pal, c)
		if len(pal) >= 256 {
			break
		}
	}
	return pal
}

func toPaletted(img image.Image, colors int) *image.Paletted {
	pal := adaptivePalette(img, colors)
	var palRGB [256][3]int32
	palLen := min(len(pal), 256)
	for i := 1; i < palLen; i++ {
		if nc, ok := pal[i].(color.NRGBA); ok {
			palRGB[i] = [3]int32{int32(nc.R), int32(nc.G), int32(nc.B)}
		} else {
			pc := color.NRGBAModel.Convert(pal[i]).(color.NRGBA)
			palRGB[i] = [3]int32{int32(pc.R), int32(pc.G), int32(pc.B)}
		}
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	paletted := image.NewPaletted(image.Rect(0, 0, w, h), pal)

	cache := palLUTPool.Get().(*palLUTCache)
	cache.gen++
	if cache.gen == 0 {
		clear(cache.tag[:])
		cache.gen = 1
	}
	gen := cache.gen

	s := asNRGBA(img)
	for y := 0; y < h; y++ {
		sr := s.Pix[y*s.Stride:]
		dr := paletted.Pix[y*paletted.Stride:]
		for x := 0; x < w; x++ {
			o := x * 4
			if sr[o+3] < 128 {
				dr[x] = 0
				continue
			}
			r, g, b := sr[o+0], sr[o+1], sr[o+2]
			key := uint32(r>>3)<<10 | uint32(g>>3)<<5 | uint32(b>>3)
			if cache.tag[key] == gen {
				dr[x] = cache.idx[key]
				continue
			}
			best := 1
			bestDist := int32(1 << 30)
			ri, gi, bi := int32(r), int32(g), int32(b)
			for i := 1; i < palLen; i++ {
				dr0 := ri - palRGB[i][0]
				dg0 := gi - palRGB[i][1]
				db0 := bi - palRGB[i][2]
				if d := dr0*dr0 + dg0*dg0 + db0*db0; d < bestDist {
					bestDist = d
					best = i
				}
			}
			cache.tag[key] = gen
			cache.idx[key] = uint8(best)
			dr[x] = uint8(best)
		}
	}
	palLUTPool.Put(cache)
	return paletted
}

var webPalette = func() color.Palette {
	pal := color.Palette{color.NRGBA{}}
	steps := []uint8{0, 42, 85, 128, 170, 213, 255}
outer:
	for _, r := range steps {
		for _, g := range steps {
			for _, b := range steps {
				if len(pal) >= 255 {
					break outer
				}
				pal = append(pal, color.NRGBA{R: r, G: g, B: b, A: 255})
			}
		}
	}
	for len(pal) < 256 {
		pal = append(pal, color.NRGBA{R: 255, G: 255, B: 255, A: 128})
	}
	return pal
}()
