package main

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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

	with []string // the pages that are part of the terms and changed with them, by their addresses
}

func (o otherTerms) version() string { return o.from.Format("2006-01-02") }

// sentence stands in this version of a page alone.
func (o otherTerms) sentence(path string) string {
	return "This sentence of " + path + " is of the version " + o.version() + "."
}

// gave are the pages that a version gave a new text: the terms, and what changed with them.
func (o otherTerms) gave(pages []legal.Page) (all []legal.Page) {
	for _, one := range pages {
		if one.Path == "/terms" || slices.Contains(o.with, one.Path) {
			all = append(all, one)
		}
	}
	return all
}

// gives has the service start with them in the place of those of the program.
func (o otherTerms) gives(d *hostedDeps) {
	d.texts = func(cfg config.Config) ([]legal.Page, error) {
		pages, err := legalPages(cfg)
		if err != nil {
			return nil, err
		}
		o.puts(pages)
		return pages, nil
	}
}

// puts writes this version into the pages that it changed.
func (o otherTerms) puts(pages []legal.Page) {
	for i := range pages {
		p := &pages[i]
		if p.Path != "/terms" && !slices.Contains(o.with, p.Path) {
			continue
		}
		p.Version, p.From, p.Day, p.Changed = o.version(), o.from, date.WithYear(o.from), o.changed
		p.Text = strings.Replace(p.Text, "\n\nFrom ", "\n\n"+o.sentence(p.Path)+"\n\nFrom ", 1)
		p.HTML = template.HTML("<p>"+o.sentence(p.Path)+"</p>\n") + p.HTML
	}
}

// legalWords are the words of a page as somebody reads them, a line for each block.
func legalWords(t *testing.T, page legal.Page) string {
	t.Helper()
	read, err := postbox.Parse("<body>" + string(page.HTML) + "</body>")
	if err != nil {
		t.Fatal(err)
	}
	return read.Text()
}

// termsIn are terms that hold from the day that many days ahead.
func (h *hosted) termsIn(days int, changed string) otherTerms {
	return otherTerms{from: h.now().UTC().AddDate(0, 0, days).Truncate(24 * time.Hour), changed: changed}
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
	// Its words begin so, and may go on with the other pages that changed.
	for words := range page.buttonOf(onwards).fields {
		if strings.HasPrefix(words, newTick) {
			return v.press(page, onwards, typing{words: "on"})
		}
	}
	v.t.Fatalf("LCH-R5 the page that asks has no box %q: %.300q", newTick, page.reads())
	return answer{}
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
		ways := "You don't agree? Delete your account."
		if one.owns {
			ways = "You don't agree? Export everything or delete your account."
		}
		page.saysAll(t, "Q1 terms.changed "+who, ways)
		if page.hasLink("Export everything") != one.owns || !page.hasLink(wayToDelete(page)) {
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

// wayToDelete is what the link to delete one's account says on the page that asks: it begins the sentence, or stands in it.
func wayToDelete(asks answer) string {
	if asks.hasLink("Export everything") {
		return "delete your account"
	}
	return "Delete your account"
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
	// The browser is where the mistake is, as at sign-up, and nowhere before there was one.
	theBox := regexp.MustCompile(`<input\b[^>]*\bname="terms"[^>]*>`)
	for when, one := range map[string]struct {
		page answer
		is   bool
	}{"at first": {v.get(wanted), false}, "after the mistake": {again, true}} {
		if tag := theBox.FindString(one.page.body); tag == "" || strings.Contains(tag, "autofocus") != one.is {
			t.Errorf("LCH-R5 %s the box is %q; want the focus on it: %v", when, tag, one.is)
		}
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
	o := otherTerms{from: at(2027, 3, 25, 0, 0), changed: "What you pay is said in fewer words."}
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

// saysInFull fails unless both versions of an email have every line of the terms, and of each page that changed with them,
// one after another: the styled one as the page has it, and the plain one as its plain text. Whoever has to confirm their
// address finds the button for it before the long text, and not at its end.
func saysInFull(t *testing.T, mail postbox.Email, o otherTerms) {
	t.Helper()
	pages, err := legalPages(config.Config{Hosted: runBySomebody(""), BaseURL: site})
	if err != nil {
		t.Fatal(err)
	}
	if !o.from.IsZero() {
		o.puts(pages)
	}
	// Where a link leads stands behind its words in the plain text, and in the link itself in the styled one.
	bare := func(s string) string {
		return strings.Join(strings.Fields(whereItLeads.ReplaceAllString(s, "")), " ")
	}
	const button = "Verify my email"
	for version, one := range map[string]struct {
		all, button string
		of          func(legal.Page) string
	}{
		"styled": {mail.Page.Text(), button, func(p legal.Page) string { return legalWords(t, p) }},
		"plain":  {mail.Text, site + "/verify/", func(p legal.Page) string { return p.Text }},
	} {
		if at := strings.Index(one.all, one.button); mail.Subject == "Verify your email" && (at < 0 || at > strings.Index(one.all, beginsWith(one.of(pages[0])))) {
			t.Errorf("E20 in the %s version what confirms the address stands at %d, want it before the terms", version, at)
		}
		rest, whole := bare(one.all), 0
		for _, page := range o.gave(pages) {
			after, lines := rest, 0
			for _, line := range strings.Split(one.of(page), "\n") {
				line = bare(strings.TrimPrefix(strings.TrimSpace(line), "- "))
				if len(line) <= 30 {
					continue
				}
				lines++
				_, next, found := strings.Cut(after, line)
				if !found {
					t.Errorf("LCH-R5 the %s version of the email %q does not have this of %s, after what comes before it: %.200q", version, mail.Subject, page.Path, line)
					break
				}
				after = next
			}
			whole += lines
		}
		if whole < 40 {
			t.Fatalf("the texts have %d lines, so this reads something else", whole)
		}
	}
}

// whereItLeads is what the plain text has behind the words of a link.
var whereItLeads = regexp.MustCompile(`\s*\(https?://[^\s()]*\)`)

// beginsWith is the first long line of a text.
func beginsWith(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if len(line) > 30 {
			return line
		}
	}
	return text
}

// TestWhatChangedWithTheTermsIsToldAndAskedForToo: "Acceptable use" and "Who is responsible for the data" are part of the
// terms. The email has the new text in full of each that changed, and the page that asks leads to it; what stayed as it was
// is in neither. Who skipped a version is told of what that one changed too.
func TestWhatChangedWithTheTermsIsToldAndAskedForToo(t *testing.T) { // LCH-R5, LCH-R3
	t.Parallel()
	const use, data, privacy = "/acceptable-use", "/data", "/privacy"
	for what, one := range map[string]struct {
		with []string
		says string // of the pages that are part of the terms
	}{
		"the terms alone":                 {},
		"what is not acceptable":          {[]string{use}, "Part of the terms, and new as well: Acceptable use."},
		"who is responsible for the data": {[]string{data}, "Part of the terms, and new as well: Who is responsible for the data."},
		"all three":                       {[]string{use, data}, "Part of the terms, and new as well: Acceptable use, Who is responsible for the data."},
	} {
		with := one.with
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h, box := withMail(t)
			o := h.termsIn(40, "Something is new.")
			o.with = with
			h.getsTerms(box, o)
			mail := mailTo(t, box, h.ada.Username, 1)
			saysInFull(t, mail, o)
			h.itIsTheDay(o)
			page := h.as(h.ada, h.acme).get(rootOf(h.acme) + "/admin")
			if !asksTerms(page) {
				t.Fatalf("LCH-AC5 she is not asked: %d", page.status)
			}
			if words := mainOrAll(page).reads(); strings.Contains(words, "new as well") != (one.says != "") || !strings.Contains(words, one.says) {
				t.Errorf("LCH-R5 the page that asks says %q, want %q in it, or nothing of other pages", words, one.says)
			}
			links := hrefs(mainOrAll(page), "")
			for _, path := range []string{use, data, privacy} {
				is := slices.Contains(with, path)
				if slices.Contains(links, path) != is {
					t.Errorf("LCH-R5 the page that asks leads to %q; %s among them: want %v", links, path, is)
				}
				if said := o.sentence(path); !is && strings.Contains(mail.Text, said) {
					t.Errorf("LCH-R5 the email has %q, which did not change", said)
				}
			}
			if !slices.Contains(links, "/terms") {
				t.Errorf("LCH-R5 the page that asks leads to %q, want the terms among them", links)
			}
		})
	}
	t.Run("a version was skipped", func(t *testing.T) {
		t.Parallel()
		h, box := withMail(t)
		first := h.termsIn(40, "What may not be sent is said more clearly.")
		first.with = []string{use}
		h.getsTerms(box, first)
		h.itIsTheDay(first)
		if mia := h.as(h.mia, h.acme); mia.lands(mia.acceptsTerms(mia.get(mia.root+"/admin"))).status != http.StatusOK {
			t.Fatal("LCH-AC5 the member can't go on")
		}
		// The newest text of the use is still that of the first change.
		next := h.termsIn(40, "What you pay is said in fewer words.")
		h.getsTerms(box, next, func(d *hostedDeps) {
			d.texts = func(cfg config.Config) ([]legal.Page, error) {
				pages, err := legalPages(cfg)
				if err == nil {
					first.puts(pages)
					next.puts(pages)
				}
				return pages, err
			}
		})
		h.itIsTheDay(next)
		for who, one := range map[string]struct {
			user access.User
			is   bool
		}{"who accepted neither": {h.ada, true}, "who accepted the first": {h.mia, false}} {
			mail := mailTo(t, box, one.user.Username, 2)
			if has := strings.Contains(mail.Text, first.sentence(use)); has != one.is {
				t.Errorf("LCH-R5 the second email to %s has the other page: %v, want %v", who, has, one.is)
			}
			page := h.as(one.user, h.acme).get(rootOf(h.acme) + "/admin")
			if has := slices.Contains(hrefs(mainOrAll(page), ""), use); !asksTerms(page) || has != one.is {
				t.Errorf("LCH-R5 %s is asked %v and led to the other page %v, want %v", who, asksTerms(page), has, one.is)
			}
		}
	})
}

// TestThePageNamesTheDayThatTheEmailNamed to this person: the day of the text, or a later one for whoever was told late,
// also where the email was on its way as a day ended.
func TestThePageNamesTheDayThatTheEmailNamed(t *testing.T) { // LCH-R5, LCH-AC5
	t.Parallel()
	for what, one := range map[string]struct {
		ahead int           // days, from the start to the day of the text
		at    time.Duration // the email is written so long after midnight
		takes time.Duration // the mail server
	}{
		"in time": {40, 0, 0}, "in time, right after midnight": {40, time.Second / 2, 0},
		"too late, over midnight":            {-365, -time.Minute, 2 * time.Minute},
		"too late, a second before midnight": {-365, -time.Second, 0}, "too late, half a second before it": {-365, -time.Second / 2, 0},
		"too late, at midnight": {-365, 0, 0}, "too late, a nanosecond after it": {-365, 1, 0},
		"too late, half a second after it": {-365, time.Second / 2, 0}, "too late, nearly a second after it": {-365, time.Second - 1, 0}, "too late, a second after it": {-365, time.Second, 0},
		"too late, at noon": {-365, 12 * time.Hour, 0},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			var passes atomic.Pointer[func()]
			h, box := withMail(t, &postbox.Box{Answer: func(m postbox.Mail) string {
				if goes := passes.Load(); goes != nil && slices.Contains(m.To, "ada@people.example") {
					(*goes)()
				}
				return ""
			}})
			h.hasOnly(h.ada, "2019-01-01")
			h.clock.Store(h.now().UTC().Truncate(24 * time.Hour).Add(24*time.Hour + one.at).UnixNano())
			slow := func() { h.clock.Add(int64(one.takes)) }
			passes.Store(&slow)
			h.getsTerms(box, h.termsIn(one.ahead, "Less is said."))
			mail := mailTo(t, box, h.ada.Username, 1)
			from, ok := dayIn(mail.Text)
			if !ok {
				t.Fatalf("LCH-R5 the email names no day: %.300s", mail.Text)
			}
			passes.Store(nil)
			v, wanted := h.as(h.ada, h.acme), rootOf(h.acme)+"/admin/forms"
			h.clock.Store(from.Add(-time.Second).UnixNano())
			if early := v.get(wanted); early.status != http.StatusOK {
				t.Errorf("LCH-R5 the email said %s, and a second before that day she is answered %d, on a page that says %.120q", date.WithYear(from), early.status, plainly(early).reads())
			}
			h.clock.Store(from.UnixNano())
			page := v.get(wanted)
			if !asksTerms(page) {
				t.Fatalf("LCH-AC5 the email said %s, and on that day she is answered %d", date.WithYear(from), page.status)
			}
			page.saysAll(t, "LCH-R5", "They hold from "+date.Day(from))
		})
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
	"GET /admin/organization", // where "Leave" stands
}

// TestEveryPageAsksForTheNewTermsButThoseToLeave, asked for by an owner who gives the ids of what is there: each that asks
// changes nothing, and each that is open answers as it does to one who has accepted them.
func TestEveryPageAsksForTheNewTermsButThoseToLeave(t *testing.T) { // LCH-AC5, LCH-R5, E5
	t.Parallel()
	everyPageAsks(t, false)
}

// TestEveryPageOfASuspendedOrganizationAsksForTheNewTermsFirst: only who has accepted them reads that it is suspended,
// but for the pages to leave, which answer as they do to one who has.
func TestEveryPageOfASuspendedOrganizationAsksForTheNewTermsFirst(t *testing.T) { // LCH-AC5, LCH-R14, E5, E6
	t.Parallel()
	everyPageAsks(t, true)
}

func everyPageAsks(t *testing.T, suspended bool) {
	t.Helper()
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
			if suspended {
				w.suspends(w.acme)
			}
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

// TestInASuspendedOrganizationTheNewTermsComeFirst, once, for who is in another one too; then she reads that it is
// suspended, and the other one is open.
func TestInASuspendedOrganizationTheNewTermsComeFirst(t *testing.T) { // LCH-AC5, LCH-AC11, LCH-R14
	t.Parallel()
	for _, first := range []string{"the suspended one", "the open one"} {
		t.Run("at "+first+" first", func(t *testing.T) {
			t.Parallel()
			h, _, o := haveChanged(t)
			h.suspends(h.acme)
			name := h.nameOf(h.acme)
			mia := h.as(h.mia, h.acme)
			there, other := rootOf(h.acme)+"/admin/forms", rootOf(h.box)+"/admin/forms"
			if first == "the open one" {
				there, other = other, there
			}
			isAsItIs := func(when, path string, a answer) {
				t.Helper()
				suspended := strings.HasPrefix(path, rootOf(h.acme))
				if isSuspendedPage(a, name) != suspended || !suspended && a.status != http.StatusOK {
					t.Errorf("LCH-AC11 %s %s is answered %d: %.200q", when, path, a.status, saidBy(a))
				}
			}
			for _, path := range []string{there, other} {
				if a := mia.get(path); !asksTerms(a) || strings.Contains(saidBy(a), "suspended") {
					t.Errorf("LCH-AC5 before she accepted, %s is answered %d: %.200q", path, a.status, saidBy(a))
				}
			}
			isAsItIs("where she wanted to go,", there, mia.lands(mia.acceptsTerms(mia.get(there))))
			isAsItIs("after that", other, mia.get(other))
			isAsItIs("in another browser", there, h.as(h.mia, h.acme).get(there))
			if got, want := h.acceptedBy(h.mia), areBoth(termsNow, o.version()); got != want {
				t.Errorf("LCH-R5 she accepted %q, want %q", got, want)
			}
			h.restores(h.acme)
			for _, path := range []string{there, other} {
				must(t, mia.get(path), http.StatusOK)
			}
		})
	}
}

// TestSomebodyLeavesASuspendedOrganizationWithoutAcceptingTheNewTerms: neither page stands in the way of the other, until
// they are out with what is theirs and their account is deleted.
func TestSomebodyLeavesASuspendedOrganizationWithoutAcceptingTheNewTerms(t *testing.T) { // LCH-R5, LCH-R14, E5, E6
	t.Parallel()
	begins := func(t *testing.T, who func(h *hosted) access.User) (h *hosted, v *visitor, asks answer) {
		t.Helper()
		h, _, _ = haveChanged(t)
		h.suspends(h.acme)
		v = h.as(who(h), h.acme)
		if asks = v.get(v.root + "/admin"); !asksTerms(asks) {
			t.Fatalf("LCH-AC5 they are not asked: %d", asks.status)
		}
		return h, v, asks
	}
	deletes := func(t *testing.T, h *hosted, v *visitor, who access.User, at string) {
		t.Helper()
		if got := h.acceptedBy(who); got != termsNow {
			t.Errorf("LCH-R5 on the way out they accepted %q", got)
		}
		page := plainly(must(t, v.lands(v.get(at)), http.StatusOK))
		plainly(v.lands(v.press(page, deleteMine, typing{herPassword: theirPassphrase}))).saysAll(t, "LCH-R5", isDeleted)
		h.isGone("LCH-R5", who.Username)
	}
	t.Run("the owner", func(t *testing.T) {
		t.Parallel()
		h, v, asks := begins(t, func(h *hosted) access.User { return h.ada })
		must(t, v.lands(v.get(asks.link(t, "Export everything"))), http.StatusOK)
		if file := v.loads(v.makesFile(nil)); !strings.HasPrefix(file.body, "PK") || len(file.body) < 200 {
			t.Errorf("LCH-R14 the file of everything is %d bytes, beginning %.20q", len(file.body), file.body)
		}
		_ = v.removesIt(h.nameOf(h.acme))
		h.settled()
		h.isLeft(t, "LCH-R14 deleted by its owner", h.acme, false)
		v.root = ""
		deletes(t, h, v, h.ada, "/admin/account/delete")
	})
	t.Run("a member leaves it, and deletes the account", func(t *testing.T) {
		t.Parallel()
		h, v, _ := begins(t, func(h *hosted) access.User { return h.mia })
		closed := plainly(v.get(v.root + "/admin/organization")) // where "Leave" stands
		if !isSuspendedPage(closed, acmeName) {
			t.Fatalf("LCH-R14 the page to leave from is answered %d: %.200q", closed.status, saidBy(closed))
		}
		if closed.buttonOf("Leave "+acmeName) == nil {
			t.Fatalf("LCH-R14 the closed page has no way to leave: %.300q", saidBy(closed))
		}
		question := plainly(must(t, v.press(closed, "Leave "+acmeName, nil), http.StatusOK))
		led := v.press(question, "Leave", nil)
		areNow(t, "LCH-R14 the people", h.peopleOf(h.acme), "ada=owner")
		if a := v.lands(led); !asksTerms(a) { // in the other one, which is open
			t.Errorf("LCH-AC5 out of it she is at %s (%d), want to be asked in the other one", a.path, a.status)
		}
		deletes(t, h, v, h.mia, rootOf(h.box)+"/admin/account/delete")
	})
	t.Run("a member deletes the account at once", func(t *testing.T) {
		t.Parallel()
		h, v, asks := begins(t, func(h *hosted) access.User { return h.mia })
		deletes(t, h, v, h.mia, asks.link(t, wayToDelete(asks)))
		areNow(t, "LCH-R14 the people", h.peopleOf(h.acme), "ada=owner")
	})
}

// TestTheOwnersOfASuspendedOrganizationAreTold of new terms as everybody with an account, and of a text of the operator's.
func TestTheOwnersOfASuspendedOrganizationAreTold(t *testing.T) { // LCH-R5, LCH-R3, LCH-R14
	t.Parallel()
	h, box := withMail(t)
	h.suspends(h.acme)
	h.aMinute()
	o := h.termsIn(40, "Something is new.")
	h.getsTerms(box, o)
	if n, already, err := h.main.Tell(service.Telling{Subject: "zz-Fewer forms", Text: "zz-words"}); n != 2 || already || err != nil {
		t.Fatalf("LCH-R3 the text is for %d people, %v, %v; want the two owners", n, already, err)
	}
	h.aMinute()
	for name, one := range map[string]struct {
		who   access.User
		texts int
	}{"its owner": {h.ada, 1}, "its member": {h.mia, 0}, "the owner of another": {h.ben, 1}} {
		terms, texts := 0, 0
		for _, mail := range lettersTo(box, one.who.Username) {
			switch subject := mail.Open(t).Subject; {
			case strings.HasPrefix(subject, "Our terms change"):
				terms++
			case subject == "zz-Fewer forms":
				texts++
			}
		}
		if terms != 1 || texts != one.texts {
			t.Errorf("LCH-R14 %s has %d emails of the terms and %d of the text, want 1 and %d", name, terms, texts, one.texts)
		}
	}
}

// TestWhatIsKnownOfAnAcceptanceIsNeverTooOld: the service reads once that somebody accepted, and goes by it. It is of one
// account, and a start with a copy from before knows only what is in that. The rest is in internal/hosted/terms_kept_test.go.
func TestWhatIsKnownOfAnAcceptanceIsNeverTooOld(t *testing.T) { // LCH-R5, LCH-AC5
	t.Parallel()
	t.Run("a copy from before is put back", func(t *testing.T) {
		t.Parallel()
		h, box, o := haveChanged(t)
		before := dbfail.Keep(t, h.main.DB())
		v := h.as(h.ada, h.acme)
		must(t, v.lands(v.acceptsTerms(v.get(v.root+"/admin"))), http.StatusOK)
		must(t, v.get(v.root+"/admin"), http.StatusOK) // by now it is known
		h.settled()
		before.Back() // which a restore does while the service stands still
		h.hasTerms(box, o)
		if a := h.as(h.ada, h.acme).get(rootOf(h.acme) + "/admin"); !asksTerms(a) {
			t.Errorf("LCH-R5 by the copy she accepted %q, and she is answered %d, want to be asked", h.acceptedBy(h.ada), a.status)
		}
	})
	t.Run("the account is made again", func(t *testing.T) {
		t.Parallel()
		h, _, o := haveChanged(t)
		email := h.jon.Username
		v := h.as(h.jon, h.acme)
		_ = v.lands(v.acceptsTerms(v.get("/admin")))
		_ = v.get("/admin")
		if err := h.main.DeleteUser(h.jon.ID); err != nil {
			t.Fatal(err)
		}
		again, err := h.main.CreateAccount(email, theirPassphrase, termsNow)
		if err != nil {
			t.Fatal(err)
		}
		h.aMinute() // tells whoever has not accepted them
		h.later(32 * 24 * time.Hour)
		if a := h.as(again, h.acme).get("/admin"); !asksTerms(a) {
			t.Errorf("LCH-R5 the new account with the address of one that had accepted %s has %q, and is answered %d, want to be asked", o.version(), h.acceptedBy(again), a.status)
		}
	})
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
	const export = "Export everything"
	question := func(t *testing.T, v *visitor) answer {
		t.Helper()
		asks := v.get(v.root + "/admin")
		if !asksTerms(asks) {
			t.Fatalf("LCH-AC5 they are not asked: %d", asks.status)
		}
		return plainly(must(t, v.lands(v.get(asks.link(t, wayToDelete(asks)))), http.StatusOK))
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
	t.Run("a member leaves the organization first", func(t *testing.T) {
		t.Parallel()
		h, _, _ := haveChanged(t)
		v := h.as(h.mia, h.acme)
		if a := v.get(v.root + "/admin"); !asksTerms(a) {
			t.Fatalf("LCH-AC5 she is not asked: %d", a.status)
		}
		must(t, v.get(v.root+"/admin/organization"), http.StatusOK)
		_ = v.leaves()
		areNow(t, "LCH-R5 the people", h.peopleOf(h.acme), "ada=owner")
		if got := h.acceptedBy(h.mia); got != termsNow {
			t.Errorf("LCH-R5 by leaving she accepted %q", got)
		}
	})
	t.Run("somebody signs out", func(t *testing.T) { // who may be in with another account
		t.Parallel()
		h, _, _ := haveChanged(t)
		for who, v := range map[string]*visitor{"an owner": h.as(h.ada, h.acme), "a member": h.as(h.mia, h.acme)} {
			page := v.get(v.root + "/admin")
			if !asksTerms(page) || page.buttonOf("Sign out") == nil {
				t.Errorf("LCH-AC5 %s is asked: %v, on a page without \"Sign out\"", who, asksTerms(page))
				continue
			}
			_ = v.lands(v.press(page, "Sign out", nil))
			if a := v.lands(v.get(v.root + "/admin")); a.buttonOf("Sign in") == nil {
				t.Errorf("LCH-AC5 %s is at %s (%d) after signing out, want to sign in", who, a.path, a.status)
			}
		}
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

// drawn is a piece of the words of an email, with the style that it has by itself or by what it stands in.
type drawn struct {
	words, size, colour, weight string
	dark                        string // the class of what gives the colour, which the dark one goes by
	inside                      []*postbox.Page
}

// drawnIn are the pieces below an element, in reading order.
func drawnIn(p *postbox.Page, as drawn) (all []drawn) {
	if p.Name == "" {
		if as.words = strings.Join(strings.Fields(p.Data), " "); as.words != "" {
			all = append(all, as)
		}
		return all
	}
	switch p.Name {
	case "head", "style":
		return nil
	case "h1", "h2", "h3", "strong", "b":
		as.weight = "bold"
	}
	for _, one := range strings.Split(p.Attrs["style"], ";") {
		name, value, _ := strings.Cut(strings.ReplaceAll(strings.ToLower(one), " ", ""), ":")
		switch name {
		case "font-size":
			as.size = value
		case "font":
			as.size, _, _ = strings.Cut(value, "/")
		case "font-weight":
			as.weight = value
		case "color":
			as.colour, as.dark = value, p.Attrs["class"]
		}
	}
	as.inside = append(slices.Clip(as.inside), p)
	for _, kid := range p.Kids {
		all = append(all, drawnIn(kid, as)...)
	}
	return all
}

// TestTheTermsInAnEmailAreDrawnAsAText, as the page has them, in the email that tells of a change, in the one that confirms
// an address and in the copy after an invite: apart from what the email says itself by a rule above them, in the size and
// colour of a text to read, with headings, lists and links. The plain version has the text as a file would.
func TestTheTermsInAnEmailAreDrawnAsAText(t *testing.T) { // LCH-R5, E20
	t.Parallel()
	h, box := withMail(t)
	pages, err := legalPages(config.Config{Hosted: runBySomebody(""), BaseURL: site})
	if err != nil {
		t.Fatal(err)
	}
	invite := h.browser()
	_ = invite.lands(invite.joinsBy(invite.opens(h.linkInto(h.acme, ivy))))
	h.waiting(box, "new@people.example", hers)
	o := h.termsIn(40, "What you pay is said in fewer words.")
	h.getsTerms(box, o)
	changed := slices.Clone(pages)
	o.puts(changed)
	asPage, err := postbox.Parse("<body>" + string(pages[0].HTML) + "</body>")
	if err != nil {
		t.Fatal(err)
	}
	headings, items := asPage.All("h2"), asPage.All("li")
	if len(headings) < 5 || len(items) < 3 {
		t.Fatalf("the terms have %d headings and %d points, so this reads something else", len(headings), len(items))
	}
	for what, one := range map[string]struct {
		mail postbox.Email
		text string
	}{
		"the change":    {mailTo(t, box, h.ada.Username, 1), changed[0].Text},
		"a new address": {mailTo(t, box, "new@people.example", 1), pages[0].Text},
		"an invite":     {mailTo(t, box, ivy, 1), pages[0].Text},
	} {
		if !strings.Contains(one.mail.Text, strings.TrimSpace(one.text)) {
			t.Errorf("LCH-R5 in the plain version of %s the terms are not the text, line for line", what)
		}
		all := drawnIn(one.mail.Page, drawn{})
		is := func(words string) (found []drawn) {
			for _, piece := range all {
				if piece.words == words {
					found = append(found, piece)
				}
			}
			return found
		}
		var missing []string
		for _, heading := range headings {
			found := is(heading.Text())
			if len(found) != 1 || !slices.Contains([]string{"bold", "600", "650", "700"}, found[0].weight) || !slices.Contains([]string{"h2", "h3"}, lastBlock(found[0])) {
				missing = append(missing, heading.Text())
			}
		}
		if len(missing) > 0 {
			t.Errorf("LCH-R5 in the email of %s these are no headings in bold, once each: %q", what, missing)
		}
		if n := len(one.mail.Page.All("li")); n != len(items) {
			t.Errorf("LCH-R5 the email of %s has %d points of a list, and the terms %d", what, n, len(items))
		}
		// Every word of a paragraph and of a point.
		texts := 0
		for _, piece := range all {
			if at := lastBlock(piece); len(piece.words) < 30 || at != "li" && !strings.Contains(strings.Join(strings.Fields(one.text), " "), piece.words) {
				continue
			}
			texts++
			link := piece.inside[len(piece.inside)-1].Name == "a"
			if piece.size != "15px" || !link && (piece.colour != "#102a3b" || !slices.Contains(strings.Fields(piece.dark), "i")) {
				t.Errorf("LCH-R5 in the email of %s %.60q is drawn in %s and %s (dark by the class %q), want 15px in the colour of the text", what, piece.words, piece.size, piece.colour, piece.dark)
				break
			}
		}
		if texts < 20 {
			t.Errorf("LCH-R5 the email of %s has %d pieces of the terms, so this looks at little", what, texts)
		}
		// The rule stands above the terms, and all else that the email says before it.
		ruled := false
		for _, el := range one.mail.Page.All() {
			if words := el.Text(); strings.Contains(strings.ReplaceAll(strings.ToLower(el.Attrs["style"]), " ", ""), "border-top:") || el.Name == "hr" {
				ruled = ruled || el.Name == "hr" || strings.Contains(words, headings[0].Text()) && strings.Contains(words, headings[len(headings)-1].Text()) && !strings.Contains(words, one.mail.Page.All("h1")[0].Text()+"\n")
			}
		}
		if !ruled {
			t.Errorf("LCH-R5 in the email of %s no rule stands above the terms", what)
		}
		for _, to := range one.mail.Page.Links() {
			if !strings.HasPrefix(to, "https://") && !strings.HasPrefix(to, "mailto:") {
				t.Errorf("LCH-R5 the email of %s has a link to %q, which leads nowhere from an email", what, to)
			}
		}
	}
}

// lastBlock is the name of the innermost block that a piece stands in.
func lastBlock(piece drawn) string {
	for _, el := range slices.Backward(piece.inside) {
		if slices.Contains([]string{"h1", "h2", "h3", "li", "p", "div", "td"}, el.Name) {
			return el.Name
		}
	}
	return ""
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
		if day, ok := dayIn(mail.Text); !ok || day.Before(h.now().AddDate(0, 0, 34)) || day.After(h.now().AddDate(0, 0, 36)) {
			t.Errorf("LCH-R3 on %s the email says that it begins on %s, want 35 days ahead", date.WithYear(h.now()), date.WithYear(day))
		}
		if found := speaksOfTheRunner(allOf(mail)); len(found) > 0 {
			t.Errorf("ORG-R1 the email %q says %s", mail.Subject, found)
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

// TestTheOwnersAreToldOfEachCompanyThatIsNew: also of one that comes near no message, and of one that takes the place of another.
func TestTheOwnersAreToldOfEachCompanyThatIsNew(t *testing.T) { // LCH-R3, E22
	t.Parallel()
	h, box := withMail(t)
	h.becomes(h.ben, h.box, "owner")
	start := func(change func(all []config.Helper) []config.Helper) {
		h.startsAgain(func(d *hostedDeps) {
			withApps(d)
			d.sendsTo(box)
			d.cfg.Hosted.Helpers = change(slices.Clone(d.cfg.Hosted.Helpers))
		})
		h.aMinute()
	}
	start(func(all []config.Helper) []config.Helper { return all })
	far := config.Helper{Name: "Sample Books", Place: "Fourthland", For: "keeping our accounts"}
	next := config.Helper{Name: "Other Servers", Place: "Fifthland", For: "the computer it all runs on", Messages: true}
	for n, one := range []struct {
		what   string
		added  config.Helper
		change func(all []config.Helper) []config.Helper
	}{
		{"one that comes near no message", far, func(all []config.Helper) []config.Helper { return append(all, far) }},
		{"one in the place of the server", next, func(all []config.Helper) []config.Helper {
			return append(append([]config.Helper{next}, all[1:]...), far)
		}},
	} {
		h.later(time.Hour)
		start(one.change)
		for _, who := range []access.User{h.ada, h.ben} {
			mail := mailTo(t, box, who.Username, n+1)
			for _, words := range []string{one.added.Name, one.added.Place, one.added.For} {
				if !strings.Contains(mail.Text, words) {
					t.Errorf("LCH-R3 of %s the email to %s does not say %q", one.what, who.Username, words)
				}
			}
			if day, ok := dayIn(mail.Text); !ok || day.Before(h.now().AddDate(0, 0, legal.NoticeDays)) {
				t.Errorf("LCH-R3 of %s the email says that it begins on %s, want at least %d days ahead", one.what, date.WithYear(day), legal.NoticeDays)
			}
			if n := len(lettersTo(box, who.Username)); n > 2 {
				t.Errorf("LCH-R3 %s has %d emails, want one for each company", who.Username, n)
			}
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
