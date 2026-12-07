package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

func walkNonTestGo(t *testing.T, fn func(rel string, f *ast.File)) {
	t.Helper()
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			base := d.Name()
			if base == ".git" || base == ".trash" || base == "build" || base == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		fn(filepath.ToSlash(path), f)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestNoCGOImports enforces pure-Go cross-compilation without cgo dependencies.
func TestNoCGOImports(t *testing.T) {
	walkNonTestGo(t, func(rel string, f *ast.File) {
		for _, imp := range f.Imports {
			if strings.Trim(imp.Path.Value, `"`) == "C" {
				t.Errorf("%s imports cgo package \"C\"", rel)
			}
		}
	})
}

// TestNoFFmpegSubprocess enforces pure-Go video/animation decoding with no external ffmpeg binary.
func TestNoFFmpegSubprocess(t *testing.T) {
	walkNonTestGo(t, func(rel string, f *ast.File) {
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "Command" && sel.Sel.Name != "CommandContext") {
				return true
			}
			for _, arg := range call.Args {
				if lit, ok := arg.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					v := strings.ToLower(strings.Trim(lit.Value, `"`))
					if strings.Contains(v, "ffmpeg") || strings.Contains(v, "ffprobe") {
						t.Errorf("%s invokes %s via exec", rel, v)
					}
				}
			}
			return true
		})
	})
}

// TestNoBundledAIWeights ensures optional AI binaries and weights are not shipped in source tree.
func TestNoBundledAIWeights(t *testing.T) {
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			base := d.Name()
			if base == ".git" || base == ".trash" || base == "build" || base == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext == ".onnx" || ext == ".bin" || ext == ".param" || strings.EqualFold(d.Name(), "onnxruntime.dll") {
			t.Errorf("forbidden bundled AI artifact in repo: %s", filepath.ToSlash(path))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestEngineIsolationFromUI prevents headless core packages from depending on GUI packages.
func TestEngineIsolationFromUI(t *testing.T) {
	corePrefixes := []string{
		"internal/engine/", "internal/codec/", "internal/cutout/",
		"internal/upscale/", "internal/onnxrt/", "internal/colorprofile/",
		"internal/paths/", "internal/batch/", "internal/netdl/",
	}
	walkNonTestGo(t, func(rel string, f *ast.File) {
		isCore := false
		for _, p := range corePrefixes {
			if strings.HasPrefix(rel, p) {
				isCore = true
				break
			}
		}
		if !isCore {
			return
		}
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if strings.Contains(p, "github.com/egoist/mygo") || strings.HasSuffix(p, "/internal/ui") {
				t.Errorf("core file %s must not import UI package %s", rel, p)
			}
		}
	})
}

// TestNoRawWriteFileInOutputPipelines ensures engine/codec image outputs write atomically rather than os.WriteFile.
func TestNoRawWriteFileInOutputPipelines(t *testing.T) {
	walkNonTestGo(t, func(rel string, f *ast.File) {
		if !strings.HasPrefix(rel, "internal/codec/") && !strings.HasPrefix(rel, "internal/engine/") {
			return
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "os" && sel.Sel.Name == "WriteFile" {
				t.Errorf("%s calls os.WriteFile directly; use output.Atomic or codec.Save", rel)
			}
			return true
		})
	})
}
