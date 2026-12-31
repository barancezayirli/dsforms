package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// Where the code of the store and the handlers stands: one file per subject,
// none too long, and none that slips out of the strict review by being new.

const maxFileLines = 750

// What stands on the data comes first: the two were cut out of the store.
var subjectDirs = []string{"internal/access", "internal/dbconn", "internal/roles", "internal/service", "internal/orgs", "internal/store", "internal/handler"}

// sourceFiles gives the length of every Go file in base/dir and the folders
// under it, by its path from base. Tests and testdata folders are left out.
func sourceFiles(t *testing.T, base, dir string) map[string]int {
	t.Helper()
	folders := map[string]bool{}
	err := filepath.WalkDir(filepath.Join(base, dir), func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && d.Name() == "testdata":
			return filepath.SkipDir
		case !d.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go"):
			folders[filepath.Dir(path)] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	lines := map[string]int{}
	for folder := range folders {
		fset, files := astcheck.Package(t, folder)
		for path, f := range files {
			rel, err := filepath.Rel(base, path)
			if err != nil {
				t.Fatal(err)
			}
			lines[filepath.ToSlash(rel)] = fset.File(f.Pos()).LineCount()
		}
	}
	if len(lines) == 0 {
		t.Fatalf("no Go file found in %s", dir)
	}
	return lines
}

// longFiles says which files of base/dir are over the limit.
func longFiles(t *testing.T, base, dir string) []string {
	t.Helper()
	var long []string
	for path, n := range sourceFiles(t, base, dir) {
		if n > maxFileLines {
			long = append(long, fmt.Sprintf("%s has %d lines", path, n))
		}
	}
	slices.Sort(long)
	return long
}

// forTests are the packages that must never be linked into the program.
var forTests = []string{"e2e/support/agentruns", "e2e/support/hostedfolder/fill", "internal/astcheck", "internal/dbfail", "internal/dirstate", "internal/leadsto", "internal/oldname", "internal/ownnet", "internal/ownprocess", "internal/postbox", "internal/stripepay/stripetest", "internal/twenty/twentytest", "internal/usage/usagetest"}

// importsForTests names each Go file under base that is no test and imports a
// package of forTests, under whatever name. The Stripe and the Twenty of the browser tests are
// programs of their own, and so are what fills the folder of the hosted service for them and what tries
// the skills and the owner's tools with a real agent. Since each is a main no other one can import it. Those packages may use each other: none of them can be linked in without
// a file that is named here.
func importsForTests(t *testing.T, base string) []string {
	t.Helper()
	return slices.DeleteFunc(whoImports(t, base, forTests), func(one string) bool {
		file, _, _ := strings.Cut(one, " ")
		return one == "e2e/support/stripe/main.go imports internal/stripepay/stripetest" ||
			one == "e2e/support/twenty/main.go imports internal/twenty/twentytest" ||
			one == "e2e/support/hostedfolder/main.go imports e2e/support/hostedfolder/fill" ||
			path.Dir(file) == "e2e/support/agentruns/run" && (strings.HasSuffix(one, " imports e2e/support/agentruns") || strings.HasSuffix(one, " imports internal/ownprocess")) || slices.Contains(forTests, path.Dir(file))
	})
}

// imported is one import of a Go file, tests too, by the paths of both.
type imported struct{ file, pkg string }

// allImports are those of every Go file under base, under whatever name, but for what is
// hidden, what tests read, and the plans.
func allImports(t *testing.T, base string) (out []imported) {
	t.Helper()
	read := 0
	err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != base && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "testdata" || name == "planning") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		read++
		rel, err := filepath.Rel(base, path)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			out = append(out, imported{filepath.ToSlash(rel), strings.Trim(imp.Path.Value, "`\"")})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if read == 0 {
		t.Fatalf("no Go file found in %s", base)
	}
	return out
}

// whoImports names each Go file under base that is no test and imports one of some
// packages, under whatever name: "main.go imports internal/oldname".
func whoImports(t *testing.T, base string, pkgs []string) (out []string) {
	t.Helper()
	for _, one := range allImports(t, base) {
		for _, pkg := range pkgs {
			if !strings.HasSuffix(one.file, "_test.go") && strings.HasSuffix(one.pkg, "/"+pkg) {
				out = append(out, one.file+" imports "+pkg)
			}
		}
	}
	slices.Sort(out)
	return out
}

func TestOnlyTestsImportWhatIsMadeForTests(t *testing.T) { // GRD-R2
	t.Parallel()
	for _, problem := range importsForTests(t, ".") {
		t.Errorf("GRD-R2 %s, which is for tests alone and never part of the program", problem)
	}
}

// notListed names each package that has the package testing in a file that is no test, and that forTests
// lacks. internal/access asks it whether it runs in a test, and the Stripe and the Twenty of the browser tests are mains.
func notListed(t *testing.T, base string) (out []string) {
	t.Helper()
	for _, one := range allImports(t, base) {
		of := path.Dir(one.file)
		if one.pkg == "testing" && !strings.HasSuffix(one.file, "_test.go") && !slices.Contains(forTests, of) &&
			one.file != "internal/access/users.go" && one.file != "e2e/support/stripe/main.go" && one.file != "e2e/support/twenty/main.go" {
			out = append(out, of)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func TestWhatIsMadeForTestsIsListed(t *testing.T) { // GRD-R2
	t.Parallel()
	for _, one := range notListed(t, ".") {
		t.Errorf("GRD-R2 %s is made for tests and isn't in forTests, so the program may import it unseen", one)
	}
	const imports = "\n\nimport \"testing\"\n"
	got := notListed(t, writeTree(t, map[string]string{
		"internal/a/a.go": "package a" + imports, "internal/b/b_test.go": "package b" + imports, "internal/dbfail/dbfail.go": "package dbfail" + imports,
		"internal/access/users.go": "package access" + imports, "internal/access/more.go": "package access" + imports,
	}))
	if want := []string{"internal/a", "internal/access"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestTheProgramHasNothingOfTheTestsInIt goes by what is linked, also by way of a folder that the
// checks above leave out.
func TestTheProgramHasNothingOfTheTestsInIt(t *testing.T) { // GRD-R2
	t.Parallel()
	list := exec.Command("go", "list", "-deps", ".")
	list.Env = append(os.Environ(), "GOOS=linux", "CGO_ENABLED=0") // as it is shipped
	out, err := list.Output()
	if err != nil {
		t.Fatal(err)
	}
	linked := strings.Fields(string(out))
	if !slices.Contains(linked, ownModule+"internal/handler") {
		t.Fatalf("the program is made of %d packages without its pages, so this looks at another one", len(linked))
	}
	for _, one := range linked {
		ours, is := strings.CutPrefix(one, ownModule)
		if is && (strings.Contains("/"+ours+"/", "/testdata/") || slices.Contains(forTests, ours)) {
			t.Errorf("GRD-R2 %s is linked into the program, and is for tests alone", one)
		}
	}
}

func TestTheImportCheckFindsEachFileThatIsNoTest(t *testing.T) { // GRD-R2
	t.Parallel()
	const old = "\"example.com/x/internal/oldname\""
	files := map[string]string{
		"main.go":                     "package main\n\nimport " + old + "\n",
		"main_test.go":                "package main\n\nimport " + old + "\n",
		"internal/a/a.go":             "package a\n\nimport (\n\t\"fmt\"\n\n\tn " + old + "\n)\n",
		"internal/b/b.go":             "package b\n\nimport _ `example.com/x/internal/astcheck`\n",
		"internal/c/c.go":             "package c\n\nimport \"example.com/x/internal/oldnames\"\n\n// " + old + "\n",
		"internal/oldname/oldname.go": "package oldname\n\nimport \"fmt\"\n",
		"internal/dbfail/dbfail.go":   "package dbfail\n\nimport " + old + "\n",
		"internal/dbfail/more/a.go":   "package more\n\nimport " + old + "\n",
		".claude/tool/tool.go":        "package main\n\nimport " + old + "\n",
		"internal/c/testdata/data.go": "package data\n\nimport " + old + "\n",
		"planning/progress/same.go":   "package main\n\nimport " + old + "\n",
		"e2e/support/stripe/main.go":  "package main\n\nimport (\n\t\"example.com/x/internal/stripepay/stripetest\"\n\t\"example.com/x/internal/ownprocess\"\n\t" + old + "\n)\n",
		"e2e/support/twenty/main.go":  "package main\n\nimport (\n\t\"example.com/x/internal/twenty/twentytest\"\n\t" + old + "\n)\n",
	}
	// What tries the skills ends what it started, also when it is killed. No other program of these is let do that.
	const runs, ends = "\"example.com/x/e2e/support/agentruns\"", "\"example.com/x/internal/ownprocess\""
	files["e2e/support/agentruns/run/main.go"] = "package main\n\nimport (\n\t" + runs + "\n\t" + ends + "\n\t" + old + "\n)\n"
	files["e2e/support/agentruns/run/service.go"] = files["e2e/support/agentruns/run/main.go"]
	files["e2e/support/agentruns/runs/a.go"] = "package runs\n\nimport " + runs + "\n"
	const fills = "\"example.com/x/e2e/support/hostedfolder/fill\""
	files["e2e/support/hostedfolder/main.go"] = "package main\n\nimport (\n\t" + fills + "\n\t" + ends + "\n)\n"
	files["internal/d/fills.go"] = "package d\n\nimport " + fills + "\n"
	files["internal/c/runs.go"] = "package c\n\nimport " + runs + "\n"
	want := []string{"e2e/support/agentruns/run/main.go imports internal/oldname", "e2e/support/agentruns/run/service.go imports internal/oldname", "e2e/support/agentruns/runs/a.go imports e2e/support/agentruns",
		"e2e/support/hostedfolder/main.go imports internal/ownprocess", "internal/d/fills.go imports e2e/support/hostedfolder/fill", "internal/c/runs.go imports e2e/support/agentruns", "e2e/support/stripe/main.go imports internal/oldname", "e2e/support/stripe/main.go imports internal/ownprocess", "e2e/support/twenty/main.go imports internal/oldname", "internal/a/a.go imports internal/oldname", "internal/b/b.go imports internal/astcheck", "internal/dbfail/more/a.go imports internal/oldname", "main.go imports internal/oldname"}
	// T15-V4: each of them, written out here so that the list can't lose one.
	for _, pkg := range []string{"astcheck", "dbfail", "dirstate", "leadsto", "oldname", "ownnet", "ownprocess", "postbox", "stripepay/stripetest", "twenty/twentytest"} {
		files["internal/z/"+pkg+".go"] = "package z\n\nimport \"example.com/x/internal/" + pkg + "\"\n"
		want = append(want, "internal/z/"+pkg+".go imports internal/"+pkg)
	}
	slices.Sort(want)
	got := importsForTests(t, writeTree(t, files))
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

const ownModule = "github.com/barancezayirli/formward/"

// ourImports are the packages of ours that the program's files in base/dir and the
// folders under it import, under whatever name.
func ourImports(t *testing.T, base, dir string) []string {
	t.Helper()
	var out []string
	for path := range sourceFiles(t, base, dir) {
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(base, path), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			if ours, ok := strings.CutPrefix(strings.Trim(imp.Path.Value, "`\""), ownModule); ok {
				out = append(out, ours)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// AGENTS.md §3. People and the opening of a database serve an install's file and the
// main database of the hosted service alike, so they know nothing of forms and messages.
func TestAccountsAndConnectionsStandBelowTheStore(t *testing.T) { // ORG-AC29
	t.Parallel()
	for dir, may := range map[string][]string{
		"internal/dbconn": {"internal/sqlfile"},
		"internal/access": {"internal/dbconn", "internal/sender", "internal/underway"},
		"internal/roles":  {},
	} {
		t.Run(dir, func(t *testing.T) {
			t.Parallel()
			for _, dep := range ourImports(t, ".", dir) {
				if !slices.Contains(may, dep) {
					t.Errorf("ORG-AC29 %s imports %s, and may import only %q", dir, dep, may)
				}
			}
		})
	}
	uses := ourImports(t, ".", "internal/store")
	for _, dep := range []string{"internal/dbconn", "internal/access"} {
		if !slices.Contains(uses, dep) {
			t.Errorf("ORG-AC29 the store does not import %s, so it has code of its own for that", dep)
		}
	}
}

// Decision record 0006: what only the hosted service has stands apart, and nothing that an
// install runs imports it. The commands do, which say nothing of it on an install.
func TestTheHostedServiceStandsApart(t *testing.T) { // ORG-AC29
	t.Parallel()
	ofTheService := []string{"internal/service", "internal/orgs", "internal/hosted", "internal/takeout", "internal/website", "internal/legal", "internal/ownermcp", "internal/usage"}
	may := func(file string) bool {
		// The helper of the browser tests makes the folder they run on, and is in no program.
		return file == "hosted.go" || file == "hosted_owner.go" || file == "hosted_usage.go" || strings.HasPrefix(file, "internal/cli/") || strings.HasPrefix(file, "e2e/support/") ||
			slices.ContainsFunc(ofTheService, func(dir string) bool { return strings.HasPrefix(file, dir+"/") })
	}
	commands := false
	for _, found := range whoImports(t, ".", ofTheService) {
		file, _, _ := strings.Cut(found, " ")
		commands = commands || strings.HasPrefix(file, "internal/cli/")
		if !may(file) {
			t.Errorf("ORG-AC29 %s, which only the hosted service has", found)
		}
	}
	if !commands {
		t.Error("ORG-AC16 no command imports internal/service, so there is none for plans")
	}
	for _, not := range []string{"main.go", "routes.go", "internal/handler/base.go", "internal/serviced/a.go", "e2e/a.go"} {
		if may(not) {
			t.Errorf("this lets %s import it", not)
		}
	}
	known := []string{"internal/access", "internal/dbconn", "internal/pay", "internal/plan", "internal/roles", "internal/safe", "internal/sender", "internal/sqlfile", "internal/underway", "internal/urlsafe"}
	for _, dep := range ourImports(t, ".", "internal/service") {
		if !slices.Contains(known, dep) {
			t.Errorf("ORG-AC29 internal/service imports %s, and may import only %q: it knows of no message", dep, known)
		}
	}
	// What opens and closes the databases knows nothing of pages, nor of who may see them.
	known = []string{"internal/store", "internal/underway", "internal/urlsafe", "internal/safe"}
	for _, dep := range ourImports(t, ".", "internal/orgs") {
		if !slices.Contains(known, dep) {
			t.Errorf("ORG-AC30 internal/orgs imports %s, and may import only %q", dep, known)
		}
	}
	// The website is given what it shows, the plans too, and asks nobody: no database and no Stripe
	// (LCH-R1, §3 of the design of phase 6).
	known = []string{"internal/handler", "internal/legal", "internal/pay", "internal/plan"}
	for _, dep := range ourImports(t, ".", "internal/website") {
		if !slices.Contains(known, dep) {
			t.Errorf("LCH-R1 internal/website imports %s, and may import only %q", dep, known)
		}
	}
	// What tells OpenPanel is given a number and a word, and can read nothing of an account, a message or a form (LCH-AC7).
	known = []string{"internal/logline", "internal/reach", "internal/redact", "internal/underway", "internal/weekly"}
	for _, dep := range ourImports(t, ".", "internal/usage") {
		if !slices.Contains(known, dep) {
			t.Errorf("LCH-AC7 internal/usage imports %s, and may import only %q", dep, known)
		}
	}
	// Both ends of the usage data of an install have it from here: what is in a report is all that this can know of one (E18).
	known = []string{"internal/logline", "internal/reach", "internal/underway"}
	for _, dep := range ourImports(t, ".", "internal/weekly") {
		if !slices.Contains(known, dep) {
			t.Errorf("E18 internal/weekly imports %s, and may import only %q", dep, known)
		}
	}
	// The legal texts are given who runs the service and each number, and know nobody who has them (T63):
	// of ours only how a day is written, which itself imports nothing of ours.
	for _, dep := range append(ourImports(t, ".", "internal/legal"), ourImports(t, ".", "internal/date")...) {
		if dep != "internal/date" {
			t.Errorf("LCH-R3 internal/legal, or internal/date, imports %s: of ours it may only be internal/date", dep)
		}
	}
}

// TestOnePlaceOpensTheDatabaseOfAnOrganization: whatever else did would go around the check
// of who is a member, or leave one open beside those that are counted.
func TestOnePlaceOpensTheDatabaseOfAnOrganization(t *testing.T) { // ORG-AC9, ORG-AC30
	t.Parallel()
	opens := astcheck.Detector{
		Name: "a use of store.OpenWork",
		Match: func(f *ast.File) bool {
			found := false
			ast.Inspect(f, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok {
					pkg, isName := sel.X.(*ast.Ident)
					found = found || isName && pkg.Name == "store" && strings.HasPrefix(sel.Sel.Name, "OpenWork")
				}
				return true
			})
			return found
		},
		Positive: map[string]string{
			"a call":     "package p\nfunc a() { s, err := store.OpenWork(path) }",
			"as a value": "package p\nvar open = store.OpenWork",
		},
		Negative: map[string]string{
			"the file of an install": "package p\nfunc a() { s, err := store.Open(path) }",
			"the main database":      "package p\n// not store.OpenWork\nvar a = service.Open",
		},
	}
	there := false
	for _, file := range whereFound(t, opens) {
		if strings.HasPrefix(file, "internal/orgs/") {
			there = true
		} else {
			t.Errorf("ORG-AC9 %s opens the database of an organization, and only internal/orgs may", file)
		}
	}
	if !there {
		t.Error("ORG-AC30 internal/orgs opens no database, so this looks for the wrong thing")
	}
}

// TestWhatIsCountedIsSwept: whoever makes a limit has its old counts dropped again, or the
// memory holds everybody who ever came. The pages of the accounts, which keep theirs in
// fields, are asked while they run: TestWhatIsKeptOfSomebodyEnds in internal/hosted.
func TestWhatIsCountedIsSwept(t *testing.T) { // ORG-AC7
	t.Parallel()
	made := 0
	forgotten := astcheck.Detector{
		Name: "a limit that is made and not swept",
		Match: func(f *ast.File) bool {
			from, found := astcheck.ImportedAs(f, "github.com/barancezayirli/formward/internal/ratelimit"), false
			for _, d := range f.Decls {
				limits, kept, swept := 0, map[string]bool{}, map[string]bool{}
				isLimit := func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return false
					}
					sel, ok := call.Fun.(*ast.SelectorExpr)
					if !ok {
						return false
					}
					pkg, ok := sel.X.(*ast.Ident)
					return ok && from[pkg.Name] && strings.HasPrefix(sel.Sel.Name, "New") && !sweepsItself(sel)
				}
				ast.Inspect(d, func(n ast.Node) bool {
					if n != nil && isLimit(n) {
						limits++
					}
					if sel, ok := n.(*ast.SelectorExpr); ok && sweepsItself(sel) {
						if pkg, ok := sel.X.(*ast.Ident); ok && from[pkg.Name] {
							made++
						}
					}
					switch n := n.(type) {
					case *ast.AssignStmt:
						for i, right := range n.Rhs {
							if name, ok := n.Lhs[i].(*ast.Ident); ok && isLimit(right) {
								kept[name.Name] = true
							}
						}
					case *ast.SelectorExpr:
						if name, ok := n.X.(*ast.Ident); ok && n.Sel.Name == "StartCleanup" {
							swept[name.Name] = true
						}
					}
					return true
				})
				made += limits
				found = found || limits != len(kept)
				for name := range kept {
					found = found || !swept[name]
				}
			}
			return found
		},
		Positive: map[string]string{
			"one that is left":     limitsMade + "func f() { l := ratelimit.NewLimiter(1, 1, now); use(l) }",
			"one of two":           limitsMade + "func f() { l := ratelimit.NewLimiter(1, 1, now); g := ratelimit.NewLoginGuard(1, d, now); l.StartCleanup(w, d, d) }",
			"one with no name":     limitsMade + "func f() { use(ratelimit.NewLoginGuard(1, d, now)) }",
			"one for the package":  limitsMade + "var l = ratelimit.NewLimiter(1, 1, now)",
			"one swept by another": limitsMade + "func f() { l := ratelimit.NewLimiter(1, 1, now) }\nfunc g() { l.StartCleanup(w, d, d) }",
		},
		Negative: map[string]string{
			"one that is swept": limitsMade + "func f() { l := ratelimit.NewLimiter(1, 1, now); l.StartCleanup(w, d, d) }",
			"one within a func": limitsMade + "func f() { limit := func() any { l := ratelimit.NewLimiter(1, 1, now); l.StartCleanup(w, d, d); return l } }",
			"none":              limitsMade + "func f(l *ratelimit.Limiter) { l.Allow(ip) }",
			"one of a day":      limitsMade + "func f() { h.Confirmed = ratelimit.NewDaily(3, now, work) }",
		},
	}
	forgotten.Verify(t)
	made = 0
	for _, folder := range astcheck.Folders(t, ".") {
		if filepath.ToSlash(folder) == "internal/hosted" {
			continue
		}
		_, files := astcheck.Package(t, folder)
		for name, f := range files {
			if forgotten.Match(f) {
				t.Errorf("ORG-AC7 %s: %s", name, forgotten.Name)
			}
		}
	}
	if made < 5 {
		t.Errorf("only %d limits were found, so this looks for the wrong thing", made)
	}
}

// sweepsItself says that a limit is swept by the one that makes it, which is given the work that goes on. It is a
// limit all the same.
func sweepsItself(made *ast.SelectorExpr) bool {
	return made.Sel.Name == "Running" || made.Sel.Name == "NewDaily"
}

const limitsMade = "package p\nimport \"github.com/barancezayirli/formward/internal/ratelimit\"\n"

// The reason typed with an exception is for whoever runs the service, never for the customer.
func TestTheReasonOfAnExceptionIsReadByTheCommandsAlone(t *testing.T) { // ORG-AC17
	t.Parallel()
	reads := astcheck.Detector{
		Name: "a use of the reason of an exception",
		Match: func(f *ast.File) bool {
			found := false
			ast.Inspect(f, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				found = found || ok && (sel.Sel.Name == "Why" || sel.Sel.Name == "Exceptions")
				return true
			})
			return found
		},
		Positive: map[string]string{
			"the reason":        `package p; func f() { show(e.Why) }`,
			"every one of them": `package p; func f() { all, err := m.Exceptions() }`,
		},
		Negative: map[string]string{"what is in force": `package p; func f() { p, err := m.InForce(id) }`},
	}
	astcheck.Declared(t, ".", ownModule+"internal/service.Why", ownModule+"internal/service.Exceptions")
	// Why something is wrong in Stripe has the same name, and is written into its sentence there.
	// Of an exception internal/pay knows nothing: TestOnePackageKnowsStripe says what it imports.
	const ofAMistake = "internal/pay/catalogue.go"
	// And why a field of a form is refused, which its visitor is told.
	ofAField := []string{"internal/handler/submit_chosen.go", "internal/handler/submit_refused.go"}
	// Why a run of a step was left out, or failed, has the same name too.
	// It is put into words in one place, internal/steps/told.go: the others hand it on, or go by which it is.
	ofARun := []string{"internal/handler/form_people.go", "internal/handler/happened.go", "internal/handler/owed.go", "internal/handler/submit_thanks.go", "internal/steps/steps.go", "internal/steps/told.go",
		"internal/store/freebie_mail.go", "internal/store/happened.go", "internal/store/runs.go",
		"internal/takeout/steps.go"} // the file with everything has what came of each step (P10)
	// And why a kind of step can't be added, which its card says.
	ofAKind := []string{"internal/handler/form_step_edit.go"}
	// And why an organization is suspended, which its owners are told. That file could have an exception too, so it is
	// held to that one use.
	const ofASuspension = "internal/hosted/suspended.go"
	if source := contentOf(t, ofASuspension); strings.Count(source, ".Why") != 1 || !strings.Contains(source, "is, err := b.o.Main.Suspended(l.About)") || strings.Contains(source, "Exception") {
		t.Errorf("ORG-AC17 %s uses more than the one reason of a suspension", ofASuspension)
	}
	met := false
	found := whereFound(t, reads)
	for _, file := range found {
		met = met || file == ofAMistake
		if file != ofAMistake && file != ofASuspension && !slices.Contains(ofAKind, file) && !slices.Contains(ofAField, file) && !slices.Contains(ofARun, file) && !strings.HasPrefix(file, "internal/service/") && !strings.HasPrefix(file, "internal/cli/") {
			t.Errorf("ORG-AC17 %s: %s", file, reads.Name)
		}
	}
	if !met {
		t.Errorf("ORG-AC17 %s has no such name any more, so take it out here", ofAMistake)
	}
	for _, file := range slices.Concat(ofARun, ofAField, ofAKind) {
		if !slices.Contains(found, file) {
			t.Errorf("ORG-AC17 %s has no such name any more, so take it out here", file)
		}
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, of := range []string{"internal/service", "internal/hosted"} { // where the reason of an exception could come from
			if strings.Contains(string(source), ownModule+of) {
				t.Errorf("ORG-AC17 %s knows %s, so its reasons may be those of an exception", file, of)
			}
		}
	}
	// internal/plan has the numbers of an exception and not its reason, so whoever knows it alone can't give one.
	_, files := astcheck.Package(t, "internal/plan")
	if len(files) == 0 {
		t.Error("ORG-AC17 internal/plan has no files, so this looks at nothing")
	}
	for name, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			if is, ok := n.(*ast.Ident); ok && is.Name == "Why" {
				t.Errorf("ORG-AC17 %s has a reason, which may be that of an exception", name)
			}
			return true
		})
	}
}

func TestTheImportsOfAFolderAreFoundUnderAnyName(t *testing.T) { // ORG-AC29
	t.Parallel()
	base := writeTree(t, map[string]string{
		"p/a.go":          "package p\n\nimport (\n\t\"fmt\"\n\n\tx \"" + ownModule + "internal/store\"\n)\n",
		"p/b.go":          "package p\n\nimport _ `" + ownModule + "internal/safe`\n\n// \"" + ownModule + "internal/mail\"\n",
		"p/deep/c.go":     "package deep\n\nimport \"" + ownModule + "internal/handler\"\n",
		"p/a_test.go":     "package p_test\n\nimport \"" + ownModule + "internal/astcheck\"\n",
		"p/other/d.go":    "package other\n\nimport \"example.com/internal/cli\"\n",
		"p/testdata/e.go": "package e\n\nimport \"" + ownModule + "internal/cli\"\n",
	})
	if got, want := ourImports(t, base, "p"), []string{"internal/handler", "internal/safe", "internal/store"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// namesTable finds a statement, or a part of one, on one of some tables.
func namesTable(tables string) func(f *ast.File) bool {
	on := regexp.MustCompile(`(?i)\b(from|into|update|join|table|exists|on|references)\s+(theirs\.)?(` + tables + `)\b`)
	return func(f *ast.File) bool { return slices.ContainsFunc(astcheck.Strings(f), on.MatchString) }
}

// Decision record 0004: a statement on people stands in access, one on forms and
// messages in the store, one on the main database of the hosted service in service, which
// holds people too and may name their tables, and no message. store.go alone asks both: it opens an install's file, makes
// the first admin, and judges a backup.
func TestPeopleAndWorkHaveTheirStatementsApart(t *testing.T) { // ORG-AC29
	t.Parallel()
	const (
		ofPeople     = `users|sessions|api_tokens|oauth_[a-z_]+`
		ofWork       = `forms|submissions[a-z_]*|spam_signals|filter_rules|waitlists|waitlist_entries|broadcasts|deliveries`
		ofTheService = `organizations|members|invites|email_links|terms_accepted|addresses|plans|exceptions|usage|counted_accounts|counted_organizations`
	)
	people := astcheck.Detector{
		Name:  "a statement on people",
		Match: namesTable(ofPeople),
		Positive: map[string]string{
			"a read":           "package p\nvar q = \"SELECT id FROM users WHERE id = ?\"",
			"a write":          "package p\nfunc f() { db.Exec(`\n\tupdate  sessions SET a = 1`) }",
			"a join":           "package p\nvar q = \"SELECT 1 FROM forms f JOIN oauth_grants g ON g.id = f.id\"",
			"its table":        "package p\nconst schema = `CREATE TABLE IF NOT EXISTS api_tokens (id TEXT)`",
			"a part of one":    "package p\nvar q = \"SELECT \" + columns + \" FROM api_tokens \" + where",
			"in another's own": "package p\nvar q = \"SELECT 1 FROM theirs.users\"",
		},
		Negative: map[string]string{
			"a word in a sentence": "package p\nvar e = \"list users: it failed\"",
			"another table":        "package p\nvar q = \"SELECT id FROM forms\"",
			"a longer name":        "package p\nvar q = \"SELECT id FROM users_seen\"",
			"a comment":            "package p\n// SELECT id FROM users\nvar q = 1",
		},
	}
	work := astcheck.Detector{
		Name:  "a statement on forms, messages or waitlists",
		Match: namesTable(ofWork),
		Positive: map[string]string{
			"a read":     "package p\nvar q = \"SELECT id FROM forms\"",
			"the search": "package p\nvar q = \"SELECT rowid FROM submissions_fts\"",
			"a delete":   "package p\nvar q = \"DELETE FROM waitlist_entries WHERE id = ?\"",
		},
		Negative: map[string]string{
			"a column of a token": "package p\nvar q = \"SELECT form_ids FROM api_tokens\"",
			"what a scope says":   "package p\nvar s = \"no forms\"",
		},
	}
	main := astcheck.Detector{
		Name:  "a statement on the main database of the hosted service",
		Match: namesTable(ofTheService),
		Positive: map[string]string{
			"a read":   "package p\nvar q = \"SELECT role FROM members WHERE user_id = ?\"",
			"a delete": "package p\nvar q = \"DELETE FROM invites\"",
		},
		Negative: map[string]string{"a column of a token": "package p\nvar q = \"SELECT organization FROM api_tokens\""},
	}
	people.Verify(t)
	work.Verify(t)
	main.Verify(t)
	for dir, tables := range map[string]string{"internal/access": ofPeople, "internal/store": ofWork, "internal/service": ofTheService} {
		_, files := astcheck.Package(t, dir)
		for table := range strings.SplitSeq(tables, "|") {
			if !slices.ContainsFunc(slices.Collect(maps.Values(files)), namesTable(table)) {
				t.Errorf("ORG-AC29 %s has no statement on %s, so this watches for a table that is not there", dir, table)
			}
		}
	}
	for dir, nots := range map[string][]astcheck.Detector{"internal/store": {people, main}, "internal/access": {work, main},
		"internal/dbconn": {people, work, main}, "internal/service": {work}} {
		t.Run(dir, func(t *testing.T) {
			t.Parallel()
			_, files := astcheck.Package(t, dir)
			for path, f := range files {
				for _, not := range nots {
					if filepath.ToSlash(path) != "internal/store/store.go" && not.Match(f) {
						t.Errorf("ORG-AC29 %s holds %s: that belongs in another package", path, not.Name)
					}
				}
			}
		})
	}
}

// fromTheData is what a page may use of the two packages below the store: whether to ask
// again, and people, tokens, apps and scopes as they are shown and checked. What takes a
// database, gives one or makes a piece of SQL is not here.
var fromTheData = map[string][]string{
	"internal/dbconn": {"Busy"},
	"internal/access": {
		"AllForms", "FormScope", "OnlyForms", "ParseFormScope",
		"APIToken", "AuthCode", "OAuthClient", "OAuthGrant", "TokenPair", "User",
		"CheckNewPassword", "MinPasswordLength",
		"ErrCodeRejected", "ErrCodeReused", "ErrManyApps", "ErrManyTokens", "ErrPasswordTooLong", "ErrPasswordTooShort",
		"ErrRefreshReused", "ErrRevokeFailed", "ErrWrongPassword",
	},
}

// askedOfAScope is what a page may ask of one of those: their methods, by name.
var askedOfAScope = []string{"All", "Allows", "IDs", "Initials", "Scope", "String"}

// methodsOfValues are the methods of the types of a folder, but for those of its one that holds the
// database, which a page has by the store, and of andThen, which reads a row inside internal/access and
// whose Scan is called as that of bufio. Of any other type a page can be given a value, also where it
// can't name it.
func methodsOfValues(t *testing.T, dir, holds string) (names []string) {
	t.Helper()
	_, files := astcheck.Package(t, dir)
	for _, f := range files {
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || !fn.Name.IsExported() {
				continue
			}
			of := fn.Recv.List[0].Type
			if star, ok := of.(*ast.StarExpr); ok {
				of = star.X
			}
			if id, ok := of.(*ast.Ident); ok && id.Name != holds && id.Name != "andThen" {
				names = append(names, fn.Name.Name)
			}
		}
	}
	return names
}

// moreOfTheData names what a file uses of the two packages and may not. methods are those
// that the values of access have.
func moreOfTheData(f *ast.File, methods []string) (out []string) {
	for dir, may := range fromTheData {
		names := astcheck.ImportedAs(f, ownModule+dir)
		if names["."] {
			out = append(out, dir+" under no name")
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && names[id.Name] && !slices.Contains(may, sel.Sel.Name) {
					out = append(out, dir+": "+sel.Sel.Name)
				}
			}
			return true
		})
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && slices.Contains(methods, sel.Sel.Name) && !slices.Contains(askedOfAScope, sel.Sel.Name) {
			out = append(out, "a value of internal/access: "+sel.Sel.Name)
		}
		return true
	})
	return out
}

// AGENTS.md §3: a page that needs data asks the store for it. It never opens a database, and
// never holds a piece of SQL.
func TestAPageTakesNoDatabaseFromBelowTheStore(t *testing.T) { // ORG-AC29
	t.Parallel()
	methods := methodsOfValues(t, "internal/access", "Accounts")
	src := func(imports, body string) string { return "package p\n" + imports + "\nfunc f() { " + body + " }\n" }
	access, dbconn := `import "`+ownModule+`internal/access"`, `import "`+ownModule+`internal/dbconn"`
	guard := astcheck.Detector{
		Name:  "a use of what takes or gives a database",
		Match: func(f *ast.File) bool { return len(moreOfTheData(f, methods)) > 0 },
		Positive: map[string]string{
			"people of a database":   src(access, `access.In(db)`),
			"its tables":             src(access, `access.Migrate(db)`),
			"its first admin":        src(access, `access.FirstAdmin(db)`),
			"the holder of one":      src(access, `var a *access.Accounts`),
			"a piece of SQL":         src(access, `q, args := scope.Clause("form_id")`),
			"a piece, as a value":    src("", `make := scope.Clause`),
			"what is new there":      src(access, `access.SomethingNew()`),
			"another name":           src(`import people "`+ownModule+`internal/access"`, `people.In(db)`),
			"no name":                src(`import . "`+ownModule+`internal/access"`, `In(db)`),
			"a second name":          src(access+"\nimport b \""+ownModule+"internal/access\"", `access.AllForms(); b.In(db)`),
			"a pool":                 src(dbconn, `dbconn.OpenFile("x")`),
			"a time as SQL has it":   src(dbconn, `dbconn.Timestamp(now)`),
			"a connection by a type": src(dbconn, `c.(*dbconn.Guarded)`),
		},
		Negative: map[string]string{
			"whether to ask again":   src(dbconn, `if dbconn.Busy(err) {}`),
			"a scope":                src(access, `s := access.AllForms(); s.Allows("f1")`),
			"a person":               src(access, `var u access.User; u.Initials()`),
			"a wrong password":       src(access, `errors.Is(err, access.ErrWrongPassword)`),
			"another package's":      src(`import "example.com/internal/access"`, `access.In(db)`),
			"a variable of the name": src("", `access.In(1)`),
			"the lines of a text":    src(`import "bufio"`, `lines := bufio.NewScanner(r); lines.Scan()`),
		},
	}
	guard.Verify(t)
	_, files := astcheck.Package(t, "internal/handler")
	for path, f := range files {
		for _, one := range moreOfTheData(f, methods) {
			t.Errorf("ORG-AC29 %s uses %s; ask the store for it, or add it to the list if it has nothing to do with a database", path, one)
		}
	}
}

// writeTree makes a folder that holds the given files, by path.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	base := t.TempDir()
	for name, src := range files {
		path := filepath.Join(base, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return base
}

func TestNoFileOfTheStoreOrTheHandlersIsTooLong(t *testing.T) { // T4-AC2
	t.Parallel()
	for _, dir := range subjectDirs {
		for _, long := range longFiles(t, ".", dir) {
			t.Errorf("%s, and %d is the most: move a subject into a file of its own", long, maxFileLines)
		}
	}
}

func TestTheLengthCheckNamesEachFileThatIsTooLong(t *testing.T) { // T4-AC2
	t.Parallel()

	comments := func(lines int) string { return "package p\n" + strings.Repeat("// a\n", lines-1) }
	// Half of store.go was one string, the schema: its lines count too.
	schema := func(lines int) string { return "package p\nconst s = `\n" + strings.Repeat("a\n", lines-3) + "`\n" }

	for _, tc := range []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"T4-AC2 750 lines pass", map[string]string{"a.go": comments(750), "b.go": schema(750)}, nil},
		{"T4-AC2 751 lines fail", map[string]string{"a.go": comments(751)}, []string{"a.go has 751 lines"}},
		{"T4-AC2 751 lines fail when most are one string", map[string]string{"a.go": schema(751)}, []string{"a.go has 751 lines"}},
		{"T4-AC2 a last line without its end counts", map[string]string{"a.go": comments(750) + "// a"}, []string{"a.go has 751 lines"}},
		{"T4-AC2 a long test file passes", map[string]string{"a.go": comments(2), "a_test.go": comments(2000)}, nil},
		{"T4-AC2 every long file is named, whatever it is called",
			map[string]string{"a.go": comments(2), "new.go": comments(900), "test.go": comments(800)},
			[]string{"new.go has 900 lines", "test.go has 800 lines"}},
		{"T4-AC2 a long file in a subfolder is named, one in testdata is not",
			map[string]string{"a.go": comments(2), "orgs/admin.go": comments(751), "orgs/deep/a.go": comments(760),
				"testdata/a.go": comments(900), "orgs/testdata/a.go": comments(900), "only/a_test.go": comments(900)},
			[]string{"orgs/admin.go has 751 lines", "orgs/deep/a.go has 760 lines"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := longFiles(t, writeTree(t, tc.files), "."); !slices.Equal(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// normallyReviewed are the handlers' files with nothing sensitive in them: they
// work out or show what the page's template then escapes, and send nothing out.
// A file that is neither here nor in sensitive= fails the test below, so one
// made out of a sensitive file can't lose its strict review unnoticed.
var normallyReviewed = []string{
	"internal/handler/question.go",
	"internal/handler/chart.go",
	"internal/handler/overview.go",
	"internal/handler/page.go",
	"internal/handler/pages.go",
	"internal/handler/pagination.go",
	"internal/handler/pay_page.go",
	"internal/handler/extra_page.go",
	"internal/handler/change_page.go",
	"internal/handler/search.go",
	"internal/handler/service_deletions.go",
	"internal/handler/templatefuncs.go",
}

// unreviewed returns the paths that sensitive= misses and nobody listed as normal.
func unreviewed(sensitive *regexp.Regexp, paths, normal []string) []string {
	var out []string
	for _, p := range paths {
		if !sensitive.MatchString(p) && !slices.Contains(normal, p) {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func TestEveryFileOfTheStoreAndTheHandlersKeepsItsStrictReview(t *testing.T) { // T4-AC1
	t.Parallel()

	conf, err := os.ReadFile(".claude/workflow.conf")
	if err != nil {
		t.Fatal(err)
	}
	var sensitive *regexp.Regexp
	for line := range strings.Lines(string(conf)) {
		if v, ok := strings.CutPrefix(line, "sensitive="); ok {
			sensitive = regexp.MustCompile(strings.TrimSpace(v))
			break
		}
	}
	if sensitive == nil {
		t.Fatal("no sensitive= line in .claude/workflow.conf")
	}

	// What store.go and admin.go are cut into (design §3a, and §3 of phase 2), then
	// what is there.
	paths := []string{
		"internal/store/store.go", "internal/store/schema.go", "internal/access/users.go",
		"internal/access/sessions.go", "internal/access/apitokens.go", "internal/access/oauth.go",
		"internal/service/service.go", "internal/service/members.go", "internal/service/plans.go",
		"internal/dbconn/conn.go", "internal/dbconn/queue.go", "internal/dbconn/open.go",
		"internal/store/forms.go", "internal/store/submissions.go",
		"internal/store/waitlists.go", "internal/store/broadcasts.go",
		"internal/handler/forms.go", "internal/handler/submissions.go",
	}
	for _, dir := range subjectDirs {
		for path := range sourceFiles(t, ".", dir) {
			paths = append(paths, path)
		}
	}
	for _, p := range unreviewed(sensitive, paths, normallyReviewed) {
		t.Errorf("a change to %s gets no strict review: add it to sensitive= in .claude/workflow.conf, "+
			"or to normallyReviewed when nothing in it is sensitive", p)
	}
	for _, p := range normallyReviewed {
		if !slices.Contains(paths, p) {
			t.Errorf("normallyReviewed names %s, which is gone: take it out", p)
		}
	}
}

func TestTheReviewCheckFindsAFileMadeOutOfASensitiveOne(t *testing.T) { // T4-AC1
	t.Parallel()

	sensitive := regexp.MustCompile(`^internal/store/|^internal/handler/(admin|users)[a-z_]*\.go$`)
	got := unreviewed(sensitive, []string{
		"internal/store/anything.go",
		"internal/handler/admin.go",
		"internal/handler/users_edit.go",
		"internal/handler/chart.go",
		"internal/handler/forms.go",
		"internal/handler/forms.go",
		"internal/handler/chart_admin.go",
	}, []string{"internal/handler/chart.go"})
	want := []string{"internal/handler/chart_admin.go", "internal/handler/forms.go"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTheReviewCheckReadsTheFoldersInside(t *testing.T) { // T4-AC1
	t.Parallel()

	base := writeTree(t, map[string]string{
		"internal/handler/admin.go":           "package handler\n",
		"internal/handler/orgs/admin.go":      "package orgs\n",
		"internal/handler/orgs/admin_test.go": "package orgs\n",
		"internal/handler/testdata/sample.go": "package sample\n",
	})
	var paths []string
	for path := range sourceFiles(t, base, "internal/handler") {
		paths = append(paths, path)
	}
	got := unreviewed(regexp.MustCompile(`^internal/handler/(admin|users)[a-z_]*\.go$`), paths, nil)
	if want := []string{"internal/handler/orgs/admin.go"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// pageMakers names, by file and line, each place in base/dir that runs a
// template, called there or handed on.
func pageMakers(t *testing.T, base, dir string) []string {
	t.Helper()
	fset, files := astcheck.Package(t, filepath.Join(base, dir))
	var out []string
	for path, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && (sel.Sel.Name == "ExecuteTemplate" || sel.Sel.Name == "Execute") {
				out = append(out, fmt.Sprintf("%s:%d", filepath.Base(path), fset.Position(sel.Sel.Pos()).Line))
			}
			return true
		})
	}
	slices.Sort(out)
	return out
}

// A page made in one place breaks in one way: whole error page, or none of it.
func TestOnePlaceOfTheHandlersMakesThePages(t *testing.T) { // GRD-AC25
	t.Parallel()
	if got := pageMakers(t, ".", "internal/handler"); len(got) != 1 || !strings.HasPrefix(got[0], "page.go:") {
		t.Errorf("GRD-AC25 templates are run at %q, want one place, in page.go: use Render or show", got)
	}
}

func TestThePageCheckFindsEveryPlaceThatRunsATemplate(t *testing.T) { // GRD-AC25
	t.Parallel()
	base := writeTree(t, map[string]string{
		"p/a.go":      "package p\n\nfunc a() {\n\tt.Execute(w, 1)\n\th.Templates[\"x\"].\n\t\tExecuteTemplate(w, \"base\", 1)\n}\n",
		"p/b.go":      "package p\n\n// t.Execute(w, 1)\nvar s = \"t.Execute(w, 1)\"\n\nvar run = t.ExecuteTemplate\n",
		"p/a_test.go": "package p\n\nfunc b() { t.Execute(w, 1) }\n",
	})
	if got, want := pageMakers(t, base, "p"), []string{"a.go:4", "a.go:6", "b.go:6"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestTheRulesSayWhatEachPackageImports (review H6 of T35 of phase 4): the list in AGENTS.md §3 is what
// somebody reads before an import is added, and it was wrong whenever nobody ran the command beside it.
func TestTheRulesSayWhatEachPackageImports(t *testing.T) { // AGENTS.md §3
	t.Parallel()
	rules, err := os.ReadFile("AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	_, list, found := strings.Cut(string(rules), "\nVerified with `go list")
	list, _, ended := strings.Cut(list, "\n**Rules that follow:**")
	if !found || !ended {
		t.Fatal("AGENTS.md has no list of what each package imports where this looks for it")
	}
	is := map[string][]string{}
	for _, one := range allImports(t, ".") {
		dir, isOurs := strings.CutPrefix(path.Dir(one.file), "internal/")
		pkg, ours := strings.CutPrefix(one.pkg, ownModule+"internal/")
		if !isOurs || !ours || strings.HasSuffix(one.file, "_test.go") || slices.Contains(forTests, "internal/"+dir) {
			continue
		}
		// What is inside of a package is a part of it.
		dir, _, _ = strings.Cut(dir, "/")
		if pkg, _, _ = strings.Cut(pkg, "/"); pkg != dir {
			is[dir] = append(is[dir], pkg)
		}
	}
	said := 0
	for _, item := range strings.Split(list, "\n- ")[1:] {
		item, _, _ = strings.Cut(item, "\n\n")
		for _, one := range strings.Split(strings.Join(strings.Fields(item), " "), " · ") {
			from, to, ok := strings.Cut(one, " → ")
			if !ok {
				continue // one that imports nothing of ours, in a sentence
			}
			pkg, _, _ := strings.Cut(strings.TrimPrefix(from, "`"), "`")
			to = regexp.MustCompile(`[.(]`).Split(to, 2)[0] // what it is for stands after it
			want := strings.Split(strings.TrimSpace(to), ", ")
			got := slices.Compact(slices.Sorted(slices.Values(is[pkg])))
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("AGENTS.md §3 says that %s imports %q, and it imports %q", pkg, want, got)
			}
			said++
		}
	}
	if said < 20 {
		t.Errorf("AGENTS.md §3 says of %d packages what they import, so this looks for the wrong thing", said)
	}
}
