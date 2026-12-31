package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A command in a process of its own, which a test halts again and again as it goes on. What a
// halted process has left on the disk is what it would leave if it were killed there, so a
// test can look at each step of a command without knowing its steps.

// commandAt, when it is set, makes this test binary run one command, at that second.
const commandAt = "CLI_TEST_COMMAND_AT"

func TestMain(m *testing.M) {
	if lock := os.Getenv(holdsLock); lock != "" {
		if err := holds(lock, os.Args[1]); err != nil {
			panic(err)
		}
		return
	}
	if os.Getenv(haltsOften) != "" {
		if err := haltsAllTheTime(); err != nil {
			panic(err)
		}
		return
	}
	if at := os.Getenv(commandAt); at != "" {
		second, err := strconv.ParseInt(at, 10, 64)
		if err != nil {
			panic(err)
		}
		now = func() time.Time { return time.Unix(second, 0).UTC() }
		holdsAsTold()
		os.Exit(Run(os.Args[1:], os.Stdout, os.Stderr))
	}
	code, err := inAFolder(m.Run)
	if err != nil {
		panic(err)
	}
	os.Exit(code)
}

// forThisRun is a folder of all these tests, which goes with them. A test that is a process of
// its own has that of the tests that began it.
const forThisRun = "CLI_TEST_FOLDER"

func inAFolder(run func() int) (code int, err error) {
	if os.Getenv(forThisRun) != "" {
		return run(), nil
	}
	dir, err := os.MkdirTemp("", "cli-tests-")
	if err == nil {
		err = os.Setenv(forThisRun, dir)
	}
	if err != nil {
		return 0, err
	}
	code = run()
	return code, os.RemoveAll(dir)
}

// process is a command that goes on beside the test.
type process struct {
	t        *testing.T
	args     []string
	pid      int
	out, err string // the files it writes to
	over     func() // to be called once it has ended
	ended    bool
	code     int // -1 for one that was killed

	asked map[string][]*lockable // by path, the files whose locks were asked for
	again bool                   // what is called while it is halted wants to be called again
	here  string                 // where it says how far it is (held_test.go)
}

// begins starts a command with the settings of the test. It goes on until it is halted.
func begins(t *testing.T, args ...string) *process {
	t.Helper()
	return beginsWith(t, nil, args...)
}

func beginsWith(t *testing.T, also []string, args ...string) *process {
	t.Helper()
	said := t.TempDir()
	p := &process{t: t, args: args, out: filepath.Join(said, "out"), err: filepath.Join(said, "err")}
	var files []*os.File
	for _, name := range []string{os.DevNull, p.out, p.err} {
		f, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		files = append(files, f)
	}
	// The race detector would keep it for a second as it ends.
	env := append(os.Environ(), fmt.Sprint(commandAt, "=", now().Unix()), "GORACE=atexit_sleep_ms=0 "+os.Getenv("GORACE"))
	env = append(env, also...)
	started, err := os.StartProcess(os.Args[0], append([]string{os.Args[0]}, args...), &os.ProcAttr{Env: env, Files: files})
	if err != nil {
		t.Fatal(err)
	}
	p.pid = started.Pid
	over, err := ownprocess.EndsWithUs(p.pid) // wherever it is halted
	if err != nil {
		t.Fatal(errors.Join(err, started.Kill()))
	}
	p.over = over
	if err := started.Release(); err != nil { // awaits waits for it
		t.Fatal(err)
	}
	t.Cleanup(p.kill)
	return p
}

// awaits returns when the process has ended, or as soon as the options of wait4 say.
func (p *process) awaits(options int) {
	p.t.Helper()
	for !p.ended {
		var is syscall.WaitStatus
		pid, err := syscall.Wait4(p.pid, &is, options, nil)
		switch {
		case err == nil && pid == 0: // it goes on, and nobody wants to wait
			return
		case errors.Is(err, syscall.EINTR):
			continue
		case err != nil:
			p.t.Fatalf("waiting for %q: %v", p.args, err)
		case is&0x7f == 0x7f: // halted; what Go makes of SIGSTOP is another thing on macOS
			return
		}
		p.over()
		p.ended, p.code = true, is.ExitStatus()
	}
}

// endsSoon waits until it has ended, for so long at most: whoever asks fails where it has not.
// Whether it waits for somebody is seen by waitsOrEnds.
func (p *process) endsSoon(within time.Duration) {
	p.t.Helper()
	for over := time.Now().Add(within); !p.ended && time.Now().Before(over); time.Sleep(time.Millisecond) {
		p.awaits(syscall.WNOHANG)
	}
}

func (p *process) signal(s syscall.Signal) {
	p.t.Helper()
	if p.ended {
		return
	}
	if err := syscall.Kill(p.pid, s); err != nil {
		p.t.Fatalf("%v to %q: %v", s, p.args, err)
	}
}

// kill ends it at once, wherever it is.
func (p *process) kill() {
	p.signal(syscall.SIGKILL)
	p.awaits(0)
}

// ends lets it go on to its end, and gives what it said and its code.
func (p *process) ends() (out, errOut string, code int) {
	p.t.Helper()
	p.awaits(0)
	return p.said()
}

func (p *process) said() (out, errOut string, code int) {
	p.t.Helper()
	text := func(name string) string {
		content, err := os.ReadFile(name)
		if err != nil {
			p.t.Fatal(err)
		}
		return string(content)
	}
	return text(p.out), text(p.err), p.code
}

// slice is how long it goes on between two halts: a small part of what one write to the disk
// takes, so that few steps go by unseen. Which are seen is a matter of chance, and what is
// asked of each holds for all. A test that needs some of them begins the command with
// beginsInSteps.
const slice = 100 * time.Microsecond

// stands is how long nothing may change until halts wakes a command twice. On macOS one that halts
// itself at the moment in which it is halted counts both, and one SIGCONT takes back only one: it
// would stand there for ever, and never have a turn again. A second one does nothing to a command
// that goes on. It isn't sent each time, as it could wake one that has just halted itself, unseen.
const stands = 100 * time.Millisecond

// halts has the command go on in slices. each is called while it is halted: once as it starts,
// and whenever anything in these folders is not as it was at the halt before, until it says that
// this is enough. It is never left halted where nobody could read a database of the service, or
// one in these folders: it goes on a little then, and each is asked again. On a slow disk one step
// takes long, and there are many: it hangs only where support.Hangs go by without any.
func (p *process) halts(folders []string, each func() (goOn bool)) {
	p.t.Helper()
	last, changed := "nothing yet", time.Now()
	for !p.ended {
		if time.Since(changed) > support.Hangs {
			p.t.Fatalf("for %v nothing changed, and %q has not ended; it holds %s", support.Hangs, p.args, last)
		}
		p.signal(syscall.SIGSTOP)
		p.awaits(syscall.WUNTRACED)
		is := seen(p.t, folders)
		if is != last {
			changed = time.Now()
		}
		if is != last || p.again {
			last, p.again = is, false
			if !each() && !p.midway(p.databasesIn(folders)...) {
				return // halted
			}
			last = seen(p.t, folders) // each may write too
		}
		p.signal(syscall.SIGCONT)
		if time.Since(changed) > stands {
			p.signal(syscall.SIGCONT)
		}
		time.Sleep(slice)
	}
}

// seen is what can be seen of some folders without reading a file.
func seen(t *testing.T, folders []string) string {
	t.Helper()
	var b strings.Builder
	for _, folder := range folders {
		if err := filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !strings.HasSuffix(path, "-shm") { // that is memory, and no step
				var info fs.FileInfo
				if info, err = d.Info(); err == nil && !d.IsDir() {
					fmt.Fprintln(&b, path, info.Size(), info.ModTime().UnixNano())
				} else if err == nil {
					fmt.Fprintln(&b, path)
				}
			}
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}
