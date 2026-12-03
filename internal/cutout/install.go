package cutout

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/lllll081926i/imageflow-go/internal/output"
)

// extractZipEntry 从压缩包里取出一个文件并原子安装到 target，返回该文件的 SHA256。
//
// 只按完整路径精确匹配一个条目：不解压目录、不跟随符号链接、不接受穿越路径。
// 这是处理第三方压缩包时的最小攻击面。
func extractZipEntry(ctx context.Context, archivePath, entryName, target string, limit int64) (string, error) {
	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		return "", newError(CodeEngineFailed, "压缩包无法打开：%v", err)
	}
	defer archive.Close()
	var entry *zip.File
	for _, candidate := range archive.File {
		if candidate.Name != entryName {
			continue
		}
		if entry != nil {
			return "", newError(CodeEngineFailed, "压缩包内条目重复：%s", entryName)
		}
		entry = candidate
	}
	if entry == nil {
		return "", newError(CodeEngineFailed, "压缩包里没有 %s", entryName)
	}
	if !entry.Mode().IsRegular() {
		return "", newError(CodeEngineFailed, "压缩包条目不是普通文件：%s", entryName)
	}
	if entry.UncompressedSize64 == 0 || entry.UncompressedSize64 > uint64(limit) {
		return "", newError(CodeEngineFailed, "压缩包条目大小异常：%s", entryName)
	}
	reader, err := entry.Open()
	if err != nil {
		return "", newError(CodeEngineFailed, "读取压缩包条目失败：%v", err)
	}
	defer reader.Close()
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", newError(CodeEngineMissing, "组件目录不可写：%v", err)
	}
	staging, err := os.CreateTemp(filepath.Dir(target), ".cutout-entry-*.part")
	if err != nil {
		return "", newError(CodeEngineMissing, "组件目录不可写：%v", err)
	}
	stagingPath := staging.Name()
	defer os.Remove(stagingPath)
	hash := sha256.New()
	writer := io.MultiWriter(staging, hash)
	written, copyErr := io.Copy(writer, io.LimitReader(contextReader{ctx, reader}, limit+1))
	closeErr := staging.Close()
	if copyErr != nil {
		return "", newError(CodeEngineFailed, "解包失败：%v", copyErr)
	}
	if closeErr != nil {
		return "", newError(CodeEngineFailed, "写入失败：%v", closeErr)
	}
	if written > limit {
		return "", newError(CodeEngineFailed, "压缩包条目超过 %d MiB 上限", limit>>20)
	}
	if written != int64(entry.UncompressedSize64) {
		return "", newError(CodeEngineFailed, "压缩包条目大小与声明不符：%s", entryName)
	}
	if err := commitFile(stagingPath, target); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// contextReader 在每次读取前检查取消。
type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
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
	path := ModelPath(modelsDir, spec.Name)
	file, err := os.Open(path)
	if err != nil {
		return newError(CodeModelMissing, "未找到模型文件：%s", spec.Name)
	}
	defer file.Close()
	hash := sha256.New()
	// 上限取「登记的准确大小」而不是全局天花板：模型是固定字节数的，多读或少读
	// 一个字节都说明文件不对；而用 320 MB 的天花板会让篡改成更大的文件也能算完。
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
	if !equalFold(actual, spec.SHA256) {
		return newError(CodeModelInvalid, "模型内容与登记的 SHA256 不符，拒绝运行")
	}
	return nil
}

// equalFold 是不引入 strings 包的最小等价实现。
func equalFold(left, right string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := 0; i < len(left); i++ {
		a, b := left[i], right[i]
		if a|0x20 != b|0x20 && a != b {
			return false
		}
	}
	return true
}

// 编译期确认 fmt 被引用（错误路径里用到的格式化在 newError 内）。
var _ = fmt.Sprintf

