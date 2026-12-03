//go:build windows

package cutout

import (
	"net/url"

	"golang.org/x/sys/windows/registry"
)

// platformProxy 读取 Windows 的静态代理配置。
//
// 只认 ProxyEnable + ProxyServer 这一组：PAC、自动检测脚本与 WinHTTP 配置都不解析，
// 与设置页写明的边界一致。读取失败不是错误——交给调用方继续用备用地址。
func platformProxy(target *url.URL) (*url.URL, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return nil, nil
	}
	defer key.Close()
	enabled, _, err := key.GetIntegerValue("ProxyEnable")
	if err != nil || enabled == 0 {
		return nil, nil
	}
	server, _, err := key.GetStringValue("ProxyServer")
	if err != nil || server == "" {
		return nil, nil
	}
	// ProxyServer 允许 "host:port" 或 "http=host:port;https=host:port" 两种形式。
	if index := indexByte(server, '='); index >= 0 {
		server = selectProtocolProxy(server, target.Scheme)
		if server == "" {
			return nil, nil
		}
	}
	parsed, err := url.Parse("http://" + server)
	if err != nil {
		return nil, nil
	}
	return parsed, nil
}

// selectProtocolProxy 从 "http=a;https=b" 里挑出目标协议对应的那一项。
func selectProtocolProxy(spec, scheme string) string {
	best := ""
	for _, part := range splitOn(spec, ';') {
		index := indexByte(part, '=')
		if index < 0 {
			continue
		}
		if equalFold(part[:index], scheme) {
			return part[index+1:]
		}
		if best == "" {
			best = part[index+1:]
		}
	}
	return best
}

func indexByte(text string, b byte) int {
	for i := 0; i < len(text); i++ {
		if text[i] == b {
			return i
		}
	}
	return -1
}

func splitOn(text string, b byte) []string {
	var out []string
	start := 0
	for i := 0; i < len(text); i++ {
		if text[i] == b {
			out = append(out, text[start:i])
			start = i + 1
		}
	}
	return append(out, text[start:])
}
