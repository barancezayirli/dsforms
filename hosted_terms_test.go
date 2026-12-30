package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/date"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/legal"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The terms at sign-up, and accepting them again once they changed (T65 of phase 6), through the front door. What is
// expected comes from the spec (LCH-R3, LCH-R5, LCH-AC5), E5, E20 and E22 of the design, the drawing terms.changed of
// batch-10 and what the terms promise by themselves: told at least 30 days ahead, asked from the day on, and free to
// leave before and after. That each of many is told once, whatever stops in between, is in
// internal/hosted/terms_told_test.go.

const (
	termsChanged = "Our terms have changed"
	newTick      = "I accept the new terms"
	onwards      = "Go on"
	acceptFirst  = "Accept the terms to go on."
	itsTerms     = "/account/terms" // where the button sends
)

// otherTerms are terms that the texts don't have: a version, which is the day it holds from.
type otherTerms struct {
	from    time.Time
	changed string // what is new in it, as its file says
}

func (o otherTerms) version() string { return o.from.Format("2006-01-02") }

// sentence stands in this version alone.
func (o otherTerms) sentence() string { return "This sentence is of the version " + o.version() + "." }

// gives has the service start with them in the place of those of the program.
func (o otherTerms) gives(d *hostedDeps) {
	d.texts = func(cfg config.Config) ([]legal.Page, error) {
		pages, err := legalPages(cfg)
		if err != nil {
			return nil, err
		}
		p := &pages[0]
		p.Version, p.From, p.Day, p.Changed = o.version(), o.from, date.WithYear(o.from), o.changed
		p.Text = strings.Replace(p.Text, "\n\nFrom ", "\n\n"+o.sentence()+"\n\nFrom ", 1)
		return pages, nil
	}
}

// termsIn are terms that hold from the day that many days ahead.
func (h *hosted) termsIn(days int, changed string) otherTerms {
	return otherTerms{h.now().UTC().AddDate(0, 0, days).Truncate(24 * time.Hour), changed}
}

// getsTerms is a start of the service with other terms, and the first minute after it, in which it tells.
func (h *hosted) getsTerms(box *postbox.Box, o otherTerms, changes ...func(*hostedDeps)) {
	h.t.Helper()
	h.hasTerms(box, o, changes...)
	h.aMinute()
}

// hasTerms is that start alone, when nobody is told yet.
func (h *hosted) hasTerms(box *postbox.Box, o otherTerms, changes ...func(*hostedDeps)) {
	h.t.Helper()
	h.startsAgain(func(d *hostedDeps) {
		withApps(d)
		withContact(d)
		d.sendsTo(box)
		o.gives(d)
		for _, change := range changes {
			change(d)
		}
	})
}

// aMinute is what the service does by itself within one.
func (h *hosted) aMinute() {
	h.t.Helper()
	h.behind.LookAtChanges(context.Background())
	h.settled()
}

// itIsTheDay moves the clock into the first hours of the day from which terms hold.
func (h *hosted) itIsTheDay(o otherTerms) { h.clock.Store(o.from.Add(2 * time.Hour).UnixNano()) }

// haveChanged is the service on the day from which other terms hold, of which everybody was told 40 days before.
func haveChanged(t *testing.T, changes ...func(*hostedDeps)) (h *hosted, box *postbox.Box, o otherTerms) {
	t.Helper()
	h, box = withMail(t)
	o = h.termsIn(40, "What you pay is said in fewer words.")
	h.getsTerms(box, o, changes...)
	h.itIsTheDay(o)
	return h, box, o
}

// asksTerms says whether an answer is the page that asks somebody to accept the new terms.
func asksTerms(a answer) bool {
	return a.status == http.StatusForbidden && strings.Contains(a.reads(), termsChanged) && a.buttonOf(onwards) != nil
}

// acceptsTerms ticks the box and presses the button.
func (v *visitor) acceptsTerms(page answer) answer {
	v.t.Helper()
	if !asksTerms(page) {
		v.t.Fatalf("LCH-AC5 %s is answered %d, to %q: %.300q; want to be asked for the new terms", page.path, page.status, page.to, page.reads())
	}
	return v.press(page, onwards, typing{newTick: "on"})
}

// acceptedBy is every version that somebody accepted, in the order of the alphabet: one twice stands there twice.
func (h *hosted) acceptedBy(who access.User) string {
	h.t.Helper()
	return value(h.t, h.main.DB(), "SELECT coalesce((SELECT group_concat(version, ' ') FROM (SELECT version FROM terms_accepted WHERE user_id = ? ORDER BY version)), '')", who.ID)
}

// hasOnly has somebody have accepted one version, and no other, as if it was at their sign-up.
func (h *hosted) hasOnly(who access.User, version string) {
	h.t.Helper()
	if _, err := h.main.DB().Exec("UPDATE terms_accepted SET version = ? WHERE user_id = ?", version, who.ID); err != nil {
		h.t.Fatal(err)
	}
}

// areBoth is two versions as acceptedBy has them.
func areBoth(a, b string) string {
	return strings.Join(slices.Sorted(slices.Values([]string{a, b})), " ")
}

// ---- asked once ----

// TestTheNewTermsAreAskedForOnceAndThenLeadOn: wherever somebody comes in, they are asked once, and are then where they
// wanted to go. Nothing asks them again, here or in another browser.
func TestTheNewTermsAreAskedForOnceAndThenLeadOn(t *testing.T) { // LCH-AC5, LCH-R5, E5
	t.Parallel()
	type goes func(v *visitor, a answer) answer // lands, and accepts where that is asked
	signsInAt := func(v *visitor, who access.User, a answer) answer {
		return v.press(v.lands(a), "Sign in", typing{"Email": who.Username, "Password": theirPassphrase})
	}
	for way, one := range map[string]struct {
		who   func(h *hosted) access.User
		comes func(h *hosted, goes goes) (v *visitor, end answer, wanted string)
	}{
		"signed in already": {func(h *hosted) access.User { return h.ada }, func(h *hosted, goes goes) (*visitor, answer, string) {
			h.later(-3 * time.Hour) // before the day
			v := h.as(h.ada, h.acme)
			must(h.t, v.get(v.root+"/admin/forms"), http.StatusOK)
			h.later(3 * time.Hour)
			return v, goes(v, v.get(v.root+"/admin/forms/zz-acme-f?view=read&page=1")), v.root + "/admin/forms/zz-acme-f?view=read&page=1"
		}},
		"signs in": {func(h *hosted) access.User { return h.mia }, func(h *hosted, goes goes) (*visitor, answer, string) {
			h.later(-3 * time.Hour)
			must(h.t, h.as(h.mia, h.box).get(rootOf(h.box)+"/admin/forms"), http.StatusOK)
			h.usedLast(h.mia, h.box)
			h.later(3 * time.Hour)
			v := h.browser()
			return v, goes(v, signsInAt(v, h.mia, v.get("/admin/login"))), rootOf(h.box) + "/admin/forms"
		}},
		"by a link in an email, signed out": {func(h *hosted) access.User { return h.ada }, func(h *hosted, goes goes) (*visitor, answer, string) {
			v, to := h.browser(), rootOf(h.acme)+"/admin/forms/zz-acme-f/submissions/zz-acme-1"
			return v, goes(v, signsInAt(v, h.ada, v.get(to))), to
		}},
		"by a link from before there were organizations": {func(h *hosted) access.User { return h.ada }, func(h *hosted, goes goes) (*visitor, answer, string) {
			v := h.as(h.ada, h.acme)
			return v, goes(v, v.get("/admin/waitlists")), rootOf(h.acme) + "/admin/waitlists"
		}},
		"by an invite, signed in": {func(h *hosted) access.User { return h.jon }, func(h *hosted, goes goes) (*visitor, answer, string) {
			v := h.as(h.jon, h.acme)
			return v, goes(v, v.press(goes(v, v.get(h.linkInto(h.acme, h.jon.Username))), "Join", nil)), rootOf(h.acme) + "/admin"
		}},
		"by an invite, signed out": {func(h *hosted) access.User { return h.jon }, func(h *hosted, goes goes) (*visitor, answer, string) {
			v := h.browser()
			page := goes(v, v.get(h.linkInto(h.acme, h.jon.Username)))
			page = goes(v, signsInAt(v, h.jon, v.get(page.link(h.t, "Sign in"))))
			return v, goes(v, v.press(page, "Join", nil)), rootOf(h.acme) + "/admin"
		}},
		"by an app that asks to be let in": {func(h *hosted) access.User { return h.ada }, func(h *hosted, goes goes) (*visitor, answer, string) {
			v, question := h.as(h.ada, h.acme), h.app("Helper").question
			return v, goes(v, v.get(question)), question
		}},
		"in no organization": {func(h *hosted) access.User { return h.jon }, func(h *hosted, goes goes) (*visitor, answer, string) {
			v := h.as(h.jon, h.acme)
			return v, goes(v, v.get("/admin")), "/admin"
		}},
	} {
		t.Run(way, func(t *testing.T) {
			t.Parallel()
			h, _, o := haveChanged(t)
			who, asked := one.who(h), 0
			v, end, wanted := one.comes(h, func(v *visitor, a answer) answer {
				a = v.lands(a)
				if asksTerms(a) {
					asked++
					a = v.lands(v.acceptsTerms(a))
				}
				return a
			})
			if asked != 1 {
				t.Errorf("LCH-AC5 they were asked %d times, want once", asked)
			}
			if end.status != http.StatusOK || end.path != wanted {
				t.Errorf("LCH-AC5 they are at %s (%d), want %s", end.path, end.status, wanted)
			}
			for where, a := range map[string]answer{"at the next page": v.lands(v.get("/admin/forms")), "in another browser": h.as(who, h.acme).get("/admin")} {
				if asksTerms(a) {
					t.Errorf("LCH-AC5 %s they are asked again", where)
				}
			}
			if got, want := h.acceptedBy(who), areBoth(termsNow, o.version()); got != want {
				t.Errorf("LCH-R5 they accepted %q, want %q: each version once, and the earlier one stays", got, want)
			}
		})
	}
}

// TestThePageThatAsksForTheNewTerms has what is new, the box without a tick, and the ways out, those that somebody has.
func TestThePageThatAsksForTheNewTerms(t *testing.T) { // LCH-AC5, E5, terms.changed
	t.Parallel()
	h, _, o := haveChanged(t)
	for who, one := range map[string]struct {
		v    *visitor
		owns bool
	}{"an owner": {h.as(h.ada, h.acme), true}, "a member": {h.as(h.mia, h.acme), false}, "one who is in none": {h.as(h.jon, h.acme), false}} {
		at := one.v.root + "/admin"
		if who == "one who is in none" {
			at = "/admin"
		}
		page := one.v.get(at)
		if !asksTerms(page) {
			t.Errorf("LCH-AC5 %s is answered %d, to %q, want to be asked", who, page.status, page.to)
			continue
		}
		inThisOrder(t, "terms.changed", mainOrAll(page), termsChanged, "They hold from "+date.Day(o.from), o.changed, newTick, onwards, "You don't agree?")
		if title := metaOf(page)["title"]; title != "New terms — Formward" {
			t.Errorf("terms.changed the tab of %s says %q", who, title)
		}
		if to := page.link(t, "terms"); to != "/terms" {
			t.Errorf("terms.changed for %s the terms are at %q", who, to)
		}
		form := page.buttonOf(onwards)
		if name := form.fields[newTick]; name == "" || form.values.Has(name) {
			t.Errorf("LCH-R5 for %s the box is named %q and sends %q without a tick", who, name, form.values)
		}
		if page.hasLink("Export everything") != one.owns || !page.hasLink("delete your account") {
			t.Errorf("E5 %s has the links %q", who, linkWords(page))
		}
		// What a script asks for as a piece of a page is never taken for that piece.
		req := asBrowser("GET", at)
		req.Header.Set("X-Fragment", "1")
		if a := one.v.send(req); a.status < 400 {
			t.Errorf("LCH-AC5 a piece of a page is answered %d to %s", a.status, who)
		}
	}
}

func mainOrAll(a answer) answer {
	if strings.Contains(a.body, "<main") {
		return mainOf(a)
	}
	return a
}

func linkWords(a answer) (all []string) {
	for _, one := range linksIn(a.body) {
		all = append(all, one.words)
	}
	return all
}

// ---- the box ----

// TestTheNewTermsNeedATick: without one nothing is kept and the page says what is missing, with where they wanted to go
// still known.
func TestTheNewTermsNeedATick(t *testing.T) { // LCH-R5
	t.Parallel()
	h, _, o := haveChanged(t)
	v := h.as(h.ada, h.acme)
	wanted := v.root + "/admin/waitlists"
	again := v.lands(v.press(v.get(wanted), onwards, nil))
	again.saysAll(t, "LCH-R5", acceptFirst, termsChanged)
	if got := h.acceptedBy(h.ada); got != termsNow {
		t.Errorf("LCH-R5 without a tick she accepted %q", got)
	}
	if a := v.get(wanted); !asksTerms(a) {
		t.Errorf("LCH-R5 without a tick the app is open: %d", a.status)
	}
	if end := v.lands(v.press(again, onwards, typing{newTick: "on"})); end.path != wanted || end.status != http.StatusOK {
		t.Errorf("LCH-R5 after the mistake she lands at %s (%d), want %s", end.path, end.status, wanted)
	}
	if got, want := h.acceptedBy(h.ada), areBoth(termsNow, o.version()); got != want {
		t.Errorf("LCH-R5 she accepted %q, want %q", got, want)
	}
}

// TestTheNewTermsAcceptedTwiceAreOneRow: pressed twice at the same moment, and once more from the page that is still
// open. When it was accepted stays the first moment.
func TestTheNewTermsAcceptedTwiceAreOneRow(t *testing.T) { // LCH-R5
	t.Parallel()
	h, _, o := haveChanged(t)
	v := h.as(h.ada, h.acme)
	at, form := v.fills(v.get(v.root+"/admin/forms"), onwards, typing{newTick: "on"})
	const many = 6
	answers := make([]answer, many)
	var wait sync.WaitGroup
	for n, tab := range slices.Collect(repeated(many, v.twin)) {
		wait.Go(func() { answers[n] = tab.post(at, form) })
	}
	wait.Wait()
	when := func() string {
		return value(t, h.main.DB(), "SELECT accepted_at FROM terms_accepted WHERE user_id = ? AND version = ?", h.ada.ID, o.version())
	}
	for n, a := range answers {
		if a.to != v.root+"/admin/forms" {
			t.Errorf("LCH-R5 press %d of %d is answered %d, to %q", n+1, many, a.status, a.to)
		}
	}
	if got, want := h.acceptedBy(h.ada), areBoth(termsNow, o.version()); got != want {
		t.Fatalf("LCH-R5 pressed %d times at once she accepted %q, want %q", many, got, want)
	}
	first := when()
	h.later(time.Hour)
	if a := v.post(at, form); a.to != v.root+"/admin/forms" {
		t.Errorf("LCH-R5 pressed an hour later she is answered %d, to %q", a.status, a.to)
	}
	if got, want := h.acceptedBy(h.ada), areBoth(termsNow, o.version()); got != want || when() != first {
		t.Errorf("LCH-R5 pressed an hour later she accepted %q at %s, want %q at %s", got, when(), want, first)
	}
}

// repeated gives what make gives, n times.
func repeated[T any](n int, make func() T) func(func(T) bool) {
	return func(yield func(T) bool) {
		for range n {
			if !yield(make()) {
				return
			}
		}
	}
}

// TestNobodyAcceptsTheTermsForAnother: the form of one person, sent by another, is of who is signed in; and sent by nobody
// it is of nobody.
func TestNobodyAcceptsTheTermsForAnother(t *testing.T) { // LCH-R5
	t.Parallel()
	h, _, o := haveChanged(t)
	ada, ben := h.as(h.ada, h.acme), h.as(h.ben, h.box)
	at, form := ada.fills(ada.get(ada.root+"/admin/forms"), onwards, typing{newTick: "on"})
	for _, name := range []string{"user", "user_id", "id", "email", "username"} {
		form.Set(name, h.ada.ID)
	}
	if a := h.browser().post(at, form); a.status < 300 || a.status == http.StatusOK {
		t.Errorf("LCH-R5 nobody accepts the terms and is answered %d", a.status)
	}
	after := ben.lands(ben.post(at, form))
	if got := h.acceptedBy(h.ada); got != termsNow {
		t.Errorf("LCH-R5 Ada accepted %q by what others sent", got)
	}
	if got, want := h.acceptedBy(h.ben), areBoth(termsNow, o.version()); got != want {
		t.Errorf("LCH-R5 Ben, who sent it, accepted %q, want %q", got, want)
	}
	if strings.Contains(after.words, "zz-acme") {
		t.Errorf("LCH-R5 Ben is shown something of Ada's organization: %.300q", after.reads())
	}
}

// TestAcceptingTheTermsLeadsToNoOtherSite, whatever a request says of where somebody wanted to go.
func TestAcceptingTheTermsLeadsToNoOtherSite(t *testing.T) { // LCH-AC5
	t.Parallel()
	h, _, _ := haveChanged(t)
	v := h.as(h.ada, h.acme)
	wanted := v.root + "/admin/forms"
	at, form := v.fills(v.get(wanted), onwards, typing{newTick: "on"})
	for _, evil := range []string{"https://evil.example/", "//evil.example", `/\evil.example`, `\\evil.example`, "/%5Cevil.example", "javascript:alert(1)", "/\t/evil.example", "/admin\r\nX-Evil: 1", "/admin/logout", itsTerms} {
		sent := url.Values{"next": {evil}, "to": {evil}}
		for name, values := range form {
			sent[name] = values
			if values[0] == wanted {
				sent[name] = []string{evil}
			}
		}
		to, _, _ := strings.Cut(at, "?")
		for _, path := range []string{at, to + "?next=" + url.QueryEscape(evil)} {
			a := v.post(path, sent)
			led, err := url.Parse(a.to)
			if err != nil || a.to == "" || led.IsAbs() || led.Host != "" || !strings.HasPrefix(a.to, "/") || strings.HasPrefix(a.to, "//") || strings.ContainsAny(a.to, "\\\r\n\t") || a.header.Get("X-Evil") != "" {
				t.Errorf("LCH-AC5 with %q she is led to %q (%d)", evil, a.to, a.status)
			}
		}
	}
	if !reachesApp(v) {
		t.Error("LCH-AC5 it signed her out")
	}
}

// TestWhatIsSentBeforeTheTermsAreAcceptedIsNotDone, then or later: she is led to a page that shows something.
func TestWhatIsSentBeforeTheTermsAreAcceptedIsNotDone(t *testing.T) { // LCH-AC5, E5
	t.Parallel()
	h, _, _ := haveChanged(t)
	v := h.as(h.ada, h.acme)
	before := h.holds(h.acme)
	asks := v.post(v.root+"/admin/forms/zz-acme-f/delete", nil)
	if !asksTerms(asks) {
		t.Fatalf("LCH-AC5 a form is deleted from a page that was open: %d to %q", asks.status, asks.to)
	}
	if end := v.lands(v.acceptsTerms(asks)); end.status != http.StatusOK || !isIn(v.root, end.path) {
		t.Errorf("LCH-AC5 then she is at %s (%d), want a page of her organization", end.path, end.status)
	}
	if after := h.holds(h.acme); after != before {
		t.Errorf("LCH-AC5 what she sent before was done:\n%s\nwas:\n%s", after, before)
	}
}

// ---- which version ----

// TestWhoeverAcceptedAnotherVersionIsAsked, whatever stands there from before the texts had one, and nobody who has the
// version of now.
func TestWhoeverAcceptedAnotherVersionIsAsked(t *testing.T) { // LCH-R5
	t.Parallel()
	h, box := withMail(t)
	o := h.termsIn(40, "More is said.")
	h.hasOnly(h.ada, "2027-01")            // as the guide had it
	h.hasOnly(h.ben, " "+o.version()+" x") // whatever somebody typed there
	h.hasOnly(h.mia, "zz, by hand")
	h.hasOnly(h.jon, o.version())
	h.getsTerms(box, o)
	h.itIsTheDay(o)
	for _, one := range []struct {
		who  access.User
		in   string
		asks bool
	}{{h.ada, h.acme, true}, {h.ben, h.box, true}, {h.mia, h.acme, true}, {h.jon, h.acme, false}} {
		if a := h.as(one.who, one.in).get("/admin/forms"); asksTerms(a) != one.asks {
			t.Errorf("LCH-R5 who accepted %q is asked: %v, want %v (%d)", h.acceptedBy(one.who), !one.asks, one.asks, a.status)
		}
		if told := len(lettersTo(box, one.who.Username)) > 0; told != one.asks {
			t.Errorf("LCH-R5 who accepted %q is told: %v, want %v", h.acceptedBy(one.who), told, one.asks)
		}
	}
}

// TestOfTwoNewVersionsTheNewestIsAskedFor: the second comes before somebody accepted the first. Between the two nobody is
// asked for a text that is no longer there, and a page of the first that is still open accepts nothing.
func TestOfTwoNewVersionsTheNewestIsAskedFor(t *testing.T) { // LCH-R5
	t.Parallel()
	h, box, first := haveChanged(t)
	v := h.as(h.ada, h.acme)
	at, form := v.fills(v.get(v.root+"/admin/forms"), onwards, typing{newTick: "on"})

	second := h.termsIn(40, "Now more is said.")
	h.getsTerms(box, second)
	if a := v.get(v.root + "/admin/forms"); a.status != http.StatusOK {
		t.Errorf("LCH-R5 before the second holds she is answered %d: %.200q", a.status, a.reads())
	}
	_ = v.post(at, form)
	if got := h.acceptedBy(h.ada); strings.Contains(got, second.version()) {
		t.Errorf("LCH-R5 the page of the first accepted the second, which it never showed: %q", got)
	}
	h.itIsTheDay(second)
	v = h.as(h.ada, h.acme)
	page := v.get(v.root + "/admin/forms")
	if !asksTerms(page) {
		t.Fatalf("LCH-R5 once the second holds she is answered %d", page.status)
	}
	page.saysAll(t, "LCH-R5", second.changed)
	page.saysNone(t, "LCH-R5", first.changed)
	// The page of the first, sent now, shows the second.
	if a := v.lands(v.post(at, form)); !asksTerms(a) || strings.Contains(h.acceptedBy(h.ada), second.version()) {
		t.Errorf("LCH-R5 the page of the first, sent now, is answered %d, and she accepted %q", a.status, h.acceptedBy(h.ada))
	}
	if end := v.lands(v.acceptsTerms(page)); end.status != http.StatusOK || asksTerms(end) {
		t.Errorf("LCH-R5 after the newest she is answered %d", end.status)
	}
	if got := h.acceptedBy(h.ada); !strings.Contains(got, second.version()) {
		t.Errorf("LCH-R5 she accepted %q, want the newest among them", got)
	}
}

// TestBackToTheTermsBeforeNobodyIsAsked: neither who accepted both, nor who never saw the new ones, nor who came while they
// were there; and nobody is told anything.
func TestBackToTheTermsBeforeNobodyIsAsked(t *testing.T) { // LCH-R5
	t.Parallel()
	h, box, o := haveChanged(t)
	ada := h.as(h.ada, h.acme)
	must(t, ada.lands(ada.acceptsTerms(ada.get(ada.root+"/admin"))), http.StatusOK)
	h.hasOnly(h.jon, o.version()) // as one who signed up now
	h.startsAgain(func(d *hostedDeps) { withApps(d); d.sendsTo(box) })
	had := len(newLetters(box))
	h.aMinute()
	h.later(61 * 24 * time.Hour)
	h.aMinute()
	for who, in := range map[*access.User]string{&h.ada: h.acme, &h.ben: h.box, &h.jon: h.acme} {
		if a := h.as(*who, in).lands(h.as(*who, in).get("/admin")); a.status != http.StatusOK {
			t.Errorf("LCH-R5 back to the version before, who accepted %q is answered %d", h.acceptedBy(*who), a.status)
		}
	}
	if n := len(newLetters(box)) - had; n != 0 {
		t.Errorf("LCH-R5 back to the version before, %d emails went out", n)
	}
}

// ---- told ahead ----

// TestNobodyIsAskedSoonerThanTheyWereTold: from the day the terms hold, and never less than 30 days after the email,
// which says the day that is so. The texts promise it, however late a version is put on the server.
func TestNobodyIsAskedSoonerThanTheyWereTold(t *testing.T) { // LCH-R5, LCH-R3, E5
	t.Parallel()
	for what, one := range map[string]struct{ ahead, asked int }{ // both in days from the start
		"40 days ahead":     {40, 40},
		"10 days ahead":     {10, 30},
		"on the day itself": {0, 30},
		"a year late":       {-365, 30},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h, box := withMail(t)
			o := h.termsIn(one.ahead, "Less is said.")
			h.hasOnly(h.ada, "2019-01-01") // from before each of them, whatever day it is as this runs
			start := h.now()
			h.getsTerms(box, o)
			mail := mailTo(t, box, h.ada.Username, 1)
			from := start.AddDate(0, 0, one.asked)
			said, ok := dayIn(mail.Text)
			if !ok || said.Before(from.UTC().Truncate(24*time.Hour)) || said.After(from.AddDate(0, 0, 1)) {
				t.Errorf("LCH-R3 told on %s the email names %s, want %s", date.WithYear(start), date.WithYear(said), date.WithYear(from))
			}
			for at, asks := range map[time.Time]bool{start: false, from.Add(-25 * time.Hour): false, from.Add(25 * time.Hour): true} {
				h.clock.Store(at.UnixNano())
				if a := h.as(h.ada, h.acme).get(rootOf(h.acme) + "/admin/forms"); asksTerms(a) != asks || !asks && a.status != http.StatusOK {
					t.Errorf("LCH-R5 %.1f days after she was told she is asked: %v, want %v (%d)", at.Sub(start).Hours()/24, !asks, asks, a.status)
				}
			}
		})
	}
}

// TestNobodyIsAskedWhoWasNotTold, however long the terms hold: the email comes first, and 30 days after it they are asked.
func TestNobodyIsAskedWhoWasNotTold(t *testing.T) { // LCH-R5, LCH-R3, E5
	t.Parallel()
	h, box := withMail(t)
	o := h.termsIn(-365, "Less is said.")
	h.hasOnly(h.ada, "2019-01-01")
	h.hasTerms(box, o)
	path := rootOf(h.acme) + "/admin/forms"
	must(t, h.as(h.ada, h.acme).get(path), http.StatusOK)
	h.later(50 * 24 * time.Hour)
	must(t, h.as(h.ada, h.acme).get(path), http.StatusOK)
	h.aMinute()
	mailTo(t, box, h.ada.Username, 1)
	h.later(29 * 24 * time.Hour)
	must(t, h.as(h.ada, h.acme).get(path), http.StatusOK)
	h.later(2 * 24 * time.Hour)
	if a := h.as(h.ada, h.acme).get(path); !asksTerms(a) {
		t.Errorf("LCH-R5 31 days after the email she is answered %d, want to be asked", a.status)
	}
}

// TestWhoCouldNotBeToldIsAskedAllTheSame: the mail server refuses her address each time, until it is given up. Everybody
// with an account has accepted the terms in force, so she is asked in the app from the same day as everybody else, who
// were told in the minute in which her address was tried first.
func TestWhoCouldNotBeToldIsAskedAllTheSame(t *testing.T) { // LCH-R5, LCH-AC5
	t.Parallel()
	for what, one := range map[string]struct{ ahead, asked int }{ // both in days from the start
		"40 days ahead": {40, 40},
		"a year late":   {-365, 30},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			const ada = "ada@people.example"
			h, box := withMail(t, &postbox.Box{Answer: func(m postbox.Mail) string {
				if slices.Contains(m.To, ada) {
					return "550 5.1.1 unknown"
				}
				return ""
			}})
			if h.ada.Username != ada {
				t.Fatalf("Ada is %s, so nobody is refused", h.ada.Username)
			}
			for _, who := range []access.User{h.ada, h.mia} {
				h.hasOnly(who, "2019-01-01")
			}
			start := h.now()
			h.getsTerms(box, h.termsIn(one.ahead, "Less is said."))
			mailTo(t, box, h.mia.Username, 1)
			for range store.SendTries {
				h.later(24 * time.Hour)
				h.behind.Round(t.Context())
				h.settled()
			}
			if n := len(lettersTo(box, ada)); n != 0 {
				t.Fatalf("she got %d emails, so this tests nothing", n)
			}
			from := start.AddDate(0, 0, one.asked)
			for at, asks := range map[time.Time]bool{from.Add(-25 * time.Hour): false, from.Add(25 * time.Hour): true} {
				h.clock.Store(at.UnixNano())
				for name, who := range map[string]access.User{"who could not be told": h.ada, "who was told": h.mia} {
					if a := h.as(who, h.acme).get(rootOf(h.acme) + "/admin/forms"); asksTerms(a) != asks || !asks && a.status != http.StatusOK {
						t.Errorf("LCH-R5 %.0f days after the start %s is asked: %v, want %v (%d)", at.Sub(start).Hours()/24, name, !asks, asks, a.status)
					}
				}
			}
			// The page is hers as it is anybody's.
			v := h.as(h.ada, h.acme)
			h.clock.Store(from.Add(26 * time.Hour).UnixNano())
			if page := v.get(v.root + "/admin/forms"); asksTerms(page) {
				must(t, v.lands(v.acceptsTerms(page)), http.StatusOK)
			}
		})
	}
}

// TestAnInviteIsReadBeforeTheNewTermsAreAccepted: its page is not of the app, and leads into it, where they are asked.
func TestAnInviteIsReadBeforeTheNewTermsAreAccepted(t *testing.T) { // LCH-AC5
	t.Parallel()
	h, _, _ := haveChanged(t)
	v := h.as(h.jon, h.acme)
	page := v.opens(h.linkInto(h.acme, h.jon.Username))
	if must(t, page, http.StatusOK); page.buttonOf("Join") == nil {
		t.Fatalf("LCH-AC5 the invite is no page to join by: %.300s", page.reads())
	}
	if a := v.lands(v.joinsBy(page)); !asksTerms(a) {
		t.Errorf("LCH-AC5 once he joined he is at %s (%d), and not asked", a.path, a.status)
	}
}

// TestWhoPaysEndsThePlanBeforeTheNewTermsAreAccepted: where plans are sold, the page of the plan and that of its bills stay
// open, which lead to its end; whatever buys or changes something asks.
func TestWhoPaysEndsThePlanBeforeTheNewTermsAreAccepted(t *testing.T) { // LCH-R5, LCH-R3, E5
	t.Parallel()
	box := postbox.Open(t)
	o := otherTerms{at(2027, 3, 25, 0, 0), "What you pay is said in fewer words."}
	c := aCounter(t, at(2027, 2, 20, 12, 0), func(d *hostedDeps) { d.sendsTo(box); o.gives(d) })
	c.aMinute()
	c.paysFor(stripetest.Good, "small")
	c.itIs(at(2027, 3, 28, 12, 0))
	c.takesOver()
	v := c.owner()
	for _, path := range []string{"/admin/plan", "/admin/plan/payment"} {
		must(t, v.get(v.root+path), http.StatusOK)
	}
	for _, path := range []string{"/admin/plan/choose", "/admin/plan/choose/" + c.product["big"], "/admin/plan/fix"} {
		if a := v.get(v.root + path); !asksTerms(a) {
			t.Errorf("LCH-AC5 %s is answered %d, to %q; want to be asked", path, a.status, a.to)
		}
	}
	if a := v.post(v.root+"/admin/plan/choose/"+c.product["big"], url.Values{}); !asksTerms(a) {
		t.Errorf("LCH-AC5 choosing a plan is answered %d, to %q; want to be asked", a.status, a.to)
	}
	_ = c.cancels(v)
	if there, end := c.unended(); there && end.IsZero() {
		t.Error("LCH-R5 the plan goes on after it was cancelled by one who didn't accept the new terms")
	}
}

var aFullDay = regexp.MustCompile(`(?:January|February|March|April|May|June|July|August|September|October|November|December) \d{1,2}, \d{4}`)

// dayIn is the first day that a text names with its year.
func dayIn(text string) (time.Time, bool) {
	for _, one := range aFullDay.FindAllString(text, -1) {
		if at, err := time.Parse("January 2, 2006", one); err == nil {
			return at, true
		}
	}
	return time.Time{}, false
}

// TestWhatTheEmailAboutTheNewTermsSays: what changes, from when, that one can leave free of charge, and the text in full.
func TestWhatTheEmailAboutTheNewTermsSays(t *testing.T) { // LCH-R5, LCH-R3, E5
	t.Parallel()
	h, box := withMail(t)
	h.waiting(box, "waits@people.example", hers) // who never opened their link
	o := h.termsIn(40, "What you pay is said in fewer words <b>&amp;</b>.")
	h.hasOnly(h.jon, o.version()) // has them
	h.getsTerms(box, o)
	mail := mailTo(t, box, h.ada.Username, 1)
	if !strings.Contains(strings.ToLower(mail.Subject), "terms") {
		t.Errorf("LCH-R5 the email is %q", mail.Subject)
	}
	mail.Says(t, date.WithYear(o.from), o.changed)
	mail.Says(t, "free of charge")
	saysInFull(t, mail, o)
	if links := mail.Page.Links(); !slices.Contains(links, site+"/terms") {
		t.Errorf("LCH-R5 the email leads to %q, want the terms among them", links)
	}
	for who, want := range map[string]int{h.ada.Username: 1, h.ben.Username: 1, h.mia.Username: 1, h.jon.Username: 0, "waits@people.example": 1} {
		if n := len(lettersTo(box, who)); n != want { // the one who waits has the email with their link
			t.Errorf("LCH-R5 %s got %d emails, want %d", who, n, want)
		}
	}
	// Whoever has it is told no more, at another look, start or night.
	n := len(newLetters(box))
	h.aMinute()
	h.getsTerms(box, o)
	h.later(24 * time.Hour)
	h.behind.Round(context.Background())
	h.settled()
	h.itIsTheDay(o)
	h.aMinute()
	if now := len(newLetters(box)); now != n {
		t.Errorf("LCH-R5 %d more emails went out", now-n)
	}
}

// saysInFull fails unless both versions of an email have every line of the terms, one after another. Whoever has to confirm
// their address finds the button for it before the long text, and not at its end.
func saysInFull(t *testing.T, mail postbox.Email, o otherTerms) {
	t.Helper()
	d := hostedDeps{cfg: config.Config{Hosted: runBySomebody(""), BaseURL: site}, texts: legalPages}
	if !o.from.IsZero() {
		o.gives(&d)
	}
	pages, err := d.texts(d.cfg)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, one := range strings.Split(pages[0].Text, "\n") {
		if one = strings.TrimSpace(strings.TrimPrefix(one, "- ")); len(one) > 30 {
			lines = append(lines, one)
		}
	}
	if len(lines) < 40 {
		t.Fatalf("the terms have %d lines, so this reads something else", len(lines))
	}
	mail.Says(t, lines...)
	const button = "Verify my email"
	for version, one := range map[string]struct{ all, button string }{"styled": {mail.Page.Text(), button}, "plain": {mail.Text, site + "/verify/"}} {
		if at := strings.Index(one.all, one.button); mail.Subject == "Verify your email" && (at < 0 || at > strings.Index(one.all, lines[0])) {
			t.Errorf("E20 in the %s version what confirms the address stands at %d, want it before the terms", version, at)
		}
	}
}

// ---- meanwhile ----

// openBefore are the pages of the app that somebody can use before they accept: to leave with what is theirs. An owner who
// is the only one first makes somebody else an owner or deletes the organization, and ends a plan before that. Every other
// one below /admin asks, also one that is added later.
var openBefore = []string{
	"GET /admin/login", "POST /admin/login", "POST /admin/logout",
	"GET /admin/account/delete", "POST /admin/account/delete",
	"GET /admin/organization/data", "POST /admin/organization/data", "GET /admin/organization/data/file",
	"GET /admin/organization/delete", "POST /admin/organization/delete", "POST /admin/organization/leave",
	"GET /admin/members", "POST /admin/members/{id}/role",
}

// TestEveryPageAsksForTheNewTermsButThoseToLeave, asked for by an owner who gives the ids of what is there: each that asks
// changes nothing, and each that is open answers as it does to one who has accepted them.
func TestEveryPageAsksForTheNewTermsButThoseToLeave(t *testing.T) { // LCH-AC5, LCH-R5, E5
	t.Parallel()
	inTime := func(accepted bool) func(w *twins) {
		return func(w *twins) {
			box := postbox.Open(t)
			o := w.termsIn(40, "Something is new.")
			w.getsTerms(box, o)
			w.itIsTheDay(o)
			if accepted {
				w.hasOnly(w.who, o.version())
			}
			w.hasOnly(w.mia, o.version()) // who prepares the files that the walk finds
			session, err := w.main.CreateSession(w.who, 24*time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			w.session = session
		}
	}
	open, w := twoApart(t, false, inTime(true)), twoApart(t, false, inTime(false))
	own := func(int, string) (string, string) { return "own", "as it is" }
	asked, went := 0, 0
	for _, route := range w.everyRoute() {
		method, path, _ := strings.Cut(route, " ")
		if !slices.Contains([]string{http.MethodGet, http.MethodPost, http.MethodHead}, method) || path == itsTerms {
			continue
		}
		goes := !strings.HasPrefix(path, "/admin") && path != approving
		for _, one := range openBefore {
			goes = goes || one == route || method == http.MethodHead && one == "GET "+path
		}
		if path == "/admin/login" || path == approving && method == http.MethodPost {
			continue // whoever is signed in is led on; and the page to answer from asks already
		}
		for n, c := range callsOfRoute(route) {
			what := fmt.Sprintf("%s, called for time %d", route, n+1)
			got := w.does(what, method, w.fill(c, route, own), rootOf(w.acme), "")
			if goes {
				went++
				if want := open.does(what, method, open.fill(c, route, own), rootOf(open.acme), ""); got.status != want.status || got.status != http.StatusOK && asksTerms(read(got.answer)) {
					t.Errorf("LCH-R5 %s is answered %d: %.200q; want %d, as to one who has accepted", what, got.status, bare(got.body), want.status)
				}
				continue
			}
			asked++
			if got.changed {
				t.Errorf("LCH-AC5 %s changed something before the terms were accepted:\n%s", what, got.rows)
			}
			if method == http.MethodHead {
				if got.status != http.StatusForbidden {
					t.Errorf("LCH-AC5 %s is answered %d", what, got.status)
				}
			} else if !asksTerms(read(got.answer)) {
				t.Errorf("LCH-AC5 %s is answered %d, to %q; want to be asked for the terms", what, got.status, got.to)
			}
		}
	}
	if asked < 80 || went < 40 {
		t.Errorf("only %d calls were to ask and %d to go on, so this tests little", asked, went)
	}
}

// read is an answer whose page can be asked for its buttons and words.
func read(a answer) answer {
	a.elements, a.words = readHTML(a.body)
	return a
}

// TestMeanwhileEverythingButThePagesGoesOn: what visitors send, a token, an app that was let in, and what anybody reads.
func TestMeanwhileEverythingButThePagesGoesOn(t *testing.T) { // LCH-R5, E5
	t.Parallel()
	h, box := withMail(t)
	o := h.termsIn(20, "Something is new.")
	h.getsTerms(box, o)
	h.later(29 * 24 * time.Hour)
	helper, given := h.connected(h.ada, h.acme)
	token := h.token(h.ada, h.acme)
	h.later(2 * 24 * time.Hour)
	if a := h.as(h.ada, h.acme).get(rootOf(h.acme) + "/admin/forms"); !asksTerms(a) {
		t.Fatalf("LCH-AC5 she is not asked, so this tests nothing: %d", a.status)
	}
	if a := h.browser().post("/f/zz-acme-f", url.Values{"email": {"ann@shop.example"}, "message": {"zz-meanwhile"}}); a.status >= 400 {
		t.Errorf("LCH-R5 a post to a form is answered %d", a.status)
	}
	if n := h.has(h.acme, "submissions", "zz-meanwhile"); n != 1 {
		t.Errorf("LCH-R5 the message is there %d times, want once", n)
	}
	if a := h.browser().post("/w/zz-acme-w", url.Values{"email": {"ann@shop.example"}}); a.status >= 400 {
		t.Errorf("LCH-R5 a sign-up for a waitlist is answered %d", a.status)
	}
	h.settled()
	h.sees(t, "a token, before the terms are accepted,", token, h.acme)
	if said := h.asks(token, "mark_read", map[string]any{"submission_id": "zz-acme-1", "read": true}); !strings.HasPrefix(said, "200 ") || strings.Contains(said, termsChanged) {
		t.Errorf("LCH-R5 an agent that does something is told %.300s", said)
	}
	h.sees(t, "an app, which renews its access,", helper.renews(given.Refresh).Access, h.acme)
	v := h.as(h.ada, h.acme)
	for _, path := range []string{"/terms", "/privacy", "/acceptable-use", "/data", "/healthz", "/static/app.css"} {
		must(t, v.get(path), http.StatusOK)
	}
}

// TestSomebodyLeavesWithoutAcceptingTheNewTerms: an owner takes everything along, hands over or deletes the organization,
// and deletes the account, from the links of the page that asks; a member deletes theirs, and has no file.
func TestSomebodyLeavesWithoutAcceptingTheNewTerms(t *testing.T) { // LCH-R5, LCH-R3, E5
	t.Parallel()
	const export, remove = "Export everything", "delete your account"
	question := func(t *testing.T, v *visitor) answer {
		t.Helper()
		asks := v.get(v.root + "/admin")
		if !asksTerms(asks) {
			t.Fatalf("LCH-AC5 they are not asked: %d", asks.status)
		}
		return plainly(must(t, v.lands(v.get(asks.link(t, remove))), http.StatusOK))
	}
	gone := func(t *testing.T, h *hosted, v *visitor, who access.User) {
		t.Helper()
		plainly(v.lands(v.press(question(t, v), deleteMine, typing{herPassword: theirPassphrase}))).saysAll(t, "LCH-R5", isDeleted)
		h.isGone("LCH-R5", who.Username)
	}
	t.Run("an owner deletes the organization first", func(t *testing.T) {
		t.Parallel()
		h, _, _ := haveChanged(t)
		v := h.as(h.ada, h.acme)
		asks := v.get(v.root + "/admin")
		if !asksTerms(asks) {
			t.Fatalf("LCH-AC5 she is not asked: %d", asks.status)
		}
		must(t, v.lands(v.get(asks.link(t, export))), http.StatusOK)
		if file := v.loads(v.makesFile(nil)); !strings.HasPrefix(file.body, "PK") || len(file.body) < 200 {
			t.Errorf("LCH-R5 the file of everything is %d bytes, beginning %.20q", len(file.body), file.body)
		}
		_ = v.removesIt(h.nameOf(h.acme))
		h.settled()
		h.isLeft(t, "LCH-R5 deleted by its owner", h.acme, false)
		v.root = ""
		gone(t, h, v, h.ada)
	})
	t.Run("an owner hands it over first", func(t *testing.T) {
		t.Parallel()
		h, _, _ := haveChanged(t)
		v := h.as(h.ada, h.acme)
		people := question(t, v)
		at := ""
		for _, one := range linksIn(people.body) {
			if strings.HasSuffix(one.attr("href"), "/admin/members") {
				at = one.attr("href")
			}
		}
		if at == "" {
			t.Fatalf("PAY-AC38 the question leads to no page of the members, but to %q", linkWords(people))
		}
		must(t, v.get(at), http.StatusOK)
		_ = v.setsRole(h.mia, "owner")
		areNow(t, "LCH-R5 the people", h.peopleOf(h.acme), "ada=owner mia=owner")
		gone(t, h, v, h.ada)
	})
	t.Run("a member", func(t *testing.T) {
		t.Parallel()
		h, _, _ := haveChanged(t)
		v := h.as(h.mia, h.acme)
		for _, path := range []string{"/admin/organization/data", "/admin/organization/data/file", "/admin/members", "/admin/organization/delete"} {
			if a := v.get(v.root + path); a.status < 400 {
				t.Errorf("LCH-R5 %s is answered %d to a member", path, a.status)
			}
		}
		gone(t, h, v, h.mia)
	})
}

// TestTheNewTermsWhenNothingCanBeRead: whether somebody has accepted them can't be told, so they are let in no further, and
// told of no missing page; and nothing leads on that wasn't kept.
func TestTheNewTermsWhenNothingCanBeRead(t *testing.T) { // LCH-AC5
	t.Parallel()
	h, _, o := haveChanged(t)
	v := h.as(h.ada, h.acme)
	page := v.get(v.root + "/admin/forms")
	if !asksTerms(page) {
		t.Fatalf("LCH-AC5 she is not asked, so this tests nothing: %d", page.status)
	}
	at, form := v.fills(page, onwards, typing{newTick: "on"})
	h.settled()
	main, q := dbfail.Keep(t, h.main.DB()), dbfail.Watch(t, h.main.DB())
	q.Each(t, func() {
		if a := v.get(v.root + "/admin/forms"); !asksTerms(a) && a.status < 500 {
			t.Errorf("LCH-AC5 with something that can't be read she is answered %d, to %q", a.status, a.to)
		}
		h.settled()
	}, func(string) { main.Back() })
	var sent answer
	q.Each(t, func() { sent = v.post(at, form); h.settled() }, func(refused string) {
		q.Unwatched(func() {
			has := strings.Contains(h.acceptedBy(h.ada), o.version())
			if sent.to != "" && !has || sent.to == "" && sent.status < 500 {
				t.Errorf("LCH-R5 without %s she is answered %d, to %q, and it is kept: %v", refused, sent.status, sent.to, has)
			}
			main.Back()
		})
	})
}

// ---- signing up ----

// TestTheTickIsForTheTermsAlone, and nothing is ticked before: the page about privacy is beside it, to be read.
func TestTheTickIsForTheTermsAlone(t *testing.T) { // LCH-R5, E20
	t.Parallel()
	h, box := withMail(t)
	aLabel := regexp.MustCompile(`(?s)<label\b.*?</label>`)
	v := h.browser()
	for where, one := range map[string]struct {
		page   answer
		button string
	}{
		"signing up":               {h.browser().get("/signup"), "Create account"},
		"signing up with mistakes": {v.lands(v.press(v.get("/signup"), "Create account", typing{"Email": "nobody", "Password": "short"})), "Create account"},
		"an invite":                {h.browser().opens(h.invited(box, h.as(h.ada, h.acme), ivy, "member")), "Create account and join"},
	} {
		form := one.page.buttonOf(one.button)
		name := form.fields[terms]
		if name == "" || form.values.Has(name) {
			t.Errorf("E20 at %s the box %q is %q, and sends %q without a tick", where, terms, name, form.values.Get(name))
		}
		beside := 0
		for _, link := range linksIn(mainOrAll(one.page).body) {
			if link.attr("href") == "/privacy" {
				beside++
			}
		}
		if beside != 1 {
			t.Errorf("E20 %s has %d links to the page about privacy beside its box, want one", where, beside)
		}
		for _, label := range aLabel.FindAllString(one.page.body, -1) {
			if strings.Contains(strings.ToLower(label), "privacy") {
				t.Errorf("E20 at %s one ticks for the page about privacy too: %q", where, label)
			}
		}
	}
}

// TestWhoeverIsNewHasTheTermsInFull in an email: by the one that confirms the address, each time it is sent, and after an
// invite, by which nothing else is sent.
func TestWhoeverIsNewHasTheTermsInFull(t *testing.T) { // LCH-R5, E20
	t.Parallel()
	h, box := withMail(t)
	const new = "new@people.example"
	v, _ := h.waiting(box, new, hers)
	h.later(2 * time.Minute)
	_ = v.lands(v.press(v.get("/verify"), "Send it again", nil))
	for n := range 2 {
		mail := mailTo(t, box, new, n+1)
		saysInFull(t, mail, otherTerms{})
		linkIn(t, mail)
	}
	link := h.invited(box, h.as(h.ada, h.acme), ivy, "member")
	ivys := h.browser()
	_ = ivys.lands(ivys.joinsBy(ivys.opens(link)))
	h.settled()
	letters := lettersTo(box, ivy)
	if len(letters) != 2 {
		t.Fatalf("E20 who came by an invite has %d emails, want the invite and the terms", len(letters))
	}
	saysInFull(t, letters[1].Open(t), otherTerms{})
	// Whoever has an account and joins gets none: they have them.
	jon := h.as(h.jon, h.acme)
	_ = jon.lands(jon.joinsBy(jon.opens(h.linkInto(h.acme, h.jon.Username))))
	h.settled()
	if n := len(lettersTo(box, h.jon.Username)); n != 0 {
		t.Errorf("E20 who had an account got %d emails as he joined", n)
	}
}

// TestWhoeverSignsUpMeanwhileAcceptsTheNewestTerms: they read those, are told of nothing and never asked.
func TestWhoeverSignsUpMeanwhileAcceptsTheNewestTerms(t *testing.T) { // LCH-R5
	t.Parallel()
	h, box := withMail(t)
	o := h.termsIn(40, "Something is new.")
	h.getsTerms(box, o)
	const new = "new@people.example"
	v, link := h.waiting(box, new, hers)
	saysInFull(t, mailTo(t, box, new, 1), o)
	_ = v.confirms(link, "Confirm", hers)
	h.aMinute()
	h.itIsTheDay(o)
	h.aMinute()
	who, err := h.main.GetUserByUsername(new)
	if err != nil {
		t.Fatal(err)
	}
	if got := h.acceptedBy(who); got != o.version() {
		t.Errorf("LCH-R5 they accepted %q, want %q", got, o.version())
	}
	if a := h.as(who, h.acme).get("/admin"); a.status != http.StatusOK || asksTerms(a) {
		t.Errorf("LCH-R5 on the day they are answered %d", a.status)
	}
	if n := len(lettersTo(box, new)); n != 1 {
		t.Errorf("LCH-R5 they got %d emails, want the one with their link", n)
	}
}

// ---- who helps, and a text of the operator's ----

// TestTheOwnersAreToldOfANewHelper, by its name, place and purpose, 30 days ahead, and the pages have it.
func TestTheOwnersAreToldOfANewHelper(t *testing.T) { // LCH-R3, E22
	t.Parallel()
	h, box := withMail(t)
	h.joinsAs(h.jon, h.acme, h.ada, service.Admin)
	h.becomes(h.ben, h.box, "owner")
	start := func(more ...config.Helper) {
		h.startsAgain(func(d *hostedDeps) {
			withApps(d)
			d.sendsTo(box)
			d.cfg.Hosted.Helpers = append(d.cfg.Hosted.Helpers, more...)
		})
		h.aMinute()
	}
	start()
	if n := len(newLetters(box)); n != 0 {
		t.Fatalf("E22 at the first start %d emails went out: nobody is new then", n)
	}
	h.later(time.Hour)
	added := config.Helper{Name: "Sample <b>Backups</b>", Place: "Fourthland", For: "a second place for our copies", Messages: true}
	start(added)
	for _, who := range []access.User{h.ada, h.ben} {
		mail := mailTo(t, box, who.Username, 1)
		mail.Says(t, added.Name)
		mail.Says(t, added.Place)
		mail.Says(t, added.For)
		mail.NeverSays(t, "Sample Servers")
		if day, ok := dayIn(mail.Text); !ok || day.Before(h.now().AddDate(0, 0, 29)) || day.After(h.now().AddDate(0, 0, 61)) {
			t.Errorf("LCH-R3 on %s the email says that it begins on %s, want 30 days ahead", date.WithYear(h.now()), date.WithYear(day))
		}
		if links := mail.Page.Links(); !slices.Contains(links, site+"/data") {
			t.Errorf("E22 the email leads to %q, want the page with the list among them", links)
		}
	}
	for _, path := range []string{"/privacy", "/data"} {
		h.legalPage(path).saysAll(t, "E22", added.Name+" ("+added.Place+")")
	}
	start(added)
	start() // it was put back, which is nothing to tell
	start(added)
	for who, want := range map[string]int{h.ada.Username: 1, h.ben.Username: 1, h.mia.Username: 0, h.jon.Username: 0} {
		if n := len(lettersTo(box, who)); n != want {
			t.Errorf("E22 %s has %d emails, want %d: each owner one, and nobody else", who, n, want)
		}
	}
}

// TestATextOfTheOperatorsGoesOut as it was written, by the service that runs, with nothing in it taken for markup.
func TestATextOfTheOperatorsGoesOut(t *testing.T) { // LCH-R3
	t.Parallel()
	h, box := withMail(t)
	const subject, says = "Fewer forms from May 1", "From May 1 the plan has fewer forms.\n\n<script>alert(1)</script> **stays** as it is: https://forms.example/terms"
	if n, already, err := h.main.Tell(service.Telling{Subject: subject, Text: says}); n != 2 || already || err != nil {
		t.Fatalf("LCH-R3 it is for %d people, %v, %v; want the two owners", n, already, err)
	}
	h.aMinute()
	for _, who := range []access.User{h.ada, h.ben} {
		mail := mailTo(t, box, who.Username, 1)
		if mail.Subject != subject {
			t.Errorf("LCH-R3 the email is %q, want %q", mail.Subject, subject)
		}
		mail.Says(t, "From May 1 the plan has fewer forms.", "<script>alert(1)</script> **stays** as it is:")
		if strings.Contains(mail.HTML, "<script") {
			t.Error("LCH-R3 something of the text is markup")
		}
	}
	if n := len(lettersTo(box, h.mia.Username)); n != 0 {
		t.Errorf("LCH-R3 a member got %d emails", n)
	}
}

// ---- an install ----

// TestAnInstallAsksForNoTerms: whoever runs one has none of ours.
func TestAnInstallAsksForNoTerms(t *testing.T) { // LCH-R5, ORG-AC29
	t.Parallel()
	r, s := testRouter(t)
	in := admin(t, r)
	must(t, in.post(itsTerms, url.Values{"terms": {"on"}, "version": {termsNow}}), http.StatusNotFound)
	for _, path := range []string{"/admin", "/admin/forms", "/admin/account"} {
		in.lands(in.get(path)).saysNone(t, "LCH-R5", termsChanged, "terms")
	}
	if n := value(t, s.DB(), "SELECT count(*) FROM sqlite_master WHERE name LIKE '%terms%' OR name LIKE '%telling%'"); n != "0" {
		t.Errorf("LCH-R5 an install has %s tables for it", n)
	}
}
