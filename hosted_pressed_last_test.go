package main

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What the owner pressed last holds (Q7 of the QA of phase 3), whichever of two choices Stripe took first, whoever of us
// knew of it, and whatever is refused or cut off on the way. The notes and the purchases are in hosted_note_buys_test.go,
// and the ways on which a purchase ends in hosted_note_kept_test.go.

// aChoice is something smaller, chosen so long after the purchase.
type aChoice struct {
	does    pressIt
	after   time.Duration
	beside, // what Stripe has then where the purchase came first
	under aPurchase // and where it came after the choice
	over func(string) bool // the notes of before beside which it is one
}

// smallerChoices are over nothing noted, or over a note of before that says something else.
var smallerChoices = map[string]aChoice{
	"the end, in the first minute": {pressing(cancelAt), 5 * time.Second, aPurchase{then: "Email, Huge; then nothing"}, aPurchase{then: "Email, Huge", april: 99700}, isNot("the end", overASmaller)},
	"the end":                      {pressing(cancelAt), 65 * time.Second, aPurchase{then: "Email, Huge; then nothing"}, aPurchase{then: "Email, Huge", april: 99700}, isNot("the end", overASmaller)},
	"a smaller plan":               {down("small"), 65 * time.Second, aPurchase{then: "Email, Huge; then Email, Small", april: 1800}, aPurchase{then: "Email, Huge", april: 99700}, isNot("a smaller plan", "a stopped extra", "both of the last")},
	"an extra stops":               {stopsTheEmail, 65 * time.Second, aPurchase{then: "Email, Huge; then Huge", april: 99000}, aPurchase{then: "Email, Huge; then Huge", april: 99000}, func(note string) bool { return note == "nothing" }},
}

func isNot(notes ...string) func(string) bool {
	return func(note string) bool { return !slices.Contains(notes, note) }
}

// pressedFirst are the purchase and the choice in either order, and when Stripe takes the purchase.
var pressedFirst = map[string]struct {
	noteFirst bool
	ends      string // of eachEnding
	lands     int    // 1 before the choice, 2 after it, 0 where it was taken there and then
}{
	"the purchase, answered":                   {false, "answered", 0},
	"the purchase, and its answer is lost":     {false, "cut off, and it was taken", 0},
	"the purchase, taken before the choice":    {false, "cut off, and taken then", 1},
	"the purchase, taken after the choice":     {false, "given up after ten seconds, and taken then", 2},
	"the choice, and the purchase is answered": {true, "answered", 0},
	"the choice, and the answer is lost":       {true, "cut off, and it was taken", 0},
}

// cuts has what the service writes to Stripe from now on be lost, or not any more.
func (w *aWay) cuts(is bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.cut = is
}

// pressesBoth is an organization on which both were pressed, and no look came since. copies are what a backup had at the start,
// and between the two.
func pressesBoth(c *counter, note, order, choice string) (b *aBuyer, w *aWay, copies map[string]string) {
	c.t.Helper()
	one, how := smallerChoices[choice], pressedFirst[order]
	b = buyer(c, eachNote[note], aPurchase{does: up("huge"), then: "Email, Huge", april: 99700})
	w = &aWay{RoundTripper: b.stripe.Transport(), ends: eachEnding[how.ends]}
	b.asksThrough(w)
	copies = map[string]string{}
	copies["a copy of neither"], _ = b.copiedAsItIs()
	choose := func() {
		b.t.Helper()
		_ = plainly(b.owner().lands(one.does(b.counter, b.owner())))
	}
	buy := func() {
		b.t.Helper()
		_ = plainly(b.owner().lands(b.buys.does(b.counter, b.owner())))
		if how.ends != "answered" {
			b.asksThrough(w) // or it would be asked for beside the page, for a minute of real time
		}
	}
	lands := func(when int) {
		b.t.Helper()
		if how.lands == when {
			b.passes(time.Second)
			w.landing()()
		}
	}
	if how.noteFirst {
		choose()
		copies["a copy between the two"], _ = b.copiedAsItIs()
		b.passes(one.after)
		w.cuts(true) // or the note would be replaced before anybody could be mistaken
		buy()
	} else {
		buy()
		copies["a copy between the two"], _ = b.copiedAsItIs()
		lands(1)
		b.passes(one.after)
		choose()
		lands(2)
	}
	if !strings.HasPrefix(b.saidThere(), "Email, Huge") {
		b.t.Fatalf("Stripe has %q, so this tests nothing", b.saidThere())
	}
	return b, w, copies
}

// holdsLast has rounds, a night and the 1st come. Until the night a note may still wait to be replaced, where may says it.
func (b *aBuyer) holdsLast(want aPurchase, may ...string) {
	b.t.Helper()
	for n := range 4 {
		b.passes([]time.Duration{time.Minute, time.Minute, 10 * time.Minute, time.Hour}[n])
		b.takesOver()
		if has := b.saidThere(); has != want.then && !slices.Contains(may, has) {
			b.t.Errorf("PAY-AC14 after round %d Stripe has %q, want what was pressed last, %q", n+1, has, want.then)
		}
	}
	for _, when := range []string{"after the night", "a day later"} {
		b.passes(25 * time.Hour)
		b.behind.Round(b.t.Context())
		b.takesOver()
		b.settled()
		b.is("PAY-AC14 "+when+" Stripe has", b.saidThere(), want.then)
		b.agrees("PAY-AC14 "+when, b.owner()).saysNone(b.t, "design E7 "+when, beingAsked)
	}
	b.took(theFirst(13, 0), want.april)
	b.agrees("PAY-AC14 on the 1st", b.owner())
	b.nothingIsPaidBack()
}

// TestWhatWasPressedLastHolds, over several rounds and the night, after a restart, and out of a copy that knows of one of
// the two or of neither. Which of them came to Stripe first says nothing: one that got no answer can come late.
func TestWhatWasPressedLastHolds(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC16, PAY-AC25, PAY-R8, ORG-AC31, design E7, E24, E30, Q7
	t.Parallel()
	for _, note := range []string{"nothing", "the end", "a smaller plan", "a stopped extra"} {
		from := hasNoted(t, note, stripetest.Good)
		from.stopped()
		for order, how := range pressedFirst {
			for choice, one := range smallerChoices {
				if !one.over(note) || how.noteFirst && note != "nothing" {
					continue
				}
				for _, comes := range []string{"nothing", "a restart", "a copy of neither", "a copy between the two"} {
					t.Run(fmt.Sprintf("%s first/%s over %s/%s", order, choice, note, comes), func(t *testing.T) {
						t.Parallel()
						b, w, copies := pressesBoth(from.again(t), note, order, choice)
						want, may := one.beside, []string(nil)
						if note == "a stopped extra" && choice == "a smaller plan" {
							want = aPurchase{then: "Email, Huge; then Small", april: 1100}
						}
						if how.noteFirst {
							want, may = one.under, []string{b.saidThere()}
						}
						switch {
						case copies[comes] != "":
							b = b.comesBack(copies[comes])
						case comes == "a restart":
							b.startsAgain(b.asBefore)
						}
						w.cuts(false)
						b.holdsLast(want, may...)
					})
				}
			}
		}
	}
}

// TestTheSameChosenAgainHolds: something smaller is noted, a purchase over it gets no answer, and the owner chooses the same
// again, which Stripe has already. The purchase is taken after that. What was chosen last stays, and without the second
// press the purchase takes the note. Stripe has the same note either way: only when it was chosen tells them apart.
func TestTheSameChosenAgainHolds(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC16, PAY-AC25, PAY-R8, ORG-AC31, design E7, E24, E30, Q7
	t.Parallel()
	for note, choice := range map[string]string{"the end": "the end", "a smaller plan": "a smaller plan", "a stopped extra": "an extra stops"} {
		one := smallerChoices[choice]
		from := hasNoted(t, note, stripetest.Good)
		from.stopped()
		for _, when := range []string{"not again", "again in the first minute", "again after a minute", "again once it was said that nothing was done"} {
			if when == "again in the first minute" && note != "the end" {
				continue // only an end can be chosen while a purchase is on its way
			}
			for _, comes := range []string{"nothing", "a restart", "a copy of before", "a copy between the two", "a copy of after"} {
				if note == "a stopped extra" && when == "not again" && comes != "nothing" {
					continue // the stop goes beside the purchase whoever chose last
				}
				t.Run(fmt.Sprintf("%s, %s/%s", choice, when, comes), func(t *testing.T) {
					t.Parallel()
					b := buyer(from.again(t), eachNote[note], aPurchase{does: up("huge"), then: "Email, Huge", april: 99700})
					had := b.saidThere()
					w := &aWay{RoundTripper: b.stripe.Transport(), ends: eachEnding["given up after ten seconds, and taken then"]}
					b.asksThrough(w)
					copies := map[string]string{}
					copies["a copy of before"], _ = b.copiedAsItIs()
					_ = plainly(b.owner().lands(b.buys.does(b.counter, b.owner())))
					b.asksThrough(w)
					copies["a copy between the two"], _ = b.copiedAsItIs()
					b.passes(5 * time.Second)
					if when != "again in the first minute" {
						b.passes(time.Minute)
					}
					if strings.HasSuffix(when, "nothing was done") {
						b.takesOver()
						b.settled()
						mainOf(plainly(b.owner().at("/plan"))).saysAll(t, "design E7 after a minute", couldNotBe)
					}
					want := aPurchase{then: "Email, Huge", april: 99700}
					if note == "a stopped extra" {
						want = one.beside
					}
					if when != "not again" {
						want = one.beside
						_ = plainly(b.owner().lands(one.does(b.counter, b.owner())))
					}
					b.is("this tests what it says: before the purchase is taken Stripe has", b.saidThere(), had)
					copies["a copy of after"], _ = b.copiedAsItIs()
					b.passes(20 * time.Minute)
					w.landing()()
					switch {
					case copies[comes] != "":
						b = b.comesBack(copies[comes])
					case comes == "a restart":
						b.startsAgain(b.asBefore)
					}
					b.holdsLast(want, b.saidThere())
				})
			}
		}
	}
}

// waitsToBeAsked says whether a smaller choice is written down here that Stripe may not have yet.
func (b *aBuyer) waitsToBeAsked() bool {
	b.t.Helper()
	kept, err := b.main.PaidChange(b.acme)
	b.must(err)
	return slices.ContainsFunc(append([]service.PaidChange{kept}, kept.Left...), func(one service.PaidChange) bool { return one.Kind == service.ChangeLess })
}

// TestTheLookThatFindsThePurchaseIsKilled at each of its steps, while the newer choice still has to be asked: once that is
// written down it is what holds.
func TestTheLookThatFindsThePurchaseIsKilled(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC25, PAY-AC32, PAY-R8, design E7, E30, E34, Q7
	t.Parallel()
	for _, note := range []string{"nothing", "a stopped extra", "a smaller plan"} {
		for choice, one := range smallerChoices {
			if !one.over(note) || choice == "the end, in the first minute" {
				continue
			}
			want := one.beside
			if note == "a stopped extra" && choice == "a smaller plan" {
				want = aPurchase{then: "Email, Huge; then Small", april: 1100}
			}
			t.Run(choice+" over "+note, func(t *testing.T) {
				t.Parallel()
				from := hasNoted(t, note, stripetest.Good)
				from.stopped()
				// waits is a purchase that got no answer. lands has Stripe take it.
				waits := func(t *testing.T) (_ *aBuyer, _ *aWay, lands func()) {
					t.Helper()
					b := buyer(from.again(t), eachNote[note], aPurchase{does: up("huge"), then: "Email, Huge", april: 99700})
					w := &aWay{RoundTripper: b.stripe.Transport(), ends: eachEnding["cut off, and taken then"]}
					b.asksThrough(w)
					_ = b.buys.does(b.counter, b.owner())
					b.asksThrough(w)
					return b, w, func() { b.landed(w); b.passes(one.after) }
				}
				t.Run("as it is pressed", func(t *testing.T) {
					t.Parallel()
					killedAtEach(t, func(t *testing.T) *counter {
						b, _, lands := waits(t)
						lands()
						return b.counter
					}, func(c *counter) { _ = one.does(c, c.owner()) }, func(c *counter) {
						b := buyer(c, eachNote[note], buysOver["a smaller plan"]["a bigger plan"])
						if !b.waitsToBeAsked() && b.saidThere() != want.then { // it was never pressed, as far as anybody knows
							is := aPurchase{then: "Email, Huge", april: 99700}
							if note == "a stopped extra" {
								is = aPurchase{then: "Email, Huge; then Huge", april: 99000}
							}
							b.holdsLast(is, b.saidThere())
							return
						}
						b.holdsLast(want, b.saidThere())
					})
				})
				t.Run("later, and the purchase was taken in between", func(t *testing.T) {
					t.Parallel()
					type taken struct {
						lands func()
						had   string
					}
					var later sync.Map // by the organization
					killedAtEach(t, func(t *testing.T) *counter {
						b, w, lands := waits(t)
						b.passes(one.after)
						w.cuts(true)
						_ = one.does(b.counter, b.owner())
						if !b.waitsToBeAsked() {
							t.Fatal("nothing is left to be asked, so this tests nothing")
						}
						later.Store(b.acme+b.dir, taken{lands, b.saidThere()})
						return b.counter
					}, func(c *counter) {
						kept, _ := later.Load(c.acme + c.dir)
						is := kept.(taken)
						c.is("this tests what it says: before the purchase is taken Stripe has", c.saidThere(), is.had)
						is.lands()
						c.passes(10 * time.Minute) // which is longer than it is put off
						c.behind.LookAtStripe(c.t.Context())
					}, func(c *counter) {
						b := buyer(c, eachNote[note], buysOver["a smaller plan"]["a bigger plan"])
						b.holdsLast(want, b.saidThere())
					})
				})
			})
		}
	}
}

// TestANoteAfterAPurchaseIsReplacedInOneStep: something bigger was bought over a note, which went or was changed with it.
// Something smaller is chosen then, or over what was chosen after the purchase. Whatever Stripe refuses, and wherever the
// program is killed, what was noted holds at every moment until the other is there.
func TestANoteAfterAPurchaseIsReplacedInOneStep(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC25, PAY-AC32, PAY-R8, design E30, E34, Q7
	t.Parallel()
	var (
		goesOn  = aNote{stays: "Email, Huge", april: 99700}
		stopped = aNote{stays: "Email, Huge; then Huge", april: 99000}
		ends    = aNote{stays: "Email, Huge; then nothing"}
		small   = aNote{stays: "Email, Huge; then Email, Small", april: 1800}
		alone   = aNote{stays: "Email, Huge; then Small", april: 1100}
	)
	for _, one := range []struct {
		over         string
		since        pressIt // chosen after the purchase, nil for nothing
		does         pressIt
		before, then aNote
	}{
		{"the end", nil, pressing(cancelAt), goesOn, ends},
		{"the end", down("small"), pressing(cancelAt), small, ends},
		{"a smaller plan", nil, down("small"), goesOn, small},
		{"a smaller plan", pressing(cancelAt), down("small"), ends, small},
		{"a stopped extra", nil, pressing(cancelAt), stopped, ends},
		{"a stopped extra", nil, down("small"), stopped, alone},
		{"a stopped extra", down("small"), pressing(cancelAt), alone, ends},
	} {
		t.Run(fmt.Sprintf("bought over %s, %s by %s", one.over, one.before.stays, one.then.stays), func(t *testing.T) {
			t.Parallel()
			c := hasNoted(t, one.over, stripetest.Good)
			_ = up("huge")(c, c.owner())
			c.settled()
			if one.since != nil {
				c.passes(time.Minute)
				_ = one.since(c, c.owner())
				c.settled()
			}
			c.passes(time.Minute)
			c.is("at first Stripe has", c.saidThere(), one.before.stays)
			c.stopped()
			replacedInOneStep(t, c.again, one.does, one.before, one.then)
		})
	}
}

// TestAPurchaseThatWentBackStaysGone: a bigger plan was paid back whole, or its dispute was lost, and Stripe can't be reached
// for putting the former plan back. Whoever still looks for the purchase finds that it was made, and has to leave it at that:
// neither a look, nor the night, nor a copy from any moment of it brings the bigger plan back.
func TestAPurchaseThatWentBackStaysGone(t *testing.T) { // PAY-AC29, PAY-AC32, PAY-R8, PAY-R13, ORG-AC31, design E24, E28, E32, Q7
	t.Parallel()
	const refund, lost = "it is paid back", "its dispute is lost"
	from := aPayer(t, midMarch(), "small")
	from.stopped()
	const unseen = "given up after ten seconds, and taken then" // and nobody looked before it went back
	for _, how := range []string{"answered", "cut off, and taken then", unseen} {
		for _, gone := range []string{refund, lost} {
			for _, breaks := range []string{"POST /v1/subscriptions/*", "DELETE /v1/invoiceitems/*"} {
				for _, comes := range []string{"nothing", "a restart", "a copy of before", "a copy of the moment", "a copy of after", "a copy with it going back"} {
					t.Run(fmt.Sprintf("%s/%s/without %s/%s", how, gone, strings.NewReplacer("/v1/", "", "/*", "").Replace(breaks), comes), func(t *testing.T) {
						t.Parallel()
						b := &aBuyer{counter: from.again(t)}
						w := &aWay{RoundTripper: b.stripe.Transport(), ends: eachEnding[how]}
						b.asksThrough(w)
						copies := map[string]string{}
						copies["a copy of before"], _ = b.copiedAsItIs()
						w.ended(func() { copies["a copy of the moment"], _ = b.copiedAsItIs() })
						_ = up("big")(b.counter, b.owner())
						if how != "answered" {
							b.asksThrough(w)
						}
						if how == unseen { // it was said that nothing was done
							b.passes(2 * time.Minute)
							b.takesOver()
							b.settled()
						}
						if lands := w.landing(); lands != nil {
							lands()
						}
						b.passes(time.Minute)
						if how != unseen {
							b.takesOver()
							b.settled()
							b.is("PAY-AC13 bought, Stripe has", b.saidThere(), "Big")
						}
						copies["a copy of after"], _ = b.copiedAsItIs()

						mended := b.stripe.Breaks(breaks, stripetest.Away)
						if b.passes(5 * time.Minute); gone == refund {
							b.paysBack(b.lastInvoice(), 0)
						} else {
							charge := b.inStripe("GET", "charges", "limit", "1")["data"].([]any)[0].(map[string]any)
							b.stripe.Disputes(charge["id"].(string))
							if how != unseen {
								b.takesOver()
							}
							b.stripe.Decides(fmt.Sprint(charge["customer"]), "lost")
						}
						b.takesOver()
						if how != unseen {
							b.is("design E28 it has", b.has(b.acme), onSmall)
						}
						copies["a copy with it going back"], _ = b.copiedAsItIs()
						switch {
						case copies[comes] != "":
							b = b.comesBack(copies[comes])
						case comes == "a restart":
							b.startsAgain(b.asBefore)
						}
						wasBack := false // Stripe can go on with Big until the night, and never has it again after that
						stays := func(when string) {
							b.t.Helper()
							b.passes(time.Minute)
							b.takesOver()
							is := b.saidThere() == "Small"
							if wasBack && !is {
								b.t.Errorf("design E28 %s Stripe has %q again", when, b.saidThere())
							}
							wasBack = wasBack || is
							b.is("design E28 "+when+" it has", b.has(b.acme), onSmall)
							mainOf(plainly(b.owner().at("/plan"))).saysAll(t, "design E28 "+when, "is on the Small plan")
						}
						for n := range 3 {
							stays(fmt.Sprintf("in round %d with Stripe away", n+1))
						}
						mended()
						b.passes(time.Hour)
						for n := range 3 {
							stays(fmt.Sprintf("in round %d with Stripe back", n+1))
						}
						b.passes(24 * time.Hour)
						b.behind.Round(t.Context())
						stays("after the night")
						b.settled()
						b.is("design E28 after the night Stripe has", b.saidThere(), "Small")
						b.took(theFirst(13, 0), 1100)
						b.is("PAY-R8 in April Stripe has", b.saidThere(), "Small")
						b.agrees("PAY-R8 in April", b.owner())
					})
				}
			}
		}
	}
}

// TestAPutBackOutOfACopyIsDoneAtItsFirstLook, for it can be the only one before Stripe turns the month: the copy has a bigger
// plan that is being put back, and at Stripe nothing of that is done. What the copy knows of it counts for nothing, and
// that is no reason to leave it for the next look.
func TestAPutBackOutOfACopyIsDoneAtItsFirstLook(t *testing.T) { // PAY-AC29, PAY-R8, ORG-AC31, design E24, E28, Q7
	t.Parallel()
	for note, one := range map[string]struct {
		does pressIt
		has  aPurchase
	}{
		"nothing": {nil, aPurchase{then: "Small", april: 1100}},
		"the end": {pressing(cancelAt), aPurchase{then: "Small; then nothing"}},
	} {
		t.Run(note, func(t *testing.T) {
			t.Parallel()
			b := &aBuyer{counter: aPayer(t, midMarch(), "small")}
			_ = up("big")(b.counter, b.owner())
			b.takesOver()
			b.settled()
			if one.does != nil {
				_ = plainly(b.owner().lands(one.does(b.counter, b.owner())))
				b.settled()
			}
			b.itIs(utc(time.March, 31, 18, 0))
			mended := b.stripe.Breaks("POST *", stripetest.Away)
			b.paysBack(b.lastInvoice(), 0)
			b.takesOver()
			b.settled()
			unfinished, rows := b.copiedAsItIs()
			if !strings.HasPrefix(b.saidThere(), "Big") {
				t.Fatalf("Stripe has %q, and the copy %v, so this tests nothing", b.saidThere(), rows)
			}
			mended()
			b = b.comesBack(unfinished)
			b.settled()
			b.is("design E28 after one look out of the copy Stripe has", b.saidThere(), one.has.then)
			b.took(theFirst(13, 0), one.has.april)
			b.agrees("PAY-R8 in April", b.owner())
		})
	}
}

// TestAPurchaseThatWentBackTakesNoNote: nobody here knew of a bigger plan before its money was back. Whoever finds it then
// has it put back, and what was noted before it holds as if it had never been bought.
func TestAPurchaseThatWentBackTakesNoNote(t *testing.T) { // PAY-AC14, PAY-AC32, PAY-R8, design E28, E30, Q7
	t.Parallel()
	for _, note := range []string{"the end", "a smaller plan"} {
		from := hasNoted(t, note, stripetest.Good)
		from.stopped()
		for _, comes := range []string{"nothing", "a restart", "a copy of before", "a copy of the moment"} {
			t.Run(note+"/"+comes, func(t *testing.T) {
				t.Parallel()
				b := buyer(from.again(t), eachNote[note], buysOver[note]["a bigger plan"])
				w := &aWay{RoundTripper: b.stripe.Transport(), ends: eachEnding["given up after ten seconds, and taken then"]}
				b.asksThrough(w)
				copies := map[string]string{}
				copies["a copy of before"], _ = b.copiedAsItIs()
				w.ended(func() { copies["a copy of the moment"], _ = b.copiedAsItIs() })
				_ = b.buys.does(b.counter, b.owner())
				b.asksThrough(w)
				b.passes(2 * time.Minute)
				w.landing()()
				if !b.isBought(b.saidThere()) {
					t.Fatalf("Stripe has %q, so this tests nothing", b.saidThere())
				}
				b.paysBack(b.lastInvoice(), 0)
				switch {
				case copies[comes] != "":
					b = b.comesBack(copies[comes])
				case comes == "a restart":
					b.startsAgain(b.asBefore)
				}
				for range 2 {
					b.goesOn()
					b.passes(25 * time.Hour)
				}
				b.goesOn()
				b.is("PAY-AC32 it went back, and Stripe has", b.saidThere(), b.noted.stays)
				b.took(theFirst(13, 0), b.noted.april)
				b.agrees("PAY-AC14 on the 1st", b.owner())
			})
		}
	}
}
