package plan_test

import (
	"go/ast"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// reaches finds a file that takes more than what it is given: a package of ours or
// of somebody else, a database, a file, the network, or the computer's clock.
var reaches = astcheck.Detector{
	Name: "reaches past what it is given",
	Match: func(f *ast.File) bool {
		for _, imp := range f.Imports {
			path := strings.Trim(imp.Path.Value, "`\"")
			first, _, _ := strings.Cut(path, "/")
			if strings.Contains(first, ".") || slices.Contains([]string{"database", "io", "net", "os", "syscall"}, first) ||
				path == "time" && imp.Name != nil && imp.Name.Name == "." { // then nothing below shows where a name is from
				return true
			}
		}
		clock := astcheck.ImportedAs(f, "time")
		found := false
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || !slices.Contains([]string{"Now", "Since", "Until", "After", "AfterFunc", "NewTimer", "NewTicker", "Tick", "Sleep", "LoadLocation"}, sel.Sel.Name) {
				found = found || ok && sel.Sel.Name == "Local" // time.Local, and the method of a time
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && clock[pkg.Name] {
				found = true
			}
			return true
		})
		return found
	},
	Positive: map[string]string{
		"a package of ours":        `package x; import _ "github.com/barancezayirli/formward/internal/store"`,
		"a database":               `package x; import _ "database/sql"`,
		"a file":                   `package x; import "os"; var on = os.Getenv("PLAN")`,
		"the clock":                `package x; import "time"; var now = time.Now()`,
		"the clock by another way": `package x; import t "time"; func f(d t.Time) t.Duration { return t.Since(d) }`,
		"the computer's zone":      `package x; import "time"; func f(d time.Time) time.Time { return d.In(time.Local) }`,
		"its zone, by a method":    `package x; import "time"; func f(d time.Time) time.Time { return d.UTC().Local() }`,
		"a zone from its files":    `package x; import "time"; var there, _ = time.LoadLocation("Europe/Berlin")`,
		"the clock without a name": `package x; import . "time"; var now = Now()`,
	},
	Negative: map[string]string{
		"a time it is given": `package x; import "time"; func f(a, b time.Time) bool { return a.UTC().After(b) }`,
		"numbers and errors": `package x; import ("errors"; "fmt"); var err = fmt.Errorf("%w", errors.New("x"))`,
	},
}

func TestThePackageTakesNumbersAndGivesAnswers(t *testing.T) { // ORG-AC17, AGENTS.md §3
	t.Parallel()
	reaches.Verify(t)
	_, files := astcheck.Package(t, ".")
	for name, f := range files {
		if reaches.Match(f) {
			t.Errorf("%s %s", name, reaches.Name)
		}
	}
}
