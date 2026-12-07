package engine

import (
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"strings"

	"github.com/disintegration/imaging"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/output"
	"github.com/lllll081926i/imageflow-go/internal/png1bit"
)

const (
	DitherNone     = "none"
	DitherBayer    = "bayer"
	DitherFloyd    = "floyd"
	DitherAtkinson = "atkinson"
)

var DitherModes = []string{DitherNone, DitherBayer, DitherFloyd, DitherAtkinson}
var DitherLabels = []string{"无抖动", "Bayer 有序", "Floyd–Steinberg", "Atkinson"}

type PixelRequest struct {
	InputPath        string  `json:"input_path"`
	OutputPath       string  `json:"output_path"`
	Width            int     `json:"width"`
	Height           int     `json:"height"`
	FitMode          string  `json:"fit_mode"`
	Colors           int     `json:"colors"`
	Gray             bool    `json:"gray"`
	StrictBlackWhite bool    `json:"strict_bw"`
	Black            string  `json:"black"`
	White            string  `json:"white"`
	TrueBitDepth     bool    `json:"true_bit_depth"`
	Dither           string  `json:"dither"`
	Strength         float64 `json:"strength"`
	Threshold        int     `json:"threshold"`
	Invert           bool    `json:"invert"`
	Background       string  `json:"background"`
	Quality          int     `json:"quality"`
}

type PixelResult struct {
	Result
	ColorsUsed int
	BitDepth   int
}

func Pixelate(req PixelRequest) PixelResult {
	if strings.TrimSpace(req.InputPath) == "" || strings.TrimSpace(req.OutputPath) == "" {
		return PixelResult{Result: Fail("BAD_INPUT", "缺少输入或输出路径")}
	}
	opened, err := codec.OpenSRGB(req.InputPath)
	if err != nil {
		return PixelResult{Result: Fail("READ_FAILED", err.Error())}
	}
	if req.TrueBitDepth && req.StrictBlackWhite {
		if normalizeFormat(strings.TrimPrefix(filepath.Ext(req.OutputPath), ".")) != "png" {
			return PixelResult{Result: Fail("PIXEL_BAD_FORMAT", "真正的 1-bit 输出只能写 PNG；请改用 PNG，或关闭「1-bit 编码」")}
		}
	}
	img, colors, depth, err := RenderPixelArt(opened.Image, req)
	if err != nil {
		return PixelResult{Result: Fail("PIXEL_FAILED", err.Error())}
	}
	target := req.OutputPath
	format := normalizeFormat(strings.TrimPrefix(filepath.Ext(target), "."))
	if depth == 1 {
		if format != "png" {
			return PixelResult{Result: Fail("PIXEL_BAD_FORMAT", "真正的 1-bit 输出只能写 PNG")}
		}
		if err := writeOneBitPNG(img, req, target); err != nil {
			return PixelResult{Result: Fail("WRITE_FAILED", err.Error())}
		}
	} else {
		if err := codec.Save(img, target, codec.SaveOptions{Quality: defaultQuality(req.Quality, 95), SRGB: true}); err != nil {
			return PixelResult{Result: Fail("WRITE_FAILED", err.Error())}
		}
	}
	res := OK()
	res.OutputPath = target
	res.Width = img.Bounds().Dx()
	res.Height = img.Bounds().Dy()
	return PixelResult{Result: res, ColorsUsed: colors, BitDepth: depth}
}

func RenderPixelArt(src image.Image, req PixelRequest) (image.Image, int, int, error) {
	if src == nil {
		return nil, 0, 0, fmt.Errorf("缺少输入图像")
	}
	w, h := req.Width, req.Height
	if w <= 0 && h <= 0 {
		w, h = 400, 300
	}
	b := src.Bounds()
	if w <= 0 {
		w = max(1, int(float64(b.Dx())*float64(h)/float64(b.Dy())+0.5))
	}
	if h <= 0 {
		h = max(1, int(float64(b.Dy())*float64(w)/float64(b.Dx())+0.5))
	}
	if err := output.CheckSize(w, h); err != nil {
		return nil, 0, 0, err
	}

	bg := colorOrDefault(req.Background, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	mode := strings.ToLower(strings.TrimSpace(req.FitMode))
	var scaled *image.NRGBA
	switch mode {
	case "contain":
		base := compositeOnto(src, bg)
		containBG := colorOrDefault(req.Background, color.NRGBA{A: 255})
		scaled = fitImage(base, w, h, "contain", containBG, imaging.Lanczos)
	case "stretch":
		scaled = compositeOnto(imaging.Resize(src, w, h, imaging.NearestNeighbor), bg)
	default:
		scaled = compositeOnto(imaging.Fill(src, w, h, imaging.Center, imaging.NearestNeighbor), bg)
	}

	threshold := req.Threshold
	if threshold < 0 || threshold > 255 {
		threshold = 128
	}
	depth := 8
	var out *image.NRGBA
	var colorsUsed int
	if req.StrictBlackWhite {
		out, colorsUsed = strictBW(scaled, ditherMode(req.Dither), clampF(req.Strength, 0, 100)/100, threshold, req.Invert)
		if req.TrueBitDepth && strings.EqualFold(filepath.Ext(req.OutputPath), ".png") {
			depth = 1
		}
	} else {
		levels := clamp(req.Colors, 2, 16)
		out, colorsUsed = quantiseTo(scaled, levels, req.Gray, ditherMode(req.Dither),
			clampF(req.Strength, 0, 100)/100, threshold, req.Invert)
	}
	return out, colorsUsed, depth, nil
}

func ditherMode(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case DitherBayer, DitherFloyd, DitherAtkinson:
		return strings.ToLower(strings.TrimSpace(name))
	}
	return DitherNone
}

func compositeOnto(src image.Image, bg color.NRGBA) *image.NRGBA {
	s := asNRGBA(src)
	w, h := s.Bounds().Dx(), s.Bounds().Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sr := s.Pix[y*s.Stride:]
			dr := out.Pix[y*out.Stride:]
			for x := 0; x < w; x++ {
				o := x * 4
				a := uint32(sr[o+3])
				switch a {
				case 255:
					dr[o+0], dr[o+1], dr[o+2], dr[o+3] = sr[o+0], sr[o+1], sr[o+2], 255
				case 0:
					dr[o+0], dr[o+1], dr[o+2], dr[o+3] = bg.R, bg.G, bg.B, 255
				default:
					inv := 255 - a
					dr[o+0] = uint8((uint32(sr[o+0])*a + uint32(bg.R)*inv + 127) / 255)
					dr[o+1] = uint8((uint32(sr[o+1])*a + uint32(bg.G)*inv + 127) / 255)
					dr[o+2] = uint8((uint32(sr[o+2])*a + uint32(bg.B)*inv + 127) / 255)
					dr[o+3] = 255
				}
			}
		}
	})
	return out
}

func strictBW(src *image.NRGBA, mode string, strength float64, threshold int, invert bool) (*image.NRGBA, int) {
	out, _ := quantiseTo(src, 2, true, mode, strength, threshold, invert)
	w, h := out.Bounds().Dx(), out.Bounds().Dy()
	var seenBlack, seenWhite bool
	for y := 0; y < h; y++ {
		row := out.Pix[y*out.Stride:]
		for x := 0; x < w; x++ {
			o := x * 4
			if row[o] > 127 {
				row[o+0], row[o+1], row[o+2], row[o+3] = 255, 255, 255, 255
				seenWhite = true
			} else {
				row[o+0], row[o+1], row[o+2], row[o+3] = 0, 0, 0, 255
				seenBlack = true
			}
		}
	}
	count := 0
	if seenBlack {
		count++
	}
	if seenWhite {
		count++
	}
	return out, count
}

var bayerMatrix = [4][4]float64{
	{0.5/16 - 0.5, 8.5/16 - 0.5, 2.5/16 - 0.5, 10.5/16 - 0.5},
	{12.5/16 - 0.5, 4.5/16 - 0.5, 14.5/16 - 0.5, 6.5/16 - 0.5},
	{3.5/16 - 0.5, 11.5/16 - 0.5, 1.5/16 - 0.5, 9.5/16 - 0.5},
	{15.5/16 - 0.5, 7.5/16 - 0.5, 13.5/16 - 0.5, 5.5/16 - 0.5},
}

func bayerValue(x, y int) float64 {
	return bayerMatrix[y&3][x&3] + 0.5
}

func quantiseTo(src *image.NRGBA, levels int, gray bool, mode string, strength float64, threshold int, invert bool) (*image.NRGBA, int) {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	palette := buildPalette(levels)
	var colors []color.NRGBA
	if !gray {
		colors, _ = medianCut(src, levels, 0, 0, true)
	}
	useDiffusion := mode == DitherFloyd || mode == DitherAtkinson
	// 3-row ring buffer per channel for Floyd-Steinberg / Atkinson diffusion.
	var ring [3][3][]float64
	if useDiffusion {
		for ch := range 3 {
			for r := range 3 {
				ring[ch][r] = make([]float64, w)
			}
		}
	}
	var hitColors [16]bool
	var hitGray [256]bool
	grayCount := 0
	bayerStep := (255.0 / float64(max(1, levels-1))) * strength

	for y := 0; y < h; y++ {
		sr := src.Pix[y*src.Stride:]
		dr := out.Pix[y*out.Stride:]
		r0 := y % 3
		r1 := (y + 1) % 3
		r2 := (y + 2) % 3
		if useDiffusion && y+2 < h {
			for ch := range 3 {
				clear(ring[ch][r2])
			}
		}
		bRow := bayerMatrix[y&3]
		for x := 0; x < w; x++ {
			o := x * 4
			v := [3]float64{float64(sr[o+0]), float64(sr[o+1]), float64(sr[o+2])}
			if gray {
				lum := 0.299*v[0] + 0.587*v[1] + 0.114*v[2]
				v[0], v[1], v[2] = lum, lum, lum
			}
			if useDiffusion {
				v[0] += ring[0][r0][x] * strength
				v[1] += ring[1][r0][x] * strength
				v[2] += ring[2][r0][x] * strength
			} else if mode == DitherBayer {
				off := bRow[x&3] * bayerStep
				v[0] += off
				v[1] += off
				v[2] += off
			}

			var q [3]uint8
			if gray && levels == 2 {
				lum := 0.299*v[0] + 0.587*v[1] + 0.114*v[2]
				white := lum >= float64(threshold)
				if invert {
					white = !white
				}
				var lv uint8
				if white {
					lv = 255
				}
				q = [3]uint8{lv, lv, lv}
				if !hitGray[lv] {
					hitGray[lv] = true
					grayCount++
				}
			} else if gray {
				q0 := palette[nearestPaletteIndex(v[0], palette)]
				q1 := palette[nearestPaletteIndex(v[1], palette)]
				q2 := palette[nearestPaletteIndex(v[2], palette)]
				if invert {
					q0 = 255 - q0
				}
				q = [3]uint8{q0, q0, q0}
				_ = q1
				_ = q2
				if !hitGray[q0] {
					hitGray[q0] = true
					grayCount++
				}
			} else {
				chosen, idx := nearestPixelColor(v, colors)
				if idx < len(hitColors) {
					hitColors[idx] = true
				}
				q = [3]uint8{chosen.R, chosen.G, chosen.B}
				if invert {
					q[0], q[1], q[2] = 255-q[0], 255-q[1], 255-q[2]
				}
			}

			dr[o+0], dr[o+1], dr[o+2], dr[o+3] = q[0], q[1], q[2], 255
			if useDiffusion {
				for ch := 0; ch < 3; ch++ {
					err := v[ch] - float64(q[ch])
					if mode == DitherFloyd {
						if x+1 < w {
							ring[ch][r0][x+1] += err * (7.0 / 16)
						}
						if y+1 < h {
							if x > 0 {
								ring[ch][r1][x-1] += err * (3.0 / 16)
							}
							ring[ch][r1][x] += err * (5.0 / 16)
							if x+1 < w {
								ring[ch][r1][x+1] += err * (1.0 / 16)
							}
						}
					} else {
						if x+1 < w {
							ring[ch][r0][x+1] += err * (1.0 / 8)
						}
						if x+2 < w {
							ring[ch][r0][x+2] += err * (1.0 / 8)
						}
						if y+1 < h {
							if x > 0 {
								ring[ch][r1][x-1] += err * (1.0 / 8)
							}
							ring[ch][r1][x] += err * (1.0 / 8)
							if x+1 < w {
								ring[ch][r1][x+1] += err * (1.0 / 8)
							}
						}
						if y+2 < h {
							ring[ch][r2][x] += err * (1.0 / 8)
						}
					}
				}
			}
		}
	}
	if gray {
		return out, grayCount
	}
	used := 0
	for _, h := range hitColors {
		if h {
			used++
		}
	}
	return out, used
}

func buildPalette(levels int) []uint8 {
	out := make([]uint8, levels)
	for i := 0; i < levels; i++ {
		out[i] = uint8(float64(i)*255/float64(levels-1) + 0.5)
	}
	return out
}

func nearestPaletteIndex(v float64, palette []uint8) int {
	best := 0
	bestDist := 1e18
	for i, p := range palette {
		d := v - float64(p)
		if d < 0 {
			d = -d
		}
		if d < bestDist {
			bestDist, best = d, i
		}
	}
	return best
}

func writeOneBitPNG(img image.Image, req PixelRequest, target string) error {
	black := colorOrDefault(req.Black, color.NRGBA{A: 255})
	white := colorOrDefault(req.White, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	mask := png1bit.FromImage(img, 128, req.Invert, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	raw, err := png1bit.Encode(mask, png1bit.Options{ColorType: png1bit.Gray, Black: black, White: white})
	if err != nil {
		return err
	}
	return writeBytes(target, raw)
}
