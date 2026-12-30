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
// The website of the hosted service is read in no organization: only its own templates, and
// its parts in parts.html (web-…), have links to its pages and to signing in without a root.
//
// A script writes none: it takes an address from the page. What stands without a root
// is the pattern of a route, which the router mounts, and a line of the log.

// appAddress is an address of the app, or the beginning of an organization's.
var appAddress = regexp.MustCompile(`/admin\b|(?:^|[^\w])/o/|(?:^|["'=(\x60])admin/\w`)

var (
	goComment   = regexp.MustCompile(`(?s)\{\{-?\s*/\*.*?\*/\s*-?\}\}|<!--.*?-->`)
	jsComment   = regexp.MustCompile(`(?s)/\*.*?\*/|(?m:(?:^|\s)//.*$)`)
	ownAttr     = regexp.MustCompile(`[\w-]+=(?:"/|'/)[^"'\s>]*`)
	publicPlace = regexp.MustCompile(`^[\w-]+=["']/(?:(?:static|oauth|service|f|w)/|(?:signup|forgot|verify|reset|address|invite|notify)(?:[/?#]|$))`)
	websiteLink = regexp.MustCompile(`\s(?:href="/(?:self-hosting|pricing|terms|privacy|acceptable-use|data|admin/login)?"|action="/privacy/dont-count")`)
	beginsPart  = regexp.MustCompile(`\{\{-?\s*define\s`)
	websitePart = regexp.MustCompile(`^\{\{-?\s*define\s+"web-`)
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

// bareInFile is bareInTemplate for one of our files: in what is the website's, the links to
// its pages are let through, each as a whole address.
func bareInFile(file, text string) []string {
	switch name := filepath.Base(file); {
	case strings.HasPrefix(name, "web_"):
		text = blanked(blanked(text, goComment), websiteLink)
	case name == "parts.html":
		text = blanked(text, goComment)
		at := 0
		var whole strings.Builder
		for _, next := range append(beginsPart.FindAllStringIndex(text, -1), []int{len(text)}) {
			part := text[at:next[0]]
			if websitePart.MatchString(part) {
				part = blanked(part, websiteLink)
			}
			whole.WriteString(part)
			at = next[0]
		}
		text = whole.String()
	}
	return bareInTemplate(text)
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
		bare  func(file, text string) []string
		least int
	}{"templates/*.html": {bareInFile, 30}, "static/*.js": {func(_, text string) []string { return bareInScript(text) }, 4}} {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) < look.least {
			t.Fatalf("%s: %d files, want %d or more (%v)", pattern, len(files), look.least, err)
		}
		for _, file := range files {
			text, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			say(file, look.bare(file, string(text)))
		}
	}
	routes := 0
	for _, folder := range astcheck.Folders(t, ".") {
		if at := filepath.ToSlash(folder); at == "internal/urlsafe" || slices.Contains(forTests, at) {
			continue // one makes the root, and is tested by what it makes; the others are no part of the program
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

// rootless names what a file makes of a type that has a Root and is not given one: its
// links would lead out of the organization. hasRoot are those types, by the path of their
// package, and own is the path of the file's.
func rootless(f *ast.File, own string, hasRoot map[string][]string) (made []string) {
	known := map[string]bool{} // as the file writes them
	for pkg, types := range hasRoot {
		for _, name := range types {
			if pkg == own {
				known[name] = true
			}
			for as := range astcheck.ImportedAs(f, pkg) {
				known[as+"."+name] = true
				if as == "." {
					known[name] = true
				}
			}
		}
	}
	written := func(e ast.Expr) string {
		switch e := e.(type) {
		case *ast.Ident:
			return e.Name
		case *ast.SelectorExpr:
			if on, ok := e.X.(*ast.Ident); ok {
				return on.Name + "." + e.Sel.Name
			}
		}
		return ""
	}
	name := func(e ast.Expr) {
		if to := written(e); known[to] {
			made = append(made, to)
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CompositeLit:
			if !slices.ContainsFunc(n.Elts, func(e ast.Expr) bool {
				kv, ok := e.(*ast.KeyValueExpr)
				return ok && named(kv.Key, "Root") && isRoot(kv.Value)
			}) {
				name(n.Type)
			}
			// The rows of a list or a map may leave out their type.
			var row ast.Expr
			switch list := n.Type.(type) {
			case *ast.ArrayType:
				row = list.Elt
			case *ast.MapType:
				row = list.Value
			}
			if to, ok := row.(*ast.StarExpr); ok {
				row = to.X
			}
			for _, e := range n.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					e = kv.Value
				}
				if lit, ok := e.(*ast.CompositeLit); ok && lit.Type == nil && row != nil {
					name(row)
				}
			}
		case *ast.CallExpr:
			if fn, ok := n.Fun.(*ast.Ident); ok && fn.Name == "new" && len(n.Args) == 1 {
				name(n.Args[0])
			}
		case *ast.ValueSpec:
			if len(n.Values) == 0 && n.Type != nil {
				name(n.Type)
			}
		}
		return true
	})
	return made
}

// TestWhatHasLinksIsGivenItsRoot: the daily email goes out at eight in the morning and the
// one about a message from a program that is running, so no test of the route table sees
// where either leads.
func TestWhatHasLinksIsGivenItsRoot(t *testing.T) { // ORG-AC10
	t.Parallel()
	hasRoot := map[string][]string{}
	for _, folder := range astcheck.Folders(t, ".") {
		_, files := astcheck.Package(t, folder)
		for _, f := range files {
			for name, st := range astcheck.Structs(f) {
				if fields, _ := astcheck.FieldNames(st); slices.Contains(fields, "Root") {
					hasRoot[ownModule+filepath.ToSlash(folder)] = append(hasRoot[ownModule+filepath.ToSlash(folder)], name)
				}
			}
		}
	}
	for pkg, types := range map[string][]string{"internal/handler": {"Base", "Digest", "LoginData", "PageData"}, "internal/mail": {"Mailer"}} {
		for _, name := range types {
			if !slices.Contains(hasRoot[ownModule+pkg], name) {
				t.Errorf("ORG-AC10 %s.%s has no Root that this sees: %v", pkg, name, hasRoot)
			}
		}
	}
	for _, folder := range astcheck.Folders(t, ".") {
		_, files := astcheck.Package(t, folder)
		for path, f := range files {
			for _, name := range rootless(f, ownModule+filepath.ToSlash(folder), hasRoot) {
				t.Errorf("ORG-AC10 %s makes a %s and does not give it its Root", path, name)
			}
		}
	}

	const imports = "import (\n\t\"github.com/barancezayirli/formward/internal/handler\"\n\tpost \"github.com/barancezayirli/formward/internal/mail\"\n)\n\n"
	types := map[string][]string{ownModule + "internal/handler": {"Base", "Digest"}, ownModule + "internal/mail": {"Mailer"}, ownModule + "internal/here": {"Own"}}
	for src, want := range map[string]int{
		`var d = &handler.Digest{To: "a", Root: d.root}`:        0,
		`var d = handler.PageLess{}`:                            0,
		`var d = other.Digest{}`:                                0,
		`var d = mail.Mailer{}`:                                 0, // of another package: this one is called post here
		`var m = &post.Mailer{Host: "a", Root: root}`:           0,
		`var o = Own{Root: h.Root}`:                             0,
		`var o = Digest{}`:                                      0,
		`func f(m *post.Mailer, b handler.Base) post.Mailer {}`: 0,
		`type t struct { handler.Base; m *post.Mailer }`:        0,
		`var m = []post.Mailer{{Root: root}}`:                   1, // write the type in the row
		`var d = &handler.Digest{To: "a"}`:                      1,
		`var d = handler.Base{Root: ""}`:                        1,
		`var m = &post.Mailer{Host: "a"}`:                       1,
		`func f() { send(post.Mailer{}) }`:                      1,
		`var m = new(post.Mailer)`:                              1,
		`var m post.Mailer`:                                     1,
		`var o = Own{}`:                                         1,
		`var all = map[string]*post.Mailer{"a": {}, "b": {}}`:   2,
	} {
		if got := rootless(astcheck.File(t, "package fixture\n\n"+imports+src), ownModule+"internal/here", types); len(got) != want {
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
		`<a href="/verify/{{.Key}}"> <a href="/signup?to=x"> <form action="/forgot">`:       0,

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
		`<a class="btn" href="/">`:                                            1,
		`<a href="/admin/login">Sign in</a>`:                                  1,
		`<a class="web-link" href="/admin/forms">`:                            1,
		`<a class="web-link" href="/admin/login">`:                            1, // the website's, in a page of the app
		`<a class="web-brand" href="/">`:                                      1,
		`<a href="/self-hosting">`:                                            1,
		"<p>\n<a href=\"/pricing\">":                                          2,
		`<a href="/terms">`:                                                   1,
		`<a href="/privacy">`:                                                 1,
		`<a href="/acceptable-use">`:                                          1,
		`<a href="/data">`:                                                    1,
		`<form action="/privacy/dont-count">`:                                 1, // the website's, in a page of the app
		`<a href="/data/export">`:                                             1,
		`<a href="/signup-new">`:                                              1,
		`<button formaction="/forms/new">`:                                    1,
		`<a href="//evil.example">`:                                           1,
	}, bareInTemplate)
	const ofAPart, ofTheApp = `{{define "web-end"}}`, `{{define "bare-end"}}`
	for _, where := range []struct{ what, file, before string }{
		{"a page of the website", "templates/web_home.html", ""},
		{"a part of the website", "templates/parts.html", ofTheApp + "{{end}}" + ofAPart},
	} {
		check(where.what, map[string]int{
			where.before + `<a href="/"> <a class="web-link" href="/admin/login">Sign in</a>`:                  0,
			where.before + `<a href="/self-hosting"{{if .}} aria-current="page"{{end}}> <a href="/pricing">`:   0,
			where.before + `<a href="/terms"> <a href="/privacy"> <a href="/acceptable-use"> <a href="/data">`: 0,
			where.before + `<a href="/signup"> <link href="/static/website.css">`:                              0,
			where.before + "<p>\n<a href=\"/data/export\">":                                                    2,
			where.before + `<a href="/terms-new">`:                                                             1,
			where.before + `<a href="/pricing?plan=a">`:                                                        1,
			where.before + `<a href="/self-hosting/">`:                                                         1,
			where.before + `<a href="/self-hosting/{{.Path}}">`:                                                1,
			where.before + "<a href=\"/pricing\">\n<a href=\"/admin/forms\">":                                  2,
			where.before + `<a href="/admin">`:                                                                 1,
			where.before + `<a href="/admin/login/x">`:                                                         1,
			where.before + `<a href="/o/{{.Org}}/admin">`:                                                      1,
			where.before + `<form action="/admin/login">`:                                                      1, // no link to read, and no way to sign in
			where.before + `<button formaction="/pricing">`:                                                    1,
			where.before + `<form method="post" action="/privacy/dont-count" class="cluster">`:                 0, // the website's one form
			where.before + `<form action="/privacy">`:                                                          1,
			where.before + `<form action="/privacy/dont-count/x">`:                                             1,
			where.before + `<form action="/privacy/dont-count?next=/x">`:                                       1,
			where.before + `<button formaction="/privacy/dont-count">`:                                         1,
			where.before + `<div data-action="/privacy/dont-count">`:                                           1,
			where.before + `<a href="/privacy/dont-count">`:                                                    1, // its link stands in the text about privacy, which is no template
			where.before + `<a href="//evil.example">`:                                                         1,
		}, func(text string) []string { return bareInFile(where.file, text) })
	}
	check("what stands beside the website's parts", map[string]int{
		ofAPart + `<a href="/pricing">{{end}}` + "\n" + `{{- define "web-more" -}}<a href="/">{{end}}`: 0,
		ofAPart + `<a href="/pricing">{{end}}` + "\n" + ofTheApp + `<a href="/pricing">{{end}}`:        2,
		ofAPart + `<a href="/pricing">{{end}}` + "\n" + `{{- define "bare" -}}<a href="/admin/login">`: 2,
		ofTheApp + "\n" + `<a href="/">{{end}}` + ofAPart + `<a href="/">{{end}}`:                      2,
		`{{define "nav"}}{{template "web-end"}}<a href="/data">{{end}}`:                                1,
		"{{/* {{define \"web-end\"}} */}}\n<a href=\"/terms\">":                                        2,
	}, func(text string) []string { return bareInFile("templates/parts.html", text) })
	check("a page of the app", map[string]int{
		ofAPart + `<a href="/pricing">`: 1, // the name of its part makes none of the website
		`<a href="/admin/login">`:       1,
	}, func(text string) []string { return bareInFile("templates/plan.html", text) })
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
