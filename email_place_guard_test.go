package main

import (
	"fmt"
	"go/ast"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// Only so many emails are counted at once (ORG-AC30), and one that finds no place is held back. It
// goes out later only where it is noted that it is owed: whoever looks once there is a place finds
// it by that. So everybody who sends an email is here, with what becomes of one that is held back.

// heldBack is what one who sends does with an email that found no place.
type heldBack int

const (
	notedHere    heldBack = iota // it is noted as owed right here: the function names ErrHeldBack, or Answered does it
	saidAtOnce                   // it is a test, and whoever pressed it reads that it did not go: the function names ErrHeldBack
	toTheCaller                  // the error goes to whoever called, who is in the table too
	staysInQueue                 // the email to a waitlist stays in its queue, and the main database has a note of that
	notCounted                   // it is not counted by the month, so it is never held back, and nothing is noted
)

// whoSends is each function of the program that hands an email on, by its file.
var whoSends = map[string]heldBack{
	"internal/handler/owed.go Do":                          notedHere, // a message, by its run
	"internal/handler/form_step_waitlist.go handOver":      notedHere, // a sign-up of a step, by its run (T37)
	"internal/handler/waitlist_submit.go sendConfirmation": notedHere, // a sign-up
	"internal/handler/confirm_owed.go Send":                notedHere, // a look, a night and the rounds of an install: a sign-up
	"internal/handler/form_step_edit.go tryMail":           saidAtOnce,
	"internal/handler/owed.go Confirm":                     toTheCaller,
	"internal/handler/owed.go footed":                      toTheCaller, // it gives the email its foot and hands it on
	"internal/handler/owed.go SendLetter":                  toTheCaller, // an install's count of the day, in front of its mail server
	"internal/handler/admin_branding.go SendLetter":        toTheCaller, // it has our name stand in the email, or not, and hands it on
	"internal/hosted/plan_mail.go SendNotification":        toTheCaller,
	"internal/hosted/plan_mail.go SendLetter":              toTheCaller,
	"internal/hosted/plan_mail.go count":                   toTheCaller,
	"internal/hosted/background.go StartSender":            staysInQueue,
	"internal/broadcaster/broadcaster.go sendGuarded":      staysInQueue,
	"internal/hosted/letters.go mail":                      notCounted, // of the service itself, also the link that asks an address for its yes
	"internal/handler/digest.go Run":                       notCounted, // of an install
}

// sendsIn are the functions of a file that hand an email on, or ask for a place for one, and
// whether each says what becomes of one that is held back.
func sendsIn(f *ast.File) map[string]bool {
	of := map[string]bool{}
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		sends, says := false, false
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				sends = sends || slices.Contains([]string{"SendNotification", "SendNotificationOutside", "SendLetter", "oneEmail"}, n.Sel.Name)
			case *ast.Ident:
				says = says || n.Name == "ErrHeldBack" || n.Name == "Answered"
			case *ast.CallExpr:
				switch called := n.Fun.(type) {
				case *ast.Ident: // handler.Confirm, in its own package
					sends = sends || called.Name == "Confirm"
				case *ast.SelectorExpr: // that from another one, and the send of a way that a message is told by
					x, _ := called.X.(*ast.Ident)
					sends = sends || called.Sel.Name == "Confirm" && x != nil && x.Name == "handler" ||
						called.Sel.Name == "send" && len(n.Args) == 2 && x != nil && x.Name == "w" ||
						called.Sel.Name == "count" && x != nil && x.Name == "p"
				}
			}
			return true
		})
		if sends {
			of[fn.Name.Name] = says
		}
	}
	return of
}

// TestWhoeverSendsAnEmailSaysWhatBecomesOfOneThatIsHeldBack: one that is noted nowhere would never
// be looked for again. That whoever looks comes after the note, and looks at all, is tested in
// internal/hosted, mail_waits_test.go.
func TestWhoeverSendsAnEmailSaysWhatBecomesOfOneThatIsHeldBack(t *testing.T) { // PAY-AC18, ORG-AC20, ORG-AC30, T31
	t.Parallel()
	for what, tc := range map[string]struct {
		body string
		want string
	}{
		"a call":                 {"m.SendLetter(to, subject, l)", "map[f:false]"},
		"a value":                {"send := n.SendNotification; _ = send", "map[f:false]"},
		"a way":                  {"w.send(form, sub)", "map[f:false]"},
		"a sign-up":              {"handler.Confirm(m, wl, a, b, 1)", "map[f:false]"},
		"a place":                {"p.count(3)", "map[f:false]"},
		"one that says so":       {"if errors.Is(Confirm(m), ErrHeldBack) { owe() }", "map[f:true]"},
		"one that has it done":   {"Answered(work, kind, count, p.SendLetter(a, b, c))", "map[f:true]"},
		"a page":                 {"h.send(w, file, base, 200, data)", "map[]"},
		"another's confirmation": {"page.Confirm(w)", "map[]"},
	} {
		if got := fmt.Sprint(sendsIn(astcheck.File(t, inside(tc.body)))); got != tc.want {
			t.Errorf("of %s it finds %s, want %s", what, got, tc.want)
		}
	}
	found := map[string]bool{}
	for path, f := range everyFile(t) {
		if strings.HasPrefix(path, "internal/mail/") {
			continue // the mail server's side
		}
		for name, says := range sendsIn(f) {
			who := path + " " + name
			found[who] = true
			does, known := whoSends[who]
			switch {
			case !known:
				t.Errorf("PAY-AC18 %s sends an email, and this test doesn't say what becomes of one that finds no place", who)
			case does == notedHere && !says:
				t.Errorf("PAY-AC18 %s notes nothing of an email that is held back: nobody would look for it again", who)
			case does == saidAtOnce && !says:
				t.Errorf("PAY-AC18 %s does not say that an email is held back", who)
			}
		}
	}
	for who := range whoSends {
		if !found[who] {
			t.Errorf("%s sends no email any more, and is still in this test", who)
		}
	}
}
