package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// coverConf is a project whose lists are not this one's, so an answer that comes
// from anywhere but the project's own lines shows.
const coverConf = "sensitive=^main\\.go$|^internal/vault/|^internal/desk/till[a-z]*\\.go$\ntooling=^internal/ruler/|^Makefile$\n"

// coverProject is a small module with scripts/cover.sh and the workflow's tool in it.
func coverProject(t *testing.T, conf string, files map[string]string) string {
	t.Helper()
	here, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script, err := os.ReadFile("scripts/cover.sh")
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]string{
		"go.mod":                  "module shop.example/app\n\ngo 1.25\n",
		"main.go":                 "package main\n\nfunc main() {}\n",
		"internal/vault/vault.go": "package vault\n",
		"internal/desk/desk.go":   "package desk\n",
		"internal/desk/till.go":   "package desk\n",
		"internal/lamp/lamp.go":   "package lamp\n",
		"internal/ruler/ruler.go": "package ruler\n",
		"Makefile":                "cover:\n",
		".claude/workflow.conf":   conf,
		"scripts/cover.sh":        string(script),
	}
	for path, text := range files {
		all[path] = text
	}
	for path, text := range all {
		path = filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(here, ".claude/workflow"), filepath.Join(dir, ".claude/workflow")); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return dir
}

// cover runs the check in a project and returns what it said and whether it let the project pass.
func cover(t *testing.T, dir string, args ...string) (string, bool) {
	t.Helper()
	cmd := exec.Command(filepath.Join(dir, "scripts/cover.sh"), args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return string(out), err == nil
}

// measured is what `go test -cover` prints for one package.
func measured(dir string, percent string) string {
	return fmt.Sprintf("ok  \tshop.example/app%s\t0.012s\tcoverage: %s%% of statements\n", dir, percent)
}

// judged runs the check on a saved output.
func judged(t *testing.T, conf, saved string) (string, bool) {
	t.Helper()
	dir := coverProject(t, conf, nil)
	file := filepath.Join(dir, "saved.txt")
	if err := os.WriteFile(file, []byte(saved), 0o644); err != nil {
		t.Fatal(err)
	}
	return cover(t, dir, file)
}

// names says whether the check names a package as the one that is short.
func names(said, pkg string) bool {
	for line := range strings.Lines(said) {
		if f := strings.Fields(line); len(f) > 1 && f[0] == "under" && f[1] == pkg {
			return true
		}
	}
	return false
}

func TestAPackageIsHeldToItsMinimum(t *testing.T) { // T15-AC1
	t.Parallel()

	atTheLimit := map[string]string{"": "80.0", "/internal/vault": "90.0", "/internal/desk": "90.0", "/internal/lamp": "80.0"}
	tests := []struct {
		name, pkg, percent string
		short              string
	}{
		{name: "every package at its limit"},
		{name: "a sensitive package a tenth under 90", pkg: "/internal/vault", percent: "89.9", short: "internal/vault"},
		{name: "a package with one sensitive file a tenth under 90", pkg: "/internal/desk", percent: "89.9", short: "internal/desk"},
		{name: "another package a tenth under 80", pkg: "/internal/lamp", percent: "79.9", short: "internal/lamp"},
		{name: "main.go a tenth under 80", pkg: "", percent: "79.9", short: "."},
		{name: "a package at nothing", pkg: "/internal/lamp", percent: "0.0", short: "internal/lamp"},
		{name: "a package at 100", pkg: "/internal/vault", percent: "100.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var saved strings.Builder
			for _, pkg := range []string{"", "/internal/desk", "/internal/lamp", "/internal/vault"} {
				percent := atTheLimit[pkg]
				if tt.percent != "" && pkg == tt.pkg {
					percent = tt.percent
				}
				saved.WriteString(measured(pkg, percent))
			}
			said, passed := judged(t, coverConf, saved.String())
			if passed != (tt.short == "") {
				t.Errorf("T15-AC1 the check passed: %v, want %v\n%s", passed, tt.short == "", said)
			}
			for _, pkg := range []string{".", "internal/desk", "internal/lamp", "internal/vault"} {
				if got := names(said, pkg); got != (pkg == tt.short) {
					t.Errorf("T15-AC1 %s is named as short: %v, want %v\n%s", pkg, got, pkg == tt.short, said)
				}
			}
		})
	}
}

// The project has one list of what is sensitive and one of what never ships. The
// same numbers get another answer when a line there changes, and none without it.
func TestTheMinimumsFollowTheProjectsLists(t *testing.T) { // T15-AC1
	t.Parallel()

	saved := measured("/internal/lamp", "85.0") + measured("/internal/ruler", "12.0")
	tests := []struct {
		name, conf string
		short      []string
	}{
		{"neither sensitive nor short, and a tool", coverConf, nil},
		{"the package became sensitive", "sensitive=^internal/lamp/\ntooling=^internal/ruler/\n", []string{"internal/lamp"}},
		{"the tool ships now", "sensitive=^internal/vault/\ntooling=^Makefile$\n", []string{"internal/ruler"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			said, passed := judged(t, tt.conf, saved)
			if passed != (len(tt.short) == 0) {
				t.Errorf("T15-AC1 the check passed: %v, want short %q\n%s", passed, tt.short, said)
			}
			for _, pkg := range tt.short {
				if !names(said, pkg) {
					t.Errorf("T15-AC1 %s is not named as short\n%s", pkg, said)
				}
			}
		})
	}

	t.Run("there is no list", func(t *testing.T) {
		t.Parallel()
		if said, passed := judged(t, "tooling=^Makefile$\n", measured("/internal/vault", "99.0")); passed {
			t.Errorf("T15-AC1 nothing says what is sensitive, and the check passes\n%s", said)
		}
	})
}

// A saved output in which something is wrong is no proof, whatever its numbers say.
func TestAnOutputThatProvesNothingFailsTheCheck(t *testing.T) { // T15-AC1
	t.Parallel()

	good := measured("/internal/lamp", "95.0")
	for name, saved := range map[string]string{
		"it is empty":                    "",
		"it was made without -cover":     "ok  \tshop.example/app/internal/lamp\t0.012s\n",
		"a test failed":                  good + "--- FAIL: TestVault (0.00s)\nFAIL\ncoverage: 95.0% of statements\nFAIL\tshop.example/app/internal/vault\t0.012s\nFAIL\n",
		"a package did not build":        good + "FAIL\tshop.example/app/internal/vault [build failed]\nFAIL\n",
		"a package did not get to start": good + "FAIL\tshop.example/app/internal/vault [setup failed]\nFAIL\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if said, passed := judged(t, coverConf, saved); passed {
				t.Errorf("T15-AC1 the check passes though %s\n%s", name, said)
			}
		})
	}
}

// Go itself is run here, since the case is what it says of a package without tests.
func TestAPackageWithoutTestsCountsAsNothing(t *testing.T) { // T15-AC1
	t.Parallel()

	// shelf's tests run every line of vault. That proves nothing about vault, which
	// has no test of its own.
	files := map[string]string{
		"main.go":                      "package main\n\nfunc main() { open() }\n\nfunc open() {}\n",
		"main_test.go":                 "package main\n\nimport \"testing\"\n\nfunc TestMainOpens(t *testing.T) { main() }\n",
		"internal/vault/vault.go":      "package vault\n\nfunc Open() int { return 1 }\n",
		"internal/shelf/shelf.go":      "package shelf\n\nimport \"shop.example/app/internal/vault\"\n\nfunc Open() int { return vault.Open() }\n",
		"internal/shelf/shelf_test.go": "package shelf\n\nimport \"testing\"\n\nfunc TestOpen(t *testing.T) {\n\tif Open() != 1 {\n\t\tt.Fatal()\n\t}\n}\n",
	}
	dir := coverProject(t, coverConf, files)
	said, passed := cover(t, dir)
	if passed || !names(said, "internal/vault") {
		t.Errorf("T15-AC1 a package without a test passes or is not named\n%s", said)
	}
	if names(said, "internal/shelf") || names(said, ".") {
		t.Errorf("T15-AC1 a package with all its lines tested is named as short\n%s", said)
	}

	test := filepath.Join(dir, "internal/vault/vault_test.go")
	write := func(want int) {
		t.Helper()
		text := fmt.Sprintf("package vault\n\nimport \"testing\"\n\nfunc TestOpen(t *testing.T) {\n\tif Open() != %d {\n\t\tt.Fatal(\"the vault stays shut\")\n\t}\n}\n", want)
		if err := os.WriteFile(test, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(1)
	if said, passed := cover(t, dir); !passed {
		t.Errorf("T15-AC1 the package has its test now and the check still fails\n%s", said)
	}
	write(2)
	if said, passed := cover(t, dir); passed || !strings.Contains(said, "the vault stays shut") {
		t.Errorf("T15-AC1 a failing test passes the check, or it does not say which\n%s", said)
	}
}
