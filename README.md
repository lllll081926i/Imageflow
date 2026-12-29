# ImageFlow

一站式桌面图片工具。批量压缩、转换、裁剪、加水印、拼接和导出 PDF，在一个窗口中完成。

[![最新版本](https://img.shields.io/github/v/release/lllll081926i/Imageflow?label=版本)](https://github.com/lllll081926i/Imageflow/releases/latest)
[![许可证](https://img.shields.io/github/license/lllll081926i/Imageflow)](LICENSE)

**[下载最新版](https://github.com/lllll081926i/Imageflow/releases/latest)** · [反馈问题](https://github.com/lllll081926i/Imageflow/issues)

## 下载与安装

在 [Releases](https://github.com/lllll081926i/Imageflow/releases/latest) 中选择与系统、处理器匹配的文件。`amd64` 表示 Intel / AMD 64 位，`arm64` 表示 ARM 64 位。

| 系统 | 下载选择 |
| --- | --- |
| Windows | `imageflow-setup-版本号-架构.exe` 安装包；也可下载便携 ZIP，解压后运行 `ImageFlow.exe` |
| Linux | 下载对应架构的 `.deb` 或 `.tar.gz`；压缩包中提供 `install.sh` |

Windows x64 已内置 PNG 压缩引擎。其他平台使用 PNG 压缩前，需安装 [OxiPNG](https://github.com/oxipng/oxipng) 并将其加入 `PATH`。

从 v3.3.3 起暂停 macOS 云端构建。Mac 用户仍可下载 [v3.3.2 的 Intel 或 Apple Silicon 版本](https://github.com/lllll081926i/Imageflow/releases/tag/v3.3.2)。该版本未经 Apple 开发者签名和公证，系统可能要求在“隐私与安全性”中允许打开。

## 功能

| 工具 | 能力 |
| --- | --- |
| 图片压缩 | JPG、PNG、WebP、AVIF；质量调整、目标体积上限（KB 二分搜索）、纯 Go PNG 有损量化（TinyPNG 模式）、自动选最小格式、无损压缩 |
| 格式转换 | 输出 JPG、PNG、WebP、AVIF、TIFF、BMP、ICO；支持 SVG 1×–4× 矢量直出、WebP 无损与可选保留元数据 |
| 尺寸调整 | 按比例、长边、短边或指定尺寸缩放，支持「不放大原图」、4 种重采样算法与多尺寸预设 |
| 图片裁剪 | 常用比例、自定义比例、九宫格取景、逐张保留裁剪框、自动去留白/透明边、透明圆角和填充 |
| 宫格切图 | 预览分割线与编号，将图片切为 2×2 至 5×5 宫格，保留边缘像素 |
| 图片布局 | 自定义切图行列，可先居中裁成正方形 |
| 图片拼图 | 1–16 张预设模板与自定义网格，画布比例、边距、背景色/图、逐格取景（含左右镜像与上下翻转）、按住 Shift 拖动格子换序、文字/箭头/方框/圆圈标注（可选中拖动编辑）、平铺水印；默认无接缝，可切到有接缝；可交互预览；全部合成一张 / 每 N 张一张；一键复制到剪贴板；参数持久保存 |
| 长图拼接 | 横向或纵向拼接，设置间距、背景和边框。滚动截图支持逐条开关接缝去重 |
| 批量水印 | 文本与图片 / SVG Logo 水印、动态批量变量（`{filename}` `{date}` `{dims}` `{index}`）、系统字体、加粗、对齐、旋转、平铺、描边和投影 |
| 色彩提取 | 提取主题色和 2–16 色调色板。色板名称用于 CSS 变量及导出文件名前缀。右键色块可应用到水印或截图背景 |
| 图标生成 | 多尺寸 PNG、ICO、favicon、纯 Go macOS `.icns`、PWA `site.webmanifest` 和内嵌 PNG 的 SVG |
| 转 PDF | 纸张尺寸（含自适应图片尺寸）、方向、边距、内嵌画质、拼版翻页预览、点击拼版选图、密码加密和图片提取 |
| GIF 工具 | 帧导出、倒放、往返（Boomerang）、变速、缩放、压缩、多图合成动图（GIF / APNG / WebP），以及 **MP4 → GIF** |
| 富文本制图 | 结构表单与 **Markdown 排版**（标题、正文、列表、引用、分割线、代码块和配图），支持中文换行与多套配色 |
| 基础编辑 | 旋转、翻转、任意角度、画布与九宫锚点、边框、圆角、投影、模糊/锐化、灰度/反相；参数快照撤销与重做 |
| 自由布局 | 图片 / 文字 / 形状图层画布，位置尺寸、旋转、圆角、不透明度、锁定与隐藏、层级调整、内置模板、吸附与对齐。保存 .iflow 工程时一并打包图片素材 |
| 图片标注 | 矩形、圆形、箭头、直线、画笔、文字、编号、高亮、马赛克、模糊与**安全遮盖**（不可逆像素覆盖） |
| 截图美化 | macOS / 浏览器窗口外壳装饰、8 套渐变预设、留白、图片/外框圆角、阴影扩散与浓度、描边、常用画布比例 |
| 专业调色 | 一键自动调色、曝光（线性光）、亮度、对比、高光/阴影、白/黑色阶、饱和度、自然饱和度、色温/色调、色阶、曲线中点、3D `.cube` LUT |
| 滤镜效果 | 黑白、反相、复古、暖/冷色、胶片暖调、双色调、色差故障、柔光辉光、移轴虚化、半调网点、胶片颗粒、暗角、高斯/运动模糊、锐化、浮雕、边缘检测、素描、像素化、减色 |
| 图片对比 | 共享对比组件，PSNR、SSIM、最大/平均通道差、差异图与**误差热力图**；尺寸不一致时可选对齐方式 |
| 图像分析 | R/G/B/亮度/Alpha 直方图、过曝与纯黑像素、半透明像素、不同颜色数、采样范围标注 |
| 像素画 / 点阵 | 2–64 色或灰阶、Game Boy / PICO-8 / 墨水屏调色板、严格黑白、Bayer / Floyd–Steinberg / Atkinson 抖动、阈值与反相、1×–8× 锐利放大，可选**真正的 1-bit PNG 编码** |
| 表情包制作 | 上下字幕、白边配文顶栏、居中大字、对话气泡四种模板；支持透明主体贴纸白边、微信/TG/DC 规格、PNG/JPG 静态导出与动图按帧区间加字 |
| EXIF / 隐私脱敏 | 检视 EXIF 相机参数、XMP 与 GPS 经纬度隐私风险（JPEG / PNG / WebP 容器均支持），批量队列隐私预检，纯 Go 无损剥离 JPEG / PNG / WebP 元数据且保留 ICC 色彩配置；非无损格式重编码前给出画质提示 |
| 重复图查重 | 并行 SHA-256 精确查重与 64-bit 感知哈希（dHash）视觉相似聚类，逐组选定保留图。相似组需主动选择，移出队列后可撤销 |
| 批量工作流 | 内存级无损串联裁边、裁剪、缩放、圆角、滤镜、水印、美化与压缩去 EXIF，内置 4 套常用配方，支持分步预览和复用单工具的兼容参数 |
| AI 高清放大 | 可选的本地 Upscayl 推理组件；基础包不包含引擎与模型 |
| 智能抠图 | 可选的本地抠图组件，支持透明 PNG、纯 Go 实时换底、证件照与 6 寸冲印排版、贴纸描边与投影；基础包不包含运行库与模型 |

首页按 Ctrl/Cmd+K 聚焦搜索。输入工具名称或「改大小」「打码」等关键词，用上下方向键选择后按回车打开。点击「全部工具」浏览完整列表。通过「自定义」或右键菜单最多固定 6 项，空位按本次运行的使用顺序和默认推荐补足。侧栏支持分组折叠和长按拖动排序。

点击「打开图片」或拖入图片和文件夹，将素材加入共享队列。「打开工程」读取 .iflow 画布工程。点击快捷配方可载入批量工作流，检查参数后再导出。

首页湖景跟随本地时间，06:00 起为白天，17:00 起为晚霞，19:00 起为星夜。看板娘沿用应用图标里的角色。点击头顶、左右脸颊、脸部中央、照片或纸船可触发不同回应。连续点击同一部位可看到更多表情。聚焦插画后按空格键可轮换 12 种表情。右上角调色盘可在本次运行中选择装扮或恢复「跟随时段」。导入图片后，相框可显示当前预览图的本地缩略图。动画跟随系统辅助功能偏好。

工具页可拖入文件或文件夹。按状态筛选后，主按钮显示整批处理数量。支持逐图导出的工具可仅处理筛选结果、仅导出当前图或重试失败项。切换工具会清除筛选。用结果替换队列时，程序先检查全部输出，遇到缺失或不可读的文件会保留原队列。宫格切图和多尺寸导出可一次接续多张结果。

预览与队列按任务和输入数量分配空间。批量水印的「适配当前图」会根据当前图片调整字号和边距，并将这组参数用于整批图片。图片对比可直接拖图到左右两栏，或使用队列的前两张。通用预览支持在指针处缩放，点击百分比复位。聚焦预览后按住空格可暂看原图。分屏对比要求预览和原图宽高比相近。图片压缩支持编码预览和超限筛选。选择工作流的中间步骤只影响预览，导出始终执行完整流程。自由布局工程内嵌图片，打开时按内容摘要复用本机用户缓存中的素材，素材总量上限为 512 MB。字体沿用本机配置。

界面支持明暗主题。侧栏宽度和工作区同步变化。切页、选中指示和进度更新使用局部动效。实际帧率取决于设备和负载。界面图标使用 [Kubai Icons](https://icons.kubai.design/)。

## 开始使用

1. 在左侧侧边栏选择工具，或在首页搜索、点选工具卡片。
2. 拖入图片或文件夹，也可使用文件选择按钮。
3. 点击缩略图或文件行切换预览。在预览区域使用 `←` / `↑` 查看上一张，使用 `→` / `↓` 查看下一张。
4. 调整参数和输出目录，开始处理。

压缩使用 jpegli、OxiPNG、libwebp 和 libavif。同格式压缩未减小文件时，保存原始文件副本。压缩页只处理静态图片，动画请使用 GIF 工具。

MP4 转 GIF 在 GIF 工具页：拖入 `.mp4` / `.m4v` / `.mov` 后页面自动切到「视频转 GIF」，默认 12 fps、最长边 360px，输出格式锁定为 GIF。解码用纯 Go 的 H.264 解码器，**不需要 ffmpeg、不需要 cgo**。只支持 H.264（Baseline / Main / High）编码的视频；H.265、AV1 会明确报错。帧数上限随输出尺寸联动（480×510 约 130 帧，缩到 339×360 后约 262 帧；绝对上限 500 帧 / 1200 万像素），超出时界面会直接给出可用的帧率。目前**只支持 MP4 → GIF 单向**：反向需要纯 Go H.264 编码器与 MP4 封装，两者都尚未达到可交付的可靠性，因此不提供反向转换。

GIF 体积受画面内容、输出尺寸、帧率和差分编码影响。视频选区在后台抽样编码，分别估算首帧和后续差分帧。画面变化剧烈时，估算值与实际文件大小可能有较大偏差。

色彩处理支持 RGB、CMYK、灰度 ICC 配置，以及 PNG、AVIF、HEIF 的部分色彩描述。PQ / HLG HDR 输入会映射为 SDR。HEIF 当前受解码器限制，使用 8 位精度。

专业调色按 **8 位工作空间**处理：曝光在线性光中计算，其余参数在 sRGB 编码值上处理，页面会明确标注这一点。像素画的「严格黑白像素」与「真正 1-bit PNG 编码」是两个独立选项；勾选 1-bit 时输出格式只能是 PNG。

AI 高清放大是可选组件：在 AI 页选择模型后点击「一键下载」，自动安装引擎和模型。下载源在设置页选择普通 GitHub 或国内加速；两种源均校验固定 SHA256 并自动登记记录，无需选择路径或手动导入清单。内置目录提供 Upscayl v2.15.0 的七个 4× 模型与 NomosUni Compact 原生 2× 模型，支持 1–16×、双重推理、自定义宽度和 PNG/JPEG/WebP 输出。一键下载提供 Windows x64、Linux x64、macOS 组件；除 Windows x64 外的平台尚未完成原生推理验收。未安装时其余工具正常使用。

处理完成后，拖动预览中的竖向手柄。左侧显示原图，右侧显示结果。滚轮缩放，右键拖动平移，双击放大页画布复位。抠图启用自动裁边、证件照、贴纸描边或投影时，画幅可能变化，可用「原图」单独查看。

放大前会检查目标尺寸和各轮原生画布。选择 2× 或中间图超限时，可按页面提示切换到 NomosUni Compact。该模型由 Philip Hofmann 发布，采用 CC BY 4.0 许可。程序下载固定版本的 ONNX 权重后在本地转换为 NCNN，校验原始和生成文件。需要后处理时先写无损 PNG，最后一次编码到目标格式。

智能抠图同样是可选组件，走 ONNX Runtime，**不需要 cgo、不需要部署 Python 环境**。页面上的「一键下载」一次装完 ONNX Runtime 1.20.0 运行库与所选模型，两者都校验固定 SHA256，哈希不符即拒绝安装。与 AI 高清放大共用同一个 `models/` 目录与同一套下载源/代理设置，布局也一致：运行库在 `models/onnxruntime-1.20.0/`，模型在 `models/<模型名>/<模型名>.onnx`。

模型分五档，耗时随硬件和图片内容变化。

| 档位 | 模型 | 用途 | 输入 | 体积 | 实测耗时 |
| --- | --- | --- | --- | --- | --- |
| 轻量 | u2netp | 通用 / 商品图 / 批量 | 320×320 | 4.4 MB | 约 0.2 s |
| 均衡（默认） | Silueta | 通用 / 默认推荐 | 320×320 | 42.1 MB | 约 0.5 s |
| 高精度 | BiRefNet-lite | 通用 / 复杂背景 / 镂空物体 | 1024×1024 | 213.6 MB | 约 10 s |
| 超精细 | BEN3 | 细枝、轮廓、镂空 | 1024×1024 | 413.9 MiB | 约 7–9 s |
| 人像 | U²-Net 人像 | 人像专用 / 头发与皮肤边缘 | 320×320 | 167.8 MB | 约 0.7 s |

BEN3 使用 Crealika 单蒙版导出，含 Meta DINOv3 编码器。使用前阅读 [DINOv3 许可与用途限制](https://github.com/facebookresearch/dinov3/blob/6876159a11b4df116f30f667f8c9888617df0751/LICENSE.md)。建议预留 5 GB 可用内存。

抠图默认输出透明 PNG。纯色与渐变换底支持 PNG、JPEG 和 WebP。「保留」和「擦除」按原图坐标修整当前图片，可撤销。「蒙版」仅影响预览。笔迹仅在当前会话内保留，不随参数预设保存。预览和导出可复用同一份原始蒙版，造型在笔迹与羽化之后应用。

两条资源约束：

- **单张不超过 2000 万像素**（约 5500×3600）。抠图每像素要同时持有原图、结果、蒙版与羽化缓冲，峰值超过 17 B/px；项目共用的 6400 万像素输出预算在抠图上会是 1.1 GB。超限时明确报出实际尺寸与上限，不静默降采样。
- **会话缓存只保留当前模型**。1024 输入的模型运行时可能占用数 GB 内存。切换模型后需要重新加载。当前只登记了 Windows amd64/arm64 的运行库包摘要，其它平台明确提示暂不支持。各模型的实测输入形状与输出值域见 [`COMPONENTS.md`](docs/licenses/COMPONENTS.md)。

在「设置 → AI 模型下载」选择默认下载源、加速前缀和代理，然后保存设置。设置页不再显示编解码能力、模型目录、引擎路径或模型目录介绍。默认使用系统代理：优先环境代理，其次 Windows 静态代理，未找到配置时使用 `http://127.0.0.1:7890`。可改为自定义代理或不使用代理。代理失败不会自动直连；PAC 和非 Windows 原生代理配置不解析。

模型默认保存在 `ImageFlow.exe` 所在目录的 `models/`：安装版随安装目录，便携版随便携目录。下载暂存也放在该目录，不使用系统临时目录或用户数据目录。默认目录以相对路径保存，移动便携目录后跟随程序。升级后首次正常启动，自动将旧三个 Real-ESRGAN 模型的已知文件、旧引擎和对应登记记录移入模型目录下的 `.trash/legacy-*`；同时检查旧配置目录下的 `models/`。不提供旧模型兼容，不处理自定义模型和未知文件。目录不可写时明确报错，不自动回退。安装在 C 盘时，模型仍会占用 C 盘；需要避免时应将程序安装或解压到其他盘。

- 普通 GitHub：`https://github.com/upscayl/upscayl/raw/4f39acfc6f88260d105920a64deff8431d5e1544/resources/` 下的固定资源。
- 国内加速：在同一资源地址前加 `https://ghfast.top/`。

国内加速使用第三方服务，「直连」指文件下载地址，不表示绕过所选代理。两种来源执行相同校验。引擎与运行库按文件摘要验证，模型按 `.param` / `.bin` 拼接摘要验证。Upscayl 组件使用 AGPL-3.0，源代码见上述固定提交；权重许可须核对上游。功能对照与未完成验收项以本节说明为准。

AI 结果提供滑动对比：左侧原图、右侧实际结果。向左拖动竖线显示更多结果，向右拖动显示更多原图；滚轮缩放，右键或中键拖动平移，双击复位。图片队列支持列表、网格、紧凑三种排列。高级选项包含本地自定义模型导入、参数重置、跳过预览、完成通知与本地统计。所有统计均留在本机。

「设置 → 缓存」统计缩略图、临时原图、内置压缩工具和下载暂存的磁盘容量，提供一键清理。正在使用的粘贴原图保留到应用实际退出；关闭到托盘不算退出。粘贴输入保存在程序模型目录的 `.clipboard/session-*`，异常退出遗留的临时图片和下载暂存在下次启动时清理超过 24 小时的文件。默认导出到程序旁的 `outputs/`，不将结果放入临时原图目录。清理不删除模型、用户源文件、导出结果、未知文件和旧模型回收目录。缩略图与内置压缩工具使用系统缓存目录，清理后按需重新生成。

拼图画布已支持按住 Shift 拖动格子换序；其余既有计划项均已在 3.3.x 交付，见 [`CHANGELOG.md`](CHANGELOG.md)。

## 从源码运行

ImageFlow 3 使用 Go 和 [MyGo](https://github.com/egoist/mygo) 构建原生界面。依赖版本由 `go.mod` 和 `go.sum` 锁定。

安装 Go 1.27.4 或兼容的更新版本，然后执行：

```bash
git clone https://github.com/lllll081926i/Imageflow.git
cd Imageflow
go run .
```

在 Windows PowerShell 中也可执行 `./dev.ps1`，编译并启动开发版。

构建当前平台的发布包：

```bash
go tool mygo build
```

Windows 安装包使用 NSIS，MyGo 在缺少 NSIS 时会自动下载。仅构建可执行程序时，使用 `go tool mygo build -skip-installer`。macOS 的签名、公证和 DMG 制作需要 macOS 环境。

签名更新包需要在构建环境中设置 `MYGO_UPDATER_PRIVATE_KEY`，其内容必须与 `mygo.json` 中的更新公钥匹配。私钥不得提交到仓库。

更换应用图标时，先把新图放到 `internal/iconkit/assets/logo.png`，再依次重建：

```bash
go run ./cmd/imageflow-marks   # 重写 internal/brand/marks/ 的七张成品方图
go run ./cmd/imageflow-icon    # 重写 resources/ 的安装包图标与全套 PNG
```

运行时二进制只嵌入成品尺寸，不会携带源图或重采样器。

## 命令行批处理

```bash
# 转换为 WebP
go run ./cmd/imageflow-batch -tool convert -format webp -quality 85 ./photos

# 保持原格式压缩
go run ./cmd/imageflow-batch -tool compress -quality 80 ./photos

# 无损 WebP 压缩
go run ./cmd/imageflow-batch -tool compress -format webp -lossless ./photos

# 添加水印
go run ./cmd/imageflow-batch -tool watermark -text "ImageFlow" ./photos

# 拼图：三张合成 16:9，默认无接缝
go run ./cmd/imageflow-batch -tool collage -preset 3-t1b2 -aspect 16:9 -margin 24 ./photos

# 拼图：带接缝（间距 12 + 圆角 8）与平铺水印
go run ./cmd/imageflow-batch -tool collage -preset 3-t1b2 -seam -gap 12 -radius 8 -watermark "ImageFlow" ./photos
```

使用 `go run ./cmd/imageflow-batch -h` 查看参数。支持 `convert`、`resize`、`grid`、`layout`、`stitch`、`watermark`、`palette`、`pdf`、`gif`、`richtext`、`compress`、`collage`、`pipeline`、`metadata`、`dedupe` 共 15 个工具；`-conflict rename|skip|overwrite`、`-concurrency 1-64`、`-target-kb`、`-resize-mode/-resize-value`、`-stitch-direction/-smart-overlap/-trim-header/-trim-footer`、`-pdf-layout/-page-size/-landscape/-password/-page-numbers`、`-recipe` 等参数控制输出与行为。裁剪、图标生成、拼图的可视化取景与多尺寸预设仍从桌面界面使用。

## 开发与验证

界面交互、对比度、布局与回归约束由 `go test ./internal/ui/` 下的测试用例固化。当前 AI 页不再提供手动可信清单，基础包仍不包含推理引擎和权重。

```bash
go test ./...
go vet ./...
go tool mygo vet .
```

代码主要位于 `internal/ui`（界面）、`internal/engine`（处理引擎）、`internal/codec`（编解码）、`internal/colorprofile`（色彩转换）、`internal/onnxrt`（ONNX Runtime 的 purego 绑定）和 `internal/cutout`（抠图模型规格与推理）。架构约束由根目录的 `arch_contract_test.go` 固化。

### 抠图组件的真实推理验收

`internal/onnxrt` 与 `internal/cutout` 的真实推理用例需要本机放置动态库与模型，缺失时自动跳过：

```bash
$env:IMAGEFLOW_ORT_LIBRARY = '<解包后的 onnxruntime.dll>'
$env:IMAGEFLOW_ORT_MODEL   = '<u2netp.onnx>'
$env:IMAGEFLOW_CUTOUT_MODEL = '<u2netp.onnx>'
$env:IMAGEFLOW_CUTOUT_MODEL_DIR = '<按规格名命名的模型目录>'

go test ./internal/onnxrt/ ./internal/cutout/ -v
```

`IMAGEFLOW_CUTOUT_MODEL_DIR` 里的文件名必须是 `<Spec.Name>.onnx`（例如 `silueta.onnx`、`u2net-human-seg.onnx`）；缺哪个就跳过哪个模型，不会因为只放了一个模型而报错。

没有这三个变量时，`go test ./...` 仍然全绿：用例以 `t.Skip` 跳过，不把「本机没装组件」误报成回归失败。

## 许可证

项目使用 [MIT License](LICENSE)。第三方组件遵循各自许可证；内置 OxiPNG、Little CMS 和 ICC 配置的来源及许可证随对应目录提供。
