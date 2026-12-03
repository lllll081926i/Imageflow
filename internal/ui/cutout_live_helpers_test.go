package ui

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// envOrSkip 读取环境变量，缺失时跳过用例。
func envOrSkip(t *testing.T, name string) string {
	t.Helper()
	value := os.Getenv(name)
	if value == "" {
		t.Skipf("未设置 %s，跳过需要真实组件的用例", name)
	}
	return value
}

// copyFile 复制一个文件，用于把真实组件放进临时模型目录。
func copyFile(source, target string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	output, err := os.Create(target)
	if err != nil {
		return err
	}
	defer output.Close()
	if _, err := io.Copy(output, input); err != nil {
		return err
	}
	return output.Close()
}

// statSize 返回文件字节数。
func statSize(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

// osMkdirTemp 在系统临时目录下建一个不会被 t.TempDir() 清理的目录。
//
// onnxruntime 的动态库加载后不会卸载，Windows 拒绝删除仍被映射的 DLL；用
// t.TempDir() 会在用例通过后于清理阶段报错，把成功的用例变成失败。
func osMkdirTemp(prefix string) (string, error) {
	return os.MkdirTemp("", prefix)
}
