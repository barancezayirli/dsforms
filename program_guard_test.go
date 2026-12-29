package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// openToThisComputer is the overlay for a program whose hosted service calls this computer as it calls any
// public address: the world of a test stands here. All else that its guard keeps out it keeps out, and
// nothing in the file itself is changed. That the service calls nobody here is
// TestTheServiceThatIsStartedSendsNothingInside.
func openToThisComputer(t *testing.T) string {
	t.Helper()
	guard, err := filepath.Abs("internal/reach/guard.go")
	if err != nil {
		t.Fatal(err)
	}
	text := contentOf(t, guard)
	for was, is := range map[string]string{
		`"127.0.0.0/8", `:             ``,
		`g.Here = net.InterfaceAddrs`: `g.Here = func() ([]net.Addr, error) { return nil, nil }`,
	} {
		if strings.Count(text, was) != 1 {
			t.Fatalf("%s has %q %d times, want once: the test's own guard can't be made", guard, was, strings.Count(text, was))
		}
		text = strings.Replace(text, was, is, 1)
	}
	dir := t.TempDir()
	open, path := filepath.Join(dir, "guard.go"), filepath.Join(dir, "overlay.json")
	list, err := json.Marshal(map[string]any{"Replace": map[string]string{guard: open}})
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string][]byte{open: []byte(text), path: list} {
		if err := os.WriteFile(name, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}
