package engine

import (
	"context"
	"fmt"
	"image"
	"image/gif"
	"math"
)

type gifByteCount int64

func (n *gifByteCount) Write(p []byte) (int, error) { *n += gifByteCount(len(p)); return len(p), nil }

// EstimateVideoGIFBytes 在选区前中后各取一小段，分开计算首帧和后续差分帧。
func EstimateVideoGIFBytes(ctx context.Context, path string, fps, w, h, quality int, start, end float64) (int64, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	info, err := ProbeMP4(path)
	if err != nil {
		return 0, err
	}
	if end <= 0 || end > info.Duration {
		end = info.Duration
	}
	if info.Duration <= 0 || info.Frames < 2 || end <= start || start < 0 {
		return 0, fmt.Errorf("视频选区无效")
	}
	if fps <= 0 {
		fps = mp4DefaultFPS
	}
	rate := min(float64(fps), float64(info.Frames)/info.Duration)
	count := max(2, int(math.Round((end-start)*rate)))
	segments := 3
	span := 7 / rate
	if count <= 21 {
		segments = 1
		span = end - start
	}
	var first, total int64
	var samples int
	for i := 0; i < segments; i++ {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		at := start + (end-start-span)*float64(i)/2
		a, err := loadMP4Range(ctx, path, fps, w, h, at, min(end, at+span))
		if err != nil {
			return 0, err
		}
		d := newGIFDiff(a.Width, a.Height)
		g := &gif.GIF{}
		var base gifByteCount
		for j, f := range a.Frames {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
			frame := d.palettedFrame(f.Image, gifColorsForQuality(quality))
			g.Image = append(g.Image, frame)
			g.Delay = append(g.Delay, max(2, f.Delay/10))
			if j == 0 {
				g.Config = image.Config{ColorModel: frame.Palette, Width: a.Width, Height: a.Height}
				if err := gif.EncodeAll(&base, g); err != nil {
					return 0, err
				}
				if i == 0 {
					first = int64(base)
				}
			}
		}
		var size gifByteCount
		if err := gif.EncodeAll(animationWriter{ctx, &size}, g); err != nil {
			return 0, err
		}
		if segments == 1 {
			return int64(size), nil
		}
		total += int64(size - base)
		samples += len(a.Frames) - 1
	}
	return first + total*int64(count-1)/int64(samples), nil
}
