package main

import (
	"net/http"
	"testing"

	"github.com/barancezayirli/formward/internal/postbox"
)

// A browser in which somebody signed in rightly has a count of its own for that account, for as
// long as the account has the password it was given for.

// newPassword are the ways to one, from theirPassphrase to hers.
var newPassword = map[string]func(h *hosted, box *postbox.Box, v *visitor){
	"on the page of the account": func(h *hosted, _ *postbox.Box, v *visitor) {
		page := must(h.t, v.get(v.root+"/admin/account"), http.StatusOK)
		v.lands(v.press(page, "Save password", typing{"Current password": theirPassphrase, "New password": hers, "The same password again": hers}))
	},
	"by an email": func(h *hosted, box *postbox.Box, v *visitor) {
		v.asksForReset(known)
		v.resets(linkIn(h.t, mailTo(h.t, box, known, 1)), hers).saysAll(h.t, "ORG-AC4", "Password saved")
	},
}

// TestANewPasswordEndsTheCountsOfBefore: whoever knew the old one has no more tries at the new
// one than anybody else, however many browsers they signed in before.
func TestANewPasswordEndsTheCountsOfBefore(t *testing.T) { // ORG-AC7, ORG-AC5, ORG-AC4
	t.Parallel()
	const browsers = 50
	for how, changes := range newPassword {
		for where, place := range map[string]struct {
			most int // as for browsers that never signed in: TestOneEmailIsTriedFromManyPlaces, TestManyEmailsAreTriedFromOnePlace
			from func(h *hosted) *visitor
		}{
			"from one place":   {5, func(h *hosted) *visitor { return newVisitor(h.t, from{"198.51.100.7", h}) }},
			"from many places": {20, func(h *hosted) *visitor { return h.browser() }},
		} {
			t.Run(how+", "+where, func(t *testing.T) {
				t.Parallel()
				h, box := withMail(t)
				signsIn := func(v *visitor) *visitor {
					t.Helper()
					v.root = rootOf(h.acme)
					if v.signsIn(known, theirPassphrase); !reachesApp(v) {
						t.Fatal("the password there is does not sign in")
					}
					return v
				}
				she := signsIn(place.from(h))
				var before []*visitor
				for range browsers {
					before = append(before, signsIn(place.from(h)))
				}
				changes(h, box, she)
				tried := 0
				for range place.most + 1 {
					for _, v := range before {
						if v.signsIn(known, theirs).status != http.StatusTooManyRequests {
							tried++
						}
					}
				}
				if tried != place.most {
					t.Errorf("ORG-AC7 %d browsers from before have %d tries at the new password, want %d in all", browsers, tried, place.most)
				}
				if a := before[0].signsIn(known, hers); a.status != http.StatusTooManyRequests {
					t.Errorf("ORG-AC7 after them the new password is answered %d in one of them, want 429", a.status)
				}
				if reachesApp(she) {
					she.signsOut()
				}
				if she.signsIn(known, hers); !reachesApp(she) {
					t.Error("ORG-AC7 the browser that chose the new password is shut out by the others")
				}
			})
		}
	}
}

// TestSigningInAgainBeginsNoCountAnew: the browser keeps the count it has.
func TestSigningInAgainBeginsNoCountAnew(t *testing.T) { // ORG-AC7
	t.Parallel()
	h := theService(t, nil)
	v := h.browser()
	v.root = rootOf(h.acme)
	inAndOut := func() {
		t.Helper()
		if v.signsIn(known, theirPassphrase); !reachesApp(v) {
			t.Fatal("ORG-AC7 the right password does not sign in")
		}
		v.signsOut()
	}
	inAndOut()
	for range 4 {
		v.signsIn(known, theirs).saysAll(t, "ORG-AC7", wrongOne)
		inAndOut()
	}
	if a := v.signsIn(known, theirs); a.status == http.StatusTooManyRequests {
		t.Fatal("ORG-AC7 the fifth wrong password is one too many")
	}
	if a := v.signsIn(known, theirs); a.status != http.StatusTooManyRequests {
		t.Errorf("ORG-AC7 a sixth wrong password, with sign-ins between them, is answered %d, want 429", a.status)
	}
}
