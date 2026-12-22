package netdl

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	return parsed
}

func TestValidateMirrorURL(t *testing.T) {
	const target = "https://github.com/upscayl/upscayl/raw/abc/resources/x.bin"
	cases := []struct {
		name        string
		source      string
		mirror      string
		defaultMir  string
		want        string
		wantErrPart string
	}{
		{name: "空来源保持原地址", source: "", want: target},
		{name: "github 保持原地址", source: "github", mirror: "https://ignored.example/", want: target},
		{name: "mirror 空值使用默认前缀", source: "mirror", defaultMir: "https://ghfast.top/", want: "https://ghfast.top/" + target},
		{name: "mirror 自定义前缀去尾斜杠", source: "mirror", mirror: "https://mirror.example/base/", want: "https://mirror.example/base/" + target},
		{name: "mirror 前缀只允许 https", source: "mirror", mirror: "http://mirror.example/", wantErrPart: "HTTPS"},
		{name: "mirror 拒绝账户信息", source: "mirror", mirror: "https://user:pass@mirror.example/", wantErrPart: "HTTPS"},
		{name: "mirror 拒绝查询参数", source: "mirror", mirror: "https://mirror.example/?x=1", wantErrPart: "HTTPS"},
		{name: "mirror 拒绝片段", source: "mirror", mirror: "https://mirror.example/#frag", wantErrPart: "HTTPS"},
		{name: "mirror 拒绝空主机", source: "mirror", mirror: "https:///path", wantErrPart: "HTTPS"},
		{name: "未知来源报错", source: "ftp", wantErrPart: "未知的模型下载源"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ValidateMirrorURL(tc.source, tc.mirror, tc.defaultMir, target)
			if tc.wantErrPart != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErrPart) {
					t.Fatalf("err = %v, want containing %q", err, tc.wantErrPart)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseProxy(t *testing.T) {
	for _, raw := range []string{
		"http://127.0.0.1:7890",
		"https://proxy.example:443",
		"socks5://127.0.0.1:1080",
		"socks5h://127.0.0.1:1080",
		"http://127.0.0.1:7890/",
	} {
		if _, err := ParseProxy(raw); err != nil {
			t.Errorf("ParseProxy(%q) = %v, want nil", raw, err)
		}
	}
	for _, raw := range []string{
		"",
		"127.0.0.1:7890",
		"ftp://127.0.0.1:21",
		"http://",
		"http://127.0.0.1:7890/path",
		"http://127.0.0.1:7890?query=1",
		"http://127.0.0.1:7890#frag",
		"http:127.0.0.1:7890",
	} {
		if _, err := ParseProxy(raw); err == nil {
			t.Errorf("ParseProxy(%q) = nil error, want rejection", raw)
		}
	}
}

func TestNewClientProxyModes(t *testing.T) {
	// 清掉环境代理，避免测试机注入的 HTTP_PROXY 改变系统模式的走向。
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy"} {
		t.Setenv(key, "")
	}
	request := &http.Request{URL: mustParseURL(t, "https://example.com/file.bin")}

	direct, err := NewClient(ProxyOptions{ProxyMode: "direct"})
	if err != nil {
		t.Fatal(err)
	}
	if proxy := direct.Transport.(*http.Transport).Proxy; proxy != nil {
		t.Error("direct 模式不应配置代理函数")
	}

	custom, err := NewClient(ProxyOptions{ProxyMode: "custom", ProxyURL: "http://127.0.0.1:7890"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := custom.Transport.(*http.Transport).Proxy(request)
	if err != nil || got == nil || got.String() != "http://127.0.0.1:7890" {
		t.Errorf("custom 代理 = %v / %v, want http://127.0.0.1:7890", got, err)
	}

	system, err := NewClient(ProxyOptions{ProxyMode: "system", DefaultProxy: "http://127.0.0.1:7890"})
	if err != nil {
		t.Fatal(err)
	}
	got, err = system.Transport.(*http.Transport).Proxy(request)
	if err != nil || got == nil {
		t.Errorf("system 模式在没有任何代理配置时应回落到默认代理，得到 %v / %v", got, err)
	}

	if _, err := NewClient(ProxyOptions{ProxyMode: "custom", ProxyURL: "ftp://bad"}); err == nil {
		t.Error("非法自定义代理地址必须报错")
	}
	if _, err := NewClient(ProxyOptions{ProxyMode: "unknown"}); err == nil {
		t.Error("未知代理模式必须报错")
	}
	if client, err := NewClient(ProxyOptions{ProxyMode: "direct", ProxyURL: "not a url"}); err != nil || client == nil {
		t.Errorf("direct 模式不应解析失效的代理地址：%v", err)
	}
}

func TestNewClientRedirectPolicy(t *testing.T) {
	client, err := NewClient(ProxyOptions{ProxyMode: "direct"})
	if err != nil {
		t.Fatal(err)
	}
	httpsReq := func() *http.Request {
		return &http.Request{URL: mustParseURL(t, "https://example.com/next")}
	}
	if err := client.CheckRedirect(httpsReq(), nil); err != nil {
		t.Errorf("HTTPS 跳转不应被拒绝：%v", err)
	}
	httpReq := &http.Request{URL: mustParseURL(t, "http://example.com/next")}
	if err := client.CheckRedirect(httpReq, nil); err == nil {
		t.Error("跳转到非 HTTPS 必须被拒绝")
	}
	via := make([]*http.Request, 10)
	if err := client.CheckRedirect(httpsReq(), via); err == nil {
		t.Error("超过 10 次重定向必须被拒绝")
	}
}

func TestFetchToFileVerifiesContentAndHash(t *testing.T) {
	payload := bytes.Repeat([]byte("ImageFlow-download-payload-"), 2048)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != "ImageFlow-test" {
			t.Errorf("User-Agent = %q", got)
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	client, err := NewClient(ProxyOptions{ProxyMode: "direct"})
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "download.bin")
	var lastReceived, lastTotal int64
	progressCalls := 0
	hash, err := FetchToFile(context.Background(), client, server.URL+"/x.bin", "ImageFlow-test", dest, int64(len(payload))*2,
		func(received, total int64) { lastReceived, lastTotal = received, total; progressCalls++ })
	if err != nil {
		t.Fatalf("FetchToFile: %v", err)
	}
	if hash != sha256Hex(payload) {
		t.Errorf("hash = %s, want %s", hash, sha256Hex(payload))
	}
	file, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(file, payload) {
		t.Errorf("落盘内容与响应不一致：%d 字节，want %d", len(file), len(payload))
	}
	if progressCalls == 0 || lastReceived != int64(len(payload)) || lastTotal != int64(len(payload)) {
		t.Errorf("进度回调异常：calls=%d received=%d total=%d", progressCalls, lastReceived, lastTotal)
	}
}

func TestFetchToFileRejectsErrors(t *testing.T) {
	client, err := NewClient(ProxyOptions{ProxyMode: "direct"})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()

	t.Run("非 200 状态码", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "boom", http.StatusInternalServerError)
		}))
		defer server.Close()
		_, err := FetchToFile(context.Background(), client, server.URL, "", filepath.Join(dir, "a.bin"), 1024, nil)
		if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
			t.Fatalf("err = %v, want HTTP 500", err)
		}
	})

	t.Run("声明长度超过上限", func(t *testing.T) {
		payload := bytes.Repeat([]byte("a"), 4096)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "4096")
			_, _ = w.Write(payload)
		}))
		defer server.Close()
		_, err := FetchToFile(context.Background(), client, server.URL, "", filepath.Join(dir, "b.bin"), 1024, nil)
		if err == nil || !strings.Contains(err.Error(), "超过上限") {
			t.Fatalf("err = %v, want 超过上限", err)
		}
	})

	t.Run("流式写入超过上限", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			flusher, _ := w.(http.Flusher)
			for i := 0; i < 8; i++ {
				_, _ = w.Write(bytes.Repeat([]byte("b"), 512))
				if flusher != nil {
					flusher.Flush()
				}
			}
		}))
		defer server.Close()
		_, err := FetchToFile(context.Background(), client, server.URL, "", filepath.Join(dir, "c.bin"), 1024, nil)
		if err == nil || !strings.Contains(err.Error(), "超过上限") {
			t.Fatalf("err = %v, want 超过上限", err)
		}
	})

	t.Run("上下文已取消", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := FetchToFile(ctx, client, "https://example.com/x", "", filepath.Join(dir, "d.bin"), 1024, nil)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	})
}

func TestFetchToFileRedirectPolicyOnTLS(t *testing.T) {
	tlsServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/to-http":
			http.Redirect(w, r, "http://example.com/plain", http.StatusFound)
		case "/to-https":
			http.Redirect(w, r, "/final", http.StatusFound)
		case "/final":
			_, _ = w.Write([]byte("ok"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer tlsServer.Close()

	client, err := NewClient(ProxyOptions{ProxyMode: "direct"})
	if err != nil {
		t.Fatal(err)
	}
	// 仅测试环境信任自签证书，保留 NewClient 装配的 CheckRedirect。
	client.Transport = &http.Transport{TLSClientConfig: insecureTLSConfig()}
	dir := t.TempDir()

	if _, err := FetchToFile(context.Background(), client, tlsServer.URL+"/to-https", "", filepath.Join(dir, "ok.bin"), 1024, nil); err != nil {
		t.Errorf("HTTPS → HTTPS 跳转应成功：%v", err)
	}
	_, err = FetchToFile(context.Background(), client, tlsServer.URL+"/to-http", "", filepath.Join(dir, "bad.bin"), 1024, nil)
	if err == nil || !strings.Contains(err.Error(), "非 HTTPS") {
		t.Errorf("HTTPS → HTTP 跳转必须被拒绝，得到 %v", err)
	}
}

func writeZip(t *testing.T, path string, entries []zipEntry) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for _, entry := range entries {
		header := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
		if entry.mode != 0 {
			header.SetMode(entry.mode)
		}
		part, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(entry.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

type zipEntry struct {
	name string
	data []byte
	mode os.FileMode
}

func TestProbeReportsReachability(t *testing.T) {
	client, err := NewClient(ProxyOptions{ProxyMode: "direct"})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead {
			t.Errorf("Probe method = %s, want HEAD", r.Method)
		}
		if r.URL.Path == "/bad" {
			http.Error(w, "nope", http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	code, err := Probe(context.Background(), client, server.URL+"/ok")
	if err != nil || code != 200 {
		t.Fatalf("Probe ok = %d / %v", code, err)
	}
	code, err = Probe(context.Background(), client, server.URL+"/bad")
	if err == nil || code != 404 {
		t.Fatalf("Probe bad = %d / %v, want 404 error", code, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Probe(ctx, client, server.URL+"/ok"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Probe err = %v", err)
	}
}

func TestExtractSingleZipEntry(t *testing.T) {
	payload := []byte("verified model bytes")
	valid := filepath.Join(t.TempDir(), "valid.zip")
	writeZip(t, valid, []zipEntry{{name: "dir/model.onnx", data: payload}})

	dest := filepath.Join(t.TempDir(), "model.onnx")
	size, hash, err := ExtractSingleZipEntry(context.Background(), valid, "dir/model.onnx", dest, 1024)
	if err != nil {
		t.Fatalf("ExtractSingleZipEntry: %v", err)
	}
	if size != int64(len(payload)) || hash != sha256Hex(payload) {
		t.Errorf("size/hash = %d/%s, want %d/%s", size, hash, len(payload), sha256Hex(payload))
	}
	written, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(written, payload) {
		t.Errorf("解包内容不一致：%q %v", written, err)
	}

	duplicate := filepath.Join(t.TempDir(), "duplicate.zip")
	writeZip(t, duplicate, []zipEntry{{name: "a.bin", data: payload}, {name: "a.bin", data: payload}})

	directory := filepath.Join(t.TempDir(), "directory.zip")
	writeZip(t, directory, []zipEntry{{name: "folder", data: nil, mode: os.ModeDir | 0o755}})

	empty := filepath.Join(t.TempDir(), "empty.zip")
	writeZip(t, empty, []zipEntry{{name: "zero.bin", data: nil}})

	large := filepath.Join(t.TempDir(), "large.zip")
	writeZip(t, large, []zipEntry{{name: "big.bin", data: bytes.Repeat([]byte("x"), 2048)}})

	cases := []struct {
		name        string
		archive     string
		entry       string
		maxBytes    int64
		wantErrPart string
	}{
		{name: "缺少条目", archive: valid, entry: "other.onnx", maxBytes: 1024, wantErrPart: "缺少条目"},
		{name: "重复条目", archive: duplicate, entry: "a.bin", maxBytes: 1024, wantErrPart: "条目重复"},
		{name: "非普通文件", archive: directory, entry: "folder", maxBytes: 1024, wantErrPart: "不是普通文件"},
		{name: "零字节条目", archive: empty, entry: "zero.bin", maxBytes: 1024, wantErrPart: "大小异常"},
		{name: "声明大小超限", archive: large, entry: "big.bin", maxBytes: 1024, wantErrPart: "大小异常"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "out.bin")
			_, _, err := ExtractSingleZipEntry(context.Background(), tc.archive, tc.entry, target, tc.maxBytes)
			if err == nil || !strings.Contains(err.Error(), tc.wantErrPart) {
				t.Fatalf("err = %v, want containing %q", err, tc.wantErrPart)
			}
		})
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := ExtractSingleZipEntry(ctx, valid, "dir/model.onnx", filepath.Join(t.TempDir(), "x.bin"), 1024); !errors.Is(err, context.Canceled) {
		t.Errorf("取消后的上下文应直接返回 context.Canceled，得到 %v", err)
	}
}

func TestStreamSHA256(t *testing.T) {
	payload := []byte("stream-hash-input")
	path := filepath.Join(t.TempDir(), "f.bin")
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	size, hash, err := StreamSHA256(path)
	if err != nil {
		t.Fatal(err)
	}
	if size != int64(len(payload)) || hash != sha256Hex(payload) {
		t.Errorf("got %d/%s, want %d/%s", size, hash, len(payload), sha256Hex(payload))
	}
	if _, _, err := StreamSHA256(filepath.Join(t.TempDir(), "missing.bin")); err == nil {
		t.Error("不存在的文件必须报错")
	}
}

func TestCommitFileVerified(t *testing.T) {
	payload := []byte("verified-bytes")
	sum := sha256Hex(payload)

	t.Run("全新安装移动暂存文件", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "staged.bin")
		dst := filepath.Join(dir, "nested", "installed.bin")
		if err := os.WriteFile(src, payload, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := CommitFileVerified(src, dst, int64(len(payload)), sum); err != nil {
			t.Fatalf("CommitFileVerified: %v", err)
		}
		got, err := os.ReadFile(dst)
		if err != nil || !bytes.Equal(got, payload) {
			t.Errorf("目标内容异常：%q %v", got, err)
		}
		if _, err := os.Stat(src); !os.IsNotExist(err) {
			t.Errorf("安装后暂存文件仍存在：%v", err)
		}
	})

	t.Run("已存在且一致时复用", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "staged.bin")
		dst := filepath.Join(dir, "installed.bin")
		if err := os.WriteFile(src, payload, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, payload, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := CommitFileVerified(src, dst, int64(len(payload)), sum); err != nil {
			t.Fatalf("一致目标不应报错：%v", err)
		}
		if _, err := os.Stat(src); err != nil {
			t.Errorf("复用目标时不应删除暂存文件：%v", err)
		}
	})

	t.Run("已存在但内容不一致时拒绝覆盖", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "staged.bin")
		dst := filepath.Join(dir, "installed.bin")
		existing := []byte("different-bytes")
		if err := os.WriteFile(src, payload, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, existing, 0o600); err != nil {
			t.Fatal(err)
		}
		err := CommitFileVerified(src, dst, int64(len(payload)), sum)
		if err == nil || !strings.Contains(err.Error(), "未覆盖") {
			t.Fatalf("err = %v, want 未覆盖", err)
		}
		got, _ := os.ReadFile(dst)
		if !bytes.Equal(got, existing) {
			t.Errorf("拒绝覆盖时目标被改动：%q", got)
		}
	})

	t.Run("同大小但哈希不同时拒绝覆盖", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "staged.bin")
		dst := filepath.Join(dir, "installed.bin")
		tampered := append([]byte(nil), payload...)
		tampered[0] = 'V'
		if err := os.WriteFile(src, payload, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, tampered, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := CommitFileVerified(src, dst, int64(len(payload)), sum); err == nil {
			t.Error("同大小但哈希不同的已有文件必须被拒绝")
		}
	})
}

func TestContextReaderStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	reader := ContextReader{Ctx: ctx, Reader: strings.NewReader("data")}
	buf := make([]byte, 8)
	if n, err := reader.Read(buf); err != nil || n != 4 {
		t.Fatalf("首次读取 = %d / %v", n, err)
	}
	cancel()
	if _, err := reader.Read(buf); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消后读取 = %v, want context.Canceled", err)
	}
}

// 保证 io.Reader 接口实现关系不会被意外破坏。
var _ io.Reader = ContextReader{}

// insecureTLSConfig 只在测试里信任 httptest 的自签证书。
func insecureTLSConfig() *tls.Config { return &tls.Config{InsecureSkipVerify: true} }
