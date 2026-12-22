package main

import (
	"math"
	"testing"
)

func TestATestIsNotChargedForABusyComputer(t *testing.T) {
	for _, c := range []struct{ took, slower, want float64 }{
		{12, 3, 4}, {12, 1, 12}, {12, 0.9, 12}, {12, 0, 12}, {12, math.NaN(), 12}, {12, math.Inf(1), 12},
	} {
		if got := fair(c.took, c.slower); got != c.want {
			t.Errorf("%v s on a computer %v times slower: %v s, want %v", c.took, c.slower, got, c.want)
		}
	}
}

func TestTheSlowdownIsTimePassedForEachSecondOfWork(t *testing.T) {
	for _, c := range []struct{ passed, worked, want float64 }{{9, 3, 3}, {3, 3, 1}, {3, 3.01, 1}, {3, 0, 1}, {0, 0, 1}} {
		if got := ratio(c.passed, c.worked); got != c.want {
			t.Errorf("%v s passed, %v s worked: %v, want %v", c.passed, c.worked, got, c.want)
		}
	}
	stop := make(chan struct{})
	close(stop)
	if got := slowdown(stop); got < 1 || math.IsInf(got, 0) || math.IsNaN(got) {
		t.Errorf("stopped at once it says %v", got)
	}
}
