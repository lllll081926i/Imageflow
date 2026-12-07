package ui

import myui "github.com/egoist/mygo/ui"

type style struct {
	Dark bool

	Brand            myui.Color
	BrandDeep        myui.Color
	BrandHover       myui.Color
	BrandText        myui.Color
	BrandSoft        myui.Color
	BrandGlow        myui.Color
	BrandGradientTo  myui.Color
	BrandGradientHov myui.Color

	Shell      myui.Color
	Sidebar    myui.Color
	Card       myui.Color
	Section    myui.Color
	CardHover  myui.Color
	Recessed   myui.Color
	Divider    myui.Color
	DividerTop myui.Color
	CardShadow myui.Color

	Text    myui.Color
	TextSub myui.Color
	TextDim myui.Color

	Success myui.Color
	Warning myui.Color
	Danger  myui.Color

	RadiusCard    float32 // 16
	RadiusPanel   float32 // 12
	RadiusControl float32 // 10
	RadiusPill    float32 // 7
}

func newStyle(dark bool) style {
	if dark {
		return style{
			Dark:             true,
			Brand:            myui.RGB(0x69, 0x7C, 0xF5),
			BrandDeep:        myui.RGB(0x34, 0x4E, 0xF2),
			BrandHover:       myui.RGB(0x83, 0x92, 0xF7),
			BrandText:        myui.RGB(0x84, 0x94, 0xF9),
			BrandSoft:        myui.RGBA(0x69, 0x7C, 0xF5, 0.16),
			BrandGlow:        myui.RGBA(0x69, 0x7C, 0xF5, 0.35),
			BrandGradientTo:  myui.RGB(0x58, 0x56, 0xD6),
			BrandGradientHov: myui.RGB(0x6A, 0x66, 0xDA),

			Shell:      myui.RGB(28, 28, 30),
			Sidebar:    myui.RGB(38, 38, 40),
			Card:       myui.RGB(44, 44, 46),
			Section:    myui.RGB(35, 35, 38),
			CardHover:  myui.RGB(54, 54, 56),
			Recessed:   myui.RGB(34, 34, 36),
			Divider:    myui.RGB(60, 60, 63),
			DividerTop: myui.RGB(52, 52, 55),
			CardShadow: myui.RGBA(0, 0, 0, 0.24),

			Text:    myui.RGB(245, 245, 247),
			TextSub: myui.RGB(174, 174, 178),
			TextDim: myui.RGB(124, 124, 128),

			Success: myui.RGB(48, 209, 88),
			Warning: myui.RGB(255, 159, 10),
			Danger:  myui.RGB(255, 69, 58),

			RadiusCard:    16,
			RadiusPanel:   12,
			RadiusControl: 10,
			RadiusPill:    7,
		}
	}
	return style{
		Brand:            myui.RGB(0x35, 0x5C, 0xE8),
		BrandDeep:        myui.RGB(0x25, 0x4B, 0xD6),
		BrandHover:       myui.RGB(0x2A, 0x4E, 0xCF),
		BrandText:        myui.RGB(0x25, 0x4B, 0xD6),
		BrandSoft:        myui.RGBA(0x35, 0x5C, 0xE8, 0.10),
		BrandGlow:        myui.RGBA(0x35, 0x5C, 0xE8, 0.25),
		BrandGradientTo:  myui.RGB(0x2A, 0x4E, 0xCF),
		BrandGradientHov: myui.RGB(0x58, 0x56, 0xD6),

		Shell:      myui.RGB(245, 245, 247),
		Sidebar:    myui.RGB(255, 255, 255),
		Card:       myui.RGB(255, 255, 255),
		Section:    myui.RGB(249, 250, 252),
		CardHover:  myui.RGB(250, 250, 252),
		Recessed:   myui.RGB(246, 247, 249),
		Divider:    myui.RGB(231, 232, 236),
		DividerTop: myui.RGB(238, 239, 242),
		CardShadow: myui.RGBA(15, 23, 42, 0.05),

		Text:    myui.RGB(17, 24, 39),
		TextSub: myui.RGB(75, 85, 99),
		TextDim: myui.RGB(156, 163, 175),

		Success: myui.RGB(34, 197, 94),
		Warning: myui.RGB(245, 158, 11),
		Danger:  myui.RGB(239, 68, 68),

		RadiusCard:    16,
		RadiusPanel:   12,
		RadiusControl: 10,
		RadiusPill:    7,
	}
}

func styles(c *myui.Context) style { return newStyle(c.Theme().Dark) }

func featureTint(index int, st style) myui.Color {
	if st.Dark {
		palette := []myui.Color{
			myui.RGB(96, 165, 250),  // blue-400
			myui.RGB(34, 211, 238),  // cyan-400
			myui.RGB(192, 132, 252), // purple-400
			myui.RGB(167, 139, 250), // violet-400
			myui.RGB(45, 212, 191),  // teal-400
			myui.RGB(251, 113, 133), // rose-400
			myui.RGB(244, 114, 182), // pink-400
			myui.RGB(251, 146, 60),  // orange-400
			myui.RGB(251, 191, 36),  // amber-400
			myui.RGB(248, 113, 113), // red-400
			myui.RGB(129, 140, 248), // indigo-400
			myui.RGB(52, 211, 153),  // emerald-400
			myui.RGB(148, 163, 184), // slate-400
			myui.RGB(74, 222, 128),  // green-400
			myui.RGB(56, 189, 248),  // sky-400
			myui.RGB(245, 158, 11),  // amber-500
			myui.RGB(236, 72, 153),  // pink-500
			myui.RGB(20, 184, 166),  // teal-500
			myui.RGB(168, 85, 247),  // purple-500
			myui.RGB(56, 189, 248),  // sky-400
			myui.RGB(156, 163, 175), // gray-400
			myui.RGB(217, 119, 6),   // amber-600
			myui.RGB(74, 222, 128),  // green-400
			myui.RGB(244, 114, 182), // pink-400
			myui.RGB(129, 140, 248), // indigo-400
			myui.RGB(250, 204, 21),  // yellow-400
		}
		if index >= 0 && index < len(palette) {
			return palette[index]
		}
		return st.Brand
	}
	palette := []myui.Color{
		myui.RGB(59, 130, 246),  // blue-500     格式转换
		myui.RGB(6, 182, 212),   // cyan-500     尺寸调整
		myui.RGB(168, 85, 247),  // purple-500   图片裁剪
		myui.RGB(139, 92, 246),  // violet-500   宫格切图
		myui.RGB(20, 184, 166),  // teal-500     图片布局
		myui.RGB(244, 63, 94),   // rose-500     图片拼图
		myui.RGB(236, 72, 153),  // pink-500     长图拼接
		myui.RGB(249, 115, 22),  // orange-500   批量水印
		myui.RGB(217, 119, 6),   // amber-600    色彩提取
		myui.RGB(239, 68, 68),   // red-500      图标生成
		myui.RGB(99, 102, 241),  // indigo-500   转 PDF
		myui.RGB(16, 185, 129),  // emerald-500  GIF 工具
		myui.RGB(100, 116, 139), // slate-500    富文本制图
		myui.RGB(34, 197, 94),   // green-500    图片压缩
		myui.RGB(14, 165, 233),  // sky-500      基础编辑
		myui.RGB(180, 83, 9),    // amber-700    自由布局
		myui.RGB(190, 24, 93),   // pink-700     图片标注
		myui.RGB(13, 148, 136),  // teal-600     截图美化
		myui.RGB(147, 51, 234),  // purple-600   专业调色
		myui.RGB(2, 132, 199),   // sky-600      滤镜效果
		myui.RGB(75, 85, 99),    // gray-600     图片对比
		myui.RGB(120, 53, 15),   // amber-900    图像分析
		myui.RGB(22, 163, 74),   // green-600    像素画 / 点阵
		myui.RGB(219, 39, 119),  // pink-600     表情包制作
		myui.RGB(79, 70, 229),   // indigo-600   AI 高清放大
		myui.RGB(202, 138, 4),   // yellow-600   智能抠图
	}
	if index < 0 || index >= len(palette) {
		return st.Brand
	}
	return palette[index]
}

func featureTintPlate(index int, st style) myui.Color {
	tint := featureTint(index, st)
	alpha := uint8(38)
	if st.Dark {
		alpha = 56
	}
	return myui.Color{R: tint.R, G: tint.G, B: tint.B, A: alpha}
}

const featurePlateSize = 32
