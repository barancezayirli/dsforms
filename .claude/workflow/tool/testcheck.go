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
)

// testCheck lists what the test author checks again after a build (guides/testing.md section 7): stubs and skips left
// in lines the branch added, and changes to a file of a `Tests:` commit since that commit or its `Test accepted:` line,
// with the builder's `Test change: <path>: <why>` reasons. What a merge of the base brought in is none. Only an empty commit's accept lines count.
func testCheck(root, base string) ([]string, int, error) {
	if !isCommit(root, base) {
		return nil, 2, fmt.Errorf("--base needs a commit, got %q", base)
	}
	branch := gitLines(root, "rev-list", base+"..HEAD")
	found, err := skipsAdded(root, base, branch)
	if err != nil {
		return nil, 2, err
	}
	tests, err := changedTests(root, base, branch)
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

func skipsAdded(root, base string, branch []string) ([]string, error) {
	pattern := skipPatterns
	own, err := confRegex(root, "skip_patterns")
	if err != nil {
		return nil, err
	}
	if own != nil {
		pattern = own
	}
	ok := map[string]bool{}
	for _, c := range branch {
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

// at is a file's bytes at a revision ("" is the working tree), and whether it is there.
func at(root, rev, path string) ([]byte, bool) {
	if rev == "" {
		data, err := os.ReadFile(filepath.Join(root, path))
		return data, err == nil
	}
	data, err := gitBytes(root, "cat-file", "-p", rev+":"+path)
	return data, err == nil
}

func same(root, revA, revB, path string) bool {
	a, inA := at(root, revA, path)
	b, inB := at(root, revB, path)
	return inA == inB && bytes.Equal(a, b)
}

// ownLines is what the branch itself changed in a file up to a revision ("" is the working tree), and where it left base.
func ownLines(root, base, rev, path string) (lines, from string) {
	tip := rev
	if tip == "" {
		tip = "HEAD"
	}
	from = strings.TrimSpace(gitText(root, "merge-base", base, tip))
	args := []string{"diff", "--no-renames", "--no-ext-diff", "-U0", from}
	if rev != "" {
		args = append(args, rev)
	}
	_, body, _ := strings.Cut(gitText(root, append(args, "--", path)...), "\n@@")
	var kept []string
	for _, l := range strings.Split(body, "\n")[1:] {
		if strings.HasPrefix(l, "+") || strings.HasPrefix(l, "-") {
			kept = append(kept, l)
		}
	}
	return strings.Join(kept, "\n"), from
}

// broughtIn says that a file differs from its baseline only by what a merge of base brought into the branch since.
func broughtIn(root, base, baseline, path string) bool {
	then, left := ownLines(root, base, baseline, path)
	now, merged := ownLines(root, base, "", path)
	return left != "" && left != merged && then != "" && then == now
}

func changedTests(root, base string, branch []string) ([]string, error) {
	own, err := confRegex(root, "tdd_tests")
	if err != nil {
		return nil, err
	}
	onBranch := map[string]bool{}
	for _, c := range branch {
		onBranch[c] = true
	}
	// Newest first: the first commit that names a file is its baseline.
	baseline := map[string]string{}
	var order []string
	malformed := map[string][]string{} // a test's path -> the accept lines that meant it but carried more
	for _, entry := range strings.Split(gitText(root, "log", "-E", "--grep=^(Tests|Test accepted):", "--format=%H%x00%B%x1e", "HEAD"), "\x1e") {
		sha, body, _ := strings.Cut(strings.TrimSpace(entry), "\x00")
		if sha == "" {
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
			was, known := baseline[f]
			if !known && isTestFile(f, own) {
				order = append(order, f)
			}
			// The branch's own commit comes before one that a merge of the base brought in.
			if !known && isTestFile(f, own) || known && !onBranch[was] && onBranch[sha] {
				baseline[f] = sha
			}
		}
	}
	var out []string
	for _, f := range order {
		sha := baseline[f]
		if same(root, "", sha, f) || !onBranch[sha] && same(root, "", base, f) ||
			onBranch[sha] && broughtIn(root, base, sha, f) {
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
