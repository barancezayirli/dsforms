package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Every choice while a payment is missing, as hosted_change_sweep_test.go has them where all is paid
// (T27 of phase 3). Each cell asks what the pages say, what is taken, who is told, and whether it is
// the last wish that holds; and whether a month is paid twice, or lost by whoever paid it. What is
// expected is worked out below from what was decided:
//
//   - All goes on for 14 days, and then it is the first plan. The bank is asked once more on the
//     seventh day. Meanwhile nothing else can be chosen, and to cancel always works.
//   - Paid within them, by whatever way, it is as if nothing had been.
//   - A dispute counts the same and has nothing to pay. Won, all goes on; lost, the running month is
//     as paid back, and an earlier one changes nothing. Where the 14 days end in the next month, that
//     one is given back.
//   - The running month paid back ends it at once. When it went back counts, and not when that is heard
//     of: what was taken for the next month meanwhile goes back too. It runs until 10:00 on the 1st, and
//     from then on it is an earlier month, which ends nothing.
//   - To keep the plan works also while a month is unpaid.
//   - What was noted comes on the 1st all the same, and what is chosen in its first ten hours holds
//     from then on (hosted_change_sweep_test.go).
//   - Whose plan has ended with what was noted buys as whoever never had one, whatever becomes of the
//     dispute: the new plan is paid, and goes on.
//   - A button that is there does what it says.
//
// What can't come together is left out: a payment that failed on a 1st is over or paid on the 15th,
// so only a dispute goes over the next turn, and only beside one can a smaller plan be noted. What
// isn't paid can't be given back, nor what is disputed or lost: there it is the month that was paid
// with another card, or whose dispute was won.

const (
	wantsBigger, wantsSmaller, toCancelNow, toKeepNow = "a bigger plan", "a smaller plan", "to cancel", "to keep the plan"
	withAnother, withTheSame, isGivenBack             = "another card", "the same card again", "the month is given back"

	failedToday, onDaySeven, onDayFourteen = "failed today", "failed 7 days ago", "failed 14 days ago"
	bankAsks, withNoCard                   = "the bank wants it confirmed", "no card"
	disputeWon, disputeLost, disputeOpen   = "disputed and then won", "disputed and then lost", "disputed for good"
)

var (
	missingChoices  = []string{wantsBigger, wantsSmaller, toCancelNow, toKeepNow, withAnother, withTheSame, isGivenBack}
	missingStates   = []string{failedToday, onDaySeven, onDayFourteen, bankAsks, withNoCard, disputeWon, disputeLost, disputeOpen}
	missingMoments  = append([]time.Time{{}}, sweepMoments...) // the first is in the middle of the month
	isAboutADispute = regexp.MustCompile(`(?i)\bdisputed?\b`)
)

// aMissingCell is one of the table: Big is paid for, but for the payment that is missing.
type aMissingCell struct {
	choice, state, noted string
	at                   time.Time // zero in the middle of the month
	away                 bool      // Stripe, from before it is chosen until two hours after it
}

func (w aMissingCell) called() string {
	when, stripe := "in the month", "Stripe is there"
	if !w.at.IsZero() {
		when = "at " + w.at.Format("15:04")
	}
	if w.away {
		stripe = "Stripe is away"
	}
	return strings.Join([]string{w.choice + " " + when, w.state, "noted is " + w.noted, stripe}, ", ")
}

func (w aMissingCell) disputed() bool { return strings.HasPrefix(w.state, "disputed") }

// canBe says that these come together at all.
func (w aMissingCell) canBe() bool {
	return (w.disputed() || w.at.IsZero() && w.noted != "tiny") && (w.choice != isGivenBack || w.state != disputeLost && w.state != disputeOpen)
}

// whatComes is what a cell comes to: what Stripe has in the end, what was paid by its months, and
// how often each owner was told beside the one email of the payment itself.
type whatComes struct {
	there string
	paid  []string
	told  int
}

// aMissingOne is the counter on a day on which nothing was bought yet, with two owners and an admin.
func aMissingOne(t *testing.T, day time.Time) (*counter, *visitor) {
	t.Helper()
	letters := postbox.Open(t)
	c := aCounter(t, day, func(d *hostedDeps) { d.sendsTo(letters) })
	c.letters = letters
	c.becomes(c.mia, c.acme, roles.Owner)
	c.joinsAs(c.jon, c.acme, c.ada, roles.Admin)
	c.sellsHuge()
	c.alsoSells("tiny", "Tiny", 500, ofTiny)
	return c, c.forYears(c.ada)
}

// monthsPaid are the payments that were made, by the month of each: two of one month are one too
// many here, where nothing can be bought beside.
func (c *counter) monthsPaid() (all []string) {
	c.t.Helper()
	rows, _ := c.inStripe("GET", "charges", "limit", "100")["data"].([]any)
	for _, one := range slices.Backward(rows) {
		is := one.(map[string]any)
		if is["paid"] != true {
			continue
		}
		sum, back := int64(is["amount"].(float64)), int64(is["amount_refunded"].(float64))
		says := fmt.Sprintf("%s %d", time.Unix(int64(is["created"].(float64)), 0).UTC().Format("January"), sum)
		if back == sum {
			says += " back"
		} else if back != 0 {
			says += fmt.Sprintf(" and %d back", back)
		}
		all = append(all, says)
	}
	return all
}

// keepsWhatIsPaid fails where the running month is paid and they don't have what it is for. It holds
// at any moment at which Stripe can be asked.
func (c *counter) keepsWhatIsPaid(when string) {
	c.t.Helper()
	has := strings.Fields(c.has(c.acme))[0]
	for _, one := range c.monthsPaid() {
		for short, cents := range sweepCosts {
			if cents > 0 && one == fmt.Sprintf("%s %d", c.now().UTC().Format("January"), cents) && has != sweepNames[short] && len(c.disputesOpenOrLost()) == 0 {
				c.t.Errorf("PAY-R14 %s paid is %s, and it has %s", when, one, has)
			}
		}
	}
}

// disputesOpenOrLost are the disputes of the running month that weren't won.
func (c *counter) disputesOpenOrLost() (all []string) {
	c.t.Helper()
	rows, _ := c.inStripe("GET", "disputes", "limit", "100")["data"].([]any)
	for _, one := range rows {
		is := one.(map[string]any)
		if is["status"] != "won" && time.Unix(int64(is["created"].(float64)), 0).UTC().Month() == c.now().UTC().Month() {
			all = append(all, fmt.Sprint(is["status"]))
		}
	}
	return all
}

// choosesWhileMissing opens the page for it and presses its button, or sends what that would send
// where there is none. taken is whether it was offered and nothing turned it down, and today what a
// page named for today.
func (c *counter) choosesWhileMissing(v *visitor, w aMissingCell) (taken bool, today int64, last answer) {
	c.t.Helper()
	sends := func(offered bool, path string) (bool, int64, answer) {
		last := plainly(v.lands(v.post(v.root+"/admin"+path, nil)))
		no := slices.ContainsFunc([]string{couldNotBe, justBeginning, hasBegun, "has ended"}, func(one string) bool { return strings.Contains(last.words, one) })
		return offered && !no, 0, last // written down is taken, also where Stripe is away "right now"
	}
	switch w.choice {
	case wantsBigger, wantsSmaller:
		return c.wishes(v, w.wish())
	case toCancelNow:
		return sends(c.bill(v).buttonOf(cancelPlan) != nil, cancelAt)
	case toKeepNow:
		if c.bill(v).buttonOf(keepPlan) != nil {
			return sends(true, stayAt)
		}
		return sends(mainOf(plainly(v.at("/plan"))).buttonOf(keepMine) != nil, keepAt)
	case withAnother:
		from, button := c.bill(v), changeCard
		if !w.disputed() {
			from, button = c.fix(v), anotherCard
		}
		if from.buttonOf(button) == nil {
			return false, 0, from
		}
		a := v.press(from, button, nil)
		if !strings.HasPrefix(a.to, "https://card.example/p/") {
			return false, 0, plainly(v.lands(a))
		}
		back := c.cardLeadsTo()
		c.stripe.Picks(a.to, stripetest.Slow)
		return true, 0, c.comes(v, back)
	case withTheSame:
		page := v.get(v.root + "/admin" + fixAt)
		if page.to != "" {
			return false, 0, plainly(v.lands(page))
		}
		offered := mainOf(page).buttonOf(sameCard) != nil || mainOf(page).buttonOf(confirmIt) != nil
		a := v.post(v.root+"/admin"+fixAt, nil)
		if strings.HasPrefix(a.to, "https://invoice.example/") {
			c.must(c.stripe.Pays(a.to, "")) // confirmed at the bank
			c.takesOver()
			return offered, 0, plainly(v.at("/plan"))
		}
		last = plainly(v.lands(a))
		return offered && !last.saysNo(), 0, last
	}
	rows, _ := c.inStripe("GET", "charges", "limit", "100")["data"].([]any)
	last = answer{path: "Stripe"}
	if got := c.inStripe("POST", "refunds", "payment_intent", fmt.Sprint(rows[0].(map[string]any)["payment_intent"])); got["error"] != nil {
		c.t.Fatalf("Stripe gives nothing back: %v", got["error"])
	}
	return true, 0, last
}

// wish is the plan that is chosen, by the names of the other tables.
func (w aMissingCell) wish() string {
	return map[string]string{wantsBigger: "huge", wantsSmaller: "small"}[w.choice]
}

// confirmIt is the button where the bank asks.
const confirmIt = "Confirm the payment"

// chosenAt has it chosen now, and holds what the pages say against it.
func (w aMissingCell) chosenAt(c *counter, v *visitor, want, sure bool) (taken bool, today int64) {
	c.t.Helper()
	taken, today, last := c.choosesWhileMissing(v, w)
	if sure && taken != want {
		c.t.Errorf("PAY-R12 design E30 it is taken %v, want %v: %s says %.500s", taken, want, last.path, mainOf(last).words)
	}
	last.saysNone(c.t, "PAY-R16", "went wrong")
	other := c.forYears(c.mia)
	page := mainOf(plainly(other.at("/plan")))
	page.saysNone(c.t, "design E7 for the other owner", couldNotBe)
	if !taken {
		page.saysNone(c.t, "design E7 nothing was chosen", beingAsked)
	}
	if !w.away {
		c.keepsWhatIsPaid("once it is chosen")
	}
	return taken, today
}

// then is what holds from the next 1st on: a plan, "start" for none.
func (w aMissingCell) then(taken bool) string {
	switch {
	case w.choice == toCancelNow && taken, w.noted == anEnd && !(w.choice == toKeepNow && taken):
		return "start"
	case w.noted == nothingNoted, w.choice == toKeepNow && taken:
		return "big"
	}
	return w.noted
}

// noThing is what there is where nothing is paid any more.
const noThing = ""

func monthOf(name, short string) []string {
	if sweepCosts[short] == 0 {
		return nil
	}
	return []string{fmt.Sprintf("%s %d", name, sweepCosts[short])}
}

// ---- in the middle of the month ----

// can is whether it can be chosen in the middle of a month.
func (w aMissingCell) can() bool {
	switch w.choice {
	case toCancelNow:
		return w.noted != anEnd
	case toKeepNow:
		return w.noted != nothingNoted
	case withAnother:
		return !w.away
	case withTheSame:
		return !w.away && !w.disputed() && w.state != withNoCard
	}
	return w.choice == isGivenBack
}

// comes is what it comes to in March.
func (w aMissingCell) comes(taken bool) whatComes {
	next := w.then(taken)
	goesOn := whatComes{there: sweepNames[next], paid: append([]string{"February 3300"}, monthOf("March", next)...)}
	switch {
	case w.choice == isGivenBack:
		return whatComes{paid: []string{"February 3300 back"}}
	case w.state == disputeWon:
		return goesOn
	case w.disputed():
		return whatComes{paid: []string{"February 3300"}} // which the bank has
	case taken && (w.choice == withAnother || w.choice == withTheSame && w.state == bankAsks):
		return goesOn
	}
	return whatComes{}
}

func (w aMissingCell) inTheMonth(t *testing.T) {
	c, ada := aMissingOne(t, utc(time.January, 22, 12, 0))
	customer, _ := c.beginsToPay(stripetest.Good, "big")
	switch w.state {
	case withNoCard:
		c.itIs(utc(time.January, 30, 12, 0))
		c.stripe.Removes(customer)
		c.takesOver()
	case bankAsks:
		c.paysNextWith(stripetest.Asks)
	case disputeWon, disputeLost, disputeOpen:
		c.paysNextWith(stripetest.Disputed)
	default:
		c.paysNextWith(stripetest.Refused)
	}
	c.turnsTo(utc(time.February, 1, 12, 0))
	if w.disputed() {
		c.picks(stripetest.Good) // for the months after it
	}
	switch w.noted {
	case anEnd:
		c.notes()
	case "tiny":
		c.notes("tiny")
	}
	at, days := utc(time.February, 1, 14, 0), []time.Time{}
	switch w.state {
	case onDaySeven:
		at = utc(time.February, 8, 10, 0) // an hour before the bank is asked again
	case onDayFourteen:
		c.goesTo(utc(time.February, 8, 12, 0))
		at = utc(time.February, 15, 10, 0) // and one before it is over
	case disputeWon, disputeLost, disputeOpen:
		at = utc(time.February, 3, 12, 0)
	}
	c.goesTo(at.Add(-10 * time.Minute))
	decides := map[string]string{disputeWon: "won", disputeLost: "lost"}[w.state]
	if w.choice == isGivenBack { // it was paid
		if w.disputed() {
			c.stripe.Decides(customer, decides)
			c.takesOver()
			decides = ""
		} else {
			page, back := c.toAnotherCard(ada)
			c.stripe.Picks(page, stripetest.Slow)
			c.comes(ada, back)
			c.settled()
		}
	}
	mended := func() {}
	if w.away {
		mended = c.nobodyAnswers()
	}
	c.itIs(at)
	taken, _ := w.chosenAt(c, ada, w.can(), true)
	c.settledButForStripe()
	c.itIs(at.Add(2 * time.Hour))
	mended()
	c.takesOver()
	c.settled()
	c.keepsWhatIsPaid("two hours later")
	if w.state == bankAsks && taken && w.choice == withTheSame {
		c.picks(stripetest.Good) // or the bank asks of March too
	}
	for _, day := range []int{5, 8, 15, 16} {
		if next := utc(time.February, day, 12, 30); next.After(c.now()) {
			days = append(days, next)
		}
	}
	for _, day := range append(days, utc(time.March, 1, 12, 0), utc(time.March, 2, 12, 0)) {
		c.goesTo(day)
		if day.Day() == 5 && decides != "" {
			c.stripe.Decides(customer, decides)
			c.takesOver()
			c.settled()
		}
		c.keepsWhatIsPaid("on " + day.Format("January 2"))
	}
	// 238 of the 744 hours of January were paid.
	w.cameTo(c, ada, append([]string{"January 1056"}, w.comes(taken).paid...), w.comes(taken))
}

// nobodyAnswers has nobody answer at Stripe from now on.
func (c *counter) nobodyAnswers() (mended func()) {
	c.t.Helper()
	mended = c.stripe.Breaks("* *", stripetest.Away)
	if err := c.behind.Look(c.t.Context(), c.acme); err == nil {
		c.t.Error("Stripe is away, and it was read")
	}
	return mended
}

// cameTo fails unless it is so in the end, here and at Stripe, and nobody hears of it again.
func (w aMissingCell) cameTo(c *counter, ada *visitor, paid []string, want whatComes) {
	t := c.t
	t.Helper()
	c.startsAgain(c.asBefore)
	c.takesOver()
	c.settled()
	c.is("PAY-R12 in the end Stripe has", c.saidThere(), want.there)
	c.is("PAY-R14 paid is", strings.Join(c.monthsPaid(), ", "), strings.Join(paid, ", "))
	if owed := c.owed(); len(owed) > 0 {
		t.Errorf("PAY-AC27 in the end %v is open", owed)
	}
	mainOf(c.agrees("PAY-R12 in the end", ada)).saysNone(t, "PAY-R12 in the end", beingAsked, couldNotBe)
	c.saysTheSame("in the end", ada)
	if a := ada.at("/forms"); warned(t, a) || isAboutADispute.MatchString(notices(a)) {
		t.Errorf("PAY-AC28 in the end there is a notice: %q", notices(a))
	}
	for who, n := range map[string]int{contact: want.told, c.ada.Username: want.told + 1, c.mia.Username: want.told + 1, c.jon.Username: 0} {
		says := []string{}
		for _, one := range lettersTo(c.letters, who) {
			says = append(says, one.Open(t).Subject)
		}
		if len(says) != n {
			t.Errorf("PAY-AC26 PAY-R16 %s has %d emails, want %d: %q", who, len(says), n, says)
		}
	}
}

// ---- over the next turn ----

// of is the moment of it as the other tables have it.
func (w aMissingCell) of() atTheTurn {
	if w.away {
		return atTheTurn{w.at, theFirst(13, 0)}
	}
	return atTheTurn{at: w.at}
}

func (w aMissingCell) began() string { return aCell{noted: w.noted}.began() }

// canOverTheTurn is can around a 1st, on which what was noted has come at midnight.
func (w aMissingCell) canOverTheTurn() (is, sure bool) {
	come := w.of().come()
	switch w.choice {
	case wantsBigger, wantsSmaller:
		return come && w.began() == "start" && !w.away, true
	case toCancelNow:
		return w.began() != "start", true
	case toKeepNow:
		return !come && w.noted != nothingNoted, true
	case withAnother:
		return !w.away, !come || w.began() != "start"
	}
	return w.choice == isGivenBack, true
}

// comesInApril is what it comes to.
func (w aMissingCell) comesInApril(taken bool, today int64) whatComes {
	began, on := w.began(), w.of()
	if taken && w.wish() != "" { // bought anew: until 10:00, and April with it or beside it
		out, days := whatComes{there: sweepNames[w.wish()]}, []int64{today}
		if !on.turned() && today < theLeast {
			days = []int64{today + sweepCosts[w.wish()]}
		} else if !on.turned() {
			days = append(days, sweepCosts[w.wish()])
		}
		for _, sum := range days {
			out.paid = append(out.paid, fmt.Sprintf("April %d", sum))
		}
		return out
	}
	noted := whatComes{there: sweepNames[began], paid: monthOf("April", began)}
	out := noted
	switch {
	case !taken || w.choice == withAnother:
	case w.choice == isGivenBack: // before its days are over, which is at 10:00 (T27 H3)
		if !on.turned() {
			out.there = noThing
			if out.paid = nil; w.away { // Stripe has taken it before we hear
				for _, one := range monthOf("April", began) {
					out.paid = append(out.paid, one+" back")
				}
			}
		}
	case on.heard().Before(theFirst(10, 0)):
		then := w.then(taken)
		out = whatComes{there: sweepNames[then], paid: monthOf("April", then)}
	case w.choice == toKeepNow: // it is over
		out.told = 1
	default:
		out.there += "; then nothing"
		if !on.turned() {
			out.told = 1
		}
	}
	// The two weeks end on April 3. One that is lost is March's money that went back when the bank took
	// it (T27 I4): the plan is over since then.
	if w.state == disputeOpen || w.state == disputeLost {
		out.there = noThing
		for n := range out.paid {
			out.paid[n] += " back"
		}
	}
	return out
}

// theLeast is the smallest sum in cents that Stripe takes by itself: a smaller one goes with the next.
const theLeast = 50

func (w aMissingCell) overTheNextTurn(t *testing.T) {
	c, ada := aMissingOne(t, at(2027, 3, 20, 12, 0))
	customer, _ := c.beginsToPay(stripetest.Disputed, "big")
	c.picks(stripetest.Good)
	switch w.noted {
	case anEnd:
		c.notes()
	case "tiny":
		c.notes("tiny")
	}
	c.itIs(at(2027, 3, 31, 23, 50))
	c.takesOver()
	decides := map[string]string{disputeWon: "won", disputeLost: "lost"}[w.state]
	if w.choice == isGivenBack {
		c.stripe.Decides(customer, decides)
		c.takesOver()
		c.settled()
		decides = ""
	}
	mended, taken, today := func() {}, false, int64(0)
	if w.away {
		mended = c.nobodyAnswers()
	}
	for _, now := range append(slices.Clone(sweepMoments), theFirst(13, 0), at(2027, 4, 2, 12, 0), at(2027, 4, 3, 13, 0), at(2027, 4, 5, 12, 0)) {
		c.itIs(now)
		if now.Equal(theFirst(13, 0)) {
			mended()
			c.takesOver()
			if decides != "" {
				c.stripe.Decides(customer, decides)
			}
		}
		if now.After(theFirst(10, 1)) {
			c.takesOver()
			c.behind.Round(t.Context())
			c.settled()
			c.keepsWhatIsPaid("on " + now.Format("January 2"))
			continue
		}
		if w.away {
			c.behind.LookAtStripe(t.Context())
		} else {
			c.takesOver()
		}
		when := "at " + now.Format("15:04")
		if !now.Before(theFirst(0, 0)) && !w.at.Before(now) { // nothing was chosen yet
			a := mainOf(plainly(ada.at("/plan")))
			a.saysNone(t, "design E9 "+when, "you keep the", "March 31")
			ofIt := isAboutADispute.MatchString(notices(ada.at("/forms")))
			if open := w.choice != isGivenBack && w.began() != "start"; ofIt != open {
				t.Errorf("design E32 %s a page says that it is disputed: %v, want %v", when, ofIt, open)
			}
		}
		if now.Equal(w.at) {
			is, sure := w.canOverTheTurn()
			taken, today = w.chosenAt(c, ada, is, sure)
			if !w.away {
				c.takesOver()
				c.settled()
			}
		}
	}
	want := w.comesInApril(taken, today)
	march := "March 1269" // 286 of the 744 hours
	if w.choice == isGivenBack {
		march += " back"
	}
	w.cameTo(c, ada, append([]string{march}, want.paid...), want)
}

// ---- the table ----

func missingCells() (all []aMissingCell) {
	for _, choice := range missingChoices {
		for _, state := range missingStates {
			for _, noted := range sweepNoted {
				for _, at := range missingMoments {
					for _, away := range []bool{false, true} {
						if one := (aMissingCell{choice, state, noted, at, away}); one.canBe() {
							all = append(all, one)
						}
					}
				}
			}
		}
	}
	return all
}

// kinds are the sides of a cell in the few that always run: what is missing, and when in the month.
func (w aMissingCell) kinds() []string {
	state, when := w.state, "in the month"
	if w.disputed() {
		state = "disputed"
	} else if strings.HasPrefix(state, "failed") {
		state = "failed"
	}
	if on := w.of(); !w.at.IsZero() {
		switch when = "the last minute"; {
		case on.turned():
			when = "it has turned at Stripe too"
		case on.come():
			when = "the first hours"
		}
	}
	noted := "noted " + w.noted
	if w.choice == toKeepNow && w.noted != nothingNoted && !w.of().come() {
		when += ", with something to keep"
	}
	if w.choice == isGivenBack && w.away && !w.at.IsZero() && !w.of().turned() {
		when += ", heard of in the next month"
	}
	return []string{w.choice, state, noted, when, fmt.Sprint("away ", w.away)}
}

// inPairs are as few of them as it takes for any two kinds that come together to meet, with each
// state and each moment among them.
func inPairs(all []aMissingCell) []aMissingCell {
	return support.InPairs(all, func(w aMissingCell) (sides, more []string) { return w.kinds(), []string{w.state, w.at.String()} })
}

func missingTable(t *testing.T, cells []aMissingCell) {
	t.Helper()
	for _, one := range cells {
		t.Run(one.called(), func(t *testing.T) {
			t.Parallel()
			if one.at.IsZero() {
				one.inTheMonth(t)
			} else {
				one.overTheNextTurn(t)
			}
		})
	}
}

// TestWhatIsChosenWhileAPaymentIsMissing is as much of the table as it takes for any two kinds to
// meet.
func TestWhatIsChosenWhileAPaymentIsMissing(t *testing.T) { // PAY-R12, PAY-R13, PAY-R14, PAY-AC26 to PAY-AC29, design E11, E22, E30, E32, E33
	t.Parallel()
	few := inPairs(missingCells())
	if len(few) < 28 { // each choice with each kind of trouble
		t.Errorf("%d cells run, want 28 at least", len(few))
	}
	missingTable(t, few)
}

// missingRest is the rest of it, for one of the two: Stripe is there, or away.
func missingRest(t *testing.T, away bool) []aMissingCell {
	t.Helper()
	all := missingCells()
	few := inPairs(all)
	rest := slices.DeleteFunc(slices.Clone(all), func(one aMissingCell) bool { return slices.Contains(few, one) })
	if len(rest)+len(few) != 824 {
		t.Errorf("the table has %d cells, want 824", len(rest)+len(few))
	}
	return slices.DeleteFunc(rest, func(one aMissingCell) bool { return one.away != away })
}

// The rest of it where Stripe is there, in even shares: each has a part of its own on GitHub
// (.github/workflows/test.yml).

func TestSlow_WhileAPaymentIsMissing_1(t *testing.T) { // PAY-R12, PAY-R13, PAY-R14, PAY-AC26 to PAY-AC29, design E11, E22, E30, E32, E33
	t.Parallel()
	missingTable(t, support.Share(missingRest(t, false), 1, 3))
}

func TestSlow_WhileAPaymentIsMissing_2(t *testing.T) { // PAY-R12, PAY-R13, PAY-R14, PAY-AC26 to PAY-AC29, design E11, E22, E30, E32, E33
	t.Parallel()
	missingTable(t, support.Share(missingRest(t, false), 2, 3))
}

func TestSlow_WhileAPaymentIsMissing_3(t *testing.T) { // PAY-R12, PAY-R13, PAY-R14, PAY-AC26 to PAY-AC29, design E11, E22, E30, E32, E33
	t.Parallel()
	missingTable(t, support.Share(missingRest(t, false), 3, 3))
}

// The rest of it where Stripe is away.

func TestSlow_WithStripeAwayWhileAPaymentIsMissing_1(t *testing.T) { // PAY-R12, PAY-R13, PAY-R14, PAY-AC26 to PAY-AC29, design E7, E11, E22, E30, E32
	t.Parallel()
	missingTable(t, support.Share(missingRest(t, true), 1, 3))
}

func TestSlow_WithStripeAwayWhileAPaymentIsMissing_2(t *testing.T) { // PAY-R12, PAY-R13, PAY-R14, PAY-AC26 to PAY-AC29, design E7, E11, E22, E30, E32
	t.Parallel()
	missingTable(t, support.Share(missingRest(t, true), 2, 3))
}

func TestSlow_WithStripeAwayWhileAPaymentIsMissing_3(t *testing.T) { // PAY-R12, PAY-R13, PAY-R14, PAY-AC26 to PAY-AC29, design E7, E11, E22, E30, E32
	t.Parallel()
	missingTable(t, support.Share(missingRest(t, true), 3, 3))
}
