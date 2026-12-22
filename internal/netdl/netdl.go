package netdl

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/net/http/httpproxy"
)

// ProxyOptions 描述下载代理配置。
type ProxyOptions struct {
	ProxyMode    string
	ProxyURL     string
	DefaultProxy string
}

// ContextReader 让 io.Reader 在读入前检查上下文是否已取消。
type ContextReader struct {
	Ctx    context.Context
	Reader io.Reader
}

func (r ContextReader) Read(p []byte) (int, error) {
	if err := r.Ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

// ValidateMirrorURL 校验自定义镜像前缀并返回拼接 targetURL 后的完整地址。
func ValidateMirrorURL(source, mirror, defaultMirror, targetURL string) (string, error) {
	switch source {
	case "", "github":
		return targetURL, nil
	case "mirror":
		if mirror == "" {
			mirror = defaultMirror
		}
		parsed, err := url.Parse(mirror)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return "", fmt.Errorf("加速地址必须为不带账户、查询参数或片段的 HTTPS 前缀")
		}
		return strings.TrimRight(mirror, "/") + "/" + targetURL, nil
	default:
		return "", fmt.Errorf("未知的模型下载源：%s", source)
	}
}

// ParseProxy 验证 http/https/socks5 代理地址。
func ParseProxy(raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.Opaque != "" || parsed.Path != "" && parsed.Path != "/" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, fmt.Errorf("代理地址无效")
	}
	switch parsed.Scheme {
	case "http", "https", "socks5", "socks5h":
		return parsed, nil
	default:
		return nil, fmt.Errorf("代理必须使用 http、https 或 socks5 协议")
	}
}

// NewClient 按代理模式构造限制为 HTTPS 重定向的 HTTP 客户端。
func NewClient(opts ProxyOptions) (*http.Client, error) {
	mode := opts.ProxyMode
	if mode == "" {
		mode = "system"
	}
	endpoint := opts.ProxyURL
	if endpoint == "" {
		endpoint = opts.DefaultProxy
	}
	fallback, err := ParseProxy(endpoint)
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
		envProxy := httpproxy.FromEnvironment().ProxyFunc()
		transport.Proxy = func(req *http.Request) (*url.URL, error) {
			if cfg, err := envProxy(req.URL); err != nil || cfg != nil {
				return cfg, err
			}
			if cfg, err := platformProxy(req.URL); err != nil || cfg != nil {
				return cfg, err
			}
			return fallback, nil
		}
	default:
		return nil, fmt.Errorf("未知代理模式：%s", mode)
	}
	return &http.Client{
		Transport: transport,
		Timeout:   30 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("下载重定向次数过多")
			}
			if req.URL.Scheme != "https" {
				return fmt.Errorf("拒绝下载跳转到非 HTTPS 地址")
			}
			return nil
		},
	}, nil
}

// Probe checks that address is reachable through client (and its proxy). It
// accepts any 2xx/3xx response and returns the HTTP status code. Servers that
// reject HEAD with 405/501 are retried once with a one-byte ranged GET.
func Probe(ctx context.Context, client *http.Client, address string) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	probe := func(method string, ranged bool) (int, error) {
		req, err := http.NewRequestWithContext(ctx, method, address, nil)
		if err != nil {
			return 0, err
		}
		req.Header.Set("User-Agent", "ImageFlow-connection-test")
		if ranged {
			req.Header.Set("Range", "bytes=0-0")
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			return resp.StatusCode, fmt.Errorf("服务器返回 HTTP %d", resp.StatusCode)
		}
		return resp.StatusCode, nil
	}
	code, err := probe(http.MethodHead, false)
	if err == nil || (code != http.StatusMethodNotAllowed && code != http.StatusNotImplemented) {
		return code, err
	}
	return probe(http.MethodGet, true)
}

// FetchToFile 将 HTTPS 响应流式写入 destPath，同时计算 SHA256 与节流进度回调。
func FetchToFile(ctx context.Context, client *http.Client, address, userAgent, destPath string, maxBytes int64, progress func(received, total int64)) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", err
	}
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载失败（未自动绕过代理）：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载返回 HTTP %d", resp.StatusCode)
	}
	if maxBytes > 0 && resp.ContentLength > maxBytes {
		return "", fmt.Errorf("下载文件超过上限（%d MiB）", maxBytes>>20)
	}
	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	defer out.Close()

	hash := sha256.New()
	var r io.Reader = ContextReader{Ctx: ctx, Reader: resp.Body}
	if maxBytes > 0 {
		r = io.LimitReader(r, maxBytes+1)
	}
	buf := make([]byte, 64<<10)
	var received int64
	var lastNotice time.Time
	for {
		n, readErr := r.Read(buf)
		if n > 0 {
			received += int64(n)
			if maxBytes > 0 && received > maxBytes {
				return "", fmt.Errorf("下载文件超过上限（%d MiB）", maxBytes>>20)
			}
			if _, err := out.Write(buf[:n]); err != nil {
				return "", err
			}
			hash.Write(buf[:n])
			if progress != nil && time.Since(lastNotice) >= 100*time.Millisecond {
				progress(received, resp.ContentLength)
				lastNotice = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", readErr
		}
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	if progress != nil {
		progress(received, resp.ContentLength)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// ExtractSingleZipEntry 从 ZIP 压缩包提取唯一匹配的条目到 destPath，并返回其大小和 SHA256。
func ExtractSingleZipEntry(ctx context.Context, archivePath, wantEntry, destPath string, maxBytes int64) (int64, string, error) {
	if err := ctx.Err(); err != nil {
		return 0, "", err
	}
	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		return 0, "", err
	}
	defer archive.Close()

	var match *zip.File
	for _, candidate := range archive.File {
		if candidate.Name == wantEntry {
			if match != nil {
				return 0, "", fmt.Errorf("压缩包条目重复：%s", wantEntry)
			}
			match = candidate
		}
	}
	if match == nil {
		return 0, "", fmt.Errorf("压缩包缺少条目：%s", wantEntry)
	}
	if !match.Mode().IsRegular() {
		return 0, "", fmt.Errorf("压缩包条目不是普通文件：%s", wantEntry)
	}
	if match.UncompressedSize64 == 0 || (maxBytes > 0 && match.UncompressedSize64 > uint64(maxBytes)) {
		return 0, "", fmt.Errorf("压缩包条目大小异常：%s", wantEntry)
	}
	in, err := match.Open()
	if err != nil {
		return 0, "", err
	}
	defer in.Close()

	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, "", err
	}
	defer out.Close()

	hash := sha256.New()
	var r io.Reader = ContextReader{Ctx: ctx, Reader: in}
	if maxBytes > 0 {
		r = io.LimitReader(r, maxBytes+1)
	}
	written, copyErr := io.Copy(io.MultiWriter(out, hash), r)
	if closeErr := out.Close(); copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		return 0, "", copyErr
	}
	if maxBytes > 0 && written > maxBytes {
		return 0, "", fmt.Errorf("解压内容超过大小上限：%s", wantEntry)
	}
	if written != int64(match.UncompressedSize64) {
		return 0, "", fmt.Errorf("压缩包条目大小与声明不符：%s", wantEntry)
	}
	return written, hex.EncodeToString(hash.Sum(nil)), nil
}

// StreamSHA256 流式计算文件字节数与十六进制 SHA256。
func StreamSHA256(path string) (int64, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, f)
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(hash.Sum(nil)), nil
}

// CommitFileVerified 把暂存文件 src 安装到 dst；若 dst 已存在且大小与 SHA256 一致则复用，不一致则拒绝覆盖。
func CommitFileVerified(src, dst string, wantSize int64, wantSHA256 string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	info, err := os.Lstat(dst)
	if err == nil {
		if info.Size() == wantSize {
			_, existingHash, hashErr := StreamSHA256(dst)
			if hashErr == nil && strings.EqualFold(existingHash, wantSHA256) {
				return nil
			}
		}
		return fmt.Errorf("目标文件已存在且内容不一致，未覆盖：%s", dst)
	}
	if !os.IsNotExist(err) {
		return err
	}
	return os.Rename(src, dst)
}
