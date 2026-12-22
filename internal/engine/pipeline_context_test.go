package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRunPipelineHonorsCanceledContext(t *testing.T) {
	dir, in := contextTestInput(t)
	out := filepath.Join(dir, "flow-out.webp")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res := RunPipeline(ctx, in, out, BuiltinPipelineRecipes[0].Config, 1, "")
	if res.Success || res.ErrorCode != "CANCELLED" {
		t.Fatalf("RunPipeline canceled = %+v, want CANCELLED", res)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("cancelled pipeline wrote output %s", out)
	}
}
