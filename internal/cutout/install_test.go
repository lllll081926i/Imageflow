package cutout

import (
	"os"
	"path/filepath"
	"testing"
)

// TestVerifyRejectsTruncatedModel 固定哈希校验能拦住被截断的模型。
//
// 旧实现只读上限内的字节再算哈希，一个被截断的文件会算出不同哈希，但一个被
// **追加**了数据的文件同样会算出不同哈希——两者都被拒绝是对的；真正的漏洞是
// 用全局 320 MB 上限读到的是完整文件，尺寸不符时给出的错误没有说出原因。
// 现在显式比对字节数，错误信息直接指出实际大小与登记值。
func TestVerifyRejectsTruncatedModel(t *testing.T) {
	dir := t.TempDir()
	spec := Spec{Name: "tiny", Size: 64, SHA256: "00"}
	path := ModelPath(dir, spec.Name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	// 写 32 字节：比登记的 64 字节少一半。
	if err := os.WriteFile(path, make([]byte, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	err := Verify(dir, spec)
	if err == nil {
		t.Fatal("截断的模型没有被拒绝")
	}
	if typed, ok := err.(*Error); !ok || typed.Code != CodeModelInvalid {
		t.Fatalf("错误分类为 %v，期望 %s", err, CodeModelInvalid)
	}
}

// TestVerifyRejectsAppendedBytes 固定「多出的字节也算篡改」。
func TestVerifyRejectsAppendedBytes(t *testing.T) {
	dir := t.TempDir()
	spec := Spec{Name: "tiny", Size: 32, SHA256: "00"}
	path := ModelPath(dir, spec.Name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, 64), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Verify(dir, spec); err == nil {
		t.Fatal("比登记值多出字节的模型没有被拒绝")
	}
}

// TestVerifyReportsMissingModel 固定缺失模型时的错误码。
func TestVerifyReportsMissingModel(t *testing.T) {
	err := Verify(t.TempDir(), Spec{Name: "absent", Size: 1, SHA256: "00"})
	if typed, ok := err.(*Error); !ok || typed.Code != CodeModelMissing {
		t.Fatalf("错误分类为 %v，期望 %s", err, CodeModelMissing)
	}
}

// TestInspectReportsPerModelState 固定状态卡口径：只有尺寸与登记值一致才算已安装。
func TestInspectReportsPerModelState(t *testing.T) {
	dir := t.TempDir()
	spec, ok := Find("u2netp")
	if !ok {
		t.Fatal("注册表缺少 u2netp")
	}
	path := ModelPath(dir, spec.Name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	// 尺寸不对：状态必须是未安装。
	if err := os.WriteFile(path, make([]byte, 8), 0o600); err != nil {
		t.Fatal(err)
	}
	if state := Inspect(dir); state.Models[spec.Name] {
		t.Fatal("尺寸不符的模型被报为已安装")
	}
	// 尺寸对：报为已安装。
	if err := os.WriteFile(path, make([]byte, spec.Size), 0o600); err != nil {
		t.Fatal(err)
	}
	if state := Inspect(dir); !state.Models[spec.Name] {
		t.Fatal("尺寸正确的模型没有被报为已安装")
	}
}

// TestModelPathIsFlatLikeUpscale 固定目录布局与 AI 放大同构：
// models/<name>/<name>.onnx，而不是再套一层 cutout/。
func TestModelPathIsFlatLikeUpscale(t *testing.T) {
	got := ModelPath("models", "u2netp")
	want := filepath.Join("models", "u2netp", "u2netp.onnx")
	if got != want {
		t.Fatalf("模型路径为 %q，期望 %q", got, want)
	}
	library := Library{Name: "onnxruntime.dll"}
	gotLibrary := LibraryPath("models", library)
	wantLibrary := filepath.Join("models", "onnxruntime-"+Version, "onnxruntime.dll")
	if gotLibrary != wantLibrary {
		t.Fatalf("运行库路径为 %q，期望 %q", gotLibrary, wantLibrary)
	}
}
