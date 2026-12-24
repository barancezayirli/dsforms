package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// Three small things were written again and again until the end of phase 1. Each has
// one place now, and a copy of it is named here.

// repeat is such a thing: where a file has it, and in how many places it may stand.
type repeat struct {
	name, instead string
	places        int // no more, and no less: what is found nowhere is no longer known here
	in            func(ast.Node, types.Info) bool
	is, isNot     map[string]string
}

func (r repeat) sites(f *ast.File, known types.Info) (at []token.Pos) {
	ast.Inspect(f, func(n ast.Node) bool {
		if n != nil && r.in(n, known) {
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
func looksUp(n ast.Node, _ types.Info) bool {
	f, ok := n.(*ast.FuncDecl)
	if !ok || f.Body == nil || f.Type.Results == nil {
		return false
	}
	results := f.Type.Results.List
	return len(results) == 2 && named(results[1].Type, "bool") && calls(f.Body, "NotFound") && (calls(f.Body, "Broke") || calls(f.Body, "broke"))
}

// sortsKeys: the keys of a map are put one by one into a list that is empty, which is
// sorted next. It never stops other code, and so it misses a map whose type another
// package declares, and a list that is made outside the block of the loop.
func sortsKeys(n ast.Node, known types.Info) bool {
	block, ok := n.(*ast.BlockStmt)
	if !ok {
		return false
	}
	for i, stmt := range block.List[:max(0, len(block.List)-1)] {
		loop, ok := stmt.(*ast.RangeStmt)
		if !ok || loop.Value != nil && !named(loop.Value, "_") || len(loop.Body.List) != 1 {
			continue
		}
		key, ok := loop.Key.(*ast.Ident)
		if !ok || !isMap(known.Types[loop.X].Type) {
			continue
		}
		add, ok := loop.Body.List[0].(*ast.AssignStmt)
		if !ok || len(add.Lhs) != 1 || len(add.Rhs) != 1 {
			continue
		}
		list, isName := add.Lhs[0].(*ast.Ident)
		call, isCall := add.Rhs[0].(*ast.CallExpr)
		if !isName || !isCall || !named(call.Fun, "append") || len(call.Args) != 2 || !named(call.Args[0], list.Name) || !named(call.Args[1], key.Name) {
			continue
		}
		sort, ok := block.List[i+1].(*ast.ExprStmt)
		if !ok || !(calls(sort, "Strings") || calls(sort, "Sort") || calls(sort, "SortFunc") || calls(sort, "Slice")) {
			continue
		}
		if args := sort.X.(*ast.CallExpr).Args; len(args) > 0 && named(args[0], list.Name) && isEmpty(block.List[:i], list.Name) {
			return true
		}
	}
	return false
}

func isMap(t types.Type) bool {
	if t == nil {
		return false
	}
	_, ok := t.Underlying().(*types.Map)
	return ok
}

// isEmpty says whether the last of these statements that has the list in it makes it,
// with nothing in it.
func isEmpty(before []ast.Stmt, list string) bool {
	for _, stmt := range slices.Backward(before) {
		used := false
		ast.Inspect(stmt, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			used = used || ok && id.Name == list
			return !used
		})
		if !used {
			continue
		}
		var made ast.Expr
		switch stmt := stmt.(type) {
		case *ast.DeclStmt:
			var specs []ast.Spec
			if decl, ok := stmt.Decl.(*ast.GenDecl); ok {
				specs = decl.Specs
			}
			for _, spec := range specs {
				if v, ok := spec.(*ast.ValueSpec); ok && len(v.Names) == 1 && v.Names[0].Name == list {
					if len(v.Values) == 0 {
						return true
					}
					made = v.Values[0]
				}
			}
		case *ast.AssignStmt:
			if len(stmt.Lhs) == 1 && len(stmt.Rhs) == 1 && named(stmt.Lhs[0], list) {
				made = stmt.Rhs[0]
			}
		}
		switch made := made.(type) {
		case *ast.CompositeLit:
			return len(made.Elts) == 0
		case *ast.CallExpr:
			if named(made.Fun, "make") && len(made.Args) > 1 {
				size, ok := made.Args[1].(*ast.BasicLit)
				return ok && size.Value == "0"
			}
		}
		return false
	}
	return false
}

// firstOrNone: the focus belongs on a field when nothing is wrong, or when the first
// mistake is there.
func firstOrNone(n ast.Node, _ types.Info) bool {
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
			"a switch": `package a; func (h H) form(w W, r *R) (Form, bool) { f, err := h.get(); switch { case gone(err): h.NotFound(w, r); case err != nil: h.Broke(w, err); default: return f, true }; return Form{}, false }`,
			"two ifs":  `package a; func form(b B, w W, r *R) (*Form, bool) { f, err := get(); if gone(err) { b.NotFound(w, r); return nil, false }; if err != nil { b.broke(w, err); return nil, false }; return f, true }`,
		},
		isNot: map[string]string{
			"one that asks the helper": `package a; func (h H) form(w W, r *R) (Form, bool) { return found(h.Base, w, r, "form", h.Store.GetForm) }`,
			"a page":                   `package a; func (h H) Delete(w W, r *R) { switch err := h.delete(); { case gone(err): h.NotFound(w, r); case err != nil: h.Broke(w, err) } }`,
		},
	},
	{
		name: "P6 the keys of a map are collected and sorted by hand", instead: "slices.Sorted(maps.Keys(m))", in: sortsKeys,
		is: map[string]string{
			"by sort":           `package a; func f(m map[string]int) []string { var out []string; for k := range m { out = append(out, k) }; sort.Strings(out); return out }`,
			"by slices":         `package a; func f(m map[string]int) []string { var out []string; for k, _ := range m { out = append(out, k) }; slices.Sort(out); return out }`,
			"inside a branch":   `package a; func f(m map[string]int) { if len(m) > 0 { var out []string; for k := range m { out = append(out, k) }; slices.Sort(out) } }`,
			"with room for all": `package a; func f(m map[string]int) { out := make([]string, 0, len(m)); for k := range m { out = append(out, k) }; slices.Sort(out) }`,
			"of a field":        `package a; type T struct{ m map[string]int }; func (t T) f() { out := []string{}; use(t); for k := range t.m { out = append(out, k) }; sort.Strings(out) }`,
		},
		isNot: map[string]string{
			"by the library":            `package a; func f(m map[string]int) []string { return slices.Sorted(maps.Keys(m)) }`,
			"some of them":              `package a; func f(m map[string]int) { var out []string; for k := range m { if k != "" { out = append(out, k) } }; slices.Sort(out) }`,
			"what is made of one":       `package a; func f(m map[string]int) { var out []string; for k := range m { out = append(out, "-"+k) }; slices.Sort(out) }`,
			"what comes in":             `package a; func f(c chan string) { var out []string; for k := range c { out = append(out, k) }; slices.Sort(out) }`,
			"the lines of a text":       `package a; import "strings"; func f(s string) { var out []string; for k := range strings.Lines(s) { out = append(out, k) }; slices.Sort(out) }`,
			"what comes from elsewhere": `package a; import "iter"; func f(s iter.Seq[string]) { var out []string; for k := range s { out = append(out, k) }; slices.Sort(out) }`,
			"beside what is there":      `package a; func f(m map[string]int) { out := []string{"all"}; for k := range m { out = append(out, k) }; slices.Sort(out) }`,
			"beside what came before":   `package a; func f(m map[string]int) { var out []string; out = append(out, "all"); for k := range m { out = append(out, k) }; slices.Sort(out) }`,
			"beside what was given":     `package a; func f(m map[string]int, out []string) { for k := range m { out = append(out, k) }; slices.Sort(out) }`,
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
	astcheck.Declared(t, ".", handlerPkg+".NotFound", handlerPkg+".Broke", ownModule+"internal/hosted.broke", handlerPkg+".First")
	found := make([][]string, len(repeats))
	for _, folder := range astcheck.Folders(t, ".") {
		fset, files := astcheck.Package(t, folder)
		known := astcheck.Types(fset, slices.Collect(maps.Values(files))...)
		for _, f := range files {
			for i, r := range repeats {
				for _, at := range r.sites(f, known) {
					found[i] = append(found[i], fset.Position(at).String())
				}
			}
		}
	}
	for i, r := range repeats {
		has := func(f *ast.File) bool {
			alone := token.NewFileSet()
			alone.AddFile("fixture.go", int(f.FileStart), int(f.FileEnd-f.FileStart))
			return len(r.sites(f, astcheck.Types(alone, f))) > 0
		}
		astcheck.Detector{Name: r.name, Match: has, Positive: r.is, Negative: r.isNot}.Verify(t)
		if slices.Sort(found[i]); len(found[i]) != r.places {
			t.Errorf("%s: in %d places, want %d. More are to use %s; with fewer, this no longer knows it: %q", r.name, len(found[i]), r.places, r.instead, found[i])
		}
	}
}
