package hosted_test

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

// A bigger plan, or an extra, that Stripe takes longer for than we wait (the end of phase 3, M7). Whoever
// pressed waits ten seconds, and Stripe does it a while later all the same. Until a minute has gone by since
// the press nothing says that it was never asked, so what was noted before isn't noted again. What is
// expected comes from planning/specs/payments.md (PAY-R8, PAY-AC13, PAY-AC16), the design's E7 and E30, and what
// the coordinator decided for the end of phase 3.

// takesLong are presses that take something more than what is there, with something noted for the 1st. An extra
// that stops goes on to stop whichever plan is chosen, and one that is new stays beside the smaller plan.
var takesLong = []struct {
	name       string
	has, noted string
	item       string // of the request that takes long
	presses    func(b *buyer) func() got
	then       string // what Stripe has once it landed
	april      string // and what they have from April 1 on
	instead    string // and where it never does, with what was noted
}{
	{"a bigger plan over an end", "small", "nothing", "items[0][price]", pressesPlan("big"), "big", "big", "small; then nothing"},
	{"a bigger plan over an extra that stops", "small mail", "small", "items[0][price]", pressesPlan("big"), "big mail; then big", "big", "small mail; then small"},
	{"an extra over a smaller plan", "big", "small", "items[0][price]", func(b *buyer) func() got {
		m := offered.FindStringSubmatch(b.opens(ada, b.extraPage()).body)
		if m == nil {
			b.t.Fatal("the page of the extra has no offer")
		}
		return func() got { return b.asksAt(0, ada, "POST", b.extraPage(), url.Values{"offer": {m[1]}}) }
	}, "big mail; then small mail", "small mail", "big; then small"},
}

func pressesPlan(short string) func(b *buyer) func() got {
	return func(b *buyer) func() got {
		_, form, _ := b.offered(ada, short)
		return func() got { return b.asksAt(0, ada, "POST", b.payFor(short), form) }
	}
}

// looksUntil has the service look every ten seconds until so long after the press.
func (b *buyer) looksUntil(pressed time.Time, after time.Duration, each func()) {
	b.t.Helper()
	for b.now().Sub(pressed) < after {
		b.goes(min(10*time.Second, after-b.now().Sub(pressed)))
		b.must(b.r.Look(b.t.Context(), b.ids[0]))
		b.r.LookAtStripe(b.t.Context()) // and waits for nothing that is under way, which would take the minute
		each()
	}
}

func TestWhatStripeTakesLongForIsNotTakenForNeverAsked(t *testing.T) { // PAY-R8, PAY-AC13, PAY-AC16, design E7, E30, phase 3 M7
	t.Parallel()
	for _, one := range takesLong {
		for _, lands := range []time.Duration{0, 15 * time.Second, 40 * time.Second, 55 * time.Second} { // 0 for never
			name := one.name + ", it lands after " + lands.String()
			if lands == 0 {
				name = one.name + ", and never comes"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				whoPays(t, one.has, func(t *testing.T, b *buyer) {
					b.startHasRoom()
					b.hasNoted(one.noted)
					press := one.presses(b)
					had := b.paid()
					land := b.stripe.Late("POST /v1/subscriptions/*", one.item)
					pressed := b.now()
					press()
					if took := b.now().Sub(pressed); took < 9*time.Second || took > 11*time.Second {
						t.Fatalf("design E7 the press took %v, want ten seconds, or this tests nothing", took)
					}
					notAgain := func() {
						if has := b.stripeHas(); strings.Contains(has, "; then ") {
							t.Errorf("phase 3 M7 %v after the press Stripe has %q, want nothing noted yet", b.now().Sub(pressed), has)
						}
						b.reads("phase 3 M7 while it is on its way", b.opens(ada, thePlan), beingConfirmed)
					}
					if lands == 0 {
						b.looksUntil(pressed, 55*time.Second, notAgain)
						b.goesTo(pressed.Add(65 * time.Second))
						b.settles()
						b.is("design E30 once it is known that it never comes Stripe has", b.stripeHas(), one.instead)
						b.is("design E30 left to be done is", b.changing().Kind, "")
						b.reads("design E30", b.opens(ada, thePlan), "not: "+beingConfirmed)
						if cents := b.paid() - had; cents != 0 {
							t.Errorf("PAY-AC13 %d is taken for nothing", cents)
						}
						return
					}
					b.looksUntil(pressed, lands, notAgain)
					land()
					b.hearsAll()
					b.settles()
					b.is("PAY-AC13 once it landed Stripe has", b.stripeHas(), one.then)
					now, _, _ := strings.Cut(one.then, ";")
					b.is("PAY-AC13 it has", b.gets(0), has(strings.Fields(now)))
					b.is("PAY-AC13 left to be done is", b.changing().Kind, "")
					customer := b.standing(0).Customer
					b.is("PAY-AC13 there are", b.money(customer), "2 taken, 0 back")
					b.itIs(aprilThe(1, 12, 0))
					b.is("PAY-R8 on April 1 it has", b.gets(0), has(strings.Fields(one.april)))
					b.is("PAY-R8 on April 1 there are", b.money(customer), "3 taken, 0 back")
				})
			})
		}
	}
}
