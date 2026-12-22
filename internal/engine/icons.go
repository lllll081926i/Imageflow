package engine

// icons.go builds an application icon set from one square source.
//
// The ladder and the three extra files follow what a desktop or web project
// actually consumes: a PNG per size, one multi-resolution .ico, a small
// favicon.ico, and an SVG that wraps a PNG so a browser tab and a packaging
// script can share one source.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/disintegration/imaging"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/output"
)

// IconLadder is every PNG size an icon bundle carries.
var IconLadder = []int{16, 24, 32, 48, 64, 96, 128, 144, 152, 167, 180, 192, 256, 384, 512, 1024}

// IconICOSizes are the entries of the multi-resolution icon.ico; FaviconSizes
// those of favicon.ico. A Windows shortcut and a browser tab want different
// ladders.
var (
	IconICOSizes = []int{16, 24, 32, 48, 64, 128, 256}
	FaviconSizes = []int{16, 32, 48}
)

// iconMaxPixels caps the source, matching the rest of the app's input budget.
const iconMaxPixels = 20_000_000

// IconRequest is the icon tool payload.
type IconRequest struct {
	InputPath string `json:"input_path"`
	OutputDir string `json:"output_dir"`
	// Background fills the margin left when the source is not square. Empty
	// keeps it transparent, which is what a dock icon wants.
	Background   string          `json:"background"`
	Padding      int             `json:"padding"`
	Radius       int             `json:"radius"`
	Sizes        []int           `json:"sizes"`
	WithICO      bool            `json:"with_ico"`
	WithFavicon  bool            `json:"with_favicon"`
	WithSVG      bool            `json:"with_svg"`
	WithICNS     bool            `json:"with_icns,omitempty"`
	WithManifest bool            `json:"with_manifest,omitempty"`
	FitMode      string          `json:"fit_mode,omitempty"` // "cover" (default) or "contain"
	AppName      string          `json:"app_name,omitempty"`
	Context      context.Context `json:"-"`
}

// RenderIconPreview renders the prepared square icon for live UI preview.
func RenderIconPreview(src image.Image, req IconRequest) (image.Image, error) {
	if src == nil {
		return nil, fmt.Errorf("缺少源图片")
	}
	return iconSquare(src, req)
}

// BuildIconSet writes every requested file into OutputDir.
func BuildIconSet(req IconRequest) Result {
	ctx := req.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if contextDone(ctx) {
		return cancelResult()
	}
	if strings.TrimSpace(req.InputPath) == "" || strings.TrimSpace(req.OutputDir) == "" {
		return Fail("BAD_INPUT", "缺少输入路径或输出目录")
	}
	opened, err := codec.OpenSRGBContext(ctx, req.InputPath)
	if err != nil {
		if contextDone(ctx) {
			return cancelResult()
		}
		return Fail("READ_FAILED", err.Error())
	}
	if contextDone(ctx) {
		return cancelResult()
	}
	b := opened.Image.Bounds()
	if b.Dx()*b.Dy() > iconMaxPixels {
		return Fail("ICON_TOO_LARGE", "源图像素超过 2000 万")
	}
	sizes := req.Sizes
	if len(sizes) == 0 {
		sizes = IconLadder
	}
	sizes = clampIconSizes(sizes)
	if len(sizes) == 0 {
		return Fail("BAD_INPUT", "没有可用的图标尺寸")
	}
	if err := os.MkdirAll(req.OutputDir, 0o755); err != nil {
		return Fail("WRITE_FAILED", err.Error())
	}

	// One prepared square serves every size: padding and rounding belong to the
	// canvas, not to each resize, so the small entries stay crisp.
	square, err := iconSquare(opened.Image, req)
	if err != nil {
		return Fail("ICON_RENDER_FAILED", err.Error())
	}

	// Build distinct sizes progressively descending (1024->512->256...) and share with ICOs.
	needSizes := map[int]bool{}
	for _, s := range sizes {
		needSizes[s] = true
	}
	if req.WithICO {
		for _, s := range IconICOSizes {
			needSizes[s] = true
		}
	}
	if req.WithFavicon {
		for _, s := range FaviconSizes {
			needSizes[s] = true
		}
	}
	if req.WithICNS {
		for _, s := range []int{16, 32, 64, 128, 256, 512, 1024} {
			needSizes[s] = true
		}
	}
	allNeed := make([]int, 0, len(needSizes))
	for s := range needSizes {
		if s >= 8 && s <= 1024 {
			allNeed = append(allNeed, s)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(allNeed)))
	resized := make(map[int]image.Image, len(allNeed))
	prev := square
	for _, s := range allNeed {
		if prev.Bounds().Dx() == s {
			resized[s] = prev
			continue
		}
		img := imaging.Resize(prev, s, s, imaging.Lanczos)
		resized[s] = img
		// Step down progressively when hitting power-of-two thresholds for crisper, faster minification.
		if s == 512 || s == 256 || s == 128 || s == 64 || s == 32 {
			prev = img
		}
	}

	written := make([]string, len(sizes))
	for _, size := range sizes {
		if err := output.CheckSize(size, size); err != nil {
			return Fail("OUTPUT_TOO_LARGE", err.Error())
		}
	}
	workers := min(len(sizes), runtime.GOMAXPROCS(0))
	var (
		mu       sync.Mutex
		firstErr error
		nextIdx  int
		wg       sync.WaitGroup
	)
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				if firstErr != nil || nextIdx >= len(sizes) {
					mu.Unlock()
					return
				}
				if contextDone(ctx) {
					mu.Unlock()
					return
				}
				idx := nextIdx
				nextIdx++
				mu.Unlock()
				size := sizes[idx]
				target := filepath.Join(req.OutputDir, fmt.Sprintf("icon-%dx%d.png", size, size))
				if err := codec.SaveContext(ctx, resized[size], target, codec.SaveOptions{SRGB: true}); err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
					return
				}
				written[idx] = target
			}
		}()
	}
	wg.Wait()
	if contextDone(ctx) {
		return cancelResult()
	}
	if firstErr != nil {
		return Fail("WRITE_FAILED", firstErr.Error())
	}
	entriesFor := func(want []int) []image.Image {
		out := make([]image.Image, 0, len(want))
		for _, s := range want {
			if img, ok := resized[s]; ok {
				out = append(out, img)
			}
		}
		return out
	}
	if req.WithICO {
		target := filepath.Join(req.OutputDir, "icon.ico")
		if err := codec.SaveICO(entriesFor(IconICOSizes), target); err != nil {
			return Fail("WRITE_FAILED", err.Error())
		}
		written = append(written, target)
	}
	if req.WithFavicon {
		target := filepath.Join(req.OutputDir, "favicon.ico")
		if err := codec.SaveICO(entriesFor(FaviconSizes), target); err != nil {
			return Fail("WRITE_FAILED", err.Error())
		}
		written = append(written, target)
	}
	if req.WithSVG {
		target := filepath.Join(req.OutputDir, "icon.svg")
		if err := writeIconSVG(square, target); err != nil {
			return Fail("WRITE_FAILED", err.Error())
		}
		written = append(written, target)
	}
	if req.WithICNS {
		target := filepath.Join(req.OutputDir, "icon.icns")
		if err := writeIconICNS(resized, target); err != nil {
			return Fail("WRITE_FAILED", err.Error())
		}
		written = append(written, target)
	}
	if req.WithManifest {
		target := filepath.Join(req.OutputDir, "site.webmanifest")
		appName := strings.TrimSpace(req.AppName)
		if appName == "" {
			appName = "App"
		}
		type manifestIcon struct {
			Src   string `json:"src"`
			Sizes string `json:"sizes"`
			Type  string `json:"type"`
		}
		icons := make([]manifestIcon, 0, len(sizes))
		for _, sz := range sizes {
			icons = append(icons, manifestIcon{
				Src:   fmt.Sprintf("icon-%dx%d.png", sz, sz),
				Sizes: fmt.Sprintf("%dx%d", sz, sz),
				Type:  "image/png",
			})
		}
		doc := struct {
			Name      string         `json:"name"`
			ShortName string         `json:"short_name"`
			Icons     []manifestIcon `json:"icons"`
			Display   string         `json:"display"`
		}{
			Name:      appName,
			ShortName: appName,
			Icons:     icons,
			Display:   "standalone",
		}
		payload, merr := json.MarshalIndent(doc, "", "  ")
		if merr != nil {
			return Fail("WRITE_FAILED", merr.Error())
		}
		if err := writeBytes(target, payload); err != nil {
			return Fail("WRITE_FAILED", err.Error())
		}
		written = append(written, target)
	}

	out := OK()
	out.OutputDir = req.OutputDir
	out.Outputs = written
	out.Count = len(written)
	out.Width = square.Bounds().Dx()
	out.Height = square.Bounds().Dy()
	return out
}

// writeIconICNS writes a pure-Go macOS .icns container using PNG-backed icon types
// (icp4 16, icp5 32, icp6 64, ic07 128, ic08 256, ic09 512, ic10 1024).
func writeIconICNS(resized map[int]image.Image, target string) error {
	types := []struct {
		size   int
		fourCC string
	}{
		{16, "icp4"}, {32, "icp5"}, {64, "icp6"},
		{128, "ic07"}, {256, "ic08"}, {512, "ic09"}, {1024, "ic10"},
	}
	var body bytes.Buffer
	for _, entry := range types {
		img, ok := resized[entry.size]
		if !ok || img == nil {
			continue
		}
		var pngBuf bytes.Buffer
		if err := png.Encode(&pngBuf, img); err != nil {
			return err
		}
		chunkLen := uint32(8 + pngBuf.Len())
		body.WriteString(entry.fourCC)
		_ = binary.Write(&body, binary.BigEndian, chunkLen)
		body.Write(pngBuf.Bytes())
	}
	var out bytes.Buffer
	out.WriteString("icns")
	_ = binary.Write(&out, binary.BigEndian, uint32(8+body.Len()))
	out.Write(body.Bytes())
	return writeBytes(target, out.Bytes())
}

// clampIconSizes keeps only sizes an icon can be, deduplicated and ascending.
func clampIconSizes(in []int) []int {
	seen := map[int]bool{}
	out := make([]int, 0, len(in))
	for _, size := range in {
		if size < 8 || size > 1024 || seen[size] {
			continue
		}
		seen[size] = true
		out = append(out, size)
	}
	sort.Ints(out)
	return out
}

// iconEntries renders the square at each size of an .ico ladder.
func iconEntries(square image.Image, sizes []int) []image.Image {
	out := make([]image.Image, 0, len(sizes))
	for _, size := range sizes {
		if size < 8 || size > 256 {
			continue
		}
		out = append(out, imaging.Resize(square, size, size, imaging.Lanczos))
	}
	return out
}

// iconSquare crops the source to its centre square, then applies the requested
// padding and corner radius.
func iconSquare(src image.Image, req IconRequest) (image.Image, error) {
	b := src.Bounds()
	var square image.Image
	var side int
	if strings.EqualFold(strings.TrimSpace(req.FitMode), "contain") && b.Dx() != b.Dy() {
		side = max(b.Dx(), b.Dy())
		contained := image.NewNRGBA(image.Rect(0, 0, side, side))
		ox := (side - b.Dx()) / 2
		oy := (side - b.Dy()) / 2
		draw.Draw(contained, image.Rect(ox, oy, ox+b.Dx(), oy+b.Dy()), src, b.Min, draw.Src)
		square = contained
	} else {
		side = min(b.Dx(), b.Dy())
		x0 := b.Min.X + (b.Dx()-side)/2
		y0 := b.Min.Y + (b.Dy()-side)/2
		square = imaging.Crop(src, image.Rect(x0, y0, x0+side, y0+side))
	}

	padding := clampInt(req.Padding, 0, 40)
	radius := clampInt(req.Radius, 0, 50)
	if padding == 0 && radius == 0 && strings.TrimSpace(req.Background) == "" {
		return square, nil
	}

	inner := square
	if padding > 0 {
		innerSide := side * (100 - padding*2) / 100
		if innerSide < 1 {
			return nil, fmt.Errorf("内边距过大")
		}
		inner = imaging.Resize(square, innerSide, innerSide, imaging.Lanczos)
	}
	canvas := image.NewNRGBA(image.Rect(0, 0, side, side))
	if strings.TrimSpace(req.Background) != "" {
		fill := hexToColor(req.Background, 255)
		draw.Draw(canvas, canvas.Bounds(), &image.Uniform{fill}, image.Point{}, draw.Src)
	}
	offset := (side - inner.Bounds().Dx()) / 2
	innerNRGBA := cloneNRGBA(inner)
	if radius > 0 {
		r := float64(innerNRGBA.Bounds().Dx()) * float64(radius) / 100
		maskRoundedCorners(innerNRGBA, r, color.NRGBA{})
	}
	draw.Draw(canvas, image.Rect(offset, offset, offset+innerNRGBA.Bounds().Dx(), offset+innerNRGBA.Bounds().Dy()), innerNRGBA, innerNRGBA.Bounds().Min, draw.Over)
	return canvas, nil
}

// writeIconSVG wraps the square in an SVG with the PNG embedded, which is what a
// browser tab and a packaging script can both consume.
func writeIconSVG(square image.Image, target string) error {
	data, err := codec.EncodeBytes(square, "png", codec.SaveOptions{SRGB: true})
	if err != nil {
		return err
	}
	b := square.Bounds()
	doc := fmt.Sprintf(
		`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" `+
			`width="%d" height="%d" viewBox="0 0 %d %d">`+
			`<image width="%d" height="%d" xlink:href="data:image/png;base64,%s"/></svg>`,
		b.Dx(), b.Dy(), b.Dx(), b.Dy(), b.Dx(), b.Dy(), base64.StdEncoding.EncodeToString(data))
	return output.Commit(target, func(f *os.File) error {
		_, werr := f.Write([]byte(doc))
		return werr
	})
}
