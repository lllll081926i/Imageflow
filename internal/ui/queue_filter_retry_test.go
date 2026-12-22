package ui

import "testing"

func TestQueueFilterAndRetryFailed(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	paths := seedInputs(t, a, 3)
	a.openTool(a.toolIndex(ToolConvert))
	a.mu.Lock()
	a.rowResultTool = ToolConvert
	a.mu.Unlock()
	rows := a.Session.Snapshot()
	a.Session.SetItemStatus(rows[0], "failed", "模拟失败", "")
	a.Session.SetItemStatus(rows[1], "ok", "完成", "")
	// rows[2] remains pending

	a.fileFilter = 1
	a.Sync()
	filtered := a.browserInputRows()
	if len(filtered) != 1 || filtered[0].Path != paths[0] {
		t.Fatalf("失败筛选结果异常：%+v", filtered)
	}
	if a.failedInputCount() != 1 {
		t.Fatalf("失败计数 = %d，want 1", a.failedInputCount())
	}
	a.fileFilter = 2
	a.Sync()
	if got := a.browserInputRows(); len(got) != 1 || got[0].Path != paths[1] {
		t.Fatalf("完成筛选结果异常：%+v", got)
	}
	a.fileFilter = 3
	a.Sync()
	if got := a.browserInputRows(); len(got) != 1 || got[0].Path != paths[2] {
		t.Fatalf("待处理筛选结果异常：%+v", got)
	}
	a.fileFilter = 0
	a.Sync()
	if got := a.browserInputRows(); len(got) != 3 {
		t.Fatalf("全部筛选应返回 3 行，got %d", len(got))
	}

	// Retry only the failed row: the completed row's status and the pending
	// row's empty status must stay untouched.
	a.Session.SetItemStatus(rows[1], "skipped", "保留标记", "")
	before := a.Session.Snapshot()
	a.retryFailed()
	waitForRun(t, a)
	after := a.Session.Snapshot()
	if after[0].Status != "ok" {
		t.Fatalf("失败行重试后状态 = %q，want ok（%s）", after[0].Status, after[0].Message)
	}
	// Find by path because the runner may keep order stable.
	for _, row := range after {
		switch row.Path {
		case before[1].Path:
			if row.Status != "skipped" || row.Message != "保留标记" {
				t.Fatalf("非失败行被重新处理：%+v", row)
			}
		case before[2].Path:
			if row.Status != "" {
				t.Fatalf("待处理行被重试处理：%+v", row)
			}
		}
	}
}
