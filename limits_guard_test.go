package main

import (
	"go/ast"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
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
	astcheck.Declared(t, ".", storePkg+".NoLimit")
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

// throughLimits are what takes a place of the plan or gives one back.
var throughLimits = map[string]string{"CreateForm": "Make", "CreateWaitlist": "Make", "DeleteForm": "Delete", "DeleteWaitlist": "Delete"}

// roundLimits finds code that makes or deletes a form or waitlist outside Limits.Make and
// Limits.Delete.
var roundLimits = astcheck.Detector{
	Name: "a form or waitlist made or deleted beside the Limits",
	Match: func(f *ast.File) (found bool) {
		inside := map[ast.Node]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			by, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if of, ok := by.X.(*ast.SelectorExpr); ok && of.Sel.Name == "Limits" {
				for _, arg := range call.Args {
					ast.Inspect(arg, func(n ast.Node) bool {
						if sel, ok := n.(*ast.SelectorExpr); ok && throughLimits[sel.Sel.Name] == by.Sel.Name {
							inside[sel] = true
						}
						return true
					})
				}
			}
			return true
		})
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			found = found || ok && throughLimits[sel.Sel.Name] != "" && !inside[sel]
			return !found
		})
		return found
	},
	Positive: map[string]string{
		"a form by itself":         "package p\nfunc f(h H) { h.Store.CreateForm(x) }",
		"a waitlist after it":      "package p\nfunc f(h H) { h.Limits.Make(true, id, nop); h.Store.CreateWaitlist(x) }",
		"deleted in the wrong one": "package p\nfunc f(h H) { h.Limits.Make(false, id, func() error { return h.Store.DeleteForm(id) }) }",
	},
	Negative: map[string]string{
		"made":                     "package p\nfunc f(h H) { h.Limits.Make(false, id, func() error { return h.Store.CreateForm(x) }) }",
		"deleted":                  "package p\nfunc f(s S) { s.opts.Limits.Delete(id, func() error { return s.store.DeleteWaitlist(id) }) }",
		"a method of an interface": "package p\ntype S interface { CreateForm(f F) error }",
	},
}

// givesLimits finds code that says itself what is allowed: an install's NoLimits, or an
// Allowance with numbers of its own.
var givesLimits = astcheck.Detector{
	Name: "NoLimits or store.Allow",
	Match: func(f *ast.File) (found bool) {
		local := astcheck.ImportedAs(f, storePkg)
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.Ident:
				found = found || n.Name == "NoLimits"
			case *ast.SelectorExpr:
				id, ok := n.X.(*ast.Ident)
				found = found || ok && local[id.Name] && n.Sel.Name == "Allow"
			}
			return !found
		})
		return found
	},
	Positive: map[string]string{
		"in its own package": "package handler\nfunc f(h *H) { if h.Limits == nil { h.Limits = NoLimits{} } }",
		"in another":         "package p\nvar a = handler.NoLimits{}",
		"numbers":            "package p\nimport db \"" + storePkg + "\"\nvar a = db.Allow(now, 1, 1, 1)",
	},
	Negative: map[string]string{
		"asked": "package p\nimport \"" + storePkg + "\"\nfunc f(h H) store.Allowance { return h.Limits.Allowance() }",
	},
}

// TestOnlyWhoeverMakesTheProgramSaysTheLimits: a handler or a tool, also one that is added
// later, asks the Limits it was given. It has none to fall back on, and no way round them.
func TestOnlyWhoeverMakesTheProgramSaysTheLimits(t *testing.T) { // ORG-AC17, ORG-AC19, ORG-AC29
	t.Parallel()
	roundLimits.Verify(t)
	givesLimits.Verify(t)
	for name, by := range throughLimits {
		astcheck.Declared(t, ".", storePkg+"."+name, handlerPkg+"."+by)
	}
	says := map[string]bool{ // where it is said, and must be
		"main.go":                    false,
		"internal/handler/limits.go": false,
		"internal/plan/plan.go":      false,
		"internal/hosted/limits.go":  false,
	}
	made := 0
	for _, dir := range astcheck.Folders(t, ".") {
		_, files := astcheck.Package(t, dir)
		for path, f := range files {
			path = filepath.ToSlash(path)
			if givesLimits.Match(f) {
				if _, may := says[path]; !may {
					t.Errorf("ORG-AC29 %s says itself what is allowed; it is to ask the Limits it was given", path)
				}
				says[path] = true
			}
			if strings.HasPrefix(path, "internal/handler/") || strings.HasPrefix(path, "internal/mcpserver/") || strings.HasPrefix(path, "internal/hosted/") {
				made++
				if roundLimits.Match(f) {
					t.Errorf("ORG-AC17 %s makes or deletes a form or waitlist beside Limits.Make and Limits.Delete", path)
				}
			}
		}
	}
	for path, found := range says {
		if !found {
			t.Errorf("%s says nothing of limits any more, so this looks in the wrong place", path)
		}
	}
	if made < 20 {
		t.Errorf("%d files of handlers and tools were looked at", made)
	}
}

// TestTheAgentsToolsAreGivenTheLimits: mcpserver.Options without Limits builds, and breaks
// at the first tool that asks.
func TestTheAgentsToolsAreGivenTheLimits(t *testing.T) { // ORG-AC29
	t.Parallel()
	_, files := astcheck.Package(t, ".")
	found := 0
	for path, f := range files {
		local := astcheck.ImportedAs(f, "github.com/barancezayirli/formward/internal/mcpserver")
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			typ, ok := lit.Type.(*ast.SelectorExpr)
			if !ok || typ.Sel.Name != "Options" {
				return true
			}
			if id, ok := typ.X.(*ast.Ident); !ok || !local[id.Name] {
				return true
			}
			found++
			given := false
			for _, elt := range lit.Elts {
				if kv, ok := elt.(*ast.KeyValueExpr); ok {
					key, _ := kv.Key.(*ast.Ident)
					val, isName := kv.Value.(*ast.Ident)
					given = given || key != nil && key.Name == "Limits" && (!isName || val.Name != "nil")
				}
			}
			if !given {
				t.Errorf("ORG-AC29 %s makes the tools of agents without Limits", path)
			}
			return true
		})
	}
	if found == 0 {
		t.Error("nothing here makes the tools of agents, so this looks in the wrong place")
	}
}
