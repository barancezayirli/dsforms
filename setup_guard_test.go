package main

import (
	"go/ast"
	"path"
	"slices"
	"strconv"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// That a rule for setting up a form is a rule of internal/setup, which an agent is held to as well
// (T48 of phase 5; TAG-R5, TAG-R13). A page refuses by a mistake at a field, or by asking one of the
// parts that judge what was typed, so each place of the pages that does either is named here. One
// that is not is a rule that a page alone has. setup_rules_test.go finds one by what it refuses.

// ofThePagesAlone are the places in internal/handler that may refuse by themselves, by the function
// and what it does there, each with why no agent needs the rule.
var ofThePagesAlone = map[string]string{
	"freebiePost.wrong: mistake at file":                       "a file, which a person alone gives",
	"OAuthHandler.granted: mistake at scopes":                  "what an agent that runs the service may do, which a person alone ticks",
	"OAuthHandler.proved: mistake at password":                 "the password of whoever lets such an agent in, which a person alone types",
	"AdminHandler.SaveFreebie: mistake at file":                "a file that is gone meanwhile",
	"addressIs: mistake at email_to":                           "of a page that was open while the address changed; an agent has no page",
	"addressType: asks sender.OneAddress":                      "refuses nothing: which kind of field the page shows",
	"fieldMistakes: mistake at ?":                              "the words of fields.Check, which the store asks for everybody",
	"fieldMistakes: mistake at rows":                           "as the one before",
	"fieldMistakes: mistake at trap":                           "as the one before",
	"freebieDoer.Do: asks sender.OneAddress":                   "a visitor's address, as an email goes out",
	"SubmitHandler.accept: asks Judge":                         "what a visitor sends, by the fields of the form",
	"AuthHandler.loginNext: asks urlsafe.RelativePath":         "where a sign-in leads",
	"AdminHandler.twentyAddress: asks Judge":                   "connecting Twenty, with a key that a person alone types",
	"AdminHandler.ConnectTwenty: mistake at ?":                 "as the one before",
	"AdminHandler.ConnectTwenty: mistake at address":           "as the one before",
	"AdminHandler.ConnectTwenty: mistake at key":               "as the one before",
	"accessChoice.validate: mistake at forms":                  "a token",
	"accessChoice.validate: mistake at scopes":                 "a token",
	"TokensHandler.Create: mistake at name":                    "a token",
	"nameTaken: mistake at username":                           "a user",
	"UsersHandler.CreateUser: mistake at confirm_password":     "a user",
	"UsersHandler.CreateUser: mistake at password":             "a user",
	"UsersHandler.CreateUser: mistake at username":             "a user",
	"UsersHandler.UpdatePassword: mistake at confirm_password": "a user",
	"UsersHandler.UpdatePassword: mistake at current_password": "a user",
	"UsersHandler.UpdatePassword: mistake at new_password":     "a user",
	"checkWaitlist: asks urlsafe.ConfiguredRedirect":           "a waitlist, which is no form",
	"checkWaitlist: mistake at name":                           "a waitlist",
	"checkWaitlist: mistake at redirect":                       "a waitlist",
	"WaitlistHandler.CreateBroadcast: mistake at body":         "an email to a waitlist",
	"WaitlistHandler.CreateBroadcast: mistake at postal":       "an email to a waitlist",
	"WaitlistHandler.CreateBroadcast: mistake at subject":      "an email to a waitlist",
}

// judgesOfWhatIsTyped are the functions, by their package, that say whether an address may be used.
var judgesOfWhatIsTyped = map[string][]string{
	"internal/urlsafe": {"ConfiguredRedirect", "HTTPScheme", "SameOrigin", "RelativePath"},
	"internal/freebie": {"Link"},
	"internal/sender":  {"OneAddress", "ReadAddress"},
}

// refusesAt are the places in a file that make a mistake, "wrong: mistake at link", or ask a judge,
// "checkAfter: asks urlsafe.HTTPScheme".
func refusesAt(f *ast.File) (out []string) {
	in := func(name string, n ast.Node) {
		note := func(what string) { out = append(out, name+": "+what) }
		ast.Inspect(n, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CompositeLit:
				if isMistake(n.Type) && len(n.Elts) > 0 {
					note("mistake at " + fieldOf(n))
				}
				if list, ok := n.Type.(*ast.ArrayType); namedLike(n.Type, "mistakes", "Mistakes") || ok && isMistake(list.Elt) {
					for _, one := range n.Elts {
						if one, ok := one.(*ast.CompositeLit); ok && one.Type == nil {
							note("mistake at " + fieldOf(one))
						}
					}
				}
			case *ast.CallExpr:
				of, ok := n.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if of.Sel.Name == "Judge" {
					note("asks Judge")
				}
				for from, names := range judgesOfWhatIsTyped {
					pkg, ok := of.X.(*ast.Ident)
					if ok && slices.Contains(names, of.Sel.Name) && astcheck.ImportedAs(f, "github.com/barancezayirli/formward/"+from)[pkg.Name] {
						note("asks " + path.Base(from) + "." + of.Sel.Name)
					}
				}
			}
			return true
		})
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			in(astcheck.FuncName(d), d)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				if v, ok := spec.(*ast.ValueSpec); ok {
					in(v.Names[0].Name, v)
				}
			}
		}
	}
	return out
}

func isMistake(typ ast.Expr) bool { return namedLike(typ, "mistake", "Mistake") }

// namedLike says that a type has one of these names, of this package or of another.
func namedLike(typ ast.Expr, names ...string) bool {
	switch typ := typ.(type) {
	case *ast.Ident:
		return slices.Contains(names, typ.Name)
	case *ast.SelectorExpr:
		return slices.Contains(names, typ.Sel.Name)
	}
	return false
}

// fieldOf is the field that a mistake is at, "?" where it is not written out.
func fieldOf(one *ast.CompositeLit) string {
	at := one.Elts[0]
	for _, e := range one.Elts {
		if kv, ok := e.(*ast.KeyValueExpr); ok {
			if key, ok := kv.Key.(*ast.Ident); ok && key.Name == "Field" {
				at = kv.Value
			}
		}
	}
	if text, ok := at.(*ast.BasicLit); ok {
		if field, err := strconv.Unquote(text.Value); err == nil {
			return field
		}
	}
	return "?"
}

// TestNoToolForAFormJudgesByItself: an agent is refused by internal/setup, by the store and by nothing that stands
// beside its tools.
func TestNoToolForAFormJudgesByItself(t *testing.T) { // TAG-R5, TAG-R13
	t.Parallel()
	files := 0
	for name, f := range everyFile(t) {
		if path.Dir(name) != "internal/mcpserver" {
			continue
		}
		files++
		for _, place := range refusesAt(f) {
			t.Errorf("TAG-R5 %s, %s: a rule that a tool has alone. Have it in internal/setup, which the pages ask too", name, place)
		}
	}
	if files < 5 {
		t.Errorf("TAG-R5 only %d files of the tools were read", files)
	}
}

// TestNoRuleForAFormIsAPagesAlone reads each place off the source of the pages.
func TestNoRuleForAFormIsAPagesAlone(t *testing.T) { // TAG-R5, TAG-R13
	t.Parallel()
	const here = `package handler
import "github.com/barancezayirli/formward/internal/urlsafe"
import other "github.com/barancezayirli/formward/internal/freebie"
`
	astcheck.Detector{
		Name:  "a place that refuses what was typed",
		Match: func(f *ast.File) bool { return len(refusesAt(f)) > 0 },
		Positive: map[string]string{
			"a mistake":                    here + `func save() { wrong = append(wrong, mistake{"name", "No."}) }`,
			"one with the names of it":     here + `func save() { return Mistake{Text: "No.", Field: "name"} }`,
			"one of the package":           here + `func save() { return setup.Mistake{Field: "name"} }`,
			"a list of them":               here + `func save() { data.mistakes = mistakes{{"target", wrong}} }`,
			"a list by its type":           here + `func save() { return []mistake{{"target", wrong}} }`,
			"one that is always the same":  here + `var no = mistake{"name", "No."}`,
			"a judge of an address":        here + `func save() { if !urlsafe.HTTPScheme(typed) { return } }`,
			"one by another name":          here + `func save() { ok := other.Link(typed) }`,
			"the guard of the service":     here + `func (h *H) save() { err := h.Judge(typed, true) }`,
			"a judge inside of a function": here + `func save() { later(func() { h.Judge(typed, true) }) }`,
		},
		Negative: map[string]string{
			"what the rules say":         here + `func save() { f, wrong := h.rules().Form(typed); h.show(f, wrong) }`,
			"no mistake":                 here + `func save() { var wrong mistakes; return mistake{} }`,
			"another list":               here + `func save() { return []option{{"name", "Name"}} }`,
			"another thing of that name": here + `func save() { return page.Link(typed) }`,
			"a type":                     here + `type mistake struct{ Field, Text string }`,
			"whether there is a guard":   here + `func save() { if h.Judge != nil { return } }`,
		},
	}.Verify(t)
	found, known := 0, map[string]bool{}
	for name, f := range everyFile(t) {
		if path.Dir(name) != "internal/handler" {
			continue
		}
		for _, place := range refusesAt(f) {
			found++
			if ofThePagesAlone[place] != "" {
				known[place] = true
				continue
			}
			t.Errorf("TAG-R5 %s, %s: a rule that a page has alone. Have it in internal/setup, where an agent is held to it too", name, place)
		}
	}
	for place, why := range ofThePagesAlone {
		if !known[place] {
			t.Errorf("TAG-R5 there is no %q any more: take it off ofThePagesAlone (%s)", place, why)
		}
	}
	if len(known) < 10 {
		t.Errorf("%d of %d places are known, so this looks for the wrong thing", len(known), found)
	}
}
