package hosted_test

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// To whom somebody at Stripe gave a subscription decides what comes of it, and of the organization that had
// it (T31, S1 and S3), and each month that was charged too much is told of by itself (S2). What is expected
// comes from PAY-R14, PAY-R16, PAY-AC3, PAY-AC32 and PAY-AC37, the design's E6, E18, E22 and E23, and what
// was found of T31. The driver is in moved_away_test.go and turn_test.go.

// givesIt gives a subscription to another organization at Stripe.
func (s *shop) givesIt(subscription, organization string) {
	s.t.Helper()
	if got := s.stripe.Does("POST", "subscriptions/"+subscription, "metadata[organization]", organization); got["error"] != nil {
		s.t.Fatalf("Stripe refuses to give it to another one: %v", got["error"])
	}
}

// TestToWhomASecondSubscriptionWasMoved: it is noted to be ended for an organization that lives, and is
// moved before that is done. A living one has it. For one that is deleted, or is being deleted, it is ended
// within a night, and what was taken since the deletion goes back. Of one that nobody here knows nothing is
// ended. Whoever runs the service is told once, and the first subscription stays.
func TestToWhomASecondSubscriptionWasMoved(t *testing.T) { // PAY-R14, PAY-R16, PAY-AC3, PAY-AC32, PAY-AC37, design E6, E18, E23, T31 S1
	t.Parallel()
	const nobody = "zz-nobody-here"
	for to, tc := range map[string]struct {
		before      func(x ready) // to organization 1, before the second one is bought
		id          string        // where it isn't organization 1
		is, money   string
		told        int
		emailNames  string // "" is the subscription
		livesWithIt bool
	}{
		"a living one": {is: "active", money: "1 taken, 0 back", livesWithIt: true},
		"a deleted one": {before: func(x ready) {
			x.must(x.r.deletes(1))
			x.r.settled()
			x.isLeaving(1, false)
		}, is: "canceled", money: "1 taken, 1 back", told: 1},
		"one that is being deleted": {before: func(x ready) {
			_, own := x.buys(1, "small")
			x.cancelsIt(own)
			x.heard(x.r)
			x.at(x.now().Add(time.Minute))                   // so that its month was paid before the deletion
			waits := x.stripe.Breaks(noEnd, stripetest.Away) // the end of its own, so it is there still
			x.must(x.r.deletes(1))
			x.r.settled()
			x.isLeaving(1, true)
			waits() // and below the same is away again, before anything is asked
		}, is: "canceled", money: "1 taken, 1 back", told: 1},
		"one that nobody here knows": {id: nobody, is: "active", money: "1 taken, 0 back", told: 1, emailNames: nobody},
	} {
		for _, news := range []bool{true, false} { // or the night finds it
			t.Run(fmt.Sprintf("%s, by news %v", to, news), func(t *testing.T) {
				t.Parallel()
				x := twoOf(t, stripetest.Good, "small")
				first := x.subscription
				if tc.before != nil {
					tc.before(x)
					x.at(x.now().Add(time.Minute))
				}
				mended := x.stripe.Breaks(noEnd, stripetest.Away)
				x.customer, x.subscription = x.buys(0, "big")
				x.heard(x.r)
				x.isNoted("")
				of := tc.id
				if of == "" {
					of = x.ids[1]
				}
				x.givesIt(x.subscription, of)
				if news {
					x.heard(x.r)
				} else {
					x.unheard()
				}
				mended()
				x.r.catchesUp()
				for _, when := range []string{"within a night", "nights later", "after another start"} {
					x.sleeps(x.r)
					x.r.minute()
					x.is("T31 S1 "+when+" it is", x.status(x.subscription), tc.is)
					x.is("T31 S1 "+when+" of what was paid for it there are", x.money(x.customer), tc.money)
					x.is("T31 S1 "+when+" the first one is", x.status(first), "active")
					x.is("T31 S1 "+when+" the first organization has", x.gets(0), onSmall)
					if tc.livesWithIt {
						x.is("T31 S1 "+when+" the other one has", x.gets(1), onBig)
					}
					if when == "within a night" {
						continue // the email may take one more
					}
					said, names := x.hasWritten("T31 S1 "+when, tc.told), tc.emailNames
					if names == "" {
						names = x.subscription
					}
					if tc.told > 0 && !strings.Contains(said, names) {
						t.Errorf("T31 S1 %s the email doesn't name %s:\n%s", when, names, said)
					}
					if tc.id == "" { // of one that nobody knows nothing says what becomes of the note
						x.isNoted(when)
					}
					x.r.stops()
					x.r = x.opens()
				}
			})
		}
	}
}

// isLeaving fails unless organization n is being deleted, or is gone.
func (x ready) isLeaving(n int, leaving bool) {
	x.t.Helper()
	var rows int
	if err := x.r.base.DB().QueryRow("SELECT count(*) FROM organizations WHERE id = ? AND leaving_at IS NOT NULL", x.ids[n]).Scan(&rows); err != nil || rows > 0 != leaving {
		x.t.Fatalf("that it is being deleted is %v (%v), want %v, or this tests nothing", rows > 0, err, leaving)
	}
}

// TestAnOrganizationWhoseSubscriptionWasMovedHasTheFirstPlan: a living one has it now. The next look finds
// none of its own. Nothing is ended or given back, and whoever runs the service is told once.
func TestAnOrganizationWhoseSubscriptionWasMovedHasTheFirstPlan(t *testing.T) { // PAY-R14, PAY-R16, PAY-AC3, PAY-AC30, design E23, T31 S3
	t.Parallel()
	for _, news := range []bool{true, false} { // or the night finds it
		t.Run(fmt.Sprintf("by news %v", news), func(t *testing.T) {
			t.Parallel()
			x := twoOf(t, stripetest.Good, "small", "mail")
			x.givesIt(x.subscription, x.ids[1])
			if news {
				x.heard(x.r)
			} else {
				x.unheard()
			}
			for _, when := range []string{"within a night", "nights later", "after another start"} {
				x.sleeps(x.r)
				x.r.minute()
				x.isWithoutIt("T31 S3 " + when)
				if when == "within a night" {
					continue
				}
				said := x.hasWritten("T31 S3 "+when, 1)
				if !strings.Contains(said, x.ids[0]) {
					t.Errorf("T31 S3 %s the email doesn't name the organization that had it:\n%s", when, said)
				}
				if saysItEnded.MatchString(said) || saysItWentBack.MatchString(said) && !saysNoneDid.MatchString(said) {
					t.Errorf("T31 S3 %s it goes on, and whoever runs the service reads that it ended or that money went back:\n%s", when, said)
				}
				x.r.stops()
				x.r = x.opens()
			}
		})
	}
}

// isWithoutIt fails unless organization 0 has the first plan, and organization 1 what goes on at Stripe.
func (x ready) isWithoutIt(what string) {
	x.t.Helper()
	x.is(what+" the one that had it has", x.gets(0), onStart)
	x.is(what+" the other one has", x.gets(1), hadAll)
	x.is(what+" at Stripe it is", x.status(x.subscription), "active")
	x.is(what+" the money is", x.money(x.customer), "1 taken, 0 back")
}

// TestAMoveThatStripeCanNotTellOfTakesNothing: the plan stays while the subscription can't be read, and
// goes in the night after Stripe says whose it is.
func TestAMoveThatStripeCanNotTellOfTakesNothing(t *testing.T) { // PAY-R14, PAY-R16, PAY-AC30, design E22, T31 S3
	t.Parallel()
	for name, tc := range map[string]struct {
		asked string
		how   stripetest.Trouble
	}{
		"Stripe is away":                 {all, stripetest.Away},
		"it can't be read for now":       {"GET /v1/subscriptions/*", stripetest.Away},
		"Stripe refuses to have it read": {"GET /v1/subscriptions/*", stripetest.Refuses},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := twoOf(t, stripetest.Good, "small", "mail")
			had := x.standing(0)
			x.givesIt(x.subscription, x.ids[1])
			mended := x.stripe.Breaks(tc.asked, tc.how)
			x.hears(x.r)
			x.r.catchesUp()
			for range 3 {
				x.sleeps(x.r)
				x.r.minute()
				x.is("T31 S3 while it can't be read it has", x.gets(0), hadAll)
			}
			if is := x.standing(0); is.Subscription != had.Subscription || is.State != had.State {
				t.Errorf("T31 S3 nobody could say how it stands, and noted is %+v, want %+v", is, had)
			}
			mended()
			for range 2 {
				x.sleeps(x.r)
				x.r.minute()
			}
			x.isWithoutIt("T31 S3 once it can be read")
		})
	}
}

var (
	saysThePlanEnded = regexp.MustCompile(`(?i)plan (was|is|has) ended`)
	saysTooMuch      = regexp.MustCompile(`(?i)charged[^.]*too (much|high)|too (much|high)[^.]*charged`)
)

// TestEachMonthThatWasChargedTooMuchIsToldOf where Stripe refuses to give the rest back, to the card, or to
// the balance where a credit had paid it: April and May were charged for Big instead of Small. Whoever runs
// the service has both to do by hand. The plan goes on, and nobody reads that it has ended.
func TestEachMonthThatWasChargedTooMuchIsToldOf(t *testing.T) { // PAY-R16, PAY-AC3, PAY-AC29, design E28, T31 S2
	t.Parallel()
	for name, tc := range map[string]struct {
		credit  int
		refuses string
		card    int // what it pays for each of the two
		words   *regexp.Regexp
	}{
		"to the card":    {0, backTo, 3300, saysItWentBack},
		"to the balance": {6600, "POST /v1/customers/*/balance_transactions", 0, regexp.MustCompile("(?i)balance|credit")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := paying(t, march.Add(day), stripetest.Good, "small")
			x.changesTo(x.subscription, "big")
			x.heard(x.r)
			if tc.credit > 0 {
				x.hasABalance(tc.credit)
			}
			x.at(lateInMarch)
			x.paysBack(x.customer, 0, 0)
			x.stripe.Breaks("POST /v1/subscriptions/*", stripetest.Away) // so Big stays there
			x.stripe.Breaks(tc.refuses, stripetest.Refuses)
			x.heard(x.r)
			for n, month := range []struct {
				name     string
				from, at time.Time
			}{{"April", aprilBegins, aprilThe(10, 12, 0)}, {"May", mayBegins, mayBegins.AddDate(0, 0, 9)}} {
				x.leapsTo(x.r, month.from.Add(12*time.Hour))
				x.r.minute()
				x.leapsTo(x.r, month.at)
				x.sleeps(x.r)
				got, _ := x.paidFor(month.from, month.from.AddDate(0, 1, 0))
				if left := tc.credit * (1 - n) / 2; got != tc.card || x.balance() != left {
					t.Fatalf("for %s the card paid %d, and %d are on the balance, want %d and %d with nothing given back, or this tests nothing", month.name, got, x.balance(), tc.card, left)
				}
				x.r.stops()
				x.r = x.opens()
				x.sleeps(x.r)
				var all []string
				for _, one := range x.written() {
					if saysByHand.MatchString(one) {
						all = append(all, one)
					}
				}
				if len(all) != n+1 {
					t.Errorf("T31 S2 in %s whoever runs the service has %d emails about what is to be done by hand, want %d:\n%s", month.name, len(all), n+1, strings.Join(x.written(), "\n---\n"))
				}
				x.namesOnce("T31 S2 in "+month.name, all, x.invoicesOf(month.from, 1)...)
				for _, one := range all[:min(n, len(all))] {
					if strings.Contains(one, x.invoicesOf(month.from, 1)[0]) {
						t.Errorf("T31 S2 the email of the month before names the invoice of %s:\n%s", month.name, one)
					}
				}
				for _, one := range all {
					if saysThePlanEnded.MatchString(one) || !saysTooMuch.MatchString(one) || !tc.words.MatchString(one) {
						t.Errorf("T31 S2 the plan goes on and %s was charged too much, which couldn't be given back %s. It reads:\n%s", month.name, name, one)
					}
				}
			}
			x.is("T31 S2 it is", x.status(x.subscription), "active")
		})
	}
}

// ---- the mail server is away ----

// toldLater are things that whoever runs the service is told of, each once and by so many emails. plays goes
// on until each has happened and was looked at, with the mail as it is after meanwhile.
var toldLater = map[string]struct {
	emails int
	plays  func(t *testing.T, meanwhile func(x ready)) ready
	holds  func(x ready, what string) // what is so by then, whether or not an email went out
	// the invoices that the emails are about, which may then be fewer. Without any they are the same emails
	about func(x ready) []string
	// differs is what the nightly look at what was paid says beside them
	differs []string
}{
	"its subscription was moved to a living one": {1, func(t *testing.T, meanwhile func(x ready)) ready { // S3
		x := twoOf(t, stripetest.Good, "small", "mail")
		x.givesIt(x.subscription, x.ids[1])
		meanwhile(x)
		x.heard(x.r)
		x.sleeps(x.r) // the news is the other one's, so this one is looked at in the night
		x.r.minute()
		return x
	}, func(x ready, what string) { x.isWithoutIt(what) }, nil, nil},
	"a second one was moved to a deleted one": {1, func(t *testing.T, meanwhile func(x ready)) ready { // S1
		x := twoOf(t, stripetest.Good, "small")
		x.must(x.r.deletes(1))
		x.r.settled()
		x.at(x.now().Add(time.Minute))
		mended := x.stripe.Breaks(noEnd, stripetest.Away)
		x.customer, x.subscription = x.buys(0, "big")
		x.heard(x.r)
		x.isNoted("")
		x.givesIt(x.subscription, x.ids[1])
		meanwhile(x)
		x.unheard()
		mended()
		x.sleeps(x.r)
		x.r.minute()
		return x
	}, func(x ready, what string) {
		x.is(what+" it is", x.status(x.subscription), "canceled")
		x.is(what+" of what was paid for it there are", x.money(x.customer), "1 taken, 1 back")
		x.is(what+" the first organization has", x.gets(0), onSmall)
	}, nil, nil},
	// A third one says in the night of April 1 that Stripe goes on with Big, which nobody pays for any more: hours
	// before the first of the two months is charged, while it can still be put right by hand (LCH-R15, design E19).
	"two months were charged too much, and it can't be given back": {3, func(t *testing.T, meanwhile func(x ready)) ready { // S2
		x := paying(t, march.Add(day), stripetest.Good, "small")
		x.changesTo(x.subscription, "big")
		x.heard(x.r)
		x.at(lateInMarch)
		x.paysBack(x.customer, 0, 0)
		x.stripe.Breaks("POST /v1/subscriptions/*", stripetest.Away)
		x.stripe.Breaks(backTo, stripetest.Refuses)
		x.heard(x.r)
		meanwhile(x)
		for _, month := range []time.Time{aprilBegins, mayBegins} {
			x.leapsTo(x.r, month.Add(12*time.Hour))
			x.r.minute()
		}
		return x
	}, func(x ready, what string) {
		x.is(what+" it is", x.status(x.subscription), "active")
		x.is(what+" the organization has", x.gets(0), onSmall)
	}, func(x ready) []string { return append(x.invoicesOf(aprilBegins, 1), x.invoicesOf(mayBegins, 1)...) },
		[]string{"paid Small, has Small, Stripe goes on with Big"}},
}

var marchBegins = time.Date(2027, time.March, 1, 0, 0, 0, 0, time.UTC)

// invoicesOf are the ids of the invoices that were made for this customer in the month that begins then, and
// it fails unless there are so many.
func (x ready) invoicesOf(from time.Time, want int) (ids []string) {
	x.t.Helper()
	rows, _ := x.stripe.Does("GET", "invoices", "customer", x.customer, "limit", "100")["data"].([]any)
	for _, one := range rows {
		i := one.(map[string]any)
		if at := time.Unix(int64(i["created"].(float64)), 0); !at.Before(from) && at.Before(from.AddDate(0, 1, 0)) {
			ids = append(ids, i["id"].(string))
		}
	}
	if len(ids) != want {
		x.t.Fatalf("in the month from %s there are the invoices %v, want %d, or this tests nothing", from.Format("January 2"), ids, want)
	}
	return ids
}

// namesOnce fails unless each of these invoices is named by one of the emails, and by no other one.
func (x ready) namesOnce(what string, emails []string, invoices ...string) {
	x.t.Helper()
	for _, id := range invoices {
		n := 0
		for _, one := range emails {
			if strings.Contains(one, id) {
				n++
			}
		}
		if n != 1 {
			x.t.Errorf("%s %d emails name the invoice %s, want 1:\n%s", what, n, id, strings.Join(emails, "\n---\n"))
		}
	}
}

// words are the emails to whoever runs the service, without what is another one's in each service.
func (x ready) words() []string {
	x.t.Helper()
	all := x.written()
	for n := range all {
		for i, id := range x.ids {
			all[n] = strings.ReplaceAll(all[n], id, fmt.Sprint("organization ", i))
		}
	}
	return all
}

// TestWhatTheMailServerDidNotTakeIsToldOfLater, once and in the same words, also by a program that was
// started since. What is done does not wait for the email. Two refusals that wait at the same time may go in
// one email, which names the invoice of each.
func TestWhatTheMailServerDidNotTakeIsToldOfLater(t *testing.T) { // PAY-R16, PAY-AC3, PAY-AC30, PAY-AC32, design E6, E23, E28, T31 S1, S2, S3
	t.Parallel()
	for name, one := range toldLater {
		for _, startedAgain := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, started again %v", name, startedAgain), func(t *testing.T) {
				t.Parallel()
				at := one.plays(t, func(ready) {})
				at.sleeps(at.r)
				at.r.minute()
				at.hasWritten("T31 with the mail server there", one.emails)
				at.isNamed("LCH-R15 with the mail server there", 0, one.differs...)
				want := at.words()

				x := one.plays(t, func(x ready) {
					x.answers(func(string) error { return errors.New("the mail server is away") })
				})
				one.holds(x, "T31 with the mail server away")
				for range 2 {
					x.sleeps(x.r)
					x.r.minute()
					if startedAgain {
						x.r.stops()
						x.r = x.opens()
					}
				}
				one.holds(x, "T31 two nights later")
				x.hasWritten("T31 with the mail server away", 0)
				x.answers(nil)
				for _, when := range []string{"in the night after the mail server is back", "a night later", "after another start"} {
					x.sleeps(x.r)
					x.r.minute()
					if one.about != nil {
						x.namesOnce("T31 "+when, x.written(), one.about(x)...)
						for _, email := range x.written() {
							if strings.HasPrefix(email, theyDiffer) { // counted below
								continue
							}
							if saysThePlanEnded.MatchString(email) || !saysTooMuch.MatchString(email) {
								t.Errorf("T31 %s it isn't said that a month was charged too much, or that the plan ended, which goes on:\n%s", when, email)
							}
						}
					} else if got := x.words(); !slices.Equal(got, want) {
						t.Errorf("T31 %s whoever runs the service has %d emails, want %d as with the mail server there:\n%s\nwant\n%s", when, len(got), len(want), strings.Join(got, "\n---\n"), strings.Join(want, "\n---\n"))
					}
					x.isNamed("LCH-R15 "+when, 0, one.differs...)
					x.r.stops()
					x.r = x.opens()
				}
				one.holds(x, "T31 in the end")
			})
		}
	}
}

// ---- which invoice it is about ----

// TestWhatIsToBeDoneByHandNamesItsInvoices: whoever has to give money back, or to close a bill, needs to know
// of which. All that is refused of one plan at the same time is in one email.
func TestWhatIsToBeDoneByHandNamesItsInvoices(t *testing.T) { // PAY-R16, PAY-AC3, PAY-AC29, PAY-AC32, PAY-AC37, design E6, E18, E28, T31 S2
	t.Parallel()
	for name, one := range map[string]func(t *testing.T) (x ready, invoices []string){
		"a plan has ended, and two payments since can't be given back": func(t *testing.T) (ready, []string) {
			x := twoOf(t, stripetest.Disputed, "small")
			x.paysWith(x.customer, stripetest.Good)
			first := x.invoicesOf(marchBegins, 1)[0]
			x.changesTo(x.subscription, "small", "mail")
			x.heard(x.r)
			x.leapsTo(x.r, march.Add(14*day-2*time.Hour))
			x.stripe.Breaks(backTo, stripetest.Refuses)
			x.at(march.Add(14*day + time.Minute))
			x.r.minute()
			x.is("the plan has ended, and at Stripe it is", x.status(x.subscription), "canceled")
			ids := append(x.invoicesOf(marchBegins, 2), x.invoicesOf(aprilBegins, 1)...)
			return x, slices.DeleteFunc(ids, func(id string) bool { return id == first })
		},
		"a plan has ended, and its bill can't be closed": func(t *testing.T) (ready, []string) {
			x := unpaid(t)
			x.goesOnTo(x.r, twoWeeks.Add(-time.Minute))
			x.stripe.Breaks(toClose, stripetest.Refuses)
			x.at(twoWeeks.Add(time.Minute))
			x.r.minute()
			return x, x.invoicesOf(firstTry.Add(-11*time.Hour), 1)
		},
		"a second one was paid twice": func(t *testing.T) (ready, []string) {
			x := twoOf(t, stripetest.Good, "small")
			x.stripe.Breaks(backTo, stripetest.Refuses)
			x.customer, x.subscription = x.buys(0, "big")
			x.heard(x.r)
			return x, x.invoicesOf(marchBegins, 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x, invoices := one(t)
			for range 2 {
				x.sleeps(x.r)
				x.r.minute()
				x.r.stops()
				x.r = x.opens()
			}
			said := x.hasWritten("T31 S2", 1)
			if !saysByHand.MatchString(said) {
				t.Fatalf("this is no email about what is to be done by hand, so this tests nothing:\n%s", said)
			}
			x.namesOnce("T31 S2", []string{said}, invoices...)
		})
	}
}
