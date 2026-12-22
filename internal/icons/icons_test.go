package icons

import (
	"bytes"
	"image"
	"testing"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

func iconView() {
	View(Folder()).Style(
		s.Width(32),
		s.Height(32),
		s.TextColor(s.RGB(30, 30, 30)),
	).Label("测试图标")
}

// TestViewAnimatesOnHover pins the ported Kubai line runtime: the icon paints
// its resting frame first, asks for frames while the pointer is over it, and
// comes to rest again without leaving work running.
func TestViewAnimatesOnHover(t *testing.T) {
	tt := myui.NewTester(iconView, 64, 64)
	tt.Frame()
	rest := tt.Image()
	if _, ok := tt.Find("测试图标"); !ok {
		t.Fatal("图标没有挂载")
	}

	if err := tt.Hover("测试图标"); err != nil {
		t.Fatal(err)
	}
	if !tt.FrameRequested() {
		t.Fatal("悬停后没有请求动画帧")
	}
	changed := false
	for i := 0; i < 90; i++ {
		tt.Frame()
		if !imagesEqual(tt.Image(), rest) {
			changed = true
		}
	}
	if !changed {
		t.Fatal("悬停期间图标画面没有任何变化")
	}
	if tt.FrameRequested() {
		t.Fatal("动画播放结束后仍在请求帧")
	}
	if untracked := tt.Untracked(); len(untracked) > 0 {
		t.Fatalf("动效读取了未被跟踪的信号：%v", untracked)
	}
}

// TestViewRespectsReducedMotion pins that the animation steps out of the way
// when the window asks for less motion.
func TestViewRespectsReducedMotion(t *testing.T) {
	tt := myui.NewTester(iconView, 64, 64)
	tt.SetReduceMotion(true)
	tt.Frame()
	if err := tt.Hover("测试图标"); err != nil {
		t.Fatal(err)
	}
	if tt.FrameRequested() {
		t.Fatal("减弱动效下悬停仍请求动画帧")
	}
}

func imagesEqual(a, b *image.RGBA) bool { return bytes.Equal(a.Pix, b.Pix) }
