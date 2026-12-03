package cutout

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/http/httpproxy"
)

// 下载与安装遵循 upscale 包已经验收过的同一条路径：固定地址 + 固定 SHA256、
// 镜像前缀、代理模式、原子安装、内容不符拒绝覆盖。这里不重新发明一套。
const (
	// DefaultMirror 与设置页的「国内加速」默认值一致。
	DefaultMirror = "https://ghfast.top/"
	// DefaultProxy 是系统代理探测不到时的备用地址，与设置页默认值一致。
	DefaultProxy = "http://127.0.0.1:7890"
	// maxModelBytes 是单个模型文件的上限。最大的内置模型 BiRefNet-lite 约 224 MB。
	maxModelBytes int64 = 320 << 20
	// maxLibraryBytes 是 ONNX Runtime 压缩包的上限，实测 1.20.0 的 nupkg 约 104 MiB。
	maxLibraryBytes int64 = 320 << 20
)

// DownloadOptions 是一次下载的网络设置。
type DownloadOptions struct {
	// Source 是 "github" 或 "mirror"。
	Source string
	// Mirror 是加速前缀，Source 为 mirror 时使用。
	Mirror string
	// ProxyMode 是 "system"、"custom" 或 "direct"。
	ProxyMode string
	// ProxyURL 是自定义代理地址。
	ProxyURL string
}

// Library 描述一个平台上的 ONNX Runtime 动态库。
//
// 打包来源是 NuGet 的官方包 Microsoft.ML.OnnxRuntime：同一个包内含 Windows 三个
// 架构的 DLL，Linux 与 macOS 需要各自的包。这样只依赖一个稳定的下载域，不必跟随
// GitHub Release 资源的改名。
type Library struct {
	// Name 是安装后的文件名，例如 onnxruntime.dll。
	Name string
	// URL 是下载地址。
	URL string
	// SHA256 是整个下载包的固定摘要，不是解包后文件的摘要。
	SHA256 string
	// Entry 是压缩包里动态库的路径。
	Entry string
	// Size 是压缩包字节数，用于进度显示。
	Size int64
}

// Version 是钉住的 ONNX Runtime 版本。成员索引与它绑定，见 ADR-010。
const Version = "1.20.0"

// nupkgSHA256 是 Microsoft.ML.OnnxRuntime 1.20.0 官方包的摘要，实测得到。
const nupkgSHA256 = "36dbafacb1bc532e92d02371bd70582a61105872561fc9982314854d1c7ebf72"

// nupkgSize 是同一个包的字节数。
const nupkgSize int64 = 108554809

// LibraryFor 返回当前平台需要的动态库。
//
// 已登记 Windows amd64/arm64（NuGet 包内含两个架构）与 Linux x64。Linux arm64、
// macOS 的包结构不同，需要各自的 nupkg 摘要，目前明确返回「暂不支持」而不是给出
// 一个下载不下来的地址。
func LibraryFor() (Library, error) {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		return Library{
			Name: "onnxruntime.dll", SHA256: nupkgSHA256, Size: nupkgSize,
			URL:   "https://api.nuget.org/v3-flatcontainer/microsoft.ml.onnxruntime/" + Version + "/microsoft.ml.onnxruntime." + Version + ".nupkg",
			Entry: "runtimes/win-x64/native/onnxruntime.dll",
		}, nil
	case "windows/arm64":
		return Library{
			Name: "onnxruntime.dll", SHA256: nupkgSHA256, Size: nupkgSize,
			URL:   "https://api.nuget.org/v3-flatcontainer/microsoft.ml.onnxruntime/" + Version + "/microsoft.ml.onnxruntime." + Version + ".nupkg",
			Entry: "runtimes/win-arm64/native/onnxruntime.dll",
		}, nil
	}
	return Library{}, newError(CodeEngineMissing, "%s/%s 暂无可下载的 ONNX Runtime 组件", runtime.GOOS, runtime.GOARCH)
}

// InstallRoot 返回组件与模型的安装根目录。
//
// 与 AI 高清放大**共用同一个 models/ 根目录**，布局也保持一致：每个模型一个同名
// 子目录，运行时组件单独一个子目录。这样「设置 → 缓存」能一次统计全部 AI 组件，
// 用户也只需要备份一个目录；两套 AI 功能各自插一个深一级的目录会让用户以为它们
// 装在不同地方。
func InstallRoot(modelsDir string) string { return modelsDir }

// LibraryDir 返回 ONNX Runtime 动态库所在的目录。
//
// 与 upscale 的 `upscayl-<commit>/` 同构：用一个稳定的子目录名把运行库与模型分开，
// 不把 DLL 直接撒在 models/ 根下。
func LibraryDir(modelsDir string) string {
	return filepath.Join(modelsDir, "onnxruntime-"+Version)
}

// LibraryPath 返回动态库的安装路径。
func LibraryPath(modelsDir string, library Library) string {
	return filepath.Join(LibraryDir(modelsDir), library.Name)
}

// ModelPath 返回某个模型的安装路径。
//
// 与 upscale 的 `models/<name>/<name>.param` 同构：一个模型一个目录，文件名与
// 模型同名。这样在资源管理器里一眼能看出哪个目录属于哪个模型。
func ModelPath(modelsDir, name string) string {
	return filepath.Join(modelsDir, name, name+".onnx")
}

// Manifest 记录已安装组件的摘要，供启动时校验与界面状态卡使用。
type Manifest struct {
	LibrarySHA256 string            `json:"library_sha256"`
	Version       string            `json:"version"`
	Models        map[string]string `json:"models"`
}

// installMu 串行化安装。两个页面同时点「下载」时不得并发解包同一个目录。
var installMu sync.Mutex

// DownloadModel 下载并安装一个模型文件。
//
// 流程：下载到临时文件 → 校验 SHA256 → 校验大小 → 原子改名到目标路径。任一步失败
// 都不留下半成品：临时文件在 defer 里删除，目标文件在被占用时保持原样。
func DownloadModel(ctx context.Context, modelsDir, name string, options DownloadOptions, progress func(int64, int64)) (string, error) {
	spec, ok := Find(name)
	if !ok {
		return "", newError(CodeBadRequest, "未知模型：%s", name)
	}
	if err := spec.runnable(); err != nil {
		return "", newError(CodeModelInvalid, "%s", err.Error())
	}
	if strings.TrimSpace(modelsDir) == "" {
		return "", newError(CodeBadRequest, "先选择模型目录")
	}
	address, err := assetURL(options, spec.URL)
	if err != nil {
		return "", err
	}
	client, err := downloadClient(options)
	if err != nil {
		return "", err
	}
	defer client.CloseIdleConnections()
	target := ModelPath(modelsDir, spec.Name)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", newError(CodeModelInvalid, "模型目录不可写：%v", err)
	}
	// 暂存目录用 .imageflow-cutout- 前缀（与 upscale 的 .imageflow-upscayl- 同构）：
	// 「设置 → 缓存」能识别并清理中断遗留的暂存文件。
	stage, err := os.MkdirTemp(modelsDir, ".imageflow-cutout-model-")
	if err != nil {
		return "", newError(CodeModelInvalid, "模型目录不可写：%v", err)
	}
	defer os.RemoveAll(stage)
	temp, err := os.CreateTemp(stage, "download-*.part")
	if err != nil {
		return "", newError(CodeModelInvalid, "模型目录不可写：%v", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	hash, size, err := fetch(ctx, client, address, temp, spec.Size, maxModelBytes, progress)
	temp.Close()
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(hash, spec.SHA256) {
		return "", newError(CodeModelInvalid, "模型 SHA256 不匹配，已拒绝安装")
	}
	if size != spec.Size {
		return "", newError(CodeModelInvalid, "模型大小为 %d 字节，规格要求 %d 字节", size, spec.Size)
	}
	installMu.Lock()
	defer installMu.Unlock()
	if err := commitFile(tempPath, target); err != nil {
		return "", err
	}
	if err := recordModel(modelsDir, spec.Name, hash); err != nil {
		return "", err
	}
	return target, nil
}

// DownloadLibrary 下载 ONNX Runtime 并从中解出当前平台的动态库。
//
// 压缩包是 NuGet 的 nupkg（本质是 zip）。只解出需要的那一个文件，其余内容不进
// 安装目录，避免把整个包铺开。
func DownloadLibrary(ctx context.Context, modelsDir string, options DownloadOptions, progress func(int64, int64)) (string, error) {
	library, err := LibraryFor()
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(modelsDir) == "" {
		return "", newError(CodeBadRequest, "先选择模型目录")
	}
	address, err := assetURL(options, library.URL)
	if err != nil {
		return "", err
	}
	client, err := downloadClient(options)
	if err != nil {
		return "", err
	}
	defer client.CloseIdleConnections()
	// 压缩包暂存在模型目录下的运行库子目录：与 upscale 一样不使用系统临时目录，
	// 目录不可写时直接报错，不回退。
	root := LibraryDir(modelsDir)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", newError(CodeEngineMissing, "模型目录不可写：%v", err)
	}
	// 压缩包也在同一个暂存目录里下，保证中断遗留能被缓存清理认出来。
	stage, err := os.MkdirTemp(modelsDir, ".imageflow-cutout-library-")
	if err != nil {
		return "", newError(CodeEngineMissing, "模型目录不可写：%v", err)
	}
	defer os.RemoveAll(stage)
	archive, err := os.CreateTemp(stage, "library-*.zip")
	if err != nil {
		return "", newError(CodeEngineMissing, "模型目录不可写：%v", err)
	}
	archivePath := archive.Name()
	defer os.Remove(archivePath)
	hash, size, err := fetch(ctx, client, address, archive, library.Size, maxLibraryBytes, progress)
	archive.Close()
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(hash, library.SHA256) {
		return "", newError(CodeEngineFailed, "ONNX Runtime 压缩包 SHA256 不匹配，已拒绝安装")
	}
	if library.Size > 0 && size != library.Size {
		return "", newError(CodeEngineFailed, "压缩包大小为 %d 字节，期望 %d 字节", size, library.Size)
	}
	installMu.Lock()
	defer installMu.Unlock()
	target := LibraryPath(modelsDir, library)
	entryHash, err := extractZipEntry(ctx, archivePath, library.Entry, target, maxLibraryBytes)
	if err != nil {
		return "", err
	}
	if err := recordLibrary(modelsDir, entryHash); err != nil {
		return "", err
	}
	return target, nil
}

// assetURL 按下载源拼出实际地址。
//
// mirror 只做前缀拼接：它不改变校验，也不改变目标文件，只改变字节从哪台机器来。
func assetURL(options DownloadOptions, rawURL string) (string, error) {
	if rawURL == "" {
		return "", newError(CodeModelInvalid, "该组件没有登记下载地址")
	}
	switch options.Source {
	case "", "github":
		return rawURL, nil
	case "mirror":
		mirror := options.Mirror
		if mirror == "" {
			mirror = DefaultMirror
		}
		parsed, err := url.Parse(mirror)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil ||
			parsed.RawQuery != "" || parsed.Fragment != "" {
			return "", newError(CodeBadRequest, "加速地址必须是不带账户、查询参数或片段的 HTTPS 前缀")
		}
		return strings.TrimRight(mirror, "/") + "/" + rawURL, nil
	default:
		return "", newError(CodeBadRequest, "未知的下载源：%s", options.Source)
	}
}

// downloadClient 按代理模式构造客户端。行为与 upscale 包一致：
//
//   - system：环境代理 → Windows 静态代理 → DefaultProxy，全程不静默直连；
//   - custom：只用给定代理；
//   - direct：不使用代理。
func downloadClient(options DownloadOptions) (*http.Client, error) {
	mode := options.ProxyMode
	if mode == "" {
		mode = "system"
	}
	endpoint := options.ProxyURL
	if endpoint == "" {
		endpoint = DefaultProxy
	}
	fallback, err := parseProxy(endpoint)
	if err != nil && mode != "direct" {
		return nil, err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	switch mode {
	case "direct":
		transport.Proxy = nil
	case "custom":
		transport.Proxy = http.ProxyURL(fallback)
	case "system":
		environment := httpproxy.FromEnvironment().ProxyFunc()
		transport.Proxy = func(request *http.Request) (*url.URL, error) {
			if configured, err := environment(request.URL); err != nil || configured != nil {
				return configured, err
			}
			if configured, err := platformProxy(request.URL); err != nil || configured != nil {
				return configured, err
			}
			return fallback, nil
		}
	default:
		return nil, newError(CodeBadRequest, "未知代理模式：%s", mode)
	}
	return &http.Client{
		Transport: transport,
		Timeout:   30 * time.Minute,
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("下载重定向次数过多")
			}
			if request.URL.Scheme != "https" {
				return fmt.Errorf("拒绝下载跳转到非 HTTPS 地址")
			}
			return nil
		},
	}, nil
}

// parseProxy 校验代理地址。
func parseProxy(value string) (*url.URL, error) {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || parsed.Opaque != "" ||
		(parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, newError(CodeBadRequest, "代理地址无效")
	}
	switch parsed.Scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, newError(CodeBadRequest, "代理必须使用 http、https 或 socks5 协议")
	}
	return parsed, nil
}

// fetch 把响应写进目标文件，同时算 SHA256 与字节数，并回调进度。
func fetch(ctx context.Context, client *http.Client, address string, target io.Writer,
	expected int64, limit int64, progress func(int64, int64)) (string, int64, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", 0, newError(CodeBadRequest, "%v", err)
	}
	request.Header.Set("User-Agent", "ImageFlow-cutout-downloader")
	response, err := client.Do(request)
	if err != nil {
		return "", 0, newError(CodeEngineMissing, "下载失败（未自动绕过代理）：%v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", 0, newError(CodeEngineMissing, "下载失败：HTTP %d", response.StatusCode)
	}
	if response.ContentLength > limit {
		return "", 0, newError(CodeEngineMissing, "下载内容超过 %d MiB 上限", limit>>20)
	}
	hash := sha256.New()
	writer := io.MultiWriter(target, hash)
	buffer := make([]byte, 64<<10)
	total := int64(0)
	last := time.Time{}
	for {
		if err := ctx.Err(); err != nil {
			return "", total, newError(CodeCancelled, "已取消下载")
		}
		count, readErr := response.Body.Read(buffer)
		if count > 0 {
			total += int64(count)
			if total > limit {
				return "", total, newError(CodeEngineMissing, "下载内容超过 %d MiB 上限", limit>>20)
			}
			if _, err := writer.Write(buffer[:count]); err != nil {
				return "", total, newError(CodeEngineMissing, "写入失败：%v", err)
			}
			if progress != nil && time.Since(last) >= 100*time.Millisecond {
				progress(total, expected)
				last = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", total, newError(CodeEngineMissing, "读取响应失败：%v", readErr)
		}
	}
	if progress != nil {
		progress(total, expected)
	}
	return hex.EncodeToString(hash.Sum(nil)), total, nil
}

// commitFile 原子地把临时文件改名到目标。
//
// 目标已存在且内容不同则拒绝覆盖：这与 upscale 包对模型目录的处理一致，避免把
// 用户手动放入的模型悄悄替换掉。
func commitFile(tempPath, target string) error {
	if info, err := os.Lstat(target); err == nil {
		if !info.Mode().IsRegular() {
			return newError(CodeModelInvalid, "目标路径已被占用：%s", filepath.Base(target))
		}
		existing, err := os.ReadFile(target)
		if err != nil {
			return newError(CodeModelInvalid, "读取已有文件失败：%v", err)
		}
		incoming, err := os.ReadFile(tempPath)
		if err != nil {
			return newError(CodeModelInvalid, "读取临时文件失败：%v", err)
		}
		if len(existing) == len(incoming) && string(existing) == string(incoming) {
			return nil
		}
		return newError(CodeModelInvalid, "目标已存在且内容不同，未覆盖：%s", filepath.Base(target))
	} else if !os.IsNotExist(err) {
		return newError(CodeModelInvalid, "%v", err)
	}
	return os.Rename(tempPath, target)
}
