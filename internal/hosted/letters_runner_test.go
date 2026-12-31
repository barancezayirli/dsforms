package hosted

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/pay"
)

// The emails to whoever runs the service: in what order they say it, and a sum that is below zero
// (T31 of phase 3).

// toTheRunner is what each of them has under its first words: what leads in to the list, the list,
// and what is to be done or known after it. The names are those of the functions that make them, and
// what stands after a comma is a kind of the same one.
func toTheRunner() map[string]struct {
	email            email
	lead, list, then string
} {
	first := time.Date(2027, 4, 1, 10, 0, 0, 0, time.UTC)
	usd := func(cents int64) pay.Money { return pay.Money{Amount: cents, Currency: "usd"} }
	wrong := pay.Mistake{Name: "Zz", Setting: "forms", Value: "many", Why: "is no number"}
	const one = "The organization:"
	return map[string]struct {
		email            email
		lead, list, then string
	}{
		"differingEmail":                    {differingEmail([]string{"zz-acme: paid Big, has Small"}, 0), "Each line has the number of the organization and what differs:", "zz-acme: paid Big, has Small", "Look at each subscription and its invoices in Stripe."},
		"differingEmail, with more of them": {differingEmail([]string{"zz-acme: paid Big, has Small"}, 3), "Each line has the number of the organization and what differs:", "zz-acme: paid Big, has Small", "Look at each subscription and its invoices in Stripe. There are 3 more, for a later night."},
		"newerStaysEmail":                   {newerStaysEmail("zz-acme"), one, "zz-acme", "Look at the subscription and the customer's balance at Stripe."},
		"linesStayEmail":                    {linesStayEmail("zz-acme", usd(1901)), one, "zz-acme", "Delete them at Stripe by hand."},
		"owedEmail":                         {owedEmail("zz-acme"), one, "zz-acme", "It is tried again until it is noted or the owner chooses something else."},
		"stillNotedEmail":                   {stillNotedEmail("zz-acme"), one, "zz-acme", "It is tried again up to the 1st."},
		"deniedEmail":                       {deniedEmail("zz-acme"), one, "zz-acme", ""},
		"byHandEmail, sold":                 {byHandEmail("zz-acme", true), one, "zz-acme", "End it in Stripe."},
		"byHandEmail, unsold":               {byHandEmail("zz-acme", false), one, "zz-acme", "End it in Stripe, or give its product the settings."},
		"refusedEmail":                      {refusedEmail("Acme", "zz-acme", "zz-what.", []string{"in_zz1", "in_zz2"}), one, "Acme zz-acme in_zz1 in_zz2", "Do it by hand at Stripe."},
		"givenEmail":                        {givenEmail("zz-acme", "sub_zz"), "The organization that had it, and its id at Stripe:", "zz-acme sub_zz", ""},
		"lateRunnerEmail":                   {lateRunnerEmail("zz-acme", "Acme", "Small", first, usd(3300)), "The organization, what was wanted, and what was charged:", "zz-acme Acme Small from April 1 $33.00", ""},
		"lostRunnerEmail":                   {lostRunnerEmail("zz-acme", "Acme", first, ""), "The organization, and the day:", "zz-acme Acme April 1", ""},
		"goneRunnerEmail":                   {goneRunnerEmail("zz-acme", "Acme", "Email", first), "The organization, the extra, and the day:", "zz-acme Acme Email April 1", ""},
		"secondEmail":                       {secondEmail("zz-acme", usd(1100)), "The organization, and what was given back:", "zz-acme 11.00 USD", "Nothing has to be done."},
		"secondEmail, nothing":              {secondEmail("zz-acme", usd(0)), "The organization, and what was given back:", "zz-acme nothing was paid twice", "Nothing has to be done."},
		"leftEmail": {leftEmail([]string{"zz-acme", "zz-box"}), "The organizations are these:", "zz-acme zz-box",
			"Start it on the right data folder. A subscription that has no organization any more can be cancelled in Stripe."},
		"mistakesEmail": {mistakesEmail([]pay.Mistake{wrong}), "What is sold stays as it was until this is mended there.", wrong.String(), `"formward plan check" says at once whether it is right.`},
		// These have no list.
		"nobodyEmail":      {nobodyEmail("sub_zz", pay.Money{}), "", "", "Its id at Stripe: sub_zz"},
		"otherEmail":       {otherEmail(pay.Subscription{ID: "sub_zz", Organization: "zz-box"}), "", "", "Its id at Stripe: sub_zz, for the organization zz-box"},
		"refusedPageEmail": {refusedPageEmail([]string{"prod_zz"}), "", "", "The products are these: prod_zz"},
		"goneEmail":        {goneEmail(), "", "", "What organizations have stays as it is until Stripe knows them again, or their subscriptions are ended there."},
		"heldEmail":        {heldEmail(), "", "", "See that Stripe can be reached and that STRIPE_KEY is right. The log says what is wrong."},
	}
}

// toSomebodyElse are the functions that make an email to an owner, or to whoever has an account or
// an invite.
var toSomebodyElse = []string{"verifyEmail", "accountAlready", "newPassword", "newAddress", "inviteLetter", "noticeLetter", "exportReady",
	"addressChanged", "nearEmail", "nearEmailsEmail", "allEmailsUsedEmail", "overEmail", "failedEmail", "tellMissed", "announcementEmail", "mailTerms", "deedLetter", "agentLetter", "deletedLetter"}

// TestAnEmailToWhoeverRunsTheServiceLeadsInToItsList: what leads in to it stands right before it, and
// what is to be done after it, in its page and in its plain text.
func TestAnEmailToWhoeverRunsTheServiceLeadsInToItsList(t *testing.T) { // T31 W1, PAY-AC3, PAY-AC32
	t.Parallel()
	for name, one := range toTheRunner() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			text, page, err := letter.Render(one.email.Letter)
			if err != nil {
				t.Fatal(err)
			}
			_, body, _ := strings.Cut(page, "<body")
			want := readable(strings.Join([]string{one.lead, one.list, one.then, one.email.Foot}, " "))
			for where, said := range map[string]string{"plain text": readable(text), "page": readable("<body" + body)} {
				if !strings.HasSuffix(said, " "+want) {
					t.Errorf("W1 its %s does not end with %q: %s", where, want, said)
				}
				if one.lead != "" && strings.Count(said, one.lead) != 1 {
					t.Errorf("W1 its %s says %q %d times, want once", where, one.lead, strings.Count(said, one.lead))
				}
			}
		})
	}
}

// TestEveryEmailToWhoeverRunsTheServiceHasItsRow: whatever makes an email in this package is in the
// table above, or among those to somebody else. What only helps to make them is neither.
func TestEveryEmailToWhoeverRunsTheServiceHasItsRow(t *testing.T) { // T31 W1
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	calls, gives := map[string][]string{}, map[string]bool{}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		read, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range read.Decls {
			f, is := decl.(*ast.FuncDecl)
			if !is || f.Body == nil {
				continue
			}
			// One that says of an email whether it is still to go out hands on what another made.
			if f.Type.Results != nil && len(f.Type.Results.List) == 1 {
				if of, is := f.Type.Results.List[0].Type.(*ast.Ident); is && of.Name == "email" {
					gives[f.Name.Name] = true
				}
			}
			ast.Inspect(f.Body, func(n ast.Node) bool {
				if call, is := n.(*ast.CallExpr); is {
					// A variable of the function itself can have the name of one that makes an email.
					if to, is := call.Fun.(*ast.Ident); is && (to.Obj == nil || to.Obj.Kind == ast.Fun) {
						calls[f.Name.Name] = append(calls[f.Name.Name], to.Name)
					}
				}
				return true
			})
		}
	}
	helps := map[string]bool{}
	for name := range gives {
		for _, to := range calls[name] {
			if gives[to] {
				helps[to] = true
			}
		}
	}
	if !helps["written"] || len(gives) < 25 {
		t.Fatalf("only %v make an email, by %v: this test looks past them", slices.Sorted(maps.Keys(gives)), helps)
	}
	rows := map[string]bool{}
	for name := range toTheRunner() {
		name, _, _ = strings.Cut(name, ",")
		rows[name] = true
	}
	for name := range calls {
		makes := gives[name] || slices.ContainsFunc(calls[name], func(to string) bool { return helps[to] })
		if makes && !helps[name] && rows[name] == slices.Contains(toSomebodyElse, name) {
			t.Errorf("W1 %s makes an email. Give it a row in toTheRunner, or a place in toSomebodyElse where it is for somebody else, and not both", name)
		}
	}
}

// TestLinesThatWaitSayWhatTheyDoToTheNextInvoice: where they come to less than nothing they lower it.
func TestLinesThatWaitSayWhatTheyDoToTheNextInvoice(t *testing.T) { // T31 W2, PAY-R8, design E28
	t.Parallel()
	for cents, want := range map[int64]string{
		-1901: "the next invoice is lower by 19.01 USD",
		-1:    "the next invoice is lower by 0.01 USD",
		0:     "the next invoice charges 0.00 USD",
		1901:  "the next invoice charges 19.01 USD",
	} {
		text, _, err := letter.Render(linesStayEmail("zz-acme", pay.Money{Amount: cents, Currency: "usd"}).Letter)
		if err != nil {
			t.Fatal(err)
		}
		said := readable(text)
		if !strings.Contains(said, want) || regexp.MustCompile(`-\d`).MatchString(said) || strings.Contains(said, "charges") == strings.Contains(said, "lower") {
			t.Errorf("W2 of lines that come to %d cents it says %q, want %q in it", cents, said, want)
		}
	}
}
