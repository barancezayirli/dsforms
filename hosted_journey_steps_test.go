package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What can happen on a journey by chance (hosted_journey_test.go). Each step is one small function
// that picks by chance who does it to what, and gives nil where it can't be done now. A step of
// a page that is built later is one more of them, in chances and, where it can come while something
// else waits for Stripe, in whileHeld.

type accessUser = access.User

// deed is one step that was picked. Chance has no part in it any more once it is made.
type deed struct {
	name, says string
	do         func()
	after      func() // when it has ended, with no mishap
}

var chances = []struct {
	often int
	makes func(j *journey) *deed
	// likelier is how many times as often it comes as things are now, nil is once.
	likelier func(now state) int
}{
	{16, opensAWay, nil},
	{26, paysAtStripe, func(now state) int { return 1 + 2*now.waits }},
	{10, timePasses, func(now state) int { return 1 + 3*now.unseen + 2*now.ending }},
	{5, pressesAnOldTab, nil},
	{8, comesBack, nil},
	{5, leavesThePage, nil},
	{4, looksAtThePlan, nil},
	{4, theMonthTurns, func(now state) int { return 1 + 25*now.poor }},
	{4, theProgramStops, nil},
	{4, theProgramIsKilled, nil},
	{4, endsAtStripe, nil},
	{6, endsWithTheMonth, nil},
	{3, takesTheEndBack, nil},
	{3, getsMoneyBack, nil},
	{4, paysForAnother, func(now state) int { return 1 + 5*now.ending + 12*now.late }},
	{2, thePriceChanges, nil},
	{8, someWait, nil},
	{5, aCardThatWillBeRefused, func(now state) int { return 1 + 3*now.paid }},
	{2, aCardThatIsGood, nil},
	{4, stripeIsAway, func(now state) int { return 1 + 4*now.waits }},
	{6, stripeIsThereAgain, nil},
	{4, goesToTheCard, nil},
	{5, cancelsThePlan, func(now state) int { return 1 + 2*now.paid }},
	{4, keepsThePlan, func(now state) int { return 1 + 4*now.ending }},
	{2, asksForTheReceipts, nil},
	{5, addsEmail, nil},
	{4, stopsEmail, func(now state) int { return 1 + 5*now.mail }},
	{4, keepsEmail, func(now state) int { return 1 + 12*now.mailEnds }},
	{5, choosesAnother, func(now state) int { return 1 + now.paid }},
	{4, aCardWithQuestions, func(now state) int { return 1 + 2*now.paid }},
	{1, theCardIsTakenAway, nil},
	{8, putsItRight, func(now state) int { return 1 + 20*now.late }},
	{3, theBankDecides, func(now state) int { return 1 + 8*now.disputed }},
	{2, deletesIt, func(now state) int { return 1 + 2*now.ending }},
}

// state is what is going on: of how many organizations it is so now. By chance alone the steps that
// make something of it would hardly ever follow.
type state struct {
	waits  int // messages wait, and nothing is paid
	unseen int // messages wait, and a payment that nobody has seen has room for them
	ending int // it is paid, and ends with the month
	poor   int // the card will be refused
	late   int // the month isn't paid
	paid   int // it is paid and goes on, with a good card

	mail, mailEnds int // email is paid and goes on, or ends
	disputed       int // the bank has a payment back until it decides
}

func (j *journey) isGoingOn() (now state) {
	for id := range j.owners {
		alive := j.paidNow(id)
		if slices.Contains(slices.Collect(maps.Values(j.messages(id))), "waits") {
			if slices.ContainsFunc(alive, func(b bought) bool { return b.plan != "Start" }) {
				now.unseen++
			} else {
				now.waits++
			}
		}
		for _, b := range alive {
			if b.mailStops() {
				now.mailEnds++
			} else if b.mail {
				now.mail++
			}
			if slices.ContainsFunc(j.payments(id), func(p payment) bool { return p.of == b.id && p.taken() && p.bank != "lost" }) {
				now.disputed++
			}
			switch {
			case b.status == "past_due":
				now.late++
			case b.ends:
				now.ending++
			case j.poor[b.customer]:
				now.poor++
			default:
				now.paid++
			}
		}
	}
	return now
}

// whileHeld are those that can happen while a request to Stripe is held.
var whileHeld = []func(j *journey) *deed{opensAWay, pressesAnOldTab, paysAtStripe, comesBack, leavesThePage, looksAtThePlan, endsAtStripe, cancelsThePlan, keepsThePlan,
	addsEmail, stopsEmail, keepsEmail, choosesAnother, putsItRight, theBankDecides}

// mustHappen is what has to come in so many journeys: in enough of them all there is.
func mustHappen(journeys uint64) []string {
	if journeys < enoughForAll {
		return []string{"news", "news that is lost", "opens a way to pay", "pays at Stripe", "the round of the night", "time passes"}
	}
	all := []string{"news", "the round of the night", "news that is lost", "news that comes later", holds, stopped, killedAsks, killedKnows}
	for _, how := range troublesOfStripe {
		all = append(all, how)
	}
	for _, one := range []string{"opens a way to pay", "presses an old tab", "pays at Stripe", "comes back", "leaves the payment page", "looks at the plan", "time passes", "the month turns",
		"the program stops", "the program is killed", "ends it at Stripe", "ends it with the month", "takes the end back", "gets money back", "pays for another", "the price changes",
		"messages wait", "a card that will be refused", "a card that is good", "Stripe is away", "Stripe is there again",
		"goes to the card", "cancels the plan", "keeps the plan", "asks for the receipts", "adds email", "stops email", "keeps email", "chooses another plan",
		"a card with questions", "the card is taken away", "puts a payment right", "the bank decides", "deletes the organization",
		"came to: a payment that is put right", "came to: a payment that is confirmed at the bank", "came to: a payment that is missing, and is said", "came to: an email about a payment", "came to: an organization that is deleted",
		"came to: a plan that was cancelled here", "came to: a plan that was kept here", "came to: email that was stopped here", "came to: email that was kept here"} {
		all = append(all, one)
	}
	slices.Sort(all)
	return all
}

// next is a step by chance that can be done now.
func (j *journey) next() *deed {
	now, sum, often := j.isGoingOn(), 0, slices.Clone(j.often)
	for at, one := range chances {
		if one.likelier != nil {
			often[at] *= one.likelier(now)
		}
		sum += often[at]
	}
	for {
		n := j.chance.IntN(sum)
		for at, one := range chances {
			if n -= often[at]; n < 0 {
				if d := one.makes(j); d != nil {
					return d
				}
				break
			}
		}
	}
}

func (j *journey) box2() string { return j.two.box }

func (j *journey) organization() string {
	if j.owners[j.mostly] != nil && j.likely(80) {
		return j.mostly
	}
	return picks(j, slices.DeleteFunc([]string{j.acme, j.box2()}, func(id string) bool { return j.owners[id] == nil }))
}

// ---- on our pages ----

// sees asks for a page and holds what it says against what Stripe has. ok is false where there is
// no page: the program has just ended.
func (j *journey) shows(id string, v *visitor, path string) (a answer, ok bool) {
	w := j.wire
	a = v.get(path)
	for n := 0; a.to != "" && !strings.Contains(a.to, "://"); n++ {
		if n == 6 {
			j.t.Errorf("the browser is sent on and on, now to %q", a.to)
			return a, false
		}
		a = v.get(a.to)
	}
	if w.isDead() || j.work.Stopped() || a.status == http.StatusNotFound && !j.isThere(id) {
		return a, false
	}
	if a.status != http.StatusOK {
		j.t.Errorf("PAY-R16 %s answers %d", a.path, a.status)
		return a, false
	}
	a = plainly(a)
	j.saysTrue(id, a)
	return a, true
}

func opensAWay(j *journey) *deed {
	id := j.organization()
	if j.alive(id) != nil && j.likely(70) {
		return nil // there is no way to pay for whoever pays, but for one that is just open
	}
	by, short := picks(j, j.owners[id]), picks(j, []string{"small", "big"})
	var extras []string
	if j.likely(30) {
		extras = []string{"mail"}
	}
	presses := j.likely(90) // else the page stays open in a tab
	return &deed{name: "opens a way to pay", says: fmt.Sprintf("%s wants %s %v for %s", by.name, short, extras, j.called(id)), do: func() {
		v := by.as()
		page, ok := j.shows(id, v, v.root+"/admin"+j.payFor(short))
		if !ok {
			return // it can't be opened now
		}
		if page.buttonOf(goOn) == nil { // a plan is paid already
			if len(j.hasNow(id)) == 0 && j.has(id) == onStart {
				j.t.Errorf("PAY-AC7 %s is on Start and pays for nothing, and whoever wants %s is led to %s: %.600s", j.called(id), short, page.path, mainOf(page).words)
			}
			return
		}
		path, form := j.ticks(v, page, goOn, extras...)
		one := j.staysOpen(id, by, page, path, form)
		if extras != nil {
			one.sum = -1 // the sum there is of the plan alone
		}
		if presses {
			j.press(id, v, one)
		}
	}}
}

// staysOpen keeps the page of one price before a payment in a tab, with the sum of today on it.
func (j *journey) staysOpen(id string, by who, page answer, path string, form url.Values) openTab {
	cents := func(row string) int64 {
		sum, _, _ := strings.Cut(page.said(j.t, row), ",")
		return centsIn(j.t, strings.TrimPrefix(sum, "$"))
	}
	now := j.now().UTC().Truncate(time.Second)
	one := openTab{by: by, path: path, form: form, sum: cents("Today"), half: stripetest.HalfACent(cents("Every month"), now, pay.NextPayment(now))}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.tabs[id] = append(j.tabs[id], one)
	return one
}

func pressesAnOldTab(j *journey) *deed {
	id := j.organization()
	if len(j.tabs[id]) == 0 {
		return nil
	}
	one := picks(j, j.tabs[id])
	one.sum = -1
	return &deed{name: "presses an old tab", says: fmt.Sprintf("%s presses the button of an old tab for %s", one.by.name, j.called(id)), do: func() {
		j.mu.Lock()
		delete(j.wished, id) // to add what is about to stop keeps it
		j.mu.Unlock()
		j.press(id, one.by.as(), one)
	}}
}

// sends sends a form, and gives the page of ours at the end or one of Stripe's as the answer names
// it. ok is false where there is none.
func (j *journey) sends(id string, v *visitor, path string, form url.Values) (a answer, ok bool) {
	a = v.post(path, form)
	switch {
	case j.wire.isDead() || j.work.Stopped():
		return a, false
	case strings.Contains(a.to, "://"):
		return a, true
	case a.to != "":
		return j.shows(id, v, a.to)
	case a.status != http.StatusOK:
		j.t.Errorf("PAY-R16 the button behind %s answers %d", path, a.status)
		return a, false
	}
	a = plainly(a)
	j.saysTrue(id, a)
	return a, true
}

// press sends a form, and keeps the payment page that it leads to.
func (j *journey) press(id string, v *visitor, one openTab) {
	a, ok := j.sends(id, v, one.path, one.form)
	if !ok || !strings.Contains(a.to, "/c/") {
		return
	}
	p := j.ofStripe("the button for "+j.called(id), a)
	most := one.sum
	if one.half {
		most++
	}
	if one.sum >= 0 && p.Cents > most {
		j.t.Errorf("PAY-R9 the page says %d today, and the payment page asks for %d", one.sum, p.Cents)
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if !slices.ContainsFunc(j.ways[id], func(was page) bool { return was.ID == p.ID }) {
		j.ways[id] = append(j.ways[id], p)
	}
}

// comesTo follows a link of Stripe's back to us.
func (j *journey) comesTo(id string, by who, link string) {
	at, here := strings.CutPrefix(link, j.site)
	if !here || !strings.HasPrefix(at, rootOf(id)+"/admin/plan") {
		j.t.Errorf("design §3 the payment page of %s leads back to %q", j.called(id), link)
		return
	}
	j.shows(id, by.as(), at)
}

func comesBack(j *journey) *deed {
	id := j.organization()
	if len(j.ways[id]) == 0 {
		return nil
	}
	by, p := picks(j, j.owners[id]), picks(j, j.ways[id])
	return &deed{name: "comes back", says: fmt.Sprintf("%s is led back to %s", by.name, j.called(id)), do: func() { j.comesTo(id, by, p.Back) }}
}

func leavesThePage(j *journey) *deed {
	id := j.organization()
	if len(j.ways[id]) == 0 {
		return nil
	}
	by, p := picks(j, j.owners[id]), picks(j, j.ways[id])
	return &deed{name: "leaves the payment page", says: fmt.Sprintf("%s leaves the payment page of %s", by.name, j.called(id)), do: func() { j.comesTo(id, by, p.Left) }}
}

func looksAtThePlan(j *journey) *deed {
	id := j.organization()
	by, at := picks(j, j.owners[id]), picks(j, []string{"/plan", thePlans, billingAt})
	return &deed{name: "looks at the plan", says: fmt.Sprintf("%s opens %s of %s", by.name, at, j.called(id)), do: func() { v := by.as(); j.shows(id, v, v.root+"/admin"+at) }}
}

// onThePage is a press on the page of payment and invoices, and what follows on the page it leads to.
// It is nothing where the page doesn't open or has no such button.
func onThePage(j *journey, name, says, button string, then func(id string, v *visitor, a answer)) *deed {
	id := j.organization()
	if j.alive(id) == nil {
		return nil
	}
	by := picks(j, j.owners[id])
	return &deed{name: name, says: fmt.Sprintf(says, by.name, j.called(id)), do: func() {
		v := by.as()
		page, ok := j.shows(id, v, v.root+"/admin"+billingAt)
		if !ok || page.buttonOf(button) == nil {
			return
		}
		path, form := v.fills(page, button, nil)
		if a, ok := j.sends(id, v, path, form); ok {
			then(id, v, a)
		}
	}}
}

// goesToTheCard is another card, by our page, and mostly the way back from Stripe's.
func goesToTheCard(j *journey) *deed {
	card, back := picks(j, []stripetest.Card{stripetest.Good, stripetest.Good, stripetest.Slow, stripetest.Refused}), j.likely(80)
	return onThePage(j, "goes to the card", "%s goes from the page of payment of %s to the card, for "+string(card), changeCard, func(id string, v *visitor, a answer) {
		if !strings.Contains(a.to, "/p/") {
			return // it doesn't open now, which the page says
		}
		link := j.picksAndLeads(id, a.to, card)
		if !back {
			return
		}
		if !strings.HasPrefix(link, v.root+"/admin"+billingAt) {
			j.t.Errorf("PAY-AC24 the page of the card of %s leads back to %q", j.called(id), link)
			return
		}
		page, ok := j.shows(id, v, link)
		if ok && !j.wire.wentWrong() && len(j.hasNow(id)) == 1 && !strings.HasSuffix(page.said(j.t, "Card"), "ending in "+string(card)) {
			j.t.Errorf("PAY-AC24 back from Stripe with card %s the page of %s has %q", card, j.called(id), page.said(j.t, "Card"))
		}
	})
}

// picksAndLeads chooses a card at the page of Stripe that one of ours just led to, and says where that
// leads back to.
func (j *journey) picksAndLeads(id, page string, card stripetest.Card) (link string) {
	customer := ""
	for _, one := range j.stripe.Asked() { // the last one is this page
		if to, ours := strings.CutPrefix(one.Form.Get("return_url"), j.site); ours && strings.HasPrefix(to, rootOf(id)+"/") {
			customer, link = one.Form.Get("customer"), to
		}
	}
	j.picksAt(page, customer, card)
	return link
}

// picksAt chooses a card at Stripe's page of it.
func (j *journey) picksAt(page, customer string, card stripetest.Card) {
	j.stripe.Picks(page, card)
	j.mu.Lock()
	defer j.mu.Unlock()
	j.poor[customer] = card != stripetest.Good && card != stripetest.Slow
}

// cancelsThePlan says yes to the question too.
func cancelsThePlan(j *journey) *deed {
	return onThePage(j, "cancels the plan", "%s cancels the plan of %s", cancelPlan, func(id string, v *visitor, asked answer) {
		if asked.buttonOf(cancelPlan) == nil {
			return // somebody else was quicker
		}
		j.wishes(id, thePlan, true, func() (answer, bool) {
			path, form := v.fills(asked, cancelPlan, nil)
			return j.sends(id, v, path, form)
		})
	})
}

func keepsThePlan(j *journey) *deed {
	id := j.organization()
	if one := j.alive(id); one == nil || !one.ends {
		return nil
	}
	by := picks(j, j.owners[id])
	return &deed{name: "keeps the plan", says: fmt.Sprintf("%s keeps the plan of %s", by.name, j.called(id)), do: func() {
		v := by.as()
		page, ok := j.shows(id, v, v.root+"/admin"+billingAt)
		if !ok || page.buttonOf(keepPlan) == nil {
			return
		}
		j.wishes(id, thePlan, false, func() (answer, bool) {
			path, form := v.fills(page, keepPlan, nil)
			return j.sends(id, v, path, form)
		})
	}}
}

func asksForTheReceipts(j *journey) *deed {
	return onThePage(j, "asks for the receipts", "%s has the receipts of %s sent to them", sendToMe, func(string, *visitor, answer) {})
}

// ofEmail is the row of the extra on the page of the plan, where there is one.
func (j *journey) ofEmail(page answer) (row answer, there bool) {
	if !strings.Contains(page.body, `data-extra="`+j.product["mail"]+`"`) {
		return row, false
	}
	return page.rowOf(j.t, "Email"), true
}

// addsEmail alone, by the payment page, or at once beside what is paid.
func addsEmail(j *journey) *deed {
	id := j.organization()
	by := picks(j, j.owners[id])
	return &deed{name: "adds email", says: fmt.Sprintf("%s wants email for %s", by.name, j.called(id)), do: func() {
		v := by.as()
		page, ok := j.shows(id, v, v.root+"/admin"+j.extraAt("mail"))
		if !ok {
			return
		}
		if page.buttonOf(goOn) == nil {
			j.takesAtOnce(id, v, page, addFor, emailIsOn)
			return
		}
		path, form := v.fills(page, goOn, nil)
		j.press(id, v, j.staysOpen(id, by, page, path, form))
	}}
}

// takesAtOnce presses the button that begins so and names a sum: that sum is taken once, or none.
// Where the page after it has these words, it was.
func (j *journey) takesAtOnce(id string, v *visitor, page answer, begins, done string) {
	at := slices.IndexFunc(buttonsOf(page), func(one string) bool { return strings.HasPrefix(one, begins) })
	if at < 0 {
		return // it can't be chosen now
	}
	button := buttonsOf(page)[at]
	named, had := centsIn(j.t, strings.TrimPrefix(button, begins+"$")), map[string]bool{}
	for _, p := range j.payments(id) {
		had[p.charge] = true
	}
	j.wishes(id, theRest, false, func() (answer, bool) {
		path, form := v.fills(page, button, nil)
		a, ok := j.sends(id, v, path, form)
		if !ok || j.wire.wentWrong() { // or something else was paid meanwhile
			return a, ok
		}
		var more []int64
		for _, p := range j.payments(id) {
			if !had[p.charge] {
				more = append(more, p.sum)
			}
		}
		if len(more) > 1 || len(more) == 1 && more[0] != named || strings.Contains(a.words, done) && len(more) == 0 && named >= 50 {
			j.t.Errorf("PAY-AC13, PAY-AC16 the button of %s was %q, and there was taken %v: %.300s", j.called(id), button, more, mainOf(a).words)
		}
		return a, ok
	})
}

// stopsEmail says yes to the question too.
func stopsEmail(j *journey) *deed { return pressesEmail(j, "stops email", stopsIt, true) }

func keepsEmail(j *journey) *deed { return pressesEmail(j, "keeps email", keepsIt, false) }

func pressesEmail(j *journey, name, button string, stops bool) *deed {
	id := j.organization()
	if one := j.alive(id); one == nil || !one.mail || one.mailStops() == stops {
		return nil
	}
	by := picks(j, j.owners[id])
	return &deed{name: name, says: fmt.Sprintf("%s %s of %s", by.name, name, j.called(id)), do: func() {
		v := by.as()
		page, ok := j.shows(id, v, v.root+"/admin/plan")
		if !ok {
			return
		}
		if row, there := j.ofEmail(page); !there || row.buttonOf(button) == nil {
			return
		} else {
			page = row
		}
		if stops {
			path, form := v.fills(page, button, nil)
			if page, ok = j.sends(id, v, path, form); !ok {
				return
			}
			at := slices.IndexFunc(buttonsOf(mainOf(page)), func(one string) bool { return strings.HasPrefix(one, "Stop ") })
			if at < 0 {
				return // somebody else was quicker
			}
			button = buttonsOf(mainOf(page))[at]
		}
		j.wishes(id, theEmail, stops, func() (answer, bool) {
			path, form := v.fills(page, button, nil)
			return j.sends(id, v, path, form)
		})
	}}
}

// choosesAnother is a bigger plan at once, or a smaller one for the 1st.
func choosesAnother(j *journey) *deed {
	id, short := j.organization(), picks(j, []string{"small", "big"})
	if j.alive(id) == nil {
		return nil
	}
	by := picks(j, j.owners[id])
	return &deed{name: "chooses another plan", says: fmt.Sprintf("%s chooses %s for %s", by.name, short, j.called(id)), do: func() {
		v := by.as()
		page, ok := j.shows(id, v, v.root+"/admin"+j.payFor(short))
		if !ok {
			return
		}
		for _, one := range buttonsOf(page) {
			if strings.HasPrefix(one, "Go down ") {
				j.wishes(id, theRest, false, func() (answer, bool) {
					path, form := v.fills(page, one, nil)
					return j.sends(id, v, path, form)
				})
				return
			}
		}
		j.takesAtOnce(id, v, page, upgradeFor, " plan now.")
	}}
}

// What a press is about: theRest is what changes the plan or adds to it.
const (
	thePlan = iota
	theEmail
	theRest
)

// wish is what the page said after somebody had cancelled or kept a plan, or stopped or kept email.
type wish struct {
	of    string // the subscription
	at    time.Time
	about int
	ends  bool
}

// itDidNot are the words with which a page says that such a press did nothing.
var itDidNot = []string{"could not be", "Your new month has begun", "Your plan has ended", "payment is missing"}

// saysOfIt is what a page says of the plan or of email: that it ends, or that it goes on.
func (j *journey) saysOfIt(about int, a answer) (ends, goesOn bool) {
	if about == thePlan {
		return strings.Contains(a.words, "Your plan ends on"), a.buttonOf(cancelPlan) != nil
	}
	row, there := j.ofEmail(a)
	return there && row.buttonOf(keepsIt) != nil, there && row.buttonOf(stopsIt) != nil
}

// wishes notes what the page says after a press, where that is certain: no other press about what is
// paid was under way, and one subscription was there. The page has it as they wished, or says why not.
func (j *journey) wishes(id string, about int, ends bool, press func() (answer, bool)) {
	j.mu.Lock()
	alone := j.pressing[id] == 0
	j.pressing[id]++
	j.presses[id]++
	mine := j.presses[id]
	delete(j.wished, id)
	j.pressed[id] = true
	j.mu.Unlock()
	a, ok := press()
	now := j.paidNow(id)
	j.mu.Lock()
	defer j.mu.Unlock()
	j.pressing[id]--
	if !ok || !alone || about == theRest || mine != j.presses[id] || len(now) != 1 {
		return
	}
	over, goesOn := j.saysOfIt(about, a)
	if over == goesOn || over != ends && strings.Contains(a.words, beingAsked) {
		return // the page doesn't say yet what became of it
	}
	j.wished[id] = wish{of: now[0].id, at: j.now(), about: about, ends: over}
	if over != ends && !slices.ContainsFunc(itDidNot, func(words string) bool { return strings.Contains(a.words, words) }) {
		j.t.Errorf("PAY-AC25, PAY-AC16 somebody at %s wished that %s ends: %v; the page after it has the other, and doesn't say why: %.500s",
			j.called(id), []string{"the plan", "email"}[about], ends, mainOf(a).words)
	}
}

// ---- at Stripe ----

// paysAtStripe is a card on any payment page that somebody was ever led to, the last most of all.
func paysAtStripe(j *journey) *deed {
	id := j.organization()
	for _, one := range []string{j.acme, j.box2()} { // a page that was open as it was deleted
		if !j.gone[one].IsZero() && len(j.ways[one]) > 0 && j.likely(30) {
			id = one
		}
	}
	all := j.ways[id]
	if len(all) == 0 {
		return nil
	}
	p := all[len(all)-1]
	if j.likely(25) {
		p = picks(j, all)
	}
	card := stripetest.Good
	if j.likely(35) {
		card = picks(j, []stripetest.Card{stripetest.Refused, stripetest.Poor, stripetest.Asks, stripetest.ByLink, stripetest.Slow, stripetest.Disputed})
	}
	by, back := who{name: "somebody"}, j.owners[id] != nil && j.likely(70)
	if back {
		by = picks(j, j.owners[id])
	}
	paid := false
	return &deed{name: "pays at Stripe", says: fmt.Sprintf("%s pays %d for %s with card %s", by.name, p.Cents, j.called(id), card), do: func() {
		paid = j.stripe.Pays(p.URL, card) == nil
	}, after: func() {
		if paid && back {
			j.says("and is led back")
			j.acts("comes back", func() { j.comesTo(id, by, p.Back) }, j.aMishap(40), j.meanwhile())
		}
	}}
}

// alive is one of the subscriptions of an organization that go on, by chance, or nil.
func (j *journey) alive(id string) *bought {
	all := slices.DeleteFunc(j.bought(id), func(b bought) bool { return !b.ended.IsZero() })
	if len(all) == 0 {
		return nil
	}
	one := picks(j, all)
	return &one
}

func endsAtStripe(j *journey) *deed {
	id := j.organization()
	one := j.alive(id)
	if one == nil {
		return nil
	}
	return &deed{name: "ends it at Stripe", says: "the subscription of " + j.called(id) + " is ended at Stripe", do: func() {
		j.mu.Lock()
		j.ended[one.id] = true
		j.mu.Unlock()
		j.stripe.Does("DELETE", "subscriptions/"+one.id) // or somebody else was quicker
	}}
}

func endsWithTheMonth(j *journey) *deed {
	id := j.organization()
	one := j.alive(id)
	if one == nil || one.ends || one.scheduled { // over a schedule Stripe takes no end in this way
		return nil
	}
	return &deed{name: "ends it with the month", says: "at Link the customer of " + j.called(id) + " cancels for the end of the month", do: func() {
		j.mu.Lock()
		j.ended[one.id] = true
		delete(j.wished, id)
		j.mu.Unlock()
		j.inStripe("POST", "subscriptions/"+one.id, "cancel_at_period_end", "true")
	}}
}

func takesTheEndBack(j *journey) *deed {
	id := j.organization()
	one := j.alive(id)
	if one == nil || !one.ends {
		return nil
	}
	return &deed{name: "takes the end back", says: "at Link the customer of " + j.called(id) + " goes on after all", do: func() {
		j.mu.Lock()
		delete(j.ended, one.id)
		delete(j.wished, id)
		j.mu.Unlock()
		j.inStripe("POST", "subscriptions/"+one.id, "cancel_at_period_end", "false")
	}}
}

// getsMoneyBack is a part of the last payment, or all of it, that somebody at Stripe gives back.
func getsMoneyBack(j *journey) *deed {
	id := j.organization()
	all := slices.DeleteFunc(j.payments(id), func(p payment) bool { return p.back > 0 || p.sum < 4 || p.taken() })
	if len(all) == 0 {
		return nil
	}
	one, part := all[len(all)-1], int64(0)
	if part = one.sum / 3; j.likely(40) {
		part = one.sum
	}
	return &deed{name: "gets money back", says: fmt.Sprintf("at Stripe %d of the %d of %s are given back", part, one.sum, j.called(id)), do: func() {
		j.byHand[one.charge] += part
		j.backAt[one.charge] = j.now()
		j.inStripe("POST", "refunds", "charge", one.charge, "amount", fmt.Sprint(part))
	}}
}

// paysForAnother is a subscription that begins beside whatever there is, for the customer that is
// there or for a new one: a page of ours that was open since before, or somebody who works at
// Stripe and makes one for the owner who calls. Half of them end with the month at once.
func paysForAnother(j *journey) *deed {
	id, short := j.organization(), picks(j, []string{"small", "big"})
	all := j.bought(id)
	same, ends := len(all) > 0 && j.likely(60), j.likely(40)
	j.asides++
	key := fmt.Sprint("aside-", j.asides)
	says := fmt.Sprintf("a subscription to %s is made at Stripe for %s, for the same customer %v", short, j.called(id), same)
	if ends {
		says += ", which ends with the month"
	}
	return &deed{name: "pays for another", says: says, do: func() {
		one := ""
		if same {
			page, err := j.aside.Checkout(j.t.Context(), key, pay.Order{Customer: all[len(all)-1].customer, Organization: id, Prices: []string{j.price[short]},
				Back: "https://forms.example/back", Left: "https://forms.example/left"})
			j.must(err)
			j.must(j.stripe.Pays(page.URL, stripetest.Good))
			one = fmt.Sprint(j.inStripe("GET", "checkout/sessions/"+page.ID)["subscription"])
		} else {
			_, one = j.stripe.Bought(id, stripetest.Good, j.price[short])
		}
		j.mu.Lock()
		j.madeThere[one] = true
		j.mu.Unlock()
		if ends {
			j.mu.Lock()
			j.ended[one] = true
			j.mu.Unlock()
			j.inStripe("POST", "subscriptions/"+one, "cancel_at_period_end", "true")
		}
	}}
}

// takesCard is another card for whatever the customer pays from now on.
func takesCard(j *journey, name string, cards ...stripetest.Card) *deed {
	id := j.organization()
	one := j.alive(id)
	if one == nil {
		return nil
	}
	card := picks(j, cards)
	return &deed{name: name, says: fmt.Sprintf("the customer of %s pays with card %s from now on", j.called(id), card), do: func() {
		page, err := j.aside.CardPage(j.t.Context(), one.customer, "https://forms.example/back")
		j.must(err)
		j.picksAt(page, one.customer, card)
	}}
}

func aCardThatWillBeRefused(j *journey) *deed {
	return takesCard(j, "a card that will be refused", stripetest.Refused, stripetest.Poor)
}

// aCardWithQuestions is one of which the bank wants each payment confirmed, or takes it back until it
// has decided.
func aCardWithQuestions(j *journey) *deed {
	return takesCard(j, "a card with questions", stripetest.Asks, stripetest.Disputed)
}

func theCardIsTakenAway(j *journey) *deed {
	id := j.organization()
	one := j.alive(id)
	if one == nil {
		return nil
	}
	return &deed{name: "the card is taken away", says: "the customer of " + j.called(id) + " has no card any more", do: func() {
		j.stripe.Removes(one.customer)
		j.mu.Lock()
		defer j.mu.Unlock()
		j.poor[one.customer] = true
	}}
}

// theBankDecides one of the disputes of an organization, for its customer or against them.
func theBankDecides(j *journey) *deed {
	id := j.organization()
	all := slices.DeleteFunc(j.payments(id), func(p payment) bool { return !p.taken() || p.bank == "lost" })
	if len(all) == 0 {
		return nil
	}
	one, how, says := picks(j, all), "losing_evidence", "lost"
	if j.likely(50) {
		how, says = "winning_evidence", "won"
	}
	return &deed{name: "the bank decides", says: fmt.Sprintf("the dispute of %d of %s is %s", one.sum, j.called(id), says), do: func() {
		j.mu.Lock()
		j.decided[one.charge] = j.now()
		j.mu.Unlock()
		for _, row := range j.inStripe("GET", "disputes", "limit", "100")["data"].([]any) {
			if is := row.(map[string]any); is["charge"] == one.charge {
				j.inStripe("POST", "disputes/"+is["id"].(string), "evidence[uncategorized_text]", how)
			}
		}
	}}
}

// putsItRight is an owner on the page of a payment that is missing: the same card again, another
// one, or what the bank wants confirmed. Where the page after it says that it is received, it is.
func putsItRight(j *journey) *deed {
	id := ""
	for _, one := range []string{j.acme, j.box2()} { // in the same order each time
		if j.owners[one] == nil {
			continue
		}
		if is := j.alive(one); is != nil && slices.ContainsFunc(j.months(*is), func(m month) bool { return m.state == "open" }) {
			id = one
		}
	}
	if id == "" {
		return nil
	}
	by, which := picks(j, j.owners[id]), j.chance.IntN(4) // half of them have another card
	card, back := picks(j, []stripetest.Card{stripetest.Good, stripetest.Good, stripetest.Good, stripetest.Slow, stripetest.Refused, stripetest.Asks}), j.likely(75)
	says := fmt.Sprintf("%s wants to pay what is missing of %s, if with another card with %s", by.name, j.called(id), card)
	return &deed{name: "puts a payment right", says: says, do: func() {
		v := by.as()
		page, ok := j.shows(id, v, v.root+"/admin"+fixAt)
		if !ok {
			return
		}
		offers := slices.DeleteFunc([]string{anotherCard, sameCard, confirmIt}, func(one string) bool { return page.buttonOf(one) == nil })
		if len(offers) == 0 {
			return // it was paid or ended meanwhile, or the service hasn't heard of it yet
		}
		button := offers[which%len(offers)]
		j.says("  the page has %q, and they press %q", offers, button)
		path, form := v.fills(page, button, nil)
		a, ok := j.sends(id, v, path, form)
		switch {
		case !ok:
			return
		case strings.Contains(a.to, "/i/"):
			if err := j.stripe.Pays(a.to, ""); err == nil { // or somebody else was quicker
				j.mu.Lock()
				defer j.mu.Unlock()
				j.done["came to: a payment that is confirmed at the bank"]++
			}
			return
		case strings.Contains(a.to, "/p/"):
			link := j.picksAndLeads(id, a.to, card)
			if !back {
				return
			}
			if !strings.HasPrefix(link, v.root+"/admin"+fixAt) {
				j.t.Errorf("design E11 the page of the card of %s leads back to %q", j.called(id), link)
				return
			}
			if a, ok = j.shows(id, v, link); !ok {
				return
			}
		}
		if !strings.Contains(a.words, itWasReceived) {
			return
		}
		j.mu.Lock()
		j.done["came to: a payment that is put right"]++
		j.mu.Unlock()
		if one := j.paidNow(id); len(one) == 1 && len(j.missing(id, one[0])) > 0 {
			j.t.Errorf("PAY-AC28 %s reads %q, and a payment is missing since %v:\n%s", j.called(id), itWasReceived, j.missing(id, one[0]), j.listed(id))
		}
	}}
}

// deletesIt is an owner who types the name. Only where nothing is paid that goes on does it go, and
// one of the two stays, so that there is somebody to go on with.
func deletesIt(j *journey) *deed {
	id := j.organization()
	if len(j.owners) < 2 {
		return nil
	}
	by := picks(j, j.owners[id])
	return &deed{name: "deletes the organization", says: fmt.Sprintf("%s wants %s deleted", by.name, j.called(id)), do: func() {
		v := by.as()
		page, ok := j.shows(id, v, v.root+dataPage)
		if !ok {
			return
		}
		if page, ok = j.shows(id, v, page.link(j.t, removeIt)); !ok || page.buttonOf(removeAll) == nil {
			return // something is paid that goes on
		}
		path, form := v.typesName(page, j.names[id])
		stands, err := j.main.Standing(id)
		j.must(err)
		j.mu.Lock()
		j.knew[stands.Subscription] = true
		j.mu.Unlock()
		a := v.post(path, form)
		if !j.wire.isDead() && !j.work.Stopped() && a.status != http.StatusFound && a.status != http.StatusSeeOther && a.status != http.StatusOK {
			j.t.Errorf("PAY-AC36 the button to delete %s answers %d", j.called(id), a.status)
		}
	}}
}

func aCardThatIsGood(j *journey) *deed {
	return takesCard(j, "a card that is good", stripetest.Good)
}

// someWait are some over the limit of the first plan, which came about a month ago: their last
// day is over in one of the next nights. Whoever has paid has none that wait.
func someWait(j *journey) *deed {
	id := j.organization()
	if j.alive(id) != nil || len(j.messages(id)) > 0 {
		return nil
	}
	j.waited++
	mark := map[string]string{j.acme: "zz-acme", j.box2(): "zz-box"}[id]
	came := j.now().AddDate(0, 0, -29-j.chance.IntN(4))
	called := fmt.Sprint(mark, "-late", j.waited)
	return &deed{name: "messages wait", says: fmt.Sprintf("three messages of %s wait since %s", j.called(id), came.UTC().Format("January 2")), do: func() {
		j.waitsAt(id, came, called, mark+"-f", "", 3)
	}}
}

// messages are those of someWait that are there, and whether each waits or is in.
func (j *journey) messages(id string) map[string]string {
	out := map[string]string{}
	j.in(id, func(s *store.Store) {
		rows, err := s.DB().Query("SELECT id, is_held FROM submissions WHERE id LIKE '%-late%'")
		j.must(err)
		defer rows.Close()
		for rows.Next() {
			var id string
			var state int
			j.must(rows.Scan(&id, &state))
			out[id] = map[int]string{0: "in", 1: "held", 2: "waits"}[state]
		}
		j.must(rows.Err())
	})
	return out
}

// stripeIsAway from now on, or has too much to do, until it is there again.
func stripeIsAway(j *journey) *deed {
	if j.away != 0 {
		return nil
	}
	how := picks(j, []stripetest.Trouble{stripetest.Away, stripetest.Fails, stripetest.Busy, stripetest.Never})
	return &deed{name: "Stripe is away", says: "Stripe gives nothing but this from now on: " + troublesOfStripe[how], do: func() {}, after: func() { j.away = how }}
}

func stripeIsThereAgain(j *journey) *deed {
	if j.away == 0 {
		return nil
	}
	return &deed{name: "Stripe is there again", says: "Stripe answers again", do: func() {}, after: func() { j.away = 0 }}
}

func thePriceChanges(j *journey) *deed {
	short, cents := picks(j, []string{"small", "big"}), 900+j.chance.IntN(3000)
	return &deed{name: "the price changes", says: fmt.Sprintf("%s costs %d from now on", short, cents), do: func() { j.costs(short, cents) }}
}

// ---- time, and the program ----

// aWhile is some minutes, hours or days.
func (j *journey) aWhile() time.Duration {
	switch j.chance.IntN(5) {
	case 0:
		return time.Duration(1+j.chance.IntN(50)) * time.Minute
	case 1, 2:
		return time.Duration(1+j.chance.IntN(20)) * time.Hour
	}
	return time.Duration(1+j.chance.IntN(6))*24*time.Hour + time.Duration(j.chance.IntN(600))*time.Minute
}

func timePasses(j *journey) *deed {
	d := j.aWhile()
	return &deed{name: "time passes", says: d.String() + " pass", do: func() {}, after: func() { j.passes(d) }}
}

// theMonthTurns lets the days go by up to somewhere around the 1st.
func theMonthTurns(j *journey) *deed {
	now := j.now().UTC()
	at := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(j.chance.IntN(20*60)-120) * time.Minute)
	if !at.After(now) {
		return nil
	}
	return &deed{name: "the month turns", says: "it goes on to " + at.Format("January 2 15:04"), do: func() {}, after: func() { j.passes(at.Sub(j.now())) }}
}

func theProgramStops(j *journey) *deed {
	return &deed{name: "the program stops", says: "the program is stopped and started", do: func() {}, after: func() { j.startsAgain(j.setUp); j.starts2() }}
}

func theProgramIsKilled(j *journey) *deed {
	return &deed{name: "the program is killed", says: "the program is killed and started", do: func() { j.wire.dies() }}
}
