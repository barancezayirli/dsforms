package main

import (
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The page that the link of an invite opens (T9 of phase 2), for whoever is signed in with its
// address, with another, or not at all. That joining is one write, whoever does what at the
// same moment, is tested in internal/service.

const (
	noMore    = "This invite no longer works"
	noMoreWhy = "An invite works once and for 7 days. Ask whoever invited you for a new one."
	useOther  = "Sign out and use the other account"
)

func TestWhoeverIsSignedInJoins(t *testing.T) { // ORG-AC11, org.accept.in
	t.Parallel()
	h, box := withMail(t)
	jon := h.as(h.jon, h.acme)
	link := h.invited(box, h.as(h.ada, h.acme), h.jon.Username, "admin")
	h.sendsNoMore(h.acme) // the news of its waitlist, which are counted as they go out
	people := dbfail.Keep(t, h.main.DB())
	page := plainly(must(t, jon.opens(link), http.StatusOK))
	page.saysAll(t, "ORG-AC11", "Join "+acmeName+"?", h.ada.Username+" invites you to "+acmeName+" as an admin.", "You can change its forms, waitlists, people and settings.", "You are signed in as "+h.jon.Username+".")
	if page.buttonOf("No, thanks") == nil {
		t.Error("ORG-AC11 there is no way to say no")
	}
	for range 3 { // a mail program opens every link, and a person comes back to one
		jon.opens(link)
		must(t, h.browser().send(asBrowser("HEAD", link)), http.StatusMethodNotAllowed)
	}
	if changed := people.Changed(); changed != "" {
		t.Errorf("ORG-AC11 looking at it changed\n%s", changed)
	}
	in := jon.lands(jon.press(page, "Join", nil))
	must(t, in, http.StatusOK)
	if !isIn(rootOf(h.acme), in.path) {
		t.Errorf("ORG-AC11 joined, he is led to %s", in.path)
	}
	areNow(t, "ORG-AC11 the people", h.peopleOf(h.acme), "ada=owner jon=admin mia=member")
	areNow(t, "ORG-AC11 the invites", h.invitesOf(h.acme), "")
	if a := jon.get("/admin/forms"); a.to != rootOf(h.acme)+"/admin/forms" {
		t.Errorf("ORG-AC10 an old link leads him to %q", a.to)
	}
	jon.opens(link).saysAll(t, "ORG-AC11 the link after that", noMore, noMoreWhy)
}

func TestWhoeverSaysNoEndsTheInvite(t *testing.T) { // ORG-AC11
	t.Parallel()
	h, box := withMail(t)
	link := h.invited(box, h.as(h.ben, h.box), h.ada.Username, "member")
	ada := h.as(h.ada, h.acme)
	a := ada.lands(ada.press(must(t, ada.opens(link), http.StatusOK), "No, thanks", nil))
	must(t, a, http.StatusOK)
	areNow(t, "ORG-AC11 the people", h.peopleOf(h.box), "ben=owner mia=member")
	areNow(t, "ORG-AC11 the invites", h.invitesOf(h.box), "")
	ada.opens(link).saysAll(t, "ORG-AC11", noMore)
}

// TestADeadInviteSaysNothingMore: whichever way it ended, and that there never was one, is one
// page, byte for byte, and names nobody.
func TestADeadInviteSaysNothingMore(t *testing.T) { // ORG-AC11, ORG-AC34
	t.Parallel()
	h, box := withMail(t)
	ada := h.as(h.ada, h.acme)
	// This one first: a week later all the others would be too old as well, whatever became of them.
	tooOld := h.invited(box, ada, "old@people.example", "member")
	h.later(7*24*time.Hour + time.Minute)
	ada = h.as(h.ada, h.acme)
	links := map[string]string{"too old": tooOld, "never there": "/invite/" + strings.Repeat("0123456789abcdef", 4), "of no shape": "/invite/zzz", "of letters that need care": "/invite/%3Cb%3E%00"}
	links["used"] = h.invited(box, ada, h.jon.Username, "member")
	jon := h.as(h.jon, h.acme)
	jon.press(jon.opens(links["used"]), "Join", nil)
	links["replaced"] = h.invited(box, ada, ivy, "member")
	h.invited(box, ada, ivy, "member")
	links["taken back"] = h.invited(box, ada, "eve@people.example", "member")
	ada.sendsTo("/members/invites/"+h.inviteOf(h.acme, "eve@people.example").ID+"/back", nil)

	for who, browser := range map[string]func() *visitor{"signed out": h.browser, "signed in": func() *visitor { return h.as(h.ben, h.box) }} {
		var first answer
		for _, what := range slices.Sorted(maps.Keys(links)) {
			v := browser()
			got := asIfAt(v.opens(links[what]), secretIn(links[what]))
			got.header.Del("Set-Cookie")
			got.saysAll(t, "ORG-AC11 "+what+", "+who, noMore, noMoreWhy)
			got.saysNone(t, "ORG-AC34 "+what+", "+who, "zz-acme", "@people.example")
			if first.status == 0 {
				first = got
			} else if is := sameAnswer(got, first); is != "" || got.body != first.body {
				t.Errorf("ORG-AC34 %s, one that is %s is told from another: %s", who, what, is)
			}
			if f := v.opens(links[what]).buttonOf("Join"); f != nil {
				t.Errorf("ORG-AC11 %s, one that is %s can be used", who, what)
			}
		}
	}
}

func secretIn(link string) string { return link[strings.LastIndex(link, "/")+1:] }

// TestTheSecretOfAnInviteStaysWithItsBrowser: gone from the address after the first look, told
// to nobody the page leads to, and kept in no cache.
func TestTheSecretOfAnInviteStaysWithItsBrowser(t *testing.T) { // ORG-AC34, ORG-AC11
	t.Parallel()
	h, box := withMail(t)
	link := h.invited(box, h.as(h.ada, h.acme), h.jon.Username, "member")
	secret := secretOf(t, link)
	for who, v := range map[string]*visitor{"signed out": h.browser(), "its address": h.as(h.jon, h.acme), "another": h.as(h.ben, h.box)} {
		first := v.get(link)
		if first.to == "" || strings.Contains(first.to, secret) || strings.Contains(first.body, secret) {
			t.Errorf("ORG-AC34 %s: the first look answers %d and leads to %q", who, first.status, first.to)
			continue
		}
		page := v.lands(first)
		if strings.Contains(page.path+page.body, secret) {
			t.Errorf("ORG-AC34 %s: the page has the secret in it", who)
		}
		for _, a := range []answer{first, page} {
			if policy := a.header.Get("Referrer-Policy"); policy != addressAlone && policy != "no-referrer" {
				t.Errorf("ORG-AC34 %s: %s has the policy %q for what it leads to", who, a.path, policy)
			}
			if !strings.Contains(a.header.Get("Cache-Control"), "no-store") {
				t.Errorf("ORG-AC34 %s: %s may be kept: %q", who, a.path, a.header.Get("Cache-Control"))
			}
		}
		for _, c := range first.cookies {
			if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || strings.Contains(c.Value, h.acme) {
				t.Errorf("ORG-AC34 %s: the cookie %s is %+v", who, c.Name, c)
			}
		}
		// Loaded again, it is the same page.
		if again := v.get(page.path); again.status != http.StatusOK || !strings.Contains(plainly(again).words, "Join "+acmeName) && who != "another" {
			t.Errorf("ORG-AC11 %s: loaded again it answers %d: %.200q", who, again.status, again.words)
		}
	}
	// Another browser has nothing at that address.
	h.browser().opens("/invite").saysNone(t, "ORG-AC34", "zz-acme")
}

func TestAnInviteForSomebodyElse(t *testing.T) { // ORG-AC11, org.accept.other
	t.Parallel()
	h, box := withMail(t)
	link := h.invited(box, h.as(h.ada, h.acme), h.jon.Username, "member")
	ben := h.as(h.ben, h.box)
	page := plainly(must(t, ben.opens(link), http.StatusOK))
	page.saysAll(t, "ORG-AC11", "This invite is for someone else", "It was sent to "+h.jon.Username+". You are signed in as "+h.ben.Username+".")
	if page.buttonOf("Join") != nil || strings.Contains(page.words, "zz-acme") {
		t.Errorf("ORG-AC11 somebody else can use it, or reads of what: %.300q", page.words)
	}
	// What the page would send for whoever it is for joins nobody else.
	id := value(t, h.main.DB(), "SELECT id FROM invites WHERE email = ?", h.jon.Username)
	sent := plainly(ben.lands(ben.post("/invite", url.Values{"do": {"join"}, "id": {id}})))
	sent.saysAll(t, "ORG-AC11 sent all the same", "This invite is for someone else")
	sent.saysNone(t, "ORG-AC11 sent all the same", "opened in this browser meanwhile")
	areNow(t, "ORG-AC11 the people", h.peopleOf(h.acme), "ada=owner mia=member")

	// Signed out, the browser still has the invite, and signs in with the other account.
	before := ben.cookie(auth.CookieName)
	next := plainly(ben.lands(ben.press(page, useOther, nil)))
	next.saysAll(t, "ORG-AC11 signed out", h.jon.Username)
	if reachesApp(ben) {
		t.Error("ORG-AC11 the account from before is signed in still")
	}
	copied := h.browser()
	if copied.hold(auth.CookieName, before); before == "" || reachesApp(copied) {
		t.Error("ORG-AC11 the session from before goes on for whoever has its cookie")
	}
	joining := ben.goesOnAs(next, h.jon.Username, theirPassphrase)
	plainly(joining).saysAll(t, "ORG-AC11 with the other account", "Join "+acmeName+"?", "You are signed in as "+h.jon.Username+".")
	ben.lands(ben.press(joining, "Join", nil))
	areNow(t, "ORG-AC11 the people", h.peopleOf(h.acme), "ada=owner jon=member mia=member")
}

// TestWhoeverHasAnAccountSignsInFirst, and chooses no password by the link.
func TestWhoeverHasAnAccountSignsInFirst(t *testing.T) { // ORG-AC11, ORG-AC2
	t.Parallel()
	h, box := withMail(t)
	link := h.invited(box, h.as(h.ada, h.acme), h.jon.Username, "member")
	v := h.browser()
	page := plainly(must(t, v.opens(link), http.StatusOK))
	page.saysAll(t, "ORG-AC11", h.jon.Username)
	page.saysNone(t, "ORG-AC11", "choose a password", "Create account")
	// What a page for somebody new would send changes nothing.
	id := value(t, h.main.DB(), "SELECT id FROM invites WHERE email = ?", h.jon.Username)
	sent := plainly(v.lands(v.post("/invite", url.Values{"do": {"join"}, "id": {id}, "password": {theirs}, "terms": {"on"}, "email": {h.jon.Username}})))
	sent.saysAll(t, "ORG-AC11 sent all the same", "Sign in as "+h.jon.Username)
	sent.saysNone(t, "ORG-AC11 sent all the same", "opened in this browser meanwhile")
	if !h.getsIn(h.jon.Username, theirPassphrase) || h.getsIn(h.jon.Username, theirs) {
		t.Fatal("ORG-AC11 the link of an invite gave an account a new password")
	}
	areNow(t, "ORG-AC11 the people", h.peopleOf(h.acme), "ada=owner mia=member")
	wrong := v.goesOnAs(page, h.jon.Username, "not his at all")
	wrong.saysAll(t, "ORG-AC11 a wrong password", wrongOne)
	in := plainly(v.goesOnAs(wrong, h.jon.Username, theirPassphrase))
	in.saysAll(t, "ORG-AC11 signed in", "Join "+acmeName+"?")
	v.lands(v.press(in, "Join", nil))
	areNow(t, "ORG-AC11 the people", h.peopleOf(h.acme), "ada=owner jon=member mia=member")
}

// goesOnAs signs in from the page of an invite, on it or on the page of the sign-in that it
// leads to.
func (v *visitor) goesOnAs(page answer, email, password string) answer {
	v.t.Helper()
	if page.buttonOf("Sign in") == nil {
		page = v.lands(v.get(page.link(v.t, "Sign in")))
	}
	return v.lands(v.press(page, "Sign in", typing{"Email": email, "Password": password}))
}

func TestSomebodyNewChoosesAPasswordAndJoins(t *testing.T) { // ORG-AC11, ORG-AC5, org.accept.new
	t.Parallel()
	h, box := withMail(t)
	link := h.invited(box, h.as(h.ada, h.acme), ivy, "member")
	v := h.browser()
	page := plainly(must(t, v.opens(link), http.StatusOK))
	page.saysAll(t, "ORG-AC11", "Join "+acmeName, h.ada.Username+" invites you", "as a member", "You can read and mark its messages.", "First, choose a password.", "At least 12 characters.")
	email := page.fieldNamed("email")
	if email == nil || email.attr("value") != ivy || !email.has("readonly") && !email.has("disabled") {
		t.Errorf("ORG-AC11 the address stands as %+v, want it shown and not to be changed", email)
	}
	button := "Create account and join"
	for what, tc := range map[string]struct {
		types typing
		says  string
	}{
		"a short password": {typing{"Password": "short", terms: "on"}, "Too short. Use at least 12 characters."},
		"no terms":         {typing{"Password": hers}, "Accept the terms to go on."},
		"nothing":          {typing{}, "Accept the terms to go on."},
	} {
		a := v.lands(v.press(page, button, tc.types))
		plainly(a).saysAll(t, "ORG-AC11 "+what, tc.says, "Join "+acmeName)
		areNow(t, "ORG-AC11 "+what+", the people", h.peopleOf(h.acme), "ada=owner mia=member")
	}
	// An address that is sent all the same is not read: the invite says whose it is.
	at, form := v.fills(page, button, typing{"Password": hers, terms: "on"})
	form.Set("email", "eve@people.example")
	in := v.lands(v.post(at, form))
	must(t, in, http.StatusOK)
	if !isIn(rootOf(h.acme), in.path) {
		t.Errorf("ORG-AC11 joined, she is led to %s", in.path)
	}
	areNow(t, "ORG-AC11 the people", h.peopleOf(h.acme), "ada=owner ivy=member mia=member")
	if !h.getsIn(ivy, hers) {
		t.Error("ORG-AC11 she can't sign in with the password she chose")
	}
	h.settled()
	// The invite shows whose mailbox it is, so nothing has to be confirmed. What she accepted is sent to her (E20).
	if all := lettersTo(box, ivy); len(all) != 2 || strings.Contains(all[1].Open(t).Text, "/verify/") {
		t.Errorf("ORG-AC11 she got %d emails, want the invite and the terms, with nothing to confirm", len(all))
	}
	if version := value(t, h.main.DB(), "SELECT version FROM terms_accepted WHERE user_id = ?", h.account(ivy)); version != termsNow {
		t.Errorf("ORG-AC5 she accepted the terms %q", version)
	}
	// The button of the page that was open is pressed again.
	v.lands(v.post(at, form)).saysNone(t, "ORG-AC11 pressed again", "Something went wrong")
	areNow(t, "ORG-AC11 pressed again, the people", h.peopleOf(h.acme), "ada=owner ivy=member mia=member")
}

// TestAnAccountThatWaitsIsReplacedByTheInvited: whoever signed up with her address before can't
// come in with it after her.
func TestAnAccountThatWaitsIsReplacedByTheInvited(t *testing.T) { // ORG-AC2, ORG-AC11
	t.Parallel()
	h, box := withMail(t)
	stranger, verify := h.waiting(box, ivy, theirs)
	link := h.invited(box, h.as(h.ada, h.acme), ivy, "member")
	v := h.browser()
	page := plainly(must(t, v.opens(link), http.StatusOK))
	page.saysAll(t, "ORG-AC11", "First, choose a password.")
	v.lands(v.press(page, "Create account and join", typing{"Password": hers, terms: "on"}))
	areNow(t, "ORG-AC11 the people", h.peopleOf(h.acme), "ada=owner ivy=member mia=member")
	if h.getsIn(ivy, theirs) || !h.getsIn(ivy, hers) {
		t.Error("ORG-AC2 the password of whoever signed up before works")
	}
	stranger.opens(verify).saysAll(t, "ORG-AC2 the link of before", "This link is too old")
	if reachesApp(stranger) {
		t.Error("ORG-AC2 whoever signed up before is let in")
	}
}

// TestJoiningAFullOrganization: the plan can have fewer people by then. The invite goes on.
func TestJoiningAFullOrganization(t *testing.T) { // ORG-AC11, org.accept.full
	t.Parallel()
	h, box := withMail(t)
	ada := h.as(h.ada, h.acme)
	hisLink, herLink := h.invited(box, ada, h.jon.Username, "member"), h.invited(box, ada, ivy, "member")
	until := h.inviteOf(h.acme, h.jon.Username).Until
	jon, new := h.as(h.jon, h.acme), h.browser()
	his, her := jon.opens(hisLink), new.opens(herLink)
	h.allows(plan.Change{Users: number(2)})
	full := func(what string, a answer) {
		t.Helper()
		if a.status >= 500 {
			t.Errorf("ORG-AC11 %s it answers %d", what, a.status)
		}
		plainly(a).saysAll(t, "ORG-AC11 "+what, acmeName+" has no free place", "All its places for people are taken. Ask "+h.ada.Username+", who invited you.",
			"Your invite works until "+until.Format("January 2")+", so you can come back to this link.")
		areNow(t, "ORG-AC11 "+what, h.peopleOf(h.acme), "ada=owner mia=member")
		areNow(t, "ORG-AC11 "+what+", the invites", h.invitesOf(h.acme), "ivy@people.example=member jon@people.example=member")
	}
	full("signed in", jon.lands(jon.press(his, "Join", nil)))
	full("new", new.lands(new.press(her, "Create account and join", typing{"Password": hers, terms: "on"})))
	if _, err := h.main.GetUserByUsername(ivy); err == nil {
		t.Error("ORG-AC11 she has an account, and is in nothing")
	}
	h.allows(plan.Change{Users: number(9)})
	jon.lands(jon.press(jon.opens(hisLink), "Join", nil))
	new.lands(new.press(new.opens(herLink), "Create account and join", typing{"Password": hers, terms: "on"}))
	areNow(t, "ORG-AC11 with places again", h.peopleOf(h.acme), "ada=owner ivy=member jon=member mia=member")
}

// TestWhoeverIsInItAlreadyIsToldSo: their address became the invited one after it was sent.
func TestWhoeverIsInItAlreadyIsToldSo(t *testing.T) { // ORG-AC11
	t.Parallel()
	h, box := withMail(t)
	link := h.invited(box, h.as(h.ada, h.acme), "mia.new@people.example", "admin")
	if _, err := h.main.DB().Exec("UPDATE users SET username = 'mia.new@people.example' WHERE id = ?", h.mia.ID); err != nil {
		t.Fatal(err)
	}
	mia := h.as(h.mia, h.acme)
	page := plainly(must(t, mia.opens(link), http.StatusOK))
	if page.buttonOf("Join") != nil {
		page = plainly(mia.lands(mia.press(page, "Join", nil)))
	}
	page.saysAll(t, "ORG-AC11", "You are in "+acmeName+" already")
	places := page.places()
	if !slices.Contains(slices.Collect(maps.Values(places)), mia.root+"/admin") {
		t.Errorf("ORG-AC11 the page leads to %v, want its Home", places)
	}
	areNow(t, "ORG-AC11 she is what she was", h.peopleOf(h.acme), "ada=owner mia.new=member")
}

// TestJoinPressedTwice, in two tabs at once, and as it is taken back: nobody is told that
// something broke.
func TestJoinPressedTwice(t *testing.T) { // ORG-AC11
	t.Parallel()
	h, box := withMail(t)
	link := h.invited(box, h.as(h.ada, h.acme), h.jon.Username, "member")
	got := make(chan answer, 2)
	var tabs []func()
	for range 2 {
		tab := h.as(h.jon, h.acme)
		at, form := tab.fills(tab.opens(link), "Join", nil)
		tabs = append(tabs, func() { got <- tab.lands(tab.post(at, form)) })
	}
	for _, joins := range tabs { // when both have the page open
		go joins()
	}
	for range 2 {
		if a := support.Within(t, answersSoon, got, "the answer to a Join"); a.status != http.StatusOK || !isIn(rootOf(h.acme), a.path) {
			t.Errorf("ORG-AC11 pressed twice, one ends at %s with %d: %.200q", a.path, a.status, a.words)
		}
	}
	areNow(t, "ORG-AC11 the people", h.peopleOf(h.acme), "ada=owner jon=member mia=member")

	// It was open as somebody took it back.
	link = h.invited(box, h.as(h.ada, h.acme), h.ben.Username, "member")
	ben := h.as(h.ben, h.box)
	page := ben.opens(link)
	h.as(h.ada, h.acme).sendsTo("/members/invites/"+h.inviteOf(h.acme, h.ben.Username).ID+"/back", nil)
	ben.lands(ben.press(page, "Join", nil)).saysAll(t, "ORG-AC11 taken back meanwhile", noMore)
	areNow(t, "ORG-AC11 the people", h.peopleOf(h.acme), "ada=owner jon=member mia=member")
}

// TestAnInviteThatCanNotBeReadIsNoDeadOne: whoever is told that it no longer works asks for
// another, and this one would work a minute later.
func TestAnInviteThatCanNotBeReadIsNoDeadOne(t *testing.T) { // ORG-AC11, E15
	t.Parallel()
	h, box := withMail(t)
	link := h.invited(box, h.as(h.ada, h.acme), h.jon.Username, "member")
	jon := h.as(h.jon, h.acme)
	page := jon.opens(link)
	at, form := jon.fills(page, "Join", nil)
	h.settled()
	people, q := dbfail.Keep(t, h.main.DB()), dbfail.Watch(t, h.main.DB())
	for what, ask := range map[string]func() answer{
		"opening it": func() answer { return jon.opens(link) },
		"joining":    func() answer { return jon.post(at, form) }, // the page after it is another matter
	} {
		q.Each(t, func() {
			a := ask()
			h.settled()
			if strings.Contains(a.words, noMore) || a.status == http.StatusNotFound {
				t.Errorf("E15 %s, with something that can't be read, says %d %.200q", what, a.status, a.words)
			}
		}, func(string) {
			q.Unwatched(func() {
				if n := value(t, h.main.DB(), "SELECT (SELECT count(*) FROM invites) + (SELECT count(*) FROM members WHERE user_id = ?)", h.jon.ID); n != "1" {
					t.Errorf("E15 %s: he is in it and the invite is there, or neither: %s", what, n)
				}
				people.Back()
			})
		})
	}
}

// TestNoSecretOfAnInviteIsInTheLog, whatever becomes of it.
func TestNoSecretOfAnInviteIsInTheLog(t *testing.T) { // ORG-AC34
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	var secrets []string
	said := ownprocess.Logged(func() {
		// The server refuses one with its whole letter read, and what it says goes to the log.
		var refused postbox.Mail
		h, box := withMail(t, &postbox.Box{Answer: func(m postbox.Mail) string {
			if slices.Contains(m.To, "eve@people.example") {
				refused = m
				return "550 no such mailbox"
			}
			return ""
		}})
		h.as(h.ada, h.acme).invites("eve@people.example", "member")
		h.settled()
		secrets = append(secrets, secretOf(t, linkIn(t, refused.Open(t))))
		q := dbfail.Watch(t, h.main.DB())
		for _, email := range []string{h.jon.Username, ivy} {
			link := h.invited(box, h.as(h.ada, h.acme), email, "member")
			secrets = append(secrets, secretOf(t, link))
			v := h.browser()
			page := v.opens(link)
			id := value(t, h.main.DB(), "SELECT id FROM invites WHERE email = ?", email)
			h.settled()
			q.During(func(int) bool { return true }, func() {
				_ = v.get(link)
				_ = v.post("/invite", url.Values{"do": {"join"}, "id": {id}, "password": {hers}, "terms": {"on"}})
				h.settled()
			})
			must(t, v.post(link, nil), http.StatusMethodNotAllowed)
			if page.buttonOf("Create account and join") != nil {
				v.press(page, "Create account and join", typing{"Password": hers, terms: "on"})
			}
			v.get(link)
		}
		h.settled()
	})
	if !strings.Contains(said, dbfail.Word) {
		t.Fatalf("the trouble is not in the log, so this reads another one: %.300q", said)
	}
	for _, secret := range append(secrets, hers, url.QueryEscape(hers)) {
		if strings.Contains(said, secret) {
			t.Errorf("ORG-AC34 the log has %q in it", secret)
		}
	}
}

// TestSigningInThroughAnInviteIsASessionOfItsOwn: whoever had a cookie put into the browser
// before does not share it.
func TestSigningInThroughAnInviteIsASessionOfItsOwn(t *testing.T) { // ORG-AC34, ORG-AC11
	t.Parallel()
	h, box := withMail(t)
	link := h.invited(box, h.as(h.ada, h.acme), ivy, "member")
	v := h.browser()
	v.hold(auth.CookieName, "planted")
	v.lands(v.press(v.opens(link), "Create account and join", typing{"Password": hers, terms: "on"}))
	session := v.cookie(auth.CookieName)
	if session == "planted" || session == "" || !reachesApp(v) {
		t.Errorf("ORG-AC34 joined, the browser has the session %q", session)
	}
	if n := value(t, h.main.DB(), "SELECT count(*) FROM sessions WHERE user_id = ?", h.account(ivy)); n != "1" {
		t.Errorf("ORG-AC34 she has %s sessions, want one", n)
	}
}

// TestWhateverEndsASessionEmptiesTheBrowser, as /admin/logout does: a private page that it kept
// is not there for whoever has the browser next.
func TestWhateverEndsASessionEmptiesTheBrowser(t *testing.T) { // I2, ORG-AC34
	t.Parallel()
	h, box := withMail(t)
	link := h.invited(box, h.as(h.ada, h.acme), h.jon.Username, "member")
	reset, err := h.main.CreateLink(service.Link{UserID: h.ada.ID, For: service.ResetPassword, Email: h.ada.Username, Until: h.now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	const old = "a session from an earlier version"
	ended := func(a answer) (said []string) {
		for _, c := range a.cookies {
			if c.MaxAge < 0 {
				said = append(said, "without "+c.Name)
			}
		}
		slices.Sort(said)
		return append(said, a.header.Values("Clear-Site-Data")...)
	}
	ben := h.as(h.ben, h.box)
	ben.hold(auth.OldCookieName, old)
	logout := ended(ben.post(ben.root+"/admin/logout", nil))
	if !slices.Contains(logout, `"cache"`) || !slices.Contains(logout, "without "+auth.CookieName) {
		t.Fatalf("I2 signing out says %q: this compares with nothing", logout)
	}
	ben = h.as(h.ben, h.box)
	page := ben.opens(link)
	ben.hold(auth.OldCookieName, old)
	if is := ended(ben.press(page, useOther, nil)); !slices.Equal(is, logout) {
		t.Errorf("I2 %q says %q, and signing out says %q", useOther, is, logout)
	}

	// These end what the browser kept, whether or not somebody is signed in still.
	ada := h.as(h.ada, h.acme)
	h.joins(h.jon, h.box, h.ben)
	jon := h.as(h.jon, h.box) // who is in no other
	for what, a := range map[string]answer{
		"a new password":                ada.post("/reset/"+reset, url.Values{"new_password": {theirs}, "confirm_password": {theirs}}),
		"leaving the last organization": jon.post(jon.root+"/admin/organization/leave", nil),
	} {
		if got := a.header.Values("Clear-Site-Data"); a.to == "" || !slices.Equal(got, []string{`"cache"`}) {
			t.Errorf("I2 %s is answered %d to %q, with Clear-Site-Data %q, want \"cache\"", what, a.status, a.to, got)
		}
	}
}
