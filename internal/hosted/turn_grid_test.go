package hosted_test

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Money that goes back around the turn of a month (T27 of phase 3, I1 to I4), as a table: what was
// changed in March, which payment of it went back and when, when the service sees it or Stripe takes
// a change again, and what was in the way until then. One rule holds for all of it: what they have
// and what they pay goes by when something happened at Stripe, and never by when we looked. So once
// all is caught up each month was paid once, at the price of what it should have been, and what was
// taken beyond that went back once.
//
// What should have been is counted here, from the list of what happened, and what was paid from the
// charges and refunds at the made-up Stripe. Neither asks the program. The moments with a name of
// their own are in turn_test.go. What is expected comes from planning/specs/payments.md (PAY-R12 to
// PAY-R14, PAY-AC29), and the design's E22, E28 and E32.

// What can be done in March, one a day. The first two are paid at once, the others are for the 1st.
const (
	buysBig  = "Big"
	addsMail = "Email"
	noMail   = "Email off"
	lessPlan = "less"
	noPlan   = "plan off" // the first plan, and Email stays
	endsIt   = "end"
)

func isPaidAtOnce(step string) bool { return step == buysBig || step == addsMail }

// aTurnCell is one cell of the table.
type aTurnCell struct {
	mail  bool   // they came with Email beside Small
	owed  bool   // a credit of 11.00 waits for April, which leaves of it just what may be too much
	steps string // what was done, with commas
	back  string // which went back, as "month" or the numbers of the steps
	lost  bool   // by way of the bank, which took the money when it was paid
	when  string // it went back, or the bank decided
	seen  string // the service looks, or Stripe takes a change again
	until string // what is in the way until then
}

// The moments. Stripe turns the month at ten, and takes April an hour later.
var turnMoments = map[string]time.Time{
	"March 25":       time.Date(2027, time.March, 25, 12, 0, 0, 0, time.UTC),
	"March 31 21:00": time.Date(2027, time.March, 31, 21, 0, 0, 0, time.UTC),
	"April 1 05:00":  time.Date(2027, time.April, 1, 5, 0, 0, 0, time.UTC),
	"April 1 10:30":  time.Date(2027, time.April, 1, 10, 30, 0, 0, time.UTC),
	"April 2":        time.Date(2027, time.April, 2, 12, 0, 0, 0, time.UTC),
	"April 9":        time.Date(2027, time.April, 9, 12, 0, 0, 0, time.UTC),
}

const atOnce = "at once"

var monthTurns = time.Date(2027, time.April, 1, 10, 0, 0, 0, time.UTC)

// What is in the way: requests that Stripe doesn't answer, or a program that was stopped in the
// minute after it, at its change number so and so, which arrived or not. Stopped at none it hasn't
// begun.
var (
	turnBreaks = map[string]func(request string) bool{
		"nothing changes":    func(is string) bool { return changes(is) && strings.Contains(is, " /v1/subscriptions/") },
		"nothing is dropped": func(is string) bool { return strings.HasPrefix(is, "DELETE /v1/invoiceitems/") },
		"nothing answers":    func(string) bool { return true },
	}
	turnStops = 7
)

func (c aTurnCell) called() string {
	from, how := "Small", "back"
	if c.mail {
		from = "Small+Email"
	}
	if c.lost {
		how = "lost"
	}
	if c.owed {
		from += " and a credit"
	}
	return fmt.Sprintf("%s then %s; %s %s on %s; seen %s; %s", from, cmp.Or(c.steps, "nothing"), c.back, how, c.when, c.seen, cmp.Or(c.until, "all well"))
}

func (c aTurnCell) kinds() (sides, more []string) {
	until, _, _ := strings.Cut(c.until, " at ")
	what := "a change"
	switch {
	case c.back == "month":
		what = "the month"
	case strings.Contains(c.back, "+"):
		what = "two changes"
	}
	noted := "nothing noted"
	for _, step := range c.did() {
		if !isPaidAtOnce(step) {
			noted = step
		}
	}
	return []string{fmt.Sprint(what, " lost ", c.lost), "when " + c.when, "seen " + c.seen, "until " + until, noted, fmt.Sprint("credit ", c.owed)}, []string{c.until, fmt.Sprint(c.mail, c.steps)}
}

func (c aTurnCell) did() []string {
	if c.steps == "" {
		return nil
	}
	return strings.Split(c.steps, ", ")
}

// after is what there is now and what is wished for the 1st, once these steps were done. Those that
// left aren't counted: they are as if they had never been.
func (c aTurnCell) after(steps []string, left func(n int) bool) (now, first []string) {
	now = []string{"small"}
	if c.mail {
		now = append(now, "mail")
	}
	first = slices.Clone(now)
	plan := func(all []string, is string) []string {
		return append([]string{is}, slices.DeleteFunc(slices.Clone(all), func(one string) bool { return one == "small" || one == "big" })...)
	}
	mail := func(all []string, is bool) []string {
		all = slices.DeleteFunc(slices.Clone(all), func(one string) bool { return one == "mail" })
		if is {
			all = append(all, "mail")
		}
		return all
	}
	for n, step := range steps {
		if left(n) {
			continue
		}
		switch step {
		case buysBig:
			now, first = plan(now, "big"), plan(first, "big")
		case addsMail:
			now, first = mail(now, true), mail(first, true)
		case noMail:
			first = mail(first, false)
		case lessPlan:
			first = plan(first, "small")
		case noPlan:
			first = slices.DeleteFunc(slices.Clone(first), func(one string) bool { return one != "mail" })
		case endsIt:
			first = nil
		}
	}
	return now, first
}

func none(int) bool { return false }

// turnSteps are all lists of up to three steps that make sense: nobody buys what is there, takes
// off what is not, or goes on after the end.
func turnSteps(mail bool) (all [][]string) {
	c := aTurnCell{mail: mail}
	var add func(did []string)
	add = func(did []string) {
		all = append(all, did)
		now, first := c.after(did, none)
		if len(did) == 3 || len(first) == 0 {
			return
		}
		for step, can := range map[string]bool{
			buysBig: !slices.Contains(now, "big"), addsMail: !slices.Contains(now, "mail"),
			noMail: slices.Contains(first, "mail"), lessPlan: slices.Contains(first, "big"), endsIt: true,
			noPlan: slices.Contains(did, addsMail) && slices.Contains(first, "mail") && len(first) == 2,
		} {
			if can {
				add(append(slices.Clone(did), step))
			}
		}
	}
	add(nil)
	slices.SortFunc(all, slices.Compare)
	return all
}

// turnCells is the table. The ways in which something can be in the way take turns, since each of them
// with everything else would be 26,000 cells.
func turnCells() (all []aTurnCell) {
	inOrder := []string{"March 25", "March 31 21:00", "April 1 05:00", "April 1 10:30", "April 2", "April 9"}
	ways := []string{"nothing changes", "nothing is dropped", "nothing answers", "stopped at 0"}
	for n := range turnStops {
		ways = append(ways, fmt.Sprintf("stopped at %d, not arrived", n+1), fmt.Sprintf("stopped at %d, arrived", n+1))
	}
	for _, mail := range []bool{false, true} {
		for _, did := range turnSteps(mail) {
			backs := []string{"month"}
			var paid []string
			for n, step := range did {
				if isPaidAtOnce(step) {
					paid = append(paid, fmt.Sprint(n+1))
				}
			}
			backs = append(backs, paid...)
			if len(paid) == 2 {
				backs = append(backs, strings.Join(paid, "+"))
			}
			email := fmt.Sprint(slices.Index(did, addsMail) + 1)
			for _, back := range backs {
				if slices.Contains(did, noPlan) && !strings.Contains(back, email) {
					continue // only without Email nothing is left
				}
				for _, lost := range []bool{false, true} {
					if lost && strings.Contains(back, "+") {
						continue
					}
					for n, when := range inOrder[:4] {
						one := aTurnCell{mail: mail, steps: strings.Join(did, ", "), back: back, lost: lost, when: when, seen: atOnce}
						all = append(all, one)
						for _, one.seen = range inOrder[max(n+1, 2):] {
							one.until = ways[len(all)%len(ways)]
							one.owed = len(all)%5 == 0 && !slices.Contains(did, noPlan)
							all = append(all, one)
						}
					}
				}
			}
		}
	}
	return all
}

// asked is request number n since from.
func (b *between) asked(n int) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.came[n-1]
}

// paidFor is what is kept of the payments that were taken from one moment to another: without what
// went back, and what the bank took.
func (x ready) paidFor(from, to time.Time) (cents, times int) {
	x.t.Helper()
	taken := map[any]bool{}
	disputes, _ := x.stripe.Does("GET", "disputes", "limit", "100")["data"].([]any)
	for _, one := range disputes {
		if d := one.(map[string]any); d["status"] == "lost" {
			taken[d["charge"]] = true
		}
	}
	rows, _ := x.stripe.Does("GET", "charges", "customer", x.customer, "limit", "100")["data"].([]any)
	for _, one := range rows {
		c := one.(map[string]any)
		at := time.Unix(int64(c["created"].(float64)), 0)
		if c["paid"] != true || at.Before(from) || !at.Before(to) {
			continue
		}
		times++
		if !taken[c["id"]] {
			cents += int(c["amount"].(float64) - c["amount_refunded"].(float64))
		}
	}
	return cents, times
}

// aCredit is what somebody wrote by hand for the next invoice.
const aCredit = "zz a credit"

func (x ready) credits(cents int) {
	x.t.Helper()
	x.stripe.Does("POST", "invoiceitems", "subscription", x.subscription, "amount", fmt.Sprint(-cents), "currency", "usd", "description", aCredit)
}

// credited says that the month's own invoice took something off for days before it: what a change
// left at Stripe that was half put back when the month turned.
func (x ready) credited() (cents int) {
	x.t.Helper()
	rows, _ := x.stripe.Does("GET", "invoices", "customer", x.customer, "limit", "100")["data"].([]any)
	for _, one := range rows {
		i := one.(map[string]any)
		if i["billing_reason"] != "subscription_cycle" {
			continue
		}
		lines, _ := i["lines"].(map[string]any)["data"].([]any)
		for _, line := range lines {
			if parent := line.(map[string]any)["parent"].(map[string]any); parent["type"] == "invoice_item_details" {
				cents -= int(line.(map[string]any)["amount"].(float64))
			}
		}
	}
	return cents
}

// has is how the service names what these give.
func has(products []string) string {
	plan, emails := "Start", 0
	for _, one := range products {
		switch one {
		case "small":
			plan, emails = "Small", emails+40
		case "big":
			plan, emails = "Big", emails+410
		case "mail":
			emails += 430
		}
	}
	return fmt.Sprintf("%s with %d emails", plan, emails)
}

func costOf(products []string) (cents int) {
	for _, one := range products {
		cents += map[string]int{"small": 1100, "big": 3300, "mail": 700}[one]
	}
	return cents
}

// does is one step in March, as the service does it: what is noted for the 1st is taken back before
// something is paid, and noted again.
func (x ready) does(c aTurnCell, n int, with stripetest.Card) {
	x.t.Helper()
	did := c.did()
	_, had := c.after(did[:n], none)
	now, first := c.after(did[:n+1], none)
	key := fmt.Sprint("zz-step-", n)
	if isPaidAtOnce(did[n]) {
		x.must(x.client.KeepAsIs(x.t.Context(), key, x.subscription))
		if with != stripetest.Good {
			x.paysWith(x.customer, with)
		}
		x.changesTo(x.subscription, now...)
		if with != stripetest.Good {
			x.paysWith(x.customer, stripetest.Good)
		}
	}
	slices.Sort(now)
	slices.Sort(first)
	slices.Sort(had)
	switch {
	case slices.Equal(first, now) || !isPaidAtOnce(did[n]) && slices.Equal(first, had):
	case len(first) == 0:
		x.must(x.client.KeepAsIs(x.t.Context(), key, x.subscription))
		x.must(x.client.CancelAtEnd(x.t.Context(), key, x.subscription))
	default:
		x.must(x.client.ChangeLater(x.t.Context(), key, x.subscription, x.priced(first...)))
	}
}

// holds plays the cell, and says whether what is in the way met anything.
func (c aTurnCell) holds(t *testing.T) (met bool) {
	did, went := c.did(), strings.Split(c.back, "+")
	card := func(of string) stripetest.Card {
		if c.lost && c.back == of {
			return stripetest.Disputed
		}
		return stripetest.Good
	}
	came, _ := c.after(nil, none)
	x := paying(t, march.Add(time.Hour), card("month"), came...)
	if c.lost && c.back == "month" {
		x.paysWith(x.customer, stripetest.Good)
	}
	payment := map[string]int{"month": 0}
	for n := range did {
		x.at(march.Add(time.Duration(n+1) * day))
		of := fmt.Sprint(n + 1)
		if isPaidAtOnce(did[n]) {
			payment[of] = len(x.sums(x.customer))
		}
		x.does(c, n, card(of))
		if len(x.stripe.News()) > x.told { // a note for the 1st has none
			x.hears(x.r)
		}
		x.r.minute()
	}
	paid := x.sums(x.customer)
	if c.owed {
		x.credits(1100)
	}

	// It goes back, and something is in the way.
	x.at(turnMoments[c.when])
	x.r.minute()
	if c.lost {
		x.stripe.Decides(x.customer, "lost")
	} else {
		for _, of := range went {
			x.paysBack(x.customer, len(x.sums(x.customer))-1-payment[of], 0)
		}
	}
	r := x.r
	if broken := turnBreaks[c.until]; broken != nil {
		x.from(func(n int) (cut, lost bool) {
			is := broken(x.asked(n))
			x.mu.Lock()
			defer x.mu.Unlock()
			met = met || is
			return is, false
		})
		x.heard(r)
		for _, at := range []string{"April 1 05:00", "April 1 10:30", "April 2"} {
			if to := turnMoments[at]; to.After(x.now()) && to.Before(turnMoments[c.seen]) {
				x.at(to)
				r.minute()
			}
		}
		x.at(turnMoments[c.seen])
		x.from(nil)
	} else if strings.HasPrefix(c.until, "stopped at") {
		var stop int
		_, err := fmt.Sscanf(c.until, "stopped at %d", &stop)
		x.must(err)
		told := x.told
		if stop > 0 {
			arrives, change, over := !strings.Contains(c.until, "not"), 0, false
			x.from(func(n int) (cut, lost bool) {
				if over {
					return true, false
				}
				if changes(x.asked(n)) {
					if change++; change == stop {
						over, met = true, true
						return !arrives, arrives
					}
				}
				return false, false
			})
			x.heard(r)
			x.from(nil)
		}
		r.stops()
		x.at(turnMoments[c.seen])
		r = x.opens()
		x.told = told // Stripe tells it once more, as it does what had no answer
		x.hears(r)
	} else {
		x.hears(r)
	}
	r.minute()
	r.minute()

	// What should have been. The bank took the money in March, whenever it was decided.
	inMarch := c.lost || turnMoments[c.when].Before(monthTurns)
	_, want := c.after(did, func(n int) bool { return inMarch && slices.Contains(went, fmt.Sprint(n+1)) })
	keepsOfMarch := 0
	for n, cents := range paid {
		if !slices.ContainsFunc(went, func(of string) bool { return payment[of] == n }) {
			keepsOfMarch += cents
		}
	}
	if c.back == "month" && inMarch {
		want, keepsOfMarch = nil, 0
	}

	for _, at := range []string{"April 1 12:00", "April 3 12:00", "April 10 12:00"} {
		to, err := time.Parse("2006 January 2 15:04", "2027 "+at)
		x.must(err)
		if to.After(x.now()) {
			x.leapsTo(r, to)
		}
	}
	first, may := time.Date(2027, time.April, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, time.May, 1, 0, 0, 0, 0, time.UTC)
	isIn := func(month string, from, to time.Time, less, spare int) {
		t.Helper()
		x.is("PAY-R13 in "+month+" it has", x.gets(0), has(want))
		at := map[bool]string{true: "canceled", false: "active"}[len(want) == 0]
		x.is("PAY-R13 in "+month+" at Stripe it is", x.status(x.subscription), at)
		if len(want) > 0 {
			slices.Sort(want)
			x.is("PAY-R13 in "+month+" at Stripe it is for", x.itemsThere(x.subscription), strings.Join(want, " "))
		}
		// A credit, and what was half put back at the turn, has made the months cheaper, which nobody is
		// asked for later. Of the second May has as much as is still there: it was never theirs.
		cost := costOf(want)
		less = min(less, cost)
		if got, times := x.paidFor(from, to); got < cost-less || got > cost-less+spare || times > 1 {
			t.Errorf("PAY-R13 for %s %d was paid with %d payments, want %d, or up to %d more", month, got, times, cost-less, spare)
		}
	}
	less := x.credited()
	isIn("April", first, may, less, 0)
	if got, _ := x.paidFor(time.Time{}, first); got != keepsOfMarch {
		t.Errorf("PAY-R13 of March %d is kept, want %d of %v", got, keepsOfMarch, paid)
	}
	if all := x.waitsThere(x.customer); len(all) != 0 && !slices.Equal(all, []string{aCredit}) { // which stays where there is no April
		t.Errorf("PAY-R13 these wait for the next invoice: %q", all)
	}
	if open := x.invoices(x.customer, "open"); len(open) != 0 {
		t.Errorf("PAY-R13 these can still be paid: %q", open)
	}
	april, _ := x.paidFor(first, may)
	x.leapsTo(r, time.Date(2027, time.May, 2, 12, 0, 0, 0, time.UTC))
	left := max(less-costOf(want), 0) // the credit itself has room in April
	isIn("May", may, may.AddDate(0, 1, 0), left, left)
	if got, _ := x.paidFor(first, may); got != april {
		t.Errorf("PAY-R13 of April %d is kept in May, before it was %d", got, april)
	}
	return met
}

func turnTable(t *testing.T, cells []aTurnCell) {
	t.Helper()
	var mu sync.Mutex
	met := map[string]bool{}
	t.Cleanup(func() {
		for _, way := range slices.Sorted(maps.Keys(turnBreaks)) {
			if !met[way] {
				t.Errorf("%s: that met no request in any cell, so it tests nothing", way)
			}
		}
	})
	for _, one := range cells {
		t.Run(one.called(), func(t *testing.T) {
			t.Parallel()
			if one.holds(t) {
				mu.Lock()
				defer mu.Unlock()
				met[one.until] = true
			}
		})
	}
}

// TestEachMonthIsPaidOnceWhateverWentBackAroundItsTurn is as much of the table as it takes for any
// two kinds to meet, with each list of steps and each stop among them.
func TestEachMonthIsPaidOnceWhateverWentBackAroundItsTurn(t *testing.T) { // PAY-AC29, PAY-R12, PAY-R13, design E22, E28, E32, T27 I1, I2, I4
	t.Parallel()
	few := fewTurns()
	if len(few) < 35 {
		t.Errorf("%d cells run, want one of each list of steps at least", len(few))
	}
	turnTable(t, few)
}

func fewTurns() []aTurnCell { return support.InPairs(turnCells(), aTurnCell.kinds) }

// The rest of it is in two parts, by what they came with.

func TestSlow_AMonthIsPaidOnceWhateverWentBackAroundItsTurn(t *testing.T) { // PAY-AC29, PAY-R12, PAY-R13, design E22, E28, E32, T27 I1, I2, I4
	t.Parallel()
	turnTable(t, restOfTurns(t, false, 2057))
}

func TestSlow_EachMonthIsPaidOnceWhateverWentBackWhereEmailWasThere(t *testing.T) { // PAY-AC29, PAY-R12, PAY-R13, design E22, E28, E32, T27 I1, I2, I4
	t.Parallel()
	turnTable(t, restOfTurns(t, true, 884))
}

func restOfTurns(t *testing.T, mail bool, want int) []aTurnCell {
	t.Helper()
	few := fewTurns()
	all := slices.DeleteFunc(turnCells(), func(c aTurnCell) bool { return c.mail != mail })
	if len(all) != want {
		t.Errorf("this part has %d cells with the few, want %d", len(all), want)
	}
	return slices.DeleteFunc(all, func(c aTurnCell) bool { return slices.Contains(few, c) })
}
