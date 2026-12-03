package cutout

import (
	"context"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
)

// TestLiveTierSwitchKeepsWorking 固定「切换档位后仍能出图」。
//
// 会话缓存只保留一个模型，所以 A→B→A 的第三次调用必须重新加载 A。这条用例专门
// 覆盖回收逻辑：如果回收时把正在使用中的会话关掉，或者重新加载失败，这里会红。
func TestLiveTierSwitchKeepsWorking(t *testing.T) {
	library, dir := liveModelDir(t)
	// 只挑两个体积小的档位，避免用例时间不可控。
	names := []string{"u2netp", "silueta"}
	for _, name := range names {
		if _, err := os.Stat(filepath.Join(dir, name+".onnx")); err != nil {
			t.Skipf("缺少 %s，跳过档位切换用例", name)
		}
	}
	source := subjectImage(320, 240)
	// A → B → A：第三次必须命中「重新加载」路径。
	for _, round := range [][]string{
		{"u2netp", "silueta", "u2netp"},
		{"silueta", "u2netp", "silueta"},
	} {
		for _, name := range round {
			spec, ok := Find(name)
			if !ok {
				t.Fatalf("注册表缺少 %s", name)
			}
			result, err := ProcessShared(context.Background(), library,
				filepath.Join(dir, name+".onnx"), spec, source, Options{})
			if err != nil {
				t.Fatalf("%s 推理失败：%v", name, err)
			}
			if result.Coverage < 0.05 || result.Coverage > 0.9 {
				t.Fatalf("%s 占比 %.3f 不合理，档位切换后模型可能没正确加载", name, result.Coverage)
			}
		}
	}
	// 缓存里最多只有一个会话。
	if loaded := SharedModels(); len(loaded) > 1 {
		t.Fatalf("会话缓存保留了 %d 个模型，应该只保留 1 个：%v", len(loaded), loaded)
	}
}

// TestLiveRejectsOversizedImage 固定像素上限在真实引擎路径上也生效。
func TestLiveRejectsOversizedImage(t *testing.T) {
	library, dir := liveModelDir(t)
	spec, ok := Find("u2netp")
	if !ok {
		t.Fatal("注册表缺少 u2netp")
	}
	path := filepath.Join(dir, "u2netp.onnx")
	if _, err := os.Stat(path); err != nil {
		t.Skip("缺少 u2netp，跳过")
	}
	engine, err := Open(library, path, spec)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	// 6400×5000 = 3200 万像素，超过上限。只分配一张灰度图来控制用例内存。
	huge := image.NewGray(image.Rect(0, 0, 6400, 5000))
	huge.Pix[0] = 255
	_, err = engine.Process(context.Background(), huge, Options{})
	if err == nil {
		t.Fatal("超限图片没有被拒绝")
	}
	typed, ok := err.(*Error)
	if !ok || typed.Code != CodeInputFailed {
		t.Fatalf("错误分类为 %v，期望 %s", err, CodeInputFailed)
	}
	_ = color.Gray{}
}
