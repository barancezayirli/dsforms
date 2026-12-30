package dbconn

import (
	"go/ast"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// canBeCancelled: a write that is cancelled as it ends may be stored though its caller is told that it is not, so whoever
// writes hands on no context that can end. What only reads may be left: a SELECT that stands in the call, and
// dbconn.Reading.
var canBeCancelled = astcheck.Detector{
	Name: "a write, or what may be one, with a context that can end",
	Match: func(f *ast.File) (found bool) {
		contexts := astcheck.ImportedAs(f, "context")
		endless := func(e ast.Expr) bool {
			call, ok := e.(*ast.CallExpr)
			if !ok {
				return false
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Background" {
				return false
			}
			from, ok := sel.X.(*ast.Ident)
			return ok && contexts[from.Name]
		}
		reads := func(args []ast.Expr) bool {
			if len(args) < 2 {
				return false
			}
			words := strings.Fields(strings.ToUpper(strings.Join(astcheck.Strings(args[1]), " ")))
			return len(words) > 0 && words[0] == "SELECT"
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			switch sel.Sel.Name {
			case "ExecContext", "PrepareContext", "BeginTx", "Conn":
				found = found || !endless(call.Args[0])
			case "QueryContext", "QueryRowContext":
				found = found || !endless(call.Args[0]) && !reads(call.Args)
			}
			return true
		})
		return found
	},
	Positive: map[string]string{
		"of a request":         `package p; func f() { db.ExecContext(r.Context(), "DELETE FROM t") }`,
		"handed in":            `package p; func f() { db.ExecContext(ctx, "DELETE FROM t") }`,
		"with a limit":         `package p; import "context"; func f() { ctx, done := context.WithTimeout(context.Background(), 1); defer done(); s.DB().ExecContext(ctx, "DELETE FROM t") }`,
		"a transaction":        `package p; func f() { db.BeginTx(ctx, nil) }`,
		"a connection":         `package p; func f() { db.Conn(ctx) }`,
		"prepared":             `package p; func f() { db.PrepareContext(ctx, "DELETE FROM t") }`,
		"asked for its row":    `package p; func f() { db.QueryRowContext(ctx, "UPDATE t SET a = 1 RETURNING a") }`,
		"nobody knows what":    `package p; func f() { db.QueryContext(ctx, q) }`,
		"another's Background": `package p; import "context"; var _ context.Context; func f() { db.ExecContext(job.Background(), "DELETE FROM t") }`,
	},
	Negative: map[string]string{
		"endless":              `package p; import "context"; func f() { db.ExecContext(context.Background(), "DELETE FROM t") }`,
		"by another name":      `package p; import c "context"; func f() { db.BeginTx(c.Background(), nil) }`,
		"no context":           `package p; func f() { db.Exec("DELETE FROM t"); db.Begin() }`,
		"a read":               `package p; func f() { db.QueryRowContext(ctx, "SELECT " + columns + " FROM t") }`,
		"something without it": `package p; func f() { pool.Conn() }`,
	},
}

func TestNoWriteOfTheProgramCanBeCancelled(t *testing.T) { // F3
	t.Parallel()
	canBeCancelled.Verify(t)
	for _, dir := range astcheck.Folders(t, "../..") {
		if dir == "../../internal/dbconn" || dir == "../../internal/dbfail" { // what hands it on, and what only tests use
			continue
		}
		_, files := astcheck.Package(t, dir)
		for name, f := range files {
			if canBeCancelled.Match(f) {
				t.Errorf("F3 %s: %s", name, canBeCancelled.Name)
			}
		}
	}
}
