package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// That no place takes one value of what a visitor sent and leaves the others (T57 of phase 5; TAG-R14,
// design E23 and E24): fields.Joined says what is kept of them, and fields.First of an address. It is looked for in every function that a
// message or a sign-up comes through in internal/handler, found from the two that answer them by who
// calls whom, so that a helper that is new is looked at too, and in all of the packages that judge it.

// takesVisitors are the functions that are given what a visitor sent.
var takesVisitors = []string{"SubmitHandler.Handle", "WaitlistSubmitHandler.Handle", "ReadAhead"}

// mayTakeOne are the places there that take one, by package, function and what is written, each with
// why nothing is lost by it.
var mayTakeOne = map[string]string{
	`handler redirectTarget: r.FormValue("_redirect")`: "a name of ours, of which the first counts (E24)",
	`handler sentKey: r.PostForm.Get(fields.SentKey)`:  "a name of ours, of which the first counts (E24)",
	`handler respondSuccess: thanks[0]`:                "what the function itself may be given",
	`handler Confirm: leave[0]`:                        "what the function itself may be given",
	`handler ExtractIP: parts[0]`:                      "the computers that a request came through",
	`fields Joined: values[0]`:                         "the rule itself: one that stands alone",
	`fields Rules.Judge: names[0]`:                     "the one spelling that a name was sent in",
	`fields Rules.Apart: names[0]`:                     "the one spelling that a name was sent in",
	`fields Rules.Files: names[0]`:                     "the one spelling that a name was sent in",
}

// takesOne are the places in a function that take one value of several: by its number, from an end, or by
// a method that gives the first. A header has one value.
func takesOne(fn ast.Node) (out []string) {
	number := func(e ast.Expr) bool {
		text, ok := e.(*ast.BasicLit)
		if ok {
			return text.Kind == token.INT
		}
		sum, ok := e.(*ast.BinaryExpr) // len(values)-1
		if !ok || sum.Op != token.SUB {
			return false
		}
		call, ok := sum.X.(*ast.CallExpr)
		return ok && types.ExprString(call.Fun) == "len"
	}
	ast.Inspect(fn, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.IndexExpr:
			if number(n.Index) {
				out = append(out, types.ExprString(n))
			}
		case *ast.SliceExpr:
			// values[:0] takes none.
			if n.High != nil && number(n.High) && types.ExprString(n.High) != "0" || n.Low != nil && number(n.Low) {
				out = append(out, types.ExprString(n))
			}
		case *ast.SelectorExpr:
			one := slices.Contains([]string{"FormValue", "PostFormValue"}, n.Sel.Name)
			if n.Sel.Name == "Get" {
				from, _ := n.X.(*ast.SelectorExpr)
				one = from == nil || from.Sel.Name != "Header"
			}
			if one {
				out = append(out, types.ExprString(n))
			}
		case *ast.CallExpr:
			if of, ok := n.Fun.(*ast.SelectorExpr); ok && slices.Contains([]string{"FormValue", "PostFormValue", "Get"}, of.Sel.Name) {
				if found := takesOne(of); len(found) > 0 { // with what it is asked for
					out = append(out, types.ExprString(n))
					for _, arg := range n.Args {
						out = append(out, takesOne(arg)...)
					}
					return false
				}
			}
		}
		return true
	})
	return out
}

// ledTo are these functions of a package and all of it that they lead to, by their names. A method is
// known by its type, so that another one of the same name is not taken for it.
func ledTo(t *testing.T, fset *token.FileSet, files []*ast.File, from ...string) map[string]*ast.FuncDecl {
	t.Helper()
	at, all := map[token.Pos]*ast.FuncDecl{}, map[string]*ast.FuncDecl{}
	for _, f := range files {
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Body != nil {
				at[fn.Name.Pos()], all[astcheck.FuncName(fn)] = fn, fn
			}
		}
	}
	uses, out := astcheck.Types(fset, files...).Uses, map[string]*ast.FuncDecl{}
	var todo []*ast.FuncDecl
	for _, name := range from {
		if all[name] == nil {
			t.Fatalf("there is no function %s any more, so whatever takes its place is not looked at", name)
		}
		todo = append(todo, all[name])
	}
	for len(todo) > 0 {
		fn := todo[0]
		todo = todo[1:]
		if out[astcheck.FuncName(fn)] != nil {
			continue
		}
		out[astcheck.FuncName(fn)] = fn
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && uses[id] != nil {
				if to := at[uses[id].Pos()]; to != nil {
					todo = append(todo, to)
				}
			}
			return true
		})
	}
	return out
}

func TestNoPlaceTakesOneOfTheValuesThatWereSent(t *testing.T) { // TAG-R14, E23, E24
	t.Parallel()
	const here = "package handler\n"
	astcheck.Detector{
		Name:  "a place that takes one of several values",
		Match: func(f *ast.File) bool { return len(takesOne(f)) > 0 },
		Positive: map[string]string{
			"the first":              here + `func f() { for name, values := range r.PostForm { data[name] = values[0] } }`,
			"the first by its name":  here + `func f() { return r.PostForm["email"][0] }`,
			"the first that is made": here + `func f() { return posted.Values[names[0]][0] }`,
			"the last":               here + `func f() { return values[len(values)-1] }`,
			"the first alone":        here + `func f() { return strings.Join(values[:1], "") }`,
			"by the form":            here + `func f() { return r.FormValue(trap) }`,
			"by the body":            here + `func f() { return strings.TrimSpace(r.PostFormValue("email")) }`,
			"by the values":          here + `func f() { return r.PostForm.Get("email") }`,
			"by values under a name": here + `func f() { sent := r.Form; return sent.Get("email") }`,
			"handed on":              here + `func f() { return each(names, r.FormValue) }`,
		},
		Negative: map[string]string{
			"a header":     here + `func f() { return r.Header.Get("Accept") + part.Header.Get("Content-Type") }`,
			"all of them":  here + `func f() { for name, values := range r.PostForm { data[name] = fields.Joined(values) } }`,
			"none of them": here + `func f() { return append(values[:0:0], all...) }`,
			"by a name":    here + `func f() { return r.PostForm["email"], data["email"] }`,
			"one more":     here + `func f() { return header[i], text[i+1:], text[:n] }`,
		},
	}.Verify(t)

	// Who calls whom: a method by its type, a function that is handed on, and nothing else.
	fset := token.NewFileSet()
	made, err := parser.ParseFile(fset, "fixture.go", here+`
type a struct{ b }
type b struct{}
type other struct{}
func (x *a) Handle() { x.reads(); each(handed) }
func (b) reads() { deep() }
func (other) reads() { never() }
func each(do func()) {}
func handed() {}
func deep() {}
func never() {}`, 0)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for name := range ledTo(t, fset, []*ast.File{made}, "a.Handle") {
		names = append(names, name)
	}
	slices.Sort(names)
	if got := strings.Join(names, " "); got != "a.Handle b.reads deep each handed" {
		t.Fatalf("a.Handle leads to %s", got)
	}

	seen := map[string]bool{}
	for dir, from := range map[string][]string{"internal/handler": takesVisitors, "internal/fields": nil, "internal/screen": nil, "internal/screen/internal/addr": nil} {
		fset, files := astcheck.Package(t, dir)
		var all []*ast.File
		for _, f := range files {
			all = append(all, f)
			for _, d := range f.Decls {
				if fn, ok := d.(*ast.FuncDecl); ok && dir != "internal/handler" {
					from = append(from, astcheck.FuncName(fn))
				}
			}
		}
		for name, fn := range ledTo(t, fset, all, from...) {
			seen[name] = true
			for _, one := range takesOne(fn.Body) {
				place := path.Base(dir) + " " + name + ": " + one
				if mayTakeOne[place] == "" {
					t.Errorf("TAG-R14 %s: %s takes one value, and what a visitor sent beside it is lost or not checked: ask fields.Joined, for an address fields.First, or go through all of them", fset.Position(fn.Pos()).Filename, place)
				}
			}
		}
	}
	for _, name := range []string{"SubmitHandler.accept", "trapped", "readPost", "readParts", "readJSON", "redirectTarget", "Rules.Judge", "Joined", "First"} {
		if !seen[name] {
			t.Errorf("%s is not looked at, so this looks at too little", name)
		}
	}
}
