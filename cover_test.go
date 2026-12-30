package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// coverConf is a project whose lists are not this one's, so an answer that comes
// from anywhere but the project's own lines shows.
const coverConf = "sensitive=^main\\.go$|^internal/vault/|^internal/desk/till[a-z]*\\.go$\ntooling=^internal/ruler/|^Makefile$\n"

// coverProject is a small module with the scripts that run tests and judge a coverage, and the workflow's tool in it.
func coverProject(t *testing.T, conf string, files map[string]string) string {
	t.Helper()
	here, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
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
	}
	for _, script := range []string{"scripts/cover.sh", "scripts/go-test.sh", "scripts/go-part.sh", "scripts/test-log.sh"} {
		text, err := os.ReadFile(script)
		if err != nil {
			t.Fatal(err)
		}
		all[script] = string(text)
	}
	for path, text := range files {
		all[path] = text
	}
	for path, text := range all {
		change(t, dir, path, text)
	}
	if err := os.Symlink(filepath.Join(here, ".claude/workflow"), filepath.Join(dir, ".claude/workflow")); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return dir
}

// change writes a file of a project, or writes it anew. It may be run, as a script is.
func change(t *testing.T, dir, path, text string) {
	t.Helper()
	path = filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

// cover runs the check in a project and returns what it said and whether it let the project pass.
func cover(t *testing.T, dir string, args ...string) (string, bool) {
	t.Helper()
	return script(t, dir, "scripts/cover.sh", args...)
}

func script(t *testing.T, dir, path string, args ...string) (string, bool) {
	t.Helper()
	cmd := exec.Command(filepath.Join(dir, path), args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "RUNNER_TEMP="+filepath.Join(dir, "work/runner")) // GitHub's own folder, for go-part.sh
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return string(out), err == nil
}

// measured is what `go tool covdata percent` prints for one package.
func measured(dir string, percent string) string {
	return fmt.Sprintf("\tshop.example/app%s\t\tcoverage: %s%% of statements\n", dir, percent)
}

// ownTests is what `go test -cover` prints for one package.
func ownTests(dir string, percent string) string {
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

	saved := measured("", "95.0") + measured("/internal/desk", "95.0") + measured("/internal/vault", "95.0") +
		measured("/internal/lamp", "85.0") + measured("/internal/ruler", "12.0")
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
		if said, passed := judged(t, "tooling=^Makefile$\n", saved+measured("/internal/ruler", "99.0")); passed {
			t.Errorf("T15-AC1 nothing says what is sensitive, and the check passes\n%s", said)
		}
	})
}

// A saved output in which something is wrong is no proof, whatever its numbers say.
func TestAnOutputThatProvesNothingFailsTheCheck(t *testing.T) { // T15-AC1
	t.Parallel()

	good := measured("", "95.0") + measured("/internal/desk", "95.0") + measured("/internal/lamp", "95.0") + measured("/internal/vault", "95.0")
	if said, passed := judged(t, coverConf, good); !passed {
		t.Fatalf("T15-AC1 nothing is wrong with it and it fails\n%s", said)
	}
	for name, saved := range map[string]string{
		"it is empty":                    "",
		"it was made without -cover":     regexp.MustCompile(`(?m)^\t(.*)\t\tcoverage: .*`).ReplaceAllString(good, "ok  \t$1\t0.012s"),
		"each figure is of all of them":  strings.ReplaceAll(good, " of statements", " of statements in shop.example/app, shop.example/app/internal/desk, shop.example/app/internal/lamp, shop.example/app/internal/vault"),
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

// A saved output speaks only for the packages it has a figure of. One that is not
// there, or was not measured, is named and fails the check, whatever its neighbours have.
func TestAPackageTheSavedOutputHasNoFigureOfFailsTheCheck(t *testing.T) { // T15-AC1, C2
	t.Parallel()

	// deep and lamps have most of a neighbour's name.
	dir := coverProject(t, coverConf, map[string]string{"internal/vault/deep/deep.go": "package deep\n", "internal/lamps/lamps.go": "package lamps\n"})
	pkgs := []string{"", "/internal/desk", "/internal/lamp", "/internal/lamps", "/internal/vault", "/internal/vault/deep"}
	mentions := func(said, pkg string) bool {
		for line := range strings.Lines(said) {
			if f := strings.Fields(line); len(f) > 1 && f[0] != "ok" && slices.ContainsFunc(f, func(word string) bool {
				word = strings.Trim(word, ":,")
				return word == pkg || word == strings.TrimSuffix("shop.example/app/"+pkg, "/.")
			}) {
				return true
			}
		}
		return false
	}
	cases := map[string]string{
		"it is not there":           "",
		"it has no test files":      "?   \tshop.example/app%s\t[no test files]\n",
		"it was not measured":       "ok  \tshop.example/app%s\t0.012s\n",
		"it was not measured again": "ok  \tshop.example/app%s\t(cached)\n",
	}
	n := 0
	for name, line := range cases {
		for _, left := range pkgs {
			var saved strings.Builder
			for _, pkg := range pkgs {
				if pkg != left {
					saved.WriteString(measured(pkg, "95.0"))
				} else if line != "" {
					fmt.Fprintf(&saved, line, pkg)
				}
			}
			n++
			file := filepath.Join(dir, fmt.Sprintf("saved%d.txt", n))
			if err := os.WriteFile(file, []byte(saved.String()), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Run(name+" "+left, func(t *testing.T) {
				t.Parallel()
				said, passed := cover(t, dir, file)
				if passed {
					t.Errorf("T15-AC1 the check passes\n%s", said)
				}
				for _, pkg := range pkgs {
					shown := strings.TrimPrefix(pkg, "/")
					if shown == "" {
						shown = "."
					}
					if got := mentions(said, shown); got != (pkg == left) {
						t.Errorf("T15-AC1 %s is named: %v, want %v\n%s", shown, got, pkg == left, said)
					}
				}
			})
		}
	}
}

// A package that is tested and has not one statement has nothing to be measured. covdata says its name alone, with no
// end of the line, so that the next package stands behind it.
func TestAPackageWithoutAStatementIsNotShort(t *testing.T) { // T15-AC1, C2
	t.Parallel()
	const lamp, vault = "\tshop.example/app/internal/lamp\t\t", "\tshop.example/app/internal/vault\t\t"
	before := measured("", "95.0") + measured("/internal/desk", "95.0")
	for _, tt := range []struct{ name, saved, short string }{
		{"by go test", before + "ok  \tshop.example/app/internal/lamp\t0.012s\tcoverage: [no statements]\n" + measured("/internal/vault", "95.0"), ""},
		{"by covdata", before + lamp + measured("/internal/vault", "95.0"), ""},
		{"by covdata, the last one", before + measured("/internal/vault", "95.0") + lamp, ""},
		{"by covdata, before one that is short", before + lamp + measured("/internal/vault", "89.9"), "internal/vault"},
		{"and one that has some, cut off after its name", before + lamp + vault, "internal/vault"},
		{"and one that has some, cut off in the blanks", before + lamp + strings.TrimRight(vault, "\t"), "internal/vault"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := coverProject(t, coverConf, map[string]string{"internal/vault/vault.go": aVault, "saved.txt": tt.saved})
			said, passed := cover(t, dir, "saved.txt")
			if passed != (tt.short == "") || names(said, "internal/vault") != (tt.short != "") || names(said, "internal/lamp") {
				t.Errorf("T15-AC1 it passes %v, want %q alone as short\n%s", passed, tt.short, said)
			}
		})
	}
}

// Packages of a few lines, of which Go itself says what ran.
const (
	aLit    = "package %s\n\nfunc Lit() bool { return true }\n"
	itsLit  = "package %s\n\nimport \"testing\"\n\nfunc TestLit(t *testing.T) {\n\tif Lit() != %v {\n\t\tt.Fatal(\"it stays dark\")\n\t}\n}\n"
	aVault  = "package vault\n\nfunc Open(day bool) int {\n\tif day {\n\t\treturn 1\n\t}\n\treturn 2\n}\n"
	aShelf  = "package %s\n\nimport \"shop.example/app/internal/vault\"\n\nfunc Open() int { return vault.Open(%v) }\n"
	itOpens = "package %s\n\nimport \"testing\"\n\nfunc %s(t *testing.T) {\n\tif Open() != %d {\n\t\tt.Fatal(\"the vault stays shut\")\n\t}\n}\n"
)

// aWholeProject has a vault whose own test runs no line of it, and two other packages that run a part of it each.
func aWholeProject(t *testing.T) string {
	t.Helper()
	return coverProject(t, coverConf, map[string]string{
		"main.go":                      "package main\n\nfunc main() { open() }\n\nfunc open() {}\n",
		"main_test.go":                 "package main\n\nimport \"testing\"\n\nfunc TestMainOpens(t *testing.T) { main() }\n",
		"internal/lamp/lamp.go":        fmt.Sprintf(aLit, "lamp"),
		"internal/lamp/lamp_test.go":   fmt.Sprintf(itsLit, "lamp", true),
		"internal/vault/vault.go":      aVault,
		"internal/vault/vault_test.go": "package vault\n\nimport \"testing\"\n\nfunc TestNothing(*testing.T) {}\n",
		"internal/desk/desk.go":        fmt.Sprintf(aShelf, "desk", true),
		"internal/desk/desk_test.go":   fmt.Sprintf(itOpens, "desk", "TestDesk", 1),
		"internal/shelf/shelf.go":      fmt.Sprintf(aShelf, "shelf", false),
		"internal/shelf/shelf_test.go": fmt.Sprintf(itOpens, "shelf", "TestShelf", 2),
		"internal/ruler/ruler.go":      fmt.Sprintf(aLit, "ruler"), // tooling, which no test runs
	})
}

// TestALineCountsWhicheverPackagesTestRunsIt: Go itself is run here, by both scripts that run every package, since the
// case is what it counts.
func TestALineCountsWhicheverPackagesTestRunsIt(t *testing.T) { // T58, T15-AC1
	t.Parallel()
	for name, all := range map[string][]string{"cover.sh": {"scripts/cover.sh"}, "go-test.sh": {"scripts/go-test.sh", "./..."}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := aWholeProject(t)
			run := func() (string, bool) { t.Helper(); return script(t, dir, all[0], all[1:]...) }
			if said, passed := run(); !passed || !regexp.MustCompile(`(?m)^ok +internal/vault +100\.0%$`).MatchString(said) {
				t.Errorf("T58 two others run all of the vault between them, and it passes %v\n%s", passed, said)
			}

			// What ran before is not there any more, and what no test runs is short.
			change(t, dir, "internal/shelf/shelf_test.go", "package shelf\n")
			change(t, dir, "internal/bare/bare.go", fmt.Sprintf(aLit, "bare"))
			said, passed := run()
			if passed {
				t.Errorf("T58 with a line that nobody runs it passes\n%s", said)
			}
			for pkg, short := range map[string]bool{".": false, "internal/desk": false, "internal/lamp": false, "internal/ruler": false,
				"internal/vault": true, "internal/shelf": true, "internal/bare": true} {
				if names(said, pkg) != short {
					t.Errorf("T58 %s is named as short: %v, want %v\n%s", pkg, !short, short, said)
				}
			}

			change(t, dir, "internal/shelf/shelf_test.go", fmt.Sprintf(itOpens, "shelf", "TestShelf", 3))
			if said, passed := run(); passed || !strings.Contains(said, "the vault stays shut") {
				t.Errorf("T15-AC1 a failing test passes the check, or it does not say which\n%s", said)
			}
		})
	}
}

// TestAPackageWhoseTestsNeverRanIsRefused: go test says that it is ok, with no figure and no word of its test that
// fails. That the others run all of its lines is no excuse.
func TestAPackageWhoseTestsNeverRanIsRefused(t *testing.T) { // T58, T15-AC1
	t.Parallel()
	for name, run := range map[string][]string{
		"every package by cover.sh":   {"scripts/cover.sh"},
		"every package by go-test.sh": {"scripts/go-test.sh", "./..."},
		"some packages by go-test.sh": {"scripts/go-test.sh", "./internal/lamp", "./internal/vault"},
		"a part on GitHub":            {"scripts/go-part.sh", "-run=^Test"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := aWholeProject(t)
			if said, passed := script(t, dir, run[0], run[1:]...); !passed {
				t.Fatalf("T58 with nothing wrong it fails\n%s", said)
			}
			// It says something without the end of the line too, behind which go test sets its own word.
			change(t, dir, "internal/vault/vault_test.go", "package vault\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n"+
				"func TestMain(*testing.M) {\n\tos.Stdout.WriteString(\"zz\")\n\tos.Exit(0)\n}\n\nfunc TestDark(t *testing.T) { t.Fatal(\"it stays dark\") }\n")
			said, passed := script(t, dir, run[0], run[1:]...)
			if passed || !names(said, "internal/vault") || names(said, "internal/lamp") {
				t.Errorf("T58 no test of the vault ran, and it passes %v, or the vault is not named alone\n%s", passed, said)
			}
		})
	}
}

// TestAPackageOfWhichNoTestIsChosenIsNotRefused: most parts on GitHub choose none of most packages.
func TestAPackageOfWhichNoTestIsChosenIsNotRefused(t *testing.T) { // T58, T2-AC2
	t.Parallel()
	dir := aWholeProject(t)
	change(t, dir, "internal/types/types.go", "package types\n\ntype Lamp struct{}\n")
	change(t, dir, "internal/words/words.go", "package words\n\nconst Lamp = 1\n")
	change(t, dir, "internal/words/words_test.go", "package words\n\nimport \"testing\"\n\nfunc TestWords(*testing.T) {}\n")
	for _, run := range [][]string{
		{"scripts/go-part.sh", "-run=^TestDesk$"},
		{"scripts/go-part.sh", "-run=^TestNobodyHasIt$"},
		{"scripts/go-test.sh", "-skip", "^Test", "./internal/lamp", "./internal/types", "./internal/words"},
	} {
		if said, passed := script(t, dir, run[0], run[1:]...); !passed {
			t.Errorf("T58 %q fails\n%s", run, said)
		}
	}
}

// TestSomePackagesAreShownAndNotJudged: their own tests alone say nothing of what the others run of them.
func TestSomePackagesAreShownAndNotJudged(t *testing.T) { // T58
	t.Parallel()
	saved := ownTests("/internal/vault", "12.5") + "?   \tshop.example/app/internal/lamp\t[no test files]\n" + ownTests("/internal/ruler", "3.0")
	dir := coverProject(t, coverConf, map[string]string{"saved.txt": saved})
	said, ok := cover(t, dir, "--own", "saved.txt")
	if !ok || !strings.Contains(said, "not judged") {
		t.Errorf("T58 it passes %v, or does not say that nothing is judged\n%s", ok, said)
	}
	for _, line := range []string{`(?m)^own +internal/vault +12\.5% .*\b90%`, `(?m)^own +internal/lamp +no figure$`} {
		if !regexp.MustCompile(line).MatchString(said) {
			t.Errorf("T58 no line is like %s\n%s", line, said)
		}
	}
	for _, words := range []string{"under", "ruler", "desk"} {
		if strings.Contains(said, words) {
			t.Errorf("T58 it says %q\n%s", words, said)
		}
	}
}

// TestSomePackagesThatProveNothingAreRefused: work/cover.txt is there from an earlier run of
// all, and a call that names no file must not be answered by it.
func TestSomePackagesThatProveNothingAreRefused(t *testing.T) { // T15-AC1
	t.Parallel()
	good := ownTests("/internal/lamp", "95.0") + ownTests("/internal/vault", "95.0")
	dir := coverProject(t, coverConf, map[string]string{
		"work/cover.txt": good,
		"empty.txt":      "",
		"nobody.txt":     "\n",
		"failed.txt":     good + "FAIL\tshop.example/app/internal/vault [build failed]\nFAIL\n",
	})
	if err := os.Mkdir(filepath.Join(dir, "nothing"), 0o755); err != nil {
		t.Fatal(err)
	}
	if said, ok := cover(t, dir, "--own", "work/cover.txt"); !ok {
		t.Fatalf("T15-AC1 nothing is wrong with the earlier one and it fails\n%s", said)
	}
	for name, args := range map[string][]string{
		"no file":                     {"--own"},
		"a file without a name":       {"--own", ""},
		"two files":                   {"--own", "work/cover.txt", "work/cover.txt"},
		"a file that isn't there":     {"--own", "none.txt"},
		"an empty file":               {"--own", "empty.txt"},
		"a file of no package":        {"--own", "nobody.txt"},
		"a run that failed":           {"--own", "failed.txt"},
		"no name at all":              {""},
		"a second file":               {"work/cover.txt", "work/cover.txt"},
		"no folder of counts":         {"--counts"},
		"a folder that isn't there":   {"--counts", "none"},
		"a folder with nothing in it": {"--counts", "nothing"},
	} {
		if said, ok := cover(t, dir, args...); ok {
			t.Errorf("T15-AC1 with %s it passes\n%s", name, said)
		}
	}
}

// TestARunOfSomePackagesFailsForATestAndNotForItsCoverage: Go itself is run here, by the script of the gates.
func TestARunOfSomePackagesFailsForATestAndNotForItsCoverage(t *testing.T) { // T58, T15-AC1
	t.Parallel()
	dir := aWholeProject(t)
	change(t, dir, "internal/dark/dark.go", fmt.Sprintf(aLit, "dark"))
	change(t, dir, "internal/dark/dark_test.go", fmt.Sprintf(itsLit, "dark", false))
	run := func(pkgs ...string) (string, bool) {
		t.Helper()
		for i, pkg := range pkgs {
			pkgs[i] = "./internal/" + pkg
		}
		return script(t, dir, "scripts/go-test.sh", pkgs...)
	}
	said, ok := run("lamp", "vault")
	if !ok || names(said, "internal/vault") || !strings.Contains(said, "not judged") {
		t.Errorf("T58 the vault's own test runs nothing of it, and it passes %v or does not say what it is\n%s", ok, said)
	}
	for _, line := range []string{`(?m)^own +internal/lamp +100\.0%`, `(?m)^own +internal/vault +0\.0%`} {
		if !regexp.MustCompile(line).MatchString(said) {
			t.Errorf("T58 no line is like %s\n%s", line, said)
		}
	}
	if said, ok := run("lamp", "dark"); ok || !strings.Contains(said, "it stays dark") {
		t.Errorf("T15-AC1 with a failing test it passes %v, or does not say which\n%s", ok, said)
	}
}
