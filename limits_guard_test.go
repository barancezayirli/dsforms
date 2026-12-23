package main

import (
	"go/ast"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/store"
)

// withoutLimit are the ways into an inbox and out of it that ask for no Allowance.
var withoutLimit = []string{"CreateSubmission", "CreateHeldSubmission", "CreateEntry", "MarkSpam", "RestoreSubmission"}

const storePkg = "github.com/barancezayirli/formward/internal/store"

// asksNoLimit finds code that names one of them: a call, a method of an interface, a value.
var asksNoLimit = astcheck.Detector{
	Name: "a way in that asks for no Allowance",
	Match: func(f *ast.File) (found bool) {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				found = found || slices.Contains(withoutLimit, n.Sel.Name)
			case *ast.Field:
				for _, name := range n.Names {
					found = found || slices.Contains(withoutLimit, name.Name)
				}
			}
			return !found
		})
		return found
	},
	Positive: map[string]string{
		"a call":                   "package p\nfunc f(s S) { s.CreateSubmission(x) }",
		"a method of an interface": "package p\ntype S interface { CreateEntry(e E) (int, bool, error) }",
		"a value of a method":      "package p\nfunc f(s S) { do := s.RestoreSubmission; do() }",
	},
	Negative: map[string]string{
		"the ways that ask": "package p\ntype S interface { TakeSubmission(s Sub, a A) (O, error) }\nfunc f(s S) { s.ReleaseHeld(ids, a) }",
		"a word in a text":  "package p\nvar x = \"CreateSubmission\"",
	},
}

// saysNoLimit finds code that lets everything in by itself: whoever makes the program says
// that there is no limit, with handler.NoLimits, and nobody else does.
var saysNoLimit = astcheck.Detector{
	Name: "store.NoLimit()",
	Match: func(f *ast.File) (found bool) {
		local := astcheck.ImportedAs(f, storePkg)
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "NoLimit" {
				id, ok := sel.X.(*ast.Ident)
				found = found || ok && local[id.Name]
			}
			return !found
		})
		return found
	},
	Positive: map[string]string{
		"a call":             "package p\nimport \"" + storePkg + "\"\nfunc f() { g(store.NoLimit()) }",
		"under another name": "package p\nimport db \"" + storePkg + "\"\nvar a = db.NoLimit()",
	},
	Negative: map[string]string{
		"an Allowance":             "package p\nimport \"" + storePkg + "\"\nfunc f() { g(store.Allow(now, 1, 1, 1)) }",
		"another's of a like name": "package p\nfunc f(x X) { x.NoLimit() }",
	},
}

// TestNoWayInWithoutAnAllowance: what lets something in, gives it back or holds it asks what
// the plan allows, wherever it is called from.
func TestNoWayInWithoutAnAllowance(t *testing.T) { // ORG-AC19, ORG-AC21, ORG-AC29
	t.Parallel()
	asksNoLimit.Verify(t)
	saysNoLimit.Verify(t)
	looked := 0
	for _, dir := range astcheck.Folders(t, ".") {
		_, files := astcheck.Package(t, dir)
		for path, f := range files {
			looked++
			if asksNoLimit.Match(f) {
				t.Errorf("ORG-AC19 %s names one of %q, which ask for no limit", path, withoutLimit)
			}
			if saysNoLimit.Match(f) && filepath.ToSlash(path) != "internal/handler/limits.go" {
				t.Errorf("ORG-AC29 %s says by itself that there is no limit: only handler.NoLimits does", path)
			}
		}
	}
	if looked < 100 {
		t.Errorf("%d files were looked at, so this looks in the wrong place", looked)
	}
	have := reflect.TypeFor[*store.Store]()
	for _, name := range withoutLimit {
		if _, there := have.MethodByName(name); there {
			t.Errorf("ORG-AC19 the store still has %s, which asks for no limit", name)
		}
	}
}
