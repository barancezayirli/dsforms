package main

import (
	"fmt"
	"go/ast"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// Every place that makes an email to a waitlist is here (T72 of phase 6), so that one that is added later, such as a tool of
// an agent or an email that is only a test, can't leave out the postal address without anybody deciding it.

// makesNews is each function of the program that has an email to a waitlist made or written down, by its file, and what it
// has to name to do its part: "" is that it needs no address, with why beside it.
var makesNews = map[string]string{
	"internal/handler/waitlist_broadcast.go CreateBroadcast": "ErrNoPostal", // the page, which says at the field that none is kept
	"internal/hosted/background.go BroadcastToWaitlist":      "NeedsPostal", // each way to a waitlist of the service goes through here
	"internal/store/broadcasts.go BroadcastToWaitlist":       "NeedsPostal", // the one that writes it down, and refuses it
	"internal/store/broadcasts.go insertBroadcast":           "",            // a part of that
	"internal/store/broadcasts.go insertDeliveries":          "",
	"internal/broadcaster/broadcaster.go sendOne":            "Postal", // each email as it goes out, the first time or again
	"internal/handler/owed.go Confirm":                       "",       // the confirmation of a sign-up needs none
}

// newsIn are the functions of a file that make an email to a waitlist, and whether each names a word.
func newsIn(f *ast.File, word func(fn string) string) map[string]bool {
	of := map[string]bool{}
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		makes, names := false, false
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.Ident:
				makes = makes || n.Name == "BroadcastToWaitlist" || n.Name == "insertBroadcast" || n.Name == "ForWaitlist"
				names = names || n.Name == word(fn.Name.Name)
			case *ast.BasicLit:
				says := strings.Join(strings.Fields(strings.ToLower(n.Value)), " ")
				makes = makes || strings.Contains(says, "into broadcasts") || strings.Contains(says, "into deliveries")
			}
			return true
		})
		if makes {
			of[fn.Name.Name] = names
		}
	}
	return of
}

func TestEveryPlaceThatWritesToAWaitlistKnowsOfTheAddress(t *testing.T) { // LCH-R17, LCH-AC16, E21
	t.Parallel()
	for what, tc := range map[string]struct{ body, want string }{
		"a call":                   {"s.store.BroadcastToWaitlist(b, nil)", "map[f:false]"},
		"a value":                  {"write := s.store.BroadcastToWaitlist; _ = write", "map[f:false]"},
		"one that knows of it":     {"_, err := s.BroadcastToWaitlist(b, nil); if errors.Is(err, store.ErrNoPostal) { say() }", "map[f:true]"},
		"a letter":                 {"_, l := letter.ForWaitlist(a, b, c, p); send(l)", "map[f:false]"},
		"a statement in two lines": {"tx.Exec(`INSERT OR IGNORE\n\t\tINTO broadcasts (id) VALUES (?)`, id)", "map[f:false]"},
		"its people":               {"tx.Exec(`INSERT INTO deliveries (id) VALUES (?)`, id)", "map[f:false]"},
		"a reading":                {"db.Query(`SELECT id FROM broadcasts`)", "map[]"},
		"a page":                   {"h.BroadcastPage(w, r)", "map[]"},
	} {
		if got := fmt.Sprint(newsIn(astcheck.File(t, inside(tc.body)), func(string) string { return "ErrNoPostal" })); got != tc.want {
			t.Errorf("of %s it finds %s, want %s", what, got, tc.want)
		}
	}
	const program = "github.com/barancezayirli/formward/internal/"
	astcheck.Declared(t, ".", program+"store.BroadcastToWaitlist", program+"store.insertBroadcast", program+"store.ErrNoPostal", program+"store.NeedsPostal",
		program+"store.Postal", program+"letter.ForWaitlist")
	found := map[string]bool{}
	for path, f := range everyFile(t) {
		for name, names := range newsIn(f, func(fn string) string { return makesNews[path+" "+fn] }) {
			who := path + " " + name
			found[who] = true
			word, known := makesNews[who]
			switch {
			case !known:
				t.Errorf("LCH-R17 %s makes an email to a waitlist, and this test doesn't say what it does about the postal address", who)
			case word != "" && !names:
				t.Errorf("LCH-R17 %s doesn't name %s, so it leaves the address out", who, word)
			}
		}
	}
	for who := range makesNews {
		if !found[who] {
			t.Errorf("%s makes no email to a waitlist any more: take it out of this list", who)
		}
	}
}
