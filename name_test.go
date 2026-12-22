package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/oldname"
)

// Where the old name is written is held by internal/oldname, for the whole
// repository. These tests are about what a person sees when the parts run.

// TestTheCommandsSayFormward runs the program as a person does.
func TestTheCommandsSayFormward(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := &program{path: buildAsReleased(t), dir: dir, db: filepath.Join(dir, "data.db")}

	// wrong runs a command that cannot work, and returns what it says.
	wrong := func(t *testing.T, args ...string) string {
		t.Helper()
		out, err := p.run([]string{"BACKUP_LOCAL_DIR=" + dir}, args...).CombinedOutput()
		if err == nil {
			t.Errorf("%q ended well, want a failing exit code", args)
		}
		for _, hit := range oldname.Find(string(out)) {
			t.Errorf("%q says %q:\n%s", args, hit.Found, out)
		}
		return string(out)
	}

	for _, word := range []string{"--help", "usr", "backupp"} {
		t.Run("GRD-R1 a wrong word, "+word, func(t *testing.T) {
			help := wrong(t, word)
			for _, want := range []string{"Formward", "\n  formward user ", "\n  formward backup ", "\n  formward token "} {
				if !strings.Contains(help, want) {
					t.Errorf("the help does not say %q:\n%s", want, help)
				}
			}
		})
	}
	for _, args := range [][]string{
		{"user"}, {"user", "add"}, {"user", "set-password"}, {"user", "delete"},
		{"backup"}, {"backup", "creat"},
		{"token"}, {"token", "list"}, {"token", "create"}, {"token", "revoke"},
	} {
		t.Run("GRD-R1 not enough words, "+strings.Join(args, " "), func(t *testing.T) {
			if help := wrong(t, args...); !strings.Contains(help, "Usage: formward "+args[0]+" ") {
				t.Errorf("the help does not use the new command name:\n%s", help)
			}
		})
	}
	for _, args := range [][]string{{"user", "lst"}, {"token", "lst"}} {
		t.Run("GRD-R1 a wrong second word, "+strings.Join(args, " "), func(t *testing.T) { wrong(t, args...) })
	}

	t.Run("GRD-D6 a token made by command starts with the new prefix", func(t *testing.T) {
		out, err := p.run(nil, "token", "create", "admin", "laptop", "read").CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if !regexp.MustCompile(`(?m)^\s+fwd_[0-9a-f]{64}$`).Match(out) {
			t.Errorf("no token with the new prefix was shown:\n%s", out)
		}
		for _, hit := range oldname.Find(string(out)) {
			t.Errorf("the command says %q:\n%s", hit.Found, out)
		}
	})
	t.Run("GRD-D13 a backup made by command keeps the start of its name", func(t *testing.T) {
		backups := t.TempDir()
		if out, err := p.run([]string{"BACKUP_LOCAL_DIR=" + backups}, "backup", "create").CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if made, err := filepath.Glob(filepath.Join(backups, "dsforms-backup-*.db")); err != nil || len(made) != 1 {
			all, _ := os.ReadDir(backups)
			t.Errorf("the folder holds %v, want one file a script finds by the old start", all)
		}
	})
}

// dataPath is a path to a data file written in the source or in a setting.
var dataPath = regexp.MustCompile(`/data/[^"\s]*\.db`)

// TestWithNoPathSetTheOldDataFileIsOpened is GRD-R2 (design E2), for as long as
// nothing looks for a file under the new name: a command or a new example
// setting that names another file would start an existing install empty.
func TestWithNoPathSetTheOldDataFileIsOpened(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"main.go", "internal/config/config.go", ".env.example"} {
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		paths := dataPath.FindAllString(string(text), -1)
		if len(paths) == 0 {
			t.Errorf("GRD-R2 %s names no data file, so this checks nothing", name)
		}
		for _, path := range paths {
			if path != oldname.DataFile {
				t.Errorf("GRD-R2 %s opens %s, and an existing install has %s", name, path, oldname.DataFile)
			}
		}
	}
}

// TestTheWebsiteSaysFormwardAndIsOtherwiseAsBefore is GRD-AC1. What the page
// said before is in testdata/website.txt, with NAME for the product's name in
// either form and TOKEN for the start of a token.
func TestTheWebsiteSaysFormwardAndIsOtherwiseAsBefore(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile("docs/index.html")
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile("testdata/website.txt")
	if err != nil {
		t.Fatal(err)
	}
	html := string(page)
	if !strings.Contains(html, "<title>Formward ") {
		t.Error("GRD-AC1 the page's title does not start with Formward")
	}
	if logo := regexp.MustCompile(`(?s)<a class="brand".*?</a>`).FindString(html); !strings.EqualFold(strings.TrimSpace(anyTag.ReplaceAllString(logo, "")), "formward") {
		t.Errorf("GRD-AC1 the page's logo does not say Formward: %s", logo)
	}

	got, want := websiteText(html), strings.Split(strings.TrimSpace(string(before)), "\n")
	for _, line := range want {
		if !slices.Contains(got, line) {
			t.Errorf("GRD-AC1 the page no longer has: %s", line)
		}
	}
	for _, line := range got {
		if !slices.Contains(want, line) {
			t.Errorf("GRD-AC1 the page did not have: %s", line)
		}
	}
	if !t.Failed() && !slices.Equal(got, want) {
		t.Error("GRD-AC1 the page has the same texts in another order or number")
	}
}

var (
	anyTag     = regexp.MustCompile(`(?s)<[^>]*>`)
	unseen     = regexp.MustCompile(`(?s)<(script|style|symbol)\b.*?</(script|style|symbol)>|<!--.*?-->`)
	inlineTag  = regexp.MustCompile(`</?(a|b|br|code|em|i|span|strong)\b[^>]*>`)
	shownValue = regexp.MustCompile(`\s(id|href|src|alt|content|aria-label|title)="([^"]*)"`)
	newName    = regexp.MustCompile(`(?i)form(<em>)?ward`)
	tokenStart = regexp.MustCompile(`\b(dsf|fwd)_`)
)

// websiteText is what a visitor reads, a block of text on each line, and then
// the page's sections, links and labels.
func websiteText(page string) []string {
	page = unseen.ReplaceAllString(page, "")
	page = newName.ReplaceAllString(oldname.Replace(page, "NAME"), "NAME")
	page = tokenStart.ReplaceAllString(page, "TOKEN_")

	var lines []string
	for _, block := range strings.Split(anyTag.ReplaceAllString(inlineTag.ReplaceAllString(page, ""), "\x00"), "\x00") {
		if text := strings.Join(strings.Fields(block), " "); text != "" {
			lines = append(lines, text)
		}
	}
	for _, tag := range anyTag.FindAllString(page, -1) {
		for _, m := range shownValue.FindAllStringSubmatch(tag, -1) {
			lines = append(lines, m[1]+": "+strings.Join(strings.Fields(m[2]), " "))
		}
	}
	return lines
}
