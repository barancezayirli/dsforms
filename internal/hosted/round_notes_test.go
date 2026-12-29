package hosted_test

import (
	"database/sql/driver"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"modernc.org/sqlite"

	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The notes that steps are due, which a round makes for those it lets in (T32 of phase 4).

// whileWritten is told what a trigger says, before the write that the trigger is of has ended.
var whileWritten atomic.Pointer[func(says string)]

func init() {
	sqlite.MustRegisterScalarFunction("zz_while_written", 1, func(_ *sqlite.FunctionContext, says []driver.Value) (driver.Value, error) {
		if do := whileWritten.Load(); do != nil {
			(*do)(fmt.Sprint(says[0]))
		}
		return int64(0), nil
	})
}

// TestTheRoundNotesTheStepsOfManyAtOnce: visitors wait for the same turn to write to the main database, and
// a write of each organization would have the round wait behind them again and again. Each is noted before
// anything of it is let in: a program that ends right then is started again, and knows whom to tell.
func TestTheRoundNotesTheStepsOfManyAtOnce(t *testing.T) { // T32, ORG-AC30, E12, ACT-AC14
	const many, few = 130, 13
	f := newFolder(t, many)
	for n := range many {
		f.comes(n, 0, night.Add(-day), "m1")
		f.sql(n, "CREATE TRIGGER zz_in AFTER UPDATE OF is_held ON submissions BEGIN SELECT zz_while_written('in "+f.ids[n]+"'); END")
	}
	r := f.starts(setup{still: true})
	for _, when := range []string{"INSERT", "UPDATE"} {
		f.sql(-1, "CREATE TRIGGER zz_noted_"+when+" AFTER "+when+" ON steps_due BEGIN SELECT zz_while_written('noted '||NEW.organization_id); END")
	}
	other, err := support.Open(f.file(-1))
	f.must(err)
	defer other.Close()
	other.SetMaxOpenConns(1) // which has a number of its own for how often somebody else wrote
	var mu sync.Mutex
	writes, noted, in := map[int]bool{}, map[string]bool{}, map[string]bool{}
	look := func(says string) {
		mu.Lock()
		defer mu.Unlock()
		what, id, _ := strings.Cut(says, " ")
		if what == "noted" {
			var before int
			if err := other.QueryRow("PRAGMA data_version").Scan(&before); err != nil {
				t.Error(err)
			}
			writes[before], noted[id] = true, true
			return
		}
		var there int
		if err := other.QueryRow("SELECT count(*) FROM steps_due WHERE organization_id = ?", id).Scan(&there); err != nil {
			t.Error(err)
		}
		if in[id] = true; there == 0 {
			t.Errorf("ACT-AC14 a message of %s is let in, and nobody could know yet that its steps are due", id)
		}
	}
	whileWritten.Store(&look)
	defer whileWritten.Store(nil)
	r.round()
	mu.Lock()
	defer mu.Unlock()
	if len(in) != many || len(noted) != many {
		t.Errorf("of %d organizations %d had a message let in and %d were noted, want all", many, len(in), len(noted))
	}
	if len(writes) > few {
		t.Errorf("E12 the notes of %d organizations are %d writes, want %d at most", many, len(writes), few)
	}
}

// TestTheRoundLetsNobodyInWhoCanNotBeNoted: what waits goes on waiting there, and is let in and told of by
// the next round that can note it. It keeps no other organization out.
func TestTheRoundLetsNobodyInWhoCanNotBeNoted(t *testing.T) { // T32, ACT-AC14, ORG-AC27, ORG-AC20
	t.Parallel()
	for what, refused := range map[string][]int{"one": {1}, "all": {0, 1, 2}} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 3)
			var all, told []string
			for n := range 3 {
				f.comes(n, 0, night.Add(-day), "m1")
				all = append(all, both(n, "m1")...)
				if !slices.Contains(refused, n) {
					told = append(told, both(n, "m1")...)
				}
			}
			r := f.starts(setup{})
			for _, n := range refused {
				for _, when := range []string{"INSERT", "UPDATE"} {
					f.sql(-1, fmt.Sprintf("CREATE TRIGGER zz_%s_%d BEFORE %s ON steps_due WHEN NEW.organization_id = '%s' BEGIN SELECT RAISE(ABORT, 'no room'); END", when, n, when, f.ids[n]))
				}
			}
			r.round()
			for n := range 3 {
				want := "m1 in"
				if slices.Contains(refused, n) {
					want = "m1 waits"
				}
				f.is(fmt.Sprint("ACT-AC14 of organization ", n), f.where(n), want)
			}
			f.hasTold("ACT-AC14 while they can't be noted", told...)
			for _, n := range refused {
				f.sql(-1, fmt.Sprintf("DROP TRIGGER zz_INSERT_%d", n), fmt.Sprintf("DROP TRIGGER zz_UPDATE_%d", n))
			}
			r.round()
			for n := range 3 {
				f.is(fmt.Sprint("ORG-AC20 once it can be noted, of organization ", n), f.where(n), "m1 in")
			}
			f.hasTold("ORG-AC20 once they can be noted", all...)
		})
	}
}
