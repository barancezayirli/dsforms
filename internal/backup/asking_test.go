package backup

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"modernc.org/sqlite"
)

// SQLite's locks are kept between processes, and connections of one process know of
// each other without them. So whether a restore keeps others from writing shows only
// with a writer in another process. These start at one step of a restore each, ask
// for the turn to write once, and have their answer before the restore goes on, so
// that nothing hangs on who is quicker.

// commandAsks, when it is set beside commandFile, makes this test binary a command
// that writes the form of that id, once it is told to begin, and ends.
const commandAsks = "BACKUP_TEST_COMMAND_ASKS"

// askOnce opens the data file as every command does, and does not wait for a turn
// that another has.
func askOnce(path, id string, in io.Reader) error {
	if _, err := bufio.NewReader(in).ReadString('\n'); err != nil {
		return nil // there was no step left for it
	}
	sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, _ string) error {
		_, err := conn.ExecContext(context.Background(), "PRAGMA busy_timeout = 0", nil)
		return err
	})
	s, err := store.Open(path)
	if err == nil {
		err = errors.Join(s.CreateForm(store.Form{ID: id, Name: id}), s.Close())
	}
	if err != nil {
		fmt.Println("refused:", strings.ReplaceAll(err.Error(), "\n", " "))
		return nil
	}
	fmt.Println("done")
	return nil
}

// asker is such a process, which waits to be told to begin.
type asker struct {
	id  string
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader
	err error
}

// askers starts processes ahead of the steps that they are for, a few at a time, so
// that a test does not wait for each to start.
func askers(t *testing.T, path string) <-chan *asker {
	ready, enough := make(chan *asker, 6), make(chan struct{})
	go func() {
		defer close(ready)
		for n := 0; ; n++ {
			a := &asker{id: fmt.Sprint("asker-", n), cmd: exec.Command(os.Args[0])}
			// The race detector would keep each for a second as it ends.
			a.cmd.Env = append(os.Environ(), commandFile+"="+path, commandAsks+"="+a.id, "GORACE=atexit_sleep_ms=0 "+os.Getenv("GORACE"))
			a.in, a.err = a.cmd.StdinPipe()
			if out, err := a.cmd.StdoutPipe(); a.err == nil {
				a.out, a.err = bufio.NewReader(out), err
			}
			if a.err == nil {
				a.err = a.cmd.Start()
			}
			select {
			case ready <- a:
				if a.err != nil {
					return
				}
			case <-enough:
				if a.err == nil {
					a.in.Close()
					_ = a.cmd.Wait()
				}
				return
			}
		}
	}()
	t.Cleanup(func() {
		close(enough)
		for a := range ready {
			if a.err == nil {
				a.in.Close()
				_ = a.cmd.Wait()
			}
		}
	})
	return ready
}

// answersWithin is when a process that waits for no turn has long answered.
const answersWithin = time.Minute

// asks has the next process write now, and gives what it was told: nil for done.
func asks(t *testing.T, ready <-chan *asker, step string) (id string, told error) {
	t.Helper()
	a, ok := <-ready
	if !ok || a.err != nil {
		t.Fatalf("a process could not be started: %v", a)
	}
	late := time.AfterFunc(answersWithin, func() { _ = a.cmd.Process.Kill() })
	defer late.Stop()
	if _, err := io.WriteString(a.in, "begin\n"); err != nil {
		t.Fatal(err)
	}
	said, err := a.out.ReadString('\n')
	if err := errors.Join(err, a.in.Close(), a.cmd.Wait()); err != nil {
		t.Fatalf("when %s, another process gave no answer within %v: %q, %v", step, answersWithin, said, err)
	}
	if said = strings.TrimSpace(said); said != "done" {
		return a.id, errors.New(said)
	}
	return a.id, nil
}

// cannotBeLeft is a restore whose upload can neither be served nor removed.
const cannotBeLeft = "the restored file can neither be opened nor removed"

// TestAnotherProcessWritesAtAnyStepOfARestore is F3. After each file that a restore
// moves or removes, another process opens the data file and writes. When it is told
// that this is done, it is in the data that is served afterwards. And when the upload
// can neither be served nor removed, nobody is told so until the server is started
// again: the way back is to move that file away. It replaces rename and remove, so it
// is not parallel.
func TestAnotherProcessWritesAtAnyStepOfARestore(t *testing.T) {
	for _, end := range []string{Works, CannotBeMoved, CannotBeOpen, cannotBeLeft} {
		t.Run(end, func(t *testing.T) {
			live, dbPath, upload := restoreFixture(t)
			defer live.Close()
			ready := askers(t, dbPath)
			type written struct{ id, step string }
			var done []written
			steps := 0
			at := func(step string) error { // step is what was done just now
				id, told := asks(t, ready, step)
				if told == nil {
					done = append(done, written{id, step})
				}
				steps++
				t.Logf("%s: %v", step, told)
				return told
			}

			realRename, realRemove := rename, remove
			defer func() { rename, remove = realRename, realRemove }()
			rename = func(from, to string) error {
				if end == CannotBeMoved && from == upload {
					return errors.New(end)
				}
				err := realRename(from, to)
				if err == nil {
					at(fmt.Sprintf("%s was moved to %s", filepath.Base(from), filepath.Base(to)))
				}
				return err
			}
			remove = func(name string) error {
				if end == cannotBeLeft && name == dbPath {
					return errors.New(end)
				}
				err := realRemove(name)
				if err == nil {
					at(filepath.Base(name) + " was removed")
				}
				return err
			}
			s := &steppedStore{Store: live, onOpen: func(n int) error {
				at(fmt.Sprintf("the server was about to open the data, time %d", n))
				if n == 1 && (end == CannotBeOpen || end == cannotBeLeft) {
					return errors.New(end)
				}
				return nil
			}}
			err := Import(s, upload, dbPath)
			want := map[string]error{CannotBeMoved: ErrRolledBack, CannotBeOpen: ErrRolledBack, cannotBeLeft: ErrUnavailable}[end]
			if !errors.Is(err, want) {
				t.Fatalf("the restore ended with %v, want %v", err, want)
			}
			if steps < 6 {
				t.Fatalf("others wrote at %d steps only, so this looks in the wrong place", steps)
			}

			if end == cannotBeLeft {
				at("the restore had given up")
				for _, w := range done {
					t.Errorf("F3 another process wrote when %s: it was told that this is done, in a file that has to go", w.step)
				}
				return
			}
			if told := at("the restore was over"); told != nil {
				t.Errorf("F3 nobody else can write after the restore: %v", told)
			}
			served := formIDs(t, live)
			for _, w := range done {
				if !served[w.id] {
					t.Errorf("F3 another process wrote when %s: it was told that this is done, and it is not in the data", w.step)
				}
			}
		})
	}
}

// formIDs are the forms that the server has.
func formIDs(t *testing.T, s *store.Store) map[string]bool {
	t.Helper()
	forms, err := s.ListForms(store.AllForms())
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, f := range forms {
		ids[f.ID] = true
	}
	return ids
}
