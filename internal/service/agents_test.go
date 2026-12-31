package service

import (
	"database/sql"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/dbconn"
)

// samePeople are the tables of internal/access that are no other ones for the owner's agents: who has an account, and who
// is signed in. Nothing that lets an agent in may ever stand here.
var samePeople = []string{"users", "sessions"}

// ofATable is the name of a table in a statement.
var ofATable = regexp.MustCompile(`(?i)\b(?:FROM|JOIN|INTO|UPDATE|REFERENCES|TABLE|TABLE IF NOT EXISTS|DELETE ON|INSERT ON)\s+([a-z_]+)`)

// TestTheOwnersAgentsHaveATableForEachOfTheCustomers: their statements are those of internal/access, sent under other
// names. A table that is added there and isn't renamed would have the owner's side read and write the customers' rows, so
// every table that is made or named there is renamed, or is judged above.
func TestTheOwnersAgentsHaveATableForEachOfTheCustomers(t *testing.T) { // LCH-R9, LCH-AC9
	t.Parallel()
	alone := filepath.Join(t.TempDir(), "alone.db")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(dbconn.Create(alone))
	db, _, err := dbconn.OpenFile(alone)
	must(err)
	defer db.Close()
	must(access.MigrateShared(db))
	m, err := Open(t.TempDir())
	must(err)
	defer m.Close()

	theirs := namesIn(t, db, "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite!_%' ESCAPE '!'")
	if len(theirs) < len(samePeople)+6 {
		t.Fatalf("internal/access makes the tables %q alone", theirs)
	}
	// What makes a table: its columns, its keys, and what else hangs on it.
	const shape = "SELECT 'column ' || name || ' ' || type || ' ' || \"notnull\" || ' ' || coalesce(dflt_value, '') || ' ' || pk FROM pragma_table_xinfo(?1) " +
		"UNION ALL SELECT 'key ' || \"table\" || ' ' || \"from\" || ' ' || \"to\" || ' ' || on_delete FROM pragma_foreign_key_list(?1) " +
		"UNION ALL SELECT 'index ' || l.\"unique\" || ' ' || (SELECT group_concat(name) FROM pragma_index_xinfo(l.name) WHERE key) FROM pragma_index_list(?1) l ORDER BY 1"
	for _, table := range theirs {
		owners := agentNames.Replace(table)
		if slices.Contains(samePeople, table) {
			if owners != table {
				t.Errorf("LCH-R9 the owner's agents have %s for %s: is there another list of people?", owners, table)
			}
			continue
		}
		if owners == table || slices.Contains(theirs, owners) {
			t.Errorf("LCH-R9 the owner's agents read and write the customers' own %s: rename it in agentNames, or judge it in samePeople", table)
			continue
		}
		want := namesIn(t, db, shape, table)
		for i, line := range want {
			want[i] = agentNames.Replace(line)
		}
		slices.Sort(want)
		if got := namesIn(t, m.DB(), shape, owners); !slices.Equal(got, want) {
			t.Errorf("LCH-R9 %s has\n%s\nwant, as %s,\n%s", owners, strings.Join(got, "\n"), table, strings.Join(want, "\n"))
		}
	}

	// A statement about a table that internal/access doesn't make would be sent as it is.
	_, files := astcheck.Package(t, "../access")
	named := 0
	for file, f := range files {
		for _, text := range astcheck.Strings(f) {
			for _, found := range ofATable.FindAllStringSubmatch(text, -1) {
				if !slices.Contains(namesIn(t, m.DB(), "SELECT name FROM sqlite_master WHERE type = 'table'"), strings.ToLower(found[1])) {
					continue // a word of a sentence
				}
				named++
				if !slices.Contains(theirs, found[1]) {
					t.Errorf("LCH-R9 %s names the table %s, which it doesn't make and which the owner's agents would share: %.120q", filepath.Base(file), found[1], text)
				}
			}
			for _, table := range theirs {
				if !slices.Contains(samePeople, table) && strings.Contains(strings.ToLower(agentNames.Replace(text)), table) {
					t.Errorf("LCH-R9 %s names %s in a way that isn't renamed: %.120q", filepath.Base(file), table, text)
				}
			}
		}
	}
	if named < 30 {
		t.Errorf("only %d names of tables are found in the statements of internal/access", named)
	}
}

func namesIn(t *testing.T, db *sql.DB, query string, args ...any) (all []string) {
	t.Helper()
	all, err := dbconn.All(dbconn.Queued(db), dbconn.Text, query, args...)
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// TestAnAgentsWriteHasItsTurnAmongTheOthers: the agents' connections write into the same file as all others, so they
// stand in the one queue (F3). With a queue of their own, a write has to win against whoever is first in the other,
// time after time, for as long as visitors keep coming.
func TestAnAgentsWriteHasItsTurnAmongTheOthers(t *testing.T) { // LCH-R9, F3
	t.Parallel()
	const (
		visitors = 6                     // who write one after another, each at once again
		holds    = 30 * time.Millisecond // for so long
		agents   = 5
		enough   = 300 // turns, after which nobody writes any more, or it would take too long to fail
	)
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	var turns atomic.Int64
	over := make(chan struct{})
	var all sync.WaitGroup
	for range visitors {
		all.Go(func() {
			for turns.Load() < enough {
				select {
				case <-over:
					return
				default:
				}
				tx, err := m.db.Begin()
				if err != nil {
					t.Errorf("F3 a visitor's write is refused: %v", err)
					return
				}
				time.Sleep(holds)
				turns.Add(1)
				if err := tx.Commit(); err != nil {
					t.Errorf("F3 a visitor's write: %v", err)
				}
			}
		})
	}
	defer all.Wait()
	defer close(over)
	waited := time.Now().Add(time.Minute)
	for turns.Load() < visitors { // until all of them write
		if time.Now().After(waited) {
			t.Fatalf("F3 in a minute the visitors had %d turns, want %d", turns.Load(), visitors)
		}
		time.Sleep(time.Millisecond)
	}
	for n := range agents {
		before := turns.Load()
		if _, err := m.Agents.CreateOAuthClient("Runner", []string{"http://127.0.0.1:9/callback"}, nil); err != nil {
			t.Errorf("LCH-R9 write %d of an agent is refused: %v", n+1, err)
		}
		// Before it stand those that wait, and while it comes to the queue some more may have had theirs.
		if past := turns.Load() - before; past > 2*visitors {
			t.Errorf("F3 while write %d of an agent waited, %d others had their turn, want no more than the %d that were before it", n+1, past, visitors)
		}
	}
}
