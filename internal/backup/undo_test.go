package backup

import (
	"bufio"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// A restore that cannot be finished is undone, and everything that was answered as
// saved until then must be there. These tests put a write, or a reader, at one
// certain step of a restore and let it fail at a later one.

// steppedStore calls out at the places a restore uses the store: every time it
// asks for the connections, when it has closed them, and every time it opens a
// file.
type steppedStore struct {
	*store.Store
	path        string // of the data file
	wrapped     *sql.DB
	asks, opens int
	onAsk       func(n int)
	onClosed    func()            // the server has let go of the file, nothing has moved
	onOpen      func(n int) error // an error is the answer, and nothing is opened
}

func (s *steppedStore) DB() *sql.DB {
	s.asks++
	if s.onAsk != nil {
		s.onAsk(s.asks)
	}
	if s.onClosed == nil {
		return s.Store.DB()
	}
	if s.wrapped == nil { // one, or a first one would stay open
		s.wrapped = sql.OpenDB(closing{s})
	}
	return s.wrapped
}

// closing is a second way into the same file. Closing it closes the store's own
// connections too, and then calls out: database/sql closes a connector last.
type closing struct{ s *steppedStore }

func (c closing) Connect(context.Context) (driver.Conn, error) {
	return c.Driver().Open("file:" + c.s.path + "?_pragma=busy_timeout(5000)")
}

func (c closing) Driver() driver.Driver {
	db, err := sql.Open("sqlite", "")
	if err != nil {
		panic(err)
	}
	return db.Driver()
}

func (c closing) Close() error {
	if err := c.s.Store.DB().Close(); err != nil {
		return err
	}
	c.s.onClosed()
	return nil
}

func (s *steppedStore) Reopen(path string) error {
	s.opens++
	if s.onOpen != nil {
		if err := s.onOpen(s.opens); err != nil {
			return err
		}
	}
	return s.Store.Reopen(path)
}

// commandFile, when it is set, makes this test binary a command: another process
// that has the data file open.
const commandFile = "BACKUP_TEST_COMMAND_FILE"

// beACommand does what each line of in says, and answers each with a line.
func beACommand(path string, in io.Reader) error {
	if id := os.Getenv(commandAsks); id != "" { // see asking_test.go
		return askOnce(path, id, in)
	}
	s, err := store.Open(path)
	if err != nil {
		return err
	}
	fmt.Println("open")
	for lines := bufio.NewScanner(in); lines.Scan(); {
		verb, id, _ := strings.Cut(lines.Text(), " ")
		switch verb {
		case "write":
			fmt.Println("begun")
			err = s.CreateForm(store.Form{ID: id, Name: id})
		case "read": // and keep reading, which holds what it sees
			var conn *sql.Conn
			if conn, err = s.DB().Conn(context.Background()); err == nil {
				if _, err = conn.ExecContext(context.Background(), "BEGIN DEFERRED"); err == nil {
					var n int
					err = conn.QueryRowContext(context.Background(), "SELECT count(*) FROM forms").Scan(&n)
				}
			}
		case "fill": // the log, so that there is something to write into the file
			s.DB().SetMaxOpenConns(1)
			for _, do := range []string{"PRAGMA wal_autocheckpoint = 0", "CREATE TABLE filler (b)", "INSERT INTO filler VALUES (randomblob(100000))"} {
				if _, err = s.DB().Exec(do); err != nil {
					break
				}
			}
		case "close":
			err = s.Close()
		default:
			err = fmt.Errorf("not a word of this command: %q", verb)
		}
		if err != nil {
			fmt.Println("failed:", strings.ReplaceAll(err.Error(), "\n", " "))
		} else {
			fmt.Println("done")
		}
	}
	return nil // its connections end with the process, as a command's can
}

// command is that process, seen from the test.
type command struct {
	in      io.Writer
	out     *bufio.Reader
	process *os.Process
}

func startCommand(t *testing.T, path string) *command {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), commandFile+"="+path)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGCONT) // it can be held still
		in.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("the command: %v", err)
		}
	})
	c := &command{in: in, out: bufio.NewReader(out), process: cmd.Process}
	if said := c.answer(t); said != "open" {
		t.Fatalf("the command says %q", said)
	}
	return c
}

func (c *command) answer(t *testing.T) string {
	t.Helper()
	line, err := c.out.ReadString('\n')
	if err != nil {
		t.Fatalf("the command ended: %v", err)
	}
	return strings.TrimSpace(line)
}

// does tells the command to do something, and is true when it said it is done.
func (c *command) does(t *testing.T, what string) bool {
	t.Helper()
	if _, err := fmt.Fprintln(c.in, what); err != nil {
		t.Fatal(err)
	}
	said := c.answer(t)
	if said == "begun" {
		said = c.answer(t)
	}
	return said == "done"
}

// begins tells the command to write, and returns when it has begun to: what it
// answers comes later, since a restore keeps every writer waiting.
func (c *command) begins(t *testing.T, id string) *late {
	t.Helper()
	if _, err := fmt.Fprintln(c.in, "write "+id); err != nil {
		t.Fatal(err)
	}
	if said := c.answer(t); said != "begun" {
		t.Fatalf("the command says %q", said)
	}
	l := &late{who: "a command", id: id, ended: make(chan error, 1)}
	go func() {
		line, err := c.out.ReadString('\n')
		if line = strings.TrimSpace(line); err == nil && line != "done" {
			err = errors.New(line)
		}
		l.ended <- err
	}()
	return l
}

// late is a write that begins while a restore is under way, and is answered when
// that lets it.
type late struct {
	who, id string
	ended   chan error
}

// begin begins a write through the connections of db, and returns when it waits for
// its turn or has ended. One that shows neither is left to go on after a moment.
func begin(who, id string, db *sql.DB, write func(id string) error) *late {
	l := &late{who: who, id: id, ended: make(chan error, 1)}
	before := db.Stats().InUse
	go func() { l.ended <- write(id) }()
	for deadline := time.Now().Add(200 * time.Millisecond); len(l.ended) == 0 && db.Stats().InUse <= before && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	return l
}

// form begins to write a form through a store.
func form(who, id string, s *store.Store) *late {
	return begin(who, id, s.DB(), func(id string) error { return s.CreateForm(store.Form{ID: id, Name: id}) })
}

// answer is what the write was told, nil for done.
func (l *late) answer(t *testing.T) error {
	t.Helper()
	select {
	case err := <-l.ended:
		l.ended <- err
		return err
	case <-time.After(time.Minute):
		t.Fatalf("a minute after the restore the write %s of %s has no answer", l.id, l.who)
		return nil
	}
}

// done are the ids of the writes that were told that they are done.
func done(t *testing.T, all []*late) (ids []string) {
	t.Helper()
	for _, l := range all {
		if l.answer(t) == nil {
			ids = append(ids, l.id)
		}
	}
	return ids
}

// holds fails unless the store has exactly these forms, now and after a restart,
// and the file is whole.
func holds(t *testing.T, live *store.Store, dbPath string, want []string) {
	t.Helper()
	want = slices.Sorted(slices.Values(want))
	check := func(when string, s *store.Store) {
		t.Helper()
		forms, err := s.ListForms(store.AllForms())
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		var got []string
		for _, f := range forms {
			got = append(got, f.ID)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s it holds %q, want %q", when, got, want)
		}
		var state string
		if err := s.DB().QueryRow("PRAGMA integrity_check").Scan(&state); err != nil || state != "ok" {
			t.Errorf("%s the file is not whole: %q, %v", when, state, err)
		}
	}
	check("after the restore", live)
	if err := live.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	check("after a restart", again)
	if left, err := filepath.Glob(dbPath + rollbackSuffix + "*"); err != nil || len(left) != 0 {
		t.Errorf("the restore left %q, %v", left, err)
	}
}

// TestAWriteBeforeAnUndoneRestoreIsKept is GRD-AC10 and F3: who writes while a
// restore is under way that is then undone, or refused, waits for that. What is
// answered as done is there.
func TestAWriteBeforeAnUndoneRestoreIsKept(t *testing.T) {
	for _, step := range []string{"the upload cannot be moved into place", "the restored file cannot be opened"} {
		for _, tc := range []struct {
			who           string
			server, other bool // who writes once the log is in the file
			closed        bool // the command writes when the server has closed its connections
			late          bool // the command writes while the restored file is opened
			reader        bool // somebody reads meanwhile
		}{
			{who: "the server writes", server: true},
			{who: "a command writes", other: true},
			{who: "both write", server: true, other: true},
			{who: "the server writes and somebody reads", server: true, reader: true},
			{who: "a command writes and somebody reads", other: true, reader: true},
			{who: "a command writes when the server has let go", closed: true},
			{who: "a command writes at the last step", late: true},
		} {
			if tc.late && step != "the restored file cannot be opened" {
				continue // there is nothing between that step and the undoing
			}
			t.Run("GRD-AC10 "+step+": "+tc.who, func(t *testing.T) {
				t.Parallel()
				live, dbPath, upload := restoreFixture(t)
				beside, reader := startCommand(t, dbPath), (*command)(nil)
				if tc.reader {
					reader = startCommand(t, dbPath)
				}
				var begun []*late
				s := &steppedStore{Store: live, path: dbPath}
				if tc.closed {
					s.onClosed = func() { begun = append(begun, beside.begins(t, "closed")) }
				}
				s.onAsk = func(n int) {
					if n != 2 { // at 1 the log is written into the file next
						return
					}
					if step == "the upload cannot be moved into place" {
						if err := os.Remove(upload); err != nil {
							t.Fatal(err)
						}
					}
					if tc.reader && !reader.does(t, "read") {
						t.Fatal("the reader could not read")
					}
					if tc.server {
						begun = append(begun, form("the server", "server", live))
					}
					if tc.other {
						begun = append(begun, beside.begins(t, "command"))
					}
				}
				s.onOpen = func(n int) error {
					if n > 1 || step != "the restored file cannot be opened" {
						return nil
					}
					if tc.late {
						begun = append(begun, beside.begins(t, "late"))
					}
					return errors.New("the restored file cannot be opened")
				}

				err := Import(s, upload, dbPath)
				if len(begun) == 0 {
					t.Fatalf("nobody wrote during the restore, so this tests nothing: %v", err)
				}
				if !errors.Is(err, ErrRolledBack) && !errors.Is(err, ErrRejected) {
					t.Errorf("the restore ended with %v, want it undone or refused", err)
				}
				holds(t, live, dbPath, append(done(t, begun), "f1"))
			})
		}
	}
}

// TestACommandGoesOnAfterAnUndoneRestore is GRD-AC10: a command that had the data
// file open all the time has the right one again, and what it saves is there.
func TestACommandGoesOnAfterAnUndoneRestore(t *testing.T) {
	t.Parallel()
	live, dbPath, upload := restoreFixture(t)
	beside := startCommand(t, dbPath)
	s := &steppedStore{Store: live, onOpen: func(n int) error {
		if n == 1 {
			return errors.New("the restored file cannot be opened")
		}
		return nil
	}}
	if err := Import(s, upload, dbPath); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("the restore ended with %v, want it undone", err)
	}
	saved := []string{"f1"}
	for i := range 3 { // by turns, as they would
		if id := fmt.Sprint("command-", i); beside.does(t, "write "+id) {
			saved = append(saved, id)
		}
		id := fmt.Sprint("server-", i)
		if err := live.CreateForm(store.Form{ID: id, Name: id}); err != nil {
			t.Fatal(err)
		}
		saved = append(saved, id)
	}
	holds(t, live, dbPath, saved)
}

// TestARestoreThatWorksHoldsTheBackup is GRD-AC10 and F3: the same writes, and a
// restore that is finished. Nothing is in what was restored but the writes that were
// answered as done, and a command that still has the old file is told that what it
// writes later is not.
func TestARestoreThatWorksHoldsTheBackup(t *testing.T) {
	for _, reads := range []bool{false, true} {
		t.Run(fmt.Sprint("GRD-AC10 somebody reads meanwhile: ", reads), func(t *testing.T) {
			t.Parallel()
			live, dbPath, upload := restoreFixture(t)
			beside, second, reader := startCommand(t, dbPath), startCommand(t, dbPath), startCommand(t, dbPath)
			var begun []*late
			s := &steppedStore{Store: live, onOpen: func(int) error { begun = append(begun, second.begins(t, "late")); return nil }}
			s.onAsk = func(n int) {
				if n != 2 {
					return
				}
				if reads && !reader.does(t, "read") {
					t.Fatal("the reader could not read")
				}
				begun = append(begun, form("the server", "server", live), beside.begins(t, "command"))
			}
			err := Import(s, upload, dbPath)
			if len(begun) == 0 {
				t.Fatalf("nobody wrote during the restore, so this tests nothing: %v", err)
			}
			has := "f2"
			switch {
			case err == nil:
				done(t, begun) // by then the command is free again
				begun = append(begun, beside.begins(t, "later"))
			case !reads || !errors.Is(err, ErrRejected) && !errors.Is(err, ErrRolledBack):
				t.Fatalf("the restore ended with %v", err)
			default:
				has = "f1"
			}
			holds(t, live, dbPath, append(done(t, begun), has))
		})
	}
}

// writingTheLog is true while another process is the last one with a data file
// open and writes its log into the file, which SQLite does with a lock on all of
// it. file stays open: closing it would drop every lock this process has on it.
func writingTheLog(t *testing.T, file *os.File) bool {
	t.Helper()
	const sharedFirst, sharedSize = 0x40000000 + 2, 510 // SQLite's locking bytes
	lock := syscall.Flock_t{Type: syscall.F_RDLCK, Whence: io.SeekStart, Start: sharedFirst, Len: sharedSize}
	if err := syscall.FcntlFlock(file.Fd(), syscall.F_GETLK, &lock); err != nil {
		t.Fatal(err)
	}
	return lock.Type == syscall.F_WRLCK
}

// TestACommandThatClosesDuringTheSwapLeavesTheRestoredLog is GRD-AC10, and what
// Import holds the old file open for. The last one to close a data file removes its
// log, by name. A command that began to close before the swap and goes on after it
// would remove the restored file's, with everything the server answered as saved
// since.
//
// The command is held still at that moment: it is the last one, and it is writing
// the log into the file. When Import keeps it from being the last one, there is no
// such moment, and it closes at once. One that is too quick to be held still shows
// that it was the last one by the log it removed, so no size or speed decides.
func TestACommandThatClosesDuringTheSwapLeavesTheRestoredLog(t *testing.T) {
	t.Parallel()
	live, dbPath, upload := restoreFixture(t)
	beside := startCommand(t, dbPath)
	file, err := os.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })

	closed := make(chan string, 1)
	held := false
	s := &steppedStore{Store: live, path: dbPath}
	// Before the restore, which lets nobody write once it is under way.
	if !beside.does(t, "fill") {
		t.Fatal("the command could not write")
	}
	s.onClosed = func() {
		if _, err := fmt.Fprintln(beside.in, "close"); err != nil {
			t.Fatal(err)
		}
		go func() {
			line, _ := beside.out.ReadString('\n')
			closed <- strings.TrimSpace(line)
		}()
		const limit = 30 * time.Second
		for deadline := time.Now().Add(limit); !writingTheLog(t, file); {
			select {
			case said := <-closed:
				closed <- said
				if _, err := os.Lstat(dbPath + "-wal"); err != nil { // it was too quick to be seen
					t.Fatalf("GRD-AC10 the command was the last one, and removed the log: %v", err)
				}
				return
			default:
			}
			if time.Now().After(deadline) {
				t.Fatalf("waited %s for the command to close", limit)
			}
		}
		if err := beside.process.Signal(syscall.SIGSTOP); err != nil {
			t.Fatal(err)
		}
		held = true
	}

	if err := Import(s, upload, dbPath); err != nil {
		t.Fatal(err)
	}
	if err := live.CreateForm(store.Form{ID: "after", Name: "after"}); err != nil {
		t.Fatal(err)
	}
	if held {
		if err := beside.process.Signal(syscall.SIGCONT); err != nil {
			t.Fatal(err)
		}
	}
	if said := <-closed; said != "done" {
		t.Errorf("the command says %q", said)
	}

	// What a restart finds after the server is stopped at once.
	stopped := filepath.Join(t.TempDir(), "stopped.db")
	for _, part := range []string{"", "-wal"} {
		content, err := os.ReadFile(dbPath + part)
		if err != nil {
			t.Fatalf("GRD-AC10 the restored file has lost its log: %v", err)
		}
		if err := os.WriteFile(stopped+part, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	again, err := store.Open(stopped)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if got := formNames(t, again); !slices.Contains(got, "after") || !slices.Contains(got, "Restored") {
		t.Errorf("GRD-AC10 it holds %q, want what was restored and what came after", got)
	}
	holds(t, live, dbPath, []string{"f2", "after"})
}
