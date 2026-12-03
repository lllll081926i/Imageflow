package cutout

import (
	"image"

	"github.com/lllll081926i/imageflow-go/internal/codec"
)

// openImage 用共享解码器打开一张图：EXIF 方向归一、ICC 转 sRGB、尺寸预算都在里面。
// 抠图必须走同一条路径，否则模型看到的颜色与其它工具看到的不一致。
func openImage(path string) (image.Image, error) {
	opened, err := codec.Open(path)
	if err != nil {
		return nil, err
	}
	return opened.Image, nil
}
