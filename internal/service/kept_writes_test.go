package service_test

import (
	"database/sql/driver"
	"strings"
	"sync/atomic"
	"testing"

	"modernc.org/sqlite"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/underway"
)

// What a gathered write could not write is kept, and goes with the next one, whoever's that is.

const aMonth = "2027-03"

// inTrouble has what do leaves to be written find no turn, and gives the lines of the log that
// say so. No write is refused before do has returned, so that all it leaves is gathered.
func (w *world) inTrouble(said interface {
	String() string
	Reset()
}, do func()) (lines []string) {
	w.t.Helper()
	said.Reset()
	left := make(chan struct{})
	dbfail.Watch(w.t, w.DB()).During(func(int) bool { <-left; return true }, func() { do(); close(left); w.settles() })
	for line := range strings.Lines(said.String()) {
		if strings.Contains(line, dbfail.Word) {
			lines = append(lines, line)
		}
	}
	return lines
}

func (w *world) tallied(what, organization string, want int) {
	w.t.Helper()
	if got, err := w.Tally(organization, aMonth); err != nil || got.Accepted != want {
		w.t.Errorf("ORG-R12 %s: the tally of %s is %+v, %v; want %d", what, organization, got, err, want)
	}
}

// TestTalliesThatGotNoTurnGoWithTheNextOfAnybody: no message comes to those organizations again.
// Twice there is no turn, of one of them a newer tally comes between, and the log says it once
// for each time and not for each of them.
func TestTalliesThatGotNoTurnGoWithTheNextOfAnybody(t *testing.T) { // ORG-AC30, ORG-R12, E15
	t.Parallel()
	if !ownprocess.Is(t) { // the log is one for the whole process
		return
	}
	w := newWorld(t)
	w.Work = new(underway.Work)
	var ids []string
	for _, name := range []string{"one", "two", "three", "four", "five"} {
		ids = append(ids, w.organization(name, w.account(name)))
	}
	said := ownprocess.LogOf(t)
	for nth, come := range [][]string{ids[:4], ids[3:4]} { // the fourth again, with more
		lines := w.inTrouble(said, func() {
			for n, id := range come {
				w.CopyTallyLater(id, aMonth, service.Tally{Accepted: 10*(nth+1) + n})
			}
		})
		if len(lines) != 1 {
			t.Errorf("E15 time %d of no turn for %d organizations is in %d lines of the log, want one:\n%s", nth+1, len(come), len(lines), strings.Join(lines, ""))
		}
	}
	w.CopyTallyLater(ids[4], aMonth, service.Tally{Accepted: 5})
	w.settles()
	for n, want := range []int{10, 11, 12, 20, 5} {
		w.tallied("after the next tally of another", ids[n], want)
	}
}

// TestLastUsesThatGotNoTurnGoWithTheNextOfAnybody, and of each person the newest.
func TestLastUsesThatGotNoTurnGoWithTheNextOfAnybody(t *testing.T) { // ORG-AC30, ORG-R2, E15
	t.Parallel()
	if !ownprocess.Is(t) { // the log is one for the whole process
		return
	}
	w, mia, first, second, third := inBoth(t)
	w.Work = new(underway.Work)
	w.must(w.SetLastUsed(first, mia))
	eve, err := w.GetUserByUsername("eve@x.example")
	w.must(err)
	said := ownprocess.LogOf(t)
	for _, organization := range []string{third, second} {
		if lines := w.inTrouble(said, func() { w.SetLastUsedLater(organization, mia) }); len(lines) != 1 {
			t.Errorf("E15 no turn is in %d lines of the log, want one:\n%s", len(lines), strings.Join(lines, ""))
		}
	}
	w.usedLast("while there is no turn", mia, first)
	w.SetLastUsedLater(third, eve.ID)
	w.settles()
	w.usedLast("after the next use of another person", mia, second)
	w.usedLast("the other person", eve.ID, third)
}

// TestWhatIsKeptIsTriedOnceMoreAtAStop, and where there is no turn then either, the stop ends all
// the same.
func TestWhatIsKeptIsTriedOnceMoreAtAStop(t *testing.T) { // ORG-AC30, E13, E15
	t.Parallel()
	if !ownprocess.Is(t) { // the log is one for the whole process
		return
	}
	for what, still := range map[string]bool{"there is a turn again": false, "there is none still": true} {
		w, mia, first, second, _ := inBoth(t)
		w.Work = new(underway.Work)
		w.must(w.SetLastUsed(first, mia))
		said := ownprocess.LogOf(t)
		begin := func() {
			w.CopyTallyLater(first, aMonth, service.Tally{Accepted: 7})
			w.SetLastUsedLater(second, mia)
		}
		w.inTrouble(said, begin)
		if still {
			if lines := w.inTrouble(said, w.Work.Stop); len(lines) != 2 {
				t.Errorf("E13 at a stop %s: that is in %d lines of the log, want one for the tallies and one for the uses:\n%s", what, len(lines), strings.Join(lines, ""))
			}
			w.tallied("at a stop "+what, first, 0)
			continue
		}
		w.Work.Stop()
		w.settles()
		w.tallied("at a stop "+what, first, 7)
		w.usedLast("at a stop "+what, mia, second)
	}
}

// TestOneThatIsGoneIsNotKept: it can't be written however often it is tried, and is said once.
func TestOneThatIsGoneIsNotKept(t *testing.T) { // ORG-AC30, E4
	t.Parallel()
	if !ownprocess.Is(t) { // the log is one for the whole process
		return
	}
	w := newWorld(t)
	w.Work = new(underway.Work)
	id, who := w.organization("One", w.account("one")), w.account("other")
	said := ownprocess.LogOf(t)
	for count := 1; count <= 3; count++ {
		if count == 1 {
			w.CopyTallyLater("zz-gone", aMonth, service.Tally{Accepted: 1})
			w.SetLastUsedLater(id, who.ID) // who is no member
		}
		w.CopyTallyLater(id, aMonth, service.Tally{Accepted: count})
		w.SetLastUsedLater(id, "zz-nobody")
		w.settles()
	}
	w.Work.Stop()
	w.settles()
	w.tallied("beside one that is gone", id, 3)
	for _, one := range []string{"zz-gone", who.ID} {
		n := 0
		for line := range strings.Lines(said.String()) {
			if strings.Contains(line, one) {
				n++
			}
		}
		if n != 1 {
			t.Errorf("E4 %s is in %d lines of the log, want one:\n%s", one, n, said)
		}
	}
}

// whileUsed is done as the use of an organization is written, where a trigger asks for it.
var whileUsed atomic.Pointer[func()]

func init() {
	sqlite.MustRegisterScalarFunction("zz_while_used", 0, func(*sqlite.FunctionContext, []driver.Value) (driver.Value, error) {
		if do := whileUsed.Swap(nil); do != nil {
			(*do)()
			return int64(1), nil
		}
		return int64(0), nil
	})
}

// TestWhatIsKeptNeverReplacesANewerOne: a write has taken its values and fails at its very end, and
// a newer one of the same person has come meanwhile. However the two are written after that, the
// newer one stays, also after the next use of somebody else.
func TestWhatIsKeptNeverReplacesANewerOne(t *testing.T) { // ORG-AC30, ORG-R2, E16
	if !ownprocess.Is(t) { // the log is one for the whole process
		return
	}
	w, mia, first, second, third := inBoth(t)
	w.Work = new(underway.Work)
	w.must(w.SetLastUsed(first, mia))
	eve, err := w.GetUserByUsername("eve@x.example")
	w.must(err)
	for _, statement := range []string{
		"CREATE TABLE zz_refuses (organization TEXT REFERENCES organizations(id) DEFERRABLE INITIALLY DEFERRED)",
		"CREATE TRIGGER zz_refuses AFTER UPDATE ON members BEGIN INSERT INTO zz_refuses SELECT 'zz-nobody' WHERE zz_while_used(); END",
	} {
		_, err := w.DB().Exec(statement)
		w.must(err)
	}
	said := ownprocess.LogOf(t)
	meanwhile := func() { w.SetLastUsedLater(third, mia) }
	whileUsed.Store(&meanwhile)
	w.SetLastUsedLater(second, mia)
	w.settles()
	if got := said.String(); !strings.Contains(got, "FOREIGN KEY") {
		t.Fatalf("the log says %q, and not that the write failed at its end, so this tests nothing", got)
	}
	w.usedLast("after a write that failed at its end", mia, third)
	w.SetLastUsedLater(third, eve.ID)
	w.settles()
	w.usedLast("after the next use of another person", mia, third)
	w.Work.Stop()
	w.settles()
	w.usedLast("after a stop", mia, third)
}
