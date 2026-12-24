package hosted_test

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"modernc.org/sqlite"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/ownprocess"
)

// whileCopied is done for each tally that is written, where a trigger asks for it.
var whileCopied atomic.Pointer[func()]

func init() {
	sqlite.MustRegisterScalarFunction("zz_while_copied", 0, func(*sqlite.FunctionContext, []driver.Value) (driver.Value, error) {
		if do := whileCopied.Load(); do != nil {
			(*do)()
		}
		return int64(0), nil
	})
}

// TestTheRoundWritesTheTalliesOfManyAtOnce: visitors wait for the same turn to write, and a write
// of each organization would have the round wait behind them again and again. While the tallies
// are written, nobody else sees any of them: they are one write.
func TestTheRoundWritesTheTalliesOfManyAtOnce(t *testing.T) { // ORG-AC30, ORG-R12, E12
	f := newFolder(t, 3)
	for n := range 3 {
		f.comes(n, 9, night, "m1")
	}
	r := f.starts(setup{still: true})
	_, err := r.base.DB().Exec("CREATE TRIGGER counts AFTER INSERT ON usage BEGIN SELECT zz_while_copied(); END")
	r.must(err)
	var written, seen atomic.Int32
	look := func() {
		written.Add(1)
		var n int32
		if err := r.base.DB().QueryRow("SELECT COUNT(*) FROM usage").Scan(&n); err != nil {
			t.Error(err)
		}
		seen.Add(n)
	}
	whileCopied.Store(&look)
	defer whileCopied.Store(nil)
	r.round()
	if written.Load() != 6 || seen.Load() != 0 { // this month and the one before, of each
		t.Errorf("ORG-AC30 of %d tallies that were written others saw %d before the last, want 6 and none", written.Load(), seen.Load())
	}
}

// TestATallyThatTheRoundCanNotWriteKeepsNoOtherOut, and its organization is one that failed.
func TestATallyThatTheRoundCanNotWriteKeepsNoOtherOut(t *testing.T) { // ORG-AC27, E15
	if !ownprocess.Is(t) { // the log is one for the whole process
		return
	}
	f := newFolder(t, 3)
	for n := range 3 {
		f.comes(n, 9, night, "m1")
	}
	r := f.starts(setup{still: true})
	_, err := r.base.DB().Exec("CREATE TRIGGER refuses BEFORE INSERT ON usage WHEN NEW.organization_id = '" + f.ids[1] +
		"' BEGIN SELECT RAISE(ABORT, 'no room'); END")
	r.must(err)
	said := ownprocess.LogOf(t)
	r.round()
	for n, want := range []bool{true, false, true} {
		if own, main := f.counted(n); (own == main) != want {
			t.Errorf("E15 of organization %d the service has %q, and it counted %q", n, main, own)
		}
	}
	got := said.String()
	if !strings.Contains(got, f.ids[1]+": copy the count") || !strings.Contains(got, "no room") || !strings.Contains(got, "organizations 3, failed 1,") {
		t.Errorf("E15 the log says %q, want the reason, that one organization, and that one failed", got)
	}
}

// TestTheRoundWritesByTheHundred: a visitor waits for the same turn to write, so no write has many
// more than a hundred tallies, and none is written twice.
func TestTheRoundWritesByTheHundred(t *testing.T) { // ORG-AC30, ORG-R12, E12
	const many, hundred = 130, 100 // two tallies of each
	f := newFolder(t, many)
	r := f.starts(setup{still: true})
	for _, when := range []string{"INSERT", "UPDATE"} {
		_, err := r.base.DB().Exec("CREATE TRIGGER counts_" + when + " AFTER " + when + " ON usage BEGIN SELECT zz_while_copied(); END")
		r.must(err)
	}
	of := map[int]int{} // by how many others see meanwhile, which is another number for each write
	look := func() {
		var n int
		if err := r.base.DB().QueryRow("SELECT COUNT(*) FROM usage").Scan(&n); err != nil {
			t.Error(err)
		}
		of[n]++
	}
	whileCopied.Store(&look)
	defer whileCopied.Store(nil)
	r.round()
	all := 0
	for seen, n := range of {
		all += n
		if n > hundred+1 {
			t.Errorf("E12 with %d written one write has %d tallies, want about %d at most", seen, n, hundred)
		}
	}
	if all != 2*many || len(of) != 3 {
		t.Errorf("E12 of %d organizations %d tallies were written in %d writes, want %d in three", many, all, len(of), 2*many)
	}
}

// TestOneThatFailsTwiceIsOneThatFailed: the main database takes no tally of it, and its own work of
// the night fails too.
func TestOneThatFailsTwiceIsOneThatFailed(t *testing.T) { // ORG-AC27, E15
	if !ownprocess.Is(t) { // the log is one for the whole process
		return
	}
	const hundred = 100
	for what, n := range map[string]int{"written later with the others": 3, "written with it as the last": hundred / 2} {
		f := newFolder(t, n)
		order := strings.Split(f.list(-1, "SELECT id FROM organizations ORDER BY made_at, id"), ", ") // as the round goes
		bad := order[len(order)-1]
		if n == 3 {
			bad = order[0]
		}
		r := f.starts(setup{still: true, nightly: []hosted.Nightly{{Name: "zz", Do: func(_ context.Context, o *orgs.Org) error {
			if o.ID == bad {
				return errors.New("no paper")
			}
			return nil
		}}}})
		_, err := r.base.DB().Exec("CREATE TRIGGER refuses BEFORE INSERT ON usage WHEN NEW.organization_id = '" + bad +
			"' BEGIN SELECT RAISE(ABORT, 'no room'); END")
		r.must(err)
		said := ownprocess.LogOf(t)
		said.Reset()
		r.round()
		if got := said.String(); !strings.Contains(got, "no room") || !strings.Contains(got, "no paper") || !strings.Contains(got, fmt.Sprintf("organizations %d, failed 1,", n)) {
			t.Errorf("E15 %s: the log says %q, want both reasons and that one of %d failed", what, got, n)
		}
	}
}
