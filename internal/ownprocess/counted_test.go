package ownprocess

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// TestEachProcessCountsInAFolderOfItsOwn: go test -cover names what a process writes by its
// build and by the time, so two that share a folder now and then take one name.
func TestEachProcessCountsInAFolderOfItsOwn(t *testing.T) { // T15-AC2
	t.Parallel()
	beside := t.TempDir()
	into := filepath.Join(beside, "counts")
	if err := os.Mkdir(into, 0o755); err != nil {
		t.Fatal(err)
	}
	const many = 20
	var all sync.WaitGroup
	for n := range many {
		all.Go(func() {
			if err := Counted(into, func(own string) {
				if found, err := os.ReadDir(own); own == into || err != nil || len(found) > 0 {
					t.Errorf("a process gets the folder %s, with %d in it, %v", own, len(found), err)
				}
				// The first is every one's, the second its own.
				for name, text := range map[string]string{"covmeta.build": "the build", fmt.Sprint("covcounters.build.", n): fmt.Sprint(n)} {
					if err := os.WriteFile(filepath.Join(own, name), []byte(text), 0o600); err != nil {
						t.Error(err)
					}
				}
			}); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	want := map[string]string{"covmeta.build": "the build"}
	for n := range many {
		want[fmt.Sprint("covcounters.build.", n)] = fmt.Sprint(n)
	}
	for name, text := range want {
		if got, err := os.ReadFile(filepath.Join(into, name)); err != nil || string(got) != text {
			t.Errorf("what is counted has %q as %s, %v; want %q", got, name, err, text)
		}
	}
	for folder, n := range map[string]int{into: len(want), beside: 1} {
		if left, err := os.ReadDir(folder); err != nil || len(left) != n {
			t.Errorf("in %s are %v, %v; want %d", folder, left, err, n)
		}
	}
	if err := Counted("", func(own string) {
		if own != "" {
			t.Errorf("where nothing is counted a process gets the folder %q", own)
		}
	}); err != nil {
		t.Error(err)
	}
	if err := Counted(filepath.Join(beside, "never", "there"), func(string) { t.Error("without a folder it is run") }); err == nil {
		t.Error("a folder that can't be made is no error")
	}
}

// TestWhatAProcessOfItsOwnRunsIsCounted runs Go itself: a dozen tests begin at the same moment
// as processes of their own, and each is alone in running one line.
func TestWhatAProcessOfItsOwnRunsIsCounted(t *testing.T) { // T15-AC2
	t.Parallel()
	const many = 12
	lit := "package lamp\n\nfunc Lit(n int) int {\n\tswitch n {\n"
	for n := range many {
		lit += fmt.Sprintf("\tcase %d:\n\t\treturn %d\n", n, n)
	}
	got := covers(t, lit+"\t}\n\tpanic(n)\n}\n", `package lamp

import (
	"fmt"
	"testing"

	"lamps.example/app/ownprocess"
)

func TestLit(t *testing.T) {
	for n := range `+fmt.Sprint(many)+` {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			t.Parallel()
			if ownprocess.Is(t) && Lit(n) != n {
				t.Fatal()
			}
		})
	}
}
`, "-parallel", fmt.Sprint(many))
	// Each line but the one that panics.
	if want := fmt.Sprintf("coverage: %.1f%% of statements", 100*float64(many+1)/float64(many+2)); !strings.Contains(got, want) {
		t.Errorf("it says %q, want %q", got, want)
	}
}

// TestAProcessWhoseDiskWasFullIsCounted: what is counted is written after the test, and grows with the packages that are.
func TestAProcessWhoseDiskWasFullIsCounted(t *testing.T) { // T58
	t.Parallel()
	got := covers(t, "package lamp\n\nfunc Lit() bool { return true }\n", `package lamp

import (
	"os"
	"path/filepath"
	"testing"

	"lamps.example/app/ownprocess"
)

func TestLit(t *testing.T) {
	if !ownprocess.Is(t) {
		return
	}
	ownprocess.FilesUpTo(t, 1)
	if err := os.WriteFile(filepath.Join(t.TempDir(), "two"), []byte("22"), 0o600); err == nil || !Lit() {
		t.Error("the disk is not full")
	}
}
`)
	if want := "coverage: 100.0% of statements"; !strings.Contains(got, want) {
		t.Errorf("it says %q, want %q", got, want)
	}
}

// covers is what go test -cover says of a package lamp with this code and this test, in a module that has this package too.
func covers(t *testing.T, code, test string, flags ...string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{"go.mod": "module lamps.example/app\n\ngo 1.25\n", "lamp/lamp.go": code, "lamp/lamp_test.go": test}
	for _, name := range []string{"ownprocess.go", "counted.go", "full.go", "with_us.go"} {
		content, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		files["ownprocess/"+name] = string(content)
	}
	for path, text := range files {
		path = filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", append(append([]string{"test", "-cover", "-count=1"}, flags...), "./lamp")...)
	cmd.Dir = dir
	// Of what this test was started with, nothing is for that one.
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off", alone+"=", "GOCOVERDIR=")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return regexp.MustCompile(`coverage: .*statements`).FindString(string(out))
}
