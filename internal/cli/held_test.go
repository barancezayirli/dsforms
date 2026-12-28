package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A command in a process of its own that stays at one named point until the test lets it go on.
// It holds there by itself, so the point can't go by between two looks, as it can where a test
// halts a command from outside (stepped_test.go).

// point is the first moment of a command (seams_test.go) at which there is a file, in a database.
// Both are patterns of paths.
type point struct {
	there string
	in    string // "" is any database
}

const (
	holdsThere = "CLI_TEST_HOLDS_THERE"
	holdsIn    = "CLI_TEST_HOLDS_IN"
	saysHere   = "CLI_TEST_SAYS_HERE" // the folder in which it says how far it is
	arrived    = "arrived"
	goOn       = "go-on"
	waits      = "waits"

	haltsItself = "CLI_TEST_HALTS_ITSELF"
)

// beginsInSteps is begins for a command that halts itself too, as it opens a database and as it
// commits: a busy computer can have it come to its end between two looks from outside, and each
// of those moments is waited for. halts lets it go on.
func beginsInSteps(t *testing.T, args ...string) *process {
	t.Helper()
	return beginsWith(t, []string{haltsItself + "=1"}, args...)
}

// beginsTo is begins for a command that holds at a point, and says when it waits for somebody.
func beginsTo(t *testing.T, at point, args ...string) *process {
	t.Helper()
	here := t.TempDir()
	p := beginsWith(t, []string{holdsThere + "=" + at.there, holdsIn + "=" + at.in, saysHere + "=" + here}, args...)
	p.here = here
	return p
}

// beginsTelling is begins for a command that says when it waits for somebody.
func beginsTelling(t *testing.T, args ...string) *process {
	t.Helper()
	return beginsTo(t, point{}, args...)
}

func (p *process) says(what string) bool {
	p.t.Helper()
	_, err := os.Stat(filepath.Join(p.here, what))
	return err == nil
}

// arrives waits until it holds at its point, and fails the test when it ends before.
func (p *process) arrives() {
	p.t.Helper()
	p.until("to come to its point", func() bool { return p.says(arrived) })
	if p.ended {
		out, errOut, code := p.said()
		p.t.Fatalf("%q ended with %d before it came to its point: %q and %q", p.args, code, out, errOut)
	}
}

// waitsOrEnds waits until it waits for somebody, holds at its point, or has ended.
func (p *process) waitsOrEnds() {
	p.t.Helper()
	p.until("to wait for somebody, or to end", func() bool { return p.says(waits) || p.says(arrived) })
}

func (p *process) until(what string, holds func() bool) {
	p.t.Helper()
	if err := support.Until(fmt.Sprintf("%q %s", p.args, what), func() (bool, string, error) {
		p.awaits(syscall.WNOHANG)
		return p.ended || holds(), "it goes on", nil
	}); err != nil {
		p.t.Fatal(err)
	}
}

// goesOn lets it go on from its point, also one that has not come there yet.
func (p *process) goesOn() {
	p.t.Helper()
	if err := os.WriteFile(filepath.Join(p.here, goOn), nil, 0o600); err != nil {
		p.t.Fatal(err)
	}
}

// holdsAsTold is the command's side of it.
func holdsAsTold() {
	if os.Getenv(haltsItself) != "" {
		halt := func() {
			if err := syscall.Kill(os.Getpid(), syscall.SIGSTOP); err != nil {
				panic(err)
			}
		}
		watching.Lock()
		defer watching.Unlock()
		watching.moments = moments{
			open:   func(string) error { halt(); return nil },
			commit: func(string) bool { halt(); return false },
		}
		return
	}
	here := os.Getenv(saysHere)
	if here == "" {
		return
	}
	go saysWhenItWaits(filepath.Join(here, waits))
	at := point{os.Getenv(holdsThere), os.Getenv(holdsIn)}
	if at.there == "" {
		return
	}
	var once sync.Once
	met := func(pattern, path string) bool {
		is, err := filepath.Match(pattern, path)
		if err != nil {
			panic(err)
		}
		return is
	}
	look := func(path string) {
		if at.in != "" && !met(at.in, path) {
			return
		}
		if there, err := filepath.Glob(at.there); err != nil {
			panic(err)
		} else if len(there) == 0 {
			return
		}
		once.Do(func() { // whoever else comes to it meanwhile holds too
			if err := os.WriteFile(filepath.Join(here, arrived), nil, 0o600); err != nil {
				panic(err)
			}
			if err := support.Until("the test to let it go on", func() (bool, string, error) {
				_, err := os.Stat(filepath.Join(here, goOn))
				return err == nil, "it does not", nil
			}); err != nil {
				panic(err)
			}
		})
	}
	watching.Lock()
	defer watching.Unlock()
	watching.moments = moments{
		open:   func(path string) error { look(path); return nil },
		row:    func(path, _ string) { look(path) },
		commit: func(path string) bool { look(path); return false },
	}
}

// saysWhenItWaits keeps a file there while the command waits for another program: for the lock of
// the service, or for a turn that SQLite gives. Go says in which call each goroutine is.
func saysWhenItWaits(file string) {
	all, said := make([]byte, 1<<20), false
	for ; ; time.Sleep(5 * time.Millisecond) {
		stacks := string(all[:runtime.Stack(all, true)])
		is := strings.Contains(stacks, "syscall.Flock(") || strings.Contains(stacks, "BusyCallback(")
		if is == said {
			continue
		}
		var err error
		if said = is; is {
			err = os.WriteFile(file, nil, 0o600)
		} else {
			err = os.Remove(file)
		}
		if err != nil {
			return // the test is over, and its folder gone
		}
	}
}
