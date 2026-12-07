package engine

import (
	"image"
	"math"
)

// GradeParams is the parameter set of one grading step. Zero is identity.
type GradeParams struct {
	Exposure     float64
	Brightness   float64
	Contrast     float64
	Highlights   float64
	Shadows      float64
	Whites       float64
	Blacks       float64
	Saturation   float64
	Vibrance     float64
	Temperature  float64
	Tint         float64
	InputBlack   float64
	InputGamma   float64
	InputWhite   float64
	OutputBlack  float64
	OutputWhite  float64
	Curve        Curve
	CurveChannel string
	LUT          *LUT3D
	LUTStrength  float64
}

func (p GradeParams) Identity() bool {
	if p.Exposure != 0 || p.Brightness != 0 || p.Contrast != 0 ||
		p.Highlights != 0 || p.Shadows != 0 || p.Whites != 0 || p.Blacks != 0 ||
		p.Saturation != 0 || p.Vibrance != 0 || p.Temperature != 0 || p.Tint != 0 {
		return false
	}
	if p.InputBlack != 0 || (p.InputGamma != 0 && p.InputGamma != 1) || p.InputWhite != 0 ||
		p.OutputBlack != 0 || p.OutputWhite != 0 {
		return false
	}
	if len(p.Curve.Points) > 1 {
		return false
	}
	if p.LUT != nil && p.LUTStrength > 0 {
		return false
	}
	return true
}

// Grade applies params to src and returns a new NRGBA image.
func Grade(src image.Image, p GradeParams) image.Image {
	if src == nil {
		return nil
	}
	if p.Identity() {
		return src
	}
	srcNRGBA := asNRGBA(src)
	w, h := srcNRGBA.Bounds().Dx(), srcNRGBA.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	if w <= 0 || h <= 0 {
		return dst
	}

	exposureGain := math.Pow(2, clampF(p.Exposure, -5, 5))
	contrast := clampF(p.Contrast, -100, 100) / 100
	brightness := clampF(p.Brightness, -100, 100) * (255.0 / 200.0)
	highlights := clampF(p.Highlights, -100, 100) / 100
	shadows := clampF(p.Shadows, -100, 100) / 100
	whites := clampF(p.Whites, -100, 100) / 100
	blacks := clampF(p.Blacks, -100, 100) / 100
	saturation := 1 + clampF(p.Saturation, -100, 100)/100
	vibrance := clampF(p.Vibrance, -100, 100) / 100
	temp := clampF(p.Temperature, -100, 100) / 100
	tint := clampF(p.Tint, -100, 100) / 100

	inBlack := clampF(defaultF(p.InputBlack, 0), 0, 254)
	inWhite := clampF(defaultF(p.InputWhite, 255), inBlack+1, 255)
	gamma := clampF(defaultF(p.InputGamma, 1), 0.1, 10)
	outBlack := clampF(defaultF(p.OutputBlack, 0), 0, 255)
	outWhite := clampF(defaultF(p.OutputWhite, 255), 0, 255)
	levelsSpan := inWhite - inBlack
	outSpan := outWhite - outBlack
	hasLevels := levelsSpan != 255 || inBlack != 0 || gamma != 1 || outSpan != 255 || outBlack != 0
	hasWB := temp != 0 || tint != 0
	hasTone := highlights != 0 || shadows != 0
	hasSat := saturation != 1 || vibrance != 0

	// Precompute 1D per-channel LUT for exposure + brightness + contrast + whites + blacks.
	var preLUT [256]float64
	for i := 0; i < 256; i++ {
		v := float64(i)
		if exposureGain != 1 {
			v = linearToSRGB(srgbToLinear(v) * exposureGain)
		}
		v += brightness
		if contrast != 0 {
			v = pivot(v, contrast)
		}
		if whites != 0 {
			v = moveEnd(v, whites, true)
		}
		if blacks != 0 {
			v = moveEnd(v, blacks, false)
		}
		preLUT[i] = v
	}

	var gammaLUT [1025]float64
	if hasLevels && gamma != 1 {
		invG := 1 / gamma
		for i := range gammaLUT {
			gammaLUT[i] = math.Pow(float64(i)/1024, invG)
		}
	}
	evalLevels := func(v float64) float64 {
		t := clampF((v-inBlack)/levelsSpan, 0, 1)
		if gamma != 1 {
			pos := t * 1024
			idx := int(pos)
			if idx >= 1024 {
				t = gammaLUT[1024]
			} else {
				frac := pos - float64(idx)
				t = gammaLUT[idx] + (gammaLUT[idx+1]-gammaLUT[idx])*frac
			}
		}
		return outBlack + t*outSpan
	}

	curveTables := p.Curve.tables(p.CurveChannel)
	var lut *LUT3D
	lutStrength := 0.0
	if p.LUT != nil && p.LUTStrength > 0 {
		lut = p.LUT
		lutStrength = clampF(p.LUTStrength, 0, 100) / 100
	}

	rGain := (1 + temp*0.25) * (1 + tint*0.08)
	gGain := 1 - tint*0.18
	bGain := (1 - temp*0.25) * (1 + tint*0.08)

	// Fast path: when cross-channel operations are inactive, collapse the entire
	// pipeline into three 256-entry uint8 LUTs.
	if !hasTone && !hasSat && lut == nil {
		var rLUT, gLUT, bLUT [256]uint8
		for i := 0; i < 256; i++ {
			r, g, bl := preLUT[i], preLUT[i], preLUT[i]
			if hasLevels {
				r = evalLevels(r)
				g = evalLevels(g)
				bl = evalLevels(bl)
			}
			if hasWB {
				r *= rGain
				g *= gGain
				bl *= bGain
			}
			if curveTables != nil {
				r = curveTables[0].lookup(r)
				g = curveTables[1].lookup(g)
				bl = curveTables[2].lookup(bl)
			}
			rLUT[i] = clampTo8(r)
			gLUT[i] = clampTo8(g)
			bLUT[i] = clampTo8(bl)
		}
		parallelRows(h, w*h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				sRow := srcNRGBA.Pix[y*srcNRGBA.Stride:]
				dRow := dst.Pix[y*dst.Stride:]
				for x := 0; x < w; x++ {
					o := x * 4
					dRow[o+0] = rLUT[sRow[o+0]]
					dRow[o+1] = gLUT[sRow[o+1]]
					dRow[o+2] = bLUT[sRow[o+2]]
					dRow[o+3] = sRow[o+3]
				}
			}
		})
		return dst
	}

	parallelRows(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sRow := srcNRGBA.Pix[y*srcNRGBA.Stride:]
			dRow := dst.Pix[y*dst.Stride:]
			for x := 0; x < w; x++ {
				o := x * 4
				r := preLUT[sRow[o+0]]
				g := preLUT[sRow[o+1]]
				bl := preLUT[sRow[o+2]]
				if hasTone {
					lum := 0.2126*r + 0.7152*g + 0.0722*bl
					if delta := toneRecovery(lum, highlights, shadows); delta != 0 {
						r += delta
						g += delta
						bl += delta
					}
				}
				if hasLevels {
					r = evalLevels(r)
					g = evalLevels(g)
					bl = evalLevels(bl)
				}
				if hasWB {
					r *= rGain
					g *= gGain
					bl *= bGain
				}
				if hasSat {
					lum := 0.2126*r + 0.7152*g + 0.0722*bl
					if vibrance != 0 {
						span := (max(r, g, bl) - min(r, g, bl)) / 255
						factor := vibrance * (1 - span)
						r = lum + (r-lum)*(1+factor)
						g = lum + (g-lum)*(1+factor)
						bl = lum + (bl-lum)*(1+factor)
					}
					if saturation != 1 {
						r = lum + (r-lum)*saturation
						g = lum + (g-lum)*saturation
						bl = lum + (bl-lum)*saturation
					}
				}
				if curveTables != nil {
					r = curveTables[0].lookup(r)
					g = curveTables[1].lookup(g)
					bl = curveTables[2].lookup(bl)
				}
				if lut != nil {
					lr, lg, lb := lut.Apply(r, g, bl)
					r += (lr - r) * lutStrength
					g += (lg - g) * lutStrength
					bl += (lb - bl) * lutStrength
				}
				dRow[o+0] = clampTo8(r)
				dRow[o+1] = clampTo8(g)
				dRow[o+2] = clampTo8(bl)
				dRow[o+3] = sRow[o+3]
			}
		}
	})
	return dst
}

func pivot(v, amount float64) float64 {
	return 127.5 + (v-127.5)*(1+amount)
}

func moveEnd(v, amount float64, whiteEnd bool) float64 {
	if whiteEnd {
		if amount > 0 {
			return v + (255-v)*amount
		}
		return v + v*amount*0.5
	}
	if amount > 0 {
		return v - v*amount
	}
	return v - (255-v)*amount*0.5
}

func toneRecovery(lum, highlights, shadows float64) float64 {
	var delta float64
	t := clampF(lum/255, 0, 1)
	if shadows != 0 {
		w := 1 - t
		delta += shadows * 70 * (w * w)
	}
	if highlights != 0 {
		delta -= highlights * 70 * (t * t)
	}
	return delta
}

func levels(v, inBlack, span, gamma, outBlack, outSpan float64) float64 {
	t := clampF((v-inBlack)/span, 0, 1)
	if gamma != 1 {
		t = math.Pow(t, 1/gamma)
	}
	return outBlack + t*outSpan
}

func srgbToLinear(v float64) float64 {
	t := clampF(v, 0, 255) / 255
	if t <= 0.04045 {
		return t / 12.92 * 255
	}
	return math.Pow((t+0.055)/1.055, 2.4) * 255
}

func linearToSRGB(v float64) float64 {
	t := clampF(v, 0, 255) / 255
	if t <= 0.0031308 {
		return t * 12.92 * 255
	}
	return (1.055*math.Pow(t, 1/2.4) - 0.055) * 255
}

func clampTo8(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}

func clampF(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		return lo
	}
	return clamp(v, lo, hi)
}

func defaultF(v, neutral float64) float64 {
	if v == 0 {
		return neutral
	}
	return v
}

type Curve struct {
	Points []CurvePoint `json:"points"`
}

type CurvePoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type curveTable [256]uint8

func (t curveTable) lookup(v float64) float64 {
	return float64(t[clamp(int(v+0.5), 0, 255)])
}

func (c Curve) tables(channel string) *[3]curveTable {
	if len(c.Points) < 2 {
		return nil
	}
	base := c.expand()
	var out [3]curveTable
	names := [3]string{"r", "g", "b"}
	for ch := 0; ch < 3; ch++ {
		if channel != "" && channel != names[ch] {
			out[ch] = identityTable()
			continue
		}
		out[ch] = base
	}
	return &out
}

func identityTable() curveTable {
	var t curveTable
	for i := 0; i < 256; i++ {
		t[i] = uint8(i)
	}
	return t
}

func (c Curve) expand() curveTable {
	pts := append([]CurvePoint(nil), c.Points...)
	for i := 1; i < len(pts); i++ {
		for j := i; j > 0 && pts[j].X < pts[j-1].X; j-- {
			pts[j], pts[j-1] = pts[j-1], pts[j]
		}
	}
	pts[0].X = 0
	pts[len(pts)-1].X = 255
	for i := range pts {
		pts[i].Y = clampF(pts[i].Y, 0, 255)
	}
	var t curveTable
	for i := 0; i < 256; i++ {
		t[i] = uint8(clampF(evalCurve(pts, float64(i)), 0, 255) + 0.5)
	}
	return t
}

func evalCurve(pts []CurvePoint, x float64) float64 {
	if x <= pts[0].X {
		return pts[0].Y
	}
	last := len(pts) - 1
	if x >= pts[last].X {
		return pts[last].Y
	}
	i := 0
	for i < last && pts[i+1].X < x {
		i++
	}
	a, b := pts[i], pts[i+1]
	dx := b.X - a.X
	if dx <= 0 {
		return a.Y
	}
	t := (x - a.X) / dx
	slope := (b.Y - a.Y) / dx
	m0 := clampF(tangentAt(pts, i), -3*slope, 3*slope)
	m1 := clampF(tangentAt(pts, i+1), -3*slope, 3*slope)
	t2 := t * t
	t3 := t2 * t
	return (2*t3-3*t2+1)*a.Y + (t3-2*t2+t)*dx*m0 + (-2*t3+3*t2)*b.Y + (t3-t2)*dx*m1
}

func tangentAt(pts []CurvePoint, i int) float64 {
	if i == 0 {
		return (pts[1].Y - pts[0].Y) / max(pts[1].X-pts[0].X, 1e-6)
	}
	if i == len(pts)-1 {
		return (pts[i].Y - pts[i-1].Y) / max(pts[i].X-pts[i-1].X, 1e-6)
	}
	return (pts[i+1].Y - pts[i-1].Y) / max(pts[i+1].X-pts[i-1].X, 1e-6)
}

type FilterPreset struct {
	Key    string
	Label  string
	Params GradeParams
}

var GradePresets = []FilterPreset{
	{Key: "", Label: "原始", Params: GradeParams{}},
	{Key: "bright", Label: "明亮", Params: GradeParams{Exposure: 0.25, Contrast: 8, Vibrance: 12, Shadows: 10}},
	{Key: "vivid", Label: "鲜艳", Params: GradeParams{Contrast: 15, Saturation: 22, Vibrance: 18}},
	{Key: "soft", Label: "柔和", Params: GradeParams{Contrast: -12, Highlights: -15, Shadows: 18, Saturation: -8}},
	{Key: "warm", Label: "暖调", Params: GradeParams{Temperature: 28, Vibrance: 8}},
	{Key: "cool", Label: "冷调", Params: GradeParams{Temperature: -28, Contrast: 6}},
	{Key: "mono", Label: "黑白", Params: GradeParams{Saturation: -100, Contrast: 12}},
	{Key: "film", Label: "胶片", Params: GradeParams{Contrast: -6, Blacks: 18, Highlights: -10, Temperature: 12, Curve: Curve{Points: []CurvePoint{{0, 18}, {128, 132}, {255, 244}}}}},
}
