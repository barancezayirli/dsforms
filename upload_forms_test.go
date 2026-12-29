package main

import (
	"fmt"
	"go/ast"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// TestUploadFormsReachTheirHandler checks the whole seam an upload crosses, not
// the one link of it that broke last time.
//
// templates/backups.html posted its file as name="backup" while
// BackupHandler.Import read r.FormFile("file"), so database restore failed on
// every use from the Nocturne port (664bfbc) until it was fixed: the operator
// picked a .db, confirmed a prompt saying the change could not be undone, and
// got "No file uploaded."
//
// The handler suite stayed green throughout, because it builds its own multipart
// body and posts "file" — it encoded the handler's half of the contract and
// never the template's, leaving the seam between them owned by nobody.
//
// The first version of this test checked only that a file input's name appeared
// in SOME handler's FormFile call. That closes the reported instance and not the
// mechanism: it goes green again the moment any second upload field exists
// anywhere, and it is blind to the two other ways this same form breaks with the
// same symptom — a missing enctype (the browser posts only the filename) and an
// action pointing at a route that does not accept the post. So each upload form
// is now followed all the way through: enctype, then action to route, then route
// to handler method, then the field name that method actually reads.
func TestUploadFormsReachTheirHandler(t *testing.T) {
	t.Parallel()

	routes := postRoutes(t)
	reads := formFileNamesByMethod(t)

	forms := uploadForms(t)
	if len(forms) == 0 {
		t.Fatal("no upload forms found in templates; the scan is no longer matching them")
	}

	for _, f := range forms {
		where := fmt.Sprintf("templates/%s (form action=%q)", f.file, f.action)

		if !strings.Contains(f.enctype, "multipart/form-data") {
			t.Errorf("%s carries a file input but enctype is %q.\nWithout "+
				"multipart/form-data the browser posts the file NAME as an ordinary "+
				"field and no bytes at all, so FormFile returns ErrMissingFile and the "+
				"operator is told no file was uploaded.", where, f.enctype)
			continue
		}
		if f.field == "" {
			t.Errorf("%s has a file input with no name attribute, so it posts nothing", where)
			continue
		}

		method, ok := routes[normalizePath(strings.TrimPrefix(f.action, "{{$.Root}}"))]
		if !ok {
			t.Errorf("%s posts to a path with no POST route in main.go.\nThe request "+
				"is answered by the router, not the handler — a 405, after the operator "+
				"confirmed the action.", where)
			continue
		}
		if !reads[method][f.field] {
			t.Errorf("%s posts its upload as name=%q, but %s reads %v.\nThe upload "+
				"arrives empty and the operator is told the file is missing.",
				where, f.field, method, slices.Sorted(maps.Keys(reads[method])))
		}
	}
	t.Logf("checked %d upload form(s) against %d POST route(s)", len(forms), len(routes))
}

// uploadForm is one <form> in a template that contains a file input.
type uploadForm struct {
	file, action, enctype, field string
}

func uploadForms(t *testing.T) []uploadForm {
	t.Helper()
	entries, err := templateFS.ReadDir("templates")
	if err != nil {
		t.Fatalf("read templates dir: %v", err)
	}
	formRe := regexp.MustCompile(`(?s)<form\b[^>]*>.*?</form>`)
	fileRe := regexp.MustCompile(`<input[^>]*type="file"[^>]*>`)
	attr := func(tag, name string) string {
		m := regexp.MustCompile(name + `="([^"]*)"`).FindStringSubmatch(tag)
		if m == nil {
			return ""
		}
		return m[1]
	}

	var out []uploadForm
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		body, err := templateFS.ReadFile("templates/" + e.Name())
		if err != nil {
			t.Fatalf("read %s: %v", e.Name(), err)
		}
		for _, form := range formRe.FindAllString(string(body), -1) {
			input := fileRe.FindString(form)
			if input == "" {
				continue
			}
			openTag := form[:strings.Index(form, ">")+1]
			out = append(out, uploadForm{
				file:    e.Name(),
				action:  attr(openTag, "action"),
				enctype: attr(openTag, "enctype"),
				field:   attr(input, "name"),
			})
		}
	}
	return out
}

// postRoutes maps each POST route pattern in main.go to the handler method bound
// to it, as "TypeName.MethodName".
func postRoutes(t *testing.T) map[string]string {
	t.Helper()
	_, files := astcheck.Package(t, ".")

	// Handler variable -> type name, from `x := &handler.XHandler{...}`.
	varType := map[string]string{}
	for _, f := range files {
		local := astcheck.ImportedAs(f, handlerPkg)
		if len(local) == 0 {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			as, ok := n.(*ast.AssignStmt)
			if !ok || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
				return true
			}
			name, ok := as.Lhs[0].(*ast.Ident)
			if !ok {
				return true
			}
			rhs := as.Rhs[0]
			if u, ok := rhs.(*ast.UnaryExpr); ok {
				rhs = u.X
			}
			lit, ok := rhs.(*ast.CompositeLit)
			if !ok {
				return true
			}
			if sel, ok := lit.Type.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && local[id.Name] {
					varType[name.Name] = sel.Sel.Name
				}
			}
			return true
		})
	}

	out := map[string]string{}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Post" {
				return true
			}
			pat, ok := call.Args[0].(*ast.BasicLit)
			if !ok {
				return true
			}
			path, err := strconv.Unquote(pat.Value)
			if err != nil {
				return true
			}
			h, ok := call.Args[1].(*ast.SelectorExpr)
			if !ok {
				return true
			}
			recv, ok := h.X.(*ast.Ident)
			if !ok {
				return true
			}
			if typ, ok := varType[recv.Name]; ok {
				out[normalizePath(path)] = typ + "." + h.Sel.Name
			}
			return true
		})
	}
	if len(out) == 0 {
		t.Fatal("found no POST routes in main.go; the scan is no longer matching them")
	}
	return out
}

// formFileNamesByMethod maps "TypeName.MethodName" to the names of the files that the method
// reads: with FormFile, or part by part, where it compares FormName() with the name. What it calls
// in its package reads for it.
func formFileNamesByMethod(t *testing.T) map[string]map[string]bool {
	t.Helper()
	_, files := astcheck.Package(t, "internal/handler")

	// By the name of a function, or by "TypeName.MethodName". What is called is known by its bare name.
	named, calls, methods := map[string][]string{}, map[string][]string{}, map[string]bool{}
	called := map[string][]string{} // the keys that a bare name may be
	for _, f := range files {
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			name := fn.Name.Name
			if fn.Recv != nil && len(fn.Recv.List) == 1 {
				typ := fn.Recv.List[0].Type
				if star, ok := typ.(*ast.StarExpr); ok {
					typ = star.X
				}
				if id, ok := typ.(*ast.Ident); ok {
					name = id.Name + "." + name
					methods[name] = true
				}
			}
			called[fn.Name.Name] = append(called[fn.Name.Name], name)
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				var said ast.Expr
				switch n := n.(type) {
				case *ast.CallExpr:
					calls[name] = append(calls[name], calledName(n))
					if calledName(n) == "FormFile" && len(n.Args) == 1 {
						said = n.Args[0]
					}
				case *ast.BinaryExpr:
					if call, ok := n.X.(*ast.CallExpr); ok && calledName(call) == "FormName" {
						said = n.Y
					}
				}
				if lit, ok := said.(*ast.BasicLit); ok {
					if file, err := strconv.Unquote(lit.Value); err == nil {
						named[name] = append(named[name], file)
					}
				}
				return true
			})
		}
	}
	if len(named) == 0 {
		t.Fatal("found nothing in internal/handler that reads a file; the scan is no longer matching it")
	}
	out := map[string]map[string]bool{}
	for method := range methods {
		out[method] = map[string]bool{}
		readers := []string{method}
		for _, name := range calls[method] {
			readers = append(readers, called[name]...)
		}
		for _, reader := range readers {
			for _, file := range named[reader] {
				out[method][file] = true
			}
		}
	}
	return out
}

func calledName(call *ast.CallExpr) string {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return fun.Name
	case *ast.SelectorExpr:
		return fun.Sel.Name
	}
	return ""
}

// normalizePath reduces a template action and a chi route pattern to a common
// form, so `/admin/forms/{{.Form.ID}}/x` and `/admin/forms/{id}/x` compare equal.
func normalizePath(p string) string {
	p = regexp.MustCompile(`\{\{[^}]*\}\}`).ReplaceAllString(p, "{}")
	p = regexp.MustCompile(`\{[^{}]+\}`).ReplaceAllString(p, "{}")
	return strings.TrimSuffix(p, "/")
}
