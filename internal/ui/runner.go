package ui

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/egoist/mygo"
	"github.com/lllll081926i/imageflow-go/internal/batch"
	"github.com/lllll081926i/imageflow-go/internal/engine"
	"github.com/lllll081926i/imageflow-go/internal/settings"
)

// runBatch executes one job per row and updates the shell state.
//
// runOne handles a single row and returns the engine envelope; the wrapper
// resolves the row status, keeps the counters and repaints the window.
func (a *App) runBatch(verb string, runOne func(index int, item batch.Item) engine.Result) {
	a.runBatchContext(verb, func(ctx context.Context, index int, item batch.Item) engine.Result { return runOne(index, item) })
}

func (a *App) runBatchContext(verb string, runOne func(context.Context, int, batch.Item) engine.Result) {
	a.runOutputBatch(verb, nil, func(ctx context.Context, index int, item batch.Item, _ string) engine.Result {
		return runOne(ctx, index, item)
	})
}

func (a *App) runOutputBatch(verb string, plan func(int, batch.Item) (string, engine.Result), runOne func(context.Context, int, batch.Item, string) engine.Result) {
	a.runOutputBatchWithConcurrency(verb, a.Session.SettingsSnapshot().MaxConcurrency, plan, runOne)
}

func (a *App) runOutputBatchWithConcurrency(verb string, concurrency int, plan func(int, batch.Item) (string, engine.Result), runOne func(context.Context, int, batch.Item, string) engine.Result) {
	notify := false
	if tool, ok := a.ActiveTool().(*UpscaleTool); ok {
		notify = tool.notifyComplete
	}
	window := a.Window

	a.mu.Lock()
	singlePath, onlyFailed, filtered := a.singleItemPath, a.retryFailedOnly, a.filteredOnly
	a.singleItemPath, a.retryFailedOnly, a.filteredOnly = "", false, false
	id := a.ActiveTool().ID()
	owned := a.rowResultTool == id
	a.mu.Unlock()
	var selected map[string]bool
	if singlePath != "" || onlyFailed || filtered {
		selected = make(map[string]bool)
		for _, row := range a.visibleInputRows() {
			if singlePath != "" && row.Path == singlePath || onlyFailed && failedRow(row) || filtered && matchesFilter(row, a.fileFilter) {
				selected[row.Path] = true
			}
		}
		if len(selected) == 0 {
			a.finishRun()
			a.SetStatus("没有符合条件的图片")
			return
		}
	}
	if owned {
		a.Session.ResetSelected(selected)
	} else {
		a.resetRowResults()
	}
	a.resetPlan()
	rows := a.Session.Snapshot()
	indices := make([]int, 0, len(rows))
	for i, row := range rows {
		if selected == nil || selected[row.Path] {
			rows[len(indices)] = row
			indices = append(indices, i)
		}
	}
	rows = rows[:len(indices)]
	cancel := &batch.Cancel{}
	a.Session.Mu.Lock()
	a.Session.Cancel = cancel
	a.Session.Mu.Unlock()
	concurrency = effectiveConcurrency(concurrency, rows)
	go func() {
		defer a.finishRun()
		jobs := make([]batch.Job, len(rows))
		for i := range rows {
			index := indices[i]
			item := rows[i]
			var target string
			planned := engine.OK()
			if plan != nil && !cancel.Cancelled() {
				if err := batch.Execute(func(_ *batch.Cancel) error { target, planned = plan(index, item); return nil }, nil); err != nil {
					planned = engine.Fail("TASK_PANIC", err.Error())
				}
				if planned.Success && !planned.Skipped && target == "" {
					planned = engine.Fail("OUTPUT_PATH", "无法规划输出路径，请检查输出目录或命名设置")
				}
			}
			jobs[i] = func(_ *batch.Cancel) error {
				res := planned
				if res.Success && !res.Skipped {
					if err := batch.Execute(func(_ *batch.Cancel) error { res = runOne(cancel, index, item, target); return nil }, nil); err != nil {
						res = engine.Fail("TASK_PANIC", err.Error())
					}
				}
				if !res.Success {
					if res.ErrorCode == "CANCELLED" {
						a.Session.SetItemStatus(item, "cancelled", "已取消", "")
						return context.Canceled
					}
					status, msg := batch.FailFromResult(res)
					a.Session.SetItemStatus(item, status, msg, "")
					return fmt.Errorf("%s", msg)
				}
				if res.Skipped {
					// The destination was protected by the conflict strategy; nothing was
					// written, so the row says so and leaves both counters alone.
					a.Session.SetItemStatus(item, "skipped", res.Message, "")
					return batch.ErrSkipped
				}
				// 查看结果使用主路径，接续处理保留完整清单。
				out := res.OutputPath
				if out == "" && len(res.Outputs) > 0 {
					out = res.Outputs[0]
				}
				a.Session.SetItemStatus(item, "ok", res.Message, out, res.Outputs...)
				return nil
			}
		}

		results := batch.Run(jobs, concurrency, cancel, func(p batch.Progress) {
			a.Session.Mu.Lock()
			a.Session.Progress = p
			a.Session.Mu.Unlock()
			percent := float32(0)
			if p.Total > 0 {
				percent = float32(p.Completed) / float32(p.Total) * 100
			}
			a.SetProgress(percent, fmt.Sprintf("%s %d/%d，失败 %d", verb, p.Completed, p.Total, p.Failed))
			a.Invalidate()
		})
		var ok, failed, skipped, cancelled int
		for i, r := range results {
			switch r {
			case batch.Done:
				ok++
			case batch.Failed:
				failed++
			case batch.Skipped:
				skipped++
			case batch.Cancelled:
				cancelled++
				// batch.Run never invokes the job for a cancelled row, so the
				// row's status has to be written here; otherwise it stays blank
				// and the cancellation is invisible in the file list.
				a.Session.SetItemStatus(rows[i], "cancelled", "已取消", "")
			}
		}
		a.Session.Mu.Lock()
		a.Session.Running = false
		a.Session.Cancel = nil
		a.Session.Mu.Unlock()
		switch {
		case cancelled > 0:
			// A cancelled run must not be reported as "完成": none of the
			// cancelled rows were ever processed.
			a.SetStatus(fmt.Sprintf("%s已取消：完成 %d 张，取消 %d 张", verb, ok, cancelled))
		case failed == 0 && skipped == 0:
			a.SetStatus(fmt.Sprintf("%s完成：%d 张", verb, ok))
		case failed == 0:
			a.SetStatus(fmt.Sprintf("%s完成：%d 张，跳过 %d", verb, ok, skipped))
		case skipped == 0:
			a.SetStatus(fmt.Sprintf("%s结束：成功 %d，失败 %d", verb, ok, failed))
		default:
			a.SetStatus(fmt.Sprintf("%s结束：成功 %d，失败 %d，跳过 %d", verb, ok, failed, skipped))
		}
		if a.Session.SettingsSnapshot().OpenOutputOnComplete && ok > 0 {
			a.openCompletedPath(a.rowOutputPath(""))
		}
		if notify && window != nil && cancelled == 0 {
			body := fmt.Sprintf("成功 %d 张，失败 %d 张，跳过 %d 张", ok, failed, skipped)
			window.Update(func() {
				if mygo.NotificationsSupported() {
					if err := mygo.NewNotification(mygo.NotificationOptions{ID: "imageflow-upscale-complete",
						Title: "AI 放大完成", Body: body, Silent: true}).Show(); err != nil {
						log.Printf("完成通知失败：%v", err)
					}
				}
			})
		}
		a.Invalidate()
	}()
}

// beginWholeList prepares the session for a tool that consumes every row in one
// engine call (拼接 / PDF). Those tools bypass runBatch, so they must still
// reset the reserved output paths and install a cancel token: without this, a
// previous batch's planned paths could make the conflict strategy skip the job,
// and 停止处理 had no token to signal at all.
func (a *App) beginWholeList() *batch.Cancel {
	a.resetRowResults()
	a.resetPlan()
	cancel := &batch.Cancel{}
	a.Session.Mu.Lock()
	a.Session.Cancel = cancel
	a.Session.Mu.Unlock()
	return cancel
}

func (a *App) resetRowResults() {
	a.Session.ResetStatus()
	tool := a.ActiveTool()
	a.mu.Lock()
	a.rowResultTool = ""
	if tool != nil {
		a.rowResultTool = tool.ID()
	}
	a.mu.Unlock()
}

// endWholeList 释放取消令牌；只有未提交输出的取消结果才覆盖行状态。
func (a *App) endWholeList(cancel *batch.Cancel, rows []batch.Item, result ...engine.Result) bool {
	a.Session.Mu.Lock()
	a.Session.Cancel = nil
	a.Session.Mu.Unlock()
	if cancel == nil || !cancel.Cancelled() {
		return false
	}
	// 已提交的输出必须显示实际结果，不能被稍后到达的取消覆盖。
	if len(result) > 0 && result[0].ErrorCode != "CANCELLED" {
		return false
	}
	a.SetStatus("已取消：完成 0 张，取消 " + fmt.Sprint(len(rows)) + " 张")
	for _, item := range rows {
		a.Session.SetItemStatus(item, "cancelled", "已取消", "")
	}
	a.SetProgress(0, "")
	a.Invalidate()
	return true
}

// batchPixelBudget bounds the approximate total pixels decoded at once. The
// user's MaxConcurrency can reach 32 while one 64 MP image needs about 256 MB as
// NRGBA before any working copy, so large inputs lower the worker count instead
// of multiplying that peak. Unknown dimensions keep the requested concurrency.
const batchPixelBudget = 32_000_000

func effectiveConcurrency(requested int, rows []batch.Item) int {
	if requested < 1 {
		requested = 1
	}
	maxPixels := 0
	for _, row := range rows {
		if row.Width > 0 && row.Height > 0 {
			if pixels := row.Width * row.Height; pixels > maxPixels {
				maxPixels = pixels
			}
		}
	}
	if maxPixels <= 0 {
		return requested
	}
	limit := batchPixelBudget / maxPixels
	if limit < 1 {
		limit = 1
	}
	if limit < requested {
		return limit
	}
	return requested
}

// outputPathFor builds the destination for one row under the current settings,
// resolving name collisions against everything already planned in this batch and
// against the filesystem, per the configured conflict strategy.
//
// The second result reports that the row must be left alone because the target
// exists and the strategy is 跳过. The caller returns engine.Skip for it; before
// this the resolved path went straight to the encoder, so the 跳过 strategy wrote
// over the file it was supposed to protect.
func (a *App) outputPathFor(item batch.Item, op, ext string, seq int) (string, bool) {
	return a.outputPathWithPrefix(item, op, ext, seq, "")
}

func (a *App) outputPathWithPrefix(item batch.Item, op, ext string, seq int, prefix string) (string, bool) {
	s := a.Session.SettingsSnapshot()
	if prefix != "" {
		if s.OutputTemplate == "" {
			s.OutputTemplate = "{basename}"
		}
		s.OutputTemplate = prefix + s.OutputTemplate
	}
	if normalized := engine.OutputExtension(ext); normalized != "" {
		ext = normalized
	}
	base := batch.BuildOutputPath(s, item.Path, item.RelPath, op, ext, seq)
	return a.reserveOutput(base, s)
}

func (a *App) outputDirectoryFor(item batch.Item, suffix string) (string, bool) {
	s := a.Session.SettingsSnapshot()
	return a.reserveOutput(outputDirFor(s, item, suffix), s)
}

func (a *App) reserveOutput(base string, s settings.Settings) (string, bool) {
	if base == "" {
		return "", false
	}
	strategy := string(s.ConflictStrategy)
	a.planMu.Lock()
	defer a.planMu.Unlock()
	resolved, exists, err := a.planned.Reserve(base, strategy)
	if err != nil {
		return "", false
	}
	if strategy == string(settings.ConflictSkip) && exists {
		return resolved, true
	}
	return resolved, false
}

func (a *App) finishRun() {
	a.SetRunning(false)
	a.Invalidate()
}

// resetPlan clears the reserved paths before a batch starts.
func (a *App) resetPlan() {
	a.planMu.Lock()
	clear(a.planned)
	a.planMu.Unlock()
}

// runFileBatch 对每个输入文件规划唯一输出路径并并发运行单文件作业。
func (a *App) runFileBatch(verb, op, ext string, runOne func(context.Context, int, batch.Item, string) engine.Result) {
	a.runOutputBatch(verb, func(index int, item batch.Item) (string, engine.Result) {
		target, skip := a.outputPathFor(item, op, ext, index+1)
		if skip {
			return target, engine.Skip("目标文件已存在，已按设置跳过")
		}
		return target, engine.OK()
	}, runOne)
}

// runDirBatch 对每个输入文件规划唯一输出目录并并发运行拆分子目录作业。
func (a *App) runDirBatch(verb, suffix string, runOne func(context.Context, int, batch.Item, string) engine.Result) {
	a.runOutputBatch(verb, func(_ int, item batch.Item) (string, engine.Result) {
		target, skip := a.outputDirectoryFor(item, suffix)
		if skip {
			return target, engine.Skip("目标目录已存在，已按设置跳过")
		}
		return target, engine.OK()
	}, runOne)
}

func extOf(outputFormat string) string {
	switch strings.ToLower(strings.TrimSpace(outputFormat)) {
	case "gif":
		return "gif"
	case "apng":
		return "apng"
	case "pdf":
		return "pdf"
	}
	if ext := engine.OutputExtension(outputFormat); ext != "" {
		return ext
	}
	return "png"
}
