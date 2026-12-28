package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	ofservice "github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// One change and one payment, whatever is pressed, by whom and when, with a Stripe that is away
// and a program that stops in between (T24 of phase 3). The driver is in hosted_changing_test.go.

const (
	ofHuge     = "formward=plan place=4 forms=90 users=90 submissions=9900 held_days=29 emails=900 agents=yes"
	beingAsked = "being confirmed"
)

func midMarch() time.Time { return at(2027, 3, 16, 22, 0) }

// TestAChangeThatIsPressedAtOnce by two owners in several tabs is one change and one payment,
// and so is one that comes later, or after a restart.
func TestAChangeThatIsPressedAtOnce(t *testing.T) { // PAY-AC13, PAY-AC15, design E4, E5
	t.Parallel()
	for what, one := range map[string]struct {
		press func(c *counter, v *visitor) func() answer
		paid  string
		has   string
	}{
		"more": {func(c *counter, v *visitor) func() answer {
			o := c.offers(v, "big")
			return func() answer { return v.post(o.path, o.form) }
		}, "1 with [350 1100 1100]", "Big"},
		"less": {func(c *counter, v *visitor) func() answer {
			path, form := c.downOn(v, c.opensPay(v, "start"))
			return func() answer { return v.post(path, form) }
		}, "1 with [350 1100]", "Small; then nothing"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), "small")
			ada, mia := c.owner(), c.anotherOwner()
			var all []func() answer
			for range 3 {
				all = append(all, one.press(c, ada), one.press(c, mia))
			}
			all = append(all, all...) // and each of them twice
			for n, a := range atOnce(all...) {
				b := plainly([]*visitor{ada, mia}[n%2].lands(c.notToStripe("PAY-AC15 pressed at once", a)))
				if b.status != http.StatusOK {
					t.Errorf("PAY-AC15 pressed at once it ends with %d at %s", b.status, b.path)
				}
				b.claims(t, "PAY-AC15 pressed at once")
			}
			c.passes(10 * time.Minute)
			ada.lands(c.notToStripe("PAY-AC15 ten minutes later", all[0]()))
			c.startsAgain(func(d *hostedDeps) { withContact(d); d.paidAt(t, c.stripe) })
			ada.lands(c.notToStripe("design E5 after a restart", all[2]()))
			c.is("PAY-AC15 paid is", c.paidAll(), one.paid)
			c.is("PAY-AC15 Stripe has", c.saidThere(), one.has)
			c.agrees("PAY-AC15", ada)
		})
	}
}

// TestTwoOwnersChooseDifferentChangesAtOnce: one of them is paid, and only that one.
func TestTwoOwnersChooseDifferentChangesAtOnce(t *testing.T) { // PAY-AC13, PAY-AC15, design E4
	t.Parallel()
	c := aPayer(t, midMarch(), "small")
	c.alsoSells("huge", "Huge", 5500, ofHuge)
	ada, mia := c.owner(), c.anotherOwner()
	one, other := c.offers(ada, "big"), c.offers(mia, "huge")
	had := len(c.billed())
	for n, a := range atOnce(func() answer { return ada.post(one.path, one.form) }, func() answer { return mia.post(other.path, other.form) }) {
		b := plainly([]*visitor{ada, mia}[n].lands(c.notToStripe("PAY-AC15 at once", a)))
		b.claims(t, "PAY-AC15 at once")
	}
	if more := c.billed()[had:]; len(more) != 1 || more[0] != one.today && more[0] != other.today {
		t.Errorf("PAY-AC15 of two sums, %d and %d, taken is %v, want one of them", one.today, other.today, more)
	}
	c.agrees("PAY-AC15", ada)
	c.agrees("PAY-AC15 for the other owner", mia)
}

// TestAnotherOwnerChangedItMeanwhile: the page names a sum on top of a plan that isn't there any
// more. The right one is smaller by now, and nobody has read it, so it is named first.
func TestAnotherOwnerChangedItMeanwhile(t *testing.T) { // PAY-AC13, PAY-AC15, PAY-R9, design E4, E26
	t.Parallel()
	for _, apart := range []time.Duration{0, time.Minute} {
		t.Run(apart.String(), func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), "small")
			c.alsoSells("huge", "Huge", 5500, ofHuge)
			ada, mia := c.owner(), c.anotherOwner()
			one, other := c.offers(ada, "big"), c.offers(mia, "huge")
			if done, a := c.presses("PAY-AC15 the first of two", ada, one); !done {
				t.Fatalf("PAY-AC15 nothing was done: %.500s", mainOf(a).words)
			}
			paid := c.paidAll()
			c.passes(apart)
			b := plainly(mia.lands(c.notToStripe("PAY-AC13 on top of another plan", mia.post(other.path, other.form))))
			c.is("PAY-AC13 with a page that names another sum paid is", c.paidAll(), paid)
			c.is("PAY-AC13 with a page that names another sum Stripe has", c.saidThere(), "Big")
			b.claims(t, "PAY-AC13 on top of another plan")
			if again := c.offerOn(mia, b, upgradeFor); again.today >= other.today {
				t.Errorf("PAY-R9 then it names %d, want less than the %d of before", again.today, other.today)
			} else if done, a := c.presses("PAY-AC13 the sum of now", mia, again); !done {
				t.Errorf("PAY-AC13 pressed with the sum of now nothing is done: %.500s", mainOf(a).words)
			}
			c.is("PAY-AC13 then Stripe has", c.saidThere(), "Huge")
			c.agrees("PAY-AC15", mia)
		})
	}
}

// TestAChangeAfterARestart: the page was made by the program before.
func TestAChangeAfterARestart(t *testing.T) { // PAY-AC13, PAY-AC32, design E5
	t.Parallel()
	c := aPayer(t, midMarch(), "small")
	ada := c.owner()
	o := c.offers(ada, "big")
	c.startsAgain(func(d *hostedDeps) { withContact(d); d.paidAt(t, c.stripe) })
	done, a := c.presses("design E5 after a restart", ada, o)
	if !done {
		if done, a = c.presses("design E5 on the page that comes", ada, c.offerOn(ada, a, upgradeFor)); !done {
			t.Fatalf("PAY-AC13 nothing is done: %.500s", mainOf(a).words)
		}
	}
	c.agrees("PAY-AC32", ada)
}

// TestStripeIsAwayInTheMiddleOfAChange: nobody is told that nothing was paid where it was, the
// limits are those that Stripe has, and pressed again there is one payment in the end.
func TestStripeIsAwayInTheMiddleOfAChange(t *testing.T) { // PAY-AC10, PAY-AC13, PAY-AC16, design E5, E7
	t.Parallel()
	stripeIsAwayInTheMiddle(t, false)
}

func TestStripeIsAwayInTheMiddleOfAChangeToLess(t *testing.T) { // PAY-AC10, PAY-AC13, PAY-AC14, design E5, E7
	t.Parallel()
	stripeIsAwayInTheMiddle(t, true)
}

func stripeIsAwayInTheMiddle(t *testing.T, less bool) {
	t.Helper()
	for how, one := range map[string]struct {
		trouble stripetest.Trouble
		done    bool // it may be done all the same
	}{"can't be reached": {stripetest.Away, false}, "answers an error, and the same one for a day": {stripetest.Fails, false}, "has too much to do": {stripetest.Busy, false},
		"does it, and its answer is lost": {stripetest.Lost, true}, "breaks off in its answer": {stripetest.Garbled, true}} {
		for _, where := range []string{"POST /v1/subscriptions/*", "GET *"} { // the first one of all is a GET
			if less && strings.HasPrefix(where, "POST") {
				where = "POST *" // it is noted at the subscription, or beside it
			}
			t.Run(fmt.Sprintf("%s, %s, less %v", how, strings.NewReplacer("/", " ", "*", "all").Replace(where), less), func(t *testing.T) {
				t.Parallel()
				c := aPayer(t, midMarch(), "small")
				ada := c.owner()
				short, want, paid := "big", "Big", "1 with [350 1100 1100]"
				press := func(page answer) (path string, form url.Values) { // the page of either
					if less {
						return c.downOn(ada, page)
					}
					o := c.offerOn(ada, page, upgradeFor)
					return o.path, o.form
				}
				if less {
					short, want, paid = "start", "Small; then nothing", "1 with [350 1100]"
				}
				had := c.paidAll()
				path, form := press(c.opensPay(ada, short))
				mended := c.stripe.Breaks(where, one.trouble)
				a := plainly(ada.lands(ada.post(path, form)))
				if c.paidAll() != had || one.done {
					a.claims(t, "PAY-AC13 the answer never came, and")
				}
				if strings.Contains(a.words, "nothing changed") && one.done {
					t.Errorf("PAY-AC14 the answer never came, and it says that nothing changed: %.400s", mainOf(a).words)
				}
				// What doesn't need Stripe works, here and for whoever writes to them.
				for _, there := range []string{"", "/forms", "/plan", thePlans, "/members"} {
					b := ada.at(there)
					b.saysNone(t, "PAY-AC10", "went wrong")
					if c.paidAll() != had {
						plainly(b).claims(t, "PAY-AC13 while Stripe is away")
					}
				}
				if b := c.browser().post("/f/zz-acme-f", url.Values{"message": {"zz-hello"}}); b.status >= 400 {
					t.Errorf("PAY-AC10 a message is answered %d meanwhile", b.status)
				}
				mended()

				// She presses the old page once more, and then goes to the plan by herself.
				c.passes(time.Minute)
				b := plainly(ada.lands(c.notToStripe("PAY-AC13 pressed again", ada.post(path, form))))
				if c.saidThere() != want { // it asked for the sum again, or for a moment of patience
					ada.lands(c.notToStripe("PAY-AC13 and on the page that comes", ada.post(press(c.opensPay(ada, short)))))
				} else {
					b.claims(t, "PAY-AC13 pressed again")
				}
				c.is("PAY-AC13 Stripe has", c.saidThere(), want)
				c.is("PAY-AC15 paid is", c.paidAll(), paid)
				c.untilItSays(ada, "PAY-AC13 with Stripe back")
			})
		}
	}
}

// untilItSays has the service look at what it has heard of or was asked to do, as it does by itself
// within a minute, and then holds the limits against those that Stripe has. The page of the plan
// asks Stripe nothing.
func (c *counter) untilItSays(v *visitor, what string) {
	c.t.Helper()
	c.passes(time.Minute)
	c.takesOver()
	c.agrees(what, v)
}

// TestStripeCanNotSayWhatItCosts: the page says so, and no sum, and has no button to pay.
func TestStripeCanNotSayWhatItCosts(t *testing.T) { // PAY-AC10, PAY-R9, design E7
	t.Parallel()
	for what, where := range map[string]string{"all of Stripe is away": "* *", "it can't count": "POST /v1/invoices/create_preview"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), "small")
			ada := c.owner()
			mended := c.stripe.Breaks(where, stripetest.Fails)
			a := plainly(ada.get(ada.root + "/admin" + c.payFor("big")))
			if a.status != http.StatusServiceUnavailable && a.status != http.StatusBadGateway && a.status != http.StatusOK {
				t.Errorf("design E7 the page is answered %d", a.status)
			}
			a.saysAll(t, "design E7", "Upgrade to the Big plan", "right now", "Try again in a few minutes.")
			a.saysNone(t, "design E7", "went wrong", "for the days left", "$0")
			if got := buttonsOf(a); slices.ContainsFunc(got, func(one string) bool { return strings.HasPrefix(one, strings.TrimSpace(upgradeFor)) }) {
				t.Errorf("PAY-R9 it names no sum, and has %q", got)
			}
			if to := a.link(t, "Cancel"); to != ada.root+"/admin"+thePlans {
				t.Errorf("design E7 %q leads to %q", "Cancel", to)
			}
			mended()
			c.upgrades(ada, "big")
			c.agrees("design E7 when it can be asked", ada)
		})
	}
}

// TestItIsPaidAndThenStripeIsAway: what was paid is known only to Stripe. The page says that it
// is being confirmed, and it counts as soon as Stripe says so, with nobody pressing anything.
func TestItIsPaidAndThenStripeIsAway(t *testing.T) { // PAY-AC8, PAY-AC13, design E2, plan.pay.waits
	t.Parallel()
	c := aPayer(t, midMarch(), "small")
	ada := c.owner()
	o := c.offers(ada, "big")
	paid, letGo := c.stripe.Holds("POST /v1/subscriptions/*")
	got := make(chan answer, 1)
	go func() { got <- ada.post(o.path, o.form) }()
	c.awaitsIt("the change to be paid", paid)
	mended := c.stripe.Breaks("GET *", stripetest.Fails)
	letGo()
	var a answer
	select {
	case a = <-got:
	case <-time.After(20 * time.Second):
		t.Fatal("design E7 after 20 seconds it is not answered")
	}
	a = plainly(ada.lands(c.notToStripe("design E2", a)))
	a.saysAll(t, "plan.pay.waits", beingAsked)
	a.claims(t, "design E2")
	b := plainly(c.anotherOwner().at("/plan"))
	b.claims(t, "design E2 for the other owner")
	b.saysAll(t, "plan.pay.waits for the other owner", beingAsked)
	mended()
	// She has closed her browser. That Acme pays already is no reason to stop looking.
	end := time.Now().Add(20 * time.Second)
	for c.has(c.acme) != onBig && time.Now().Before(end) {
		time.Sleep(50 * time.Millisecond)
	}
	c.is("design E2 with Stripe back, and nobody who opens a page, it has", c.has(c.acme), onBig)
	c.settled() // the plan is there a moment before the note that it is being confirmed goes
	c.agrees("design E2 with Stripe back", ada)
	mainOf(plainly(ada.at("/plan"))).saysNone(t, "design E2 with Stripe back", beingAsked)
	c.is("PAY-AC15 paid is", c.paidAll(), "1 with [350 1100 1100]")
}

func (w tillWithAnEnd) Preview(ctx context.Context, subscription string, prices []string) (pay.Preview, error) {
	w.notes(ctx, "Preview")
	return w.Till.Preview(ctx, subscription, prices)
}

func (w tillWithAnEnd) Change(ctx context.Context, wish, subscription string, prices []string, at time.Time) (pay.Result, error) {
	w.notes(ctx, "Change")
	return w.Till.Change(ctx, wish, subscription, prices, at)
}

func (w tillWithAnEnd) ChangeLater(ctx context.Context, key, subscription string, prices []string) error {
	w.notes(ctx, "ChangeLater")
	return w.Till.ChangeLater(ctx, key, subscription, prices)
}

func (w tillWithAnEnd) CancelAtEnd(ctx context.Context, key, subscription string) error {
	w.notes(ctx, "CancelAtEnd")
	return w.Till.CancelAtEnd(ctx, key, subscription)
}

func (w tillWithAnEnd) KeepAsIs(ctx context.Context, key, subscription string) error {
	w.notes(ctx, "KeepAsIs")
	return w.Till.KeepAsIs(ctx, key, subscription)
}

func (w tillWithAnEnd) CardPage(ctx context.Context, customer, back string) (string, error) {
	w.notes(ctx, "CardPage")
	return w.Till.CardPage(ctx, customer, back)
}

var _ ofservice.Till = tillWithAnEnd{}

// endsOfQuestions is when each question to Stripe ends at the latest, by its call.
type endsOfQuestions struct {
	t    *testing.T
	mu   sync.Mutex
	ends map[string]time.Time // of the answer that is waited for
	all  map[string]bool
}

func (e *endsOfQuestions) note(call string, end time.Time, is bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !is {
		e.t.Errorf("design E7 %s is asked without an end", call)
	}
	if e.ends != nil {
		e.ends[call] = end
	}
}

// within fails where the questions for one answer have more than ten seconds together.
func (e *endsOfQuestions) within(what string, do func()) {
	e.t.Helper()
	e.mu.Lock()
	e.ends = map[string]time.Time{}
	e.mu.Unlock()
	do()
	over := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.ends) == 0 {
		e.t.Errorf("design E7 for %s nothing was asked, so this tests nothing", what)
	}
	if e.all == nil {
		e.all = map[string]bool{}
	}
	var first time.Time
	for call, end := range e.ends {
		e.all[call] = true
		if left := end.Sub(over); left > 10*time.Second {
			e.t.Errorf("design E7 once %s is answered %s could still take %v", what, call, left)
		}
		if first.IsZero() {
			first = end
		} else if !end.Equal(first) {
			e.t.Errorf("design E7 for %s each question has a time of its own: %v", what, e.ends)
		}
	}
}

// asked fails unless each of these was among the questions.
func (e *endsOfQuestions) asked(calls ...string) {
	e.t.Helper()
	for _, call := range calls {
		if !e.all[call] {
			e.t.Errorf("%s was never asked, so this tests nothing: %v", call, e.all)
		}
	}
}

// TestAChangeTakesTenSecondsAtMost: for all that is asked of Stripe while one answer is waited
// for, together, by the page and by each button.
func TestAChangeTakesTenSecondsAtMost(t *testing.T) { // PAY-AC10, design E7
	t.Parallel()
	ends := &endsOfQuestions{t: t}
	c := aCounter(t, time.Date(2027, 2, 20, 12, 0, 0, 0, time.UTC), func(d *hostedDeps) { d.till = tillWithAnEnd{d.till, ends.note} })
	c.paysFor(stripetest.Good, "small", "mail")
	c.itIs(midMarch())
	c.takesOver()
	ada := c.owner()
	c.notes("small") // so that a change has something to note again
	var o namedSum
	ends.within("the page", func() { o = c.offers(ada, "big") })
	ends.within("the bigger plan", func() { c.presses("more", ada, o) })
	path, form := c.downOn(ada, c.opensPay(ada, "small"))
	ends.within("the smaller plan", func() { ada.post(path, form) })
	path, form = ada.fills(plainly(ada.at("/plan")), keepMine, nil)
	ends.within("keeping it", func() { ada.post(path, form) })
	ends.asked("Preview", "Change", "ChangeLater")
}

// TestAChangeThatWaitsForStripeHoldsUpNobody: neither her own other pages, nor another
// organization that changes its plan, nor who writes to a form.
func TestAChangeThatWaitsForStripeHoldsUpNobody(t *testing.T) { // PAY-AC10, design E4, E7
	t.Parallel()
	c := aPayer(t, midMarch(), "small")
	c.stripe.Bought(c.box, stripetest.Good, c.price["small"])
	c.takesOver()
	ada, ben := c.owner(), c.as(c.ben, c.box)
	o, theirs := c.offers(ada, "big"), c.offers(ben, "big")
	asked, letGo := c.stripe.Holds("POST /v1/subscriptions/*")
	defer letGo()
	got := make(chan answer, 1)
	go func() { got <- ada.post(o.path, o.form) }()
	c.awaitsIt("Stripe to be asked for the change", asked)
	other := make(chan struct{})
	go func() {
		defer close(other)
		beside := c.owner()
		for _, there := range []string{"/plan", "/forms", thePlans} {
			plainly(beside.at(there)).claims(t, "PAY-AC13 while the change is under way")
		}
		if b := c.browser().post("/f/zz-acme-f", url.Values{"message": {"zz-hello"}}); b.status >= 400 {
			t.Errorf("PAY-AC10 a message is answered %d meanwhile", b.status)
		}
		ben.lands(ben.post(theirs.path, theirs.form))
	}()
	c.awaitsIt("everybody else, while one waits for Stripe", other)
	c.is("PAY-AC10 the other organization has", c.has(c.box), onBig)
	letGo()
	ada.lands(c.notToStripe("PAY-AC10 the one that waited", <-got))
	c.agrees("PAY-AC10", ada)
}

// TestKilledAtEachStepOfAChange: with the next start, and nobody pressing anything, what was
// asked for is there whole or not at all. What was noted beside it is still noted, the sum was
// taken once or never, and our side says what Stripe has.
func TestKilledAtEachStepOfAChange(t *testing.T) { // PAY-AC32, PAY-AC13, design E30, E34
	t.Parallel()
	killedWhile(t, true)
}

func TestKilledAtEachStepOfAChangeToLess(t *testing.T) { // PAY-AC32, PAY-AC14, design E30, E34
	t.Parallel()
	killedWhile(t, false)
}

func killedWhile(t *testing.T, more bool) {
	t.Helper()
	for what, one := range map[string]struct {
		paid  []string
		notes []string // for the 1st, before
		card  stripetest.Card
		do    func(c *counter, v *visitor)
		ends  []string // what Stripe may have at the end
	}{
		"more": {[]string{"small"}, nil, stripetest.Good, func(c *counter, v *visitor) { c.sends(v, "big") }, []string{"Small", "Big"}},
		"more, with an extra that stops": {[]string{"small", "mail"}, []string{"small"}, stripetest.Good, func(c *counter, v *visitor) { c.sends(v, "big") },
			[]string{"Email, Small; then Small", "Big, Email; then Big"}},
		"more, with an extra that stops, and the bank says no": {[]string{"small", "mail"}, []string{"small"}, stripetest.Refused, func(c *counter, v *visitor) { c.sends(v, "big") },
			[]string{"Email, Small; then Small"}},
		"less, where less was noted": {[]string{"big", "mail"}, []string{"small", "mail"}, stripetest.Good, func(c *counter, v *visitor) { c.sendsDown(v, "start") },
			[]string{"Big, Email; then Email, Small", "Big, Email; then Email"}},
		"less, where it was to end": {[]string{"big"}, []string{}, stripetest.Good, func(c *counter, v *visitor) { c.sendsDown(v, "small") },
			[]string{"Big; then nothing", "Big; then Small"}},
		"kept, with an extra that stops": {[]string{"big", "mail"}, []string{"small"}, stripetest.Good, func(c *counter, v *visitor) { v.post(v.fills(plainly(v.at("/plan")), keepMine, nil)) },
			[]string{"Big, Email; then Small", "Big, Email; then Big"}},
	} {
		if strings.HasPrefix(what, "more") != more {
			continue
		}
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			killedAtEach(t, func(t *testing.T) *counter {
				c := aPayer(t, midMarch(), one.paid...)
				if one.card != stripetest.Good {
					c.picks(one.card)
				}
				if one.notes != nil {
					c.notes(one.notes...)
				}
				return c
			}, func(c *counter) { one.do(c, c.owner()) }, func(c *counter) {
				c.passes(time.Minute)
				c.takesOver()
				c.passes(time.Hour)
				c.behind.Round(c.t.Context())
				c.settled()
				got := c.saidThere()
				if !slices.Contains(one.ends, got) {
					c.t.Errorf("PAY-AC32 after the next start Stripe has %q, want one of %q", got, one.ends)
				}
				if owed := c.owed(); len(owed) > 0 {
					c.t.Errorf("PAY-AC32 %v is owed", owed)
				}
				ada := c.owner()
				c.agrees("PAY-AC32 after the next start", ada)
				plainly(mainOf(ada.at("/plan"))).saysNone(c.t, "PAY-AC32 after the next start", beingAsked)
				if n, more := len(c.billed()), strings.HasPrefix(got, "Big") && one.paid[0] == "small"; n != 2 && !more || more && n != 3 {
					c.t.Errorf("PAY-AC32 Stripe has %s, and %d invoices are paid: %v", got, n, c.billed())
				}
			})
		})
	}
}

// sendsOn opens a page of ours, presses its button that begins with this, and says what comes of it. Where there is no
// such button, that is the page.
func (c *counter) sendsOn(v *visitor, path, button string) answer {
	c.t.Helper()
	page := plainly(v.get(v.root + "/admin" + path))
	for _, one := range buttonsOf(page) {
		if strings.HasPrefix(one, button) {
			return v.post(v.fills(page, one, nil))
		}
	}
	return page
}

// sends goes to a bigger plan, whatever comes of it.
func (c *counter) sends(v *visitor, short string) {
	c.t.Helper()
	_ = c.sendsOn(v, c.payFor(short), upgradeFor)
}

// sendsDown is sends for a smaller one.
func (c *counter) sendsDown(v *visitor, short string) {
	c.t.Helper()
	_ = c.sendsOn(v, c.payFor(short), goDown)
}
