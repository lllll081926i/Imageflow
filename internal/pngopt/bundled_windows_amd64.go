package pngopt

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/lllll081926i/imageflow-go/internal/output"
)

//go:embed assets/oxipng.exe
var bundled []byte

const executableSHA256 = "421ce9013342db4a2d9ee6c595adc673d4fe0c69bb0b5c6b9a8794c83226093d"

var (
	executableMu   sync.Mutex
	cachedExecPath string
	bundledSum     [32]byte
	bundledOK      bool
	bundledOnce    sync.Once
)

func executable() (string, error) {
	bundledOnce.Do(func() {
		bundledSum = sha256.Sum256(bundled)
		bundledOK = fmt.Sprintf("%x", bundledSum) == executableSHA256
	})
	if !bundledOK {
		return "", fmt.Errorf("内置 OxiPNG 校验失败")
	}
	executableMu.Lock()
	defer executableMu.Unlock()
	if cachedExecPath != "" {
		if _, err := os.Stat(cachedExecPath); err == nil {
			return cachedExecPath, nil
		}
		cachedExecPath = ""
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(cache, "imageflow", "tools", "oxipng-9.1.5-"+executableSHA256[:12], "oxipng.exe")
	if data, err := os.ReadFile(path); err == nil && sha256.Sum256(data) == bundledSum {
		cachedExecPath = path
		return path, nil
	}
	if err := output.Atomic(path, func(f *os.File) error { _, err := f.Write(bundled); return err }); err != nil {
		return "", err
	}
	cachedExecPath = path
	return path, nil
}
