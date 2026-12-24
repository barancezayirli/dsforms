package sender_test

import (
	"math"
	"testing"

	"github.com/barancezayirli/formward/internal/sender"
)

func TestACountOfFieldsLeftOutHasAComma(t *testing.T) { // U3
	t.Parallel()
	for n, want := range map[int]string{1: "And 1 more field.", 14: "And 14 more fields.", 1204: "And 1,204 more fields."} {
		if got := sender.MoreFields(n); got != want {
			t.Errorf("U3 %d fields left out: %q, want %q", n, got, want)
		}
	}
}

func TestACountHasACommaFromOneThousandOn(t *testing.T) { // U3
	t.Parallel()
	for n, want := range map[int]string{
		0: "0", 7: "7", 42: "42", 999: "999",
		1000: "1,000", 1001: "1,001", 4812: "4,812", 10_050: "10,050", 100_000: "100,000", 999_999: "999,999",
		1_000_000: "1,000,000", 12_003_004: "12,003,004", math.MaxInt64: "9,223,372,036,854,775,807",
	} {
		if got := sender.Count(n); got != want {
			t.Errorf("U3 %d is written %q, want %q", n, got, want)
		}
	}
}

func TestCounted(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]string{0: "0 forms", 1: "1 form", 2: "2 forms", 4812: "4,812 forms"} {
		if got := sender.Counted(n, "form", "forms"); got != want {
			t.Errorf("Counted(%d) = %q, want %q", n, got, want)
		}
	}
}
