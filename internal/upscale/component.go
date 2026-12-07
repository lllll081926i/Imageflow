package upscale

import "path/filepath"

func ComponentDownloadSupported() bool {
	_, err := upscaylEngineResources()
	return err == nil
}

func ComponentEnginePath(root string) string {
	if root == "" {
		return ""
	}
	return filepath.Join(root, "engine", "realesrgan-ncnn-vulkan.exe")
}
