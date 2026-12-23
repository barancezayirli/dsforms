package handler

import (
	"math"
	"testing"
)

func TestTheLinesBehindTheChartStandAtTheirNumbers(t *testing.T) { // GRD-R16
	t.Parallel()
	for _, most := range []int{0, 1, 2, 3, 4, 5, 7, 10, 21, 100, 4812} {
		seen := map[int]bool{}
		for _, line := range GridLines(most) {
			if seen[line.Value] {
				t.Errorf("GRD-R16 highest day %d: two lines say %d", most, line.Value)
			}
			seen[line.Value] = true
			at := 100.0 // nothing at the foot
			if most > 0 {
				at = 100 * (1 - float64(line.Value)/float64(most))
			}
			if math.Abs(line.Top-at) > .5 {
				t.Errorf("GRD-R16 highest day %d: the line that says %d stands %.1f%% down, and a bar of %d ends at %.1f%%", most, line.Value, line.Top, line.Value, at)
			}
		}
		if !seen[0] || !seen[most] {
			t.Errorf("GRD-R16 highest day %d: the lines are at %v, without the foot or the highest", most, seen)
		}
	}
}
