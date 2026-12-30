package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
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
	// internal/plan is as pure (its leaf_test.go), and has the numbers that both judge by.
	for _, got := range ourImports(t, ".", "internal/pay") {
		if got != "internal/plan" {
			t.Errorf("internal/pay imports %s, want nothing of ours but internal/plan", got)
		}
	}
}

const ofStripe = ownModule + "internal/stripepay"

// fromStripes says whether a node names one of these of internal/stripepay, in a file where that
// is imported under these names.
func fromStripes(names map[string]bool, n ast.Node, any ...string) bool {
	s, ok := n.(*ast.SelectorExpr)
	if !ok || !slices.Contains(any, s.Sel.Name) {
		return false
	}
	from, ok := s.X.(*ast.Ident)
	return ok && names[from.Name]
}

// TestTheProgramAloneSaysWhereStripeIs: one function makes the client of the real Stripe, and it
// takes no address. So no setting, no form and no message can lead the program, and our key with
// it, to another place; and as it is a function, neither can whoever links the program.
func TestTheProgramAloneSaysWhereStripeIs(t *testing.T) { // PAY-R15, design §5, ORG-AC28, review S1
	t.Parallel()
	program := func(rest string) string { return "package p\nimport \"" + ofStripe + "\"\n" + rest }
	in := func(body string) string { return program("func f() { " + body + " }") }
	const seam = "var askStripe = stripepay.Real"
	// rightly are the nodes of the one declaration of askStripe, and of the calls of it.
	rightly := func(f *ast.File, names map[string]bool) map[ast.Node]bool {
		fine := map[ast.Node]bool{}
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.VAR {
				continue
			}
			for _, one := range g.Specs {
				v := one.(*ast.ValueSpec)
				if len(v.Names) == 1 && v.Names[0].Name == "askStripe" && v.Type == nil && len(v.Values) == 1 && fromStripes(names, v.Values[0], "Real") {
					fine[v.Names[0]], fine[v.Values[0]] = true, true
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if to, ok := call.Fun.(*ast.Ident); ok && to.Name == "askStripe" {
					fine[to] = true
				}
			}
			return true
		})
		return fine
	}
	elsewhere := astcheck.Detector{
		Name: "a client of Stripe that could be led elsewhere",
		Match: func(f *ast.File) bool {
			names := astcheck.ImportedAs(f, ofStripe)
			fine := rightly(f, names)
			return names["."] || anyNode(func(n ast.Node) bool { // nothing below would see what is imported so
				if to, ok := n.(*ast.Ident); ok && to.Name == "askStripe" {
					return !fine[to]
				}
				return fromStripes(names, n, "New", "Options", "Address") || fromStripes(names, n, "Real") && !fine[n]
			})(f)
		},
		Positive: map[string]string{
			"a client of its own":        in("stripepay.New(options)"),
			"its options":                in("var o stripepay.Options"),
			"its address":                in("ask(stripepay.Address)"),
			"under another name":         "package p\nimport s \"" + ofStripe + "\"\nfunc f() { s.New(o) }",
			"under none":                 "package p\nimport . \"" + ofStripe + "\"\nfunc f() { New(Options{URL: at}) }",
			"set again":                  program(seam + "\nfunc f() { askStripe = other }"),
			"set again where it is made": program(seam + "\nfunc init() { askStripe, at = other, there }"),
			"given to who can set it":    program(seam + "\nfunc f() { change(&askStripe) }"),
			"kept elsewhere":             program(seam + "\nfunc f() { ask := askStripe; ask(key, secret) }"),
			"another in its place":       program("var askStripe = other"),
			"none yet":                   program("var askStripe func(key, secret string) (*stripepay.Client, error)"),
			"one of a function":          in("askStripe := other; askStripe(key, secret)"),
			"asked beside it":            in("stripepay.Real(key, secret)"),
			"under a second name":        program("var ask = stripepay.Real"),
		},
		Negative: map[string]string{
			"its one place, and a call": program(seam + "\nfunc f() { askStripe(key, secret) }"),
			"beside other variables":    program("var (\n\tat = 1\n\taskStripe = stripepay.Real\n)"),
			"another package's":         "package p\nimport \"example.com/stripepay\"\nfunc f() { stripepay.New(stripepay.Options{URL: at}) }",
			"whoever is given a client": in("var c *stripepay.Client; c.Catalogue(ctx)"),
		},
	}
	for _, file := range whereFound(t, elsewhere) {
		if !strings.HasPrefix(file, "internal/stripepay/") {
			t.Errorf("%s makes a client of Stripe by another way than %q, or can change that", file, seam)
		}
	}
	asks := astcheck.Detector{
		Name:     "the variable for the client of the real Stripe",
		Match:    func(f *ast.File) bool { return len(rightly(f, astcheck.ImportedAs(f, ofStripe))) > 0 },
		Positive: map[string]string{"declared": program(seam)},
		Negative: map[string]string{"of something else": program("var askStripe = other")},
	}
	if got, want := whereFound(t, asks), []string{"hosted.go", "internal/cli/hosted.go"}; !slices.Equal(slices.Sorted(slices.Values(got)), want) {
		t.Errorf("the real Stripe is asked by %q, want by %q", got, want)
	}
	// In its own package the address is for Real alone.
	own := astcheck.Detector{
		Name: "a use of the address of Stripe outside Real",
		Match: func(f *ast.File) bool {
			if f.Name.Name != "stripepay" {
				return false
			}
			for _, d := range f.Decls {
				if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "Real" {
					continue
				}
				declares := map[ast.Node]bool{}
				if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.CONST {
					for _, one := range g.Specs {
						for _, name := range one.(*ast.ValueSpec).Names {
							declares[name] = true
						}
					}
				}
				found := false
				ast.Inspect(d, func(n ast.Node) bool {
					name, ok := n.(*ast.Ident)
					found = found || ok && name.Name == "Address" && !declares[name]
					return !found
				})
				if found {
					return true
				}
			}
			return false
		},
		Positive: map[string]string{"another function": "package stripepay\nconst Address = \"x\"\nfunc New(o Options) { o.URL = Address }"},
		Negative: map[string]string{
			"Real alone":        "package stripepay\nconst Address = \"x\"\nfunc Real(key, secret string) { New(Options{URL: Address}) }",
			"another package's": "package p\nfunc f() { ask(Address) }",
		},
	}
	for _, file := range whereFound(t, own) {
		t.Errorf("%s: %s", file, own.Name)
	}
}

// TestOneNumberSaysHowLongAHeldMessageMayBeKept: internal/plan and internal/pay both judge it, and
// where each has a number of its own, one of them is changed alone.
func TestOneNumberSaysHowLongAHeldMessageMayBeKept(t *testing.T) { // PAY-AC3, review M5
	t.Parallel()
	number := func(is func(n int64) bool) func(*ast.File) bool {
		return anyNode(func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.INT {
				return false
			}
			value, err := strconv.ParseInt(lit.Value, 0, 64)
			return err == nil && is(value)
		})
	}
	found := whereFound(t, astcheck.Detector{
		Name:     "ten years in days, written out",
		Match:    number(func(n int64) bool { return n == 3650 || n == 3651 }),
		Positive: map[string]string{"a constant": "package p\nconst most = 3650", "in other digits": inside("less(n, 3_651)")},
		Negative: map[string]string{"another number": "package p\nconst most = 365"},
	})
	if len(found) != 1 {
		t.Errorf("PAY-AC3 how many days a held message may be kept is written out in %q, want one place", found)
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
			if !ok || sel.Sel.Name != "Address" && sel.Sel.Name != "Real" {
				return false
			}
			pkg, ok := sel.X.(*ast.Ident)
			return ok && pkg.Name == "stripepay"
		}),
		Positive: map[string]string{
			"written out":      inside("ask(\"https://api." + "stripe.com/v1\")"),
			"of the program":   inside("stripepay.New(stripepay.Options{URL: stripepay.Address})"),
			"the client of it": inside("stripepay.Real(key, secret)"),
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
	// The one that says what the program's own address is asks nobody: it is given no network.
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

// TestWhenAMonthTurnsIsSaidInOnePlace: at midnight UTC of the 1st here, and at Stripe ten hours
// later. Both are in internal/pay. How long a month counts messages is the plan's, and stripetest is
// a Stripe of its own.
func TestWhenAMonthTurnsIsSaidInOnePlace(t *testing.T) { // PAY-R14, design E22; T24, N8
	t.Parallel()
	found := whereFound(t, astcheck.Detector{
		Name: "a 1st of a month that is made by hand",
		Match: anyNode(func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 8 {
				return false
			}
			made, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || made.Sel.Name != "Date" {
				return false
			}
			day, ok := call.Args[2].(*ast.BasicLit)
			return ok && day.Value == "1"
		}),
		Positive: map[string]string{
			"at midnight": inside("at := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)"),
			"at ten":      inside("return time.Date(year, month+1, 1, 10, 0, 0, 0, time.UTC)"),
		},
		Negative: map[string]string{
			"another day": inside("at := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)"),
			"asked for":   inside("at := pay.NextPayment(now)"),
		},
	})
	const rule = "internal/pay/standing.go"
	if !slices.Contains(found, rule) {
		t.Errorf("%s says no turn of a month, so this looks for the wrong thing", rule)
	}
	for _, path := range found {
		if !strings.HasPrefix(path, "internal/pay/") && path != "internal/plan/plan.go" && !strings.HasPrefix(path, "internal/stripepay/stripetest/") {
			t.Errorf("%s says by itself when a month turns, and internal/pay says it", path)
		}
	}
}

// aLineOfTheServicesLog is a statement that writes who did what about whom. That of what is charged writes only where
// there is no such line yet, in the same statement, and nobody did it.
var aLineOfTheServicesLog = regexp.MustCompile(`(?is)^\s*INSERT\s+(?:OR\s+\w+\s+)?INTO\s+service_log\b.*\bVALUES\b`)

// TestALineOfTheServicesLogIsWrittenInOnePlace, so that no other way leaves out who it was.
func TestALineOfTheServicesLogIsWrittenInOnePlace(t *testing.T) { // LCH-R13
	t.Parallel()
	is := func(n ast.Node) bool {
		text, ok := writtenOut(n)
		return ok && aLineOfTheServicesLog.MatchString(text)
	}
	where := whereFound(t, astcheck.Detector{Name: "a line of the service's log", Match: anyNode(is),
		Positive: map[string]string{"with who it was": inside("x(`INSERT INTO service_log (at, person) VALUES (?, ?)`)"), "in other capitals": inside(`x("insert into service_log (at) values (?)")`)},
		Negative: map[string]string{"one that reads": inside(`x("SELECT at FROM service_log")`), "another table": inside(`x("INSERT INTO daily (day) VALUES (?)")`)},
	})
	files, many := everyFile(t), 0
	for _, path := range where {
		ast.Inspect(files[path], func(n ast.Node) bool {
			if n != nil && is(n) {
				many++
			}
			return true
		})
	}
	if many != 1 {
		t.Errorf("LCH-R13 a line of the service's log is written in %d places, in %q; want one that all call", many, where)
	}
}

// TestASettingIsWrittenInOnePlace: what one writer does with a value that is there, each does.
func TestASettingIsWrittenInOnePlace(t *testing.T) { // LCH-R17, ACT-AC40
	t.Parallel()
	writes := regexp.MustCompile(`(?i)\binto\s+settings\b`)
	in := func(f *ast.File) (n int) {
		ast.Inspect(f, func(node ast.Node) bool {
			if said, ok := writtenOut(node); ok && writes.MatchString(said) {
				n++
				return false
			}
			return true
		})
		return n
	}
	for body, want := range map[string]int{
		"tx.Exec(\"INSERT INTO settings (name) VALUES (?)\", a)": 1, "tx.Exec(`INSERT OR REPLACE\n\tINTO settings VALUES (?)`, a); tx.Exec(\"insert into settings VALUES (?)\", b)": 2, "tx.Query(\"SELECT value FROM settings\")": 0,
	} {
		if got := in(astcheck.File(t, inside(body))); got != want {
			t.Fatalf("in %s it finds %d, want %d", body, got, want)
		}
	}
	all := 0
	for _, f := range everyFile(t) {
		all += in(f)
	}
	if all != 1 {
		t.Errorf("a setting is written in %d places, want one that all of them call", all)
	}
}
