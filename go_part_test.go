package main

import (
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
// and nothing of what went well and fast. The rest is not run, and what ran is counted.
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
	if counts, _ := filepath.Glob(filepath.Join(dir, "work/runner/counts/covcounters.*")); len(counts) == 0 {
		t.Error("T15-AC1 what ran is not counted")
	}
	said, ok = script(t, dir, "scripts/go-part.sh", "-run=^Test(Dark|Quick)$")
	if ok || !strings.Contains(said, "it stays dark") || strings.Contains(said, "TestLit") {
		t.Errorf("T2-AC2 with a test that fails it passes %v, or does not say why\n%s", ok, said)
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
	cmd := exec.Command("go", "test", "-json", "-timeout", "2s", "./internal/vault")
	cmd.Dir = dir
	lines, err := cmd.Output()
	if err == nil {
		t.Fatal("the hour is over in two seconds, so this tests nothing")
	}
	file := filepath.Join(dir, "saved.jsonl")
	if err := os.WriteFile(file, lines, 0o644); err != nil {
		t.Fatal(err)
	}
	said, _ := script(t, dir, "scripts/test-log.sh", file)
	for _, words := range []string{"it stays dark", "panic: test timed out after 2s", "vault_test.go:10", "still running at the end:", "internal/vault TestShut/for_good\n", "fail\tshop.example/app/internal/vault"} {
		if !strings.Contains(said, words) {
			t.Errorf("F5 it doesn't say %q:\n%s", words, said)
		}
	}
}
