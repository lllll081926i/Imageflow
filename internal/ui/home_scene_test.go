package ui

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
)

func TestHomePostcardInteraction(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		a := newTestApp(t)
		a.ShowHome = true
		a.Settings.UIReducedMotion = reduced
		a.Sync()
		tt := myui.NewTester(a.View, 960, 620)
		tt.Frame()
		r, ok := tt.Find("切换湖畔景色")
		if !ok || r.H < 180 {
			t.Fatal("没有显示首页插画")
		}
		tt.MoveTo(myui.Point{X: r.X + r.W*.75, Y: r.Y + 105})
		tt.Frame()
		if !reduced && !tt.FrameRequested() {
			t.Error("指针移动后没有请求动画帧")
		}
		for i := 1; i <= 3; i++ {
			if err := tt.Click("切换湖畔景色"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.homeScene != i%3 || !tt.HasText(lakeTitles[i%3]) {
				t.Fatal("标题与相册状态不一致")
			}
		}
		for range 90 {
			tt.Frame()
		}
		before := tt.Stats()
		for range 6 {
			tt.Frame()
		}
		if tt.Stats().Frames != before.Frames || tt.FrameRequested() {
			t.Fatal("首页空闲时仍在绘制")
		}
		a.CancelStudioWork()
	}
}
