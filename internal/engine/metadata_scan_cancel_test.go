package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestScanMetadataReportsCancellation(t *testing.T) {
	_, in := contextTestInput(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	scan := ScanMetadata(ctx, []string{in, in, in})
	if !scan.Cancelled {
		t.Fatalf("cancelled scan = %+v, want Cancelled=true", scan)
	}
	if scan.Scanned != 0 || scan.Total != 3 {
		t.Fatalf("cancelled scan counts = %+v, want Scanned=0 Total=3", scan)
	}
}

func TestExportExifFrameHonorsCanceledContext(t *testing.T) {
	dir, in := contextTestInput(t)
	out := filepath.Join(dir, "frame.jpg")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res := ExportExifFrameContext(ctx, in, out, false)
	if res.Success || res.ErrorCode != "CANCELLED" {
		t.Fatalf("ExportExifFrameContext canceled = %+v, want CANCELLED", res)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("cancelled frame export wrote %s", out)
	}
}
