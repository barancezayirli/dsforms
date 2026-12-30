package main

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
)

// An account is made, verified and used (ORG-R1, ORG-R2; auth.signup, auth.verify and
// confirm.link as they are drawn).

const (
	ada24   = "Open it to start. It works for 24 hours."
	tooOld  = "This link is too old"
	askAnew = "Ask for a new one and open it from the newest email."
)

func TestAnAccountIsMadeAndUsedOnceItsLinkWasOpened(t *testing.T) { // ORG-AC1, ORG-AC2, ORG-AC34
	t.Parallel()
	h, box := withMail(t)
	const new = "new@people.example"
	v := h.browser()

	page := must(t, v.get("/signup"), http.StatusOK)
	page.saysAll(t, "ORG-AC1", "Create your account", "At least 12 characters.", "Have an account?")
	for words, to := range map[string]string{"terms": "/terms", "Sign in": "/admin/login"} {
		if is := page.link(t, words); is != to {
			t.Errorf("ORG-D9 the link %q leads to %q, want %q", words, is, to)
		}
	}
	if !page.leadsTo("/privacy") {
		t.Error("ORG-D9 no link leads to the page about privacy")
	}
	signedUp := h.now()
	waits := v.signsUp(new, hers)
	waits.saysAll(t, "ORG-AC1", checkMail, "We sent a link to "+new+". "+ada24, "Wrong address?")
	if to := waits.link(t, "Start again"); to != "/signup" {
		t.Errorf("ORG-AC1 \"Start again\" leads to %q", to)
	}
	if reachesApp(v) {
		t.Error("ORG-AC1 whoever signed up is in before the link was opened")
	}

	e := mailTo(t, box, new, 1)
	if e.Subject != "Verify your email" || e.From.Address != "hello@forms.example" {
		t.Errorf("ORG-AC32 the email is %q from %s", e.Subject, e.From.Address)
	}
	e.Says(t, "Verify your email", "Open this link to start with Formward. It works for 24 hours.", "Verify my email",
		"You did not sign up? Then do nothing, and the account goes away.")

	// The right password before it: the page to wait on in this browser, and no page of the app in any.
	early, other := v.lands(v.signsIn(new, hers)), h.browser()
	early.saysAll(t, "ORG-AC1", checkMail, new)
	if early.buttonOf("Send it again") == nil || reachesApp(v) {
		t.Errorf("ORG-AC1 the right password before the link was opened leads to %s, signed in %v", early.path, reachesApp(v))
	}
	other.lands(other.signsIn(new, hers)).saysAll(t, "ORG-AC34", wrongOne, justSignedUp)
	if reachesApp(other) {
		t.Error("ORG-AC1 in another browser the right password signs in before the link was opened")
	}

	link := linkIn(t, e)
	asks := must(t, v.get(link), http.StatusOK)
	asks.saysAll(t, "ORG-AC34", "Confirm your email", "You create an account for "+new+".", "It was not you? Then close this page.")
	if asks.buttonOf("Confirm").fields["Password"] != "" {
		t.Error("ORG-AC34 the browser that signed up is asked for the password")
	}
	done := v.lands(v.press(asks, "Confirm", nil))
	done.saysAll(t, "ORG-AC3", "Your email is verified", "Next, name your organization. It holds your forms and the people who share them.")
	inNone(t, "ORG-AC1", v.lands(v.get(done.link(t, "Go on"))))
	if !reachesApp(v) || !h.getsIn(new, hers) {
		t.Error("ORG-AC1 whoever has verified the email is not let in")
	}
	accepted, err := h.main.AcceptedTerms(h.account(new))
	if err != nil || accepted.Version != termsNow || accepted.At.Sub(signedUp).Abs() > time.Second {
		t.Errorf("ORG-AC2 it accepted %+v, %v; want the version of the text, as it was signed", accepted, err)
	}
	h.settled()
	if n := len(lettersTo(box, new)); n != 1 {
		t.Errorf("ORG-AC1 %d emails went out, want one", n)
	}
}

func TestWhatIsWrongInASignUpIsSaidAtItsField(t *testing.T) { // ORG-AC1, ORG-AC2
	t.Parallel()
	h, box := withMail(t)
	before := h.kept()
	const noEmail, short, noTick = "This is not an email address.", "Too short. Use at least 12 characters.", "Accept the terms to go on."
	good := typing{"Email": "new@people.example", "Password": hers, terms: "on"}
	with := func(change typing) typing {
		all := typing{}
		for _, from := range []typing{good, change} {
			for label, value := range from {
				all[label] = value
			}
		}
		if all[terms] == "" {
			delete(all, terms)
		}
		return all
	}
	cases := map[string]struct {
		typed typing
		says  []string
	}{
		"no tick":         {with(typing{terms: ""}), []string{noTick}},
		"a short one":     {with(typing{"Password": "elevenchars"}), []string{short}},
		"no password":     {with(typing{"Password": ""}), []string{short}},
		"a long one":      {with(typing{"Password": strings.Repeat("a", 73)}), []string{"Password is too long."}},
		"all three wrong": {with(typing{"Email": "ada@boxworks", "Password": "short", terms: ""}), []string{noEmail, short, noTick}},
	}
	for _, email := range []string{"", "ada", "ada@boxworks", "ada,eve@people.example", "ada<eve@people.example", "ada(eve@people.example",
		"ada@people.example, eve@people.example", "ada@people.example\r\nBcc: eve@people.example", "a da@people.example"} {
		cases["the email "+email] = struct {
			typed typing
			says  []string
		}{with(typing{"Email": email}), []string{noEmail}}
	}
	for what, tc := range cases {
		v := h.browser()
		a := v.press(must(t, v.get("/signup"), http.StatusOK), "Create account", tc.typed)
		a = v.lands(a)
		a.saysAll(t, "ORG-AC1 with "+what, tc.says...)
		for _, one := range []string{noEmail, short, noTick} {
			if !slices.Contains(tc.says, one) {
				a.saysNone(t, "ORG-AC1 with "+what, one)
			}
		}
		f := a.buttonOf("Create account")
		if f == nil {
			t.Errorf("ORG-AC1 with %s the page has no form to go on with: %.300s", what, a.reads())
			continue
		}
		email := f.values.Get(f.fields["Email"])
		if want := tc.typed["Email"]; !strings.ContainsAny(want, "\r\n") && email != want {
			t.Errorf("ORG-AC1 with %s the email is %q now, want what was typed, %q", what, email, want)
		}
		if f.values.Get(f.fields["Password"]) != "" {
			t.Errorf("ORG-AC1 with %s the page has the password in it", what)
		}
		if ticked := f.values.Get(f.fields[terms]) != ""; ticked != (tc.typed[terms] != "") {
			t.Errorf("ORG-AC1 with %s the terms are ticked: %v", what, ticked)
		}
	}
	h.settled()
	if after := h.kept(); after != before || len(box.Got()) != 0 {
		t.Errorf("ORG-AC2 what was refused was kept, or sent %d emails:\n%s\n%s", len(box.Got()), before, after)
	}
}

// TestAStrangerWhoSignsUpWithHerAddress never gets an account that she verified, whoever was
// first, and wherever she opens the link.
func TestAStrangerWhoSignsUpWithHerAddress(t *testing.T) { // ORG-AC1, ORG-AC34
	t.Parallel()
	const her = "new@people.example"
	t.Run("before she does", func(t *testing.T) {
		t.Parallel()
		h, box := withMail(t)
		_, theirLink := h.waiting(box, her, theirs)
		v, link := h.waiting(box, her, hers)
		v.lands(v.press(must(t, v.get(link), http.StatusOK), "Confirm", nil)).saysAll(t, "ORG-AC1", "Your email is verified")
		if !h.getsIn(her, hers) || h.getsIn(her, theirs) {
			t.Error("ORG-AC1 the password of the newest sign-up is not the one that signs in")
		}
		if a := v.get(theirLink); !strings.Contains(a.reads(), tooOld) {
			t.Errorf("ORG-AC1 the link of the stranger's sign-up shows %.300s", a.reads())
		}
	})
	t.Run("after she did", func(t *testing.T) {
		t.Parallel()
		h, box := withMail(t)
		v, _ := h.waiting(box, her, hers)
		_, link := h.waiting(box, her, theirs)
		// Her browser signed up too, but not for this one.
		page := must(t, v.get(link), http.StatusOK)
		f := page.buttonOf("Confirm")
		if f == nil || f.fields["Password"] == "" {
			t.Fatalf("ORG-AC34 with the link of the stranger's sign-up her browser is not asked for the password: %.300s", page.reads())
		}
		for _, password := range []string{hers, ""} {
			v.lands(v.press(page, "Confirm", typing{"Password": password})).saysNone(t, "ORG-AC34", "Your email is verified")
		}
		if reachesApp(v) || h.getsIn(her, theirs) || h.getsIn(her, hers) {
			t.Error("ORG-AC34 whoever only clicked has verified the stranger's sign-up")
		}
		// She signs up once more, and that holds.
		v, link = h.waiting(box, her, hers)
		v.lands(v.press(must(t, v.get(link), http.StatusOK), "Confirm", nil))
		if !h.getsIn(her, hers) || h.getsIn(her, theirs) {
			t.Error("ORG-AC1 her own sign-up, the newest, does not hold")
		}
	})
}

func TestInAnotherBrowserTheLinkAsksForThePassword(t *testing.T) { // ORG-AC34
	t.Parallel()
	h, box := withMail(t)
	const new = "new@people.example"
	_, link := h.waiting(box, new, hers)
	secret := secretOf(t, link)
	// Somebody who is signed in with another account is another browser as well.
	for what, v := range map[string]*visitor{"a browser that knows nothing": h.browser(), "one that signed up with another email": func() *visitor {
		v, _ := h.waiting(box, "eve@people.example", theirs)
		return v
	}(), "one with somebody else in it": h.as(h.mia, h.box)} {
		page := must(t, v.get(link), http.StatusOK)
		page.saysAll(t, "ORG-AC34", "Confirm your email", new)
		f := page.buttonOf("Confirm")
		if f == nil || f.fields["Password"] == "" {
			t.Fatalf("ORG-AC34 %s is not asked for the password: %.300s", what, page.reads())
		}
		// Without the field, as a page from elsewhere would send it, too.
		for _, tried := range []typing{{"Password": theirs}, {"Password": ""}, nil} {
			a := v.lands(v.press(page, "Confirm", tried))
			a.saysNone(t, "ORG-AC34", "Your email is verified")
			if tried["Password"] == theirs {
				a.saysAll(t, "ORG-AC34", "This is not the password")
				if strings.Contains(a.body, theirs) {
					t.Errorf("ORG-AC34 the page has the password that was typed in it")
				}
			}
			if _, err := h.main.LookAtLink(secret, service.VerifyEmail); err != nil {
				t.Fatalf("ORG-AC34 a wrong password in %s used the link up: %v", what, err)
			}
		}
	}
	if h.getsIn(new, hers) {
		t.Error("ORG-AC34 without the password it was verified")
	}
	v := h.browser()
	done := v.lands(v.press(must(t, v.get(link), http.StatusOK), "Confirm", typing{"Password": hers}))
	done.saysAll(t, "ORG-AC34", "Your email is verified")
	if !reachesApp(v) || !h.getsIn(new, hers) {
		t.Error("ORG-AC34 with the password it is not verified")
	}
}

// oldLink is a link that no longer works, as each kind of page says it.
var oldLink = map[service.LinkFor][]string{
	service.VerifyEmail:   {tooOld, "It worked for 24 hours. " + askAnew},
	service.ResetPassword: {tooOld, "It worked for 1 hour, and only once."},
	service.ChangeEmail:   {tooOld, "It worked for 24 hours, and only once. To try again, change your email under Your account."},
}

func TestALinkToVerifyThatNoLongerWorks(t *testing.T) { // ORG-AC3
	t.Parallel()
	for what, spoil := range map[string]func(h *hosted, box *postbox.Box, v *visitor, email, link string) string{
		"used before": func(h *hosted, _ *postbox.Box, v *visitor, _, link string) string {
			v.lands(v.press(must(h.t, v.get(link), http.StatusOK), "Confirm", nil)).saysAll(h.t, "ORG-AC3", "Your email is verified")
			return link
		},
		"after 24 hours": func(h *hosted, _ *postbox.Box, _ *visitor, _, link string) string {
			h.later(24*time.Hour + time.Second)
			return link
		},
		"older than one that was sent again": func(h *hosted, box *postbox.Box, v *visitor, email, link string) string {
			h.later(2 * time.Minute)
			v.lands(v.press(must(h.t, v.lands(v.get("/verify")), http.StatusOK), "Send it again", nil))
			mailTo(h.t, box, email, 2)
			return link
		},
		"never sent": func(h *hosted, _ *postbox.Box, _ *visitor, _, link string) string {
			return strings.Replace(link, secretOf(h.t, link), strings.Repeat("0123456789abcdef", 4), 1)
		},
		"without its secret": func(h *hosted, _ *postbox.Box, _ *visitor, _, link string) string {
			return strings.Replace(link, secretOf(h.t, link), "", 1)
		},
		"sent for another thing": func(h *hosted, box *postbox.Box, _ *visitor, email, link string) string {
			h.browser().asksForReset(email)
			return strings.Replace(link, secretOf(h.t, link), secretOf(h.t, linkIn(h.t, mailTo(h.t, box, email, 2))), 1)
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h, box := withMail(t)
			v, link := h.waiting(box, "new@people.example", hers)
			page := must(t, v.get(link), http.StatusOK) // opened while it worked
			link = spoil(h, box, v, "new@people.example", link)
			h.settled()
			before := h.kept()
			for who, one := range map[string]*visitor{"the browser that signed up": v, "another": h.browser()} {
				a := one.get(link)
				if a.status >= 500 {
					t.Errorf("ORG-AC3 %s gets %d", who, a.status)
				}
				a.saysAll(t, "ORG-AC3 "+who, oldLink[service.VerifyEmail]...)
				if strings.Contains(a.body, "new@people.example") {
					t.Errorf("ORG-AC3 in %s the page names the address", who)
				}
			}
			if what != "never sent" && what != "without its secret" && what != "sent for another thing" {
				v.lands(v.press(page, "Confirm", nil)).saysAll(t, "ORG-AC3 pressed later", tooOld)
			}
			if after := h.kept(); after != before {
				t.Errorf("ORG-AC3 a link that no longer works changed\n%s\nto\n%s", before, after)
			}
		})
	}
}

// TestANewLinkFromThePageOfAnOldOne: in the browser that signed up it is sent again; any
// other doesn't know for whom, and begins anew.
func TestANewLinkFromThePageOfAnOldOne(t *testing.T) { // ORG-AC3
	t.Parallel()
	h, box := withMail(t)
	const new = "new@people.example"
	v, older := h.waiting(box, new, hers)
	h.later(2 * time.Minute)
	v.lands(v.press(must(t, v.lands(v.get("/verify")), http.StatusOK), "Send it again", nil))
	mailTo(t, box, new, 2)
	h.later(2 * time.Minute)
	again := v.lands(v.press(v.get(older), "Send a new link", nil))
	again.saysAll(t, "ORG-AC3", checkMail, new)
	link := linkIn(t, mailTo(t, box, new, 3))
	v.lands(v.press(must(t, v.get(link), http.StatusOK), "Confirm", nil)).saysAll(t, "ORG-AC3", "Your email is verified")

	stranger := h.browser()
	stranger.lands(stranger.press(stranger.get(older), "Send a new link", nil)).saysAll(t, "ORG-AC3", "Create your account")
	// So does the browser itself a day later, for an address with an account as for any other.
	for _, email := range []string{"late@people.example", h.ada.Username} {
		late := h.browser()
		late.signsUp(email, theirs)
		mailTo(t, box, email, 1)
		h.later(24*time.Hour + time.Second)
		late.lands(late.press(late.get(older), "Send a new link", nil)).saysAll(t, "ORG-AC3 a day later", "Create your account")
	}
}

func TestItIsSentAgain(t *testing.T) { // ORG-AC1, ORG-AC3
	t.Parallel()
	h, box := withMail(t)
	// Nobody signed up with the first, the second has an account.
	for _, email := range []string{"new@people.example", h.ada.Username} {
		v := h.browser()
		page := v.signsUp(email, theirs)
		mailTo(t, box, email, 1)
		again := v.lands(v.press(page, "Send it again", nil))
		again.saysAll(t, "ORG-AC3", "Sent again. It can take a minute.", checkMail, "We sent a link to "+email+". "+ada24+" Look in spam too.")
		if f := again.buttonOf("Send it again in 1 minute"); f == nil || !f.disabled {
			t.Errorf("ORG-AC3 right after it %s can press again: %.300s", email, again.reads())
		}
		mailTo(t, box, email, 2)
		// Whoever presses twice, or sends it by hand, gets no more of them.
		sent := page.buttonOf("Send it again")
		for range 3 {
			if a := v.lands(v.post(sent.action, sent.values)); a.status >= 500 {
				t.Errorf("ORG-AC3 pressed again at once it answers %d", a.status)
			}
		}
		h.settled()
		if n := len(lettersTo(box, email)); n != 2 {
			t.Errorf("ORG-AC3 pressed again at once %s got %d emails, want 2", email, n)
		}
		h.later(time.Minute + time.Second)
		v.lands(v.press(must(t, v.lands(v.get("/verify")), http.StatusOK), "Send it again", nil)).saysAll(t, "ORG-AC3", "Sent again.")
		mailTo(t, box, email, 3)
	}
	// Whoever has signed up with nothing has nothing to wait for.
	h.browser().lands(h.browser().get("/verify")).saysAll(t, "ORG-AC1", "Create your account")
}

// saysOneHasAnAccount: the one email to an address that has an account, whether somebody signed up
// with it or meant to change theirs to it. It is true of both.
func saysOneHasAnAccount(t *testing.T, e postbox.Email, to string) {
	t.Helper()
	e.Says(t, "You have an account already", "Someone tried to use "+to+" for an account. You have one already, so nothing changed.", "Sign in",
		"You forgot your password?", "It was not you? Then do nothing.")
	e.NeverSays(t, "create an account")
	if e.Subject != "You have an account already" {
		t.Errorf("ORG-AC34 its subject is %q", e.Subject)
	}
}

func TestAnAddressThatHasAnAccountIsToldSoByEmailAlone(t *testing.T) { // ORG-AC34, ORG-D12
	t.Parallel()
	h, box := withMail(t)
	before := h.kept()
	v := h.browser()
	v.signsUp(strings.ToUpper(h.ada.Username), theirs).saysAll(t, "ORG-AC34", checkMail)
	e := mailTo(t, box, h.ada.Username, 1)
	saysOneHasAnAccount(t, e, h.ada.Username)
	e.NeverSays(t, "verify", theirs)
	h.browser().lands(h.browser().get(linkIn(t, e))).saysAll(t, "ORG-AC34", "Sign in")
	h.settled()
	if after := h.kept(); after != before {
		t.Errorf("ORG-AC34 it changed\n%s\nto\n%s", before, after)
	}
	if h.getsIn(h.ada.Username, theirs) || !h.getsIn(h.ada.Username, theirPassphrase) {
		t.Error("ORG-AC34 the account has another password now")
	}
}

// TestAnEmailThatCanNotBeSent: the page says so, for an address with an account as for any
// other, and it goes out when somebody presses again.
func TestAnEmailThatCanNotBeSent(t *testing.T) { // ORG-AC7
	t.Parallel()
	var says atomic.Value
	says.Store("550 not today")
	h, box := withMail(t, &postbox.Box{Answer: func(postbox.Mail) string { return says.Load().(string) }})
	pages := map[string]string{}
	for _, email := range []string{"new@people.example", h.ada.Username} {
		says.Store("550 not today")
		v := h.browser()
		v.signsUp(email, hers)
		h.settled() // the server has said no by now
		a := must(t, v.lands(v.get("/verify")), http.StatusOK)
		a.saysNone(t, "ORG-AC7", checkMail, "We sent a link")
		a.saysAll(t, "ORG-AC7", "could not be sent", email)
		pages[email] = strings.ReplaceAll(a.reads(), email, "X")
		// Again while it still can't be, and at once: nothing went out, so there is nothing to wait for.
		v.lands(v.press(a, "Send it again", nil))
		h.settled()
		a = v.lands(v.get("/verify"))
		a.saysNone(t, "ORG-AC7 again", checkMail, "Sent again")
		says.Store("")
		v.lands(v.press(a, "Send it again", nil))
		mailTo(t, box, email, 1)
		h.settled()
		v.lands(v.get("/verify")).saysAll(t, "ORG-AC7 when it can be sent", checkMail)
	}
	if pages["new@people.example"] != pages[h.ada.Username] {
		t.Errorf("ORG-AC34 the page tells who has an account: %q", pages)
	}
	mail := linkIn(t, mailTo(t, box, "new@people.example", 1))
	v := h.browser()
	v.lands(v.press(must(t, v.get(mail), http.StatusOK), "Confirm", typing{"Password": hers})).saysAll(t, "ORG-AC7", "Your email is verified")
}

func TestAnAccountThatWasNeverVerifiedIsNoneADayLater(t *testing.T) { // ORG-AC1
	t.Parallel()
	h, box := withMail(t)
	const new = "new@people.example"
	h.waiting(box, new, theirs)
	h.later(24*time.Hour + time.Second)
	v := h.browser()
	is, none := v.signsIn(new, theirs), h.browser().signsIn("nobody@people.example", theirs)
	is.saysAll(t, "ORG-AC1 the right password a day later", wrongOne)
	is.body, none.body = strings.ReplaceAll(is.body, new, "X"), strings.ReplaceAll(none.body, "nobody@people.example", "X") // each has what was typed
	if sameAnswer(is, none) != "" {
		t.Errorf("ORG-AC1 the right password a day later: %s", sameAnswer(is, none))
	}
	if _, err := h.main.GetUserByUsername(new); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("ORG-AC1 a day later the account is found: %v", err)
	}
	v, link := h.waiting(box, new, hers)
	v.lands(v.press(must(t, v.get(link), http.StatusOK), "Confirm", nil))
	if !h.getsIn(new, hers) || h.getsIn(new, theirs) {
		t.Error("ORG-AC1 the address can't sign up again")
	}
}
