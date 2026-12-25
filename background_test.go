package main

import (
	"go/ast"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// A panic beside a request ends the whole program, with every organization in it, unless it is
// caught where it happens (T11 of phase 2). What internal/underway begins is tested there, and
// a tool of an agent, which the library runs beside its request, in internal/mcpserver.

// catches says whether a goroutine does its work through what keeps a panic to itself.
func catches(at ast.Node) (found bool) {
	ast.Inspect(at, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if to, ok := call.Fun.(*ast.SelectorExpr); ok {
				of, _ := to.X.(*ast.Ident)
				found = found || of != nil && of.Name == "safe" && to.Sel.Name == "Do" || to.Sel.Name == "round"
			}
		}
		return !found
	})
	return found
}

// uncaught are the goroutines of a file, and what is done after a time, that catch nothing.
func uncaught(f *ast.File) (n int) {
	begun := map[int]bool{}
	for _, pos := range goStatements(f) {
		begun[int(pos)] = true
	}
	ast.Inspect(f, func(node ast.Node) bool {
		if node != nil && begun[int(node.Pos())] {
			switch node.(type) {
			case *ast.GoStmt, *ast.CallExpr:
				delete(begun, int(node.Pos()))
				if !catches(node) {
					n++
				}
			}
		}
		return true
	})
	return n
}

var endsTheProgram = astcheck.Detector{
	Name:  "something in the background whose panic ends the program",
	Match: func(f *ast.File) bool { return uncaught(f) > 0 },
	Positive: map[string]string{
		"a function":            "package a\nfunc b() { go func() { d() }() }\n",
		"one that has a name":   "package a\nfunc b() { go d() }\n",
		"after some time":       "package a\nimport \"time\"\nfunc b() { time.AfterFunc(1, func() { d() }) }\n",
		"beside one that holds": "package a\nfunc b() { go safe.Do(\"x\", d); go d() }\n",
	},
	Negative: map[string]string{
		"held":             "package a\nfunc b() { go safe.Do(\"x\", d) }\n",
		"held, each round": "package a\nfunc b() { go func() { for { safe.Do(\"x\", d) } }() }\n",
		"after some time":  "package a\nimport \"time\"\nfunc b() { time.AfterFunc(1, func() { safe.Do(\"x\", d) }) }\n",
	},
}

// TestNothingInTheBackgroundEndsTheProgram: whatever is begun beside a request, now or later.
func TestNothingInTheBackgroundEndsTheProgram(t *testing.T) { // ORG-AC15
	t.Parallel()
	endsTheProgram.Verify(t)
	// Those that may, how many there are, and why.
	may := map[string]struct {
		n   int
		why string
	}{
		"stop.go":                         {2, "one waits for the signal to stop, the other takes connections: without either there is no program, and net/http catches what a request does"},
		"internal/handler/tokens_made.go": {1, "it takes one key out of a map"},
	}
	ofTests := []string{"internal/postbox", "internal/ownnet", "internal/dbfail", "testdata/"}
	files := 0
	for _, folder := range astcheck.Folders(t, ".") {
		_, all := astcheck.Package(t, folder)
	next:
		for path, f := range all {
			for _, one := range ofTests {
				if strings.HasPrefix(path, one) {
					continue next
				}
			}
			files++
			if n := uncaught(f); n != may[path].n {
				t.Errorf("ORG-AC15 %s begins %d things in the background that catch no panic, want %d", path, n, may[path].n)
			}
		}
	}
	if files < 100 {
		t.Errorf("%d files were looked at, so this tests little", files)
	}
}
