package ui

import (
	"testing"

	"github.com/lllll081926i/imageflow-go/internal/batch"
)

func TestEffectiveConcurrencyRespectsPixelBudget(t *testing.T) {
	rows := func(w, h int) []batch.Item {
		return []batch.Item{{Width: w, Height: h}}
	}
	if got := effectiveConcurrency(8, rows(1000, 1000)); got != 8 {
		t.Errorf("1 MP rows concurrency = %d, want 8", got)
	}
	if got := effectiveConcurrency(8, rows(16000, 4000)); got != 1 {
		// 64 MP exceeds the whole budget: must clamp to a single worker.
		t.Errorf("64 MP row concurrency = %d, want 1", got)
	}
	if got := effectiveConcurrency(32, rows(4000, 4000)); got != 2 {
		t.Errorf("16 MP row concurrency = %d, want 2", got)
	}
	if got := effectiveConcurrency(29, nil); got != 29 {
		t.Errorf("unknown dimensions concurrency = %d, want requested 29", got)
	}
	if got := effectiveConcurrency(0, rows(100, 100)); got != 1 {
		t.Errorf("zero request = %d, want 1", got)
	}
}
