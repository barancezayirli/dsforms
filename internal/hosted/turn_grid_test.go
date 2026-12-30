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
	owed  int    // a credit of so much waits for April, which leaves less of it than may be too much
	kept  bool   // it is on the customer's balance, and else a line of April
	steps string // what was done, with commas
	back  string // which went back, as "month" or the numbers of the steps
	lost  bool   // by way of the bank, which took the money when it was paid
	when  string // it went back, or the bank decided
	seen  string // the service looks, or Stripe takes a change again
	until string // what is in the way until then
	wish  string // what they choose on the 1st, once Stripe has turned the month: before it is seen
}

// The moments. Stripe turns the month at ten, and takes April an hour later.
var turnMoments = map[string]time.Time{
	"March 25":       time.Date(2027, time.March, 25, 12, 0, 0, 0, time.UTC),
	"March 31 21:00": time.Date(2027, time.March, 31, 21, 0, 0, 0, time.UTC),
	"April 1 05:00":  time.Date(2027, time.April, 1, 5, 0, 0, 0, time.UTC),
	"April 1 10:30":  time.Date(2027, time.April, 1, 10, 30, 0, 0, time.UTC),
	"April 2":        time.Date(2027, time.April, 2, 12, 0, 0, 0, time.UTC),
	"April 9":        time.Date(2027, time.April, 9, 12, 0, 0, 0, time.UTC),
	"May 9":          time.Date(2027, time.May, 9, 12, 0, 0, 0, time.UTC),
}

const (
	atOnce    = "at once"
	twoTurns  = "May 9"              // when it is seen after two turns
	notHeard  = "nobody hears of it" // until it is seen, and nothing else is in the way
	theyChose = 13 * time.Hour       // of the 1st: April is charged by then
)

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
	if c.owed > 0 {
		from += fmt.Sprint(" and a credit of ", c.owed)
		if c.kept {
			from += " on the balance"
		}
	}
	chose := ""
	if c.wish != "" {
		chose = "; then " + c.wish
	}
	return fmt.Sprintf("%s then %s; %s %s on %s%s; seen %s; %s", from, cmp.Or(c.steps, "nothing"), c.back, how, c.when, chose, c.seen, cmp.Or(c.until, "all well"))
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
	seen := c.seen
	if seen == twoTurns { // with one of each it is among the few
		seen = "April 9"
	}
	return []string{fmt.Sprint(what, " lost ", c.lost), "when " + c.when, "seen " + seen, "until " + until, noted, fmt.Sprint("credit ", c.owed, c.kept)}, []string{c.until, fmt.Sprint(c.mail, c.steps), "chose " + c.wish, "seen " + c.seen}
}

func (c aTurnCell) did() []string {
	if c.steps == "" {
		return nil
	}
	return strings.Split(c.steps, ", ")
}

// after is what there is now and what is wished for the 1st, once these steps were done. Those that
// left aren't counted: they are as if they had never been. But a plan that was noted for the 1st, and
// that a bigger one took the place of, doesn't come back with its money (PAY-AC14, design E28, E30):
// they have what they had paid for before.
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
			if step == buysBig {
				first = plan(first, now[0])
			}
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

// wishedFor is what these are for once something was chosen on the 1st: in April and from May on. was is
// what Stripe has then, and can says that somebody with that is offered it. Whoever has nothing, since
// their plan was over already, has nothing by it either.
func wishedFor(wish string, was, want []string) (inApril, fromMay []string, can bool) {
	with := func(all []string, plan string, mail bool) (out []string) {
		if len(all) == 0 {
			return nil
		}
		for _, one := range all {
			if one != "mail" {
				out = append(out, cmp.Or(plan, one))
			} else if mail {
				out = append(out, one)
			}
		}
		return out
	}
	small, big, mail := slices.Contains(was, "small"), slices.Contains(was, "big"), slices.Contains(was, "mail")
	switch wish {
	case buysBig:
		return with(want, "big", true), with(want, "big", true), small
	case lessPlan:
		return want, with(want, "small", true), big
	case noMail:
		return want, with(want, "", false), mail && (small || big)
	case endsIt:
		return want, nil, len(was) > 0
	}
	return want, want, true
}

// choosesOnThe1st does it at Stripe, as the service leaves it there, and gives what was to be paid at once.
func (x ready) choosesOnThe1st(wish string, was []string) (cents int) {
	x.t.Helper()
	_, next, _ := wishedFor(wish, was, was)
	switch wish {
	case "":
	case buysBig:
		x.changesTo(x.subscription, next...)
		cents, _ = x.lastChange()
	case endsIt:
		x.must(x.client.CancelAtEnd(x.t.Context(), "zz-chosen", x.subscription))
	default:
		x.must(x.client.ChangeLater(x.t.Context(), "zz-chosen", x.subscription, x.priced(next...)))
	}
	return cents
}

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

// otherwise is the cell with something chosen meanwhile, or with nobody looking for two turns. It stays
// as it is where nobody is offered that.
func (c aTurnCell) otherwise(what string) aTurnCell {
	if what == twoTurns {
		c.seen = what
		return c
	}
	if _, was := c.after(c.did(), none); len(was) > 0 {
		if _, _, can := wishedFor(what, was, was); can {
			c.wish, c.until = what, notHeard
		}
	}
	return c
}

// turnCells is the table. The ways in which something can be in the way take turns, since each of them
// with everything else would be 26,000 cells. So do what is chosen meanwhile, and that nobody looks for
// two turns, in the place of some that are seen on April 2 and 9.
func turnCells() (all []aTurnCell) {
	late, others := 0, []string{endsIt, twoTurns, lessPlan, noMail, buysBig}
	inOrder := []string{"March 25", "March 31 21:00", "April 1 05:00", "April 1 10:30", "April 2", "April 9"}
	ways := []string{"nothing changes", "nothing is dropped", "nothing answers", "stopped at 0"}
	// Of a Big April the first leaves just what is too much. With the others that is more than the
	// card paid: the rest is less than a month, more than one, and all of it.
	credits := []int{1100, 1400, 2900, 3300}
	for n := range turnStops {
		ways = append(ways, fmt.Sprintf("stopped at %d, not arrived", n+1), fmt.Sprintf("stopped at %d, arrived", n+1))
	}
	add := func(mail bool, did []string, back string) {
		for _, lost := range []bool{false, true} {
			if lost && strings.Contains(back, "+") {
				continue
			}
			for n, when := range inOrder[:4] {
				one := aTurnCell{mail: mail, steps: strings.Join(did, ", "), back: back, lost: lost, when: when, seen: atOnce}
				all = append(all, one)
				for _, one.seen = range inOrder[max(n+1, 2):] {
					one.until = ways[len(all)%len(ways)]
					one.owed, one.kept = 0, false
					if n := len(all) / 5; len(all)%5 == 0 {
						one.owed, one.kept = credits[n%len(credits)], n/len(credits)%2 == 1
					}
					as := one
					if one.seen == "April 2" || one.seen == "April 9" {
						if late++; late%3 == 0 {
							as = as.otherwise(others[late/3%len(others)])
						}
					}
					all = append(all, as)
				}
			}
		}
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
				add(mail, did, back)
			}
		}
	}
	// And the plan that was to stop, before they bought a bigger one, which alone goes back.
	add(false, []string{addsMail, noPlan, buysBig}, "3")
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

// has is how the service names what these give.
func has(products []string) string {
	plan, emails := "Start", 0
	for _, one := range products {
		switch one {
		case "small":
			plan, emails = "Small", emails+40
		case "big":
			plan, emails = "Big", emails+410
		case "mid": // sold in moved_late_test.go
			plan, emails = "Mid", emails+140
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

// aMarch is what cells have in common: the shop once all is done in March, before anything goes back.
// paid are the payments of it, and payment is which of them is of what.
type aMarch struct {
	x       ready
	paid    []int
	payment map[string]int
}

// starts names what they have in common. A payment that is lost was made with a card of its own.
func (c aTurnCell) starts() string {
	name := "Small"
	if c.mail {
		name = "Small+Email"
	}
	name += " then " + cmp.Or(c.steps, "nothing")
	if c.lost {
		name += "; " + c.back + " disputed"
	}
	return name
}

// begins plays March.
func (c aTurnCell) begins(t *testing.T) aMarch {
	t.Helper()
	did := c.did()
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
	return aMarch{x, x.sums(x.customer), payment}
}

// copied is the same March for one cell alone. The one it is of has stopped, so the service starts anew.
func (m aMarch) copied(t *testing.T) aMarch {
	t.Helper()
	s := *m.x.shop
	s.folder, s.stripe, s.aside = m.x.folder.copied(t), m.x.stripe.Copied(t), nil
	b := s.goesBetween()
	m.x = ready{b, &s, s.opens(), m.x.customer, m.x.subscription}
	return m
}

// monthOfApril is what April itself should have been for, before anything was chosen in it.
func (c aTurnCell) monthOfApril(went []string, inMarch bool) []string {
	if c.back == "month" && inMarch {
		return nil
	}
	_, first := c.after(c.did(), func(n int) bool { return inMarch && slices.Contains(went, fmt.Sprint(n+1)) })
	return first
}

// holds plays the rest of the cell, and says whether what is in the way met anything.
func (c aTurnCell) holds(t *testing.T, march aMarch) (met bool) {
	x, paid, payment := march.x, march.paid, march.payment
	did, went := c.did(), strings.Split(c.back, "+")
	switch {
	case c.owed == 0:
	case c.kept:
		x.hasABalance(c.owed)
	default:
		x.credits(c.owed)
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
	r, bought := x.r, 0
	if c.until == notHeard {
		x.at(aprilBegins.Add(theyChose))
		_, was := c.after(did, none)
		bought = x.choosesOnThe1st(c.wish, was)
		x.at(turnMoments[c.seen])
		x.hears(r)
	} else if broken := turnBreaks[c.until]; broken != nil {
		x.from(func(n int) (cut, lost bool) {
			is := broken(x.asked(n))
			x.mu.Lock()
			defer x.mu.Unlock()
			met = met || is
			return is, false
		})
		x.heard(r)
		for _, at := range []string{"April 1 05:00", "April 1 10:30", "April 2", "April 9"} {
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
	want := c.monthOfApril(went, inMarch)
	keepsOfMarch := 0
	for n, cents := range paid {
		if !slices.ContainsFunc(went, func(of string) bool { return payment[of] == n }) {
			keepsOfMarch += cents
		}
	}
	if c.back == "month" && inMarch {
		keepsOfMarch = 0
	}

	ofApril := want // the month itself, before anything was chosen in it
	inApril, fromMay, _ := wishedFor(c.wish, want, want)
	if len(want) == 0 {
		bought = 0 // the plan was over before they chose, so that goes back too
	}
	first, may := aprilBegins, mayBegins
	late := x.now().After(may)
	for _, to := range []time.Time{aprilThe(1, 12, 0), aprilThe(3, 12, 0), aprilThe(10, 12, 0), may.AddDate(0, 0, 9).Add(12 * time.Hour)} {
		if to.After(x.now()) && (late || to.Before(may)) {
			x.leapsTo(r, to)
		}
	}
	isIn := func(month time.Month) {
		t.Helper()
		want, months := fromMay, int(month-time.April) // after April
		if month == time.April {
			want = inApril
		}
		what := "PAY-R13 in " + month.String()
		x.is(what+" it has", x.gets(0), has(want))
		at := map[bool]string{true: "canceled", false: "active"}[len(want) == 0]
		x.is(what+" at Stripe it is", x.status(x.subscription), at)
		if len(want) > 0 {
			slices.Sort(want)
			x.is(what+" at Stripe it is for", x.itemsThere(x.subscription), strings.Join(want, " "))
		}
		// What a change left at Stripe that was half put back had gone back to the card before. It was
		// never theirs, so it may be used up by a month that was too dear. Where it makes a month cheaper,
		// since its lines were still there as the month turned, that is borne and never charged later.
		_, left := x.byLines()
		cost := costOf(ofApril) + bought + months*costOf(fromMay)
		if got := x.inAll(); got < cost || got > cost+max(left, 0) {
			t.Errorf("PAY-R13 by %s %d is paid from April on, by card and by credit, want %d, or up to %d more: %s", month, got, cost, max(left, 0), x.reckoned())
		}
	}
	isIn(x.now().Month())
	if got, _ := x.paidFor(time.Time{}, first); got != keepsOfMarch {
		t.Errorf("PAY-R13 of March %d is kept, want %d of %v", got, keepsOfMarch, paid)
	}
	april, times := x.paidFor(first, may)
	once := 1
	if c.wish == buysBig {
		once = 2
	}
	if times > once {
		t.Errorf("PAY-R13 April was paid with %d payments, want %d at most", times, once)
	}
	// Of two months that are seen together, or beside something that was bought, each has its own.
	if rests := x.rests(); april > 0 && len(rests) > 0 && !late && once == 1 {
		t.Errorf("PAY-R13 %v went onto the balance, while %d of April is still kept from the card", rests, april)
	}
	if all := x.waitsThere(x.customer); len(all) != 0 && !slices.Equal(all, []string{aCredit}) { // which stays where there is no April
		t.Errorf("PAY-R13 these wait for the next invoice: %q", all)
	}
	if open := x.invoices(x.customer, "open"); len(open) != 0 {
		t.Errorf("PAY-R13 these can still be paid: %q", open)
	}
	next := time.Date(2027, x.now().Month()+1, 2, 12, 0, 0, 0, time.UTC)
	x.leapsTo(r, next)
	isIn(next.Month())
	if got, _ := x.paidFor(first, may); got != april {
		t.Errorf("PAY-R13 of April %d is kept in %s, before it was %d", got, next.Month(), april)
	}
	return met
}

// turnTable plays the cells. With shared, those that have March in common play it once and each goes on
// with a copy, which takes a quarter less. The few play all of it, with a service that didn't stop since.
func turnTable(t *testing.T, cells []aTurnCell, shared bool) {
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
	plays := func(t *testing.T, cells []aTurnCell, march func(t *testing.T, c aTurnCell) aMarch) {
		for _, one := range cells {
			t.Run(one.called(), func(t *testing.T) {
				t.Parallel()
				if one.holds(t, march(t, one)) {
					mu.Lock()
					defer mu.Unlock()
					met[one.until] = true
				}
			})
		}
	}
	if !shared {
		plays(t, cells, func(t *testing.T, c aTurnCell) aMarch { return c.begins(t) })
		return
	}
	of := map[string][]aTurnCell{}
	for _, one := range cells {
		of[one.starts()] = append(of[one.starts()], one)
	}
	for _, starts := range slices.Sorted(maps.Keys(of)) {
		t.Run(starts, func(t *testing.T) {
			t.Parallel()
			march := of[starts][0].begins(t)
			march.x.r.stops()
			plays(t, of[starts], func(t *testing.T, _ aTurnCell) aMarch { return march.copied(t) })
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
	turnTable(t, few, false)
}

func fewTurns() []aTurnCell { return support.InPairs(turnCells(), aTurnCell.kinds) }

// The rest of it, which is all but the few, is in seven tests, since each has a part of its own on
// GitHub (.github/workflows/test.yml).

func TestSlow_AMonthIsPaidOnceWhateverWentBackAfterBigOrNothing(t *testing.T) { // PAY-AC29, PAY-R12, PAY-R13, design E22, E28, E32, T27 I1, I2, I4
	t.Parallel()
	restOfTurns(t, 544, func(c aTurnCell) bool { return !c.mail && !c.addedMailFirst() && !c.lost })
}

func TestSlow_AMonthIsPaidOnceWhateverWasLostAfterBigOrNothing(t *testing.T) { // PAY-AC29, PAY-R12, PAY-R13, design E22, E28, E32, T27 I1, I2, I4
	t.Parallel()
	restOfTurns(t, 442, func(c aTurnCell) bool { return !c.mail && !c.addedMailFirst() && c.lost })
}

func TestSlow_EachMonthIsPaidOnceWhateverWentBackInMarchAfterEmailWasAdded(t *testing.T) { // PAY-AC29, PAY-R12, PAY-R13, design E22, E28, E32, T27 I1, I2, I4
	t.Parallel()
	restOfTurns(t, 360, func(c aTurnCell) bool { return !c.mail && c.addedMailFirst() && !c.lost && !c.inApril() })
}

func TestSlow_EachMonthIsPaidOnceWhateverWentBackInAprilAfterEmailWasAdded(t *testing.T) { // PAY-AC29, PAY-R12, PAY-R13, design E22, E28, E32, T27 I1, I2, I4
	t.Parallel()
	restOfTurns(t, 252, func(c aTurnCell) bool { return !c.mail && c.addedMailFirst() && !c.lost && c.inApril() })
}

func TestSlow_EachMonthIsPaidOnceWhateverWasLostAfterEmailWasAdded(t *testing.T) { // PAY-AC29, PAY-R12, PAY-R13, design E22, E28, E32, T27 I1, I2, I4
	t.Parallel()
	restOfTurns(t, 493, func(c aTurnCell) bool { return !c.mail && c.addedMailFirst() && c.lost })
}

func TestSlow_EveryMonthIsPaidOnceWhateverWentBackWhereEmailWasThere(t *testing.T) { // PAY-AC29, PAY-R12, PAY-R13, design E22, E28, E32, T27 I1, I2, I4
	t.Parallel()
	restOfTurns(t, 442, func(c aTurnCell) bool { return c.mail && !c.lost })
}

func TestSlow_EveryMonthIsPaidOnceWhateverWasLostWhereEmailWasThere(t *testing.T) { // PAY-AC29, PAY-R12, PAY-R13, design E22, E28, E32, T27 I1, I2, I4
	t.Parallel()
	restOfTurns(t, 442, func(c aTurnCell) bool { return c.mail && c.lost })
}

func (c aTurnCell) addedMailFirst() bool { return strings.HasPrefix(c.steps+",", addsMail+",") }

func (c aTurnCell) inApril() bool { return strings.HasPrefix(c.when, "April ") }

// restOfTurns plays those of a part. It has so many with the few, and the seven have all.
func restOfTurns(t *testing.T, want int, isIn func(aTurnCell) bool) {
	t.Helper()
	all, few := turnCells(), fewTurns()
	if len(all) != 544+442+360+252+493+442+442 {
		t.Errorf("the table has %d cells, and the seven parts of it %d", len(all), 544+442+360+252+493+442+442)
	}
	all = slices.DeleteFunc(all, func(c aTurnCell) bool { return !isIn(c) })
	if len(all) != want {
		t.Errorf("this part has %d cells with the few, want %d", len(all), want)
	}
	turnTable(t, slices.DeleteFunc(all, func(c aTurnCell) bool { return slices.Contains(few, c) }), true)
}
