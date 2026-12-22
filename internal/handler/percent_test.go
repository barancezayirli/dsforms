package handler

import "testing"

func TestAPercentageIsRoundedDownWithoutLoss(t *testing.T) { // GRD-R16 (lead, 2026-12-21)
	t.Parallel()
	for _, tt := range []struct{ part, of, want int }{
		{29, 100, 29}, {57, 100, 57}, {58, 100, 58}, {999, 1000, 99}, {1, 3, 33}, {2, 3, 66}, {5, 1000, 0},
		{0, 10, 0}, {10, 10, 100}, {0, 0, 0}, {3, 0, 0}, {3, 2, 150},
	} {
		if got := Percent(tt.part, tt.of); got != tt.want {
			t.Errorf("GRD-R16 %d of %d is %d%%, want %d%%", tt.part, tt.of, got, tt.want)
		}
	}
	wrong := 0
	for of := 1; of <= 300; of++ {
		for part := 0; part <= of; part++ {
			// Rounded down: not more than there is, and one more would be.
			if got := Percent(part, of); got*of > part*100 || (got+1)*of <= part*100 {
				if wrong++; wrong <= 3 {
					t.Errorf("GRD-R16 %d of %d is %d%%", part, of, got)
				}
			}
		}
	}
	if wrong > 3 {
		t.Errorf("GRD-R16 %d shares are wrong in all", wrong)
	}
}

func TestAChangeIsSaidAsItIs(t *testing.T) { // GRD-R16 (lead, 2026-12-21)
	t.Parallel()
	for _, tt := range []struct {
		now, before int
		want        string
	}{
		{194, 100, "+94%"}, {129, 100, "+29%"}, {300, 100, "+200%"}, {50, 100, "-50%"}, {71, 100, "-29%"},
		{100, 100, "0%"}, {1009, 1000, "<1%"}, {991, 1000, "<1%"}, {1010, 1000, "+1%"}, {990, 1000, "-1%"}, {1019, 1000, "+1%"},
		{1, 1000, "-99%"}, // something is left, so it is not all gone
		{0, 100, "-100%"}, {0, 0, dash}, {5, 0, dash},
	} {
		if got := deltaLabel(tt.now, tt.before); got != tt.want {
			t.Errorf("GRD-R16 %d after %d is %q, want %q", tt.now, tt.before, got, tt.want)
		}
	}
}
