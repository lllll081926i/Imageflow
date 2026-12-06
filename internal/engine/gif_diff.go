package engine

// gif_diff.go 用帧间差分压缩 GIF 体积。
//
// 视频相邻帧的差异往往只集中在局部：人物说话时背景几乎不动。逐帧写整幅画面会
// 把没变的大片区域重复写进文件。标准做法是只写变化区域，其余像素置透明索引，
// 靠 disposal=None 让上一帧的内容保留。
//
// 为什么不改「全局调色板」来省体积：实测 109 帧 / 480×510，全局调色板确实能到
// 6.8 MB，但 PSNR 从 37.6 跌到 26.5 dB（皮肤与暗部压成色块，肉眼可见）。差分
// 是正交的手段：调色板质量不变，只去掉重复像素。

import (
	"context"
	"image"
	"image/color"
)

// gifDiffTolerance 是判定「像素没变」的每通道容差。
//
// 取 6 而不是 0：调色板每帧独立生成，同一块静态背景在相邻两帧可能落到色表里
// 相近但不同的两项，容差为 0 就把这些像素全判成变化，差分几乎不省体积。
//
// 实测曲线（480×510 / 8 fps / 58 帧，PSNR 以逐帧整幅为基准 37.50 dB）：
//
//	tol=0  4.78 MB  37.46 dB
//	tol=2  4.33 MB  37.41 dB
//	tol=4  3.91 MB  37.22 dB
//	tol=6  3.36 MB  36.48 dB
//	tol=8  2.61 MB  34.93 dB
//	tol=12 1.39 MB  31.03 dB
//	tol=16 0.78 MB  28.28 dB
//
// 6 是拐点：再小基本不省体积，再大开始出现可见的残影（背景细节停住不动）。
const gifDiffTolerance = 6

// gifDiff 记录每一格「当前显示出来的颜色」。
//
// 关键是与「已显示的颜色」比较，而不是与上一帧的量化结果比较。否则内容缓慢
// 变化时（渐变色、缓慢移动的阴影）会一路沿用最早那一帧的颜色，误差逐帧累积，
// 最后整片区域都停在错误的颜色上。与已显示色比较时，只要偏差超过容差就会写回
// 真实颜色，误差因此始终被限制在一个容差之内，不会漂移。
type gifDiff struct {
	width, height int
	shown         []color.NRGBA
	started       bool
	enabled       bool
	// tolerance 是每通道容差，默认取 gifDiffTolerance。单独留一个字段是为了
	// 测试能扫出「容差取多少才有收益」的曲线。
	tolerance int
	// changed 是变化掩码，跨帧复用以免每帧都分配。
	changed []bool
}

func newGIFDiff(width, height int) *gifDiff {
	return &gifDiff{
		width:     width,
		height:    height,
		shown:     make([]color.NRGBA, width*height),
		enabled:   true,
		tolerance: gifDiffTolerance,
	}
}

// palettedFrame 把一帧转成索引图。首帧写完整画面，后续帧只写变化区域。
//
// 返回的 Paletted 的 Palette 里索引 0 是透明键（adaptivePalette 已保证），
// 因此 stdlib 会把帧标成透明，未变化的像素就保留上一帧的内容。
func (d *gifDiff) palettedFrame(img image.Image, colors int) *image.Paletted {
	full := toPaletted(img, colors)
	if !d.enabled || len(d.shown) != d.width*d.height {
		return full
	}
	// 首帧必须整幅写：还没有「上一帧」可保留。
	if !d.started {
		d.capture(full)
		return full
	}

	minX, minY, maxX, maxY := d.width, d.height, -1, -1
	changed := d.changed
	if cap(changed) < len(d.shown) {
		changed = make([]bool, len(d.shown))
		d.changed = changed
	}
	changed = changed[:len(d.shown)]
	for i := range changed {
		changed[i] = false
	}
	for y := 0; y < d.height && y < full.Bounds().Dy(); y++ {
		offset := full.PixOffset(0, y)
		base := y * d.width
		for x := 0; x < d.width; x++ {
			pixel, same := d.pixelAt(full, offset+x, d.shown[base+x])
			// shown 记录的是「当前屏幕上实际显示的颜色」。
			//
			// 只在像素真的被写入时才更新 shown：判定为「相同」的像素会被置成
			// 透明，屏幕上显示的仍然是旧颜色。若这时把 shown 改成新颜色，基准
			// 就跟着真实颜色走了，而屏幕没动——偏差因此逐帧累积（实测渐变区域
			// 40 帧后差 39 级）。
			changed[base+x] = !same
			if same {
				continue
			}
			d.shown[base+x] = pixel
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
			if y < minY {
				minY = y
			}
			if y > maxY {
				maxY = y
			}
		}
	}

	// 没有任何变化：仍然要占一帧来承载延迟，用 1×1 的透明像素，disposal 保持
	// None，上一帧画面因此原样留在屏幕上。
	if maxX < minX {
		return transparentFrame(full.Palette)
	}

	bounds := image.Rect(minX, minY, maxX+1, maxY+1)
	// 不能用「包围盒面积很大就写整幅」作为退路：视频里变化的像素散布在全画面，
	// 包围盒几乎总是整幅，而那正是最初版本一分不省的原因。真正的收益来自透明
	// 索引本身——LZW 对一长串相同索引压得非常好，所以即使包围盒是整幅，没变的
	// 像素置为透明键仍然能大幅减小。
	out := image.NewPaletted(bounds, full.Palette)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		source := full.PixOffset(bounds.Min.X, y)
		target := out.PixOffset(bounds.Min.X, y)
		base := y*d.width + bounds.Min.X
		for x := 0; x < bounds.Dx(); x++ {
			if changed[base+x] {
				out.Pix[target+x] = full.Pix[source+x]
			} else {
				// 透明键：保留上一帧在这一格的颜色。
				out.Pix[target+x] = 0
			}
		}
	}
	return out
}

// pixelAt 返回索引对应的颜色，以及它是否与已显示的颜色在容差内相同。
func (d *gifDiff) pixelAt(full *image.Paletted, pixOffset int, shown color.NRGBA) (color.NRGBA, bool) {
	index := full.Pix[pixOffset]
	pixel := color.NRGBAModel.Convert(full.Palette[index]).(color.NRGBA)
	return pixel, d.near(pixel, shown)
}

// near 判断两色在容差内是否可视为相同。
func (d *gifDiff) near(a, b color.NRGBA) bool {
	// 透明度不同不能视为相同：GIF 里透明像素显示的是背景，与实色不是一回事。
	if (a.A < 128) != (b.A < 128) {
		return false
	}
	return channelGap(a.R, b.R) <= d.tolerance &&
		channelGap(a.G, b.G) <= d.tolerance &&
		channelGap(a.B, b.B) <= d.tolerance
}

func channelGap(a, b uint8) int {
	if a > b {
		return int(a) - int(b)
	}
	return int(b) - int(a)
}

// capture 把整帧记为「已显示」，作为下一帧的差分基准。
func (d *gifDiff) capture(full *image.Paletted) {
	d.started = true
	for y := 0; y < d.height && y < full.Bounds().Dy(); y++ {
		offset := full.PixOffset(0, y)
		base := y * d.width
		for x := 0; x < d.width; x++ {
			d.shown[base+x] = color.NRGBAModel.Convert(full.Palette[full.Pix[offset+x]]).(color.NRGBA)
		}
	}
}

// transparentFrame 造一帧 1×1 的透明像素，只用来承载这一帧的延迟。
func transparentFrame(palette color.Palette) *image.Paletted {
	out := image.NewPaletted(image.Rect(0, 0, 1, 1), palette)
	out.Pix[0] = 0
	return out
}

// writeGIFDiffContext 是 writeGIFContext 的差分版本。
//
// 只在帧数较多时启用：短动画（几帧）的差分收益抵不上透明度与子帧带来的兼容性
// 风险，而且每帧都整幅写更利于播放器跳帧。
func writeGIFDiffContext(ctx context.Context, a *Animation, target string, quality int) error {
	colors := gifColorsForQuality(quality)
	paletted := make([]*image.Paletted, 0, len(a.Frames))
	delays := make([]int, 0, len(a.Frames))
	diff := newGIFDiff(a.Width, a.Height)
	for _, frame := range a.Frames {
		if err := ctx.Err(); err != nil {
			return err
		}
		paletted = append(paletted, diff.palettedFrame(frame.Image, colors))
		d := frame.Delay / 10
		if d < 2 {
			d = 2
		}
		delays = append(delays, d)
	}
	return writePalettedFrames(ctx, a, paletted, delays, target)
}


