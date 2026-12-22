package engine

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lllll081926i/imageflow-go/internal/codec"
)

func TestCompressReportsTargetKBStatus(t *testing.T) {
	dir := t.TempDir()
	// 高熵噪声图在 1 KB 下限下不可能达标，用来验证未达标提示。
	img := image.NewNRGBA(image.Rect(0, 0, 240, 180))
	state := uint32(0x12345678)
	for i := 0; i+4 <= len(img.Pix); i += 4 {
		state = state*1664525 + 1013904223
		img.Pix[i] = byte(state >> 24)
		img.Pix[i+1] = byte(state >> 16)
		img.Pix[i+2] = byte(state >> 8)
		img.Pix[i+3] = 255
	}
	in := filepath.Join(dir, "src.png")
	if err := codec.Save(img, in, codec.SaveOptions{}); err != nil {
		t.Fatal(err)
	}

	met := Compress(CompressRequest{
		InputPath: in, OutputPath: filepath.Join(dir, "met.jpg"),
		Format: "jpg", Quality: 80, TargetKB: 500,
	})
	if !met.Success {
		t.Fatalf("compress failed: %+v", met)
	}
	if !strings.Contains(met.Message, "已达到体积上限") {
		t.Errorf("达到上限时消息未说明结果：%q", met.Message)
	}

	missed := Compress(CompressRequest{
		InputPath: in, OutputPath: filepath.Join(dir, "missed.jpg"),
		Format: "jpg", Quality: 80, TargetKB: 1,
	})
	if !missed.Success {
		t.Fatalf("compress failed: %+v", missed)
	}
	if !strings.Contains(missed.Message, "未达到体积上限") {
		t.Errorf("未达到上限时消息未说明结果：%q", missed.Message)
	}
	info, err := os.Stat(filepath.Join(dir, "missed.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() <= 1024 {
		t.Fatalf("测试前提不成立：1KB 目标下输出只有 %d 字节", info.Size())
	}

	conflict := Compress(CompressRequest{
		InputPath: in, OutputPath: filepath.Join(dir, "lossless.webp"),
		Format: "webp", Lossless: true, TargetKB: 100,
	})
	if conflict.Success || !strings.Contains(conflict.Error, "无损压缩不支持体积上限") {
		t.Fatalf("无损 + 体积上限应明确报错：%+v", conflict)
	}
}
