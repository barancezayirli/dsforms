package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// What the program says or decides in one place, and where a second copy would go its own way
// without a test that fails: a number, a list, a statement or a date that is written once more.

// theProgram is every file of it, read once for all who look through it.
var theProgram struct {
	once  sync.Once
	files map[string]*ast.File
}

// everyFile is every Go file of the program that is no test, by its path.
func everyFile(t *testing.T) map[string]*ast.File {
	t.Helper()
	theProgram.once.Do(func() {
		theProgram.files = map[string]*ast.File{}
		for _, folder := range astcheck.Folders(t, ".") {
			_, files := astcheck.Package(t, folder)
			for path, f := range files {
				theProgram.files[filepath.ToSlash(path)] = f
			}
		}
	})
	return theProgram.files
}

// whereFound names the files of the program that a detector finds something in, after it was
// seen to work.
func whereFound(t *testing.T, d astcheck.Detector) (out []string) {
	t.Helper()
	d.Verify(t)
	for path, f := range everyFile(t) {
		if d.Match(f) {
			out = append(out, path)
		}
	}
	slices.Sort(out)
	return out
}

// anyNode is a detector's question about each node of a file.
func anyNode(is func(n ast.Node) bool) func(*ast.File) bool {
	return func(f *ast.File) (found bool) {
		ast.Inspect(f, func(n ast.Node) bool {
			found = found || n != nil && is(n)
			return !found
		})
		return found
	}
}

// writtenOut is the string that is written out there.
func writtenOut(n ast.Node) (string, bool) {
	if lit, ok := n.(*ast.BasicLit); !ok || lit.Kind != token.STRING {
		return "", false
	}
	return astcheck.Strings(n)[0], true
}

func inside(body string) string { return "package p\nfunc f() { " + body + " }" }

// TestOneNumberOfTriesForEveryEmail: after how many a notice, a confirmation and the email of a
// limit are given up. TestEachKindOfEmailIsTriedThreeTimes in internal/hosted counts them.
func TestOneNumberOfTriesForEveryEmail(t *testing.T) { // ORG-AC20, ORG-AC24
	t.Parallel()
	named, inSQL := regexp.MustCompile(`(?i)tries$`), regexp.MustCompile(`(?i)tries(\s*\+\s*1)?\s*[<>]=?\s*\d`)
	number := func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		return ok && lit.Kind == token.INT
	}
	found := whereFound(t, astcheck.Detector{
		Name: "a number of tries that is written out",
		Match: anyNode(func(n ast.Node) bool {
			if said, ok := writtenOut(n); ok {
				return inSQL.MatchString(said)
			}
			one, ok := n.(*ast.ValueSpec)
			if !ok {
				return false
			}
			for i, value := range one.Values {
				if named.MatchString(one.Names[i].Name) && number(value) {
					return true
				}
			}
			return false
		}),
		Positive: map[string]string{
			"a constant":    "package p\nconst limitTries = 3",
			"one of a few":  "package p\nconst (\n\tA = 1\n\tSendTries = 3\n)",
			"in a function": inside("const tries = 3"),
			"in a question": "package p\nvar q = \"SELECT id FROM notes WHERE tries < 3\"",
			"after one":     "package p\nvar q = \"UPDATE notes SET over = send_tries + 1 >= 3\"",
		},
		Negative: map[string]string{
			"another's":        "package p\nconst most = store.SendTries",
			"another number":   "package p\nconst days = 3",
			"bound":            "package p\nvar q = \"SELECT id FROM notes WHERE tries < ?\"",
			"the column of it": "package p\nvar q = \"send_tries INTEGER NOT NULL DEFAULT 0\"",
		},
	})
	const signIn = "internal/handler/users.go" // how many wrong passwords there may be
	if !slices.Contains(found, signIn) {
		t.Errorf("%s says no number of tries, so this looks for the wrong thing", signIn)
	}
	if of := slices.DeleteFunc(found, func(file string) bool { return file == signIn }); len(of) != 1 {
		t.Errorf("ORG-AC20 how often an email is tried is written in %q, want one place that all of them read", of)
	}
}

// TestTheRolesAreListedOnce, the owner first, in internal/roles. What each may do and is called
// is a table of its own, and no list of them.
func TestTheRolesAreListedOnce(t *testing.T) { // ORG-AC12
	t.Parallel()
	each := []string{"Owner", "Admin", "Member"}
	name := func(e ast.Expr) string {
		switch e := e.(type) {
		case *ast.Ident:
			return e.Name
		case *ast.SelectorExpr:
			return e.Sel.Name
		}
		return ""
	}
	all := func(names []string) bool {
		return !slices.ContainsFunc(each, func(role string) bool { return !slices.Contains(names, role) })
	}
	found := whereFound(t, astcheck.Detector{
		Name: "a list of the roles",
		Match: anyNode(func(n ast.Node) bool {
			var names []string
			switch n := n.(type) {
			case *ast.CompositeLit:
				for _, e := range n.Elts {
					names = append(names, name(e))
				}
			case *ast.CaseClause:
				for _, e := range n.List {
					names = append(names, name(e))
				}
			case *ast.BinaryExpr:
				ast.Inspect(n, func(n ast.Node) bool {
					if e, ok := n.(ast.Expr); ok {
						names = append(names, name(e))
					}
					return true
				})
			}
			return all(names)
		}),
		Positive: map[string]string{
			"a list":            "package p\nvar all = []service.Role{service.Owner, service.Admin, service.Member}",
			"in another order":  "package p\nvar all = []Role{Member, Owner, Admin}",
			"an array":          "package p\nvar all = [...]roles.Role{roles.Owner, roles.Admin, roles.Member}",
			"a switch":          inside("switch role { case Owner, Admin, Member: return }"),
			"one after another": inside("if role != roles.Owner && role != roles.Admin && role != roles.Member { return }"),
		},
		Negative: map[string]string{
			"two of them":        inside("if role == Owner || role == Admin { return }"),
			"what each is":       "package p\nvar says = map[Role]string{Owner: \"an owner\", Admin: \"an admin\", Member: \"a member\"}",
			"the one there is":   inside("if slices.Contains(roles.All, role) { return }"),
			"each its own case":  inside("switch role { case Owner: a()\ncase Admin: b()\ncase Member: c() }"),
			"what they are made": "package p\nconst (\n\tOwner Role = \"owner\"\n\tAdmin Role = \"admin\"\n\tMember Role = \"member\"\n)",
		},
	})
	for _, file := range found {
		if file != "internal/roles/roles.go" {
			t.Errorf("ORG-AC12 %s lists the roles once more; one that is added would be missing there", file)
		}
	}
	_, files := astcheck.Package(t, "internal/roles")
	var listed []string
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			one, ok := n.(*ast.ValueSpec)
			if !ok || one.Names[0].Name != "All" || len(one.Values) != 1 {
				return true
			}
			if list, ok := one.Values[0].(*ast.CompositeLit); ok {
				for _, e := range list.Elts {
					listed = append(listed, name(e))
				}
			}
			return false
		})
	}
	if there := astcheck.Constants(t, "internal/roles", "Role"); !slices.Equal(listed, each) || len(there) != len(listed) {
		t.Errorf("ORG-AC12 roles.All is %q, want %q, which is each of %v", listed, each, there)
	}
}

// TestAListGoesIntoAStatementAsOneValue: with a sign for each of them a long one fails, as
// SQLite takes 32,766 values and no more.
func TestAListGoesIntoAStatementAsOneValue(t *testing.T) { // ORG-AC30
	t.Parallel()
	// "?" alone is also what begins the rest of an address, unless it is one of a list.
	signs := func(n ast.Node, alone bool) bool {
		said, ok := writtenOut(n)
		return ok && strings.Contains(said, "?") && strings.Trim(said, "?, ()") == "" && (alone || said != "?")
	}
	found := whereFound(t, astcheck.Detector{
		Name: "a statement with a sign for each of a list",
		Match: anyNode(func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				_, ofAList := n.Lhs[0].(*ast.IndexExpr)
				return slices.ContainsFunc(n.Rhs, func(e ast.Expr) bool { return signs(e, ofAList) })
			case *ast.CallExpr:
				called := ""
				switch f := n.Fun.(type) {
				case *ast.Ident:
					called = f.Name
				case *ast.SelectorExpr:
					called = f.Sel.Name
				}
				return slices.Contains([]string{"Repeat", "append", "WriteString"}, called) &&
					slices.ContainsFunc(n.Args, func(e ast.Expr) bool { return signs(e, called != "WriteString") })
			}
			return false
		}),
		Positive: map[string]string{
			"repeated":        inside(`q := "id IN (?" + strings.Repeat(",?", len(ids)-1) + ")"`),
			"with a space":    inside(`q := "id IN (" + strings.TrimPrefix(strings.Repeat(", ?", len(ids)), ", ") + ")"`),
			"put in a list":   inside(`for i := range ids { signs[i] = "?" }`),
			"added to one":    inside(`for range ids { signs = append(signs, "?") }`),
			"added to a text": inside(`for range ids { q += ",?" }`),
			"written":         inside(`for range ids { b.WriteString("?,") }`),
		},
		Negative: map[string]string{
			"one value":        inside(`rows, err := db.Query("SELECT 1 FROM a WHERE id IN (SELECT value FROM json_each(?))", all)`),
			"a few that stand": inside(`q := "INSERT INTO a VALUES (?, ?, ?)"`),
			"an address":       inside(`to := path + "?" + query.Encode()`),
			"put after one":    inside(`to += "?"; b.WriteString("?")`),
			"other signs":      inside(`line := strings.Repeat(".", 53)`),
		},
	})
	if len(found) != 0 {
		t.Errorf("ORG-AC30 a list is bound with a sign for each in %q, want json_each everywhere", found)
	}
}

// TestADayIsWrittenInOnePlace: "January 2", with the year or without, in UTC.
func TestADayIsWrittenInOnePlace(t *testing.T) { // ORG-AC20, ORG-AC23
	t.Parallel()
	layout := regexp.MustCompile(`\bJanuary _?0?2\b|\b0?2 January\b`)
	found := whereFound(t, astcheck.Detector{
		Name:  "the layout of a day with its month",
		Match: func(f *ast.File) bool { return slices.ContainsFunc(astcheck.Strings(f), layout.MatchString) },
		Positive: map[string]string{
			"a day":           inside(`s := until.UTC().Format("January 2")`),
			"with a year":     inside(`s := until.Format("January 2, 2006")`),
			"kept for later":  "package p\nconst day = `January 2`",
			"in another form": inside(`s := until.Format("2 January 2006")`),
		},
		Negative: map[string]string{
			"a month": inside(`s := month.Format("January")`),
			"a year":  inside(`s := month.Format("January 2006")`),
			"short":   inside(`s := at.Format("Jan 2, 15:04")`),
			"a rule":  "package p\n// \"January 2\"\nvar a = KeptTo(until)",
		},
	})
	if len(found) != 1 {
		t.Errorf("ORG-AC20 a day is written in %q, want one place, which knows that it is in UTC", found)
	}
}

// TestOneHelperOfTheTestsReachesBelowTheDriver: modernc.org/libc is there for a disk that is
// slow, in internal/dbfail, which only tests import (forTests). No test has it by itself.
func TestOneHelperOfTheTestsReachesBelowTheDriver(t *testing.T) { // GRD-R2
	t.Parallel()
	const libc = "modernc.org/libc"
	who := func(base string) (out []string) {
		for _, one := range allImports(t, base) {
			if one.pkg == libc || strings.HasPrefix(one.pkg, libc+"/") {
				out = append(out, one.file)
			}
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	tree := writeTree(t, map[string]string{
		"a/a.go":      "package a\n\nimport \"" + libc + "\"\n",
		"a/a_test.go": "package a\n\nimport _ \"" + libc + "/sys/types\"\n",
		"b/b.go":      "package b\n\nimport \"modernc.org/libcurl\"\n\n// \"" + libc + "\"\n",
	})
	if got, want := who(tree), []string{"a/a.go", "a/a_test.go"}; !slices.Equal(got, want) {
		t.Fatalf("it finds %q, want %q", got, want)
	}
	found := who(".")
	if len(found) == 0 {
		t.Error("GRD-R2 nobody imports it: it goes out of go.mod, and this with it")
	}
	for _, file := range found {
		if !strings.HasPrefix(file, "internal/dbfail/") {
			t.Errorf("GRD-R2 %s imports %s, and only internal/dbfail may", file, libc)
		}
	}
	if !slices.Contains(forTests, "internal/dbfail") {
		t.Error("GRD-R2 internal/dbfail is no more among what only tests import")
	}
}

// TestOnePackageKnowsStripe: its library is in internal/stripepay alone (decision record
// 0007), and the words for paying know of neither, so that whoever uses them doesn't either.
func TestOnePackageKnowsStripe(t *testing.T) { // PAY-R16, design §3
	t.Parallel()
	library := regexp.MustCompile(`^github\.com/stripe/`)
	who := func(base string) (out []string) {
		for _, one := range allImports(t, base) {
			if library.MatchString(one.pkg) {
				out = append(out, one.file)
			}
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	tree := writeTree(t, map[string]string{
		"a/a.go":      "package a\n\nimport \"github.com/stripe/stripe-go/v87\"\n",
		"a/a_test.go": "package a\n\nimport _ \"github.com/stripe/stripe-go/v99/webhook\"\n",
		"b/b.go":      "package b\n\nimport \"example.com/github.com/stripe/x\"\n\n// \"github.com/stripe/stripe-go\"\n",
	})
	if got, want := who(tree), []string{"a/a.go", "a/a_test.go"}; !slices.Equal(got, want) {
		t.Fatalf("it finds %q, want %q", got, want)
	}
	used := false
	for _, file := range who(".") {
		used = used || !strings.HasSuffix(file, "_test.go")
		if filepath.ToSlash(filepath.Dir(file)) != "internal/stripepay" {
			t.Errorf("%s imports Stripe's library, and only internal/stripepay may", file)
		}
	}
	if !used {
		t.Error("the program doesn't use Stripe's library: what is tested here is something else")
	}
	if got := ourImports(t, ".", "internal/pay"); len(got) != 0 {
		t.Errorf("internal/pay imports %q, want nothing of ours", got)
	}
}

// TestTheProgramAloneSaysWhereStripeIs: whoever makes a client gives it the address that is
// written in the code, there and then. So no setting, no form and no message can lead it, and
// our key with it, to another place.
func TestTheProgramAloneSaysWhereStripeIs(t *testing.T) { // PAY-R15, design §5, ORG-AC28
	t.Parallel()
	const pkg = "github.com/barancezayirli/formward/internal/stripepay"
	program := func(body string) string {
		return "package p\nimport \"" + pkg + "\"\nfunc f() { " + body + " }"
	}
	elsewhere := astcheck.Detector{
		Name: "a client of Stripe that could be led elsewhere",
		Match: func(f *ast.File) bool {
			names := astcheck.ImportedAs(f, pkg)
			if names["."] {
				return true // nothing below would see it
			}
			is := func(n ast.Node, name string) bool {
				s, ok := n.(*ast.SelectorExpr)
				if !ok || s.Sel.Name != name {
					return false
				}
				from, ok := s.X.(*ast.Ident)
				return ok && names[from.Name]
			}
			fine := map[ast.Node]bool{}
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || !is(call.Fun, "New") || len(call.Args) != 1 {
					return true
				}
				with, ok := call.Args[0].(*ast.CompositeLit)
				if !ok || !is(with.Type, "Options") {
					return true
				}
				own := false
				for _, one := range with.Elts {
					field, ok := one.(*ast.KeyValueExpr)
					if !ok {
						return true
					}
					key, _ := field.Key.(*ast.Ident)
					switch {
					case key == nil || key.Name == "Direct":
						return true
					case key.Name == "URL":
						own = is(field.Value, "Address")
					}
				}
				if own {
					fine[call.Fun], fine[with.Type] = true, true
				}
				return true
			})
			return anyNode(func(n ast.Node) bool { return (is(n, "New") || is(n, "Options")) && !fine[n] })(f)
		},
		Positive: map[string]string{
			"a setting":           program("stripepay.New(stripepay.Options{Key: key, URL: os.Getenv(\"AT\")})"),
			"written out":         program("stripepay.New(stripepay.Options{URL: \"https://pay.example\"})"),
			"a part added":        program("stripepay.New(stripepay.Options{URL: stripepay.Address + rest})"),
			"no address":          program("stripepay.New(stripepay.Options{Key: key})"),
			"another way out":     program("stripepay.New(stripepay.Options{URL: stripepay.Address, Direct: other})"),
			"without names":       program("stripepay.New(stripepay.Options{key, secret, at, nil, nil})"),
			"changed before":      program("o := stripepay.Options{URL: stripepay.Address}; o.URL = at; stripepay.New(o)"),
			"from somewhere else": program("stripepay.New(options())"),
			"made by another":     program("make := stripepay.New; make(options())"),
			"under another name":  "package p\nimport s \"" + pkg + "\"\nfunc f() { s.New(s.Options{URL: at}) }",
			"under none":          "package p\nimport . \"" + pkg + "\"\nfunc f() { New(Options{URL: at}) }",
		},
		Negative: map[string]string{
			"its own":                   program("stripepay.New(stripepay.Options{Key: key, Secret: secret, URL: stripepay.Address, Now: now})"),
			"its own, under a new name": "package p\nimport s \"" + pkg + "\"\nfunc f() { s.New(s.Options{URL: s.Address}) }",
			"another package's":         "package p\nimport \"example.com/stripepay\"\nfunc f() { stripepay.New(stripepay.Options{URL: at}) }",
			"whoever is given a client": program("var c *stripepay.Client; c.Catalogue(ctx)"),
		},
	}
	for _, file := range whereFound(t, elsewhere) {
		t.Errorf("%s makes a client of Stripe with another address than stripepay.Address, or one that could be changed", file)
	}
}

// TestNoTestAsksTheRealStripe: none says its address, and none takes it from the program.
// What a client asks is only the address that it is given (TestItAsksOnlyTheAddressItIsGiven).
func TestNoTestAsksTheRealStripe(t *testing.T) { // PAY-R15, design §5
	t.Parallel()
	at := regexp.MustCompile(`(?i)\b(?:api|files|connect|meter-events)\.stripe\.com`)
	names := astcheck.Detector{
		Name: "the address of the real Stripe",
		Match: anyNode(func(n ast.Node) bool {
			if said, ok := writtenOut(n); ok {
				return at.MatchString(said)
			}
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Address" {
				return false
			}
			pkg, ok := sel.X.(*ast.Ident)
			return ok && pkg.Name == "stripepay"
		}),
		Positive: map[string]string{
			"written out":      inside("ask(\"https://api." + "stripe.com/v1\")"),
			"of the program":   inside("stripepay.New(stripepay.Options{URL: stripepay.Address})"),
			"in a raw string":  "package p\nconst at = `https://files." + "stripe.com`",
			"in other letters": "package p\nconst at = \"https://API." + "Stripe.com\"",
		},
		Negative: map[string]string{
			"its guide":         "package p\nconst read = \"https://docs.stripe.com/webhooks\"",
			"the one of a test": inside("stripepay.New(stripepay.Options{URL: s.URL})"),
			"another's":         inside("ask(server.Address)"),
		},
	}
	names.Verify(t)
	// The one that says what the program's own address is asks nobody.
	const says = "internal/stripepay/away_test.go"
	files := map[string]bool{}
	for _, one := range allImports(t, ".") {
		if strings.HasSuffix(one.file, "_test.go") || strings.HasPrefix(one.file, "internal/stripepay/stripetest/") || strings.HasPrefix(one.file, "e2e/") {
			files[one.file] = true
		}
	}
	for one := range files {
		f, err := parser.ParseFile(token.NewFileSet(), one, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		if names.Match(f) && one != says {
			t.Errorf("%s names the address of the real Stripe", one)
		}
	}
	if len(files) < 100 {
		t.Errorf("%d files were read, which can't be all", len(files))
	}
}
