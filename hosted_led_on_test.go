package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Where somebody is led who can't go on as they meant to: a service that takes nobody new yet,
// a link that is too old, an invite that waits, a page that is not there (ORG-R1, R5, R7, R10).
// Each page says what is so, and what to do now.

const (
	notOpenYet = "Formward isn't open for new accounts yet."
	fillAgain  = "Fill this in again with the same email, and we send you a new link."
	seeInvite  = "See the invite"
	trouble    = "Something went wrong"
)

// closes takes the mark of the first plan away: the organizations keep theirs, and nobody new
// gets one.
func (h *hosted) closes() {
	h.t.Helper()
	if _, err := h.main.DB().Exec("UPDATE plans SET first = 0"); err != nil {
		h.t.Fatal(err)
	}
}

// opensAgain marks the first plan as the command does it: beside the running service, with a
// main database that it opens for itself.
func (h *hosted) opensAgain() {
	h.t.Helper()
	beside, err := service.Open(h.dir)
	if err != nil {
		h.t.Fatal(err)
	}
	defer beside.Close()
	if _, err := beside.SetPlan("first", service.PlanChange{First: true}); err != nil {
		h.t.Fatal(err)
	}
}

// ---- without a first plan ----

// leadsOnFromNotOpen: the page's one way on is Home for whoever is signed in, and to sign in for
// anybody else.
func leadsOnFromNotOpen(t *testing.T, who string, a answer, signedIn bool) {
	t.Helper()
	is, not, to := "Sign in", "Back to Home", "/admin/login"
	if signedIn {
		is, not, to = not, is, "/admin"
	}
	a.saysAll(t, "ORG-AC16 "+who, notOpenYet, is)
	a.saysNone(t, "ORG-AC16 "+who, not)
	if strings.Contains(a.reads(), is) {
		areNow(t, "ORG-AC16 "+who+", where "+is+" leads", a.link(t, is), to)
	}
}

func TestAServiceThatIsNotOpenYetMakesNoAccount(t *testing.T) { // ORG-AC16, ORG-D10
	t.Parallel()
	h, box := withMail(t)
	const new = "new@people.example"
	v := h.browser()
	before := must(t, v.get("/signup"), http.StatusOK)
	// Whoever is signed in already, and whoever was, until their session ended.
	in, out := h.as(h.jon, ""), h.as(h.jon, "")
	out.hold(auth.CookieName, strings.Repeat("0123456789abcdef", 4))
	h.closes()
	kept := h.kept()
	sends := func(what typing) func() answer {
		return func() answer { return v.lands(v.press(before, "Create account", what)) }
	}
	for what, ask := range map[string]func() answer{
		"opened":                      func() answer { return v.get("/signup") },
		"sent from a page of before":  sends(typing{"Email": new, "Password": hers, terms: "on"}),
		"sent with mistakes":          sends(typing{"Email": "new"}),
		"sent by who has one already": sends(typing{"Email": known, "Password": hers, terms: "on"}),
	} {
		a := ask()
		if a.status >= 500 {
			t.Errorf("ORG-AC16 the sign-up, %s, answers %d", what, a.status)
		}
		a.saysAll(t, "ORG-AC16 the sign-up, "+what, notOpenYet)
		a.saysNone(t, "ORG-AC16 the sign-up, "+what, checkMail, "This is not an email address.")
		if a.buttonOf("Create account") != nil {
			t.Errorf("ORG-AC16 the sign-up, %s, has the form still", what)
		}
		leadsOnFromNotOpen(t, "the sign-up, "+what, a, false)
	}
	form, fields := v.fills(before, "Create account", typing{"Email": new, "Password": hers, terms: "on"})
	for who, one := range map[string]*visitor{"signed in": in, "with a session that has ended": out} {
		leadsOnFromNotOpen(t, who+", the sign-up opened", one.lands(one.get("/signup")), one == in)
		leadsOnFromNotOpen(t, who+", the sign-up sent", one.lands(one.post(form, fields)), one == in)
	}
	h.settled()
	if now, n := h.kept(), len(box.Got()); now != kept || n != 0 {
		t.Errorf("ORG-AC16 not open, it sent %d emails, and kept\n%s\nin place of\n%s", n, now, kept)
	}

	h.opensAgain()
	page := must(t, v.get("/signup"), http.StatusOK)
	page.saysNone(t, "ORG-AC16 with a first plan", notOpenYet)
	v.lands(v.press(page, "Create account", typing{"Email": new, "Password": hers, terms: "on"})).saysAll(t, "ORG-AC16 with a first plan", checkMail)
	v.confirms(linkIn(t, mailTo(t, box, new, 1)), "Confirm", "").saysAll(t, "ORG-AC16 with a first plan", "Your email is verified")
}

// TestNamingAnOrganizationBeforeTheServiceIsOpen: by whoever is in none, by who is in another's,
// and by who signed up while it was open still.
func TestNamingAnOrganizationBeforeTheServiceIsOpen(t *testing.T) { // ORG-AC16, ORG-AC8, ORG-D10
	t.Parallel()
	h, box := withMail(t)
	wen, link := h.waiting(box, "wen@people.example", hers)
	h.closes()
	wen.confirms(link, "Confirm", "").saysAll(t, "ORG-AC3", "Your email is verified")
	all := map[string]struct {
		v  *visitor
		to string
	}{
		"in none":        {h.as(h.jon, ""), "/admin/organizations/new"},
		"in another's":   {h.as(h.mia, h.acme), rootOf(h.acme) + "/admin/organizations/new"},
		"new in the app": {wen, "/admin/organizations/new"},
	}
	organizations := func() int {
		all, err := h.main.Organizations()
		if err != nil {
			t.Fatal(err)
		}
		return len(all)
	}
	names := url.Values{"name": {"Harbour"}}
	for who, one := range all {
		must(t, one.v.lands(one.v.get(one.to)), http.StatusOK).saysNone(t, "ORG-AC16 "+who, trouble)
		a := one.v.lands(one.v.post(one.to, names))
		if a.status >= 500 {
			t.Errorf("ORG-AC16 %s, naming one is answered %d", who, a.status)
		}
		leadsOnFromNotOpen(t, who+", naming one", a, true)
		a.saysNone(t, "ORG-AC16 "+who, trouble)
	}
	if n := organizations(); n != 2 {
		t.Errorf("ORG-AC16 not open, there are %d organizations, want the 2 of before", n)
	}
	h.opensAgain()
	for who, one := range all {
		must(t, one.v.lands(one.v.post(one.to, names)), http.StatusOK).saysAll(t, "ORG-AC16 with a first plan, "+who, "Harbour")
	}
	if n := organizations(); n != 5 {
		t.Errorf("ORG-AC16 with a first plan there are %d organizations, want 5", n)
	}
}

// TestAnInviteIsGoodBeforeTheServiceIsOpen: the organization has a plan, and whoever it invites
// needs none.
func TestAnInviteIsGoodBeforeTheServiceIsOpen(t *testing.T) { // ORG-AC10, ORG-AC16
	t.Parallel()
	h, box := withMail(t)
	h.closes()
	link := h.invited(box, h.as(h.ada, h.acme), ivy, "member")
	v := h.browser()
	in := v.lands(v.press(must(t, v.opens(link), http.StatusOK), "Create account and join", typing{"Password": hers, terms: "on"}))
	must(t, in, http.StatusOK).saysNone(t, "ORG-AC10", notOpenYet)
	areNow(t, "ORG-AC10 the people", h.peopleOf(h.acme), "ada=owner ivy=member mia=member")
	if !h.getsIn(ivy, hers) {
		t.Error("ORG-AC10 she does not get in")
	}
}

// ---- a link that is too old ----

// TestANewLinkWhereNobodyWaitsForOne: the button of a link that is too old leads a browser that
// did not sign up to the form, with what to do there, and doing it sends a link that works.
func TestANewLinkWhereNobodyWaitsForOne(t *testing.T) { // ORG-AC3
	t.Parallel()
	const new = "new@people.example"
	for what, spoil := range map[string]func(h *hosted, signedUp *visitor){
		"after a day": func(h *hosted, _ *visitor) { h.later(24*time.Hour + time.Second) },
		"and a newer one": func(h *hosted, signedUp *visitor) {
			h.later(2 * time.Minute)
			signedUp.lands(signedUp.press(signedUp.lands(signedUp.get("/verify")), "Send it again", nil))
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h, box := withMail(t)
			signedUp, link := h.waiting(box, new, hers)
			spoil(h, signedUp)
			h.settled()
			sent := len(lettersTo(box, new))

			v := h.browser()
			self := must(t, v.get("/signup"), http.StatusOK)
			self.saysNone(t, "ORG-AC1 whoever comes by themselves", fillAgain)
			v.lands(v.press(self, "Create account", typing{"Email": "new"})).saysNone(t, "ORG-AC1 whoever comes by themselves, after a mistake", fillAgain)
			old := must(t, v.get(link), http.StatusOK)
			old.saysAll(t, "ORG-AC3", tooOld)
			form := must(t, v.lands(v.press(old, "Send a new link", nil)), http.StatusOK)
			form.saysAll(t, "ORG-AC3", "Create your account", fillAgain)
			for _, wrong := range []typing{{"Email": "new", "Password": "short"}, {"Email": new, "Password": theirs}} {
				form = must(t, v.lands(v.press(form, "Create account", wrong)), http.StatusOK)
				form.saysAll(t, "ORG-AC3 after a mistake", fillAgain, "Accept the terms to go on.")
			}
			v.lands(v.press(form, "Create account", typing{"Email": new, "Password": theirs, terms: "on"})).saysAll(t, "ORG-AC3", checkMail)
			v.confirms(linkIn(t, mailTo(t, box, new, sent+1)), "Confirm", "").saysAll(t, "ORG-AC3 the new link", "Your email is verified")
			if !h.getsIn(new, theirs) {
				t.Error("ORG-AC3 the account has not the password that was typed last")
			}
		})
	}
}

// ---- another email ----

// TestALinkToAnotherEmailThatCanNotBeSent: whoever waits for it is told, and is told no more of
// an address that has an account than of any other. The page waits here for as long as the mail
// server takes, and not for five seconds.
func TestALinkToAnotherEmailThatCanNotBeSent(t *testing.T) { // ORG-AC6, ORG-AC7, ORG-AC34
	t.Parallel()
	box := postbox.Open(t, &postbox.Box{Answer: func(postbox.Mail) string { return "550 no such mailbox, says zz-server" }})
	onAHeldClock(t, func(t *testing.T) {
		h := withBox(t, site, box)
		alike(t, "ORG-AC34", h, func(h *hosted, email string) []answer {
			v := h.as(h.mia, h.box)
			first := v.asksForEmail(email, theirPassphrase)
			h.settled()
			then := v.at("/account")
			if both := first.reads() + then.reads(); !strings.Contains(both, "The email to "+email+" could not be sent.") {
				t.Errorf("ORG-AC7 for %s neither the page after it nor the next says that the link could not be sent: %.400s", email, both)
			}
			for _, a := range []answer{first, then} {
				a.saysNone(t, "ORG-AC34 "+email, "zz-server", "550")
			}
			return []answer{first, then}
		})
		if h.account(known) != h.ada.ID || h.account(h.mia.Username) != h.mia.ID {
			t.Error("ORG-AC6 an email that could not be sent changed an account")
		}
	})
}

// TestALinkToAnotherEmailThatFailsLate: the mail server refuses it when the page was answered long
// since. The next page of the account says so, in the words for one that fails soon.
func TestALinkToAnotherEmailThatFailsLate(t *testing.T) { // ORG-AC6, ORG-AC7, ORG-AC34
	t.Parallel()
	failsLate(t, false)
}

// TestSlow_ALinkToAnotherEmailThatFailsLate is that with the whole time that a page waits.
func TestSlow_ALinkToAnotherEmailThatFailsLate(t *testing.T) { // ORG-AC6, ORG-AC7, ORG-AC34
	t.Parallel()
	failsLate(t, true)
}

// failsLate holds the mail server's answer until the page was answered. Unless the page waits its
// whole time, its wait is cut short, as by a browser that is closed.
func failsLate(t *testing.T, waits bool) {
	came, says := make(chan struct{}), make(chan string)
	var asked atomic.Value // the address that is asked for now
	asked.Store("")
	h, _ := withMail(t, &postbox.Box{Answer: func(m postbox.Mail) string {
		if !slices.Contains(m.To, asked.Load().(string)) {
			return ""
		}
		came <- struct{}{}
		return <-says
	}})
	// asks gives the page after the form, before the server has answered, and the next one after it.
	asks := func(v *visitor, email, server string) (first, then answer) {
		t.Helper()
		asked.Store(email)
		path, form := v.fills(must(t, v.get(v.root+"/admin/account"), http.StatusOK), "Change email", typing{"Email": email, "Current password": theirPassphrase})
		ctx, closed := context.WithCancel(t.Context())
		defer closed()
		req := httptest.NewRequestWithContext(ctx, "POST", site+path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", urlencoded)
		answered := make(chan answer, 1)
		go func() { answered <- v.send(req) }()
		support.Within(t, answersSoon, came, "the email to come to the server")
		if !waits {
			closed()
		}
		first = v.lands(support.Within(t, answersSoon, answered, "the page after the form"))
		first.saysAll(t, "ORG-AC7 before the server has answered", "We are sending a link to "+email+".")
		first.saysNone(t, "ORG-AC7 before the server has answered", "could not be sent")
		says <- server
		h.settled()
		return first, v.at("/account")
	}
	alike(t, "ORG-AC34", h, func(h *hosted, email string) []answer {
		first, then := asks(h.as(h.mia, h.box), email, "550 no such mailbox, says zz-server")
		then.saysAll(t, "ORG-AC7 the next page", "The email to "+email+" could not be sent. Try again in a moment.")
		then.saysNone(t, "ORG-AC34 "+email, "zz-server", "550")
		return []answer{first, then}
	})
	h.as(h.ben, h.box).at("/account").saysNone(t, "ORG-AC9 somebody else", "could not be sent")
	_, then := asks(h.as(h.mia, h.box), hersNext, "")
	then.saysNone(t, "ORG-AC7 a later one went out", "could not be sent")
	if h.account(known) != h.ada.ID || h.account(h.mia.Username) != h.mia.ID {
		t.Error("ORG-AC6 an email that could not be sent changed an account")
	}
}

// ---- an invite that waits ----

// invitesOn are the ways to an invite that a page has, by the words of the link.
func invitesOn(a answer) (ids []string) {
	for _, el := range a.elements {
		if id, ok := strings.CutPrefix(el.attr("href"), "/invite?id="); ok && el.name == "a" {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// TestWaitingInvitesStandWhereSomebodyNamesTheirFirst: whoever is in no organization has no menu
// that would show them. Only those that can be used are there, for their address alone.
func TestWaitingInvitesStandWhereSomebodyNamesTheirFirst(t *testing.T) { // ORG-AC10, ORG-AC11, ORG-R5
	t.Parallel()
	h, box := withMail(t)
	const sons = `Ben & <i>Sons</i>`
	if err := h.main.RenameOrganization(h.box, sons); err != nil {
		t.Fatal(err)
	}
	ada, ben, jon := h.as(h.ada, h.acme), h.as(h.ben, h.box), h.as(h.jon, "")
	names := func() answer { // the page as it is now
		t.Helper()
		a := must(t, jon.lands(jon.get("/admin")), http.StatusOK)
		a.saysAll(t, "ORG-AC8", nameIt)
		if a.buttonOf(makesOne) == nil {
			t.Error("ORG-AC8 with an invite there is no way to make one's own")
		}
		return a
	}
	h.invited(box, ada, ivy, "member") // somebody else's
	names().saysNone(t, "ORG-AC11 invited by nobody", seeInvite, acmeName, ivy)

	h.invited(box, ada, h.jon.Username, "admin")
	h.invited(box, ben, h.jon.Username, "member")
	want := []string{h.inviteOf(h.acme, h.jon.Username).ID, h.inviteOf(h.box, h.jon.Username).ID}
	slices.Sort(want)
	page := names()
	plainly(page).saysAll(t, "ORG-AC10", seeInvite, acmeName, h.ada.Username, sons, h.ben.Username)
	if n := strings.Count(page.reads(), seeInvite); n != 2 || strings.Contains(page.body, "<i>Sons") {
		t.Errorf("ORG-AC10 there are %d ways to an invite, want 2, and the name is shown as it was typed: %.900s", n, page.body)
	}
	areNow(t, "ORG-AC10 where they lead", invitesOn(page), want)
	naming := jon.lands(jon.press(page, makesOne, typing{"Name": ""}))
	naming.saysAll(t, "ORG-AC8", "Type a name to go on.")
	areNow(t, "ORG-AC10 beside a name that is refused", invitesOn(naming), want)

	ben.sendsTo("/members/invites/"+h.inviteOf(h.box, h.jon.Username).ID+"/back", nil)
	left := names()
	left.saysNone(t, "ORG-AC11 taken back", "Sons", h.ben.Username)
	areNow(t, "ORG-AC11 one was taken back", invitesOn(left), []string{h.inviteOf(h.acme, h.jon.Username).ID})

	h.later(7*24*time.Hour + time.Second)
	jon = h.as(h.jon, "")
	names().saysNone(t, "ORG-AC11 after a week", seeInvite, acmeName)

	h.invited(box, h.as(h.ada, h.acme), h.jon.Username, "member")
	see := must(t, jon.opens(names().link(t, seeInvite)), http.StatusOK)
	plainly(see).saysAll(t, "ORG-AC10", "Join "+acmeName+"?")
	must(t, jon.lands(jon.press(see, "Join", nil)), http.StatusOK)
	areNow(t, "ORG-AC10 the people", h.peopleOf(h.acme), "ada=owner jon=member mia=member")
}

// ---- a page that is not there ----

// TestWhatIsNotThereOnTheService: no page of the service speaks of an admin or an endpoint, which
// are an install's words (TestAnAddressThatDoesNotExist has those).
func TestWhatIsNotThereOnTheService(t *testing.T) { // ORG-AC29, ORG-AC9
	t.Parallel()
	h := theService(t, nil)
	ada := h.as(h.ada, h.acme)
	// is one of the pages for what went wrong, as the service has it.
	is := func(what string, a answer, status int, says ...string) {
		t.Run(what, func(t *testing.T) {
			must(t, a, status).saysAll(t, "ORG-AC29", says...)
			a.saysNone(t, "ORG-AC29", "form endpoint", "the admin", "server log")
			a.link(t, "Back to Home")
		})
	}
	for what, a := range map[string]answer{
		"a stranger, nowhere":                h.browser().get("/zz-nowhere"),
		"signed in, nowhere":                 ada.get("/zz-nowhere"),
		"nowhere in the organization":        ada.get(ada.root + "/admin/zz-nowhere"),
		"a form that is not there":           ada.get(ada.root + "/admin/forms/zz-nowhere"),
		"an organization that is not theirs": ada.get(rootOf(h.box) + "/admin"),
		"an invite that is not theirs":       ada.lands(ada.get("/invite?id=11111111-2222-4333-8444-555555555555")),
	} {
		is(what, a, http.StatusNotFound, "Page not found", "That page does not exist, or what was there has been deleted.")
	}
	link := "/verify/" + strings.Repeat("0123456789abcdef", 4)
	var ofTheApp, ofALink answer
	dbfail.Watch(t, h.main.DB()).During(func(int) bool { return true }, func() {
		ofTheApp, ofALink = ada.get(ada.root+"/admin"), h.browser().get(link)
	})
	is("a page of the app that can't be read", ofTheApp, ofTheApp.status, trouble)
	is("a link that can't be read", ofALink, http.StatusInternalServerError, trouble)
	if ofTheApp.status < 500 {
		t.Errorf("with nothing to be read a page answers %d", ofTheApp.status)
	}
}
