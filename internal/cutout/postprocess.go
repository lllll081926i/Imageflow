package cutout

import (
	"image"
	"image/color"
	"math"
)

// Options 是一次抠图的参数。
type Options struct {
	// Feather 是边缘羽化半径，单位是原图像素。0 表示不羽化。
	//
	// 默认 1：模型输出的蒙版在边界上是一圈硬台阶，贴到新背景上会看到锯齿和原
	// 背景色的残边。1 像素的高斯羽化足以消除台阶，又不会吃掉细节。
	Feather float64
	// Despill 是去色溢出强度，0–100。
	//
	// 抠图模型的蒙版经常在原背景色附近留下半透明残边，白底人像最常见。去溢出的
	// 做法是把被判定为「半透明」的像素往它的邻域中性色方向拉，强度控制拉动幅度。
	Despill float64
	// Threshold 是蒙版二值化的分界值，0–255。0 表示不做二值化，保留软边。
	Threshold int
}

// DefaultOptions 是界面首次打开时的参数：轻度羽化、去白边，不二值化。
func DefaultOptions() Options { return Options{Feather: 1, Despill: 30} }

// maxCutoutPixels 是抠图可接受的输入像素上限。
//
// 比项目共用的 6400 万像素输出预算小得多，因为抠图每张图要同时持有：原图 NRGBA
// （4 B/px）、结果 NRGBA（4 B/px）、Alpha 蒙版（1 B/px）、羽化用的两个 float32 缓冲
// （4 B/px × 2）。即使每步都及时释放，峰值也超过 17 B/px：6400 万像素就是 1.1 GB。
// 2000 万像素（约 5500×3600）的峰值约 340 MB，是“能做完且不会把机器拖卡”的量级。
//
// 超过上限时明确拒绝并报出实际尺寸，不静默降采样：降采样会改变用户拿到手的像素
// 尺寸，而抠图的输出必须与原图同尺寸。
const maxCutoutPixels = 20_000_000

// checkInputSize 在分配任何大缓冲之前拦住过大的输入。
func checkInputSize(width, height int) error {
	if width <= 0 || height <= 0 {
		return newError(CodeInputFailed, "图片尺寸无效：%d×%d", width, height)
	}
	if pixels := width * height; pixels > maxCutoutPixels {
		return newError(CodeInputFailed,
			"图片为 %d×%d（%d 万像素），超过抠图可处理的 %d 万像素上限，请先缩小图片",
			width, height, pixels/10000, maxCutoutPixels/10000)
	}
	return nil
}

// Apply 把蒙版合成为带 Alpha 的结果图。
//
// 只改 Alpha，R/G/B 一律保留原像素：这是「仅透明 PNG」的输出约定，也是后续要做
// 换背景时唯一正确的中间结果。蒙版先放大回原图尺寸，再做羽化与去溢出。
func Apply(source image.Image, mask []uint8, spec Spec, side int, options Options) *image.NRGBA {
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	result := image.NewNRGBA(image.Rect(0, 0, width, height))
	if width <= 0 || height <= 0 || side <= 0 {
		return result
	}
	alpha := resizeMask(mask, side, width, height)
	if options.Threshold > 0 {
		binarize(alpha, options.Threshold)
	}
	if options.Feather > 0 {
		alpha = feather(alpha, width, height, options.Feather)
	}
	premultiplySource(source, result, alpha)
	if options.Despill > 0 {
		despill(result, options.Despill)
	}
	return result
}

// resizeMask 把 side×side 的蒙版双线性放大到 width×height。
//
// 蒙版比原图小很多（320 或 1024 对上一张 4000 像素的照片），必须插值放大而不是
// 最近邻，否则边缘会出现 blocks。
func resizeMask(mask []uint8, side, width, height int) []uint8 {
	out := make([]uint8, width*height)
	if len(mask) < side*side {
		return out
	}
	for y := 0; y < height; y++ {
		sourceY := (float64(y) + 0.5) * float64(side) / float64(height) - 0.5
		for x := 0; x < width; x++ {
			sourceX := (float64(x) + 0.5) * float64(side) / float64(width) - 0.5
			out[y*width+x] = sampleMask(mask, side, sourceX, sourceY)
		}
	}
	return out
}

// sampleMask 在蒙版上做双线性采样，越界按边缘夹取。
func sampleMask(mask []uint8, side int, x, y float64) uint8 {
	maximum := float64(side - 1)
	x = clampFloat(x, 0, maximum)
	y = clampFloat(y, 0, maximum)
	x0, y0 := int(x), int(y)
	x1, y1 := min(x0+1, side-1), min(y0+1, side-1)
	fx, fy := x-float64(x0), y-float64(y0)
	top := float64(mask[y0*side+x0])*(1-fx) + float64(mask[y0*side+x1])*fx
	bottom := float64(mask[y1*side+x0])*(1-fx) + float64(mask[y1*side+x1])*fx
	return uint8(min(math.Round(top*(1-fy)+bottom*fy), 255))
}

// binarize 按阈值把蒙版分成完全不透明与完全透明。
func binarize(alpha []uint8, threshold int) {
	for i, value := range alpha {
		if int(value) >= threshold {
			alpha[i] = 255
		} else {
			alpha[i] = 0
		}
	}
}

// feather 做一次可分离的盒式模糊（先横后纵），半宽由半径决定。
//
// 分离式模糊是 O(n) 的，对一张 4000×3000 的图也只需几毫秒；直接在二维上做高斯
// 卷积会随半径平方增长。一次可分离模糊的过渡带宽度约等于 2×半宽，所以半宽直接
// 取半径就能让界面上的「N px」等于真实的过渡像素数。
//
// 旧实现用三次盒式模糊并写 radius*3，把 1 px 的羽化做成了 9 px；更糟的是小
// 半径会被除法与四舍五入压成同一个整数，拖动滑块没有区别。
func feather(alpha []uint8, width, height int, radius float64) []uint8 {
	half := int(math.Round(radius))
	if half < 1 {
		// 任意正半径都至少做一次 1 px 的模糊：0 会让「开启羽化」看起来完全无效。
		half = 1
	}
	if width <= 0 || height <= 0 {
		return append([]uint8(nil), alpha...)
	}
	// 用 float32 而不是 float64：一张 4000×3000 的图有两个全尺寸缓冲，float64 要
	// 192 MB，float32 只要 96 MB。羽化只需要 8 位精度，float64 的额外精度白花内存。
	buffer := make([]float32, len(alpha))
	for i, value := range alpha {
		buffer[i] = float32(value)
	}
	scratch := make([]float32, len(alpha))
	boxBlurHorizontal(buffer, scratch, width, height, half)
	boxBlurVertical(scratch, buffer, width, height, half)
	out := make([]uint8, len(alpha))
	for i, value := range buffer {
		out[i] = uint8(min(math.Round(float64(value)), 255))
	}
	return out
}

// boxBlurHorizontal 对每行做一次半径为 radius 的滑动平均，边缘按夹取处理。
func boxBlurHorizontal(source, target []float32, width, height, radius int) {
	window := 2*radius + 1
	for y := 0; y < height; y++ {
		row := y * width
		sum := float32(0)
		for i := -radius; i <= radius; i++ {
			sum += source[row+clampInt(i, 0, width-1)]
		}
		for x := 0; x < width; x++ {
			target[row+x] = sum / float32(window)
			leaving := clampInt(x-radius, 0, width-1)
			entering := clampInt(x+radius+1, 0, width-1)
			sum += source[row+entering] - source[row+leaving]
		}
	}
}

// boxBlurVertical 对每列做同样的滑动平均。
func boxBlurVertical(source, target []float32, width, height, radius int) {
	window := 2*radius + 1
	for x := 0; x < width; x++ {
		sum := float32(0)
		for i := -radius; i <= radius; i++ {
			sum += source[clampInt(i, 0, height-1)*width+x]
		}
		for y := 0; y < height; y++ {
			target[y*width+x] = sum / float32(window)
			leaving := clampInt(y-radius, 0, height-1)
			entering := clampInt(y+radius+1, 0, height-1)
			sum += source[entering*width+x] - source[leaving*width+x]
		}
	}
}

// premultiplySource 把原图像素与蒙版 Alpha 写进结果图。
//
// 原图可能自带 Alpha（例如又要抠一张透明 PNG）。这种情况下最终 Alpha 是外积：
// 只有「原本不透明」且「模型判为主体」的像素才留下来。
func premultiplySource(source image.Image, result *image.NRGBA, alpha []uint8) {
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			sourceX, sourceY := bounds.Min.X+x, bounds.Min.Y+y
			pixel := pixelNRGBA(source, sourceX, sourceY)
			index := y*width + x
			sourceAlpha := uint32(pixel.A)
			combined := uint32(alpha[index]) * sourceAlpha / 255
			target := result.PixOffset(x, y)
			result.Pix[target] = pixel.R
			result.Pix[target+1] = pixel.G
			result.Pix[target+2] = pixel.B
			result.Pix[target+3] = uint8(combined)
		}
	}
}

// despill 抑制半透明边缘上的原背景色溢出。
//
// 只处理 0 < alpha < 255 的像素：全透明与全不透明的像素不该被改动，否则会把
// 主体自身的颜色也一起拉灰。做法是把每个通道往「三通道中间值」靠，强度是线性
// 系数。这是低成本的邻域中性色近似，不引入额外的边缘检测。
func despill(result *image.NRGBA, strength float64) {
	ratio := clampFloat(strength/100, 0, 1)
	if ratio <= 0 {
		return
	}
	for index := 0; index+3 < len(result.Pix); index += 4 {
		alpha := result.Pix[index+3]
		if alpha == 0 || alpha == 255 {
			continue
		}
		r := float64(result.Pix[index])
		g := float64(result.Pix[index+1])
		b := float64(result.Pix[index+2])
		maximum := math.Max(r, math.Max(g, b))
		minimum := math.Min(r, math.Min(g, b))
		neutral := (maximum + minimum) / 2
		// 越靠近半透明的中间值，越可能混着原背景色，抑制力度随透明度先增后减。
		transparency := float64(min(int(alpha), 255-int(alpha))) / 127.5
		weight := ratio * transparency
		result.Pix[index] = uint8(min(max(math.Round(r+(neutral-r)*weight), 0), 255))
		result.Pix[index+1] = uint8(min(max(math.Round(g+(neutral-g)*weight), 0), 255))
		result.Pix[index+2] = uint8(min(max(math.Round(b+(neutral-b)*weight), 0), 255))
	}
}

// Coverage 统计蒙版里被判为主体的像素比例，用于界面的「主体占比」提示。
//
// 覆盖率极低或极高通常意味着模型没认出主体（例如用 u2netp 抠一张纯色底的小
// 物体），页面据此给出可行动的提示，而不是默默输出一张全透明或全不透明的图。
func Coverage(alpha []uint8) float64 {
	if len(alpha) == 0 {
		return 0
	}
	covered := 0
	for _, value := range alpha {
		if value > 127 {
			covered++
		}
	}
	return float64(covered) / float64(len(alpha))
}

// MaskImage 把蒙版渲染成灰度图，供界面预览与调试导出。
func MaskImage(alpha []uint8, width, height int) image.Image {
	if width <= 0 || height <= 0 || len(alpha) < width*height {
		return image.NewGray(image.Rect(0, 0, 0, 0))
	}
	out := image.NewGray(image.Rect(0, 0, width, height))
	for i := 0; i < width*height; i++ {
		out.Pix[i] = alpha[i]
	}
	return out
}

// flattenMask 从结果图取回 Alpha 通道，供 Coverage 使用。
func flattenMask(img *image.NRGBA) []uint8 {
	out := make([]uint8, 0, img.Bounds().Dx()*img.Bounds().Dy())
	for index := 3; index < len(img.Pix); index += 4 {
		out = append(out, img.Pix[index])
	}
	return out
}

func clampFloat(value, low, high float64) float64 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

func clampInt(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

// 编译期确认 color 包被引用（pixelNRGBA 的返回类型）。
var _ = color.NRGBA{}
