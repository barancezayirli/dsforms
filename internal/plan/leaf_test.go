package plan_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

func TestThePackageTakesNumbersAndGivesAnswers(t *testing.T) { // ORG-AC17, AGENTS.md §3
	t.Parallel()
	astcheck.Reaches.Verify(t)
	_, files := astcheck.Package(t, ".")
	for name, f := range files {
		if astcheck.Reaches.Match(f) {
			t.Errorf("%s %s", name, astcheck.Reaches.Name)
		}
	}
}
