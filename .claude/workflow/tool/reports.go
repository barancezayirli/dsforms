package main

import (
	"bufio"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type testCase struct {
	name    string
	seconds float64
	failed  bool
	parent  bool // a Go test with subtests: judged slow on its own time, never named failed (its subtests are)
}

// junit reads reports: `slow` lists tests over the limit whose name --exempt doesn't match, `failed` the failed ones.
// A report older than --newer-than is ignored, so a gate that ran nothing isn't judged by an earlier run's report.
func junit(mode string, globs []string, limit float64, exempt, newer string, withReport bool) ([]string, int, error) {
	if mode != "slow" && mode != "failed" {
		return nil, 2, fmt.Errorf("slow or failed, not %q", mode)
	}
	var skip *regexp.Regexp
	if exempt != "" {
		re, err := regexp.Compile(exempt)
		if err != nil {
			return nil, 2, err
		}
		skip = re
	}
	paths, err := reportFiles(globs, newer)
	if err != nil {
		return nil, 2, err
	}
	var out []string
	for _, p := range paths {
		cases, err := readReport(p)
		if err != nil {
			return out, 2, fmt.Errorf("%s: %w", p, err)
		}
		slow := map[string]bool{}
		for _, c := range cases {
			if !c.parent && c.seconds > limit {
				slow[c.name] = true
			}
		}
		for _, c := range cases {
			switch {
			case c.parent && (mode == "failed" || slowBelow(slow, c.name)):
				// A failed parent's failure is its subtests'; a slow one whose subtest is named slow is named by it.
			case mode == "failed" && c.failed && withReport:
				out = append(out, p+"\t"+c.name)
			case mode == "failed" && c.failed:
				out = append(out, c.name)
			case mode == "slow" && (c.seconds <= limit || (skip != nil && skip.MatchString(testOnly(c.name)))):
			case mode == "slow" && withReport:
				out = append(out, fmt.Sprintf("%s\t%s\t%.1f", p, c.name, c.seconds))
			case mode == "slow":
				out = append(out, fmt.Sprintf("slow: %s took %.1fs, over slow_limit=%ss and not marked slow (%s)",
					c.name, c.seconds, strconv.FormatFloat(limit, 'g', 6, 64), p))
			}
		}
	}
	if mode == "slow" && len(out) > 0 {
		return out, 1, nil
	}
	return out, 0, nil
}

// slowBelow: a subtest of the parent test is over the limit.
func slowBelow(slow map[string]bool, parent string) bool {
	for name := range slow {
		if strings.HasPrefix(name, parent+"/") {
			return true
		}
	}
	return false
}

// testOnly drops a Go test's package: "app/internal/people TestMerge/undo" is "TestMerge/undo".
func testOnly(name string) string {
	if _, test, ok := strings.Cut(name, " "); ok && strings.HasPrefix(test, "Test") {
		return test
	}
	return name
}

func reportFiles(globs []string, newer string) ([]string, error) {
	var floor os.FileInfo
	if newer != "" {
		info, err := os.Stat(newer)
		if err != nil {
			return nil, err
		}
		floor = info
	}
	seen := map[string]bool{}
	var out []string
	for _, g := range globs {
		paths, err := filepath.Glob(g)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", g, err)
		}
		for _, p := range paths {
			info, err := os.Stat(p)
			if err != nil {
				return nil, err
			}
			if info.Mode().IsRegular() && !seen[p] && (floor == nil || !info.ModTime().Before(floor.ModTime())) {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

func readReport(path string) ([]testCase, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	if strings.HasSuffix(path, ".jsonl") {
		return goReport(f)
	}
	return xmlReport(f)
}

// goReport reads `go test -json` lines. A test with subtests is marked a parent: its failure is its subtests', but its
// own time counts, since subtests that are each quick can add up to a slow test.
func goReport(r io.Reader) ([]testCase, error) {
	parents := map[string]bool{}
	var cases []testCase
	in := bufio.NewReader(r)
	for {
		line, readErr := in.ReadString('\n')
		if strings.HasPrefix(line, "{") {
			var e struct {
				Action, Package, Test string
				Elapsed               float64
			}
			if err := json.Unmarshal([]byte(line), &e); err != nil {
				return nil, err
			}
			if i := strings.LastIndex(e.Test, "/"); i > 0 {
				parents[e.Package+" "+e.Test[:i]] = true
			}
			if e.Test != "" && (e.Action == "pass" || e.Action == "fail") {
				cases = append(cases, testCase{name: e.Package + " " + e.Test, seconds: e.Elapsed, failed: e.Action == "fail"})
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return nil, readErr
		}
	}
	for i := range cases {
		cases[i].parent = parents[cases[i].name]
	}
	return cases, nil
}

// xmlReport reads JUnit XML: every testcase at any depth, failed by a failure or error child.
func xmlReport(r io.Reader) ([]testCase, error) {
	dec := xml.NewDecoder(r)
	var cases []testCase
	var open []string
	elements := 0
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		switch e := tok.(type) {
		case xml.StartElement:
			elements++
			name := e.Name.Local
			if name == "testcase" {
				c := testCase{name: "?"}
				for _, a := range e.Attr {
					if a.Name.Local == "name" && a.Value != "" {
						c.name = a.Value
					}
					if a.Name.Local == "time" && a.Value != "" {
						if c.seconds, err = strconv.ParseFloat(strings.TrimSpace(a.Value), 64); err != nil {
							return nil, err
						}
					}
				}
				cases = append(cases, c)
			}
			if (name == "failure" || name == "error") && len(open) > 0 && open[len(open)-1] == "testcase" {
				cases[len(cases)-1].failed = true
			}
			open = append(open, name)
		case xml.EndElement:
			open = open[:len(open)-1]
		}
	}
	if elements == 0 {
		return nil, errors.New("no elements: not a report")
	}
	return cases, nil
}

var placeholders = [][2]string{{"{test}", "ALONE_TEST"}, {"{test_re}", "ALONE_TEST_RE"}, {"{test_title_re}", "ALONE_TEST_TITLE_RE"}, {"{out}", "ALONE_OUT"}}

// alone fills an alone= command for run-gates.sh (render, regex, title), or runs one Go test by itself (go).
func alone(mode, value string) ([]string, int, error) {
	switch mode {
	case "regex":
		return []string{escapeRegex(value)}, 0, nil
	case "title": // Playwright: the title path joined by " › ", matched joined by spaces.
		return []string{escapeRegex(strings.ReplaceAll(value, " › ", " "))}, 0, nil
	case "render":
		return []string{render(value)}, 0, nil
	case "go":
		return aloneGo(value)
	}
	return nil, 2, fmt.Errorf("unknown mode %q", mode)
}

func escapeRegex(s string) string {
	var b strings.Builder
	for _, c := range s {
		if strings.ContainsRune(`.*+?^${}()|[]\`, c) {
			b.WriteByte('\\')
		}
		b.WriteRune(c)
	}
	return b.String()
}

// render replaces each placeholder by a reference to its variable, written for the quotes around it.
func render(command string) string {
	var b strings.Builder
	var quote byte
next:
	for i := 0; i < len(command); i++ {
		for _, p := range placeholders {
			if strings.HasPrefix(command[i:], p[0]) {
				ref := "${" + p[1] + "}"
				switch quote {
				case 0:
					b.WriteString(`"` + ref + `"`)
				case '\'':
					b.WriteString(`'"` + ref + `"'`)
				default:
					b.WriteString(ref)
				}
				i += len(p[0]) - 1
				continue next
			}
		}
		c := command[i]
		if c == '\\' && quote != '\'' && i+1 < len(command) {
			b.WriteString(command[i : i+2])
			i++
			continue
		}
		if c == '\'' || c == '"' {
			switch quote {
			case 0:
				quote = c
			case c:
				quote = 0
			}
		}
		b.WriteByte(c)
	}
	return b.String()
}

// aloneGo runs "<package> <Test/sub>" once, uncached, with the race check a gate has, and says in words run-gates.sh
// reads whether a test ran and how long the test itself took. The wait for a core on a busy computer is taken out (busy.go).
func aloneGo(name string) ([]string, int, error) {
	pkg, test, ok := strings.Cut(name, " ")
	if !ok {
		return nil, 2, fmt.Errorf("want \"<package> <test>\", got %q", name)
	}
	parts := strings.Split(test, "/")
	for i, p := range parts {
		parts[i] = "^" + regexp.QuoteMeta(p) + "$"
	}
	stop, slower := make(chan struct{}), make(chan float64)
	go func() { slower <- slowdown(stop) }()
	out, err := exec.Command("go", "test", "-race", "-count=1", "-v", "-run", strings.Join(parts, "/"), pkg).CombinedOutput()
	close(stop)
	busy := <-slower
	lines := []string{strings.TrimRight(string(out), "\n")}
	if m := regexp.MustCompile(`(?m)^\s*--- (?:PASS|FAIL): ` + regexp.QuoteMeta(test) + ` \(([0-9.]+)s\)$`).FindSubmatch(out); m != nil {
		took, err := strconv.ParseFloat(string(m[1]), 64)
		if err != nil {
			return nil, 2, fmt.Errorf("the time of %s: %w", test, err)
		}
		lines = append(lines, fmt.Sprintf("%.2fs passed, the computer was %.1f times slower than idle", took, busy),
			fmt.Sprintf("took %.2fs", fair(took, busy)))
	}
	switch {
	case !strings.Contains(string(out), "=== RUN"):
		return append(lines, "no tests to run"), 1, nil
	case err != nil:
		return append(lines, "1 test failed"), 1, nil
	}
	return append(lines, "1 test passed"), 0, nil
}
