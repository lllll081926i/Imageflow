package engine

import (
	"context"
	"fmt"
	"image"
	"image/gif"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// GIF 体积控制的关键行为都固定在这里。
//
// 视频转 GIF 最容易出的两类问题正好相反：体积失控（一段 1080p 转出几十 MB）与
// 画质失控（为了省体积把画面糊成色块）。这组测试同时钉住两侧。

// playGIF 解码 GIF 并按 disposal=None 的语义累积到画布上。
//
// 必须走「解码 + 累积」而不是直接比较编码器的输入：差分帧的正确性只在播放器的
// 叠加语义下才成立。直接比输入会完全看不到透明索引用错导致的画面残留。
func playGIF(t *testing.T, target string) ([]*image.NRGBA, int) {
	t.Helper()
	file, err := os.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	decoded, err := gif.DecodeAll(file)
	if err != nil {
		t.Fatal(err)
	}
	canvas := image.NewNRGBA(image.Rect(0, 0, decoded.Config.Width, decoded.Config.Height))
	frames := make([]*image.NRGBA, 0, len(decoded.Image))
	for _, frame := range decoded.Image {
		transparent := -1
		for index, c := range frame.Palette {
			if _, _, _, a := c.RGBA(); a == 0 {
				transparent = index
				break
			}
		}
		bounds := frame.Bounds()
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				index := frame.Pix[frame.PixOffset(x, y)]
				if int(index) == transparent {
					continue
				}
				canvas.Set(x, y, frame.Palette[index])
			}
		}
		snapshot := image.NewNRGBA(canvas.Bounds())
		copy(snapshot.Pix, canvas.Pix)
		frames = append(frames, snapshot)
	}
	return frames, decoded.Config.Width
}

// TestDiffFramesReconstructSource 验证差分编码的产物播放出来与源一致。
//
// 这是整个体积优化的正确性底线：省体积靠把没变的像素置成透明，一旦「已显示
// 颜色」的记录写错，画面会整片停留在旧帧上。必须有测试能抓住这种情况。
func TestDiffFramesReconstructSource(t *testing.T) {
	anim := syntheticAnimation(t, 24)
	target := filepath.Join(t.TempDir(), "diff.gif")
	if err := writeGIF(anim, target, 80); err != nil {
		t.Fatal(err)
	}
	played, _ := playGIF(t, target)
	if len(played) != len(anim.Frames) {
		t.Fatalf("帧数不符：解回 %d，源 %d 帧", len(played), len(anim.Frames))
	}
	for i, frame := range played {
		worst := worstChannelGap(frame, anim.Frames[i].Image)
		// 单帧量化在 37 dB 量级，最差通道差在 30 以内属正常；超过说明画面没跟上，
		// 例如某一帧整片保持旧内容。
		if worst > 60 {
			t.Fatalf("第 %d 帧重建偏差过大：%d", i, worst)
		}
	}
}

// TestDiffFramesDoNotDrift 验证残影不会逐帧累积。
//
// 背景保持不变、前景小方块移动的序列最容易暴露漂移：如果「是否变化」是拿本帧与
// 已量化结果比，背景会一路被判成「没变」，误差积到最后整片都停在首帧颜色上。
func TestDiffFramesDoNotDrift(t *testing.T) {
	const size, frames = 64, 40
	anim := &Animation{Width: size, Height: size, Format: "GIF"}
	for i := 0; i < frames; i++ {
		img := image.NewNRGBA(image.Rect(0, 0, size, size))
		// 固定背景
		for p := 0; p < len(img.Pix); p += 4 {
			img.Pix[p], img.Pix[p+1], img.Pix[p+2], img.Pix[p+3] = 90, 120, 150, 255
		}
		// 每帧缓慢加深一块区域，逼出容差累积
		shade := uint8(90 + i)
		for y := 0; y < 12; y++ {
			for x := 0; x < 12; x++ {
				off := img.PixOffset(x, y)
				img.Pix[off], img.Pix[off+1], img.Pix[off+2] = shade, 120, 150
			}
		}
		anim.Frames = append(anim.Frames, Frame{Image: img, Delay: 80})
	}
	target := filepath.Join(t.TempDir(), "drift.gif")
	if err := writeGIF(anim, target, 90); err != nil {
		t.Fatal(err)
	}
	played, _ := playGIF(t, target)
	// 末帧的偏差不能比首帧明显更大，否则就是漂移。
	first := worstChannelGap(played[0], anim.Frames[0].Image)
	last := worstChannelGap(played[len(played)-1], anim.Frames[len(anim.Frames)-1].Image)
	if last > first+20 {
		t.Fatalf("偏差逐帧累积：首帧 %d，末帧 %d", first, last)
	}
}

// TestVideoToGIFRespectsMaxSide 验证最长边限制真的生效。
func TestVideoToGIFRespectsMaxSide(t *testing.T) {
	path := testVideo(t)
	anim, err := LoadAnimationContext(context.Background(), path, 8)
	if err != nil {
		t.Fatal(err)
	}
	for _, limit := range []int{240, 480} {
		if max(anim.Width, anim.Height) <= limit {
			continue
		}
		// 与界面一致：限制的是最长边，不是宽。纵向视频限制宽不会限住高度。
		req := GIFRequest{MaintainAR: true}
		if anim.Width >= anim.Height {
			req.Width = limit
		} else {
			req.Height = limit
		}
		work := Animation{Loop: anim.Loop, Format: anim.Format, Width: anim.Width, Height: anim.Height}
		work.Frames = make([]Frame, len(anim.Frames))
		copy(work.Frames, anim.Frames)
		if err := resizeFrames(&work, req); err != nil {
			t.Fatal(err)
		}
		// 等比缩放的取整会让短边略小于限制，所以只能断言「两边都不超过」。
		if work.Width > limit || work.Height > limit {
			t.Fatalf("最长边限制未生效：%dx%d（限制 %d）", work.Width, work.Height, limit)
		}
		if max(work.Width, work.Height) != limit {
			t.Fatalf("最长边未缩到限制值：%dx%d（限制 %d）", work.Width, work.Height, limit)
		}
	}
}

// TestVideoGIFVolumeIsBounded 钉住「一段普通短视频转 GIF 不会变成几十 MB」。
//
// 这是用户报的原始问题：9 MB 的 GIF 发不出去。留一倍余量，只为抓住数量级回归
// （例如差分被意外关掉、调色板退化成整幅重写）。
func TestVideoGIFVolumeIsBounded(t *testing.T) {
	path := testVideo(t)
	anim, err := LoadAnimationContext(context.Background(), path, 8)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "bounded.gif")
	if err := writeGIF(anim, target, 80); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	mb := float64(info.Size()) / (1 << 20)
	fmt.Printf("体积 %d 帧 %dx%d → %.2f MB\n", len(anim.Frames), anim.Width, anim.Height, mb)
	if mb > 8 {
		t.Fatalf("体积失控：%.2f MB，超过 8 MB 上限", mb)
	}
}

// syntheticAnimation 造一段有背景和小运动块的动画，用于体积与正确性测试。
//
// 用合成序列而不是真实视频：这组测试要跑在任何机器上，不能依赖外部样本。
func syntheticAnimation(t *testing.T, frames int) *Animation {
	t.Helper()
	const size = 64
	anim := &Animation{Width: size, Height: size, Format: "GIF"}
	for i := 0; i < frames; i++ {
		img := image.NewNRGBA(image.Rect(0, 0, size, size))
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				off := img.PixOffset(x, y)
				// 渐变背景：差分必须能保留这些像素
				img.Pix[off] = uint8(40 + x)
				img.Pix[off+1] = uint8(60 + y)
				img.Pix[off+2] = 110
				img.Pix[off+3] = 255
			}
		}
		// 运动块
		bx, by := i%size, (i*3)%size
		for y := by; y < by+10 && y < size; y++ {
			for x := bx; x < bx+10 && x < size; x++ {
				off := img.PixOffset(x, y)
				img.Pix[off], img.Pix[off+1], img.Pix[off+2] = 250, 240, 20
			}
		}
		anim.Frames = append(anim.Frames, Frame{Image: img, Delay: 80})
	}
	return anim
}

// worstChannelGap 返回两图之间最大的单通道差值。
func worstChannelGap(a, b image.Image) int {
	ab, bb := a.Bounds(), b.Bounds()
	worst := 0
	for y := 0; y < ab.Dy() && y < bb.Dy(); y++ {
		for x := 0; x < ab.Dx() && x < bb.Dx(); x++ {
			ar, ag, abl, _ := a.At(ab.Min.X+x, ab.Min.Y+y).RGBA()
			br, bg, bbl, _ := b.At(bb.Min.X+x, bb.Min.Y+y).RGBA()
			for _, pair := range [][2]uint32{{ar, br}, {ag, bg}, {abl, bbl}} {
				if gap := int(pair[0]>>8) - int(pair[1]>>8); gap > worst {
					worst = gap
				} else if -gap > worst {
					worst = -gap
				}
			}
		}
	}
	return worst
}

var _ = math.Log10
