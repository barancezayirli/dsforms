package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// A spec and the files every spec runs on; a unit test is not a page's source.
var (
	e2eSpec  = regexp.MustCompile(`^e2e/.+\.spec\.ts$`)
	unitTest = regexp.MustCompile(`_test\.go$|\.test\.ts$`)
)

// e2eScope says which browser tests a task's gates run. A shared template's change can break any page, so a page's source runs them all. The first line is the scope:
//   - "none": the change reaches no page (no e2e_reach= source changed, no spec);
//   - "all": a page's source, or what every spec runs on (e2e_all=), changed: every spec;
//   - "specs": only specs changed: each one that still exists (its path from e2e/, one a line).
//
// All in Chromium; the other browsers run before a release.
//
// e2e_reach= in workflow.conf is the source a page is made from; a unit test and a tooling= path never are.
func e2eScope(root, base string) ([]string, int, error) {
	reach, err := confRegex(root, "e2e_reach")
	if err != nil {
		return nil, 2, err
	}
	if reach == nil {
		return nil, 2, fmt.Errorf("no e2e_reach= in workflow.conf: the source a page is made from")
	}
	all, err := confRegex(root, "e2e_all")
	if err != nil {
		return nil, 2, err
	}
	tooling, err := confRegex(root, "tooling")
	if err != nil {
		return nil, 2, err
	}
	files, err := changed(root, base)
	if err != nil {
		return nil, 2, err
	}
	var specs []string
	reached := false
	for _, f := range files {
		switch {
		case all != nil && all.MatchString(f):
			return []string{"all"}, 0, nil
		case e2eSpec.MatchString(f):
			if _, err := os.Stat(filepath.Join(root, f)); err == nil {
				specs = append(specs, strings.TrimPrefix(f, "e2e/"))
			}
		case reach.MatchString(f) && !unitTest.MatchString(f) && (tooling == nil || !tooling.MatchString(f)):
			reached = true
		}
	}
	if !reached && len(specs) == 0 {
		return []string{"none"}, 0, nil
	}
	sort.Strings(specs)
	if reached {
		return []string{"all"}, 0, nil
	}
	return append([]string{"specs"}, specs...), 0, nil
}
