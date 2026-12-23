package ui

import (
	"fmt"

	"github.com/lllll081926i/imageflow-go/internal/icons"
)

type pageWorkflow struct {
	action string
	input  string
}

var pageWorkflows = map[string]pageWorkflow{
	ToolConvert:    {"转换格式", "拖入图片或文件夹"},
	ToolResize:     {"调整尺寸", "拖入图片或文件夹"},
	ToolCrop:       {"裁剪图片", "拖入图片或文件夹"},
	ToolGrid:       {"导出切片", "拖入图片或文件夹"},
	ToolLayoutPage: {"导出分割图", "拖入图片或文件夹"},
	ToolCollage:    {"导出拼图", "拖入多张图片"},
	ToolStitch:     {"拼接图片", "拖入多张图片"},
	ToolWatermark:  {"添加水印", "拖入图片或文件夹"},
	ToolPalette:    {"导出色板", "拖入图片或文件夹"},
	ToolIcon:       {"生成图标", "拖入标志图片"},
	ToolPDF:        {"生成 PDF", "拖入多张图片"},
	ToolGIF:        {"导出动图", "拖入动图或视频"},
	ToolRichText:   {"生成长图", "在右侧编辑内容，无需添加图片"},
	ToolCompress:   {"压缩图片", "拖入图片或文件夹"},
	ToolEdit:       {"导出编辑结果", "拖入图片或文件夹"},
	ToolStudio:     {"导出画布", "在右侧添加图层，或拖入图片"},
	ToolAnnotate:   {"导出标注图", "拖入图片"},
	ToolScreenshot: {"导出美化图", "拖入截图"},
	ToolGrade:      {"导出调色图", "拖入图片"},
	ToolFilter:     {"导出滤镜图", "拖入图片"},
	ToolCompare:    {"导出对比报告", "拖入图片，或在右侧直接选图"},
	ToolAnalysis:   {"分析图片", "拖入图片，或在右侧直接选图"},
	ToolPixel:      {"导出像素图", "拖入图片"},
	ToolEmote:      {"导出表情", "拖入静图或动图"},
	ToolUpscale:    {"放大图片", "拖入或粘贴图片"},
	ToolCutout:     {"导出抠图", "拖入图片"},
	ToolMetadata:   {"脱敏导出", "拖入图片或文件夹"},
	ToolDedupe:     {"开始查重", "拖入多张图片或文件夹"},
	ToolPipeline:   {"运行工作流", "拖入图片或文件夹"},
}

func workflowFor(tool Tool) pageWorkflow {
	if tool == nil {
		return pageWorkflow{"开始处理", "点击选择文件，或拖入文件夹"}
	}
	workflow := pageWorkflows[tool.ID()]
	switch current := tool.(type) {
	case *GIFTool:
		current.ensure()
		switch gifActionKeys[current.action] {
		case "reverse":
			workflow.action = "导出倒放动图"
		case "boomerang":
			workflow.action = "导出往返动图"
		case "create":
			workflow.action = "合成动图"
			workflow.input = "拖入多张图片"
		case "change_speed":
			workflow.action = "导出变速动图"
		case "compress":
			workflow.action = "压缩动图"
		case "resize":
			workflow.action = "导出缩放动图"
		case "export_frames":
			workflow.action = "导出帧图片"
			workflow.input = "拖入动图或视频"
		}
	case *CompareTool:
		switch {
		case current.reference == "":
			workflow.action = "选择参考图"
		case current.result == "":
			workflow.action = "选择结果图"
		case current.busy:
			workflow.action = "正在计算指标…"
		case !current.metrics.Computable:
			workflow.action = "重新计算指标"
		}
	case *ResizeTool:
		if current.mode == 3 {
			workflow.action = "导出多尺寸图片"
		}
	case *PDFTool:
		if current.mode == 1 {
			workflow.action = "提取 PDF 图片"
			workflow.input = "在右侧选择 PDF 文档"
		}
	case *MetadataTool:
		if current.mode == 1 {
			workflow.action = "生成摄影边框"
		}
	}
	return workflow
}

func (a *App) pageAction(tool Tool) (string, *icons.Glyph, bool, func()) {
	label := workflowFor(tool).action
	switch current := tool.(type) {
	case *PDFTool:
		if current.mode == 1 {
			if current.extractPDF == "" {
				return "选择 PDF 文档", icons.FolderOpen(), false, func() {
					a.pickPDFInto(&current.extractPDF, func() { a.syncPanelControls(); a.bumpPanel() })
				}
			}
			return label, icons.Download(), false, a.Start
		}
	case *CompareTool:
		choose := func(path *string) func() {
			return func() { a.pickImageInto(path, func() { current.recompute(a) }) }
		}
		switch {
		case current.reference == "":
			return label, icons.FolderOpen(), false, choose(&current.reference)
		case current.result == "":
			return label, icons.FolderOpen(), false, choose(&current.result)
		case current.busy:
			return label, icons.Activity(), true, a.Start
		case !current.metrics.Computable:
			return label, icons.Activity(), false, func() { current.recompute(a) }
		}
	case *UpscaleTool:
		return current.primaryAction(a)
	case *DedupeTool:
		if _, busy, _ := current.scanJob.snapshot(); busy {
			return "正在查重…", icons.Layers(), true, a.Start
		}
	case *AnalysisTool:
		if current.busy {
			return "正在分析…", icons.Activity(), true, a.Start
		}
		if current.path == "" && a.selectedPreviewPath() == "" {
			return "选择要分析的图片", icons.FolderOpen(), false, func() {
				a.pickImageInto(&current.path, func() { current.analyse(a, current.path) })
			}
		}
	}
	if n := a.Session.Len(); n > 1 && toolSupportsSingleExport(tool) {
		label += fmt.Sprintf(" · 全部 %d 张", n)
	}
	return label, icons.Play(), a.Session.Len() == 0 && !toolRunsWithoutList(tool), a.Start
}
