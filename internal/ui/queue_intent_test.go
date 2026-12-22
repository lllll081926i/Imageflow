package ui

import "testing"

func TestBlockedRetryDoesNotLeakIntoNextRun(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	seedInputs(t, a, 2)
	a.openTool(a.toolIndex(ToolConvert))
	rows := a.Session.Snapshot()
	a.Session.SetItemStatus(rows[0], "failed", "模拟失败", "")

	a.cacheCleaning.Store(true)
	a.retryFailed()
	a.mu.Lock()
	leaked := a.retryFailedOnly
	a.mu.Unlock()
	if leaked {
		t.Fatal("Start 拒绝运行后 retryFailedOnly 仍残留")
	}
	a.cacheCleaning.Store(false)
	// A normal run must process every row, not just the previously failed one.
	a.Start()
	waitForRun(t, a)
	for _, row := range a.Session.Snapshot() {
		if row.Status != "ok" {
			t.Fatalf("普通运行未处理全部行：%+v", row)
		}
	}
}
