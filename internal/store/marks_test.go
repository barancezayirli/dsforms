package store

import (
	"go/ast"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/screen"
)

// namesTheChecksAlone are what reads the reasons of a message and gives none of their words
// to anybody, each with what it does with them.
var namesTheChecksAlone = map[string]string{
	"letter": "the daily email of an install names the checks",
	"Report": "the log names the checks",
}

// readsReasons are the functions of a file that ask for the reasons of a message.
func readsReasons(f *ast.File) (all []string) {
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		ast.Inspect(fn, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "SubmissionSignals" {
				all = append(all, fn.Name.Name)
			}
			return true
		})
	}
	return all
}

// TestTheReasonsOfAMessageAreReadInOnePlace: the name of a token is in some, for whoever may
// see it. So the pages have one way to them, and the agents one, and each asks whose a mark is.
// What it says is in hosted_marked_test.go of the root package.
func TestTheReasonsOfAMessageAreReadInOnePlace(t *testing.T) { // ORG-AC12
	t.Parallel()
	astcheck.Detector{
		Name:  "a function that reads the reasons",
		Match: func(f *ast.File) bool { return len(readsReasons(f)) > 0 },
		Positive: map[string]string{
			"a call":        "package p\nfunc (h H) a() { s, err := h.Store.SubmissionSignals(id) }",
			"in a function": "package p\nfunc a() { add(func() { s.store.SubmissionSignals(id) }) }",
			"as a value":    "package p\nfunc a() { read := s.SubmissionSignals; read(id) }",
		},
		Negative: map[string]string{
			"what a store has to have":  "package p\ntype S interface { SubmissionSignals(id string) }",
			"the numbers of the checks": "package p\nfunc a() { s.TopSpamSignals(7) }",
		},
	}.Verify(t)
	named := map[string]bool{}
	for _, dir := range []string{"../handler", "../mcpserver", "../hosted", "../.."} {
		_, files := astcheck.Package(t, dir)
		var others []string
		for _, f := range files {
			for _, name := range readsReasons(f) {
				if namesTheChecksAlone[name] != "" {
					named[name] = true
					continue
				}
				others = append(others, name)
			}
		}
		if len(others) > 1 {
			t.Errorf("ORG-AC12 in %s the reasons of a message are read by %q; want one way, which asks whose each mark is", dir, others)
		}
	}
	for name := range namesTheChecksAlone {
		if !named[name] {
			t.Errorf("%s reads no reasons any more, and is on the list", name)
		}
	}
}

// TestWhoMarkedAMessageIsToldByWhoAsks: on the hosted service a mark keeps the person's id, and
// says their email of now; the name of the token is for whoever may see it. What each page and
// agent says is in hosted_marked_test.go of the root package, which asks the same of the service.
func TestWhoMarkedAMessageIsToldByWhoAsks(t *testing.T) { // ORG-AC12, ORG-AC15
	t.Parallel()
	manual := func(match string) SpamSignal { return SpamSignal{Check: screen.CheckManual, Match: match, Weight: 1} }
	filter := SpamSignal{Check: "markup", Field: "message", Match: "id-mia (x)", Weight: 5}
	people := func(sees bool) Marks {
		return func(person string) (string, bool) {
			return map[string]string{"id-mia": "mia@people.example", "id-ada": "ada@people.example"}[person], sees
		}
	}
	for what, tc := range map[string]struct {
		mark string
		of   Marks
		want string
	}{
		"whoever may see the token":            {MarkedBy("id-mia", "Laptop"), people(true), "mia@people.example (Laptop)"},
		"a token with a name like a mark":      {MarkedBy("id-mia", "x (id-ada)"), people(true), "mia@people.example (x (id-ada))"},
		"whoever may not":                      {MarkedBy("id-mia", "Laptop"), people(false), "marked by an agent of mia@people.example"},
		"one that names somebody else":         {MarkedBy("id-mia", "ada@people.example"), people(false), "marked by an agent of mia@people.example"},
		"somebody who has left":                {MarkedBy("id-gone", "Laptop"), people(true), "marked by an agent of someone who has left"},
		"a token without a name":               {MarkedBy("id-ada", ""), people(true), "ada@people.example"},
		"an install, where it is as it stands": {MarkedBy("ada", "Laptop"), nil, "ada (Laptop)"},
	} {
		got := MarksFor([]SpamSignal{filter, manual(tc.mark)}, tc.of)
		if len(got) != 2 || got[0] != filter || got[1] != manual(tc.want) {
			t.Errorf("ORG-AC12 %s reads %+v, want %q, and the filter's own reason as it was", what, got, tc.want)
		}
	}
}
