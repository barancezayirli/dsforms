package dbconn

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/sqlfile"
	"modernc.org/sqlite"
)

// Writers of one program wait in a queue of ours. Who gives up there never asked
// SQLite, so the error has no code of it.
func TestBusyIsATurnInTheQueueThatDidNotCome(t *testing.T) { // T14-M1
	t.Parallel()
	var line turns
	if err := line.join(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	err := line.join(t.Context(), time.Millisecond)
	if err == nil {
		t.Fatal("two are first in the queue, so this tests nothing")
	}
	for _, err := range []error{err, fmt.Errorf("create submission: begin: %w", err)} {
		if !Busy(err) {
			t.Errorf("T14-M1 %v is not busy", err)
		}
	}
}

type coded int

func (c coded) Error() string { return fmt.Sprintf("code %d", int(c)) }
func (c coded) Code() int     { return int(c) }

// The codes are those of https://www.sqlite.org/rescode.html: the last eight bits are
// the kind, and the rest says more of it.
func TestBusyIsEveryKindOfBusyAndNothingElse(t *testing.T) { // T14-1
	t.Parallel()
	for _, tt := range []struct {
		what string
		err  error
		want bool
	}{
		{"SQLITE_BUSY", coded(5), true},
		{"SQLITE_BUSY_RECOVERY", coded(261), true},
		{"SQLITE_BUSY_SNAPSHOT", coded(517), true},
		{"SQLITE_BUSY_TIMEOUT", coded(773), true},
		// SQLite gives up after ten seconds in which another kept it from beginning to read.
		{"SQLITE_PROTOCOL", coded(15), true},
		{"one with words before it", fmt.Errorf("create entry: %w", coded(517)), true},
		{"nothing", nil, false},
		{"no error of SQLite", sql.ErrNoRows, false},
		{"SQLITE_ERROR", coded(1), false},
		{"SQLITE_LOCKED", coded(6), false},
		{"SQLITE_LOCKED_SHAREDCACHE", coded(262), false},
		{"SQLITE_IOERR_WRITE", coded(778), false},
		{"SQLITE_FULL", coded(13), false},
		{"SQLITE_CONSTRAINT_FOREIGNKEY", coded(787), false},
	} {
		if got := Busy(tt.err); got != tt.want {
			t.Errorf("T14-1 %s: busy is %v, want %v", tt.what, got, tt.want)
		}
	}
}

// The driver's own error for one of them: who has read and then writes, after
// somebody else wrote, is told 517 at once.
func TestBusyKnowsTheErrorOfTheDriver(t *testing.T) { // T14-1
	t.Parallel()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "busy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	conns := make([]*sql.Conn, 2)
	for i := range conns {
		if conns[i], err = db.Conn(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer conns[i].Close()
	}
	do := func(i int, query string) error {
		_, err := conns[i].ExecContext(t.Context(), query)
		return err
	}
	for _, step := range []struct {
		by    int
		query string
	}{{0, "PRAGMA journal_mode = WAL"}, {0, "CREATE TABLE a (n)"}, {0, "BEGIN"}, {0, "SELECT * FROM a"}, {1, "INSERT INTO a VALUES (1)"}} {
		if err := do(step.by, step.query); err != nil {
			t.Fatalf("%s: %v", step.query, err)
		}
	}
	err = do(0, "INSERT INTO a VALUES (2)")
	if code, ok := err.(interface{ Code() int }); !ok || code.Code() != 517 {
		t.Fatalf("SQLite answers %v, so this tests nothing", err)
	}
	if !Busy(err) {
		t.Errorf("T14-1 %v is not busy", err)
	}
}

// opening is the error that the next connection to a file is refused with, by its path.
var opening sync.Map

func init() {
	sqlite.RegisterConnectionHook(func(_ sqlite.ExecQuerierContext, dsn string) error {
		path, _, _ := sqlfile.Parse(dsn)
		if err, ok := opening.LoadAndDelete(path); ok {
			return err.(error)
		}
		return nil
	})
}

// TestWhoeverMeetsABusyDatabaseIsToldWhatToDo: as it is opened and as it is written, of whatever
// kind of busy it is. Another error keeps its own words, and the cause is kept beside ours.
func TestWhoeverMeetsABusyDatabaseIsToldWhatToDo(t *testing.T) { // ORG-AC31, F3
	t.Parallel()
	path := filepath.Join(t.TempDir(), "busy.db")
	if err := Create(path); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		is   coded
		busy bool
	}{{5, true}, {261, true}, {15, true}, {10, false}, {26, false}} {
		opening.Store(path, tt.is)
		_, opened := (&Connector{address: openedWith(path, "")}).Connect(context.Background())
		for when, err := range map[string]error{"opened": opened, "written": why(tt.is)} {
			if !errors.Is(err, tt.is) {
				t.Errorf("ORG-AC31 %v as it is %s: %v has lost its cause", tt.is, when, err)
			}
			if told := strings.HasSuffix(fmt.Sprint(err), "Wait and try again."); told != tt.busy {
				t.Errorf("ORG-AC31 %v as it is %s says %q; to say it is busy: %v", tt.is, when, err, tt.busy)
			}
		}
	}
}

// TestAnOpeningThatIsHeldUpAsksAgain, like one that finds the database busy.
func TestAnOpeningThatIsHeldUpAsksAgain(t *testing.T) { // ORG-AC31, ORG-AC29
	t.Parallel()
	path := filepath.Join(t.TempDir(), "held.db")
	if err := Create(path); err != nil {
		t.Fatal(err)
	}
	for _, open := range []func(string) (*sql.DB, error){
		OpenToLook,
		func(path string) (*sql.DB, error) {
			db, _, err := OpenFile(path)
			return db, err
		},
	} {
		opening.Store(path, coded(15))
		db, err := open(path)
		if err != nil {
			t.Errorf("ORG-AC31 held up once it says %v", err)
			continue
		}
		if _, left := opening.Load(path); left {
			t.Error("it was not held up, so this tests nothing")
		}
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}
}
