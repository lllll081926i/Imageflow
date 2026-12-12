package ui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/lllll081926i/imageflow-go/internal/settings"
)

func srgbLuminance(c s.Color) float64 {
	ch := func(v uint8) float64 {
		x := float64(v) / 255.0
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

func contrastRatio(a, b s.Color) float64 {
	la, lb := srgbLuminance(a), srgbLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func TestStyleTokenHierarchyAndContrast(t *testing.T) {
	white := s.RGB(255, 255, 255)
	for _, dark := range []bool{false, true} {
		st := newStyle(dark)
		if !(st.RadiusCard > st.RadiusPanel && st.RadiusPanel > st.RadiusControl && st.RadiusControl > st.RadiusPill) {
			t.Fatalf("dark=%v radius hierarchy broken: %v %v %v %v", dark, st.RadiusCard, st.RadiusPanel, st.RadiusControl, st.RadiusPill)
		}
		if got := contrastRatio(st.Text, st.Card); got < 7.0 {
			t.Fatalf("dark=%v primary text contrast %.2f < 7.0", dark, got)
		}
		if got := contrastRatio(st.TextSub, st.Card); got < 4.5 {
			t.Fatalf("dark=%v secondary text contrast %.2f < 4.5", dark, got)
		}
		if got := contrastRatio(white, st.BrandGradientTo); got < 4.5 {
			t.Fatalf("dark=%v BrandGradientTo button text contrast %.2f < 4.5", dark, got)
		}
		if dark {
			if got := contrastRatio(st.BrandText, st.Card); got < 4.5 {
				t.Fatalf("dark BrandText contrast %.2f < 4.5", got)
			}
			for name, col := range map[string]s.Color{
				"Shell": st.Shell, "Sidebar": st.Sidebar, "Card": st.Card, "Section": st.Section, "Recessed": st.Recessed,
			} {
				if col.R > 250 || col.G > 250 || col.B > 250 {
					t.Fatalf("dark surface %s exceeds RGB<=250 ceiling: %+v", name, col)
				}
			}
		}
	}
}

func TestFeatureTintsDistinctAndNonFallback(t *testing.T) {
	app := NewApp(settings.Default())
	for _, dark := range []bool{false, true} {
		st := newStyle(dark)
		for i := range app.Tools {
			tint := featureTint(i, st)
			if tint == (s.Color{}) || tint == st.Brand {
				t.Fatalf("dark=%v tool %d missing explicit featureTint", dark, i)
			}
		}
	}
}

func TestUICopyConciseAndFormal(t *testing.T) {
	banned := []string{"傻", "坑", "别", "啥", "搞定", "冻结维护"}
	for _, g := range toolGroups {
		n := utf8.RuneCountInString(g.Hint)
		if n == 0 || n > 32 {
			t.Errorf("group %s hint rune count %d out of 1..32: %q", g.Key, n, g.Hint)
		}
	}
	app := NewApp(settings.Default())
	for _, tool := range app.Tools {
		s := toolSummary[tool.ID()]
		n := utf8.RuneCountInString(s)
		if n == 0 || n > 32 {
			t.Errorf("tool %s summary rune count %d out of 1..32: %q", tool.ID(), n, s)
		}
		for _, w := range banned {
			if strings.Contains(s, w) {
				t.Errorf("tool %s summary contains informal/frozen filler %q: %q", tool.ID(), w, s)
			}
		}
	}
}

func TestMyGoStructAndMotionContracts(t *testing.T) {
	for _, entry := range []struct {
		name string
		anim myui.Animation
	}{
		{"pressPose", pressPose},
		{"hoverPose", hoverPose},
		{"snappySpring", snappySpring},
		{"smoothCurve", smoothCurve},
		{"controlCurve", controlCurve},
		{"shellCurve", shellCurve},
		{"pageSwapCurve", pageSwapCurve},
	} {
		if entry.anim.Duration < 0 || entry.anim.Spring.Duration < 0 {
			t.Fatalf("%s has negative duration: %+v", entry.name, entry.anim)
		}
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, e.Name(), nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", e.Name(), err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				return true
			}
			for _, field := range st.Fields.List {
				if star, ok := field.Type.(*ast.StarExpr); ok {
					if sel, ok := star.X.(*ast.SelectorExpr); ok {
						if id, ok := sel.X.(*ast.Ident); ok && id.Name == "myui" && sel.Sel.Name == "Context" {
							t.Errorf("%s struct %s stores *myui.Context", e.Name(), ts.Name.Name)
						}
					}
				}
			}
			return true
		})
	}
}

func TestReactivityLeaksEmpty(t *testing.T) {
	a := newTestApp(t)
	defer a.CancelStudioWork()
	seedInputs(t, a, 2)
	tt := myui.NewTester(a.View, 1440, 900)
	tt.Frame()
	a.openTool(a.toolIndex(ToolResize))
	a.Sync()
	tt.Frame()
	a.ShowSettings = true
	a.Sync()
	tt.Frame()
	a.ShowSettings = false
	a.Sync()
	tt.Frame()
	if got := tt.Untracked(); len(got) > 0 {
		t.Fatalf("untracked signal reads: %v", got)
	}
	if got := tt.StaticEffects(); len(got) > 0 {
		t.Fatalf("static effects: %v", got)
	}
	if got := tt.OwnedWrites(); len(got) > 0 {
		t.Fatalf("owned writes: %v", got)
	}
}

// TestEditToolSwitchClicksPersistUndoRedoReset exercises real rendered clicks
// on EditTool controls via acceptancePanel (avoiding hidden-viewport false passes
// and verifying persistent switch state + Undo/Redo/Reset + CancelStudioWork).
func TestEditToolSwitchClicksPersistUndoRedoReset(t *testing.T) {
	app := newTestApp(t)
	defer app.CancelStudioWork()
	tool := useTool(t, app, "基础编辑").(*EditTool)
	tester := acceptancePanel(app, tool)

	if err := tester.Click("灰度"); err != nil {
		t.Fatalf("click 灰度: %v", err)
	}
	tester.Frame()
	tester.Frame()
	if !tool.grayscale || !tool.request().Grayscale {
		t.Fatal("灰度 toggle did not persist after extra frames")
	}

	if err := tester.Click("撤销"); err != nil {
		t.Fatalf("click 撤销: %v", err)
	}
	tester.Frame()
	if tool.grayscale || tool.request().Grayscale {
		t.Fatal("撤销 did not revert 灰度")
	}

	if err := tester.Click("重做"); err != nil {
		t.Fatalf("click 重做: %v", err)
	}
	tester.Frame()
	if !tool.grayscale || !tool.request().Grayscale {
		t.Fatal("重做 did not restore 灰度")
	}

	if err := tester.Click("复位"); err != nil {
		t.Fatalf("click 复位: %v", err)
	}
	tester.Frame()
	if tool.grayscale || tool.request().Grayscale {
		t.Fatal("复位 did not clear 灰度")
	}
}
