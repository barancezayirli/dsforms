package main

import (
	"go/ast"
	"go/token"
	"slices"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// Three small things were written again and again until the end of phase 1. Each has
// one place now, and a copy of it is named here.

// repeat is such a thing: where a file has it, and in how many places it may stand.
type repeat struct {
	name, instead string
	places        int
	in            func(ast.Node) bool
	is, isNot     map[string]string
}

func (r repeat) sites(f *ast.File) (at []token.Pos) {
	ast.Inspect(f, func(n ast.Node) bool {
		if n != nil && r.in(n) {
			at = append(at, n.Pos())
		}
		return true
	})
	return at
}

// calls says whether a method or function of this name is called in a piece of code.
func calls(n ast.Node, name string) (found bool) {
	ast.Inspect(n, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			switch to := call.Fun.(type) {
			case *ast.SelectorExpr:
				found = found || to.Sel.Name == name
			case *ast.Ident:
				found = found || to.Name == name
			}
		}
		return !found
	})
	return found
}

// named says whether an expression is this name alone.
func named(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

// looksUp: a function that hands on what it read and whether it could, and answers
// both for what is not there and for what can't be read.
func looksUp(n ast.Node) bool {
	f, ok := n.(*ast.FuncDecl)
	if !ok || f.Body == nil || f.Type.Results == nil {
		return false
	}
	results := f.Type.Results.List
	return len(results) == 2 && named(results[1].Type, "bool") && calls(f.Body, "NotFound") && calls(f.Body, "broke")
}

// sortsKeys: the keys of a map are put into a list one by one, which is sorted next.
func sortsKeys(n ast.Node) bool {
	block, ok := n.(*ast.BlockStmt)
	if !ok {
		return false
	}
	for i, stmt := range block.List[:max(0, len(block.List)-1)] {
		loop, ok := stmt.(*ast.RangeStmt)
		if !ok || loop.Key == nil || loop.Value != nil && !named(loop.Value, "_") || len(loop.Body.List) != 1 {
			continue
		}
		add, ok := loop.Body.List[0].(*ast.AssignStmt)
		if !ok || len(add.Rhs) != 1 {
			continue
		}
		call, ok := add.Rhs[0].(*ast.CallExpr)
		if !ok || !named(call.Fun, "append") || len(call.Args) != 2 {
			continue
		}
		if key, ok := loop.Key.(*ast.Ident); !ok || !named(call.Args[1], key.Name) {
			continue
		}
		sort, ok := block.List[i+1].(*ast.ExprStmt)
		if ok && (calls(sort, "Strings") || calls(sort, "Sort") || calls(sort, "SortFunc") || calls(sort, "Slice")) {
			return true
		}
	}
	return false
}

// firstOrNone: the focus belongs on a field when nothing is wrong, or when the first
// mistake is there.
func firstOrNone(n ast.Node) bool {
	or, ok := n.(*ast.BinaryExpr)
	if !ok || or.Op != token.LOR || !calls(or.Y, "First") {
		return false
	}
	none, ok := or.X.(*ast.BinaryExpr)
	return ok && none.Op == token.EQL && calls(none.X, "len")
}

var repeats = []repeat{
	{
		name: "P1 a record is read, or the page says that it is gone or can't be read", instead: "the one helper of internal/handler", places: 1, in: looksUp,
		is: map[string]string{
			"a switch": `package a; func (h H) form(w W, r *R) (Form, bool) { f, err := h.get(); switch { case gone(err): h.NotFound(w, r); case err != nil: h.broke(w, err); default: return f, true }; return Form{}, false }`,
			"two ifs":  `package a; func form(b B, w W, r *R) (*Form, bool) { f, err := get(); if gone(err) { b.NotFound(w, r); return nil, false }; if err != nil { b.broke(w, err); return nil, false }; return f, true }`,
		},
		isNot: map[string]string{
			"one that asks the helper": `package a; func (h H) form(w W, r *R) (Form, bool) { return found(h.Base, w, r, "form", h.Store.GetForm) }`,
			"a page":                   `package a; func (h H) Delete(w W, r *R) { switch err := h.delete(); { case gone(err): h.NotFound(w, r); case err != nil: h.broke(w, err) } }`,
		},
	},
	{
		name: "P6 the keys of a map are collected and sorted by hand", instead: "slices.Sorted(maps.Keys(m))", in: sortsKeys,
		is: map[string]string{
			"by sort":         `package a; func f(m map[string]int) []string { var out []string; for k := range m { out = append(out, k) }; sort.Strings(out); return out }`,
			"by slices":       `package a; func f(m map[string]int) []string { var out []string; for k, _ := range m { out = append(out, k) }; slices.Sort(out); return out }`,
			"inside a branch": `package a; func f(m map[string]int) { if len(m) > 0 { for k := range m { out = append(out, k) }; slices.Sort(out) } }`,
		},
		isNot: map[string]string{
			"by the library":      `package a; func f(m map[string]int) []string { return slices.Sorted(maps.Keys(m)) }`,
			"some of them":        `package a; func f(m map[string]int) { for k := range m { if k != "" { out = append(out, k) } }; slices.Sort(out) }`,
			"what is made of one": `package a; func f(m map[string]int) { for k := range m { out = append(out, "-"+k) }; slices.Sort(out) }`,
		},
	},
	{
		name: "P8 the focus is on a field when nothing is wrong or it is the first mistake", instead: "the one method of mistakes", places: 1, in: firstOrNone,
		is: map[string]string{
			"on a page's data": `package a; func (d D) NameFocus() bool { return len(d.mistakes) == 0 || d.First("name") }`,
			"in a page":        `package a; func f() { x := len(m) == 0 || m.First("name"); use(x) }`,
		},
		isNot: map[string]string{
			"one that asks the method":     `package a; func (d D) NameFocus() bool { return d.FirstOrNone("name") }`,
			"on a mistake, or a new page":  `package a; func (d D) Focus() bool { return d.First("name") || d.New && len(d.mistakes) == 0 }`,
			"nothing there, or not needed": `package a; func f() bool { return len(m) == 0 || m.Off() }`,
		},
	},
}

func TestWhatHasOnePlaceIsNotWrittenAgain(t *testing.T) { // P1, P6, P8
	t.Parallel()
	found := make([][]string, len(repeats))
	for _, folder := range astcheck.Folders(t, ".") {
		fset, files := astcheck.Package(t, folder)
		for _, f := range files {
			for i, r := range repeats {
				for _, at := range r.sites(f) {
					found[i] = append(found[i], fset.Position(at).String())
				}
			}
		}
	}
	for i, r := range repeats {
		astcheck.Detector{Name: r.name, Match: func(f *ast.File) bool { return len(r.sites(f)) > 0 }, Positive: r.is, Negative: r.isNot}.Verify(t)
		if slices.Sort(found[i]); len(found[i]) > r.places {
			t.Errorf("%s: in %d places, and at most %d may do it. Use %s: %q", r.name, len(found[i]), r.places, r.instead, found[i])
		}
	}
}
