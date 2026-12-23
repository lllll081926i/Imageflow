package engine

// mp4.go 把 MP4 视频读成一组动画帧，供 GIF 工具直接使用。
//
// 为什么放在 GB 工具链里而不是另起一个页面：用户拿到一段短视频，想要的就是一张
// 动图。GIF 页已经有倒放、变速、压缩、缩放、导出帧与三种容器互转，MP4 只需要
// 成为它的第四个输入源，全部后续动作立刻可用。
//
// 解码用 gen2brain/demux 的 MP4 解复用与 gen2brain/h264 的纯 Go H.264 解码器：
// 依赖树为空、不需要 cgo、不需要外部程序。决策与实测见 ADR-011。

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"time"

	"github.com/gen2brain/demux/mp4"
	"github.com/gen2brain/h264/avc"
)

// MP4 转 GIF 的默认与上限。这些数字不是拍出来的，而是按「用户要一张能发出去的
// 动图」这个目标定的：
//
//   - 帧率默认 12：GIF 每帧 8 cs 已经看不出卡顿，再高只是变大。
//   - 像素上限 1200 万：再大的视频转 GIF 出来是几百 MB，没有实用价值。
//   - 帧数上限 600 只是「绝对封顶」，真正的可用上限由 mp4FrameCap 算：它与
//     像素预算取小。480×510 时实际是 130 帧，缩到 360px 后约 262 帧。
const (
	mp4DefaultFPS = 12
	mp4MaxPixels  = 12_000_000
	mp4MaxFrames  = 600
)

// mp4FrameCap 返回给定尺寸下真实可用的帧数上限。
//
// 三个约束必须取交集，否则「通过检查」的视频会在写入前被 animationSize 再拒
// 一次——那时内存已经付完代价，而且报错只提「最多 500 帧」，用户无从得知该调
// 帧率还是改尺寸。
//
// 实测 480×510 时像素预算只允许 130 帧（32M/244800），而 mp4MaxFrames 声称
// 允许 600 帧。两者相差四倍多，必须以前者为准。
func mp4FrameCap(width, height int) int {
	cap := mp4MaxFrames
	if pixels := width * height; pixels > 0 {
		if byBudget := MaxAnimationPixels / pixels; byBudget < cap {
			cap = byBudget
		}
	}
	if MaxAnimationFrames < cap {
		cap = MaxAnimationFrames
	}
	if cap < 2 {
		// 尺寸大到连两帧都放不下，不是「上限低」而是尺寸不可用。
		return 2
	}
	return cap
}

// VideoFrameCap 是 mp4FrameCap 的公开版本，供界面在滑杆旁预警。
// 传入的应是输出尺寸（缩放后），与引擎算上限时用的尺寸一致。
func VideoFrameCap(width, height int) int {
	return mp4FrameCap(width, height)
}

// mp4OutputFrameCap 按「解码尺寸」与「输出尺寸」中较小的那个算帧数上限。
//
// 为什么不能只用解码尺寸：像素预算是按最终常驻的帧算的，而这些帧在缩放后
// 已经变成了输出尺寸。若按原尺寸算，1920×1080 只能转 15 帧、3840×2160 只能转
// 3 帧，对「缩到 360px 的 10 秒视频」这种完全正常的请求也拒绝，显然不对。
//
// 解码峰值按解码尺寸算（那才是真实的瞬时开销），常驻量按输出尺寸算。两者取小：
// 只要解码端能撑住，输出端就一定没问题。
func mp4OutputFrameCap(decodeW, decodeH, outW, outH int) int {
	return mp4FrameCap(mp4ResolvedTarget(decodeW, decodeH, outW, outH))
}

// MP4Info 是一段视频的基本信息，供界面显示与校验。
type MP4Info struct {
	Width, Height int
	Frames        int
	// Codec 是容器声明的编码四字码，界面据此提示「只支持 H.264」。
	Codec string
	// Duration 是最后一个样本的时间戳（秒），容器元数据缺失时仍然可用。
	Duration float64
}

// loadMP4 把 MP4 解成动画帧。
//
// fps 是目标帧率：从连续视频里按时间轴均匀抽帧。GIF 的延迟精度只有 10 ms，
// 源帧率再高也存不下，抽样是必要的而不是偷懒。
//
// 按时间戳抽样而不是「每 N 帧取一张」：H.264 的 P/B 帧依赖前面的帧，解码不能跳，
// 但收下哪一帧由时间戳决定。必须用 video.Next() 返回的显示时间：样本表
// （track.SampleTime）是解码顺序，B 帧重排后会出现负间隔，不能用。
//
// outW/outH 是调用方将要缩放到的尺寸（0 表示不缩）。它只用于算帧数上限：
// 帧在缩放后才是最终常驻的形态。按解码尺寸算会把「缩到 360px 的 1080p 视频」
// 误判成超出预算（实测按原尺寸只能转 15 帧）。
func loadMP4(ctx context.Context, path string, fps, outW, outH int) (*Animation, error) {
	return loadMP4Range(ctx, path, fps, outW, outH, 0, 0)
}

func loadMP4Range(ctx context.Context, path string, fps, outW, outH int, startSec, endSec float64) (*Animation, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if fps <= 0 {
		fps = mp4DefaultFPS
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	container, err := mp4.Open(file, info.Size())
	if err != nil {
		return nil, fmt.Errorf("不是可识别的 MP4: %w", err)
	}
	track := container.Video()
	if track == nil {
		return nil, errors.New("MP4 里没有视频轨")
	}
	video, err := avc.NewVideo(track)
	if err != nil {
		return nil, fmt.Errorf("视频编码不受支持（需要 H.264）: %w", err)
	}

	total := track.Len()
	if total <= 0 {
		return nil, errors.New("MP4 视频轨为空")
	}

	duration := mp4Duration(track)
	var clipStart, clipEnd time.Duration
	if startSec > 0 {
		clipStart = time.Duration(startSec * float64(time.Second))
		if duration > 0 && clipStart >= duration {
			return nil, fmt.Errorf("起始时间 %.1f 秒超出视频时长 %.1f 秒", startSec, duration.Seconds())
		}
	}
	if endSec > 0 {
		clipEnd = time.Duration(endSec * float64(time.Second))
		if duration > 0 && clipEnd > duration {
			clipEnd = duration
		}
		if clipEnd <= clipStart {
			return nil, errors.New("结束时间必须大于起始时间")
		}
	}
	effectiveDur := duration - clipStart
	if clipEnd > 0 {
		effectiveDur = clipEnd - clipStart
	}
	if effectiveDur < 0 {
		effectiveDur = 0
	}

	if track.Width > 0 && track.Height > 0 {
		if err := checkMP4Size(track.Width, track.Height); err != nil {
			return nil, err
		}
	}
	maxFrames := mp4OutputFrameCap(track.Width, track.Height, outW, outH)
	if estimated := int(effectiveDur.Seconds() * float64(fps)); estimated > maxFrames {
		suggestion := max(1, maxFrames/int(max(effectiveDur.Seconds(), 1)))
		return nil, fmt.Errorf("片段 %.1f 秒，%d fps 需要约 %d 帧，当前尺寸（%d×%d）最多 %d 帧；请把帧率降到 %d fps 以下，或缩小输出尺寸",
			effectiveDur.Seconds(), fps, estimated, track.Width, track.Height, maxFrames, suggestion)
	}

	if clipStart > 0 {
		// Seek to nearest preceding keyframe when supported; fall back to linear skip on failure.
		_ = video.Seek(clipStart)
	}

	out := &Animation{Loop: 0, Format: "MP4"}
	delay := max(2, 100/fps)
	interval := time.Second / time.Duration(fps)
	var tick int64
	origin := clipStart
	nextAt := clipStart
	boundsChecked := false
	targetW, targetH := 0, 0
	var decodeBuf *image.RGBA
	var frameTimes []time.Duration
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		picture, at, err := video.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if out.Frames == nil {
				return nil, fmt.Errorf("解码失败: %w", err)
			}
			continue
		}
		if picture == nil {
			break
		}
		if clipStart > 0 && at+interval/2 < clipStart {
			picture.Release()
			continue
		}
		if effectiveDur > 0 && (at >= clipStart+effectiveDur || nextAt >= clipStart+effectiveDur) {
			picture.Release()
			break
		}
		if at+interval/2 < nextAt {
			picture.Release()
			continue
		}
		// 延迟按抽样网格算，而不是按源帧时间戳：源视频可能是 15 fps（66.7 ms），
		// 而 12 fps 的网格是 83.3 ms，抽到的帧在网格前后各摆约 40 ms。按时间戳
		width, height := picture.CropW, picture.CropH
		if width <= 0 || height <= 0 {
			picture.Release()
			continue
		}
		// 算会得到 6–13 cs 的跳动序列，播放时节奏不均。网格本身是精确的：
		// 第 i 帧应在 i × 83.3 ms 显示，把它四舍五入到 10 ms 得到 8,8,9,8,8,9…
		// 的均匀节奏，总时长与视频一致。
		//
		// 不能用恒定的 100/fps：整数除法把 8.33 截成 8，整段快 4%；15 fps 时快 10%。
		frameTimes = append(frameTimes, nextAt)
		// 按固定网格推进，而不是「上一帧时间 + 间隔」：后者会让网格每次都向后锺
		// 一点，误差累加后 8 fps 与 12 fps 会退化成同一个帧数（实测均为 55）。
		tick++
		nextAt = origin + time.Duration(tick*int64(time.Second)/int64(fps))
		// 时间戳跳跃很大（丢帧或静止段）时重新对齐，否则会连抽一批补齐。
		if nextAt <= at {
			origin, tick = at, 1
			nextAt = at + interval
		}
		if !boundsChecked {
			if err := checkMP4Size(width, height); err != nil {
				picture.Release()
				return nil, err
			}
			targetW, targetH = mp4ResolvedTarget(width, height, outW, outH)
			out.Width, out.Height = targetW, targetH
			boundsChecked = true
		}
		if targetW != width || targetH != height {
			// 复用单张全分辨率解码缓冲，解码后立刻缩放到目标尺寸，避免百帧全分辨率堆内存爆炸。
			if decodeBuf == nil || decodeBuf.Bounds().Dx() != width || decodeBuf.Bounds().Dy() != height {
				decodeBuf = image.NewRGBA(image.Rect(0, 0, width, height))
			}
			picture.ToRGBA(decodeBuf)
			picture.Release()
			srcNRGBA := &image.NRGBA{Pix: decodeBuf.Pix, Stride: decodeBuf.Stride, Rect: decodeBuf.Rect}
			resized := resizeImage(srcNRGBA, targetW, targetH)
			out.Frames = append(out.Frames, Frame{Image: resized})
		} else {
			rgba := image.NewRGBA(image.Rect(0, 0, width, height))
			picture.ToRGBA(rgba)
			picture.Release()
			// H.264 frames are always opaque (A=255), so RGBA and NRGBA share identical bytes.
			nrgba := &image.NRGBA{Pix: rgba.Pix, Stride: rgba.Stride, Rect: rgba.Rect}
			out.Frames = append(out.Frames, Frame{Image: nrgba})
		}
		if len(out.Frames) >= maxFrames {
			break
		}
	}
	if len(out.Frames) == 0 {
		return nil, errors.New("MP4 没有解出任何帧")
	}
	// 只有一帧的视频不是动图，与 GIF/APNG/WebP 的口径保持一致。
	if len(out.Frames) < 2 {
		return nil, fmt.Errorf("不是动图：MP4 只解出 %d 帧", len(out.Frames))
	}
	// 延迟按网格的绝对时间点取整后取差，而不是对间隔取整：间隔恒为 83.3 ms，
	// 直接取整恒得 8 cs，整段快 4%。对绝对时间点取整时，i × 83.3 ms 落在
	// 80、170、250 ms…，相邻点之差为 8,9,8,9…，总时长精确。
	// 低于 2 cs 的帧很多播放器会当成 10 cs，所以下限为 2。
	for i := range out.Frames {
		gapCS := delay
		if i+1 < len(frameTimes) {
			gapCS = roundToCentisecond(frameTimes[i+1]) - roundToCentisecond(frameTimes[i])
		} else if effectiveDur > 0 {
			gapCS = roundToCentisecond(clipStart+effectiveDur) - roundToCentisecond(frameTimes[i])
		} else if i > 0 {
			gapCS = out.Frames[i-1].Delay / 10
		}
		// Frame.Delay contract is milliseconds across GIF/APNG/WebP encoders (writeGIFContext divides by 10).
		out.Frames[i].Delay = max(2, gapCS) * 10
	}
	return out, nil
}

// roundToCentisecond 把时长四舍五入到 10 ms，返回以厘秒为单位的整数。
func roundToCentisecond(d time.Duration) int {
	return int((d + 5*time.Millisecond) / (10 * time.Millisecond))
}

// ExtractMP4Frame decodes a single preview frame at or immediately after atSec,
// downscaled to maxEdge if positive.
func ExtractMP4Frame(ctx context.Context, path string, atSec float64, maxEdge int) (image.Image, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	container, err := mp4.Open(file, info.Size())
	if err != nil {
		return nil, fmt.Errorf("不是可识别的 MP4: %w", err)
	}
	track := container.Video()
	if track == nil {
		return nil, errors.New("MP4 里没有视频轨")
	}
	video, err := avc.NewVideo(track)
	if err != nil {
		return nil, fmt.Errorf("视频编码不受支持（需要 H.264）: %w", err)
	}
	target := time.Duration(max(0, atSec) * float64(time.Second))
	if target > 0 {
		_ = video.Seek(target)
	}
	var last *image.NRGBA
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		picture, at, err := video.Next()
		if errors.Is(err, io.EOF) || picture == nil {
			break
		}
		if err != nil {
			continue
		}
		w, h := picture.CropW, picture.CropH
		if w <= 0 || h <= 0 {
			picture.Release()
			continue
		}
		if at+30*time.Millisecond >= target || last == nil {
			rgba := image.NewRGBA(image.Rect(0, 0, w, h))
			picture.ToRGBA(rgba)
			picture.Release()
			last = &image.NRGBA{Pix: rgba.Pix, Stride: rgba.Stride, Rect: rgba.Rect}
			if at+30*time.Millisecond >= target {
				break
			}
			continue
		}
		picture.Release()
	}
	if last == nil {
		return nil, errors.New("无法读取视频预览帧")
	}
	if maxEdge > 0 && max(last.Bounds().Dx(), last.Bounds().Dy()) > maxEdge {
		tw, th := last.Bounds().Dx(), last.Bounds().Dy()
		if tw >= th {
			th = max(1, th*maxEdge/tw)
			tw = maxEdge
		} else {
			tw = max(1, tw*maxEdge/th)
			th = maxEdge
		}
		return resizeImage(last, tw, th), nil
	}
	return last, nil
}

// B 帧的解码顺序和显示顺序不同。取最晚的显示终点，包含末帧时长。
func mp4Duration(track *mp4.Track) time.Duration {
	var end int64
	for i := 0; i < track.Len(); i++ {
		sample := track.Info(i)
		end = max(end, sample.PTS+int64(sample.Duration))
	}
	return track.Time(end)
}

// checkMP4Size 在分配任何大缓冲之前拦住过大的视频。
//
// 与抠图的上限不同：这里的输出是 GIF，本来就会降到几十种颜色，但解码每帧仍要
// 一张完整的 RGBA。1200 万像素（约 4000×3000）时单帧 48 MB，抽样后常驻的帧数
// 由 mp4MaxFrames 与 step 共同约束。
func mp4ResolvedTarget(srcW, srcH, outW, outH int) (int, int) {
	if (outW <= 0 && outH <= 0) || srcW <= 0 || srcH <= 0 {
		return srcW, srcH
	}
	w, h := outW, outH
	if w <= 0 {
		w = max(1, int(float64(srcW)*float64(h)/float64(srcH)+0.5))
	}
	if h <= 0 {
		h = max(1, int(float64(srcH)*float64(w)/float64(srcW)+0.5))
	}
	if w*h >= srcW*srcH {
		return srcW, srcH
	}
	return w, h
}

func checkMP4Size(width, height int) error {
	if pixels := width * height; pixels > mp4MaxPixels {
		return fmt.Errorf("视频为 %d×%d（%d 万像素），超过 %d 万像素上限",
			width, height, pixels/10000, mp4MaxPixels/10000)
	}
	return nil
}

// ProbeMP4 返回视频的基本信息，不解码像素。界面用它显示「几帧、多大」。
//
// 只读容器的元数据：宽高与编码在 Track 上已经解出，不需要先建解码器，也不需要
// 解一帧。视频文件动辄几十 MB，页面每帧重绘时去解像素是不可接受的。
func ProbeMP4(path string) (MP4Info, error) {
	var info MP4Info
	stat, err := os.Stat(path)
	if err != nil {
		return info, err
	}
	file, err := os.Open(path)
	if err != nil {
		return info, err
	}
	defer file.Close()
	container, err := mp4.Open(file, stat.Size())
	if err != nil {
		return info, fmt.Errorf("不是可识别的 MP4: %w", err)
	}
	track := container.Video()
	if track == nil {
		return info, errors.New("MP4 里没有视频轨")
	}
	info.Frames = track.Len()
	info.Width, info.Height = track.Width, track.Height
	info.Codec = track.Codec
	// 时长按样本时间表算：容器层的 duration 在碎片化 MP4 里经常缺失。
	info.Duration = mp4Duration(track).Seconds()
	return info, nil
}
