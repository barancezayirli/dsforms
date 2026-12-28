package hosted_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What can't be finished yet is asked for again at growing gaps, and not at every turn of 45 seconds (the
// end of phase 3, M3): after 45 seconds, 2, 5 and 15 minutes, an hour, and then once an hour. News of that
// customer, or a press, makes it due at once. What Stripe refuses for good is tried once a night. What is
// expected comes from the design's E3 ("Stripe is asked only for a reason, never on the clock but at
// night"), PAY-R16, and what the coordinator decided. Counted are the turns in which something is asked.

const (
	often        = 45 * time.Second
	onTheFirst   = 40 // turns at most, on the first day
	onEachLater  = 30
	onceAnHour   = 20 // at least, of the 24 hours of a day
	tooManyTurns = 60 // is enough to know
)

// nextNight is when the next round begins.
func (b *buyer) nextNight() time.Time {
	at := b.now().Truncate(day).Add(3*time.Hour + 30*time.Minute)
	if !at.After(b.now()) {
		at = at.Add(day)
	}
	return at
}

// theNight goes on to the next one, with its round and a turn after it.
func (b *buyer) theNight() {
	b.t.Helper()
	b.goesTo(b.nextNight())
	b.r.round()
	b.goes(time.Minute)
	b.hearsAll()
}

// turnsFor is the service by itself for so long, with a turn at each step and the round of the night
// between. It gives the turns, but the round's, at which asks counted something more. It ends early where
// they are too many.
func (b *buyer) turnsFor(long, step time.Duration, asks func() int) (at []time.Time) {
	b.t.Helper()
	until := b.now().Add(long)
	night := b.nextNight()
	for b.now().Before(until) && len(at) <= tooManyTurns {
		b.goes(step)
		if !b.now().Before(night) {
			b.r.round()
			night = night.AddDate(0, 0, 1)
		}
		before := asks()
		b.r.catchesUp()
		if asks() > before {
			at = append(at, b.now())
		}
	}
	return at
}

// isAskedLessAndLess fails unless the turns of a first day, and those of later ones, are as few as they are
// to be, and yet come.
func (b *buyer) isAskedLessAndLess(what string, asks func() int) {
	b.t.Helper()
	from := b.now()
	first := b.turnsFor(day, often, asks)
	if len(first) > onTheFirst {
		b.t.Fatalf("design E3 %s: asked at %d turns within %v, want at most %d in a day", what, len(first), b.now().Sub(from), onTheFirst)
	}
	if len(first) < onceAnHour || first[0].Sub(from) > 3*time.Minute {
		b.t.Errorf("PAY-R16 %s: asked at %d turns of the first day, want it soon and once an hour: %v", what, len(first), first)
	}
	for _, days := range []int{1, 7} {
		if later := b.turnsFor(day, 5*time.Minute, asks); len(later) > onEachLater || len(later) < onceAnHour {
			b.t.Errorf("design E3 %s: asked at %d turns of a later day, want about one an hour, at most %d", what, len(later), onEachLater)
		}
		if days == 1 {
			b.turnsFor(6*day, 6*time.Hour, asks)
		}
	}
}

// waitsForApril: Big was taken for the last days of March, and the bank took its money back. That is seen
// once April has begun, and then April is refused. Small is noted to be put back until it is known what
// April is charged.
func (b *buyer) waitsForApril() (customer string) {
	b.t.Helper()
	b.startHasRoom()
	is := b.standing(0)
	b.itIs(marchThe(30, 12, 0))
	b.paysWith(is.Customer, stripetest.Disputed)
	b.changesTo(is.Subscription, "big")
	b.hearsAll()
	b.lastsUntilDone()
	b.paysWith(is.Customer, stripetest.Refused)
	b.stripe.Decides(is.Customer, "lost")
	b.goesTo(aprilThe(1, 10, 20))
	b.hearsAll()
	b.lastsUntilDone()
	b.goesTo(aprilThe(1, 11, 5))
	b.hearsAll()
	b.lastsUntilDone()
	if kind := b.changing().Kind; kind != service.ChangeBack {
		b.t.Fatalf("what waits is %q, want %q, or this tests nothing", kind, service.ChangeBack)
	}
	return is.Customer
}

// TestAChangeThatWaitsForAPaymentIsAskedForLessAndLess, with each look read once, for as long as it waits.
// Once April is paid it is done.
func TestAChangeThatWaitsForAPaymentIsAskedForLessAndLess(t *testing.T) { // PAY-R16, PAY-R13, design E3, phase 3 M3
	t.Parallel()
	t.Run("two weeks", func(t *testing.T) {
		t.Parallel()
		whoPays(t, "small", func(t *testing.T, b *buyer) {
			b.waitsForApril()
			b.isAskedLessAndLess("a change that waits for April", b.askedOfStripe)
		})
	})
	t.Run("each look reads once", func(t *testing.T) {
		t.Parallel()
		whoPays(t, "small", func(t *testing.T, b *buyer) {
			b.waitsForApril()
			looks := 0
			for range 8 {
				since := b.asks("GET /v1/subscriptions")
				all := b.stripe.Asked()
				b.goes(often)
				b.r.catchesUp()
				lists := 0
				for _, one := range b.stripe.Asked()[len(all):] {
					if one.Method == "GET" && one.Path == "/v1/subscriptions" {
						lists++
					}
				}
				if lists > 1 {
					t.Errorf("design E3 one turn reads the subscriptions of the customer %d times, want once: nothing was written", lists)
				}
				if b.asks("GET /v1/subscriptions") > since {
					looks++
				}
			}
			if looks == 0 {
				t.Error("PAY-R16 it isn't looked at within six minutes")
			}
		})
	})
	t.Run("paid on the third day", func(t *testing.T) {
		t.Parallel()
		whoPays(t, "small", func(t *testing.T, b *buyer) {
			customer := b.waitsForApril()
			b.turnsFor(2*day, 5*time.Minute, func() int { return 0 })
			b.paysWith(customer, stripetest.Good)
			b.hearsAll() // the card is another one, so it is tried
			b.settles()
			b.hearsAll()
			b.settles()
			b.is("PAY-R13 left to be done is", b.changing().Kind, "")
			b.is("PAY-R13 it has", b.gets(0), smallAndAll)
			if cents, _ := (ready{shop: b.shop, r: b.r, customer: customer}).paidFor(aprilBegins, mayBegins); cents != 1100 {
				t.Errorf("PAY-R13 of April %d is kept, want 1100", cents)
			}
		})
	})
}

// TestNewsAndAStartAndWhatIsDue: a look that is due in an hour comes at once with news of that customer, and
// no sooner since the program was started anew.
func TestNewsAndAStartAndWhatIsDue(t *testing.T) { // PAY-R16, design E3, phase 3 M3
	t.Parallel()
	for _, one := range []struct {
		name string
		then func(b *buyer)
		soon bool
	}{
		{"with nothing new", func(*buyer) {}, false},
		{"the program is started anew", func(b *buyer) { b.startsAgainAt(b.now().Add(time.Second)) }, false},
		{"with news of another customer", func(b *buyer) { b.buys(1, "small"); b.hearsAll() }, false},
		{"with news of that customer", func(b *buyer) {
			b.stripe.Does("POST", "subscriptions/"+b.standing(0).Subscription, "metadata[zz]", "zz")
			b.hears(b.r)
		}, true},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small", func(t *testing.T, b *buyer) {
				b.waitsForApril()
				of := b.standing(0)
				asks := func() (n int) {
					for _, one := range b.stripe.Asked() {
						if strings.HasSuffix(one.Path, "/subscriptions/"+of.Subscription) && one.Method == "GET" || one.Form.Get("customer") == of.Customer {
							n++
						}
					}
					return n
				}
				if b.turnsFor(5*time.Hour, often, asks); b.now().Before(aprilThe(1, 16, 0)) {
					t.Fatalf("design E3 by %v it was asked for %d times, want about 10", b.now(), tooManyTurns)
				}
				for before := asks(); asks() == before; { // to the next look
					if b.now().After(aprilThe(1, 19, 0)) {
						t.Fatal("PAY-R16 it isn't looked at for three hours")
					}
					b.goes(often)
					b.r.catchesUp()
				}
				one.then(b)
				if soon := len(b.turnsFor(20*time.Minute, often, asks)) > 0; soon != one.soon {
					t.Errorf("design E3 within twenty minutes of a look it is asked for: %v, want %v", soon, one.soon)
				}
			})
		})
	}
}

// TestAPressIsDoneAtOnceWhateverWaits: Stripe took no note for hours, so the next try is an hour away. An
// owner who presses once it does has it done.
func TestAPressIsDoneAtOnceWhateverWaits(t *testing.T) { // PAY-AC14, PAY-R16, design E7, phase 3 M3
	t.Parallel()
	whoPaysOtherwise(t, "big", func(t *testing.T, b *buyer, o *otherwise) {
		b.startHasRoom()
		o.is(pay.ErrAway, false)
		b.reads("design E7", b.chooses(ada, "small"), stillAsked)
		b.lastsUntilDone()
		if tried := b.turnsFor(5*time.Hour, often, o.times); len(tried) > 12 || len(tried) < 5 {
			t.Errorf("design E3 within five hours it was tried at %d turns, want 7 or so: %v", len(tried), tried)
		}
		o.is(nil, false)
		b.lands(mia, b.posts(mia, cancelling))
		b.lastsUntilDone()
		b.is("PAY-AC14 Stripe has", b.stripeHas(), "big; then nothing")
	})
}

// TestAnEmailThatIsOwedIsTriedLessAndLess: a choice was noted a month late, and the mail server is away.
// The email goes out once it is back, one to each.
func TestAnEmailThatIsOwedIsTriedLessAndLess(t *testing.T) { // PAY-R16, design E3, E7, phase 3 M3
	t.Parallel()
	whoPays(t, "big", func(t *testing.T, b *buyer) {
		b.startHasRoom()
		b.itIs(marchThe(31, 23, 0))
		_, form, _ := b.offered(ada, "small")
		mended := b.stripe.Breaks("* *", stripetest.Away)
		b.sends(ada, "small", form)
		b.goesTo(aprilThe(1, 12, 0))
		b.r.catchesUp()
		mended()
		tries := 0
		b.answers(func(string) error { tries++; return errors.New("zz the mail server is away") })
		b.hearsAll()
		b.lastsUntilDone()
		if kind := b.changing().Kind; kind != service.ChangeLate || tries == 0 {
			t.Fatalf("what waits is %q after %d emails, want %q, or this tests nothing", kind, tries, service.ChangeLate)
		}
		b.isAskedLessAndLess("an email about a change", func() int { return b.askedOfStripe() + tries })
		b.answers(nil)
		b.turnsFor(2*time.Hour, 5*time.Minute, func() int { return 0 })
		for _, who := range []string{ada, mia, runner} {
			about := 0
			for _, one := range b.lettersTo(who) {
				if strings.Contains(one, "a month late") {
					about++
				}
			}
			if about != 1 {
				t.Errorf("PAY-R16 %s has %d emails of it, want one", who, about)
			}
		}
		b.is("PAY-R16 left to be done is", b.changing().Kind, "")
	})
}

// TestMoneyThatIsOwedIsTriedLessAndLess: a second subscription was paid, and Stripe gives nothing back for
// now. It goes back once Stripe does.
func TestMoneyThatIsOwedIsTriedLessAndLess(t *testing.T) { // PAY-R14, PAY-R16, design E3, E6, phase 3 M3
	t.Parallel()
	whoPays(t, "small", func(t *testing.T, b *buyer) {
		mended := b.stripe.Breaks(backTo, stripetest.Away)
		second, _ := b.buys(0, "mail")
		b.hearsAll()
		b.lastsUntilDone()
		b.isAskedLessAndLess("the money of a second subscription", b.askedOfStripe)
		mended()
		b.turnsFor(2*time.Hour, 5*time.Minute, func() int { return 0 })
		b.is("PAY-R14 of the second one there are", b.money(second), "1 taken, 1 back")
		b.hasWritten("of the second one", 1)
	})
}

// TestWhatStripeRefusesForGoodIsTriedOnceANight: what was noted before a bigger plan can't be noted again.
func TestWhatStripeRefusesForGoodIsTriedOnceANight(t *testing.T) { // PAY-R16, design E3, E30, phase 3 M3
	t.Parallel()
	whoPaysOtherwise(t, "small", func(t *testing.T, b *buyer, o *otherwise) {
		b.hasNoted("nothing")
		b.paysWith(b.standing(0).Customer, stripetest.Refused)
		_, form, _ := b.offered(ada, "big")
		o.is(pay.ErrRequest, false)
		_ = b.sends(ada, "big", form) // refused: what waits then is looked at
		b.lastsUntilDone()
		if kind := b.changing().Kind; kind != service.ChangeOwed && kind != service.ChangeRefused {
			t.Fatalf("what waits is %q, or this tests nothing", kind)
		}
		b.goesTo(marchThe(21, 4, 0))
		b.r.round()
		b.r.catchesUp()
		for _, on := range []string{"the first day", "the second"} {
			before := o.times()
			b.turnsFor(day, 5*time.Minute, o.times)
			if n := o.times() - before; n != 1 {
				t.Errorf("design E3 on %s it was tried %d times, want once, at night", on, n)
			}
		}
		o.is(nil, false)
		b.turnsFor(day, 5*time.Minute, o.times)
		b.is("design E30 after the next night Stripe has", b.stripeHas(), "small; then nothing")
		b.hasOneLetter("PAY-R16", runner, "What was noted could not be put back", b.ids[0])
	})
}

// TestWhatIsRefusedIsNotAskedForAtEachRound: Big went back, and Stripe refuses for good to put Small back, at once and
// for the 1st. After the first tries an hour of rounds asks it nothing, and the night tries once more. It is tried
// up to the turn all the same, and once Stripe takes it April is the former plan's.
func TestWhatIsRefusedIsNotAskedForAtEachRound(t *testing.T) { // PAY-R16, PAY-R8, PAY-AC29, design E3, E28, phase 3 M3, N1
	t.Parallel()
	whoPays(t, "small", func(t *testing.T, b *buyer) {
		b.startHasRoom()
		is := b.standing(0)
		b.itIs(marchThe(27, 12, 0))
		b.paysWith(is.Customer, stripetest.Disputed)
		b.changesTo(is.Subscription, "big")
		b.paysWith(is.Customer, stripetest.Good)
		b.hearsAll()
		b.lastsUntilDone()
		var mended []func()
		for _, match := range []string{overThe1st[1], "POST /v1/subscription_schedules"} {
			mended = append(mended, b.stripe.Breaks(match, stripetest.Refuses))
		}
		tries := func() int { return b.asks("POST /v1/subscription") }
		b.stripe.Decides(is.Customer, "lost")
		b.hearsAll()
		b.lastsUntilDone()
		if b.changing().Kind == "" || tries() == 0 {
			t.Fatalf("what waits is %q after %d tries, so this tests nothing", b.changing().Kind, tries())
		}
		b.isLeftToTheNight(tries)

		b.itIs(marchThe(31, 21, 0))
		since := b.now()
		b.isTriedUpToTheTurn(since, append(b.turnsUntil(aprilThe(1, 9, 35), 4*often, tries), aprilThe(1, 9, 35)), 4*often)
		for _, does := range mended {
			does()
		}
		b.turnsUntil(aprilThe(1, 9, 59).Add(55*time.Second), often, tries)
		b.itIs(aprilThe(1, 12, 0))
		b.settles()
		b.is("PAY-AC29 on April 1 it has", b.gets(0), smallAndAll)
		b.is("PAY-AC29 on April 1 left to be done is", b.changing().Kind, "")
		if cents, _ := (ready{shop: b.shop, r: b.r, customer: is.Customer}).paidFor(aprilBegins, mayBegins); cents != 1100 {
			t.Errorf("PAY-AC29 of April %d is kept, want 1100", cents)
		}
	})
}

// TestASecondOneThatCanNotBeEndedIsNotAskedForAtEachRound: a second subscription was paid, and Stripe refuses for
// good to end it. It is left to the night too, and ends and goes back once Stripe takes it.
func TestASecondOneThatCanNotBeEndedIsNotAskedForAtEachRound(t *testing.T) { // PAY-R14, PAY-R16, design E3, E6, phase 3 M3
	t.Parallel()
	whoPays(t, "small", func(t *testing.T, b *buyer) {
		mended := b.stripe.Breaks("DELETE *", stripetest.Refuses)
		b.goes(time.Hour) // of two that began in one second neither is the earlier one
		second, subscription := b.buys(0, "mail")
		b.hearsAll()
		b.lastsUntilDone()
		tries := func() int { return b.asks("DELETE /v1/subscriptions/") }
		if tries() == 0 {
			t.Fatal("nobody tried to end it, so this tests nothing")
		}
		b.isLeftToTheNight(tries)
		mended()
		b.theNight()
		b.settles()
		b.is("PAY-R14 the second one is", b.status(subscription), "canceled")
		b.is("PAY-R14 of the second one there are", b.money(second), "1 taken, 1 back")
	})
}

// isLeftToTheNight fails where the rounds of an hour ask Stripe anything, after some minutes for the first tries,
// or where the night doesn't try once more, or the hour after it asks again.
func (b *buyer) isLeftToTheNight(tries func() int) {
	b.t.Helper()
	quiet := func(when string) {
		b.t.Helper()
		b.turnsFor(5*time.Minute, often, b.askedOfStripe)
		before, tried := b.askedOfStripe(), tries()
		b.turnsFor(time.Hour, often, b.askedOfStripe)
		if n := b.askedOfStripe() - before; n != 0 {
			b.t.Errorf("design E3 %s the rounds of an hour send Stripe %d requests, %d of them tries, want none", when, n, tries()-tried)
		}
	}
	quiet("after the first refusals")
	before := tries()
	b.theNight()
	if tries() == before {
		b.t.Error("PAY-R16 the night doesn't try it again")
	}
	quiet("after the night")
}
