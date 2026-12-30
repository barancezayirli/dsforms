package mcpserver

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/sender"
)

func TestANameIsCutBetweenSigns(t *testing.T) { // T58
	t.Parallel()
	// The letter and its mark are the last that fits and the first that does not.
	name := strings.Repeat("a", 9) + "e\u0301"
	if got := sender.Head(name, 10); got != strings.Repeat("a", 9) {
		t.Errorf("T58 %+q cut at 10 is %+q, want the letter gone with its mark", name, got)
	}
}
