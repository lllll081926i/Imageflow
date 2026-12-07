//go:build windows

package netdl

import (
	"net/url"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// platformProxy 读取 Windows 的静态代理配置（仅 ProxyEnable + ProxyServer）。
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
	scheme := "http://"
	if strings.ContainsRune(server, '=') {
		best := ""
		matched := ""
		bestProto := ""
		for _, part := range strings.Split(server, ";") {
			proto, addr, ok := strings.Cut(part, "=")
			if !ok {
				continue
			}
			if strings.EqualFold(proto, target.Scheme) {
				matched = addr
				break
			}
			if best == "" {
				best = addr
				bestProto = proto
			}
		}
		if matched != "" {
			server = matched
		} else {
			server = best
			if strings.EqualFold(bestProto, "socks") {
				scheme = "socks5://"
			}
		}
		if server == "" {
			return nil, nil
		}
	}
	parsed, err := url.Parse(scheme + server)
	if err != nil {
		return nil, nil
	}
	return parsed, nil
}
