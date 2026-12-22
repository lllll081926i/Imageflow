package kubai

import (
	"strings"
	"testing"
	"time"
)

func TestGeneratedIconsLoadAndAnimate(t *testing.T) {
	paint := Paint{Ink: "#000000", Light: "#000000", Fill: "#000000", Badge: "#000000"}
	icons := []*Icon{FolderOpen(), Settings(), Undo2(), Type(), CircleCheck(), Download()}
	for _, icon := range icons {
		if icon == nil || icon.Name() == "" {
			t.Fatal("generated icon returned nil or empty name")
		}
		var player Player
		start := time.Unix(0, 0)
		player.Set(icon, Outline, 2, false, true, start)
		rest, more := player.Frame(start, paint)
		if len(rest) == 0 || !strings.HasPrefix(string(rest), "<svg") {
			t.Fatalf("%s rest frame invalid: %.80s", icon.Name(), rest)
		}
		if more {
			t.Fatalf("%s still animating at rest", icon.Name())
		}
		player.Set(icon, Outline, 2, true, false, start)
		if _, more := player.Frame(start, paint); !more {
			t.Fatalf("%s hover did not start animation", icon.Name())
		}
	}
}

func TestStrokeWidthNormalization(t *testing.T) {
	if got := StrokeWidth(0); got != RegularWidth {
		t.Errorf("StrokeWidth(0) = %v, want %v", got, RegularWidth)
	}
	if got := StrokeWidth(1.23456); got != 1.235 {
		t.Errorf("StrokeWidth(1.23456) = %v, want 1.235", got)
	}
}
