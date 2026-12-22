package ui

import (
	"encoding/json"
	"testing"
)

// TestExtraToolsPersistParams pins the new persistable tool implementations:
// exporting, importing into a fresh tool and resetting must round-trip without
// losing any field.
func TestExtraToolsPersistParams(t *testing.T) {
	cases := []struct {
		name  string
		tool  persistableTool
		fresh func() persistableTool
		tune  func(persistableTool)
	}{
		{"grid", &GridTool{}, func() persistableTool { return &GridTool{} }, func(p persistableTool) {
			p.(*GridTool).grid, p.(*GridTool).format, p.(*GridTool).quality = 4, "jpg", 88
		}},
		{"layout", &LayoutTool{}, func() persistableTool { return &LayoutTool{} }, func(p persistableTool) {
			p.(*LayoutTool).rows, p.(*LayoutTool).cols, p.(*LayoutTool).square = 4, 2, true
		}},
		{"pdf", &PDFTool{}, func() persistableTool { return &PDFTool{} }, func(p persistableTool) {
			x := p.(*PDFTool)
			x.mode, x.layout, x.rows, x.cols, x.pageSize = 0, "grid", 3, 2, "A3"
			x.margin, x.title, x.author, x.orientation, x.fitMode, x.quality = 24, "标题", "作者", 1, "cover", 88
		}},
		{"icon", &IconTool{}, func() persistableTool { return &IconTool{} }, func(p persistableTool) {
			x := p.(*IconTool)
			x.padding, x.radius, x.fitMode, x.bgHex = 12, 20, 1, "#FFFFFF"
			x.withICNS, x.withManifest, x.appName = true, true, "Demo"
		}},
		{"gif", &GIFTool{}, func() persistableTool { return &GIFTool{} }, func(p persistableTool) {
			x := p.(*GIFTool)
			x.action, x.loop, x.speed, x.quality, x.width, x.height = 2, 1, 1.5, 70, 640, 360
			x.frameStart, x.frameEnd, x.maintain, x.format = 2, 9, false, "apng"
			x.sourceFPS, x.videoMaxSide, x.startSec, x.endSec = 15, 480, 1.5, 4.5
		}},
		{"richtext", &RichTextTool{}, func() persistableTool { return &RichTextTool{} }, func(p persistableTool) {
			x := p.(*RichTextTool)
			x.inputMode, x.markdown, x.width, x.padding, x.fontSize, x.lineHeight = 1, "# 标题", 1000, 32, 22, 1.8
			x.theme, x.fontName, x.bgHex, x.textHex, x.headingHex, x.accentHex = "dark", "", "#111111", "#FAFAFA", "#FFFFFF", "#FF0000"
			x.heading, x.body, x.quote, x.listItems = "标题", "正文", "引用", "一\n二"
		}},
		{"emote", &EmoteTool{}, func() persistableTool { return &EmoteTool{} }, func(p persistableTool) {
			x := p.(*EmoteTool)
			x.template, x.top, x.bottom, x.center, x.size = 2, "上", "下", "中", 42
			x.colorHex, x.stroke, x.strokeHex, x.shadow = "#FFEE00", 5, "#112233", true
			x.bubbleHex, x.stickerBorder, x.platformSize = "#AABBCC", 6, 2
			x.start, x.end, x.applyLoop, x.loop, x.format = 3, 8, true, 2, 1
		}},
		{"collageStudio", &CollageStudioTool{}, func() persistableTool { return &CollageStudioTool{} }, func(p persistableTool) {
			x := p.(*CollageStudioTool)
			x.width, x.height, x.preset, x.bgHex, x.step = 900, 600, "wide", "#102030", 5
		}},
		{"palette", &PaletteTool{}, func() persistableTool { return &PaletteTool{} }, func(p persistableTool) {
			x := p.(*PaletteTool)
			x.swatchHeight, x.count, x.includeText, x.format = 140, 14, false, "webp"
		}},
		{"metadata", &MetadataTool{}, func() persistableTool { return &MetadataTool{} }, func(p persistableTool) {
			x := p.(*MetadataTool)
			x.mode, x.frameDark = 1, true
		}},
		{"dedupe", &DedupeTool{}, func() persistableTool { return &DedupeTool{} }, func(p persistableTool) {
			p.(*DedupeTool).threshold = 10
		}},
		{"compare", &CompareTool{}, func() persistableTool { return &CompareTool{} }, func(p persistableTool) {
			x := p.(*CompareTool)
			x.align, x.gain, x.showDiff, x.viewMode = 1, 4, true, 2
		}},
		{"analysis", &AnalysisTool{}, func() persistableTool { return &AnalysisTool{} }, func(p persistableTool) {
			x := p.(*AnalysisTool)
			x.logY, x.showRGB, x.channelMask = true, false, 0x1F
		}},
		{"annotate", &AnnotateTool{}, func() persistableTool { return &AnnotateTool{} }, func(p persistableTool) {
			x := p.(*AnnotateTool)
			x.tool, x.colorHex, x.width, x.text, x.size, x.strength, x.fill = 2, "#00FF00", 8, "标注", 32, 20, true
		}},
		{"cutout", &CutoutTool{}, func() persistableTool { return &CutoutTool{} }, func(p persistableTool) {
			x := p.(*CutoutTool)
			x.model, x.feather, x.despill, x.threshold = "u2netp", 3, 40, 0.4
			x.bgMode, x.bgHex, x.bgToHex, x.idPreset = 2, "#112233", "#445566", 2
			x.printSheet, x.autoTrim, x.outlineWidth, x.outlineHex, x.shadow, x.outFormat = true, true, 5, "#FFFFFF", true, 2
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := any(tc.tool).(persistableTool); !ok {
				t.Fatalf("%s 未实现 persistableTool", tc.name)
			}
			tc.tune(tc.tool)
			exported, err := tc.tool.ExportParams()
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(exported)
			if err != nil {
				t.Fatal(err)
			}
			imported := tc.fresh()
			if err := imported.ImportParams(raw); err != nil {
				t.Fatal(err)
			}
			again, err := imported.ExportParams()
			if err != nil {
				t.Fatal(err)
			}
			want, _ := json.Marshal(again)
			if string(raw) != string(want) {
				t.Fatalf("round-trip mismatch:\n got %s\nwant %s", want, raw)
			}
			imported.ResetDefaults()
			reset, err := imported.ExportParams()
			if err != nil {
				t.Fatal(err)
			}
			if fresh, _ := json.Marshal(reset); string(fresh) == string(raw) {
				t.Fatalf("ResetDefaults 后参数与自定义参数相同：%s", raw)
			}
			if _, ok := any(tc.tool).(persistableTool); !ok {
				t.Fatal("not persistable")
			}
		})
	}
}
