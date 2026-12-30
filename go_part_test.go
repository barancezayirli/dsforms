package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// What a part of the tests on GitHub says (scripts/go-part.sh, .github/workflows/test.yml). Go itself is
// run here, on packages of a few lines.

const someLamps = `package lamp

import (
	"os"
	"testing"
	"time"
)

func TestMain(m *testing.M) { os.Stdout.WriteString("zz-noise\n"); os.Exit(m.Run()) }

func TestLit(t *testing.T) {
	for _, one := range []string{"a", "b", "c", "d"} {
		t.Run(one, func(t *testing.T) {
			t.Parallel()
			t.Log("zz-quiet")
			time.Sleep(time.Second)
		})
	}
}

func TestQuick(t *testing.T) { Lit() }

func TestSlow_Lamps(t *testing.T) { t.Log("zz-files: 512"); time.Sleep(3 * time.Second) }
`

// TestAPartSaysWhatTookLong: a table by what its cells take together, a slow test with what it says itself,
// and nothing of what went well and fast. The rest is not run.
func TestAPartSaysWhatTookLong(t *testing.T) { // T2-AC2, F5
	t.Parallel()
	dir := coverProject(t, coverConf, map[string]string{
		"internal/lamp/lamp.go":        "package lamp\n\nfunc Lit() bool { return true }\n",
		"internal/lamp/lamp_test.go":   someLamps,
		"internal/vault/vault_test.go": "package vault\n\nimport \"testing\"\n\nfunc TestDark(t *testing.T) { t.Fatal(\"it stays dark\") }\n",
	})
	said, ok := script(t, dir, "scripts/go-part.sh", "-skip=^TestDark$")
	if !ok {
		t.Fatalf("T2-AC2 with nothing wrong it fails\n%s", said)
	}
	for _, line := range []string{
		`(?m)^[45](\.\d)?s\tinternal/lamp\tTestLit\t4 in it$`,
		`(?m)^3(\.\d)?s\tinternal/lamp\tTestSlow_Lamps$`,
		`(?m)^TestSlow_Lamps +lamp_test\.go:\d+: zz-files: 512$`,
		`(?m)^pass\tshop\.example/app/internal/lamp\t\d+(\.\d+)?s$`,
	} {
		if !regexp.MustCompile(line).MatchString(said) {
			t.Errorf("F5 no line is like %s:\n%s", line, said)
		}
	}
	for _, words := range []string{"TestQuick", "zz-quiet", "zz-noise", "TestDark"} {
		if strings.Contains(said, words) {
			t.Errorf("F5 it says %q:\n%s", words, said)
		}
	}
	said, ok = script(t, dir, "scripts/go-part.sh", "-run=^Test(Dark|Quick)$")
	if ok || !strings.Contains(said, "it stays dark") || strings.Contains(said, "TestLit") {
		t.Errorf("T2-AC2 with a test that fails it passes %v, or does not say why\n%s", ok, said)
	}
}

// TestWhatThePartsCountIsOfEveryPackage: two parts have each a test that runs half of a vault, whose own runs none. What
// GitHub makes of their counts has all of it, and nothing of what never ships.
func TestWhatThePartsCountIsOfEveryPackage(t *testing.T) { // T58, T15-AC1
	t.Parallel()
	dir := aWholeProject(t)
	for _, part := range []string{"-run=^TestDesk$", "-skip=^TestDesk$"} {
		if said, ok := script(t, dir, "scripts/go-part.sh", part); !ok {
			t.Fatalf("T58 with nothing wrong it fails\n%s", said)
		}
	}
	percent := exec.Command("go", "tool", "covdata", "percent", "-i=work/runner/counts")
	percent.Dir = dir
	out, err := percent.Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), measured("/internal/vault", "100.0")) || strings.Contains(string(out), "ruler") {
		t.Errorf("T58 of the counts covdata says:\n%s", out)
	}
	change(t, dir, "percent.txt", string(out))
	if said, ok := cover(t, dir, "percent.txt"); !ok {
		t.Errorf("T58 every line ran and it fails\n%s", said)
	}
}

// TestTheLogSaysWhatWasRunningAsTheTimeWasUp, also beside a test that failed before.
func TestTheLogSaysWhatWasRunningAsTheTimeWasUp(t *testing.T) { // T2-AC2, F5
	t.Parallel()
	dir := coverProject(t, coverConf, map[string]string{
		"internal/vault/vault_test.go": `package vault

import (
	"testing"
	"time"
)

func TestDark(t *testing.T) { t.Error("it stays dark") }

func TestShut(t *testing.T) { t.Run("for good", func(t *testing.T) { time.Sleep(time.Hour) }) }
`,
	})
	said := logOfFailure(t, dir, "./internal/vault")
	for _, words := range []string{"it stays dark", "panic: test timed out after 2s", "vault_test.go:10", "still running at the end:", "internal/vault TestShut/for_good\n", "fail\tshop.example/app/internal/vault"} {
		if !strings.Contains(said, words) {
			t.Errorf("F5 it doesn't say %q:\n%s", words, said)
		}
	}
}

// logOfFailure is what the script says of tests that fail, or are broken off after two seconds.
func logOfFailure(t *testing.T, dir string, packages ...string) string {
	t.Helper()
	cmd := exec.Command("go", append([]string{"test", "-json", "-timeout", "2s"}, packages...)...)
	cmd.Dir = dir
	lines, err := cmd.Output()
	if err == nil {
		t.Fatal("nothing failed within two seconds, so this tests nothing")
	}
	file := filepath.Join(dir, "saved.jsonl")
	if err := os.WriteFile(file, lines, 0o644); err != nil {
		t.Fatal(err)
	}
	said, _ := script(t, dir, "scripts/test-log.sh", file)
	return said
}

// TestTheLogSaysWhatRaced: go test -json has the race detector's words under the test that wrote last, which here
// passes, while whichever test runs at that moment fails for it.
func TestTheLogSaysWhatRaced(t *testing.T) { // T2-AC2, F5
	t.Parallel()
	file := filepath.Join(t.TempDir(), "saved.jsonl")
	line := func(action, test, words string) string {
		one, err := json.Marshal(map[string]string{"Action": action, "Package": "shop.example/app/internal/vault", "Test": test, "Output": words})
		if err != nil {
			t.Fatal(err)
		}
		return string(one) + "\n"
	}
	lines := line("run", "TestDark", "") + line("run", "TestLit", "")
	for _, words := range []string{"zz-before\n", "==================\n", "WARNING: DATA RACE\n", "Write at 0x00c0 by goroutine 7:\n", "  vault.Lit()\n", "\n", "==================\n", "zz-after\n"} {
		lines += line("output", "TestLit", words)
	}
	lines += line("pass", "TestLit", "") + line("output", "TestDark", "    testing.go:1: race detected during execution of test\n") + line("fail", "TestDark", "")
	if err := os.WriteFile(file, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	said, _ := script(t, ".", "scripts/test-log.sh", file)
	for words, want := range map[string]bool{"race detected during execution": true, "WARNING: DATA RACE\nWrite at 0x00c0 by goroutine 7:\n  vault.Lit()": true, "zz-before": false, "zz-after": false} {
		if strings.Contains(said, words) != want {
			t.Errorf("F5 it says %q: %v, want %v:\n%s", words, !want, want, said)
		}
	}
}

// TestTheLogSaysWhatBrokeAPackageOff: go test -json has a panic under the test that wrote last, which here has passed. The
// stacks of our own code come first, and what is too long to read is counted.
func TestTheLogSaysWhatBrokeAPackageOff(t *testing.T) { // T2-AC2, F5
	t.Parallel()
	dir := coverProject(t, coverConf, map[string]string{
		"internal/vault/vault_test.go": `package vault

import (
	"testing"
	"time"
)

func TestShut(t *testing.T) { t.Parallel(); time.Sleep(time.Hour) }

func TestOpen(t *testing.T) { t.Parallel(); time.Sleep(time.Second); t.Log("zz-quiet") }
`,
		// A line that only looks like one, and then a test that says why it fails.
		"internal/lamp/lamp_test.go": `package lamp

import (
	"os"
	"testing"
	"time"
)

func TestLit(t *testing.T) { os.Stdout.WriteString("panic: zz-only a word\n") }

func TestDark(t *testing.T) { t.Error("it stays dark") }

func TestMany(t *testing.T) {
	for range 200 {
		go time.Sleep(time.Hour)
	}
	time.Sleep(time.Hour)
}
`,
		"internal/desk/desk_test.go":   "package desk\n\nimport \"testing\"\n\nfunc TestTill(t *testing.T) { panic(\"zz-no till\") }\n",
		"internal/ruler/ruler_test.go": "package ruler\n\nimport (\n\t\"sync\"\n\t\"testing\"\n)\n\nfunc TestLock(t *testing.T) { new(sync.Mutex).Unlock() }\n",
	})
	said := logOfFailure(t, dir, "./internal/vault")
	inTurn(t, said, "internal/vault broke off:\npanic: test timed out after 2s", "vault.TestShut(", "testing.(*M).startAlarm", "still running at the end:", "internal/vault TestShut\n")
	for _, words := range []string{"zz-quiet", "left out"} {
		if strings.Contains(said, words) {
			t.Errorf("F5 it says %q:\n%s", words, said)
		}
	}
	said = logOfFailure(t, dir, "./internal/lamp")
	inTurn(t, said, "it stays dark", "internal/lamp broke off:\npanic: test timed out after 2s", "lamp.TestMany", "more lines, which are left out here\n", "fail\tshop.example/app/internal/lamp")
	if n := strings.Count(said, "\n"); n < 400 || n > 420 {
		t.Errorf("F5 it says %d lines, want 400 of the stacks and few others", n)
	}
	if strings.Contains(said, "zz-only a word") {
		t.Errorf("F5 it says what is no panic:\n%s", said)
	}
	// Go books these under the test that they ended, which is told of as one that failed too.
	said = logOfFailure(t, dir, "./internal/desk", "./internal/ruler")
	inTurn(t, said, "internal/desk broke off:\npanic: zz-no till", "desk.TestTill(", "internal/ruler broke off:\nfatal error: sync: unlock of unlocked mutex", "ruler.TestLock(")
	if n := strings.Count(said, "panic: zz-no till"); n != 1 {
		t.Errorf("F5 it says the panic %d times, want once:\n%s", n, said)
	}
}

// inTurn fails unless a log has all of these, each after the one before.
func inTurn(t *testing.T, said string, all ...string) {
	t.Helper()
	rest := said
	for _, words := range all {
		_, after, found := strings.Cut(rest, words)
		if !found {
			t.Fatalf("F5 it doesn't say %q, or not in this place:\n%s", words, said)
		}
		rest = after
	}
}
