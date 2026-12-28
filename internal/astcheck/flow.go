package astcheck

import (
	"bytes"
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// What becomes of a value in the whole program: from where it is read, through every function that it is
// given to or handed up by, to where it is written. It goes by types and calls and by no name of ours, so
// a helper that is new is followed like any other.
//
// It says "may": what one branch puts into a variable is in it everywhere, and a function that somebody
// else wrote gives back what it was given. A field is one for all values of its type.

// Program is the code of the whole program, tests aside, and where each value in it goes.
type Program struct {
	fset   *token.FileSet
	info   types.Info
	theirs types.Importer
	bodies map[*types.Func]*ast.FuncDecl
	made   []types.Type // every type of ours

	ids   map[key]int
	nodes []node
	calls []string // the function that each call is in; the first is none
	now   string   // the function that is read
	done  map[*ast.CallExpr][]int
	lines map[string]bool       // the functions that write a line
	conds map[string][]int      // what a function decides by
	sinks []int                 // what is written
	given map[*types.Func][]int // what a function that somebody else wrote is given, one node for each argument
	back  map[*types.Func][]int // and what it gives back

	keys        map[string][]int            // what is read of a map by a key that is written out
	theirFields map[string][]int            // each reading of a field of a type that somebody else wrote
	selects     map[*ast.CallExpr]selecting // what comes of a question to the database
	columns     []selecting                 // and of one column of it
	prints      []printing
}

// selecting is what a question to the database, or one column of it, is read into.
type selecting struct {
	columns string
	into    []int
}

// printing is what is written by a writer, which can be the one that the log goes to.
type printing struct {
	by, says []int
	where    string
}

type key struct {
	of   any
	what byte // a value, or of a function: p what it is given, r what it gives back
	i    int
}

type node struct {
	typ      types.Type
	where    string // the function that it was read in
	given    bool   // to a line, or to a function that a value holds
	shared   bool   // a field, or what a package holds: one for the whole program
	to, from []int
	in, out  []at // of a function: who gives this, and who gets it
	gives    []at // the other way round: which function's this becomes
	gets     []at
}

// at is another value, at one call.
type at struct{ call, node int }

// Whole reads the program in root. Of what others wrote it asks the go command for the types, which it has
// from building this test.
func Whole(t *testing.T, root string) *Program {
	t.Helper()
	list := exec.Command("go", "list", "-export", "-deps", "-f", "{{.ImportPath}}\t{{.Export}}\t{{.Dir}}\t{{.GoFiles}}", ".")
	list.Dir = root
	var why bytes.Buffer
	list.Stderr = &why
	out, err := list.Output()
	if err != nil {
		t.Fatalf("astcheck: go list: %v\n%s", err, why.String())
	}
	top, err := filepath.Abs(root)
	if err != nil {
		t.Fatal(err)
	}
	p, exported := &Program{fset: token.NewFileSet()}, map[string]string{}
	p.theirs = importer.ForCompiler(p.fset, "gc", func(path string) (io.ReadCloser, error) { return os.Open(exported[path]) })
	var paths []string // each after what it imports
	files := map[string][]*ast.File{}
	for line := range strings.Lines(string(out)) {
		part := strings.Split(strings.TrimSpace(line), "\t")
		exported[part[0]] = part[1]
		if !strings.HasPrefix(part[0]+"/", module) {
			continue
		}
		paths = append(paths, part[0])
		for name := range strings.FieldsSeq(strings.Trim(part[3], "[]")) {
			path := filepath.Join(part[2], name)
			text, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			short, err := filepath.Rel(top, path)
			if err != nil {
				t.Fatal(err)
			}
			f, err := parser.ParseFile(p.fset, filepath.ToSlash(short), text, parser.SkipObjectResolution)
			if err != nil {
				t.Fatalf("astcheck: %v", err)
			}
			files[part[0]] = append(files[part[0]], f)
		}
	}
	p.read(t, paths, files)
	return p
}

// Alone is one file as a program, for fixtures. It can import what the program itself has from others.
func (p *Program) Alone(t *testing.T, src string) *Program {
	t.Helper()
	f, err := parser.ParseFile(p.fset, "fixture.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("astcheck: parsing fixture: %v\n%s", err, src)
	}
	one := &Program{fset: p.fset, theirs: p.theirs}
	one.read(t, []string{"fixture"}, map[string][]*ast.File{"fixture": {f}})
	return one
}

type imports struct {
	ours   map[string]*types.Package
	theirs types.Importer
}

func (i imports) Import(path string) (*types.Package, error) {
	if one := i.ours[path]; one != nil {
		return one, nil
	}
	return i.theirs.Import(path)
}

func (p *Program) read(t *testing.T, paths []string, files map[string][]*ast.File) {
	t.Helper()
	p.bodies, p.ids, p.done = map[*types.Func]*ast.FuncDecl{}, map[key]int{}, map[*ast.CallExpr][]int{}
	p.calls = []string{""}
	p.lines, p.conds = map[string]bool{}, map[string][]int{}
	p.given, p.back = map[*types.Func][]int{}, map[*types.Func][]int{}
	p.keys, p.theirFields, p.selects = map[string][]int{}, map[string][]int{}, map[*ast.CallExpr]selecting{}
	p.info = types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{},
		Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	from := imports{map[string]*types.Package{}, p.theirs}
	for _, path := range paths {
		is, err := (&types.Config{Importer: from}).Check(path, p.fset, files[path], &p.info)
		if err != nil {
			t.Fatalf("astcheck: %v", err)
		}
		from.ours[path] = is
	}
	for _, is := range p.info.Defs {
		if fn, ok := is.(*types.Func); ok {
			p.bodies[fn] = nil
		}
		if of, ok := is.(*types.TypeName); ok && !of.IsAlias() && !types.IsInterface(of.Type()) {
			if named, ok := of.Type().(*types.Named); ok && named.TypeParams().Len() == 0 {
				p.made = append(p.made, types.NewPointer(named))
			}
		}
	}
	for _, path := range paths {
		for _, f := range files[path] {
			for _, d := range f.Decls {
				if fn, ok := d.(*ast.FuncDecl); ok {
					p.bodies[p.info.Defs[fn.Name].(*types.Func)] = fn
				}
			}
		}
	}
	for _, path := range paths {
		for _, f := range files[path] {
			for _, d := range f.Decls {
				fn, ok := d.(*ast.FuncDecl)
				if !ok {
					p.now = ""
					p.walk(d, 0, nil)
				} else if fn.Body != nil {
					p.now = p.fset.Position(d.Pos()).Filename + " " + fn.Name.Name
					is := p.info.Defs[fn.Name].(*types.Func)
					p.function(p.value(is), is.Signature(), fn.Body)
				}
			}
		}
	}
	p.printed()
}

// ---- the values ----

func (p *Program) node(k key, typ types.Type) int {
	n, ok := p.ids[k]
	if !ok {
		n = len(p.nodes)
		p.ids[k] = n
		p.nodes = append(p.nodes, node{typ: typ, where: p.now})
	}
	return n
}

// value is the one of a variable, a field or a function.
func (p *Program) value(o types.Object) int {
	switch is := o.(type) {
	case *types.Var:
		o = is.Origin()
	case *types.Func:
		o = is.Origin()
	}
	n := p.node(key{o, 'v', 0}, o.Type())
	if v, ok := o.(*types.Var); ok && (v.IsField() || v.Parent() != nil && v.Pkg() != nil && v.Parent() == v.Pkg().Scope()) {
		p.nodes[n].shared = true
	}
	return n
}

// signature is the one of the function that a value is or holds.
func signature(t types.Type) *types.Signature {
	for range 5 {
		switch is := t.Underlying().(type) {
		case *types.Signature:
			return is
		case interface{ Elem() types.Type }:
			t = is.Elem()
		default:
			return nil
		}
	}
	return nil
}

func (p *Program) gets(fn, i int, sig *types.Signature) int {
	return p.node(key{fn, 'p', i}, sig.Params().At(i).Type())
}

func (p *Program) gives(fn, i int, sig *types.Signature) int {
	return p.node(key{fn, 'r', i}, sig.Results().At(i).Type())
}

// flow says that what is in one value is in the other from then on. At a call it is so for that call.
func (p *Program) flow(from, to, call int) { p.flows(from, to, call, true, 3) }

func (p *Program) flows(from, to, call int, in bool, deep int) {
	if from == to || deep == 0 {
		return
	}
	switch {
	case call == 0:
		p.nodes[from].to = append(p.nodes[from].to, to)
		p.nodes[to].from = append(p.nodes[to].from, from)
	case in:
		p.nodes[to].in = append(p.nodes[to].in, at{call, from})
		p.nodes[from].gives = append(p.nodes[from].gives, at{call, to})
	default:
		p.nodes[from].out = append(p.nodes[from].out, at{call, to})
		p.nodes[to].gets = append(p.nodes[to].gets, at{call, from})
	}
	a, b := signature(p.nodes[from].typ), signature(p.nodes[to].typ)
	if a == nil || b == nil {
		return
	}
	for i := range min(a.Results().Len(), b.Results().Len()) {
		p.flows(p.gives(from, i, a), p.gives(to, i, b), call, in, deep-1)
	}
	for i := range min(a.Params().Len(), b.Params().Len()) {
		p.flows(p.gets(to, i, b), p.gets(from, i, a), call, !in, deep-1)
	}
}

func (p *Program) into(from []int, to []int) {
	for _, a := range from {
		for _, b := range to {
			p.flow(a, b, 0)
		}
	}
}

// ---- what is written in the code ----

func (p *Program) function(me int, sig *types.Signature, body *ast.BlockStmt) {
	if of := sig.Recv(); of != nil {
		p.flow(p.node(key{me, 'p', -1}, of.Type()), p.value(of), 0)
	}
	for i := range sig.Params().Len() {
		p.flow(p.gets(me, i, sig), p.value(sig.Params().At(i)), 0)
	}
	for i := range sig.Results().Len() {
		if named := sig.Results().At(i); named.Name() != "" {
			p.flow(p.value(named), p.gives(me, i, sig), 0)
		}
	}
	p.walk(body, me, sig)
}

// walk reads the statements of the function me.
func (p *Program) walk(n ast.Node, me int, sig *types.Signature) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			p.of(n)
			return false // that has read it
		case *ast.AssignStmt:
			p.assign(n.Lhs, n.Rhs)
		case *ast.ValueSpec:
			if len(n.Values) > 0 {
				lhs := make([]ast.Expr, len(n.Names))
				for i, name := range n.Names {
					lhs[i] = name
				}
				p.assign(lhs, n.Values)
			}
		case *ast.RangeStmt:
			for _, to := range []ast.Expr{n.Key, n.Value} {
				if to != nil {
					p.into(p.of(n.X), p.place(to))
				}
			}
		case *ast.SendStmt:
			p.into(p.as(n.Value, p.typ(n.Chan).Underlying().(*types.Chan).Elem()), p.place(n.Chan))
		case *ast.TypeSwitchStmt:
			var of ast.Expr
			switch by := n.Assign.(type) {
			case *ast.AssignStmt:
				of = by.Rhs[0]
			case *ast.ExprStmt:
				of = by.X
			}
			for _, one := range n.Body.List {
				if is := p.info.Implicits[one]; is != nil {
					p.into(p.of(of), []int{p.value(is)})
				}
			}
		case *ast.ReturnStmt:
			if len(n.Results) == 1 && sig.Results().Len() > 1 {
				for i, from := range p.each(n.Results[0]) {
					p.flow(from, p.gives(me, i, sig), 0)
				}
				break
			}
			for i, one := range n.Results {
				p.into(p.as(one, sig.Results().At(i).Type()), []int{p.gives(me, i, sig)})
			}
		case *ast.IfStmt:
			p.conds[p.now] = append(p.conds[p.now], p.of(n.Cond)...)
		case *ast.ForStmt:
			if n.Cond != nil {
				p.conds[p.now] = append(p.conds[p.now], p.of(n.Cond)...)
			}
		case *ast.SwitchStmt:
			if n.Tag != nil {
				p.conds[p.now] = append(p.conds[p.now], p.of(n.Tag)...)
			}
		case *ast.CaseClause:
			for _, one := range n.List {
				if !p.info.Types[one].IsType() {
					p.conds[p.now] = append(p.conds[p.now], p.of(one)...)
				}
			}
		case ast.Expr:
			if is := p.info.Types[n]; is.IsValue() || is.IsVoid() {
				p.of(n)
			}
		}
		return true
	})
}

func (p *Program) typ(e ast.Expr) types.Type {
	if t := p.info.TypeOf(e); t != nil {
		return t
	}
	return types.Typ[types.Invalid]
}

func (p *Program) assign(lhs, rhs []ast.Expr) {
	if len(lhs) > 1 && len(rhs) == 1 {
		all := p.each(rhs[0])
		if all == nil { // of a map, a channel or an interface: the value, and whether it is there
			p.into(p.of(rhs[0]), p.place(lhs[0]))
			return
		}
		for i, one := range lhs {
			p.into(all[i:i+1], p.place(one))
		}
		return
	}
	for i, one := range lhs {
		p.into(p.as(rhs[i], p.typ(one)), p.place(one))
	}
}

// each is what a call that gives back more than one value gives.
func (p *Program) each(e ast.Expr) []int {
	if call, ok := ast.Unparen(e).(*ast.CallExpr); ok {
		return p.call(call)
	}
	return nil
}

// as is what is in an expression once it is of that type: with all its fields where that can be anything.
func (p *Program) as(e ast.Expr, typ types.Type) []int {
	from := p.of(e)
	if typ != nil && types.IsInterface(typ) && !types.IsInterface(p.typ(e)) {
		from = append(slices.Clone(from), p.fields(p.typ(e), map[types.Type]bool{})...)
	}
	return from
}

// fields are the values that somebody can read who is given one of that type and knows nothing of it: what
// it says of itself, if it does, or else what is in it. Of what is in it beside its own words nobody reads
// more than that it is there.
func (p *Program) fields(t types.Type, seen map[types.Type]bool) (all []int) {
	if seen[t] {
		return nil
	}
	seen[t] = true
	silent := false
	for _, name := range []string{"Error", "String"} {
		if is, _, _ := types.LookupFieldOrMethod(t, true, nil, name); is != nil {
			if says, ok := is.(*types.Func); ok && p.ours(says) {
				all = append(all, p.gives(p.value(says), 0, says.Signature()))
				silent = true
			}
		}
	}
	switch is := t.Underlying().(type) {
	case *types.Map:
		return append(p.fields(is.Key(), seen), p.fields(is.Elem(), seen)...)
	case interface{ Elem() types.Type }:
		return p.fields(is.Elem(), seen)
	case *types.Struct:
		for one := range is.Fields() {
			if p.oursToo(one) {
				all = append(append(all, p.value(one)), p.fields(one.Type(), seen)...)
			}
		}
		for i, one := range all {
			if silent && p.nodes[one].shared {
				all[i] = p.node(key{one, 'b', 0}, types.Typ[types.Bool])
				p.into([]int{one}, all[i:i+1])
			}
		}
	}
	return all
}

func (p *Program) ours(fn *types.Func) bool { _, ok := p.bodies[fn.Origin()]; return ok }

func (p *Program) oursToo(v *types.Var) bool {
	return v.Pkg() != nil && (strings.HasPrefix(v.Pkg().Path()+"/", module) || v.Pkg().Path() == "fixture")
}

// place is where an assignment to the expression puts its value.
func (p *Program) place(e ast.Expr) []int {
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		if o, ok := p.info.ObjectOf(e).(*types.Var); ok {
			return []int{p.value(o)}
		}
	case *ast.SelectorExpr:
		if o, ok := p.info.Uses[e.Sel].(*types.Var); ok && (p.oursToo(o) || !o.IsField()) {
			return []int{p.value(o)}
		}
		return p.place(e.X)
	case *ast.IndexExpr:
		return p.place(e.X)
	case *ast.SliceExpr:
		return p.place(e.X)
	case *ast.StarExpr:
		return p.place(e.X)
	case *ast.UnaryExpr:
		return p.place(e.X)
	case *ast.CallExpr:
		return p.of(e)
	}
	return nil
}

// of is what an expression has its value from.
func (p *Program) of(e ast.Expr) []int {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return p.of(e.X)
	case *ast.Ident:
		switch o := p.info.ObjectOf(e).(type) {
		case *types.Var, *types.Func:
			return []int{p.value(o)}
		}
	case *ast.SelectorExpr:
		switch o := p.info.Uses[e.Sel].(type) {
		case *types.Func:
			p.logs(o)
			var all []int
			for _, fn := range p.behind(o.Origin()) {
				all = append(all, p.value(fn))
			}
			return all
		case *types.Var:
			if p.oursToo(o) || !o.IsField() {
				return []int{p.value(o)}
			}
			return p.theirField(e, o)
		}
	case *ast.IndexExpr:
		if is := p.info.Types[e.Index].Value; is != nil && is.Kind() == constant.String {
			return p.keyed(e, constant.StringVal(is))
		}
		return p.of(e.X)
	case *ast.IndexListExpr:
		return p.of(e.X)
	case *ast.SliceExpr:
		return p.of(e.X)
	case *ast.StarExpr:
		return p.of(e.X)
	case *ast.UnaryExpr:
		return p.of(e.X)
	case *ast.TypeAssertExpr:
		return p.of(e.X)
	case *ast.BinaryExpr:
		n := p.node(key{e, 'v', 0}, p.typ(e))
		if len(p.nodes[n].from) == 0 {
			p.into(append(slices.Clone(p.of(e.X)), p.of(e.Y)...), []int{n})
		}
		return []int{n}
	case *ast.CompositeLit:
		return p.literal(e)
	case *ast.CallExpr:
		if all := p.call(e); len(all) > 0 {
			return all[:1]
		}
	case *ast.FuncLit:
		sig := p.typ(e).(*types.Signature)
		k := key{e, 'v', 0}
		_, read := p.ids[k]
		n := p.node(k, sig)
		if !read {
			p.function(n, sig, e.Body)
			for i := range sig.Params().Len() { // what a loop over it is given
				if yield := sig.Params().At(i); signature(yield.Type()) != nil {
					of := signature(yield.Type())
					for j := range of.Params().Len() {
						p.flow(p.gets(p.value(yield), j, of), n, 0)
					}
				}
			}
		}
		return []int{n}
	}
	return nil
}

// theirField is a reading of a field of a type that somebody else wrote: it has what the whole has.
func (p *Program) theirField(e *ast.SelectorExpr, o *types.Var) []int {
	k := key{e, 'v', 0}
	if n, read := p.ids[k]; read {
		return []int{n}
	}
	n := p.node(k, o.Type())
	of := ast.Unparen(e.X)
	if in, ok := of.(*ast.SelectorExpr); ok && fieldName(p.typ(in.X), in.Sel.Name) == "net/http.Request.URL" {
		of = in.X // the path of a page isn't what was typed behind it
	}
	p.into(p.of(of), []int{n})
	name := fieldName(p.typ(e.X), o.Name())
	p.theirFields[name] = append(p.theirFields[name], n)
	return []int{n}
}

func fieldName(of types.Type, field string) string {
	if to, ok := of.Underlying().(*types.Pointer); ok {
		of = to.Elem()
	}
	return types.TypeString(of, nil) + "." + field
}

// keyed is what stands in a map under a key that is written out.
func (p *Program) keyed(e *ast.IndexExpr, name string) []int {
	k := key{e, 'v', 0}
	n, read := p.ids[k]
	if !read {
		n = p.node(k, p.typ(e))
		p.into(p.of(e.X), []int{n})
		p.keys[name] = append(p.keys[name], n)
	}
	return []int{n}
}

// logs has what is given to a value that is the function fn of a log be in a line.
func (p *Program) logs(fn *types.Func) {
	if fn.Pkg() == nil || fn.Pkg().Path() == "fmt" || !isLog(fn, nil, p) {
		return
	}
	me, sig := p.value(fn), fn.Signature()
	for i := range sig.Params().Len() {
		if n := p.gets(me, i, sig); !slices.Contains(p.sinks, n) {
			p.sinks = append(p.sinks, n)
		}
	}
}

func (p *Program) literal(e *ast.CompositeLit) (all []int) {
	t := p.typ(e).Underlying()
	if to, ok := t.(*types.Pointer); ok {
		t = to.Elem().Underlying()
	}
	for i, one := range e.Elts {
		pair, named := one.(*ast.KeyValueExpr)
		if named {
			one = pair.Value
		}
		switch t := t.(type) {
		case *types.Struct:
			field := t.Field(min(i, t.NumFields()-1))
			if named {
				field = p.info.Uses[pair.Key.(*ast.Ident)].(*types.Var)
			}
			if from := p.as(one, field.Type()); !p.oursToo(field) {
				all = append(all, from...)
			} else if len(p.nodes) > 0 {
				p.into(from, []int{p.value(field)})
			}
		case *types.Map:
			all = append(append(all, p.as(pair.Key, t.Key())...), p.as(one, t.Elem())...)
		case interface{ Elem() types.Type }:
			all = append(all, p.as(one, t.Elem())...)
		}
	}
	return all
}

// ---- a call ----

// quiet are the packages that keep what they are given to themselves, or say it to a page alone: what the
// database could not do names a table and a column.
var quiet = []string{"database/sql", "database/sql/driver", "html/template", "text/template", "context", "sync", "sync/atomic", "time", "testing"}

func (p *Program) call(e *ast.CallExpr) []int {
	if all, read := p.done[e]; read {
		return all
	}
	p.done[e] = nil
	fun := ast.Unparen(e.Fun)
	if p.info.Types[fun].IsType() {
		n := p.node(key{e, 'r', 0}, p.typ(e))
		p.done[e] = []int{n}
		p.into(p.as(e.Args[0], p.typ(e)), []int{n})
		return p.done[e]
	}
	if p.info.Types[fun].IsBuiltin() {
		return p.builtin(e, fun)
	}
	sig, ok := p.typ(fun).Underlying().(*types.Signature)
	if !ok {
		return nil
	}
	all := make([]int, sig.Results().Len())
	for i := range all {
		all[i] = p.node(key{e, 'r', i}, sig.Results().At(i).Type())
	}
	p.done[e] = all
	args := make([][]int, 0, len(e.Args))
	kind := func(i int) types.Type {
		if sig.Variadic() && i >= sig.Params().Len()-1 {
			last := sig.Params().At(sig.Params().Len() - 1).Type()
			if of, ok := last.(*types.Slice); ok && !e.Ellipsis.IsValid() {
				return of.Elem()
			}
			return last
		}
		return sig.Params().At(i).Type()
	}
	if len(e.Args) == 1 && sig.Params().Len() > 1 && p.each(e.Args[0]) != nil {
		for _, one := range p.each(e.Args[0]) {
			args = append(args, []int{one})
		}
	} else {
		for i, one := range e.Args {
			args = append(args, p.as(one, kind(i)))
		}
	}
	var to []*types.Func // which it can be
	var on ast.Expr      // whose method it is
	if name := called(fun); name != nil {
		if fn, ok := p.info.Uses[name].(*types.Func); ok {
			to = p.behind(fn.Origin())
			if sel, ok := fun.(*ast.SelectorExpr); ok && fn.Signature().Recv() != nil {
				on = sel.X
			}
		}
	}
	if to != nil && len(to) == 0 { // of an interface of ours, and only somebody else's type stands behind it
		for i, from := range args {
			if !points(e, i) {
				p.into(from, all)
			}
		}
		fn := p.info.Uses[called(fun)].(*types.Func)
		p.back[fn] = append(p.back[fn], all...)
		p.scans(fn, on, e)
		return all
	}
	p.asks(e, args, all)
	if to == nil { // a value
		for _, fn := range p.of(fun) {
			if of := signature(p.nodes[fn].typ); of != nil {
				p.held(fn, of, e, args, all)
			}
		}
		return all
	}
	for _, fn := range to {
		if p.ours(fn) {
			p.calls = append(p.calls, p.now)
			p.gave(p.value(fn), fn.Signature(), len(p.calls)-1, on, e, args, all)
			continue
		}
		p.others(fn, on, e, args, all)
	}
	return all
}

func called(fun ast.Expr) *ast.Ident {
	switch fun := ast.Unparen(fun).(type) {
	case *ast.Ident:
		return fun
	case *ast.SelectorExpr:
		return fun.Sel
	case *ast.IndexExpr:
		return called(fun.X)
	case *ast.IndexListExpr:
		return called(fun.X)
	}
	return nil
}

// behind is the function itself, or of an interface those of all that can stand behind it.
func (p *Program) behind(fn *types.Func) []*types.Func {
	of := fn.Signature().Recv()
	if of == nil || !types.IsInterface(of.Type()) || !p.ours(fn) {
		return []*types.Func{fn}
	}
	all := []*types.Func{}
	wants, _ := of.Type().Underlying().(*types.Interface)
	for _, one := range p.made {
		if wants == nil || !types.Implements(one, wants) {
			continue
		}
		if is, _, _ := types.LookupFieldOrMethod(one, true, fn.Pkg(), fn.Name()); is != nil {
			if does, ok := is.(*types.Func); ok && !slices.Contains(all, does.Origin()) {
				all = append(all, does.Origin())
			}
		}
	}
	return all
}

// gave is a call of a function of ours, or of one that a value holds.
func (p *Program) gave(fn int, sig *types.Signature, call int, on ast.Expr, e *ast.CallExpr, args [][]int, all []int) {
	if on != nil && sig.Recv() != nil {
		for _, one := range p.of(on) {
			p.flow(one, p.node(key{fn, 'p', -1}, sig.Recv().Type()), call)
		}
	}
	for i, from := range args {
		if sig.Params().Len() == 0 {
			break
		}
		to := p.gets(fn, min(i, sig.Params().Len()-1), sig)
		for _, one := range from {
			p.flow(one, to, call)
		}
		if i < len(e.Args) && i < sig.Params().Len() && !(sig.Variadic() && i == sig.Params().Len()-1) { // and what it writes where that points
			if _, points := p.typ(e.Args[i]).Underlying().(*types.Pointer); points {
				for _, there := range p.place(e.Args[i]) {
					p.flows(p.value(sig.Params().At(i)), there, call, false, 3)
				}
			}
		}
	}
	for i, one := range all {
		if i < sig.Results().Len() {
			p.flows(p.gives(fn, i, sig), one, call, false, 3)
		}
	}
}

// others is a call of what somebody else wrote.
func (p *Program) others(fn *types.Func, on ast.Expr, e *ast.CallExpr, args [][]int, all []int) {
	path := ""
	if fn.Pkg() != nil {
		path = fn.Pkg().Path()
	}
	for i, from := range args {
		n := p.node(key{e, 'p', i}, types.NewInterfaceType(nil, nil))
		if i < len(e.Args) && len(args) == len(e.Args) {
			p.nodes[n].typ = p.typ(e.Args[i])
			if len(p.fields(p.typ(e.Args[i]), map[types.Type]bool{})) > 0 {
				p.nodes[n].typ = types.Universe.Lookup("any").Type()
			}
		}
		p.into(from, []int{n})
		p.given[fn] = append(p.given[fn], n)
		if isLog(fn, e, p) {
			p.nodes[n].given = true
			p.sinks, p.lines[p.now] = append(p.sinks, n), true
		}
		for _, one := range from { // a function that it calls
			if of := signature(p.nodes[one].typ); of != nil {
				for j := range of.Results().Len() {
					p.into([]int{p.gives(one, j, of)}, all)
				}
				for j := range of.Params().Len() {
					for _, other := range args {
						p.into(other, []int{p.gets(one, j, of)})
					}
				}
			}
		}
	}
	p.back[fn] = append(p.back[fn], all...)
	p.scans(fn, on, e)
	p.writes(fn, on, e)
	if slices.Contains(quiet, path) || strings.HasPrefix(path, "modernc.org/") {
		return
	}
	var whose []int
	if on != nil {
		for _, one := range p.place(on) { // it can keep what it is given: one of this function, or what is there to be written into
			if writes, _, _ := types.LookupFieldOrMethod(p.typ(on), true, nil, "Write"); !p.nodes[one].shared || writes != nil {
				whose = append(whose, one)
			}
		}
		p.into(p.of(on), all)
	}
	for i := range args {
		n := []int{p.node(key{e, 'p', i}, nil)}
		p.into(n, all)
		p.into(n, whose)
		for j, one := range e.Args {
			if points(e, j) && !points(e, i) {
				p.into(n, p.place(one))
			}
		}
	}
	for j, one := range e.Args { // what a reader reads
		if on != nil && points(e, j) {
			p.into(p.of(on), p.filled(one))
		}
	}
}

// filled is where a call puts what it reads into an argument that points: with all its fields, if they are ours.
func (p *Program) filled(e ast.Expr) []int {
	all := p.place(e)
	for _, one := range p.fields(p.typ(e), map[types.Type]bool{}) {
		if p.nodes[one].shared {
			all = append(all, one)
		}
	}
	return all
}

// ---- a question to the database ----

var aSelect = regexp.MustCompile(`(?is)\bselect\s+(?:distinct\s+)?(.*?)(?:\bfrom\b|$)`)

// asks notes what gives the rows of a question back: a row, or what a helper read of them.
func (p *Program) asks(e *ast.CallExpr, args [][]int, all []int) {
	var columns []string
	for _, one := range e.Args {
		if types.Identical(p.typ(one).Underlying(), types.Typ[types.String]) || p.info.Types[one].Value != nil {
			for _, m := range aSelect.FindAllStringSubmatch(p.written(one), -1) {
				columns = append(columns, m[1])
			}
		}
	}
	if len(columns) == 0 {
		return
	}
	is := selecting{columns: strings.Join(columns, ", ")}
	for _, n := range all {
		if !types.Identical(p.nodes[n].typ, types.Universe.Lookup("error").Type()) {
			is.into = append(is.into, n)
		}
	}
	for i := range args { // and what does something with each
		if i >= len(e.Args) {
			break
		}
		if does, ok := ast.Unparen(e.Args[i]).(*ast.FuncLit); ok {
			sig := p.typ(does).(*types.Signature)
			for j := range sig.Params().Len() {
				is.into = append(is.into, p.gets(p.of(does)[0], j, sig))
			}
		}
	}
	p.selects[e] = is
}

// written is what is written out in an expression, with "?" for the rest.
func (p *Program) written(e ast.Expr) string {
	if is := p.info.Types[e].Value; is != nil && is.Kind() == constant.String {
		return constant.StringVal(is)
	}
	switch e := e.(type) {
	case *ast.ParenExpr:
		return p.written(e.X)
	case *ast.BinaryExpr:
		return p.written(e.X) + p.written(e.Y)
	}
	return "?"
}

// scans has what is in a row be in the variables that it is read into. A field is one for the whole
// program, and is followed from where an email goes to.
func (p *Program) scans(fn *types.Func, on ast.Expr, e *ast.CallExpr) {
	if fn.Name() != "Scan" || on == nil || fn.Pkg() == nil || fn.Pkg().Path() == "fmt" {
		return
	}
	from := p.of(on)
	into := make([][]int, len(e.Args))
	for i, one := range e.Args {
		for _, n := range p.place(one) {
			if points(e, i) && !p.nodes[n].shared {
				into[i] = append(into[i], n)
			}
		}
	}
	if asked, ok := ast.Unparen(on).(*ast.CallExpr); ok {
		if columns := listed(p.selects[asked].columns); len(columns) == len(into) {
			for i, one := range into {
				p.columns = append(p.columns, selecting{columns[i], one})
			}
			delete(p.selects, asked)
			return
		}
	}
	for _, one := range into {
		p.into(from, one)
	}
}

// listed is a list of columns, one by one.
func listed(columns string) (all []string) {
	deep, begin := 0, 0
	for i, c := range columns {
		switch {
		case c == '(':
			deep++
		case c == ')':
			deep--
		case c == ',' && deep == 0:
			all = append(all, columns[begin:i])
			begin = i + 1
		}
	}
	return append(all, columns[begin:])
}

// ---- a writer ----

// writes notes what is given to a writer.
func (p *Program) writes(fn *types.Func, on ast.Expr, e *ast.CallExpr) {
	by, says := on, e.Args
	switch name := fn.FullName(); {
	case (strings.HasPrefix(name, "fmt.Fprint") || name == "io.WriteString") && len(e.Args) > 0:
		by, says = e.Args[0], e.Args[1:]
	case on == nil || fn.Name() != "Write" && fn.Name() != "WriteString":
		return
	}
	is := printing{by: p.of(by), where: p.now}
	for i := range says {
		is.says = append(is.says, p.node(key{e, 'p', len(e.Args) - len(says) + i}, nil))
	}
	p.prints = append(p.prints, is)
}

// printed has what is written by a writer that is the log's be in a line. One that somebody hands to a
// function is no longer it: a command says to whoever runs it what they asked for.
func (p *Program) printed() {
	todo := p.Back("log.Writer")
	for k, n := range p.ids {
		if of, ok := k.of.(*types.Var); ok && of.Pkg() != nil && of.Pkg().Path() == "os" && of.Name() == "Stderr" {
			todo = append(todo, n)
		}
	}
	is := map[int]bool{}
	for len(todo) > 0 {
		now := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if !is[now] {
			is[now] = true
			todo = append(todo, p.nodes[now].to...)
		}
	}
	for _, one := range p.prints {
		if slices.ContainsFunc(one.by, func(n int) bool { return is[n] }) {
			p.lines[one.where] = true
			for _, n := range one.says {
				p.nodes[n].given = true
				p.sinks = append(p.sinks, n)
			}
		}
	}
}

// points says whether the call can write into this argument.
func points(e *ast.CallExpr, i int) bool {
	if i >= len(e.Args) {
		return false
	}
	by, ok := ast.Unparen(e.Args[i]).(*ast.UnaryExpr)
	return ok && by.Op == token.AND
}

// held is a call of a function that a value holds. Which one that is was said where it was put in there.
func (p *Program) held(fn int, sig *types.Signature, e *ast.CallExpr, args [][]int, all []int) {
	for i, from := range args {
		if sig.Params().Len() == 0 {
			break
		}
		n := p.node(key{e, 'p', i}, sig.Params().At(min(i, sig.Params().Len()-1)).Type())
		p.nodes[n].given = true
		p.into(from, []int{n})
		p.flow(n, p.gets(fn, min(i, sig.Params().Len()-1), sig), 0)
	}
	for i, one := range all {
		if i < sig.Results().Len() {
			p.flow(p.gives(fn, i, sig), one, 0)
		}
	}
}

func isLog(fn *types.Func, e *ast.CallExpr, p *Program) bool {
	if fn.Pkg() == nil {
		return false
	}
	switch fn.Pkg().Path() {
	case "log":
		return !slices.Contains([]string{"New", "SetOutput", "SetFlags", "SetPrefix"}, fn.Name())
	case "log/slog":
		return true
	case "fmt":
		if len(e.Args) > 0 && strings.HasPrefix(fn.Name(), "Fprint") {
			sel, ok := ast.Unparen(e.Args[0]).(*ast.SelectorExpr)
			return ok && sel.Sel.Name == "Stderr" && p.info.Uses[sel.Sel].Pkg().Path() == "os"
		}
	}
	return false
}

func (p *Program) builtin(e *ast.CallExpr, fun ast.Expr) []int {
	name := called(fun).Name
	thrown := p.node(key{"panic", 'v', 0}, types.Universe.Lookup("any").Type())
	p.nodes[thrown].shared = true
	switch name {
	case "append", "min", "max":
		n := p.node(key{e, 'r', 0}, p.typ(e))
		p.done[e] = []int{n}
		for _, one := range e.Args {
			typ := p.typ(e)
			if of, ok := typ.Underlying().(*types.Slice); ok && !e.Ellipsis.IsValid() {
				typ = of.Elem()
			}
			p.into(p.as(one, typ), []int{n})
		}
	case "copy":
		p.into(p.of(e.Args[1]), p.place(e.Args[0]))
	case "panic":
		p.into(p.as(e.Args[0], p.nodes[thrown].typ), []int{thrown})
	case "recover":
		p.done[e] = []int{thrown}
	}
	return p.done[e]
}

// ---- where it goes ----

// Kind is what a value has to be to be followed.
type Kind func(types.Type) bool

// Text is what can hold words, however deep.
func Text(t types.Type) bool { return holds(t, 4, types.IsString) }

// TextOrAnswer is that, and yes or no.
func TextOrAnswer(t types.Type) bool {
	return holds(t, 4, types.IsString|types.IsBoolean)
}

func holds(t types.Type, deep int, basic types.BasicInfo) bool {
	if t == nil {
		return true
	}
	if deep == 0 {
		return false
	}
	if named, ok := types.Unalias(t).(*types.Named); ok && named.Obj().Pkg() != nil {
		if path := named.Obj().Pkg().Path(); path == "database/sql" && slices.Contains([]string{"Row", "Rows"}, named.Obj().Name()) {
			return true
		} else if slices.Contains(quiet, path) || path == "regexp" || path == "net/http" && slices.Contains([]string{"Request", "ResponseWriter"}, named.Obj().Name()) {
			return false
		}
	}
	switch is := t.Underlying().(type) {
	case *types.Basic:
		return is.Info()&basic != 0 || is.Kind() == types.Byte
	case *types.Interface: // what is thrown, an error, or what says of itself
		if is.NumMethods() == 0 {
			return true
		}
		for one := range is.Methods() { // or what is read from it
			if slices.Contains([]string{"Error", "String", "Read", "Scan"}, one.Name()) {
				return true
			}
		}
		return false
	case *types.Signature: // a loop over it
		return is.Results().Len() == 0 && is.Params().Len() == 1 && signature(is.Params().At(0).Type()) != nil
	case *types.Map:
		return holds(is.Key(), deep-1, basic) || holds(is.Elem(), deep-1, basic)
	case *types.Struct: // ours are followed by their fields
		for one := range is.Fields() {
			if one.Pkg() != nil && !strings.HasPrefix(one.Pkg().Path()+"/", module) && one.Pkg().Path() != "fixture" {
				return true
			}
		}
		return false
	case interface{ Elem() types.Type }:
		return holds(is.Elem(), deep-1, basic)
	}
	return false
}

// Flow is where the values of one kind go.
type Flow struct {
	*Program
	is           []bool        // of that kind
	past, before map[int][]int // what a call gives back has it from what the call is given
}

// Under is what is read of a map by one of these keys, written out.
func (p *Program) Under(keys ...string) (these []int) {
	for _, name := range keys {
		these = append(these, p.keys[name]...)
	}
	return these
}

// Flow follows the values of that kind, but for these.
func (p *Program) Flow(kind Kind, but ...int) *Flow {
	f := &Flow{p, make([]bool, len(p.nodes)), map[int][]int{}, map[int][]int{}}
	for i, n := range p.nodes {
		f.is[i] = kind(n.typ)
	}
	for _, n := range but {
		f.is[n] = false
	}
	type path struct{ n, end int }
	seen, ends := map[path]bool{}, map[int][]int{}
	var todo []path
	add := func(n, end int) {
		if one := (path{n, end}); f.is[n] && !seen[one] {
			seen[one] = true
			ends[n] = append(ends[n], end)
			todo = append(todo, one)
		}
	}
	for i, n := range p.nodes {
		if len(n.out) > 0 {
			add(i, i)
		}
	}
	for len(todo) > 0 {
		now := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		n := &p.nodes[now.n]
		if n.shared {
			continue
		}
		for _, one := range n.from {
			add(one, now.end)
		}
		for _, one := range f.before[now.n] {
			add(one, now.end)
		}
		for _, given := range n.in {
			for _, got := range p.nodes[now.end].out {
				if given.call == got.call && f.is[given.node] && f.is[got.node] && !slices.Contains(f.past[given.node], got.node) {
					f.past[given.node] = append(f.past[given.node], got.node)
					f.before[got.node] = append(f.before[got.node], given.node)
					for _, end := range slices.Clone(ends[got.node]) {
						add(given.node, end)
					}
				}
			}
		}
	}
	return f
}

// from is every value that has something of these: true where that is so whoever calls the function it is
// in, and false where it came with a call.
func (f *Flow) from(these []int) map[int]bool { return f.reach(these, false) }

// into is every value that these have something of: true in the function they are in and where that is
// called from, and false in what those call.
func (f *Flow) into(these []int) map[int]bool { return f.reach(these, true) }

func (f *Flow) reach(these []int, back bool) map[int]bool {
	got := map[int]bool{}
	var todo []int
	add := func(n int, whoever bool) {
		whoever = whoever || f.nodes[n].shared
		if had, ok := got[n]; f.is[n] && (!ok || whoever && !had) {
			got[n] = whoever
			todo = append(todo, n)
		}
	}
	for _, one := range these {
		add(one, true)
	}
	for len(todo) > 0 {
		now := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		n, past, whoever := &f.nodes[now], f.past, got[now]
		next, up, down := n.to, n.out, n.gives
		if back {
			next, past, up, down = n.from, f.before, n.in, n.gets
		}
		for _, one := range next {
			add(one, whoever)
		}
		for _, one := range past[now] {
			add(one, whoever)
		}
		for _, one := range down {
			add(one.node, false)
		}
		if whoever {
			for _, one := range up {
				add(one.node, true)
			}
		}
	}
	return got
}

// Given is what every call of such a function that somebody else wrote is given, and Back what it gives
// back: by the full name, or for a method of an interface of ours by how it is called.
func (p *Program) Given(names ...string) []int { return under(p.given, names) }
func (p *Program) Back(names ...string) []int  { return under(p.back, names) }

// Read is every reading of such a field of a type that somebody else wrote, by its full name.
func (p *Program) Read(fields ...string) (these []int) {
	for _, name := range fields {
		these = append(these, p.theirFields[name]...)
	}
	return these
}

// Selected is what is read of the database out of a column whose name one of these words is in.
func (p *Program) Selected(words ...string) (these []int) {
	add := func(one selecting) {
		if slices.ContainsFunc(words, func(word string) bool { return strings.Contains(strings.ToLower(one.columns), word) }) {
			these = append(these, one.into...)
		}
	}
	for _, one := range p.selects {
		add(one)
	}
	for _, one := range p.columns {
		add(one)
	}
	return these
}

func under(all map[*types.Func][]int, names []string) (these []int) {
	for fn, some := range all {
		if slices.Contains(names, fn.FullName()) {
			these = append(these, some...)
		}
	}
	return these
}

// chosen are what a form has by these names: they were ticked or carried along, and nobody typed them.
var chosen = []string{"ids", "form_ids", "scopes", "organization", "extra"}

// Lines are the functions of the program that write a line which can hold somebody's address, or which
// says or is there because an email was not sent. It goes by no name of ours: an address is whatever comes
// to the mail server as the one to write to, was typed into a page or sent with a request, or stands in such
// a column of the database, a line is what comes to a log, and between them each value is followed from call
// to call. addresses are the fields that an email goes to.
func (p *Program) Lines() (all, addresses map[string]bool) {
	const toServer = "(*net/smtp.Client).Rcpt"
	words, answers, sent := p.Flow(Text, p.Under(chosen...)...), p.Flow(TextOrAnswer), p.Back(toServer)
	whom := words.Origins(p.Given(toServer))
	// Each for itself: whoever gives a helper one of them is not seen where that has another already.
	all = words.Written(whom)
	for _, these := range [][]int{
		p.Back("(*net/http.Request).FormValue", "(*net/http.Request).PostFormValue", "(*net/http.Request).Referer", "(*net/url.URL).Query", "(net/url.Values).Get", "net/url.ParseQuery"),
		p.Read("net/http.Request.Form", "net/http.Request.PostForm", "net/http.Request.MultipartForm"),
		p.Read("net/http.Request.URL", "net/http.Request.RequestURI", "net/url.URL.RawQuery"),
		p.Read("net/http.Request.Body"),
		p.Selected("email", "username"),
	} {
		maps.Copy(all, words.Written(these))
	}
	maps.Copy(all, answers.Written(sent))
	maps.Copy(all, answers.Decided(sent))
	return all, words.Fields(whom)
}

// Origins are the values that these have something of, where that begins: what a field or a variable holds,
// and not what a helper is given by others as well.
func (f *Flow) Origins(these []int) (all []int) {
	whole := map[int]bool{} // what was typed behind the program's name, before it is taken apart
	for n := range f.from(f.typed()) {
		whole[n] = !types.Identical(f.nodes[n].typ.Underlying(), types.Typ[types.String])
	}
	for n, whoever := range f.into(these) {
		first := len(f.nodes[n].in)+len(f.nodes[n].gets) == 0 && !slices.ContainsFunc(f.nodes[n].from, func(one int) bool { return f.is[one] })
		if !whole[n] && (whoever || first) {
			all = append(all, n)
		}
	}
	return all
}

func (f *Flow) typed() (all []int) {
	for k, n := range f.ids {
		if of, ok := k.of.(*types.Var); ok && of.Pkg() != nil && of.Pkg().Path() == "os" && of.Name() == "Args" {
			all = append(all, n)
		}
	}
	return all
}

// Fields are the fields among these values, by their names.
func (f *Flow) Fields(these []int) map[string]bool {
	all := map[string]bool{}
	for k, n := range f.ids {
		if of, ok := k.of.(*types.Var); ok && of.IsField() && slices.Contains(these, n) {
			all[of.Name()] = true
		}
	}
	return all
}

// Written are the functions that put something of these values in a line, themselves or by giving it to one
// that does.
func (f *Flow) Written(these []int) map[string]bool {
	all, _ := f.lined(f.from(these))
	return all
}

// Decided are the functions that write a line, themselves or by one that they give it to, and decide
// something by one of these values.
func (f *Flow) Decided(these []int) map[string]bool {
	holds, all := f.from(these), map[string]bool{}
	_, lines := f.lined(nil)
	for where := range lines {
		all[where] = slices.ContainsFunc(f.conds[where], func(n int) bool { return holds[n] })
	}
	maps.DeleteFunc(all, func(_ string, so bool) bool { return !so })
	return all
}

// lined goes from the lines back to where what they say comes from.
func (f *Flow) lined(holds map[int]bool) (saying, all map[string]bool) {
	saying, all = map[string]bool{}, maps.Clone(f.lines)
	todo, seen := slices.Clone(f.sinks), map[int]bool{}
	for len(todo) > 0 {
		now := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if seen[now] || !f.is[now] {
			continue
		}
		seen[now] = true
		n := &f.nodes[now]
		if n.given {
			all[n.where] = true
			if holds[now] {
				saying[n.where] = true
			}
		}
		todo = append(append(todo, n.from...), f.before[now]...)
		if len(n.in) == 0 && slices.Contains(f.sinks, now) { // a log that is handed on: what whoever has it gives it
			for _, one := range n.gets {
				todo = append(todo, one.node)
			}
		}
		if holds[now] {
			continue // that is so here already, whoever gives it
		}
		for _, given := range n.in {
			all[f.calls[given.call]] = true
			saying[f.calls[given.call]] = saying[f.calls[given.call]] || holds[given.node]
			todo = append(todo, given.node)
		}
	}
	maps.DeleteFunc(saying, func(_ string, so bool) bool { return !so })
	return saying, all
}
