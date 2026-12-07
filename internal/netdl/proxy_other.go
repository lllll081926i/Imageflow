//go:build !windows

package netdl

import "net/url"

func platformProxy(*url.URL) (*url.URL, error) { return nil, nil }
