// Package astcheck is the shared machinery behind this repo's AST guards.
//
// Several tests here assert structural properties the compiler will not: that no
// handler holds the concrete store, that every storage field is wired, that every
// submission read uses the shared column list. Each one parses Go source, walks
// it looking for a shape, and fails when it finds one.
//
// Each one also used to do that from scratch. There were six hand-rolled
// parser.Parse call sites across five files, three separate copies of "parse this
// package's non-test files", and two copies of "what is this package imported
// as" — which had drifted: one returned every local name, the other returned only
// the first, and a file may legally import one package twice. That second version
// let `import st ".../store"` reinstate *store.Store with the whole suite green.
// Two copies of a matcher is how one of them silently stops matching.
//
// The other half of the problem is that a scan reporting "inspected 47 structs"
// cannot distinguish "found nothing" from "no longer looks for anything". Count
// floors measure the denominator; they are blind to a predicate that has died.
// Verify is the answer: it runs a detector against sources that must trip it and
// sources that must not, so the detector itself is tested rather than trusted.
//
// It imports testing because it exists only for tests. Nothing outside a _test.go
// file imports it, so it is never linked into the binary.
package astcheck

import (
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Package parses the non-test Go files in dir.
func Package(t *testing.T, dir string) (*token.FileSet, map[string]*ast.File) {
	t.Helper()
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, func(fi fs.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatalf("astcheck: parsing %s: %v", dir, err)
	}
	files := map[string]*ast.File{}
	for _, pkg := range pkgs {
		for path, f := range pkg.Files {
			files[path] = f
		}
	}
	if len(files) == 0 {
		t.Fatalf("astcheck: parsed no source files in %s", dir)
	}
	return fset, files
}

// Types is what the files of one package say of its expressions: the value of a
// constant, the type of whatever the package itself declares, and what each name there
// stands for. What is imported is not looked up, so anything that comes from there has no
// type here.
func Types(fset *token.FileSet, files ...*ast.File) types.Info {
	found := types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}}
	_, _ = (&types.Config{Error: func(error) {}}).Check("checked", fset, files, &found)
	return found
}

// Constants are the constants of a type the package in dir declares, tests aside:
// name to value. The type is asked of the compiler's own check, so it finds one in a
// block, one beside others and one written as a conversion alike.
func Constants(t *testing.T, dir, typ string) map[string]string {
	t.Helper()
	fset, files := Package(t, dir)
	checked, _ := (&types.Config{Error: func(error) {}}).Check("checked", fset, slices.Collect(maps.Values(files)), nil)
	out := map[string]string{}
	for _, name := range checked.Scope().Names() {
		c, ok := checked.Scope().Lookup(name).(*types.Const)
		if !ok || c.Val().Kind() != constant.String {
			continue
		}
		if named, ok := c.Type().(*types.Named); ok && named.Obj().Name() == typ {
			out[name] = constant.StringVal(c.Val())
		}
	}
	if len(out) == 0 {
		t.Fatalf("astcheck: %s declares no text constant of the type %s", dir, typ)
	}
	return out
}

// Folders is every folder below root with code of the program in it: tests, what
// they read, and what is hidden aside.
func Folders(t *testing.T, root string) (out []string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		if name := d.Name(); path != root && (strings.HasPrefix(name, ".") || slices.Contains([]string{"node_modules", "testdata", "planning", "work", "e2e"}, name)) {
			return fs.SkipDir
		}
		entries, err := os.ReadDir(path)
		if slices.ContainsFunc(entries, func(e fs.DirEntry) bool {
			return strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go")
		}) {
			out = append(out, path)
		}
		return err
	})
	if err != nil {
		t.Fatalf("astcheck: %v", err)
	}
	return out
}

// Strings are the strings written out in a piece of code, imports aside.
func Strings(n ast.Node) (out []string) {
	ast.Inspect(n, func(n ast.Node) bool {
		if _, ok := n.(*ast.ImportSpec); ok {
			return false
		}
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if text, err := strconv.Unquote(lit.Value); err == nil {
				out = append(out, text)
			}
		}
		return true
	})
	return out
}

// module is what the import path of each package of this program begins with.
const module = "github.com/barancezayirli/formward/"

// Declared fails for each of these names, written as its import path has it and ".Open",
// that the package declares no more: a function, a method, a type, a field, a constant or
// a variable. A matcher that waits for a name of the program finds nothing once that has
// another one, and its fixtures, which have the name as well, can't tell. root is the folder
// of the whole program.
func Declared(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, name := range undeclared(t, root, names) {
		t.Errorf("nothing is called %s any more, so what watches for it sees nothing. Give it the name that this has now.", name)
	}
}

func undeclared(t *testing.T, root string, names []string) (gone []string) {
	t.Helper()
	for _, full := range names {
		dot := strings.LastIndex(full, ".")
		folder, ours := strings.CutPrefix(full[:max(dot, 0)], module)
		if !ours {
			t.Fatalf("astcheck: %q is no name of a package of %s", full, module)
		}
		if _, err := os.Stat(filepath.Join(root, folder)); err != nil {
			gone = append(gone, full)
			continue
		}
		_, files := Package(t, filepath.Join(root, folder))
		there := false
		for _, f := range files {
			ast.Inspect(f, func(n ast.Node) bool {
				var ids []*ast.Ident
				switch n := n.(type) {
				case *ast.BlockStmt, *ast.FuncType:
					return false // the names in there are nobody else's
				case *ast.FuncDecl:
					ids = []*ast.Ident{n.Name}
				case *ast.TypeSpec:
					ids = []*ast.Ident{n.Name}
				case *ast.ValueSpec:
					ids = n.Names
				case *ast.Field:
					ids = n.Names
				}
				there = there || slices.ContainsFunc(ids, func(id *ast.Ident) bool { return id.Name == full[dot+1:] })
				return !there
			})
		}
		if !there {
			gone = append(gone, full)
		}
	}
	return gone
}

// File parses one source string, for fixtures.
func File(t *testing.T, src string) *ast.File {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "fixture.go", src, 0)
	if err != nil {
		t.Fatalf("astcheck: parsing fixture: %v\n%s", err, src)
	}
	return f
}

// ImportedAs returns every identifier path is imported under in f.
//
// A set, not one name: Go permits the same package to be imported more than once
// under different names in a single file, and a matcher that resolves only the
// first is defeated by adding a second. That is not hypothetical — it is the bug
// this package was extracted to stop repeating.
func ImportedAs(f *ast.File, path string) map[string]bool {
	out := map[string]bool{}
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil || p != path {
			continue
		}
		if imp.Name != nil {
			out[imp.Name.Name] = true
			continue
		}
		out[path[strings.LastIndex(path, "/")+1:]] = true
	}
	return out
}

// Detector is a structural property, expressed as a predicate over one file.
type Detector struct {
	// What the detector looks for, for failure messages.
	Name string
	// Match reports whether src exhibits the shape.
	Match func(*ast.File) bool
	// Positive sources must trip it; Negative sources must not. Keyed by a short
	// description, which is what a failure names.
	Positive map[string]string
	Negative map[string]string
}

// Verify exercises a detector against its fixtures.
//
// This is the control that a count floor cannot be. A guard that reports
// "inspected 47 structs" and passes may mean the property holds, or may mean the
// matcher no longer matches anything — and on this repo it has meant the latter
// more than once: a scan that inspected zero queries because it looked for string
// literals when every query was a concatenation, and a scan defeated by an
// import alias.
//
// Fixtures are cheap and they fail loudly. Every guard should have them; a
// detector nobody has watched fire is not a guard.
func (d Detector) Verify(t *testing.T) {
	t.Helper()
	if len(d.Positive) == 0 {
		t.Fatalf("astcheck: detector %q has no positive fixtures, so nothing "+
			"establishes that it can fire at all", d.Name)
	}
	if len(d.Negative) == 0 {
		t.Fatalf("astcheck: detector %q has no negative fixtures, so nothing "+
			"establishes that it discriminates rather than flagging everything", d.Name)
	}

	for name, src := range d.Positive {
		if !d.Match(File(t, src)) {
			t.Errorf("%s: did NOT fire on %q, which it must catch.\n"+
				"The guard built on this detector is passing without asserting "+
				"anything.\n\n%s", d.Name, name, src)
		}
	}
	for name, src := range d.Negative {
		if d.Match(File(t, src)) {
			t.Errorf("%s: fired on %q, which is legitimate code.\n"+
				"A guard that flags correct code gets disabled, and then guards "+
				"nothing.\n\n%s", d.Name, name, src)
		}
	}
}

// FieldNames returns a struct's directly-declared field names and the names of
// the types it embeds.
func FieldNames(st *ast.StructType) (declared, embedded []string) {
	for _, f := range st.Fields.List {
		if len(f.Names) == 0 {
			if id, ok := f.Type.(*ast.Ident); ok {
				embedded = append(embedded, id.Name)
			}
			continue
		}
		for _, n := range f.Names {
			declared = append(declared, n.Name)
		}
	}
	return declared, embedded
}

// Structs returns every struct type declared in f, keyed by type name.
func Structs(f *ast.File) map[string]*ast.StructType {
	out := map[string]*ast.StructType{}
	ast.Inspect(f, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSpec)
		if !ok {
			return true
		}
		if st, ok := ts.Type.(*ast.StructType); ok {
			out[ts.Name.Name] = st
		}
		return true
	})
	return out
}
