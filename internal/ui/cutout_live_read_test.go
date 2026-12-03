package ui

import (
	"image"
	"os"
	"strings"

	"github.com/lllll081926i/imageflow-go/internal/codec"
)

// readImage 用共享解码器读一张图，测试导出结果用。
func readImage(path string) (image.Image, error) {
	opened, err := codec.Open(path)
	if err != nil {
		return nil, err
	}
	return opened.Image, nil
}

var _ = os.Stat
var _ = strings.HasSuffix
