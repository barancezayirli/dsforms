package astcheck

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"regexp"
	"strings"
)

var (
	// shortenedByFormat is a verb that writes no more than so many signs of a text: "%.40s".
	shortenedByFormat = regexp.MustCompile(`%[-+# 0-9\[\]]*\.(?:\d+|\*)[sqvxX]`)
	// shortenedBySQL is the start of a column, so many signs of it.
	shortenedBySQL = regexp.MustCompile(`(?i)\bsubstr(?:ing)?\([^()]+,\s*1\s*,\s*\d+\)`)
)

// Cuts are the functions that can shorten a text to a length, each as "file function": by a part of a
// string or of its runes or bytes, by a format, or in SQL. A part that ends where something was looked up
// in the text (strings.Index), or where cutter says, is no such place. A length is every other bound: a
// number over 1, what a function is given, a field, a counter, a place in a range.
//
// It does not see a text that is put together sign by sign until there are enough.
func (p *Program) Cuts(cutter string) map[string]bool {
	set := map[types.Object][]ast.Expr{} // what each variable is set to, nil for a counter or a place in a range
	sets := func(to, from ast.Expr) {
		if id, ok := to.(*ast.Ident); ok {
			if of := p.info.ObjectOf(id); of != nil {
				set[of] = append(set[of], from)
			}
		}
	}
	in := func(n ast.Node) string {
		where := p.fset.Position(n.Pos()).Filename
		for _, d := range p.bodies {
			if d != nil && d.Pos() <= n.Pos() && n.Pos() < d.End() {
				return where + " " + d.Name.Name
			}
		}
		return where
	}
	for _, d := range p.bodies {
		if d == nil {
			continue
		}
		ast.Inspect(d, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				for i, to := range n.Lhs {
					switch {
					case n.Tok != token.ASSIGN && n.Tok != token.DEFINE:
						sets(to, nil)
					case len(n.Lhs) == len(n.Rhs):
						sets(to, n.Rhs[i])
					default:
						sets(to, n.Rhs[0])
					}
				}
			case *ast.ValueSpec:
				for i, to := range n.Names {
					switch {
					case len(n.Values) == len(n.Names):
						sets(to, n.Values[i])
					case len(n.Values) == 1:
						sets(to, n.Values[0])
					}
				}
			case *ast.IncDecStmt:
				sets(n.X, nil)
			case *ast.RangeStmt:
				sets(n.Key, nil)
				sets(n.Value, n.X)
			}
			return true
		})
	}

	asked := map[types.Object]bool{}
	var length func(e ast.Expr) bool
	length = func(e ast.Expr) bool {
		switch e := e.(type) {
		case nil:
			return false
		case *ast.CallExpr:
			if p.info.Types[e.Fun].IsType() {
				return length(e.Args[0])
			}
			var called types.Object
			switch fun := ast.Unparen(e.Fun).(type) {
			case *ast.Ident:
				called = p.info.Uses[fun]
			case *ast.SelectorExpr:
				called = p.info.Uses[fun.Sel]
			}
			if is, ok := called.(*types.Builtin); ok {
				if is.Name() == "min" || is.Name() == "max" {
					for _, one := range e.Args {
						if length(one) {
							return true
						}
					}
				}
				return false // len
			}
			fn, ok := called.(*types.Func)
			if !ok || fn.Pkg() == nil {
				return true
			}
			switch fn.Pkg().Path() {
			case "strings", "bytes", "slices", "regexp":
				return false
			}
			return fn.Name() != cutter
		}
		if is := p.info.Types[e].Value; is != nil {
			n, exact := constant.Int64Val(constant.ToInt(is))
			return !exact || n > 1 || n < -1
		}
		switch e := e.(type) {
		case *ast.ParenExpr:
			return length(e.X)
		case *ast.UnaryExpr:
			return length(e.X)
		case *ast.IndexExpr:
			return length(e.X)
		case *ast.BinaryExpr:
			return length(e.X) || length(e.Y)
		case *ast.Ident:
			of := p.info.ObjectOf(e)
			if asked[of] {
				return false
			}
			from, known := set[of]
			if !known {
				return true
			}
			asked[of] = true
			defer delete(asked, of)
			for _, one := range from {
				if one == nil || length(one) {
					return true
				}
			}
			return false
		}
		return true
	}

	kind := func(e ast.Expr) string {
		typ := p.info.TypeOf(e)
		if typ == nil {
			return ""
		}
		switch is := typ.Underlying().(type) {
		case *types.Basic:
			if is.Info()&types.IsString != 0 {
				return "string"
			}
		case *types.Slice:
			if of, ok := is.Elem().Underlying().(*types.Basic); ok {
				return "[]" + of.Name()
			}
		}
		return ""
	}
	// aText says of bytes that they are made of a string.
	var aText func(e ast.Expr) bool
	aText = func(e ast.Expr) bool {
		switch e := ast.Unparen(e).(type) {
		case *ast.CallExpr:
			return p.info.Types[e.Fun].IsType() && kind(e.Args[0]) == "string"
		case *ast.Ident:
			of := p.info.ObjectOf(e)
			if asked[of] {
				return false
			}
			asked[of] = true
			defer delete(asked, of)
			for _, one := range set[of] {
				if one != nil && aText(one) {
					return true
				}
			}
		}
		return false
	}
	found := map[string]bool{}
	part := func(e ast.Expr, text bool) {
		s, ok := ast.Unparen(e).(*ast.SliceExpr)
		if !ok || !length(s.Low) && !length(s.High) {
			return
		}
		switch kind(s.X) {
		case "string", "[]rune", "[]int32":
			found[in(s)] = true
		case "[]byte", "[]uint8":
			if text || aText(s.X) {
				found[in(s)] = true
			}
		}
	}
	for e := range p.info.Types {
		switch e := e.(type) {
		case *ast.SliceExpr:
			part(e, false)
		case *ast.CallExpr:
			if len(e.Args) == 1 && p.info.Types[e.Fun].IsType() && kind(e) == "string" {
				part(e.Args[0], true)
			}
		case *ast.BasicLit:
			if e.Kind == token.STRING && (shortenedByFormat.MatchString(e.Value) || shortenedBySQL.MatchString(strings.Join(strings.Fields(e.Value), " "))) {
				found[in(e)] = true
			}
		}
	}
	return found
}
