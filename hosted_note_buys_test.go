package main

import (
	"context"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Something bigger is bought by whoever has something noted for the 1st (Q7 of the QA of phase 3). Stripe takes that over
// the note, which stays (planning/research/phase-3-stripe.md, 2026-12-28): so it goes once the bigger one is paid, and not
// before. The notes, and the way on which something goes wrong, are in hosted_taxed_test.go.

// aPurchase is something bigger, bought beside a note.
type aPurchase struct {
	does  pressIt
	then  string // what Stripe has once all is done
	april int64  // what the 1st takes then
}

func addsTheHall(c *counter, v *visitor) answer {
	c.t.Helper()
	return c.sendsOn(v, c.extraAt("hall"), addFor)
}

// buysOver is what can be bought beside each note. Beside a plan that ends no extra can. What was to stop stops all the
// same, and an extra goes on with the smaller plan.
var buysOver = map[string]map[string]aPurchase{
	"the end":    {"a bigger plan": {up("huge"), "Email, Huge", 99700}},
	overASmaller: {"a bigger plan": {up("huge"), "Email, Huge", 99700}},
	"a smaller plan": {"a bigger plan": {up("huge"), "Email, Huge", 99700},
		"an extra": {addsTheHall, "Big, Email, Hall; then Email, Hall, Small", 61800}},
	"a stopped extra": {"a bigger plan": {up("huge"), "Email, Huge; then Huge", 99000},
		"an extra": {addsTheHall, "Big, Email, Hall; then Big, Hall", 63300}},
	"both of the last": {"a bigger plan": {up("huge"), "Email, Huge; then Huge", 99000},
		"an extra": {addsTheHall, "Big, Email, Hall; then Hall, Small", 61100}},
}

const theBanksPage = "https://invoice.example/i/"

// aBuyer is an organization with Big and Email that buys something beside a note.
type aBuyer struct {
	*counter
	noted   aNote
	buys    aPurchase
	halfway string // what Stripe has once it is bought, and the note is still there
}

func buyer(c *counter, noted aNote, buys aPurchase) *aBuyer {
	now, _, _ := strings.Cut(buys.then, "; then ")
	_, note, is := strings.Cut(noted.stays, "; then ")
	if !is {
		return &aBuyer{c, noted, buys, buys.then}
	}
	return &aBuyer{c, noted, buys, now + "; then " + note}
}

func hasNoted(t *testing.T, note string, card stripetest.Card) *counter {
	t.Helper()
	c := aPayerWithMail(t, midMarch(), "big", "mail")
	c.sellsHuge()
	c.alsoSells("hall", "Hall", int(sideCosts["hall"]), "formward=extra place=3 forms=5")
	if note == overASmaller {
		c.notes("small", "mail")
	}
	if eachNote[note].notes != nil {
		c.notes(eachNote[note].notes...)
	}
	if card != stripetest.Good {
		c.picks(card)
	}
	c.is("at first Stripe has", c.saidThere(), eachNote[note].stays)
	return c
}

// stands fails unless what was noted is there, or what was bought, and that was paid once.
func (b *aBuyer) stands(when string) (has string) {
	b.t.Helper()
	has = b.saidThere()
	if has != b.noted.stays && has != b.halfway && has != b.buys.then {
		b.t.Errorf("design E30 %s Stripe has %q, want %q, or once it is bought %q or %q", when, has, b.noted.stays, b.halfway, b.buys.then)
	}
	want := 2 // the days of February, and March
	if b.isBought(has) {
		want++
	}
	if got := len(b.billed()); got != want {
		b.t.Errorf("PAY-R14 %s Stripe has %q with %d paid invoices, want %d", when, has, got, want)
	}
	return has
}

// isBought says whether that has what was bought, whatever is noted.
func (b *aBuyer) isBought(has string) bool {
	now, _, _ := strings.Cut(b.buys.then, "; then ")
	return strings.HasPrefix(has+"; ", now+"; ")
}

// goesOn has an hour and a round pass.
func (b *aBuyer) goesOn() {
	b.t.Helper()
	b.passes(time.Minute)
	b.takesOver()
	b.passes(time.Hour)
	b.behind.Round(b.t.Context())
	b.takesOver()
	b.settled()
}

// saysItIsBought fails where the page of the plan still speaks of a note that goes with what was bought.
func (b *aBuyer) saysItIsBought(when string) {
	b.t.Helper()
	page := mainOf(plainly(b.owner().at("/plan")))
	page.saysNone(b.t, "design E7 "+when, couldNotBe)
	if strings.Contains(b.buys.then, "; then ") {
		return
	}
	page.saysNone(b.t, "design E30 "+when, "ntil March 31", "From April 1")
	if page.buttonOf(keepMine) != nil || page.buttonOf(keepPlan) != nil {
		b.t.Errorf("design E30 %s nothing is noted any more, and the page still has a button to keep the plan", when)
	}
}

// ends has the 1st come. Whoever bought it keeps it, and whoever didn't is charged as was noted.
func (b *aBuyer) ends(has string) {
	b.t.Helper()
	want := b.noted.april
	if b.isBought(has) {
		want = b.buys.april
		b.is("PAY-AC32 bought, and once a look was there Stripe has", b.saidThere(), b.buys.then)
		b.saysItIsBought("before the 1st")
	} else {
		b.is("design E30 it wasn't bought, and Stripe has", b.saidThere(), b.noted.stays)
	}
	b.agrees("design E30 before the 1st", b.owner()).saysNone(b.t, "design E2 before the 1st", beingAsked)
	b.picksUnseen(stripetest.Good) // so that the month is paid
	b.took(theFirst(13, 0), want)
	b.agrees("PAY-AC14 on the 1st", b.owner())
	b.nothingIsPaidBack()
}

// isOffOverThe1st has Stripe turn the month while the program is off, and starts it then.
func (b *aBuyer) isOffOverThe1st(has string) {
	b.t.Helper()
	b.picksUnseen(stripetest.Good)
	had := len(b.billed())
	b.itIs(theFirst(13, 0))
	b.takesOver()
	b.passes(time.Hour)
	b.behind.Round(b.t.Context())
	b.settled()
	b.takesOver()

	is, april := b.noted.stays, b.noted.april
	if has == b.buys.then {
		is, april = b.buys.then, b.buys.april
	}
	_, holds, isNoted := strings.Cut(is, "; then ")
	if !isNoted {
		holds = is
	}
	holds = strings.TrimPrefix(holds, "nothing")
	b.is("PAY-R8 in April Stripe has", b.saidThere(), holds)
	want := []int64{april}
	if april == 0 {
		want = nil
	}
	if got := b.billed()[had:]; !slices.Equal(got, want) || len(b.owed()) > 0 {
		b.t.Errorf("PAY-R8 for April paid is %v, and open are %v, want %v and none", got, b.owed(), want)
	}
	b.nothingIsPaidBack()
	b.agrees("design E22 in April", b.owner()).saysNone(b.t, "design E2 in April", beingAsked)
	switch {
	case has != b.halfway:
		b.nobodyIsTold("PAY-AC32 nothing that was paid is lost")
	case strings.Contains(b.halfway, "Hall"):
		b.ownersRead("PAY-AC32", "Hall could not be kept", tooLate, "it stopped as was noted before", "nothing is charged for it", "add it again", "/o/"+b.acme+"/admin/plan")
	default:
		plan, _ := b.gives(strings.Split(holds, ", "))
		b.ownersKnow("PAY-AC32", plan)
	}
}

// ownersRead fails unless each owner has one email that says all of these, and nobody who is no owner has one.
func (c *counter) ownersRead(what string, words ...string) {
	c.t.Helper()
	for who, want := range map[string]int{c.ada.Username: 1, c.mia.Username: 1, c.jon.Username: 0} {
		all := lettersTo(c.letters, who)
		if len(all) != want {
			c.t.Errorf("%s %s has %d emails, want %d", what, who, len(all), want)
		}
		for _, one := range all {
			e := one.Open(c.t)
			says := strings.Join(strings.Fields(strings.NewReplacer("\u2068", "", "\u2069", "").Replace(e.Subject+" "+e.Text)), " ")
			for _, one := range words {
				if !strings.Contains(says, one) {
					c.t.Errorf("%s the email to %s doesn't say %q: %s", what, who, one, says)
				}
			}
		}
	}
}

// buysWhere has it bought where something goes wrong at the nth request that changes something, 0 for none, and gives
// what was asked.
func buysWhere(t *testing.T, c *counter, note string, buys aPurchase, card stripetest.Card, nth int, refuses bool) (asked []string) {
	t.Helper()
	b := buyer(c.again(t), eachNote[note], buys)
	l := &crossed{nth: nth, refuses: refuses, after: func(asked string) { b.stands("after " + asked) }}
	b.goesThrough(l)
	ada := b.owner()
	a := buys.does(b.counter, ada)
	toTheBank := strings.HasPrefix(a.to, theBanksPage)
	if toTheBank && card != stripetest.Asks {
		t.Errorf("design E33 the bank doesn't ask, and it leads to %q", a.to)
	}
	if !toTheBank {
		a = mainOf(plainly(must(t, ada.lands(a), http.StatusOK)))
	}
	if nth == 0 {
		b.settled()
	} else { // what isn't finished is asked for beside the page, for a minute of real time: a next start ends that
		b.goesThrough(l)
	}
	asked = l.all()
	has := b.stands("then")
	says := strings.Contains(a.words, couldNotBe)
	if says && b.isBought(has) {
		t.Errorf("design E7 it is bought, and they read %q", couldNotBe)
	}
	if card != stripetest.Good && b.isBought(has) {
		t.Errorf("PAY-R8 nobody paid, and Stripe has %q", has)
	}
	switch {
	case nth == 0 && card == stripetest.Good:
		b.is("PAY-AC13 bought, Stripe has", has, buys.then)
		b.saysItIsBought("bought")
	case nth == 0 && card == stripetest.Refused:
		a.saysAll(t, "design E8", bankSaidNo)
	case nth == 0 && !toTheBank:
		t.Errorf("design E33 the bank asks, and it leads to %q: %.300s", a.to, a.words)
	case nth == 1 && refuses && !says:
		t.Errorf("design E7 it was refused, and they read: %.300s", a.words)
	}
	b.goesOn()
	if b.isBought(has) {
		b.stands("an hour later")
		b.saysItIsBought("an hour later")
	}
	if len(asked) < nth {
		t.Fatalf("only %v were asked, so nothing goes wrong with one", asked)
	}
	l.mu.Lock()
	l.nth = 0 // it refuses nothing any more
	l.mu.Unlock()
	b.passes(25 * time.Hour) // what waits for the bank waits for a day at most
	b.goesOn()
	b.ends(has)
	return asked
}

// TestANoteStaysUntilSomethingBiggerIsBought: at no moment is what was noted gone while nothing is bought, whichever request
// is refused, with all after it, whichever answer is lost, whatever the bank says, and wherever the program is killed, also
// where it is off until after the 1st. Whoever hasn't bought is charged as was noted, and whoever has keeps it.
func TestANoteStaysUntilSomethingBiggerIsBought(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC16, PAY-AC25, PAY-AC32, PAY-R8, PAY-R14, design E7, E30, E33, Q7
	t.Parallel()
	for note, all := range buysOver {
		for how, card := range map[string]stripetest.Card{"paid": stripetest.Good, "the bank says no": stripetest.Refused, "the bank asks": stripetest.Asks} {
			t.Run(note+", "+how, func(t *testing.T) {
				t.Parallel()
				c := hasNoted(t, note, card)
				c.stopped()
				for what, buys := range all {
					var asked []string
					t.Run(what+", nothing goes wrong", func(t *testing.T) { asked = buysWhere(t, c, note, buys, card, 0, true) })
					if len(asked) == 0 {
						t.Fatal("Stripe was asked to change nothing, so this tests nothing")
					}
					for n := range asked {
						for wrong, refuses := range map[string]bool{"refused from request %d on": true, "answer %d is lost": false} {
							t.Run(fmt.Sprintf(what+", "+wrong, n+1), func(t *testing.T) {
								t.Parallel()
								buysWhere(t, c, note, buys, card, n+1, refuses)
							})
						}
					}
					from := "" // no next start asks to buy, so before that the card changes nothing: each kill below holds it to that
					if card != stripetest.Good {
						from = thePurchase
					}
					t.Run(what+", killed", func(t *testing.T) {
						t.Parallel()
						killedFrom(t, from, c.again, func(c *counter) { _ = buys.does(c, c.owner()) }, func(c *counter) {
							before := len(c.stripe.Asked())
							off := buyer(c.again(c.t), eachNote[note], buys) // until after the 1st
							off.isOffOverThe1st(off.stands("at the kill, and off"))
							b := buyer(c, eachNote[note], buys)
							has := b.stands("at the kill")
							b.goesOn()
							b.passes(25 * time.Hour)
							b.goesOn()
							b.ends(has)
							for _, one := range slices.Concat(c.stripe.Asked()[before:], off.stripe.Asked()[before:]) {
								if is, _ := path.Match(thePurchase, one.Path); is && one.Method == http.MethodPost && one.Form.Has("items[0][price]") {
									c.t.Errorf("a next start asks to buy: then it is to be killed before the purchase with each card too")
								}
							}
						})
					})
				}
			})
		}
	}
}

// thePurchase is the request that buys, as path.Match takes it.
const thePurchase = "/v1/subscriptions/*"

// TestSomethingBiggerIsConfirmedOverANote: until it is, the note stays, and then it goes. The schedule still has the former
// price for the month that runs then (tried on 2026-12-28): whoever copies that takes away what was bought. Where the program is off from
// before that until after the 1st, the note has come, and the owners read what became of it.
func TestSomethingBiggerIsConfirmedOverANote(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC16, PAY-R8, design E22, E30, E33, Q7
	t.Parallel()
	for note, all := range buysOver {
		for what, buys := range all {
			for when, off := range map[string]bool{"and the program hears of it": false, "and it is off until after the 1st": true} {
				t.Run(what+" over "+note+", "+when, func(t *testing.T) {
					t.Parallel()
					b := buyer(hasNoted(t, note, stripetest.Asks), eachNote[note], buys)
					page := buys.does(b.counter, b.owner()).to
					if !strings.HasPrefix(page, theBanksPage) {
						t.Fatalf("design E33 it leads to %q, want Stripe's page of the invoice", page)
					}
					b.settled()
					b.goesOn()
					b.is("design E30 while the bank waits Stripe has", b.stands("while the bank waits"), b.noted.stays)
					b.must(b.stripe.Pays(page, ""))
					has := b.stands("confirmed")
					b.is("design E33 confirmed, Stripe has", has, b.halfway)
					if off {
						b.startsAgain(b.asBefore)
						b.isOffOverThe1st(has)
						return
					}
					b.goesOn()
					b.ends(has)
				})
			}
		}
	}
}

// TestTheSameIsNotedWhileTheBankWaits: whoever chooses what is noted already, while a bigger plan waits for the bank, has
// chosen against that one. It can't be paid any more, and the note stands.
func TestTheSameIsNotedWhileTheBankWaits(t *testing.T) { // PAY-AC13, PAY-AC14, design E30, E33, Q7
	t.Parallel()
	for note, again := range map[string]pressIt{"the end": pressing(cancelAt), "a smaller plan": down("small")} {
		t.Run(note, func(t *testing.T) {
			t.Parallel()
			c := hasNoted(t, note, stripetest.Asks)
			page := up("huge")(c, c.owner()).to
			if !strings.HasPrefix(page, theBanksPage) {
				t.Fatalf("design E33 it leads to %q, want Stripe's page of the invoice", page)
			}
			c.settled()
			c.reads(again, c.owner()).saysNone(t, "design E7 chosen again", couldNotBe)
			c.settled()
			if err := c.stripe.Pays(page, ""); err == nil {
				t.Error("design E33 the bigger plan can still be paid")
			}
			c.takesOver()
			c.settled()
			c.is("design E30 Stripe has", c.saidThere(), eachNote[note].stays)
			c.agrees("design E30", c.owner())
			c.picksUnseen(stripetest.Good)
			c.took(theFirst(13, 0), eachNote[note].april)
		})
	}
}

// TestANoteThatWasTakenAwayForTheBankComesBack: a service of before took the note away to ask the bank, and this one goes on
// from there. Nobody confirms, so the note is there again. Where Stripe refuses that, whoever runs the service is told once.
func TestANoteThatWasTakenAwayForTheBankComesBack(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-R8, PAY-R16, design E30, E33, Q7
	t.Parallel()
	for how, refuses := range map[string]bool{"Stripe takes it": false, "Stripe refuses it at first": true} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			c := hasNoted(t, "the end", stripetest.Asks)
			if to := up("huge")(c, c.owner()).to; !strings.HasPrefix(to, theBanksPage) {
				t.Fatalf("design E33 it leads to %q, want Stripe's page of the invoice", to)
			}
			c.settled()
			c.inStripe("POST", "subscriptions/"+fmt.Sprint(c.subscription()["id"]), "cancel_at_period_end", "false")
			c.is("taken away, Stripe has", c.saidThere(), "Big, Email")
			mended := func() {}
			if refuses {
				mended = c.stripe.Breaks("POST /v1/subscriptions/*", stripetest.Refuses)
			}
			for range 2 {
				c.passes(25 * time.Hour)
				c.takesOver()
				c.behind.Round(t.Context())
				c.settled()
			}
			if refuses {
				c.is("design E30 refused, Stripe has", c.saidThere(), "Big, Email")
				if all := lettersTo(c.letters, contact); len(all) != 1 || !strings.Contains(all[0].Open(t).Subject, "could not be put back") {
					t.Errorf("PAY-R16 whoever runs the service has %d emails, want one that says that it could not be put back", len(all))
				}
			}
			mended()
			c.passes(24 * time.Hour)
			c.behind.Round(t.Context())
			c.settled()
			c.is("design E30 not confirmed, Stripe has", c.saidThere(), eachNote["the end"].stays)
			c.agrees("design E30 not confirmed", c.owner()).saysNone(t, "design E2 not confirmed", beingAsked)
			c.picksUnseen(stripetest.Good)
			c.took(theFirst(13, 0), 0)
		})
	}
}

// TestASmallerPlanIsRefusedWhileABiggerOneWaits for the bank, whatever the reason: what was noted before both holds. The
// bigger one was given up for it, so its page takes no money any more, and the owner reads that nothing was done.
func TestASmallerPlanIsRefusedWhileABiggerOneWaits(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC25, PAY-R8, design E7, E30, E33, Q7
	t.Parallel()
	const notSold = "it isn't sold"
	for name, one := range map[string]struct {
		note string
		does pressIt
	}{
		"nothing was noted":          {"nothing", down("small")},
		"it was to end":              {"the end", down("small")},
		"an extra was to stop":       {"a stopped extra", down("small")},
		"cancelled, a smaller noted": {"a smaller plan", pressing(cancelAt)},
	} {
		for _, why := range []string{notSold, "for another reason"} {
			if why == notSold && one.note == "a smaller plan" { // an end sells nothing
				continue
			}
			t.Run(name+", "+why, func(t *testing.T) {
				t.Parallel()
				c := aPayerWithMail(t, midMarch(), "big", "mail")
				c.sellsHuge()
				noted := eachNote[one.note]
				if noted.notes != nil {
					c.notes(noted.notes...)
				}
				c.picks(stripetest.Asks)
				ada := c.owner()
				page := up("huge")(c, ada).to
				if !strings.HasPrefix(page, theBanksPage) {
					t.Fatalf("design E33 it leads to %q, want Stripe's page of the invoice", page)
				}
				c.settled()
				c.picksUnseen(stripetest.Good)
				mended := func() {}
				if why == notSold {
					c.inStripe("POST", "products/"+c.product["small"], "tax_code", stripetest.Untaxed)
				} else {
					mended = c.stripe.Breaks("POST /v1/subscription_schedules/*", stripetest.Names)
				}

				a := mainOf(c.reads(one.does, ada))
				a.saysAll(t, "design E7 refused", couldNotBe)
				a.saysNone(t, "design E7 refused", beingAsked)
				c.settled()
				for _, when := range []string{"refused", "an hour later"} {
					c.is("design E30 "+when+", Stripe has", c.saidThere(), noted.stays)
					if err := c.stripe.Pays(page, stripetest.Good); err == nil {
						t.Fatalf("design E30 %s the bigger plan that was given up can still be paid", when)
					}
					if owed := c.owed(); len(owed) > 0 || c.subscription()["pending_update"] != nil {
						t.Errorf("design E30 %s open are %v, and that the bigger plan waits is %v", when, owed, c.subscription()["pending_update"] != nil)
					}
					for _, who := range []*visitor{ada, c.anotherOwner()} {
						c.agrees("design E30 "+when, who).saysNone(t, "design E7 it was said, "+when, couldNotBe, beingAsked, "Confirm the payment")
					}
					c.passes(time.Hour)
					c.takesOver()
					c.behind.Round(t.Context())
					c.settled()
				}
				mended()
				c.took(theFirst(13, 0), noted.april)
				c.agrees("PAY-AC14 on the 1st", ada)
				c.nothingIsPaidBack()
			})
		}
	}
}

// crossesOnce is a way to Stripe on which something happens beside the first request like this one.
type crossesOnce struct {
	http.RoundTripper
	at     string // as path.Match takes it, of a request that changes something
	reads  bool   // or of one that only reads
	before func() // right before it gets there, nil for nothing
	after  func() // right after it was answered, nil for nothing
	mu     sync.Mutex
	met    bool
}

func (w *crossesOnce) RoundTrip(r *http.Request) (*http.Response, error) {
	w.mu.Lock()
	is, _ := path.Match(w.at, r.URL.Path)
	is = is && r.Method == map[bool]string{false: http.MethodPost, true: http.MethodGet}[w.reads] && !w.met
	w.met = w.met || is
	w.mu.Unlock()
	if is && w.before != nil {
		w.before()
	}
	a, err := w.RoundTripper.RoundTrip(r)
	if is && w.after != nil {
		w.after()
	}
	return a, err
}

// isMet says whether that request came.
func (w *crossesOnce) isMet() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.met
}

const aClosing = "/v1/invoices/*/void"

// refusedWhileOneWaits are the smaller choices, beside each note, that Stripe refuses while a bigger plan waits for the
// bank, each by the request that is refused.
var refusedWhileOneWaits = []struct {
	name, note string
	does       pressIt
	asks       string
}{
	{"cancelled", "nothing", pressing(cancelAt), "/v1/subscriptions/*"},
	{"cancelled, a smaller plan was noted", "a smaller plan", pressing(cancelAt), "/v1/subscription_schedules/*"},
	{"cancelled, an extra was to stop", "a stopped extra", pressing(cancelAt), "/v1/subscription_schedules/*"},
	{"a smaller plan", "nothing", down("small"), "/v1/subscription_schedules/*"},
	{"a smaller plan, it was to end", "the end", down("small"), "/v1/subscription_schedules/*"},
	{"a smaller plan, an extra was to stop", "a stopped extra", down("small"), "/v1/subscription_schedules/*"},
}

// waitsForTheBank is a bigger plan, over that note, that the bank asks for on this page.
func waitsForTheBank(t *testing.T, note string) (c *counter, page string) {
	t.Helper()
	c = hasNoted(t, note, stripetest.Asks)
	c.alsoSells("giant", "Giant", 120000, "formward=plan place=6 forms=95 users=95 submissions=9950 held_days=29 emails=950 agents=yes")
	page = up("huge")(c, c.owner()).to
	if !strings.HasPrefix(page, theBanksPage) {
		t.Fatalf("design E33 it leads to %q, want Stripe's page of the invoice", page)
	}
	c.settled()
	return c, page
}

// bought fails unless this bigger plan is what they have, now and in April, and no page says otherwise.
func (c *counter) bought(note, plan string, costs int64) {
	c.t.Helper()
	then, april := "Email, "+plan, costs+700
	if note == "a stopped extra" {
		then, april = then+"; then "+plan, costs
	}
	for _, one := range []struct {
		when  string
		after time.Duration
	}{{"paid", 0}, {"an hour later", time.Hour}, {"a day later", 25 * time.Hour}} {
		if one.after > 0 {
			c.passes(one.after)
			c.takesOver()
			c.behind.Round(c.t.Context())
			c.settled()
		}
		c.is("PAY-AC13 "+one.when+", Stripe has", c.saidThere(), then)
		for _, who := range []*visitor{c.owner(), c.anotherOwner()} {
			c.agrees("PAY-AC13 "+one.when, who).saysNone(c.t, "design E7 "+one.when, couldNotBe, beingAsked, "Confirm the payment")
			if a := c.bill(who); a.buttonOf(cancelPlan) == nil {
				c.t.Errorf("PAY-AC25 %s the page of payment has no %q: %.500s", one.when, cancelPlan, a.words)
			}
		}
	}
	c.picksUnseen(stripetest.Good) // so that the month is paid
	c.took(theFirst(13, 0), april)
	c.agrees("PAY-AC14 on the 1st", c.owner())
	c.nothingIsPaidBack()
}

// TestABiggerPlanIsPaidWhileARefusedChoiceClosesIt: what was paid last counts, also where the choice waits for the closing. The plan is the bigger one, in April too, the
// older note is gone, and nobody reads that it could not be done.
func TestABiggerPlanIsPaidWhileARefusedChoiceClosesIt(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC25, PAY-R8, design E7, E30, E33, Q7
	t.Parallel()
	for _, one := range refusedWhileOneWaits {
		t.Run(one.name+", the closing gets no answer", func(t *testing.T) {
			t.Parallel()
			c, page := waitsForTheBank(t, one.note)
			reached := c.stripe.Breaks("POST "+aClosing, stripetest.Away)
			_ = c.reads(one.does, c.owner())
			c.must(c.stripe.Pays(page, stripetest.Good))
			reached()
			c.passes(time.Minute)
			c.takesOver()
			c.settled()
			c.bought(one.note, "Huge", 99000)
		})
		t.Run(one.name+", paid right before the closing", func(t *testing.T) {
			t.Parallel()
			c, page := waitsForTheBank(t, one.note)
			w := &crossesOnce{RoundTripper: c.stripe.Transport(), at: aClosing, before: func() { c.must(c.stripe.Pays(page, stripetest.Good)) }}
			c.asksThrough(w)
			back := func() {}
			if len(eachNote[one.note].notes) > 0 { // else there is no schedule, and nothing is asked of one once it is paid
				back = c.stripe.Breaks("POST "+one.asks, stripetest.Names)
			}
			a := mainOf(c.reads(one.does, c.owner()))
			if !w.isMet() {
				t.Fatal("nothing was closed, so this tests nothing")
			}
			a.saysNone(t, "design E7 the press", couldNotBe)
			c.settled()
			back()
			c.passes(time.Minute)
			c.takesOver()
			c.settled()
			c.bought(one.note, "Huge", 99000)
		})
	}
}

// TestTheClosingOfARefusedChoiceLeavesANewerOne: a bigger plan that began to wait after the choice can still be paid.
func TestTheClosingOfARefusedChoiceLeavesANewerOne(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-R8, design E4, E30, E33, Q7
	t.Parallel()
	// holds has the newer one paid after some rounds.
	holds := func(c *counter, note, page string) {
		c.t.Helper()
		if !strings.HasPrefix(page, theBanksPage) {
			c.t.Fatalf("design E33 the newer one leads to %q, want Stripe's page of the invoice", page)
		}
		for _, after := range []time.Duration{time.Minute, 5 * time.Minute, time.Hour} { // it isn't finished, so nothing settles
			c.passes(after)
			c.takesOver()
		}
		if err := c.stripe.Pays(page, stripetest.Good); err != nil {
			c.t.Fatalf("design E33 the newer bigger plan can't be paid any more: %v", err)
		}
		c.takesOver()
		c.settled()
		c.bought(note, "Giant", 120000)
	}
	for _, one := range refusedWhileOneWaits {
		t.Run(one.name+", chosen by another owner before it is closed again", func(t *testing.T) {
			t.Parallel()
			c, _ := waitsForTheBank(t, one.note)
			reached := c.stripe.Breaks("POST "+aClosing, stripetest.Away)
			_ = c.reads(one.does, c.owner())
			reached()
			newer := up("giant")(c, c.anotherOwner()).to
			holds(c, one.note, newer)
		})
		for when, crosses := range map[string]struct {
			at      string // the request right after which the newer one begins to wait
			refused bool
		}{"once the choice is refused": {one.asks, true}, "once the older one is closed": {aClosing, false}} {
			t.Run(one.name+", "+when, func(t *testing.T) {
				t.Parallel()
				c, _ := waitsForTheBank(t, one.note)
				var newer string
				at, subscription := c.there()
				w := &crossesOnce{RoundTripper: c.stripe.Transport(), at: crosses.at, after: func() {
					made, err := at.Change(context.WithoutCancel(t.Context()), "zz-newer", subscription, c.priced("giant", "mail"), c.now())
					c.must(err)
					newer = made.Page
				}}
				c.asksThrough(w)
				if crosses.refused {
					c.stripe.Meets("POST "+one.asks, stripetest.Names)
				}
				_ = c.reads(one.does, c.owner())
				c.settled()
				holds(c, one.note, newer)
			})
		}
	}
}
