package cutout

import (
	"context"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
)

// 真实推理验收：需要本机放置 ORT 动态库与至少一个模型。
//
//	IMAGEFLOW_ORT_LIBRARY            ONNX Runtime 动态库
//	IMAGEFLOW_CUTOUT_MODEL_DIR       模型目录，文件名为 <Spec.Name>.onnx
//
// 未设置时跳过，保证没有组件的机器仍能跑完 go test ./...。
func liveModelDir(t *testing.T) (string, string) {
	t.Helper()
	library := os.Getenv("IMAGEFLOW_ORT_LIBRARY")
	dir := os.Getenv("IMAGEFLOW_CUTOUT_MODEL_DIR")
	if library == "" || dir == "" {
		t.Skip("未设置 IMAGEFLOW_ORT_LIBRARY / IMAGEFLOW_CUTOUT_MODEL_DIR，跳过真实推理验收")
	}
	return library, dir
}

// subjectImage 造一张白底中央深色椭圆的图。
//
// 不用渐变噪声：显著性模型在随机纹理上找不到主体，那时测的就不是接线而是模型本身。
func subjectImage(width, height int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 248, G: 248, B: 250, A: 255})
		}
	}
	cx, cy := float64(width)/2, float64(height)/2
	rx, ry := float64(width)*0.22, float64(height)*0.30
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			dx, dy := (float64(x)-cx)/rx, (float64(y)-cy)/ry
			if dx*dx+dy*dy <= 1 {
				img.SetNRGBA(x, y, color.NRGBA{R: 25, G: 35, B: 55, A: 255})
			}
		}
	}
	return img
}

// TestLiveEveryModelKeepsSubjectAndClearsCorners 逐个模型验证：
// 中央主体必须保留，四角必须透明，RGB 必须原样保留。
//
// 这是档位设计能成立的前提：任何一个模型的归一化或输出模式写错，都会在这一条上
// 暴露成「全透明」或「全不透明」。
func TestLiveEveryModelKeepsSubjectAndClearsCorners(t *testing.T) {
	library, dir := liveModelDir(t)
	source := subjectImage(480, 360)
	tested := 0
	for _, spec := range Downloadable() {
		path := filepath.Join(dir, spec.Name+".onnx")
		if _, err := os.Stat(path); err != nil {
			t.Logf("跳过 %s：未放置 %s", spec.Name, filepath.Base(path))
			continue
		}
		t.Run(spec.Name, func(t *testing.T) {
			engine, err := Open(library, path, spec)
			if err != nil {
				t.Fatalf("加载失败：%v", err)
			}
			defer engine.Close()
			// 桌面预览使用可取消上下文，必须覆盖 RunOptions 的创建与释放。
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			result, err := engine.Process(ctx, source, Options{})
			if err != nil {
				t.Fatalf("推理失败：%v", err)
			}
			bounds := result.Image.Bounds()
			if bounds.Dx() != 480 || bounds.Dy() != 360 {
				t.Fatalf("输出尺寸 %v 与原图不一致", bounds)
			}
			center := result.Image.Pix[result.Image.PixOffset(240, 180)+3]
			if center < 200 {
				t.Errorf("主体中心 Alpha = %d，期望 >= 200（模型可能没认出主体）", center)
			}
			for _, corner := range [][2]int{{3, 3}, {476, 3}, {3, 356}, {476, 356}} {
				alpha := result.Image.Pix[result.Image.PixOffset(corner[0], corner[1])+3]
				if alpha > 60 {
					t.Errorf("角落 (%d,%d) Alpha = %d，期望 <= 60", corner[0], corner[1], alpha)
				}
			}
			// RGB 必须原样保留。
			sourcePixel := color.NRGBAModel.Convert(source.At(240, 180)).(color.NRGBA)
			resultPixel := result.Image.NRGBAAt(240, 180)
			if resultPixel.R != sourcePixel.R || resultPixel.G != sourcePixel.G || resultPixel.B != sourcePixel.B {
				t.Errorf("主体 RGB 被改动：%v → %v", sourcePixel, resultPixel)
			}
			t.Logf("占比 %.1f%%", result.Coverage*100)
		})
		tested++
	}
	if tested == 0 {
		t.Skip("模型目录里没有任何已登记模型，跳过")
	}
}
