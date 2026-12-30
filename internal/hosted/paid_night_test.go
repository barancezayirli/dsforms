package hosted_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What the nightly look at what was paid keeps to between its nights, and a suspension beside it (T67 of phase 6,
// after the build). The other tests are in paid_differs_test.go and paid_unheard_test.go.

// reaches is Stripe, and notes from when on a night asks for what was paid.
type reaches struct {
	hosted.Till
	since []time.Time
}

func (r *reaches) PaidSince(ctx context.Context, since time.Time, after string) ([]pay.Paid, string, error) {
	r.since = append(r.since, since)
	return r.Till.PaidSince(ctx, since, after)
}

// TestHowFarBackANightAsksWhatWasPaid: more than a week where there never was a whole night, a day before the last
// whole one began, and never more than forty days, however long the program was off.
func TestHowFarBackANightAsksWhatWasPaid(t *testing.T) { // LCH-R15, LCH-AC14
	t.Parallel()
	s, r, all := manyPay(t, 2)
	r.stops()
	till := &reaches{Till: s.client}
	r = s.starts(setup{till: till})
	reached := func(what string, want time.Duration) {
		t.Helper()
		till.since = nil
		s.sleeps(r)
		if len(till.since) != 1 || s.now().Sub(till.since[0]) != want {
			t.Errorf("LCH-R15 %s it is %v and asks from %v on, want once, %v back", what, s.now(), till.since, want)
		}
	}
	reached("in the first night", 8*day)
	reached("in the night after a whole one", 2*day)
	s.changesTo(s.standing(0).Subscription, "big") // so that somebody is asked about
	mended := s.stripe.Breaks("GET /v1/subscriptions/*", stripetest.Away)
	reached("in a night that will not be whole", 2*day)
	mended()
	reached("in the night after one that wasn't whole", 3*day)
	mended = s.stripe.Breaks("GET /v1/invoices", stripetest.Away)
	reached("in a night without the list itself", 2*day)
	mended()
	reached("in the night after it", 3*day)
	s.isMovedByHand(all[0], "small") // so that there are two to ask about
	s.changesTo(all[1], "big")
	r.stops()
	r = s.starts(setup{till: till, compare: time.Nanosecond})
	reached("in a night that has no time for the second one", 2*day)
	r.stops()
	r = s.starts(setup{till: till})
	reached("in the night after that", 3*day)
	s.at(s.now().Add(60 * day))
	reached("after two months without a night", 40*day)
}

// TestWhatStripeIsStillAskedForIsNotNamed: what was bought over something noted holds after this month here, and Stripe,
// which was paid for it, doesn't answer to the rest for two nights.
func TestWhatStripeIsStillAskedForIsNotNamed(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	for name, one := range map[string]struct {
		has, noted string
		presses    func(b *buyer) func() got
		then       string
	}{
		"a bigger plan over an end":          {"small", "nothing", pressesPlan("big"), "big"},
		"an extra over a smaller plan":       {"big", "small", pressesMail, "big mail; then small mail"},
		"a bigger plan over an extra's stop": {"small mail", "small", pressesPlan("big"), "big mail; then big"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			whoPays(t, one.has, func(t *testing.T, b *buyer) {
				b.startHasRoom()
				b.hasNoted(one.noted)
				b.itIs(marchThe(24, 16, 0))
				press := one.presses(b)
				before := b.paid()
				way := &between{to: b.stripe.Transport()}
				way.from(func(n int) (cut, lost bool) { // all but questions, once it is paid
					return b.kept(b.standing(0).Customer) > before && changes(way.requests()[n-1]), false
				})
				b.asksThrough(way)
				press()
				b.hearsAll()
				if is := b.stripeHas(); b.paid() == before || is == one.then || b.changing().Key == "" {
					t.Fatalf("Stripe has %q, and nothing is still to be asked of it, so this tests nothing", is)
				}
				for range 2 {
					b.itIs(b.nextNight())
					b.r.round()
					b.isNamed("LCH-R15 while it is still asked for", 0)
				}
				b.asksThrough(&between{to: b.stripe.Transport()})
				for range 2 {
					b.itIs(b.nextNight())
					b.r.round()
				}
				b.is("once Stripe answers it has", b.stripeHas(), one.then)
				b.isNamed("LCH-R15 once Stripe has it", 0)
			})
		})
	}
}

// TestADifferenceWhoseMarkIsLostIsToldOnceMore, rather than never: the email has gone, and the program ends before it
// is noted.
func TestADifferenceWhoseMarkIsLostIsToldOnceMore(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	s, r, all := manyPay(t, 1)
	s.at(s.now().Add(time.Hour))
	s.isMovedByHand(all[0], "big")
	s.unheard()
	s.sql(-1, "CREATE TRIGGER zz_unmarked BEFORE UPDATE ON paid_checks WHEN NEW.told = 1 BEGIN SELECT RAISE(ABORT, 'zz'); END")
	s.sleeps(r)
	s.isNamed("in the night whose mark is lost", 0, ofBig)
	r.stops()
	s.sql(-1, "DROP TRIGGER zz_unmarked")
	r = s.opens()
	for range 3 {
		s.sleeps(r)
	}
	s.isNamed("design E19 three nights later", 0, ofBig, ofBig)
}

// ---- a suspension beside it ----

// suspending are organizations that pay for Small and Email, are suspended at some time, and what is told of each in
// the nights from then until the second day after the next 1st.
var suspending = map[string]struct {
	does  func(x *aShape)
	told  []string
	oneOf []string // instead: one of these is told by the end, once
}{
	"before the 1st, open again after it": {func(x *aShape) {
		x.goesTo(lastOfIt)
		x.suspends(0)
		x.r.turn()
		x.goesTo(aprilThe(3, 12, 0))
		x.restores(0)
		x.r.turn()
		x.isSo("April isn't charged", x.money(x.customer) == "1 taken, 0 back")
	}, nil, nil},
	"on the 1st, while its bill is a draft": {func(x *aShape) {
		x.goesTo(aprilThe(1, 10, 30))
		x.suspends(0)
		x.r.turn()
		x.goesTo(aprilThe(2, 12, 0))
		x.restores(0)
		x.r.turn()
	}, nil, nil},
	"open again on the 1st, before its bill is charged": {func(x *aShape) {
		x.goesTo(marchThe(28, 12, 0))
		x.suspends(0)
		x.r.turn()
		x.goesTo(aprilThe(1, 5, 0))
		x.restores(0)
		x.r.turn()
		for _, hour := range []int{6, 9, 11, 12, 13} {
			x.at(aprilThe(1, hour, 30))
			x.r.turn()
		}
		x.isSo("April isn't charged", x.money(x.customer) == "1 taken, 0 back")
	}, nil, nil},
	"open again on the evening before the 1st, and Stripe is away until noon": {func(x *aShape) {
		x.goesTo(marchThe(28, 12, 0))
		x.suspends(0)
		x.r.turn()
		x.goesTo(marchThe(31, 20, 0))
		mended := x.stripe.Breaks("POST /v1/subscriptions/*", stripetest.Away)
		x.restores(0)
		x.r.turn()
		x.at(aprilThe(1, 12, 0))
		mended()
		x.r.turn()
		x.isSo("April isn't charged", x.money(x.customer) == "1 taken, 0 back")
	}, nil, nil},
	"on the 1st, after it was paid": {func(x *aShape) {
		x.goesTo(aprilThe(1, 12, 0))
		x.isSo("April is paid", x.money(x.customer) == "2 taken, 0 back")
		x.suspends(0)
		x.r.turn()
		x.goesTo(aprilThe(5, 12, 0))
		x.restores(0)
		x.r.turn()
	}, nil, nil},
	"open again in a month that wasn't charged, and more is bought": {func(x *aShape) {
		overTheFirst(x)
		x.passes()
		x.changesTo(x.subscription, "big", "mail")
		x.heard()
	}, nil, nil},
	"open again in a month that wasn't charged, and what is bought is undone": {func(x *aShape) {
		overTheFirst(x)
		x.passes()
		x.changesTo(x.subscription, "big", "mail")
		x.isMovedByHand(x.subscription, "small")
		x.unheard()
	}, nil, []string{"paid Big, has Small and Email", "paid Big and Email, has Small and Email", unjudged}},
	"paused by hand while its bill is a draft": {func(x *aShape) {
		x.goesTo(aprilThe(1, 9, 20))
		x.pausesByHand(x.subscription)
		x.goesOnTo(x.r, aprilThe(1, 12, 0))
		x.isSo("April isn't charged", x.money(x.customer) == "1 taken, 0 back")
	}, nil, []string{"paid Small and Email, has Small and Email, paused at Stripe", "paid nothing, has Small and Email, paused at Stripe"}},
	"it differs, and is suspended before the night": {func(x *aShape) {
		x.goesTo(midMarch)
		x.isMovedByHand(x.subscription, "big")
		x.unheard()
		x.suspends(0)
		x.r.turn()
	}, nil, nil},
	"it differs while it is suspended, and still when it is open again": {func(x *aShape) {
		x.suspends(0)
		x.r.turn()
		x.goesTo(midMarch)
		x.isMovedByHand(x.subscription, "big")
		x.unheard()
		x.sleeps(x.r)
		x.isNamed("LCH-R15 while it is suspended", 0)
		x.passes()
		x.restores(0)
		x.r.turn()
	}, []string{"paid Small and Email, has Big and Email"}, nil},
	"it was told, is suspended, and is open again as it was": {func(x *aShape) {
		x.isMovedByHand(x.subscription, "big")
		x.unheard()
		x.sleeps(x.r)
		x.isNamed("LCH-R15 before it is suspended", 0, "paid Small and Email, has Big and Email")
		x.passes()
		x.suspends(0)
		x.r.turn()
		x.sleeps(x.r)
		x.passes()
		x.restores(0)
		x.r.turn()
	}, []string{"paid Small and Email, has Big and Email"}, nil},
	"paused by hand, suspended, and open again": {func(x *aShape) {
		x.pausesByHand(x.subscription)
		x.suspends(0)
		x.r.turn()
		x.sleeps(x.r)
		x.isNamed("LCH-R15 while it is suspended", 0)
		x.passes()
		x.restores(0)
		x.r.turn()
		x.isSo("somebody's own pause is still there", x.isPausedThere(x.subscription))
	}, []string{"paid Small and Email, has Small and Email, paused at Stripe"}, nil},
	"paused by hand, and it differs too": {func(x *aShape) {
		x.isMovedByHand(x.subscription, "big")
		x.pausesByHand(x.subscription)
		x.unheard()
	}, []string{"paid Small and Email, has Big and Email, paused at Stripe"}, nil},
}

func overTheFirst(x *aShape) {
	x.goesTo(midMarch)
	x.suspends(0)
	x.r.turn()
	x.goesTo(aprilThe(5, 12, 0))
	x.restores(0)
	x.r.turn()
	x.isSo("April isn't charged", x.money(x.customer) == "1 taken, 0 back")
}

// TestWhatWasPaidBesideASuspension: a suspended one is not named, and one that is open again only for what still
// differs then.
func TestWhatWasPaidBesideASuspension(t *testing.T) { // LCH-R15, LCH-AC14, design E8 to E8d, E19
	t.Parallel()
	for name, one := range suspending {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 2, march)
			_, other := s.buys(1, "small")
			s.hears(r)
			r.minute()
			x := &aShape{shop: s, r: r}
			x.has("small", "mail")
			one.does(x)
			s.isMovedByHand(other, "big")
			s.unheard()
			s.sleeps(x.r)
			if one.oneOf == nil {
				s.isNamed("LCH-R15 the next night", 0, one.told...)
			}
			s.isNamed("LCH-AC14 of the one that differs", 1, ofBig)
			s.goesOnTo(x.r, time.Date(s.now().Year(), s.now().Month()+1, 3, 4, 0, 0, 0, time.UTC))
			if one.oneOf == nil {
				s.isNamed("LCH-R15 after the next 1st", 0, one.told...)
			} else {
				s.isToldOnce("LCH-R15 after the next 1st", 0, one.oneOf...)
			}
			if n := len(slices.DeleteFunc(s.written(), func(e string) bool { return !strings.HasPrefix(e, theyDiffer) })); n > 2 {
				t.Errorf("LCH-R15 there are %d emails about it, want one for each of the two at most", n)
			}
		})
	}
}
