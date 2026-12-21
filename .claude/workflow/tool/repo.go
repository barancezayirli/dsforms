package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// gitBytes runs git in root; paths with non-ASCII characters are read as written.
func gitBytes(root string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", root, "-c", "core.quotePath=false"}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		first, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n")
		return nil, fmt.Errorf("git %s: %s", strings.Join(args, " "), first)
	}
	return out, nil
}

// gitText is git's output, or "" when the command fails: a question whose answer may be "no".
func gitText(root string, args ...string) string {
	out, err := gitBytes(root, args...)
	if err != nil {
		return ""
	}
	return string(out)
}

func gitLines(root string, args ...string) []string { return nonEmpty(gitText(root, args...)) }

func nonEmpty(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}

func isCommit(root, rev string) bool {
	return rev != "" && gitText(root, "rev-parse", "-q", "--verify", rev+"^{commit}") != ""
}

// changed is every path that differs between base and the working tree, untracked files included.
func changed(root, base string) ([]string, error) {
	if !isCommit(root, base) {
		return nil, fmt.Errorf("--base needs a commit, got %q", base)
	}
	out, err := gitBytes(root, "diff", "--no-renames", "--name-only", base, "--")
	if err != nil {
		return nil, err
	}
	return append(nonEmpty(string(out)), gitLines(root, "ls-files", "--others", "--exclude-standard")...), nil
}

// confValue is the first key= line of .claude/workflow.conf.
func confValue(root, key string) string {
	data, err := os.ReadFile(filepath.Join(root, ".claude", "workflow.conf"))
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(l, key+"="); ok {
			return v
		}
	}
	return ""
}

func confRegex(root, key string) (*regexp.Regexp, error) {
	v := confValue(root, key)
	if v == "" {
		return nil, nil
	}
	re, err := regexp.Compile(v)
	if err != nil {
		return nil, fmt.Errorf("%s= in workflow.conf: %w", key, err)
	}
	return re, nil
}

var (
	testFolder = regexp.MustCompile(`(^|/)(tests?|testdata|e2e)/`)
	document   = regexp.MustCompile(`\.(md|markdown|txt)$`)
	testName   = regexp.MustCompile(`_test\.go$|\.(test|spec)\.[^/]+$`)
)

// isTestFile is the one shape test-check and trace both read; a project's tdd_tests= adds to it.
func isTestFile(path string, own *regexp.Regexp) bool {
	return testFolder.MatchString(path) && !document.MatchString(path) || testName.MatchString(path) ||
		own != nil && own.MatchString(path)
}

func sensitive(root, revs string) ([]string, int, error) {
	re, err := confRegex(root, "sensitive")
	if err != nil {
		return nil, 2, err
	}
	if re == nil {
		return nil, 2, fmt.Errorf("no sensitive= line in workflow.conf")
	}
	if revs == "" {
		return nil, 2, fmt.Errorf("a range such as main...HEAD")
	}
	out, err := gitBytes(root, "diff", "--no-renames", "--name-only", revs, "--")
	if err != nil {
		return nil, 2, err
	}
	for _, p := range nonEmpty(string(out)) {
		if re.MatchString(p) {
			return []string{"yes"}, 0, nil
		}
	}
	return []string{"no"}, 0, nil
}

// sensitiveDirs lists each folder that directly holds a file (tracked or new, not ignored) the sensitive= line matches:
// the packages a coverage minimum of 90% holds, read the way `sensitive` reads the line.
func sensitiveDirs(root string) ([]string, int, error) { return confDirs(root, "sensitive") }

func confDirs(root, key string) ([]string, int, error) {
	re, err := confRegex(root, key)
	if err != nil {
		return nil, 2, err
	}
	if re == nil {
		return nil, 2, fmt.Errorf("no %s= line in workflow.conf", key)
	}
	out, err := gitBytes(root, "ls-files", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, 2, err
	}
	seen := map[string]bool{}
	var dirs []string
	for _, p := range nonEmpty(string(out)) {
		if !re.MatchString(p) {
			continue
		}
		if d := path.Dir(p); !seen[d] {
			seen[d] = true
			dirs = append(dirs, d)
		}
	}
	sort.Strings(dirs)
	return dirs, 0, nil
}
