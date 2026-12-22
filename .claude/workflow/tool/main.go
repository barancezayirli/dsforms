// Command wf is the workflow's own tool: test-check, junit, alone, affected, e2e-scope, sensitive, sensitive-dirs and
// trace. Callers run it through .claude/workflow/scripts/wf. Exit: 0 nothing to report, 1 something listed, 2 a wrong
// call or an input it could not read.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, out, errOut io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(errOut, "wf: test-check | junit slow|failed | alone render|regex|title|go | affected | e2e-scope | sensitive | sensitive-dirs | trace")
		return 2
	}
	lines, code, err := dispatch(args[0], args[1:])
	for _, l := range lines {
		_, _ = fmt.Fprintln(out, l)
	}
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "wf %s: %v\n", args[0], err)
		return 2
	}
	return code
}

func dispatch(cmd string, args []string) ([]string, int, error) {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	root := fs.String("root", "", "the repository")
	base := fs.String("base", "", "the commit the branch started from")
	switch cmd {
	case "test-check":
		if err := fs.Parse(args); err != nil {
			return nil, 2, err
		}
		return testCheck(top(*root), *base)
	case "affected":
		if err := fs.Parse(args); err != nil {
			return nil, 2, err
		}
		pkgs, err := affected(top(*root), *base)
		if err != nil {
			return nil, 2, err
		}
		return []string{strings.Join(pkgs, " ")}, 0, nil
	case "e2e-scope":
		if err := fs.Parse(args); err != nil {
			return nil, 2, err
		}
		return e2eScope(top(*root), *base)
	case "sensitive":
		if err := fs.Parse(args); err != nil {
			return nil, 2, err
		}
		return sensitive(top(*root), fs.Arg(0))
	case "sensitive-dirs":
		if err := fs.Parse(args); err != nil {
			return nil, 2, err
		}
		return sensitiveDirs(top(*root))
	case "trace":
		upto := fs.String("upto", "tests", "features, spec, tasks or tests")
		phase := fs.Int("phase", -1, "the phase to hold to its features, tasks and tests")
		if err := fs.Parse(args); err != nil {
			return nil, 2, err
		}
		return trace(top(*root), *upto, *phase)
	case "junit":
		if len(args) == 0 {
			return nil, 2, fmt.Errorf("slow or failed")
		}
		limit := fs.Float64("limit", 0, "seconds")
		exempt := fs.String("exempt", "", "a pattern on the test's name")
		newer := fs.String("newer-than", "", "a file; older reports are ignored")
		withReport := fs.Bool("with-report", false, "print the report's path first")
		if err := fs.Parse(args[1:]); err != nil {
			return nil, 2, err
		}
		return junit(args[0], fs.Args(), *limit, *exempt, *newer, *withReport)
	case "slowdown":
		if len(args) != 1 {
			return nil, 2, fmt.Errorf("the file that ends the run")
		}
		return []string{fmt.Sprintf("%.2f", slowdown(whenThere(args[0])))}, 0, nil
	case "alone":
		if len(args) != 2 {
			return nil, 2, fmt.Errorf("render|regex|title|go and one value")
		}
		return alone(args[0], args[1])
	}
	return nil, 2, fmt.Errorf("unknown command")
}

// top is the repository that holds dir (the working directory when empty).
func top(dir string) string {
	if dir == "" {
		dir = "."
	}
	if t := strings.TrimSpace(gitText(dir, "rev-parse", "--show-toplevel")); t != "" {
		return t
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return dir
	}
	return abs
}
