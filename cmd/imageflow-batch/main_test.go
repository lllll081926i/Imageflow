package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func runBatchHelper(t *testing.T, args ...string) (string, error) {
	t.Helper()
	full := append([]string{"-test.run=^TestBatchCommandHelper$", "--"}, args...)
	out, err := exec.Command(os.Args[0], full...).CombinedOutput()
	return string(out), err
}

func writeTestPNG(t *testing.T, path string, shade uint8) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 32, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 32; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: shade + uint8(x), G: shade + uint8(y), B: 120, A: 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestBatchNewToolsAndFlags covers the 3.3.x CLI additions: pipeline recipes,
// metadata stripping, dedupe reports, target KB, resize controls and the
// conflict strategy.
func TestBatchNewToolsAndFlags(t *testing.T) {
	t.Run("metadata", func(t *testing.T) {
		dir := t.TempDir()
		in := filepath.Join(dir, "photo.png")
		writeTestPNG(t, in, 10)
		if out, err := runBatchHelper(t, "-tool", "metadata", "-out", dir, in); err != nil {
			t.Fatalf("metadata failed: %v\n%s", err, out)
		}
		if _, err := os.Stat(filepath.Join(dir, "photo_clean.png")); err != nil {
			t.Fatalf("metadata output missing: %v", err)
		}
	})

	t.Run("pipeline", func(t *testing.T) {
		dir := t.TempDir()
		in := filepath.Join(dir, "photo.png")
		writeTestPNG(t, in, 20)
		if out, err := runBatchHelper(t, "-tool", "pipeline", "-recipe", "blog", "-out", dir, in); err != nil {
			t.Fatalf("pipeline failed: %v\n%s", err, out)
		}
		if _, err := os.Stat(filepath.Join(dir, "photo_flow.jpg")); err != nil {
			t.Fatalf("pipeline output missing: %v", err)
		}
	})

	t.Run("dedupe", func(t *testing.T) {
		dir := t.TempDir()
		a := filepath.Join(dir, "a.png")
		b := filepath.Join(dir, "b.png")
		writeTestPNG(t, a, 30)
		raw, err := os.ReadFile(a)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(b, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := runBatchHelper(t, "-tool", "dedupe", "-threshold", "4", "-json", "-out", dir, a, b)
		if err != nil {
			t.Fatalf("dedupe failed: %v\n%s", err, out)
		}
		start := strings.Index(out, "{")
		end := strings.LastIndex(out, "}")
		if start < 0 || end <= start {
			t.Fatalf("no JSON report: %s", out)
		}
		var rep report
		if err := json.Unmarshal([]byte(out[start:end+1]), &rep); err != nil {
			t.Fatalf("invalid JSON report: %v\n%s", err, out)
		}
		if rep.Dedupe == nil || rep.Dedupe.Duplicates != 1 {
			t.Fatalf("dedupe report = %+v", rep.Dedupe)
		}
	})

	t.Run("resize-targetkb-conflict", func(t *testing.T) {
		dir := t.TempDir()
		in := filepath.Join(dir, "photo.png")
		writeTestPNG(t, in, 40)
		if out, err := runBatchHelper(t, "-tool", "resize", "-resize-mode", "long_edge", "-resize-value", "16", "-out", dir, in); err != nil {
			t.Fatalf("resize failed: %v\n%s", err, out)
		}
		if _, err := os.Stat(filepath.Join(dir, "photo.png")); err != nil {
			t.Fatalf("resize output missing: %v", err)
		}
		// Second run with skip must leave the existing output untouched.
		if out, err := runBatchHelper(t, "-tool", "resize", "-resize-mode", "long_edge", "-resize-value", "8", "-conflict", "skip", "-out", dir, in); err != nil {
			t.Fatalf("skip run failed: %v\n%s", err, out)
		}
		if out, err := runBatchHelper(t, "-tool", "compress", "-format", "jpg", "-target-kb", "500", "-json", "-out", dir, in); err != nil {
			t.Fatalf("compress failed: %v\n%s", err, out)
		} else if !strings.Contains(out, "体积上限") {
			t.Fatalf("compress report missing target KB status: %s", out)
		}
	})

	t.Run("overwrite-keeps-duplicate-basenames-apart", func(t *testing.T) {
		dir := t.TempDir()
		one := filepath.Join(dir, "a")
		two := filepath.Join(dir, "b")
		for _, sub := range []string{one, two} {
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		inA := filepath.Join(one, "same.png")
		inB := filepath.Join(two, "same.png")
		writeTestPNG(t, inA, 10)
		writeTestPNG(t, inB, 90)
		outDir := filepath.Join(dir, "out")
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if output, err := runBatchHelper(t, "-tool", "convert", "-format", "jpg", "-conflict", "overwrite", "-out", outDir, inA, inB); err != nil {
			t.Fatalf("overwrite convert failed: %v\n%s", err, output)
		}
		if _, err := os.Stat(filepath.Join(outDir, "same.jpg")); err != nil {
			t.Fatalf("first output missing: %v", err)
		}
		if _, err := os.Stat(filepath.Join(outDir, "same_1.jpg")); err != nil {
			t.Fatalf("second output missing: %v", err)
		}
		// Re-running with overwrite keeps the plain name for the first input.
		if output, err := runBatchHelper(t, "-tool", "convert", "-format", "jpg", "-conflict", "overwrite", "-out", outDir, inA); err != nil {
			t.Fatalf("overwrite rerun failed: %v\n%s", err, output)
		}
	})
}

func TestBatchCommandHelper(t *testing.T) {
	separator := slices.Index(os.Args, "--")
	if separator < 0 {
		return
	}
	os.Args = append(os.Args[:1], os.Args[separator+1:]...)
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ExitOnError)
	main()
}

func TestBatchCommandPreservesExistingFiles(t *testing.T) {
	fixture := bytes.Buffer{}
	if err := png.Encode(&fixture, image.NewNRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		tool, format, existing, renamed string
		stitch                          bool
	}{
		{"convert", "jpeg", "photo.jpg", "photo_1.jpg", false},
		{"resize", "tif", "photo.tiff", "photo_1.tiff", false},
		{"stitch", "png", "stitched.png", "stitched_1.png", true},
		{"pdf", "png", "document.pdf", "document_1.pdf", false},
	} {
		t.Run(test.tool, func(t *testing.T) {
			dir := t.TempDir()
			input := filepath.Join(dir, "photo.png")
			if err := os.WriteFile(input, fixture.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			existing := filepath.Join(dir, test.existing)
			original := []byte("保留旧文件")
			if test.stitch {
				original = fixture.Bytes()
			}
			if err := os.WriteFile(existing, original, 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{"-test.run=^TestBatchCommandHelper$", "--", "-tool", test.tool, "-format", test.format, "-out", dir, input}
			if test.stitch {
				args = append(args, existing)
			}
			if output, err := exec.Command(os.Args[0], args...).CombinedOutput(); err != nil {
				t.Fatalf("命令失败：%v\n%s", err, output)
			}
			current, err := os.ReadFile(existing)
			if err != nil || !bytes.Equal(current, original) {
				t.Fatalf("旧文件未保留：%v", err)
			}
			if _, err := os.Stat(filepath.Join(dir, test.renamed)); err != nil {
				t.Fatal(err)
			}
		})
	}
}
