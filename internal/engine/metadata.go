package engine

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/rwcarlsen/goexif/exif"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/output"
)

// MetadataReport summarizes EXIF, privacy (GPS), and container properties of one image.
type MetadataReport struct {
	Path         string  `json:"path"`
	Format       string  `json:"format"`
	Width        int     `json:"width"`
	Height       int     `json:"height"`
	FileSize     int64   `json:"file_size"`
	HasEXIF      bool    `json:"has_exif"`
	HasXMP       bool    `json:"has_xmp,omitempty"`
	HasGPS       bool    `json:"has_gps"`
	GPSLat       float64 `json:"gps_lat,omitempty"`
	GPSLon       float64 `json:"gps_lon,omitempty"`
	Make         string  `json:"make,omitempty"`
	Model        string  `json:"model,omitempty"`
	Lens         string  `json:"lens,omitempty"`
	DateTime     string  `json:"date_time,omitempty"`
	Exposure     string  `json:"exposure,omitempty"`
	FNumber      string  `json:"f_number,omitempty"`
	ISO          string  `json:"iso,omitempty"`
	FocalLength  string  `json:"focal_length,omitempty"`
	Software     string  `json:"software,omitempty"`
	Orientation  int     `json:"orientation,omitempty"`
	ColorProfile string  `json:"color_profile,omitempty"`
}

// InspectMetadata reads dimensions, EXIF tags, GPS privacy flags, and color profile metadata.
func InspectMetadata(path string) (MetadataReport, error) {
	info, err := os.Stat(path)
	if err != nil {
		return MetadataReport{}, err
	}
	rep := MetadataReport{
		Path:     path,
		FileSize: info.Size(),
	}
	if w, h, fmtName, perr := codec.Probe(path); perr == nil {
		rep.Width, rep.Height, rep.Format = w, h, fmtName
	}
	f, err := os.Open(path)
	if err != nil {
		return rep, err
	}
	defer f.Close()

	// PNG eXIf and WebP EXIF chunks carry a bare TIFF/EXIF block (the "Exif\x00\x00"
	// APP1 prefix may appear only in copy-pasted files). goexif's own Decode only
	// understands JPEG/TIFF streams, so read the container blocks first and hand
	// their EXIF payload to goexif; otherwise EXIF/GPS in PNG and WebP was reported
	// as "no sensitive metadata".
	if blocks, berr := codec.ReadMetadataBlocks(path); berr == nil {
		if len(blocks.EXIF) > 0 {
			rep.HasEXIF = true
			if x, xerr := exif.Decode(bytes.NewReader(blocks.EXIF)); xerr == nil && x != nil {
				fillExifReport(&rep, x)
			}
		}
		rep.HasXMP = len(blocks.XMP) > 0
	}
	// TIFF and unusual containers are not covered by the block reader; let
	// goexif parse the file stream as before.
	if !rep.HasEXIF {
		if _, serr := f.Seek(0, io.SeekStart); serr == nil {
			if x, xerr := exif.Decode(f); xerr == nil && x != nil {
				rep.HasEXIF = true
				fillExifReport(&rep, x)
			}
		}
	}
	return rep, nil
}

// fillExifReport fills the camera and GPS fields of rep from a decoded EXIF block.
func fillExifReport(rep *MetadataReport, x *exif.Exif) {
	if tag, err := x.Get(exif.Make); err == nil {
		rep.Make = cleanExifStr(tag.String())
	}
	if tag, err := x.Get(exif.Model); err == nil {
		rep.Model = cleanExifStr(tag.String())
	}
	if tag, err := x.Get(exif.LensModel); err == nil {
		rep.Lens = cleanExifStr(tag.String())
	}
	if tag, err := x.Get(exif.DateTimeOriginal); err == nil {
		rep.DateTime = cleanExifStr(tag.String())
	} else if tag, err := x.Get(exif.DateTime); err == nil {
		rep.DateTime = cleanExifStr(tag.String())
	}
	if tag, err := x.Get(exif.ExposureTime); err == nil {
		if n, d, err := tag.Rat2(0); err == nil && d != 0 {
			if n == 1 || n < d {
				rep.Exposure = fmt.Sprintf("%d/%d s", n, d)
			} else {
				rep.Exposure = fmt.Sprintf("%.2f s", float64(n)/float64(d))
			}
		}
	}
	if tag, err := x.Get(exif.FNumber); err == nil {
		if n, d, err := tag.Rat2(0); err == nil && d != 0 {
			rep.FNumber = fmt.Sprintf("f/%.1f", float64(n)/float64(d))
		}
	}
	if tag, err := x.Get(exif.ISOSpeedRatings); err == nil {
		if v, err := tag.Int(0); err == nil {
			rep.ISO = fmt.Sprintf("ISO %d", v)
		}
	}
	if tag, err := x.Get(exif.FocalLength); err == nil {
		if n, d, err := tag.Rat2(0); err == nil && d != 0 {
			rep.FocalLength = fmt.Sprintf("%.0f mm", float64(n)/float64(d))
		}
	}
	if tag, err := x.Get(exif.Software); err == nil {
		rep.Software = cleanExifStr(tag.String())
	}
	if tag, err := x.Get(exif.Orientation); err == nil {
		if v, err := tag.Int(0); err == nil {
			rep.Orientation = v
		}
	}
	if lat, lon, err := x.LatLong(); err == nil {
		rep.HasGPS = true
		rep.GPSLat = lat
		rep.GPSLon = lon
	}
}

// MetadataScan summarizes a privacy pre-check over a set of files.
type MetadataScan struct {
	Total      int
	Scanned    int
	EXIF       int
	XMP        int
	GPS        int
	Unreadable int
	Risky      []string
	// Cancelled reports that ctx stopped the scan before every path finished;
	// the counters then describe only the files actually inspected.
	Cancelled bool
}

// ScanMetadata inspects paths concurrently (bounded) and reports how many files
// carry EXIF, XMP or GPS metadata before a batch strip runs.
func ScanMetadata(ctx context.Context, paths []string) MetadataScan {
	if ctx == nil {
		ctx = context.Background()
	}
	result := MetadataScan{Total: len(paths)}
	if len(paths) == 0 {
		return result
	}
	if ctx.Err() != nil {
		result.Cancelled = true
		return result
	}
	workers := min(len(paths), min(4, max(1, runtime.GOMAXPROCS(0))))
	type outcome struct {
		exif, xmp, gps, unreadable bool
		path                       string
	}
	results := make([]outcome, len(paths))
	var next atomic.Int64
	var completed atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for {
				if ctx.Err() != nil {
					return
				}
				i := int(next.Add(1) - 1)
				if i >= len(paths) {
					return
				}
				rep, err := InspectMetadata(paths[i])
				if err != nil {
					results[i] = outcome{unreadable: true, path: paths[i]}
					completed.Add(1)
					continue
				}
				results[i] = outcome{exif: rep.HasEXIF, xmp: rep.HasXMP, gps: rep.HasGPS, path: paths[i]}
				completed.Add(1)
			}
		}()
	}
	wg.Wait()
	result.Scanned = int(completed.Load())
	if ctx.Err() != nil {
		result.Cancelled = true
	}
	for _, r := range results {
		if r.unreadable {
			result.Unreadable++
			continue
		}
		if r.exif {
			result.EXIF++
		}
		if r.xmp {
			result.XMP++
		}
		if r.gps {
			result.GPS++
		}
		if r.exif || r.xmp || r.gps {
			result.Risky = append(result.Risky, r.path)
		}
	}
	return result
}

func cleanExifStr(s string) string {
	return strings.TrimSpace(strings.Trim(s, `"`))
}

// StripMetadataLossless removes EXIF, XMP, GPS, and text comments without re-encoding image pixels
// for JPEG, PNG, and WebP. Unsupported containers fall back to a clean re-encode without metadata.
func StripMetadataLossless(inputPath, outputPath string) Result {
	return StripMetadataLosslessContext(context.Background(), inputPath, outputPath)
}

// StripMetadataLosslessContext is StripMetadataLossless with cooperative cancellation.
func StripMetadataLosslessContext(ctx context.Context, inputPath, outputPath string) Result {
	if ctx == nil {
		ctx = context.Background()
	}
	if contextDone(ctx) {
		return cancelResult()
	}
	if strings.TrimSpace(inputPath) == "" || strings.TrimSpace(outputPath) == "" {
		return Fail("BAD_INPUT", "缺少输入或输出路径")
	}
	ext := strings.ToLower(filepath.Ext(inputPath))
	raw, err := os.ReadFile(inputPath)
	if err != nil {
		return Fail("READ_FAILED", err.Error())
	}
	if contextDone(ctx) {
		return cancelResult()
	}
	var cleaned []byte
	lossless := false
	switch ext {
	case ".jpg", ".jpeg":
		cleaned, err = stripJPEGMetadata(raw)
		lossless = err == nil
	case ".png":
		cleaned, err = stripPNGMetadata(raw)
		lossless = err == nil
	case ".webp":
		cleaned, err = stripWebPMetadata(raw)
		lossless = err == nil
	}
	if !lossless {
		opened, oerr := codec.OpenContext(ctx, inputPath)
		if oerr != nil {
			if contextDone(ctx) {
				return cancelResult()
			}
			return Fail("READ_FAILED", oerr.Error())
		}
		if err := codec.SaveContext(ctx, opened.Image, outputPath, codec.SaveOptions{Quality: 95, KeepMetadata: false}); err != nil {
			if contextDone(ctx) {
				return cancelResult()
			}
			return Fail("WRITE_FAILED", err.Error())
		}
		res := withSizes(OK(), inputPath, outputPath)
		res.OutputPath, res.Width, res.Height = outputPath, opened.Width, opened.Height
		res.Message = "已清除元数据"
		return res
	}
	inSize := int64(len(raw))
	if err := output.Atomic(outputPath, func(dst *os.File) error {
		_, werr := dst.Write(cleaned)
		return werr
	}); err != nil {
		return Fail("WRITE_FAILED", err.Error())
	}
	w, h, _, _ := codec.Probe(outputPath)
	res := withSizes(OK(), inputPath, outputPath)
	res.InputSize = inSize
	res.OutputPath, res.Width, res.Height = outputPath, w, h
	saved := max(int64(0), res.InputSize-res.OutputSize)
	if saved > 0 {
		res.Message = fmt.Sprintf("已清除 %s 隐私元数据", FormatBytes(saved))
	} else {
		res.Message = "无隐私元数据，已原样导出"
	}
	return res
}

// stripJPEGMetadata strips APP1 (EXIF/XMP), APP13 (IPTC), and COM segments while keeping ICC and scan data intact.
func stripJPEGMetadata(src []byte) ([]byte, error) {
	if len(src) < 4 || src[0] != 0xFF || src[1] != 0xD8 {
		return nil, fmt.Errorf("无效的 JPEG 文件头")
	}
	var out bytes.Buffer
	out.Grow(len(src))
	out.Write([]byte{0xFF, 0xD8})
	i := 2
	seenEnd := false
	for i < len(src) {
		if src[i] != 0xFF {
			return nil, fmt.Errorf("JPEG 段同步失败")
		}
		for i < len(src) && src[i] == 0xFF {
			i++
		}
		if i >= len(src) {
			break
		}
		marker := src[i]
		i++
		if marker == 0xD9 { // EOI
			out.Write([]byte{0xFF, 0xD9})
			seenEnd = true
			break
		}
		if marker == 0xDA { // SOS: copy remainder verbatim (entropy-coded image data)
			out.Write([]byte{0xFF, marker})
			out.Write(src[i:])
			seenEnd = true
			break
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			out.Write([]byte{0xFF, marker})
			continue
		}
		if i+2 > len(src) {
			return nil, fmt.Errorf("JPEG 段长度截断")
		}
		segLen := int(binary.BigEndian.Uint16(src[i : i+2]))
		if segLen < 2 || i+segLen > len(src) {
			return nil, fmt.Errorf("JPEG 段越界")
		}
		payload := src[i+2 : i+segLen]
		drop := false
		switch {
		case marker == 0xE1: // APP1: EXIF / XMP
			drop = true
		case marker == 0xED: // APP13: Photoshop / IPTC
			drop = true
		case marker == 0xFE: // COM: text comment
			drop = true
		case marker == 0xE2: // APP2: keep ICC_PROFILE, drop other APP2
			if !bytes.HasPrefix(payload, []byte("ICC_PROFILE\x00")) {
				drop = true
			}
		}
		if !drop {
			out.Write([]byte{0xFF, marker})
			out.Write(src[i : i+segLen])
		}
		i += segLen
	}
	if !seenEnd {
		return nil, fmt.Errorf("JPEG 数据不完整")
	}
	return out.Bytes(), nil
}

// stripPNGMetadata removes eXIf, tEXt, zTXt, iTXt, and tIME chunks without touching IDAT.
func stripPNGMetadata(src []byte) ([]byte, error) {
	sig := []byte{137, 80, 78, 71, 13, 10, 26, 10}
	if len(src) < 8 || !bytes.Equal(src[:8], sig) {
		return nil, fmt.Errorf("无效的 PNG 文件头")
	}
	var out bytes.Buffer
	out.Grow(len(src))
	out.Write(sig)
	i := 8
	seenIEND := false
	for i+12 <= len(src) {
		rawLen := binary.BigEndian.Uint32(src[i : i+4])
		if uint64(rawLen) > uint64(len(src)-12-i) {
			return nil, fmt.Errorf("PNG 块越界")
		}
		length := int(rawLen)
		chunkType := string(src[i+4 : i+8])
		switch chunkType {
		case "eXIf", "tEXt", "zTXt", "iTXt", "tIME":
			// Drop metadata/privacy chunks.
		default:
			out.Write(src[i : i+12+length])
		}
		i += 12 + length
		if chunkType == "IEND" {
			seenIEND = true
			break
		}
	}
	if !seenIEND {
		return nil, fmt.Errorf("PNG 缺少 IEND 结束块")
	}
	return out.Bytes(), nil
}

// stripWebPMetadata removes EXIF and XMP RIFF chunks and clears VP8X EXIF/XMP flags losslessly.
func stripWebPMetadata(src []byte) ([]byte, error) {
	if len(src) < 12 || string(src[0:4]) != "RIFF" || string(src[8:12]) != "WEBP" {
		return nil, fmt.Errorf("无效的 WebP 文件头")
	}
	riffSize := binary.LittleEndian.Uint32(src[4:8])
	if riffSize < 4 || uint64(riffSize)+8 > uint64(len(src)) {
		return nil, fmt.Errorf("WebP RIFF 长度截断")
	}
	limit := int(riffSize) + 8
	var body bytes.Buffer
	body.Grow(limit)
	body.WriteString("WEBP")
	i := 12
	hasImageChunk := false
	for i+8 <= limit {
		fourCC := string(src[i : i+4])
		rawSize := binary.LittleEndian.Uint32(src[i+4 : i+8])
		padded := uint64(rawSize) + uint64(rawSize&1)
		if padded > uint64(limit-8-i) {
			return nil, fmt.Errorf("WebP RIFF 块越界")
		}
		chunkTotal := 8 + int(padded)
		if fourCC == "EXIF" || fourCC == "XMP " {
			i += chunkTotal
			continue
		}
		if fourCC == "VP8 " || fourCC == "VP8L" || fourCC == "ANMF" {
			hasImageChunk = true
		}
		chunk := make([]byte, chunkTotal)
		copy(chunk, src[i:i+chunkTotal])
		if fourCC == "VP8X" && rawSize >= 1 {
			// Clear bit 3 (EXIF = 0x08) and bit 2 (XMP = 0x04).
			chunk[8] &^= 0x0C
		}
		body.Write(chunk)
		i += chunkTotal
	}
	if !hasImageChunk {
		return nil, fmt.Errorf("WebP 缺少图像数据块")
	}
	var out bytes.Buffer
	out.WriteString("RIFF")
	var sz [4]byte
	binary.LittleEndian.PutUint32(sz[:], uint32(body.Len()))
	out.Write(sz[:])
	_, _ = io.Copy(&out, &body)
	return out.Bytes(), nil
}

// RenderExifFrame adds a classic minimalist photography border beneath src displaying camera,
// lens, exposure specs (focal length / aperture / shutter / ISO), and capture date.
func RenderExifFrame(src image.Image, rep MetadataReport, dark bool) (*image.NRGBA, error) {
	if src == nil {
		return nil, fmt.Errorf("缺少源图像")
	}
	photo := asNRGBA(src)
	pw, ph := photo.Bounds().Dx(), photo.Bounds().Dy()
	pad := clamp(min(pw, ph)/36, 16, 72)
	footerH := clamp(max(pw, ph)/9, 76, 220)
	outW := pw + pad*2
	outH := ph + pad + footerH
	if err := output.CheckSize(outW, outH); err != nil {
		return nil, err
	}

	bg := color.NRGBA{255, 255, 255, 255}
	primary := color.NRGBA{20, 22, 26, 255}
	secondary := color.NRGBA{116, 122, 134, 255}
	divider := color.NRGBA{226, 228, 234, 255}
	if dark {
		bg = color.NRGBA{18, 20, 24, 255}
		primary = color.NRGBA{242, 244, 248, 255}
		secondary = color.NRGBA{150, 156, 168, 255}
		divider = color.NRGBA{52, 56, 66, 255}
	}

	canvas := image.NewNRGBA(image.Rect(0, 0, outW, outH))
	fillRect(canvas, 0, 0, float64(outW), float64(outH), bg)
	draw.Draw(canvas, image.Rect(pad, pad, pad+pw, pad+ph), photo, photo.Bounds().Min, draw.Src)

	leftTitle := strings.TrimSpace(strings.Join(nonEmptyStrings(rep.Make, rep.Model), " "))
	if leftTitle == "" {
		leftTitle = strings.TrimSuffix(filepath.Base(rep.Path), filepath.Ext(rep.Path))
	}
	if leftTitle == "" {
		leftTitle = "SHOT ON CAMERA"
	}
	specW, specH := rep.Width, rep.Height
	if specW <= 0 || specH <= 0 {
		specW, specH = pw, ph
	}
	leftSub := strings.TrimSpace(rep.Lens)
	rightTitle := strings.Join(nonEmptyStrings(rep.FocalLength, rep.FNumber, rep.Exposure, rep.ISO), "  ")
	if rightTitle == "" {
		rightTitle = fmt.Sprintf("%d × %d", specW, specH)
	} else if leftSub == "" && specW > 0 && specH > 0 {
		leftSub = fmt.Sprintf("%d × %d", specW, specH)
	}
	rightSub := strings.TrimSpace(rep.DateTime)

	titleSize := clamp(footerH*26/100, 14, 48)
	subSize := clamp(footerH*17/100, 11, 30)
	barTop := float32(pad + ph)
	centerY := barTop + float32(footerH)*0.50
	titleY := centerY - float32(subSize)*0.22
	subY := centerY + float32(subSize)*1.05
	if leftSub == "" {
		titleY = centerY + float32(titleSize)*0.34
	}
	_, _ = DrawText(canvas, leftTitle, float32(pad), titleY, TextOptions{Size: titleSize, Color: primary, Bold: true})
	if leftSub != "" {
		_, _ = DrawText(canvas, leftSub, float32(pad), subY, TextOptions{Size: subSize, Color: secondary})
	}

	fontMu.Lock()
	titleFace, tErr := FontFace("", titleSize, 72, true)
	subFace, sErr := FontFace("", subSize, 72, false)
	var rTitleW, rSubW float32
	if tErr == nil {
		rTitleW = measureLocked(rightTitle, titleFace)
	}
	if sErr == nil && rightSub != "" {
		rSubW = measureLocked(rightSub, subFace)
	}
	fontMu.Unlock()

	rTitleY := centerY - float32(subSize)*0.22
	if rightSub == "" {
		rTitleY = centerY + float32(titleSize)*0.34
	}
	rightEdge := float32(outW - pad)
	_, _ = DrawText(canvas, rightTitle, max(float32(pad), rightEdge-rTitleW), rTitleY, TextOptions{Size: titleSize, Color: primary, Bold: true})
	if rightSub != "" {
		_, _ = DrawText(canvas, rightSub, max(float32(pad), rightEdge-rSubW), subY, TextOptions{Size: subSize, Color: secondary})
	}
	divX := rightEdge - max(rTitleW, rSubW) - float32(pad)*0.55
	if divX > float32(pad)+float32(pw)*0.45 {
		fillRect(canvas, float64(divX), float64(barTop)+float64(footerH)*0.26, float64(divX+1.5), float64(barTop)+float64(footerH)*0.74, divider)
	}
	return canvas, nil
}

// ExportExifFrame renders an EXIF camera spec frame around inputPath and writes outputPath.
func ExportExifFrame(inputPath, outputPath string, dark bool) Result {
	return ExportExifFrameContext(context.Background(), inputPath, outputPath, dark)
}

// ExportExifFrameContext is ExportExifFrame with cooperative cancellation.
func ExportExifFrameContext(ctx context.Context, inputPath, outputPath string, dark bool) Result {
	if ctx == nil {
		ctx = context.Background()
	}
	if contextDone(ctx) {
		return cancelResult()
	}
	if strings.TrimSpace(inputPath) == "" || strings.TrimSpace(outputPath) == "" {
		return Fail("BAD_INPUT", "缺少输入或输出路径")
	}
	rep, _ := InspectMetadata(inputPath)
	if contextDone(ctx) {
		return cancelResult()
	}
	opened, err := codec.OpenSRGBContext(ctx, inputPath)
	if err != nil {
		if contextDone(ctx) {
			return cancelResult()
		}
		return Fail("READ_FAILED", err.Error())
	}
	if contextDone(ctx) {
		return cancelResult()
	}
	framed, err := RenderExifFrame(opened.Image, rep, dark)
	if err != nil {
		return Fail("OUTPUT_TOO_LARGE", err.Error())
	}
	if contextDone(ctx) {
		return cancelResult()
	}
	if err := codec.SaveContext(ctx, framed, outputPath, codec.SaveOptions{Quality: 95, SRGB: true}); err != nil {
		if contextDone(ctx) {
			return cancelResult()
		}
		return Fail("WRITE_FAILED", err.Error())
	}
	res := withSizes(OK(), inputPath, outputPath)
	res.OutputPath = outputPath
	res.Width, res.Height = framed.Bounds().Dx(), framed.Bounds().Dy()
	res.Message = "已生成 EXIF 摄影边框"
	return res
}

func nonEmptyStrings(vals ...string) []string {
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			out = append(out, s)
		}
	}
	return out
}
