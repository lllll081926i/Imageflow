package upscale

import "testing"

func TestPlanNativeAndDouble(t *testing.T) {
	for _, c := range []struct {
		w, h, f, custom, native int
		double                  bool
		want                    int
	}{
		{4000, 3000, 2, 0, 4, false, 0}, {4000, 3000, 2, 0, 2, false, 8000},
		{4000, 3000, 2, 1024, 4, false, 0}, {4000, 3000, 2, 1024, 2, false, 1024},
		{2000, 1500, 2, 0, 4, true, 0}, {2000, 1500, 2, 0, 2, true, 8000},
		{1200, 800, 0, 0, 2, true, 4800}, {8200, 100, 2, 200, 2, false, 0},
	} {
		w, _, err := PlanSize(c.w, c.h, c.f, c.custom, c.double, c.native)
		if w != c.want || (err != nil) != (c.want == 0) {
			t.Fatalf("预检错误 %+v，结果 %d %v", c, w, err)
		}
	}
}
