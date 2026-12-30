package hosted_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Each night what was paid is held against what is there, and whoever runs the service is told once of what
// differs (T67 of phase 6). Here are the differences. Where all is right nobody is named: paid_agrees_test.go,
// and many at once are in paid_many_test.go. What is expected comes from planning/specs/ready-to-launch.md
// (LCH-R15, LCH-AC14), the design's E8 to E8d and E19, and the epic's T67. The drivers are in till_test.go,
// look_test.go, buyer_test.go and failed_crossing_test.go. Every name and price is made up.

// theyDiffer is the email of a night about all that it found: a line for each organization, as
// "<its id>: paid Big and Email, has Small". Where Stripe goes on with something else, or doesn't, the line
// says that too: ", Stripe goes on with Big", ", paused at Stripe".
const theyDiffer = "What was paid differs from what is there"

// named is what whoever runs the service was told of organization n so far, the oldest first.
func (s *shop) named(n int) (all []string) {
	s.outside.mu.Lock()
	defer s.outside.mu.Unlock()
	for _, l := range s.letters {
		if l.to != runner || l.subject != theyDiffer {
			continue
		}
		for _, piece := range l.Body {
			for _, line := range strings.Split(piece.Text, "\n") {
				if says, is := strings.CutPrefix(line, s.ids[n]+": "); is {
					all = append(all, says)
				}
			}
		}
	}
	return all
}

// isNamed fails unless whoever runs the service was told these of organization n, and nothing else of it.
func (s *shop) isNamed(what string, n int, want ...string) {
	s.t.Helper()
	if got := s.named(n); !slices.Equal(got, want) {
		s.t.Errorf("%s whoever runs the service was told %q of number %d, want %q", what, got, n, want)
	}
}

// isMovedByHand is somebody who works in Stripe and has a subscription be for another plan, with nothing asked for it.
func (s *shop) isMovedByHand(subscription, short string) {
	s.t.Helper()
	items := s.stripe.Does("GET", "subscriptions/"+subscription)["items"].(map[string]any)["data"].([]any)
	for _, one := range items {
		item := one.(map[string]any)
		if product := item["price"].(map[string]any)["product"]; product != s.product["mail"] {
			if got := s.stripe.Does("POST", "subscriptions/"+subscription, "items[0][id]", item["id"].(string), "items[0][price]", s.price[short], "proration_behavior", "none"); got["error"] != nil {
				s.t.Fatalf("Stripe refuses it: %v", got["error"])
			}
			return
		}
	}
	s.t.Fatal("there is no plan to change")
}

// asksThrough has the service of a buyer ask Stripe by this way from now on.
func (b *buyer) asksThrough(w *between) {
	b.t.Helper()
	client, err := stripepay.New(stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: "https://stripe.invalid", Direct: w, Now: b.now})
	b.must(err)
	b.till.Till = client
}

// inTheInstant does something right before the service sends the next note for the 1st, after it has read what
// there is. It gives whether that has come.
func (b *buyer) inTheInstant(does func()) (met func() bool) {
	b.t.Helper()
	w, is := &between{to: b.stripe.Transport()}, false
	w.from(func(n int) (cut, lost bool) {
		if !is && strings.HasPrefix(w.requests()[n-1], "POST /v1/subscription_schedules/") {
			is = true
			does()
		}
		return false, false
	})
	b.asksThrough(w)
	return func() bool { return is }
}

// aNight is the next night with its round, in which nothing is changed at Stripe for organization 0, nor here.
func (b *buyer) aNight() {
	b.t.Helper()
	b.itIs(b.nextNight())
	b.changesNothing(b.r.round)
}

func (b *buyer) changesNothing(does func()) {
	b.t.Helper()
	there, here, paid, since := b.stripeHas(), b.gets(0), b.paid(), len(b.stripe.Asked())
	does()
	b.is("design E19 after the night Stripe has", b.stripeHas(), there)
	b.is("design E19 after the night it has", b.gets(0), here)
	if now := b.paid(); now != paid {
		b.t.Errorf("design E19 before the night %d were paid, and after it %d", paid, now)
	}
	for _, one := range b.stripe.Asked()[since:] {
		if one.Method != "GET" {
			b.t.Errorf("design E19 the night asks Stripe for a change: %s %s", one.Method, one.Path)
		}
	}
}

// ---- the first two known ones: something was paid in the instant between the last look and the note ----

// crossings are the choices that are noted for the 1st over a purchase of that instant. A note sends the prices
// of this month, so what was just bought is gone, and its money is not.
var crossings = map[string]struct {
	has, noted string // what they pay for, and what is noted already
	chooses    func(b *buyer) got
	buys       []string // all that they have with it
	from       string   // the page of what is bought
	told       string
}{
	"an extra is stopped": {has: "small mail", chooses: func(b *buyer) got { return b.asksAt(0, ada, "POST", b.extraPage()+"/stop", nil) },
		buys: []string{"big", "mail"}, from: "big", told: "paid Big and Email, has Small and Email"},
	"a smaller plan is chosen": {has: "big", chooses: func(b *buyer) got { return b.chooses(ada, "small") },
		buys: []string{"huge"}, from: "huge", told: "paid Huge, has Big"},
	"a smaller plan is taken back": {has: "big", noted: "small", chooses: func(b *buyer) got { return b.keeps(ada) },
		buys: []string{"huge"}, from: "huge", told: "paid Huge, has Big"},
	"it is to end after all": {has: "big", noted: "small", chooses: func(b *buyer) got { return b.asksAt(0, ada, "POST", thePlan+"/cancel", nil) },
		buys: []string{"huge"}, from: "huge", told: "paid Huge, has Big"},
}

// crossingsAt are the moments of the choice: in the middle of a month, and on its last evening, after which the
// night comes when the next month has begun here and not yet at Stripe.
var crossingsAt = map[string]time.Time{"in the month": marchThe(24, 16, 0), "on the last evening": marchThe(31, 23, 50)}

// sellsHuge adds a third plan to the two.
func (b *buyer) sellsHuge() {
	b.t.Helper()
	b.sells("huge", "Huge", 9900, "formward=plan place=4 forms=51 users=41 submissions=910 held_days=29 emails=610 agents=yes")
	b.hearsAll()
}

// crossed has each of them happen at each moment, with the news of it and without, and then goes on with it. bought has what is bought be paid in
// the instant that it says.
func crossed(t *testing.T, bought func(b *buyer, from string, all []string) (inTheInstant func()), do func(t *testing.T, b *buyer, told string)) {
	t.Helper()
	for what, one := range crossings {
		for n := range 2 * len(crossingsAt) {
			when := []string{"in the month", "on the last evening"}[n%2]
			at, news := crossingsAt[when], n < 2
			t.Run(fmt.Sprintf("%s, %s, with news %v", what, when, news), func(t *testing.T) {
				t.Parallel()
				whoPays(t, one.has, func(t *testing.T, b *buyer) {
					b.stripe.Takes(1) // or what is left of a last evening is asked for with the next month
					b.startHasRoom()
					b.sellsHuge()
					if one.noted != "" {
						b.hasNoted(one.noted)
					}
					b.itIs(at.Add(-5 * time.Minute))
					lands := bought(b, one.from, one.buys)
					b.itIs(at)
					before := b.paid()
					met := b.inTheInstant(lands)
					if g := one.chooses(b); g.code >= 400 || g.told != "" {
						t.Fatalf("the choice is answered %d, and says %q: %s", g.code, g.told, g.words)
					}
					b.goes(time.Second)
					if !met() || b.paid() == before {
						t.Fatal("nothing was paid in the instant before the note, so this tests nothing")
					}
					b.asksThrough(&between{to: b.stripe.Transport()})
					if !news {
						b.unheard()
					}
					b.hearsAll()
					b.isNamed("before the night", 0)
					do(t, b, one.told)
				})
			})
		}
	}
}

// inAnotherTab is a purchase that somebody pays on another page.
func inAnotherTab(b *buyer, _ string, all []string) func() {
	return func() { b.changesTo(b.standing(0).Subscription, all...) }
}

// lostOnItsWay is a press that Stripe takes long for: whoever pressed was told nothing of it, and it is done
// later all the same.
func lostOnItsWay(b *buyer, from string, _ []string) func() {
	lands := b.stripe.Late("POST /v1/subscriptions/*", "items[0][price]")
	pressesPlan(from)(b)()
	return lands
}

// TestWhatWasPaidInTheInstantBeforeANoteIsToldTheNextNight, once, and nothing is changed by that.
func TestWhatWasPaidInTheInstantBeforeANoteIsToldTheNextNight(t *testing.T) { // LCH-AC14, LCH-R15, design E19
	t.Parallel()
	crossed(t, inAnotherTab, toldOnceOfTheCrossing)
}

// TestALostPurchaseThatLandsLateIsToldTheNextNight: it is one of our own, which landed in that instant.
func TestALostPurchaseThatLandsLateIsToldTheNextNight(t *testing.T) { // LCH-AC14, LCH-R15, design E19
	t.Parallel()
	crossed(t, lostOnItsWay, toldOnceOfTheCrossing)
}

func toldOnceOfTheCrossing(t *testing.T, b *buyer, told string) {
	t.Helper()
	b.aNight()
	b.isNamed("LCH-AC14 the next night", 0, told)
	b.isNamed("LCH-AC14 who pays nothing", 1)
	for _, one := range b.written() {
		if strings.Contains(one, "zz-name") || strings.Contains(one, "@") {
			t.Errorf("LCH-R15 the email has more of them than the number: %s", one)
		}
	}
	for range 3 {
		b.itIs(b.nextNight())
		b.r.round()
	}
	b.isNamed("LCH-AC14 three nights later", 0, told)
}

// TestOnceItsMoneyIsBackACrossingIsRight, and another one after it is told anew.
func TestOnceItsMoneyIsBackACrossingIsRight(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	whoPays(t, "small mail", func(t *testing.T, b *buyer) {
		const told = "paid Big and Email, has Small and Email"
		customer := b.standing(0).Customer
		crosses := func(choice string) {
			t.Helper()
			lands := inAnotherTab(b, "", []string{"big", "mail"})
			met := b.inTheInstant(lands)
			if g := b.asksAt(0, ada, "POST", b.extraPage()+choice, nil); g.code >= 400 || g.told != "" {
				t.Fatalf("the choice is answered %d, and says %q: %s", g.code, g.told, g.words)
			}
			if !met() {
				t.Fatal("nothing was noted, so this tests nothing")
			}
			b.asksThrough(&between{to: b.stripe.Transport()})
			b.hearsAll()
		}
		b.itIs(marchThe(22, 12, 0))
		crosses("/stop")
		b.aNight()
		b.isNamed("LCH-R15 it differs, and", 0, told)
		b.paysBack(customer, 0, 0)
		b.hearsAll()
		b.aNight()
		b.isNamed("LCH-R15 its money is back, and", 0, told)
		b.itIs(marchThe(25, 12, 0))
		crosses("/keep")
		b.aNight()
		b.isNamed("LCH-R15 it differs anew, and", 0, told, told)
	})
}

// ---- the third known one: paid back on the last evening of a month, while closing fails ----

// TestPaidBackOnTheLastEveningWhileClosingFails: a bigger plan goes back while another one waits for the bank,
// and as long as that can't be closed Stripe goes on with the bigger one. Whoever runs the service hears of it
// hours before Stripe charges the new month for it.
func TestPaidBackOnTheLastEveningWhileClosingFails(t *testing.T) { // LCH-AC14, LCH-R15, design E19
	t.Parallel()
	for how, trouble := range map[string]stripetest.Trouble{"without an answer": stripetest.Away, "refused": stripetest.Names} {
		for _, waits := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, another one waits %v", how, waits), func(t *testing.T) {
				t.Parallel()
				whoPays(t, "small mail", func(t *testing.T, b *buyer) {
					b.sellsHuge()
					b.itIs(marchThe(28, 16, 0))
					is := b.standing(0)
					b.changesTo(is.Subscription, "big", "mail")
					b.hearsAll()
					b.itIs(marchThe(31, 21, 0))
					var want []string
					if waits {
						b.paysWith(is.Customer, stripetest.Asks)
						made, err := b.client.Change(t.Context(), "zz-huge", is.Subscription, b.priced("huge", "mail"), b.now())
						b.must(err)
						if made.Page == "" {
							t.Fatal("nothing waits for the bank, so this tests nothing")
						}
						mended := b.stripe.Breaks("POST /v1/invoices/*/void", trouble)
						defer mended()
						want = []string{"paid Small and Email, has Small and Email, Stripe goes on with Big and Email"}
					}
					b.paysBack(is.Customer, 0, 0)
					b.hearsAll()
					b.is("PAY-AC29 its money is back, and it has", b.gets(0), hadAll)
					b.itIs(b.nextNight())
					b.r.round()
					b.isNamed("LCH-AC14 in the night before the 1st is charged", 0, want...)
					b.is("design E19 after that night it has", b.gets(0), hadAll)
					b.itIs(b.nextNight())
					b.r.round()
					b.isNamed("LCH-AC14 a night later", 0, want...)
				})
			})
		}
	}
}

// ---- it differs, is right, and differs anew ----

// TestADifferenceIsToldOnceUntilItIsRight, also by a program that starts anew each day. Another one is told
// of beside it, and what was right in between is told again.
func TestADifferenceIsToldOnceUntilItIsRight(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	const first = "paid Small, has Big"
	for _, starts := range []bool{false, true} {
		for _, news := range []bool{false, true} { // by the news of it, or by the night alone
			t.Run(fmt.Sprintf("starts anew %v, by news %v", starts, news), func(t *testing.T) {
				t.Parallel()
				s, r := opensAt(t, 2, march)
				_, one := s.buys(0, "small")
				_, other := s.buys(1, "small")
				s.hears(r)
				r.minute()
				night := func(does func()) {
					t.Helper()
					s.at(s.now().Add(time.Hour))
					if does != nil {
						does()
						if news {
							s.hears(r)
							r.minute()
						}
						s.unheard()
					}
					s.sleeps(r)
					if starts {
						r.stops()
						r = s.opens()
					}
				}
				night(nil)
				s.isNamed("LCH-R15 where all is right", 0)
				night(func() { s.isMovedByHand(one, "big") })
				s.isNamed("LCH-R15 it differs, and", 0, first)
				night(nil)
				s.isNamed("LCH-R15 it is as it was, and", 0, first)
				night(func() { s.isMovedByHand(other, "big") })
				s.isNamed("LCH-R15 another one differs, and", 0, first)
				s.isNamed("LCH-R15 another one differs, and", 1, first)
				night(func() { s.isMovedByHand(one, "small") })
				s.isNamed("LCH-R15 it is right, and", 0, first)
				night(func() { s.isMovedByHand(one, "big") })
				s.isNamed("LCH-R15 it differs anew, and", 0, first, first)
				night(nil)
				s.isNamed("LCH-R15 a night later", 0, first, first)
				s.isNamed("LCH-R15 a night later", 1, first)
			})
		}
	}
}

// TestAnotherDifferenceOfTheSameOneIsTold: it differs in another way than before.
func TestAnotherDifferenceOfTheSameOneIsTold(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	s, r := opensAt(t, 1, march)
	_, one := s.buys(0, "small")
	s.hears(r)
	r.minute()
	s.at(s.now().Add(time.Hour))
	s.isMovedByHand(one, "big")
	s.unheard()
	s.sleeps(r)
	s.isNamed("design E19 it differs, and", 0, "paid Small, has Big")
	s.changesTo(one, "big", "mail") // which is paid
	s.unheard()
	for range 2 {
		s.sleeps(r)
	}
	s.isNamed("design E19 it differs in another way, and", 0, "paid Small, has Big", "paid Small and Email, has Big and Email")
}

// ---- the email of it ----

// TestAnEmailThatFailsIsTriedTheNextNight, and not where it is right by then. That the month is over by then mends
// nothing: what was paid for the old one stays paid.
func TestAnEmailThatFailsIsTriedTheNextNight(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	away := errors.New("zz the mail server is away")
	for _, starts := range []bool{false, true} {
		for what, tc := range map[string]struct {
			at    time.Time // when it begins to differ
			right bool      // before the next night
			want  []string
		}{
			"in the month":                          {marchThe(24, 12, 0), false, []string{"paid Small, has Big"}},
			"right before the next night":           {marchThe(24, 12, 0), true, nil},
			"and the month is over by the next one": {marchThe(31, 12, 0), false, []string{"paid Small, has Big"}},
		} {
			t.Run(fmt.Sprintf("%s, starts anew %v", what, starts), func(t *testing.T) {
				t.Parallel()
				s, r := opensAt(t, 1, march)
				_, one := s.buys(0, "small")
				s.hears(r)
				r.minute()
				s.goesOnTo(r, tc.at)
				s.isMovedByHand(one, "big")
				s.unheard()
				tried := 0
				s.answersInTurn(func(line string) error {
					if strings.Contains(line, theyDiffer) {
						tried++
						return away
					}
					return nil
				})
				s.sleeps(r)
				if tried != 1 {
					t.Errorf("LCH-R15 in the night in which the mail server refuses it is tried %d times, want once", tried)
				}
				s.isNamed("LCH-R15 the mail server refuses, and", 0)
				if starts {
					r.stops()
					r = s.opens()
				}
				s.answers(nil)
				if tc.right {
					s.at(s.now().Add(time.Hour))
					s.isMovedByHand(one, "small")
					s.unheard()
				}
				s.sleeps(r)
				s.isNamed("LCH-R15 the next night", 0, tc.want...)
				s.sleeps(r)
				s.isNamed("LCH-R15 a night later", 0, tc.want...)
			})
		}
	}
}

// TestADifferenceWhoseEmailMayHaveArrivedIsNotToldAgain: the mail server had all of it, and its answer never came.
func TestADifferenceWhoseEmailMayHaveArrivedIsNotToldAgain(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	s, r := opensAt(t, 1, march)
	_, one := s.buys(0, "small")
	s.hears(r)
	r.minute()
	s.at(s.now().Add(time.Hour))
	s.isMovedByHand(one, "big")
	s.unheard()
	tried := 0
	s.answersInTurn(func(line string) error {
		if strings.Contains(line, theyDiffer) {
			tried++
			return unsure{}
		}
		return nil
	})
	for range 3 {
		s.sleeps(r)
	}
	if tried != 1 {
		t.Errorf("design E19 it was handed over %d times, want once", tried)
	}
}

// ---- paused at Stripe, and not suspended here ----

// TestAPauseByHandIsToldAndLeft: they would go on for nothing. It is told once, however long it lasts, and again
// where there is another one.
func TestAPauseByHandIsToldAndLeft(t *testing.T) { // LCH-R15, design E8, E8d, E19
	t.Parallel()
	const told, unpaid = "paid Small and Email, has Small and Email, paused at Stripe", "paid nothing, has Small and Email"
	s, r, customers, subscriptions := bothPay(t)
	s.pausesByHand(subscriptions[0])
	s.unheard()
	s.sleeps(r)
	s.isNamed("LCH-R15 paused by hand, and", 0, told)
	s.pausedIs("design E8 by hand,", true, subscriptions[0])
	s.goesOnTo(r, mayFirst.Add(2*day))
	s.isNamed("LCH-R15 two months later", 0, told)
	s.pausedIs("design E8 two months later", true, subscriptions[0])
	s.is("design E8 two months later there are", s.money(customers[0]), "1 taken, 0 back")
	s.stripe.Does("POST", "subscriptions/"+subscriptions[0], "pause_collection", "")
	s.unheard()
	s.goesOnTo(r, mayFirst.Add(5*day))
	s.isNamed("LCH-R15 it goes on, and nobody paid for May:", 0, told, unpaid)
	s.goesOnTo(r, juneFirst.Add(2*day)) // which is paid
	s.isNamed("LCH-R15 June is paid, and", 0, told, unpaid)
	s.pausesByHand(subscriptions[0])
	s.unheard()
	s.sleeps(r)
	s.isNamed("LCH-R15 paused again, and", 0, told, unpaid, told)
	s.isNamed("LCH-R15 of the other one", 1)
}

// TestAPauseThatACopyDoesNotKnowIsTold: the database of before a suspension was put back, so the organization is open
// again, which whoever runs the service has to know. That the pause ends is the look's (E8c), and not of the telling.
func TestAPauseThatACopyDoesNotKnowIsTold(t *testing.T) { // LCH-R15, design E8c, E19
	t.Parallel()
	const told = "paid Small and Email, has Small and Email, paused at Stripe"
	s, r, _, subscriptions := bothPay(t)
	before := filepath.Join(t.TempDir(), "before.db")
	s.sql(-1, "VACUUM INTO '"+before+"'")
	s.suspends(0)
	r.turn()
	s.pausedIs("suspended", true, subscriptions[0]) // or this tests nothing
	r.stops()
	for _, one := range []string{"-wal", "-shm"} {
		if err := os.Remove(s.file(-1) + one); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
	s.must(os.Rename(before, s.file(-1)))
	s.by(func(m *service.Main) error {
		is, err := m.Suspended(s.ids[0])
		if err == nil && !is.At.IsZero() {
			t.Error("the copy knows of the suspension, so this tests nothing")
		}
		return err
	})
	r = s.opens()
	s.unheard()
	s.sleeps(r)
	s.isNamed("LCH-R15 put back, and", 0, told)
	s.goesOnTo(r, march.Add(4*day))
	s.pausedIs("design E8c open, as the copy says", false, subscriptions...)
	s.isNamed("LCH-R15 days later", 0, told)
	s.isNamed("LCH-R15 of the other one", 1)
}
