package main

import (
	"fmt"
	"slices"
	"strconv"
	"testing"
)

// A day of the chart stands clear of the next one, however many days are shown.
func TestTheDaysOfTheChartDoNotRunTogether(t *testing.T) { // GRD-AC40
	t.Parallel()
	r, s := testRouter(t)
	fillAmounts(t, s)
	v := admin(t, r)
	for _, days := range []int{7, 30, 90} {
		a := must(t, v.get(fmt.Sprintf("/admin?range=%d", days)), 200)
		width := map[float64]float64{} // where a day stands, and how wide it is
		for _, el := range a.elements {
			if el.name != "rect" {
				continue
			}
			x, errX := strconv.ParseFloat(el.attr("x"), 64)
			w, errW := strconv.ParseFloat(el.attr("width"), 64)
			if errX != nil || errW != nil || w <= 0 {
				t.Fatalf("GRD-AC40 %d days: a bar at x=%q is width=%q", days, el.attr("x"), el.attr("width"))
			}
			width[x] = w
		}
		at := make([]float64, 0, len(width))
		for x := range width {
			at = append(at, x)
		}
		slices.Sort(at)
		if len(at) != days {
			t.Fatalf("GRD-AC40 the chart of %d days has %d", days, len(at))
		}
		for i := 1; i < len(at); i++ {
			if end := at[i-1] + width[at[i-1]]; end >= at[i] {
				t.Errorf("GRD-AC40 %d days: the day at %g ends at %g, the next begins at %g", days, at[i-1], end, at[i])
				break
			}
		}
	}
}
