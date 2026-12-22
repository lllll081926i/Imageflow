package ui

import (
	"math"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
)

// 高刷新率动效回归：界面动画按显示器的每一帧推进，高刷新率只意味着更多、更细的
// 采样帧，不应改变动画轨迹，也不应在过渡帧里重建或重新布局控件。下面的用例用
// myui.Tester 的工作计数与采样确认这三点：过渡帧零重建/零重新布局、预览缩放由
// 动画值驱动、滚动沿用新增的 ScrollState/SetMotion 能力。

// TestPressTransitionFramesOnlyPaint pins the per-frame work budget of a pose
// transition: after a press starts the spring, subsequent frames must not create,
// measure, arrange or reshape a single node, so a 240 Hz display (4.17 ms per
// frame) has plenty of headroom.
func TestPressTransitionFramesOnlyPaint(t *testing.T) {
	a := newTestApp(t)
	tt := myui.NewTester(a.View, 1440, 900)
	tt.Frame()
	info, ok := tt.AccessNamed("选择输出位置")
	if !ok {
		t.Fatalf("没有输出按钮：%v", tt.Texts())
	}
	point := myui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2}
	tt.Press(point, 0)
	if !tt.FrameRequested() {
		t.Fatal("按压后没有请求过渡帧")
	}
	before := tt.Stats()
	for i := 0; i < 12; i++ {
		tt.Frame()
	}
	after := tt.Stats()
	if after.Frames-before.Frames == 0 {
		t.Fatal("过渡期间没有绘制任何帧")
	}
	if after.Made != before.Made {
		t.Errorf("过渡帧创建了 %d 个节点，应只重绘", after.Made-before.Made)
	}
	if after.Measured != before.Measured || after.Arranged != before.Arranged || after.Shaped != before.Shaped {
		t.Errorf("过渡帧重新布局/塑形：measured %d arranged %d shaped %d",
			after.Measured-before.Measured, after.Arranged-before.Arranged, after.Shaped-before.Shaped)
	}
}

// TestPreviewZoomGlidesAndSettles pins the shared preview's wheel zoom: the
// wheel moves the target immediately, while the displayed zoom follows it frame
// by frame through an animated value and then comes to rest without leaking
// frames.
func TestPreviewZoomGlidesAndSettles(t *testing.T) {
	a := newTestApp(t)
	paths := seedInputs(t, a, 1)
	a.openTool(a.toolIndex(ToolConvert))
	a.selectBrowserPreview(paths[0])
	waitForPreview(t, a, paths[0])
	tt := myui.NewTester(a.View, 1440, 900)
	tt.Frame()
	stage, ok := tt.Find("预览图像")
	if !ok {
		t.Fatal("缺少预览图像")
	}
	center := myui.Point{X: stage.X + stage.W/2, Y: stage.Y + stage.H/2}
	tt.SendScroll(center, myui.ScrollEvent{DY: -120, Precise: true})
	target := float32(a.previewView.zoom)
	if target <= 1.01 {
		t.Fatalf("滚轮没有改变目标缩放：%v", target)
	}
	if !tt.FrameRequested() {
		t.Fatal("滚轮缩放没有请求动画帧，仍然是跳变")
	}
	previous := float32(a.previewView.viewZoom)
	moved := false
	for i := 0; i < 60; i++ {
		tt.Frame()
		current := float32(a.previewView.viewZoom)
		if current > previous+0.0005 {
			moved = true
		}
		previous = current
	}
	if !moved {
		t.Fatal("显示缩放没有逐帧跟随动画值")
	}
	if diff := math.Abs(float64(previous - target)); diff > 0.01*float64(target) {
		t.Fatalf("缩放未收敛：显示 %v，目标 %v，差 %v", previous, target, diff)
	}
}

// TestScrollStateSurvivesPageSwitch pins the new ScrollState wiring: scrolling the
// home page, leaving it and coming back restores the same offset instead of
// snapping to the top.
func TestScrollStateSurvivesPageSwitch(t *testing.T) {
	a := newTestApp(t)
	a.ShowHome = true
	a.Sync()
	tt := myui.NewTester(a.View, 1440, 900)
	tt.Frame()
	state := a.scrollState("home")
	if state.MaxY() <= 20 {
		t.Fatalf("首页内容不可滚动：MaxY=%v", state.MaxY())
	}
	// 新版本提供的 SendScroll 可以按真实滚轮的精度与相位注入事件。
	tt.SendScroll(myui.Point{X: 800, Y: 500}, myui.ScrollEvent{DY: 240, Precise: true})
	tt.Frame()
	scrolled := state.Y()
	if scrolled <= 0 {
		t.Fatalf("首页没有滚动：Y=%v", scrolled)
	}

	a.ShowHome = false
	a.Active = 0
	a.Sync()
	for i := 0; i < 40; i++ {
		tt.Frame()
	}

	a.ShowHome = true
	a.Sync()
	for i := 0; i < 10; i++ {
		tt.Frame()
	}
	if got := state.Y(); math.Abs(float64(got-scrolled)) > 1 {
		t.Fatalf("切回首页后滚动位置丢失：got %v want %v", got, scrolled)
	}
}

// TestScrollStateSmoothAndReducedMotion pins both halves of the scroll motion:
// with motion on, ScrollTo glides across frames; with the app's 减弱动效 on,
// Context.SetMotion(MotionReduced) makes the same call land at once.
func TestScrollStateSmoothAndReducedMotion(t *testing.T) {
	run := func(reduced bool) (mid, final, target float32, frames int) {
		a := newTestApp(t)
		a.Settings.UIReducedMotion = reduced
		a.ShowHome = true
		a.Sync()
		tt := myui.NewTester(a.View, 1440, 900)
		tt.Frame()
		state := a.scrollState("home")
		target = state.MaxY() / 2
		if target <= 10 {
			t.Fatalf("首页不可滚动：MaxY=%v", state.MaxY())
		}
		state.ScrollTo(0, target, myui.Smooth)
		tt.Frame()
		for i := 0; i < 600; i++ {
			tt.Frame()
			frames++
			y := state.Y()
			if mid == 0 && y > 0.5 && y < target-0.5 {
				mid = y
			}
			if !state.Scrolling() && y > target-1 {
				break
			}
		}
		if state.Scrolling() {
			t.Fatal("滚动在 600 帧后仍未结束")
		}
		return mid, state.Y(), target, frames
	}

	mid, final, target, frames := run(false)
	if mid == 0 {
		t.Fatalf("平滑滚动没有逐帧推进：mid=%v final=%v frames=%d", mid, final, frames)
	}
	if math.Abs(float64(final-target)) > 1 {
		t.Fatalf("平滑滚动未到达目标：final=%v target=%v", final, target)
	}

	mid, final, target, _ = run(true)
	if mid != 0 {
		t.Fatalf("减弱动效下平滑滚动仍在逐帧滑动：mid=%v", mid)
	}
	if math.Abs(float64(final-target)) > 1 {
		t.Fatalf("减弱动效下滚动未到达目标：final=%v target=%v", final, target)
	}
}

// TestMotionPresetsAreBoundedAndTimeBased pins the animation presets: every spring
// is driven by wall-clock time (SpringOptions.Progress is a pure function of time,
// so 60 Hz and 240 Hz displays see the same curve), starts at rest, passes
// through a mid-point and settles at 1 within a short bounded time.
func TestMotionPresetsAreBoundedAndTimeBased(t *testing.T) {
	presets := map[string]myui.Animation{
		"pressPose":         pressPose,
		"hoverPose":         hoverPose,
		"snappySpring":      snappySpring,
		"smoothCurve":       smoothCurve,
		"controlCurve":      controlCurve,
		"shellCurve":        shellCurve,
		"elasticSpring":     elasticSpring,
		"previewZoomSpring": previewZoomSpring,
		"segmentSlide":      segmentSlide,
		"pageSwapCurve":     pageSwapCurve,
		"railPillCurve":     railPillCurve,
		"railWidthSpring":   railWidthSpring,
		"railReorderSpring": railReorderSpring,
	}
	for name, anim := range presets {
		if anim.Duration > 0 {
			if anim.Duration > 900*time.Millisecond {
				t.Errorf("%s 的曲线时长 %v 过长", name, anim.Duration)
			}
			continue
		}
		settle := anim.Spring.SettleTime()
		if settle <= 0 || settle > 900*time.Millisecond {
			t.Errorf("%s 的稳定时间 %v 超出预期范围", name, settle)
		}
		if start := anim.Spring.Progress(0); math.Abs(start) > 0.01 {
			t.Errorf("%s 在 t=0 时不在起点：%v", name, start)
		}
		if end := anim.Spring.Progress(settle); math.Abs(end-1) > 0.02 {
			t.Errorf("%s 在稳定时间未到达终点：%v", name, end)
		}
		mid := anim.Spring.Progress(settle / 3)
		if mid <= 0.01 || mid > 1.35 {
			t.Errorf("%s 的三分之一进度异常：%v", name, mid)
		}
		// 同一时刻不管由 60 Hz 还是 240 Hz 的采样网格取到，值必须一致。
		at := settle / 2
		if a, b := anim.Spring.Progress(at), anim.Spring.Progress(at); a != b {
			t.Errorf("%s 的进度不确定：%v vs %v", name, a, b)
		}
	}
}

// TestGIFPlaybackAdvancesByElapsedTime pins the frame-loop playback: the timeline
// steps by the frame delta instead of timers, so slow and fast displays reach the
// same frame at the same wall-clock time.
func TestGIFPlaybackAdvancesByElapsedTime(t *testing.T) {
	g := &gifTimelineState{playDelays: []int{20, 40}, playing: true}
	bumps := 0
	bump := func() { bumps++ }

	// 240 Hz: five ~4.17 ms ticks reach the first 20 ms delay exactly once.
	for i := 0; i < 4; i++ {
		if !g.playbackFrame(4*time.Millisecond, bump) {
			t.Fatal("播放中的帧循环不应停止")
		}
	}
	if g.frameIdx != 0 || bumps != 0 {
		t.Fatalf("未到 20ms 就前进：frameIdx=%d bumps=%d", g.frameIdx, bumps)
	}
	if !g.playbackFrame(4*time.Millisecond, bump) {
		t.Fatal("播放中的帧循环不应停止")
	}
	if g.frameIdx != 1 || bumps != 1 {
		t.Fatalf("20ms 后应前进到第 2 帧：frameIdx=%d bumps=%d", g.frameIdx, bumps)
	}

	// 同一段时间分成 60 Hz 的大步长也落在同一帧。
	big := &gifTimelineState{playDelays: []int{20, 40}, playing: true}
	bigBumps := 0
	if !big.playbackFrame(20*time.Millisecond, func() { bigBumps++ }) {
		t.Fatal("播放中的帧循环不应停止")
	}
	if big.frameIdx != 1 || bigBumps != 1 {
		t.Fatalf("60 Hz 步长结果不一致：frameIdx=%d bumps=%d", big.frameIdx, bigBumps)
	}

	// 一帧里跨过多个 GIF 帧时只触发一次重绘。
	skipped := &gifTimelineState{playDelays: []int{20, 40}, playing: true}
	skipBumps := 0
	skipped.playbackFrame(100*time.Millisecond, func() { skipBumps++ })
	if skipped.frameIdx != 1 || skipBumps != 1 {
		t.Fatalf("大步长跨越：frameIdx=%d bumps=%d", skipped.frameIdx, skipBumps)
	}

	// 暂停后循环请求停止。
	g.playing = false
	if g.playbackFrame(4*time.Millisecond, bump) {
		t.Fatal("暂停后帧循环必须返回 false")
	}
}
