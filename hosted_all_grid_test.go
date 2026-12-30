package main

import (
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// All that can be chosen, whatever is paid and however that stands (T31 of phase 3): what the tables
// of hosted_change_sweep_test.go, hosted_change_grid_test.go and hosted_failed_grid_test.go hold part
// by part, over all parts together, and with the organization deleted. No cell has sentences of its
// own. What must always hold is one list, asked at each moment (holds) and at the end (cameToAll):
//
//   - No month is paid twice: what was taken in one, less what went back, is never more than the
//     dearest that they had in it.
//   - Whoever paid has what they paid for, and no more: here it is as Stripe has it, and a month that
//     is missing holds for 14 days.
//   - The last wish wins, and each page that speaks of it says the same.
//   - One email for one thing that happened.
//   - After a deletion nothing is asked, charged or told.
//
// What the last wish is, and what it comes to, is worked out below from what was decided:
//
//   - Here the month turns at 00:00 and at Stripe at 10:00. What was noted has come at 00:00.
//   - What Stripe hears of once it has turned there is noted for the next 1st where it takes something
//     away, and is lost where it would bring something back. That is told in one email.
//   - An extra that was stopped by itself stays stopped until its own "Keep it".
//   - While a month is missing nothing else is bought, and to cancel and to keep the plan work. Paid
//     within the 14 days, it is as if nothing had been. They don't end without Stripe: where it is
//     away all goes on until it answers, and then it is over since the day on which it was.
//   - A month that went back ends all at once, by the day on which it went back. One before it changes
//     nothing. A dispute counts as unpaid until it is won, and lost as a month that went back.
//   - What is paid is cancelled before the organization is deleted, and no paid month goes back then.

// holding is what is paid, or wanted: a plan by its short name, "" for the first one, and email.
type holding struct {
	plan string
	mail bool
}

func (h holding) names() (all []string) {
	if h.mail {
		all = append(all, "Email")
	}
	if h.plan != "" {
		all = append(all, sweepNames[h.plan])
	}
	slices.Sort(all)
	return all
}

// shorts are the short names of what is sold.
func (h holding) shorts() (all []string) {
	if h.plan != "" {
		all = append(all, h.plan)
	}
	if h.mail {
		all = append(all, "mail")
	}
	return all
}

func (h holding) cost() int64 { return costOfNames(h.names()) }

// aLastWish is what is paid now and what is wanted from the 1st on. stopped is that email was
// stopped by itself.
type aLastWish struct {
	now, then holding
	stopped   bool
}

func (w aLastWish) ends() bool { return w.now != holding{} && w.then == holding{} }

const toDelete, toAddEmail = "delete the organization", "add email"

var allChoices = []string{wantsBigger, wantsSmaller, toCancelIt, keepIt, toAddEmail, toStopEmail, toKeepEmail, toDelete}

// after is what is wanted once it is chosen.
func (w aLastWish) after(choice string) aLastWish {
	goesOn := w.now.mail && !w.stopped
	switch choice {
	case wantsBigger:
		w.now.plan = "huge"
		w.then = holding{"huge", goesOn}
	case wantsSmaller:
		if w.then = (holding{"small", goesOn}); w.now.plan == "" {
			w.now.plan = "small"
		}
	case toCancelIt:
		w.then = holding{}
	case keepIt:
		w.then = holding{w.now.plan, goesOn}
	case toAddEmail:
		if w.now == (holding{}) {
			w.then = holding{}
		}
		w.now.mail, w.then.mail, w.stopped = true, true, false
	case toStopEmail:
		w.then.mail, w.stopped = false, true
	case toKeepEmail:
		w.then.mail, w.stopped = true, false
	case toDelete:
		return aLastWish{}
	}
	return w
}

// howItStands is what became of the payment of the month in which it is chosen.
type howItStands struct {
	name   string
	over   bool // it is chosen around the 1st of April, and else in March
	card   stripetest.Card
	day    int    // in March, on which it is chosen
	paid   bool   // the missing month is paid with another card after the choice
	bank   string // what the bank says of the dispute after it
	back   bool   // the month went back before the choice
	before bool   // the month before went back, before the choice
	ended  bool   // the 14 days were over before the choice
	since  bool   // Stripe is away since the 14th of March
	came   string // how they came in March to what they pay for, "" where they had it since February
}

// What came before the choice, in March: a choice of another part, and what became of its payment.
const (
	emailCame    = "email was added"
	emailLapsed  = "email was stopped and is over"
	emailUndone  = "email was added and given back"
	biggerUndone = "a bigger plan was given back"
	biggerLost   = "a bigger plan was disputed and lost"
)

var allStands = []howItStands{
	{name: "paid", card: stripetest.Good, day: 10},
	{name: "unpaid today", card: stripetest.Refused, day: 1},
	{name: "unpaid today, and paid after it", card: stripetest.Refused, day: 1, paid: true},
	{name: "unpaid for 7 days", card: stripetest.Refused, day: 8},
	{name: "unpaid for 7 days, and paid after it", card: stripetest.Refused, day: 8, paid: true},
	{name: "unpaid for 14 days", card: stripetest.Refused, day: 15},
	{name: "unpaid for 14 days, and paid after it", card: stripetest.Refused, day: 15, paid: true},
	{name: "unpaid, the month before went back, and paid after it", card: stripetest.Refused, day: 3, paid: true, before: true},
	{name: "disputed", card: stripetest.Disputed, day: 3},
	{name: "disputed, and won after it", card: stripetest.Disputed, day: 3, bank: "won"},
	{name: "disputed, and lost after it", card: stripetest.Disputed, day: 3, bank: "lost"},
	{name: "disputed, the month before went back, and won after it", card: stripetest.Disputed, day: 3, bank: "won", before: true},
	{name: "given back", card: stripetest.Good, day: 3, back: true},
	{name: "disputed and lost", card: stripetest.Disputed, day: 5, back: true},
	{name: emailCame, card: stripetest.Good, day: 10, came: emailCame},
	{name: emailLapsed, card: stripetest.Good, day: 10, came: emailLapsed},
	{name: emailUndone, card: stripetest.Good, day: 10, came: emailUndone},
	{name: biggerUndone, card: stripetest.Good, day: 10, came: biggerUndone},
	{name: biggerLost, card: stripetest.Good, day: 10, came: biggerLost},

	{name: "paid", over: true, card: stripetest.Good},
	{name: "April is unpaid", over: true, card: stripetest.Refused},
	{name: "April is unpaid, and paid after it", over: true, card: stripetest.Refused, paid: true},
	{name: "March was unpaid, and is over", over: true, card: stripetest.Refused, ended: true},
	{name: "March was unpaid, and Stripe is away since the 14th", over: true, card: stripetest.Refused, ended: true, since: true},
	{name: "disputed", over: true, card: stripetest.Disputed},
	{name: "disputed, and won after it", over: true, card: stripetest.Disputed, bank: "won"},
	{name: "disputed, and lost after it", over: true, card: stripetest.Disputed, bank: "lost"},
	{name: "given back", over: true, card: stripetest.Good, back: true},
	{name: emailCame, over: true, card: stripetest.Good, came: emailCame},
	{name: emailLapsed, over: true, card: stripetest.Good, came: emailLapsed},
	{name: emailUndone, over: true, card: stripetest.Good, came: emailUndone},
	{name: biggerUndone, over: true, card: stripetest.Good, came: biggerUndone},
	{name: biggerLost, over: true, card: stripetest.Good, came: biggerLost},
}

const aPlanAlone, aPlanWithEmail, emailAlone = "a plan", "a plan with email", "email alone"

var whatIsPaid = map[string]holding{aPlanAlone: {"big", false}, aPlanWithEmail: {"big", true}, emailAlone: {"", true}}

// aWholeCell is one of the table.
type aWholeCell struct {
	paid   string
	stands howItStands
	noted  string
	choice string
	at     time.Time // around the 1st of April, and zero in March
	away   bool      // Stripe, from before the choice until the afternoon
	beside string    // what else there is at Stripe as it is deleted, "" for nothing
}

// What else there can be at Stripe as an organization is deleted with Stripe away: a credit that pays a
// part of April, and a second subscription that was found and couldn't be ended yet.
const (
	aCreditPays = "a credit pays a part"
	aSecondOne  = "a second subscription is still to be ended"

	creditOf = 500 // less than anything costs in a month
)

// besideADeletion has the two take turns in the cells in which April is taken from somebody who was deleted.
func besideADeletion(all []aWholeCell) []aWholeCell {
	n := 0
	for i, w := range all {
		if w.choice == toDelete && w.away && w.stands.over && w.stands.card == stripetest.Good && !w.stands.back && w.noted != anEnd {
			all[i].beside = []string{aCreditPays, aSecondOne}[n%2]
			n++
		}
	}
	return all
}

func (w aWholeCell) called() string {
	when, stripe := w.at.Format("15:04"), "Stripe is there"
	if !w.stands.over {
		when = fmt.Sprintf("March %d", w.stands.day)
	}
	if w.away {
		stripe = "Stripe is away"
	}
	if w.beside != "" {
		stripe += ", and " + w.beside
	}
	return strings.Join([]string{w.paid + ", " + w.stands.name, "noted is " + w.noted, w.choice + " at " + when, stripe}, "; ")
}

func (w aWholeCell) missing() bool {
	return w.stands.card == stripetest.Disputed || w.stands.card == stripetest.Refused && !w.stands.over || w.stands.since
}

// canBe says that these come together at all.
func (w aWholeCell) canBe() bool {
	switch s := w.stands; {
	case w.noted == aSmallerPlan && w.paid == emailAlone, w.noted == emailStops && w.paid != aPlanWithEmail:
		return false
	case s.came == emailCame && w.paid != aPlanWithEmail, (s.came == emailLapsed || s.came == emailUndone) && w.paid != aPlanAlone:
		return false
	case w.noted != nothingNoted && (s.back && !s.over || s.ended): // it ended with all the rest
		return false
	case s.over && s.card == stripetest.Refused && !s.ended && w.noted == anEnd: // nothing is taken for April
		return false
	case s.since && !w.away, s.paid && s.day == 15 && w.away: // the 14 days end while Stripe is away
		return false
	case w.choice == toStopEmail || w.choice == toKeepEmail:
		return w.paid != aPlanAlone
	case w.choice == toAddEmail:
		return w.paid == aPlanAlone || s.back || s.ended
	}
	return true
}

// of is the moment of it as the other tables have it.
func (w aWholeCell) of() atTheTurn {
	if w.away {
		return atTheTurn{w.at, theFirst(13, 0)}
	}
	return atTheTurn{at: w.at}
}

func (w aWholeCell) come() bool { return w.stands.over && w.of().come() }

// before is what is wanted before anything is chosen.
func (w aWholeCell) before() aLastWish {
	is := whatIsPaid[w.paid]
	s := aLastWish{now: is, then: is}
	switch w.noted {
	case anEnd:
		s.then = holding{}
	case aSmallerPlan:
		s.then.plan = "small"
	case emailStops:
		s.then.mail, s.stopped = false, true
	}
	switch {
	case w.stands.ended && !w.stands.since, w.stands.back && !w.away: // else that is heard of only once Stripe answers
		return aLastWish{}
	case w.come():
		return aLastWish{now: s.then, then: s.then}
	}
	return s
}

// can is whether it can be chosen. sure is false where nothing was decided: then only what becomes of
// it is held against what the page said.
func (w aWholeCell) can() (is, sure bool) {
	s := w.before()
	nobody := s.now == holding{}
	beginning := w.come() && !w.of().turned() && w.noted != nothingNoted && !nobody
	missing := w.missing() && !nobody
	badCard := w.stands.over && w.stands.card == stripetest.Refused && !nobody // the bank says no to it
	switch w.choice {
	case toDelete:
		return true, true
	case toCancelIt:
		return !nobody && !s.ends(), true
	case keepIt:
		return s.now.plan != s.then.plan || s.ends(), s.now.plan != "" || !s.ends()
	case toStopEmail:
		return s.now.mail && s.then.mail, !missing
	case toKeepEmail:
		return s.now.mail && !s.then.mail, !missing
	case toAddEmail:
		return !w.away && !missing && !s.ends() && !beginning, !beginning && !badCard
	case wantsBigger:
		return !w.away && !missing, !beginning && !badCard
	}
	if s.now.plan == "small" || missing {
		return false, true
	}
	return !w.away || s.now.plan != "", !beginning && s.then.plan != "small" && !(badCard && s.now.plan == "")
}

// itComesTo is what there is in the end, once the next month has begun: what Stripe has, what was
// taken since just before the choice, less what went back, and how often each owner was told.
type itComesTo struct {
	there string
	paid  int64
	told  int
}

func (w aWholeCell) comes(taken bool, today int64) itComesTo {
	was := w.before()
	is, deleted := was, taken && w.choice == toDelete
	if taken {
		is = was.after(w.choice)
	}
	anew := taken && was.now == holding{} && is.now != holding{}
	if !w.stands.over {
		return w.comesInMarch(was, is, anew, deleted, today)
	}
	// What begins at Stripe at 10:00, and what goes on from May on.
	begins, then, out := was.then, is.then, itComesTo{}
	switch {
	case anew:
		begins = is.then
		if w.of().turned() { // today's sum is for April
			begins = holding{}
		}
	case !taken:
		then = begins
	case w.of().heard().Before(theFirst(10, 0)):
		begins = is.then
	case !w.of().turned() && !deleted:
		late := begins
		if (holding{plan: is.then.plan}).cost() < (holding{plan: begins.plan}).cost() {
			late.plan = is.then.plan
		}
		late.mail = begins.mail && is.then.mail
		if is.then != begins {
			out.told = 1
		}
		then = late
	}
	april := begins.cost()
	switch s := w.stands; {
	case anew: // the new one is paid by a good card, and nothing of before counts for it
	case s.back, s.ended: // over by the day on which it was, whatever was chosen meanwhile
		if april = 0; is.then.cost() <= begins.cost() { // only of what was to be brought back there is something to say
			out.told = 0
		}
		then = holding{}
	// Over by April 3, or since the bank took March back, whenever that is decided (T27, I4).
	case s.card == stripetest.Disputed && s.bank != "won":
		april, then = 0, holding{}
	case s.card == stripetest.Refused && april > 0:
		if out.told++; !s.paid {
			april, then = 0, holding{}
			if today < theLeast { // it was to be paid with the month
				today = 0
			}
		}
	}
	if deleted { // at 11:00 at the earliest anything is taken for April
		april, then, out.told = 0, holding{}, 0
	}
	out.there, out.paid = strings.Join(then.names(), ", "), today+april+then.cost()
	return out
}

func (w aWholeCell) comesInMarch(was, is aLastWish, anew, deleted bool, today int64) (out itComesTo) {
	switch s := w.stands; {
	case deleted:
		return out
	case anew, s.card == stripetest.Good && !s.back, s.bank == "won":
		out.paid = today + is.then.cost()
	case s.paid:
		out.paid = was.now.cost() + is.then.cost()
	default:
		return out
	}
	out.there = strings.Join(is.then.names(), ", ")
	return out
}

// ---- what always holds ----

// aWitness is the counter with what it saw so far.
type aWitness struct {
	*counter
	who     *visitor
	dearest map[string]int64 // the most that they had in a month, by its name
	// cancelled is that the plan was cancelled for the organization to be deleted.
	cancelled bool
	// runner is how many emails whoever runs the service is to have after a deletion: as many as before,
	// for its owner had cancelled, and one more where Stripe took something after it all the same.
	runner int
	lost   any // the id of the payment that the bank took back before the choice
	// more is how many emails they may have beyond that: of a second subscription there can be its own.
	more int
}

// monthIn is the month that is paid for at a moment: at Stripe the old one runs until 10:00 of the 1st.
func monthIn(at time.Time) string { return at.UTC().Add(-10 * time.Hour).Format("January") }

// netOf is what was taken in each month, less what went back and what the bank took back, by its name.
func (c *aWitness) netOf() map[string]int64 {
	c.t.Helper()
	all := map[string]int64{}
	rows, _ := c.inStripe("GET", "charges", "limit", "100")["data"].([]any)
	for _, one := range rows {
		if is := one.(map[string]any); is["paid"] == true && is["id"] != c.lost {
			all[monthIn(time.Unix(int64(is["created"].(float64)), 0))] += int64(is["amount"].(float64)) - int64(is["amount_refunded"].(float64))
		}
	}
	return all
}

func (c *aWitness) net() (sum int64) {
	c.t.Helper()
	for _, one := range c.netOf() {
		sum += one
	}
	return sum
}

// had notes what they have at this moment, for the most that a month may cost.
func (c *aWitness) had(what holding) {
	month := monthIn(c.now())
	c.dearest[month] = max(c.dearest[month], what.cost())
}

// holds is the list, at a moment at which Stripe has been heard. A sum too small to be taken by itself
// goes with the next month, and is why that one may be theLeast more.
func (c *aWitness) holds(when string) {
	c.t.Helper()
	now, _, _ := c.stands()
	month := monthIn(c.now())
	c.dearest[month] = max(c.dearest[month], costOfNames(now))
	for name, sum := range c.netOf() {
		if most, seen := c.dearest[name]; seen && sum >= most+theLeast {
			c.t.Errorf("PAY-R14 %s %d was taken for %s, and the dearest that they had is %d", when, sum, name, most)
		}
	}
	plan, emails := c.gives(now)
	c.is("PAY-R14 "+when+" Stripe has "+c.saidThere()+", and here it has", c.has(c.acme), fmt.Sprintf("%s with %d emails", plan, emails))
	rows, _ := c.inStripe("GET", "invoices", "limit", "100", "status", "open")["data"].([]any)
	for _, one := range rows {
		since := time.Unix(int64(one.(map[string]any)["created"].(float64)), 0)
		if c.now().After(since.Add(14*24*time.Hour + 2*time.Hour)) {
			c.t.Errorf("PAY-AC27 %s the month of %s is still asked for, and they still have %s", when, since.UTC().Format("January 2"), plan)
		}
	}
	c.toldOnce(when)
}

// toldOnce fails where somebody has the same email twice.
func (c *aWitness) toldOnce(when string) {
	c.t.Helper()
	for _, who := range []string{contact, c.ada.Username, c.mia.Username, c.jon.Username} {
		seen := map[string]bool{}
		for _, one := range lettersTo(c.letters, who) {
			is := one.Open(c.t)
			if says := is.Subject + "\n" + is.Text; seen[says] {
				c.t.Errorf("PAY-R16 %s %s has the email %q twice", when, who, is.Subject)
			} else {
				seen[says] = true
			}
		}
	}
}

func (c *aWitness) told() (n int) { c.t.Helper(); return len(lettersTo(c.letters, c.mia.Username)) }

// saysTheWish fails where a page that speaks of what goes on says another thing than the last wish.
// Beside a missing month the row of email is left out: nothing was decided for it.
func (c *aWitness) saysTheWish(when string, w aLastWish, missing bool) {
	c.t.Helper()
	other := c.forYears(c.mia)
	plan, bill := mainOf(plainly(other.at("/plan"))), mainOf(c.bill(other))
	question := mainOf(plainly(must(c.t, other.get(other.root+removePage), http.StatusOK)))
	pays := w.now != holding{}
	type one struct {
		what     string
		is, want bool
	}
	all := []one{
		{"to cancel, on the page of payment", bill.buttonOf(cancelPlan) != nil, pays && !w.ends()},
		{"to keep what ends, on the page of payment", bill.buttonOf(keepPlan) != nil, w.ends()},
		{"that it can be deleted, on the page that asks", question.buttonOf(removeAll) != nil, !pays || w.ends()},
		{"that it is cancelled first, on the page that asks", strings.Contains(question.words, payFirst), pays && !w.ends()},
	}
	if w.now.plan != "" {
		all = append(all,
			one{"to keep the plan, on the page of the plan", plan.buttonOf(keepMine) != nil || plan.buttonOf(keepPlan) != nil, w.now.plan != w.then.plan},
			one{"that the plan ends, on the page of payment", strings.Contains(bill.words, "Your plan ends on"), w.ends()})
	}
	if w.now.mail && !missing {
		row := plan.rowOf(c.t, "Email")
		all = append(all,
			one{"to stop email, on the page of the plan", row.buttonOf(stopsIt) != nil, w.then.mail},
			one{"to keep email, on the page of the plan", row.buttonOf(keepsIt) != nil, !w.then.mail})
	}
	for _, one := range all {
		if one.is != one.want {
			c.t.Errorf("design E30 %s a page has %s: %v, want %v", when, one.what, one.is, one.want)
		}
	}
}

// isGoneAll fails unless there is nothing left of a deleted organization that is asked, charged or told,
// here and at Stripe. It holds from the moment on at which Stripe has been heard.
func (c *aWitness) isGoneAll(when string, told int) {
	c.t.Helper()
	c.isLeft(c.t, when, c.acme, false)
	if a := c.who.get(c.who.root + "/admin/plan"); a.status == http.StatusOK {
		c.t.Errorf("PAY-AC37 %s its page of the plan is answered 200", when)
	}
	if n := len(c.subscriptions()); n != 0 {
		c.t.Errorf("PAY-AC37 %s Stripe has %d subscriptions of it", when, n)
	}
	if owed := c.owed(); len(owed) > 0 {
		c.t.Errorf("PAY-AC37 %s %v is asked for", when, owed)
	}
	if n := c.told(); n != told {
		c.t.Errorf("PAY-AC37 %s who owned it has %d emails, and had %d as it was deleted", when, n, told)
	}
	if n := len(lettersTo(c.letters, contact)); n < c.runner || n > c.runner+c.more {
		c.t.Errorf("PAY-AC37 %s whoever runs the service has %d emails, want %d and at most %d more", when, n, c.runner, c.more)
	}
	c.toldOnce(when)
}

// ---- a cell ----

// choosesAny does it on its page. To delete is to cancel first, where that is asked for.
func (w aWholeCell) choosesAny(c *aWitness) (taken bool, today int64, last answer) {
	c.t.Helper()
	v := c.who
	switch w.choice {
	case wantsBigger, wantsSmaller:
		return c.wishes(v, map[string]string{wantsBigger: "huge", wantsSmaller: "small"}[w.choice])
	case toAddEmail:
		page := v.get(v.root + "/admin" + c.extraAt("mail"))
		if page.to != "" {
			return false, 0, plainly(v.lands(page))
		}
		return c.goesOnWith(v, plainly(page), goOn, addFor)
	case toStopEmail, toKeepEmail:
		if c.paidEmail() {
			return c.choosesBeside(v, w.choice)
		}
		return false, 0, answer{path: "no row of it"}
	case toDelete:
		if c.bill(v).buttonOf(cancelPlan) != nil {
			if done, _, a := c.pressesThe(cancelPlan, cancelAt); !done {
				return false, 0, a
			}
			c.cancelled = true
			c.settledButForStripe()
		}
		page := v.asksToRemove()
		if mainOf(page).buttonOf(removeAll) == nil {
			return false, 0, page
		}
		last = plainly(v.lands(v.post(v.typesName(page, acmeName))))
		return strings.Contains(last.words, "is deleted"), 0, last
	}
	if w.choice == toCancelIt {
		return c.pressesThe(cancelPlan, cancelAt)
	}
	if mainOf(plainly(v.at("/plan"))).buttonOf(keepMine) != nil {
		return c.pressesThe(keepMine, keepAt)
	}
	return c.pressesThe(keepPlan, stayAt)
}

// pressesThe button on the page that has it, with all that it sends, or sends what an older page
// would where none has it.
func (c *aWitness) pressesThe(button, path string) (taken bool, today int64, last answer) {
	c.t.Helper()
	for _, page := range []answer{plainly(c.who.at("/plan")), plainly(c.who.at(billingAt))} {
		if mainOf(page).buttonOf(button) != nil {
			first := c.notToStripe("design E30", c.who.press(page, button, nil))
			if first.status == http.StatusOK { // it asks first, and its yes has the same words
				first = c.notToStripe("design E30", c.who.press(plainly(mainOf(first)), button, nil))
			}
			last = plainly(c.who.lands(first))
			no := slices.ContainsFunc([]string{couldNotBe, justBeginning, hasBegun, hasEnded}, func(one string) bool { return strings.Contains(last.words, one) })
			return !no, 0, last
		}
	}
	return false, 0, plainly(c.who.lands(c.notToStripe("design E30", c.who.post(c.who.root+"/admin"+path, nil))))
}

// paidEmail says that the page of the plan has a row of email at all.
func (c *aWitness) paidEmail() bool {
	return strings.Contains(c.who.at("/plan").body, `data-extra="Email"`) || strings.Contains(c.who.at("/plan").body, `data-extra="`+c.product["mail"]+`"`)
}

// givesBack has a payment given back whole, by somebody who works at Stripe.
func (c *aWitness) givesBack(charge map[string]any) {
	c.t.Helper()
	c.inStripe("POST", "refunds", "payment_intent", fmt.Sprint(charge["payment_intent"]))
}

// loses has the bank decide against the service on the last payment, which is disputed.
func (c *aWitness) loses(customer string) {
	c.t.Helper()
	c.lost = c.charges()[0]["id"]
	c.stripe.Decides(customer, "lost")
}

func (c *aWitness) charges() (all []map[string]any) {
	c.t.Helper()
	rows, _ := c.inStripe("GET", "charges", "limit", "100")["data"].([]any)
	for _, one := range rows {
		if is := one.(map[string]any); is["paid"] == true {
			all = append(all, is)
		}
	}
	return all // the newest first
}

// triesToGiveBack what is disputed. The bank has that already, so Stripe gives a part of it back to
// nobody, and what somebody tried changes nothing.
func (c *aWitness) triesToGiveBack() {
	c.t.Helper()
	is := c.charges()[0]
	if got := c.stripe.Does("POST", "refunds", "payment_intent", fmt.Sprint(is["payment_intent"]), "amount", fmt.Sprint(int64(is["amount"].(float64)))); got["error"] == nil {
		c.t.Errorf("PAY-R13 what is disputed was given back: %v", got)
	}
}

func (w aWholeCell) run(t *testing.T) {
	s := w.stands
	begins := utc(time.February, 20, 12, 0)
	if s.over && s.card == stripetest.Disputed {
		begins = utc(time.March, 20, 12, 0) // or its 14 days are over by the 1st
	}
	base, ada := aMissingOne(t, begins)
	c := &aWitness{counter: base, who: ada, dearest: map[string]int64{}}
	first := stripetest.Good
	if s.over && s.card == stripetest.Disputed {
		first = s.card
	}
	start := whatIsPaid[w.paid]
	if s.came == emailCame || s.came == emailLapsed {
		start.mail = !start.mail
	}
	customer, _ := c.beginsToPay(first, start.shorts()...)
	c.had(start)
	if s.came == emailLapsed {
		c.notes(whatIsPaid[w.paid].shorts()...)
	}
	turn := func(day time.Time) {
		c.goesTo(day)
		c.had(whatIsPaid[w.paid])
		c.holds("on " + day.Format("January 2"))
	}
	at := w.at
	if !s.over || s.ended {
		if s.card != stripetest.Good {
			c.paysNextWith(s.card)
		}
		turn(utc(time.March, 1, 12, 0))
	}
	if !s.over {
		if s.card == stripetest.Disputed {
			c.picks(stripetest.Good) // for the months after it
			c.triesToGiveBack()
		}
		if at = utc(time.March, s.day, 10, 0); s.day == 1 {
			at = utc(time.March, 1, 14, 0)
		}
	} else if s.ended {
		turn(utc(time.March, 8, 12, 0))
		if s.since {
			turn(utc(time.March, 13, 12, 0))
		} else {
			turn(utc(time.March, 15, 13, 0))
		}
	} else if s.card == stripetest.Disputed {
		c.picks(stripetest.Good)
		c.triesToGiveBack()
	} else {
		turn(utc(time.March, 1, 12, 0))
	}
	c.comesTo(s.came, customer, start)
	switch w.noted {
	case anEnd:
		c.notes()
	case aSmallerPlan:
		c.notes(holding{"small", whatIsPaid[w.paid].mail}.shorts()...)
	case emailStops:
		c.notes("big")
	}
	if s.over && s.card == stripetest.Refused && !s.ended {
		c.paysNextWith(s.card)
	}
	if !s.over && s.day > 8 {
		turn(utc(time.March, 8, 12, 0))
	}
	mended := func() {}
	if s.since {
		mended = c.nobodyAnswers()
	}
	if s.over {
		c.itIs(utc(time.March, 31, 23, 50))
	} else {
		c.itIs(at.Add(-10 * time.Minute))
	}
	if !s.since {
		c.takesOver()
	}
	c.settled()
	ends := func() {}
	if w.beside == aSecondOne {
		ends = c.findsASecondOne()
	}
	if w.away && !s.since {
		mended = c.nobodyAnswers()
	}
	ends()
	switch charges := c.charges(); {
	case s.back && s.card == stripetest.Disputed:
		c.loses(customer)
	case s.back:
		c.givesBack(charges[0])
	case s.before:
		c.givesBack(charges[len(charges)-1])
	}
	if !w.away {
		c.takesOver()
		c.settled()
		c.holds("before anything is chosen")
	}
	paid, told := c.net(), c.told()
	c.runner = len(lettersTo(c.letters, contact))
	if s.over {
		w.overTheTurn(c, customer, paid, told, mended)
	} else {
		w.inMarch(c, customer, at, paid, told, mended)
	}
}

// comesTo has what came before chosen on March 5, by who pays, and its payment go back on March 7.
func (c *aWitness) comesTo(came, customer string, from holding) {
	c.t.Helper()
	if came == "" || came == emailLapsed {
		return
	}
	c.itIs(utc(time.March, 5, 10, 0))
	c.takesOver()
	if came == biggerLost {
		c.picks(stripetest.Disputed)
	}
	then := holding{"huge", from.mail}
	if came == emailCame || came == emailUndone {
		then = holding{from.plan, true}
		c.adds(c.who, "mail")
	} else if taken, _, last := c.wishes(c.who, "huge"); !taken {
		c.t.Fatalf("PAY-AC13 a bigger plan isn't taken: %.300s", mainOf(last).words)
	}
	c.takesOver()
	c.settled()
	c.had(then)
	c.is("PAY-R14 once it is added Stripe has", c.saidThere(), strings.Join(then.names(), ", "))
	if came == emailCame {
		return
	}
	c.itIs(utc(time.March, 7, 10, 0))
	if came == biggerLost {
		c.picks(stripetest.Good)
		c.loses(customer)
	} else {
		c.givesBack(c.charges()[0])
	}
	c.takesOver()
	c.settled()
	c.itIs(utc(time.March, 7, 10, 5))
	c.takesOver()
	c.settled()
	c.holds("once " + came)
	c.is("PAY-AC29 once "+came+" Stripe has", c.saidThere(), strings.Join(from.names(), ", "))
}

// chosen has it chosen now, and holds it against what was decided and what every page says.
func (w *aWholeCell) chosen(c *aWitness) (taken bool, today int64) {
	c.t.Helper()
	want, sure := w.can()
	before := w.before()
	missing := w.missing() && before.now != holding{}
	c.saysTheWish("before the choice", before, missing)
	taken, today, last := w.choosesAny(c)
	if sure && taken != want {
		c.t.Errorf("design E30 it is taken %v, want %v: %s says %.400s", taken, want, last.path, mainOf(last).words)
	}
	last.saysNone(c.t, "PAY-R16", "went wrong")
	if strings.Contains(last.words, bankSaidNo) {
		taken = false
	}
	if !taken {
		today = 0 // a sum that was named, and that nobody paid
	}
	if !w.away {
		c.takesOver()
		c.settled()
	}
	if taken && w.choice == toDelete {
		c.isLeft(c.t, "once it is deleted", c.acme, false)
		if !w.away { // Stripe has heard of it by the button itself, and not by the night after it
			c.isGoneAll("once it is deleted", c.told())
		}
		return taken, today
	}
	after := before
	if !taken && w.choice == toDelete && c.cancelled { // that stays so
		w.choice, taken = toCancelIt, true
	}
	if taken {
		after = before.after(w.choice)
		if w.come() && !w.of().turned() { // the month that begins isn't paid yet, so it is so at once
			after = aLastWish{now: after.then, then: after.then}
		}
	}
	c.had(after.now)
	c.saysTheWish("after the choice", after, missing)
	return taken, today
}

func (w aWholeCell) paysIt(c *aWitness) {
	c.t.Helper()
	page, back := c.toAnotherCard(c.who)
	c.stripe.Picks(page, stripetest.Slow)
	c.comes(c.who, back)
	c.settled()
}

func (w aWholeCell) inMarch(c *aWitness, customer string, at time.Time, paid int64, told int, mended func()) {
	c.itIs(at)
	taken, today := w.chosen(c)
	deleted := taken && w.choice == toDelete
	if w.away {
		c.itIs(at.Add(2 * time.Hour))
		mended()
		c.takesOver()
		c.behind.Round(c.t.Context())
	} else {
		c.itIs(at.Add(20 * time.Minute))
	}
	c.settled()
	if w.stands.paid && !deleted {
		w.paysIt(c)
	}
	step := func(day time.Time) {
		c.goesTo(day)
		if deleted {
			c.isGoneAll("on "+day.Format("January 2"), told)
		} else {
			c.holds("on " + day.Format("January 2"))
		}
	}
	step(at.Add(3 * time.Hour))
	for _, day := range []int{5, 8, 15, 16} {
		if next := utc(time.March, day, 13, 30); next.After(c.now()) {
			step(next)
		}
		if day == 5 && w.stands.bank != "" {
			c.stripe.Decides(customer, w.stands.bank)
			step(utc(time.March, 5, 15, 0))
		}
	}
	step(utc(time.April, 1, 12, 0))
	step(utc(time.April, 2, 12, 0))
	w.cameToAll(c, paid, told, w.comes(taken, today))
}

func (w aWholeCell) overTheTurn(c *aWitness, customer string, paid int64, told int, mended func()) {
	taken, today, deleted := false, int64(0), false
	for _, now := range sweepMoments {
		c.itIs(now)
		if w.away {
			c.behind.LookAtStripe(c.t.Context())
		} else {
			c.takesOver()
		}
		c.settledButForStripe()
		if now.Equal(w.at) {
			taken, today = w.chosen(c)
			deleted = taken && w.choice == toDelete
			if w.beside == aCreditPays {
				c.inStripe("POST", "customers/"+customer, "balance", fmt.Sprint(-creditOf))
			}
		}
	}
	c.itIs(theFirst(13, 0))
	mended()
	step := func(day time.Time) {
		c.goesTo(day)
		if deleted {
			c.isGoneAll("on "+day.Format("January 2"), told)
		} else {
			c.holds("on " + day.Format("January 2"))
		}
	}
	if deleted && w.away && c.net() > paid { // April, which goes back
		c.runner++
	}
	step(theFirst(13, 0))
	if w.stands.bank != "" {
		c.stripe.Decides(customer, w.stands.bank)
	}
	step(utc(time.April, 2, 12, 0))
	for _, day := range []int{4, 8} {
		step(utc(time.April, day, 13, 0))
	}
	if w.stands.paid && w.comes(taken, today).told > 0 && !deleted && len(c.owed()) > 0 {
		w.paysIt(c)
	}
	for _, day := range []time.Time{utc(time.April, 15, 13, 0), utc(time.April, 16, 12, 0), utc(time.May, 1, 12, 0), utc(time.May, 2, 12, 0)} {
		step(day)
	}
	w.cameToAll(c, paid, told, w.comes(taken, today))
	if w.beside == aCreditPays {
		c.is("PAY-AC37 in the end the balance is", fmt.Sprint(c.inStripe("GET", "customers/"+customer)["balance"]), fmt.Sprint(-creditOf))
	}
}

// findsASecondOne has them pay for a small plan on another payment page, which is found while Stripe ends
// nothing. It ends again once ends is called.
func (c *aWitness) findsASecondOne() (ends func()) {
	c.t.Helper()
	ends = c.stripe.Breaks("DELETE *", stripetest.Away)
	c.stripe.Bought(c.acme, stripetest.Good, c.pricesOf("small")...)
	c.takesOver()
	noted, err := c.main.Seconds()
	c.must(err)
	if len(noted) != 1 || noted[0].Organization != c.acme {
		c.t.Fatalf("noted are %+v, want the second one, or this tests nothing", noted)
	}
	c.more = 1
	return ends
}

// cameToAll fails unless it is so in the end, here and at Stripe.
func (w aWholeCell) cameToAll(c *aWitness, paid int64, told int, want itComesTo) {
	c.t.Helper()
	c.is("PAY-R14 in the end Stripe has", c.saidThere(), want.there)
	if got := c.net() - paid; got != want.paid {
		c.t.Errorf("PAY-R14 since the choice paid is %d, want %d: %v", got, want.paid, c.monthsPaid())
	}
	if owed := c.owed(); len(owed) > 0 {
		c.t.Errorf("PAY-AC27 in the end %v is open", owed)
	}
	if got := c.told() - told; got != want.told {
		says := []string{}
		for _, one := range lettersTo(c.letters, c.mia.Username) {
			says = append(says, one.Open(c.t).Subject)
		}
		c.t.Errorf("PAY-R16 since the choice each owner was told %d times, want %d: %q", got, want.told, says)
	}
	if n := len(lettersTo(c.letters, c.jon.Username)); n != 0 {
		c.t.Errorf("PAY-R16 an admin has %d emails about paying", n)
	}
}

// ---- the table ----

// notedFor is how many of sideNoted there can be for what is paid: they are in that order.
func notedFor(paid string) int {
	return map[string]int{emailAlone: 2, aPlanAlone: 3, aPlanWithEmail: 4}[paid]
}

// wholeCells is the table. The thin one has each choice on each of what stands once for each of what is
// paid: what was noted, the moment, and whether Stripe is there take turns, and any two sides meet in it
// often. In both what was noted takes turns with how they came to what they pay for.
func wholeCells(thin bool) (all []aWholeCell) {
	round := 0
	for _, paid := range []string{aPlanAlone, aPlanWithEmail, emailAlone} {
		for k, stands := range allStands {
			moments := []time.Time{{}}
			if stands.over {
				moments = sweepMoments
			}
			for i, noted := range sideNoted {
				round++ // or each choice would always meet the same moment
				for j, choice := range allChoices {
					round++
					if n := notedFor(paid); (thin || stands.came != "") && (i >= n || i != (k+j)%n) {
						continue // what was noted takes turns too
					}
					for n, at := range moments {
						for _, away := range []bool{false, true} {
							if thin && (n != round/2%len(moments) || away != (round%2 == 0 || stands.since)) {
								continue
							}
							if one := (aWholeCell{paid: paid, stands: stands, noted: noted, choice: choice, at: at, away: away}); one.canBe() {
								all = append(all, one)
							}
						}
					}
				}
			}
		}
	}
	return all
}

// kinds are the sides of a cell in the few that always run.
func (w aWholeCell) kinds() []string {
	kind, when := "paid", "in March"
	switch s := w.stands; {
	case s.back:
		kind = "given back"
	case s.ended:
		kind = "over"
	case s.card == stripetest.Disputed:
		kind = "disputed"
	case s.card == stripetest.Refused:
		kind = "unpaid"
	}
	if w.stands.over {
		switch when = "the last minute"; {
		case w.of().turned():
			when = "it has turned at Stripe too"
		case w.of().come():
			when = "the first hours"
		}
	}
	return []string{w.paid, kind, "noted " + w.noted, w.choice, when, fmt.Sprint("away ", w.away)}
}

// also has each choice that waits for Stripe in the first hours of a month, where the page of payment
// and the month that begins are easily two things, and each that Stripe hears of too late with nothing
// else beside it.
func (w aWholeCell) also() []string {
	all := []string{fmt.Sprint(w.stands.over, w.stands.name), w.at.String()}
	if w.away && w.come() && !w.of().turned() && w.before().now != (holding{}) {
		all = append(all, w.choice+" waits in the first hours")
	}
	if want, _ := w.can(); want && w.stands.name == "paid" && w.stands.over && w.away && !w.of().turned() {
		all = append(all, w.choice+" is heard of too late")
	}
	return all
}

// fewWhole are those that always run.
func fewWhole() []aWholeCell {
	return support.InPairs(wholeCells(false), func(w aWholeCell) (sides, more []string) { return w.kinds(), w.also() })
}

func wholeTable(t *testing.T, cells []aWholeCell) {
	t.Helper()
	for _, one := range cells {
		t.Run(one.called(), func(t *testing.T) {
			t.Parallel()
			one.run(t)
		})
	}
}

// TestWhateverIsChosenOnWhateverStands is as much of the table as it takes for any two kinds to meet.
func TestWhateverIsChosenOnWhateverStands(t *testing.T) { // PAY-R8, PAY-R12, PAY-R13, PAY-R14, PAY-R16, PAY-R21, PAY-AC14, PAY-AC16, PAY-AC25 to PAY-AC29, PAY-AC37, design E7, E18, E22, E30, E32
	t.Parallel()
	few := fewWhole()
	if len(few) < len(allChoices)*4 { // each choice with each kind of trouble
		t.Errorf("%d cells run, want %d at least", len(few), len(allChoices)*4)
	}
	wholeTable(t, besideADeletion(few))
}

// wholeRest is the thin table for one of the two: around the 1st, or in March.
func wholeRest(over bool) []aWholeCell {
	few := fewWhole()
	return besideADeletion(slices.DeleteFunc(wholeCells(true), func(one aWholeCell) bool {
		return one.stands.over != over || slices.Contains(few, one)
	}))
}

// TestEachShareOfATableHasItsTest: the shares of a table have each of its cells once, and none is without a
// slow test that runs it.
func TestEachShareOfATableHasItsTest(t *testing.T) { // PAY-R14, PAY-AC14
	t.Parallel()
	code := ""
	for _, file := range []string{"hosted_all_grid_test.go", "hosted_failed_grid_test.go", "hosted_note_kept_test.go", "hosted_change_grid_test.go"} {
		is, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		code += string(is)
	}
	named := func(name func(n int) string, cells int) (all []string) {
		for n := range cells {
			all = append(all, name(n))
		}
		return all
	}
	missing := func(away bool) []string {
		all := missingRest(t, away)
		return named(func(n int) string { return all[n].called() }, len(all))
	}
	whole := func(over bool) []string {
		all := wholeRest(over)
		return named(func(n int) string { return all[n].called() }, len(all))
	}
	kept, noted, side := keptCells(false), notedCells(false), sideCells(false)
	if len(kept) != 686 || len(noted) != 300 || len(side) != 275 {
		t.Errorf("%d, %d and %d cells of what is noted before and after a purchase, and chosen beside the plan, want 686, 300 and 275", len(kept), len(noted), len(side))
	}
	for _, one := range []struct {
		test, runs string
		cells      []string
		shares     int
	}{
		{"WhatStripeTookIsKeptHoweverItEnded", "keptTable(t, support.Share(keptCells(false), %d, %d))", named(func(n int) string { return kept[n].called() }, len(kept)), 3},
		{"WhatIsNotedAfterAPurchaseStays", "notedTable(t, support.Share(notedCells(false), %d, %d))", named(func(n int) string { return noted[n].called() }, len(noted)), 2},
		{"WhatIsChosenBesideThePlanHoldsAroundTheTurn", "sideTable(t, support.Share(sideCells(false), %d, %d))", named(func(n int) string { return side[n].called(side[n].wish, side[n].noted) }, len(side)), 2},
		{"WhileAPaymentIsMissing", "missingTable(t, support.Share(missingRest(t, false), %d, %d))", missing(false), 3},
		{"WithStripeAwayWhileAPaymentIsMissing", "missingTable(t, support.Share(missingRest(t, true), %d, %d))", missing(true), 3},
		{"WhateverIsChosenAroundTheFirst", "wholeTable(t, support.Share(wholeRest(true), %d, %d))", whole(true), 2},
		{"WhateverIsChosenInAMonth", "wholeTable(t, support.Share(wholeRest(false), %d, %d))", whole(false), 3},
	} {
		var dealt []string
		for n := range one.shares {
			dealt = append(dealt, support.Share(one.cells, n+1, one.shares)...)
			_, body, _ := strings.Cut(code, fmt.Sprintf("\nfunc TestSlow_%s_%d(t *testing.T) {", one.test, n+1))
			body, _, _ = strings.Cut(body, "\n}\n")
			if want := fmt.Sprintf(one.runs, n+1, one.shares); !strings.Contains(body, want) {
				t.Errorf("TestSlow_%s_%d doesn't run %s", one.test, n+1, want)
			}
		}
		slices.Sort(dealt)
		if want := slices.Sorted(slices.Values(one.cells)); len(want) < 150 || !slices.Equal(dealt, want) {
			t.Errorf("the shares of %s have %d cells, want each of its %d once", one.test, len(dealt), len(want))
		}
	}
}

// The thin table at the turn of the month but for those, in even shares: each has a part of its own on
// GitHub (.github/workflows/test.yml).

func TestSlow_WhateverIsChosenAroundTheFirst_1(t *testing.T) { // PAY-R8, PAY-R12, PAY-R13, PAY-R14, PAY-R16, PAY-R21, PAY-AC14, PAY-AC16, PAY-AC25 to PAY-AC29, PAY-AC37, design E7, E18, E22, E30, E32
	t.Parallel()
	wholeTable(t, support.Share(wholeRest(true), 1, 2))
}

func TestSlow_WhateverIsChosenAroundTheFirst_2(t *testing.T) { // PAY-R8, PAY-R12, PAY-R13, PAY-R14, PAY-R16, PAY-R21, PAY-AC14, PAY-AC16, PAY-AC25 to PAY-AC29, PAY-AC37, design E7, E18, E22, E30, E32
	t.Parallel()
	wholeTable(t, support.Share(wholeRest(true), 2, 2))
}

// The rest of it, in March.

func TestSlow_WhateverIsChosenInAMonth_1(t *testing.T) { // PAY-R12, PAY-R13, PAY-R14, PAY-R16, PAY-R21, PAY-AC14, PAY-AC16, PAY-AC26 to PAY-AC29, PAY-AC37, design E7, E18, E30, E32
	t.Parallel()
	wholeTable(t, support.Share(wholeRest(false), 1, 3))
}

func TestSlow_WhateverIsChosenInAMonth_2(t *testing.T) { // PAY-R12, PAY-R13, PAY-R14, PAY-R16, PAY-R21, PAY-AC14, PAY-AC16, PAY-AC26 to PAY-AC29, PAY-AC37, design E7, E18, E30, E32
	t.Parallel()
	wholeTable(t, support.Share(wholeRest(false), 2, 3))
}

func TestSlow_WhateverIsChosenInAMonth_3(t *testing.T) { // PAY-R12, PAY-R13, PAY-R14, PAY-R16, PAY-R21, PAY-AC14, PAY-AC16, PAY-AC26 to PAY-AC29, PAY-AC37, design E7, E18, E30, E32
	t.Parallel()
	wholeTable(t, support.Share(wholeRest(false), 3, 3))
}
