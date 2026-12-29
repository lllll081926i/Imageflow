package onnxrt

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// 真实运行时验证：需要本机放置 ORT 动态库与模型。
//
// 两个环境变量缺一不可，缺失时用例以 t.Skip 跳过而不是失败，这样 CI 里没有
// 组件的干净机器仍能跑完 go test ./...：
//
//	IMAGEFLOW_ORT_LIBRARY   ONNX Runtime 动态库路径
//	IMAGEFLOW_ORT_MODEL     单输入四维 ONNX 模型路径（如 u2netp.onnx）
func liveRuntime(t *testing.T) (*Runtime, string) {
	t.Helper()
	library := os.Getenv("IMAGEFLOW_ORT_LIBRARY")
	model := os.Getenv("IMAGEFLOW_ORT_MODEL")
	if library == "" || model == "" {
		t.Skip("未设置 IMAGEFLOW_ORT_LIBRARY / IMAGEFLOW_ORT_MODEL，跳过真实运行时验证")
	}
	rt, err := Load(library)
	if err != nil {
		t.Fatalf("加载 ONNX Runtime 失败：%v", err)
	}
	return rt, model
}

// TestLiveSessionRunsU2NetP 验证加载、读签名、推理与输出形状的整条链路。
func TestLiveSessionRunsU2NetP(t *testing.T) {
	rt, modelPath := liveRuntime(t)
	defer Release()

	session, err := rt.OpenSession(modelPath, 1)
	if err != nil {
		t.Fatalf("加载模型失败：%v", err)
	}
	defer session.Close()

	info := session.Info()
	if info.InputName == "" || info.OutputName == "" {
		t.Fatalf("签名读取失败：%+v", info)
	}
	if info.InputRank != 4 {
		t.Fatalf("输入秩为 %d，期望 4", info.InputRank)
	}
	// u2netp 固定 320×320，且通道维必须是 3。
	if info.InputDims[1] != 3 {
		t.Fatalf("输入通道维为 %d，期望 3", info.InputDims[1])
	}
	height, width := info.InputDims[2], info.InputDims[3]
	if height <= 0 || width <= 0 {
		t.Fatalf("输入空间维应为正数，实际 %v", info.InputDims)
	}

	const channels = 3
	input := make([]float32, channels*int(height)*int(width))
	for i := range input {
		input[i] = 0.5
	}
	output, shape, err := session.Run(input, []int64{1, channels, height, width})
	if err != nil {
		t.Fatalf("推理失败：%v", err)
	}
	if len(shape) != 4 || shape[0] != 1 || shape[1] != 1 {
		t.Fatalf("输出形状为 %v，期望 1×1×H×W", shape)
	}
	if len(output) != int(shape[2]*shape[3]) {
		t.Fatalf("输出元素数 %d 与形状 %v 不一致", len(output), shape)
	}
	// 蒙版必须落在 [0,1]：越界说明后处理假设被打破。
	for index, value := range output {
		if value < -0.001 || value > 1.001 {
			t.Fatalf("第 %d 个蒙版值为 %.4f，超出 [0,1]", index, value)
		}
	}
	dims := []int64{1, channels, height, width}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err = session.RunWithBuffers(ctx, dims, len(input), func(dst []float32) error {
		clear(dst)
		cancel()
		return nil
	}, func([]float32, []int64) error {
		t.Fatal("预处理取消后仍读取了输出")
		return nil
	})
	if e, ok := err.(*Error); !ok || e.Code != CodeCancelled {
		t.Fatalf("应返回取消错误，得到 %v", err)
	}
	err = session.RunWithBuffers(context.Background(), dims, len(input), func(dst []float32) error {
		copy(dst, input)
		return nil
	}, func(src []float32, actual []int64) error {
		if !slices.Equal(src, output) || !slices.Equal(actual, shape) {
			t.Fatal("借用张量与独立输出不一致")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestValidateInputSize(t *testing.T) {
	for _, dims := range [][]int64{{1, 3, 0, 2}, {1, 3, -1, 1}, {1, 3, 1 << 61, 8}, {1, 3, 1}} {
		if err := validateInput(dims, 0); err == nil {
			t.Fatalf("形状 %v 未被拒绝", dims)
		}
	}
}

// TestLiveSessionRejectsWrongShape 固定形状校验：元素数与形状不符时必须拒绝，
// 而不是把越界数据交给 C 侧。
func TestLiveSessionRejectsWrongShape(t *testing.T) {
	rt, modelPath := liveRuntime(t)
	defer Release()
	session, err := rt.OpenSession(modelPath, 1)
	if err != nil {
		t.Fatalf("加载模型失败：%v", err)
	}
	defer session.Close()
	if _, _, err := session.Run([]float32{1, 2, 3}, []int64{1, 3, 320, 320}); err == nil {
		t.Fatal("形状不符时仍执行了推理")
	}
	if _, _, err := session.Run(make([]float32, 12), []int64{1, 3, 2}); err == nil {
		t.Fatal("非四维输入仍被执行")
	}
}

// TestLoadRejectsMissingLibrary 版本/路径错误必须返回分类错误，不得 panic。
func TestLoadRejectsMissingLibrary(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-library.dll")
	if runtime.GOOS != "windows" {
		missing = filepath.Join(t.TempDir(), "no-such-library.so")
	}
	if _, err := Load(missing); err == nil {
		t.Fatal("加载不存在的动态库时返回了成功")
	} else if e, ok := err.(*Error); !ok || e.Code != CodeLoadFailed {
		t.Fatalf("错误分类为 %v，期望 %s", err, CodeLoadFailed)
	}
}

// TestVersionParsing 固定版本解析：跨次版本必须拒绝。
func TestVersionParsing(t *testing.T) {
	cases := []struct {
		version string
		major   int
		minor   int
		ok      bool
	}{
		{"1.20.0", 1, 20, true},
		{"1.20.4", 1, 20, true},
		{"1.19.2", 1, 19, true},
		{"", 0, 0, false},
		{"1", 0, 0, false},
		{"x.20.0", 0, 0, false},
	}
	for _, test := range cases {
		major, minor, ok := parseVersion(test.version)
		if ok != test.ok || (ok && (major != test.major || minor != test.minor)) {
			t.Errorf("parseVersion(%q) = %d,%d,%v，期望 %d,%d,%v",
				test.version, major, minor, ok, test.major, test.minor, test.ok)
		}
	}
	if err := checkVersion("1.20.0"); err != nil {
		t.Fatalf("同版本被拒绝：%v", err)
	}
	if err := checkVersion("1.21.0"); err == nil {
		t.Fatal("跨次版本被接受")
	}
}
