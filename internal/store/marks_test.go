package store

import (
	"go/ast"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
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
