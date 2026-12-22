package backup

import (
	"bufio"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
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
	s, err := store.Open(path)
	if err != nil {
		return err
	}
	fmt.Println("open")
	for lines := bufio.NewScanner(in); lines.Scan(); {
		verb, id, _ := strings.Cut(lines.Text(), " ")
		switch verb {
		case "write":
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
			fmt.Println("failed:", err)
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
	return c.answer(t) == "done"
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

// TestAWriteBeforeAnUndoneRestoreIsKept is GRD-AC10: what was answered as saved
// after the restore wrote the log into the data file is only in the log. A restore
// that is then undone, or refused, gives it back.
func TestAWriteBeforeAnUndoneRestoreIsKept(t *testing.T) {
	for _, step := range []string{"the upload cannot be moved into place", "the restored file cannot be opened"} {
		for _, tc := range []struct {
			who           string
			server, other bool // who writes after the log was first written into the file
			closed        bool // the command writes when the server has closed its connections
			late          bool // the command writes while the restored file is opened
			reader        bool // somebody reads meanwhile, so the log cannot be written into the file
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
				beside, reader := startCommand(t, dbPath), startCommand(t, dbPath)
				saved := []string{"f1"}
				byCommand := func(id string) {
					if beside.does(t, "write "+id) {
						saved = append(saved, id)
					}
				}
				s := &steppedStore{Store: live, path: dbPath}
				if tc.closed {
					s.onClosed = func() { byCommand("closed") }
				}
				s.onAsk = func(n int) {
					if n == 1 { // the log is written into the file next
						if step == "the upload cannot be moved into place" {
							if err := os.Remove(upload); err != nil {
								t.Fatal(err)
							}
						}
						return
					}
					if tc.reader && n == 2 && !reader.does(t, "read") {
						t.Fatal("the reader could not read")
					}
					if id := fmt.Sprint("server-", n); tc.server && live.CreateForm(store.Form{ID: id, Name: id}) == nil {
						saved = append(saved, id)
					}
					if tc.other {
						byCommand(fmt.Sprint("command-", n))
					}
				}
				s.onOpen = func(n int) error {
					if n > 1 || step != "the restored file cannot be opened" {
						return nil
					}
					if tc.late {
						byCommand("late")
					}
					return errors.New("the restored file cannot be opened")
				}

				err := Import(s, upload, dbPath)
				if len(saved) < 2 {
					t.Fatalf("nothing was saved during the restore, so this tests nothing: %v", err)
				}
				if !errors.Is(err, ErrRolledBack) && !errors.Is(err, ErrRejected) {
					t.Errorf("the restore ended with %v, want it undone or refused", err)
				}
				holds(t, live, dbPath, saved)
			})
		}
	}
}

// TestAnUndoingThatCannotRemoveTheRestoredFileSaysWhatToDo is GRD-AC10: the restored
// file, or its log, stays where the previous database belongs. The restore says so,
// and that the previous one is parked; doing what it says brings everything back.
// It replaces remove, so it is not parallel.
func TestAnUndoingThatCannotRemoveTheRestoredFileSaysWhatToDo(t *testing.T) {
	for _, stays := range []string{"-wal", "-shm", ""} {
		t.Run("GRD-AC10 what stays is the data file's name and "+strconv.Quote(stays), func(t *testing.T) {
			live, dbPath, upload := restoreFixture(t)
			beside := startCommand(t, dbPath)
			s := &steppedStore{Store: live, path: dbPath}
			s.onClosed = func() { // so that the log holds something nothing else does
				if !beside.does(t, "write late") {
					t.Fatal("the command could not write")
				}
			}
			s.onOpen = func(int) error {
				leaveALog(t, dbPath)
				return errors.New(CannotBeOpen)
			}
			real := remove
			t.Cleanup(func() { remove = real })
			tried := false
			remove = func(name string) error {
				if name == dbPath+stays {
					tried = true
					return &os.PathError{Op: "remove", Path: name, Err: syscall.EPERM}
				}
				return real(name)
			}

			err := Import(s, upload, dbPath)
			if !tried {
				t.Fatalf("nothing tried to remove the file, so this tests nothing: %v", err)
			}
			if !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrRolledBack) || errors.Is(err, ErrRejected) {
				t.Fatalf("the restore ended with %v, want ErrUnavailable alone", err)
			}
			if s.opens != 1 {
				t.Errorf("a file was opened %d times, want once: the previous database is not back", s.opens)
			}
			parked := dbPath + rollbackSuffix
			for _, want := range []string{
				CannotBeOpen,
				"remove " + dbPath + stays + ": " + syscall.EPERM.Error(),
				"could not be moved back",
				"Do not restart until " + parked + " and its log have been moved back to " + dbPath + ";",
				"default admin login",
			} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("it does not say %q:\n%v", want, err)
				}
			}

			for _, part := range []string{"", "-wal", "-shm"} {
				if err := os.Rename(parked+part, dbPath+part); err != nil && !(part == "-shm" && errors.Is(err, fs.ErrNotExist)) {
					t.Fatalf("what is said cannot be done: %v", err)
				}
			}
			again, err := store.Open(dbPath)
			if err != nil {
				t.Fatal(err)
			}
			holds(t, again, dbPath, []string{"f1", "late"})
		})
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

// TestARestoreThatWorksHoldsOnlyTheBackup is GRD-AC10: the same writes, and a
// restore that is finished. Nothing of them, and nothing written later by a command
// that still has the old file, is in what was restored.
func TestARestoreThatWorksHoldsOnlyTheBackup(t *testing.T) {
	for _, reads := range []bool{false, true} {
		t.Run(fmt.Sprint("GRD-AC10 somebody reads meanwhile: ", reads), func(t *testing.T) {
			t.Parallel()
			live, dbPath, upload := restoreFixture(t)
			beside, reader := startCommand(t, dbPath), startCommand(t, dbPath)
			saved := []string{"f1"}
			s := &steppedStore{Store: live, onOpen: func(int) error { beside.does(t, "write late"); return nil }}
			s.onAsk = func(n int) {
				if n == 1 {
					return
				}
				if reads && n == 2 && !reader.does(t, "read") {
					t.Fatal("the reader could not read")
				}
				if id := fmt.Sprint("server-", n); live.CreateForm(store.Form{ID: id, Name: id}) == nil {
					saved = append(saved, id)
				}
				if id := fmt.Sprint("command-", n); beside.does(t, "write "+id) {
					saved = append(saved, id)
				}
			}
			err := Import(s, upload, dbPath)
			if len(saved) < 2 {
				t.Fatalf("nothing was saved during the restore, so this tests nothing: %v", err)
			}
			switch {
			case err == nil:
				beside.does(t, "write later")
				saved = []string{"f2"}
			case !reads || !errors.Is(err, ErrRejected) && !errors.Is(err, ErrRolledBack):
				t.Fatalf("the restore ended with %v", err)
			}
			holds(t, live, dbPath, saved)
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
	s.onClosed = func() {
		if !beside.does(t, "fill") {
			t.Fatal("the command could not write")
		}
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
