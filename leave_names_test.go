package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// What the page to leave a waitlist says, for names of any direction and for a person whose address
// is on the list in two spellings (T40 of phase 4, its review).

// eachSetApart fails unless every one of these names is between its two marks wherever the page says
// it, and no sign of direction in a name reaches past it.
func eachSetApart(t *testing.T, item string, a answer, names ...string) {
	t.Helper()
	for _, name := range names {
		found := 0
		for at := 0; ; found++ {
			n := strings.Index(a.words[at:], name)
			if n < 0 {
				break
			}
			from := at + n
			at = from + len(name)
			if !strings.HasSuffix(a.words[:from], "\u2068") || !strings.HasPrefix(a.words[at:], "\u2069") {
				t.Errorf("%s %q is not set apart from its sentence: %+q", item, name, a.words)
			}
		}
		if found == 0 {
			t.Errorf("%s the page does not say %q: %.400q", item, name, a.words)
		}
	}
	if escapes(a.words) {
		t.Errorf("%s a sign of direction reaches past its name: %+q", item, a.words)
	}
}

func TestTheNamesOnThePageToLeaveAreSetApart(t *testing.T) { // ACT-AC43, GRD-AC27, public.unsubscribe
	t.Parallel()
	for typed, says := range map[string]string{
		"رحلات 2026!":             "رحلات 2026!",
		"2026 שלום (3)":           "2026 שלום (3)",
		"Evil\u202e list":         "Evil list",
		"\u2069Spring\u2066 days": "Spring days",
		"Workshop places":         "Workshop places",
	} {
		t.Run(says, func(t *testing.T) {
			t.Parallel()
			r, s, _ := public(t, nil)
			aWaitlist(t, s, "w2", typed, 1)
			h := theService(t, nil)
			h.addsWaitlist(h.acme, store.Waitlist{ID: "w1", Name: typed})
			h.spring("p1@example.com")
			for where, tc := range map[string]struct {
				r    http.Handler
				link string
				from []string
			}{
				"on an install":         {r, leaveLink(t, s, "w2", "p1@example.com"), nil},
				"on the hosted service": {h, h.leaveLink("p1@example.com"), []string{acmeName}},
			} {
				v := newVisitor(t, tc.r)
				asks := must(t, v.get(tc.link), http.StatusOK)
				asks.saysAll(t, "ACT-AC43 "+where, leaveAsks)
				eachSetApart(t, "ACT-AC43 "+where+", asked:", asks, append(tc.from, says)...)
				done := v.lands(v.press(asks, leaveIt, nil))
				done.saysAll(t, "ACT-AC43 "+where, hasLeft)
				eachSetApart(t, "ACT-AC43 "+where+", left:", done, says)
			}
		})
	}
}

// TestThePageSaysTheSameByEachOfAPersonsLinks: an old list has them in two spellings.
func TestThePageSaysTheSameByEachOfAPersonsLinks(t *testing.T) { // ACT-R21, ACT-AC46, E38
	t.Parallel()
	const older, younger = "Hannah@example.com", "hannah@example.com"
	for _, by := range []string{older, younger} {
		t.Run(by, func(t *testing.T) {
			t.Parallel()
			r, s, _ := public(t, nil)
			links := map[string]string{}
			for _, email := range []string{older, younger} {
				if _, err := s.DB().Exec("INSERT INTO waitlist_entries (id, waitlist_id, email, data, ip) VALUES (?1, 'w1', ?1, '{}', '')", email); err != nil {
					t.Fatal(err)
				}
			}
			for _, email := range []string{older, younger} {
				links[email] = leaveLink(t, s, "w1", email)
			}
			say := func(when, want, never string) {
				t.Helper()
				for email, link := range links {
					a := must(t, newVisitor(t, r).get(link), http.StatusOK)
					a.saysAll(t, "ACT-R21 "+when+", by the link of "+email, want)
					a.saysNone(t, "ACT-R21 "+when+", by the link of "+email, never)
				}
			}
			leavesByMail(t, "ACT-R21", r, links[by])
			say("after leaving", hasLeft, leaveAsks)
			if a := writes(t, r, 1, "/w/w1", asJSON, "email="+younger); a.status != http.StatusOK {
				t.Fatalf("the sign-up is answered %d", a.status)
			}
			say("back by signing up", leaveAsks, hasLeft)
			leavesByMail(t, "ACT-R21", r, links[by])
			v := newVisitor(t, r)
			v.lands(v.press(v.get(links[by]), joinAgain, nil)).saysAll(t, "ACT-AC46", isBack)
			say("back by the button", leaveAsks, hasLeft)
		})
	}
}
