package main

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// An extra is added to any plan, for a price of its own (T25 of phase 3): what its page names is
// what is taken, and from then on it counts. Stopping one and keeping it are in
// hosted_extras_stop_test.go, several at once and a Stripe that is away in
// hosted_extras_twice_test.go, and the pages of a form and a waitlist without email in
// hosted_no_email_test.go. The driver goes on with those of hosted_counter_test.go and
// hosted_changing_test.go. What is expected comes from planning/specs/payments.md, the design's
// E4 to E33, the epic's T25 and the drawings plan.extra.* of planning/design/batch-8. Every name,
// number and price is made up.

const (
	addFor     = "Add and pay "
	keepsIt    = "Keep it"
	stopsIt    = "Stop"
	emailIsOn  = "Email is on. New messages are sent to the address of each form."
	extrasAt   = "/plan/extras"
	emailRow   = "Emails this month"
	extraText  = "Emails about new messages, and emails to your waitlists."
	ofRoom     = "formward=extra place=2 forms=5"
	mailOnMain = "Start with 430 emails"
	mailOnMid  = "Small with 470 emails"
	mailOnBig  = "Big with 840 emails"
)

// extraAt is the page on which an extra is added, by its short name.
func (c *counter) extraAt(short string) string { return extrasAt + "/" + c.product[short] }

// sellsRoom puts a second extra on sale, for five forms more.
func (c *counter) sellsRoom() {
	c.t.Helper()
	c.product["room"], c.price["room"] = c.stripe.Sells("Room", 300, stripeSettings(ofRoom))
	c.takesOver()
}

// rowOf is the row of an extra on the page of the plan or of the plans.
func (a answer) rowOf(t *testing.T, name string) answer {
	t.Helper()
	return a.marked(t, "data-extra", name)
}

// opensExtra opens the page of an extra.
func (c *counter) opensExtra(v *visitor, short string) answer {
	c.t.Helper()
	return plainly(v.at(c.extraAt(short)))
}

// offersExtra is that page for somebody who pays already: it names a sum.
func (c *counter) offersExtra(v *visitor, short string) namedSum {
	c.t.Helper()
	return c.offerOn(v, c.opensExtra(v, short), addFor)
}

// adds goes all the way to one more extra, or fails.
func (c *counter) adds(v *visitor, short string) answer {
	c.t.Helper()
	done, a := c.presses("PAY-AC16 to add "+short, v, c.offersExtra(v, short))
	if !done {
		c.t.Fatalf("PAY-AC16 to add %s nothing was done: %.600s", short, mainOf(a).words)
	}
	return a
}

// asksToStop presses "Stop" beside an extra as a browser without a script does, and gives the
// page that asks.
func (c *counter) asksToStop(v *visitor, name string) answer {
	c.t.Helper()
	was := c.saidThere()
	a := plainly(v.press(plainly(v.at("/plan")).rowOf(c.t, name), stopsIt, nil))
	if a.status != http.StatusOK {
		c.t.Fatalf("plan.extra.stop pressed, it is answered %d, to %q, want the question", a.status, a.to)
	}
	c.is("PAY-AC16 before anybody has said yes Stripe has", c.saidThere(), was)
	return a
}

// saysYes is what the yes to that question sends, and where to.
func (c *counter) saysYes(v *visitor, question answer) (path string, form url.Values) {
	c.t.Helper()
	for _, one := range buttonsOf(mainOf(question)) {
		if strings.HasPrefix(one, "Stop on ") {
			return v.fills(question, one, nil)
		}
	}
	c.t.Fatalf("plan.extra.stop the question has no button that says on which day: %q", buttonsOf(mainOf(question)))
	return "", nil
}

// stops goes all the way to an extra that ends with the month. That costs nothing.
func (c *counter) stops(v *visitor, name string) answer {
	c.t.Helper()
	paid := c.paidAll()
	a := plainly(v.lands(c.notToStripe("PAY-AC16 to stop "+name, v.post(c.saysYes(v, c.asksToStop(v, name))))))
	if _, next, _ := c.stands(); next == nil || slices.Contains(next, name) {
		c.t.Fatalf("PAY-AC16 to stop %s was chosen, and Stripe has %s: %.500s", name, c.saidThere(), mainOf(a).words)
	}
	c.is("PAY-AC16 to stop "+name+" paid is", c.paidAll(), paid)
	return a
}

// keepsExtra presses "Keep it" beside an extra that ends. That costs nothing either.
func (c *counter) keepsExtra(v *visitor, name string) answer {
	c.t.Helper()
	paid := c.paidAll()
	a := plainly(v.lands(c.notToStripe("PAY-AC16 to keep "+name, v.press(plainly(v.at("/plan")).rowOf(c.t, name), keepsIt, nil))))
	c.is("PAY-AC16 to keep "+name+" paid is", c.paidAll(), paid)
	return a
}

// allAgrees is agrees, and each extra on the page stands there as Stripe has it: one that is paid
// can be stopped, one that ends can be kept until its day, and one that is only sold can be added.
func (c *counter) allAgrees(what string, v *visitor) answer {
	c.t.Helper()
	a := c.agrees(what, v)
	now, next, at := c.stands()
	first, _ := c.gives(nil)
	paid, _ := c.gives(now)
	planEnds := next != nil && len(next) == 0 && paid != first
	seen := 0
	for _, id := range c.product {
		is := c.sale(id)
		name := fmt.Sprint(is["name"])
		if is["metadata"].(map[string]any)["formward"] != "extra" {
			continue
		}
		has, ends := slices.Contains(now, name), next != nil && !slices.Contains(next, name)
		if !has && is["active"] != true {
			if strings.Contains(a.body, `data-extra="`+id+`"`) {
				c.t.Errorf("PAY-AC4 %s %s isn't sold and isn't theirs, and stands on the page", what, name)
			}
			continue
		}
		seen++
		row := a.rowOf(c.t, name)
		words := strings.Join(strings.Fields(row.reads()), " ")
		add, stop, keep := row.linkOrNone("Add") != "", row.buttonOf(stopsIt) != nil, row.buttonOf(keepsIt) != nil
		switch until := "until " + at.AddDate(0, 0, -1).Format("January 2"); {
		case !has && planEnds: // to keep the plan comes first, however the row says so
			if stop || keep {
				c.t.Errorf("PAY-AC16 %s %s isn't theirs, and can be stopped or kept: %.200q", what, name, words)
			}
		case !has && (!add || stop || keep):
			c.t.Errorf("plan.extra.off %s want %q alone beside %s: %.200q", what, "Add", name, words)
		case has && !ends && (add || !stop || keep || !strings.HasPrefix(words, name+" on ")):
			c.t.Errorf("plan.extra.on %s want %q alone beside %s: %.200q", what, stopsIt, name, words)
		case has && ends && (add || stop || !keep || !strings.HasPrefix(words, name+" "+until)):
			c.t.Errorf("plan.extra.ending %s want %q and %q beside %s: %.200q", what, until, keepsIt, name, words)
		}
	}
	if seen == 0 && strings.Contains(a.body, "data-extra=") {
		c.t.Errorf("PAY-AC16 %s there is no extra, and the page has a card of them", what)
	}
	return a
}

// ---- adding ----

// TestAnExtraCostsWhatItsPageNames: the days left of it and nothing for the plan, and from the
// next 1st the plan and the extra. Every sum is counted by hand, of $7.00 and the hours from now
// to the 1st at 10:00 UTC.
func TestAnExtraCostsWhatItsPageNames(t *testing.T) { // PAY-AC16, PAY-AC17, PAY-R8, PAY-R9, design E27, plan.extra.add, .added
	t.Parallel()
	for what, one := range map[string]struct {
		now   time.Time
		today int64
		next  string
		then  int64 // what is taken on the 1st
	}{
		"in the middle of March":            {midMarch(), 350, "April 1, 2027", 1800},               // 372 of 744 hours
		"in the middle of February":         {at(2027, 2, 15, 10, 0), 350, "March 1, 2027", 1800},   // 336 of 672
		"in the middle of a leap year's":    {at(2028, 2, 15, 22, 0), 350, "March 1, 2028", 1800},   // 348 of 696
		"on the 1st, when it has been paid": {at(2027, 3, 1, 12, 0), 698, "April 1, 2027", 1800},    // 742 of 744
		"in the last days":                  {at(2027, 3, 28, 10, 0), 90, "April 1, 2027", 1800},    // 96 of 744
		"on the last day":                   {at(2027, 2, 28, 10, 0), 25, "March 1, 2027", 1825},    // 24 of 672: too little to be taken by itself
		"at the turn of the year":           {at(2027, 12, 31, 22, 0), 11, "January 1, 2028", 1811}, // 12 of 744
		"on the 1st, before it is paid":     {at(2027, 4, 1, 5, 0), 5, "April 1, 2027", 1805},       // 5 of 744
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, one.now, "small")
			ada := c.owner()
			own := c.allAgrees("PAY-AC16 before", ada)
			own.saysAll(t, "plan.extra.off", "Extras", "Added to any plan. Add or stop one at any time.", "Next payment on "+one.next)
			row := own.rowOf(t, "Email")
			row.saysAll(t, "plan.extra.off", extraText, "430 emails for $7.00 a month.")
			for from, to := range map[string]string{"the plan": row.link(t, "Add"), "the plans": plainly(ada.at(thePlans)).rowOf(t, "Email").link(t, "Add")} {
				if to != ada.root+"/admin"+c.extraAt("mail") {
					t.Errorf("plan.extra.off from the page of %s %q leads to %q", from, "Add", to)
				}
			}

			writes := c.writes()
			o := c.offersExtra(ada, "mail")
			if n := c.writes() - writes; n != 0 {
				t.Errorf("PAY-AC16 to open the page changes something at Stripe, %d times", n)
			}
			o.page.saysAll(t, "plan.extra.add", "Add email")
			for word, want := range map[string]string{"Extra": "Email, 430 a month", "Every month": "$7.00, tax included", "Card": "Visa ending in 4242"} {
				if got := o.page.said(t, word); got != want {
					t.Errorf("plan.extra.add %s is %q, want %q", word, got, want)
				}
			}
			// The whole sum of the 1st is named too: it is what the bank will show.
			if got := o.page.said(t, "Next payment"); !strings.HasPrefix(got, one.next) || !strings.Contains(got, "$18.00") {
				t.Errorf("PAY-R9 the next payment is %q, want %s and $18.00", got, one.next)
			}
			if o.today != one.today {
				t.Errorf("PAY-R9 the page names %d for today, want %d", o.today, one.today)
			}
			today := o.page.said(t, "Today")
			if near := strings.Contains(today, "or with the payment on the 1st"); near != (one.today < 100) || !near && !strings.HasSuffix(today, "for the days left this month") {
				t.Errorf("design E27 the page says %q today", today)
			}
			if to := o.page.link(t, "Cancel"); to != ada.root+"/admin/plan" {
				t.Errorf("plan.extra.add %q leads to %q", "Cancel", to)
			}

			done, a := c.presses(what, ada, o)
			if !done {
				t.Fatalf("PAY-AC16 pressed at once nothing was done: %.600s", mainOf(a).words)
			}
			a.saysAll(t, "plan.extra.added", emailIsOn, "Acme zz-acme is on the Small plan.", "0 of 470", "40 emails a month")
			a.rowOf(t, "Email").saysAll(t, "plan.extra.on", "430 emails for $7.00 a month.")
			c.is("PAY-AC17 it has", c.has(c.acme), mailOnMid)
			mainOf(c.allAgrees("PAY-AC16 a moment later", ada)).saysNone(t, "PAY-AC16 a moment later", emailIsOn)

			turn, _ := time.Parse("January 2, 2006", one.next)
			c.itIs(turn.Add(13 * time.Hour))
			if all := c.paidAll(); !strings.HasSuffix(all, fmt.Sprint(" ", one.then, "]")) || !strings.HasPrefix(all, "1 with ") {
				t.Errorf("PAY-AC16 on the 1st paid is %s, want %d at the end", all, one.then)
			}
			c.takesOver()
			c.allAgrees("PAY-AC16 in the next month", c.owner())
		})
	}
}

// TestEmailIsAddedToTheFirstPlan: nobody pays for that one, so it goes through the payment page
// and comes back as for a plan. The plan stays the first one.
func TestEmailIsAddedToTheFirstPlan(t *testing.T) { // PAY-AC16, PAY-AC17, PAY-D6, PAY-R7, PAY-R9
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada := c.owner()
	if to := c.allAgrees("PAY-D6 before", ada).rowOf(t, "Email").link(t, "Add"); to != ada.root+"/admin"+c.extraAt("mail") {
		t.Fatalf("PAY-D6 on the first plan %q leads to %q", "Add", to)
	}
	page := c.opensExtra(ada, "mail")
	page.saysAll(t, "PAY-D6", "Add email", "You type your card on the page of Stripe", "The receipt comes from Link")
	for word, want := range map[string]string{"Extra": "Email, 430 a month", "Every month": "$7.00, tax included", "Next payment": "April 1, 2027", "Today": "$2.69, for the days left this month"} { // 286 of 744 hours
		if got := page.said(t, word); got != want {
			t.Errorf("PAY-R9 %s is %q, want %q", word, got, want)
		}
	}
	if len(c.opened()) != 0 {
		t.Error("PAY-D6 to open the page opens a payment page")
	}

	// She leaves it without paying, and nothing is otherwise.
	path, form := ada.fills(page, goOn, nil)
	p := c.ofStripe("PAY-D6", ada.post(path, form))
	if p.Cents != 269 {
		t.Errorf("PAY-R9 our page says $2.69, and the payment page asks for %d", p.Cents)
	}
	a := c.comes(ada, p.Left)
	a.saysAll(t, "PAY-D6 left without paying", "Nothing was paid, and nothing changed.")
	c.is("PAY-D6 left without paying it has", c.has(c.acme), onStart)
	c.allAgrees("PAY-D6 left without paying", ada)

	p = c.ofStripe("PAY-D6 once more", ada.post(path, form))
	if n := len(c.open()); n != 1 { // to leave one only reads, and to go on again is one page still
		t.Errorf("design E29 %d payment pages can be paid, want one", n)
	}
	c.pays(p)
	c.is("PAY-R7 paid, and nobody has asked Stripe yet: it has", c.has(c.acme), onStart)
	a = c.comes(ada, p.Back)
	a.saysAll(t, "plan.extra.added", emailIsOn, "Acme zz-acme is on the Start plan.", "Next payment on April 1, 2027.", "3 forms", "0 of 430")
	mainOf(a).saysNone(t, "PAY-D6", "plan now", keepMine)
	c.is("PAY-AC17 it has", c.has(c.acme), mailOnMain)
	c.is("PAY-D6 Stripe has", c.saidThere(), "Email")
	mainOf(c.allAgrees("PAY-D6 a moment later", ada)).saysNone(t, "PAY-D6 a moment later", emailIsOn)
	c.is("PAY-D6 paid is", c.paidAll(), "1 with [269]")

	// The plans are still there to choose, and the first one is theirs.
	plans := plainly(ada.at(thePlans))
	plans.cardOf(t, "Start").saysAll(t, "PAY-D6", "your plan")
	if to := plans.cardOf(t, "Small").link(t, "Upgrade"); to != ada.root+"/admin"+c.payFor("small") {
		t.Errorf("PAY-D6 with an extra alone %q leads to %q", "Upgrade", to)
	}
	c.itIs(at(2027, 4, 1, 13, 0))
	c.takesOver()
	c.is("PAY-D6 on the 1st paid is", c.paidAll(), "1 with [269 700]")
	c.allAgrees("PAY-D6 in the next month", c.owner())
}

// TestAnotherChoiceBeforeAnExtraIsPaid: whoever had the payment page of a plan open, and then
// wants email alone, can pay for one of the two. The same the other way round.
func TestAnotherChoiceBeforeAnExtraIsPaid(t *testing.T) { // PAY-AC16, PAY-AC15, PAY-D6, design E29
	t.Parallel()
	for what, extraLast := range map[string]bool{"a plan, and then the extra": true, "the extra, and then a plan": false} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			ada := c.owner()
			extra := func() page {
				return c.ofStripe("the extra", ada.press(c.opensExtra(ada, "mail"), goOn, nil))
			}
			plan := func() page { return c.ofStripe("the plan", c.goesOn(ada, "small")) }
			first, second, has := plan, extra, mailOnMain
			if !extraLast {
				first, second, has = extra, plan, onSmall
			}
			before, last := first(), second()
			if err := c.stripe.Pays(before.URL, stripetest.Good); err == nil {
				t.Error("PAY-AC15 the page of the earlier choice can still be paid")
			}
			c.pays(last)
			c.comes(ada, last.Back)
			c.is("PAY-AC16 it has", c.has(c.acme), has)
			c.pages(1)
		})
	}
}

// TestAnExtraOnEachPlan: also on the biggest, on one that isn't sold any more and on one that was
// given by hand, and twice the numbers add up on one line.
func TestAnExtraOnEachPlan(t *testing.T) { // PAY-AC16, PAY-AC17, PAY-AC4, PAY-R7
	t.Parallel()
	for what, one := range map[string]struct {
		begins func(c *counter)
		plans  string // the emails of the plan itself, "" for none
		has    string
	}{
		"a plan with emails of its own": {func(c *counter) { c.paysFor(stripetest.Good, "small") }, "40 emails a month", mailOnMid},
		"the biggest":                   {func(c *counter) { c.paysFor(stripetest.Good, "big") }, "410 emails a month", mailOnBig},
		"one that isn't sold any more": {func(c *counter) {
			c.alsoSells("old", "Old", 500, "formward=plan place=2 forms=8 users=7 submissions=600 held_days=9 emails=0 agents=no")
			c.paysFor(stripetest.Good, "old")
			c.inStripe("POST", "products/"+c.product["old"], "active", "false")
			c.takesOver()
		}, "", "Old with 430 emails"},
		"one that was given by hand": {func(c *counter) { c.must(c.main.PutOnPlan(c.acme, c.product["big"])) }, "410 emails a month", mailOnBig},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			one.begins(c)
			ada := c.owner()
			if len(c.subscriptions()) == 0 {
				p := c.ofStripe("PAY-AC16", ada.press(c.opensExtra(ada, "mail"), goOn, nil))
				c.pays(p)
				c.comes(ada, p.Back)
			} else {
				c.adds(ada, "mail")
			}
			c.is("PAY-AC17 it has", c.has(c.acme), one.has)
			before := 0
			_, err := fmt.Sscan(strings.Fields(strings.SplitN(one.has, " with ", 2)[1])[0], &before)
			c.must(err)
			a := mainOf(plainly(ada.at("/plan")))
			a.saysAll(t, "PAY-AC16 what is used is of the sum", fmt.Sprintf("0 of %d", before), one.plans)
			a.saysNone(t, "PAY-AC16 the plan gives what it gives", fmt.Sprintf("%d emails a month", before))
			// More or fewer of them in Stripe is more or fewer here, with the next look.
			c.inStripe("POST", "products/"+c.product["mail"], "metadata[emails]", "500")
			c.takesOver()
			p, err := c.main.InForce(c.acme)
			c.must(err)
			if p.Emails != before+70 {
				t.Errorf("PAY-AC17 with 70 more in Stripe it has %d emails, want %d", p.Emails, before+70)
			}
		})
	}
}

// TestEmailGoesOutFromTheMomentItIsPaid: none before, and then each new message to the address of
// its form, until the last second that is paid.
func TestEmailGoesOutFromTheMomentItIsPaid(t *testing.T) { // PAY-AC16, PAY-AC17, PAY-R7, plan.extra.added
	t.Parallel()
	box := postbox.Open(t)
	c := aCounter(t, aMarchDay, func(d *hostedDeps) { d.sendsTo(box) })
	c.in(c.acme, func(s *store.Store) {
		_, err := s.DB().Exec(support.EmailTo("id = 'zz-acme-f'", c.ada.Username))
		c.must(err)
	})
	ada, n := c.owner(), 0
	comes := func(when string, sent bool) {
		t.Helper()
		n++
		word := fmt.Sprintf("qq-word-%d", n)
		thanked(t, "a message", writes(t, c.hosted, n, "/f/zz-acme-f", chrome, "name=Joe&message="+word))
		c.settled()
		if is := emailed(box, word) == 1; is != sent {
			t.Errorf("PAY-AC17 %s an email goes out for a new message: %v, want %v", when, is, sent)
		}
		if in := c.fate(c.acme, word); in.In != 1 {
			t.Errorf("PAY-R18 %s the message is %+v, want it in the inbox", when, in)
		}
	}
	comes("before", false)
	path, form := ada.fills(c.opensExtra(ada, "mail"), goOn, nil)
	p := c.ofStripe("PAY-R7", ada.post(path, form))
	comes("on the payment page", false)
	c.pays(p)
	c.comes(ada, p.Back)
	comes("when it is paid", true)
	c.stops(ada, "Email")
	comes("when it was stopped", true)
	c.itIs(at(2027, 4, 1, 0, 0).Add(-time.Second))
	comes("in the last second", true)
	c.itIs(at(2027, 4, 1, 0, 0))
	comes("in the next month", false)
}

// ---- the page of the plan ----

// TestTheEmailsOfTheMonthAreCountedOnThePlan, once there are any: used and in all, by the plan,
// the extra and an exception together.
func TestTheEmailsOfTheMonthAreCountedOnThePlan(t *testing.T) { // PAY-AC16, PAY-AC17, PAY-R18, design E14, E15, plan.extra.on, .over
	t.Parallel()
	c := aPayer(t, midMarch(), "small")
	c.inStripe("POST", "products/"+c.product["small"], "metadata[emails]", "2")
	c.inStripe("POST", "products/"+c.product["mail"], "metadata[emails]", "5")
	c.takesOver()
	c.letterIsOver() // one that every test begins with counts in this month, or not
	ada := c.owner()
	uses := func(used int) {
		t.Helper()
		for {
			is, err := c.main.EmailsUsed(c.acme)
			c.must(err)
			if is >= used {
				return
			}
			_, ok, err := c.main.TakeEmail(c.acme)
			if c.must(err); !ok {
				t.Fatalf("%d of %d emails can't be used", is+1, used)
			}
		}
	}
	const over = "New messages still arrive in the inbox. Emails start again on April 1."
	uses(2)
	plainly(ada.at("/plan")).saysAll(t, "plan.extra.over with a plan alone", emailRow, "2 of 2", "The 2 emails of March are used", over)
	c.adds(ada, "mail")
	a := plainly(ada.at("/plan"))
	a.saysAll(t, "plan.extra.on", emailRow, "2 of 7", "2 emails a month")
	mainOf(a).saysNone(t, "plan.extra.on", "are used")
	uses(7)
	a = plainly(ada.at("/plan"))
	a.saysAll(t, "plan.extra.over", emailRow, "7 of 7")
	box := notice(t, a, "The 7 emails of March are used")
	plainly(box).saysAll(t, "plan.extra.over", over)
	c.excepted(plan.Change{Emails: number(20)})
	plainly(ada.at("/plan")).saysAll(t, "design E14 an exception holds in the place of both", "7 of 20")
	c.itIs(at(2027, 4, 2, 12, 0))
	c.takesOver()
	plainly(c.owner().at("/plan")).saysAll(t, "PAY-R18 in the next month", "0 of 20")

	// Without any there is nothing to count.
	ben := plainly(mainOf(c.as(c.ben, c.box).at("/plan")))
	ben.saysNone(t, "plan.extra.off", emailRow, "0 of 0")
}

// TestTwoExtrasHaveARowEach: one is added and stopped without the other, and each names what it
// gives. With none for sale there is no card.
func TestTwoExtrasHaveARowEach(t *testing.T) { // PAY-AC16, PAY-AC4, PAY-R3
	t.Parallel()
	c := aPayer(t, midMarch(), "small")
	c.sellsRoom()
	ada := c.owner()
	a := c.allAgrees("PAY-AC16 with two on sale", ada)
	a.rowOf(t, "Room").saysAll(t, "PAY-AC16", "5 forms for $3.00 a month.")
	a.rowOf(t, "Room").saysNone(t, "PAY-AC16 one that gives no emails", extraText)
	if strings.Index(a.body, c.product["mail"]) > strings.Index(a.body, c.product["room"]) {
		t.Error("PAY-R1 the extras don't stand in the order that is set in Stripe")
	}
	o := c.offersExtra(ada, "room")
	o.page.saysAll(t, "plan.extra.add", "Add “Room”")
	if got := o.page.said(t, "Extra"); got != "Room, 5 forms" {
		t.Errorf("plan.extra.add the extra is %q", got)
	}
	if o.today != 150 {
		t.Errorf("PAY-R9 the page names %d for today, want 150", o.today)
	}
	done, b := c.presses("PAY-AC16", ada, o)
	if !done {
		t.Fatalf("PAY-AC16 nothing was done: %.500s", mainOf(b).words)
	}
	b.saysAll(t, "plan.extra.added", "Room is on.", "of 18", "13 forms")
	b.saysNone(t, "plan.extra.added", emailIsOn)
	c.adds(ada, "mail")
	c.allAgrees("PAY-AC16 with both", ada)
	c.is("PAY-AC16 Stripe has", c.saidThere(), "Email, Room, Small")
	c.stops(ada, "Room")
	c.is("PAY-AC16 with one of them stopped Stripe has", c.saidThere(), "Email, Room, Small; then Email, Small")
	c.allAgrees("PAY-AC16 with one of them stopped", ada)

	c = aCounter(t, aMarchDay)
	c.inStripe("POST", "products/"+c.product["mail"], "active", "false")
	c.takesOver()
	a = plainly(mainOf(c.owner().at("/plan")))
	a.saysNone(t, "PAY-AC16 with none on sale", "Extras", "Added to any plan")
	c.allAgrees("PAY-AC16 with none on sale", c.owner())
}

// TestAnExtraWithAnOddName: from a name that tries to be more than one to the longest.
func TestAnExtraWithAnOddName(t *testing.T) { // PAY-AC16, PAY-R1
	t.Parallel()
	odd := `<b>رسائل</b> "x" ` + strings.Repeat("ab", 20)
	c := aPayer(t, midMarch(), "small")
	c.inStripe("POST", "products/"+c.product["mail"], "name", odd)
	c.takesOver()
	ada := c.owner()
	o := c.offersExtra(ada, "mail")
	if got := o.page.said(t, "Extra"); got != odd+", 430 a month" {
		t.Errorf("PAY-R1 the extra is %q", got)
	}
	_, a := c.presses("PAY-AC16", ada, o)
	for _, page := range []answer{o.page, a, plainly(ada.at(thePlans)), c.asksToStop(ada, odd)} {
		if strings.Contains(page.body, "<b>رسائل") {
			t.Errorf("PAY-R1 %s obeys the name of an extra", page.path)
		}
	}
	c.is("PAY-AC17 it has", c.has(c.acme), mailOnMid)
	c.allAgrees("PAY-AC16", ada)
}

// TestWhatAnExtraLetsIn: one with more submissions has the messages that waited in the inbox when
// the page says that it is on.
func TestWhatAnExtraLetsIn(t *testing.T) { // PAY-AC16, PAY-R7
	t.Parallel()
	c := aPayer(t, midMarch(), "small")
	c.inStripe("POST", "products/"+c.product["small"], "metadata[submissions]", fmt.Sprint(c.ofThisMonth()))
	c.product["more"], c.price["more"] = c.stripe.Sells("More", 200, stripeSettings("formward=extra place=3 submissions=100"))
	c.takesOver()
	c.waitsSince(1, "zz-acme-f", "", 2)
	a := c.adds(c.owner(), "more")
	a.saysAll(t, "PAY-R7", "More is on.", "Your 2 waiting messages are in the inbox.")
	if in := c.cameIn(); len(in) != 2 {
		t.Errorf("PAY-R7 %d are in the inbox, want 2", len(in))
	}
}

// ---- between the page and the click ----

// TestTheNamedSumOfAnExtraIsTakenOrNone: whatever happened in between. Where nothing was taken
// the page comes again with how it is now, and that is taken then.
func TestTheNamedSumOfAnExtraIsTakenOrNone(t *testing.T) { // PAY-AC16, PAY-R9, design E26, E30
	t.Parallel()
	const either, taken, asksAgain = "either", "taken", "asks again"
	for what, one := range map[string]struct {
		meanwhile func(c *counter)
		want      string
		says      string // on the page that comes again
	}{
		"ten minutes":                  {func(c *counter) { c.passes(10 * time.Minute) }, taken, ""},
		"three days":                   {func(c *counter) { c.passes(72 * time.Hour) }, either, ""},
		"the turn of the month":        {func(c *counter) { c.itIs(at(2027, 4, 1, 12, 0)); c.takesOver() }, asksAgain, "May 1, 2027"},
		"a higher price":               {func(c *counter) { c.costs("mail", 900); c.takesOver() }, asksAgain, "$9.00"},
		"a higher price, not heard of": {func(c *counter) { c.costs("mail", 900) }, either, "$9.00"},
		"a lower price":                {func(c *counter) { c.costs("mail", 500); c.takesOver() }, either, "$5.00"},
		// The sum of today is the same one, and that of the 1st is another.
		"a bigger plan": {func(c *counter) {
			client, subscription := c.there()
			_, err := client.Change(c.t.Context(), "zz-big", subscription, c.priced("big"), c.now())
			c.must(err)
			c.takesOver()
		}, either, "$40.00"},
		"another card": {func(c *counter) { c.picks(stripetest.ByLink) }, either, ""},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), "small")
			o := c.offersExtra(c.owner(), "mail")
			c.passes(time.Second)
			one.meanwhile(c)
			ada := c.owner()
			done, a := c.presses(what, ada, o)
			if done && one.want == asksAgain || !done && one.want == taken {
				t.Fatalf("PAY-R9 that it is done is %v, want: %s. %.600s", done, one.want, mainOf(a).words)
			}
			if !done {
				a.saysAll(t, "PAY-R9 the page that comes again", "Add email", one.says)
				a.claims(t, "PAY-R9 the page that comes again")
				if done, a = c.presses(what+", and pressed once more", ada, c.offerOn(ada, a, addFor)); !done {
					t.Fatalf("PAY-R9 with the new sum named nothing is done: %.600s", mainOf(a).words)
				}
			}
			if now, _, _ := c.stands(); !slices.Contains(now, "Email") {
				t.Errorf("PAY-AC16 Stripe has %s", c.saidThere())
			}
			c.allAgrees("PAY-AC16", ada)
		})
	}
}

// TestTheFirstPaymentOfAnExtraIsOfTheNamedSum: on the first plan too. Where it costs something else
// by the time she presses, the page comes again and says so, and no payment page is opened before.
func TestTheFirstPaymentOfAnExtraIsOfTheNamedSum(t *testing.T) { // PAY-AC16, PAY-D6, PAY-R9
	t.Parallel()
	for what, one := range map[string]struct {
		meanwhile func(c *counter)
		says      []string
		cents     int64
	}{
		"a higher price": {func(c *counter) { c.costs("mail", 900); c.takesOver() }, []string{"$9.00, tax included", "April 1, 2027"}, 346},         // 286 of 744 hours
		"a new month":    {func(c *counter) { c.itIs(at(2027, 4, 16, 10, 0)); c.takesOver() }, []string{"$7.00, tax included", "May 1, 2027"}, 350}, // 360 of 720
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			path, form := c.owner().fills(c.opensExtra(c.owner(), "mail"), goOn, nil)
			one.meanwhile(c)
			ada := c.owner()
			a := plainly(ada.lands(c.notToStripe("PAY-R9 "+what, ada.post(path, form))))
			a.saysAll(t, "PAY-R9 "+what, append(one.says, "Add email")...)
			if n := len(c.opened()); n != 0 {
				t.Errorf("PAY-R9 %s, and %d payment pages were opened for a sum that no page named", what, n)
			}
			if p := c.ofStripe("PAY-R9 pressed once more", ada.press(a, goOn, nil)); p.Cents != one.cents {
				t.Errorf("PAY-R9 pressed once more the payment page asks for %d, want %d", p.Cents, one.cents)
			}
		})
	}
}

// TestWhatAFormOfAnExtraSendsNamesNoSum: a made-up field changes nothing, and with any of its own
// fields made up, left out or taken from another page nothing is taken but what was named.
func TestWhatAFormOfAnExtraSendsNamesNoSum(t *testing.T) { // PAY-AC16, PAY-R5, PAY-R9
	t.Parallel()
	whatAFormSendsNamesNoSum(t, func(t *testing.T) (c *counter, ada *visitor, o namedSum) {
		c = aPayer(t, midMarch(), "small")
		c.sellsRoom()
		ada = c.owner()
		return c, ada, c.offersExtra(ada, "mail")
	}, mailOnMid, func(c *counter, v *visitor) url.Values { return c.offersExtra(v, "room").form },
		func(c *counter, v *visitor) url.Values { return c.offersExtra(v, "mail").form })
}

// TestWhatIsNoExtraIsNotAdded: one that was withdrawn, a plan, a price, and what never was.
func TestWhatIsNoExtraIsNotAdded(t *testing.T) { // PAY-AC4, PAY-AC16, PAY-R3
	t.Parallel()
	for who, begins := range map[string]func(t *testing.T) (*counter, string, url.Values){
		"who pays": func(t *testing.T) (*counter, string, url.Values) {
			c := aPayer(t, midMarch(), "small")
			o := c.offersExtra(c.owner(), "mail")
			return c, o.path, o.form
		},
		"who pays nothing": func(t *testing.T) (*counter, string, url.Values) {
			c := aCounter(t, aMarchDay)
			path, form := c.owner().fills(c.opensExtra(c.owner(), "mail"), goOn, nil)
			return c, path, form
		},
	} {
		t.Run(who, func(t *testing.T) {
			t.Parallel()
			c, path, form := begins(t)
			ada := c.owner()
			c.inStripe("POST", "products/"+c.product["mail"], "active", "false")
			c.takesOver()
			paid, writes, had := c.paidAll(), c.writes(), c.has(c.acme)
			for what, id := range map[string]string{"one that was withdrawn": c.product["mail"], "a plan": c.product["big"], "a price": c.price["mail"], "one that never was": "prod_never", "SQL": "'%20OR%201=1%20--"} {
				there := strings.Replace(path, c.product["mail"], id, 1)
				if !strings.Contains(there, id) {
					t.Fatalf("PAY-R9 the form is sent to %s, which names no extra", path)
				}
				for method, a := range map[string]answer{"GET": ada.get(ada.root + "/admin" + extrasAt + "/" + id), "POST": ada.post(there, form)} {
					if a.status >= 500 || strings.Contains(a.to, "://") {
						t.Errorf("PAY-AC4 %s of %s is answered %d, to %q", method, what, a.status, a.to)
					}
					for _, one := range buttonsOf(a) {
						if one == goOn || strings.HasPrefix(one, addFor) {
							t.Errorf("PAY-AC4 %s of %s has the button %q", method, what, one)
						}
					}
				}
			}
			c.is("PAY-AC4 it has", c.has(c.acme), had)
			c.is("PAY-AC4 paid is", c.paidAll(), paid)
			if n := c.writes() - writes; n != 0 {
				t.Errorf("PAY-AC4 something was asked to change at Stripe %d times", n)
			}
		})
	}
}

// ---- the bank ----

// TestTheBankSaysNoToAnExtra: nothing begins and nothing is owed, and with another card it is
// paid once.
func TestTheBankSaysNoToAnExtra(t *testing.T) { // PAY-AC16, PAY-AC13, design E8
	t.Parallel()
	for _, card := range []stripetest.Card{stripetest.Refused, stripetest.Expired} {
		t.Run(string(card), func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), "small")
			c.picks(card)
			ada := c.owner()
			paid := c.paidAll()
			done, a := c.presses("design E8", ada, c.offersExtra(ada, "mail"))
			if done {
				t.Fatal("design E8 with a card that is refused it is done")
			}
			a.saysAll(t, "design E8", "Add email", bankSaidNo+" to Visa ending in "+string(card))
			a.saysNone(t, "design E8", "went wrong", emailIsOn)
			c.is("design E8 it has", c.has(c.acme), onSmall)
			c.is("design E8 paid is", c.paidAll(), paid)
			c.allAgrees("design E8", ada)

			to := ada.press(a, otherCard, nil)
			if !strings.HasPrefix(to.to, "https://card.example/p/") {
				t.Fatalf("design E8 %q is answered %d, to %q, want to Stripe's page of the card", otherCard, to.status, to.to)
			}
			back := c.leadsBack()
			if want := c.site + ada.root + "/admin" + c.extraAt("mail"); !strings.HasPrefix(back, want) {
				t.Fatalf("design E8 the page of the card leads back to %q, want %s", back, want)
			}
			c.stripe.Picks(to.to, stripetest.Good)
			b := c.comes(ada, back)
			if got := b.said(t, "Card"); got != "Visa ending in 4242" {
				t.Errorf("design E8 back with another card the page says %q", got)
			}
			if done, a = c.presses("design E8 with another card", ada, c.offerOn(ada, b, addFor)); !done {
				t.Fatalf("design E8 with another card nothing is done: %.600s", mainOf(a).words)
			}
			c.allAgrees("design E8 with another card", ada)
		})
	}
}

// TestTheBankWantsAnExtraConfirmed: nothing begins before the owner has done so on Stripe's page
// of that invoice, and what is never confirmed is dropped.
func TestTheBankWantsAnExtraConfirmed(t *testing.T) { // PAY-AC16, PAY-R7, design E33
	t.Parallel()
	const waits, toConfirm = "Your bank wants you to confirm the payment", "Confirm the payment"
	for what, confirms := range map[string]bool{"she does": true, "nobody ever does": false} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), "small")
			c.picks(stripetest.Asks)
			ada := c.owner()
			o := c.offersExtra(ada, "mail")
			page := ada.post(o.path, o.form).to
			if !strings.HasPrefix(page, "https://invoice.example/i/") {
				t.Fatalf("design E33 it leads to %q, want Stripe's page of the invoice", page)
			}
			c.is("design E33 before that it has", c.has(c.acme), onSmall)
			a := plainly(ada.at("/plan"))
			a.saysAll(t, "design E33", waits)
			if again := ada.press(a, toConfirm, nil); again.to != page {
				t.Errorf("design E33 the page of the plan leads to %q, want %s", again.to, page)
			}
			has := onSmall
			if c.passes(time.Hour); confirms {
				c.must(c.stripe.Pays(page, ""))
				has = mailOnMid
			} else {
				c.passes(24 * time.Hour)
			}
			c.takesOver()
			c.is("design E33 in the end it has", c.has(c.acme), has)
			mainOf(c.allAgrees("design E33 in the end", ada)).saysNone(t, "design E33 in the end", waits)
			if owed := c.owed(); len(owed) > 0 {
				t.Errorf("design E33 %v is owed", owed)
			}
		})
	}
}
