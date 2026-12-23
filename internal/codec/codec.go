package codec

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/disintegration/imaging"
	"github.com/gen2brain/avif"
	"github.com/gen2brain/heic"
	"github.com/gen2brain/jpegli"
	"github.com/gen2brain/webp"
	"github.com/rwcarlsen/goexif/exif"
	"github.com/sergeymakinen/go-ico"
	"golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/tiff"

	"github.com/lllll081926i/imageflow-go/internal/colorprofile"
	"github.com/lllll081926i/imageflow-go/internal/output"
	"github.com/lllll081926i/imageflow-go/internal/pngopt"
	"github.com/lllll081926i/imageflow-go/internal/svg"
)

var ErrUnsupported = errors.New("不支持的图像格式")

var OutputFormats = []string{"jpg", "png", "webp", "avif", "tiff", "bmp", "ico"}

var QualityFormats = map[string]bool{"jpg": true, "jpeg": true, "webp": true, "avif": true}

func init() {
	image.RegisterFormat("webp", "RIFF????WEBPVP8", func(r io.Reader) (image.Image, error) { return webp.Decode(r) }, func(r io.Reader) (image.Config, error) { return webp.DecodeConfig(r) })
	image.RegisterFormat("avif", "\x00\x00\x00 ftypavif", func(r io.Reader) (image.Image, error) { return avif.Decode(r) }, func(r io.Reader) (image.Config, error) { return avif.DecodeConfig(r) })
	image.RegisterFormat("heic", "\x00\x00\x00 ftypheic", func(r io.Reader) (image.Image, error) { return heic.Decode(r) }, func(r io.Reader) (image.Config, error) { return heic.DecodeConfig(r) })
}

func IsSVG(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".svg")
}

type OpenResult struct {
	Image      image.Image
	Format     string
	Width      int
	Height     int
	Normalized bool
}

func Open(path string) (*OpenResult, error) {
	return openImageContext(context.Background(), path, false, 0)
}

// OpenContext decodes an image and stops reading as soon as ctx is canceled.
func OpenContext(ctx context.Context, path string) (*OpenResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	return openImageContext(ctx, path, false, 0)
}

func OpenSRGB(path string) (*OpenResult, error) {
	return openImageContext(context.Background(), path, true, 0)
}

// OpenSRGBContext is OpenSRGB with cooperative cancellation.
func OpenSRGBContext(ctx context.Context, path string) (*OpenResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	return openImageContext(ctx, path, true, 0)
}

// OpenThumbnail decodes path, orients it, downscales to maxEdge before running
// color profile conversion, and returns an sRGB thumbnail.
func OpenThumbnail(path string, maxEdge int) (image.Image, error) {
	return OpenThumbnailContext(context.Background(), path, maxEdge)
}

// OpenThumbnailContext is OpenThumbnail with cooperative cancellation.
func OpenThumbnailContext(ctx context.Context, path string, maxEdge int) (image.Image, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	res, err := openImageContext(ctx, path, true, maxEdge)
	if err != nil {
		return nil, err
	}
	return res.Image, nil
}

// ctxReader checks ctx before every Read so a slow decoder can be interrupted.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func openImageContext(ctx context.Context, path string, forceSRGB bool, maxThumbEdge int) (*OpenResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if IsSVG(path) {
		img, err := svg.Render(path, 0, 0)
		if err != nil {
			return nil, err
		}
		if maxThumbEdge > 0 {
			img = imaging.Fit(img, maxThumbEdge, maxThumbEdge, imaging.Linear)
		}
		return &OpenResult{Image: img, Format: "SVG", Width: img.Bounds().Dx(), Height: img.Bounds().Dy()}, ctx.Err()
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > MaxSourceBytes {
		return nil, fmt.Errorf("图片源文件超过 %d MiB 限制", MaxSourceBytes>>20)
	}
	cfg, err := decodeConfig(f, path)
	if err != nil {
		return nil, err
	}
	if err := output.CheckSize(cfg.Width, cfg.Height); err != nil {
		return nil, err
	}
	ext := strings.ToLower(filepath.Ext(path))
	m, err := readMetadataFile(f, info.Size(), ext)
	if err != nil {
		return nil, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}

	format := formatName(path, "")
	decoded := ctxReader{ctx: ctx, r: f}
	var img image.Image
	switch strings.TrimPrefix(ext, ".") {
	case "jpg", "jpeg":
		img, err = jpeg.Decode(decoded)
	case "png", "apng":
		img, err = png.Decode(decoded)
	case "gif":
		img, err = gif.Decode(decoded)
	case "bmp":
		img, err = bmp.Decode(decoded)
	case "tif", "tiff":
		img, err = tiff.Decode(decoded)
	case "webp":
		img, err = webp.Decode(decoded, webp.Options{AutoRotate: true})
	case "avif":
		img, err = avif.Decode(decoded, avif.Options{AutoRotate: true})
	case "heic", "heif":
		img, err = heic.Decode(decoded)
	case "ico":
		img, err = ico.Decode(decoded)
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnsupported, format)
	}
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return nil, cerr
		}
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	orient := 1
	if format == "JPEG" || format == "PNG" || format == "APNG" {
		orient = orientationFrom(ext, f, m)
	}
	if maxThumbEdge > 0 {
		if orient >= 2 && orient <= 8 {
			img = applyOrientationCode(orient, img)
		}
		img = imaging.Fit(img, maxThumbEdge, maxThumbEdge, imaging.Linear)
	}

	normalized, err := normalizesSource(m)
	if err != nil {
		return nil, err
	}
	if normalized {
		if len(m.icc) > 0 {
			img, err = colorprofile.ToSRGB(img, m.icc)
		} else {
			encoding, encErr := workingEncoding(m)
			if encErr != nil {
				return nil, encErr
			}
			img, err = colorprofile.DecodeEncoding(img, *encoding)
		}
		if err != nil {
			return nil, err
		}
	} else if forceSRGB {
		if len(m.icc) > 0 {
			img, err = colorprofile.ToSRGB(img, m.icc)
			if err != nil {
				return nil, fmt.Errorf("%s：%w", path, err)
			}
		}
		normalized = true
	}

	if maxThumbEdge <= 0 && orient >= 2 && orient <= 8 {
		img = applyOrientationCode(orient, img)
	}
	b := img.Bounds()
	return &OpenResult{Image: img, Format: format, Width: b.Dx(), Height: b.Dy(), Normalized: normalized}, nil
}

// IsPlainSRGB reports whether path is an Orientation-1 PNG/JPEG/WebP without
// ICC, CICP, NCLX, gamma, or chromaticity tags that would alter pixel interpretation.
func IsPlainSRGB(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp":
	default:
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() > MaxSourceBytes {
		return false
	}
	m, err := readMetadataFile(f, info.Size(), ext)
	if err != nil {
		return false
	}
	if len(m.icc) > 0 || len(m.nclx) > 0 || len(m.cicp) > 0 || len(m.gamma) > 0 || len(m.chromaticities) > 0 {
		return false
	}
	if ext == ".webp" {
		return true
	}
	return orientationFrom(ext, f, m) <= 1
}

func Probe(path string) (width, height int, format string, err error) {
	if IsSVG(path) {
		size, serr := svg.SizeOf(path)
		if serr != nil {
			return 0, 0, "SVG", serr
		}
		return size.W, size.H, "SVG", nil
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, 0, "", err
	}
	if info.Size() > MaxSourceBytes {
		return 0, 0, "", fmt.Errorf("图片源文件超过 %d MiB 限制", MaxSourceBytes>>20)
	}
	cfg, err := decodeConfig(f, path)
	if err != nil {
		return 0, 0, "", err
	}
	if err := output.CheckSize(cfg.Width, cfg.Height); err != nil {
		return 0, 0, "", err
	}
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".apng" || ext == ".webp" {
		if _, seekErr := f.Seek(0, io.SeekStart); seekErr == nil {
			var o int
			if ext == ".jpg" || ext == ".jpeg" {
				o = orientationFrom(ext, f, imageMetadata{})
			} else if m, merr := readMetadataFile(f, info.Size(), ext); merr == nil {
				o = orientationFrom(ext, f, m)
			}
			if o >= 5 && o <= 8 {
				cfg.Width, cfg.Height = cfg.Height, cfg.Width
			}
		}
	}
	return cfg.Width, cfg.Height, formatName(path, ""), nil
}

func formatName(path, decoded string) string {
	switch strings.ToLower(strings.TrimPrefix(filepath.Ext(path), ".")) {
	case "jpg", "jpeg":
		return "JPEG"
	case "png":
		return "PNG"
	case "apng":
		return "APNG"
	case "gif":
		return "GIF"
	case "bmp":
		return "BMP"
	case "tif", "tiff":
		return "TIFF"
	case "webp":
		return "WEBP"
	case "avif":
		return "AVIF"
	case "heic", "heif":
		return "HEIF"
	case "ico":
		return "ICO"
	case "svg":
		return "SVG"
	}
	return strings.ToUpper(decoded)
}

func orientationFrom(ext string, f *os.File, m imageMetadata) int {
	var r io.Reader
	if ext == ".png" || ext == ".apng" || ext == ".webp" {
		if len(m.exif) == 0 {
			return 1
		}
		r = bytes.NewReader(m.exif)
	} else {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return 1
		}
		r = f
	}
	meta, err := exif.Decode(r)
	if err != nil {
		return 1
	}
	tag, err := meta.Get(exif.Orientation)
	if err != nil {
		return 1
	}
	value, err := tag.Int(0)
	if err != nil {
		return 1
	}
	return value
}

func applyOrientationCode(o int, img image.Image) image.Image {
	if o >= 2 && o <= 8 && highDepth(img) {
		return orientHighDepth(img, o)
	}
	switch o {
	case 2:
		return imaging.FlipH(img)
	case 3:
		return imaging.Rotate180(img)
	case 4:
		return imaging.FlipV(img)
	case 5:
		return imaging.Transpose(img)
	case 6:
		return imaging.Rotate270(img)
	case 7:
		return imaging.Transverse(img)
	case 8:
		return imaging.Rotate90(img)
	}
	return img
}

type SaveOptions struct {
	Quality        int
	IcoSizes       []int
	Lossless       bool
	StripMeta      bool
	SRGB           bool
	KeepMetadata   bool
	MetadataSource string
}

func Save(img image.Image, path string, opts SaveOptions) error {
	return SaveContext(context.Background(), img, path, opts)
}

func SaveContext(ctx context.Context, img image.Image, path string, opts SaveOptions) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	if ext == "" {
		return fmt.Errorf("%w: 缺少输出扩展名", ErrUnsupported)
	}
	if opts.MetadataSource != "" || opts.SRGB {
		data, err := EncodeBytes(img, ext, opts)
		if err != nil {
			return err
		}
		return output.Commit(path, func(f *os.File) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if _, err := f.Write(data); err != nil {
				return err
			}
			return ctx.Err()
		})
	}
	return output.Commit(path, func(f *os.File) error {
		if err := encode(f, img, ext, opts); err != nil {
			return err
		}
		return ctx.Err()
	})
}

func WriteAtomic(target string, write func(*os.File) error) error {
	return output.Atomic(target, write)
}

func SaveICO(images []image.Image, target string) error {
	if len(images) == 0 {
		return fmt.Errorf("没有可写入的图标")
	}
	for _, img := range images {
		if img == nil {
			return fmt.Errorf("图标为空")
		}
		b := img.Bounds()
		if b.Dx() > 256 || b.Dy() > 256 {
			return fmt.Errorf("ICO 条目不能超过 256×256")
		}
	}
	return output.Commit(target, func(f *os.File) error {
		return ico.EncodeAll(f, images)
	})
}

func CompressBytes(img image.Image, format string, quality int, lossless bool) ([]byte, error) {
	var buf bytes.Buffer
	switch format {
	case "webp":
		err := webp.Encode(&buf, img, webp.Options{Quality: quality, Lossless: lossless, Method: 6})
		return buf.Bytes(), err
	case "avif":
		err := avif.Encode(&buf, img, avif.Options{Quality: quality, QualityAlpha: 100, Speed: 4})
		return buf.Bytes(), err
	}
	data, err := EncodeBytes(img, format, SaveOptions{Quality: quality, Lossless: lossless})
	if err != nil || format != "png" {
		return data, err
	}
	return pngopt.Optimize(data)
}

func EncodeBytes(img image.Image, ext string, opts SaveOptions) ([]byte, error) {
	ext = strings.ToLower(strings.TrimPrefix(ext, "."))
	if (ext == "bmp" || ext == "ico" || ext == "gif") && opts.MetadataSource != "" && !opts.SRGB {
		m, err := readMetadata(opts.MetadataSource)
		if err != nil {
			return nil, err
		}
		if opts.KeepMetadata && !opts.StripMeta && len(m.exif)+len(m.xmp) > 0 {
			return nil, fmt.Errorf("%s 输出不能保留 EXIF / XMP，请关闭保留元数据", ext)
		}
		normalized, err := normalizesSource(m)
		if err != nil {
			return nil, err
		}
		if !normalized {
			img, err = colorprofile.ToSRGB(img, m.icc)
			if err != nil {
				return nil, err
			}
		}
		opts.SRGB = true
	}
	buf := &memWriter{}
	if err := encode(buf, img, ext, opts); err != nil {
		return nil, err
	}
	if opts.StripMeta {
		return buf.data, nil
	}
	if opts.SRGB {
		return srgbMetadata(buf.data, ext)
	}
	return PreserveMetadata(buf.data, ext, opts.MetadataSource, opts.KeepMetadata)
}

func encode(w writer, img image.Image, ext string, opts SaveOptions) error {
	quality := opts.Quality
	if quality <= 0 || quality > 100 {
		quality = 90
	}
	switch ext {
	case "jpg", "jpeg":
		o := &jpegli.EncodingOptions{
			Quality:              quality,
			ProgressiveLevel:     2,
			OptimizeCoding:       true,
			AdaptiveQuantization: true,
		}
		jpegli.Init()
		return jpegli.Encode(w, flatten(img), o)
	case "png":
		e := png.Encoder{CompressionLevel: png.DefaultCompression}
		return e.Encode(w, img)
	case "webp":
		if opts.Lossless {
			return webp.Encode(w, img, webp.Options{Lossless: true, Method: 4})
		}
		return webp.Encode(w, img, webp.Options{Quality: quality, Method: 4})
	case "avif":
		return avif.Encode(w, img, avif.Options{Quality: quality, QualityAlpha: quality, Speed: 8})
	case "bmp":
		return bmp.Encode(w, img)
	case "tif", "tiff":
		return tiff.Encode(w, img, &tiff.Options{Compression: tiff.Deflate, Predictor: true})
	case "gif":
		return gif.Encode(w, img, nil)
	case "ico":
		sizes := opts.IcoSizes
		if len(sizes) == 0 {
			sizes = []int{16, 32, 48, 256}
		}
		images := make([]image.Image, 0, len(sizes))
		for _, s := range sizes {
			if s < 1 || s > 256 {
				continue
			}
			images = append(images, imaging.Fill(img, s, s, imaging.Center, imaging.Lanczos))
		}
		if len(images) == 0 {
			return fmt.Errorf("%w: ICO 尺寸需在 1–256 之间", ErrUnsupported)
		}
		return ico.EncodeAll(w, images)
	}
	return fmt.Errorf("%w: %s", ErrUnsupported, ext)
}

func parallelRowsCodec(h, total int, fn func(y0, y1 int)) {
	workers := runtime.GOMAXPROCS(0)
	if workers <= 1 || total < 65536 || h < 8 {
		fn(0, h)
		return
	}
	if workers > h {
		workers = h
	}
	var wg sync.WaitGroup
	wg.Add(workers)
	for worker := range workers {
		y0 := worker * h / workers
		y1 := (worker + 1) * h / workers
		go func() {
			defer wg.Done()
			fn(y0, y1)
		}()
	}
	wg.Wait()
}

func flatten(img image.Image) image.Image {
	if o, ok := img.(interface{ Opaque() bool }); ok && o.Opaque() {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(b)
	switch s := img.(type) {
	case *image.NRGBA:
		parallelRowsCodec(h, w*h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				so := s.PixOffset(b.Min.X, b.Min.Y+y)
				do := dst.PixOffset(b.Min.X, b.Min.Y+y)
				for x := 0; x < w; x++ {
					si, di := so+x*4, do+x*4
					a := uint32(s.Pix[si+3])
					switch a {
					case 255:
						dst.Pix[di+0], dst.Pix[di+1], dst.Pix[di+2], dst.Pix[di+3] = s.Pix[si+0], s.Pix[si+1], s.Pix[si+2], 255
					case 0:
						dst.Pix[di+0], dst.Pix[di+1], dst.Pix[di+2], dst.Pix[di+3] = 255, 255, 255, 255
					default:
						inv := (255 - a) * 255
						dst.Pix[di+0] = uint8((uint32(s.Pix[si+0])*a + inv + 127) / 255)
						dst.Pix[di+1] = uint8((uint32(s.Pix[si+1])*a + inv + 127) / 255)
						dst.Pix[di+2] = uint8((uint32(s.Pix[si+2])*a + inv + 127) / 255)
						dst.Pix[di+3] = 255
					}
				}
			}
		})
	case *image.RGBA:
		parallelRowsCodec(h, w*h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				so := s.PixOffset(b.Min.X, b.Min.Y+y)
				do := dst.PixOffset(b.Min.X, b.Min.Y+y)
				for x := 0; x < w; x++ {
					si, di := so+x*4, do+x*4
					a := s.Pix[si+3]
					inv := 255 - a
					dst.Pix[di+0] = uint8(min(255, int(s.Pix[si+0])+int(inv)))
					dst.Pix[di+1] = uint8(min(255, int(s.Pix[si+1])+int(inv)))
					dst.Pix[di+2] = uint8(min(255, int(s.Pix[si+2])+int(inv)))
					dst.Pix[di+3] = 255
				}
			}
		})
	default:
		for y := 0; y < h; y++ {
			do := dst.PixOffset(b.Min.X, b.Min.Y+y)
			for x := 0; x < w; x++ {
				c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
				di := do + x*4
				a := uint32(c.A)
				inv := (255 - a) * 255
				dst.Pix[di+0] = uint8((uint32(c.R)*a + inv + 127) / 255)
				dst.Pix[di+1] = uint8((uint32(c.G)*a + inv + 127) / 255)
				dst.Pix[di+2] = uint8((uint32(c.B)*a + inv + 127) / 255)
				dst.Pix[di+3] = 255
			}
		}
	}
	return dst
}

func highDepth(img image.Image) bool {
	switch img.(type) {
	case *image.NRGBA64, *image.RGBA64, *image.Gray16:
		return true
	}
	return false
}

func ResizePixels(img image.Image, w, h int) image.Image {
	if !highDepth(img) {
		return imaging.Resize(img, w, h, imaging.Lanczos)
	}
	b := img.Bounds()
	if w <= 0 {
		w = max(1, int(float64(b.Dx())*float64(h)/float64(b.Dy())+.5))
	}
	if h <= 0 {
		h = max(1, int(float64(b.Dy())*float64(w)/float64(b.Dx())+.5))
	}
	dst := image.NewNRGBA64(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
	return dst
}

func orientHighDepth(img image.Image, orientation int) image.Image {
	b := img.Bounds()
	bw, bh := b.Dx(), b.Dy()
	w, h := bw, bh
	if orientation >= 5 {
		w, h = bh, bw
	}
	dst := image.NewNRGBA64(image.Rect(0, 0, w, h))
	src64, isNRGBA64 := img.(*image.NRGBA64)
	parallelRowsCodec(h, w*h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			for x := 0; x < w; x++ {
				sx, sy := x, y
				switch orientation {
				case 2:
					sx = bw - 1 - x
				case 3:
					sx, sy = bw-1-x, bh-1-y
				case 4:
					sy = bh - 1 - y
				case 5:
					sx, sy = y, x
				case 6:
					sx, sy = y, bh-1-x
				case 7:
					sx, sy = bw-1-y, bh-1-x
				case 8:
					sx, sy = bw-1-y, x
				}
				if isNRGBA64 {
					so := src64.PixOffset(b.Min.X+sx, b.Min.Y+sy)
					do := y*dst.Stride + x*8
					copy(dst.Pix[do:do+8], src64.Pix[so:so+8])
				} else {
					dst.Set(x, y, img.At(b.Min.X+sx, b.Min.Y+sy))
				}
			}
		}
	})
	return dst
}

type writer interface {
	Write(p []byte) (int, error)
}

type memWriter struct{ data []byte }

func (m *memWriter) Write(p []byte) (int, error) {
	m.data = append(m.data, p...)
	return len(p), nil
}

// DecodeEncoded 解码当前进程编码的静态预览数据。
func DecodeEncoded(data []byte, format string) (image.Image, error) {
	r := bytes.NewReader(data)
	switch format {
	case "webp":
		return webp.Decode(r)
	case "avif":
		return avif.Decode(r)
	case "jpg", "jpeg":
		return jpeg.Decode(r)
	case "png":
		return png.Decode(r)
	}
	return nil, ErrUnsupported
}
