package ui

import (
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
)

func TestHomePostcardInteraction(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		a := newTestApp(t)
		a.ShowHome = true
		a.Settings.UIReducedMotion = reduced
		a.Sync()
		clock := time.Date(2026, 6, 2, 16, 59, 55, 0, time.FixedZone("本地", 8*3600))
		tt := myui.NewTester(func() { a.homePostcardAt(newStyle(false), func() time.Time { return clock }) }, 960, 620)
		tt.Frame()
		r, ok := tt.Find("和看板娘打招呼")
		if !ok || r.H < 180 {
			t.Fatal("没有显示首页插画")
		}
		tt.MoveTo(myui.Point{X: r.X + r.W*.75, Y: r.Y + 105})
		tt.Frame()
		if !reduced && !tt.FrameRequested() {
			t.Error("指针移动后没有请求动画帧")
		}
		for range 3 {
			if err := tt.Click("和看板娘打招呼"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText(lakeTitles[0]) || !tt.HasText("今天也要开心呀！") {
				t.Fatal("打招呼改变了景色或没有回应")
			}
		}
		tt.Advance(2 * time.Second)
		if tt.HasText("今天也要开心呀！") || !tt.HasText("打个招呼") {
			t.Fatal("回应未复位")
		}
		for i, hour := range []int{17, 19, 0, 6, 21, 18} {
			clock = time.Date(2026, 6, 2, hour, 0, 0, 0, clock.Location())
			tt.Advance(time.Minute)
			tt.Frame()
			expected := []int{1, 2, 2, 0, 2, 1}[i]
			if !tt.HasText(lakeTitles[expected]) {
				t.Fatalf("本地时间 %d 点景色不符 %v", hour, tt.Texts())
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
