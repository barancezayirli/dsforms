package number_test

import (
	"math"
	"testing"

	"github.com/barancezayirli/formward/internal/number"
)

func TestACountHasACommaFromOneThousandOn(t *testing.T) { // U3
	t.Parallel()
	for n, want := range map[int]string{
		0: "0", 7: "7", 42: "42", 999: "999",
		1000: "1,000", 1001: "1,001", 4812: "4,812", 10_050: "10,050", 100_000: "100,000", 999_999: "999,999",
		1_000_000: "1,000,000", 12_003_004: "12,003,004", math.MaxInt64: "9,223,372,036,854,775,807",
	} {
		if got := number.Text(n); got != want {
			t.Errorf("U3 %d is written %q, want %q", n, got, want)
		}
	}
}
