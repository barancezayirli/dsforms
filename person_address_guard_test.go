package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// That no place looks for the person's address by itself (T50 of phase 5; TAG-R11): it is the field
// called "email", or where a form has none the first of the kind Email, which fields.Rules.Address alone
// knows. A place looks by itself where it compares a name with "email", or where it asks a function
// of internal/sender that is given the message and nothing of its form.

// mayLookForEmail are the places that compare a name with "email", by file and function, each with why it
// needs nothing of the form.
var mayLookForEmail = map[string]string{
	"internal/handler/waitlist_people.go WaitlistHandler.ExportCSV":    "the head of a file about a waitlist",
	"internal/takeout/takeout.go file.all":                             "the head of a file",
	"internal/takeout/takeout.go file.gifts":                           "the head of a file",
	"internal/takeout/takeout.go file.waitlists":                       "the head of a file",
	"internal/takeout/takeout.go file.sent":                            "the head of a file",
	"internal/fields/address.go Rules.Address":                         "the rule itself",
	"internal/fields/check.go Check":                                   "what kind a field of that name can have",
	"internal/fields/check.go peopleFill":                              "a trap can't have the name",
	"internal/fields/fields.go judge":                                  "a field of that name has to hold an address, whatever its kind",
	"internal/handler/ready.go readyFields":                            "what a browser offers to fill in for a visitor",
	"internal/setup/offered.go usualFields":                            "the names that a form that accepts any field is offered",
	"internal/handler/waitlist_submit.go WaitlistSubmitHandler.Handle": "a sign-up to a waitlist, which is no form",
	"internal/screen/internal/addr/addr.go SenderAddress":              "two spellings of the name are nobody",
	"internal/screen/internal/addr/addr.go DropEmptySender":            "an empty field of that name is as none",
	"internal/hosted/failed_pages.go Organization.fixData":             "what a plan has, in one word each: emails are one of them",
	"internal/stripepay/stripetest/pages.go changes":                   "what the test's Stripe can change of a customer",
}

// mayAskWithoutTheForm are the places that ask internal/sender with a message alone.
var mayAskWithoutTheForm = map[string]string{
	"internal/fields/address.go Rules.Address: EmailField":  "the rule itself",
	"internal/fields/address.go Rules.Address: Email":       "the rule itself",
	"internal/handler/waitlist_people.go namePerson: Label": "somebody on a waitlist, whose name alone is given",
}

// isTheName says that the name is written there, as a text or by its constant.
func isTheName(e ast.Expr) bool {
	if text, ok := e.(*ast.BasicLit); ok {
		is, err := strconv.Unquote(text.Value)
		return err == nil && strings.EqualFold(is, "email")
	}
	return isTheConstant(e)
}

func isTheConstant(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name == "AddressName"
	case *ast.SelectorExpr:
		return e.Sel.Name == "AddressName"
	}
	return false
}

// eachPart hands over every function and every variable of a file with its name.
func eachPart(f *ast.File, do func(name string, n ast.Node)) {
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			do(astcheck.FuncName(d), d)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				if v, ok := spec.(*ast.ValueSpec); ok && d.Tok == token.VAR {
					do(v.Names[0].Name, v)
				}
			}
		}
	}
}

// looksForEmail are the parts of a file that compare something with the name, or look it up.
func looksForEmail(f *ast.File) (out []string) {
	eachPart(f, func(name string, n ast.Node) {
		found := false
		ast.Inspect(n, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BinaryExpr:
				found = found || (n.Op == token.EQL || n.Op == token.NEQ) && (isTheName(n.X) || isTheName(n.Y))
			case *ast.IndexExpr:
				found = found || isTheName(n.Index)
			case *ast.CaseClause:
				found = found || slices.ContainsFunc(n.List, isTheName)
			case *ast.CallExpr:
				of, ok := n.Fun.(*ast.SelectorExpr)
				found = found || ok && slices.Contains([]string{"EqualFold", "Contains", "Index"}, of.Sel.Name) && slices.ContainsFunc(n.Args, isTheName) || slices.ContainsFunc(n.Args, isTheConstant)
			case *ast.CompositeLit: // a list of names to look for
				list, ok := n.Type.(*ast.ArrayType)
				if ok {
					elt, is := list.Elt.(*ast.Ident)
					found = found || is && elt.Name == "string" && slices.ContainsFunc(n.Elts, isTheName)
				}
			case *ast.BasicLit:
				found = found || n.Kind == token.STRING && regexp.MustCompile(`(?i)\$\.\\?"?email\b`).MatchString(n.Value)
			}
			return !found
		})
		if found {
			out = append(out, name)
		}
	})
	return out
}

// asksOfTheName are the functions of internal/sender that are given a message and nothing else, and find
// the address by its name, themselves or through another one. Those that ask for a name alone read the
// first of the same list.
func asksOfTheName(files map[string]*ast.File) (out []string) {
	uses, takes := map[string][]string{}, map[string]bool{}
	knows := map[string]bool{"AddressName": true}
	for _, f := range files {
		eachPart(f, func(name string, n ast.Node) {
			ast.Inspect(n, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok {
					uses[name] = append(uses[name], id.Name)
				}
				if lit, ok := n.(*ast.BasicLit); ok && isTheName(lit) {
					knows[name] = true
				}
				return true
			})
			if fn, ok := n.(*ast.FuncDecl); ok && fn.Recv == nil && len(fn.Type.Params.List) == 1 && len(fn.Type.Params.List[0].Names) == 1 {
				if m, ok := fn.Type.Params.List[0].Type.(*ast.MapType); ok {
					key, _ := m.Key.(*ast.Ident)
					takes[name] = key != nil && key.Name == "string"
				}
			}
		})
	}
	for more := true; more; {
		more = false
		for name, all := range uses {
			if !knows[name] && slices.ContainsFunc(all, func(one string) bool { return one != name && knows[one] }) {
				knows[name], more = true, true
			}
		}
	}
	for name := range takes {
		if takes[name] && knows[name] && ast.IsExported(name) && name != "NameField" && name != "NameTyped" {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// asksAlone are the places in a file that use one of these functions, "newMessage: Label".
func asksAlone(f *ast.File, asked []string) (out []string) {
	of := astcheck.ImportedAs(f, "github.com/barancezayirli/formward/internal/sender")
	eachPart(f, func(name string, n ast.Node) {
		ast.Inspect(n, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && slices.Contains(asked, sel.Sel.Name) {
				if pkg, ok := sel.X.(*ast.Ident); ok && of[pkg.Name] {
					out = append(out, name+": "+sel.Sel.Name)
				}
			}
			return true
		})
	})
	return out
}

func TestNoPlaceLooksForThePersonsAddressByItself(t *testing.T) { // TAG-R11, TAG-AC17, E20
	t.Parallel()
	const here = "package handler\nimport who \"github.com/barancezayirli/formward/internal/sender\"\n"
	astcheck.Detector{
		Name:  "a place that looks for the field email",
		Match: func(f *ast.File) bool { return len(looksForEmail(f)) > 0 },
		Positive: map[string]string{
			"in any letters":        here + `func f() { for k := range data { if strings.EqualFold(k, "email") { return } } }`,
			"by the constant":       here + `func f() { return strings.EqualFold(k, who.AddressName) }`,
			"given to who looks":    here + `func f() { return who.Of(sub.Data, who.AddressName) }`,
			"compared":              here + `func f() { return k != "Email" }`,
			"looked up":             here + `func f() { return sub.Data["email"] }`,
			"one of several":        here + `func f() { switch k { case "name", "email": return } }`,
			"from a list":           here + `var kinds = []string{"name", "email"}`,
			"in what is stored":     here + "func f() { db.Query(`SELECT json_extract(data, '$.email') FROM submissions`) }",
			"in a list, by a query": here + `func f() { return slices.Contains(names, "email") }`,
		},
		Negative: map[string]string{
			"what a page of ours was sent": here + `func f() { return r.PostFormValue("email") }`,
			"a label":                      here + `func f() { return Counted(n, "email", "emails") }`,
			"a place for a mistake":        here + `func f() { return Mistake{Field: "email", Text: no} }`,
			"another name":                 here + `func f() { return k == "emails" || data["name"] != "" }`,
		},
	}.Verify(t)

	senders := map[string]*ast.File{}
	for name, f := range everyFile(t) {
		if path.Dir(name) == "internal/sender" {
			senders[name] = f
		}
	}
	made := astcheck.File(t, `package sender
const AddressName = "email"
var kinds = []string{"name", "email"}
func first(data map[string]string, of ...string) string { return "" }
func Email(data map[string]string) string { return first(data, AddressName) }
func Label(data map[string]string) string { return whole(data) }
func whole(data map[string]string) string { return first(data, kinds...) }
func Of(data map[string]string, field string) string { return first(data, kinds...) + field }
func Text(data map[string]string) string { return first(data, "message") }
func Named(name string) bool { return name == AddressName }`)
	if got := fmt.Sprint(asksOfTheName(map[string]*ast.File{"": made})); got != "[Email Label]" {
		t.Fatalf("the functions that are given a message alone are %s, want Email and Label", got)
	}
	use := astcheck.File(t, here+`var funcs = map[string]any{"under": who.Email}
func f() { return who.Label(sub.Data) + who.Of(sub.Data, field) + other.Label(x) }`)
	if got := fmt.Sprint(asksAlone(use, []string{"Email", "Label"})); got != "[funcs: Email f: Label]" {
		t.Fatalf("the places that ask with a message alone are %s", got)
	}

	asked, looks := asksOfTheName(senders), 0
	for name, f := range everyFile(t) {
		if path.Dir(name) == "internal/sender" {
			continue // the rules of the names themselves: who asks them is looked at here
		}
		for _, part := range looksForEmail(f) {
			looks++
			if mayLookForEmail[name+" "+part] == "" {
				t.Errorf("TAG-R11 %s, %s looks for \"email\" by itself: ask fields.Rules.Address of the message's form", name, part)
			}
		}
		for _, place := range asksAlone(f, asked) {
			if mayAskWithoutTheForm[name+" "+place] == "" {
				t.Errorf("TAG-R11 %s, %s: it finds the address by its name, without the form of the message", name, place)
			}
		}
	}
	if looks < 5 {
		t.Errorf("only %d places look for \"email\", so this looks for the wrong thing", looks)
	}

	// In a page the name is in the data, or the page is given what was found.
	byItself := regexp.MustCompile(`(?i)\{\{[^}]*(?:\.Data\.email\b|index [^}]*"email")`)
	for _, sample := range []string{`{{.Data.email}}`, `{{with index .Submission.Data "email"}}`} {
		if !byItself.MatchString(sample) {
			t.Fatalf("%s is not found", sample)
		}
	}
	pages, err := filepath.Glob("templates/*.html")
	if err != nil || len(pages) < 20 {
		t.Fatalf("%d templates, %v", len(pages), err)
	}
	for _, page := range pages {
		text, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		if at := byItself.Find(text); at != nil {
			t.Errorf("TAG-R11 %s looks for the address by itself: %s", page, at)
		}
	}
}
