package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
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
}{
	{30, opensAWay},
	{8, pressesAnOldTab},
	{26, paysAtStripe},
	{12, comesBack},
	{5, leavesThePage},
	{6, looksAtThePlan},
	{10, timePasses},
	{4, theMonthTurns},
	{4, theProgramStops},
	{4, theProgramIsKilled},
	{4, endsAtStripe},
	{4, endsWithTheMonth},
	{3, takesTheEndBack},
	{3, getsMoneyBack},
	{2, paysForAnother},
	{2, thePriceChanges},
}

// whileHeld are those that can happen while a request to Stripe is held.
var whileHeld = []func(j *journey) *deed{opensAWay, pressesAnOldTab, paysAtStripe, comesBack, leavesThePage, looksAtThePlan, endsAtStripe}

// mustHappen is what has to come in the journeys that each run of the tests makes.
func mustHappen() []string {
	all := []string{"news", "the round of the night", "news that is lost", "news that comes later", holds, stopped, killedAsks, killedKnows}
	for _, how := range troublesOfStripe {
		all = append(all, how)
	}
	for _, one := range []string{"opens a way to pay", "presses an old tab", "pays at Stripe", "comes back", "leaves the payment page", "looks at the plan", "time passes", "the month turns",
		"the program stops", "the program is killed", "ends it at Stripe", "ends it with the month", "takes the end back", "gets money back", "pays for another", "the price changes"} {
		all = append(all, one)
	}
	slices.Sort(all)
	return all
}

// next is a step by chance that can be done now.
func (j *journey) next() *deed {
	sum := 0
	for _, one := range chances {
		sum += one.often
	}
	for {
		n := j.chance.IntN(sum)
		for _, one := range chances {
			if n -= one.often; n < 0 {
				if d := one.makes(j); d != nil {
					return d
				}
				break
			}
		}
	}
}

func (j *journey) box2() string { return j.two.box }

func (j *journey) organization() string { return picks(j, []string{j.acme, j.box2()}) }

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
	if w.isDead() || j.work.Stopped() {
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
	by, short := picks(j, j.owners[id]), picks(j, []string{"small", "big"})
	var extras []string
	if j.likely(30) {
		extras = []string{"mail"}
	}
	presses := j.likely(90) // else the page stays open in a tab
	return &deed{name: "opens a way to pay", says: fmt.Sprintf("%s wants %s %v for %s", by.name, short, extras, j.called(id)), do: func() {
		v := by.as()
		page, ok := j.shows(id, v, v.root+"/admin"+j.payFor(short))
		if !ok || page.buttonOf(goOn) == nil {
			return // a plan is paid already, or it can't be opened now
		}
		path, form := j.ticks(v, page, goOn, extras...)
		sum := int64(-1)
		if today, _, _ := strings.Cut(page.said(j.t, "Today"), ","); extras == nil {
			sum = centsIn(j.t, strings.TrimPrefix(today, "$"))
		}
		one := openTab{by: by, path: path, form: form, sum: sum}
		j.mu.Lock()
		j.tabs[id] = append(j.tabs[id], one)
		j.mu.Unlock()
		if presses {
			j.press(id, v, one)
		}
	}}
}

func pressesAnOldTab(j *journey) *deed {
	id := j.organization()
	if len(j.tabs[id]) == 0 {
		return nil
	}
	one := picks(j, j.tabs[id])
	one.sum = -1
	return &deed{name: "presses an old tab", says: fmt.Sprintf("%s presses the button of an old tab for %s", one.by.name, j.called(id)), do: func() { j.press(id, one.by.as(), one) }}
}

// press sends a form, and keeps the payment page that it leads to.
func (j *journey) press(id string, v *visitor, one openTab) {
	w := j.wire
	a := v.post(one.path, one.form)
	if w.isDead() || j.work.Stopped() {
		return
	}
	if !strings.Contains(a.to, "/c/") {
		if a.to != "" {
			j.shows(id, v, a.to)
		} else if a.status != http.StatusOK {
			j.t.Errorf("PAY-R16 the button for the payment page answers %d", a.status)
		} else {
			j.saysTrue(id, plainly(a))
		}
		return
	}
	p := j.ofStripe("the button for "+j.called(id), a)
	if one.sum >= 0 && p.Cents > one.sum {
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
	by, at := picks(j, j.owners[id]), picks(j, []string{"/plan", thePlans})
	return &deed{name: "looks at the plan", says: fmt.Sprintf("%s opens %s of %s", by.name, at, j.called(id)), do: func() { v := by.as(); j.shows(id, v, v.root+"/admin"+at) }}
}

// ---- at Stripe ----

// paysAtStripe is a card on any payment page that somebody was ever led to, the last most of all.
func paysAtStripe(j *journey) *deed {
	id := j.organization()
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
		card = picks(j, []stripetest.Card{stripetest.Refused, stripetest.Poor, stripetest.Asks, stripetest.ByLink, stripetest.Slow})
	}
	by, back := picks(j, j.owners[id]), j.likely(70)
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
		j.ended[one.id] = true
		j.stripe.Does("DELETE", "subscriptions/"+one.id) // or somebody else was quicker
	}}
}

func endsWithTheMonth(j *journey) *deed {
	id := j.organization()
	one := j.alive(id)
	if one == nil || one.ends {
		return nil
	}
	return &deed{name: "ends it with the month", says: "at Link the customer of " + j.called(id) + " cancels for the end of the month", do: func() {
		j.ended[one.id] = true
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
		delete(j.ended, one.id)
		j.inStripe("POST", "subscriptions/"+one.id, "cancel_at_period_end", "false")
	}}
}

// getsMoneyBack is a part of the last payment, or all of it, that somebody at Stripe gives back.
func getsMoneyBack(j *journey) *deed {
	id := j.organization()
	all := slices.DeleteFunc(j.payments(id), func(p payment) bool { return p.back > 0 || p.sum < 4 })
	if len(all) == 0 {
		return nil
	}
	one, part := all[len(all)-1], int64(0)
	if part = one.sum / 3; j.likely(40) {
		part = one.sum
	}
	return &deed{name: "gets money back", says: fmt.Sprintf("at Stripe %d of the %d of %s are given back", part, one.sum, j.called(id)), do: func() {
		j.byHand[one.charge] += part
		j.inStripe("POST", "refunds", "charge", one.charge, "amount", fmt.Sprint(part))
	}}
}

// paysForAnother is a subscription that begins beside whatever there is: somebody who works at
// Stripe makes one for the customer who calls.
func paysForAnother(j *journey) *deed {
	id, short := j.organization(), picks(j, []string{"small", "big"})
	return &deed{name: "pays for another", says: fmt.Sprintf("a subscription to %s is made at Stripe for %s", short, j.called(id)), do: func() { j.stripe.Bought(id, stripetest.Good, j.price[short]) }}
}

func thePriceChanges(j *journey) *deed {
	short, cents := picks(j, []string{"small", "big"}), 900+j.chance.IntN(3000)
	return &deed{name: "the price changes", says: fmt.Sprintf("%s costs %d from now on", short, cents), do: func() { j.costs(short, cents) }}
}

// ---- time, and the program ----

func timePasses(j *journey) *deed {
	d := time.Duration(1+j.chance.IntN(50)) * time.Minute
	switch j.chance.IntN(4) {
	case 0:
		d = time.Duration(1+j.chance.IntN(20)) * time.Hour
	case 1:
		d = time.Duration(1+j.chance.IntN(3))*24*time.Hour + time.Duration(j.chance.IntN(600))*time.Minute
	}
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
