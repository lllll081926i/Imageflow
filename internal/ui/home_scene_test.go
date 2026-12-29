package ui

import (
	"image"
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
)

func TestPostcardFaceResponses(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		a := newTestApp(t)
		defer a.CancelStudioWork()
		a.ShowHome = true
		height := float32(900)
		if reduced {
			height = 620
		}
		tt := myui.NewTesterWith(a.View, 1200, height, myui.TesterOptions{ReduceMotion: reduced})
		r, ok := tt.Find("和看板娘打招呼")
		if !ok {
			t.Fatal("缺少首页插画")
		}
		cx, scale := r.X+r.W*friendCenter, friendScale(r)
		for _, hit := range []struct {
			x, y  float32
			reply string
		}{
			{0, 85, "再摸一下嘛～"},
			{-48, 169, "好痒呀！"},
			{48, 169, "被你发现啦！"},
			{0, 169, "咦？怎么啦？"},
			{0, 227, "咔嚓，合个影！"},
		} {
			tt.ClickAt(myui.Point{X: cx + hit.x*scale, Y: r.Y + r.H - (lakeHeight-hit.y)*scale})
			tt.Advance(45 * time.Millisecond)
			if !tt.HasText(hit.reply) {
				t.Fatalf("点击 %v 未收到对应回应", hit)
			}
		}
		tt.Advance(2 * time.Second)
		if tt.HasText("咔嚓，合个影！") || tt.FrameRequested() {
			t.Fatal("连续点击后没有恢复静止")
		}
		if err := tt.Focus("和看板娘打招呼"); err != nil {
			t.Fatal(err)
		}
		// 在同一指针位置用键盘轮换，逐一比较脸部像素。
		face := image.Rect(int(cx-65*scale), int(r.Y+r.H-115*scale), int(cx+65*scale), int(r.Y+r.H-66*scale))
		seen := []*image.RGBA{tt.Image()}
		for i := friendHappy; i <= friendCurious; i++ {
			tt.Key(0, myui.KeySpace)
			tt.Advance(750 * time.Millisecond)
			frame := tt.Image()
			for j, prev := range seen {
				if frameDifference(frame, prev, face) == 0 {
					t.Fatalf("表情 %d 和 %d 相同", i, j)
				}
			}
			seen = append(seen, frame)
		}
		tt.Advance(2 * time.Second)
		if reduced && frameDifference(tt.Image(), seen[0], face) != 0 {
			t.Fatal("最后一次回应结束后表情未复位")
		}
	}
}

func TestHomePostcardInteraction(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		a := newTestApp(t)
		a.ShowHome = true
		a.Sync()
		clock := time.Date(2026, 6, 2, 16, 59, 55, 0, time.FixedZone("本地", 8*3600))
		tt := myui.NewTesterWith(func() {
			a.homePostcardAt(newStyle(false), &homeSearch{all: myui.NewSignal(false)}, func() time.Time { return clock })
		}, 960, 620, myui.TesterOptions{ReduceMotion: reduced})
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
		for _, reply := range []string{"今天也要开心呀！", "再摸一下嘛～", "好痒呀！"} {
			if err := tt.Click("和看板娘打招呼"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText(reply) {
				t.Fatal("打招呼改变了景色或没有回应")
			}
		}
		tt.Advance(2 * time.Second)
		if tt.HasText("好痒呀！") || !tt.HasText("今天想做点什么？") {
			t.Fatal("回应未复位")
		}
		for i, hour := range []int{17, 19, 0, 6, 21, 18} {
			clock = time.Date(2026, 6, 2, hour, 0, 0, 0, clock.Location())
			tt.Advance(time.Minute)
			tt.Frame()
			expected := []int{1, 2, 2, 0, 2, 1}[i]
			look, ok := tt.AccessNamed("看板娘装扮")
			if !ok || !strings.Contains(look.Description, lakeTitles[expected]+" · "+friendLooks[expected+1]) {
				t.Fatalf("本地时间 %d 点景色不符 %v", hour, look.Description)
			}
		}
		for range 90 {
			tt.Frame()
		}
		before := tt.Stats()
		for range 6 {
			tt.Frame()
		}
		if (reduced && tt.Stats().Frames != before.Frames) || tt.FrameRequested() || tt.Stats().Made != before.Made {
			t.Fatal("首页空闲动效重复创建元素或请求连续帧")
		}
		a.CancelStudioWork()
	}
}
