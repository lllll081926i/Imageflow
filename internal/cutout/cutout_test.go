package cutout

import (
	"image"
	"image/color"
	"math"
	"strings"
	"testing"
)

// TestRegistryEntriesAreCoherent 固定规格表的自洽性：可下载的模型必须有哈希、
// 地址与合法的输入边长。
func TestRegistryEntriesAreCoherent(t *testing.T) {
	models := Models()
	if len(models) == 0 {
		t.Fatal("模型注册表为空")
	}
	seen := map[string]bool{}
	tiers := map[Tier]int{}
	for _, spec := range models {
		if spec.Name == "" || spec.Label == "" || spec.Purpose == "" || spec.License == "" {
			t.Errorf("%q 缺少名称、标签、用途或许可证", spec.Name)
		}
		if seen[spec.Name] {
			t.Errorf("模型名重复：%s", spec.Name)
		}
		seen[spec.Name] = true
		tiers[spec.Tier]++
		if err := spec.runnable(); err != nil {
			t.Errorf("%s 不可运行：%v", spec.Name, err)
		}
		if len(spec.SHA256) != 64 {
			t.Errorf("%s 的 SHA256 长度是 %d，期望 64", spec.Name, len(spec.SHA256))
		}
		if spec.Size <= 0 || spec.Size > maxModelBytes {
			t.Errorf("%s 登记的文件大小超出下载范围", spec.Name)
		}
	}
	// 「模型数量要少」是明确要求：超过 5 个说明档位在堆同质候选。
	if len(models) > 5 {
		t.Errorf("模型数量为 %d，档位设计应保持克制", len(models))
	}
	for _, tier := range []Tier{TierLight, TierBalanced, TierQuality, TierFine, TierPortrait} {
		if tiers[tier] == 0 {
			t.Errorf("档位 %s 没有模型", tier.Label())
		}
	}
}

// TestSpecsMatchMeasuredInputSides 固定输入边长与实测一致。
//
// 抄错边长会在会话创建时直接失败；这里把实测值写进期望，防止后续改错。
func TestSpecsMatchMeasuredInputSides(t *testing.T) {
	expected := map[string]int{
		"u2netp":          320,
		"silueta":         320,
		"birefnet-lite":   1024,
		"ben3":            1024,
		"u2net-human-seg": 320,
	}
	for name, side := range expected {
		spec, ok := Find(name)
		if !ok {
			t.Errorf("注册表缺少 %s", name)
			continue
		}
		if spec.Side != side {
			t.Errorf("%s 的输入边长为 %d，实测为 %d", name, spec.Side, side)
		}
	}
}

// TestOutputModesMatchMeasuredRanges 固定输出模式与实测值域一致。
//
// 实测：U²-Net 系列与 IsNet 系列已落在 [0,1]；BiRefNet-lite 是 logits。
func TestOutputModesMatchMeasuredRanges(t *testing.T) {
	for _, name := range []string{"u2netp", "silueta", "u2net-human-seg"} {
		spec, _ := Find(name)
		if spec.Output != OutputUnitRange {
			t.Errorf("%s 的输出模式应为已激活值域", name)
		}
	}
	spec, _ := Find("birefnet-lite")
	if spec.Output != OutputSigmoid {
		t.Error("birefnet-lite 的输出是 logits，必须过 sigmoid")
	}
}

// TestNormalizationFollowsFamily 固定归一化按系列区分。
//
// U²-Net 系列用「先除以最大像素值」，IsNet / BiRefNet 用简单归一化。混用会让蒙版
// 整体偏移，而这个错误从截图上看不出来。
func TestNormalizationFollowsFamily(t *testing.T) {
	for _, name := range []string{"u2netp", "silueta", "u2net-human-seg"} {
		spec, _ := Find(name)
		if spec.Normalization != NormalizeU2Net {
			t.Errorf("%s 属于 U²-Net 系列，应使用 U²-Net 归一化", name)
		}
	}
	if spec, _ := Find("birefnet-lite"); spec.Normalization != NormalizeSimple {
		t.Error("birefnet-lite 应使用简单归一化")
	}
}

// TestUndownloadableModelIsRefused 固定「空哈希不放行」这条 ADR-006 约束。
func TestUndownloadableModelIsRefused(t *testing.T) {
	spec := Spec{Name: "placeholder", Side: 320}
	if spec.Downloadable() {
		t.Fatal("空地址与空哈希的模型被判为可下载")
	}
	if err := spec.runnable(); err == nil {
		t.Fatal("空哈希的模型被判为可运行")
	}
}

// TestDefaultModelIsBalanced 固定默认档：均衡档决定第一印象，不能是轻量或 214 MB
// 的高精度档。
func TestDefaultModelIsBalanced(t *testing.T) {
	spec := DefaultModel()
	if spec.Tier != TierBalanced {
		t.Fatalf("默认模型档位为 %s，期望均衡档", spec.Tier.Label())
	}
}

// TestDownloadableIsSortedByTier 固定界面顺序：由快到准。
func TestDownloadableIsSortedByTier(t *testing.T) {
	models := Downloadable()
	for i := 1; i < len(models); i++ {
		if models[i].Tier < models[i-1].Tier {
			t.Fatalf("档位顺序错误：%s 排在 %s 之后", models[i].Tier.Label(), models[i-1].Tier.Label())
		}
	}
}

// TestU2NetNormalizationDividesByMaximum 固定 U²-Net 的预处理：
// 先除以整图最大通道值，再按均值方差标准化。
func TestU2NetNormalizationDividesByMaximum(t *testing.T) {
	const side = 2
	data := make([]float32, 3*side*side)
	for i := range data {
		data[i] = 0.5
	}
	normalize(data, side, NormalizeU2Net)
	want := (float32(1.0) - 0.485) / 0.229
	if math.Abs(float64(data[0]-want)) > 1e-5 {
		t.Fatalf("R 通道归一化结果 %.5f，期望 %.5f", data[0], want)
	}
	wantGreen := (float32(1.0) - 0.456) / 0.224
	if math.Abs(float64(data[side*side]-wantGreen)) > 1e-5 {
		t.Fatalf("G 通道归一化结果 %.5f，期望 %.5f", data[side*side], wantGreen)
	}
}

// TestSimpleNormalizationMatchesImageNet 固定简单归一化。
func TestSimpleNormalizationMatchesImageNet(t *testing.T) {
	const side = 2
	data := make([]float32, 3*side*side)
	for i := range data {
		data[i] = 0.5
	}
	normalize(data, side, NormalizeSimple)
	want := (float32(0.5) - 0.485) / 0.229
	if math.Abs(float64(data[0]-want)) > 1e-5 {
		t.Fatalf("R 通道归一化结果 %.5f，期望 %.5f", data[0], want)
	}
}

// TestPrepareProducesNCHWShape 固定输入张量的形状与长度。
func TestPrepareProducesNCHWShape(t *testing.T) {
	source := image.NewNRGBA(image.Rect(0, 0, 100, 50))
	for i := range source.Pix {
		source.Pix[i] = 200
	}
	spec, _ := Find("birefnet-lite")
	input := prepare(source, spec, 64)
	if len(input.Data) != 3*64*64 {
		t.Fatalf("输入元素数为 %d，期望 %d", len(input.Data), 3*64*64)
	}
	if len(input.Dims) != 4 || input.Dims[0] != 1 || input.Dims[1] != 3 || input.Dims[2] != 64 || input.Dims[3] != 64 {
		t.Fatalf("输入形状为 %v，期望 [1 3 64 64]", input.Dims)
	}
}

// TestUnitRangeOutputIsReadDirectly 固定已激活模型的直读：值域 [0,1] 不再做
// min-max。旧实现会对已激活模型再归一化一次，把整体偏暗的蒙版拉成全黑。
func TestUnitRangeOutputIsReadDirectly(t *testing.T) {
	const side = 4
	output := make([]float32, side*side)
	for i := range output {
		// 全部是低置信度：直读应接近 0，而不是被 min-max 拉成铺满值域。
		output[i] = 0.1
	}
	mask, err := maskFromOutput(Spec{Output: OutputUnitRange}, output, side)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range mask {
		if value != 26 {
			t.Fatalf("直读结果为 %d，期望 26（0.1×255）", value)
		}
	}
}

// TestSigmoidOutputIsActivated 固定 logits 走 sigmoid：BiRefNet 实测值域
// [-23.3, 19.0]，不过 sigmoid 只会得到全透明或全不透明。
func TestSigmoidOutputIsActivated(t *testing.T) {
	const side = 3
	output := []float32{-23.3, -5.0, 0, 5.0, 19.0, 0, 0, 0, 0}
	mask, err := maskFromOutput(Spec{Output: OutputSigmoid}, output, side)
	if err != nil {
		t.Fatal(err)
	}
	if mask[0] != 0 {
		t.Fatalf("强负 logits 应得到接近 0 的蒙版，实际 %d", mask[0])
	}
	if mask[4] != 255 {
		t.Fatalf("强正 logits 应得到接近 255 的蒙版，实际 %d", mask[4])
	}
	if mask[2] != 128 {
		t.Fatalf("logits 0 应得到 127/128，实际 %d", mask[2])
	}
}

// TestShortOutputIsReported 固定输出不足时的错误。
func TestShortOutputIsReported(t *testing.T) {
	if _, err := maskFromOutput(Spec{Output: OutputUnitRange}, make([]float32, 4), 4); err == nil {
		t.Fatal("输出元素不足时没有报错")
	}
}

// TestCheckInputSizeRejectsOversizedImages 固定像素上限。
//
// 抠图每像素要同时持有原图、结果、蒙版与两个羽化缓冲，峰值超过17 B/px；项目
// 共用的 6400 万像素输出预算在抠图上会是 1.1 GB。这条用例把「提前拒绝」锁住，
// 防止后续有人把上限往回调。
func TestCheckInputSizeRejectsOversizedImages(t *testing.T) {
	if err := checkInputSize(4000, 3000); err != nil {
		t.Fatalf("1200 万像素被拒绝：%v", err)
	}
	if err := checkInputSize(6400, 5000); err == nil {
		t.Fatal("3200 万像素没有被拒绝")
	}
	if err := checkInputSize(0, 100); err == nil {
		t.Fatal("零宽没有被拒绝")
	}
	// 错误必须带可行动的尺寸信息，而不是一句「超出限制」。
	err := checkInputSize(6400, 5000)
	if err == nil || !strings.Contains(err.Error(), "32") {
		t.Fatalf("错误信息没有报出实际像素数：%v", err)
	}
}

// TestApplyOnlyChangesAlpha 固定「仅透明 PNG」语义：RGB 必须原样保留。
func TestApplyOnlyChangesAlpha(t *testing.T) {
	source := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			source.SetNRGBA(x, y, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
		}
	}
	mask := make([]uint8, 4*4)
	for i := range mask {
		mask[i] = 128
	}
	spec, _ := Find("u2netp")
	result := Apply(source, mask, spec, 4, Options{})
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			pixel := result.NRGBAAt(x, y)
			if pixel.R != 10 || pixel.G != 20 || pixel.B != 30 {
				t.Fatalf("(%d,%d) 的 RGB 被改动：%v", x, y, pixel)
			}
			if pixel.A == 255 {
				t.Fatalf("(%d,%d) 的 Alpha 没有被写入", x, y)
			}
		}
	}
}

// TestApplyMultipliesSourceAlpha 固定外积语义：源图本身半透明时，
// 最终 Alpha 只能是更小，不能凭空变大。
func TestApplyMultipliesSourceAlpha(t *testing.T) {
	source := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for i := 0; i < len(source.Pix); i += 4 {
		source.Pix[i], source.Pix[i+1], source.Pix[i+2], source.Pix[i+3] = 100, 100, 100, 128
	}
	mask := []uint8{255, 255, 255, 255}
	spec, _ := Find("u2netp")
	result := Apply(source, mask, spec, 2, Options{})
	for i := 3; i < len(result.Pix); i += 4 {
		if result.Pix[i] > 128 {
			t.Fatalf("源图半透明被放大：Alpha = %d", result.Pix[i])
		}
	}
}

// TestBinarizeThreshold 固定二值化：阈值以上不透明，以下全透明。
func TestBinarizeThreshold(t *testing.T) {
	alpha := []uint8{0, 100, 128, 200, 255}
	binarize(alpha, 128)
	want := []uint8{0, 0, 255, 255, 255}
	for i := range want {
		if alpha[i] != want[i] {
			t.Fatalf("第 %d 个值 %d，期望 %d", i, alpha[i], want[i])
		}
	}
}

// TestFeatherSoftensHardEdge 固定羽化行为：硬台阶经过羽化后，边界附近必须出现
// 中间值；远离边界的一端必须保持原样。
func TestFeatherSoftensHardEdge(t *testing.T) {
	const width, height = 64, 64
	alpha := make([]uint8, width*height)
	for y := 0; y < height; y++ {
		for x := width / 2; x < width; x++ {
			alpha[y*width+x] = 255
		}
	}
	feathered := feather(alpha, width, height, 1)
	hasIntermediate := false
	for _, value := range feathered {
		if value > 0 && value < 255 {
			hasIntermediate = true
			break
		}
	}
	if !hasIntermediate {
		t.Fatal("羽化没有产生任何中间值，硬台阶仍然存在")
	}
	if feathered[0] != 0 || feathered[(height-1)*width] != 0 {
		t.Fatalf("左侧全透明区域被羽化污染：%d / %d", feathered[0], feathered[(height-1)*width])
	}
	if feathered[width-1] != 255 || feathered[width*height-1] != 255 {
		t.Fatalf("右侧全不透明区域被羽化污染：%d / %d", feathered[width-1], feathered[width*height-1])
	}
}

// TestFeatherRadiusMatchesPixels 固定羽化半径的语义：界面上的「N px」必须真的是
// N px 的过渡，不同半径不能被压成同一个值。
func TestFeatherRadiusMatchesPixels(t *testing.T) {
	const width, height = 128, 8
	alpha := make([]uint8, width*height)
	for y := 0; y < height; y++ {
		for x := width / 2; x < width; x++ {
			alpha[y*width+x] = 255
		}
	}
	measure := func(radius float64) int {
		feathered := feather(alpha, width, height, radius)
		row := feathered[height/2*width : (height/2+1)*width]
		count := 0
		for _, value := range row {
			if value > 0 && value < 255 {
				count++
			}
		}
		return count
	}
	one := measure(1)
	if one == 0 {
		t.Fatal("羽化 1 px 没有产生任何过渡")
	}
	if one > 8 {
		t.Fatalf("羽化 1 px 产生了 %d 像素的过渡带，半径被倍乘了", one)
	}
	four := measure(4)
	if four <= one {
		t.Fatalf("羽化 4 px 的过渡带（%d）没有比 1 px（%d）更宽", four, one)
	}
	sixteen := measure(16)
	if sixteen <= four {
		t.Fatalf("羽化 16 px 的过渡带（%d）没有比 4 px（%d）更宽", sixteen, four)
	}
}

// TestDespillLeavesOpaqueAndClearPixelsAlone 固定去溢出的作用范围：
// 只动半透明像素，全透明与全不透明像素一个字都不改。
func TestDespillLeavesOpaqueAndClearPixelsAlone(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	img.SetNRGBA(0, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
	img.SetNRGBA(1, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 0})
	img.SetNRGBA(2, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 128})
	before := append([]byte(nil), img.Pix...)
	despill(img, 100)
	for i := 0; i < 2; i++ {
		offset := i * 4
		for c := 0; c < 4; c++ {
			if img.Pix[offset+c] != before[offset+c] {
				t.Fatalf("第 %d 个像素被改动", i)
			}
		}
	}
	if img.Pix[8] == before[8] && img.Pix[9] == before[9] && img.Pix[10] == before[10] {
		t.Fatal("半透明像素没有被去溢出处理")
	}
}

// TestResizeMaskCoversTheWholeImage 固定蒙版放大行为。
func TestResizeMaskCoversTheWholeImage(t *testing.T) {
	mask := make([]uint8, 4*4)
	for i := range mask {
		mask[i] = 255
	}
	scaled := resizeMask(mask, 4, 37, 23)
	if len(scaled) != 37*23 {
		t.Fatalf("放大后长度 %d，期望 %d", len(scaled), 37*23)
	}
	for i, value := range scaled {
		if value != 255 {
			t.Fatalf("全不透明蒙版放大后第 %d 个值变成 %d", i, value)
		}
	}
}

// TestCoverageCountsOpaquePixels 固定覆盖率口径：以 127 为界。
func TestCoverageCountsOpaquePixels(t *testing.T) {
	alpha := []uint8{0, 127, 128, 255}
	if got := Coverage(alpha); math.Abs(got-0.5) > 1e-9 {
		t.Fatalf("覆盖率 %.3f，期望 0.5", got)
	}
	if Coverage(nil) != 0 {
		t.Fatal("空蒙版覆盖率不为 0")
	}
}

// TestTransparentSourceCompositesOnWhite 固定透明输入的口径。
func TestTransparentSourceCompositesOnWhite(t *testing.T) {
	source := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	source.SetNRGBA(0, 0, color.NRGBA{R: 0, G: 0, B: 0, A: 0})
	red, green, blue := pixelRGB(source, 0, 0)
	if red != 255 || green != 255 || blue != 255 {
		t.Fatalf("全透明像素被读成 %d,%d,%d，期望 255,255,255", red, green, blue)
	}
}
