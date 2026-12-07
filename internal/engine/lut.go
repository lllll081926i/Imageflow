package engine

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
)

const (
	LUTMinSize = 2
	LUTMaxSize = 128
)

type LUT3D struct {
	Title     string
	Size      int
	DomainMin [3]float64
	DomainMax [3]float64
	Data      []float32
}

func (l *LUT3D) Index(r, g, b int) int {
	return ((b*l.Size)+g)*l.Size + r
}

// Apply maps one RGB color through the 3D LUT with trilinear interpolation.
func (l *LUT3D) Apply(r, g, b float64) (float64, float64, float64) {
	if l == nil || l.Size < LUTMinSize || len(l.Data) < l.Size*l.Size*l.Size*3 {
		return r, g, b
	}
	sz := l.Size
	last := sz - 1
	norm := func(v float64, axis int) float64 {
		lo, hi := l.DomainMin[axis], l.DomainMax[axis]
		if hi <= lo {
			lo, hi = 0, 1
		}
		t := (v/255 - lo) / (hi - lo)
		if t <= 0 {
			return 0
		}
		if t >= 1 {
			return 1
		}
		return t
	}
	sr := norm(r, 0) * float64(last)
	sg := norm(g, 1) * float64(last)
	sb := norm(b, 2) * float64(last)
	r0 := int(sr)
	g0 := int(sg)
	b0 := int(sb)
	r1 := min(r0+1, last)
	g1 := min(g0+1, last)
	b1 := min(b0+1, last)
	tr := float32(sr - float64(r0))
	tg := float32(sg - float64(g0))
	tb := float32(sb - float64(b0))

	strideG := sz * 3
	strideB := sz * sz * 3
	i000 := b0*strideB + g0*strideG + r0*3
	i001 := b1*strideB + g0*strideG + r0*3
	i010 := b0*strideB + g1*strideG + r0*3
	i011 := b1*strideB + g1*strideG + r0*3
	i100 := b0*strideB + g0*strideG + r1*3
	i101 := b1*strideB + g0*strideG + r1*3
	i110 := b0*strideB + g1*strideG + r1*3
	i111 := b1*strideB + g1*strideG + r1*3
	d := l.Data

	lerpCh := func(ch int) float64 {
		c00 := d[i000+ch] + (d[i001+ch]-d[i000+ch])*tb
		c01 := d[i010+ch] + (d[i011+ch]-d[i010+ch])*tb
		c10 := d[i100+ch] + (d[i101+ch]-d[i100+ch])*tb
		c11 := d[i110+ch] + (d[i111+ch]-d[i110+ch])*tb
		c0 := c00 + (c01-c00)*tg
		c1 := c10 + (c11-c10)*tg
		return float64(c0+(c1-c0)*tr) * 255
	}
	return lerpCh(0), lerpCh(1), lerpCh(2)
}

func LoadLUT(path string) (*LUT3D, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseLUT(f)
}

func ParseLUT(r io.Reader) (*LUT3D, error) {
	lut := &LUT3D{DomainMin: [3]float64{0, 0, 0}, DomainMax: [3]float64{1, 1, 1}}
	declared := 0
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	line := 0
	for scanner.Scan() {
		line++
		text := strings.TrimSpace(scanner.Text())
		if text == "" || text[0] == '#' {
			continue
		}
		first := text[0]
		isNumeric := (first >= '0' && first <= '9') || first == '-' || first == '.' || first == '+'
		if !isNumeric {
			upper := strings.ToUpper(text)
			switch {
			case strings.HasPrefix(upper, "TITLE"):
				if i := strings.IndexByte(text, '"'); i >= 0 {
					if j := strings.LastIndexByte(text, '"'); j > i {
						lut.Title = text[i+1 : j]
					}
				}
				continue
			case strings.HasPrefix(upper, "LUT_3D_SIZE"):
				if declared != 0 {
					return nil, fmt.Errorf("第 %d 行：重复声明 LUT_3D_SIZE", line)
				}
				fields := strings.Fields(text)
				if len(fields) != 2 {
					return nil, fmt.Errorf("第 %d 行：LUT_3D_SIZE 缺少数值", line)
				}
				size, err := strconv.Atoi(fields[1])
				if err != nil {
					return nil, fmt.Errorf("第 %d 行：LUT_3D_SIZE 不是整数：%v", line, err)
				}
				if size < LUTMinSize || size > LUTMaxSize {
					return nil, fmt.Errorf("LUT 尺寸 %d 超出 %d–%d 的支持范围", size, LUTMinSize, LUTMaxSize)
				}
				declared = size
				lut.Data = make([]float32, 0, declared*declared*declared*3)
				continue
			case strings.HasPrefix(upper, "LUT_1D_SIZE"):
				return nil, fmt.Errorf("只支持 3D LUT，文件声明的是 1D 表")
			case strings.HasPrefix(upper, "DOMAIN_MIN"):
				if err := parseTriple(text, &lut.DomainMin); err != nil {
					return nil, fmt.Errorf("第 %d 行：%v", line, err)
				}
				continue
			case strings.HasPrefix(upper, "DOMAIN_MAX"):
				if err := parseTriple(text, &lut.DomainMax); err != nil {
					return nil, fmt.Errorf("第 %d 行：%v", line, err)
				}
				continue
			}
		}
		if declared == 0 {
			return nil, fmt.Errorf("第 %d 行：数据出现在 LUT_3D_SIZE 之前", line)
		}
		if len(lut.Data) >= declared*declared*declared*3 {
			return nil, fmt.Errorf("第 %d 行：样本数超过 LUT 声明尺寸", line)
		}
		fields := strings.Fields(text)
		if len(fields) != 3 {
			return nil, fmt.Errorf("第 %d 行：需要 3 个分量，实际 %d 个", line, len(fields))
		}
		for _, field := range fields {
			v, err := strconv.ParseFloat(field, 64)
			if err != nil {
				return nil, fmt.Errorf("第 %d 行：分量 %q 不是数字", line, field)
			}
			if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > math.MaxFloat32 {
				return nil, fmt.Errorf("第 %d 行：分量 %q 不是有限数值", line, field)
			}
			lut.Data = append(lut.Data, float32(v))
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if declared == 0 {
		return nil, fmt.Errorf("缺少 LUT_3D_SIZE")
	}
	want := declared * declared * declared * 3
	if len(lut.Data) != want {
		return nil, fmt.Errorf("LUT 声明 %d³ 但样本数不符：期望 %d 个分量，实际 %d 个", declared, want, len(lut.Data))
	}
	lut.Size = declared
	for i := 0; i < 3; i++ {
		if lut.DomainMax[i] <= lut.DomainMin[i] {
			return nil, fmt.Errorf("DOMAIN_MAX 必须大于 DOMAIN_MIN")
		}
	}
	return lut, nil
}

func parseTriple(text string, dst *[3]float64) error {
	fields := strings.Fields(text)
	if len(fields) != 4 {
		return fmt.Errorf("%s 需要 3 个数值", fields[0])
	}
	for i := 0; i < 3; i++ {
		v, err := strconv.ParseFloat(fields[i+1], 64)
		if err != nil {
			return fmt.Errorf("%q 不是数字", fields[i+1])
		}
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("%q 不是有限数值", fields[i+1])
		}
		dst[i] = v
	}
	return nil
}

func IdentityLUT(size int) *LUT3D {
	lut := &LUT3D{Size: size, DomainMin: [3]float64{0, 0, 0}, DomainMax: [3]float64{1, 1, 1}}
	lut.Data = make([]float32, size*size*size*3)
	last := float64(size - 1)
	for r := 0; r < size; r++ {
		for g := 0; g < size; g++ {
			for b := 0; b < size; b++ {
				i := lut.Index(r, g, b) * 3
				lut.Data[i] = float32(float64(r) / last)
				lut.Data[i+1] = float32(float64(g) / last)
				lut.Data[i+2] = float32(float64(b) / last)
			}
		}
	}
	return lut
}
