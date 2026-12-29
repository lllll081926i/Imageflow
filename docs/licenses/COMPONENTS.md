# 外部组件与许可证登记（TECH-07 / M0-06）

> **状态：基线登记，不是完整分发审查。** 下表逐项记录构建产物实际使用的每个外部依赖、二进制与权重。任何新增依赖、二进制或模型在进入发布产物之前必须补齐本表；未登记项视为发布阻断。
>
> 本文件的结论边界：**Go 模块的许可证可从上游仓库核对；随包分发的可执行文件与模型权重必须由发布方单独确认再分发权利。** 本文件不构成法律意见。

## 1. 直接依赖（`require` 块）

| 模块 | 版本 | 用途 | 许可证（上游仓库） | 是否随包分发 | 备注 |
|---|---|---|---|---|---|
| `github.com/egoist/mygo` | v1.0.0-beta.18 | 原生 GUI、窗口、对话框、shell、更新 | 见上游仓库 LICENSE | 是（编译进主程序） | 版本由 `go.mod` 锁定；升级必须同步本表 |
| `github.com/disintegration/imaging` | v1.6.2 | 缩放、裁剪、旋转、翻转、模糊 | MIT | 是 | 几何内核主力 |
| `github.com/ebitengine/purego` | v0.11.3 | 加载 jpegli / webp / avif / heic / onnxruntime 动态库 | Apache-2.0 | 是 | 直接依赖；不引入 cgo |
| `golang.org/x/image` | v0.47.0 | `draw` 插值、`bmp`/`tiff` 编解码、`font`/`opentype`/`sfnt` 字体渲染 | BSD-3-Clause | 是 | 字体渲染路径 |
| `github.com/gen2brain/jpegli` | v0.4.2 | JPEG 编码（量化表优化） | MIT（绑定层）+ BSD（libjpegli） | 是 | 通过 `ebitengine/purego` 调用 |
| `github.com/gen2brain/webp` | v0.6.4 | WebP 静态与动画读写 | MIT（绑定层）+ BSD（libwebp） | 是 | 需登记 libwebp 版本 |
| `github.com/gen2brain/avif` | v0.6.0 | AVIF 读写 | MIT（绑定层）+ BSD（libavif/AOM） | 是 | 需登记 libavif/AOM 版本 |
| `github.com/gen2brain/heic` | v0.7.2 | HEIF 解码 | MIT（绑定层）；后端分别核验 | 是 | 默认尝试系统 libheif 动态库，失败使用内嵌 Rust heic 0.1.6 WASM；不内嵌 libheif |
| `github.com/gen2brain/h264` | v0.1.3 | H.264 解码（MP4 转 GIF） | MIT | 是（编译进主程序） | 纯 Go，零传递依赖，无 cgo |
| `github.com/gen2brain/demux` | v0.1.2 | MP4/MOV 容器解复用 | MIT | 是（编译进主程序） | 纯 Go，零传递依赖，无 cgo |
| `github.com/kettek/apng` | v0.0.0-20250827064933-2bb5f5fcf253 | APNG 读写 | 见上游仓库 LICENSE | 是 | 动画容器 |
| `github.com/sergeymakinen/go-ico` | v1.0.0 | ICO 多尺寸读写 | MIT | 是 | 图标生成 |
| `github.com/rwcarlsen/goexif` | v0.0.0-20190401172101-9e8deecbddbd | EXIF 方向与元数据 | BSD-2-Clause | 是 | 方向归一路径 |
| `github.com/tetratelabs/wazero` | v1.12.0 | WASM 运行时（LCMS） | Apache-2.0 | 是 | 色彩管理执行环境 |
| `github.com/pdfcpu/pdfcpu` | v0.16.4 | PDF 生成与加密（冻结功能） | Apache-2.0 | 是 | LEG-01，不扩展 |
| `github.com/signintech/gopdf` | v0.38.4 | PDF 排版（冻结功能） | MIT | 是 | LEG-01，不扩展 |
| `github.com/boolean-maybe/go-resvg` | v0.0.2 | SVG 栅格化 | 见上游仓库 LICENSE | 是 | 只读 SVG |
| `golang.org/x/net` | v0.62.0 | 下载代理与 HTTP 传输（含 pdfcpu 使用） | BSD-3-Clause | 是 | 直接依赖 |
| `golang.org/x/sys` | v0.50.0 | Windows 系统代理与平台调用 | BSD-3-Clause | 是 | 直接依赖 |

## 2. 间接依赖（`require` 第二块）

| 模块 | 版本 | 引入者 | 许可证（上游） |
|---|---|---|---|
| `github.com/ProtonMail/go-crypto` | v1.4.1 | mygo 构建工具（不编译进主程序） | BSD-3-Clause |
| `github.com/clipperhouse/uax29/v2` | v2.7.0 | pdfcpu | MIT |
| `github.com/cloudflare/circl` | v1.6.2 | mygo 构建工具（不编译进主程序） | BSD-3-Clause |
| `github.com/go-text/typesetting` | v0.3.5 | pdfcpu | MIT / BSD 混合 |
| `github.com/hhrutter/tiff` | v1.0.7 | pdfcpu | BSD-3-Clause |
| `github.com/klauspost/compress` | v1.20.5 | mygo 构建工具（不编译进主程序） | BSD-3-Clause |
| `github.com/mattn/go-runewidth` | v0.0.31 | pdfcpu | MIT |
| `github.com/phpdave11/gofpdi` | v1.0.14-0.20211212211723-1f10f9844311 | gopdf | MIT |
| `github.com/pkg/errors` | v0.8.1 | pdfcpu | BSD-2-Clause |
| `github.com/sergeymakinen/go-bmp` | v1.0.0 | go-ico | MIT |
| `github.com/ulikunitz/xz` | v0.5.15 | mygo 构建工具（不编译进主程序） | BSD-3-Clause |
| `go.digitalxero.dev/rpm` | v0.3.4 | mygo 构建工具（不编译进主程序） | MIT |
| `github.com/xdg-go/stringprep` | v1.0.4 | pdfcpu | Apache-2.0 |
| `go.yaml.in/yaml/v3` | v3.0.5 | pdfcpu | MIT / Apache-2.0 |
| `golang.org/x/crypto` | v0.59.0 | pdfcpu | BSD-3-Clause |
| `golang.org/x/text` | v0.44.0 | 多处 | BSD-3-Clause |

## 3. 随包分发的二进制

| 文件 | 位置 | 版本 | SHA256 | 许可证 | 备注 |
|---|---|---|---|---|---|
| `oxipng.exe` | `internal/pngopt/assets/` | 见上游发布 | `421ce9013342db4a2d9ee6c595adc673d4fe0c69bb0b5c6b9a8794c83226093d` | MIT | Windows 打包内嵌；运行时由 `bundled_windows_amd64.go` 校验哈希后再执行；非 Windows 走外部检测（`external.go`），不随包分发 |
| `lcms.wasm` | `internal/colorprofile/wasm/` | Little CMS（WASM 构建） | 构建时嵌入，哈希由 `go:embed` 保证内容一致 | MIT | 通过 wazero 执行；用于 ICC 转换 |

## 3.1 内嵌图标资源（Kubai Icons）

界面图标来自 [Kubai Icons](https://icons.kubai.design/) 线性风格。上游 MyGo 包 v0.30.0（`github.com/kubai087/kubai-icons/packages/mygo/line`）针对 MyGo 1.0 之前 API，与当前 MyGo 1.0 beta.18 不兼容，因此将运行时（`bend.go`、`cut.go`、`icon.go`、`line.go`、`motion.go`）与所用 89 个图标的压缩数据（`icons_gen.go`）内嵌到 `internal/kubai/`，仅重写视图接入层（`internal/icons/`）。不新增 Go 模块依赖。

| 文件 | 来源 | 许可证 | 备注 |
|---|---|---|---|
| `internal/kubai/*.go` | kubai-icons packages/mygo v0.30.0（MIT） | MIT，见 `internal/kubai/LICENSE` | 仅适配 MyGo 1.0 绘制接入，未改变图形与动效算法 |
| `internal/kubai/icons_gen.go` | Kubai Icons 线性图标（v0.30.0） | MIT，见 `internal/kubai/licenses/kubai-icons.txt` | 89 个图标的路径数据；含文本图标的字形轮廓来自 Go 字体，见 `internal/kubai/licenses/go-fonts.txt` |

## 4. 测试与文档素材

| 文件 | 许可证 / 来源 | 用途 |
|---|---|---|
| `internal/codec/testdata/color/cmyk.jpeg` | 仓库自带，见同目录 `README.md` 与 `LICENSE-GO` | CMYK ICC 输入回归 |
| `internal/codec/testdata/color/hlg10.avif`、`pq10.avif` | 仓库自带 | HDR10 色调映射回归 |
| `internal/colorprofile/profiles/*.icc` | 同目录 `LICENSE`（Little CMS 附带配置文件） | sRGB、Display P3、CGATS001 回归 |

## 5. 模型权重（不随包分发）

`internal/upscale` 的 `UpscaylModels()` 登记 8 个模型的固定 SHA256（Upscayl v2.15.0 的七个模型和 NomosUni Compact）。基础安装包**不包含**任何 AI 权重与推理引擎：

- 用户点击「一键下载」后，下载器从固定 HTTPS 资源获取引擎与模型，先核验固定 SHA256 再安装；哈希不符拒绝安装。页面不提供手动可信清单。
- 固定哈希只用于校验下载结果，不表示基础包内已包含权重。
- `DownloadableModels()` 的固定哈希不等于本机已安装文件；本机文件仍需通过大小与 SHA256 校验才会被接受。

| 名称 | 用途 | 原生倍率 | 权重许可证 | 引擎许可证 | 哈希登记 | 再分发审查 |
|---|---|---|---|---|---|---|
| `upscayl-standard-4x` | 照片 / 通用 | 4× | 见上游模型说明，须核对 | AGPL-3.0（Upscayl 组件，独立进程） | 下载器已登记固定哈希 | 不随安装包分发 |
| `upscayl-lite-4x` | 照片 / 低显存快速处理 | 4× | 同上 | 同上 | 下载器已登记固定哈希 | 不随安装包分发 |
| `hfa2k-4x` | 照片 / 保留细节 | 4× | 同上 | 同上 | 下载器已登记固定哈希 | 不随安装包分发 |
| `remacri-4x` | 照片 / 纹理细节 | 4× | 同上 | 同上 | 下载器已登记固定哈希 | 不随安装包分发 |
| `ultramix-balanced-4x` | 照片 / 均衡增强 | 4× | 同上 | 同上 | 下载器已登记固定哈希 | 不随安装包分发 |
| `ultrasharp-4x` | 照片 / 锐化细节 | 4× | 同上 | 同上 | 下载器已登记固定哈希 | 不随安装包分发 |
| `digital-art-4x` | 插画 / 动漫 | 4× | 同上 | 同上 | 下载器已登记固定哈希 | 不随安装包分发 |
| `nomosuni-compact-2x` | 照片与大图 | 2× | Philip Hofmann，[CC BY 4.0](https://creativecommons.org/licenses/by/4.0/) | 同上 | 原始与转换后双重 SHA256 校验 | 不随安装包分发 |

[2xNomosUni_compact_otf_medium](https://github.com/Phhofm/models/releases/tag/2xNomosUni_compact_otf_medium) 由 Philip Hofmann 发布。ImageFlow 使用 [nesaorg 的 ONNX 导出](https://huggingface.co/nesaorg/2xNomosUni_compact_otf_medium_fp32_opset17/tree/3c01813dc1fc92e43f3a8eed0471a579ccb55104)，在本地重排浮点权重、适配输入输出名称，将末端像素裁定交给 Upscayl。原始摘要为 `69c5d780acf2fa5814ef6eaa76822ab8c5439641d21f2c80be16c0ff5e9c1992`，生成文件按参数、权重顺序合并摘要为 `9789d2ebbe35ad85c24e046748c6b070681fd4535fc7346ab2bd713281424d08`。

引擎源码位于 Upscayl 固定提交 `4f39acfc6f88260d105920a64deff8431d5e1544`。项目许可证不替代对具体权重的授权核对，不在此声称已取得权重再分发许可。

**高风险项（标红）**：

1. **HEIC 后端区分**：上游 README 与 `lib/Cargo.toml` 确认默认回退为 Rust heic 0.1.6 WASM，而非内嵌 libheif。系统存在 libheif 时会动态加载；不得把绑定层 MIT 当作所有后端许可证，也不得把系统库误记为内嵌库。
2. **权重分发边界**：当前安装包、便携包和更新包不含模型权重或 AI 引擎；未来若内置分发，必须另行完成具体权重授权审核，不能用哈希校验代替。
3. **`Upscayl/upscayl-ncnn` 为 AGPL-3.0**：若接入，其独立进程运行**不自动**消除 AGPL 义务；必须另行审查，且不得作为默认引擎。

## 6. 离线抠图组件（`internal/cutout`，不随包分发）

抠图走 `internal/onnxrt` + ONNX Runtime，不引入 cgo（通过 `ebitengine/purego` 动态加载）。与 §5 一样的口径：

- 基础安装包**不包含** ONNX Runtime 动态库与任何抠图权重。
- 用户点「一键下载」时，动态库与模型从固定 HTTPS 地址下载，**先校验固定 SHA256 再安装**；哈希不匹配即拒绝，不写入目标路径。
- 模型目录下已有内容且与新文件不同时**拒绝覆盖**。

**目录布局与 AI 高清放大完全同构**，两者共用一个 `models/` 根目录：

```
models/
  onnxruntime-1.20.0/onnxruntime.dll     # 运行库，对应 upscale 的 upscayl-<commit>/
  u2netp/u2netp.onnx                     # 模型，对应 upscale 的 <model>/<model>.param
  cutout-manifest.json                   # 抠图自己的安装记录（与 imageflow-models.json 并列）
  upscayl-4f39acfc6f88/…                 # 既有的 AI 放大引擎
  upscayl-standard-4x/…                  # 既有的 AI 放大模型
```

两边只共用根目录与下载源/代理设置，**不共用清单**：抠图记 `cutout-manifest.json`，放大记 `imageflow-models.json`。下载暂存也放在根目录下的 `.imageflow-cutout-*`，能被「设置 → 缓存」识别并清理中断遗留。

### 6.1 运行库

| 组件 | 版本 | 打包来源 | 包 SHA256 | 许可证 | 分发状态 |
|---|---|---|---|---|---|
| ONNX Runtime | 1.20.0 | NuGet 官方包 `Microsoft.ML.OnnxRuntime` | `36dbafacb1bc532e92d02371bd70582a61105872561fc9982314854d1c7ebf72` | MIT | 不随包分发；用户按需下载 |

包内实际取出的文件：Windows x64 为 `runtimes/win-x64/native/onnxruntime.dll`（`52f8ebe8f08f369a44fed6d1cb680c7c89169795e1c2949ee25b88b538ef0948`，11,567,648 字节），Windows arm64 为 `runtimes/win-arm64/native/onnxruntime.dll`。Linux 与 macOS 的包结构不同，尚未登记，代码里明确返回「暂不支持」而不是给一个下载不下来的地址。

### 6.2 模型权重

五个模型对应五个档位。哈希全部来自本机官方 HTTPS 下载实测（2026-12）。

| 档位 | 模型 | 用途 | 输入 | 文件大小 | SHA256 | 权重许可证 |
|---|---|---|---|---|---|---|
| 轻量 | `u2netp` | 通用 / 商品图 / 批量 | 320×320 | 4,574,861 | `309c8469258dda742793dce0ebea8e6dd393174f89934733ecc8b14c76f4ddd8` | Apache-2.0（U-2-Net） |
| 均衡 | `silueta` | 通用 / 默认推荐 | 320×320 | 44,173,029 | `75da6c8d2f8096ec743d071951be73b4a8bc7b3e51d9a6625d63644f90ffeedb` | Apache-2.0（U-2-Net 系列） |
| 高精度 | `birefnet-lite` | 通用 / 复杂背景 / 镂空物体 | 1024×1024 | 224,005,088 | `5600024376f572a557870a5eb0afb1e5961636bef4e1e22132025467d0f03333` | MIT（BiRefNet） |
| 人像 | `u2net-human-seg` | 人像 / 头发与皮肤边缘 | 320×320 | 175,997,641 | `01eb6a29a5c4d8edb30b56adad9bb3a2a0535338e480724a213e0acfd2d1c73c` | Apache-2.0（U-2-Net 系列） |
| 超精细 | `ben3` | 细枝和镂空 | 1024×1024 | 434,057,333 | `798ff57f5cd8eef08eb8475f663369644ace44af14e2f3f261146e2322379af2` | MIT 及 DINOv3 许可 |

[PramaLLC BEN3](https://huggingface.co/PramaLLC/BEN3) 使用 [Crealika 单蒙版 ONNX](https://huggingface.co/Crealika/BEN3-ONNX/tree/39eec8b229faabf547c4952993288dcf81dc3309)。该模型使用 Meta DINOv3 编码器，适用 [DINOv3 许可](https://github.com/facebookresearch/dinov3/blob/6876159a11b4df116f30f667f8c9888617df0751/LICENSE.md) 的分发、贸易管制与用途限制。用户从上游按需下载。若再分发需遵守上述条款并附带协议。U²-Net 系列来自 danielgatis/rembg，BiRefNet-lite 来自 onnx-community。项目许可证不替代对具体权重的授权核对，不在此声称已取得权重再分发许可。

#### 实测的输入与输出规格

这些数字决定了预处理与后处理，不能凭文档或直觉推测：

| 模型 | 输入形状 | 输出形状 | 输出值域 | 后处理 | 归一化 |
|---|---|---|---|---|---|
| `u2netp` | `[1,3,320,320]` | `[1,1,320,320]` | `[0,1]` | 直读 | U²-Net（先除以最大值） |
| `silueta` | `[1,3,320,320]` | `[1,1,320,320]` | `[0,1]` | 直读 | U²-Net |
| `birefnet-lite` | `[1,3,1024,1024]` | `[1,1,1024,1024]` | `[-23.3, 19.0]` | sigmoid | ImageNet |
| `u2net-human-seg` | `[1,3,320,320]` | `[1,1,320,320]` | `[0,1]` | 直读 | U²-Net |
| `ben3` | `[1,3,1024,1024]` | `[1,1,1024,1024]` | `[0,1]` | 已选择候选并做 sigmoid，直读 | ImageNet |

实测耗时（本机 CPU，480×360 输入，带默认羽化与去白边）：轻量 0.21 s、均衡 0.45 s、人像 0.59 s、高精度 9.7–10.4 s。高精度档慢一个数量级，因为 1024 输入的运算量是 320 的十倍以上。

内存约束：抠图每像素需要同时持有原图 NRGBA、结果 NRGBA、Alpha 蒙版与羽化缓冲，峰值超过 17 B/px。因此单张输入上限为 2000 万像素（约 5500×3600，峰值约 340 MB），明显低于项目共用的 6400 万像素输出预算（那个预算在抠图上会是 1.1 GB）。超限时直接报出实际尺寸与上限，不静默降采样。

切换模型时释放空闲会话。实测 BEN3 和 BiRefNet-lite 的推理峰值均可达到数 GB。

#### 评估过但未采用的模型

| 模型 | 不采用原因 |
|---|---|
| `u2net`（完整版，176 MB） | 与 Silueta 同为 320 输入，质量接近但体积四倍，档位重复 |
| `isnet-general-use`（179 MB） | 1024 输入质量好，但与 BiRefNet-lite 同档位且边缘不如它，只保留一个 |
| `isnet-anime`（176 MB） | 动漫专用，实测在合成图上输出接近全黑；目标用户面窄，暂不占档位 |
| `modnet`（25.9 MB） | 动态输入形状，人像档已由 `u2net-human-seg` 覆盖；两者质量相近，只留一个 |
| **RMBG-1.4** | 默认许可为**非商用**，与本项目的 MIT 发布口径冲突 |
| MobileSAM / EdgeSAM（点选抠图） | 需 encoder + decoder 两段，尚未登记可验证的 ONNX 导出哈希；未登记即不放行 |

## 7. 已知缺口

- 编解码后端（libjpegli / libwebp / libavif / AOM / Rust heic WASM）的完整版本与哈希尚未逐项登记到本表；系统动态加载的 libheif 不随包分发。
- 字体使用系统已安装字体，不随包分发；字体许可由用户系统承担，界面不内嵌字体文件。
- 六平台构建的产物哈希与签名清单由 CI 记录，不在本文件重复登记。
- 抠图的交互式点选分割尚未接入。ONNX Runtime 目前只登记了 Windows amd64/arm64 的包摘要，Linux 与 macOS 需要各自的 nupkg 摘要。

