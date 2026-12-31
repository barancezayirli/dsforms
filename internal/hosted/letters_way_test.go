package hosted

import (
	"fmt"
	"go/ast"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
)

// Every email that the service writes, with a name in it that is written from right to left: our sentence round it still reads
// from left to right, and the name its own way. How a line is judged is in internal/postbox/direction.go. Those of an install
// and of a waitlist are in internal/mail, internal/handler and internal/letter.

// theirName ends in signs that have no direction, so that it is seen where nothing sets it apart.
const theirName = "מאפייה 24!"

// theirWords is what somebody wrote, and stands by itself.
const theirWords = "כל טוב"

// aLetter makes an email with this name wherever somebody typed one.
type aLetter func(name string) email

var (
	itsAccounts = &Accounts{Options: Options{BaseURL: "https://forms.example", Contact: "hello@forms.example"}}
	letterDay   = time.Date(2027, time.March, 14, 9, 0, 0, 0, time.UTC)
	aSum        = pay.Money{Amount: 1200, Currency: "xts"}
	aRoom       = plan.Room{Used: 8, Of: 10}
)

const (
	itsID   = "zz-0c8d4a52"
	aButton = "https://forms.example/zz"
)

// itsLetters are the emails by the function that writes them.
var itsLetters = map[string][]aLetter{
	"Accounts.agentLetter": {func(n string) email {
		return itsAccounts.agentLetter(n, []string{"Read the numbers", "Suspend an organization"})
	}},
	"inviteLetter": {
		func(n string) email { return inviteLetter("ada@people.example", n, service.Member, aButton) },
		func(n string) email { return inviteLetter(n, n, service.Admin, aButton) }, // who was called so before names were addresses
	},
	"Accounts.noticeLetter": {func(n string) email { return itsAccounts.noticeLetter(n, "new@people.example", "zz") }},
	"Accounts.exportReady":  {func(n string) email { return itsAccounts.exportReady(n, "zz", 2048, letterDay) }},
	"Accounts.deedLetter": {
		func(n string) email { return itsAccounts.deedLetter(service.DidSuspend, itsID, n, theirWords) },
		func(n string) email { return itsAccounts.deedLetter(service.DidSuspend, itsID, n, "It sent spam.") },
		func(n string) email { return itsAccounts.deedLetter(service.DidRestore, itsID, n, "") },
	},
	"Accounts.deletedLetter": {
		func(n string) email { return itsAccounts.deletedLetter(n, theirWords, letterDay) },
		func(string) email { return itsAccounts.deletedLetter("", theirWords, letterDay) },
	},
	"nearEmail":          {func(n string) email { return nearEmail(n, aRoom, "See your plan", aButton) }},
	"nearEmailsEmail":    {func(n string) email { return nearEmailsEmail(n, aRoom, "See your plan", aButton) }},
	"allEmailsUsedEmail": {func(n string) email { return allEmailsUsedEmail(n, 10, letterDay, "See your plan", aButton) }},
	"overEmail": {
		func(n string) email {
			return overEmail(n, 10, "", handler.Waited{Messages: 1, First: letterDay}, "See your plan", aButton)
		},
		func(n string) email {
			return overEmail(n, 0, "", handler.Waited{SignUps: 2, First: letterDay}, "See your plan", aButton)
		},
	},
	"failedEmail": {
		func(n string) email { return failedEmail(n, failure{ends: letterDay, first: n}, aButton) },
		func(n string) email {
			return failedEmail(n, failure{disputed: true, paid: letterDay, ends: letterDay, first: n}, aButton)
		},
		func(n string) email {
			return failedEmail(n, failure{confirm: true, ends: letterDay, lapses: lapses{back: n, stays: n}}, aButton)
		},
		func(n string) email {
			return failedEmail(n, failure{noCard: true, ends: letterDay, lapses: lapses{stays: n, stops: []string{n, n}}}, aButton)
		},
	},
	"refusedEmail": {func(n string) email {
		return refusedEmail(n, itsID, "It could not be ended.", []string{"The invoice in_zz"})
	}},
	"goneRunnerEmail": {func(n string) email { return goneRunnerEmail(itsID, n, n, letterDay) }},
	"lateRunnerEmail": {func(n string) email { return lateRunnerEmail(itsID, n, n, letterDay, aSum) }},
	"lostRunnerEmail": {func(n string) email { return lostRunnerEmail(itsID, n, letterDay, " The plan has ended.") }},
	"leftEmail":       {func(n string) email { return leftEmail([]string{itsID, n}) }}, // what somebody typed at Stripe
	"otherEmail":      {func(n string) email { return otherEmail(pay.Subscription{ID: "sub_zz", Organization: n}) }},
	"mistakesEmail": {func(n string) email {
		return mistakesEmail([]pay.Mistake{{Product: "prod_zz", Name: n, Setting: "forms", Value: n, Why: "a whole number is needed"}, {Name: n, Why: "it has no price"}})
	}},
	"Background.announcementEmail": {
		func(n string) email {
			return announces(service.Announcement{Kind: service.NewHelper, Text: theirWords})
		},
		func(n string) email {
			return announces(service.Announcement{Kind: service.NewText, Subject: n, Text: theirWords})
		},
	},
}

func announces(n service.Announcement) email {
	n.Written = letterDay
	return (&Background{o: BackgroundOptions{Accounts: itsAccounts}}).announcementEmail(n)
}

// ofNoName are the other functions that write one, each with why nothing in it was typed by anybody.
var ofNoName = map[string]string{
	"Accounts.verifyEmail": "the texts and a link", "Accounts.accountAlready": "an email address", "Accounts.newPassword": "an email address",
	"Accounts.newAddress": "an email address", "Accounts.addressChanged": "two email addresses", "Accounts.mailTerms": "the texts",
	"heldEmail": "our words alone", "goneEmail": "our words alone", "nobodyEmail": "an id of Stripe", "refusedPageEmail": "ids of Stripe",
	"byHandEmail": "our id", "givenEmail": "our id and one of Stripe", "newerStaysEmail": "our id", "linesStayEmail": "our id and a sum",
	"secondEmail": "our id and a sum", "owedEmail": "our id", "stillNotedEmail": "our id", "deniedEmail": "our id",
	"differingEmail": "our ids, and words of ours about sums",
	// It is written in the middle of what it tells: TestTheEmailsOfAChangeThatCameTooLateRunRight has it.
	"Background.tellMissed": "a name, which another test asks for",
}

// writers are the functions of this package that write an email.
func writers(files map[string]*ast.File) (all []string) {
	for _, f := range files {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Name.Name == "written" || fn.Name.Name == "listed" {
				continue
			}
			writes := false
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.CallExpr:
					called, ok := n.Fun.(*ast.Ident)
					// "written" can be a variable too, which nobody gives six things.
					writes = writes || ok && (called.Name == "written" && len(n.Args) == 6 || called.Name == "listed" && len(n.Args) == 5)
				case *ast.CompositeLit:
					made, ok := n.Type.(*ast.Ident)
					of, from := n.Type.(*ast.SelectorExpr)
					writes = writes || len(n.Elts) > 0 && (ok && made.Name == "email" || from && of.Sel.Name == "Letter")
				}
				return true
			})
			if writes {
				all = append(all, astcheck.FuncName(fn))
			}
		}
	}
	slices.Sort(all)
	return all
}

// TestEveryEmailOfTheServiceReadsFromLeftToRight, as it comes over the wire. With an English name none has a sign or a mark for
// the direction that it didn't have.
func TestEveryEmailOfTheServiceReadsFromLeftToRight(t *testing.T) { // ORG-AC32, T10-S1
	t.Parallel()
	found := writers(func() map[string]*ast.File { _, files := astcheck.Package(t, "."); return files }())
	for _, name := range found {
		if (len(itsLetters[name]) > 0) == (ofNoName[name] != "") {
			t.Errorf("ORG-AC32 %s writes an email: put it into itsLetters with a name in it, or into ofNoName with why there is none, and not into both", name)
		}
	}
	for name := range itsLetters {
		if !slices.Contains(found, name) {
			t.Errorf("%s writes no email any more: take it off itsLetters", name)
		}
	}
	for name := range ofNoName {
		if !slices.Contains(found, name) {
			t.Errorf("%s writes no email any more: take it off ofNoName", name)
		}
	}
	for name, all := range itsLetters {
		for n, makes := range all {
			t.Run(fmt.Sprint(name, " ", n), func(t *testing.T) {
				t.Parallel()
				box := postbox.Open(t)
				a := &Accounts{Options: itsAccounts.Options}
				a.Mailer = &mail.Mailer{Host: box.Host, Port: box.Port, From: "Formward <hello@forms.example>", BaseURL: a.BaseURL}
				for _, name := range []string{theirName, "Boxworks"} {
					if err := a.mail("ada@people.example", makes(name)); err != nil {
						t.Fatal(err)
					}
				}
				both := box.Got()
				turned, plain := both[0].Open(t), both[1].Open(t)
				if !strings.Contains(turned.Subject+turned.Text, "מאפייה") && !strings.Contains(turned.Text, theirWords) {
					t.Fatalf("nothing in it was typed by anybody, so this tests nothing: %s", turned.Text)
				}
				turned.RunsRight(t, "ORG-AC32")
				if strings.ContainsAny(plain.Subject+plain.Text+plain.HTML, "\u200e\u200f") || strings.Contains(plain.HTML, `dir="ltr"`) {
					t.Errorf("ORG-AC32 with an English name the email is another one than before: %q\n%s\n%s", plain.Subject, plain.Text, plain.HTML)
				}
			})
		}
	}
}

// TestWhatSomebodyWroteInAnEmailOfTheServiceRunsItsOwnWay: a reason and an announcement stand by themselves.
func TestWhatSomebodyWroteInAnEmailOfTheServiceRunsItsOwnWay(t *testing.T) { // T10-S1
	t.Parallel()
	for what, one := range map[string]struct {
		email
		typed []string
	}{
		"a suspension":    {itsAccounts.deedLetter(service.DidSuspend, itsID, "Boxworks", theirWords), []string{theirWords}},
		"a deletion":      {itsAccounts.deletedLetter(theirName, theirWords, letterDay), []string{theirWords}},
		"an announcement": {announces(service.Announcement{Kind: service.NewText, Subject: theirName, Text: theirWords}), []string{theirName, theirWords}},
	} {
		text, html := renderOf(t, one.email)
		page, err := postbox.Parse(html)
		if err != nil {
			t.Fatal(err)
		}
		postbox.Email{Text: text, HTML: html, Page: page}.RunsRight(t, "T10-S1 "+what+":", one.typed...)
	}
}

func renderOf(t *testing.T, e email) (text, html string) {
	t.Helper()
	text, html, err := letter.Render(e.Letter)
	if err != nil {
		t.Fatal(err)
	}
	return text, html
}

// TestWhatWasTypedInStripeStaysOnItsLine in the email about what is wrong there: whatever part of it breaks a line or turns it.
func TestWhatWasTypedInStripeStaysOnItsLine(t *testing.T) { // PAY-AC3, F3
	t.Parallel()
	const odd = "zz\r\nfake: line\u2028a\u202eb\u200fc\u2066d"
	for field, wrong := range map[string]pay.Mistake{
		"the name of an unknown setting":  {Name: "Small", Setting: odd, Why: "there is no such setting"},
		"its name, of a nameless product": {Product: "prod_zz", Setting: odd, Value: "3", Why: "there is no such setting"},
		"a value":                         {Name: "Small", Setting: "forms", Value: odd, Why: "a whole number is needed"},
		"the name of a plan":              {Name: odd, Why: "it has no price"},
	} {
		text, html := renderOf(t, mistakesEmail([]pay.Mistake{wrong, {Name: "Big", Why: "it has no price"}}))
		_, list, _ := strings.Cut(text, "was until this is mended there.")
		list, _, _ = strings.Cut(strings.TrimSpace(list), "\n\n")
		if lines := strings.Split(list, "\n"); len(lines) != 2 || !strings.Contains(lines[0], "fake") || !strings.Contains(lines[0], wrong.Why) {
			t.Errorf("PAY-AC3 with a line break in %s the two mistakes stand on %d lines: %q", field, len(lines), list)
		}
		if turns.MatchString(text+html) || strings.ContainsAny(text, "\u2028\u2029\r") {
			t.Errorf("PAY-AC3 a sign that turns the line, typed in %s, is in the email: %+q", field, list)
		}
	}
}
