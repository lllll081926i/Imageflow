package ui

import (
	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

type style struct {
	Dark bool

	Brand            s.Color
	BrandDeep        s.Color
	BrandHover       s.Color
	BrandText        s.Color
	BrandSoft        s.Color
	BrandGlow        s.Color
	BrandGradientTo  s.Color
	BrandGradientHov s.Color

	Shell      s.Color
	Sidebar    s.Color
	Card       s.Color
	Section    s.Color
	CardHover  s.Color
	Recessed   s.Color
	Divider    s.Color
	DividerTop s.Color
	CardShadow s.Color

	Text    s.Color
	TextSub s.Color
	TextDim s.Color

	Success s.Color
	Warning s.Color
	Danger  s.Color

	RadiusCard    float32 // 16
	RadiusPanel   float32 // 12
	RadiusControl float32 // 10
	RadiusPill    float32 // 7
}

func newStyle(dark bool) style {
	if dark {
		return style{
			Dark:             true,
			Brand:            s.RGB(0x69, 0x7C, 0xF5),
			BrandDeep:        s.RGB(0x34, 0x4E, 0xF2),
			BrandHover:       s.RGB(0x83, 0x92, 0xF7),
			BrandText:        s.RGB(0x84, 0x94, 0xF9),
			BrandSoft:        s.RGBA(0x69, 0x7C, 0xF5, 0.16),
			BrandGlow:        s.RGBA(0x69, 0x7C, 0xF5, 0.35),
			BrandGradientTo:  s.RGB(0x58, 0x56, 0xD6),
			BrandGradientHov: s.RGB(0x6A, 0x66, 0xDA),

			Shell:      s.RGB(28, 28, 30),
			Sidebar:    s.RGB(38, 38, 40),
			Card:       s.RGB(44, 44, 46),
			Section:    s.RGB(35, 35, 38),
			CardHover:  s.RGB(54, 54, 56),
			Recessed:   s.RGB(34, 34, 36),
			Divider:    s.RGB(60, 60, 63),
			DividerTop: s.RGB(52, 52, 55),
			CardShadow: s.RGBA(0, 0, 0, 0.24),

			Text:    s.RGB(245, 245, 247),
			TextSub: s.RGB(174, 174, 178),
			TextDim: s.RGB(124, 124, 128),

			Success: s.RGB(48, 209, 88),
			Warning: s.RGB(255, 159, 10),
			Danger:  s.RGB(255, 69, 58),

			RadiusCard:    16,
			RadiusPanel:   12,
			RadiusControl: 10,
			RadiusPill:    7,
		}
	}
	return style{
		Brand:            s.RGB(0x35, 0x5C, 0xE8),
		BrandDeep:        s.RGB(0x25, 0x4B, 0xD6),
		BrandHover:       s.RGB(0x2A, 0x4E, 0xCF),
		BrandText:        s.RGB(0x25, 0x4B, 0xD6),
		BrandSoft:        s.RGBA(0x35, 0x5C, 0xE8, 0.10),
		BrandGlow:        s.RGBA(0x35, 0x5C, 0xE8, 0.25),
		BrandGradientTo:  s.RGB(0x2A, 0x4E, 0xCF),
		BrandGradientHov: s.RGB(0x58, 0x56, 0xD6),

		Shell:      s.RGB(245, 245, 247),
		Sidebar:    s.RGB(255, 255, 255),
		Card:       s.RGB(255, 255, 255),
		Section:    s.RGB(249, 250, 252),
		CardHover:  s.RGB(250, 250, 252),
		Recessed:   s.RGB(246, 247, 249),
		Divider:    s.RGB(231, 232, 236),
		DividerTop: s.RGB(238, 239, 242),
		CardShadow: s.RGBA(15, 23, 42, 0.05),

		Text:    s.RGB(17, 24, 39),
		TextSub: s.RGB(75, 85, 99),
		TextDim: s.RGB(156, 163, 175),

		Success: s.RGB(34, 197, 94),
		Warning: s.RGB(245, 158, 11),
		Danger:  s.RGB(239, 68, 68),

		RadiusCard:    16,
		RadiusPanel:   12,
		RadiusControl: 10,
		RadiusPill:    7,
	}
}

func styles() style {
	c := myui.Current()
	dark := myui.Untrack(func() bool { return c.Theme().Dark })
	return newStyle(dark)
}

func featureTint(index int, st style) s.Color {
	if st.Dark {
		palette := []s.Color{
			s.RGB(96, 165, 250),  // blue-400
			s.RGB(34, 211, 238),  // cyan-400
			s.RGB(192, 132, 252), // purple-400
			s.RGB(167, 139, 250), // violet-400
			s.RGB(45, 212, 191),  // teal-400
			s.RGB(251, 113, 133), // rose-400
			s.RGB(244, 114, 182), // pink-400
			s.RGB(251, 146, 60),  // orange-400
			s.RGB(251, 191, 36),  // amber-400
			s.RGB(248, 113, 113), // red-400
			s.RGB(129, 140, 248), // indigo-400
			s.RGB(52, 211, 153),  // emerald-400
			s.RGB(148, 163, 184), // slate-400
			s.RGB(74, 222, 128),  // green-400
			s.RGB(56, 189, 248),  // sky-400
			s.RGB(245, 158, 11),  // amber-500
			s.RGB(236, 72, 153),  // pink-500
			s.RGB(20, 184, 166),  // teal-500
			s.RGB(168, 85, 247),  // purple-500
			s.RGB(56, 189, 248),  // sky-400
			s.RGB(156, 163, 175), // gray-400
			s.RGB(217, 119, 6),   // amber-600
			s.RGB(74, 222, 128),  // green-400
			s.RGB(244, 114, 182), // pink-400
			s.RGB(129, 140, 248), // indigo-400
			s.RGB(250, 204, 21),  // yellow-400
			s.RGB(94, 234, 212),  // teal-300     EXIF / 隐私脱敏
			s.RGB(252, 165, 165), // red-300      重复图查重
			s.RGB(196, 181, 253), // violet-300   批量工作流
		}
		if index >= 0 && index < len(palette) {
			return palette[index]
		}
		return st.Brand
	}
	palette := []s.Color{
		s.RGB(59, 130, 246),  // blue-500     格式转换
		s.RGB(6, 182, 212),   // cyan-500     尺寸调整
		s.RGB(168, 85, 247),  // purple-500   图片裁剪
		s.RGB(139, 92, 246),  // violet-500   宫格切图
		s.RGB(20, 184, 166),  // teal-500     图片布局
		s.RGB(244, 63, 94),   // rose-500     图片拼图
		s.RGB(236, 72, 153),  // pink-500     长图拼接
		s.RGB(249, 115, 22),  // orange-500   批量水印
		s.RGB(217, 119, 6),   // amber-600    色彩提取
		s.RGB(239, 68, 68),   // red-500      图标生成
		s.RGB(99, 102, 241),  // indigo-500   转 PDF
		s.RGB(16, 185, 129),  // emerald-500  GIF 工具
		s.RGB(100, 116, 139), // slate-500    富文本制图
		s.RGB(34, 197, 94),   // green-500    图片压缩
		s.RGB(14, 165, 233),  // sky-500      基础编辑
		s.RGB(180, 83, 9),    // amber-700    自由布局
		s.RGB(190, 24, 93),   // pink-700     图片标注
		s.RGB(13, 148, 136),  // teal-600     截图美化
		s.RGB(147, 51, 234),  // purple-600   专业调色
		s.RGB(2, 132, 199),   // sky-600      滤镜效果
		s.RGB(75, 85, 99),    // gray-600     图片对比
		s.RGB(120, 53, 15),   // amber-900    图像分析
		s.RGB(22, 163, 74),   // green-600    像素画 / 点阵
		s.RGB(219, 39, 119),  // pink-600     表情包制作
		s.RGB(79, 70, 229),   // indigo-600   AI 高清放大
		s.RGB(202, 138, 4),   // yellow-600   智能抠图
		s.RGB(15, 118, 110),  // teal-700     EXIF / 隐私脱敏
		s.RGB(185, 28, 28),   // red-700      重复图查重
		s.RGB(109, 40, 217),  // violet-700   批量工作流
	}
	if index < 0 || index >= len(palette) {
		return st.Brand
	}
	return palette[index]
}

func featureTintPlate(index int, st style) s.Color {
	tint := featureTint(index, st)
	alpha := float32(38) / 255
	if st.Dark {
		alpha = float32(56) / 255
	}
	return s.RGBA(tint.R, tint.G, tint.B, alpha)
}

const featurePlateSize = 32
