package astcheck

import (
	"cmp"
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Dropped says where a test throws away what the function that asks returns, as "file:line", or
// "" where somebody looks at it. A step whose answer nobody looks at may quietly not have
// happened, and the function that makes it knows whether the answer is a good one, but not
// whether anybody reads it. The source does: a call that is a statement by itself drops what it
// returns, one after "return" hands it on to the next caller, and any other use of it is a look.
// "_ = " is one too: it says that any answer will do. What is given to one of handsOn is used as
// what that one returns is.
//
// above is how many functions stand between the one that returns the answer and this: 0 if it asks
// for itself.
func Dropped(t testing.TB, above int) string {
	t.Helper()
	at := make([]uintptr, 32)
	frames := runtime.CallersFrames(at[:runtime.Callers(2+above, at)])
	callee, more := frames.Next()
	for more {
		var caller runtime.Frame
		if caller, more = frames.Next(); !strings.HasSuffix(caller.File, "_test.go") {
			return "" // the package testing, or a helper that is no test
		}
		switch useOf(t, caller.File, caller.Line, nameOf(callee.Function)) {
		case dropped:
			return caller.File[strings.LastIndex(caller.File, "/")+1:] + ":" + strconv.Itoa(caller.Line)
		case looked:
			return ""
		}
		callee = caller // it is handed on
	}
	return ""
}

// Seen fails where the answer to a step says in what it went wrong, and the test throws that away: the
// step may quietly not have happened. It is asked by the function that returns the answer, with above
// as in Dropped. A test that wants such an answer looks at it, and one to which any will do says so
// with "_ = ".
func Seen(t testing.TB, above int, what, wrong string) {
	t.Helper()
	if wrong == "" {
		return
	}
	if at := Dropped(t, above+1); at != "" {
		t.Errorf("%s: nobody looks at the answer to %.120s, which %.300s", at, what, wrong)
	}
}

type use int

const (
	looked use = iota
	dropped
	handedOn
)

// callAt is a call in a file: by which name, on which lines, and what becomes of its result.
type callAt struct {
	name        string
	first, last int
	size        token.Pos
	use         use
}

var callsIn sync.Map // by the path of a file, func() ([]callAt, error)

// useOf is what becomes of the result of a function that is called on a line. A function without
// a name, "", is whichever call there is the smallest.
func useOf(t testing.TB, file string, line int, name string) use {
	t.Helper()
	read, _ := callsIn.LoadOrStore(file, sync.OnceValues(func() ([]callAt, error) { return readCalls(file, nil) }))
	calls, err := read.(func() ([]callAt, error))()
	if err != nil {
		t.Fatalf("astcheck: what becomes of an answer is read from the source, which can't be: %v", err)
	}
	var there []callAt
	for _, c := range calls {
		if c.first <= line && line <= c.last && (name == "" || c.name == name) {
			there = append(there, c)
		}
	}
	if len(there) == 0 {
		return looked
	}
	return slices.MinFunc(there, func(a, b callAt) int { return cmp.Compare(a.size, b.size) }).use
}

// handsOn are helpers that return the answer they are given and don't judge it: "return
// plainly(v.lands(a))" is no look at where it lands.
var handsOn = []string{"plainly", "mainOf", "notToStripe"}

// readCalls reads the calls of a file, or of src if there is one.
func readCalls(file string, src any) (all []callAt, err error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	uses := map[ast.Expr]use{}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ExprStmt:
			uses[n.X] = dropped
		case *ast.GoStmt:
			uses[n.Call] = dropped
		case *ast.DeferStmt:
			uses[n.Call] = dropped
		case *ast.ReturnStmt:
			if len(n.Results) == 1 {
				uses[n.Results[0]] = handedOn
			}
		case *ast.CallExpr:
			name := ""
			if id := called(n.Fun); id != nil {
				name = id.Name
			}
			if slices.Contains(handsOn, name) { // it is read before what it is given
				for _, arg := range n.Args {
					uses[arg] = uses[n]
				}
			}
			all = append(all, callAt{name, fset.Position(n.Pos()).Line, fset.Position(n.End()).Line, n.End() - n.Pos(), uses[n]})
		}
		return true
	})
	return all, nil
}

var noName = regexp.MustCompile(`^(func)?\d+$`)

// nameOf is the name of a function without its package and its receiver, or "" of one that has none.
func nameOf(function string) string {
	function = strings.TrimSuffix(strings.TrimSuffix(function, "[...]"), "-fm")
	name := function[strings.LastIndex(function, ".")+1:]
	if noName.MatchString(name) || strings.HasPrefix(name, "gowrap") {
		return ""
	}
	return name
}
