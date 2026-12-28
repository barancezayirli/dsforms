package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A program whose clock a test moves on: the whole of it, as main starts it, with its own work by
// the hour and the day. It is built with testdata/heldclock in the place of the clock, in every
// file of the program that reads it, and nothing in the files themselves is changed.

// readsTheClock is what a program does with time that a test moves on. What waits for a moment
// alone, for a database say (time.Sleep, time.NewTimer, time.AfterFunc), stays with the real one.
var readsTheClock = regexp.MustCompile(`\btime\.(Now|Since|Until|After|NewTicker)\b`)

// clockedFiles is the overlay for go build.
func clockedFiles(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("go", "list", "-deps", "-f", `{{if .Module}}{{if .Module.Main}}{{$d := .Dir}}{{range .GoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}{{end}}{{end}}`, ".").Output()
	if err != nil {
		t.Fatalf("the files of the program: %v", err)
	}
	clock, err := filepath.Abs("testdata/heldclock/clock.go")
	if err != nil {
		t.Fatal(err)
	}
	here, dir := filepath.Dir(filepath.Dir(filepath.Dir(clock))), t.TempDir()
	instead := map[string]string{filepath.Join(here, "internal/heldclock/clock.go"): clock}
	for _, path := range strings.Fields(string(out)) {
		text := contentOf(t, path)
		if !readsTheClock.MatchString(text) {
			continue
		}
		text = readsTheClock.ReplaceAllString(text, "heldclock.$1")
		text = strings.Replace(text, "\nimport ", "\nimport \"github.com/barancezayirli/formward/internal/heldclock\"\nimport ", 1)
		text += "\nvar _, _ = time.Now, heldclock.Now\n" // or one of the two may be unused
		instead[path] = filepath.Join(dir, strings.ReplaceAll(strings.TrimPrefix(path, here+"/"), "/", "_"))
		if err := os.WriteFile(instead[path], []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, reads := range []string{"main.go", "internal/underway/underway.go", "internal/broadcaster/broadcaster.go"} {
		if instead[filepath.Join(here, reads)] == "" {
			t.Fatalf("%s reads no clock any more, and with it the program may have one that the test doesn't move", reads)
		}
	}
	list, err := json.Marshal(map[string]any{"Replace": instead})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(path, list, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// heldClock is the clock of one program.
type heldClock struct {
	path string
	at   time.Time
}

// clockAt is a clock that a program starts with, and the setting that gives it to it.
func clockAt(t *testing.T, at time.Time) (c *heldClock, setting string) {
	t.Helper()
	c = &heldClock{path: filepath.Join(t.TempDir(), "clock")}
	c.write(t, at)
	return c, "FORMWARD_TEST_CLOCK=" + c.path
}

func (c *heldClock) write(t *testing.T, at time.Time) (by string) {
	t.Helper()
	c.at, by = at, time.Until(at).Round(0).String()
	if err := os.WriteFile(c.path+".new", []byte(by), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(c.path+".new", c.path); err != nil { // never read half written
		t.Fatal(err)
	}
	return by
}

// passes moves it on, and is back once the program has begun all that was due by then.
func (c *heldClock) passes(t *testing.T, by time.Duration) {
	t.Helper()
	want := c.write(t, c.at.Add(by))
	if err := support.Until("the program to be at "+c.at.Format(time.DateTime), func() (bool, string, error) {
		done, err := os.ReadFile(c.path + ".done")
		return string(done) == want, "it is on by " + string(done), err
	}); err != nil {
		t.Fatal(err)
	}
}
