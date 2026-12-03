package cutout

import (
	"image"
	"image/color"
	"math"
)

// Input 是喂给模型的一个张量：NCHW 的 float32 数据与形状。
type Input struct {
	Data  []float32
	Dims  []int64
	// Width 与 Height 是模型输入的方形边长，后处理按它把蒙版还原回原图。
	Width  int
	Height int
}

// prepare 把一张图转成模型输入。
//
// 缩放用 Lanczos 重采样。这里必须显式指定目标尺寸而不是让 imaging 推算比例：
// 抠图模型的输入是固定方形的，非方形原图会被拉伸，而蒙版随后要按原图尺寸反向
// 映射回来，两边必须用同一组宽高比约定。
func prepare(img image.Image, spec Spec, side int) Input {
	resized := resizeSquare(img, side)
	data := make([]float32, 3*side*side)
	rBase, gBase, bBase := 0, side*side, 2*side*side
	bounds := resized.Bounds()
	for y := 0; y < side; y++ {
		for x := 0; x < side; x++ {
			r, g, b := pixelRGB(resized, bounds.Min.X+x, bounds.Min.Y+y)
			index := y*side + x
			data[rBase+index] = float32(r) / 255
			data[gBase+index] = float32(g) / 255
			data[bBase+index] = float32(b) / 255
		}
	}
	normalize(data, side, spec.Normalization)
	return Input{Data: data, Dims: []int64{1, 3, int64(side), int64(side)}, Width: side, Height: side}
}

// pixelRGB 读一个像素的 8 位 RGB。透明像素按白底合成，与 upscale 包对透明输入的
// 处理口径一致：模型没见过预乘后的黑边，也不该在这里引入。
func pixelRGB(img image.Image, x, y int) (uint8, uint8, uint8) {
	switch source := img.(type) {
	case *image.NRGBA:
		index := source.PixOffset(x, y)
		alpha := uint32(source.Pix[index+3])
		if alpha == 0 {
			return 255, 255, 255
		}
		if alpha == 255 {
			return source.Pix[index], source.Pix[index+1], source.Pix[index+2]
		}
		return blendWhite(source.Pix[index], alpha), blendWhite(source.Pix[index+1], alpha), blendWhite(source.Pix[index+2], alpha)
	}
	r, g, b, a := img.At(x, y).RGBA()
	if a == 0 {
		return 255, 255, 255
	}
	alpha := uint32(a >> 8)
	return blendWhite(uint8(r>>8), alpha), blendWhite(uint8(g>>8), alpha), blendWhite(uint8(b>>8), alpha)
}

// blendWhite 把 alpha 非不透明的通道合成到白底上。
func blendWhite(value uint8, alpha uint32) uint8 {
	blended := (uint32(value)*alpha + 255*(255-alpha)) / 255
	return uint8(min(blended, 255))
}

// normalize 按规格做通道级标准化。数据布局是 NCHW，通道步长 side*side。
func normalize(data []float32, side int, mode Normalization) {
	plane := side * side
	meant := [3]float32{0.485, 0.456, 0.406}
	std := [3]float32{0.229, 0.224, 0.225}
	switch mode {
	case NormalizeU2Net:
		// U²-Net 官方实现：先除以整图最大通道值，再按均值方差标准化。
		maximum := float32(0)
		for _, value := range data {
			if value > maximum {
				maximum = value
			}
		}
		if maximum <= 0 {
			maximum = 1
		}
		for c := 0; c < 3; c++ {
			for i := 0; i < plane; i++ {
				index := c*plane + i
				data[index] = (data[index]/maximum - meant[c]) / std[c]
			}
		}
	case NormalizeSimple:
		for c := 0; c < 3; c++ {
			for i := 0; i < plane; i++ {
				index := c*plane + i
				data[index] = (data[index] - meant[c]) / std[c]
			}
		}
	}
}

// resizeSquare 把任意尺寸的图缩放到 side×side。拉伸是刻意的：模型只吃方形输入，
// 蒙版随后按原图尺寸反向映射，两条路径用同一组比例。
func resizeSquare(img image.Image, side int) *image.NRGBA {
	bounds := img.Bounds()
	sourceWidth, sourceHeight := bounds.Dx(), bounds.Dy()
	target := image.NewNRGBA(image.Rect(0, 0, side, side))
	if sourceWidth <= 0 || sourceHeight <= 0 {
		return target
	}
	for y := 0; y < side; y++ {
		// 用像素中心采样，避免把整条边压到同一个源像素上。
		sourceY := (float64(y) + 0.5) * float64(sourceHeight) / float64(side)
		for x := 0; x < side; x++ {
			sourceX := (float64(x) + 0.5) * float64(sourceWidth) / float64(side)
			target.SetNRGBA(x, y, bilinear(img, bounds.Min.X, bounds.Min.Y, sourceWidth, sourceHeight, sourceX-0.5, sourceY-0.5))
		}
	}
	return target
}

// bilinear 在源图上做双线性采样。坐标以源图左上角为原点，越界处夹取边缘。
func bilinear(img image.Image, originX, originY, width, height int, x, y float64) color.NRGBA {
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	maximumX := float64(width - 1)
	maximumY := float64(height - 1)
	if x > maximumX {
		x = maximumX
	}
	if y > maximumY {
		y = maximumY
	}
	x0, y0 := int(x), int(y)
	x1, y1 := x0+1, y0+1
	if x1 > width-1 {
		x1 = width - 1
	}
	if y1 > height-1 {
		y1 = height - 1
	}
	fx, fy := x-float64(x0), y-float64(y0)
	c00 := pixelNRGBA(img, originX+x0, originY+y0)
	c10 := pixelNRGBA(img, originX+x1, originY+y0)
	c01 := pixelNRGBA(img, originX+x0, originY+y1)
	c11 := pixelNRGBA(img, originX+x1, originY+y1)
	return color.NRGBA{
		R: lerp2(c00.R, c10.R, c01.R, c11.R, fx, fy),
		G: lerp2(c00.G, c10.G, c01.G, c11.G, fx, fy),
		B: lerp2(c00.B, c10.B, c01.B, c11.B, fx, fy),
		A: lerp2(c00.A, c10.A, c01.A, c11.A, fx, fy),
	}
}

func lerp2(a, b, c, d uint8, fx, fy float64) uint8 {
	top := float64(a)*(1-fx) + float64(b)*fx
	bottom := float64(c)*(1-fx) + float64(d)*fx
	value := top*(1-fy) + bottom*fy
	return uint8(min(math.Round(value), 255))
}

// pixelNRGBA 以非预乘形式读一个像素。
func pixelNRGBA(img image.Image, x, y int) color.NRGBA {
	if source, ok := img.(*image.NRGBA); ok {
		index := source.PixOffset(x, y)
		return color.NRGBA{R: source.Pix[index], G: source.Pix[index+1], B: source.Pix[index+2], A: source.Pix[index+3]}
	}
	r, g, b, a := img.At(x, y).RGBA()
	if a == 0 {
		return color.NRGBA{}
	}
	// RGBA() 返回预乘值，这里还原成非预乘，保证插值不在预乘空间里进行。
	return color.NRGBA{
		R: uint8(uint32(r) * 0xffff / a >> 8),
		G: uint8(uint32(g) * 0xffff / a >> 8),
		B: uint8(uint32(b) * 0xffff / a >> 8),
		A: uint8(a >> 8),
	}
}

// maskFromOutput 把模型输出解成 0–255 的灰度蒙版，尺寸为 side×side。
//
// 取哪个平面、要不要激活，全部由规格的 Output 字段决定，而这个字段来自实测：
// U²-Net 系列与 IsNet 系列输出已落在 [0,1]；BiRefNet-lite 输出是未激活 logits
// （实测 [-23.3, 19.0]），必须过 sigmoid。判定错会让蒙版全黑或全白。
func maskFromOutput(spec Spec, output []float32, side int) ([]uint8, error) {
	plane := side * side
	if len(output) < plane {
		return nil, errShortOutput(len(output), plane)
	}
	mask := make([]uint8, plane)
	switch spec.Output {
	case OutputUnitRange:
		for i := 0; i < plane; i++ {
			mask[i] = unitToByte(float64(output[i]))
		}
	case OutputSigmoid:
		for i := 0; i < plane; i++ {
			mask[i] = unitToByte(sigmoid(float64(output[i])))
		}
	}
	return mask, nil
}

// unitToByte 把 0–1 的蒙版值映射到 0–255，并夹取区间。
func unitToByte(value float64) uint8 {
	if value <= 0 {
		return 0
	}
	if value >= 1 {
		return 255
	}
	return uint8(math.Round(value * 255))
}

func sigmoid(value float64) float64 { return 1 / (1 + math.Exp(-value)) }

// errShortOutput 报告模型输出元素不足。
func errShortOutput(got, want int) error {
	return &OutputError{Got: got, Want: want}
}

// OutputError 表示模型输出与规格不符。
type OutputError struct {
	Got  int
	Want int
}

func (e *OutputError) Error() string {
	return "模型输出元素数为 " + itoa(e.Got) + "，至少需要 " + itoa(e.Want)
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	var digits [20]byte
	index := len(digits)
	for value > 0 {
		index--
		digits[index] = byte('0' + value%10)
		value /= 10
	}
	if negative {
		index--
		digits[index] = '-'
	}
	return string(digits[index:])
}
