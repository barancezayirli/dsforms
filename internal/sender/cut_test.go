package sender_test

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/sender"
)

// Signs that typed_test.go doesn't have, at a limit of 40.
func TestCutKeepsASignWhole(t *testing.T) { // GRD-AC20
	t.Parallel()
	w := func(n int) string { return strings.Repeat("w", n) }
	flag := "\U0001F1F3\U0001F1F4"
	for what, tt := range map[string]struct{ in, want string }{
		"the flag of England":           {w(38) + "\U0001F3F4\U000E0067\U000E0062\U000E0065\U000E006E\U000E0067\U000E007F", w(38) + "…"},
		"a Korean letter in parts":      {w(38) + "\u1112\u1161\u11AB", w(38) + "…"},
		"two Hindi letters joined":      {w(38) + "\u0915\u094D\u0937", w(38) + "…"},
		"32 parts to step back over":    {w(8) + "a" + strings.Repeat("\u0301", 40), w(8) + "…"},
		"33 parts":                      {w(7) + "a" + strings.Repeat("\u0301", 40), w(7) + "a" + strings.Repeat("\u0301", 32) + "…"},
		"32 half flags before the half": {w(9) + strings.Repeat(flag, 20), w(9) + strings.Repeat(flag, 15) + "…"},
		"more than 32 half flags":       {w(5) + strings.Repeat(flag, 20), w(5) + strings.Repeat(flag, 17) + "\U0001F1F3…"},
		"a blank before the end":        {w(39) + " more", w(39) + "…"},
	} {
		if got := sender.Cut(tt.in, 40); got != tt.want {
			t.Errorf("GRD-AC20 %s: %+q, want %+q", what, got, tt.want)
		}
	}
}
