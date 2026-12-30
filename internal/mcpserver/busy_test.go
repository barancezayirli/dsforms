package mcpserver

import (
	"fmt"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
)

// An agent that meets a held-up database is told that nothing was changed, that it is
// busy and to try again, by every tool, and never in SQLite's words. Of one message among several it is told to
// call again for that one.
func TestAnAgentIsToldThatTheDatabaseIsBusy(t *testing.T) { // ORG-AC31, TAG-R5
	t.Parallel()
	h := newHarness(t, thePermissions...)
	h.seed(t)
	h.everyToolIsCalled(t)
	session := h.connect(t)
	q := dbfail.Watch(t, h.store.DB())
	q.With(dbfail.Held)
	for i, c := range toolCalls {
		t.Run(fmt.Sprint(i+1, " ", c.tool), func(t *testing.T) {
			var failed bool
			var said string
			q.During(func(int) bool { return true }, func() {
				res := call(t, session, c.tool, c.args)
				failed, said = res.IsError, resultText(res)
			})
			if want := c.ofOurs("Nothing was changed. The database is busy with another write. Wait and try again."); !failed || !strings.Contains(said, want) {
				t.Errorf("ORG-AC31 %s: failed is %v, and it says %q, want %q", c.tool, failed, said, want)
			}
			if strings.Contains(said, dbfail.Held.Error()) || strings.Contains(said, "locking") {
				t.Errorf("ORG-AC31 %s says SQLite's words: %q", c.tool, said)
			}
		})
	}
}
