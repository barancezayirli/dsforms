package ownprocess

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// ran is the file in which each process writes what it ran.
const ran = "OWNPROCESS_TEST_RAN"

// TestEachIsRunOnceInAProcessOfItsOwn, whatever is in its name, and without those whose
// names begin or end alike.
func TestEachIsRunOnceInAProcessOfItsOwn(t *testing.T) { // T15-AC2
	file := os.Getenv(ran)
	if file == "" {
		file = filepath.Join(t.TempDir(), "ran")
		t.Setenv(ran, file)
	}
	names := []string{"a file", "into a file", "a file that shrinks", "a (b) [c] a+ $x", "one/two"}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			if !Is(t) {
				return
			}
			f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if _, err := fmt.Fprintf(f, "%d %s\n", os.Getpid(), name); err != nil {
				t.Fatal(err)
			}
		})
	}
	if os.Getenv(alone) != "" {
		return
	}
	content, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	processes := map[string]bool{strconv.Itoa(os.Getpid()): true}
	for line := range strings.Lines(string(content)) {
		process, name, _ := strings.Cut(strings.TrimSpace(line), " ")
		if processes[process] {
			t.Errorf("%q ran in a process that is not its own", name)
		}
		processes[process] = true
		got = append(got, name)
	}
	if !slices.Equal(got, names) {
		t.Errorf("these ran: %q, want %q", got, names)
	}
}

// noted is a test that only notes that it failed.
type noted struct {
	*testing.T
	name, said string
}

func (n *noted) Name() string                 { return n.name }
func (n *noted) Errorf(form string, a ...any) { n.said += fmt.Sprintf(form, a...) }

// TestEnds ends in the way that ends says, in the process that the next test starts.
func TestEnds(t *testing.T) {
	switch os.Getenv(alone) {
	case "TestEnds/failed":
		t.Run("failed", func(t *testing.T) { t.Fatal("the reason") })
	case "TestEnds/skipped":
		t.Run("skipped", func(t *testing.T) { t.Skip("the reason") })
	case "TestEnds/stopped":
		t.Run("stopped", func(*testing.T) { fmt.Println("the reason"); os.Exit(3) })
	case "TestEnds/passed":
		t.Run("passed", func(*testing.T) {})
	}
}

// TestWhatDoesNotPassThereFailsHere: a test that was never run is the one that would
// go unseen.
func TestWhatDoesNotPassThereFailsHere(t *testing.T) { // T15-AC2
	t.Parallel()
	for name, says := range map[string]string{
		"failed": "the reason", "stopped": "the reason", "skipped": "the reason", "not there": "<nil>", "passed": "",
	} {
		n := &noted{T: t, name: "TestEnds/" + name}
		if Is(n) {
			t.Errorf("%s: this is taken for a process of its own", name)
		}
		if (n.said == "") != (says == "") || !strings.Contains(n.said, says) {
			t.Errorf("%s: it says %q, want %q in it", name, n.said, says)
		}
	}
}

// It is given back whatever happens, and has what was said meanwhile and no more.
func TestTheLogIsReadAndGivenBack(t *testing.T) { // T15-AC2
	var outside bytes.Buffer
	before := log.Writer()
	defer log.SetOutput(before)
	log.SetOutput(&outside)
	said := Logged(func() { log.Print("zz-inside") })
	log.Print("zz-after")
	func() {
		defer func() { _ = recover() }()
		Logged(func() { panic("zz-broken") })
	}()
	log.Print("zz-last")
	if !strings.Contains(said, "zz-inside") || strings.Contains(said, "zz-after") {
		t.Errorf("T15-AC2 it read %q, want zz-inside alone", said)
	}
	if got := outside.String(); strings.Contains(got, "zz-inside") || !strings.Contains(got, "zz-after") || !strings.Contains(got, "zz-last") {
		t.Errorf("T15-AC2 the log itself has %q, want what was said before and after", got)
	}
}

// The log is read while the program still writes to it, and given back when the
// test ends.
func TestTheLogIsReadUntilTheTestEnds(t *testing.T) { // T15-AC2
	outside := LogOf(t)
	var inside *Said
	t.Run("a test that reads it", func(t *testing.T) {
		inside = LogOf(t)
		log.Print("zz-first")
		inside.Reset()
		done := make(chan struct{})
		go func() { defer close(done); log.Print("zz-inside") }()
		_ = inside.String()
		<-done
	})
	log.Print("zz-after")
	if got := inside.String(); !strings.Contains(got, "zz-inside") || strings.Contains(got, "zz-first") || strings.Contains(got, "zz-after") {
		t.Errorf("T15-AC2 it read %q, want zz-inside alone", got)
	}
	if got := outside.String(); !strings.Contains(got, "zz-after") || strings.Contains(got, "zz-inside") {
		t.Errorf("T15-AC2 the log itself has %q, want what was said after the test alone", got)
	}
}
