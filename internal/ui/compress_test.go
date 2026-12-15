package ui

import (
	"os"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
)

func TestRunCompressEndToEnd(t *testing.T) {
	a := newTestApp(t)
	seedInputs(t, a, 3)
	found := false
	for i, tool := range a.Tools {
		if _, ok := tool.(*CompressTool); ok {
			a.Active = i
			found = true
			break
		}
	}
	if !found {
		t.Fatal("侧边栏缺少图片压缩页")
	}
	a.Start()
	waitForRun(t, a)
	assertAllOK(t, a)
	for _, row := range a.Session.Snapshot() {
		in, err := os.Stat(row.Path)
		if err != nil {
			t.Fatal(err)
		}
		out, err := os.Stat(row.Output)
		if err != nil {
			t.Fatal(err)
		}
		if out.Size() > in.Size() || row.Message == "" {
			t.Fatalf("压缩大小或结果说明异常：%+v", row)
		}
		if strings.Contains(row.Message, "字节") {
			t.Fatalf("压缩结果仍以字节显示：%q", row.Message)
		}
	}
}

func TestFileBrowserCompactSpacingAndFullCompressionMessage(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	seedInputs(t, a, 12)
	a.openTool(appToolIndex(t, a, ToolCompress))
	rows := a.Session.Snapshot()
	msg := "3.1 MB → 823 KB (-74%)"
	a.mu.Lock()
	a.rowResultTool = ToolCompress
	a.mu.Unlock()
	for _, item := range rows {
		a.Session.SetItemStatus(item, "ok", msg, item.Path)
	}
	a.syncItems()

	for mode, name := range []string{"列表", "网格", "紧凑"} {
		t.Run(name, func(t *testing.T) {
			a.fileLayout = mode
			a.Sync()
			tt := myui.NewTester(a.View, 1440, 900)
			tt.Frame()
			tt.Frame()

			if !tt.HasText(msg) {
				t.Fatalf("%s 视图未完整显示压缩体积变化 %q，实际文本：%v", name, msg, tt.Texts())
			}

			first, ok1 := tt.Find("预览 " + rows[0].Name)
			second, ok2 := tt.Find("预览 " + rows[1].Name)
			if !ok1 || !ok2 {
				t.Fatalf("%s 视图缺少前两项：ok1=%v ok2=%v", name, ok1, ok2)
			}
			drop, okDrop := tt.Find("拖放区")
			if !okDrop {
				t.Fatal("缺少拖放区")
			}
			// Left margin inside dropArea must stay tight (<= 14px, vs old 32px).
			if inset := first.X - drop.X; inset > 14 {
				t.Fatalf("%s 视图左边距过大：%v (drop=%+v first=%+v)", name, inset, drop, first)
			}
			if mode == 0 {
				gapY := second.Y - (first.Y + first.H)
				if gapY < 1 || gapY > 6 {
					t.Fatalf("列表视图行间距不紧凑：%v (first=%+v second=%+v)", gapY, first, second)
				}
				if first.H > 50 {
					t.Fatalf("列表行过高：%v", first.H)
				}
			} else {
				gapX := second.X - (first.X + first.W)
				if gapX < 1 || gapX > 8 {
					t.Fatalf("%s 视图列间距不紧凑：%v (first=%+v second=%+v)", name, gapX, first, second)
				}
			}
			dumpImage(t, tt.Image(), "compress-layout-"+name)
		})
	}
}

func appToolIndex(t *testing.T, a *App, id string) int {
	t.Helper()
	idx := a.toolIndex(id)
	if idx < 0 {
		t.Fatalf("missing tool %s", id)
	}
	return idx
}
