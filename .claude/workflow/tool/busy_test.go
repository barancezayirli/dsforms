package main

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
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

func TestTheSlowdownOfARunIsMeasuredUntilItsFileIsThere(t *testing.T) {
	stop := filepath.Join(t.TempDir(), "done")
	if err := os.WriteFile(stop, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	lines, code, err := dispatch("slowdown", []string{stop})
	if err != nil || code != 0 || len(lines) != 1 {
		t.Fatalf("%v %d %v", lines, code, err)
	}
	if times, err := strconv.ParseFloat(lines[0], 64); err != nil || times < 1 {
		t.Errorf("it says %q", lines[0])
	}
	if _, code, err := dispatch("slowdown", nil); err == nil || code != 2 {
		t.Error("without a file it would never end")
	}
}
