package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// Where the code of the store and the handlers stands: one file per subject,
// none too long, and none that slips out of the strict review by being new.

const maxFileLines = 750

// longFiles says which Go files of dir, tests aside, are over the limit.
func longFiles(t *testing.T, dir string) []string {
	t.Helper()
	fset, files := astcheck.Package(t, dir)
	var long []string
	for path, f := range files {
		if n := fset.File(f.Pos()).LineCount(); n > maxFileLines {
			long = append(long, fmt.Sprintf("%s has %d lines", filepath.ToSlash(path), n))
		}
	}
	slices.Sort(long)
	return long
}

func TestNoFileOfTheStoreOrTheHandlersIsTooLong(t *testing.T) { // T4-AC2
	t.Parallel()
	for _, dir := range []string{"internal/store", "internal/handler"} {
		for _, long := range longFiles(t, dir) {
			t.Errorf("%s, and %d is the most: move a subject into a file of its own", long, maxFileLines)
		}
	}
}

func TestTheLengthCheckNamesEachFileThatIsTooLong(t *testing.T) { // T4-AC2
	t.Parallel()

	comments := func(lines int) string { return "package p\n" + strings.Repeat("// a\n", lines-1) }
	// Half of store.go was one string, the schema: its lines count too.
	schema := func(lines int) string { return "package p\nconst s = `\n" + strings.Repeat("a\n", lines-3) + "`\n" }

	for _, tc := range []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"T4-AC2 750 lines pass", map[string]string{"a.go": comments(750), "b.go": schema(750)}, nil},
		{"T4-AC2 751 lines fail", map[string]string{"a.go": comments(751)}, []string{"a.go has 751 lines"}},
		{"T4-AC2 751 lines fail when most are one string", map[string]string{"a.go": schema(751)}, []string{"a.go has 751 lines"}},
		{"T4-AC2 a last line without its end counts", map[string]string{"a.go": comments(750) + "// a"}, []string{"a.go has 751 lines"}},
		{"T4-AC2 a long test file passes", map[string]string{"a.go": comments(2), "a_test.go": comments(2000)}, nil},
		{"T4-AC2 every long file is named, whatever it is called",
			map[string]string{"a.go": comments(2), "new.go": comments(900), "test.go": comments(800)},
			[]string{"new.go has 900 lines", "test.go has 800 lines"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			for name, src := range tc.files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var want []string
			for _, w := range tc.want {
				want = append(want, filepath.ToSlash(dir)+"/"+w)
			}
			if got := longFiles(t, dir); !slices.Equal(got, want) {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

// normallyReviewed are the handlers' files with nothing sensitive in them. A
// file that is neither here nor in sensitive= fails the test below, so one made
// out of a sensitive file can't lose its strict review unnoticed.
var normallyReviewed = []string{
	"internal/handler/chart.go",
	"internal/handler/digest.go",
	"internal/handler/overview.go",
	"internal/handler/page.go",
	"internal/handler/pagination.go",
	"internal/handler/search.go",
	"internal/handler/templatefuncs.go",
}

// unreviewed returns the paths that sensitive= misses and nobody listed as normal.
func unreviewed(sensitive *regexp.Regexp, paths, normal []string) []string {
	var out []string
	for _, p := range paths {
		if !sensitive.MatchString(p) && !slices.Contains(normal, p) {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func TestEveryFileOfTheStoreAndTheHandlersKeepsItsStrictReview(t *testing.T) { // T4-AC1
	t.Parallel()

	conf, err := os.ReadFile(".claude/workflow.conf")
	if err != nil {
		t.Fatal(err)
	}
	var sensitive *regexp.Regexp
	for line := range strings.Lines(string(conf)) {
		if v, ok := strings.CutPrefix(line, "sensitive="); ok {
			sensitive = regexp.MustCompile(strings.TrimSpace(v))
			break
		}
	}
	if sensitive == nil {
		t.Fatal("no sensitive= line in .claude/workflow.conf")
	}

	// What store.go and admin.go are cut into (design §3a), then what is there.
	paths := []string{
		"internal/store/store.go", "internal/store/schema.go", "internal/store/users.go",
		"internal/store/sessions.go", "internal/store/forms.go", "internal/store/submissions.go",
		"internal/store/waitlists.go", "internal/store/broadcasts.go",
		"internal/handler/forms.go", "internal/handler/submissions.go",
	}
	for _, dir := range []string{"internal/store", "internal/handler"} {
		_, files := astcheck.Package(t, dir)
		for path := range files {
			paths = append(paths, filepath.ToSlash(path))
		}
	}
	for _, p := range unreviewed(sensitive, paths, normallyReviewed) {
		t.Errorf("a change to %s gets no strict review: add it to sensitive= in .claude/workflow.conf, "+
			"or to normallyReviewed when nothing in it is sensitive", p)
	}
	for _, p := range normallyReviewed {
		if !slices.Contains(paths, p) {
			t.Errorf("normallyReviewed names %s, which is gone: take it out", p)
		}
	}
}

func TestTheReviewCheckFindsAFileMadeOutOfASensitiveOne(t *testing.T) { // T4-AC1
	t.Parallel()

	sensitive := regexp.MustCompile(`^internal/store/|^internal/handler/(admin|users)[a-z_]*\.go$`)
	got := unreviewed(sensitive, []string{
		"internal/store/anything.go",
		"internal/handler/admin.go",
		"internal/handler/users_edit.go",
		"internal/handler/chart.go",
		"internal/handler/forms.go",
		"internal/handler/forms.go",
		"internal/handler/chart_admin.go",
	}, []string{"internal/handler/chart.go"})
	want := []string{"internal/handler/chart_admin.go", "internal/handler/forms.go"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
