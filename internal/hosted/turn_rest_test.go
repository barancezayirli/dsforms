package hosted_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What a credit paid of a month that was too dear (T27 of phase 3). The card gets back what it paid,
// and never more, so there can be a rest. It goes onto the customer's balance at Stripe, marked with
// the invoice, and Stripe takes it off the next months by itself (decided on 2026-12-25 and tried at
// the real one). One reckoning holds for all of it: what somebody has paid in all, by card and by
// credit, is what the months should have cost. What is expected comes from that, from
// planning/specs/payments.md (PAY-R12, PAY-R13, PAY-AC29, PAY-AC32), and the design's E28 and E32.
// The driver is in turn_grid_test.go, turn_ends_test.go and, for the pages, changer_test.go.

// puts are the sums that were put on the balance by hand or by us, as cents that the customer has.
// Ours are marked. What an invoice takes off it isn't among them.
func (x ready) puts(ours bool) (all []int) {
	x.t.Helper()
	form := []string{"limit", "100"}
	for {
		page := x.stripe.Does("GET", "customers/"+x.customer+"/balance_transactions", form...)
		rows, _ := page["data"].([]any)
		for _, one := range rows {
			o := one.(map[string]any)
			_, marked := o["metadata"].(map[string]any)["formward"]
			if o["type"] == "adjustment" && marked == ours {
				all = append(all, -int(o["amount"].(float64)))
			}
			form = []string{"limit", "100", "starting_after", o["id"].(string)}
		}
		if page["has_more"] != true {
			return all
		}
	}
}

func (x ready) rests() []int { x.t.Helper(); return x.puts(true) }

func (x ready) balance() (cents int) {
	x.t.Helper()
	is, _ := x.stripe.Does("GET", "customers/"+x.customer)["balance"].(float64)
	return -int(is)
}

// byHand is what somebody else than us put on the balance.
func (x ready) byHand() (cents int) {
	x.t.Helper()
	for _, one := range x.puts(false) {
		cents += one
	}
	return cents
}

// byLines is what the months' own invoices took off with lines that weren't theirs. left is how much of
// it nobody gave by hand: a change that was half put back when the month turned leaves it at Stripe.
func (x ready) byLines() (cents, left int) {
	x.t.Helper()
	rows, _ := x.stripe.Does("GET", "invoices", "customer", x.customer, "limit", "100")["data"].([]any)
	for _, one := range rows {
		i := one.(map[string]any)
		if i["billing_reason"] != "subscription_cycle" {
			continue
		}
		lines, _ := i["lines"].(map[string]any)["data"].([]any)
		for _, line := range lines {
			one := line.(map[string]any)
			if one["parent"].(map[string]any)["type"] != "invoice_item_details" {
				continue
			}
			cents -= int(one["amount"].(float64))
			if one["description"] != aCredit {
				left -= int(one["amount"].(float64))
			}
		}
	}
	return cents, left
}

// inAll is what is paid from April on: what is kept of the card, and what was used of the credits
// that they had from somebody else than us.
func (x ready) inAll() (cents int) {
	x.t.Helper()
	cents, _ = x.paidFor(aprilBegins, x.now().Add(time.Second))
	lines, _ := x.byLines()
	return cents + x.byHand() + lines - x.balance()
}

func (x ready) reckoned() string {
	x.t.Helper()
	card, times := x.paidFor(aprilBegins, x.now().Add(time.Second))
	lines, left := x.byLines()
	return fmt.Sprintf("by card %d with %d payments, by lines %d (%d of a change), by hand on the balance %d, by us %v, of which %d are left", card, times, lines, left, x.byHand(), x.rests(), x.balance())
}

// monthsAre fails unless the card is left with these sums for April and the months after it, with one
// payment each, and by each of them all that was paid is what so many months cost.
func (x ready) monthsAre(r *running, what string, cost int, cards ...int) {
	x.t.Helper()
	x.monthsAreWith(0, r, what, cost, cards...)
}

// monthsAreWith is monthsAre where they had bought so many things in April beside the month.
func (x ready) monthsAreWith(bought int, r *running, what string, cost int, cards ...int) {
	x.t.Helper()
	for n, want := range cards {
		from := aprilBegins.AddDate(0, n, 0)
		if at := from.AddDate(0, 0, 9).Add(12 * time.Hour); at.After(x.now()) {
			x.leapsTo(r, at)
		}
		if got, times := x.paidFor(from, from.AddDate(0, 1, 0)); got != want || times > 1+bought {
			x.t.Errorf("%s for %s the card is left with %d in %d payments, want %d in %d at most", what, from.Month(), got, times, want, 1+bought)
		}
		bought = 0
		if !x.now().Before(from.AddDate(0, 1, 0)) {
			continue // the next month is in it already
		}
		if got := x.inAll(); got != (n+1)*cost {
			x.t.Errorf("%s by %s %d is paid in all, want %d: %s", what, from.Month(), got, (n+1)*cost, x.reckoned())
		}
	}
}

// restIs fails unless this went onto the balance by us, in one piece, and is marked with the invoice
// of April. With 0 nothing did.
func (x ready) restIs(what string, cents int) {
	x.t.Helper()
	var want []int
	if cents > 0 {
		want = []int{cents}
	}
	if got := x.rests(); !slices.Equal(got, want) {
		x.t.Errorf("%s these went onto the balance: %v, want %v", what, got, want)
		return
	}
	rows, _ := x.stripe.Does("GET", "customers/"+x.customer+"/balance_transactions", "limit", "100")["data"].([]any)
	for _, one := range rows {
		marks := one.(map[string]any)["metadata"].(map[string]any)
		if marks["formward"] == nil {
			continue
		}
		invoice, _ := marks["invoice"].(string)
		if of := x.stripe.Does("GET", "invoices/"+invoice); marks["formward"] != "beyond" || of["billing_reason"] != "subscription_cycle" || of["total"] == nil {
			x.t.Errorf("%s it is marked %v, want beyond, with the invoice of April", what, marks)
		}
	}
}

// aRest is a credit in a Big April that should have been Small, what of it goes onto the balance, and
// what the card is left with from April on.
type aRest struct {
	credit, rest int
	cards        []int
}

var someRests = []aRest{
	{500, 0, []int{600, 1100}},           // the card had paid 28.00
	{1100, 0, []int{0, 1100}},            // just what was too much
	{1400, 300, []int{0, 800, 1100}},     // 19.00
	{2900, 1800, []int{0, 0, 400, 1100}}, // 4.00, and the rest comes off two months
	{3300, 2200, []int{0, 0, 0, 1100}},   // nothing at all
}

// TestWhatACreditPaidBeyondComesOffTheNextMonths, a rest that is more than the next month too.
func TestWhatACreditPaidBeyondComesOffTheNextMonths(t *testing.T) { // PAY-R13, PAY-AC29, design E28, T27 I1
	t.Parallel()
	for name, gives := range credited {
		for _, one := range someRests {
			t.Run(fmt.Sprintf("%d by %s", one.credit, name), func(t *testing.T) {
				t.Parallel()
				x := changedBack(one.credit, gives)(t)
				x.r.minute()
				x.r.minute()
				x.restIs("PAY-R13 two minutes after it was seen", one.rest)
				x.monthsAre(x.r, "PAY-R13", 1100, one.cards...)
				x.restIs("PAY-R13 in the end", one.rest)
				x.is("PAY-R13 it has", x.gets(0), onSmall)
				x.is("PAY-R13 at Stripe it is", x.status(x.subscription), "active")
				x.hasWritten("PAY-R13 with nothing to do by hand", 0)
			})
		}
	}
}

// TestStoppedWhereTheRestGoesOntoTheBalance, at each request that it takes, before it arrives and once
// it has: the card gets its money back once, and the rest is on the balance once.
func TestStoppedWhereTheRestGoesOntoTheBalance(t *testing.T) { // PAY-AC29, PAY-AC32, PAY-R13, T27 I1
	t.Parallel()
	for _, one := range someRests[2:] {
		t.Run(fmt.Sprint(one.credit), func(t *testing.T) {
			t.Parallel()
			atEachStop(t, changedBack(one.credit, credited["the balance"]), func(_ *testing.T, stopped string, r *running, x ready) {
				x.restIs("PAY-AC32 "+stopped, one.rest)
				x.monthsAre(r, "PAY-AC32 "+stopped, 1100, one.cards...)
				x.restIs("PAY-AC32 "+stopped+" in the end", one.rest)
			})
		})
	}
}

// TestStripeDoesNotAnswerWhereTheRestGoes, for an hour or for so long that it has forgotten the key of
// the first try. Where only its answer was lost the rest is there already, also below more than a
// page of others by hand.
func TestStripeDoesNotAnswerWhereTheRestGoes(t *testing.T) { // PAY-AC32, PAY-E5, PAY-R13, T27 I1
	t.Parallel()
	for name, how := range map[string]stripetest.Trouble{"away": stripetest.Away, "its answer is lost": stripetest.Lost, "it fails": stripetest.Fails, "it is busy": stripetest.Busy} {
		for _, until := range []string{"April 2 13:00", "April 5 12:00"} {
			for _, stopped := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s until %s, stopped %v", name, until, stopped), func(t *testing.T) {
					t.Parallel()
					x := changedBack(1400, credited["the balance"])(t)
					mended := x.stripe.Breaks("POST /v1/customers/*/balance_transactions", how)
					x.r.minute()
					x.r.minute()
					if got := x.partsBack(); !slices.Equal(got, []int{1900}) {
						t.Errorf("PAY-R13 meanwhile the card has back %v, want 1900", got)
					}
					x.is("PAY-R13 meanwhile it has", x.gets(0), onSmall)
					for range 55 {
						x.hasABalance(x.balance() + 1)
						x.hasABalance(x.balance() - 1)
					}
					r := x.r
					if stopped {
						r.stops()
					}
					to, err := time.Parse("2006 January 2 15:04", "2027 "+until)
					x.must(err)
					if stopped {
						x.at(to)
						mended()
						r = x.opens()
						r.minute()
					} else {
						x.leapsTo(r, to)
						mended()
						r.minute()
					}
					x.leapsTo(r, time.Date(2027, time.April, 7, 12, 0, 0, 0, time.UTC)) // a key that has failed is asked again a day later at most
					x.restIs("PAY-AC32", 300)
					x.monthsAre(r, "PAY-AC32", 1100, 0, 800, 1100)
					if got := x.partsBack(); !slices.Equal(got, []int{1900}) {
						t.Errorf("PAY-AC32 the card has back %v, want 1900 once", got)
					}
				})
			}
		}
	}
}

// TestTheNextMonthIsTooDearAsWell: Stripe takes no change of the plan until May 2, so May was charged
// for Big too. Of each month the card gets back what it paid too much, and what is on the balance by
// then isn't used up by a price that was wrong.
func TestTheNextMonthIsTooDearAsWell(t *testing.T) { // PAY-R13, PAY-AC29, T27 I1, I2
	t.Parallel()
	for name, tc := range map[string]struct {
		credit int
		off    func(request string) bool
		may    int   // what the card is asked for in May
		cards  []int // what it is left with
	}{
		// Nothing of April is done before May was charged: 33.00.
		"nothing answers":                {1400, turnBreaks["nothing answers"], 3300, []int{0, 1100, 800, 1100}},
		"nothing answers, a bigger rest": {2900, turnBreaks["nothing answers"], 3300, []int{0, 1100, 0, 400}},
		// The money of April is settled at once, and May has 3.00 or 18.00 off.
		"only a plan can't change":                {1400, turnBreaks["nothing changes"], 3000, []int{0, 800, 1100, 1100}},
		"only a plan can't change, a bigger rest": {2900, turnBreaks["nothing changes"], 1500, []int{0, 0, 400, 1100}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := changedBack(tc.credit, credited["the balance"])(t)
			x.from(func(n int) (cut, lost bool) { return tc.off(x.asked(n)), false })
			x.r.minute()
			x.r.minute()
			x.leapsTo(x.r, inMay)
			if all := x.sums(x.customer); all[len(all)-1] != tc.may {
				t.Errorf("PAY-R13 for May Stripe took %d, want %d", all[len(all)-1], tc.may)
			}
			x.from(nil)
			x.heard(x.r)
			x.r.minute()
			x.r.minute()
			if got := x.inAll(); got != 2200 {
				t.Errorf("PAY-R13 once Stripe answers %d is paid in all, want 2200: %s", got, x.reckoned())
			}
			x.is("PAY-R13 it has", x.gets(0), onSmall)
			x.is("PAY-R13 at Stripe it is for", x.itemsThere(x.subscription), "small")
			x.monthsAre(x.r, "PAY-R13", 1100, tc.cards...)
		})
	}
}

// lastChange is the last invoice of the customer that was for a change, as Stripe added it up.
func (x ready) lastChange() (total, byCard int) {
	x.t.Helper()
	rows, _ := x.stripe.Does("GET", "invoices", "customer", x.customer, "limit", "100")["data"].([]any)
	for _, one := range rows {
		if i := one.(map[string]any); i["billing_reason"] == "subscription_update" {
			return int(i["total"].(float64)), int(i["amount_paid"].(float64))
		}
	}
	x.t.Fatal("nothing was changed")
	return 0, 0
}

// TestASecondChangeGoesBackWhileTheRestIsStillToComeOff: they had bought something else on April 5,
// which used the rest up. It goes back on April 8, by hand or by the bank, and then it is as if it had
// never been: the card has what it paid, and the balance what that took of it.
func TestASecondChangeGoesBackWhileTheRestIsStillToComeOff(t *testing.T) { // PAY-AC29, PAY-R13, design E28, E32, T27 I1, I3
	t.Parallel()
	for _, one := range someRests[2:] {
		for name, to := range map[string][]string{"Big": {"big"}, "Email": {"small", "mail"}} {
			for _, lost := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s with a rest of %d, lost %v", name, one.rest, lost), func(t *testing.T) {
					t.Parallel()
					x := changedBack(one.credit, credited["the balance"])(t)
					x.r.minute()
					x.leapsTo(x.r, aprilThe(5, 12, 0))
					if lost {
						x.paysWith(x.customer, stripetest.Disputed)
					}
					x.changesTo(x.subscription, to...)
					x.paysWith(x.customer, stripetest.Good)
					x.heard(x.r)
					total, byCard := x.lastChange()
					if got := x.inAll(); got != 1100+total {
						t.Errorf("PAY-R13 with %s %d is paid in all, want %d and %d for it: %s", name, got, 1100, total, x.reckoned())
					}
					if byCard == 0 { // the rest paid it, so nothing can go back
						return
					}
					x.at(aprilThe(8, 12, 0))
					if lost {
						x.stripe.Decides(x.customer, "lost")
					} else {
						x.paysBack(x.customer, 0, 0)
					}
					x.heard(x.r)
					x.r.minute()
					x.is("design E28 it has", x.gets(0), onSmall)
					x.monthsAreWith(1, x.r, "PAY-R13", 1100, one.cards...)
					x.is("design E28 in the end it has", x.gets(0), onSmall)
				})
			}
		}
	}
}

// TestAnotherChoiceWhileTheRestIsStillToComeOff, on the pages of the service: it goes as it does for
// anybody, and the rest still comes off once.
func TestAnotherChoiceWhileTheRestIsStillToComeOff(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-R13, PAY-R16, T27 I1
	t.Parallel()
	for name, tc := range map[string]struct {
		came, to string // in March
		credit   int
		does     func(b *buyer)
		has      string // at Stripe, once it is chosen
		cost     int    // of May
		rest     int    // which is still on the balance in the end
	}{
		"a bigger plan":                  {"small", "big", 1400, func(b *buyer) { b.buysAt("big") }, "big", 3300, 0},
		"a bigger plan, a bigger rest":   {"small", "big", 2900, func(b *buyer) { b.buysAt("big") }, "big", 3300, 0},
		"a smaller plan":                 {"big", "big mail", 3600, func(b *buyer) { b.chooses(ada, "small") }, "big; then small", 1100, 0},
		"Email":                          {"small", "big", 1400, func(b *buyer) { b.changesTo(b.standing(0).Subscription, "small", "mail") }, "small mail", 1800, 0},
		"Email, which the rest pays":     {"small", "big", 2900, func(b *buyer) { b.changesTo(b.standing(0).Subscription, "small", "mail") }, "small mail", 1800, 0},
		"it is cancelled":                {"small", "big", 1400, func(b *buyer) { b.posts(ada, cancelling) }, "small; then nothing", 0, 300},
		"it is cancelled and kept again": {"small", "big", 1400, func(b *buyer) { b.posts(ada, cancelling); b.keeps(ada) }, "small", 1100, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			whoPays(t, tc.came, func(t *testing.T, b *buyer) {
				b.startHasRoom()
				is := b.standing(0)
				x := ready{shop: b.shop, r: b.r, customer: is.Customer, subscription: is.Subscription}
				b.changesTo(x.subscription, strings.Fields(tc.to)...)
				b.hearsAll()
				x.hasABalance(tc.credit)
				b.itIs(lateInMarch)
				x.paysBack(x.customer, 0, 0)
				b.goes(time.Until(aprilThe(2, 12, 0))) // its news comes only now
				if got, _ := x.paidFor(aprilBegins, mayBegins); got != costOf(strings.Fields(tc.to))-tc.credit {
					t.Fatalf("Stripe took %d for April, want it as if nothing had gone back, or this tests nothing", got)
				}
				b.hearsAll()
				b.lastsUntilDone()
				b.itIs(aprilThe(5, 12, 0))
				april := costOf(strings.Fields(tc.came))
				if got := x.inAll(); got != april || len(x.rests()) != 1 {
					t.Errorf("PAY-R13 before it %d is paid in all, want %d with a rest: %s", got, april, x.reckoned())
				}
				had := len(x.invoices(x.customer, "paid"))
				tc.does(b)
				b.hearsAll()
				b.lastsUntilDone()
				b.is("PAY-AC14 Stripe has", b.stripeHas(), tc.has)
				if len(x.invoices(x.customer, "paid")) > had {
					total, _ := x.lastChange()
					april += total
				}
				inAll := april
				for month := time.April; month <= time.July; month++ {
					b.itIs(time.Date(2027, month, 10, 12, 0, 0, 0, time.UTC))
					b.lastsUntilDone()
					if got := x.inAll(); got != inAll {
						t.Errorf("PAY-R13 by %s %d is paid in all, want %d: %s", month, got, inAll, x.reckoned())
					}
					inAll += tc.cost
				}
				b.is("PAY-R13 in the end there are on the balance", fmt.Sprint(x.balance()), fmt.Sprint(tc.rest))
				if tc.rest > 0 {
					x.toldOfTheRest("PAY-R16 with the plan ended")
				} else {
					x.hasWritten("PAY-R13 with nothing to do by hand", 0)
				}
			})
		})
	}
}

// buysAt chooses a bigger plan. Its page says what the card is asked for then.
func (b *buyer) buysAt(short string) {
	b.t.Helper()
	page, form, _ := b.offered(ada, short)
	had := b.paid()
	b.sends(ada, short, form)
	b.hearsAll()
	if sum := fmt.Sprintf("$%.2f", float64(b.paid()-had)/100); !page.says(sum) {
		b.t.Errorf("PAY-AC13 the card is asked for %s, which the page didn't say: %s", sum, page.words)
	}
}

// toldOfTheRest fails unless whoever runs the service was told once that something is left on the
// balance of this organization.
func (x ready) toldOfTheRest(what string) {
	x.t.Helper()
	all := x.written()
	if len(all) != 1 || !strings.Contains(all[0], x.ids[0]) || !regexp.MustCompile("(?i)balance|credit").MatchString(all[0]) {
		x.t.Errorf("%s whoever runs the service is told %q, want once that organization %s has something left on its balance", what, all, x.ids[0])
	}
}

// restOfAnEnd are 3.00 that are still to come off, while the plan ends: at the end of April, or at
// once by hand at Stripe.
func restOfAnEnd(atOnce bool) func(t *testing.T) ready {
	return func(t *testing.T) ready {
		t.Helper()
		x := changedBack(1400, credited["the balance"])(t)
		x.r.minute()
		x.r.minute()
		if atOnce {
			x.at(aprilThe(5, 12, 0))
			x.endsIt(x.subscription)
		} else {
			x.cancelsIt(x.subscription)
			x.heard(x.r)
			x.at(inMay)
		}
		x.hears(x.r)
		return x
	}
}

// staysThere fails unless the plan is over, the rest is on the balance once, nothing is charged any
// more, and whoever runs the service was told once.
func (x ready) staysThere(r *running, what string) {
	x.t.Helper()
	x.isOver(r, what, x.customer, x.subscription)
	x.restIs(what, 300)
	x.is(what+" on the balance there are", fmt.Sprint(x.balance()), "300")
	if got := x.inAll(); got != 1100 {
		x.t.Errorf("%s %d is paid in all, want 1100 for April: %s", what, got, x.reckoned())
	}
	x.toldOfTheRest(what)
}

// TestThePlanEndsWithARestOnTheBalance: it stays there, and whoever runs the service is told once, also
// where the program is stopped at a request of that minute.
func TestThePlanEndsWithARestOnTheBalance(t *testing.T) { // PAY-R13, PAY-R16, PAY-AC32, T27 I1
	t.Parallel()
	for name, atOnce := range map[string]bool{"on May 1": false, "at once": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := restOfAnEnd(atOnce)(t)
			x.r.minute()
			x.r.minute()
			x.staysThere(x.r, "PAY-R13 ended "+name)
		})
		t.Run(name+", then started again", func(t *testing.T) {
			t.Parallel()
			x := restOfAnEnd(atOnce)(t)
			x.r.minute()
			x.r.stops()
			x.unheard()
			x.staysThere(x.opens(), "PAY-AC32 ended "+name)
		})
	}
}

// TestThePlanEndsBeforeTheRestIsOnTheBalance: Stripe took none until the plan was over. It goes there
// all the same.
func TestThePlanEndsBeforeTheRestIsOnTheBalance(t *testing.T) { // PAY-R13, PAY-R16, PAY-AC32, T27 I1
	t.Parallel()
	x := changedBack(1400, credited["the balance"])(t)
	mended := x.stripe.Breaks("POST /v1/customers/*/balance_transactions", stripetest.Away)
	x.r.minute()
	x.r.minute()
	x.at(aprilThe(5, 12, 0))
	x.endsIt(x.subscription)
	x.heard(x.r)
	x.at(aprilThe(6, 12, 0))
	mended()
	x.r.minute()
	x.r.minute()
	x.staysThere(x.r, "PAY-R13 ended before it was there")
}
