package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"modernc.org/sqlite"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
)

// Whose fault it is that a restore did not work (F6). "That file was rejected" sends somebody to export
// and upload again, so it is said where the upload is the reason and nowhere else. This is all of it in
// one table: each step that reads or writes one of the two databases, against each trouble it can meet,
// in the upload, in the database in service, and of the computer. A new step or a new trouble is a row.

// answer is what a restore says of itself.
type answer string

const (
	rejects answer = "the upload is rejected"
	notHere answer = "it was not tried, and not because of the upload"
	works   answer = "it is restored"
)

func answered(err error) answer {
	switch {
	case err == nil:
		return works
	case !errors.Is(err, ErrRejected):
		return answer("no answer at all: " + err.Error())
	case errors.Is(err, ErrNotAttempted):
		return notHere
	}
	return rejects
}

// The steps, by a word of what each says where it fails.
const (
	making  = ""         // the upload is read, cleared and brought up to date
	ending  = "ending"   // what waits to be sent in the upload is ended
	carries = "who left" // who left since is read here and written into the upload
	putIn   = "copy into the database"
)

// scene is a restore with one trouble.
type scene struct {
	t        *testing.T
	live     *store.Store
	path     string // of the database in service
	uploaded string
	over     *[]func() // has the trouble be over
}

func (s scene) upload(statements ...string) { s.t.Helper(); change(s.t, s.uploaded, statements...) }

// here changes the database in service, on one connection.
func (s scene) here(statements ...string) {
	s.t.Helper()
	if _, err := s.live.DB().Exec(strings.Join(statements, ";")); err != nil {
		s.t.Fatal(err)
	}
}

// opening is what a test does as a connection to a data file is opened, by its path.
var opening sync.Map

func init() {
	sqlite.RegisterConnectionHook(func(_ sqlite.ExecQuerierContext, dsn string) error {
		opening.Range(func(path, do any) bool {
			if strings.Contains(dsn, path.(string)) {
				do.(func())()
			}
			return true
		})
		return nil
	})
}

// meets is the store in service whose restore meets a trouble right before one of its last three steps:
// the first of them begins once the upload was found usable, and each of the others opens a connection.
type meets struct {
	*store.Store
	scene   scene
	before  string
	trouble func(s scene)
	met     *bool
}

func (m meets) Usable(path string) error {
	if err := m.Store.Usable(path); err != nil {
		return err
	}
	now := func() {
		opening.Delete(m.scene.path) // the trouble may open it too
		*m.met = true
		m.trouble(m.scene)
	}
	opened, at := 0, map[string]int{carries: 1, putIn: 2}[m.before]
	if at == 0 {
		now()
		return nil
	}
	m.DB().SetMaxIdleConns(0)
	opening.Store(m.scene.path, func() {
		if opened++; opened == at {
			now()
		}
	})
	return nil
}

// aPage has a table begin at the page of an index: what is read there is no page of a table.
func aPage(table, index string) string {
	return "PRAGMA writable_schema = ON; UPDATE sqlite_master SET rootpage = (SELECT rootpage FROM sqlite_master WHERE name = '" + index +
		"') WHERE name = '" + table + "' AND type = 'table'; PRAGMA writable_schema = RESET"
}

// noAddress has a table take a row without an address, as no version of ours makes one.
const noAddress = "PRAGMA writable_schema = ON; UPDATE sqlite_master SET sql = replace(sql, 'email       TEXT NOT NULL', 'email       TEXT') " +
	"WHERE name = 'waitlist_entries'; PRAGMA writable_schema = RESET; UPDATE waitlist_entries SET email = NULL"

// keeps has somebody else write to a database, and not end that until the test is over. Alone keeps out
// also who only reads.
func (s scene) keeps(path string, alone bool) {
	s.t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { db.Close() })
	*s.over = append(*s.over, func() { db.Close() })
	db.SetMaxOpenConns(1)
	do := "BEGIN IMMEDIATE"
	if alone {
		do = "PRAGMA locking_mode = EXCLUSIVE; BEGIN EXCLUSIVE; UPDATE forms SET name = name"
	}
	if _, err := db.ExecContext(context.Background(), do); err != nil {
		s.t.Fatal(err)
	}
}

// TestWhoseFaultAFailedRestoreIs, for each step and each trouble. Whatever it is, what is served stays.
func TestWhoseFaultAFailedRestoreIs(t *testing.T) { // F6, GRD-R8, T15-AC2, E54, T32 of phase 4
	t.Parallel()
	was, comes := made{word: old, messages: 5}, made{word: restored, messages: 60}
	noFile := func(t *testing.T, path string, does func(content []byte) []byte) {
		t.Helper()
		content, err := os.ReadFile(path)
		if err == nil {
			err = os.WriteFile(path, does(content), 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		step, trouble string
		from          func(s scene) // it is there from the start
		then          func(s scene) // it comes right before the step
		want          answer
		unsound       bool // the database in service is the damaged one
	}{
		// In the upload.
		{making, "the upload is no database", func(s scene) {
			noFile(s.t, s.uploaded, func([]byte) []byte { return []byte("this is not a database") })
		}, nil, rejects, false},
		{making, "a damaged page: its second half is not there", func(s scene) {
			noFile(s.t, s.uploaded, func(content []byte) []byte { return content[:len(content)/2/4096*4096] })
		}, nil, rejects, false},
		{making, "a damaged page of a table of ours", func(s scene) { s.upload(aPage("waitlist_entries", "idx_waitlist_entries_waitlist_id")) }, nil, rejects, false},
		{making, "a constraint: rows without what their table demands", func(s scene) {
			s.upload("CREATE TABLE theirs (x TEXT); INSERT INTO theirs VALUES (NULL)", schema("UPDATE sqlite_master SET sql = 'CREATE TABLE theirs (x TEXT NOT NULL)' WHERE name = 'theirs'"))
		}, nil, rejects, false},
		{making, "an index that lacks rows", func(s scene) {
			s.upload("CREATE INDEX theirs ON submissions (created_at) WHERE id = ''", schema("UPDATE sqlite_master SET sql = 'CREATE INDEX theirs ON submissions (created_at)' WHERE name = 'theirs'"))
		}, nil, rejects, false},
		{making, "sessions nobody here can read", func(s scene) {
			s.upload("DROP TABLE sessions", schema("INSERT INTO sqlite_master (type, name, tbl_name, rootpage, sql) VALUES ('table', 'sessions', 'sessions', 0, 'CREATE VIRTUAL TABLE sessions USING theirs(x)')"))
		}, nil, rejects, false},
		{ending, "malformed JSON: an index can't read why an email failed", func(s scene) {
			anEmail(s.t, s.uploaded, "going", [3]string{"pending", "0", ""})
			s.upload("CREATE INDEX zz ON deliveries(json_extract(error, '$')) WHERE error <> ''")
		}, nil, rejects, false},
		{ending, "a constraint: no email can be marked as not sent", func(s scene) {
			anEmail(s.t, s.uploaded, "going", [3]string{"pending", "0", ""})
			s.upload("CREATE UNIQUE INDEX zz ON deliveries(status) WHERE status = 'failed'", "INSERT INTO deliveries (id, broadcast_id, email, status) VALUES ('zz', 'going', 'z@example.org', 'failed')")
		}, nil, rejects, false},
		{carries, "malformed JSON: an index can't read a link", func(s scene) {
			s.upload("CREATE INDEX zz ON waitlist_entries(json_extract(leave_key, '$')) WHERE leave_key <> ''")
		}, nil, rejects, false},
		{carries, "malformed JSON: an index can't read when somebody left", func(s scene) {
			s.here("UPDATE waitlist_entries SET left_at = '2026-05-05 05:05:05'")
			s.upload("CREATE INDEX zz ON waitlist_entries(json_extract(left_at, '$')) WHERE left_at <> ''")
		}, nil, rejects, false},
		{carries, "a value of the wrong kind, which no code says: a person without an address", func(s scene) { s.upload(noAddress) }, nil, rejects, false},
		{carries, "a constraint: a rule refuses each link", func(s scene) {
			s.upload("CREATE UNIQUE INDEX zz ON waitlist_entries(leave_key <> '') WHERE leave_key <> ''")
		}, nil, rejects, false},

		// In the database in service.
		{carries, "a damaged page, of who is on a waitlist here", func(s scene) { s.here(aPage("waitlist_entries", "idx_waitlist_entries_waitlist_id")) }, nil, notHere, true},
		{carries, "a damaged page, of who left and was removed here", func(s scene) { s.here(aPage("waitlist_left", "sqlite_autoindex_waitlist_left_1")) }, nil, notHere, true},
		{carries, "malformed JSON, of who is on a waitlist here", func(s scene) {
			s.here("ALTER TABLE waitlist_entries RENAME TO zz", "CREATE VIEW waitlist_entries AS SELECT waitlist_id, json_extract(email, '$') AS email, left_at, leave_key FROM zz")
		}, nil, notHere, true},
		{carries, "a value of the wrong kind, which no code says: who left here has no address", func(s scene) {
			s.here(noAddress, "UPDATE waitlist_entries SET left_at = '2026-05-05 05:05:05'")
		}, nil, notHere, true},
		// To put a good copy in its place is what such a database needs.
		{putIn, "a damaged page here that nothing asks for", func(s scene) { s.here(aPage("filter_rules", "sqlite_autoindex_filter_rules_1")) }, nil, works, true},

		// Of the computer.
		{making, "busy: somebody writes to the upload", func(s scene) { s.keeps(s.uploaded, false) }, nil, notHere, false},
		{making, "busy: nobody else may read the upload", func(s scene) { s.keeps(s.uploaded, true) }, nil, notHere, false},
		{ending, "busy: somebody writes to the upload", nil, func(s scene) { s.keeps(s.uploaded, false) }, notHere, false},
		{carries, "busy: somebody writes to the upload", nil, func(s scene) { s.keeps(s.uploaded, false) }, notHere, false},
		{putIn, "busy: nobody else may read the upload", nil, func(s scene) { s.keeps(s.uploaded, true) }, notHere, false},
		{carries, "busy: somebody writes here", nil, func(s scene) { s.keeps(s.path, false) }, notHere, false},
		{putIn, "busy: somebody writes here", nil, func(s scene) { s.keeps(s.path, false) }, notHere, false},
		{ending, "the upload may not be written", nil, func(s scene) { closed(s.t, s.uploaded) }, notHere, false},
		{carries, "the upload may not be written", nil, func(s scene) { closed(s.t, s.uploaded) }, notHere, false},
		{ending, "the upload is gone", nil, func(s scene) { gone(s.t, s.uploaded) }, notHere, false},
		{carries, "the upload is gone", nil, func(s scene) { gone(s.t, s.uploaded) }, notHere, false},
		{putIn, "the upload is gone", nil, func(s scene) { gone(s.t, s.uploaded) }, notHere, false},
	} {
		t.Run(fmt.Sprintf("%s: %s", map[string]string{making: "making it ready"}[tc.step]+tc.step, tc.trouble), func(t *testing.T) {
			t.Parallel()
			s := aRestore(t, was, comes)
			met := tc.then == nil
			// Neither waits half a minute for its turn. A start would find some of what comes then.
			if err := s.live.Close(); err != nil {
				t.Fatal(err)
			}
			s.live = opened(t, s.path, 50*time.Millisecond)
			if tc.from != nil {
				tc.from(s)
			}
			dbfail.WatchFile(t, s.uploaded).Wait(50)
			err := Restore(meets{s.live, s, tc.step, func(s scene) { tc.then(s) }, &met}.or(tc.then == nil), s.uploaded)
			if got := answered(err); got != tc.want {
				t.Errorf("F6 it says that %s, want that %s: %v", got, tc.want, err)
			}
			if !met || err != nil && !strings.Contains(err.Error(), tc.step) {
				t.Errorf("the trouble is not met at this step, so this tests another: %v", err)
			}
			switch {
			case tc.want == works:
				comes.holds(t, "after it", s.live)
			case tc.unsound:
				var mine, all int
				if err := s.live.DB().QueryRow("SELECT count(*) FILTER (WHERE id LIKE ? || '%'), count(*) FROM submissions", old).Scan(&mine, &all); err != nil || mine != was.messages || all != mine {
					t.Errorf("F6 after it there are %d messages, %d of them of before, %v, want its %d", all, mine, err, was.messages)
				}
			default:
				for _, end := range *s.over {
					end()
				}
				// Only somebody else's trouble can leave what SQLite keeps beside the upload there.
				var beside []string
				for _, ending := range sqlfile.Files() {
					if ending == "" || tc.want == notHere {
						beside = append(beside, filepath.Base(s.uploaded)+ending)
					}
				}
				was.serves(t, s.live, s.path, beside...)
			}
		})
	}
}

// or is the store alone where no trouble comes on the way.
func (m meets) or(alone bool) Store {
	if alone {
		return m.Store
	}
	return m
}

// aRestore is two databases with one waitlist: here two people have a link by now, and the upload is of
// before that, and knows of somebody who left and was removed.
func aRestore(t *testing.T, was, comes made) scene {
	t.Helper()
	live, path, uploaded := data(t, was, comes)
	s := scene{t, live, path, uploaded, new([]func())}
	const list = "INSERT INTO waitlists (id, name) VALUES ('w1', 'Spring')"
	s.upload(list, "INSERT INTO waitlist_entries (id, waitlist_id, email) VALUES ('e1', 'w1', 'a@example.org'), ('e2', 'w1', 'b@example.org')",
		"INSERT INTO waitlist_left (waitlist_id, person, left_at) VALUES ('w1', 'x', '2026-01-01 00:00:00')")
	s.here(list, "INSERT INTO waitlist_entries (id, waitlist_id, email, leave_key) VALUES ('e1', 'w1', 'a@example.org', 'zz-one'), ('e2', 'w1', 'b@example.org', 'zz-two')",
		"INSERT INTO waitlist_left (waitlist_id, person, left_at) VALUES ('w1', 'y', '2026-01-01 00:00:00')")
	return s
}

func closed(t *testing.T, path string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root writes to every file")
	}
	if err := os.Chmod(path, 0o400); err != nil {
		t.Fatal(err)
	}
}

func gone(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

// TestADiskThatIsFullIsNobodysUpload, from before each step on. The limit holds for a whole process.
func TestADiskThatIsFullIsNobodysUpload(t *testing.T) { // F6, T32 of phase 4
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	was := made{word: old, messages: 5}
	for _, step := range []string{ending, carries, putIn} {
		s := aRestore(t, was, made{word: restored, messages: 5})
		anEmail(t, s.uploaded, "going", [3]string{"pending", "0", ""})
		var none syscall.Rlimit
		if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &none); err != nil {
			t.Fatal(err)
		}
		met := false
		err := Restore(meets{s.live, s, step, func(scene) {
			full := none
			full.Cur = 0
			if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &full); err != nil {
				t.Error(err)
			}
		}, &met}, s.uploaded)
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &none); err != nil {
			t.Fatal(err)
		}
		if got := answered(err); got != notHere || !met {
			t.Errorf("F6 with no room from %q on it says that %s, want that %s: %v", step, got, notHere, err)
		}
		was.holds(t, "with no room", s.live)
	}
}

// TestACodeSaysWhoseFaultItIs, whichever connection meets it: what goes wrong as one of the database in
// service is opened is never the upload's, and of the upload's own only what SQLite calls the computer's
// is not. What is in the way for a moment may be asked again, and then all is well.
func TestACodeSaysWhoseFaultItIs(t *testing.T) { // F6, T15-AC2, T32 of phase 4
	t.Parallel()
	coded := func(code int) error { return fmt.Errorf("zz: %w", &codedError{code: code}) }
	for what, one := range map[string]struct {
		err    error
		upload answer
		again  bool // it may be asked again
		// The database in service is also gone from each query on, and not for that one alone.
		onwards bool
	}{
		"malformed JSON":              {coded(1), rejects, false, false},
		"busy":                        {coded(5), notHere, true, false},
		"an I/O error":                {coded(10 | 3<<8), notHere, false, false},
		"a damaged page":              {coded(11), rejects, false, false},
		"a full disk":                 {coded(13), notHere, false, false},
		"a constraint":                {coded(19 | 8<<8), rejects, false, false},
		"no code at all":              {errors.New("zz: no connection today"), rejects, false, true},
		"a value of the wrong kind":   {errors.New("zz: converting NULL to string is unsupported"), rejects, false, false},
		"another holds what it needs": {coded(15), notHere, true, false},
	} {
		for _, side := range []string{"here", "in the upload"} {
			t.Run(what+", "+side, func(t *testing.T) {
				t.Parallel()
				was, comes := made{word: old, messages: 5}, made{word: restored, messages: 5}
				live, _, uploaded := data(t, was, comes)
				q, want := dbfail.Watch(t, live.DB()), notHere
				if side != "here" {
					live.DB().SetMaxIdleConns(2)
					q, want = dbfail.WatchFile(t, uploaded), one.upload
				}
				q.With(one.err)
				back := filepath.Join(t.TempDir(), "back.db")
				var err error
				sweep := q.EachAloneOf
				if one.onwards && side == "here" {
					sweep = q.EachOf
				}
				sweep(t, 0, 1, func() {
					beside, globErr := filepath.Glob(uploaded + "-*")
					for _, name := range beside {
						globErr = errors.Join(globErr, os.Remove(name))
					}
					if globErr != nil {
						t.Fatal(globErr)
					}
					comes.at(t, uploaded)
					err = Restore(live, uploaded)
				}, func(refused string) {
					if got := answered(err); got != want && !(one.again && got == works) {
						t.Errorf("F6 %s it says that %s, want that %s: %v", refused, got, want, err)
					}
					q.Unwatched(func() {
						if err == nil {
							was.at(t, back)
							if err := Restore(live, back); err != nil {
								t.Fatal(err)
							}
						}
						was.holds(t, refused, live)
					})
				})
				if err != nil { // with none refused
					t.Errorf("T15-AC2 when all is well again it is not restored: %v", err)
				}
			})
		}
	}
}
