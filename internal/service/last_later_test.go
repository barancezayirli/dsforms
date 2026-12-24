package service_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/underway"
)

// left is what is still under way, and settles waits until nothing is.
func (w *world) left() (n int) {
	over, cancel := context.WithCancel(context.Background())
	cancel()
	for _, some := range w.Work.Wait(over) {
		n += some
	}
	return n
}

func (w *world) settles() {
	w.t.Helper()
	ctx, done := context.WithTimeout(context.Background(), 20*time.Second)
	defer done()
	if left := w.Work.Wait(ctx); len(left) > 0 {
		w.t.Fatalf("E16 after 20 seconds these are not done: %v", left)
	}
}

// TestTheNewestUseWinsHoweverLongTheFirstWaited: while another program writes, somebody
// goes from one organization to the next. No call waits for that, one write is left of
// them all, and it keeps the last.
func TestTheNewestUseWinsHoweverLongTheFirstWaited(t *testing.T) { // ORG-R2, E16
	t.Parallel()
	for what, uses := range map[string][]int{
		"another one": {1}, "another one, and back": {1, 0}, "two others": {1, 2}, "there and back again": {1, 0, 1}, "the same one": {0, 0},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w, mia, first, second, third := inBoth(t)
			w.Work = new(underway.Work)
			ids := []string{first, second, third}
			w.must(w.SetLastUsed(first, mia))
			omar, err := w.GetUserByUsername("omar@x.example")
			w.must(err)

			letGo := dbfail.HoldTurn(t, filepath.Join(w.dir, "service.db"))
			for i, n := range uses {
				w.SetLastUsedLater(ids[n], mia)
				for deadline := time.Now().Add(20 * time.Second); i == 0 && n != 0 && w.DB().Stats().InUse == 0; time.Sleep(time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatal("E16 after 20 seconds the first write does not wait for its turn")
					}
				}
			}
			if n := w.left(); n > 1 || uses[0] != 0 && n != 1 {
				t.Errorf("E16 of %d uses by one person %d are under way, want one, which a stop waits for", len(uses), n)
			}
			w.SetLastUsedLater(second, omar.ID)
			if n := w.left(); n != 1 {
				t.Errorf("ORG-AC30 with the use of another person %d writes are under way, want one for both", n)
			}
			letGo()
			w.settles()
			w.usedLast("at last", mia, ids[uses[len(uses)-1]])
			w.usedLast("of another person", omar.ID, second)

			w.SetLastUsedLater(third, mia)
			w.settles()
			w.usedLast("the next", mia, third)
		})
	}
}

// TestAUseThatCanNotBeKeptIsLogged, with no word of who it is but the id, and the next one
// is kept.
func TestAUseThatCanNotBeKeptIsLogged(t *testing.T) { // ORG-R2, E15
	t.Parallel()
	if !ownprocess.Is(t) { // the log is one for the whole process
		return
	}
	w, mia, first, second, _ := inBoth(t)
	w.Work = new(underway.Work)
	w.must(w.SetLastUsed(first, mia))
	jon := w.account("jon")
	said := ownprocess.LogOf(t)
	_, err := w.DB().Exec("CREATE TRIGGER refuses BEFORE UPDATE ON members BEGIN SELECT RAISE(ABORT, 'no room'); END")
	w.must(err)
	w.SetLastUsedLater(second, mia)
	w.settles()
	if got := said.String(); !strings.Contains(got, "no room") || !strings.Contains(got, mia) || strings.Contains(got, "@") {
		t.Errorf("E15 the log says %q, want the reason and the id of the person, and no email address", got)
	}
	w.usedLast("with no room for another", mia, first)
	_, err = w.DB().Exec("DROP TRIGGER refuses")
	w.must(err)
	w.SetLastUsedLater(second, mia)
	w.settles()
	w.usedLast("with room again", mia, second)

	// Who is no member any more when the turn comes changes nothing.
	w.must(w.RemoveMember(second, mia, mia))
	for _, who := range []string{mia, jon.ID, "nobody"} {
		w.SetLastUsedLater(second, who)
	}
	w.settles()
	w.usedLast("removed from the one used last", mia, first)
	if _, err := w.LastUsed(jon.ID); err == nil {
		t.Error("ORG-AC9 whoever is in none is led to one")
	} else {
		is(t, "ORG-R2 whoever is in none", err, service.ErrNotFound)
	}
}
