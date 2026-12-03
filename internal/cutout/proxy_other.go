//go:build !windows

package cutout

import "net/url"

// platformProxy 在非 Windows 平台上没有系统静态代理可读，直接交给调用方的备用地址。
func platformProxy(*url.URL) (*url.URL, error) { return nil, nil }
