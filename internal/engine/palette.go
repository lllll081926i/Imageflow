package engine

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/disintegration/imaging"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/output"
)

const paletteDefaultSize = 10

func swatchCount(requested int) int {
	if requested < 2 || requested > 16 {
		return paletteDefaultSize
	}
	return requested
}

// ExtractColorsFromImage extracts the dominant theme color and count palette colors in memory.
func ExtractColorsFromImage(src image.Image, count int) PaletteResult {
	if src == nil {
		return PaletteResult{}
	}
	size := swatchCount(count)
	probe := imaging.Fit(src, 256, 256, imaging.Linear)
	pal, counts := medianCut(probe, size+1, 1, 16, false)
	type entry struct {
		c color.NRGBA
		n int
	}
	entries := make([]entry, len(pal))
	for i, c := range pal {
		entries[i] = entry{c: c, n: counts[i]}
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].n > entries[j].n })
	if len(entries) == 0 {
		return PaletteResult{}
	}
	pr := PaletteResult{ThemeColor: hex(entries[0].c)}
	for i := 1; i < len(entries) && len(pr.Colors) < size; i++ {
		pr.Colors = append(pr.Colors, hex(entries[i].c))
	}
	for len(pr.Colors) < size {
		pr.Colors = append(pr.Colors, pr.ThemeColor)
	}
	return pr
}

func ExtractPalette(req PaletteRequest) (Result, PaletteResult) {
	ctx := req.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if contextDone(ctx) {
		return cancelResult(), PaletteResult{}
	}
	size := swatchCount(req.Colors)
	res := OK()
	if strings.TrimSpace(req.InputPath) == "" {
		res = Fail("BAD_INPUT", "缺少输入路径")
		return res, PaletteResult{}
	}
	opened, err := codec.OpenSRGBContext(ctx, req.InputPath)
	if err != nil {
		if contextDone(ctx) {
			return cancelResult(), PaletteResult{}
		}
		res = Fail("READ_FAILED", err.Error())
		return res, PaletteResult{}
	}
	if contextDone(ctx) {
		return cancelResult(), PaletteResult{}
	}
	pr := ExtractColorsFromImage(opened.Image, size)
	if pr.ThemeColor == "" {
		res = Fail("PALETTE_EMPTY", "无法提取颜色")
		return res, PaletteResult{}
	}
	res.Count = len(pr.Colors) + 1

	if strings.TrimSpace(req.OutputPath) == "" {
		return res, pr
	}
	swatchH := req.SwatchHeight
	if swatchH == 0 {
		swatchH = 96
	}
	swatchH = clamp(swatchH, 24, 600)
	all := append([]string{pr.ThemeColor}, pr.Colors...)
	width := 1200
	if w := opened.Width; w > 0 && w < width {
		width = w
	}
	swatchW := max(1, width/len(all))
	canvasW := swatchW * len(all)
	if err := output.CheckSize(canvasW, swatchH); err != nil {
		res = Fail("OUTPUT_TOO_LARGE", err.Error())
		return res, pr
	}
	canvas := image.NewNRGBA(image.Rect(0, 0, canvasW, swatchH))
	for i, h := range all {
		c := hexToColor(h, 255)
		draw.Draw(canvas, image.Rect(i*swatchW, 0, (i+1)*swatchW, swatchH), &image.Uniform{c}, image.Point{}, draw.Src)
		if req.IncludeText {
			label := strings.TrimPrefix(strings.ToUpper(h), "#")
			face, ferr := FontFace("", 14, 72, false)
			if ferr == nil {
				textColor := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
				if luma8(c.R, c.G, c.B) > 150 {
					textColor = color.NRGBA{R: 17, G: 24, B: 39, A: 255}
				}
				tw := MeasureText(label, face)
				tx := float32(i*swatchW) + (float32(swatchW)-tw)/2
				ty := float32(swatchH)/2 + 5
				DrawText(canvas, label, tx, ty, TextOptions{Family: "", Size: 14, Color: textColor})
			}
		}
	}
	if contextDone(ctx) {
		return cancelResult(), pr
	}
	target, _ := resolveTarget(req.OutputPath, req.OutputFormat, "png")
	if err := codec.SaveContext(ctx, canvas, target, codec.SaveOptions{Quality: 95, SRGB: true}); err != nil {
		if contextDone(ctx) {
			return cancelResult(), pr
		}
		res = Fail("WRITE_FAILED", err.Error())
		return res, pr
	}
	res.OutputPath = target
	res.Width = canvasW
	res.Height = swatchH
	return res, pr
}

func PaletteImage(colors []string, swatchHeight int) (image.Image, error) {
	if len(colors) == 0 {
		return nil, fmt.Errorf("没有颜色")
	}
	if swatchHeight == 0 {
		swatchHeight = 96
	}
	h := clamp(swatchHeight, 24, 600)
	w := max(1, 600/len(colors))
	canvas := image.NewNRGBA(image.Rect(0, 0, w*len(colors), h))
	for i, c := range colors {
		col := hexToColor(c, 255)
		draw.Draw(canvas, image.Rect(i*w, 0, (i+1)*w, h), &image.Uniform{col}, image.Point{}, draw.Src)
	}
	return canvas, nil
}

type sampleItem struct {
	r, g, b uint8
	n       int
}

type mcBox struct {
	items  []sampleItem
	weight int
	bestCh int
	score  int
}

func evalMCBox(items []sampleItem, byWeight bool) mcBox {
	bx := mcBox{items: items, score: -1}
	if len(items) < 2 {
		return bx
	}
	loR, loG, loB := uint8(255), uint8(255), uint8(255)
	hiR, hiG, hiB := uint8(0), uint8(0), uint8(0)
	weight := 0
	for _, it := range items {
		weight += it.n
		if it.r < loR {
			loR = it.r
		}
		if it.r > hiR {
			hiR = it.r
		}
		if it.g < loG {
			loG = it.g
		}
		if it.g > hiG {
			hiG = it.g
		}
		if it.b < loB {
			loB = it.b
		}
		if it.b > hiB {
			hiB = it.b
		}
	}
	bx.weight = weight
	spans := [3]int{int(hiR) - int(loR), int(hiG) - int(loG), int(hiB) - int(loB)}
	bestCh, bestScore := 0, -1
	for k := 0; k < 3; k++ {
		sc := spans[k]
		if byWeight {
			sc *= weight
		}
		if sc > bestScore {
			bestScore, bestCh = sc, k
		}
	}
	bx.bestCh = bestCh
	bx.score = bestScore
	return bx
}

// sortMCBoxBy5Bit uses a 32-bucket counting sort (O(N), zero reflection, zero alloc).
func sortMCBoxBy5Bit(items []sampleItem, scratch []sampleItem, ch int) {
	var counts [32]int
	switch ch {
	case 0:
		for _, it := range items {
			counts[it.r>>3]++
		}
	case 1:
		for _, it := range items {
			counts[it.g>>3]++
		}
	default:
		for _, it := range items {
			counts[it.b>>3]++
		}
	}
	var offsets [32]int
	acc := 0
	for i := range 32 {
		offsets[i] = acc
		acc += counts[i]
	}
	switch ch {
	case 0:
		for _, it := range items {
			b := it.r >> 3
			scratch[offsets[b]] = it
			offsets[b]++
		}
	case 1:
		for _, it := range items {
			b := it.g >> 3
			scratch[offsets[b]] = it
			offsets[b]++
		}
	default:
		for _, it := range items {
			b := it.b >> 3
			scratch[offsets[b]] = it
			offsets[b]++
		}
	}
	copy(items, scratch[:len(items)])
}

var (
	mcHistPool = sync.Pool{New: func() any { return new([32768]uint32) }}
	mcBufPool  = sync.Pool{New: func() any { s := make([]sampleItem, 0, 1024); return &s }}
)

// medianCut quantizes img using a pooled 5-5-5 histogram, cached box bounds,
// and O(N) 32-bucket counting sort (zero reflection, minimal allocations).
func medianCut(img image.Image, maxColors, stride int, alphaCutoff uint8, byWeight bool) ([]color.NRGBA, []int) {
	src := asNRGBA(img)
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if w <= 0 || h <= 0 {
		return nil, nil
	}
	if stride <= 0 {
		stride = max(1, int(math.Ceil(math.Sqrt(float64(w*h)/65536))))
	}
	counts := mcHistPool.Get().(*[32768]uint32)
	clear(counts[:])
	for y := 0; y < h; y += stride {
		row := src.Pix[y*src.Stride:]
		for x := 0; x < w; x += stride {
			o := x * 4
			if row[o+3] < alphaCutoff {
				continue
			}
			key := (int(row[o+0]>>3) << 10) | (int(row[o+1]>>3) << 5) | int(row[o+2]>>3)
			counts[key]++
		}
	}
	allPtr := mcBufPool.Get().(*[]sampleItem)
	all := (*allPtr)[:0]
	for key, n := range counts {
		if n == 0 {
			continue
		}
		all = append(all, sampleItem{
			r: uint8((key >> 10) * 255 / 31),
			g: uint8(((key >> 5) & 31) * 255 / 31),
			b: uint8((key & 31) * 255 / 31),
			n: int(n),
		})
	}
	mcHistPool.Put(counts)
	if len(all) == 0 {
		*allPtr = all[:0]
		mcBufPool.Put(allPtr)
		return nil, nil
	}
	scratchPtr := mcBufPool.Get().(*[]sampleItem)
	scratch := *scratchPtr
	if cap(scratch) < len(all) {
		scratch = make([]sampleItem, len(all))
	} else {
		scratch = scratch[:len(all)]
	}

	boxes := make([]mcBox, 1, maxColors)
	boxes[0] = evalMCBox(all, byWeight)
	for len(boxes) < maxColors {
		best, bestScore := -1, -1
		for i := range boxes {
			if boxes[i].score > bestScore {
				bestScore, best = boxes[i].score, i
			}
		}
		if best < 0 {
			break
		}
		bx := boxes[best]
		sortMCBoxBy5Bit(bx.items, scratch, bx.bestCh)
		total := bx.weight
		acc := 0
		split := len(bx.items) / 2
		for i, it := range bx.items {
			acc += it.n
			if acc*2 >= total {
				split = i + 1
				break
			}
		}
		if split <= 0 || split >= len(bx.items) {
			split = len(bx.items) / 2
		}
		boxes[best] = evalMCBox(bx.items[:split], byWeight)
		boxes = append(boxes, evalMCBox(bx.items[split:], byWeight))
	}
	pal := make([]color.NRGBA, 0, len(boxes))
	weights := make([]int, 0, len(boxes))
	for _, bx := range boxes {
		var r, g, bl, n int
		for _, it := range bx.items {
			r += int(it.r) * it.n
			g += int(it.g) * it.n
			bl += int(it.b) * it.n
			n += it.n
		}
		if n > 0 {
			pal = append(pal, color.NRGBA{R: uint8(r / n), G: uint8(g / n), B: uint8(bl / n), A: 255})
			weights = append(weights, n)
		}
	}
	*allPtr = all[:0]
	mcBufPool.Put(allPtr)
	*scratchPtr = scratch[:0]
	mcBufPool.Put(scratchPtr)
	return pal, weights
}

func nearestPixelColor(v [3]float64, pal []color.NRGBA) (color.NRGBA, int) {
	best := color.NRGBA{A: 255}
	bestIdx := 0
	distance := math.Inf(1)
	for i, c := range pal {
		dr, dg, db := v[0]-float64(c.R), v[1]-float64(c.G), v[2]-float64(c.B)
		if d := dr*dr + dg*dg + db*db; d < distance {
			distance, best, bestIdx = d, c, i
		}
	}
	return best, bestIdx
}

func hex(c color.NRGBA) string {
	return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
}
