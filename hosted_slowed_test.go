package main

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
)

// Whoever tries passwords or addresses is slowed down, and the right person is never shut out
// for good (ORG-AC7). How many tries there are is the build's choice: more than 5, as on an
// install, and fewer than many.

const aLot = 50

// slowed tries until one is refused for being too many, and gives how many came before it.
func slowed(t *testing.T, what string, try func(n int) answer) (after int, last answer) {
	t.Helper()
	for n := range aLot {
		if a := try(n); a.status == http.StatusTooManyRequests {
			return n, a
		}
	}
	t.Fatalf("ORG-AC7 %s is not slowed down in %d tries", what, aLot)
	return 0, answer{}
}

func TestOneEmailIsTriedFromManyPlaces(t *testing.T) { // ORG-AC7, ORG-AC34
	t.Parallel()
	h, box := withMail(t)
	laptop := h.as(h.ada, h.acme)
	tries := func(email string) func(int) answer {
		return func(int) answer { return h.browser().signsIn(email, theirs) }
	}
	after, page := slowed(t, "one email, from many places,", tries(known))
	if after < 5 {
		t.Errorf("ORG-AC7 after %d wrong passwords an email is slowed down, want 5 or more", after)
	}
	none, same := slowed(t, "an email without an account", tries(unknown))
	if is := sameAnswer(told(page, known), told(same, unknown)); none != after || is != "" {
		t.Errorf("ORG-AC34 with an account it is slowed down after %d, without after %d; the pages: %s", after, none, is)
	}
	if to := page.link(t, "Forgot your password?"); to != "/forgot" {
		t.Errorf("ORG-AC7 the page leads whoever forgot to %q", to)
	}
	if a := h.browser().signsIn(known, theirPassphrase); a.status != http.StatusTooManyRequests {
		t.Errorf("ORG-AC34 slowed down, the right password is told apart: %d to %q", a.status, a.to)
	}
	if a := h.browser().signsIn(strings.ToUpper(known), theirs); a.status != http.StatusTooManyRequests {
		t.Errorf("ORG-AC7 in capitals the same email is tried on: %d", a.status)
	}
	if !reachesApp(laptop) {
		t.Error("ORG-AC7 whoever is signed in is out")
	}
	if !h.getsIn(h.ben.Username, theirPassphrase) {
		t.Error("ORG-AC7 somebody else is slowed down too")
	}

	// By email she gets in at once, also when they go on in the meantime.
	v := h.browser()
	v.asksForReset(known).saysAll(t, "ORG-AC7", checkMail)
	v.resets(linkIn(t, mailTo(t, box, known, 1)), hers).saysAll(t, "ORG-AC7", "Password saved")
	for range aLot {
		if a := h.browser().signsIn(known, theirs); a.status != http.StatusTooManyRequests {
			t.Fatalf("ORG-AC7 they go on, and are answered %d, so this tests nothing", a.status)
		}
	}
	if v.signsIn(known, hers); !reachesApp(v) {
		t.Error("ORG-AC7 whoever has chosen a new password by email does not get in")
	}
	// And from anywhere after some time.
	h.later(time.Hour)
	if !h.getsIn(known, hers) {
		t.Error("ORG-AC7 an hour later the right password does not sign in")
	}
}

// TestATryBeforeTheLinkWasOpenedIsAWrongOne, with the password of the sign-up too, and whether
// or not an account was made: how many there are says nothing.
func TestATryBeforeTheLinkWasOpenedIsAWrongOne(t *testing.T) { // ORG-AC7, ORG-AC34
	t.Parallel()
	for where, from := range map[string]func(h *hosted, signedUp *visitor) *visitor{
		"in the browser that signed up": func(_ *hosted, signedUp *visitor) *visitor { return signedUp },
		"in others":                     func(h *hosted, _ *visitor) *visitor { return h.browser() },
	} {
		t.Run(where, func(t *testing.T) {
			t.Parallel()
			tries, pages := map[string]int{}, map[string]answer{}
			for _, email := range []string{known, unknown} {
				h, box := withMail(t)
				v, _ := h.waiting(box, email, theirs)
				for range aLot {
					// Nothing typed is nothing tried.
					if a := from(h, v).signsIn(email, ""); a.status >= 400 {
						t.Fatalf("ORG-AC7 without a password %s is answered %d", email, a.status)
					}
				}
				var last answer
				tries[email], last = slowed(t, "a sign-up with "+email+", "+where+",", func(int) answer { return from(h, v).signsIn(email, theirs) })
				pages[email] = told(last, email)
			}
			if tries[known] != tries[unknown] || tries[known] < 5 {
				t.Errorf("ORG-AC34 with an account it is slowed down after %d tries, without after %d", tries[known], tries[unknown])
			}
			if is := sameAnswer(pages[known], pages[unknown]); is != "" {
				t.Errorf("ORG-AC34 slowed down the pages differ: %s", is)
			}
		})
	}
}

func TestManyEmailsAreTriedFromOnePlace(t *testing.T) { // ORG-AC7, ORG-AC34
	t.Parallel()
	h, box := withMail(t)
	at := func() *visitor { return newVisitor(t, from{"198.51.100.7", h}) }
	emails := []string{known, unknown, h.ben.Username, "eve@people.example", h.mia.Username}
	after, page := slowed(t, "one place", func(n int) answer { return at().signsIn(emails[n%len(emails)], theirs) })
	if after < 5 {
		t.Errorf("ORG-AC7 after %d wrong passwords a place is slowed down, want 5 or more", after)
	}
	page.link(t, "Forgot your password?")
	for _, email := range []string{known, unknown} {
		if is := sameAnswer(told(at().signsIn(email, theirPassphrase), email), told(page, emails[after%len(emails)])); is != "" {
			t.Errorf("ORG-AC34 from there %s is answered otherwise: %s", email, is)
		}
	}
	if !h.getsIn(known, theirPassphrase) {
		t.Error("ORG-AC7 from another place the right password does not sign in")
	}

	// Somebody with an account of their own opens the place for that account, and for no other.
	jon := at()
	jon.asksForReset(h.jon.Username).saysAll(t, "ORG-AC7", checkMail)
	jon.resets(linkIn(t, mailTo(t, box, h.jon.Username, 1)), hers).saysAll(t, "ORG-AC7", "Password saved")
	for _, v := range []*visitor{at(), jon} {
		if a := v.signsIn(known, theirPassphrase); a.status != http.StatusTooManyRequests {
			t.Errorf("ORG-AC7 after the reset of another account the place tries on: %d to %q", a.status, a.to)
		}
	}
	if jon.signsIn(h.jon.Username, hers); !reachesApp(jon) {
		t.Error("ORG-AC7 behind a place that is slowed down whoever chose a new password by email does not get in")
	}
	if a := at().signsIn(h.ben.Username, theirs); a.status != http.StatusTooManyRequests {
		t.Errorf("ORG-AC7 when jon has signed in the place tries on: %d", a.status)
	}
	h.later(time.Hour)
	ada := at()
	if ada.signsIn(known, theirPassphrase); !reachesApp(ada) {
		t.Error("ORG-AC7 an hour later the place is still slowed down")
	}
}

// TestSigningInBetweenTakesNothingOffTheEmail: neither the owner, who signs in elsewhere, nor
// whoever guesses, with an account of their own. What it takes off a place is
// TestSigningInTakesNothingOffTheCount's.
func TestSigningInBetweenTakesNothingOffTheEmail(t *testing.T) { // ORG-AC7, E16
	t.Parallel()
	alone, _ := slowed(t, "one email", func() func(int) answer {
		h := theService(t, nil)
		return func(int) answer { return h.browser().signsIn(known, theirs) }
	}())
	for who, own := range map[string]string{"with an account of their own": "jon@people.example", "as she signs in": known} {
		h := theService(t, nil)
		between, _ := slowed(t, "one email, "+who, func(int) answer {
			h.getsIn(own, theirPassphrase)
			return h.browser().signsIn(known, theirs)
		})
		if between > alone {
			t.Errorf("ORG-AC7 signing in between, %s, an email is slowed down after %d tries, else after %d", who, between, alone)
		}
	}
}

// TestAPasswordIsNotTriedOnOtherPages: each that asks for one counts like signing in.
func TestAPasswordIsNotTriedOnOtherPages(t *testing.T) { // ORG-AC7, ORG-AC34
	t.Parallel()
	for what, try := range map[string]func(h *hosted, link string) (email string, once func() answer){
		"the password on the page of the account": func(h *hosted, _ string) (string, func() answer) {
			v := h.as(h.ada, h.acme)
			page := must(h.t, v.get(v.root+"/admin/account"), http.StatusOK)
			return known, func() answer {
				return v.lands(v.press(page, "Save password", typing{"Current password": theirs, "New password": hers, "The same password again": hers}))
			}
		},
		"the email on the page of the account": func(h *hosted, _ string) (string, func() answer) {
			v := h.as(h.ada, h.acme)
			page := must(h.t, v.get(v.root+"/admin/account"), http.StatusOK)
			return known, func() answer {
				return v.lands(v.press(page, "Change email", typing{"Email": hersNext, "Current password": theirs}))
			}
		},
		"the question before an account is deleted": func(h *hosted, _ string) (string, func() answer) { // PAY-AC38
			v := h.as(h.mia, h.acme)
			page := v.asksToDelete()
			return h.mia.Username, func() answer { return v.lands(v.press(page, deleteMine, typing{herPassword: theirs})) }
		},
		"a link that asks for it": func(h *hosted, link string) (string, func() answer) {
			v := h.browser()
			page := must(h.t, v.get(link), http.StatusOK)
			return "new@people.example", func() answer { return v.lands(v.press(page, "Confirm", typing{"Password": theirs})) }
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h, box := withMail(t)
			_, link := h.waiting(box, "new@people.example", hers)
			email, once := try(h, link)
			after, _ := slowed(t, what, func(int) answer { return once() })
			if after < 5 {
				t.Errorf("ORG-AC7 after %d wrong passwords it is slowed down, want 5 or more", after)
			}
			// It is one count: signing in is slowed down no later than by itself.
			rest, _ := slowed(t, email+" after it", func(int) answer { return h.browser().signsIn(email, theirs) })
			if alone, _ := slowed(t, "one alone", func(int) answer { return h.browser().signsIn(unknown, theirs) }); rest >= alone {
				t.Errorf("ORG-AC7 after %d wrong ones there, signing in is slowed down after %d more, as if there had been none", after, rest)
			}
		})
	}
}

// TestNobodysMailboxIsFilled: whatever is asked for an address, from however many places, and
// the last email works.
func TestNobodysMailboxIsFilled(t *testing.T) { // ORG-AC7, ORG-AC34
	t.Parallel()
	const atMost = 3 // at one moment
	for what, tc := range map[string]struct {
		emails []string
		ask    func(h *hosted, email string) answer
	}{
		"signing up":     {[]string{known, "new@people.example"}, func(h *hosted, email string) answer { return h.browser().signsUp(email, theirs) }},
		"a new password": {[]string{known, unknown}, func(h *hosted, email string) answer { return h.browser().asksForReset(email) }},
		"another email": {[]string{"new@people.example", "ben@people.example"}, func(h *hosted, email string) answer {
			v := h.as(h.mia, h.box)
			page := must(h.t, v.get(v.root+"/admin/account"), http.StatusOK)
			return v.lands(v.press(page, "Change email", typing{"Email": email, "Current password": theirPassphrase}))
		}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			var pages [2][]answer // the emails are of one length
			for n, email := range tc.emails {
				h, box := withMail(t)
				for range aLot {
					pages[n] = append(pages[n], told(tc.ask(h, email), email))
					h.settled() // so that they arrive in their order
				}
				all := lettersTo(box, email)
				if len(all) > atMost {
					t.Errorf("ORG-AC7 asked for %d times, %s gets %d emails, want %d or fewer", aLot, email, len(all), atMost)
				}
				if email == unknown || email == "ben@people.example" {
					continue // there is no link for these
				}
				if len(all) == 0 {
					t.Fatalf("ORG-AC7 %s got no email", email)
				}
				if what == "signing up" && email == known {
					continue
				}
				if a := h.browser().get(linkIn(t, all[len(all)-1].Open(t))); strings.Contains(a.reads(), tooOld) || a.status != http.StatusOK {
					t.Errorf("ORG-AC7 the last link that %s got does not work: %d, %.200q", email, a.status, a.reads())
				}
			}
			for n := range aLot {
				if is := sameAnswer(pages[0][n], pages[1][n]); is != "" {
					t.Errorf("ORG-AC34 the %dth time the pages say who has an account: %s", n+1, is)
					break
				}
			}
		})
	}
}

// TestOnePlaceAsksForManyAddresses, and is slowed down, and no other place with it.
func TestOnePlaceAsksForManyAddresses(t *testing.T) { // ORG-AC7
	t.Parallel()
	for path, button := range map[string]string{"/signup": "Create account", "/forgot": "Send the link"} {
		h, _ := withMail(t)
		ask := func(v *visitor, n int) answer {
			what := typing{"Email": "eve" + strings.Repeat("e", n) + "@people.example"}
			if path == "/signup" {
				what["Password"], what[terms] = theirs, "on"
			}
			return v.press(must(t, v.get(path), http.StatusOK), button, what)
		}
		after, _ := slowed(t, path, func(n int) answer { return ask(newVisitor(t, from{"198.51.100.7", h}), n) })
		if after < 3 {
			t.Errorf("ORG-AC7 %s is slowed down after %d, so an office can't use it", path, after)
		}
		if a := ask(h.browser(), aLot); a.status >= 400 {
			t.Errorf("ORG-AC7 %s answers another place %d", path, a.status)
		}
		h.later(time.Hour)
		if a := ask(newVisitor(t, from{"198.51.100.7", h}), aLot+1); a.status >= 400 {
			t.Errorf("ORG-AC7 an hour later %s answers the place %d", path, a.status)
		}
	}
}

// TestWhatIsTooMuchToRead is refused by the pages of the service as by the others.
func TestWhatIsTooMuchToRead(t *testing.T) { // ORG-AC1, ORG-AC4
	t.Parallel()
	h, _ := withMail(t)
	before := h.kept()
	for path, button := range map[string]string{"/signup": "Create account", "/forgot": "Send the link"} {
		v := h.browser()
		f := must(t, v.get(path), http.StatusOK).buttonOf(button)
		f.values.Set(f.fields["Email"], strings.Repeat("a", 3<<20)+"@people.example")
		if a := v.post(path, f.values); a.status < 400 || a.status >= 500 {
			t.Errorf("ORG-AC1 three megabytes sent to %s answer %d", path, a.status)
		}
		for _, odd := range []url.Values{nil, {"email": {"a@people.example", "b@people.example"}}, {"email": {"\xff\x00"}}} {
			if a := v.post(path, odd); a.status >= 500 {
				t.Errorf("ORG-AC1 %v sent to %s answers %d", odd, path, a.status)
			}
		}
	}
	h.settled()
	if h.kept() != before {
		t.Error("ORG-AC1 something of it was kept")
	}
	if _, err := h.main.GetUserByUsername("b@people.example"); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("ORG-AC1 the second of two emails signed up: %v", err)
	}
}
