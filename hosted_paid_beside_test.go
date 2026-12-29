package main

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A bigger plan waits for the bank, and something else is noted for the 1st: the bigger one is closed with that. It can be
// paid in another tab until it is, so at each request in turn. What was paid last counts: once it is paid they have it,
// now and on the 1st, and once it is closed its page can't be paid and nothing is charged (PAY-AC13, PAY-R8).
//
// These ways note something at Stripe (each calls ChangeLater, CancelAtEnd, KeepAsIs or PutBack of the till), and one of
// ours can wait beside them:
//   - a smaller plan and the end (refusedWhileOneWaits),
//   - a bigger plan whose time is over: what was noted before it is noted again.
//
// Beside these none of ours waits, by the line that is named. One waits there all the same where nothing here knows of it,
// as in a service that was put back out of a copy from before it was chosen:
//   - a plan that is kept (Keep in internal/hosted/keep.go leaves where a ChangeMore is pending),
//   - an extra that is stopped or kept (extra.go leaves where the terms are unfinished),
//   - what a purchase took the place of, once its money went back (undoPaidBack in failed.go returns while a ChangeMore is
//     under way, and "putting" in change_show.go lets nothing be bought until it is put back). After the turn, and where
//     Stripe refuses the former price (hold), the note comes after the same PutBack.
//
// None can wait beside the rest:
//   - a purchase that takes the place of an older note, and one that the bank refuses: Change in internal/stripepay/change.go
//     drops the one that waits before it asks for another,
//   - a late purchase that gives way to a newer one: backToNewer in late.go returns while one waits.

// eachRequest is a way to Stripe on which something happens right before the nth request, counted from the moment that it
// is on.
type eachRequest struct {
	http.RoundTripper
	mu     sync.Mutex
	on     bool
	asked  []string // what was asked so far, without the ids
	nth    int      // from 1, 0 for none
	before func()
	mended func() // has the closings answered again, nil where each is
}

// theNote is the request that notes something on a schedule.
const theNote = "POST /v1/subscription_schedules/*"

var anIDInAPath = regexp.MustCompile(`/[^/]*\d[^/]*`)

func (w *eachRequest) RoundTrip(r *http.Request) (*http.Response, error) {
	w.mu.Lock()
	if w.on {
		w.asked = append(w.asked, r.Method+" /v1"+anIDInAPath.ReplaceAllString(strings.TrimPrefix(r.URL.Path, "/v1"), "/*"))
	}
	is := w.on && len(w.asked) == w.nth
	w.mu.Unlock()
	if is {
		w.before()
	}
	return w.RoundTripper.RoundTrip(r)
}

func (w *eachRequest) begins() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.on = true
}

func (w *eachRequest) all() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.asked)
}

// besideOne is something that is noted while a bigger plan waits for the bank.
type besideOne struct {
	note  string                                       // what was noted before the bigger one, of eachNote
	waits func(t *testing.T) (c *counter, page string) // nil for one of ours over that note
	does  func(c *counter)                             // what has it noted
	after aNote                                        // what holds where the bigger one was closed
	turn  time.Time                                    // when the month that is charged next has begun
	fails bool                                         // no closing gets an answer meanwhile, and each does after it; it is paid up to the last read before the note
}

// theBiggerOne is what they have where it was paid: as bought over the note of before.
func (one besideOne) theBiggerOne() aPurchase {
	if one.note == "nothing" {
		return aPurchase{then: "Email, Huge", april: 99700}
	}
	return buysOver[one.note]["a bigger plan"]
}

// stands fails unless that is what they have, now and on the 1st, and what they paid since is that many invoices.
func (one besideOne) stands(c *counter, had, paid int, has string, takes int64) {
	c.t.Helper()
	turned := !c.now().Before(one.turn.Truncate(24 * time.Hour))
	if _, then, is := strings.Cut(has, "; then "); turned && is { // what was noted counts from midnight (design E22)
		has = strings.TrimPrefix(then, "nothing")
	}
	for _, when := range []struct {
		called string
		after  time.Duration
	}{{"a minute later", time.Minute}, {"an hour later", time.Hour}, {"a day later", 25 * time.Hour}} {
		if when.after > time.Minute && !c.now().Add(when.after).Before(one.turn.Truncate(24*time.Hour)) {
			break
		}
		c.passes(when.after)
		c.takesOver()
		if when.after > time.Minute {
			c.behind.Round(c.t.Context())
		}
		c.settled()
		c.is("PAY-AC13 "+when.called+", Stripe has", c.saidThere(), has)
		if got := len(c.billed()) - had; got != paid || len(c.owed()) > 0 {
			c.t.Errorf("PAY-AC13 %s they paid %d invoices since, and open are %v, want %d and none", when.called, got, c.owed(), paid)
		}
		for _, who := range []*visitor{c.owner(), c.anotherOwner()} {
			c.agrees("PAY-AC13 "+when.called, who).saysNone(c.t, "design E7 "+when.called, couldNotBe, beingAsked, "Confirm the payment")
		}
	}
	c.picksUnseen(stripetest.Good) // so that the month is paid
	c.took(one.turn, takes)
	c.agrees("PAY-AC14 on the 1st", c.owner())
}

// isDone does it, and gives what was asked of Stripe for it. Where the closing fails, the looks of an hour after it follow,
// which are to close it.
func (one besideOne) isDone(c *counter, w *eachRequest) (asked []string) {
	c.t.Helper()
	one.does(c)
	c.settled()
	asked = w.all()
	if one.fails {
		w.mended()
		c.looksUntil(c.now().Add(time.Hour))
	}
	return asked
}

// holds runs it once with nobody who pays, and once for each request that changes something and each read right before
// one, with somebody who pays right before that.
func (one besideOne) holds(t *testing.T) {
	begins := func(t *testing.T) (c *counter, page string, w *eachRequest) {
		t.Helper()
		if one.waits == nil {
			c, page = waitsForTheBank(t, one.note)
		} else {
			c, page = one.waits(t)
		}
		if c.subscription()["pending_update"] == nil {
			t.Fatal("nothing waits for the bank, so this tests nothing")
		}
		w = &eachRequest{RoundTripper: c.stripe.Transport()}
		if one.fails {
			w.mended = c.stripe.Breaks("POST "+aClosing, stripetest.Away)
		}
		c.asksThrough(w)
		w.begins()
		return c, page, w
	}

	c, page, w := begins(t)
	had := len(c.billed())
	asked := one.isDone(c, w)
	if !slices.Contains(asked, "POST "+aClosing) {
		t.Fatalf("the bigger plan is not closed, by any of %q", asked)
	}
	if err := c.stripe.Pays(page, stripetest.Good); err == nil {
		t.Fatal("PAY-AC13 the bigger plan that was given up can still be paid")
	}
	one.stands(c, had, 0, one.after.stays, one.after.april)

	changes := func(i int) bool { return i < len(asked) && !strings.HasPrefix(asked[i], http.MethodGet+" ") }
	times := map[string]int{}
	for i, what := range asked {
		times[what]++
		if !changes(i) && !changes(i+1) || one.fails && what == theNote {
			continue
		}
		t.Run(fmt.Sprintf("paid right before %s, no. %d", what, times[what]), func(t *testing.T) {
			t.Parallel()
			c, page, w := begins(t)
			had := len(c.billed())
			met, closed := false, error(nil)
			w.nth, w.before = i+1, func() { met, closed = true, c.stripe.Pays(page, stripetest.Good) }
			if now := one.isDone(c, w); !met || len(now) <= i || now[i] != what {
				t.Fatalf("it was paid before another request than %s, so this tests something else: %q", what, now)
			}
			if closed != nil {
				one.stands(c, had, 0, one.after.stays, one.after.april)
				return
			}
			one.stands(c, had, 1, one.theBiggerOne().then, one.theBiggerOne().april)
		})
	}
}

func presses(does pressIt) func(c *counter) {
	return func(c *counter) { c.t.Helper(); _ = c.reads(does, c.owner()) }
}

// chosenOver is what holds once such a one of refusedWhileOneWaits is noted.
func chosenOver(name, note string) aNote {
	switch {
	case strings.HasPrefix(name, "cancelled"):
		return eachNote["the end"]
	case note == "a stopped extra":
		return eachNote["both of the last"]
	}
	return eachNote["a smaller plan"]
}

// TestABiggerPlanIsPaidAsASmallerChoiceIsNoted: each choice of an owner that nothing refuses.
func TestABiggerPlanIsPaidAsASmallerChoiceIsNoted(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC25, PAY-R8, design E30, E33, Q7
	t.Parallel()
	for _, one := range refusedWhileOneWaits {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			besideOne{note: one.note, does: presses(one.does), after: chosenOver(one.name, one.note), turn: theFirst(13, 0)}.holds(t)
		})
	}
}

// waitsUnknown is a bigger plan that waits for the bank on this page, and that nothing here knows of.
func (c *counter) waitsUnknown() (page string) {
	c.t.Helper()
	at, subscription := c.there()
	made, err := at.Change(pay.AskedAt(context.WithoutCancel(c.t.Context()), c.now()), "zz-unknown", subscription, c.priced("huge", "mail"), c.now())
	c.must(err)
	if !strings.HasPrefix(made.Page, theBanksPage) {
		c.t.Fatalf("design E33 it ends with %q and %q, want Stripe's page of the invoice", made.Outcome, made.Page)
	}
	return made.Page
}

// besideUnknown is a note with such a plan over it.
func besideUnknown(note string) func(t *testing.T) (*counter, string) {
	return func(t *testing.T) (*counter, string) {
		t.Helper()
		c := hasNoted(t, note, stripetest.Asks)
		return c, c.waitsUnknown()
	}
}

// afterAPurchase is Big, bought over Small, with that noted since, and such a plan over it.
func afterAPurchase(note string) func(t *testing.T) (*counter, string) {
	return func(t *testing.T) (*counter, string) {
		t.Helper()
		c := aPayerWithMail(t, midMarch(), "small", "mail")
		c.sellsHuge()
		at, subscription := c.there()
		_, err := at.Change(t.Context(), "zz-big", subscription, c.priced("big", "mail"), c.now())
		c.must(err)
		c.takesOver()
		c.settled()
		c.passes(time.Minute)
		if eachNote[note].notes != nil {
			c.notes(eachNote[note].notes...)
		}
		c.is("at first Stripe has", c.saidThere(), eachNote[note].stays)
		c.picks(stripetest.Asks)
		return c, c.waitsUnknown()
	}
}

// itsMoneyGoesBack has the last payment go back, which is that of the purchase, and the service hear of it.
func itsMoneyGoesBack(c *counter) {
	c.t.Helper()
	paid := c.inStripe("GET", "invoices", "limit", "100", "status", "paid")["data"].([]any)[0].(map[string]any)
	if paid["billing_reason"] != "subscription_update" {
		c.t.Fatalf("the last payment is for %v, so this tests something else", paid["billing_reason"])
	}
	c.paysBack(paid["id"].(string), 0)
	c.takesOver()
}

// atTheEnd is that note on the last evening of the month, with a bigger plan of ours that waits over it.
func atTheEnd(note string) func(t *testing.T) (*counter, string) {
	return waitsFrom(note, theLastEvening())
}

// waitsFrom is that note with a bigger plan of ours that waits over it from then on.
func waitsFrom(note string, from time.Time) func(t *testing.T) (*counter, string) {
	return func(t *testing.T) (*counter, string) {
		t.Helper()
		c := hasNoted(t, note, stripetest.Asks)
		c.itIs(from)
		c.takesOver()
		c.settled()
		page := up("huge")(c, c.owner()).to
		if !strings.HasPrefix(page, theBanksPage) {
			t.Fatalf("design E33 it leads to %q, want Stripe's page of the invoice", page)
		}
		c.settled()
		return c, page
	}
}

// itsTimeIsOver is right after midnight, ten hours before Stripe turns the month.
func itsTimeIsOver(c *counter) {
	c.t.Helper()
	c.itIs(utc(time.April, 1, 0, 1))
	c.takesOver()
}

// TestABiggerPlanIsPaidAsSomethingElseIsNoted: each other way that notes something.
func TestABiggerPlanIsPaidAsSomethingElseIsNoted(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC16, PAY-AC29, PAY-R8, ORG-AC31, design E28, E30, E33, Q7
	t.Parallel()
	keeps := presses(pressing(keepAt))
	for name, one := range map[string]besideOne{
		"the plan is kept, a smaller one was noted":     {note: "a smaller plan", does: keeps, after: eachNote["nothing"]},
		"the plan is kept, it was to end":               {note: "the end", does: keeps, after: eachNote["nothing"]},
		"the plan is kept, an extra was to stop too":    {note: "both of the last", does: keeps, after: eachNote["a stopped extra"]},
		"an extra is stopped":                           {note: "nothing", does: presses(stopsTheEmail), after: eachNote["a stopped extra"]},
		"an extra is stopped, a smaller plan was noted": {note: "a smaller plan", does: presses(stopsTheEmail), after: eachNote["both of the last"]},
		"an extra is kept":                              {note: "a stopped extra", does: presses(keepsTheEmail), after: eachNote["nothing"]},
		"a purchase went back":                          {note: "nothing", waits: afterAPurchase("nothing"), does: itsMoneyGoesBack, after: aNote{stays: "Email, Small", april: 1800}},
		"a purchase went back, it was to end":           {note: "the end", waits: afterAPurchase("the end"), does: itsMoneyGoesBack, after: aNote{stays: "Email, Small; then nothing"}},
		"a purchase went back, an extra was to stop":    {note: "a stopped extra", waits: afterAPurchase("a stopped extra"), does: itsMoneyGoesBack, after: aNote{stays: "Email, Small; then Small", april: 1100}},
		"its time is over":                              {note: "nothing", waits: atTheEnd("nothing"), does: itsTimeIsOver, after: eachNote["nothing"]},
		"its time is over, a smaller plan was noted":    {note: "a smaller plan", waits: atTheEnd("a smaller plan"), does: itsTimeIsOver, after: eachNote["a smaller plan"]},
		"its time is over, it was to end":               {note: "the end", waits: atTheEnd("the end"), does: itsTimeIsOver, after: eachNote["the end"]},
		"its time is over, an extra was to stop":        {note: "a stopped extra", waits: atTheEnd("a stopped extra"), does: itsTimeIsOver, after: eachNote["a stopped extra"]},
	} {
		if one.turn = theFirst(13, 0); one.waits == nil {
			one.waits = besideUnknown(one.note)
		}
		t.Run(name, func(t *testing.T) { t.Parallel(); one.holds(t) })
	}
}
