package ownprocess

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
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

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// startsSome makes TestStartsSome start programs and wait for its own end.
const startsSome = "OWNPROCESS_TEST_STARTS"

// What it starts, in this order.
const (
	isOver   = "one that is said to be over"
	goesOn   = "one that goes on"
	isHalted = "one that is halted"
	itself   = "a test in a process of its own"
	below    = "one that this test started"
)

func TestStartsSome(t *testing.T) {
	if os.Getenv(startsSome) == "" {
		return
	}
	starts := func() (pid int, over func()) {
		cmd := exec.Command("sleep", "600")
		over, err := Start(cmd)
		if err != nil {
			t.Fatal(err)
		}
		return cmd.Process.Pid, over
	}
	// The process of its own says nothing to whoever started this one, so it writes there too.
	tells := func(what string, pid int) {
		f, err := os.OpenFile(os.Getenv(startsSome), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := fmt.Fprintln(f, pid, what); err != nil {
			t.Fatal(err)
		}
	}
	if os.Getenv(alone) == "" {
		pid, over := starts()
		over()
		tells(isOver, pid)
		pid, _ = starts()
		tells(goesOn, pid)
		pid, _ = starts()
		if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
			t.Fatal(err)
		}
		tells(isHalted, pid)
	}
	if Is(t) {
		pid, _ := starts()
		tells(below, pid)
		tells(itself, os.Getpid())
		time.Sleep(support.Hangs)
	}
}

// goesOnStill says whether a program has not ended. One that nobody waits for has.
func goesOnStill(pid int) bool {
	is, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	return err == nil && !strings.HasPrefix(strings.TrimSpace(string(is)), "Z")
}

// TestWhatWasStartedEndsWithWhoeverStartedIt, however that one ends: no t.Cleanup runs then. Only
// what was over before is left alone, whose number may be another's.
func TestWhatWasStartedEndsWithWhoeverStartedIt(t *testing.T) { // T15-AC2
	t.Parallel()
	for how, signal := range map[string]syscall.Signal{"killed": syscall.SIGKILL, "out of its time": syscall.SIGQUIT, "interrupted": syscall.SIGINT} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			said := filepath.Join(t.TempDir(), "said")
			starter := exec.Command(os.Args[0], "-test.run=^TestStartsSome$")
			starter.Env = append(os.Environ(), startsSome+"="+said, alone+"=")
			over, err := Start(starter)
			if err != nil {
				t.Fatal(err)
			}
			pids := map[string]int{}
			err = support.Until("five programs to have begun", func() (bool, string, error) {
				text, err := os.ReadFile(said)
				if err != nil {
					return false, err.Error(), nil
				}
				for line := range strings.Lines(string(text)) {
					number, what, _ := strings.Cut(line, " ")
					if whole, is := strings.CutSuffix(what, "\n"); is {
						if pids[whole], err = strconv.Atoi(number); err != nil {
							return false, "", err
						}
					}
				}
				return len(pids) == 5, fmt.Sprint(pids), nil
			})
			for what, pid := range pids {
				t.Cleanup(func() { // where it is there still
					if goesOnStill(pid) {
						t.Logf("%s is ended by the test", what)
						_ = syscall.Kill(pid, syscall.SIGKILL)
					}
				})
			}
			for what, pid := range pids {
				if err == nil && !goesOnStill(pid) {
					t.Errorf("%s has ended before, so this tests nothing", what)
				}
			}
			_ = starter.Process.Signal(signal)
			_ = starter.Wait()
			over()
			if err != nil {
				t.Fatal(err)
			}
			if err := support.Until("what was started to end", func() (bool, string, error) {
				var left []string
				for what, pid := range pids {
					if what != isOver && goesOnStill(pid) {
						left = append(left, what)
					}
				}
				return len(left) == 0, fmt.Sprintf("%q", left), nil
			}); err != nil {
				t.Error(err)
			}
			if !goesOnStill(pids[isOver]) {
				t.Error("what was said to be over is ended all the same: its number may be another's by then")
			}
		})
	}
}

// startersIn are the functions of a file that start a program and wait for nothing, without
// having it end with the tests.
func startersIn(f *ast.File) (out []string) {
	if !astcheck.ImportedAs(f, "os/exec")["exec"] && !astcheck.ImportedAs(f, "os")["os"] {
		return nil
	}
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		starts, ends := false, false
		ast.Inspect(fn, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			of, _ := sel.X.(*ast.Ident)
			field, _ := sel.X.(*ast.SelectorExpr)
			cmd := of != nil && of.Name == "cmd" || field != nil && field.Sel.Name == "cmd"
			starts = starts || sel.Sel.Name == "Start" && cmd || sel.Sel.Name == "StartProcess"
			ends = ends || sel.Sel.Name == "EndsWithUs"
			return true
		})
		if starts && !ends {
			out = append(out, fn.Name.Name)
		}
	}
	return out
}

// TestNoTestStartsAProgramThatStays: whoever starts one does it by Start or EndsWithUs.
func TestNoTestStartsAProgramThatStays(t *testing.T) { // T15-AC2
	t.Parallel()
	astcheck.Detector{
		Name:  "a program that stays when the tests are killed",
		Match: func(f *ast.File) bool { return len(startersIn(f)) > 0 },
		Positive: map[string]string{
			"a command": `package p; import "os/exec"; func f() { cmd := exec.Command("x"); cmd.Start() }`,
			"in a part": `package p; import "os/exec"; func (p *t) f() { p.cmd.Start() }`,
			"a process": `package p; import "os"; func f() { os.StartProcess("x", nil, nil) }`,
		},
		Negative: map[string]string{
			"it ends with us":  `package p; import "os"; func f() { os.StartProcess("x", nil, nil); ownprocess.EndsWithUs(1) }`,
			"it is waited for": `package p; import "os/exec"; func f() { exec.Command("x").Run() }`,
			"a sender":         `package p; import "os"; func f() { w.Start(); os.Exit(1) }`,
		},
	}.Verify(t)
	root, read := filepath.Join("..", ".."), 0
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (strings.HasPrefix(d.Name(), ".") || slices.Contains([]string{"node_modules", "testdata", "planning", "work"}, d.Name())) {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		read++
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		for _, in := range startersIn(f) {
			if path != filepath.Join(root, "internal", "ownprocess", "with_us.go") {
				t.Errorf("%s in %s starts a program that goes on when the tests are killed: use ownprocess.Start", in, path)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if read < 300 {
		t.Errorf("only %d files were read", read)
	}
}
