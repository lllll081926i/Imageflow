// Package colorprofile 将 ICC、PNG 和 HDR 色彩转换到统一的 sRGB 工作空间。
package colorprofile

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
)

//go:embed profiles/sRGB-v2-magic.icc
var srgb []byte

// SRGB 返回独立的标准 sRGB ICC 数据。
func SRGB() []byte { return append([]byte(nil), srgb...) }

// ToSRGB 通过 Little CMS 转换 RGB、CMYK 和灰度 ICC。
func ToSRGB(img image.Image, profile []byte) (image.Image, error) {
	if len(profile) == 0 {
		return img, nil
	}
	if len(profile) < 132 || len(profile) > 4<<20 || int(binary.BigEndian.Uint32(profile)) != len(profile) || string(profile[36:40]) != "acsp" {
		return nil, fmt.Errorf("ICC 色彩配置无效")
	}
	switch string(profile[16:20]) {
	case "RGB ", "CMYK", "GRAY":
	default:
		return nil, fmt.Errorf("无法解释 ICC 通道空间 %q", profile[16:20])
	}
	if bytes.Equal(profile, srgb) {
		return img, nil
	}
	return convert(img, profile)
}

const lcmsBatchPixels = 65536

func is8BitImage(img image.Image) bool {
	switch img.(type) {
	case *image.NRGBA, *image.RGBA, *image.YCbCr, *image.Gray, *image.CMYK:
		return true
	}
	return false
}

func convert(img image.Image, profile []byte) (image.Image, error) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	eightBit := is8BitImage(img)

	var channels int
	var inType, outType, intent uint64
	space := string(profile[16:20])
	if space == "CMYK" {
		if _, ok := img.(*image.CMYK); !ok {
			return nil, fmt.Errorf("CMYK ICC 必须与原始 CMYK 像素匹配")
		}
	}

	if eightBit {
		// TYPE_RGB_8 = 4<<16 | 3<<3 | 1, TYPE_GRAY_8 = 3<<16 | 1<<3 | 1, TYPE_CMYK_8 = 6<<16 | 4<<3 | 1
		outType = 4<<16 | 3<<3 | 1
		switch space {
		case "CMYK":
			channels, inType, intent = 4, 6<<16|4<<3|1, 0
		case "GRAY":
			channels, inType, intent = 1, 3<<16|1<<3|1, 1
		default:
			channels, inType, intent = 3, 4<<16|3<<3|1, 1
		}
	} else {
		// 16-bit formats: TYPE_RGB_16 / TYPE_GRAY_16 / TYPE_CMYK_16
		outType = 4<<16 | 3<<3 | 2
		switch space {
		case "CMYK":
			channels, inType, intent = 4, 6<<16|4<<3|2, 0
		case "GRAY":
			channels, inType, intent = 1, 3<<16|1<<3|2, 1
		default:
			channels, inType, intent = 3, 4<<16|3<<3|2, 1
		}
	}

	if b.Empty() {
		return image.NewNRGBA64(image.Rect(0, 0, w, h)), nil
	}

	ctx, worker, release, err := acquireLCMS()
	if err != nil {
		return nil, err
	}
	defer release()

	hash := sha256.Sum256(profile)
	xf, err := worker.getTransform(ctx, profile, hash, inType, outType, intent)
	if err != nil {
		return nil, err
	}

	total := w * h
	chunkPixels := min(total, lcmsBatchPixels)
	if eightBit {
		return convert8Bit(ctx, worker, xf, img, b, w, h, channels, chunkPixels)
	}
	return convert16Bit(ctx, worker, xf, img, b, w, h, channels, chunkPixels)
}

func convert8Bit(ctx contextType, wkr *lcmsWorker, xf uint64, img image.Image, b image.Rectangle, w, h, channels, chunkPixels int) (*image.NRGBA64, error) {
	out := image.NewNRGBA64(image.Rect(0, 0, w, h))
	inBuf := make([]byte, chunkPixels*channels)
	if err := wkr.ensureBuffers(ctx, len(inBuf), chunkPixels*3); err != nil {
		return nil, err
	}
	total := w * h
	for start := 0; start < total; start += chunkPixels {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		count := min(chunkPixels, total-start)
		fill8BitChunk(img, b, w, start, count, channels, inBuf[:count*channels], out)
		if !wkr.m.Memory().Write(uint32(wkr.inPtr), inBuf[:count*channels]) {
			return nil, fmt.Errorf("WASM 输入缓冲区越界")
		}
		if _, err := wkr.doXfFn.Call(ctx, xf, wkr.inPtr, wkr.outPtr, uint64(count)); err != nil {
			return nil, fmt.Errorf("Little CMS cmsDoTransform：%w", err)
		}
		data, ok := wkr.m.Memory().Read(uint32(wkr.outPtr), uint32(count*3))
		if !ok {
			return nil, fmt.Errorf("WASM 输出缓冲区越界")
		}
		for i := 0; i < count; i++ {
			idx := start + i
			x, y := idx%w, idx/w
			do := y*out.Stride + x*8
			so := i * 3
			r := uint16(data[so+0]) * 257
			g := uint16(data[so+1]) * 257
			bl := uint16(data[so+2]) * 257
			binary.BigEndian.PutUint16(out.Pix[do+0:], r)
			binary.BigEndian.PutUint16(out.Pix[do+2:], g)
			binary.BigEndian.PutUint16(out.Pix[do+4:], bl)
		}
	}
	return out, nil
}

func fill8BitChunk(img image.Image, b image.Rectangle, w, start, count, channels int, inBuf []byte, out *image.NRGBA64) {
	switch s := img.(type) {
	case *image.NRGBA:
		for i := 0; i < count; i++ {
			idx := start + i
			x, y := idx%w, idx/w
			so := s.PixOffset(b.Min.X+x, b.Min.Y+y)
			binary.BigEndian.PutUint16(out.Pix[y*out.Stride+x*8+6:], uint16(s.Pix[so+3])*257)
			if channels == 1 {
				inBuf[i] = uint8((77*int(s.Pix[so+0]) + 150*int(s.Pix[so+1]) + 29*int(s.Pix[so+2]) + 128) >> 8)
			} else {
				bi := i * 3
				inBuf[bi+0], inBuf[bi+1], inBuf[bi+2] = s.Pix[so+0], s.Pix[so+1], s.Pix[so+2]
			}
		}
	case *image.RGBA:
		for i := 0; i < count; i++ {
			idx := start + i
			x, y := idx%w, idx/w
			so := s.PixOffset(b.Min.X+x, b.Min.Y+y)
			r, g, bl, a := s.Pix[so+0], s.Pix[so+1], s.Pix[so+2], s.Pix[so+3]
			if a > 0 && a < 255 {
				ia := uint32(a)
				r = uint8(min(255, (uint32(r)*255+ia/2)/ia))
				g = uint8(min(255, (uint32(g)*255+ia/2)/ia))
				bl = uint8(min(255, (uint32(bl)*255+ia/2)/ia))
			}
			binary.BigEndian.PutUint16(out.Pix[y*out.Stride+x*8+6:], uint16(a)*257)
			if channels == 1 {
				inBuf[i] = uint8((77*int(r) + 150*int(g) + 29*int(bl) + 128) >> 8)
			} else {
				bi := i * 3
				inBuf[bi+0], inBuf[bi+1], inBuf[bi+2] = r, g, bl
			}
		}
	case *image.YCbCr:
		for i := 0; i < count; i++ {
			idx := start + i
			x, y := idx%w, idx/w
			sx, sy := b.Min.X+x, b.Min.Y+y
			r, g, bl := color.YCbCrToRGB(s.Y[s.YOffset(sx, sy)], s.Cb[s.COffset(sx, sy)], s.Cr[s.COffset(sx, sy)])
			binary.BigEndian.PutUint16(out.Pix[y*out.Stride+x*8+6:], 65535)
			if channels == 1 {
				inBuf[i] = uint8((77*int(r) + 150*int(g) + 29*int(bl) + 128) >> 8)
			} else {
				bi := i * 3
				inBuf[bi+0], inBuf[bi+1], inBuf[bi+2] = r, g, bl
			}
		}
	case *image.Gray:
		for i := 0; i < count; i++ {
			idx := start + i
			x, y := idx%w, idx/w
			v := s.Pix[s.PixOffset(b.Min.X+x, b.Min.Y+y)]
			binary.BigEndian.PutUint16(out.Pix[y*out.Stride+x*8+6:], 65535)
			if channels == 1 {
				inBuf[i] = v
			} else {
				bi := i * 3
				inBuf[bi+0], inBuf[bi+1], inBuf[bi+2] = v, v, v
			}
		}
	case *image.CMYK:
		for i := 0; i < count; i++ {
			idx := start + i
			x, y := idx%w, idx/w
			so := s.PixOffset(b.Min.X+x, b.Min.Y+y)
			binary.BigEndian.PutUint16(out.Pix[y*out.Stride+x*8+6:], 65535)
			bi := i * 4
			inBuf[bi+0], inBuf[bi+1], inBuf[bi+2], inBuf[bi+3] = s.Pix[so+0], s.Pix[so+1], s.Pix[so+2], s.Pix[so+3]
		}
	}
}

func convert16Bit(ctx contextType, wkr *lcmsWorker, xf uint64, img image.Image, b image.Rectangle, w, h, channels, chunkPixels int) (*image.NRGBA64, error) {
	out := image.NewNRGBA64(image.Rect(0, 0, w, h))
	inBuf := make([]byte, chunkPixels*channels*2)
	if err := wkr.ensureBuffers(ctx, len(inBuf), chunkPixels*6); err != nil {
		return nil, err
	}
	total := w * h
	for start := 0; start < total; start += chunkPixels {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		count := min(chunkPixels, total-start)
		for i := 0; i < count; i++ {
			idx := start + i
			x, y := idx%w, idx/w
			c := straightPixel(img, b.Min.X+x, b.Min.Y+y)
			binary.BigEndian.PutUint16(out.Pix[y*out.Stride+x*8+6:], c.A)
			if channels == 1 {
				gy := color.Gray16Model.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.Gray16).Y
				binary.LittleEndian.PutUint16(inBuf[i*2:], gy)
			} else {
				bi := i * 6
				binary.LittleEndian.PutUint16(inBuf[bi+0:], c.R)
				binary.LittleEndian.PutUint16(inBuf[bi+2:], c.G)
				binary.LittleEndian.PutUint16(inBuf[bi+4:], c.B)
			}
		}
		if !wkr.m.Memory().Write(uint32(wkr.inPtr), inBuf[:count*channels*2]) {
			return nil, fmt.Errorf("WASM 输入缓冲区越界")
		}
		if _, err := wkr.doXfFn.Call(ctx, xf, wkr.inPtr, wkr.outPtr, uint64(count)); err != nil {
			return nil, fmt.Errorf("Little CMS cmsDoTransform：%w", err)
		}
		data, ok := wkr.m.Memory().Read(uint32(wkr.outPtr), uint32(count*6))
		if !ok {
			return nil, fmt.Errorf("WASM 输出缓冲区越界")
		}
		for i := 0; i < count; i++ {
			idx := start + i
			x, y := idx%w, idx/w
			do := y*out.Stride + x*8
			so := i * 6
			out.Pix[do+0], out.Pix[do+1] = data[so+1], data[so+0]
			out.Pix[do+2], out.Pix[do+3] = data[so+3], data[so+2]
			out.Pix[do+4], out.Pix[do+5] = data[so+5], data[so+4]
		}
	}
	return out, nil
}

func straightPixel(img image.Image, x, y int) color.NRGBA64 {
	switch src := img.(type) {
	case *image.NRGBA:
		c := src.NRGBAAt(x, y)
		return color.NRGBA64{uint16(c.R) * 257, uint16(c.G) * 257, uint16(c.B) * 257, uint16(c.A) * 257}
	case *image.NRGBA64:
		return src.NRGBA64At(x, y)
	default:
		return color.NRGBA64Model.Convert(img.At(x, y)).(color.NRGBA64)
	}
}
