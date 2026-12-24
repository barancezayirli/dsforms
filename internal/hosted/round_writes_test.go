package hosted_test

import (
	"database/sql/driver"
	"strings"
	"sync/atomic"
	"testing"

	"modernc.org/sqlite"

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
