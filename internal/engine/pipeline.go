package engine

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/output"
	"github.com/lllll081926i/imageflow-go/internal/paths"
)

// PipelineConfig describes a multi-step in-memory processing recipe executed in a single decode/encode pass.
type PipelineConfig struct {
	AutoTrim      bool `json:"auto_trim,omitempty"`
	TrimTolerance int  `json:"trim_tolerance,omitempty"`

	CropEnabled bool   `json:"crop_enabled,omitempty"`
	CropRatioW  int    `json:"crop_ratio_w,omitempty"`
	CropRatioH  int    `json:"crop_ratio_h,omitempty"`
	CropAnchor  string `json:"crop_anchor,omitempty"`

	ResizeEnabled   bool `json:"resize_enabled,omitempty"`
	ResizeLongEdge  int  `json:"resize_long_edge,omitempty"`
	ResizeNoUpscale bool `json:"resize_no_upscale,omitempty"`

	RadiusPct int `json:"radius_pct,omitempty"`

	FilterEnabled  bool    `json:"filter_enabled,omitempty"`
	FilterKind     string  `json:"filter_kind,omitempty"`
	FilterStrength float64 `json:"filter_strength,omitempty"`

	WatermarkEnabled bool   `json:"watermark_enabled,omitempty"`
	WatermarkText    string `json:"watermark_text,omitempty"`
	WatermarkPos     string `json:"watermark_pos,omitempty"`
	WatermarkOpacity int    `json:"watermark_opacity,omitempty"`

	ScreenshotEnabled bool   `json:"screenshot_enabled,omitempty"`
	ScreenshotPad     int    `json:"screenshot_pad,omitempty"`
	ScreenshotRadius  int    `json:"screenshot_radius,omitempty"`
	ScreenshotWindow  string `json:"screenshot_window,omitempty"`
	ScreenshotBG1     string `json:"screenshot_bg1,omitempty"`
	ScreenshotBG2     string `json:"screenshot_bg2,omitempty"`

	OutputFormat  string `json:"output_format,omitempty"` // "auto","jpg","png","webp","avif","smallest"
	Quality       int    `json:"quality,omitempty"`
	TargetKB      int    `json:"target_kb,omitempty"`
	LossyPNG      bool   `json:"lossy_png,omitempty"`
	StripMetadata bool   `json:"strip_metadata,omitempty"`
}

// PipelineRecipe is a named built-in recipe ready for one-click use.
type PipelineRecipe struct {
	Key    string
	Label  string
	Config PipelineConfig
}

// BuiltinPipelineRecipes ships four high-frequency real-world multi-step workflows.
var BuiltinPipelineRecipes = []PipelineRecipe{
	{
		Key:   "ecommerce",
		Label: "电商主图",
		Config: PipelineConfig{
			AutoTrim: true, TrimTolerance: 10,
			CropEnabled: true, CropRatioW: 1, CropRatioH: 1, CropAnchor: "c",
			ResizeEnabled: true, ResizeLongEdge: 1200, ResizeNoUpscale: true,
			OutputFormat: "webp", Quality: 88, StripMetadata: true,
		},
	},
	{
		Key:   "blog",
		Label: "博客配图",
		Config: PipelineConfig{
			ResizeEnabled: true, ResizeLongEdge: 1600, ResizeNoUpscale: true,
			WatermarkEnabled: true, WatermarkText: "ImageFlow", WatermarkPos: "br", WatermarkOpacity: 45,
			OutputFormat: "jpg", Quality: 85, TargetKB: 300, StripMetadata: true,
		},
	},
	{
		Key:   "social_shot",
		Label: "社媒截图",
		Config: PipelineConfig{
			ScreenshotEnabled: true, ScreenshotPad: 48, ScreenshotRadius: 14, ScreenshotWindow: "macos",
			ScreenshotBG1: "#6366F1", ScreenshotBG2: "#EC4899",
			OutputFormat: "png", Quality: 82, LossyPNG: true, StripMetadata: true,
		},
	},
	{
		Key:   "privacy_share",
		Label: "隐私轻分享",
		Config: PipelineConfig{
			ResizeEnabled: true, ResizeLongEdge: 1920, ResizeNoUpscale: true,
			OutputFormat: "smallest", Quality: 82, StripMetadata: true,
		},
	},
}

// RenderPipeline executes all enabled in-memory image stages without touching disk.
func RenderPipeline(ctx context.Context, src image.Image, cfg PipelineConfig, inputPath string, batchIndex int) (image.Image, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if src == nil {
		return nil, fmt.Errorf("缺少源图像")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cur := src

	if cfg.AutoTrim {
		cur = AutoTrimImage(cur, cfg.TrimTolerance)
	}
	if cfg.CropEnabled && cfg.CropRatioW > 0 && cfg.CropRatioH > 0 {
		anchor := cfg.CropAnchor
		if anchor == "" {
			anchor = "c"
		}
		var err error
		cur, err = RenderCropImage(cur, CropRequest{
			RatioW: cfg.CropRatioW, RatioH: cfg.CropRatioH, Anchor: anchor,
		})
		if err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cfg.ResizeEnabled && cfg.ResizeLongEdge > 0 {
		var err error
		cur, err = applyResizeWithOptions(cur, ResizeSpec{
			Mode: "long_edge", LongEdge: cfg.ResizeLongEdge, MaintainAR: true,
		}, cfg.ResizeNoUpscale, "lanczos")
		if err != nil {
			return nil, err
		}
	}
	if cfg.RadiusPct > 0 {
		cur = roundCorners(cur, clamp(cfg.RadiusPct, 0, 50), "")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cfg.FilterEnabled && cfg.FilterKind != "" {
		strength := cfg.FilterStrength
		if strength <= 0 {
			strength = 80
		}
		cur = ApplyFilter(cur, FilterRequest{Kind: cfg.FilterKind, Strength: strength, Amount: 50, Radius: 6})
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cfg.WatermarkEnabled && strings.TrimSpace(cfg.WatermarkText) != "" {
		pos := cfg.WatermarkPos
		if pos == "" {
			pos = "br"
		}
		op := cfg.WatermarkOpacity
		if op <= 0 {
			op = 50
		}
		b := cur.Bounds()
		wmText := expandWatermarkTokens(cfg.WatermarkText, inputPath, b.Dx(), b.Dy(), batchIndex)
		var err error
		cur, err = RenderWatermarkImage(cur, WatermarkRequest{
			Text: wmText, SizeMode: "percent", FontSize: 4, Color: "#FFFFFF",
			Opacity: op, Position: pos, Margin: 24, Shadow: true,
		})
		if err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cfg.ScreenshotEnabled {
		pad := cfg.ScreenshotPad
		if pad <= 0 {
			pad = 40
		}
		bg1 := cfg.ScreenshotBG1
		if bg1 == "" {
			bg1 = "#6366F1"
		}
		bg2 := cfg.ScreenshotBG2
		var err error
		cur, err = RenderScreenshot(cur, ScreenshotRequest{
			Padding:        pad,
			Radius:         clamp(cfg.ScreenshotRadius, 0, 80),
			FrameRadius:    clamp(cfg.ScreenshotRadius+4, 0, 80),
			ShadowDistance: 24,
			ShadowOpacity:  0.28,
			Background:     bg1,
			BackgroundTo:   bg2,
			GradientAngle:  135,
			WindowStyle:    cfg.ScreenshotWindow,
		})
		if err != nil {
			return nil, err
		}
	}
	if err := output.CheckImage(cur); err != nil {
		return nil, err
	}
	return cur, nil
}

// RunPipeline processes inputPath through all enabled stages in memory and encodes once to outputPath.
func RunPipeline(ctx context.Context, inputPath, outputPath string, cfg PipelineConfig, batchIndex int, conflict string) Result {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return Fail("CANCELLED", "已取消")
	}
	if strings.TrimSpace(inputPath) == "" || strings.TrimSpace(outputPath) == "" {
		return Fail("BAD_INPUT", "缺少输入或输出路径")
	}
	opened, err := codec.OpenSRGBContext(ctx, inputPath)
	if err != nil {
		if ctx.Err() != nil {
			return Fail("CANCELLED", "已取消")
		}
		return Fail("READ_FAILED", err.Error())
	}
	processed, err := RenderPipeline(ctx, opened.Image, cfg, inputPath, batchIndex)
	if err != nil {
		if ctx.Err() != nil {
			return Fail("CANCELLED", "已取消")
		}
		return Fail("PIPELINE_FAILED", err.Error())
	}

	fmtName := CompressionFormat(inputPath, cfg.OutputFormat)
	if fmtName == "" {
		fmtName = "png"
	}
	if (fmtName == "jpg" || fmtName == "jpeg") && !imageIsOpaque(processed) {
		processed = compositeOnto(processed, color.NRGBA{255, 255, 255, 255})
	}
	req := CompressRequest{
		Format:           fmtName,
		Quality:          cfg.Quality,
		TargetKB:         cfg.TargetKB,
		LossyPNG:         cfg.LossyPNG,
		ConflictStrategy: conflict,
	}
	if !cfg.StripMetadata {
		req.InputPath = inputPath
	}
	data, actualFmt, w, h, err := EncodeImage(ctx, processed, fmtName, req)
	if err != nil {
		if ctx.Err() != nil {
			return Fail("CANCELLED", "已取消")
		}
		return Fail("ENCODE_FAILED", err.Error())
	}
	target := ensureExtension(outputPath, actualFmt)
	if fmtName == "smallest" && conflict != "" {
		resolved, skipped, rerr := paths.ResolveOutput(target, nil, conflict)
		if rerr != nil {
			return Fail("BAD_INPUT", rerr.Error())
		}
		if skipped {
			return Skip("目标已存在")
		}
		target = resolved
	}
	if ctx.Err() != nil {
		return Fail("CANCELLED", "已取消")
	}
	inAbs, _ := filepath.Abs(inputPath)
	outAbs, _ := filepath.Abs(target)
	if strings.EqualFold(inAbs, outAbs) {
		return Fail("BAD_INPUT", "工作流输出不能覆盖输入原图")
	}
	if err := output.Atomic(target, func(dst *os.File) error {
		_, werr := dst.Write(data)
		return werr
	}); err != nil {
		return Fail("WRITE_FAILED", err.Error())
	}
	res := withSizes(OK(), inputPath, target)
	res.OutputPath, res.Width, res.Height = target, w, h
	res.Message = FormatSizeChange(res.InputSize, res.OutputSize)
	return res
}
