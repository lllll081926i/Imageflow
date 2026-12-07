package engine

import (
	"context"
	"image"
	"image/color"
)

const gifDiffTolerance = 6

type gifDiff struct {
	width, height int
	shown         []color.NRGBA
	started       bool
	enabled       bool
	tolerance     int
	changed       []bool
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

func paletteNRGBA(pal color.Palette) [256]color.NRGBA {
	var table [256]color.NRGBA
	n := min(len(pal), 256)
	for i := 0; i < n; i++ {
		table[i] = color.NRGBAModel.Convert(pal[i]).(color.NRGBA)
	}
	return table
}

func (d *gifDiff) palettedFrame(img image.Image, colors int) *image.Paletted {
	return d.diffPalettedFrame(toPaletted(img, colors))
}

func (d *gifDiff) diffPalettedFrame(full *image.Paletted) *image.Paletted {
	if !d.enabled || len(d.shown) != d.width*d.height {
		return full
	}
	palTable := paletteNRGBA(full.Palette)
	if !d.started {
		d.captureWithTable(full, &palTable)
		return full
	}

	minX, minY, maxX, maxY := d.width, d.height, -1, -1
	changed := d.changed
	if cap(changed) < len(d.shown) {
		changed = make([]bool, len(d.shown))
		d.changed = changed
	}
	changed = changed[:len(d.shown)]
	clear(changed)

	tol := d.tolerance
	maxH := min(d.height, full.Bounds().Dy())
	for y := 0; y < maxH; y++ {
		offset := full.PixOffset(0, y)
		base := y * d.width
		for x := 0; x < d.width; x++ {
			pixel := palTable[full.Pix[offset+x]]
			shown := d.shown[base+x]
			same := (pixel.A < 128) == (shown.A < 128) &&
				channelGap(pixel.R, shown.R) <= tol &&
				channelGap(pixel.G, shown.G) <= tol &&
				channelGap(pixel.B, shown.B) <= tol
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

	if maxX < minX {
		return transparentFrame(full.Palette)
	}

	bounds := image.Rect(minX, minY, maxX+1, maxY+1)
	out := image.NewPaletted(bounds, full.Palette)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		source := full.PixOffset(bounds.Min.X, y)
		target := out.PixOffset(bounds.Min.X, y)
		base := y*d.width + bounds.Min.X
		for x := 0; x < bounds.Dx(); x++ {
			if changed[base+x] {
				out.Pix[target+x] = full.Pix[source+x]
			} else {
				out.Pix[target+x] = 0
			}
		}
	}
	return out
}

func channelGap(a, b uint8) int {
	if a > b {
		return int(a) - int(b)
	}
	return int(b) - int(a)
}

func (d *gifDiff) captureWithTable(full *image.Paletted, palTable *[256]color.NRGBA) {
	d.started = true
	maxH := min(d.height, full.Bounds().Dy())
	for y := 0; y < maxH; y++ {
		offset := full.PixOffset(0, y)
		base := y * d.width
		for x := 0; x < d.width; x++ {
			d.shown[base+x] = palTable[full.Pix[offset+x]]
		}
	}
}

func transparentFrame(palette color.Palette) *image.Paletted {
	out := image.NewPaletted(image.Rect(0, 0, 1, 1), palette)
	out.Pix[0] = 0
	return out
}

func writeGIFDiffContext(ctx context.Context, a *Animation, target string, quality int) error {
	colors := gifColorsForQuality(quality)
	fullFrames := make([]*image.Paletted, len(a.Frames))
	delays := make([]int, len(a.Frames))
	parallelFrames(len(a.Frames), func(i int) {
		if ctx.Err() != nil {
			return
		}
		fullFrames[i] = toPaletted(a.Frames[i].Image, colors)
		delays[i] = max(2, a.Frames[i].Delay/10)
	})
	if err := ctx.Err(); err != nil {
		return err
	}
	diff := newGIFDiff(a.Width, a.Height)
	paletted := make([]*image.Paletted, len(a.Frames))
	for i, full := range fullFrames {
		if err := ctx.Err(); err != nil {
			return err
		}
		paletted[i] = diff.diffPalettedFrame(full)
	}
	return writePalettedFrames(ctx, a, paletted, delays, target)
}
