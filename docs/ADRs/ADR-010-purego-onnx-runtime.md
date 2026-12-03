# ADR-010：离线抠图用 purego 直连 ONNX Runtime，不引入 cgo

- 状态：已采纳
- 日期：2026-12-03
- 关联：路线图 M6「智能抠图（P2）」、ADR-006（AI 作为可选组件）、ADR-008（能力快照）

## 背景

路线图把智能抠图列为 P2，前置条件是「合规模型 + 独立内存预算」。要实现它，Go 侧必须能跑 ONNX 模型。候选方案里最常被推荐的是 `github.com/yalue/onnxruntime_go`，但该库的 `setup_env.go` 用 `#cgo LDFLAGS: -ldl` 并 `import "C"`，README 明确要求「带 cgo 的 Go 工具链，Windows 上还要 gcc 在 PATH 里」。

本项目的发布链是硬约束：

- [`.github/workflows/release.yml`](../../.github/workflows/release.yml) 固定 `CGO_ENABLED: '0'`；
- 同一份配置对 windows/amd64、windows/arm64、linux/amd64、linux/arm64、darwin/amd64、darwin/arm64 六个目标做交叉编译；
- 「基础包在无引擎、无模型时 100% 可用」是 ADR-006 的硬要求。

引入 cgo 会同时打破这三条：交叉编译需要为每个目标配好 C 工具链，Windows 还要 mingw，构建时间与失败面都会显著扩大。

## 决策

1. 新增 `internal/onnxrt`，用 `github.com/ebitengine/purego`（已是本项目直接依赖，avif / heic / jpegli / webp 都用它）按 C 调用约定直接调用 ONNX Runtime 的 C API。**不引入任何 cgo。**
2. ONNX Runtime 只以动态库形式随「一键下载」进入，不进安装包；不放宽 ADR-006 对权重「未登记哈希不可运行」的要求。
3. 推理后端与模型语义分离：`internal/onnxrt` 只做通用的环境、会话、张量、Run；每个模型的输入尺寸、归一化方式、输出节点选择放在 `internal/cutout` 的规格表里。

## 理由

1. **构建链不变**是能落地的前提。purego 用汇编入口做调用约定转换，`CGO_ENABLED=0` 下可在六个目标上编译。
2. **依赖已存在**。`purego v0.11.1` 已在 `go.mod` 的间接依赖里，本决策不新增第三方库，也不改变 `COMPONENTS.md` 的直接依赖表。
3. **可控的耦合点集中在一处**。成员索引与 `ORT_API_VERSION` 强绑定，把这份耦合关在 `internal/onnxrt` 内，实测可用「锁 1.20 系列 + 启动校验版本字符串」把它变成明确错误而不是崩溃。

## 实施中确认的硬约束（改动前必须遵守）

以下每一条都是本次实测踩出来的，写进代码注释与测试：

1. **`OrtApi` 是函数指针表本身**，成员地址 = `api + index*sizeof(uintptr)`。它不是指向表的指针，二次解引用会跳到垃圾地址。
2. **成员索引按 `struct OrtApi` 的声明顺序数**，`ORT_CLASS_RELEASE` 宏展开的 `Release*` 同样占一位。1.20 系列里 `CreateSession=7`、`Run=9`、`CreateTensorAsOrtValue=48`、`ReleaseSession=95`。
3. **`Run` 的参数顺序是** `input_names, inputs, input_len, output_names, output_names_len, outputs`。把 `output_names_len` 与 `outputs` 写反会让 ORT 把指针当 `size_t` 去分配，报 `bad allocation`（`OrtErrorCode 6`）而不是参数错误。这是本次耗时最长的坑。
4. **Windows 上模型路径是 `wchar_t*`**（`ORT_TSTR`），要用 `syscall.UTF16PtrFromString`；其它平台是 `char*`。
5. **所有交给 C 的地址必须活在堆上**。`&slice[0]` 转 `uintptr` 后逃逸分析看不到引用，对象可能留在栈上，调用期间栈一搬移就变成悬垂指针。张量一律用 `CreateTensorAsOrtValue` 让 ORT 自己分配，再 `GetTensorMutableData` 拷入。
6. **版本必须校验**。加载后先读 `GetVersionString`，不在 1.20 系列就返回 `VERSION_MISMATCH`，绝不用错版本的表去调用。
7. **Windows 用 `syscall.LoadLibrary`**，`purego.Dlopen` 在 Windows 上不存在（其文档明确要求 Windows 用 `x/sys/windows`）。

## 后果

- `internal/onnxrt` 的成员索引随 ORT 版本固定。升级 ORT 是**一次独立评审**：换头文件、复核索引、跑真实模型、更新本 ADR。
- `TestLiveSessionRunsU2NetP` 等用例在缺少 `IMAGEFLOW_ORT_LIBRARY` / `IMAGEFLOW_ORT_MODEL` 时以 `t.Skip` 跳过，保证没有组件的机器仍能跑完 `go test ./...`。
- 其它平台（linux/arm64、darwin 等）只保证能编译；真实推理验收范围以发布说明为准，与 ADR-006 对 AI 放大的口径一致。

## 未采纳的方案

| 方案 | 未采纳原因 |
|---|---|
| `yalue/onnxruntime_go` | 需要 cgo 与 mingw，破坏零 cgo 的六平台交叉编译 |
| 把 ONNX Runtime 编译成 WASM 交给 wazero | 现有 `wazero v1.12.0` 不支持 SIMD，而 onnxruntime-web 的 wasm 需要 SIMD；换运行时不现实 |
| 用纯 Go 自己实现卷积推理 | 与「成熟路线」相反，性能与正确性都无保障 |
| 子进程调用 Python 推理 | 违反「不部署 Python 环境」的前提，也与 ADR-006 的子进程约束冲突 |
| 把 ORT 动态库打进安装包 | 几十 MB 常驻体积，且违反「基础包不含 AI 组件」的既有口径 |
