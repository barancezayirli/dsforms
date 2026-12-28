package astcheck

import (
	"go/ast"
	"go/token"
	"maps"
	"slices"
	"strings"
	"testing"
)

// Func is what a function of a package does, with all of that package that it calls or names.
type Func struct {
	Texts []string        // the strings written out in there
	Calls map[string]bool // the names of what is called in there, a method's without its type
}

// Within is that of each function of the package in dir, tests aside, by "Name" or
// "Type.Name". Whom a call reaches is told by the name alone, so of two methods of one name both
// count: it may say too much of a function, and never too little.
func Within(t *testing.T, dir string) map[string]Func {
	t.Helper()
	_, files := Package(t, dir)
	return within(slices.Collect(maps.Values(files)))
}

func within(files []*ast.File) map[string]Func {
	type own struct {
		Func
		names map[string]bool // whatever is named in there
	}
	of, called := map[string]own{}, map[string][]string{} // by the whole name, and those by the name alone
	ofPackage := map[*ast.Object]bool{}
	for _, f := range files {
		for _, o := range f.Scope.Objects {
			ofPackage[o] = true
		}
	}
	add := func(f *ast.File, name string, n ast.Node, alone string) {
		o := own{Func{Strings(n), map[string]bool{}}, map[string]bool{}}
		elsewhere := map[*ast.Ident]bool{} // the name of a field, or of something of another package
		ast.Inspect(n, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.KeyValueExpr:
				if key, ok := n.Key.(*ast.Ident); ok {
					elsewhere[key] = true
				}
			case *ast.SelectorExpr:
				if of, ok := n.X.(*ast.Ident); ok && of.Obj == nil && imported(f, of.Name) {
					elsewhere[n.Sel] = true
				}
			case *ast.Ident:
				// Else it is a variable of the function's own.
				if !elsewhere[n] && (n.Obj == nil || ofPackage[n.Obj]) {
					o.names[n.Name] = true
				}
			case *ast.CallExpr:
				switch fun := n.Fun.(type) {
				case *ast.Ident:
					o.Calls[fun.Name] = true
				case *ast.SelectorExpr:
					o.Calls[fun.Sel.Name] = true
				}
			}
			return true
		})
		of[name] = o
		called[alone] = append(called[alone], name)
	}
	funcs := map[string]bool{}
	for _, f := range files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Body != nil {
					funcs[FuncName(d)] = true
					add(f, FuncName(d), d.Body, d.Name.Name)
				}
			case *ast.GenDecl: // a query can stand in a constant
				for _, s := range d.Specs {
					if v, ok := s.(*ast.ValueSpec); ok && d.Tok != token.IMPORT {
						for _, id := range v.Names {
							add(f, "="+id.Name, v, id.Name)
						}
					}
				}
			}
		}
	}
	out := map[string]Func{}
	for name := range funcs {
		all := Func{Calls: map[string]bool{}}
		seen := map[string]bool{name: true}
		for next := []string{name}; len(next) > 0; next = next[1:] {
			o := of[next[0]]
			all.Texts = append(all.Texts, o.Texts...)
			maps.Copy(all.Calls, o.Calls)
			for id := range o.names {
				for _, to := range called[id] {
					if !seen[to] {
						seen[to] = true
						next = append(next, to)
					}
				}
			}
		}
		out[name] = all
	}
	return out
}

// imported says that a file knows a package under this name.
func imported(f *ast.File, name string) bool {
	return slices.ContainsFunc(f.Imports, func(i *ast.ImportSpec) bool {
		path := strings.Trim(i.Path.Value, `"`)
		return i.Name != nil && i.Name.Name == name || i.Name == nil && path[strings.LastIndex(path, "/")+1:] == name
	})
}

// FuncName is "Name" of a function, and "Type.Name" of a method.
func FuncName(d *ast.FuncDecl) string {
	if d.Recv == nil || len(d.Recv.List) == 0 {
		return d.Name.Name
	}
	on := d.Recv.List[0].Type
	if star, ok := on.(*ast.StarExpr); ok {
		on = star.X
	}
	if of, ok := on.(*ast.IndexExpr); ok {
		on = of.X
	}
	if id, ok := on.(*ast.Ident); ok {
		return id.Name + "." + d.Name.Name
	}
	return d.Name.Name
}
