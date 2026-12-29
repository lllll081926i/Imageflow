package cutout

import (
	"image"
	"image/color"
	"math"
	"sync"
	"sync/atomic"
)

// Options 是一次抠图的参数。
type Options struct {
	// Feather 是边缘羽化半径，单位是原图像素。0 表示不羽化。
	Feather float64
	// Despill 是去色溢出强度，0–100。
	Despill float64
	// Threshold 是蒙版二值化的分界值，0–255。0 表示不做二值化，保留软边。
	Threshold int
	Strokes   []Stroke
}

// DefaultOptions 是界面首次打开时的参数：轻度羽化、去白边，不二值化。
func DefaultOptions() Options { return Options{Feather: 1, Despill: 30} }

// maxCutoutPixels 是抠图可接受的输入像素上限。
const maxCutoutPixels = 20_000_000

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

var (
	cutoutAlphaPool   = sync.Pool{}
	cutoutScratchPool = sync.Pool{}
)

func getCutoutAlpha(n int) *[]uint8 {
	if v := cutoutAlphaPool.Get(); v != nil {
		p := v.(*[]uint8)
		if cap(*p) >= n {
			*p = (*p)[:n]
			return p
		}
	}
	b := make([]uint8, n)
	return &b
}

func putCutoutAlpha(p *[]uint8) {
	if p == nil || cap(*p) > 24<<20 {
		return
	}
	cutoutAlphaPool.Put(p)
}

func getCutoutScratch(n int) *[]float32 {
	if v := cutoutScratchPool.Get(); v != nil {
		p := v.(*[]float32)
		if cap(*p) >= n {
			*p = (*p)[:n]
			return p
		}
	}
	b := make([]float32, n)
	return &b
}

func putCutoutScratch(p *[]float32) {
	if p == nil || cap(*p) > 24<<20 {
		return
	}
	cutoutScratchPool.Put(p)
}

// Apply 把蒙版合成为带 Alpha 的结果图。
func Apply(source image.Image, mask []uint8, spec Spec, side int, options Options) *image.NRGBA {
	return applyResult(source, mask, side, options).Image
}

func applyResult(source image.Image, mask []uint8, side int, options Options) *Result {
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	result := image.NewNRGBA(image.Rect(0, 0, width, height))
	if width <= 0 || height <= 0 || side <= 0 {
		return &Result{Image: result, Side: side}
	}
	alphaPtr := getCutoutAlpha(width * height)
	defer putCutoutAlpha(alphaPtr)
	alpha := *alphaPtr
	resizeMaskInto(mask, side, width, height, alpha)
	if options.Threshold > 0 {
		binarize(alpha, options.Threshold)
	}
	retouch(alpha, width, height, options.Strokes)
	if options.Feather > 0 {
		featherInto(alpha, alpha, width, height, options.Feather)
	}
	covered := premultiplySource(source, result, alpha, options.Despill)
	return &Result{Image: result, Side: side, Coverage: float64(covered) / float64(width*height)}
}

// resizeMask 把 side×side 的蒙版双线性放大到 width×height，预计算映射表并并行行条带。
func resizeMask(mask []uint8, side, width, height int) []uint8 {
	out := make([]uint8, width*height)
	resizeMaskInto(mask, side, width, height, out)
	return out
}

func resizeMaskInto(mask []uint8, side, width, height int, out []uint8) {
	if len(mask) < side*side || side <= 0 || width <= 0 || height <= 0 {
		clear(out)
		return
	}
	xs := buildCoords(width, side)
	ys := buildCoords(height, side)
	parallelRows(height, func(startY, endY int) {
		for y := startY; y < endY; y++ {
			cy := ys[y]
			row0 := mask[cy.i0*side:]
			row1 := mask[cy.i1*side:]
			fy := cy.f
			fy0 := 1 - fy
			dstRow := out[y*width:]
			for x := 0; x < width; x++ {
				cx := xs[x]
				fx := cx.f
				fx0 := 1 - fx
				top := float32(row0[cx.i0])*fx0 + float32(row0[cx.i1])*fx
				bottom := float32(row1[cx.i0])*fx0 + float32(row1[cx.i1])*fx
				v := top*fy0 + bottom*fy + 0.5
				if v >= 255 {
					dstRow[x] = 255
				} else if v <= 0 {
					dstRow[x] = 0
				} else {
					dstRow[x] = uint8(v)
				}
			}
		}
	})
}

// binarize 按阈值把蒙版分成完全不透明与完全透明。
func binarize(alpha []uint8, threshold int) {
	thr := uint8(clampInt(threshold, 0, 255))
	n := len(alpha)
	if n < 65536 {
		for i, value := range alpha {
			if value >= thr {
				alpha[i] = 255
			} else {
				alpha[i] = 0
			}
		}
		return
	}
	const chunk = 65536
	blocks := (n + chunk - 1) / chunk
	parallelRows(blocks, func(b0, b1 int) {
		start := b0 * chunk
		end := min(n, b1*chunk)
		sub := alpha[start:end]
		for i, value := range sub {
			if value >= thr {
				sub[i] = 255
			} else {
				sub[i] = 0
			}
		}
	})
}

// feather 做一次可分离盒式模糊，不修改输入切片。
func feather(alpha []uint8, width, height int, radius float64) []uint8 {
	if width <= 0 || height <= 0 {
		return append([]uint8(nil), alpha...)
	}
	out := make([]uint8, len(alpha))
	featherInto(alpha, out, width, height, radius)
	return out
}

func featherInto(src, dst []uint8, width, height int, radius float64) {
	half := max(int(math.Round(radius)), 1)
	if width <= 0 || height <= 0 {
		copy(dst, src)
		return
	}
	scratchPtr := getCutoutScratch(width * height)
	defer putCutoutScratch(scratchPtr)
	scratch := *scratchPtr
	boxBlurHorizontalU8(src, scratch, width, height, half)
	boxBlurVerticalU8(scratch, dst, width, height, half)
}

func boxBlurHorizontalU8(source []uint8, target []float32, width, height, radius int) {
	invWindow := float32(1) / float32(2*radius+1)
	maxX := width - 1
	parallelRows(height, func(startY, endY int) {
		for y := startY; y < endY; y++ {
			row := y * width
			srcRow := source[row : row+width]
			dstRow := target[row : row+width]
			var sum float32
			for i := -radius; i <= radius; i++ {
				sum += float32(srcRow[clampInt(i, 0, maxX)])
			}
			for x := 0; x < width; x++ {
				dstRow[x] = sum * invWindow
				leaving := clampInt(x-radius, 0, maxX)
				entering := clampInt(x+radius+1, 0, maxX)
				sum += float32(srcRow[entering]) - float32(srcRow[leaving])
			}
		}
	})
}

// boxBlurVerticalU8 按列块条带（row-outer / column-inner 累加器）顺序访存并回写 uint8。
func boxBlurVerticalU8(source []float32, target []uint8, width, height, radius int) {
	invWindow := float32(1) / float32(2*radius+1)
	maxY := height - 1
	const tileWidth = 128
	tiles := (width + tileWidth - 1) / tileWidth
	// 一块已覆盖整列像素。按块并行，避免常见宽度不足 32 块时退回单线程。
	parallelChunks(tiles, 1, func(startTile, endTile int) {
		colSum := make([]float32, tileWidth)
		for t := startTile; t < endTile; t++ {
			x0 := t * tileWidth
			tw := min(tileWidth, width-x0)
			clear(colSum[:tw])
			for i := -radius; i <= radius; i++ {
				row := clampInt(i, 0, maxY) * width
				s := source[row+x0 : row+x0+tw]
				for lx := 0; lx < tw; lx++ {
					colSum[lx] += s[lx]
				}
			}
			for y := 0; y < height; y++ {
				outRow := target[y*width+x0 : y*width+x0+tw]
				leavingRow := clampInt(y-radius, 0, maxY) * width
				enteringRow := clampInt(y+radius+1, 0, maxY) * width
				sLeave := source[leavingRow+x0 : leavingRow+x0+tw]
				sEnter := source[enteringRow+x0 : enteringRow+x0+tw]
				for lx := 0; lx < tw; lx++ {
					v := colSum[lx]*invWindow + 0.5
					if v >= 255 {
						outRow[lx] = 255
					} else if v <= 0 {
						outRow[lx] = 0
					} else {
						outRow[lx] = uint8(v)
					}
					colSum[lx] += sEnter[lx] - sLeave[lx]
				}
			}
		}
	})
}

func applyDespillRGB(r, g, b, alpha uint8, ratio float32) (uint8, uint8, uint8) {
	if alpha == 0 || alpha == 255 || ratio <= 0 {
		return r, g, b
	}
	rf, gf, bf := float32(r), float32(g), float32(b)
	neutral := (max(rf, max(gf, bf)) + min(rf, min(gf, bf))) * 0.5
	distEdge := min(int(alpha), 255-int(alpha))
	weight := ratio * (float32(distEdge) * (1.0 / 127.5))
	return clampFloat32U8(rf + (neutral-rf)*weight),
		clampFloat32U8(gf + (neutral-gf)*weight),
		clampFloat32U8(bf + (neutral-bf)*weight)
}

func div255Exact(v uint32) uint8 {
	return uint8((v * 0x8081) >> 23)
}

// premultiplySource 把原图像素与蒙版 Alpha 写进结果图，并融合去色溢出避免二次整图扫描。
func premultiplySource(source image.Image, result *image.NRGBA, alpha []uint8, despillStrength float64) int {
	var covered atomic.Int64
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	ox, oy := bounds.Min.X, bounds.Min.Y
	ratio := float32(clampFloat(despillStrength/100, 0, 1))

	switch src := source.(type) {
	case *image.NRGBA:
		parallelRows(height, func(startY, endY int) {
			var count int64
			for y := startY; y < endY; y++ {
				srcRow := src.Pix[src.PixOffset(ox, oy+y):]
				dstRow := result.Pix[result.PixOffset(0, y):]
				aRow := alpha[y*width:]
				for x := 0; x < width; x++ {
					o := x * 4
					outA := div255Exact(uint32(aRow[x]) * uint32(srcRow[o+3]))
					r, g, b := srcRow[o], srcRow[o+1], srcRow[o+2]
					if ratio > 0 && outA > 0 && outA < 255 {
						r, g, b = applyDespillRGB(r, g, b, outA, ratio)
					}
					dstRow[o] = r
					dstRow[o+1] = g
					dstRow[o+2] = b
					dstRow[o+3] = outA
					count += int64(outA >> 7)
				}
			}
			covered.Add(count)
		})
	case *image.RGBA:
		parallelRows(height, func(startY, endY int) {
			var count int64
			for y := startY; y < endY; y++ {
				srcRow := src.Pix[src.PixOffset(ox, oy+y):]
				dstRow := result.Pix[result.PixOffset(0, y):]
				aRow := alpha[y*width:]
				for x := 0; x < width; x++ {
					o := x * 4
					sa := srcRow[o+3]
					r, g, b, _ := unpremul8(srcRow[o], srcRow[o+1], srcRow[o+2], sa)
					outA := div255Exact(uint32(aRow[x]) * uint32(sa))
					if ratio > 0 && outA > 0 && outA < 255 {
						r, g, b = applyDespillRGB(r, g, b, outA, ratio)
					}
					dstRow[o] = r
					dstRow[o+1] = g
					dstRow[o+2] = b
					dstRow[o+3] = outA
					count += int64(outA >> 7)
				}
			}
			covered.Add(count)
		})
	case *image.YCbCr:
		parallelRows(height, func(startY, endY int) {
			var count int64
			for y := startY; y < endY; y++ {
				sy := oy + y
				dstRow := result.Pix[result.PixOffset(0, y):]
				aRow := alpha[y*width:]
				for x := 0; x < width; x++ {
					yi := src.YOffset(ox+x, sy)
					ci := src.COffset(ox+x, sy)
					r, g, b := color.YCbCrToRGB(src.Y[yi], src.Cb[ci], src.Cr[ci])
					outA := aRow[x]
					if ratio > 0 && outA > 0 && outA < 255 {
						r, g, b = applyDespillRGB(r, g, b, outA, ratio)
					}
					o := x * 4
					dstRow[o] = r
					dstRow[o+1] = g
					dstRow[o+2] = b
					dstRow[o+3] = outA
					count += int64(outA >> 7)
				}
			}
			covered.Add(count)
		})
	default:
		parallelRows(height, func(startY, endY int) {
			var count int64
			for y := startY; y < endY; y++ {
				sy := oy + y
				dstRow := result.Pix[result.PixOffset(0, y):]
				aRow := alpha[y*width:]
				for x := 0; x < width; x++ {
					pixel := pixelNRGBA(source, ox+x, sy)
					outA := div255Exact(uint32(aRow[x]) * uint32(pixel.A))
					r, g, b := pixel.R, pixel.G, pixel.B
					if ratio > 0 && outA > 0 && outA < 255 {
						r, g, b = applyDespillRGB(r, g, b, outA, ratio)
					}
					o := x * 4
					dstRow[o] = r
					dstRow[o+1] = g
					dstRow[o+2] = b
					dstRow[o+3] = outA
					count += int64(outA >> 7)
				}
			}
			covered.Add(count)
		})
	}
	return int(covered.Load())
}

// despill 并行抑制半透明边缘上的原背景色溢出。
func despill(result *image.NRGBA, strength float64) {
	ratio := float32(clampFloat(strength/100, 0, 1))
	if ratio <= 0 {
		return
	}
	b := result.Bounds()
	width, height := b.Dx(), b.Dy()
	parallelRows(height, func(startY, endY int) {
		for y := startY; y < endY; y++ {
			row := result.Pix[y*result.Stride : y*result.Stride+width*4]
			for i := 0; i+3 < len(row); i += 4 {
				alpha := row[i+3]
				if alpha == 0 || alpha == 255 {
					continue
				}
				r, g, b := float32(row[i]), float32(row[i+1]), float32(row[i+2])
				neutral := (max(r, max(g, b)) + min(r, min(g, b))) * 0.5
				distEdge := min(int(alpha), 255-int(alpha))
				weight := ratio * (float32(distEdge) * (1.0 / 127.5))
				row[i] = clampFloat32U8(r + (neutral-r)*weight)
				row[i+1] = clampFloat32U8(g + (neutral-g)*weight)
				row[i+2] = clampFloat32U8(b + (neutral-b)*weight)
			}
		}
	})
}

func clampFloat32U8(v float32) uint8 {
	v += 0.5
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v)
}

// Coverage 统计蒙版里被判为主体的像素比例。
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
