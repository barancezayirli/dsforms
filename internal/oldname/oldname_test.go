package oldname

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// searched are places the search must reach, each with something in it. Beside
// that, they are how a task's gate knows to run this package when one of them
// changes: it reads the paths a test names (.claude/workflow/tool/affected.go).
var searched = []string{
	"../../.claude", "../../.github", "../../docs", "../../e2e", "../../internal", "../../planning", "../../reference",
	"../../scripts", "../../static", "../../templates",
	"../../.dockerignore", "../../.env.example", "../../.gitignore", "../../AGENTS.md", "../../CHANGELOG.md", "../../CLAUDE.md",
	"../../CODE_OF_CONDUCT.md", "../../CONTRIBUTING.md", "../../Dockerfile", "../../LICENSE", "../../Makefile",
	"../../README.md", "../../SECURITY.md", "../../docker-compose.dev.yml", "../../docker-compose.yml",
	"../../go.mod", "../../main.go",
}

// tracked reads every file of the repository. Git says which there are, so a new
// one is searched without being named anywhere.
func tracked(t *testing.T, root string) []File {
	t.Helper()
	cmd := exec.Command("git", "-C", root, "ls-files", "-z")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("listing the files git tracks: %v\n%s", err, stderr.String())
	}
	var files []File
	for _, name := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		text, err := os.ReadFile(filepath.Join(root, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue // deleted here, and not committed yet
		}
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, File{Path: name, Text: string(text)})
	}
	return files
}

// TestTheOldNameStandsOnlyWhereTheListKeepsIt is GRD-AC1, GRD-R1 and GRD-R2 for
// everything the repository holds: pages, emails, notifications, the commands'
// help, the guides, and what an agent reads.
func TestTheOldNameStandsOnlyWhereTheListKeepsIt(t *testing.T) {
	t.Parallel()
	files := tracked(t, "../..")

	for _, place := range searched {
		want := path.Join("internal/oldname", place)
		if !slices.ContainsFunc(files, func(f File) bool {
			return f.Path == want || strings.HasPrefix(f.Path, want+"/")
		}) {
			t.Errorf("the search did not reach %s", want)
		}
	}
	for _, problem := range Check(files, List) {
		t.Error(problem)
	}
}

// TestNothingWaitsForATaskThatIsDone is GRD-D5 and GRD-R7: what a browser holds
// has its new names, and the pages name the new image. What is left of the old
// ones is kept for good, with its reason.
func TestNothingWaitsForATaskThatIsDone(t *testing.T) {
	t.Parallel()
	for _, k := range List {
		if item := map[string]string{"T5": "GRD-D5", "T12": "GRD-R7"}[k.Until]; item != "" {
			t.Errorf("%s %s still keeps %s until %s", item, k.Place, k.Text, k.Until)
		}
	}
}

// TestHistoryKeepsTheOldName is GRD-R2: what the change log and the design notes
// tell happened under the old name. A script that renames the module's path
// everywhere would rewrite the second line.
func TestHistoryKeepsTheOldName(t *testing.T) {
	t.Parallel()
	files := tracked(t, "../..")

	log := files[slices.IndexFunc(files, func(f File) bool { return f.Path == "CHANGELOG.md" })].Text
	for _, line := range []string{
		"- expose dsforms over MCP (8a3e462)",
		"- rename module to github.com/barancezayirli/dsforms (4864661)",
	} {
		if !strings.Contains(log, line) {
			t.Errorf("the change log no longer says %q", line)
		}
	}
	for _, folder := range []string{"docs/design/", "reference/"} {
		if !slices.ContainsFunc(files, func(f File) bool {
			return strings.HasPrefix(f.Path, folder) && len(Find(f.Text)) > 0
		}) {
			t.Errorf("nothing in %s has the old name any more", folder)
		}
	}
}

// TestTheOldNameIsFoundInAnySpelling is GRD-AC1.
func TestTheOldNameIsFoundInAnySpelling(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"dsforms", "DSForms", "DSFORMS", "dsForms", "DsForms",
		"ds forms", "DS Forms", "ds-forms", "DS-Forms", "ds_forms", "DS\u00a0Forms", "DS\u2011Forms", "DS&nbsp;Forms",
		"is called ds\n  forms",
		"ds<em>forms</em>", `DS<span class="b">Forms</span>`,
		"dsforms_session", "X_DSFORMS_KEY", "ghcr.io-dsforms", "mydsforms", "https://a.example/dsforms/", "(DS forms)",
	} {
		if hits := Find(text); len(hits) != 1 {
			t.Errorf("%q: found %d mentions, want 1", text, len(hits))
		}
		if got := Replace(text, "X"); len(Find(got)) != 0 || !strings.Contains(got, "X") {
			t.Errorf("%q with the name replaced is %q", text, got)
		}
	}
	for _, text := range []string{
		"Formward", "the fields forms have", "it holds forms", "records-forms", "ds := forms", "ds. Forms", "forms", "dsform",
	} {
		if hits := Find(text); len(hits) != 0 {
			t.Errorf("%q: found %q, which is not the name", text, hits[0].Found)
		}
	}
	if hits := Find("a\nb dsforms\n\nDS Forms and dsforms"); len(hits) != 3 || hits[0].Line != 2 || hits[1].Line != 4 || hits[2].Line != 4 {
		t.Errorf("mentions = %+v, want one on line 2 and two on line 4", hits)
	}
}

// TestTheSearchNamesWhatIsWrong is GRD-AC1: what fails the search, and what it
// says.
func TestTheSearchNamesWhatIsWrong(t *testing.T) {
	t.Parallel()
	guide := File{Path: "docs/guide.md", Text: "Formward\nrun docker compose exec dsforms ls\n"}
	service := Kept{Place: "docs/guide.md", Text: "exec dsforms", Reason: "the service keeps its name"}

	for _, tc := range []struct {
		name  string
		files []File
		kept  []Kept
		want  []string // what each problem has in it, in order
	}{
		{"GRD-AC1 a kept mention passes", []File{guide}, []Kept{service}, nil},
		{"GRD-AC1 a temporary entry passes when it names its task", []File{guide},
			[]Kept{{Place: service.Place, Text: service.Text, Reason: "for now", Until: "T6"}}, nil},
		{"GRD-AC1 a folder's entry keeps what is below it, file names too",
			[]File{{Path: "old/dsforms/a.md", Text: "DSForms"}},
			[]Kept{{Place: "old/", Text: Everything, Reason: "history"}}, nil},

		{"GRD-AC1 a new file is found without being named",
			[]File{guide, {Path: "docs/new.md", Text: "one\ntwo DSFORMS"}}, []Kept{service}, []string{"docs/new.md:2:"}},
		{"GRD-AC1 another mention in a kept file is found",
			[]File{{Path: guide.Path, Text: guide.Text + "DS Forms is good\n"}}, []Kept{service}, []string{"docs/guide.md:3:"}},
		{"GRD-AC1 another mention on a kept line is found",
			[]File{{Path: guide.Path, Text: "exec dsforms ./dsforms"}}, []Kept{service}, []string{"docs/guide.md:1:"}},
		{"GRD-AC1 the kept words in another file are found",
			[]File{guide, {Path: "docs/guide.md.txt", Text: "exec dsforms"}}, []Kept{service}, []string{"docs/guide.md.txt:1:"}},
		{"GRD-AC1 a folder's entry keeps nothing beside the folder",
			[]File{{Path: "old/a.md", Text: "dsforms"}, {Path: "older.md", Text: "dsforms"}},
			[]Kept{{Place: "old/", Text: Everything, Reason: "history"}}, []string{"older.md:1:"}},
		{"GRD-AC1 a file named after it is found", []File{{Path: "docs/DS-Forms.md"}}, nil, []string{"docs/DS-Forms.md"}},

		{"GRD-AC1 an entry that keeps nothing any more fails",
			[]File{{Path: guide.Path, Text: "exec formward"}}, []Kept{service}, []string{"keeps nothing any more"}},
		{"GRD-AC1 an entry for a file that is gone fails", nil, []Kept{service}, []string{"keeps nothing any more"}},
		{"GRD-AC1 an entry without a reason fails, and keeps nothing",
			[]File{guide}, []Kept{{Place: service.Place, Text: service.Text, Reason: " "}}, []string{"docs/guide.md:2:", "has no reason"}},
		{"GRD-AC1 an entry without a place fails",
			nil, []Kept{{Text: service.Text, Reason: "x"}}, []string{"names no place"}},
		{"GRD-AC1 an entry that does not say what it keeps fails",
			nil, []Kept{{Place: service.Place, Reason: "x"}}, []string{"does not say what it keeps"}},
		{"GRD-AC1 an entry that keeps the bare name fails",
			[]File{guide}, []Kept{{Place: service.Place, Text: "dsforms", Reason: "x"}}, []string{"docs/guide.md:2:", "keeps every mention"}},
		{"GRD-AC1 an entry whose task is not one fails",
			[]File{guide}, []Kept{{Place: service.Place, Text: service.Text, Reason: "x", Until: "later"}}, []string{"docs/guide.md:2:", "not a task"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := Check(tc.files, tc.kept)
			ok := len(got) == len(tc.want)
			for i := 0; ok && i < len(got); i++ {
				ok = strings.Contains(got[i], tc.want[i])
			}
			if !ok {
				t.Errorf("problems = %q, want one with each of %q", got, tc.want)
			}
		})
	}
}

// TestANewFileIsSearchedOnceGitTracksIt is GRD-AC1, with the list git gives.
func TestANewFileIsSearchedOnceGitTracksIt(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	name := "a guide \u00e9.md"
	if err := os.WriteFile(filepath.Join(root, name), []byte("DS forms"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "--", name}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	got := Check(tracked(t, root), nil)
	if len(got) != 1 || !strings.HasPrefix(got[0], name+":1:") {
		t.Errorf("problems = %q, want the new file named", got)
	}
}

// TestNothingWaitsForT6 is GRD-R6 and GRD-D4: the program and the data file have
// their new names, so what is left of the old ones is kept for good, with its
// reason.
func TestNothingWaitsForT6(t *testing.T) {
	t.Parallel()
	for _, k := range List {
		if k.Until == "T6" {
			t.Errorf("GRD-R6 %s still keeps %q until T6", k.Place, k.Text)
		}
	}
}
