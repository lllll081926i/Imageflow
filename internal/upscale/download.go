package upscale

import (
	"context"
	"fmt"
	"net/http"

	"github.com/lllll081926i/imageflow-go/internal/netdl"
)

const DefaultModelMirror = "https://ghfast.top/"
const DefaultModelProxy = "http://127.0.0.1:7890"
const maxModelBundleBytes int64 = 128 << 20

type DownloadOptions struct {
	Source    string
	Mirror    string
	ProxyMode string
	ProxyURL  string
}

func downloadClient(options DownloadOptions) (*http.Client, error) {
	return netdl.NewClient(netdl.ProxyOptions{
		ProxyMode:    options.ProxyMode,
		ProxyURL:     options.ProxyURL,
		DefaultProxy: DefaultModelProxy,
	})
}

func DownloadableModels() []Model {
	return UpscaylModels()
}

// ProbeURL resolves one pinned model resource address for the configured
// download source, so connection tests exercise the same URL shape as downloads.
func ProbeURL(options DownloadOptions) (string, error) {
	models := UpscaylModels()
	if len(models) == 0 {
		return "", fmt.Errorf("没有可用的模型资源")
	}
	return resourceURL("models/"+models[0].ParamFile, options)
}

func DownloadModel(ctx context.Context, root, name string, options DownloadOptions, progress func(int64, int64)) (Model, error) {
	return downloadByName(ctx, root, name, options, progress, false)
}

func DownloadComponent(ctx context.Context, root, name string, options DownloadOptions, progress func(int64, int64)) (Model, error) {
	return downloadByName(ctx, root, name, options, progress, true)
}

func downloadByName(ctx context.Context, root, name string, options DownloadOptions, progress func(int64, int64), engine bool) (Model, error) {
	for _, model := range UpscaylModels() {
		if model.Name == name {
			return downloadUpscayl(ctx, root, model, options, progress, engine)
		}
	}
	return Model{}, netModelNotFoundError(name)
}
