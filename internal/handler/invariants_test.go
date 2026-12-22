package handler

import (
	"go/ast"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

const storePkg = "github.com/barancezayirli/formward/internal/store"

// parseHandlerPackage parses this package's non-test source once per test.
func parseHandlerPackage(t *testing.T) (*token.FileSet, map[string]*ast.File) {
	t.Helper()
	return astcheck.Package(t, ".")
}

// structFields is astcheck.FieldNames under this package's older name.
func structFields(st *ast.StructType) (declared []string, embedded []string) {
	return astcheck.FieldNames(st)
}

// TestNoStructShadowsAnEmbeddedField is the mechanism behind a bug that silently
// disabled a whole feature.
//
// overviewData embedded PageData, which carries Degraded, and also declared its
// own Degraded field. Go promotes the shallower field and html/template resolves
// exactly the same way, so base.html's {{if .Degraded}} bound to the local one
// and never saw the embedded one. The merge line wrote into the field the
// template could not reach. The result rendered as a completely plausible page:
// zeroed badges, zeroed KPIs, no banner — on the one screen the feature existed
// for.
//
// Nothing prevents a recurrence. go vet does not warn, the compiler is silent,
// and the page still renders. Eighteen structs embed PageData and PageData keeps
// gaining fields, so any page that wants its own Query, Title or Degraded
// re-creates it. The rule was written as a comment on PageData.Degraded; this is
// that comment as a check.
func TestNoStructShadowsAnEmbeddedField(t *testing.T) {
	t.Parallel()
	fset, files := parseHandlerPackage(t)

	// name -> its directly-declared fields
	fieldsOf := map[string][]string{}
	// name -> what it embeds
	embeds := map[string][]string{}
	// name -> position, for the error message
	pos := map[string]token.Position{}

	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				return true
			}
			declared, embedded := structFields(st)
			fieldsOf[ts.Name.Name] = declared
			embeds[ts.Name.Name] = embedded
			pos[ts.Name.Name] = fset.Position(ts.Pos())
			return true
		})
	}

	// promoted collects field names reachable through embedding, to a few levels.
	var promoted func(name string, depth int) []string
	promoted = func(name string, depth int) []string {
		if depth > 4 {
			return nil
		}
		var out []string
		for _, e := range embeds[name] {
			out = append(out, fieldsOf[e]...)
			out = append(out, promoted(e, depth+1)...)
		}
		return out
	}

	checked := 0
	for name := range fieldsOf {
		if len(embeds[name]) == 0 {
			continue
		}
		checked++
		inherited := map[string]bool{}
		for _, f := range promoted(name, 0) {
			inherited[f] = true
		}
		for _, f := range fieldsOf[name] {
			if inherited[f] {
				t.Errorf("%s declares %s, shadowing the promoted field of the same name (%s).\n"+
					"Go and html/template both resolve the shallower field, so writes to the "+
					"embedded one become invisible to templates — this exact shape silently "+
					"disconnected the degraded banner.", name, f, pos[name])
			}
		}
	}

	if checked < 10 {
		t.Fatalf("only %d embedding structs inspected; the scan is no longer finding them", checked)
	}
	t.Logf("inspected %d structs that embed another type", checked)
}

// TestShellActiveNamesAKnownNavGroup catches a typo that otherwise loses two
// things silently.
//
// PageData.Active is a bare string keyed against navGroups. A value that is not
// a key produces an empty breadcrumb *and* no highlighted sidebar item, on a
// page that otherwise renders perfectly — two silent losses, zero signal.
//
// A defined type would not close this: it still would not check that a constant
// has a navGroups entry, which is the same non-exhaustiveness that made the
// screen.Check type weaker than it looked. Every call site passes a literal, so
// checking membership at the call site is both cheaper and stricter.
func TestShellActiveNamesAKnownNavGroup(t *testing.T) {
	t.Parallel()
	fset, files := parseHandlerPackage(t)

	checked := 0
	for path, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Shell" || len(call.Args) != 4 {
				return true
			}
			lit, ok := call.Args[3].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				// A non-literal cannot be checked here; flag it so the guard
				// cannot be sidestepped by accident.
				t.Errorf("%s:%d passes a non-literal active group to Shell; this test can only "+
					"check literals", path, fset.Position(call.Pos()).Line)
				return true
			}
			active, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			checked++
			if _, ok := navGroups[active]; !ok {
				t.Errorf("%s:%d Shell(..., %q) — not a navGroups key, so this page renders "+
					"with no breadcrumb and no sidebar highlight",
					path, fset.Position(call.Pos()).Line, active)
			}
			return true
		})
	}

	if checked < 10 {
		t.Fatalf("only %d Shell call sites inspected; the scan is no longer matching them", checked)
	}
	t.Logf("inspected %d Shell call sites", checked)
}

// TestNoHandlerHoldsTheConcreteStore is what keeps this package's storage
// surfaces narrow.
//
// Handlers used to hold the store itself — most by embedding Base, three by
// declaring their own field — and could therefore reach every method on it,
// however few they called. Each now declares an interface naming exactly what it
// uses, so what a handler *can* touch is what it does touch.
//
// Nothing in the compiler defends that. Changing a field back to *store.Store
// builds cleanly, every existing call site keeps working, and the narrowing is
// silently gone; the interface declaration stays in the file looking as though it
// still means something. That is precisely the regression this test exists to
// catch, and it is the same shape as the bug that motivated the whole refactor:
// a property everybody believed was enforced, enforced by nothing.
//
// main.go is exempt and not scanned — it is the composition root, it constructs
// the store, and it legitimately holds the concrete type.
func TestNoHandlerHoldsTheConcreteStore(t *testing.T) {
	t.Parallel()
	fset, files := parseHandlerPackage(t)

	structs := 0
	for path, f := range files {
		// Resolve the identifier the store is imported under in THIS file rather
		// than assuming "store". A second, aliased import of the same package is
		// legal Go, and `Store *st.Store` reinstates the whole surface while a
		// scan hardcoding "store" reports success.
		storeLocal := astcheck.ImportedAs(f, storePkg)
		if len(storeLocal) == 0 {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				return true
			}
			structs++
			for _, field := range st.Fields.List {
				star, ok := field.Type.(*ast.StarExpr)
				if !ok {
					continue
				}
				sel, ok := star.X.(*ast.SelectorExpr)
				if !ok {
					continue
				}
				pkg, ok := sel.X.(*ast.Ident)
				if !ok || !storeLocal[pkg.Name] || sel.Sel.Name != "Store" {
					continue
				}
				name := "(embedded)"
				if len(field.Names) > 0 {
					name = field.Names[0].Name
				}
				t.Errorf("%s:%d %s.%s is *store.Store — the whole store, not the "+
					"methods this type uses.\nDeclare an interface next to the type "+
					"naming just those methods, as the other handlers do, and assert "+
					"it in main.go's var block.",
					path, fset.Position(field.Pos()).Line, ts.Name.Name, name)
			}
			return true
		})
	}

	// A count floor measures only that files were parsed; it cannot see a
	// predicate that has stopped matching. So the predicate is exercised against
	// a known-positive below, which is the part that actually keeps this honest —
	// one scan on this line of work passed while inspecting zero queries, because
	// it matched string literals when every query was a concatenation (c282125).
	if structs < 20 {
		t.Fatalf("only %d structs inspected; the scan is no longer finding them", structs)
	}
	t.Logf("inspected %d structs", structs)
}

// TestConcreteStoreDetectorFires is the positive control for the scan above.
//
// Without it, TestNoHandlerHoldsTheConcreteStore passing means either "no handler
// holds the concrete store" or "the detector no longer detects anything", and
// nothing distinguishes those. The aliased-import case is here because it is the
// one that actually got through: the first version resolved only the first import
// of a path, so adding a second under another name reinstated *store.Store with
// the suite green.
func TestConcreteStoreDetectorFires(t *testing.T) {
	t.Parallel()
	astcheck.Detector{
		Name:  "handler holds *store.Store",
		Match: holdsConcreteStore,
		Positive: map[string]string{
			"plain": `package handler
import "github.com/barancezayirli/formward/internal/store"
type H struct{ Store *store.Store }`,
			"aliased import": `package handler
import st "github.com/barancezayirli/formward/internal/store"
type H struct{ Store *st.Store }`,
			"aliased alongside the plain import": `package handler
import (
	"github.com/barancezayirli/formward/internal/store"
	st "github.com/barancezayirli/formward/internal/store"
)
type S interface{ GetForm(string) (store.Form, error) }
type H struct{ Store *st.Store }`,
		},
		Negative: map[string]string{
			"narrow interface": `package handler
import "github.com/barancezayirli/formward/internal/store"
type S interface{ GetForm(string) (store.Form, error) }
type H struct{ Store S }`,
			"unrelated pointer": `package handler
import "database/sql"
type H struct{ DB *sql.DB }`,
		},
	}.Verify(t)
}

// holdsConcreteStore reports whether f declares a struct field of type
// *store.Store, under whatever name the package is imported as.
//
// Extracted so the scan and its positive control run the same predicate. Two
// copies of a matcher is how one of them silently stops matching.
func holdsConcreteStore(f *ast.File) bool {
	local := astcheck.ImportedAs(f, storePkg)
	if len(local) == 0 {
		return false
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		st, ok := n.(*ast.StructType)
		if !ok {
			return true
		}
		for _, field := range st.Fields.List {
			if star, ok := field.Type.(*ast.StarExpr); ok {
				if sel, ok := star.X.(*ast.SelectorExpr); ok {
					if id, ok := sel.X.(*ast.Ident); ok && local[id.Name] && sel.Sel.Name == "Store" {
						found = true
					}
				}
			}
		}
		return true
	})
	return found
}

// TestEveryStoreInterfaceMethodIsCalled stops the narrowed interfaces silently
// growing back.
//
// TestNoHandlerHoldsTheConcreteStore catches a field typed *store.Store. It does
// not catch SearchStore quietly growing from one method to twenty that nobody
// calls — and a reviewer demonstrated exactly that, adding ListUsers, DeleteForm
// and DB() to SearchStore with the whole suite green. Repeat seventy-five more
// times and the handler is back to reaching the entire store, with every guard
// passing and both interface doc comments still in place looking meaningful.
//
// Checked per owning field, not per package. The first version of this test
// asked only whether a method name was called *somewhere* in package handler,
// which meant adding ListUsers to SearchStore went unnoticed because
// UsersHandler calls it — the widening that matters is precisely the one that
// borrows another handler's method. So: for each type owning a storage
// interface, only calls of the form recv.Field.Method() inside that type's own
// methods count.
func TestEveryStoreInterfaceMethodIsCalled(t *testing.T) {
	t.Parallel()
	_, files := astcheck.Package(t, ".")

	ifaceMethods := map[string][]string{} // interface -> declared methods
	owner := map[string]ifaceOwner{}      // interface -> who holds it
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}
			switch typ := ts.Type.(type) {
			case *ast.InterfaceType:
				if !storeInterface.MatchString(ts.Name.Name) {
					return true
				}
				for _, m := range typ.Methods.List {
					for _, name := range m.Names {
						ifaceMethods[ts.Name.Name] = append(ifaceMethods[ts.Name.Name], name.Name)
					}
				}
			case *ast.StructType:
				for _, field := range typ.Fields.List {
					id, ok := field.Type.(*ast.Ident)
					if !ok || !storeInterface.MatchString(id.Name) {
						continue
					}
					for _, fn := range field.Names {
						owner[id.Name] = ifaceOwner{ts.Name.Name, fn.Name}
					}
				}
			}
			return true
		})
	}
	if len(ifaceMethods) < 10 {
		t.Fatalf("found only %d storage interfaces; the scan is not reading them",
			len(ifaceMethods))
	}

	// calls[type][field] is every method invoked through that field inside that
	// type's own methods.
	calls := map[string]map[string]map[string]bool{}
	for _, f := range files {
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || len(fn.Recv.List) != 1 || fn.Body == nil {
				continue
			}
			rt := fn.Recv.List[0].Type
			if star, ok := rt.(*ast.StarExpr); ok {
				rt = star.X
			}
			recvType, ok := rt.(*ast.Ident)
			if !ok {
				continue
			}
			var recvName string
			if len(fn.Recv.List[0].Names) > 0 {
				recvName = fn.Recv.List[0].Names[0].Name
			}

			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				// recv.Field.Method(...)
				method, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				field, ok := method.X.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				base, ok := field.X.(*ast.Ident)
				if !ok || base.Name != recvName {
					return true
				}
				if calls[recvType.Name] == nil {
					calls[recvType.Name] = map[string]map[string]bool{}
				}
				if calls[recvType.Name][field.Sel.Name] == nil {
					calls[recvType.Name][field.Sel.Name] = map[string]bool{}
				}
				calls[recvType.Name][field.Sel.Name][method.Sel.Name] = true
				return true
			})
		}
	}

	var checked int
	for iface, methods := range ifaceMethods {
		o, ok := owner[iface]
		if !ok {
			t.Errorf("%s is declared but no struct field holds it, so it constrains "+
				"nothing at all", iface)
			continue
		}
		used := calls[o.typ][o.field]
		for _, m := range methods {
			checked++
			if !used[m] {
				t.Errorf("%s declares %s, but %s.%s never calls it.\n"+
					"An interface method the owner does not invoke is store surface "+
					"granted for nothing, and it is how a one-method interface grows "+
					"back into the whole store while every other guard stays green.",
					iface, m, o.typ, o.field)
			}
		}
	}
	if checked < 50 {
		t.Fatalf("only %d interface methods inspected; the scan has stopped matching", checked)
	}
	t.Logf("inspected %d methods across %d storage interfaces", checked, len(ifaceMethods))
}

// ifaceOwner is the struct field a storage interface is held in.
type ifaceOwner struct{ typ, field string }

// storeInterface names the per-handler storage surfaces.
var storeInterface = regexp.MustCompile(`^(\w+Store|NavCounter)$`)

// TestHandlersDoNotDependOnDatabaseSQL pins the contract the store interfaces
// used to leave unwritten.
//
// Handlers tested every not-found against sql.ErrNoRows. That was a private
// arrangement between two concrete types in one binary — and then the per-handler
// interfaces made the store pluggable, so "returns a database/sql sentinel"
// became a load-bearing term of eleven published interfaces that stated it
// nowhere. Any implementation not built on database/sql would turn every 404
// into a 500, and nothing in the type system said so.
//
// store.ErrNotFound names it in the package whose contract it is. This keeps
// handler out of database/sql entirely, so the next not-found check cannot
// quietly reintroduce the dependency.
func TestHandlersDoNotDependOnDatabaseSQL(t *testing.T) {
	t.Parallel()
	_, files := astcheck.Package(t, ".")

	var checked int
	for path, f := range files {
		checked++
		if names := astcheck.ImportedAs(f, "database/sql"); len(names) > 0 {
			t.Errorf("%s imports database/sql.\nHandlers reach the store through "+
				"interfaces; depending on the driver's sentinels makes those "+
				"interfaces implementable only by something built on database/sql, "+
				"which is the opposite of why they exist. Use store.ErrNotFound.", path)
		}
		if names := astcheck.ImportedAs(f, "golang.org/x/crypto/bcrypt"); len(names) > 0 {
			t.Errorf("F1-R3 %s imports bcrypt. How a password is checked is the store's; use store.ErrWrongPassword.", path)
		}
	}
	if checked < 10 {
		t.Fatalf("only %d files scanned; the scan is not reading the package", checked)
	}
	t.Logf("scanned %d files", checked)
}

// ownCSVDetector reports whether a file writes CSV anywhere but in this
// package's writeCSV, which is where a name or a value becomes text.
func ownCSVDetector() astcheck.Detector {
	return astcheck.Detector{
		Name: "CSV written outside writeCSV",
		Match: func(f *ast.File) bool {
			local := astcheck.ImportedAs(f, "encoding/csv")
			found := false
			for _, decl := range f.Decls {
				if fn, ok := decl.(*ast.FuncDecl); ok && f.Name.Name == "handler" && fn.Recv == nil && fn.Name.Name == "writeCSV" {
					continue
				}
				ast.Inspect(decl, func(n ast.Node) bool {
					sel, ok := n.(*ast.SelectorExpr)
					if !ok || (sel.Sel.Name != "NewWriter" && sel.Sel.Name != "Writer") {
						return true
					}
					if pkg, ok := sel.X.(*ast.Ident); ok && local[pkg.Name] {
						found = true
					}
					return true
				})
			}
			return found
		},
		Positive: map[string]string{
			"a handler with a writer of its own": `package handler
import "encoding/csv"
func Export(w io.Writer) { cw := csv.NewWriter(w); cw.Flush() }`,
			"under another name": `package handler
import table "encoding/csv"
func Export(w io.Writer) { table.NewWriter(w).Flush() }`,
			"a method called writeCSV": `package handler
import "encoding/csv"
func (h *Handler) writeCSV(w io.Writer) { csv.NewWriter(w).Flush() }`,
			"a writeCSV of another package": `package mcpserver
import "encoding/csv"
func writeCSV(w io.Writer) { csv.NewWriter(w).Flush() }`,
			"a writer made without its constructor": `package handler
import "encoding/csv"
var out csv.Writer`,
		},
		Negative: map[string]string{
			"the shared function": `package handler
import "encoding/csv"
func writeCSV(w io.Writer) { csv.NewWriter(w).Flush() }`,
			"reading CSV": `package handler
import "encoding/csv"
func Import(r io.Reader) { csv.NewReader(r).ReadAll() }`,
			"another package's writer": `package handler
import "bufio"
func Export(w io.Writer) { bufio.NewWriter(w).Flush() }`,
		},
	}
}

// TestEveryExportGoesThroughWriteCSV is F1-R1 for an export written later, in
// any package.
func TestEveryExportGoesThroughWriteCSV(t *testing.T) {
	t.Parallel()
	own := ownCSVDetector()
	own.Verify(t)

	dirs := map[string]bool{"../..": true} // main.go, and every folder below internal/
	err := filepath.WalkDir("..", func(path string, _ fs.DirEntry, err error) error {
		if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			dirs[filepath.Dir(path)] = true
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !dirs["../handler"] || !dirs["../screen/internal/score"] {
		t.Fatalf("the packages found are %v, want every one below internal/", dirs)
	}
	for dir := range dirs {
		_, files := astcheck.Package(t, dir)
		for path, f := range files {
			if own.Match(f) {
				t.Errorf("F1-R1 %s writes CSV itself. Call writeCSV: it writes every name and value as text.", path)
			}
		}
	}
}

// rawRedirectDetector reports whether a file reads the _redirect form field
// anywhere outside redirectTarget.
//
// The open redirect was not one bug in one place. determineRedirect returned the
// submitted value verbatim and was called from four sites — two in submit.go,
// two in waitlist_submit.go. Two of the four were honeypot branches, which are
// exactly the ones a careful four-site patch overlooks: they read as drops
// rather than as redirects. The fix collapsed them to
// a single resolver, and this is what stops the fifth endpoint from arriving
// with its own copy: the next form-like handler will be written by pasting an
// existing one.
//
// The package-level internalFields map must keep naming the field — it is what
// strips _redirect out of stored submission data — so the detector looks inside
// function bodies only, and that exemption is a fixture rather than an accident.
// redirectFieldNames collects package-level identifiers bound to the literal
// "_redirect", so hoisting the string to a named constant does not disable the
// guard. Hoisting a magic string to a constant is ordinary good practice, which
// is exactly why it is a plausible way for the next handler to slip past.
func redirectFieldNames(f *ast.File) map[string]bool {
	out := map[string]bool{}
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || (gd.Tok != token.CONST && gd.Tok != token.VAR) {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if name.Name == "internalFields" || i >= len(vs.Values) {
					continue
				}
				if isRedirectString(vs.Values[i], nil) {
					out[name.Name] = true
				}
			}
		}
	}
	return out
}

// isRedirectString reports whether e evaluates to "_redirect": as a literal, as
// a concatenation of literals, or through one of the named identifiers.
//
// The concatenation case is not hypothetical padding. AGENTS.md §7 records a scan
// in this repo that "inspected zero queries because it looked for string
// literals when every query is a concatenation" — the same evasion, in the same
// codebase, caught once already.
func isRedirectString(e ast.Expr, names map[string]bool) bool {
	switch v := e.(type) {
	case *ast.BasicLit:
		if v.Kind != token.STRING {
			return false
		}
		s, err := strconv.Unquote(v.Value)
		return err == nil && s == "_redirect"
	case *ast.BinaryExpr:
		if v.Op != token.ADD {
			return false
		}
		l, lok := literalString(v.X)
		r, rok := literalString(v.Y)
		return lok && rok && l+r == "_redirect"
	case *ast.Ident:
		return names[v.Name]
	}
	return false
}

// literalString flattens a literal or a concatenation of literals.
func literalString(e ast.Expr) (string, bool) {
	switch v := e.(type) {
	case *ast.BasicLit:
		if v.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(v.Value)
		return s, err == nil
	case *ast.BinaryExpr:
		if v.Op != token.ADD {
			return "", false
		}
		l, lok := literalString(v.X)
		r, rok := literalString(v.Y)
		return l + r, lok && rok
	}
	return "", false
}

// rawRedirectDetector reports whether a file obtains the _redirect form value
// anywhere outside the one resolver allowed to.
//
// The open redirect was not one bug in one place. determineRedirect returned the
// submitted value verbatim and was called from four sites — two in submit.go,
// two in waitlist_submit.go. Two of the four were honeypot branches, which are
// exactly the ones a careful four-site patch overlooks: they read as drops
// rather than as redirects. The fix collapsed them to a single resolver, and
// this is what stops the fifth endpoint from arriving with its own copy — the
// next form-like handler will be written by pasting an existing one.
//
// Scope is the whole file, not just function bodies. An earlier version walked
// only FuncDecls in order to whitelist the package-level internalFields map, and
// a review got past it four ways: a *method* named redirectTarget, a package-level
// var holding a func literal, a hoisted const, and a string concatenation. The
// exemption is now the single declaration that needs it, by name, and the
// resolver is exempt only as a plain function — a method with the same name is
// a different function and gets no pass.
func rawRedirectDetector() astcheck.Detector {
	reads := func(f *ast.File) bool {
		names := redirectFieldNames(f)

		// The one declaration allowed to name the field: the table that strips
		// internal fields out of stored submission data.
		var exemptField ast.Node
		var exemptFunc ast.Node
		for _, d := range f.Decls {
			switch v := d.(type) {
			case *ast.GenDecl:
				for _, spec := range v.Specs {
					if vs, ok := spec.(*ast.ValueSpec); ok {
						for _, n := range vs.Names {
							if n.Name == "internalFields" {
								exemptField = v
							}
						}
					}
				}
			case *ast.FuncDecl:
				// A plain function, not a method. A method named redirectTarget
				// on some new handler type is new code, not the resolver.
				if v.Name.Name == "redirectTarget" && v.Recv == nil {
					exemptFunc = v
				}
			}
		}

		found := false
		ast.Inspect(f, func(n ast.Node) bool {
			if n == nil || (exemptField != nil && n == exemptField) || (exemptFunc != nil && n == exemptFunc) {
				return false
			}
			// Skip the declarations that merely bind the name; using them is
			// what counts.
			if gd, ok := n.(*ast.GenDecl); ok {
				for _, spec := range gd.Specs {
					if vs, ok := spec.(*ast.ValueSpec); ok {
						for _, nm := range vs.Names {
							if names[nm.Name] {
								return false
							}
						}
					}
				}
			}
			if call, ok := n.(*ast.CallExpr); ok {
				for _, arg := range call.Args {
					if isRedirectString(arg, names) {
						found = true
					}
				}
			}
			if idx, ok := n.(*ast.IndexExpr); ok && isRedirectString(idx.Index, names) {
				found = true
			}
			return true
		})
		return found
	}

	return astcheck.Detector{
		Name:  "_redirect obtained outside redirectTarget",
		Match: reads,
		Positive: map[string]string{
			"FormValue in a handler": `package p
import "net/http"
func Handle(w http.ResponseWriter, r *http.Request) { _ = r.FormValue("_redirect") }`,

			"read through a local variable": `package p
import "net/http"
func Handle(w http.ResponseWriter, r *http.Request) {
	req := r
	_ = req.FormValue("_redirect")
}`,

			"map index rather than a method call": `package p
import "net/http"
func Handle(w http.ResponseWriter, r *http.Request) { _ = r.PostForm["_redirect"] }`,

			"a second helper with a different name": `package p
import "net/http"
func redirectTarget(r *http.Request) string { return r.FormValue("_redirect") }
func otherTarget(r *http.Request) string { return r.FormValue("_redirect") }`,

			// The four below each defeated the FuncDecl-only version.
			"a method reusing the resolver's name": `package p
import "net/http"
type NewThingHandler struct{}
func (h *NewThingHandler) redirectTarget(r *http.Request) string { return r.FormValue("_redirect") }`,

			"package-level var holding a func literal": `package p
import "net/http"
var rawRedirect = func(r *http.Request) string { return r.FormValue("_redirect") }`,

			"the field name hoisted to a const": `package p
import "net/http"
const redirectField = "_redirect"
func Handle(r *http.Request) { _ = r.FormValue(redirectField) }`,

			"the literal split by concatenation": `package p
import "net/http"
func Handle(r *http.Request) { _ = r.FormValue("_redi" + "rect") }`,
		},
		Negative: map[string]string{
			// The real exemption: the field-stripping table, at package level.
			"package-level internalFields table": `package p
var internalFields = map[string]bool{"_redirect": true, "_honeypot": true}`,

			"the one resolver allowed to read it": `package p
import "net/http"
func redirectTarget(r *http.Request) string { return r.FormValue("_redirect") }`,

			"an unrelated field": `package p
import "net/http"
func Handle(r *http.Request) { _ = r.FormValue("_honeypot") }`,

			"a name that merely resembles it": `package p
import "net/http"
func Handle(r *http.Request) { _ = r.FormValue("_redirect_url") }`,
		},
	}
}

// TestRawRedirectDetectorFires is the positive control. Without it, the guard
// below passes both when the property holds and when the matcher has died.
func TestRawRedirectDetectorFires(t *testing.T) {
	t.Parallel()
	rawRedirectDetector().Verify(t)
}

// TestNoRawRedirectFieldRead is the guard itself.
func TestNoRawRedirectFieldRead(t *testing.T) {
	t.Parallel()

	_, files := parseHandlerPackage(t)
	detector := rawRedirectDetector()

	var offenders []string
	for path, f := range files {
		if detector.Match(f) {
			offenders = append(offenders, path)
		}
	}
	if len(files) < 10 {
		t.Fatalf("parsed only %d files; the package scan has stopped finding them", len(files))
	}
	sort.Strings(offenders)
	if len(offenders) > 0 {
		t.Errorf("_redirect is read outside redirectTarget in:\n  %s\n\n"+
			"Route it through redirectTarget instead. A destination taken straight "+
			"from the request is the open redirect this closed — and the branch that "+
			"gets missed is always the honeypot one, because it looks like a drop "+
			"rather than a redirect.", strings.Join(offenders, "\n  "))
	}
}
