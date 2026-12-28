package hosted_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// An extra that is stopped or kept with a Stripe that is away, that refuses, and around the turn of a
// month (T25 of phase 3), with the shop of buyer_test.go. Each order of several choices is asked by
// hosted_extras*_test.go and hosted_change_*_test.go.

// theLastHour is an hour before March is over here.
var theLastHour = time.Date(2027, time.March, 31, 23, 0, 0, 0, time.UTC)

func (b *buyer) stopsMail() got { b.t.Helper(); return b.presses1(b.extraPage()+"/stop", nil) }
func (b *buyer) keepsMail() got { b.t.Helper(); return b.presses1(b.extraPage()+"/keep", nil) }

// goesTo lets the time pass until a moment.
func (b *buyer) goesTo(at time.Time) { b.t.Helper(); b.goes(at.Sub(time.Now())) }

// settles is the service, which looks at what it has to do three times, as it does each minute.
func (b *buyer) settles() {
	b.t.Helper()
	for range 3 {
		b.goes(time.Minute)
		b.r.LookAtStripe(context.Background())
	}
}

// from1st is what Stripe has now and from the 1st on, by the short names of what is sold.
func (b *buyer) from1st() string {
	b.t.Helper()
	sub, err := b.client.Subscription(context.Background(), b.standing(0).Subscription)
	b.must(err)
	names := func(ids []string) string {
		var all []string
		for short, id := range b.price {
			if slices.Contains(ids, id) {
				all = append(all, short)
			}
		}
		slices.Sort(all)
		return strings.Join(all, "+")
	}
	var now, next []string
	for _, p := range sub.Prices {
		now = append(now, p.ID)
	}
	for _, p := range sub.Next {
		next = append(next, p.ID)
	}
	switch {
	case !sub.EndsAt.IsZero():
		return names(now) + ", then nothing"
	case !sub.NextAt.IsZero():
		return names(now) + ", then " + names(next)
	}
	return names(now)
}

// told are the emails with this subject to somebody.
func (b *buyer) toldOf(who, subject string) (all []string) {
	b.outside.mu.Lock()
	defer b.outside.mu.Unlock()
	for _, l := range b.letters {
		if l.to == who && l.subject == subject {
			all = append(all, fmt.Sprint(l.Letter))
		}
	}
	return all
}

// isTold fails unless each owner, and nobody else of the organization, has one email with this
// subject that says all this.
func (b *buyer) isTold(item, subject string, says ...string) {
	b.t.Helper()
	for who, want := range map[string]int{ada: 1, mia: 1, omar: 0} {
		all := b.toldOf(who, subject)
		if len(all) != want {
			b.t.Errorf("%s %s has %d emails %q, want %d", item, who, len(all), subject, want)
			continue
		}
		for _, words := range says {
			if want == 1 && !strings.Contains(all[0], words) {
				b.t.Errorf("%s the email to %s does not say %q: %s", item, who, words, all[0])
			}
		}
	}
}

func (b *buyer) stands(item, want string) {
	b.t.Helper()
	if got := b.from1st(); got != want {
		b.t.Errorf("%s Stripe has %q, want %q", item, got, want)
	}
}

// buysMail has mail added to the plan that they have, or alone where they have none.
func (b *buyer) buysMail(plan string) {
	b.t.Helper()
	if plan == "" {
		b.opens(ada, b.extraPage()) // which names the sum
		p := b.ofStripe("an extra alone", b.presses1(b.extraPage(), nil))
		b.paysOn(p)
		b.follows(ada, p.back)
		b.follows(ada, p.back)
		return
	}
	b.paidFor(plan)
	if g := b.adds(); g.to != thePlan {
		b.t.Fatalf("email is not added: %d, to %q: %s", g.code, g.to, g.words)
	}
}

func TestAnExtraIsStoppedAndKeptWithStripeAway(t *testing.T) { // PAY-AC16, PAY-AC10, PAY-R16
	t.Parallel()
	for plan, one := range map[string]struct{ stopped, kept string }{
		"":      {"mail, then nothing", "mail"},
		"small": {"mail+small, then small", "mail+small"},
	} {
		t.Run("beside "+plan, func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				b.buysMail(plan)
				for _, press := range []struct {
					what string
					does func() got
					want string
				}{{"stopped", b.stopsMail, one.stopped}, {"kept", b.keepsMail, one.kept}} {
					mended := b.stripe.Breaks("* *", stripetest.Away)
					if g := press.does(); g.to != thePlan {
						t.Errorf("PAY-AC10 %s it is answered %d, to %q", press.what, g.code, g.to)
					}
					b.says1("PAY-AC10 "+press.what, b.opens(ada, thePlan), beingConfirmed)
					mended()
					b.goes(10 * time.Second) // "It usually takes a few seconds", and nobody presses again
					b.stands("PAY-AC10 "+press.what+", ten seconds later", press.want)
					b.settles()
					b.stands("PAY-AC10 "+press.what, press.want)
					if g := b.opens(ada, thePlan); g.says(beingConfirmed) {
						t.Errorf("PAY-AC10 %s, it still says that it is being confirmed: %s", press.what, g.words)
					}
				}
			})
		})
	}
}

func TestAnExtraThatIsStoppedTooLateStopsWithTheNextMonth(t *testing.T) { // PAY-AC16, PAY-R8, design E22
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		b.buysMail("small")
		b.goesTo(theLastHour)
		mended := b.stripe.Breaks("* *", stripetest.Away)
		b.stopsMail()
		b.goesTo(inApril(1, 12))
		mended()
		b.settles()
		b.stands("PAY-R8 stopped too late", "mail+small, then small")
		b.isTold("PAY-R8", "Your plan changes a month later", "Email", "April 1", "May 1")
		b.names("PAY-R8 stopped too late", b.hasWritten("PAY-R8 stopped too late", 1), "Email", b.ids[0])
		b.settles()
		b.isTold("PAY-R8 an hour later", "Your plan changes a month later")
		b.goesTo(time.Date(2027, time.May, 1, 12, 0, 0, 0, time.UTC))
		b.hears(b.r)
		b.settles()
		b.stands("PAY-R8 in May", "small")
	})
}

func TestAnExtraThatIsKeptTooLateStaysOver(t *testing.T) { // PAY-AC16, PAY-AC10, design E22
	t.Parallel()
	const notKept = "Email could not be kept"
	for plan, has := range map[string]string{"": "Start with 0 emails", "small": onSmall} {
		for _, refused := range []bool{false, true} {
			t.Run("beside "+plan+map[bool]string{true: ", and an email is refused"}[refused], func(t *testing.T) {
				t.Parallel()
				atTheTill(t, func(t *testing.T, b *buyer) {
					b.buysMail(plan)
					b.stopsMail()
					b.goesTo(theLastHour)
					mended := b.stripe.Breaks("* *", stripetest.Away)
					b.keepsMail()
					b.goesTo(inApril(1, 12))
					mended()
					if refused {
						b.outside.answers(func(line string) error {
							if strings.Contains(line, mia) {
								return context.DeadlineExceeded
							}
							return nil
						})
						b.settles()
						if n := len(b.toldOf(mia, notKept)); n != 0 {
							t.Fatalf("mia has %d emails, and each was refused", n)
						}
						b.outside.answers(nil)
						b.goes(2 * time.Hour)
					}
					b.settles()
					b.isTold("design E22", notKept, " chose before April 1 to keep Email. We could not reach our payment provider in time, so it stopped as was noted before, and nothing is charged for it.",
						"You can add it again on the page of your plan.")
					b.names("design E22 kept too late", b.hasWritten("design E22 kept too late", 1), "Email", b.ids[0])
					b.hears(b.r)
					b.settles()
					b.is("design E22 it has", b.gets(0), has)
					b.isTold("design E22 later", notKept)
				})
			})
		}
	}
}

// TestTwoChoicesThatCameTooLateAreToldInOneEmail, as sentences: what was wanted of the plan and of the
// extra, and what there is instead. Which of them comes out is asked by TestTwoChoicesWhileStripeIsAwayOverTheTurn.
func TestTwoChoicesThatCameTooLateAreToldInOneEmail(t *testing.T) { // PAY-AC14, PAY-AC16, PAY-R16, design E7, E22; D5
	t.Parallel()
	const (
		later, over = "Your plan changes a month later", "Your plan could not be kept"
		away        = "We could not reach our payment provider in time, so "
		charged     = away + "April was charged as before."
		stopped     = "Email stopped as was noted before, and nothing is charged for it."
		rights      = "Write to " + runner + " and we will put this right."
	)
	smaller := func(b *buyer, form url.Values) got { return b.sends(ada, "small", form) }
	keep := func(b *buyer, _ url.Values) got { return b.keepsPlan() }
	stopIt := func(b *buyer, _ url.Values) got { return b.stopsMail() }
	keepIt := func(b *buyer, _ url.Values) got { return b.keepsMail() }
	for what, one := range map[string]struct {
		noted           string
		first, second   func(b *buyer, form url.Values) got
		stripe, subject string
		says            string
	}{
		"a smaller plan, and no email": {"", smaller, stopIt, "big mail; then small", later,
			"zz-name 0 was to go down to Small and Email was to stop on April 1. " + charged + " It changes on May 1 now. " + rights},
		"a smaller plan, and email after all": {"big", smaller, keepIt, "big; then small", later,
			"zz-name 0 was to go down to Small on April 1. " + charged + " It goes down on May 1 now. " + stopped + " " + rights},
		"the plan after all, and no email": {"small mail", keep, stopIt, "small mail; then small", later,
			"Email was to stop for zz-name 0 on April 1. " + charged + " It stops on May 1 now. The plan that was chosen last could not be put back: it is on the Small plan now. " + rights},
		"the plan and email after all": {"small", keep, keepIt, "small", over,
			"zz-name 0 chose before April 1 to go on with a plan. " + away + "it is on the Small plan now. " + stopped + " You can choose a plan again on the page of your plan."},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "big mail", func(t *testing.T, b *buyer) {
				if one.noted != "" {
					b.hasNoted(one.noted)
				}
				b.goesTo(theLastHour)
				_, form, _ := b.offered(ada, "small")
				mended := b.stripe.Breaks("* *", stripetest.Away)
				defer mended()
				one.first(b, form)
				one.second(b, form)
				b.reads("design E7", b.opens(ada, thePlan), stillAsked)
				b.goesTo(inApril(1, 12))
				mended()
				b.hearsAll()
				b.lastsUntilDone()
				b.is("PAY-AC14 Stripe has", b.stripeHas(), one.stripe)
				b.itIs(b.now().Add(day))
				b.isTold("PAY-R16", one.subject) // and an admin is not
				for _, who := range []string{ada, mia} {
					b.hasOneLetter("PAY-R16", who, one.subject, one.says)
				}
			})
		})
	}
}

func TestAStopThatStripeRefusesIsSaid(t *testing.T) { // PAY-AC16, design E7
	t.Parallel()
	const no = "That could not be done."
	atTheTill(t, func(t *testing.T, b *buyer) {
		b.buysMail("small")
		b.till.no.Store(true)
		_ = b.stopsMail()
		b.till.no.Store(false)
		b.says1("design E7", b.opens(ada, thePlan), no)
		if g := b.opens(ada, thePlan); g.says(no) {
			t.Errorf("design E7 it says so again: %s", g.words)
		}
		b.settles()
		b.stands("design E7 refused", "mail+small")
		b.hasWritten("design E7 refused", 1)
		b.stopsMail()
		b.stands("design E7 pressed again", "mail+small, then small")
	})
}

func TestAnExtraIsStoppedInTheFirstHoursAtOnce(t *testing.T) { // PAY-AC16, PAY-R9, design E22
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		b.buysMail("small")
		b.goesTo(inApril(1, 5))
		b.says1("design E22 at 05:00", b.presses1(b.extraPage()+"/stop", url.Values{"ask": {"first"}}), "Stop email?", "has not been charged yet", "From now on")
		b.stopsMail()
		b.is("design E22 stopped at 05:00 it has", b.gets(0), onSmall)
		b.goesTo(inApril(1, 12))
		b.hears(b.r)
		b.settles()
		b.stands("PAY-R9 when April is paid", "small")
	})
}

// TestAnExtraThatIsNotThereToStop: nothing of what is sent by hand is noted.
func TestAnExtraThatIsNotThereToStop(t *testing.T) { // PAY-AC16, PAY-R5
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		b.paidFor("small")
		for _, path := range []string{b.extraPage() + "/stop", b.extraPage() + "/keep", "/plan/extras/prod_never/stop"} {
			for _, form := range []url.Values{nil, {"ask": {"first"}}} {
				if g := b.presses1(path, form); g.code != http.StatusSeeOther || g.to != thePlan {
					t.Errorf("PAY-AC16 %s with %v is answered %d, to %q", path, form, g.code, g.to)
				}
			}
		}
		b.stands("PAY-AC16 nothing was there to stop", "small")
	})
}

func TestAnExtraWhileAMonthIsNotPaid(t *testing.T) { // PAY-AC16, PAY-R12
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		b.paidFor("small")
		b.paysWith(b.standing(0).Customer, stripetest.Poor)
		b.goesTo(inApril(1, 12))
		b.hears(b.r)
		b.settles()
		g := b.opens(ada, b.extraPage())
		if g.says("Add and pay") || !g.says("Payment and invoices") && !g.says("payment") {
			t.Errorf("PAY-R12 with a month that is not paid the page of an extra says: %s", g.words)
		}
		if pressed := b.presses1(b.extraPage(), nil); pressed.says("Add and pay") || !pressed.says("Payment and invoices") && !pressed.says("payment") {
			t.Errorf("PAY-R12 pressed all the same it is answered %d, to %q: %s", pressed.code, pressed.to, pressed.words)
		}
		b.stands("PAY-R12 nothing is added", "small")
	})
}

func TestAnExtraThatIsNotSoldAnyMore(t *testing.T) { // PAY-AC16, PAY-AC4
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		b.paidFor("small")
		b.changes("mail", "active", "false")
		b.hears(b.r)
		b.settles()
		if g := b.opens(ada, b.extraPage()); g.to != thePlan {
			t.Errorf("PAY-AC4 its page is answered %d, to %q", g.code, g.to)
		}
		if g := b.presses1(b.extraPage(), nil); g.to != thePlan {
			t.Errorf("PAY-AC4 its button is answered %d, to %q", g.code, g.to)
		}
		b.stands("PAY-AC4 it is not added", "small")
	})
}
