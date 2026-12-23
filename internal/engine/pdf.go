package engine

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	pdfmodel "github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"github.com/signintech/gopdf"

	"github.com/lllll081926i/imageflow-go/internal/codec"
	"github.com/lllll081926i/imageflow-go/internal/colorprofile"
	"github.com/lllll081926i/imageflow-go/internal/output"
)

// PDFRequest is the PDF tool payload.
type PDFRequest struct {
	ImagePaths []string `json:"images"`
	OutputPath string   `json:"output_path"`
	Layout     string   `json:"layout"`
	CustomRows int      `json:"custom_rows"`
	CustomCols int      `json:"custom_cols"`
	PageSize   string   `json:"page_size"`
	Margin     float64  `json:"margin"`
	Title      string   `json:"title"`
	Author     string   `json:"author"`
	// Landscape turns the paper sideways. It is the opt-in field rather than a
	// Portrait one so a zero-value request means portrait, which is the default
	// the original tool documents.
	Landscape   bool   `json:"landscape"`
	FitMode     string `json:"fit_mode"`
	UserPasswd  string `json:"user_password"`
	Quality     int    `json:"quality"`
	PageNumbers bool   `json:"page_numbers,omitempty"`
}

// ExtractPDFImages losslessly extracts all embedded images from a PDF file using pure-Go pdfcpu.
func ExtractPDFImages(pdfPath, outputDir string) Result {
	return ExtractPDFImagesContext(context.Background(), pdfPath, outputDir)
}

// ExtractPDFImagesContext extracts embedded images with cancellation support and isolated staging
// so re-extracting into an existing folder always reports every extracted image accurately.
func ExtractPDFImagesContext(ctx context.Context, pdfPath, outputDir string) Result {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return Fail("CANCELLED", "已取消")
	}
	if strings.TrimSpace(pdfPath) == "" || strings.TrimSpace(outputDir) == "" {
		return Fail("PDF_BAD_REQUEST", "缺少 PDF 路径或输出目录")
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return Fail("WRITE_FAILED", err.Error())
	}
	stageDir, err := os.MkdirTemp(outputDir, ".pdf-extract-*")
	if err != nil {
		return Fail("WRITE_FAILED", err.Error())
	}
	defer os.RemoveAll(stageDir)

	conf := pdfmodel.NewDefaultConfiguration()
	conf.ValidationMode = pdfmodel.ValidationRelaxed
	if err := api.ExtractImagesFile(ctx, pdfPath, stageDir, nil, conf); err != nil {
		if ctx.Err() != nil {
			return Fail("CANCELLED", "已取消")
		}
		return Fail("PDF_EXTRACT_FAILED", err.Error())
	}
	entries, err := os.ReadDir(stageDir)
	if err != nil {
		return Fail("READ_FAILED", err.Error())
	}
	var outputs []string
	for _, e := range entries {
		if ctx.Err() != nil {
			return Fail("CANCELLED", "已取消")
		}
		if e.IsDir() {
			continue
		}
		src := filepath.Join(stageDir, e.Name())
		dst := filepath.Join(outputDir, e.Name())
		if rerr := os.Rename(src, dst); rerr != nil {
			// Fallback copy when replacing an existing file on Windows.
			_ = os.Remove(dst)
			if rerr2 := os.Rename(src, dst); rerr2 != nil {
				return Fail("WRITE_FAILED", rerr2.Error())
			}
		}
		outputs = append(outputs, dst)
	}
	res := OK()
	res.OutputDir = outputDir
	res.Outputs = outputs
	res.Count = len(outputs)
	res.Message = fmt.Sprintf("已无损提取 %d 张图片", len(outputs))
	return res
}

type paperSize struct {
	w, h float64 // points
}

var paperSizes = map[string]paperSize{
	"A0":        {2383.94, 3370.39},
	"A1":        {1683.78, 2383.94},
	"A2":        {1190.55, 1683.78},
	"A3":        {841.89, 1190.55},
	"A4":        {595.28, 841.89},
	"A5":        {419.53, 595.28},
	"A6":        {297.64, 419.53},
	"Letter":    {612, 792},
	"Legal":     {612, 1008},
	"Tabloid":   {792, 1224},
	"Ledger":    {1224, 792},
	"B4":        {708.66, 1002.52},
	"B5":        {498.9, 708.66},
	"Executive": {521.86, 756},
	"Statement": {396, 612},
}

// GeneratePDF lays images out on pages and writes a PDF.
func GeneratePDF(req PDFRequest) Result {
	return GeneratePDFContext(context.Background(), req)
}

// GeneratePDFContext 在图片处理边界和输出提交前响应取消。
func GeneratePDFContext(ctx context.Context, req PDFRequest) Result {
	if ctx.Err() != nil {
		return Fail("CANCELLED", "已取消")
	}
	paths := cleanPaths(req.ImagePaths)
	if len(paths) == 0 {
		return Fail("PDF_NO_IMAGES", "没有输入图像")
	}
	if strings.TrimSpace(req.OutputPath) == "" {
		return Fail("PDF_BAD_REQUEST", "缺少输出路径")
	}
	layout := PDFPageLayout(req, 0, 0)
	page := paperSize{layout.Width, layout.Height}
	fitImagePage := layout.fitImage
	doc := &gopdf.GoPdf{}
	doc.Start(gopdf.Config{PageSize: gopdf.Rect{W: page.w, H: page.h}})
	// SetInfo replaces the whole info dictionary, so the two metadata fields must
	// be written in one call: a second SetInfo discarded the first, which silently
	// dropped the title whenever an author was also given.
	if req.Title != "" || req.Author != "" {
		doc.SetInfo(gopdf.PdfInfo{Title: req.Title, Author: req.Author})
	}

	perPage := layout.Rows * layout.Cols
	tmpDir, err := os.MkdirTemp("", "imageflow-pdf-*")
	if err != nil {
		return Fail("PDF_TEMP_FAILED", err.Error())
	}
	defer os.RemoveAll(tmpDir)

	quality := req.Quality
	if quality <= 0 {
		quality = 90
	}

	type encodedPage struct {
		tmp string
		w   int
		h   int
		res Result
	}
	encoded := make([]encodedPage, len(paths))
	workers := min(len(paths), min(4, max(1, runtime.GOMAXPROCS(0))))
	var (
		mu      sync.Mutex
		nextIdx int
		wg      sync.WaitGroup
	)
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				if ctx.Err() != nil || nextIdx >= len(paths) {
					mu.Unlock()
					return
				}
				i := nextIdx
				nextIdx++
				mu.Unlock()
				p := paths[i]
				// Lossless passthrough for upright standard sRGB JPEGs when quality >= 90.
				if quality >= 90 && isPassthroughJPEG(p) {
					if pw, ph, _, perr := codec.Probe(p); perr == nil && pw > 0 && ph > 0 {
						encoded[i] = encodedPage{tmp: p, w: pw, h: ph}
						continue
					}
				}
				opened, oerr := codec.OpenSRGB(p)
				if oerr != nil {
					encoded[i].res = Fail("READ_FAILED", fmt.Sprintf("%s: %v", filepath.Base(p), oerr))
					return
				}
				tmp := filepath.Join(tmpDir, fmt.Sprintf("p%04d.jpg", i))
				// codec.Save handles JPEG alpha flattening onto white internally; avoid redundant full-image copy.
				if err := codec.Save(opened.Image, tmp, codec.SaveOptions{Quality: quality}); err != nil {
					encoded[i].res = Fail("PDF_ENCODE_FAILED", err.Error())
					return
				}
				encoded[i] = encodedPage{tmp: tmp, w: opened.Width, h: opened.Height}
			}
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return Fail("CANCELLED", "已取消")
	}

	written := 0
	for i, ep := range encoded {
		if ep.res.Error != "" {
			return ep.res
		}
		if fitImagePage {
			layout = PDFPageLayout(req, ep.w, ep.h)
			doc.AddPageWithOption(gopdf.PageOption{PageSize: &gopdf.Rect{W: layout.Width, H: layout.Height}})
		} else if i%perPage == 0 {
			doc.AddPage()
		}
		box, draw := layout.Placement(i, ep.w, ep.h)
		if draw.W <= 0 || draw.H <= 0 {
			continue
		}
		boxX, boxY, boxW, boxH := box.X, box.Y, box.W, box.H
		dx, dy := draw.X, draw.Y
		rect := &gopdf.Rect{W: draw.W, H: draw.H}
		doc.SaveGraphicsState()
		doc.ClipPolygon([]gopdf.Point{
			{X: boxX, Y: boxY},
			{X: boxX + boxW, Y: boxY},
			{X: boxX + boxW, Y: boxY + boxH},
			{X: boxX, Y: boxY + boxH},
		})
		if err := doc.Image(ep.tmp, dx, dy, rect); err != nil {
			return Fail("PDF_DRAW_FAILED", err.Error())
		}
		doc.RestoreGraphicsState()
		written++
	}
	if written == 0 {
		return Fail("PDF_NO_PAGES", "没有可写入的图像")
	}
	target := ensureExtension(req.OutputPath, "pdf")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return Fail("WRITE_FAILED", err.Error())
	}
	plain := filepath.Join(tmpDir, "plain.pdf")
	if err := doc.WritePdf(plain); err != nil {
		return Fail("PDF_WRITE_FAILED", err.Error())
	}
	prepared := filepath.Join(tmpDir, "srgb.pdf")
	if err := tagPDFSRGB(plain, prepared); err != nil {
		return Fail("PDF_COLOR_FAILED", err.Error())
	}
	if ctx.Err() != nil {
		return Fail("CANCELLED", "已取消")
	}
	if err := output.Atomic(target, func(dst *os.File) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		src, err := os.Open(prepared)
		if err != nil {
			return err
		}
		defer src.Close()
		if req.UserPasswd == "" {
			_, err = dst.ReadFrom(src)
			if err != nil {
				return err
			}
			return ctx.Err()
		}
		conf := pdfmodel.NewDefaultConfiguration()
		conf.UserPW = req.UserPasswd
		conf.OwnerPW = req.UserPasswd + "-owner"
		conf.EncryptUsingAES = true
		conf.EncryptKeyLength = 256
		if err := api.Encrypt(ctx, src, dst, conf); err != nil {
			return err
		}
		return ctx.Err()
	}); err != nil {
		if ctx.Err() != nil {
			return Fail("CANCELLED", "已取消")
		}
		return Fail("PDF_WRITE_FAILED", err.Error())
	}
	out := OK()
	out.OutputPath = target
	out.Count = written
	if st, err := os.Stat(target); err == nil {
		out.OutputSize = st.Size()
	}
	return out
}

func gridFor(layout string, rows, cols int) (int, int) {
	switch strings.ToLower(strings.TrimSpace(layout)) {
	case "1", "single":
		return 1, 1
	case "2", "two":
		return 1, 2
	case "2x2", "four":
		return 2, 2
	case "3x3", "nine":
		return 3, 3
	case "4x4", "sixteen":
		return 4, 4
	case "custom":
		return clampInt(rows, 1, 10), clampInt(cols, 1, 10)
	}
	return 1, 1
}

// pdfMargin resolves the page margin. A negative value means "not set": the
// panel's number field offers 0 as a flush-to-edge layout, so treating 0 as
// unset silently replaced the user's choice with 36 — the same bug the
// watermark margin had. 0 is a real value. The margin is capped at a quarter of
// the page's short side so the usable area stays positive on every paper.
func pdfMargin(margin float64, page paperSize) float64 {
	if margin < 0 {
		margin = 36
	}
	if limit := math.Min(page.w, page.h) / 4; margin > limit {
		margin = limit
	}
	return margin
}

func imageIsOpaque(img image.Image) bool {
	if o, ok := img.(interface{ Opaque() bool }); ok {
		return o.Opaque()
	}
	return false
}

func tagPDFSRGB(source, target string) error {
	f, err := os.Open(source)
	if err != nil {
		return err
	}
	defer f.Close()
	conf := pdfmodel.NewDefaultConfiguration()
	conf.WriteObjectStream = false
	conf.WriteXRefStream = false
	c := context.Background()
	ctx, err := api.ReadAndValidate(c, f, conf)
	if err != nil {
		return err
	}
	profile, err := ctx.NewStreamDictForBuf(colorprofile.SRGB())
	if err != nil {
		return err
	}
	profile.InsertInt("N", 3)
	profile.InsertName("Alternate", "DeviceRGB")
	if err := profile.Encode(); err != nil {
		return err
	}
	ref, err := ctx.IndRefForNewObject(*profile)
	if err != nil {
		return err
	}
	count := 0
	for _, entry := range ctx.Table {
		sd, ok := entry.Object.(types.StreamDict)
		if !ok {
			continue
		}
		if subtype := sd.NameEntry("Subtype"); subtype == nil || *subtype != "Image" {
			continue
		}
		if space := sd.NameEntry("ColorSpace"); space == nil || *space != "DeviceRGB" {
			return fmt.Errorf("PDF 图像包含尚未归一化的色彩空间")
		}
		sd.Update("ColorSpace", types.Array{types.Name("ICCBased"), *ref})
		entry.Object = sd
		count++
	}
	if count == 0 {
		return fmt.Errorf("PDF 未找到可设置色彩配置的图像")
	}
	return api.WriteContextFile(c, ctx, target)
}

// isPassthroughJPEG reports whether path is an upright, 3-channel RGB JPEG without embedded ICC
// profile or non-1 EXIF orientation so gopdf can embed its raw bytes losslessly without re-encoding.
func isPassthroughJPEG(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".jpg" && ext != ".jpeg" {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 64*1024)
	n, _ := f.Read(buf)
	buf = buf[:n]
	if len(buf) < 4 || buf[0] != 0xFF || buf[1] != 0xD8 {
		return false
	}
	i := 2
	hasSOF := false
	for i+2 <= len(buf) {
		if buf[i] != 0xFF {
			return false
		}
		for i < len(buf) && buf[i] == 0xFF {
			i++
		}
		if i >= len(buf) {
			break
		}
		marker := buf[i]
		i++
		if marker == 0xDA || marker == 0xD9 {
			break
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if i+2 > len(buf) {
			return false
		}
		segLen := int(buf[i])<<8 | int(buf[i+1])
		if segLen < 2 || i+segLen > len(buf) {
			return false
		}
		payload := buf[i+2 : i+segLen]
		switch {
		case marker == 0xE2 && bytes.HasPrefix(payload, []byte("ICC_PROFILE\x00")):
			// Wide-gamut / non-sRGB ICC must go through OpenSRGB conversion.
			return false
		case marker == 0xE1 && bytes.HasPrefix(payload, []byte("Exif\x00\x00")):
			// Reject if EXIF orientation might rotate the image (check via InspectMetadata orientation).
			if rep, err := InspectMetadata(path); err == nil && rep.Orientation > 1 {
				return false
			}
		case marker == 0xC0 || marker == 0xC2: // SOF0 / SOF2
			if len(payload) >= 6 && payload[5] == 3 {
				hasSOF = true
			} else {
				return false // Grayscale (1) or CMYK (4) must normalize to DeviceRGB.
			}
		}
		i += segLen
	}
	return hasSOF
}

// RenderRichText draws structured blocks onto a canvas.
func RenderRichText(req RichTextRequest) Result {
	return RenderRichTextContext(context.Background(), req)
}

func RenderRichTextContext(ctx context.Context, req RichTextRequest) Result {
	if ctx.Err() != nil {
		return Fail("CANCELLED", "已取消")
	}
	if strings.TrimSpace(req.OutputPath) == "" {
		return Fail("RT_BAD_REQUEST", "缺少输出路径")
	}
	if len(req.Blocks) == 0 {
		return Fail("RT_NO_BLOCKS", "内容为空")
	}
	canvas, err := RenderRichTextImage(req)
	if ctx.Err() != nil {
		return Fail("CANCELLED", "已取消")
	}
	if err != nil {
		return Fail("RT_RENDER_FAILED", err.Error())
	}
	format := normalizeFormat(req.OutputFormat)
	if format == "" {
		format = normalizeFormat(strings.TrimPrefix(filepath.Ext(req.OutputPath), "."))
	}
	if format == "" {
		format = "png"
	}
	target := ensureExtension(req.OutputPath, format)
	if err := codec.SaveContext(ctx, canvas, target, codec.SaveOptions{Quality: 95, SRGB: true}); err != nil {
		if ctx.Err() != nil {
			return Fail("CANCELLED", "已取消")
		}
		return Fail("WRITE_FAILED", err.Error())
	}
	out := OK()
	out.OutputPath = target
	out.Width = canvas.Bounds().Dx()
	out.Height = canvas.Bounds().Dy()
	return out
}

// PDFLayout 用相同的点数坐标驱动预览与导出。
type PDFLayout struct {
	Width, Height float64
	Rows, Cols    int
	margin        float64
	fitImage      bool
	fitMode       string
}
type PDFBox struct{ X, Y, W, H float64 }

func PDFPageLayout(req PDFRequest, width, height int) PDFLayout {
	fitImagePage := strings.EqualFold(strings.TrimSpace(req.PageSize), "Fit") || strings.EqualFold(strings.TrimSpace(req.PageSize), "自适应")
	page, ok := paperSizes[strings.TrimSpace(req.PageSize)]
	if !ok {
		page = paperSizes["A4"]
	}
	if req.Landscape && !fitImagePage {
		page.w, page.h = page.h, page.w
	}
	rows, cols := gridFor(req.Layout, req.CustomRows, req.CustomCols)
	if fitImagePage {
		rows, cols = 1, 1
	}
	margin := pdfMargin(req.Margin, page)

	if fitImagePage {
		pw, ph := max(72.0, float64(width)*.75), max(72.0, float64(height)*.75)
		margin = max(0, min(req.Margin, min(pw, ph)*.25))
		page = paperSize{pw + margin*2, ph + margin*2}
	}
	return PDFLayout{page.w, page.h, rows, cols, margin, fitImagePage, req.FitMode}
}

// Placement 返回裁切框和图片绘制区域。
func (l PDFLayout) Placement(index, width, height int) (PDFBox, PDFBox) {
	cols, margin := l.Cols, l.margin
	if l.fitImage {
		box := PDFBox{margin, margin, l.Width - margin*2, l.Height - margin*2}
		return box, box
	}
	cellW, cellH := (l.Width-2*margin)/float64(cols), (l.Height-2*margin)/float64(l.Rows)
	gap := min(6.0, min(cellW, cellH)*.5)
	slot := index % (l.Rows * l.Cols)
	row := slot / cols
	col := slot % cols
	boxX := margin + float64(col)*cellW + gap/2
	boxY := margin + float64(row)*cellH + gap/2
	boxW := cellW - gap
	boxH := cellH - gap

	iw := float64(width)
	ih := float64(height)
	if iw <= 0 || ih <= 0 {
		return PDFBox{}, PDFBox{}
	}
	scale := boxW / iw
	if strings.EqualFold(l.fitMode, "contain") || l.fitMode == "" {
		if s := boxH / ih; s < scale {
			scale = s
		}
	} else {
		if s := boxH / ih; s > scale {
			scale = s
		}
	}
	dw := iw * scale
	dh := ih * scale
	dx := boxX + (boxW-dw)/2
	dy := boxY + (boxH-dh)/2

	return PDFBox{boxX, boxY, boxW, boxH}, PDFBox{dx, dy, dw, dh}
}
