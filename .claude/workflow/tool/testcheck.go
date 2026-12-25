package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Stubs and skips a build must not leave. A project's skip_patterns= replaces them.
var skipPatterns = regexp.MustCompile(`\bpanic\("(todo|not implemented)|\bt\.Skip(Now|f)?\(|\b(it|test|describe)\.(skip|only|todo|fixme)\b|\bx(it|describe|test)\s*\(|throw new Error\(\s*["']todo`)

var (
	notCode  = regexp.MustCompile(`\.(md|txt)$|^\.claude/`)
	hunk     = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,\d+)? @@`)
	skipOK   = regexp.MustCompile(`(?m)^Skip ok:\s*(.+?):\s*(.+?)\s*$`)
	accepted = regexp.MustCompile(`(?m)^Test accepted:\s*(.+?)\s*$`)
	// One word, or a task id and anything after it: `Tests:` over prose is an ordinary message. run-gates.sh reads it alike.
	testsLine = regexp.MustCompile(`(?m)^Tests:[ \t]*(T[0-9]|[^ \t\n]+[ \t]*$)`)
	model     = regexp.MustCompile(`(?m)^model:[ \t]*([a-z]+)`)
	signed    = regexp.MustCompile(`(?mi)^Co-Authored-By:[ \t]*Claude ([a-z]+)`)
)

// byAnother says whether a commit names a model, and not the test author's: a build that carries a `Tests:` line judges
// its own changes. One that names nobody is a person's. author is "" where no agent writes tests.
func byAnother(author, body string) bool {
	names := signed.FindAllStringSubmatch(body, -1)
	for _, n := range names {
		if strings.EqualFold(n[1], author) {
			return false
		}
	}
	return author != "" && len(names) > 0
}

// testCheck lists what the test author checks again after a build (guides/testing.md section 7): stubs and skips left
// in lines the branch added, and changes to a file of a `Tests:` commit since that commit or its `Test accepted:` line,
// with the builder's `Test change: <path>: <why>` reasons. What a merge of the base brought in is none, nor is a merge
// of two tasks that is what git makes of their accepted changes (accepted.go). Only an empty commit's accept lines count,
// and neither line of a commit that is signed by another model than the test author's.
func testCheck(root, base string) ([]string, int, error) {
	if !isCommit(root, base) {
		return nil, 2, fmt.Errorf("--base needs a commit, got %q", base)
	}
	own := readBranch(root, base)
	found, err := skipsAdded(root, base, own)
	if err != nil {
		return nil, 2, err
	}
	tests, err := changedTests(root, own)
	if err != nil {
		return nil, 2, err
	}
	found = append(found, tests...)
	if len(found) == 0 {
		return []string{"test check: ok"}, 0, nil
	}
	lines := []string{fmt.Sprintf("test check: %d for the test author (.claude/workflow/guides/testing.md section 7)", len(found))}
	for _, f := range found {
		lines = append(lines, "  "+f)
	}
	return lines, 1, nil
}

type added struct {
	path string
	line int
	text string
}

func addedLines(root, base string) ([]added, error) {
	diff, err := gitBytes(root, "diff", "--no-renames", "--no-ext-diff", "-U0", base, "--", ".")
	if err != nil {
		return nil, err
	}
	var out []added
	path, n, inHunk := "", 0, false
	for _, l := range strings.Split(string(diff), "\n") {
		switch {
		case strings.HasPrefix(l, "diff --git "):
			path, inHunk = "", false
		case !inHunk && strings.HasPrefix(l, "+++ "):
			path = strings.TrimRight(strings.TrimPrefix(l, "+++ b/"), "\t")
		case hunk.MatchString(l):
			n, _ = strconv.Atoi(hunk.FindStringSubmatch(l)[1])
			inHunk = true
		case inHunk && strings.HasPrefix(l, "+"):
			out = append(out, added{path, n, l[1:]})
			n++
		}
	}
	for _, p := range gitLines(root, "ls-files", "--others", "--exclude-standard") {
		data, err := os.ReadFile(filepath.Join(root, p))
		if err != nil {
			return nil, err
		}
		for i, t := range strings.Split(string(data), "\n") {
			out = append(out, added{p, i + 1, t})
		}
	}
	return out, nil
}

// emptyCommit: one parent and no file changed, the only kind whose accept lines count.
func emptyCommit(root, sha string) bool {
	if len(strings.Fields(gitText(root, "rev-list", "--parents", "-n1", sha))) != 2 {
		return false
	}
	out, err := gitBytes(root, "diff-tree", "-r", "--no-commit-id", "--name-only", sha)
	return err == nil && len(bytes.TrimSpace(out)) == 0
}

func skipsAdded(root, base string, own *branch) ([]string, error) {
	pattern := skipPatterns
	theirs, err := confRegex(root, "skip_patterns")
	if err != nil {
		return nil, err
	}
	if theirs != nil {
		pattern = theirs
	}
	ok := map[string]bool{}
	for c := range own.parents {
		if !emptyCommit(root, c) {
			continue
		}
		for _, m := range skipOK.FindAllStringSubmatch(gitText(root, "log", "-1", "--format=%B", c), -1) {
			ok[m[1]+"\x00"+m[2]] = true
		}
	}
	lines, err := addedLines(root, base)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, a := range lines {
		text := strings.TrimSpace(a.text)
		if !notCode.MatchString(a.path) && pattern.MatchString(a.text) && !ok[a.path+"\x00"+text] {
			out = append(out, fmt.Sprintf("%s:%d: %s", a.path, a.line, text))
		}
	}
	return out, nil
}

func changedTests(root string, own *branch) ([]string, error) {
	tests, err := confRegex(root, "tdd_tests")
	if err != nil {
		return nil, err
	}
	// Newest first: the first commit that names a file is its baseline.
	baseline := map[string]string{}
	authored := map[string]map[string]bool{} // a file -> the commits that wrote or accepted it
	var order []string
	author := ""
	if data, err := os.ReadFile(filepath.Join(root, ".claude/agents/test-author.md")); err == nil {
		if m := model.FindSubmatch(data); m != nil {
			author = string(m[1])
		}
	}
	malformed := map[string][]string{} // a test's path -> the accept lines that meant it but carried more
	for _, entry := range strings.Split(gitText(root, "log", "-E", "--grep=^(Tests|Test accepted):", "--format=%H%x00%B%x1e", "HEAD"), "\x1e") {
		sha, body, _ := strings.Cut(strings.TrimSpace(entry), "\x00")
		if sha == "" || byAnother(author, body) {
			continue
		}
		var files []string
		if emptyCommit(root, sha) {
			for _, m := range accepted.FindAllStringSubmatch(body, -1) {
				// The line carries the path alone; one with a reason after it names no file and accepts nothing, and
				// says so beside the test it meant while that test is still listed.
				if i := strings.IndexAny(m[1], " \t:"); i >= 0 {
					meant := m[1][:i]
					malformed[meant] = append(malformed[meant], fmt.Sprintf("its line \"Test accepted: %s\" (%s) accepts nothing: the line carries the path alone", m[1], sha[:8]))
					continue
				}
				files = append(files, m[1])
			}
		}
		if testsLine.MatchString(body) {
			files = append(files, gitLines(root, "diff-tree", "-r", "-m", "--root", "--no-renames", "--name-only", "--no-commit-id", sha)...)
		}
		for _, f := range files {
			if authored[f] == nil {
				authored[f] = map[string]bool{}
			}
			authored[f][sha] = true
			was, known := baseline[f]
			if !known && isTestFile(f, tests) {
				order = append(order, f)
			}
			// The branch's own commit comes before one that a merge of the base brought in.
			if !known && isTestFile(f, tests) || known && !own.has(was) && own.has(sha) {
				baseline[f] = sha
			}
		}
	}
	head := strings.TrimSpace(gitText(root, "rev-parse", "HEAD"))
	var out []string
	for _, f := range order {
		sha := baseline[f]
		is := version{known: true}
		if data, err := os.ReadFile(filepath.Join(root, f)); err == nil {
			is.id = idOf(data)
		}
		should := (&approved{own, f, authored[f], map[string]version{}}).of(head)
		if should == is {
			continue
		}
		reason := regexp.MustCompile(`(?m)^Test change:\s*` + regexp.QuoteMeta(f) + `:\s*(.+)$`)
		var why []string
		for _, m := range reason.FindAllStringSubmatch(gitText(root, "log", "--format=%B", sha+"..HEAD"), -1) {
			why = append(why, strings.TrimSpace(m[1]))
		}
		if len(why) == 0 {
			why = []string{"no reason"}
		}
		why = append(why, malformed[f]...)
		out = append(out, fmt.Sprintf("%s changed since %s: %s", f, sha[:8], strings.Join(why, "; ")))
	}
	return out, nil
}
