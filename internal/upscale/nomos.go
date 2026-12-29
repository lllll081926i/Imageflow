package upscale

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
)

// NomosUni Compact 的原始权重由 Philip Hofmann 按 CC BY 4.0 发布。
// 固定 nesaorg 导出版本，下载后在本地改排为 NCNN 格式，不随应用分发权重。
const Nomos2x = "nomosuni-compact-2x"
const nomosURL = "https://huggingface.co/nesaorg/2xNomosUni_compact_otf_medium_fp32_opset17/resolve/3c01813dc1fc92e43f3a8eed0471a579ccb55104/2xNomosUni_compact_otf_medium_fp32_opset17.onnx"
const nomosBytes = 2412381
const nomosSHA = "69c5d780acf2fa5814ef6eaa76822ab8c5439641d21f2c80be16c0ff5e9c1992"

func downloadNomos(ctx context.Context, client *http.Client, stage string, model Model, options DownloadOptions, progress func(int64, int64)) error {
	file := filepath.Join(filepath.Dir(stage), "compact.onnx")
	if err := downloadResource(ctx, client, file, pinnedResource{path: nomosURL, hash: nomosSHA}, options, progress); err != nil {
		return err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if len(data) != nomosBytes {
		return fmt.Errorf("NomosUni 文件长度不符")
	}
	// 以下偏移只适用于通过上述完整摘要校验的文件。每行依次为卷积核、偏置、PReLU 斜率。
	layers := [][3]int{
		{93, 7076, 7582}, {7991, 155518, 156040}, {156455, 303982, 304506},
		{304921, 452450, 452977}, {453395, 600924, 601452}, {601870, 749399, 749927},
		{750345, 897874, 898402}, {898820, 1046349, 1046877}, {1047295, 1194824, 1195352},
		{1195770, 1343299, 1343827}, {1344245, 1491774, 1492304}, {1492725, 1640254, 1640785},
		{1641206, 1788735, 1789266}, {1789687, 1937216, 1937747}, {1938168, 2085697, 2086228},
		{2086649, 2234178, 2234709}, {2235130, 2382659, 2383190}, {2383611, 2411328, 0},
	}
	weights := make([]byte, 0, 2402680)
	for i, layer := range layers {
		inputs, outputs := 64, 64
		if i == 0 {
			inputs = 3
		}
		if i == len(layers)-1 {
			outputs = 12
		}
		weights = append(weights, 0, 0, 0, 0)
		weights = append(weights, data[layer[0]:layer[0]+inputs*outputs*9*4]...)
		weights = append(weights, data[layer[1]:layer[1]+outputs*4]...)
		if layer[2] != 0 {
			weights = append(weights, data[layer[2]:layer[2]+outputs*4]...)
		}
	}
	if err := os.WriteFile(filepath.Join(stage, model.ParamFile), []byte(nomosGraph), 0600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(stage, model.BinFile), weights, 0600)
}

// pnnx 导出的网络使用 Upscayl 的 data 和 output 名称，由引擎写出时裁定像素范围。
const nomosGraph = `7767517
40 41
Input data 0 1 data
Split splitncnn_0 1 2 data 1 2
Convolution conv_0 1 1 1 3 0=64 1=3 11=3 12=1 13=1 14=1 2=1 3=1 4=1 5=1 6=1728
PReLU prelu_18 1 1 3 4 0=64
Convolution conv_1 1 1 4 5 0=64 1=3 11=3 12=1 13=1 14=1 2=1 3=1 4=1 5=1 6=36864
PReLU prelu_19 1 1 5 6 0=64
Convolution conv_2 1 1 6 7 0=64 1=3 11=3 12=1 13=1 14=1 2=1 3=1 4=1 5=1 6=36864
PReLU prelu_20 1 1 7 8 0=64
Convolution conv_3 1 1 8 9 0=64 1=3 11=3 12=1 13=1 14=1 2=1 3=1 4=1 5=1 6=36864
PReLU prelu_21 1 1 9 10 0=64
Convolution conv_4 1 1 10 11 0=64 1=3 11=3 12=1 13=1 14=1 2=1 3=1 4=1 5=1 6=36864
PReLU prelu_22 1 1 11 12 0=64
Convolution conv_5 1 1 12 13 0=64 1=3 11=3 12=1 13=1 14=1 2=1 3=1 4=1 5=1 6=36864
PReLU prelu_23 1 1 13 14 0=64
Convolution conv_6 1 1 14 15 0=64 1=3 11=3 12=1 13=1 14=1 2=1 3=1 4=1 5=1 6=36864
PReLU prelu_24 1 1 15 16 0=64
Convolution conv_7 1 1 16 17 0=64 1=3 11=3 12=1 13=1 14=1 2=1 3=1 4=1 5=1 6=36864
PReLU prelu_25 1 1 17 18 0=64
Convolution conv_8 1 1 18 19 0=64 1=3 11=3 12=1 13=1 14=1 2=1 3=1 4=1 5=1 6=36864
PReLU prelu_26 1 1 19 20 0=64
Convolution conv_9 1 1 20 21 0=64 1=3 11=3 12=1 13=1 14=1 2=1 3=1 4=1 5=1 6=36864
PReLU prelu_27 1 1 21 22 0=64
Convolution conv_10 1 1 22 23 0=64 1=3 11=3 12=1 13=1 14=1 2=1 3=1 4=1 5=1 6=36864
PReLU prelu_28 1 1 23 24 0=64
Convolution conv_11 1 1 24 25 0=64 1=3 11=3 12=1 13=1 14=1 2=1 3=1 4=1 5=1 6=36864
PReLU prelu_29 1 1 25 26 0=64
Convolution conv_12 1 1 26 27 0=64 1=3 11=3 12=1 13=1 14=1 2=1 3=1 4=1 5=1 6=36864
PReLU prelu_30 1 1 27 28 0=64
Convolution conv_13 1 1 28 29 0=64 1=3 11=3 12=1 13=1 14=1 2=1 3=1 4=1 5=1 6=36864
PReLU prelu_31 1 1 29 30 0=64
Convolution conv_14 1 1 30 31 0=64 1=3 11=3 12=1 13=1 14=1 2=1 3=1 4=1 5=1 6=36864
PReLU prelu_32 1 1 31 32 0=64
Convolution conv_15 1 1 32 33 0=64 1=3 11=3 12=1 13=1 14=1 2=1 3=1 4=1 5=1 6=36864
PReLU prelu_33 1 1 33 34 0=64
Convolution conv_16 1 1 34 35 0=64 1=3 11=3 12=1 13=1 14=1 2=1 3=1 4=1 5=1 6=36864
PReLU prelu_34 1 1 35 36 0=64
Convolution conv_17 1 1 36 37 0=12 1=3 11=3 12=1 13=1 14=1 2=1 3=1 4=1 5=1 6=6912
PixelShuffle pixel_shuffle_36 1 1 37 38 0=2 1=0
Interp interpolate_35 1 1 2 39 0=1 1=2.0 2=2.0 6=0
BinaryOp add_0 2 1 38 39 output 0=0
`
