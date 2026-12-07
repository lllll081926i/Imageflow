package upscale

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestComponentLiveDownload(t *testing.T) {
	if os.Getenv("IMAGEFLOW_COMPONENT_LIVE") != "1" {
		t.Skip("需显式启用组件联网验收")
	}
	root := os.Getenv("IMAGEFLOW_COMPONENT_LIVE_DIRECTORY")
	if root == "" {
		t.Fatal("必须指定独立验收目录")
	}
	root = filepath.Join(root, "models")
	model, err := DownloadComponent(context.Background(), root, DownloadableModels()[0].Name, DownloadOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	environment := Detect(EnginePathForModel(root, model), root)
	if !environment.Available {
		t.Fatal(environment.Reason)
	}
	verified := false
	for _, status := range environment.Models {
		if status.Name == model.Name && status.HashOK && status.Installed {
			verified = true
		}
	}
	if !verified {
		t.Fatal("下载的模型未通过校验")
	}
	input := os.Getenv("IMAGEFLOW_COMPONENT_LIVE_INPUT")
	if input == "" {
		t.Fatal("必须指定推理验收输入")
	}
	report, err := Run(context.Background(), Request{
		EnginePath: EnginePathForModel(root, model), ModelsRoot: root, Model: model.Name,
		InputPath: input, OutputPath: filepath.Join(root, "acceptance-output.png"),
		Scale: 2, Tile: 64, GPU: 0, Format: "png",
	})
	if err != nil || report.Width <= 0 || report.Height <= 0 {
		t.Fatalf("自动安装后的真实推理失败：%v", err)
	}
	t.Logf("真实 GPU 输出：%d×%d", report.Width, report.Height)
	t.Logf("组件下载、引擎启动和模型校验通过：%s", root)
}
