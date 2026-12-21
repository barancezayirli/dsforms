package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const plans = "planning"

var (
	featureLine = regexp.MustCompile(`^- \*\*F(\d+)\*\*`)
	phaseRow    = regexp.MustCompile(`^\| (\d+) [^|]*\|`)
	fRange      = regexp.MustCompile(`F(\d+)(?:–F(\d+))?`)
	specID      = regexp.MustCompile(`(?m)^\*\*ID:\*\*\s*([A-Z][A-Z0-9-]*)\s*$`)
	specPhase   = regexp.MustCompile(`(?m)^\*\*Phase:\*\*\s*(\d+)\s*$`)
	specItem    = regexp.MustCompile(`^- \*\*((R|AC)\d+)\.\*\*\s*(.*)$`)
	specChoice  = regexp.MustCompile(`^- \*\*(D\d+)\.\*\*`)
	ownItem     = regexp.MustCompile(`^- \[[ x]\] ((T\d+)-AC\d+) \S`)
	inParens    = regexp.MustCompile(`\(([^()]*)\)\s*$`)
	taskHead    = regexp.MustCompile(`^### (T\d+)\b`)
	waveLine    = regexp.MustCompile(`^- W(\d+):\s*(.*)$`)
	taskRef     = regexp.MustCompile(`\bT\d+\b`)
)

type item struct {
	id   string // NOTE-AC2
	kind string // R or AC
	refs []string
	out  bool
}

type spec struct {
	path, id string
	phase    int
	items    []item
	choices  []string // NOTE-D1
}

type task struct {
	id            string
	covers, needs []string
	cases         map[string]bool
	own           []string // T3-AC1, a criterion no spec has
	declared      int
}

// trace checks that nothing drops between the features, the build plan, the specs, the tasks and the tests.
//   - features: every feature not marked later or out is in exactly one phase of the build plan.
//   - spec: each requirement names features that exist and each criterion requirements that exist; each requirement has
//     a criterion; with --phase, each of the phase's features is in a requirement of one of its specs.
//   - tasks: each item of the phase's specs is covered by a task, with a case; Depends on and Waves agree.
//   - tests: each criterion of the phase's specs is named in a test file.
func trace(root, upto string, phase int) ([]string, int, error) {
	level, ok := map[string]int{"features": 1, "spec": 2, "tasks": 3, "tests": 4}[upto]
	if !ok {
		return nil, 2, fmt.Errorf("--upto is features, spec, tasks or tests")
	}
	if level >= 3 && phase < 0 {
		return nil, 2, fmt.Errorf("--upto %s needs --phase", upto)
	}
	now, all, err := readFeatures(root)
	if err != nil {
		return nil, 2, err
	}
	phases, err := readPlan(root)
	if err != nil {
		return nil, 2, err
	}
	gaps := planGaps(now, all, phases)
	var specs []spec
	if level >= 2 {
		if specs, err = readSpecs(root); err != nil {
			return nil, 2, err
		}
		gaps = append(gaps, specGaps(specs, all, phases, phase)...)
	}
	if level >= 3 {
		g, err := taskGaps(root, specs, phase)
		if err != nil {
			return nil, 2, err
		}
		gaps = append(gaps, g...)
	}
	if level >= 4 {
		g, err := testGaps(root, specs, phase)
		if err != nil {
			return nil, 2, err
		}
		gaps = append(gaps, g...)
	}
	if len(gaps) == 0 {
		return []string{"trace: ok up to " + upto}, 0, nil
	}
	return append([]string{fmt.Sprintf("trace: %d gaps", len(gaps))}, gaps...), 1, nil
}

func readFeatures(root string) (now, all map[int]bool, err error) {
	data, err := os.ReadFile(filepath.Join(root, plans, "features.md"))
	if err != nil {
		return nil, nil, err
	}
	now, all = map[int]bool{}, map[int]bool{}
	for _, l := range strings.Split(string(data), "\n") {
		if m := featureLine.FindStringSubmatch(l); m != nil {
			n, _ := strconv.Atoi(m[1])
			all[n] = true
			if !strings.Contains(l, "[later]") && !strings.Contains(l, "[out of scope]") {
				now[n] = true
			}
		}
	}
	if len(all) == 0 {
		return nil, nil, fmt.Errorf("no features in %s/features.md", plans)
	}
	return now, all, nil
}

func features(text string) []int {
	var out []int
	for _, m := range fRange.FindAllStringSubmatch(text, -1) {
		a, _ := strconv.Atoi(m[1])
		b := a
		if m[2] != "" {
			b, _ = strconv.Atoi(m[2])
		}
		for n := a; n <= b; n++ {
			out = append(out, n)
		}
	}
	return out
}

func readPlan(root string) (map[int][]int, error) {
	data, err := os.ReadFile(filepath.Join(root, plans, "build-plan.md"))
	if err != nil {
		return nil, err
	}
	phases := map[int][]int{}
	for _, l := range strings.Split(string(data), "\n") {
		if m := phaseRow.FindStringSubmatch(l); m != nil {
			n, _ := strconv.Atoi(m[1])
			phases[n] = features(l)
		}
	}
	if len(phases) == 0 {
		return nil, fmt.Errorf("no phases in %s/build-plan.md", plans)
	}
	return phases, nil
}

func planGaps(now, all map[int]bool, phases map[int][]int) []string {
	in := map[int][]int{}
	for p, fs := range phases {
		for _, f := range fs {
			in[f] = append(in[f], p)
		}
	}
	var gaps []string
	for _, f := range sortedInts(now) {
		if len(in[f]) == 0 {
			gaps = append(gaps, fmt.Sprintf("F%d is in no phase", f))
		}
	}
	for f, ps := range in {
		if len(ps) > 1 {
			sort.Ints(ps)
			gaps = append(gaps, fmt.Sprintf("F%d is in phases %v", f, ps))
		}
		if !all[f] {
			gaps = append(gaps, fmt.Sprintf("the build plan names F%d, which features.md doesn't have", f))
		}
	}
	sort.Strings(gaps)
	return gaps
}

func sortedInts(set map[int]bool) []int {
	var out []int
	for n := range set {
		out = append(out, n)
	}
	sort.Ints(out)
	return out
}

func readSpecs(root string) ([]spec, error) {
	paths, err := filepath.Glob(filepath.Join(root, plans, "specs", "*.md"))
	if err != nil {
		return nil, err
	}
	var specs []spec
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		text := string(data)
		s := spec{path: filepath.Base(p), phase: -1}
		m := specID.FindStringSubmatch(text)
		if m == nil {
			return nil, fmt.Errorf("%s has no **ID:** line", s.path)
		}
		s.id = m[1]
		if m := specPhase.FindStringSubmatch(text); m != nil {
			s.phase, _ = strconv.Atoi(m[1])
		}
		lines := strings.Split(text, "\n")
		for i := 0; i < len(lines); i++ {
			if m := specChoice.FindStringSubmatch(lines[i]); m != nil {
				s.choices = append(s.choices, s.id+"-"+m[1])
			}
			m := specItem.FindStringSubmatch(lines[i])
			if m == nil {
				continue
			}
			body := m[3]
			for i+1 < len(lines) && strings.HasPrefix(lines[i+1], "  ") {
				i++
				body += " " + strings.TrimSpace(lines[i])
			}
			it := item{id: s.id + "-" + m[1], kind: m[2], out: strings.Contains(body, "[out of scope]")}
			if r := inParens.FindStringSubmatch(strings.TrimSpace(body)); r != nil {
				for _, ref := range strings.Split(r[1], ",") {
					it.refs = append(it.refs, strings.TrimSpace(ref))
				}
			}
			s.items = append(s.items, it)
		}
		specs = append(specs, s)
	}
	return specs, nil
}

func specGaps(specs []spec, all map[int]bool, phases map[int][]int, phase int) []string {
	var gaps []string
	add := func(format string, a ...any) { gaps = append(gaps, fmt.Sprintf(format, a...)) }
	ids := map[string]string{}
	inSpecs := map[int]bool{}
	for _, s := range specs {
		if other := ids[s.id]; other != "" {
			add("%s and %s share the id %s", other, s.path, s.id)
		}
		ids[s.id] = s.path
		if s.phase < 0 {
			add("%s has no **Phase:** line", s.path)
		}
		reqs, proven, seen := map[string]bool{}, map[string]bool{}, map[string]bool{}
		for _, it := range s.items {
			if seen[it.id] {
				add("%s is written twice", it.id)
			}
			seen[it.id] = true
			if it.kind == "R" {
				reqs[strings.TrimPrefix(it.id, s.id+"-")] = true
			}
		}
		for _, it := range s.items {
			if it.out {
				continue
			}
			if len(it.refs) == 0 {
				add("%s names nothing it comes from", it.id)
			}
			for _, ref := range it.refs {
				if it.kind == "AC" {
					proven[ref] = true
					if !reqs[ref] {
						add("%s names %s, which %s doesn't have", it.id, ref, s.path)
					}
					continue
				}
				fs := features(ref)
				if len(fs) == 0 {
					add("%s names %q, not a feature", it.id, ref)
				}
				for _, f := range fs {
					if !all[f] {
						add("%s names F%d, which features.md doesn't have", it.id, f)
					}
					if s.phase == phase {
						inSpecs[f] = true
					}
				}
			}
		}
		for _, it := range s.items {
			if it.kind == "R" && !it.out && !proven[strings.TrimPrefix(it.id, s.id+"-")] {
				add("%s has no criterion", it.id)
			}
		}
	}
	if phase >= 0 {
		if _, ok := phases[phase]; !ok {
			add("the build plan has no phase %d", phase)
		}
		for _, f := range phases[phase] {
			if !inSpecs[f] {
				add("F%d (phase %d) is in no requirement of the phase's specs", f, phase)
			}
		}
	}
	return gaps
}

func list(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		p = strings.TrimSpace(p)
		if p != "" && p != "none" && p != "—" {
			out = append(out, p)
		}
	}
	return out
}

func readTasks(root string, phase int) ([]task, error) {
	paths, err := filepath.Glob(filepath.Join(root, plans, "epics", fmt.Sprintf("phase-%d-*.md", phase)))
	if err != nil {
		return nil, err
	}
	if len(paths) != 1 {
		return nil, fmt.Errorf("want one %s/epics/phase-%d-<slug>.md, found %d", plans, phase, len(paths))
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		return nil, err
	}
	var tasks []task
	waves := map[string]int{}
	section := ""
	for _, l := range strings.Split(string(data), "\n") {
		if m := waveLine.FindStringSubmatch(l); m != nil && len(tasks) == 0 {
			n, _ := strconv.Atoi(m[1])
			before, _, _ := strings.Cut(m[2], "(")
			for _, t := range taskRef.FindAllString(before, -1) {
				waves[t] = n
			}
		}
		if m := taskHead.FindStringSubmatch(l); m != nil {
			tasks = append(tasks, task{id: m[1], cases: map[string]bool{}})
			section = ""
			continue
		}
		if len(tasks) == 0 {
			continue
		}
		t := &tasks[len(tasks)-1]
		if strings.HasPrefix(l, "#### ") {
			section = strings.TrimPrefix(l, "#### ")
		}
		if v, ok := strings.CutPrefix(l, "Covers:"); ok {
			t.covers = list(v)
		}
		if v, ok := strings.CutPrefix(l, "Depends on:"); ok {
			t.needs = taskRef.FindAllString(v, -1)
		}
		if section == "Cases" && strings.HasPrefix(l, "- ") {
			id, _, _ := strings.Cut(strings.TrimPrefix(l, "- "), ":")
			t.cases[id] = true
		}
		if m := ownItem.FindStringSubmatch(l); m != nil && section == "Criteria" && m[2] == t.id {
			t.own = append(t.own, m[1])
		}
	}
	for i := range tasks {
		tasks[i].declared = waves[tasks[i].id]
	}
	return tasks, nil
}

func taskGaps(root string, specs []spec, phase int) ([]string, error) {
	tasks, err := readTasks(root, phase)
	if err != nil {
		return nil, err
	}
	var gaps []string
	add := func(format string, a ...any) { gaps = append(gaps, fmt.Sprintf(format, a...)) }
	byID, covered := map[string]*task{}, map[string]bool{}
	for i := range tasks {
		if byID[tasks[i].id] != nil {
			add("%s is written twice", tasks[i].id)
		}
		byID[tasks[i].id] = &tasks[i]
	}
	known := map[string]bool{}
	for _, s := range specs {
		for _, it := range s.items {
			known[it.id] = true
		}
		for _, c := range s.choices {
			known[c] = true
		}
	}
	for i := range tasks {
		t := &tasks[i]
		mine := map[string]bool{}
		for _, c := range t.own {
			mine[c] = true
		}
		for _, c := range t.covers {
			covered[c] = true
			if !known[c] && !mine[c] {
				add("%s covers %s, which no spec has", t.id, c)
			}
			if !t.cases[c] {
				add("%s has no case for %s", t.id, c)
			}
		}
		if t.declared == 0 {
			add("%s is in no wave", t.id)
		}
		for _, d := range t.needs {
			other := byID[d]
			switch {
			case other == nil:
				add("%s depends on %s, which the epic doesn't have", t.id, d)
			case t.declared != 0 && other.declared >= t.declared:
				add("%s (W%d) depends on %s (W%d)", t.id, t.declared, d, other.declared)
			}
		}
	}
	for _, s := range specs {
		for _, it := range s.items {
			if s.phase == phase && !it.out && !covered[it.id] {
				add("%s is covered by no task", it.id)
			}
		}
	}
	for _, t := range tasks {
		for _, c := range t.own {
			if !covered[c] {
				add("%s is covered by no task", c)
			}
		}
	}
	return gaps, nil
}

func testGaps(root string, specs []spec, phase int) ([]string, error) {
	own, err := confRegex(root, "tdd_tests")
	if err != nil {
		return nil, err
	}
	tasks, err := readTasks(root, phase)
	if err != nil {
		return nil, err
	}
	var text, tools strings.Builder // tools: the workflow's own tests, where a task's own criterion may be proven
	for _, p := range gitLines(root, "ls-files") {
		if !isTestFile(p, own) || strings.HasPrefix(p, plans+"/") {
			continue
		}
		into := &text
		if strings.HasPrefix(p, ".claude/") {
			into = &tools
		}
		data, err := os.ReadFile(filepath.Join(root, p))
		if os.IsNotExist(err) {
			continue // deleted, not yet committed
		}
		if err != nil {
			return nil, err
		}
		into.Write(data)
		into.WriteByte('\n')
	}
	var gaps []string
	for _, s := range specs {
		for _, it := range s.items {
			if s.phase == phase && it.kind == "AC" && !it.out &&
				!regexp.MustCompile(regexp.QuoteMeta(it.id)+`\b`).MatchString(text.String()) {
				gaps = append(gaps, it.id+" is named in no test")
			}
		}
	}
	every := text.String() + tools.String()
	for _, t := range tasks {
		for _, c := range t.own {
			if !regexp.MustCompile(regexp.QuoteMeta(c) + `\b`).MatchString(every) {
				gaps = append(gaps, c+" is named in no test")
			}
		}
	}
	return gaps, nil
}
