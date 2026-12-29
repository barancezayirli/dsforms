package store

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// flattenQuery renders a string expression as text, replacing identifiers with
// their names, so `"SELECT "+heldColumns+" FROM submissions"` becomes
// `SELECT heldColumns FROM submissions`.
//
// Reconstructing the concatenation is the whole point: every real read in this
// package builds its query that way, so a scan that only inspected string
// literals would find nothing and pass while asserting nothing.
func flattenQuery(n ast.Expr) (string, bool) {
	switch e := n.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(e.Value)
		if err != nil {
			return "", false
		}
		return s, true
	case *ast.Ident:
		return e.Name, true
	case *ast.CallExpr:
		// heldColumnsFor("s") and friends: keep the function name.
		if id, ok := e.Fun.(*ast.Ident); ok {
			return id.Name, true
		}
		return "?", true
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		l, lok := flattenQuery(e.X)
		r, rok := flattenQuery(e.Y)
		if !lok || !rok {
			return "", false
		}
		return l + r, true
	}
	return "", false
}

// TestEverySubmissionReadUsesTheSharedColumnList guards the invariant that
// actually shipped a bug, rather than a list of the paths that exist today.
//
// store.Submission promises that every read populates every column. That was
// broken once: four of six paths hand-wrote a six-column SELECT, so an accepted
// row came back claiming it had never been notified, and a restored one reported
// score 0 while the database said 11. Fixing it routed every path through
// heldColumns and scanHeld.
//
// But "every path" was then guarded by a test naming four of them. A ninth path
// hand-writing its own column list is ordinary, reviewable-looking Go that the
// compiler cannot object to and that test cannot see. This scans the package's
// own source instead, so the guard cannot fall behind the code — the same move
// as spam.AllRules and its AST test.
func TestEverySubmissionReadUsesTheSharedColumnList(t *testing.T) {
	t.Parallel()

	fset, files := astcheck.Package(t, ".")

	var inspected int
	for path, file := range files {
		{
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				for _, arg := range call.Args {
					q, ok := flattenQuery(arg)
					if !ok {
						continue
					}
					norm := strings.Join(strings.Fields(q), " ")
					lower := strings.ToLower(norm)
					if !strings.HasPrefix(lower, "select") && !strings.Contains(lower, "returning") {
						continue
					}
					if !strings.Contains(lower, "submissions") {
						continue
					}
					// Aggregates and single-column probes read no Submission and
					// have no columns to populate.
					if countsOnly(lower) ||
						strings.HasPrefix(lower, "select id, rowid from submissions where") ||
						strings.HasPrefix(lower, "select cast(quarantinedsinceexpr as text), id, count(*) over () from submissions") ||
						strings.Contains(lower, "select is_held") ||
						// The names of the fields that messages have, which are no messages (fields.go).
						strings.HasPrefix(lower, "select distinct j.key from submissions") ||
						strings.Contains(lower, "submissions_fts") && !strings.Contains(norm, "heldColumns") && strings.Contains(lower, "rowid") {
						continue
					}
					inspected++
					if !strings.Contains(norm, "heldColumns") {
						pos := fset.Position(arg.Pos())
						t.Errorf("%s:%d builds a submissions read without heldColumns:\n\t%s\n"+
							"Use heldColumns/heldColumnsFor with scanHeld, or every quarantine "+
							"field on the returned Submission is silently zero.", path, pos.Line, norm)
					}
				}
				return true
			})
		}
	}

	// A scan that matches nothing passes while asserting nothing, which is worse
	// than no test. The count is the guard on the guard.
	if inspected < 5 {
		t.Fatalf("only %d submission reads inspected; the scan has stopped matching "+
			"the way queries are written and is no longer guarding anything", inspected)
	}
	t.Logf("inspected %d submission reads", inspected)
}

// countsOnly says of a query in small letters that it gives numbers of messages, and no message:
// each column is an aggregate, or it has one and groups by the others. MIN and MAX of several
// values are no aggregates, and a column beside an aggregate is that of some row where nothing
// groups. A query inside it that only counts, or asks whether there is one, is a number.
func countsOnly(query string) bool {
	for {
		from := strings.LastIndex(query, "(select ")
		if from < 0 {
			break
		}
		end, depth := from, 0
		for ; end < len(query); end++ {
			if query[end] == '(' {
				depth++
			} else if query[end] == ')' {
				if depth--; depth == 0 {
					break
				}
			}
		}
		if end == len(query) {
			return false
		}
		number := "'a query'"
		if countsOnly(query[from+1 : end]) {
			number = "1"
		}
		query = query[:from] + number + query[end+1:]
	}
	if !strings.Contains(query, "submissions") {
		return !strings.Contains(query, "'a query'")
	}
	columns, ok := selected(query)
	if !ok {
		return false
	}
	aggregates, numbers := 0, 0
	for _, one := range columns {
		if anAggregate.MatchString(one) {
			aggregates++
		} else if one == "1" {
			numbers++
		}
	}
	return aggregates+numbers == len(columns) || aggregates > 0 && strings.Contains(query, " group by ")
}

// selected is what stands between SELECT and FROM, by the commas outside of brackets.
func selected(query string) (columns []string, ok bool) {
	list, ok := strings.CutPrefix(query, "select ")
	depth, from := 0, 0
	for i := range len(list) {
		switch {
		case list[i] == '(':
			depth++
		case list[i] == ')':
			depth--
		case depth > 0:
		case strings.HasPrefix(list[i:], " from "):
			return append(columns, strings.TrimSpace(list[from:i])), ok
		case list[i] == ',':
			columns, from = append(columns, strings.TrimSpace(list[from:i])), i+1
		}
	}
	return nil, false
}

// anAggregate is one of a single value, also with another value for none.
var anAggregate = regexp.MustCompile(`^(?:coalesce\()?(?:count|sum|min|max)\((?:[^(),]|\([^()]*\))*\)(?:, ?\w+\))?(?: as \w+)?$`)

// TestWhatOnlyCounts is the control of the scan above: it still stops at each real list of
// columns, whatever is beside it.
func TestWhatOnlyCounts(t *testing.T) {
	t.Parallel()
	for query, want := range map[string]bool{
		"SELECT COUNT(*) FROM submissions WHERE form_id = ?":                                            true,
		"SELECT MIN(created_at) FROM submissions WHERE form_id = ? AND is_held = ?":                     true,
		"SELECT MAX(created_at), COUNT(*) FROM submissions":                                             true,
		"SELECT COALESCE(SUM(is_read), 0) FROM submissions":                                             true,
		"SELECT SUM(CASE WHEN is_read = 0 THEN 1 ELSE 0 END) AS unread FROM submissions":                true,
		"SELECT form_id, date(created_at) AS came, COUNT(*) FROM submissions GROUP BY form_id, came":    true,
		"SELECT id, form_id, data, created_at FROM submissions WHERE form_id = ?":                       false,
		"SELECT id, data, MIN(created_at) FROM submissions WHERE is_held = ?":                           false,
		"SELECT COUNT(*), data FROM submissions":                                                        false,
		"SELECT MAX(spam_score, 0) FROM submissions":                                                    false,
		"SELECT id, form_id, data FROM submissions ORDER BY MAX(created_at, held_at)":                   false,
		"SELECT id, data FROM submissions WHERE created_at = (SELECT MIN(created_at) FROM submissions)": false,
		"SELECT id, data FROM submissions WHERE 1 < (SELECT COUNT(*) FROM submissions)":                 false,
		"SELECT (SELECT COUNT(*) FROM forms), (SELECT COUNT(*) FROM submissions WHERE arrived)":         true,
		"SELECT (SELECT COUNT(*) FROM (SELECT 1 FROM submissions WHERE owed LIMIT 1)) > 0":              true,
		"SELECT f.id, (SELECT COUNT(*) FROM submissions WHERE form_id = f.id) FROM forms f":             true,
		"SELECT f.id, (SELECT data FROM submissions WHERE form_id = f.id LIMIT 1) FROM forms f":         false,
		"SELECT COUNT(*), (SELECT data FROM submissions LIMIT 1) FROM submissions":                      false,
		"UPDATE submissions SET is_read = 1 RETURNING id, data":                                         false,
	} {
		if got := countsOnly(strings.ToLower(query)); got != want {
			t.Errorf("%s only counts: %v, want %v", query, got, want)
		}
	}
}

// TestFlattenQueryHandlesTheWayQueriesAreWritten is the positive control for the
// scan above, and it exists because the first version of that scan inspected
// exactly zero queries.
//
// It matched string literals. Every real read in this package is a concatenation
// — "SELECT " + heldColumns + " FROM …" — so it walked the package, found
// nothing, reported success, and asserted nothing. A count floor catches that
// once the floor is right; it cannot catch a flattener that has stopped
// understanding a shape, because the count simply drops to something that still
// clears the bar.
//
// So the flattener is tested directly, on the shapes queries are actually
// written in.
func TestFlattenQueryHandlesTheWayQueriesAreWritten(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		expr string
		want string
	}{
		{"a plain literal", `"SELECT id FROM submissions"`, "SELECT id FROM submissions"},
		{"the shape every real read uses",
			`"SELECT " + heldColumns + " FROM submissions WHERE id = ?"`,
			"SELECT heldColumns FROM submissions WHERE id = ?"},
		{"a helper call keeps the function name",
			`"SELECT " + heldColumnsFor("s") + " FROM submissions s"`,
			"SELECT heldColumnsFor FROM submissions s"},
		{"several concatenations",
			`"SELECT " + heldColumns + " FROM submissions" + " WHERE is_held = 1"`,
			"SELECT heldColumns FROM submissions WHERE is_held = 1"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expr, err := parser.ParseExpr(tc.expr)
			if err != nil {
				t.Fatalf("parsing fixture: %v", err)
			}
			got, ok := flattenQuery(expr)
			if !ok {
				t.Fatalf("flattenQuery refused %s.\nThe scan silently skips what it "+
					"cannot flatten, so a shape it does not understand is a query it "+
					"never checks.", tc.expr)
			}
			if got != tc.want {
				t.Errorf("flattenQuery(%s)\n  = %q\n want %q", tc.expr, got, tc.want)
			}
		})
	}

	// The negative half: a non-string expression must be refused rather than
	// flattened into something that accidentally contains "heldColumns".
	if _, ok := flattenQuery(mustParseExpr(t, `42`)); ok {
		t.Error("flattenQuery accepted a non-string expression")
	}
}

func mustParseExpr(t *testing.T, src string) ast.Expr {
	t.Helper()
	e, err := parser.ParseExpr(src)
	if err != nil {
		t.Fatalf("parsing %q: %v", src, err)
	}
	return e
}

// brokenOff finds a loop over rows whose next statement doesn't ask why it ended. Next
// is false after the last row and after a read that failed alike.
var brokenOff = astcheck.Detector{
	Name: "a list that may have broken off",
	Match: func(f *ast.File) (found bool) {
		eachRowLoop(f, func(asked bool) { found = found || !asked })
		return found
	},
	Positive: map[string]string{
		"nothing after it":       "package p\nfunc f() { for rows.Next() { } }",
		"it is returned":         "package p\nfunc f() ([]int, error) { for rows.Next() { }; return out, nil }",
		"another's":              "package p\nfunc f() error { for rows.Next() { }; return more.Err() }",
		"asked in the loop only": "package p\nfunc f() { for rows.Next() { _ = rows.Err() }; done() }",
		"in a branch":            "package p\nfunc f() { if a { for rows.Next() { } } }",
	},
	Negative: map[string]string{
		"asked at once":  "package p\nfunc f() error { for rows.Next() { }; if err := rows.Err(); err != nil { return err }; return nil }",
		"given back":     "package p\nfunc f() error { for rows.Next() { }; return rows.Err() }",
		"another method": "package p\nfunc f() { for rows.More() { } }",
	},
}

// eachRowLoop says of each "for x.Next()" whether the statement after it has x.Err().
func eachRowLoop(f *ast.File, is func(asked bool)) {
	call := func(n ast.Node, method string) (on string) {
		if c, ok := n.(*ast.CallExpr); ok {
			if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == method {
				if x, ok := sel.X.(*ast.Ident); ok {
					return x.Name
				}
			}
		}
		return ""
	}
	ast.Inspect(f, func(n ast.Node) bool {
		var list []ast.Stmt
		switch n := n.(type) {
		case *ast.BlockStmt:
			list = n.List
		case *ast.CaseClause:
			list = n.Body
		}
		for i, stmt := range list {
			loop, ok := stmt.(*ast.ForStmt)
			if !ok || loop.Cond == nil {
				continue
			}
			rows := call(loop.Cond, "Next")
			if rows == "" {
				continue
			}
			asked := false
			if i+1 < len(list) {
				ast.Inspect(list[i+1], func(n ast.Node) bool {
					asked = asked || call(n, "Err") == rows
					return true
				})
			}
			is(asked)
		}
		return true
	})
}

// TestNoListIsShorterWithoutAWord: a read that fails after some rows ends the loop like
// the last row does, so every loop is followed by the question which of the two it was.
func TestNoListIsShorterWithoutAWord(t *testing.T) { // T15-AC2
	t.Parallel()
	brokenOff.Verify(t)
	loops := 0
	for _, dir := range astcheck.Folders(t, "../..") {
		_, files := astcheck.Package(t, dir)
		for path, file := range files {
			eachRowLoop(file, func(bool) { loops++ })
			if brokenOff.Match(file) {
				t.Errorf("T15-AC2 %s has a loop over rows that rows.Err() doesn't follow: a list that broke off looks whole", path)
			}
		}
	}
	if loops < 8 { // most lists are read by dbconn.All
		t.Errorf("found %d loops over rows, so this looks past most of them", loops)
	}
}
