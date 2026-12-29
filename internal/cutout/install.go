package cutout

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/lllll081926i/imageflow-go/internal/netdl"
	"github.com/lllll081926i/imageflow-go/internal/output"
)

func extractZipEntry(ctx context.Context, archivePath, entryName, target string, limit int64) (string, error) {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", newError(CodeEngineMissing, "组件目录不可写：%v", err)
	}
	staging, err := os.CreateTemp(filepath.Dir(target), ".cutout-entry-*.part")
	if err != nil {
		return "", newError(CodeEngineMissing, "组件目录不可写：%v", err)
	}
	stagingPath := staging.Name()
	staging.Close()
	defer os.Remove(stagingPath)

	written, entryHash, err := netdl.ExtractSingleZipEntry(ctx, archivePath, entryName, stagingPath, limit)
	if err != nil {
		return "", newError(CodeEngineFailed, "%v", err)
	}
	if err := commitFile(stagingPath, target, written, entryHash); err != nil {
		return "", err
	}
	return entryHash, nil
}

// manifestPath 是安装清单的路径。
func manifestPath(modelsDir string) string {
	return filepath.Join(InstallRoot(modelsDir), "cutout-manifest.json")
}

// readManifest 读出安装清单。文件不存在时返回空清单而不是错误：首次打开页面时
// 「什么都没装」是正常状态。
func readManifest(modelsDir string) (Manifest, error) {
	manifest := Manifest{Models: map[string]string{}}
	file, err := os.Open(manifestPath(modelsDir))
	if os.IsNotExist(err) {
		return manifest, nil
	}
	if err != nil {
		return manifest, err
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return Manifest{Models: map[string]string{}}, err
	}
	if manifest.Models == nil {
		manifest.Models = map[string]string{}
	}
	return manifest, nil
}

// writeManifest 原子写入清单。
func writeManifest(modelsDir string, manifest Manifest) error {
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return newError(CodeModelInvalid, "%v", err)
	}
	if len(data) > 1<<20 {
		return newError(CodeModelInvalid, "安装清单超过 1 MiB")
	}
	return output.Atomic(manifestPath(modelsDir), func(file *os.File) error {
		_, err := file.Write(data)
		return err
	})
}

// recordModel 把模型的摘要写进清单。
//
// 调用方必须已持有 installMu：DownloadModel 在 commitFile 之后已经在锁内，这里再
// 加一次会自锁（Go 的 sync.Mutex 不可重入）。
func recordModel(modelsDir, name, hash string) error {
	manifest, err := readManifest(modelsDir)
	if err != nil && !os.IsNotExist(err) {
		return newError(CodeModelInvalid, "安装清单损坏：%v", err)
	}
	manifest.Models[name] = hash
	if err := writeManifest(modelsDir, manifest); err != nil {
		return newError(CodeModelInvalid, "写入安装清单失败：%v", err)
	}
	return nil
}

// recordLibrary 把动态库的摘要写进清单。
func recordLibrary(modelsDir, hash string) error {
	manifest, err := readManifest(modelsDir)
	if err != nil && !os.IsNotExist(err) {
		return newError(CodeEngineFailed, "安装清单损坏：%v", err)
	}
	manifest.LibrarySHA256 = hash
	manifest.Version = Version
	if err := writeManifest(modelsDir, manifest); err != nil {
		return newError(CodeEngineFailed, "写入安装清单失败：%v", err)
	}
	return nil
}

// State 是界面状态卡需要的安装情况。
type State struct {
	// LibraryReady 表示动态库已就位。
	LibraryReady bool
	// LibraryVersion 是清单里记录的版本。
	LibraryVersion string
	// Models 记录每个模型是否已安装。
	Models map[string]bool
}

// Inspect 检查当前安装状态。它只读文件系统，不做哈希校验：完整校验发生在 Open
// 时，界面状态卡不该在每次重绘时去读几十 MB 文件。
func Inspect(modelsDir string) State {
	state := State{Models: map[string]bool{}}
	if modelsDir == "" {
		return state
	}
	if library, err := LibraryFor(); err == nil {
		if info, err := os.Stat(LibraryPath(modelsDir, library)); err == nil && info.Size() > 0 {
			state.LibraryReady = true
		}
	}
	manifest, _ := readManifest(modelsDir)
	state.LibraryVersion = manifest.Version
	for _, spec := range specs {
		if !spec.Downloadable() {
			continue
		}
		info, err := os.Stat(ModelPath(modelsDir, spec.Name))
		state.Models[spec.Name] = err == nil && info.Size() == spec.Size
	}
	return state
}

// Verify 在运行前重算模型文件的 SHA256。与 Open 的大小校验互补：大小对但内容被
// 换过的文件也会被拒绝。
func Verify(modelsDir string, spec Spec) error {
	return verifyModelFile(ModelPath(modelsDir, spec.Name), spec)
}

func verifyModelFile(path string, spec Spec) error {
	file, err := os.Open(path)
	if err != nil {
		return newError(CodeModelMissing, "未找到模型文件：%s", spec.Name)
	}
	defer file.Close()
	hash := sha256.New()
	// 按登记的准确字节数校验，多读或少读一个字节都拒绝。
	limit := spec.Size
	if limit <= 0 {
		limit = maxModelBytes
	}
	written, err := io.Copy(hash, io.LimitReader(file, limit+1))
	if err != nil {
		return newError(CodeModelInvalid, "读取模型失败：%v", err)
	}
	if written != limit {
		return newError(CodeModelInvalid, "模型文件大小为 %d 字节，登记值为 %d 字节", written, limit)
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	if !strings.EqualFold(actual, spec.SHA256) {
		return newError(CodeModelInvalid, "模型内容与登记的 SHA256 不符，拒绝运行")
	}
	return nil
}
