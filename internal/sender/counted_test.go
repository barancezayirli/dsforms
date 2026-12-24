package sender_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/sender"
)

func TestCounted(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]string{0: "0 forms", 1: "1 form", 2: "2 forms", 4812: "4,812 forms"} {
		if got := sender.Counted(n, "form", "forms"); got != want {
			t.Errorf("Counted(%d) = %q, want %q", n, got, want)
		}
	}
}
