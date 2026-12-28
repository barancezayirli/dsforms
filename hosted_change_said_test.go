package main

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	ofservice "github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What an owner is told where a change isn't finished, or can't be (T24 of phase 3, the strict
// review's I1 and I2). The driver is in hosted_changing_test.go.

const couldNotBe = "That could not be done. Your plan is as it was before. Try again in a few minutes."

// cutsOff is the way to Stripe of a service that loses it at its change of a subscription, right
// before that was done or right after, until it is mended.
type cutsOff struct {
	http.RoundTripper
	mu        sync.Mutex
	at, after bool // whether it is cut at the next one, and only after that was done
	away      bool
}

func (m *cutsOff) RoundTrip(r *http.Request) (*http.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	is := m.at && r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/subscriptions/")
	if m.away = m.away || is; m.away && (!is || !m.after) {
		return nil, errDead
	}
	a, err := m.RoundTripper.RoundTrip(r)
	if is && err == nil {
		a.Body.Close()
		return nil, errDead
	}
	return a, err
}

func (m *cutsOff) set(at, after, away bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.at, m.after, m.away = at, after, away
}

// TestAPlanIsNotKeptWhileABiggerOneIsUnfinished: nobody knows yet whether that was paid, so there
// is nothing to keep. The page says that it is being confirmed, and a press that comes all the
// same, from a page of before, leads there.
func TestAPlanIsNotKeptWhileABiggerOneIsUnfinished(t *testing.T) { // PAY-AC13, PAY-AC14, design E2, E30
	t.Parallel()
	for what, one := range map[string]struct {
		paid bool
		want string
		n    int // of the payments
	}{"it was paid": {true, "Email, Huge; then Huge", 3}, "it was not": {false, "Big, Email; then Small", 2}} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), "big", "mail")
			c.sellsHuge()
			c.notes("small")
			m := &cutsOff{RoundTripper: c.stripe.Transport()}
			c.startsAgain(func(d *hostedDeps) {
				withContact(d)
				d.paidThrough(t, m)
			})
			c.takesOver()
			ada := c.owner()
			keep, form := ada.fills(plainly(ada.at("/plan")), keepMine, nil)
			o := c.offers(ada, "huge")
			m.set(true, one.paid, false)
			ada.lands(c.notToStripe("design E2", ada.post(o.path, o.form)))
			unfinished := func(when string, a answer) {
				t.Helper()
				a = mainOf(plainly(a))
				a.saysAll(t, "plan.pay.waits "+when, beingAsked)
				a.claims(t, "design E2 "+when)
				if a.buttonOf(keepMine) != nil {
					t.Errorf("design E30 %s the plan can be kept: %q", when, buttonsOf(a))
				}
			}
			unfinished("on the page of the plan", ada.at("/plan"))
			unfinished("kept all the same", ada.lands(c.notToStripe("design E30", ada.post(keep, form))))
			m.set(false, false, false)
			c.passes(time.Minute)
			c.takesOver()
			c.is("design E30 with Stripe back it has", c.saidThere(), one.want)
			c.agrees("design E30 with Stripe back", ada)
			if all := c.billed(); len(all) != one.n || one.paid && all[2] != o.today {
				t.Errorf("PAY-AC15 paid is %v, want %d payments, and %d for the change where it was paid", all, one.n, o.today)
			}
		})
	}
}

// TestWhatIsKeptIsWhatStripeHas: another plan was paid there, which this side has not heard of. To
// keep the plan is to keep that one, and not the one of the older copy here.
func TestWhatIsKeptIsWhatStripeHas(t *testing.T) { // PAY-AC14, design E30
	t.Parallel()
	c := aPayer(t, midMarch(), "big", "mail")
	c.sellsHuge()
	c.notes("small")
	ada := c.owner()
	path, form := ada.fills(plainly(ada.at("/plan")), keepMine, nil)
	at, subscription := c.there()
	_, err := at.Change(t.Context(), "zz-huge", subscription, c.priced("huge", "mail"), c.now())
	c.must(err)
	mended := c.stripe.Breaks("* *", stripetest.Away)
	ada.lands(c.notToStripe("design E30", ada.post(path, form)))
	mended()
	c.passes(time.Minute)
	c.takesOver()
	c.must(c.behind.Look(t.Context(), c.acme))
	if got := c.saidThere(); got != "Email, Huge; then Huge" && got != "Email, Huge" { // the extra may stop, as it was noted here
		t.Errorf("design E30 kept while Stripe was away it has %q, want the plan that was paid there, and no other from the 1st on", got)
	}
	c.agrees("design E30 kept while Stripe was away", ada)
}

// tillThat is Stripe as the service asks for it, which does otherwise for a while.
type tillThat struct {
	ofservice.Till
	mu      sync.Mutex
	notes   error // what noting something ends with, nil for as it is
	changes error // what the next bigger plan ends with, nil for as it is
	silent  bool  // it says that something is noted, and it isn't
	leaves  bool  // it can't be reached any more after the next bigger plan
	away    bool
	asked   int // how often something was to be noted
}

func (w *tillThat) is(do func()) { w.mu.Lock(); defer w.mu.Unlock(); do() }

func (w *tillThat) noting(does func() error) error {
	w.mu.Lock()
	w.asked++
	err, silent, away := w.notes, w.silent, w.away
	w.mu.Unlock()
	switch {
	case away:
		return pay.ErrAway
	case err != nil:
		return err
	case silent:
		return nil
	}
	return does()
}

func (w *tillThat) ChangeLater(ctx context.Context, key, subscription string, prices []string) error {
	return w.noting(func() error { return w.Till.ChangeLater(ctx, key, subscription, prices) })
}

func (w *tillThat) CancelAtEnd(ctx context.Context, key, subscription string) error {
	return w.noting(func() error { return w.Till.CancelAtEnd(ctx, key, subscription) })
}

func (w *tillThat) KeepAsIs(ctx context.Context, key, subscription string) error {
	return w.noting(func() error { return w.Till.KeepAsIs(ctx, key, subscription) })
}

func (w *tillThat) Change(ctx context.Context, wish, subscription string, prices []string, at time.Time) (pay.Result, error) {
	w.mu.Lock()
	err := w.changes
	w.changes = nil
	w.mu.Unlock()
	if err != nil {
		return pay.Result{}, err
	}
	got, err := w.Till.Change(ctx, wish, subscription, prices, at)
	w.is(func() { w.away = w.leaves })
	return got, err
}

func (w *tillThat) gone() (away bool) { w.is(func() { away = w.away }); return away }

func (w *tillThat) Subscription(ctx context.Context, id string) (pay.Subscription, error) {
	if w.gone() {
		return pay.Subscription{}, pay.ErrAway
	}
	return w.Till.Subscription(ctx, id)
}

func (w *tillThat) Subscriptions(ctx context.Context, customer, after string) ([]pay.Subscription, string, error) {
	if w.gone() {
		return nil, "", pay.ErrAway
	}
	return w.Till.Subscriptions(ctx, customer, after)
}

// asksBy starts the service again with such a Stripe.
func (c *counter) asksBy(w *tillThat) *tillThat {
	c.t.Helper()
	c.startsAgain(func(d *hostedDeps) { c.asBefore(d); w.Till = d.till; d.till = w })
	c.takesOver()
	return w
}

// TestWhatStripeWillNotTakeIsSaid: it refuses, or says that it is noted and it isn't. What is
// noted is compared with what was wanted, and the owner is told that nothing changed.
func TestWhatStripeWillNotTakeIsSaid(t *testing.T) { // PAY-AC14, PAY-R16, design E7
	t.Parallel()
	for what, one := range map[string]struct {
		notes []string // nil for nothing
		does  func(c *counter, v *visitor) answer
		stays string
	}{
		"a smaller plan": {nil, func(c *counter, v *visitor) answer { return v.post(c.downOn(v, c.opensPay(v, "small"))) }, "Big"},
		"the first plan": {nil, func(c *counter, v *visitor) answer { return v.post(c.downOn(v, c.opensPay(v, "start"))) }, "Big"},
		"to keep it":     {[]string{"small"}, func(c *counter, v *visitor) answer { return v.press(plainly(v.at("/plan")), keepMine, nil) }, "Big; then Small"},
	} {
		for how, w := range map[string]*tillThat{
			"it is refused":            {notes: pay.ErrRequest},
			"it has changed":           {notes: pay.ErrChanged},
			"it says that it is noted": {silent: true},
		} {
			t.Run(what+", "+how, func(t *testing.T) {
				t.Parallel()
				c := aPayer(t, midMarch(), "big")
				if one.notes != nil {
					c.notes(one.notes...)
				}
				c.asksBy(w)
				ada := c.owner()
				a := plainly(ada.lands(c.notToStripe("design E7", one.does(c, ada))))
				notice(t, a, couldNotBe)
				mainOf(a).saysNone(t, "design E7", beingAsked)
				c.is("design E7 Stripe has", c.saidThere(), one.stays)
				c.agrees("design E7", ada)
				// It isn't asked for again and again.
				var asked int
				w.is(func() { asked = w.asked })
				for range 3 {
					c.passes(time.Hour)
					c.takesOver()
				}
				w.is(func() {
					if w.asked != asked {
						t.Errorf("design E7 it was asked for %d times more", w.asked-asked)
					}
				})
				mainOf(plainly(ada.at("/plan"))).saysNone(t, "design E7 once it was read", couldNotBe)
				// And with a Stripe that takes it, it can be done.
				w.is(func() { w.notes, w.silent = nil, false })
				one.does(c, ada)
				if got := c.saidThere(); got == one.stays {
					t.Errorf("design E7 chosen again Stripe still has %q", got)
				}
				c.agrees("design E7 chosen again", ada)
			})
		}
	}
}

// TestWhatWasNotedCanNotBeReplacedAfterAPurchase: they have what they bought, and no page speaks of the older note. Whoever
// runs the service is told once. What Stripe refused for good is tried again at night, and every five minutes in the last
// twelve hours before the month turns, until the note is gone. What the owner chooses is asked at once.
func TestWhatWasNotedCanNotBeReplacedAfterAPurchase(t *testing.T) { // PAY-AC14, PAY-R16, design E7, E30, phase 3 M3, N1, Q7
	t.Parallel()
	const still, wished = "Huge; then Small", "Huge"
	for what, one := range map[string]struct {
		// does has Stripe take it, and leaves the program when it is there.
		does func(c *counter, v *visitor, w *tillThat)
		want string
		more time.Duration // how much later that is still so
	}{
		"Stripe takes it later": {func(c *counter, v *visitor, w *tillThat) {
			night := utc(time.March, 17, 3, 30)
			if left := night.Sub(c.now()); left < time.Hour || left > 2*time.Hour {
				c.t.Fatalf("the night is %v away, so this tests nothing", left)
			}
			mends(w)
			before := c.billed()
			for c.now().Add(10 * time.Minute).Before(night) {
				c.passes(10 * time.Minute)
				c.takesOver()
				c.is("design E30 until the night Stripe has", c.saidThere(), still)
				page := mainOf(plainly(v.at("/plan")))
				page.saysAll(c.t, "design E30 until the night", "is on the Huge plan.")
				page.saysNone(c.t, "design E30 until the night", "ntil March 31", "From April 1", couldNotBe, "went wrong")
			}
			if after := c.billed(); !slices.Equal(after, before) {
				c.t.Errorf("design E30 until the night there were paid %v, want %v", after, before)
			}
			c.itIs(night)
			c.behind.Round(c.t.Context())
			c.settled()
		}, wished, 24 * time.Hour},
		"Stripe takes it hours before the month turns": {func(c *counter, _ *visitor, w *tillThat) {
			kept, err := c.main.Standing(c.acme)
			c.must(err)
			for night := utc(time.March, 17, 3, 30); night.Before(kept.PaidUntil.Add(-12 * time.Hour)); night = night.AddDate(0, 0, 1) {
				c.itIs(night)
				c.takesOver()
				c.behind.Round(c.t.Context())
				c.settled()
			}
			c.itIs(kept.PaidUntil.Add(-11 * time.Hour))
			c.takesOver()
			c.is("phase 3 N1 as long as it is refused Stripe has", c.saidThere(), still)
			mends(w)
			for range 5 {
				c.passes(time.Minute)
				c.takesOver()
			}
		}, wished, 30 * time.Minute}, // before the 1st, when Small begins
		"the owner chooses the first plan": {func(c *counter, v *visitor, w *tillThat) {
			mends(w)
			path, form := c.downOn(v, c.opensPay(v, "start"))
			v.lands(c.notToStripe("design E30", v.post(path, form)))
		}, "Huge; then nothing", 24 * time.Hour},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayerWithMail(t, midMarch(), "big")
			c.sellsHuge()
			c.notes("small")
			w := c.asksBy(&tillThat{notes: pay.ErrRequest})
			ada := c.owner()
			o := c.offers(ada, "huge")
			mainOf(plainly(ada.lands(c.notToStripe("design E7", ada.post(o.path, o.form))))).saysNone(t, "design E7 bought", couldNotBe, "went wrong")
			c.is("PAY-AC13 bought, Stripe has", c.saidThere(), still)
			c.asksBy(w) // which ends the minute of real time in which it is asked for beside the page
			for n := range 4 {
				c.passes(time.Hour)
				c.takesOver()
				c.behind.Round(t.Context())
				c.settled()
				if n == 1 {
					c.asksBy(w)
				}
			}
			all := lettersTo(c.letters, contact)
			if len(all) != 1 {
				t.Fatalf("PAY-R16 whoever runs the service has %d emails, want one", len(all))
			}
			c.is("PAY-R16 the email is", all[0].Open(t).Subject, "What was noted could not be replaced")
			says := all[0].Open(t).Text
			if !strings.Contains(says, c.acme) && !strings.Contains(says, "Acme zz-acme") {
				t.Errorf("PAY-R16 the email doesn't say which organization it is: %s", says)
			}
			one.does(c, ada, w)
			c.is("design E30 then Stripe has", c.saidThere(), one.want)
			c.passes(time.Minute)
			c.takesOver()
			c.agrees("design E30 then", ada)
			c.passes(one.more)
			c.takesOver()
			c.behind.Round(t.Context())
			c.settled()
			c.is("design E30 later Stripe has", c.saidThere(), one.want)
			if n := len(lettersTo(c.letters, contact)); n != 1 {
				t.Errorf("PAY-R16 whoever runs the service has %d emails in the end, want one", n)
			}
		})
	}
}

// TestARefusedCardTakesNothingAway: what was noted before stays all the while, so where Stripe would note nothing nobody
// has to put it back, and nobody is told of it.
func TestARefusedCardTakesNothingAway(t *testing.T) { // PAY-AC14, PAY-R16, design E8, E30, Q7
	t.Parallel()
	c := aPayerWithMail(t, midMarch(), "big")
	c.sellsHuge()
	c.notes("small")
	c.picks(stripetest.Refused)
	w := c.asksBy(&tillThat{notes: pay.ErrRequest})
	ada := c.owner()
	o := c.offers(ada, "huge")
	plainly(ada.lands(c.notToStripe("design E8", ada.post(o.path, o.form)))).claimsBut(t, "design E8", bankSaidNo)
	for range 4 {
		c.is("design E30 Stripe has", c.saidThere(), "Big; then Small")
		c.passes(time.Hour)
		c.takesOver()
		c.behind.Round(t.Context())
		c.settled()
	}
	w.is(func() {
		if w.asked != 0 {
			t.Errorf("design E30 Stripe is asked %d times to note something, want none", w.asked)
		}
	})
	c.agrees("design E30 in the end", ada)
	c.nobodyIsTold("PAY-R16 nothing is left to do")
}

// mends has such a Stripe take what is to be noted.
func mends(w *tillThat) { w.is(func() { w.notes = nil }) }

// claimsBut fails unless the page says these words, and where it says that something broke.
func (a answer) claimsBut(t *testing.T, what, words string) {
	t.Helper()
	mainOf(a).saysAll(t, what, words)
	mainOf(a).saysNone(t, what, "went wrong", couldNotBe)
}
