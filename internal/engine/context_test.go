package engine

import (
	"context"
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/lllll081926i/imageflow-go/internal/codec"
)

func contextTestInput(t *testing.T) (dir, in string) {
	t.Helper()
	dir = t.TempDir()
	in = filepath.Join(dir, "in.png")
	img := image.NewNRGBA(image.Rect(0, 0, 32, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 32; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 7), G: uint8(y * 9), B: 120, A: 255})
		}
	}
	if err := codec.Save(img, in, codec.SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	return dir, in
}

func TestEngineRequestsHonorCanceledContext(t *testing.T) {
	dir, in := contextTestInput(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	checks := []struct {
		name string
		run  func(out string) Result
	}{
		{"convert", func(out string) Result {
			return Convert(ConvertRequest{InputPath: in, OutputPath: out, Format: "jpg", Context: ctx})
		}},
		{"resize", func(out string) Result {
			return Resize(ResizeRequest{InputPath: in, OutputPath: out, Mode: "long_edge", Value: 16, Context: ctx})
		}},
		{"crop", func(out string) Result {
			return CropBox(CropRequest{InputPath: in, OutputPath: out, RatioW: 1, RatioH: 1, Context: ctx})
		}},
		{"watermark", func(out string) Result {
			return Watermark(WatermarkRequest{InputPath: in, OutputPath: out, Text: "x", Context: ctx})
		}},
		{"compress", func(out string) Result {
			return Compress(CompressRequest{InputPath: in, OutputPath: out, Format: "jpg", Context: ctx})
		}},
		{"edit", func(out string) Result {
			return BasicEdit(EditRequest{InputPath: in, OutputPath: out, Context: ctx})
		}},
		{"screenshot", func(out string) Result {
			return Screenshot(ScreenshotRequest{InputPath: in, OutputPath: out, Context: ctx})
		}},
		{"annotate", func(out string) Result {
			return Annotate(AnnotateRequest{InputPath: in, OutputPath: out, Context: ctx})
		}},
		{"pixel", func(out string) Result {
			return Pixelate(PixelRequest{InputPath: in, OutputPath: out, Context: ctx}).Result
		}},
		{"gif", func(out string) Result {
			return RunGIF(GIFRequest{Action: "reverse", InputPath: in, OutputPath: out, Context: ctx})
		}},
		{"palette", func(out string) Result {
			res, _ := ExtractPalette(PaletteRequest{InputPath: in, OutputPath: out, Context: ctx})
			return res
		}},
		{"grid", func(out string) Result {
			return CutGrid(GridRequest{InputPath: in, OutputDir: out, GridSize: 2, Context: ctx})
		}},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			out := filepath.Join(dir, check.name+"-out.png")
			res := check.run(out)
			if res.Success || res.ErrorCode != "CANCELLED" {
				t.Fatalf("res = %+v, want CANCELLED", res)
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Fatalf("cancelled job wrote output %s", out)
			}
		})
	}

	if img := ApplyFilterContext(ctx, image.NewNRGBA(image.Rect(0, 0, 8, 8)), FilterRequest{Kind: "invert"}); img != nil {
		t.Error("ApplyFilterContext wrote an image for a canceled context")
	}
	if _, err := GradeContext(ctx, image.NewNRGBA(image.Rect(0, 0, 8, 8)), GradeParams{Brightness: 10}); !errors.Is(err, context.Canceled) {
		t.Errorf("GradeContext err = %v, want context.Canceled", err)
	}
	if _, err := codec.OpenContext(ctx, in); !errors.Is(err, context.Canceled) {
		t.Errorf("OpenContext err = %v, want context.Canceled", err)
	}
}
