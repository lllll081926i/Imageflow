package upscale

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"os"
	"runtime"
	"sync"

	"github.com/disintegration/imaging"
	"github.com/lllll081926i/imageflow-go/internal/codec"
	xdraw "golang.org/x/image/draw"
)

func imageIsOpaque(img image.Image) bool {
	if img == nil {
		return true
	}
	if op, ok := img.(interface{ Opaque() bool }); ok {
		return op.Opaque()
	}
	return false
}

func writeInferenceInput(ctx context.Context, source image.Image, directory string) (string, error) {
	input, err := os.CreateTemp(directory, ".imageflow-upscale-input-*.png")
	if err != nil {
		return "", err
	}
	path := input.Name()
	if err := input.Close(); err != nil {
		os.Remove(path)
		return "", err
	}
	opaque := image.NewRGBA(source.Bounds())
	draw.Draw(opaque, opaque.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(opaque, opaque.Bounds(), source, source.Bounds().Min, draw.Over)
	if err := codec.SaveContext(ctx, opaque, path, codec.SaveOptions{SRGB: true}); err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

func restoreInputAlpha(ctx context.Context, rendered, source image.Image) (image.Image, bool, error) {
	if imageIsOpaque(source) {
		return rendered, false, nil
	}
	sb := source.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	alpha := image.NewAlpha(image.Rect(0, 0, sw, sh))
	allOpaque := true
	switch src := source.(type) {
	case *image.NRGBA:
		for y := 0; y < sh; y++ {
			sOff := src.PixOffset(sb.Min.X, sb.Min.Y+y)
			dRow := alpha.Pix[y*alpha.Stride:]
			for x := 0; x < sw; x++ {
				a := src.Pix[sOff+x*4+3]
				if a != 255 {
					allOpaque = false
				}
				dRow[x] = a
			}
		}
	case *image.RGBA:
		for y := 0; y < sh; y++ {
			sOff := src.PixOffset(sb.Min.X, sb.Min.Y+y)
			dRow := alpha.Pix[y*alpha.Stride:]
			for x := 0; x < sw; x++ {
				a := src.Pix[sOff+x*4+3]
				if a != 255 {
					allOpaque = false
				}
				dRow[x] = a
			}
		}
	default:
		for row := 0; row < sh; row++ {
			if err := ctx.Err(); err != nil {
				return nil, false, err
			}
			dRow := alpha.Pix[row*alpha.Stride:]
			for column := 0; column < sw; column++ {
				_, _, _, opacity := source.At(sb.Min.X+column, sb.Min.Y+row).RGBA()
				a := uint8(opacity >> 8)
				if a != 255 {
					allOpaque = false
				}
				dRow[column] = a
			}
		}
	}
	if allOpaque {
		return rendered, false, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	rb := rendered.Bounds()
	resized := image.NewAlpha(image.Rect(0, 0, rb.Dx(), rb.Dy()))
	xdraw.CatmullRom.Scale(resized, resized.Bounds(), alpha, alpha.Bounds(), draw.Src, nil)
	result, ok := rendered.(*image.NRGBA)
	if !ok {
		result = imaging.Clone(rendered)
	}
	rw, rh := result.Bounds().Dx(), result.Bounds().Dy()
	workers := min(runtime.GOMAXPROCS(0), rh)
	if workers <= 1 || rw*rh < 65536 {
		for row := 0; row < rh; row++ {
			if err := ctx.Err(); err != nil {
				return nil, false, err
			}
			dRow := result.Pix[row*result.Stride:]
			aRow := resized.Pix[row*resized.Stride:]
			for column := 0; column < rw; column++ {
				dRow[column*4+3] = aRow[column]
			}
		}
	} else {
		var wg sync.WaitGroup
		wg.Add(workers)
		for wi := range workers {
			y0 := wi * rh / workers
			y1 := (wi + 1) * rh / workers
			go func() {
				defer wg.Done()
				for row := y0; row < y1; row++ {
					if ctx.Err() != nil {
						return
					}
					dRow := result.Pix[row*result.Stride:]
					aRow := resized.Pix[row*resized.Stride:]
					for column := 0; column < rw; column++ {
						dRow[column*4+3] = aRow[column]
					}
				}
			}()
		}
		wg.Wait()
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
	}
	return result, true, nil
}
