package main

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/usage/usagetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The steps of an account (T69 of phase 6; LCH-R6, E15): each once, in the order in which they are taken, whichever way
// they are taken. Those of a plan are in hosted_usage_plans_test.go.

const (
	olive     = "olive@people.example"
	percy     = "percy@people.example"
	signedUp  = "signed_up"
	firstForm = "first_form"
	firstOne  = "first_message"
)

// signsUpAt fills in the page for a new account and gives the link of the email.
func (c *counting) signsUpAt(v *visitor, email string) (link string) {
	c.t.Helper()
	n := len(lettersTo(c.letters, email))
	v.signsUp(email, hers).saysAll(c.t, "LCH-R6", checkMail)
	return linkAt(c.t, c.site, mailTo(c.t, c.letters, email, n+1))
}

// comesIn is somebody who opens the website, signs up, confirms the address and names an organization. From then on the
// helpers of the counter, which are of Acme and Ada, are of these.
func (c *counting) comesIn(v *visitor, email string) *visitor {
	c.t.Helper()
	must(c.t, v.get("/pricing"), http.StatusOK)
	return c.goesIn(v, email, c.signsUpAt(v, email))
}

func (c *counting) goesIn(v *visitor, email, link string) *visitor {
	c.t.Helper()
	v.confirms(link, "Confirm", hers)
	made := v.namesOne("Of " + strings.Split(email, "@")[0])
	parts := strings.Split(made.path, "/")
	if len(parts) < 4 || !isIn(rootOf(parts[2]), made.path) {
		c.t.Fatalf("whoever named an organization is led to %q, want into it", made.path)
	}
	c.acme, c.ada = parts[2], access.User{ID: c.account(email), Username: email}
	v.root = rootOf(c.acme)
	return v
}

// makesForm makes a form on its page, and gives its id.
func (c *counting) makesForm(v *visitor, name string) string {
	c.t.Helper()
	id := madeID(makes(v, "form", name))
	if id == "" {
		c.t.Fatalf("the form %q was not made", name)
	}
	return id
}

// isWritten is the nth visitor of a form, whose message is accepted.
func (c *counting) isWritten(form string, n int) {
	c.t.Helper()
	thanked(c.t, "a visitor", writes(c.t, c, n, "/f/"+form, chrome, fmt.Sprintf("message=zz-tea-%d", n)))
}

// haveOneNumber fails unless all of them have the number want, or without one the same.
func haveOneNumber(t *testing.T, item string, all []usagetest.Came, want string) string {
	t.Helper()
	for _, one := range all {
		if want == "" {
			want = one.Number
		}
		if one.Number != want || want == "" {
			t.Errorf("%s %s has another number than the ones before it, %q", item, one, want)
		}
	}
	return want
}

func TestTheStepsOfASignUpAreToldOnceAndInTurn(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := thatCounts(t)
	v := c.someone()
	must(t, v.get("/pricing"), http.StatusOK)
	link := c.signsUpAt(v, olive)
	c.areTold("E15", "before the address is confirmed")
	c.goesIn(v, olive, link)
	v.get(link) // a link is opened twice, by a mail program too
	c.areTold("E15", "once they are in", signedUp)
	form := c.makesForm(v, "Quotes")
	c.areTold("E15", "with a form", signedUp, firstForm)
	c.isWritten(form, 1)
	c.areTold("E15", "with a message", signedUp, firstForm, firstOne)
	other := c.makesForm(v, "Tea")
	c.isWritten(form, 2)
	c.isWritten(other, 3)
	all := c.areTold("LCH-R6", "with more of them", signedUp, firstForm, firstOne)
	haveOneNumber(t, "E15", all, c.visits()[0].Number)
	c.mayAllBeSent()
}

// TestWhoeverConfirmsByAnotherLinkIsSignedUpOnce: whoever lost the first email chooses a new password, and that link confirms
// the address too.
func TestWhoeverConfirmsByAnotherLinkIsSignedUpOnce(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := thatCounts(t)
	v := c.someone()
	must(t, v.get("/"), http.StatusOK)
	first := c.signsUpAt(v, olive)
	n := len(lettersTo(c.letters, olive))
	c.someone().asksForReset(olive)
	c.someone().resets(linkAt(t, c.site, mailTo(t, c.letters, olive, n+1)), theirs)
	c.areTold("E15", "by the link for a new password", signedUp)
	c.someone().get(first)
	n = len(lettersTo(c.letters, olive))
	c.someone().asksForReset(olive)
	c.someone().resets(linkAt(t, c.site, mailTo(t, c.letters, olive, n+1)), hers)
	all := c.areTold("LCH-R6", "after another one", signedUp)
	haveOneNumber(t, "E15", all, c.visits()[0].Number)
}

func TestAnAgentsFormIsTheFirstOneToo(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	c.must(c.main.PutOnPlan(c.acme, c.product["small"])) // with agents
	token := c.token(c.ada, c.acme)
	before := namesOfSteps(c.steps())
	if said := c.asks(token, "create_form", aQuote("Quotes")); !strings.HasPrefix(said, "200 ") || strings.Contains(said, `"isError":true`) {
		t.Fatalf("the agent made no form: %.600s", said)
	}
	c.areTold("E15", "with a form of an agent", append(before, firstForm)...)
	c.asks(token, "create_form", aQuote("Tea"))
	c.makesForm(v, "Third")
	c.areTold("LCH-R6", "with more of them", append(before, firstForm)...)
	c.mayAllBeSent()
}

// TestWhoeverIsInvitedHasSignedUp, once, and what is done in the organization is of whoever made it.
func TestWhoeverIsInvitedHasSignedUp(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	link := c.invited(c.letters, v, percy, "admin")
	hersIs := haveOneNumber(t, "E15", c.steps(), "")
	guest := c.someone()
	page := guest.opens(link)
	c.areTold("E15", "with an invite that is only open", signedUp)
	guest.lands(guest.joinsBy(page))
	guest.opens(link)
	all := c.areTold("E15", "once they joined", signedUp, signedUp)
	if all[1].Number == hersIs {
		t.Error("E15 whoever is invited has the number of whoever invited")
	}
	guest.root = v.root
	form := c.makesForm(guest, "Quotes")
	c.isWritten(form, 1)
	all = c.areTold("E15", "with a form of the guest", signedUp, signedUp, firstForm, firstOne)
	haveOneNumber(t, "E15 a step of the organization", all[2:], hersIs)
	c.mayAllBeSent()
}

// TestSomebodyWhoHasAnAccountAndJoinsDoesNotSignUp.
func TestSomebodyWhoHasAnAccountAndJoinsDoesNotSignUp(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := thatCounts(t)
	jon := c.as(c.jon, c.acme)
	jon.lands(jon.joinsBy(jon.opens(c.invited(c.letters, c.as(c.ada, c.acme), c.jon.Username, "member"))))
	areNow(t, "ORG-AC11", c.peopleOf(c.acme), "ada=owner jon=member mia=member")
	c.areTold("E15", "who joined has an account")
}

// ---- no second first ----

func TestAFirstOneThatIsDeletedAndMadeAgainIsNoSecondFirst(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	form := c.makesForm(v, "Quotes")
	c.isWritten(form, 1)
	c.areTold("E15", "with a message", signedUp, firstForm, firstOne)
	v.lands(v.post(v.root+"/admin/forms/"+form+"/delete", nil))
	if n, err := c.main.Forms(c.acme); err != nil || n != 0 {
		t.Fatalf("there are %d forms, %v, so this tests nothing", n, err)
	}
	c.behind.Round(t.Context())
	c.startsAgain(c.asBefore)
	c.isWritten(c.makesForm(v, "Quotes"), 2)
	c.areTold("LCH-R6", "made again", signedUp, firstForm, firstOne)
}

// TestAnOrganizationThatIsPutBackTakesNoStepAgain: the copy is of the moment before its first form.
func TestAnOrganizationThatIsPutBackTakesNoStepAgain(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	c.settled()
	p, backups := c.beside()
	given := c.copies(p, backups)
	c.isWritten(c.makesForm(v, "Quotes"), 1)
	c.areTold("E15", "before it is put back", signedUp, firstForm, firstOne)
	p.command(t, "org", "restore", c.acme, given)
	c.behind.LookAtChanges(t.Context())
	c.in(c.acme, func(s *store.Store) {
		if n := value(t, s.DB(), "SELECT count(*) FROM forms"); n != "0" {
			t.Fatalf("put back it has %s forms, so this tests nothing", n)
		}
	})
	c.isWritten(c.makesForm(v, "Quotes"), 2)
	c.areTold("LCH-R6", "put back and gone on with", signedUp, firstForm, firstOne)
}

// TestTwoAtOnceAreOneFirst: two tabs, and two visitors.
func TestTwoAtOnceAreOneFirst(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := thatCounts(t)
	for n := range 5 {
		c.panelForgets()
		v := c.comesIn(c.someone(), fmt.Sprintf("olive-%d@people.example", n))
		made := make(chan answer, 3)
		for i := range cap(made) {
			tab := c.someone()
			tab.jar, tab.root = v.jar, v.root
			go func() { made <- tab.post(tab.root+"/admin/forms/new", url.Values{"name": {fmt.Sprint("Form ", i)}}) }()
		}
		var form string
		for range cap(made) {
			form = madeID(support.Within(t, support.Hangs, made, "a form to be made"))
		}
		wrote := make(chan answer, 5)
		for i := range cap(wrote) {
			go func() { wrote <- writes(t, c, 100*n+i, "/f/"+form, chrome, fmt.Sprintf("message=zz-tea-%d", i)) }()
		}
		for range cap(wrote) {
			thanked(t, "a visitor", support.Within(t, support.Hangs, wrote, "a message to be taken"))
		}
		c.areTold("LCH-R6", "with several at once", signedUp, firstForm, firstOne)
	}
}

// ---- what is no step ----

// TestWhatIsHeldOrJoinsAListIsNoFirstMessage: a message that waits in quarantine came from nobody whom the form was made for.
func TestWhatIsHeldOrJoinsAListIsNoFirstMessage(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	list := madeID(makes(v, "waitlist", "Tours"))
	thanked(t, "a sign-up", writes(t, c, 1, "/w/"+list, chrome, "email=zz@visitors.example"))
	c.areTold("E15", "with a list that somebody joined", signedUp)
	form := c.makesForm(v, "Quotes")
	c.in(c.acme, func(s *store.Store) {
		_, err := s.AddFilterRule(screen.KindBlock, screen.TypeEmail, "eve@evil.example", "")
		c.must(err)
	})
	thanked(t, "a spammer", writes(t, c, 2, "/f/"+form, chrome, "email=eve@evil.example&message=zz-offer"))
	if is := c.fate(c.acme, "zz-offer"); is.Held != 1 || is.In != 0 {
		t.Fatalf("the message is %+v, want it held, or this tests nothing", is)
	}
	c.areTold("E15", "with a message that is held", signedUp, firstForm)
	c.isWritten(form, 3)
	c.areTold("E15", "with one that is not", signedUp, firstForm, firstOne)
}

// TestAnOrganizationFromBeforeTakesNoFirstStep: it had forms and messages before anybody was counted. What it does with its
// plan from now on is told, with a number made up for whoever made it, which stays.
func TestAnOrganizationFromBeforeTakesNoFirstStep(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := thatCounts(t)
	ada := c.owner()
	c.isWritten(c.makesForm(ada, "Another"), 1)
	c.areTold("E15", "with one more form and message")
	c.buys(ada, "small")
	all := c.areTold("E15", "once it pays", "plan_started Small")
	number := haveOneNumber(t, "E15", all, "")
	c.startsAgain(c.asBefore)
	c.passes(48 * time.Hour)
	c.upgrades(ada, "big")
	haveOneNumber(t, "E15", c.areTold("E15", "with a bigger one", "plan_started Small", "plan_changed Big"), number)
	c.mayAllBeSent()
}

// TestAStartBetweenTwoStepsTellsNoneAgain, and none is forgotten.
func TestAStartBetweenTwoStepsTellsNoneAgain(t *testing.T) { // LCH-R6, E15, E16
	t.Parallel()
	c := thatCounts(t)
	v := c.someone()
	must(t, v.get("/"), http.StatusOK)
	link := c.signsUpAt(v, olive)
	starts := func() { t.Helper(); c.settled(); c.startsAgain(c.asBefore); c.behind.Round(t.Context()) }
	starts()
	c.goesIn(v, olive, link)
	starts()
	form := c.makesForm(v, "Quotes")
	starts()
	c.isWritten(form, 1)
	starts()
	c.isWritten(form, 2)
	all := c.areTold("LCH-R6", "over four starts", signedUp, firstForm, firstOne)
	haveOneNumber(t, "E15", all, c.visits()[0].Number)
	if !slices.ContainsFunc(c.panel.All(), usagetest.Came.IsVisit) {
		t.Error("no visit is there, so this tests little")
	}
}
