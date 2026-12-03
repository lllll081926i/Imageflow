package cutout

import (
	"image"
	"image/png"
	"os"
)

// savePNG 是测试专用的写盘辅助：引擎输出走 codec.Save，测试夹具不需要那套参数。
func savePNG(img image.Image, path string) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return png.Encode(file, img)
}

// readPNG 是测试专用的读盘辅助。
func readPNG(path string) (image.Image, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return png.Decode(file)
}
