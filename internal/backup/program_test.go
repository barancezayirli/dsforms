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
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// programFile, when it is set, makes this test binary another program that has the
// data file at that path open, as a command beside the server has.
const programFile = "BACKUP_TEST_PROGRAM_FILE"

// beAProgram does what each line of in says, and answers each with a line.
func beAProgram(path string, in io.Reader) error {
	s, err := store.Open(path)
	if err != nil {
		return err
	}
	fmt.Println("open")
	var held *sql.Tx
	for lines := bufio.NewScanner(in); lines.Scan(); {
		verb, what, _ := strings.Cut(lines.Text(), " ")
		switch verb {
		case "write":
			err = writeForm(s, what)
		case "open-and-write": // as a command does that somebody starts now
			var now *store.Store
			if now, err = store.Open(path); err == nil {
				err = errors.Join(writeForm(now, what), now.Close())
			}
		case "begin": // a write that is not finished
			if held, err = s.DB().BeginTx(context.Background(), nil); err == nil {
				_, err = held.Exec("INSERT INTO forms (id, name, email_to) VALUES (?, ?, '')", what, what)
			}
		case "commit":
			err = held.Commit()
		case "restore":
			err = Restore(s, what)
		default:
			err = fmt.Errorf("not a word of this program: %q", verb)
		}
		if err != nil {
			fmt.Println("failed:", strings.ReplaceAll(err.Error(), "\n", " "))
		} else {
			fmt.Println("done")
		}
	}
	return nil // its connections end with the process, as a command's can
}

// program is that process, seen from the test.
type program struct {
	t   *testing.T
	in  io.WriteCloser
	out *bufio.Reader
	cmd *exec.Cmd
}

func startProgram(t *testing.T, path string) *program {
	t.Helper()
	p := &program{t: t, cmd: exec.Command(os.Args[0])}
	// The race detector would keep it for a second as it ends.
	p.cmd.Env = append(os.Environ(), programFile+"="+path, "GORACE=atexit_sleep_ms=0 "+os.Getenv("GORACE"))
	p.cmd.Stderr = os.Stderr
	out, err := p.cmd.StdoutPipe()
	if err == nil {
		p.in, err = p.cmd.StdinPipe()
	}
	if err == nil {
		err = p.cmd.Start()
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.end)
	p.out = bufio.NewReader(out)
	if err := p.answer(); err == nil || err.Error() != "open" {
		t.Fatalf("the other program says %v", err)
	}
	return p
}

// end lets the program end, if it has not.
func (p *program) end() {
	p.in.Close()
	if p.cmd.ProcessState == nil {
		_ = p.cmd.Wait()
	}
}

// kill stops it at once, wherever it is.
func (p *program) kill() {
	_ = p.cmd.Process.Kill()
	_ = p.cmd.Wait()
}

// answer is what the program was told, nil for done.
func (p *program) answer() error {
	line, err := p.out.ReadString('\n')
	if line = strings.TrimSpace(line); err == nil && line != "done" {
		err = errors.New(line)
	}
	return err
}

// does tells the program what to do, and returns what came of it.
func (p *program) does(what string) error {
	if _, err := fmt.Fprintln(p.in, what); err != nil {
		return err
	}
	return p.answer()
}

// writeForm is one write, which can be found again by its id.
func writeForm(s *store.Store, id string) error {
	return s.CreateForm(store.Form{ID: id, Name: id})
}

// within is what comes in a minute, far more than any of this takes.
func within[T any](t *testing.T, from <-chan T, what string) (got T) {
	t.Helper()
	select {
	case got = <-from:
	case <-time.After(time.Minute):
		t.Fatalf("F6 after a minute there is no end of %s", what)
	}
	return got
}

// inItsOwnProcess runs the test that calls it again as a process of its own, and is
// true in that one. What a test changes for a whole process is changed there alone.
func inItsOwnProcess(t *testing.T) bool {
	t.Helper()
	const alone = "BACKUP_TEST_ALONE"
	if os.Getenv(alone) != "" {
		return true
	}
	again := exec.Command(os.Args[0], "-test.v", "-test.run", "^"+t.Name()+"$")
	again.Env = append(os.Environ(), alone+"=1", "GORACE=atexit_sleep_ms=0 "+os.Getenv("GORACE"))
	said, err := again.CombinedOutput()
	if err != nil || !strings.Contains(string(said), "--- PASS: "+t.Name()) {
		t.Errorf("in a process of its own: %v\n%s", err, said)
	}
	return false
}
