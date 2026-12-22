package backup

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// A restore that cannot be finished is undone, and everything that was answered as
// saved until then must be there. These tests put a write, or a reader, at one
// certain step of a restore and let it fail at a later one.

// steppedStore calls out at the two places a restore uses the store: every time it
// asks for the connections, and every time it opens a file.
type steppedStore struct {
	*store.Store
	asks, opens int
	onAsk       func(n int)
	onOpen      func(n int) error // an error is the answer, and nothing is opened
}

func (s *steppedStore) DB() *sql.DB {
	s.asks++
	s.onAsk(s.asks)
	return s.Store.DB()
}

func (s *steppedStore) Reopen(path string) error {
	s.opens++
	if err := s.onOpen(s.opens); err != nil {
		return err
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
	in  io.Writer
	out *bufio.Reader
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
		in.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("the command: %v", err)
		}
	})
	c := &command{in: in, out: bufio.NewReader(out)}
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
			late          bool // the command writes while the restored file is opened
			reader        bool // somebody reads meanwhile, so the log cannot be written into the file
		}{
			{who: "the server writes", server: true},
			{who: "a command writes", other: true},
			{who: "both write", server: true, other: true},
			{who: "the server writes and somebody reads", server: true, reader: true},
			{who: "a command writes and somebody reads", other: true, reader: true},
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
				s := &steppedStore{Store: live}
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

// TestACommandGoesOnAfterAnUndoneRestore is GRD-AC10: a command that had the data
// file open all the time has the right one again, and what it saves is there.
func TestACommandGoesOnAfterAnUndoneRestore(t *testing.T) {
	t.Parallel()
	live, dbPath, upload := restoreFixture(t)
	beside := startCommand(t, dbPath)
	s := &steppedStore{Store: live, onAsk: func(int) {}, onOpen: func(n int) error {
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
