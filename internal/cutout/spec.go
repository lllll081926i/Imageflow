// Package cutout 把一张图变成透明背景 PNG，全部推理在本机完成。
//
// 分工：onnx 张量调用由 internal/onnxrt 负责，本包只负责「每个模型怎么喂、怎么读」。
// 新增一个模型 = 在规格表里加一条，不改推理桥。
//
// 档位设计遵循两条原则：
//
//  1. **少而精**。每个档位只放一个当时最好的模型，不堆同质候选：同档两个模型只会
//     让用户犹豫，而它们的质量差异远小于档位之间的差异。
//  2. **通用与专用分开**。人像专用模型在毛发、皮肤边缘上明显好于通用模型，但遇到
//     商品、动物、风景会退化成拆人脸；反过来通用模型抠人像会吃掉头发丝。两者都
//     必须存在，靠界面的「用途」标签引导选择，而不是让用户自己猜。
//
// 档位与实测依据（2026-12 本机实测，见 docs/licenses/COMPONENTS.md）：
//
//	轻量   u2netp          320×320    4.4 MB   约 0.2 秒   通用
//	均衡   silueta         320×320   42.1 MB   约 0.5 秒   通用
//	高精度 birefnet-lite  1024×1024 213.6 MB   约 10 秒     通用
//	人像   u2net-human-seg 320×320  167.8 MB   约 0.7 秒   人像专用
//
// 耗时是 480×360 输入、本机 CPU、带默认羽化与去白边下的实测值。1024 输入的高精度档
// 比 320 输入慢一个数量级，因为它要跑十倍以上的卷积，这与精度是同一件事的两面。
package cutout

import (
	"fmt"
	"sort"
	"strings"
)

// Normalization 说明一个模型的输入归一化方式。
//
// 这不是可以随手改的细节：ImageNet 均值方差只适用于 ImageNet 预训练主干。U²-Net
// 系列官方实现是「除以整图最大像素值，再按均值方差标准化」，照抄 ImageNet 参数
// 会得到近黑或近白的蒙版。
type Normalization int

const (
	// NormalizeU2Net 是 U²-Net 系列（u2netp / u2net / silueta / u2net_human_seg）
	// 的官方预处理：x = rgb / max(rgb)，再按 ImageNet 均值方差标准化。
	NormalizeU2Net Normalization = iota
	// NormalizeSimple 是 x = rgb / 255，按 ImageNet 均值方差标准化。
	// IsNet 系列（isnet-general-use / isnet-anime）与 BiRefNet 用它。
	NormalizeSimple
)

// OutputMode 说明输出的蒙版如何从张量读出。
//
// 三种模式全部来自实测，不是推断：
//
//	u2netp / silueta / u2net_human_seg / isnet-general-use / modnet
//	    值域已落在 [0,1]（模型自带 sigmoid），直读即可。
//	birefnet-lite
//	    输出是未激活 logits，实测值域 [-23.3, 19.0]，必须过 sigmoid。
type OutputMode int

const (
	// OutputUnitRange 表示输出已经是 0–1 的蒙版，直读并夹取。
	OutputUnitRange OutputMode = iota
	// OutputSigmoid 表示输出是未激活 logits，需要过 sigmoid。
	OutputSigmoid
)

// Tier 是模型档位。界面按档位排序，用户按「要多快」或「要多准」选。
type Tier int

const (
	// TierLight 是最快的档：适合大量图片、体积敏感。
	TierLight Tier = iota
	// TierBalanced 是默认档：质量与速度的折中。
	TierBalanced
	// TierQuality 是高精度档：复杂背景、镂空物体、产品图。
	TierQuality
	// TierPortrait 是人像专用档。
	TierPortrait
	TierFine
)

// Label 返回档位在界面上的名字。
func (t Tier) Label() string {
	switch t {
	case TierLight:
		return "轻量"
	case TierBalanced:
		return "均衡"
	case TierQuality:
		return "高精度"
	case TierFine:
		return "超精细"
	case TierPortrait:
		return "人像"
	}
	return "未知"
}

// Spec 是一个抠图模型的使用规格。
type Spec struct {
	// Name 是稳定标识，也是模型目录名与下载清单的键。
	Name string
	// Label 是界面上显示的名字。
	Label string
	// Tier 是档位。
	Tier Tier
	// Purpose 说明它擅长什么。界面直接展示，避免用户拿人像模型抠商品。
	Purpose string
	// Size 是模型文件字节数，下载进度和状态卡都用它。
	Size int64
	// SHA256 是模型文件的固定摘要。空哈希表示「未登记」，一律拒绝运行。
	SHA256 string
	// License 是权重许可与来源说明，界面与 COMPONENTS 表共用。
	License string
	// URL 是固定下载地址，不含镜像前缀。
	URL string
	// Side 是模型输入的方形边长。IsNet 与 BiRefNet 是 1024，U²-Net 系列是 320。
	Side int
	// Normalization 见 Normalization 的说明。
	Normalization Normalization
	// Output 见 OutputMode 的说明。
	Output OutputMode
	// Note 是一行使用提示，例如「首次使用需下载 214 MB」。
	Note string
}

// specs 是唯一的模型表。顺序就是界面上的顺序：由快到准，人像专档在最后。
//
// 哈希全部来自本机官方 HTTPS 下载实测（2026-12），与 upscale 包的记录口径一致：
// 它不是上游签名，也不等于再分发许可已获批。发布前必须按
// docs/licenses/COMPONENTS.md 登记。
var specs = []Spec{
	{
		Name:    "u2netp",
		Label:   "u2netp",
		Tier:    TierLight,
		Purpose: "通用 / 商品图 / 批量",
		// 4,574,861 字节。
		Size:          4574861,
		SHA256:        "309c8469258dda742793dce0ebea8e6dd393174f89934733ecc8b14c76f4ddd8",
		License:       "U-2-Net 权重，Apache-2.0；ONNX 导出由 danielgatis/rembg 发布",
		URL:           "https://github.com/danielgatis/rembg/releases/download/v0.0.0/u2netp.onnx",
		Side:          320,
		Normalization: NormalizeU2Net,
		Output:        OutputUnitRange,
		Note:          "体积最小、速度最快，复杂边缘偏糙",
	},
	{
		Name:    "silueta",
		Label:   "Silueta",
		Tier:    TierBalanced,
		Purpose: "通用 / 默认推荐",
		// 44,173,029 字节。U²-Net 的精简优化版。
		Size:          44173029,
		SHA256:        "75da6c8d2f8096ec743d071951be73b4a8bc7b3e51d9a6625d63644f90ffeedb",
		License:       "U-2-Net 系列权重，Apache-2.0；ONNX 导出由 danielgatis/rembg 发布",
		URL:           "https://github.com/danielgatis/rembg/releases/download/v0.0.0/silueta.onnx",
		Side:          320,
		Normalization: NormalizeU2Net,
		Output:        OutputUnitRange,
		Note:          "体积与精度平衡，通用场景首选",
	},
	{
		Name:    "birefnet-lite",
		Label:   "BiRefNet-lite",
		Tier:    TierQuality,
		Purpose: "通用 / 复杂背景 / 镂空物体",
		// 224,005,088 字节。1024 输入，实测输出是 logits。
		Size:          224005088,
		SHA256:        "5600024376f572a557870a5eb0afb1e5961636bef4e1e22132025467d0f03333",
		License:       "BiRefNet 权重与代码，MIT（维护者在 upstream issue #316 确认）",
		URL:           "https://huggingface.co/onnx-community/BiRefNet_lite-ONNX/resolve/main/onnx/model.onnx",
		Side:          1024,
		Normalization: NormalizeSimple,
		Output:        OutputSigmoid,
		Note:          "首次使用需下载 214 MB，单张约 10 秒（1024 输入）",
	},
	{
		Name:    "u2net-human-seg",
		Label:   "U²-Net 人像",
		Tier:    TierPortrait,
		Purpose: "人像专用 / 头发与皮肤边缘",
		// 175,997,641 字节。专为人像训练的 U²-Net 变体。
		Size:          175997641,
		SHA256:        "01eb6a29a5c4d8edb30b56adad9bb3a2a0535338e480724a213e0acfd2d1c73c",
		License:       "U-2-Net 系列权重，Apache-2.0；ONNX 导出由 danielgatis/rembg 发布",
		URL:           "https://github.com/danielgatis/rembg/releases/download/v0.0.0/u2net_human_seg.onnx",
		Side:          320,
		Normalization: NormalizeU2Net,
		Output:        OutputUnitRange,
		Note:          "只对人像有效，商品与动物会退化",
	},
	{
		Name: "ben3", Label: "BEN3", Tier: TierFine,
		Purpose: "精细轮廓 / 细枝与镂空",
		Size:    434057333,
		SHA256:  "798ff57f5cd8eef08eb8475f663369644ace44af14e2f3f261146e2322379af2",
		URL:     "https://huggingface.co/Crealika/BEN3-ONNX/resolve/39eec8b229faabf547c4952993288dcf81dc3309/ben3.onnx",
		License: "PramaLLC BEN3，Crealika 单蒙版导出，MIT 及 Meta DINOv3 许可",
		Side:    1024, Normalization: NormalizeSimple, Output: OutputUnitRange,
		Note: "使用 DINOv3 编码器，适用其许可与用途限制",
	},
}

// Models 返回全部模型规格的副本，避免调用方改到注册表。
func Models() []Spec {
	out := make([]Spec, len(specs))
	copy(out, specs)
	return out
}

// Downloadable 返回可以下载的模型（URL 与哈希都已登记），按档位升序。
func Downloadable() []Spec {
	out := make([]Spec, 0, len(specs))
	for _, spec := range specs {
		if spec.Downloadable() {
			out = append(out, spec)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Tier < out[j].Tier })
	return out
}

// Find 按名称查找规格。名称不区分大小写。
func Find(name string) (Spec, bool) {
	for _, spec := range specs {
		if strings.EqualFold(spec.Name, name) {
			return spec, true
		}
	}
	return Spec{}, false
}

// Downloadable 报告该规格能否下载：地址与固定哈希都必须就位。
//
// 空哈希等于「未经审查的权重」，按 ADR-006 的口径一律不放行，这条规则在这里
// 落成代码，而不是靠文档约定。
func (s Spec) Downloadable() bool { return s.URL != "" && s.SHA256 != "" }

// runnable 报告该规格能否运行。
func (s Spec) runnable() error {
	if !s.Downloadable() {
		return fmt.Errorf("模型 %s 尚未登记下载地址与固定哈希", s.Name)
	}
	if s.Side <= 0 || s.Side%32 != 0 {
		return fmt.Errorf("模型 %s 的输入边长 %d 无效：必须是 32 的正整数倍", s.Name, s.Side)
	}
	return nil
}

// DefaultModel 是首次打开页面时选中的模型：均衡档，质量与速度折中。
//
// 不选轻量档：默认档决定了用户对功能的第一印象，而 u2netp 的毛边在第一次使用
// 时就会被看出来。也不选高精度档：首次要下 214 MB，太慢。
func DefaultModel() Spec {
	for _, spec := range Downloadable() {
		if spec.Tier == TierBalanced {
			return spec
		}
	}
	models := Downloadable()
	if len(models) == 0 {
		return Spec{}
	}
	return models[0]
}

// ByTier 返回某个档位下的全部模型。
func ByTier(tier Tier) []Spec {
	out := make([]Spec, 0, 2)
	for _, spec := range specs {
		if spec.Tier == tier && spec.Downloadable() {
			out = append(out, spec)
		}
	}
	return out
}
