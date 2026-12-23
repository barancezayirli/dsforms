package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// Every address of the app is written behind the root of its organization, and in one
// way only (T2 of phase 2). In a template:
//
//	href="{{$.Root}}/admin/forms"             in what the browser gets
//	(print $.Root "/admin/forms/" .Form.ID)   for a shared part
//
// In Go, whatever carries the root, it is called Root or root:
//
//	h.Root + "/admin/forms/" + id
//
// A script writes none: it takes an address from the page. What stands without a root
// is the pattern of a route, which the router mounts, and a line of the log.

// appAddress is an address of the app, or the beginning of an organization's.
var appAddress = regexp.MustCompile(`/admin\b|(?:^|[^\w])/o/|(?:^|["'=(\x60])admin/\w`)

var (
	goComment   = regexp.MustCompile(`(?s)\{\{-?\s*/\*.*?\*/\s*-?\}\}|<!--.*?-->`)
	jsComment   = regexp.MustCompile(`(?s)/\*.*?\*/|(?m:(?:^|\s)//.*$)`)
	ownAttr     = regexp.MustCompile(`[\w-]+=(?:"/|'/)[^"'\s>]*`)
	publicPlace = regexp.MustCompile(`^[\w-]+=["']/(?:static|oauth|f|w)/`)
	inScript    = regexp.MustCompile("[\"'`]/[A-Za-z][^\"'`]*")
)

// blanked is a text with its comments left out and its lines where they were.
func blanked(text string, comment *regexp.Regexp) string {
	return comment.ReplaceAllStringFunc(text, func(c string) string { return " " + strings.Repeat("\n", strings.Count(c, "\n")) })
}

// placeIn names a place in a text: the line, and what stands there.
func placeIn(text string, at int) string {
	line := text[strings.LastIndex(text[:at], "\n")+1:]
	line, _, _ = strings.Cut(line, "\n")
	return fmt.Sprintf("%d: %.140s", strings.Count(text[:at], "\n")+1, strings.TrimSpace(line))
}

// bareInTemplate names the addresses in a template that are not written behind the
// root: those of the app, and an attribute that leads to a path nobody knows as public.
func bareInTemplate(text string) (bare []string) {
	text = blanked(text, goComment)
	for _, m := range appAddress.FindAllStringIndex(text, -1) {
		before := text[:m[0]]
		if !strings.HasPrefix(text[m[0]:], "/admin") || !strings.HasSuffix(before, "{{$.Root}}") && !strings.HasSuffix(before, `(print $.Root "`) {
			bare = append(bare, placeIn(text, m[0]))
		}
	}
	for _, m := range ownAttr.FindAllStringIndex(text, -1) {
		if one := text[m[0]:m[1]]; !publicPlace.MatchString(one) && !appAddress.MatchString(one) {
			bare = append(bare, placeIn(text, m[0]))
		}
	}
	return bare
}

// bareInScript names the addresses in a script: any path written out but a public one.
func bareInScript(text string) (bare []string) {
	text = blanked(text, jsComment)
	at := append(appAddress.FindAllStringIndex(text, -1), inScript.FindAllStringIndex(text, -1)...)
	for _, m := range at {
		if !strings.HasPrefix(text[m[0]+1:], "/static/") {
			bare = append(bare, placeIn(text, m[0]))
		}
	}
	slices.Sort(bare)
	return slices.Compact(bare)
}

// isRoot says whether an expression ends in what stands before /admin: a name or a
// field called root.
func isRoot(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Ident:
		return strings.EqualFold(e.Name, "root")
	case *ast.SelectorExpr:
		return e.Sel.Name == "Root" || e.Sel.Name == "root"
	case *ast.BinaryExpr:
		return e.Op == token.ADD && isRoot(e.Y)
	case *ast.ParenExpr:
		return isRoot(e.X)
	}
	return false
}

// addsRoute are the methods that give a route its handler.
var addsRoute = []string{"Get", "Post", "Handle", "HandleFunc", "Route", "Mount", "Method", "MethodFunc"}

// bareInGo names the texts in a file of Go with an address of the app that is not added
// to a root. place says where one stands.
func bareInGo(f *ast.File, place func(token.Pos) string) (bare []string) {
	fine := map[ast.Node]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BinaryExpr:
			if lit, ok := n.Y.(*ast.BasicLit); ok && n.Op == token.ADD && isRoot(n.X) && strings.HasPrefix(lit.Value[1:], "/admin") {
				fine[lit] = true
			}
		case *ast.CallExpr:
			to, ok := n.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			on, _ := to.X.(*ast.Ident)
			switch isLog := on != nil && on.Name == "log"; {
			case isLog:
				for _, arg := range n.Args {
					fine[arg] = true
				}
			case len(n.Args) > 1 && slices.Contains(addsRoute, to.Sel.Name) && (on == nil || on.Name != "http"):
				fine[n.Args[0]] = true
				if strings.HasPrefix(to.Sel.Name, "Method") {
					fine[n.Args[1]] = true
				}
			}
		}
		return true
	})
	ast.Inspect(f, func(n ast.Node) bool {
		if _, ok := n.(*ast.ImportSpec); ok {
			return false
		}
		lit, ok := n.(*ast.BasicLit)
		if ok && lit.Kind == token.STRING && !fine[lit] && appAddress.MatchString(lit.Value) {
			bare = append(bare, place(lit.Pos())+": "+lit.Value)
		}
		return true
	})
	return bare
}

// TestNoAddressOfTheAppIsWrittenWithoutItsRoot is the guard, over everything that ships.
func TestNoAddressOfTheAppIsWrittenWithoutItsRoot(t *testing.T) { // ORG-AC10
	t.Parallel()
	say := func(file string, bare []string) {
		for _, one := range bare {
			t.Errorf("ORG-AC10 %s:%s\nis not behind the root of its organization; see the head of root_guard_test.go", file, one)
		}
	}
	for pattern, look := range map[string]struct {
		bare  func(string) []string
		least int
	}{"templates/*.html": {bareInTemplate, 30}, "static/*.js": {bareInScript, 4}} {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) < look.least {
			t.Fatalf("%s: %d files, want %d or more (%v)", pattern, len(files), look.least, err)
		}
		for _, file := range files {
			text, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			say(file, look.bare(string(text)))
		}
	}
	routes := 0
	for _, folder := range astcheck.Folders(t, ".") {
		if folder == filepath.Join("internal", "urlsafe") {
			continue // it makes the root, and is tested by what it makes
		}
		fset, files := astcheck.Package(t, folder)
		for path, f := range files {
			say(path, bareInGo(f, func(at token.Pos) string { return fmt.Sprint(fset.Position(at).Line) }))
			for _, text := range astcheck.Strings(f) {
				if strings.HasPrefix(text, "/admin") {
					routes++
				}
			}
		}
	}
	if routes < 50 {
		t.Errorf("ORG-AC10 only %d addresses of the app are written in Go, so this does not see the route table", routes)
	}
}

// rootless names what a file makes of the handler package without the root it has a
// field for: its links would lead out of the organization.
func rootless(f *ast.File, hasRoot map[string]bool) (made []string) {
	in := astcheck.ImportedAs(f, "github.com/barancezayirli/formward/internal/handler")
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		to, ok := lit.Type.(*ast.SelectorExpr)
		if !ok || !hasRoot[to.Sel.Name] {
			return true
		}
		if on, ok := to.X.(*ast.Ident); !ok || !in[on.Name] {
			return true
		}
		if !slices.ContainsFunc(lit.Elts, func(e ast.Expr) bool {
			kv, ok := e.(*ast.KeyValueExpr)
			return ok && named(kv.Key, "Root") && isRoot(kv.Value)
		}) {
			made = append(made, to.Sel.Name)
		}
		return true
	})
	return made
}

// TestWhatHasLinksIsGivenItsRoot: the daily email goes out at eight in the morning, so
// no test of the route table sees where it leads.
func TestWhatHasLinksIsGivenItsRoot(t *testing.T) { // ORG-AC10
	t.Parallel()
	hasRoot := map[string]bool{}
	_, files := astcheck.Package(t, filepath.Join("internal", "handler"))
	for _, f := range files {
		for name, st := range astcheck.Structs(f) {
			if fields, _ := astcheck.FieldNames(st); slices.Contains(fields, "Root") {
				hasRoot[name] = true
			}
		}
	}
	if !hasRoot["Base"] || !hasRoot["Digest"] {
		t.Fatalf("ORG-AC10 these have a root: %v, want Base and Digest among them", hasRoot)
	}
	_, files = astcheck.Package(t, ".")
	for path, f := range files {
		for _, name := range rootless(f, hasRoot) {
			t.Errorf("ORG-AC10 %s makes a handler.%s and does not give it its Root", path, name)
		}
	}

	const head = "package fixture\n\nimport \"github.com/barancezayirli/formward/internal/handler\"\n\n"
	for src, want := range map[string]int{
		`var d = &handler.Digest{To: "a", Root: d.root}`: 0,
		`var d = handler.PageLess{}`:                     0,
		`var d = other.Digest{}`:                         0,
		`var d = &handler.Digest{To: "a"}`:               1,
		`var d = handler.Base{Root: ""}`:                 1,
	} {
		if got := rootless(astcheck.File(t, head+src), hasRoot); len(got) != want {
			t.Errorf("ORG-AC10 %s: named %q, want %d", src, got, want)
		}
	}
}

// TestABareAddressIsFoundAndItsPlaceNamed holds the guard to texts it must stop at, by
// the line it names, and to texts it must let pass (0).
func TestABareAddressIsFoundAndItsPlaceNamed(t *testing.T) { // ORG-AC10
	t.Parallel()
	check := func(what string, fixtures map[string]int, bare func(string) []string) {
		for text, line := range fixtures {
			got := bare(text)
			switch {
			case line == 0 && len(got) > 0:
				t.Errorf("ORG-AC10 %s that is right is stopped at %q:\n%s", what, got, text)
			case line > 0 && (len(got) == 0 || !strings.HasPrefix(got[0], fmt.Sprintf("%d:", line))):
				t.Errorf("ORG-AC10 %s: named %q, want line %d of\n%s", what, got, line, text)
			}
		}
	}
	check("a template", map[string]int{
		`<a href="{{$.Root}}/admin/forms/{{.ID}}">`:                                         0,
		`<form action="{{$.Root}}/admin">`:                                                  0,
		`{{template "pager" (dict "URL" (print $.Root "/admin/waitlists/" .ID "?page="))}}`: 0,
		"{{/* leads to /admin/forms */}}\n<!-- and /admin/rules -->":                        0,
		`<link href="/static/app.css"><form action="/oauth/authorize">`:                     0,
		`{{print "/f/" .Form.ID}} <use href="#ph-x"/> <a href="{{.HeldLink}}">`:             0,
		`<p>an administrator, admin, admins/owners</p>`:                                     0,

		"<p>\n<a href=\"/admin/forms\">":                                      2,
		"{{/* one\ntwo\n*/}}\n<a href='/admin'>":                              4,
		`<a href="{{.Root}}/admin">`:                                          1, // another way to say it: nothing inside a range
		`<a href="{{$.Root}} /admin">`:                                        1,
		`<a href="{{$.BaseURL}}/admin">`:                                      1,
		`{{template "empty" (dict "Link" "/admin/rules")}}`:                   1,
		`{{template "pager" (dict "Rows" (print "/admin/forms/" .Form.ID))}}`: 1,
		`{{$to := "/admin"}}`:                                                 1,
		`<script>fetch('/admin/forms')</script>`:                              1,
		`<button data-more="/admin/forms">`:                                   1,
		`<a href="{{$.Root}}/admin">` + "\n" + `<a href="/admin">`:            2,
		`<a href="/o/{{.Org}}/admin">`:                                        1,
		`<a href="admin/forms">`:                                              1,
		`<a href="/">`:                                                        1,
		`<button formaction="/forms/new">`:                                    1,
		`<a href="//evil.example">`:                                           1,
	}, bareInTemplate)
	check("a script", map[string]int{
		"fetch(form.getAttribute('action'));":                      0,
		"// goes to /admin/login\n/* or '/admin' */\nvar a = 1;":   0,
		"import('/static/panel.js'); var u = 'https://x.example';": 0,
		"x.replace(/admins/g, ' / ');":                             0,

		"var a = 1;\nlocation.href = '/admin/login';": 2,
		"fetch(\"/admin\");":                          1,
		"fetch(`${root}/admin/forms`);":               1,
		"fetch(root + '/admin/forms');":               1,
		"location.assign('/o/' + org);":               1,
		"location = '/login';":                        1,
		"/* a\nb */ go('/admin');":                    2,
		"go('admin/forms');":                          1,
	}, bareInScript)
	const head = "package fixture\n\n"
	check("a file of Go", map[string]int{
		head + `func f() { http.Redirect(w, r, h.Root+"/admin/forms/"+id, 302) }`:                          0,
		head + `func f() string { return strings.TrimRight(m.BaseURL, "/") + m.Root + "/admin/rules" }`:    0,
		head + `func f(root string) bool { return path == root+"/admin/backups/import" }`:                  0,
		head + `func f() { r.With(limit).Post("/admin/login", h.Login); r.Get("/admin", h.Page) }`:         0,
		head + `func f() { log.Printf("see /admin/rules") }`:                                               0,
		head + "// f leads to /admin.\nfunc f() { say(\"admin\", \"administrator\", \"an admin/owner\") }": 0,
		head + "import _ \"example.com/x/admin/forms\"\n":                                                  0,
		head + `func f() { http.Redirect(w, r, "/admin/forms", 302) }`:                                     3,
		head + "\nfunc f() {\n\tgo2(h.Base.URL + \"/admin/forms\")\n}":                                     5,
		head + `const quarantinePath = "/admin/quarantine"`:                                                3,
		head + `func f() { http.Redirect(w, r, fmt.Sprintf("/admin/forms/%s", id), 302) }`:                 3,
		head + `func f() { http.Redirect(w, r, fmt.Sprintf("%s/admin/forms", h.Root), 302) }`:              3, // another way to say it
		head + `func f() { http.Redirect(w, r, h.Root+x+"/admin", 302) }`:                                  3,
		head + `func f() { http.Post("/admin/login", "text/plain", nil) }`:                                 3,
		head + `func f() { http.Get("/admin/login") }`:                                                     3,
		head + `func f() bool { return strings.HasPrefix(r.URL.Path, "/admin/") }`:                         3,
		head + `func f() string { return "/o/" + r.PathValue("org") }`:                                     3,
		head + `func f() string { return h.Root + "/o/" + id }`:                                            3,
		head + "func f() { log.Print(say(\"/admin\")) }":                                                   3,
		head + "var to = `/admin/forms`":                                                                   3,
	}, func(src string) []string {
		return bareInGo(astcheck.File(t, src), func(at token.Pos) string {
			return fmt.Sprint(strings.Count(src[:at-1], "\n") + 1)
		})
	})
}
