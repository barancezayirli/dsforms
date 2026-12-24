package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

type repo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) repo {
	t.Helper()
	r := repo{t, t.TempDir()}
	r.git("init", "-q", "-b", "main")
	r.write("README.md", "x\n")
	r.commit("init")
	return r
}

func (r repo) git(args ...string) string {
	r.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", r.dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r repo) write(path, text string) {
	r.t.Helper()
	p := filepath.Join(r.dir, path)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// writeExecutable writes data to path as an executable (0o755), never while this process forks: it holds
// syscall.ForkLock for reading, which every fork and exec of the process holds for writing. A child forked while the
// file was open would hold it open for writing until its own exec (close-on-exec acts only then), and an exec of the
// file in that time, by any process, fails with ETXTBSY ("text file busy"). Every script a
// test of this package writes to run is written with it.
func writeExecutable(t testing.TB, path string, data []byte) {
	t.Helper()
	syscall.ForkLock.RLock()
	err := os.WriteFile(path, data, 0o755)
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
}

func (r repo) remove(path string) {
	r.t.Helper()
	if err := os.RemoveAll(filepath.Join(r.dir, path)); err != nil {
		r.t.Fatal(err)
	}
}

func (r repo) commit(msg string) string {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "--allow-empty", "-m", msg)
	return r.git("rev-parse", "HEAD")
}

func (r repo) wf(args ...string) (string, int) {
	r.t.Helper()
	var out, errOut bytes.Buffer
	code := run(append(args[:1:1], append([]string{"--root", r.dir}, args[1:]...)...), &out, &errOut)
	return out.String() + errOut.String(), code
}

func (r repo) want(code int, has string, args ...string) string {
	r.t.Helper()
	out, got := r.wf(args...)
	if got != code || !strings.Contains(out, has) {
		r.t.Errorf("wf %v: exit %d, want %d with %q:\n%s", args, got, code, has, out)
	}
	return out
}

func TestTestCheckListsAChangedTestWithItsReason(t *testing.T) {
	r := newRepo(t)
	base := r.git("rev-parse", "HEAD")
	r.write("internal/a/a_test.go", "package a // one\n")
	r.commit("phase-0/T1: Test a red\n\nTests: T1")
	r.want(0, "test check: ok", "test-check", "--base", base)

	r.write("internal/a/a_test.go", "package a // two\n")
	r.want(1, "a_test.go changed since", "test-check", "--base", base)
	r.commit("phase-0/T1: Build a")
	r.want(1, "no reason", "test-check", "--base", base)
	r.commit("phase-0/T1: Say why\n\nTest change: internal/a/a_test.go: the name was wrong")
	r.want(1, "the name was wrong", "test-check", "--base", base)

	r.commit("phase-0/T1: Check\n\nTests: T1\nTest accepted: internal/a/a_test.go")
	r.want(0, "ok", "test-check", "--base", base)

	r.remove("internal/a/a_test.go")
	r.want(1, "a_test.go changed since", "test-check", "--base", base)
}

// A `Tests:` line speaks for the test author. A build that carries one judges its own changes, so it counts for nothing
// when the commit names another model than the test author's; one that names nobody is a person's.
func TestTestCheckTakesTheLineOfTheTestAuthorAlone(t *testing.T) {
	by := func(who string) string { return "\n\nCo-Authored-By: Claude " + who + " <noreply@anthropic.com>" }
	for _, tt := range []struct {
		name, agent, says, later string
		want                     int
	}{
		{name: "the test author", agent: "opus", says: "Tests: T1" + by("Opus 5.6")},
		{name: "a person", agent: "opus", says: "Tests: T1"},
		{name: "a build", agent: "opus", says: "Tests: T1" + by("Sonnet 5.6"), want: 1},
		{name: "a build that accepts itself", agent: "opus", says: "Test change: a_test.go: x" + by("Sonnet 5.6"), later: "Tests: T1\nTest accepted: a_test.go" + by("Sonnet 5.6"), want: 1},
		{name: "a build, accepted later", agent: "opus", says: "Tests: T1" + by("Sonnet 5.6"), later: "Tests: T1\nTest accepted: a_test.go" + by("Opus 5.6")},
		{name: "no agent that writes tests", says: "Tests: T1" + by("Sonnet 5.6")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRepo(t)
			if tt.agent != "" {
				r.write(".claude/agents/test-author.md", "---\nname: test-author\nmodel: "+tt.agent+"\n---\n")
			}
			r.write("a_test.go", "package a // one\n")
			r.commit("Test a red\n\nTests: T1" + by("Opus 5.6"))
			base := r.git("rev-parse", "HEAD")
			r.write("a_test.go", "package a // two\n")
			r.commit("Next\n\n" + tt.says)
			if tt.later != "" {
				r.commit("Looked at\n\n" + tt.later)
			}
			has := "test check: ok"
			if tt.want != 0 {
				has = "a_test.go changed since"
			}
			r.want(tt.want, has, "test-check", "--base", base)
		})
	}
}

// What a merge of the base brings into a test file is no change of the builder's; what the builder changed there still is.
func TestTestCheckLeavesOutWhatTheBaseBroughtIn(t *testing.T) {
	for _, theirs := range []string{"Test b", "Test b\n\nTests: T2"} {
		r := newRepo(t)
		r.write("a_test.go", "package a\n\n// one\n\n// mid\n\n// last\n")
		r.commit("Test a")
		r.git("switch", "-qc", "task")
		r.write("a_test.go", "package a\n\n// ONE\n\n// mid\n\n// last\n")
		r.commit("Test a red\n\nTests: T1")
		r.git("switch", "-q", "main")
		r.write("a_test.go", "package a\n\n// one\n\n// mid\n\n// last\n\n// new\n")
		r.git("add", "-A")
		r.git("-c", "user.name=t", "commit", "-q", "--date=2099-01-01T00:00:00Z", "-m", theirs)
		r.git("switch", "-q", "task")
		r.git("merge", "-q", "--no-ff", "-m", "Merge main", "main")
		r.want(0, "test check: ok", "test-check", "--base", "main")

		r.write("a_test.go", "package a\n\n// ONE\n\n// mid\n\n// last\n\n// newer\n")
		r.want(1, "a_test.go changed since", "test-check", "--base", "main")
		r.write("a_test.go", "package a\n\n// one\n\n// mid\n\n// last\n\n// new\n")
		r.want(1, "a_test.go changed since", "test-check", "--base", "main")
	}
}

// Two tasks of a feature branch, each with a change of its own to one test file. The merge of both is nobody's change
// as long as it is what git makes of the two, and each of the two is a test author's.
func TestTestCheckTakesAMergeOfTwoTasks(t *testing.T) {
	const before, first, second, both = "// one\n\n// mid\n\n// last\n", "// ONE\n\n// mid\n\n// last\n", "// one\n\n// mid\n\n// LAST\n", "// ONE\n\n// mid\n\n// LAST\n"
	tests := []struct {
		name          string
		first, second string // what the message of each task's commit says
		later         string // an empty commit of the second task
		firstMore     string // a change of the first task after its tests, by nobody named
		byHand        string // the file as the merge is made to leave it, or as git does
		want          int
	}{
		{name: "both by a test author", first: "Tests: T1", second: "Tests: T2"},
		{name: "one accepted later", first: "Tests: T1", second: "Test change: a_test.go: x", later: "Tests: T2\nTest accepted: a_test.go"},
		{name: "one never accepted", first: "Test change: a_test.go: x", second: "Tests: T2", want: 1},
		{name: "one changed after its tests", first: "Tests: T1", second: "Tests: T2", firstMore: "// ONE!\n\n// mid\n\n// last\n", want: 1},
		{name: "a line changed in the merge", first: "Tests: T1", second: "Tests: T2", byHand: "// ONE\n\n// MID\n\n// LAST\n", want: 1},
		{name: "the merge drops the first", first: "Tests: T1", second: "Tests: T2", byHand: second, want: 1},
		{name: "the merge drops the second", first: "Tests: T1", second: "Tests: T2", byHand: first, want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRepo(t)
			r.write("a_test.go", before)
			r.commit("Test a\n\nTests: T0")
			r.git("switch", "-qc", "feature")
			r.git("switch", "-qc", "t1")
			r.write("a_test.go", first)
			r.commit("T1\n\n" + tt.first)
			if tt.firstMore != "" {
				r.write("a_test.go", tt.firstMore)
				r.commit("Build T1")
			}
			r.git("switch", "-q", "feature")
			r.git("switch", "-qc", "t2")
			r.write("a_test.go", second)
			r.commit("T2\n\n" + tt.second)
			if tt.later != "" {
				r.commit("T2, looked at\n\n" + tt.later)
			}
			r.git("switch", "-q", "feature")
			r.git("merge", "-q", "--no-ff", "-m", "Merge t1", "t1")
			r.git("merge", "-q", "--no-ff", "--no-commit", "t2")
			if tt.byHand != "" {
				r.write("a_test.go", tt.byHand)
			}
			r.commit("Merge t2")
			has := "test check: ok"
			if tt.want != 0 {
				has = "a_test.go changed since"
			}
			r.want(tt.want, has, "test-check", "--base", "main")
			if tt.want == 0 {
				// The other way round too: a task takes in the feature branch, with the other task in it.
				r.git("switch", "-q", "t2")
				r.git("merge", "-q", "--no-ff", "-m", "Merge feature", "t1")
				r.want(0, has, "test-check", "--base", "main")
				r.write("a_test.go", both+"// more\n")
				r.want(1, "a_test.go changed since", "test-check", "--base", "main")
			}
		})
	}
}

// A merge of a branch that never touched the file leaves it as the test author wrote it, from either side.
func TestTestCheckTakesAMergeOfABranchWithoutTheTest(t *testing.T) {
	r := newRepo(t)
	r.write("a_test.go", "// one\n")
	r.commit("Test a\n\nTests: T0")
	r.git("switch", "-qc", "docs")
	r.write("docs.md", "x\n")
	r.commit("Write docs")
	r.git("switch", "-qc", "task", "main")
	r.write("a_test.go", "// ONE\n")
	r.commit("Test a red\n\nTests: T1")
	r.git("merge", "-q", "--no-ff", "-m", "Merge docs", "docs")
	r.want(0, "test check: ok", "test-check", "--base", "main")
	r.git("switch", "-q", "docs")
	r.git("merge", "-q", "--no-ff", "-m", "Merge task", "task")
	r.write("docs.md", "y\n")
	r.commit("Write more")
	r.git("switch", "-q", "task")
	r.write("more.md", "y\n")
	r.commit("Write beside it")
	r.git("merge", "-q", "--no-ff", "-m", "Merge docs again", "docs")
	r.want(0, "test check: ok", "test-check", "--base", "main")
	r.write("a_test.go", "// one\n")
	r.want(1, "a_test.go changed since", "test-check", "--base", "main")
}

// An accept line with a reason after its path named no file, so the test stayed listed with no word why.
func TestTestCheckRefusesAnAcceptLineWithMoreThanThePath(t *testing.T) {
	r := newRepo(t)
	base := r.git("rev-parse", "HEAD")
	r.write("internal/a/a_test.go", "package a // one\n")
	r.commit("Test a red\n\nTests: T1")
	r.write("internal/a/a_test.go", "package a // two\n")
	r.commit("Build a\n\nTest change: internal/a/a_test.go: renamed")
	r.commit("Check\n\nTest accepted: internal/a/a_test.go: the rename is right")
	r.want(1, `renamed; its line "Test accepted: internal/a/a_test.go: the rename is right" (`, "test-check", "--base", base)
	r.want(1, "carries the path alone", "test-check", "--base", base)
	r.commit("Check again\n\nTest accepted: internal/a/a_test.go")
	r.want(0, "test check: ok", "test-check", "--base", base)
}

func TestTestCheckIgnoresAnAcceptLineOnACommitWithChanges(t *testing.T) {
	r := newRepo(t)
	base := r.git("rev-parse", "HEAD")
	r.write("internal/a/a_test.go", "package a // one\n")
	r.commit("Test a red\n\nTests: T1")
	r.write("internal/a/a_test.go", "package a // weaker\n")
	r.commit("Build a\n\nTest accepted: internal/a/a_test.go")
	r.want(1, "a_test.go changed since", "test-check", "--base", base)
}

func TestTestCheckListsStubsAndSkips(t *testing.T) {
	for _, line := range []string{`panic("todo: merge")`, `panic("not implemented")`, `t.Skip("later")`, `t.SkipNow()`, `it.only("x", f)`, `test.fixme("x")`, `throw new Error("todo")`} {
		r := newRepo(t)
		base := r.git("rev-parse", "HEAD")
		r.write("internal/a/a.go", line+"\n")
		r.want(1, "internal/a/a.go:1: "+line, "test-check", "--base", base)
		r.commit("Build")
		r.commit("Check\n\nTests: T1\nSkip ok: internal/a/a.go: " + line)
		r.want(0, "ok", "test-check", "--base", base)
	}
	r := newRepo(t)
	base := r.git("rev-parse", "HEAD")
	r.write("notes/a.md", "t.Skip(\n")
	r.write(".claude/x.go", "t.Skip(\n")
	r.write("internal/a/a.go", "s.SkipTo(2)\n")
	r.want(0, "ok", "test-check", "--base", base)
}

func TestTestCheckLeavesAnOlderTasksTestAlone(t *testing.T) {
	r := newRepo(t)
	r.write("internal/a/a_test.go", "package a // one\n")
	r.commit("Tests\n\nTests: T1")
	r.write("internal/a/a_test.go", "package a // moved on\n")
	base := r.commit("merged earlier")
	r.write("internal/b/b.go", "package b\n")
	r.want(0, "ok", "test-check", "--base", base)
	r.write("internal/a/a_test.go", "package a // and now\n")
	r.want(1, "a_test.go", "test-check", "--base", base)
}

func TestTestCheckReadsARemovedLineThatLooksLikeAHeader(t *testing.T) {
	r := newRepo(t)
	r.write("internal/a/q.sql", "-- old\nselect 1;\n")
	base := r.commit("a query")
	r.write("internal/a/q.sql", "++ b/elsewhere\nselect 1; -- t.Skip(\n")
	r.want(1, "internal/a/q.sql:2:", "test-check", "--base", base)
}

func TestTestCheckNeedsACommit(t *testing.T) {
	r := newRepo(t)
	r.want(2, "--base needs a commit", "test-check", "--base", "nope")
	r.want(2, "--base needs a commit", "test-check")
}

func TestSensitive(t *testing.T) {
	r := newRepo(t)
	r.want(2, "no sensitive= line", "sensitive", "HEAD...HEAD")
	r.write(".claude/workflow.conf", "# c\nsensitive=(^|/)internal/guard/|/migrations/\n")
	r.commit("conf")
	r.write("internal/people/a.go", "x")
	r.commit("a")
	r.want(0, "no", "sensitive", "HEAD~1...HEAD")
	r.write("internal/people/migrations/1.sql", "x")
	r.commit("b")
	r.want(0, "yes", "sensitive", "HEAD~1...HEAD")
	r.want(2, "git diff", "sensitive", "nope...HEAD")
	r.git("mv", "internal/people/migrations/1.sql", "internal/people/moved.sql")
	r.commit("a sensitive file renamed out of its folder")
	r.want(0, "yes", "sensitive", "HEAD~1...HEAD")
	r.write(".claude/workflow.conf", "sensitive=(\n")
	r.want(2, "workflow.conf", "sensitive", "HEAD~1...HEAD")
}

func goRepo(t *testing.T) (repo, string) {
	r := newRepo(t)
	r.write("go.mod", "module app\n\ngo 1.24\n")
	r.write("main.go", "package main\n\nfunc main() {}\n")
	r.write("internal/handler/handler.go", "package handler\n")
	r.write("internal/handler/handler_test.go", "package handler\n\nvar (\n\ta = \"../../main.go\"\n\tb = \"../../README.md\"\n\tc = \"../../guides/\" + \"x.md\"\n)\n")
	r.write("main_test.go", "package main\n\nvar page = \"docs/index.html\"\n")
	r.write("internal/core/core.go", "package core\n\nfunc A() int { return 1 }\n")
	r.write("internal/people/people.go", "package people\n\nimport \"app/internal/core\"\n\nfunc B() int { return core.A() }\n")
	r.write("internal/people/migrations/0001.sql", "select 1;\n")
	r.write("internal/social/social.go", "package social\n")
	r.write("internal/social/social_test.go", "package social_test\n\nimport (\n\t\"testing\"\n\n\t\"app/internal/people\"\n)\n\nfunc TestX(t *testing.T) { people.B() }\n")
	return r, r.commit("go")
}

func TestAffected(t *testing.T) {
	for _, c := range []struct{ path, want string }{
		{"internal/social/social.go", "app/internal/social"},
		{"internal/people/people.go", "app/internal/people app/internal/social"},
		{"internal/core/core.go", "app/internal/core app/internal/people app/internal/social"},
		{"internal/people/migrations/0001.sql", "app/internal/people app/internal/social"},
		{"internal/people/testdata/x.json", "app/internal/people app/internal/social"},
		{"go.mod", "./..."},
		{"Makefile", "./..."},
		{"notes/a.md", ""},
		{"docs/a.html", ""},
		{"main.go", "app app/internal/handler"},
		{"README.md", "app/internal/handler"},
		{"guides/deep/a.md", "app/internal/handler"},
		{"docs/index.html", "app"},
		{"templates/a.html", "app app/internal/handler"},
		{"static/app.js", "app app/internal/handler"},
		{"internal/gone/a.sql", "./..."},
	} {
		r, base := goRepo(t)
		old, _ := os.ReadFile(filepath.Join(r.dir, c.path))
		r.write(c.path, string(old)+"\n")
		out, code := r.wf("affected", "--base", base)
		if code != 0 || strings.TrimSpace(out) != c.want {
			t.Errorf("%s: exit %d, got %q, want %q", c.path, code, strings.TrimSpace(out), c.want)
		}
	}
}

func TestAffectedWithADeletedPackageChecksEverything(t *testing.T) {
	r, base := goRepo(t)
	r.remove("internal/core")
	r.want(0, "./...", "affected", "--base", base)
}

func TestAffectedNeedsACommit(t *testing.T) {
	r, _ := goRepo(t)
	r.want(2, "--base needs a commit", "affected")
}

const goLines = `{"Action":"run","Package":"app/internal/people","Test":"TestMerge"}
{"Action":"pass","Package":"app/internal/people","Test":"TestMerge/undo","Elapsed":12.5}
{"Action":"fail","Package":"app/internal/people","Test":"TestMerge/again","Elapsed":0.1}
{"Action":"fail","Package":"app/internal/people","Test":"TestMerge","Elapsed":12.6}
{"Action":"pass","Package":"app/internal/people","Test":"TestSlow_Import","Elapsed":40}
{"Action":"pass","Package":"app/internal/people","Test":"TestUndo/a","Elapsed":6}
{"Action":"pass","Package":"app/internal/people","Test":"TestUndo/b","Elapsed":8}
{"Action":"pass","Package":"app/internal/people","Test":"TestUndo","Elapsed":14.6}
{"Action":"fail","Package":"app/internal/people","Test":"TestEdit/quick","Elapsed":0}
{"Action":"fail","Package":"app/internal/people","Test":"TestEdit","Elapsed":0.01}
not json
{"Action":"fail","Package":"app/internal/people","Elapsed":53}
`

const xmlText = `<?xml version="1.0"?><testsuites><testsuite><testcase name="light › opens" time="11"/>` +
	`<testcase name="closes" time="0.2"><failure message="x">no</failure></testcase>` +
	`<testcase name="flaky" time="1"><rerunFailure/></testcase><testcase name="broke"><error/></testcase></testsuite></testsuites>`

func callJunit(t *testing.T, args ...string) (string, int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(append([]string{"junit"}, args...), &out, &errOut)
	return out.String() + errOut.String(), code
}

func TestJunit(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"go.jsonl": goLines, "web.xml": xmlText} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// A failed parent's failure is its subtests', also when they report no time (TestEdit: go test -json's 0 s).
	out, code := callJunit(t, "failed", dir+"/*.jsonl", dir+"/*.xml")
	if want := "app/internal/people TestMerge/again\napp/internal/people TestEdit/quick\ncloses\nbroke\n"; code != 0 || out != want {
		t.Errorf("failed: exit %d\n%s", code, out)
	}
	out, _ = callJunit(t, "failed", "--with-report", dir+"/*.xml")
	if want := dir + "/web.xml\tcloses\n"; !strings.HasPrefix(out, want) {
		t.Errorf("with report: %q", out)
	}
	out, code = callJunit(t, "slow", "--limit", "10", "--exempt", "(^|/)TestSlow_", dir+"/*")
	// TestMerge is slow through its subtest undo, named alone; TestUndo's subtests are each quick, so it is named itself.
	if code != 1 || strings.Count(out, "slow:") != 3 || !strings.Contains(out, "TestMerge/undo took 12.5s") ||
		!strings.Contains(out, "TestUndo took 14.6s") || strings.Contains(out, "TestMerge took") || !strings.Contains(out, "light › opens took 11.0s") {
		t.Errorf("slow: exit %d\n%s", code, out)
	}
	out, code = callJunit(t, "slow", "--limit", "14", "--with-report", dir+"/*")
	if want := dir + "/go.jsonl\tapp/internal/people TestUndo\t14.6\n"; code != 1 || !strings.Contains(out, want) || strings.Contains(out, "slow:") {
		t.Errorf("slow with report: exit %d %q", code, out)
	}
	if out, code = callJunit(t, "slow", "--limit", "60", dir+"/*"); code != 0 || out != "" {
		t.Errorf("none slow: exit %d %q", code, out)
	}

	newer := filepath.Join(dir, "marker.txt")
	if err := os.WriteFile(newer, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(newer, later, later); err != nil {
		t.Fatal(err)
	}
	if out, code = callJunit(t, "failed", "--newer-than", newer, dir+"/*.xml"); code != 0 || out != "" {
		t.Errorf("an old report was read: exit %d %q", code, out)
	}
}

func TestJunitRefusesWhatItCannotRead(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"bad.xml": "<testsuite><testcase", "empty.xml": "", "bad.jsonl": "{\"Action\":\n"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, code := callJunit(t, "failed", p); code != 2 {
			t.Errorf("%s: exit %d %q", name, code, out)
		}
	}
	if _, code := callJunit(t, "other"); code != 2 {
		t.Error("an unknown mode passed")
	}
}

func TestAloneRender(t *testing.T) {
	for in, want := range map[string]string{
		`run {test}`:               `run "${ALONE_TEST}"`,
		`run -t '{test_re}'`:       `run -t ''"${ALONE_TEST_RE}"''`,
		`run -g "{test_title_re}"`: `run -g "${ALONE_TEST_TITLE_RE}"`,
		`a \" {test} > {out}`:      `a \" "${ALONE_TEST}" > "${ALONE_OUT}"`,
	} {
		if got := render(in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
	got, _, _ := alone("title", "light › a (b)")
	if got[0] != `light a \(b\)` {
		t.Errorf("title: %q", got[0])
	}
}

func TestAloneGoSaysWhetherATestRan(t *testing.T) {
	r, _ := goRepo(t)
	t.Chdir(r.dir)
	for name, want := range map[string]string{
		"app/internal/social TestX":      "1 test passed",
		"app/internal/social TestAbsent": "no tests to run",
	} {
		lines, _, err := alone("go", name)
		if err != nil || lines[len(lines)-1] != want {
			t.Errorf("%s: %v %v", name, lines, err)
		}
		// Its own time, which run-gates.sh holds to slow_limit=, without the time to build it.
		took := len(lines) > 1 && regexp.MustCompile(`^took [0-9.]+s$`).MatchString(lines[len(lines)-2])
		if took != (want == "1 test passed") {
			t.Errorf("%s: its own time is missing, or given for no run: %v", name, lines)
		}
	}
	if _, _, err := alone("go", "TestX"); err == nil {
		t.Error("a name with no package passed")
	}
}

// ownAC is T3's own criterion in traceRepo, in two halves so this file never names a real task's.
const ownAC = "T3-" + "AC1"

func traceRepo(t *testing.T) repo {
	r := newRepo(t)
	r.write("planning/features.md", "- **F1** a\n- **F2** b\n- **F3** c [later] (owner)\n- **F4** d\n")
	r.write("planning/build-plan.md", "| 0 Foundations | x | – | F1–F2 |\n| 1 Next | x | – | F4 |\n")
	r.write("planning/specs/note.md", "# Note\n\n**ID:** NOTE\n**Phase:** 0\n\n"+
		"- **R1.** One rule. (F1)\n- **R2.** Another\n  over two lines. (F1, F2)\n\n"+
		"- **AC1.** Seen. (R1, R2)\n- **AC2.** Dropped. (R1) [out of scope] (owner, 2026-01-02)\n"+
		"- **D1.** Chosen, because. (owner, 2026-01-02)\n")
	r.write("planning/epics/phase-0-x.md", "# Epic\nWaves:\n- W1: T1\n- W2: T2 ∥ T3   (T1 is first)\n\n"+
		"### T1 · a\nCovers: NOTE-R1\nDepends on: none\n\n#### Cases\n- NOTE-R1: x → y (default)\n\n"+
		"### T2 · b\nCovers: NOTE-R2, NOTE-AC1\nDepends on: T1\n\n#### Cases\n- NOTE-R2: x → y\n- NOTE-AC1: x → y\n\n"+
		"### T3 · c\nCovers: NOTE-D1, "+ownAC+"\nDepends on: T1\n\n#### Cases\n- NOTE-D1: x → y\n- "+ownAC+": x → y\n\n"+
		"#### Criteria\n- [ ] "+ownAC+" It is so.\n")
	r.write("internal/a/a_test.go", "// NOTE-AC1 "+ownAC+"\n")
	r.commit("plans")
	return r
}

func TestTracePassesWhenNothingDrops(t *testing.T) {
	r := traceRepo(t)
	r.want(0, "ok", "trace", "--upto", "features")
	r.want(0, "ok", "trace", "--upto", "spec", "--phase", "0")
	r.want(0, "ok", "trace", "--upto", "tasks", "--phase", "0")
	r.want(0, "ok", "trace", "--phase", "0")
}

func TestTraceFindsWhatDropped(t *testing.T) {
	edit := func(path, from, to string) func(repo) {
		return func(r repo) {
			data, err := os.ReadFile(filepath.Join(r.dir, path))
			if err != nil || !strings.Contains(string(data), from) {
				r.t.Fatalf("%s doesn't hold %q (%v)", path, from, err)
			}
			r.write(path, strings.Replace(string(data), from, to, 1))
		}
	}
	const p = "planning/"
	for _, c := range []struct {
		upto, want string
		change     func(repo)
	}{
		{"features", "F2 is in no phase", edit(p+"build-plan.md", "F1–F2", "F1")},
		{"features", "F2 is in phases [0 1]", edit(p+"build-plan.md", "| F4 |", "| F2, F4 |")},
		{"features", "names F9", edit(p+"build-plan.md", "| F4 |", "| F4, F9 |")},
		{"spec", "F2 (phase 0) is in no requirement", edit(p+"specs/note.md", "(F1, F2)", "(F1)")},
		{"spec", "NOTE-R2 has no criterion", edit(p+"specs/note.md", "(R1, R2)", "(R1)")},
		{"spec", "NOTE-AC1 names R7", edit(p+"specs/note.md", "(R1, R2)", "(R1, R2, R7)")},
		{"spec", "NOTE-R1 names nothing", edit(p+"specs/note.md", "One rule. (F1)", "One rule.")},
		{"spec", "NOTE-R1 is written twice", edit(p+"specs/note.md", "- **R2.**", "- **R1.** Again. (F1)\n- **R2.**")},
		{"spec", "no **Phase:**", edit(p+"specs/note.md", "**Phase:** 0\n", "")},
		{"tasks", "NOTE-R2 is covered by no task", edit(p+"epics/phase-0-x.md", "Covers: NOTE-R2, ", "Covers: ")},
		{"tasks", "T2 has no case for NOTE-R2", edit(p+"epics/phase-0-x.md", "- NOTE-R2: x → y\n", "")},
		{"tasks", "T2 covers NOTE-AC9", edit(p+"epics/phase-0-x.md", "NOTE-AC1\nDep", "NOTE-AC1, NOTE-AC9\nDep")},
		{"tasks", "T2 (W2) depends on T3 (W2)", edit(p+"epics/phase-0-x.md", "Depends on: T1\n\n#### Cases\n- NOTE-R2", "Depends on: T3\n\n#### Cases\n- NOTE-R2")},
		{"tasks", "T3 depends on T8", edit(p+"epics/phase-0-x.md", ownAC+"\nDepends on: T1", ownAC+"\nDepends on: T8")},
		{"tasks", "T3 is in no wave", edit(p+"epics/phase-0-x.md", "T2 ∥ T3", "T2")},
		{"tasks", "T3 covers NOTE-D7", edit(p+"epics/phase-0-x.md", "NOTE-D1, ", "NOTE-D7, ")},
		{"tasks", "T3 has no case for " + ownAC, edit(p+"epics/phase-0-x.md", "- "+ownAC+": x → y\n", "")},
		{"tasks", "T3 covers " + ownAC, edit(p+"epics/phase-0-x.md", ownAC+" It is so.", ownAC)},
		{"tasks", ownAC + " is covered by no task", edit(p+"epics/phase-0-x.md", "NOTE-D1, "+ownAC, "NOTE-D1")},
		{"tasks", "T2 covers " + ownAC, edit(p+"epics/phase-0-x.md", "Covers: NOTE-R2, ", "Covers: "+ownAC+", NOTE-R2, ")},
		{"tests", ownAC + " is named in no test", edit("internal/a/a_test.go", ownAC, ownAC+"2")},
		{"tests", "NOTE-AC1 is named in no test", edit("internal/a/a_test.go", "NOTE-AC1", "NOTE-AC12")},
	} {
		r := traceRepo(t)
		c.change(r)
		r.want(1, c.want, "trace", "--upto", c.upto, "--phase", "0")
	}
}

func TestTraceFindsAnOwnCriterionInTheWorkflowsTests(t *testing.T) {
	r := traceRepo(t)
	r.write("internal/a/a_test.go", "// NOTE-AC1\n")
	r.write(".claude/workflow/tool/x_test.go", "// "+ownAC+"\n")
	r.commit("the test of the tool")
	r.want(0, "ok", "trace", "--phase", "0")
}

func TestTraceRefusesWhatItCannotRead(t *testing.T) {
	r := traceRepo(t)
	r.want(2, "--phase", "trace", "--upto", "tasks")
	r.want(2, "--upto", "trace", "--upto", "x")
	r.want(1, "no phase 7", "trace", "--upto", "spec", "--phase", "7")
	r.remove("planning/epics")
	r.want(2, "found 0", "trace", "--upto", "tasks", "--phase", "0")
	r.remove("planning/features.md")
	r.want(2, "features.md", "trace", "--upto", "features")
}

// fix-guards R2 (fix-txtbusy's review, outside its range): a script this package's tests write and then run at once
// runs, even while the process forks other commands: written with writeExecutable, no exec of it meets ETXTBSY. Eight
// goroutines fork true without pause while 200 scripts are written and each run at once (about a second).
func TestFixGuards_AScriptWrittenWhileTheProcessForksRunsAtOnce(t *testing.T) {
	truePath, err := exec.LookPath("true")
	if err != nil {
		t.Fatalf("no true: %v", err)
	}
	dir := t.TempDir()
	var stop atomic.Bool
	var forkers sync.WaitGroup
	for range 8 {
		forkers.Add(1)
		go func() {
			defer forkers.Done()
			for !stop.Load() {
				_ = exec.Command(truePath).Run()
			}
		}()
	}
	defer func() {
		stop.Store(true)
		forkers.Wait()
	}()
	var busy []string
	for i := range 200 {
		p := filepath.Join(dir, strconv.Itoa(i))
		writeExecutable(t, p, []byte("#!/bin/sh\nexit 0\n"))
		if err := exec.Command(p).Run(); errors.Is(err, syscall.ETXTBSY) {
			busy = append(busy, strconv.Itoa(i))
		} else if err != nil {
			t.Fatalf("running the script %s: %v", p, err)
		}
	}

	if len(busy) > 0 {
		t.Errorf("%d of 200 scripts written with writeExecutable failed to run with ETXTBSY (text file busy) while "+
			"the process forked: %s", len(busy), strings.Join(busy, " "))
	}
}

// A message may use "Tests:" as a heading for prose; only a line that is `Tests: <task id>` marks a test stage.
func TestTestCheckIgnoresAProseTestsLine(t *testing.T) {
	r := newRepo(t)
	r.write("internal/a/a_test.go", "package a\n")
	r.commit("Fix a\n\nTests: two cases still pass after this change\n\nTests:\n- one")
	base := r.git("rev-parse", "HEAD")
	r.write("internal/a/a_test.go", "package a\n\n// changed\n")
	r.commit("Change a comment")
	if out, code := r.wf("test-check", "--base", base); code != 0 {
		t.Errorf("exit %d, want 0:\n%s", code, out)
	}
}
