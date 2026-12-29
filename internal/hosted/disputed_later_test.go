package hosted_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A dispute over a change beside something else: the bank decides, or a month is disputed, once the change
// has gone; two changes are disputed; a month is refused. What counts is when it happened at Stripe, and
// not when anybody looked. What is expected comes from the design's E28 and E32, PAY-D10 and the epic's
// T27. The drivers are in disputed_change_test.go.

// charge is the id of a payment that went through: 0 is the newest, 1 the one before it.
func (s *shop) charge(customer string, before int) string {
	s.t.Helper()
	rows, _ := s.stripe.Does("GET", "charges", "customer", customer, "limit", "100")["data"].([]any)
	for _, one := range rows {
		if is := one.(map[string]any); is["paid"] == true {
			if before == 0 {
				return is["id"].(string)
			}
			before--
		}
	}
	s.t.Fatal("so many payments didn't go through")
	return ""
}

// ---- what has gone stays gone ----

// meanwhile has Stripe not answer from the evening before the two weeks are over until the night after it,
// where that is wanted, and does something at Stripe meanwhile.
func (x ready) meanwhile(away bool, at time.Time, do func()) {
	x.t.Helper()
	x.leapsTo(x.r, overTheTurn.Add(-20*time.Hour))
	mended := func() {}
	if away {
		mended = x.stripe.Breaks(all, stripetest.Away)
	}
	for _, to := range []time.Time{overTheTurn.Add(-2 * time.Minute), overTheTurn.Add(20 * time.Second)} {
		if to.Before(at) {
			x.goesOnTo(x.r, to)
		}
	}
	x.at(at)
	do()
	if away {
		x.goesOnTo(x.r, overTheTurn.Add(14*time.Hour))
		mended()
	}
	x.heard(x.r)
}

// TestADisputeThatIsWonAroundTheFourteenthDay: a minute before it is over the change stays, a minute after
// it that is too late. The same where the program sees it only later, and where the former plan isn't for
// sale any more, so that Stripe still has the bigger one until the 1st.
func TestADisputeThatIsWonAroundTheFourteenthDay(t *testing.T) { // PAY-D10, PAY-R13, design E28, E32, O1
	t.Parallel()
	for _, name := range []string{"an extra", "a bigger plan"} {
		d := disputes[name]
		for _, offSale := range []bool{false, true} {
			for _, away := range []bool{false, true} {
				for _, late := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s, off sale %v, seen later %v, too late %v", name, offSale, away, late), func(t *testing.T) {
						t.Parallel()
						x := d.isDisputedOn(t, inMarch)
						charge := x.charge(x.customer, 0)
						inMarch, _ := x.paidFor(march, aprilBegins)
						if offSale {
							x.changes(d.came[0], "active", "false")
						}
						at, now := overTheTurn.Add(-time.Minute), d.to
						if late {
							at, now = overTheTurn.Add(time.Minute), d.came
						}
						x.meanwhile(away, at, func() { x.stripe.DecidesOf(charge, "won") })
						x.isMended(x.r, "O1", now, now, costOf(now))
						if got, _ := x.paidFor(march, aprilBegins); got != inMarch {
							t.Errorf("O1 of March %d is kept, want %d: what the bank gave back is ours", got, inMarch)
						}
					})
				}
			}
		}
	}
}

// aCreditPaid is how much of a change a credit on the balance paid, and the card, which is disputed, the rest.
const aCreditPaid = 500

// TestACreditPaidAPartOfADisputedChange: after the two weeks the change is gone, whatever the bank says
// later. Won, the money is ours and stays, and nothing goes back to the card or the balance. Only a dispute
// that is really lost gives the credit's part back to the balance, once, where the next month takes it. So does
// one that is won once somebody at Stripe gives back by hand all that the card paid, as without a dispute.
func TestACreditPaidAPartOfADisputedChange(t *testing.T) { // PAY-D10, PAY-R13, design E28, E32, O5, P1
	t.Parallel()
	type decision struct {
		is   string
		at   time.Time
		hand int // cents that somebody at Stripe gives back three days after the two weeks, or everything
	}
	const everything = -1
	byHand := overMidApril.Add(3 * day)
	for _, name := range []string{"an extra", "a bigger plan"} {
		d := disputes[name]
		for what, bank := range map[string]decision{
			"not decided":                 {},
			"won once the weeks are over": {"won", overMidApril.Add(3 * day), 0},
			"lost once they are over":     {"lost", overMidApril.Add(3 * day), 0},
			"lost before that":            {"lost", midApril.Add(9 * day), 0},
			"won late, all by hand":       {"won", overMidApril.Add(day), everything},
			"won late, a part by hand":    {"won", overMidApril.Add(day), 100},
			"no dispute, all by hand":     {"", time.Time{}, everything},
		} {
			for _, away := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, %s, seen later %v", name, what, away), func(t *testing.T) {
					t.Parallel()
					x := paying(t, midApril, stripetest.Good, d.came...)
					x.stripe.Does("POST", "customers/"+x.customer, "balance", fmt.Sprint(-aCreditPaid))
					card, disputed := stripetest.Disputed, bank.is != "" || bank.hand == 0
					if !disputed {
						card = stripetest.Good
					}
					x.changesWith(card, d.to...)
					if is := x.standing(0); is.Disputed != disputed || x.balance() != 0 {
						t.Fatalf("it is disputed: %v, and the balance is %d, so this tests nothing", is.Disputed, x.balance())
					}
					x.leapsTo(x.r, midApril.Add(8*day))
					mended := func() {}
					if away {
						mended = x.stripe.Breaks(all, stripetest.Away)
					}
					if bank.is != "" {
						x.leapsTo(x.r, bank.at)
						x.stripe.Decides(x.customer, bank.is)
					}
					toCard := make([]string, len(x.sums(x.customer))) // of each payment, the change is the last
					for n := range toCard {
						toCard[n] = "0"
					}
					if bank.hand != 0 {
						x.leapsTo(x.r, byHand)
						x.paysBack(x.customer, 0, max(bank.hand, 0))
						sums := x.sums(x.customer)
						toCard[len(toCard)-1] = fmt.Sprint(bank.hand)
						if bank.hand == everything {
							toCard[len(toCard)-1] = fmt.Sprint(sums[len(sums)-1])
						}
					}
					x.leapsTo(x.r, overMidApril.Add(4*day))
					mended()
					if bank.is != "" || bank.hand != 0 {
						x.heard(x.r)
					}
					back := 0 // on the balance
					if bank.is == "lost" || bank.hand == everything {
						back = aCreditPaid
					}
					for _, at := range []time.Time{overMidApril.Add(4*day + time.Hour), overMidApril.Add(6 * day), overMidApril.Add(9 * day)} {
						x.leapsTo(x.r, at)
						x.r.minute()
						on := "O5 on " + at.Format("January 2")
						x.is(on+" it has", x.gets(0), has(d.came))
						x.is(on+" Stripe has", x.itemsThere(x.subscription), strings.Join(slices.Sorted(slices.Values(d.came)), " "))
						if got := x.balance(); got != back {
							t.Errorf("%s %d is on the balance, want %d", on, got, back)
						}
						x.is(on+" of each payment there went back to the card", x.back(x.customer), strings.Join(toCard, " "))
					}
					for n, month := range []time.Time{mayBegins, juneBegins} {
						x.leapsTo(x.r, month.AddDate(0, 0, 1).Add(12*time.Hour))
						want := costOf(d.came)
						if n == 0 {
							want -= back
						}
						if got, times := x.paidFor(month, month.AddDate(0, 1, 0)); got != want || times != 1 || x.balance() != 0 {
							t.Errorf("O5 for %s the card pays %d with %d payments, and the balance is %d; want %d with 1, and 0", month.Format("January"), got, times, x.balance(), want)
						}
					}
				})
			}
		}
	}
}

// TestAllOfADisputedChangeIsPaidBackByHandInTheNextMonth: it was made on March 28 and went on April 11, and
// the bank decided for us a day too late. Whoever has lost the change has what a credit paid of it on the
// balance again, once. With no dispute the change has had its month by then: it stays, and so does the credit.
func TestAllOfADisputedChangeIsPaidBackByHandInTheNextMonth(t *testing.T) { // PAY-D10, PAY-R13, design E28, E32, P1
	t.Parallel()
	const credit = 30 // of the 90 cents that Email costs for the last days of March
	made := marchThe(28, 12, 0)
	over := made.Add(14 * day)
	for _, name := range []string{"an extra", "a bigger plan"} {
		d := disputes[name]
		for _, disputed := range []bool{true, false} {
			for _, away := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, disputed %v, seen later %v", name, disputed, away), func(t *testing.T) {
					t.Parallel()
					card, now, balance, ofApril := stripetest.Good, d.to, 0, 0
					if disputed {
						card, now, balance, ofApril = stripetest.Disputed, d.came, credit, costOf(d.to)-costOf(d.came)
					}
					x := paying(t, made, stripetest.Good, d.came...)
					x.stripe.Does("POST", "customers/"+x.customer, "balance", fmt.Sprint(-credit))
					x.changesWith(card, d.to...)
					if is := x.standing(0); is.Disputed != disputed || x.balance() != 0 {
						t.Fatalf("it is disputed: %v, and the balance is %d, so this tests nothing", is.Disputed, x.balance())
					}
					x.leapsTo(x.r, over.Add(-20*time.Hour))
					paid := x.sums(x.customer)
					if len(paid) != 3 || paid[2] != costOf(d.to) {
						t.Fatalf("%v is paid, want the first days, the change and April with it, or this tests nothing", paid)
					}
					mended := func() {}
					if away {
						mended = x.stripe.Breaks(all, stripetest.Away)
					}
					x.leapsTo(x.r, over.Add(day))
					if disputed {
						x.stripe.Decides(x.customer, "won")
					}
					x.leapsTo(x.r, over.Add(2*day))
					x.paysBack(x.customer, 1, 0)
					x.leapsTo(x.r, over.Add(3*day))
					mended()
					x.heard(x.r)
					for _, at := range []time.Time{over.Add(3*day + time.Hour), over.Add(5 * day), over.Add(8 * day)} {
						x.leapsTo(x.r, at)
						x.r.minute()
						on := "P1 on " + at.Format("January 2")
						x.is(on+" it has", x.gets(0), has(now))
						if got := x.balance(); got != balance {
							t.Errorf("%s %d is on the balance, want %d", on, got, balance)
						}
						x.is(on+" of each payment there went back to the card", x.back(x.customer), fmt.Sprint(0, " ", paid[1], " ", ofApril))
					}
					for n, month := range []time.Time{mayBegins, juneBegins} {
						x.leapsTo(x.r, month.AddDate(0, 0, 1).Add(12*time.Hour))
						want := costOf(now)
						if n == 0 {
							want -= balance
						}
						if got, times := x.paidFor(month, month.AddDate(0, 1, 0)); got != want || times != 1 || x.balance() != 0 {
							t.Errorf("P1 for %s the card pays %d with %d payments, and the balance is %d; want %d with 1, and 0", month.Format("January"), got, times, x.balance(), want)
						}
					}
				})
			}
		}
	}
}

// TestAMonthIsDisputedBesideADisputedChange: April's own payment. Once the change has gone it stays gone,
// and the month has its own two weeks for what is left. Before that it goes by the month, and with the
// month won the change has had its two weeks.
func TestAMonthIsDisputedBesideADisputedChange(t *testing.T) { // PAY-D10, PAY-R13, design E28, E32, O1, N2
	t.Parallel()
	d := disputes["a bigger plan"]
	for _, tc := range []struct{ gone, away bool }{{true, false}, {true, true}, {false, false}} {
		for _, offSale := range []bool{false, true} {
			for _, won := range []bool{false, true} {
				t.Run(fmt.Sprintf("the change has gone %v, seen later %v, off sale %v, won %v", tc.gone, tc.away, offSale, won), func(t *testing.T) {
					t.Parallel()
					x := d.isDisputedOn(t, inMarch)
					if offSale {
						x.changes(d.came[0], "active", "false")
					}
					x.leapsTo(x.r, aprilThe(2, 12, 0))
					month := x.charge(x.customer, 0)
					since, has1 := overTheTurn.Add(-time.Hour), d.to
					if tc.gone {
						since, has1 = overTheTurn.Add(6*time.Hour), d.came
					}
					x.meanwhile(tc.away, since, func() { x.stripe.Disputes(month) })
					stands := func(on string) {
						t.Helper()
						x.is("O1 "+on+" it has", x.gets(0), has(has1))
						if is := x.standing(0); !is.Disputed || !is.Failed.Equal(since) {
							t.Errorf("O1 %s it is disputed: %v, since %v, want since %v", on, is.Disputed, is.Failed, since)
						}
					}
					x.leapsTo(x.r, aprilThe(12, 12, 0))
					stands("three days later")
					if !won {
						x.leapsTo(x.r, since.Add(14*day-time.Minute))
						stands("a minute before the two weeks of the month are over")
						x.leapsTo(x.r, since.Add(14*day+time.Minute))
						x.isOver(x.r, "O1 with the two weeks of the month over", x.customer, x.subscription)
						return
					}
					x.stripe.DecidesOf(month, "won")
					x.heard(x.r)
					x.leapsTo(x.r, aprilThe(20, 12, 0))
					x.is("O1 with the month won it has", x.gets(0), has(d.came))
					if got, _ := x.paidFor(aprilBegins, mayBegins); got != costOf(d.came) {
						t.Errorf("PAY-R13 with the month won %d is kept for April, want %d", got, costOf(d.came))
					}
					x.leapsTo(x.r, inMay)
					x.isInMay("with the month won", d.came)
				})
			}
		}
	}
}

// isInMay fails unless they have these in May, paid once, and nothing is missing.
func (x ready) isInMay(what string, products []string) {
	x.t.Helper()
	x.is("PAY-D10 "+what+" in May it has", x.gets(0), has(products))
	if is := x.standing(0); is.Disputed || !is.Failed.IsZero() {
		x.t.Errorf("PAY-D10 %s in May it stands as missing since %v, disputed: %v", what, is.Failed, is.Disputed)
	}
	x.costsInMay(what, products)
}

// ---- two of them, and what is said ----

// aSaid is what is said on a day: the day on which something goes, and what does, in the notice, on the
// page and in the last email. With no day nothing is. Where "…" stands what stops with the plan is named:
// hosted_stops_test.go in the root.
type aSaid struct {
	on                    time.Time
	ends                  string // the day on which it goes, two weeks after the bank took the money
	paid, took            string // the day of the payment, and the one on which the bank took it back
	notice, onPage, email string
	letters               int // of a dispute, that Ada has by then
	has                   []string
}

// aStory is what somebody with the Small plan did and what the bank did, by the hour.
type aStory struct {
	does []aDeed
	says []aSaid
}

type aDeed struct {
	at       time.Time
	buys     []string // what they have after it
	disputed []string // by which of these came, several hours apart, and the program hears of it after all
}

const (
	backToSmall = "then you go back to the Small plan"
	pageToSmall = "zz-name 0 goes back to the Small plan"
	noneGone    = ", and nothing is deleted."
)

var stories = map[string]aStory{
	"what was bought first is disputed last": {
		does: []aDeed{{at: aprilThe(5, 12, 0), buys: []string{"small", "mail"}}, {at: aprilThe(10, 12, 0), buys: []string{"big", "mail"}},
			{at: aprilThe(12, 12, 0), disputed: []string{"big mail"}}, {at: aprilThe(20, 12, 0), disputed: []string{"small mail"}}},
		says: []aSaid{
			{aprilThe(12, 13, 0), "April 26", "April 10", "April 12", backToSmall + ".", pageToSmall + ". Nothing", pageToSmall + noneGone, 1, []string{"big", "mail"}},
			{aprilThe(20, 13, 0), "April 26", "April 10", "April 12", backToSmall + ".", pageToSmall + ". Nothing", pageToSmall + noneGone, 1, []string{"big", "mail"}},
			{aprilThe(26, 13, 0), "May 4", "April 5", "April 20", "then Email stops.", "Email stops, and the Small plan stays. Nothing", "Email stops for zz-name 0. The Small plan stays" + noneGone, 2, []string{"small", "mail"}},
			{on: mayBegins.AddDate(0, 0, 3).Add(13 * time.Hour), letters: 2, has: []string{"small"}},
		}},
	"both on one day": {
		does: []aDeed{{at: aprilThe(5, 12, 0), buys: []string{"small", "mail"}}, {at: aprilThe(10, 12, 0), buys: []string{"big", "mail"}},
			{at: aprilThe(12, 10, 0), disputed: []string{"small mail", "big mail"}}},
		says: []aSaid{
			{aprilThe(12, 17, 0), "April 26", "April 5", "April 12", backToSmall + " and Email stops.", pageToSmall + " and Email stops. Nothing", pageToSmall + " and Email stops" + noneGone, 1, []string{"big", "mail"}},
			{on: aprilThe(26, 17, 0), letters: 1, has: []string{"small"}},
		}},
	"Big and then Huge": { // with Huge there nothing goes on the day of Big
		does: []aDeed{{at: aprilThe(5, 12, 0), buys: []string{"big"}}, {at: aprilThe(10, 12, 0), buys: []string{"huge"}},
			{at: aprilThe(12, 12, 0), disputed: []string{"big"}}, {at: aprilThe(14, 12, 0), disputed: []string{"huge"}}},
		says: []aSaid{
			{aprilThe(14, 13, 0), "April 28", "April 10", "April 14", backToSmall + ".", pageToSmall + ". Nothing", pageToSmall + noneGone, 1, []string{"huge"}},
			{aprilThe(26, 13, 0), "April 28", "April 10", "April 14", backToSmall + ".", pageToSmall + ". Nothing", pageToSmall + noneGone, 1, []string{"huge"}},
			{on: aprilThe(28, 13, 0), letters: 1, has: []string{"small"}},
		}},
	"Huge and then Big": {
		does: []aDeed{{at: aprilThe(5, 12, 0), buys: []string{"big"}}, {at: aprilThe(10, 12, 0), buys: []string{"huge"}},
			{at: aprilThe(12, 12, 0), disputed: []string{"huge"}}, {at: aprilThe(14, 12, 0), disputed: []string{"big"}}},
		says: []aSaid{
			{aprilThe(14, 13, 0), "April 26", "April 10", "April 12", "then you go back to the Big plan.", "zz-name 0 goes back to the Big plan. Nothing", "zz-name 0 goes back to the Big plan" + noneGone, 1, []string{"huge"}},
			{aprilThe(26, 13, 0), "April 28", "April 5", "April 14", backToSmall + ".", pageToSmall + ". Nothing", pageToSmall + noneGone, 2, []string{"big"}},
			{on: aprilThe(28, 13, 0), letters: 2, has: []string{"small"}},
		}},
	"a change, two days after it was paid": {
		does: []aDeed{{at: aprilThe(10, 12, 0), buys: []string{"big"}}, {at: aprilThe(12, 12, 0), disputed: []string{"big"}}},
		says: []aSaid{
			{aprilThe(12, 13, 0), "April 26", "April 10", "April 12", backToSmall + ".", pageToSmall + ". Nothing", pageToSmall + noneGone, 1, []string{"big"}},
			{on: aprilThe(26, 13, 0), letters: 1, has: []string{"small"}},
		}},
	"a month, three days after it was paid": {
		does: []aDeed{{at: aprilThe(4, 12, 0), disputed: []string{"the month"}}},
		says: []aSaid{
			{aprilThe(4, 13, 0), "April 18", "April 1", "April 4", "", "zz-name 0 goes to the Start plan … Nothing", "zz-name 0 goes to the Start plan" + noneGone, 1, []string{"small"}},
			{on: aprilThe(18, 13, 0), letters: 1},
		}},
	"a month, once the change has gone": {
		does: []aDeed{{at: inMarch, buys: []string{"big"}}, {at: inMarch.Add(time.Minute), disputed: []string{"big"}},
			{at: aprilThe(9, 18, 0), disputed: []string{"the month"}}},
		says: []aSaid{
			{inMarch.Add(time.Hour), "April 9", "March 26", "March 26", backToSmall + ".", pageToSmall + ". Nothing", pageToSmall + noneGone, 1, []string{"big"}},
			{on: aprilThe(9, 13, 0), letters: 1, has: []string{"small"}},
			{aprilThe(9, 19, 0), "April 23", "April 1", "April 9", "", "zz-name 0 goes to the Start plan … Nothing", "zz-name 0 goes to the Start plan" + noneGone, 2, []string{"small"}},
		}},
}

// TestTwoDisputesSayWhatGoesFirst: the earliest day on which something goes is named, with all that goes
// on it and the plan that is there after it. Once it is over the next one is, with an email of its own. The
// day of the payment is said, also where the bank took the money days later, from when the two weeks run.
func TestTwoDisputesSayWhatGoesFirst(t *testing.T) { // PAY-D10, PAY-R13, PAY-AC26, PAY-AC41, design E32, O1, O2, O4
	t.Parallel()
	for name, story := range stories {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small", func(t *testing.T, b *buyer) {
				b.sells("huge", "Huge", 9900, "formward=plan place=4 forms=90 users=90 submissions=2000 held_days=39 emails=2000 agents=yes")
				b.hearsAll()
				customer, charges := b.standing(0).Customer, map[string]string{}
				does := story.does
				for _, said := range story.says {
					for ; len(does) > 0 && does[0].at.Before(said.on); does = does[1:] {
						deed := does[0]
						b.itIs(deed.at)
						if len(deed.buys) > 0 {
							b.changesTo(b.standing(0).Subscription, deed.buys...)
							charges[strings.Join(deed.buys, " ")] = b.charge(customer, 0)
						}
						for n, which := range deed.disputed {
							if n > 0 {
								b.goes(4 * time.Hour)
							}
							if which == "the month" {
								charges[which] = b.charge(customer, 0)
							}
							b.stripe.Disputes(charges[which])
						}
						b.hearsAll()
						b.lastsUntilDone()
					}
					b.itIs(said.on)
					b.lastsUntilDone()
					b.says(said)
				}
			})
		})
	}
}

// says fails unless the notice, the page and the last email are those.
func (b *buyer) says(want aSaid) {
	b.t.Helper()
	on := "O2 on " + want.on.Format("January 2 15:04")
	if !slices.Contains(want.has, "huge") { // which gets has no name for
		b.is(on+" it has", b.gets(0), has(want.has))
	}
	plan := b.opens(ada, thePlan)
	letters := b.lettersOf(ada, "Your payment is disputed")
	if len(letters) != want.letters {
		b.t.Errorf("%s Ada has %d emails of a dispute, want %d: %q", on, len(letters), want.letters, letters)
	}
	if want.ends == "" {
		if words := bare(plan.all()); strings.Contains(words, "is disputed") {
			b.t.Errorf("%s something is still said to be disputed: %.400s", on, words)
		}
		return
	}
	notice := "The payment of " + want.paid + " is disputed. All works until " + want.ends + "."
	if want.notice != "" {
		notice = "The payment of " + want.paid + " is disputed. All works until " + want.ends + ", " + want.notice
	}
	if words := bare(plan.all()); !strings.Contains(words, notice) {
		b.t.Errorf("%s no notice says %q: %.400s", on, notice, words)
	}
	says := "The payment of " + want.paid + " is disputed, and the bank has taken the money back until that is decided."
	b.reads(on, b.opens(ada, toFix), append(strings.Split(want.ends+" "+want.onPage+" is deleted.", " … "), says, want.took+" The payment was disputed.")...)
	if email := says + " On " + want.ends + " " + want.email; len(letters) == 0 || !strings.Contains(letters[len(letters)-1], email) {
		b.t.Errorf("%s the last email doesn't say %q: %q", on, email, letters)
	}
}

// lettersOf are the emails to somebody with this subject.
func (b *buyer) lettersOf(who, subject string) (all []string) {
	b.t.Helper()
	for _, one := range b.lettersTo(who) {
		if strings.HasPrefix(one, subject+"\n") {
			all = append(all, bare(one))
		}
	}
	return all
}

// ---- a month that was refused beside it ----

// refusedBeside is a disputed Email, with April refused on the 1st: added in March, and disputed then or
// only in April, when the month was refused already. What the bank takes once March is over ends nothing of
// April, as in turn_grid_test.go, so that of the second one nothing goes and nothing is said.
var refusedBeside = map[string]time.Time{"disputed before it": inMarch, "disputed after it": aprilThe(3, 12, 0)}

// TestARefusedMonthIsSaidBeforeADisputedChange, in the notice, on the page and in an email of its own, by
// its own two weeks and with a way to pay it. Of the dispute there is something said once it is paid.
func TestARefusedMonthIsSaidBeforeADisputedChange(t *testing.T) { // PAY-D10, PAY-AC26, PAY-R12, PAY-AC41, design E11, E32, O3
	t.Parallel()
	for name, since := range refusedBeside {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small", func(t *testing.T, b *buyer) {
				customer := b.standing(0).Customer
				b.itIs(inMarch)
				b.changesTo(b.standing(0).Subscription, "small", "mail")
				mail := b.charge(customer, 0)
				if since.Equal(inMarch) {
					b.stripe.Disputes(mail)
				}
				b.paysWith(customer, stripetest.Refused)
				b.hearsAll()
				b.itIs(theAprilTry)
				b.lastsUntilDone()
				if since.After(theAprilTry) {
					b.itIs(since)
					b.stripe.Disputes(mail)
					b.hearsAll()
					b.lastsUntilDone()
				}
				b.itIs(aprilThe(3, 13, 0))
				all := b.opens(ada, thePlan).all()
				for _, words := range []string{"The payment of April 1 did not go through. Fix it before April 15.", "Fix payment"} {
					if !strings.Contains(all, words) {
						t.Errorf("O3 no notice says %q: %.400s", words, all)
					}
				}
				g := b.opens(ada, toFix)
				b.reads("O3", g, "Fix your payment", "The bank said no to Visa ending in 0341 on April 1.", "$18.00", "April 1 The payment failed. Everything still works.",
					"April 8 We try again.", "April 15 zz-name 0 goes to the Start plan", "Nothing is deleted.", "not: disputed")
				b.is("O3 the page has the buttons", strings.Join(pressedOn(g), ", "), "Pay with another card, Try this card again")
				refused := b.lettersOf(ada, "Your payment did not go through")
				if len(refused) != 1 || !strings.Contains(refused[0], "On April 15 zz-name 0 goes to the Start plan, and nothing is deleted.") {
					t.Errorf("O3 of April's payment Ada is told %q, want once, with April 15", refused)
				}

				b.itIs(aprilThe(5, 12, 0))
				b.paysWith(customer, stripetest.Good)
				b.hearsAll()
				b.lastsUntilDone()
				if !since.Equal(inMarch) {
					b.reads("O3 with April paid", b.opens(ada, thePlan), "not: is disputed", "not: did not go through")
					if told := b.lettersOf(ada, "Your payment is disputed"); len(told) != 0 {
						t.Errorf("O3 of a dispute that takes nothing Ada is told %q", told)
					}
					return
				}
				ends := since.Add(14 * day).Format("January 2")
				if all := bare(b.opens(ada, thePlan).all()); !strings.Contains(all, "The payment of March 26 is disputed. All works until "+ends+", then Email stops.") || strings.Contains(all, "did not go through") {
					t.Errorf("O3 with April paid no notice says that Email stops on %s: %.400s", ends, all)
				}
				b.reads("O3 with April paid", b.opens(ada, toFix), "Your payment is disputed", ends+" Email stops, and the Small plan stays. Nothing is deleted.", "not: Fix your payment")
				told := b.lettersOf(ada, "Your payment is disputed")
				if len(told) != 1 || !strings.Contains(told[0], "On "+ends+" Email stops for zz-name 0. The Small plan stays, and nothing is deleted.") {
					t.Errorf("O3 of the dispute Ada is told %q, want once, with %s", told, ends)
				}
			})
		})
	}
}

// TestARefusedMonthHasItsOwnTwoWeeksBesideADisputedChange: it is over on April 15, however early or late
// the dispute was, unless it is paid. Then the change alone goes on its own day, once.
func TestARefusedMonthHasItsOwnTwoWeeksBesideADisputedChange(t *testing.T) { // PAY-D10, PAY-R12, PAY-R13, PAY-AC27, design E11, E28, E32, O3
	t.Parallel()
	for name, since := range refusedBeside {
		for _, paid := range []time.Time{{}, aprilThe(5, 12, 0), aprilThe(12, 12, 0)} {
			t.Run(fmt.Sprintf("%s, paid %v on %s", name, !paid.IsZero(), paid.Format("January 2")), func(t *testing.T) {
				t.Parallel()
				x := paying(t, inMarch, stripetest.Good, "small")
				x.changesTo(x.subscription, "small", "mail")
				mail, came, all, goes := x.charge(x.customer, 0), []string{"small"}, []string{"small", "mail"}, since.Add(14*day)
				if !since.Equal(inMarch) {
					came = all
				}
				if since.Equal(inMarch) {
					x.stripe.Disputes(mail)
				}
				x.paysWith(x.customer, stripetest.Refused)
				x.heard(x.r)
				x.leapsTo(x.r, aprilThe(2, 12, 0))
				failed := x.standing(0).Failed
				if first := aprilThe(1, 10, 0); failed.Before(first) || failed.After(first.Add(3*time.Hour)) {
					t.Errorf("O3 a payment is missing since %v, want since April 1", failed)
				}
				if !since.Equal(inMarch) {
					x.leapsTo(x.r, since)
					x.stripe.Disputes(mail)
					x.heard(x.r)
				}
				for _, at := range []time.Time{aprilThe(4, 12, 0), aprilThe(8, 13, 0), aprilThe(11, 12, 0), aprilThe(15, 9, 0)} {
					if !paid.IsZero() && at.After(paid) {
						break
					}
					x.leapsTo(x.r, at)
					had, on := all, at.Format("January 2")
					if !at.Before(goes) {
						had = came
					}
					x.is("O3 on "+on+" it has", x.gets(0), has(had))
					if is := x.standing(0); is.Disputed || !is.Failed.Equal(failed) || is.Failed.IsZero() {
						t.Errorf("O3 on %s it is disputed: %v, missing since %v, want refused since April 1", on, is.Disputed, is.Failed)
					}
				}
				if paid.IsZero() {
					x.leapsTo(x.r, aprilThe(15, 14, 0))
					x.isOver(x.r, "O3 with the two weeks of the month over", x.customer, x.subscription)
					return
				}
				x.at(paid)
				x.paysWith(x.customer, stripetest.Good)
				x.heard(x.r)
				if paid.Before(goes) {
					x.leapsTo(x.r, goes.Add(-time.Minute))
					x.is("O3 paid, a minute before the two weeks of the dispute are over it has", x.gets(0), has(all))
				}
				x.leapsTo(x.r, aprilThe(20, 12, 0))
				x.is("O3 paid, with the two weeks of the dispute over it has", x.gets(0), has(came))
				if got, _ := x.paidFor(aprilBegins, mayBegins); got != costOf(came) {
					t.Errorf("PAY-R13 %d is kept for April, want %d", got, costOf(came))
				}
				x.leapsTo(x.r, inMay)
				x.isInMay("with April paid", came)
			})
		}
	}
}
