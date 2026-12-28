package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/service"
)

// Another email for an account (ORG-R3; settings.account and confirm.link.address as drawn).

const hersNext = "moved@people.example"

func TestAnotherEmailCountsOnceItsLinkWasUsed(t *testing.T) { // ORG-AC6
	t.Parallel()
	h, box := withMail(t)
	v := h.as(h.ada, h.acme)
	page := must(t, v.get(v.root+"/admin/account"), http.StatusOK)
	page.saysAll(t, "ORG-AC6", "We send a link to the new address first.")
	if f := page.buttonOf("Change email"); f == nil || f.values.Get(f.fields["Email"]) != h.ada.Username || f.fields["Current password"] == "" {
		t.Fatalf("ORG-AC6 the page has no form with the email there is, and the current password: %+v", f)
	}
	before := h.kept()
	for what, tc := range map[string][2]string{
		"a wrong password": {hersNext, theirs}, "no password": {hersNext, ""},
		"no email": {"", theirPassphrase}, "two emails": {hersNext + ", eve@people.example", theirPassphrase}, "a comma before the @": {"eve,moved@people.example", theirPassphrase},
		"a header": {hersNext + "\r\nBcc: eve@people.example", theirPassphrase},
	} {
		a := v.asksForEmail(tc[0], tc[1])
		a.saysNone(t, "ORG-AC6 with "+what, "Open the link")
		if !strings.HasSuffix(what, "password") {
			a.saysAll(t, "ORG-AC6 with "+what, "This is not an email address.")
		}
	}
	h.settled()
	// The organization has emails of its own to send, to its waitlist.
	if after, n := h.kept(), len(lettersTo(box, hersNext))+len(lettersTo(box, "eve@people.example")); after != before || n != 0 {
		t.Errorf("ORG-AC6 what was refused was kept, or sent %d emails:\n%s\n%s", n, before, after)
	}

	v.asksForEmail(hersNext, theirPassphrase).saysAll(t, "ORG-AC6", "Open the link we sent to "+hersNext+" to finish.")
	e := mailTo(t, box, hersNext, 1)
	if e.Subject != "Confirm your new address" {
		t.Errorf("ORG-AC32 the email is called %q", e.Subject)
	}
	e.Says(t, "Confirm your new address", "You asked to sign in to Formward with "+hersNext+". The link works for 24 hours.", "Confirm this address",
		"You did not ask for this? Then do nothing, and nothing changes.")
	h.settled()
	if n := len(lettersTo(box, h.ada.Username)); n != 0 {
		t.Errorf("ORG-AC6 before the link was used the old address got %d emails", n)
	}
	if !h.getsIn(h.ada.Username, theirPassphrase) || h.getsIn(hersNext, theirPassphrase) {
		t.Error("ORG-AC6 before the link was used the new email counts")
	}

	// A link that is under way to the old address ends with it.
	other := h.browser()
	other.asksForReset(h.ada.Username)
	reset := linkIn(t, mailTo(t, box, h.ada.Username, 1))

	link := linkIn(t, e)
	asks := must(t, v.get(link), http.StatusOK)
	asks.saysAll(t, "ORG-AC6", "Use this address from now on?", "You sign in with "+hersNext+" instead of "+h.ada.Username+". Your password stays the same.",
		"You did not ask for this? Then close this page.")
	if asks.buttonOf("Use the new address").fields["Password"] != "" {
		t.Error("ORG-AC34 the browser that is signed in to the account is asked for the password")
	}
	v.lands(v.press(asks, "Use the new address", nil)).saysAll(t, "ORG-AC6", hersNext)
	if !h.getsIn(hersNext, theirPassphrase) || h.getsIn(h.ada.Username, theirPassphrase) {
		t.Error("ORG-AC6 after the link was used the new email does not count alone")
	}
	told := mailTo(t, box, h.ada.Username, 2)
	if told.Subject != "Your address was changed" {
		t.Errorf("ORG-AC32 the email to the old address is called %q", told.Subject)
	}
	told.Says(t, "Your address was changed", "You sign in with "+hersNext+" from now on. This is the last email to "+h.ada.Username+".", "It was not you?")
	other.get(reset).saysAll(t, "ORG-AC6", tooOld)
	h.settled()
	if n := len(lettersTo(box, h.ada.Username)); n != 2 {
		t.Errorf("ORG-AC6 the old address got %d emails, want the link to reset and that it was changed", n)
	}
	h.browser().asksForReset(h.ada.Username)
	h.settled()
	if n := len(lettersTo(box, h.ada.Username)); n != 2 {
		t.Errorf("ORG-AC6 the old address gets more emails: %d", n)
	}
}

// TestALinkForAnotherEmailInAnotherBrowser asks for the password, also when somebody else is
// signed in there.
func TestALinkForAnotherEmailInAnotherBrowser(t *testing.T) { // ORG-AC34, ORG-AC6
	t.Parallel()
	h, box := withMail(t)
	_, link := h.aLink(box, service.ChangeEmail)
	accounts := h.people()
	browsers := map[string]*visitor{"nobody signed in": h.browser(), "ben signed in": h.as(h.ben, h.box)}
	for who, v := range browsers {
		page := must(t, v.get(link), http.StatusOK)
		f := page.buttonOf("Use the new address")
		if f == nil || f.fields["Password"] == "" {
			t.Fatalf("ORG-AC34 with %s the password is not asked for: %.300s", who, page.reads())
		}
		for _, password := range []typing{{"Password": theirs}, {"Password": ""}, nil} {
			v.lands(v.press(page, "Use the new address", password)).saysAll(t, "ORG-AC34 with "+who, "This is not the password.")
		}
		if h.people() != accounts {
			t.Fatalf("ORG-AC34 with %s a wrong password changed an account", who)
		}
	}
	v := browsers["ben signed in"]
	v.confirms(link, "Use the new address", theirPassphrase).saysAll(t, "ORG-AC34", hersNext)
	if !h.getsIn(hersNext, theirPassphrase) || !h.getsIn(h.ben.Username, theirPassphrase) {
		t.Error("ORG-AC34 with the password the email is not changed, or it is ben's")
	}
	if h.account(hersNext) != h.ada.ID {
		t.Error("ORG-AC6 another account has the new email")
	}
}

// TestAnotherEmailThatIsSomebodyElses: the page says nothing else than always, and nobody's
// account is touched.
func TestAnotherEmailThatIsSomebodyElses(t *testing.T) { // ORG-AC6
	t.Parallel()
	h, box := withMail(t)
	accounts := h.people()
	v := h.as(h.ada, h.acme)
	h.waiting(box, "wen@people.example", theirs)
	pages := map[string]answer{}
	for _, email := range []string{h.ben.Username, "nob@people.example", "wen@people.example"} {
		pages[email] = told(v.asksForEmail(email, theirPassphrase), email)
		pages[email].saysAll(t, "ORG-AC6", "Open the link we sent to X to finish.")
		h.settled()
	}
	for _, email := range []string{h.ben.Username, "wen@people.example"} {
		if is := sameAnswer(pages[email], pages["nob@people.example"]); is != "" {
			t.Errorf("ORG-AC34 with the email %s the page differs from that of one without an account: %s", email, is)
		}
	}
	if e := mailTo(t, box, "wen@people.example", 2); e.Subject != "Confirm your new address" {
		t.Errorf("ORG-AC6 an address that nobody has verified gets %q, want the link", e.Subject)
	}
	saysOneHasAnAccount(t, mailTo(t, box, h.ben.Username, 1), h.ben.Username)
	for _, m := range lettersTo(box, h.ben.Username) {
		if e := m.Open(t); e.Subject == "Confirm your new address" {
			t.Error("ORG-AC6 the owner of the account gets a link that would give it away")
		}
	}

	// It gets an account before the link is opened.
	v.asksForEmail(hersNext, theirPassphrase)
	link := linkIn(t, mailTo(t, box, hersNext, 1))
	page := must(t, v.get(link), http.StatusOK)
	eve, verify := h.waiting(box, hersNext, theirs)
	eve.confirms(verify, "Confirm", "").saysAll(t, "ORG-AC1", "Your email is verified")
	h.settled()
	letters := len(lettersTo(box, h.ada.Username))
	a := v.lands(v.press(page, "Use the new address", nil))
	if a.status >= 500 {
		t.Errorf("ORG-AC6 the address has an account by now, and the answer is %d", a.status)
	}
	h.settled()
	if !h.getsIn(h.ada.Username, theirPassphrase) || h.getsIn(hersNext, theirPassphrase) || !h.getsIn(hersNext, theirs) {
		t.Error("ORG-AC6 the old email does not stay, or somebody else's account was touched")
	}
	if n := len(lettersTo(box, h.ada.Username)); n != letters {
		t.Error("ORG-AC6 the old address is told of a change that was not made")
	}
	if now := h.people(); !hasAll(now, accounts) {
		t.Errorf("ORG-AC6 the accounts were\n%s\nand are\n%s", accounts, now)
	}
}

// hasAll says whether each line is still there.
func hasAll(now, lines string) bool {
	for _, line := range strings.Split(strings.TrimSpace(lines), "\n") {
		if !strings.Contains(now, line+"\n") {
			return false
		}
	}
	return true
}

// TestNobodyChangesAnEmailWithoutTheAccount: signed out, or in an organization that is not
// theirs, the page is not there.
func TestNobodyChangesAnEmailWithoutTheAccount(t *testing.T) { // ORG-AC9, ORG-AC6
	t.Parallel()
	h, box := withMail(t)
	before := h.people()
	fields := url.Values{"email": {hersNext}, "current_password": {theirPassphrase}}
	if a := h.browser().post(rootOf(h.acme)+"/admin/account/email", fields); !strings.Contains(a.to, "/admin/login") {
		t.Errorf("ORG-AC9 signed out it answers %d to %q", a.status, a.to)
	}
	ben := h.as(h.ben, h.box)
	for _, method := range []string{"GET", "POST"} {
		if is := sameAnswer(ben.send(asBrowser(method, rootOf(h.acme)+"/admin/account/email")), ben.send(asBrowser(method, rootOf(neverWas)+"/admin/account/email"))); is != "" {
			t.Errorf("ORG-AC9 in an organization that is not his it differs: %s", is)
		}
	}
	h.settled()
	if h.people() != before || len(lettersTo(box, hersNext)) != 0 {
		t.Error("ORG-AC9 an email was changed or sent")
	}
}
