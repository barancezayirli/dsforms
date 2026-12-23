package store

import (
	"go/ast"
	"regexp"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// writesWith is a statement that begins with WITH and writes.
var writesWith = regexp.MustCompile(`(?is)^\s*with\b.*\b(insert|update|delete|replace\s+into)\b`)

// rowsOutsideATransaction: a write is asked for its rows and not in a transaction, or
// begins with WITH. The queue knows a write that stands alone by its first word and
// by Exec, and would let these go round it: they would meet the first of the queue at
// SQLite, and be refused by luck. A transaction is what is called tx, and only what
// Begin gives may be called that.
var rowsOutsideATransaction = astcheck.Detector{
	Name: "a write that goes round the queue: it asks for its rows, or begins with WITH, outside a transaction",
	Match: func(f *ast.File) bool {
		goesRound := func(text string) bool {
			return strings.Contains(strings.ToUpper(text), "RETURNING") || writesWith.MatchString(text)
		}
		found := false
		inside := map[ast.Node]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if sel, ok := n.Fun.(*ast.SelectorExpr); ok {
					if id, ok := sel.X.(*ast.Ident); ok && id.Name == "tx" {
						for _, arg := range n.Args {
							inside[arg] = true
						}
					}
				}
			case *ast.AssignStmt:
				for i, left := range n.Lhs {
					id, ok := left.(*ast.Ident)
					if !ok || id.Name != "tx" {
						continue
					}
					call, ok := n.Rhs[min(i, len(n.Rhs)-1)].(*ast.CallExpr)
					var sel *ast.SelectorExpr
					if ok {
						sel, ok = call.Fun.(*ast.SelectorExpr)
					}
					found = found || !ok || sel.Sel.Name != "Begin" && sel.Sel.Name != "BeginTx"
				}
			}
			if inside[n] {
				return false
			}
			if lit, ok := n.(*ast.BasicLit); ok {
				for _, text := range astcheck.Strings(lit) {
					found = found || goesRound(text)
				}
			}
			return true
		})
		return found
	},
	Positive: map[string]string{
		"a row":               `package p; func f() { s.conn().QueryRow("UPDATE t SET a = 1 RETURNING a") }`,
		"rows":                `package p; func f() { db.QueryContext(ctx, "delete from t returning id") }`,
		"put together":        `package p; func f() { db.QueryRow("UPDATE t SET a = 1 " + "RETURNING " + columns) }`,
		"written down before": `package p; const q = "UPDATE t SET a = 1 RETURNING a"; func f() { db.QueryRow(q) }`,
		"a pool called tx":    `package p; func f() { tx := s.conn(); tx.QueryRow("UPDATE t SET a = 1 RETURNING a") }`,
		"begins with WITH":    `package p; func f() { db.Exec("WITH old AS (SELECT 1) DELETE FROM t WHERE id IN old") }`,
	},
	Negative: map[string]string{
		"in a transaction":  `package p; func f() { tx, err := s.conn().Begin(); tx.QueryRow("UPDATE t SET a = 1 " + "RETURNING " + columns) }`,
		"a WITH that reads": `package p; func f() { db.Query("WITH old AS (SELECT 1) SELECT * FROM old") }`,
		"a write alone":     `package p; func f() { db.Exec("UPDATE t SET a = 1") }`,
	},
}

// TestNoWriteAsksForItsRowOutsideATransaction is F3.
func TestNoWriteAsksForItsRowOutsideATransaction(t *testing.T) {
	t.Parallel()
	rowsOutsideATransaction.Verify(t)
	for _, dir := range []string{".", "../access", "../dbconn", "../service"} { // who writes to a data file
		_, files := astcheck.Package(t, dir)
		for name, f := range files {
			if rowsOutsideATransaction.Match(f) {
				t.Errorf("F3 %s: %s", name, rowsOutsideATransaction.Name)
			}
		}
	}
}
