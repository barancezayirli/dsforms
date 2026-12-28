package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A bigger plan for whoever pays already (T24 of phase 3): the page names a sum, and exactly that
// sum is taken, or none. The driver is in hosted_changing_test.go; several at once, a Stripe that
// is away and a program that stops are in hosted_change_twice_test.go, and less than before in
// hosted_less_test.go.

func at(year int, month time.Month, day, hour, minute int) time.Time {
	return time.Date(year, month, day, hour, minute, 0, 0, time.UTC)
}

// TestABiggerPlanCostsWhatThePageNames: the days left of it, less those of the plan that was paid.
// Every sum is counted by hand: of a month from the 1st at 10:00 UTC to the next, each of the
// two prices rounded by itself.
func TestABiggerPlanCostsWhatThePageNames(t *testing.T) { // PAY-AC13, PAY-R8, PAY-R9, design E27, plan.pay.change
	t.Parallel()
	for what, one := range map[string]struct {
		now   time.Time
		today int64
		next  string
		then  int64 // what is taken on the 1st
	}{
		"in the middle of March":            {at(2027, 3, 16, 22, 0), 1100, "April 1, 2027", 3300},  // 372 of 744 hours
		"in the middle of February":         {at(2027, 2, 15, 10, 0), 1100, "March 1, 2027", 3300},  // 336 of 672
		"in the middle of a leap year's":    {at(2028, 2, 15, 22, 0), 1100, "March 1, 2028", 3300},  // 348 of 696
		"on the 1st, when it has been paid": {at(2027, 3, 1, 12, 0), 2194, "April 1, 2027", 3300},   // 742 of 744: 3291 less 1097
		"on the last day":                   {at(2027, 2, 28, 10, 0), 79, "March 1, 2027", 3300},    // 24 of 672: 118 less 39
		"at the turn of the year":           {at(2027, 12, 31, 22, 0), 35, "January 1, 2028", 3335}, // 12 of 744: 53 less 18, too little to be taken by itself
		"on the 1st, before it is paid":     {at(2027, 4, 1, 5, 0), 15, "April 1, 2027", 3315},      // 5 of 744: 22 less 7
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, one.now, "small")
			ada := c.owner()
			own := plainly(ada.at("/plan"))
			own.saysAll(t, "PAY-AC13", "Acme zz-acme is on the Small plan.")
			if to := own.link(t, "Change plan"); to != ada.root+"/admin"+thePlans {
				t.Errorf("PAY-AC13 the page of the plan leads to %q", to)
			}
			if to := plainly(ada.at(thePlans)).cardOf(t, "Big").link(t, "Upgrade"); to != ada.root+"/admin"+c.payFor("big") {
				t.Errorf("PAY-AC13 the button of Big leads to %q", to)
			}

			writes := c.writes()
			o := c.offers(ada, "big")
			if n := c.writes() - writes; n != 0 {
				t.Errorf("PAY-AC13 to open the page changes something at Stripe, %d times", n)
			}
			o.page.saysAll(t, "plan.pay.change", "Upgrade to the Big plan")
			for word, want := range map[string]string{"Plan": "Big", "Every month": "$33.00, tax included", "Next payment": one.next, "Card": "Visa ending in 4242"} {
				if got := o.page.said(t, word); got != want {
					t.Errorf("plan.pay.change %s is %q, want %q", word, got, want)
				}
			}
			if o.today != one.today {
				t.Errorf("PAY-AC13 the page names %d for today, want %d", o.today, one.today)
			}
			today := o.page.said(t, "Today")
			if near := strings.Contains(today, "or with the payment on the 1st"); near != (one.today < 100) || !near && !strings.HasSuffix(today, "for the days left this month") {
				t.Errorf("design E27 the page says %q today", today)
			}
			if to := o.page.link(t, "Cancel"); to != ada.root+"/admin"+thePlans {
				t.Errorf("plan.pay.change %q leads to %q", "Cancel", to)
			}

			done, a := c.presses(what, ada, o)
			if !done {
				t.Fatalf("PAY-AC13 pressed at once nothing was done: %.600s", mainOf(a).words)
			}
			a.saysAll(t, "plan.choose.done", "Acme zz-acme is on the Big plan now.", "31 forms")
			c.is("PAY-AC13 it has", c.has(c.acme), onBig)
			mainOf(c.agrees("PAY-AC13 a moment later", ada)).saysNone(t, "PAY-AC13 a moment later", "plan now")
			turn, _ := time.Parse("January 2, 2006", one.next)
			c.itIs(turn.Add(13 * time.Hour))
			if all := c.paidAll(); !strings.HasSuffix(all, fmt.Sprint(" ", one.then, "]")) || !strings.HasPrefix(all, "1 with ") {
				t.Errorf("PAY-AC13 on the 1st paid is %s, want %d at the end", all, one.then)
			}
			c.takesOver()
			c.agrees("PAY-AC13 in the next month", c.owner())
		})
	}
}

// TestAllTheWayFromTheFirstPlan: through the payment page to a small plan, and then to a big one
// with the card that is known, in the same moment. Paid twice is each day once.
func TestAllTheWayFromTheFirstPlan(t *testing.T) { // PAY-AC13, PAY-AC7, PAY-AC15
	t.Parallel()
	c := aCounter(t, aMarchDay)
	c.inStripe("POST", "products/"+c.product["small"], "metadata[submissions]", fmt.Sprint(c.ofThisMonth()))
	c.takesOver()
	ada := c.owner()
	c.buys(ada, "small")
	c.waitsSince(1, "zz-acme-f", "", 42)
	a := c.upgrades(ada, "big")
	a.saysAll(t, "plan.choose.done", "Acme zz-acme is on the Big plan now.", "Your 42 waiting messages are in the inbox.")
	if in := c.cameIn(); len(in) != 42 {
		t.Errorf("PAY-R7 %d are in the inbox, want 42", len(in))
	}
	c.is("PAY-AC13 paid is", c.paidAll(), "1 with [423 846]") // 1269 for the days left, less 423
	if n := len(c.opened()); n != 1 {
		t.Errorf("PAY-AC15 %d payment pages were opened, want that of the first payment", n)
	}
	c.agrees("PAY-AC13", ada)
}

// TestWhatStandsBesideThePlanStays, at the price it was bought for, and the page says so before.
func TestWhatStandsBesideThePlanStays(t *testing.T) { // PAY-AC13, PAY-R3, PAY-R9, design E12
	t.Parallel()
	for what, one := range map[string]struct {
		paid           []string
		meanwhile      func(c *counter)
		to             string
		today, monthly int64
		has            string
	}{
		"an extra":                          {[]string{"small", "mail"}, func(*counter) {}, "big", 1100, 4000, "Big with 840 emails"},
		"an extra that costs more by now":   {[]string{"small", "mail"}, func(c *counter) { c.costs("mail", 900); c.takesOver() }, "big", 1100, 4000, "Big with 840 emails"},
		"an extra that isn't sold any more": {[]string{"small", "mail"}, func(c *counter) { c.inStripe("POST", "products/"+c.product["mail"], "active", "false"); c.takesOver() }, "big", 1100, 4000, "Big with 840 emails"},
		"an extra alone, on the first plan": {[]string{"mail"}, func(*counter) {}, "small", 550, 1800, "Small with 470 emails"},
		// What decides is what they pay, and not what it costs somebody else by now.
		"a plan that costs others more by now": {[]string{"small"}, func(c *counter) { c.costs("small", 4400); c.takesOver() }, "big", 1100, 3300, onBig},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, at(2027, 3, 16, 22, 0), one.paid...)
			one.meanwhile(c)
			ada := c.owner()
			o := c.offers(ada, one.to)
			if o.today != one.today || o.monthly != one.monthly {
				t.Errorf("PAY-R9 the page names %d today and %d every month, want %d and %d", o.today, o.monthly, one.today, one.monthly)
			}
			if slices.Contains(one.paid, "mail") {
				mainOf(o.page).saysAll(t, "PAY-R9 beside the plan", "Email")
			}
			if done, a := c.presses(what, ada, o); !done {
				t.Fatalf("PAY-AC13 nothing was done: %.500s", mainOf(a).words)
			}
			c.is("PAY-AC13 it has", c.has(c.acme), one.has)
			c.agrees("PAY-AC13", ada)
			if n := len(c.opened()); n != 1 { // the one that the test itself paid at
				t.Errorf("PAY-AC15 %d payment pages were opened, want none for whoever pays already", n-1)
			}
			c.itIs(at(2027, 4, 1, 13, 0))
			if all := c.billed(); all[len(all)-1] != one.monthly {
				t.Errorf("PAY-R9 the next month costs %v, want %d", all, one.monthly)
			}
		})
	}
}

// TestTheNamedSumIsTakenOrNone: whatever happened between the page and the button. Where nothing
// was taken the page comes again with how it is now, and that is taken then.
func TestTheNamedSumIsTakenOrNone(t *testing.T) { // PAY-AC13, PAY-R9, design E26, E30
	t.Parallel()
	const either, taken, asksAgain = "either", "taken", "asks again"
	for what, one := range map[string]struct {
		meanwhile func(c *counter)
		want      string
		says      string // on the page that comes again
	}{
		"ten minutes":                  {func(c *counter) { c.passes(10 * time.Minute) }, taken, ""},
		"59 minutes":                   {func(c *counter) { c.passes(59 * time.Minute) }, either, ""},
		"an hour and a minute":         {func(c *counter) { c.passes(61 * time.Minute) }, either, ""},
		"five hours":                   {func(c *counter) { c.passes(5 * time.Hour) }, either, ""},
		"three days":                   {func(c *counter) { c.passes(72 * time.Hour) }, either, ""},
		"the turn of the month":        {func(c *counter) { c.itIs(at(2027, 4, 1, 12, 0)); c.takesOver() }, asksAgain, "May 1, 2027"},
		"half a year":                  {func(c *counter) { c.itIs(at(2027, 9, 20, 12, 0)); c.takesOver() }, asksAgain, "October 1, 2027"},
		"a higher price":               {func(c *counter) { c.costs("big", 3900); c.takesOver() }, either, "$39.00"},
		"a higher price, not heard of": {func(c *counter) { c.costs("big", 3900) }, either, "$39.00"},
		"a lower price":                {func(c *counter) { c.costs("big", 2900); c.takesOver() }, either, "$29.00"},
		"an extra that was bought": {func(c *counter) {
			client, subscription := c.there()
			_, err := client.Change(c.t.Context(), "zz-mail", subscription, c.priced("small", "mail"), c.now())
			c.must(err)
			c.takesOver()
		}, asksAgain, "$40.00"},
		"an extra that was bought, not heard of": {func(c *counter) {
			client, subscription := c.there()
			_, err := client.Change(c.t.Context(), "zz-mail", subscription, c.priced("small", "mail"), c.now())
			c.must(err)
		}, asksAgain, "$40.00"},
		// What the page didn't name isn't taken back in silence.
		"a smaller plan that was noted": {func(c *counter) { c.notesTheFirstPlan(); c.passes(time.Second) }, asksAgain, "Start"},
		"another card":                  {func(c *counter) { c.picks(stripetest.ByLink) }, either, ""},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, at(2027, 3, 16, 22, 0), "small")
			o := c.offers(c.owner(), "big")
			c.passes(time.Second)
			one.meanwhile(c)
			ada := c.owner() // whose session is a new one, half a year later
			done, a := c.presses(what, ada, o)
			if done && one.want == asksAgain || !done && one.want == taken {
				t.Fatalf("PAY-AC13 that it is done is %v, want: %s. %.600s", done, one.want, mainOf(a).words)
			}
			if !done {
				a.saysAll(t, "PAY-AC13 the page that comes again", "Upgrade to the Big plan", one.says)
				a.claims(t, "PAY-AC13 the page that comes again")
				o = c.offerOn(ada, a, upgradeFor)
				if done, a = c.presses(what+", and pressed once more", ada, o); !done {
					t.Fatalf("PAY-AC13 with the new sum named nothing is done: %.600s", mainOf(a).words)
				}
			}
			c.is("PAY-AC13 it has the plan", strings.SplitN(c.has(c.acme), " ", 2)[0], "Big")
			c.agrees("PAY-AC13", ada)
			// And from the 1st what the page said last for every month.
			c.itIs(time.Date(c.now().Year(), c.now().Month()+1, 1, 13, 0, 0, 0, time.UTC))
			if all := c.billed(); all[len(all)-1] != o.monthly {
				t.Errorf("PAY-R9 the page said %d for every month, and the invoices are %v", o.monthly, all)
			}
		})
	}
}

// notesTheFirstPlan has it noted that Acme goes back to the plan that is free, as our page of it
// does where nothing is paid beside the plan: then the subscription ends.
func (c *counter) notesTheFirstPlan() { c.t.Helper(); c.notes() }

// TestTwoPagesHaveTwoSums: the later one doesn't change what the earlier one names. Whichever is
// pressed first, the other takes nothing more.
func TestTwoPagesHaveTwoSums(t *testing.T) { // PAY-AC13, PAY-AC15, PAY-R9
	t.Parallel()
	for what, first := range map[string]int{"the earlier one first": 0, "the later one first": 1} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, at(2027, 3, 16, 22, 0), "small")
			ada, mia := c.owner(), c.anotherOwner()
			tabs := []namedSum{c.offers(ada, "big")}
			c.passes(50 * time.Minute)
			tabs = append(tabs, c.offers(ada, "big"))
			c.offers(mia, "big")
			if tabs[0].today == tabs[1].today {
				t.Fatalf("both name %d, so this tests nothing", tabs[0].today)
			}
			done, a := c.presses(what, ada, tabs[first])
			if !done {
				t.Fatalf("PAY-AC13 nothing was done: %.600s", mainOf(a).words)
			}
			paid := c.paidAll()
			c.passes(time.Minute)
			b := plainly(ada.lands(c.notToStripe("PAY-AC15 the other tab", ada.post(tabs[1-first].path, tabs[1-first].form))))
			c.is("PAY-AC15 with the other tab pressed paid is", c.paidAll(), paid)
			b.claims(t, "PAY-AC15 the other tab")
			c.agrees("PAY-AC15", ada)
		})
	}
}

// TestWhatAFormOfAChangeSendsNamesNoSum: a made-up field changes nothing, and with any of its own
// fields made up, left out or taken from another page nothing is taken but what was named.
func TestWhatAFormOfAChangeSendsNamesNoSum(t *testing.T) { // PAY-AC13, PAY-R5, PAY-R9
	t.Parallel()
	whatAFormSendsNamesNoSum(t, func(t *testing.T) (c *counter, ada *visitor, o namedSum) {
		c = aPayer(t, at(2027, 3, 16, 22, 0), "small")
		c.alsoSells("huge", "Huge", 5500, "formward=plan place=4 forms=90 users=90 submissions=9900 held_days=29 emails=900 agents=yes")
		ada = c.owner()
		return c, ada, c.offers(ada, "big")
	}, onBig, func(c *counter, v *visitor) url.Values { return c.offers(v, "huge").form },
		func(c *counter, v *visitor) url.Values { return c.offers(v, "big").form })
}

// whatAFormSendsNamesNoSum changes each field of a page that names a sum in each way. has is what
// Acme has where the form as it is was obeyed, another the form of something else that is sold,
// and the same that of the same page for somebody else.
func whatAFormSendsNamesNoSum(t *testing.T, begins func(t *testing.T) (*counter, *visitor, namedSum), has string, another, same func(c *counter, v *visitor) url.Values) {
	t.Helper()
	const day = "2027-03-16"
	c, ada, o := begins(t)
	turn := at(2027, 4, 1, 9, 59).Unix()
	secrets := regexp.MustCompile(`price_|cus_|sub_|https?:`)
	sends := map[string]func(c *counter, o *namedSum){}
	for name, values := range o.form {
		if secrets.MatchString(strings.Join(values, " ")) {
			t.Errorf("PAY-R9 the form sends %s=%q, which is of Stripe", name, values)
		}
		for what, value := range map[string]string{"empty": "", "a word": "zz", "nought": "0", "less than nothing": "-1", "the end of the month": fmt.Sprint(turn), "a day": day, "very long": strings.Repeat("9", 5000), "SQL": "' OR 1=1 --"} {
			sends[name+" is "+what] = func(_ *counter, o *namedSum) { o.form.Set(name, value) }
		}
		sends[name+" is left out"] = func(_ *counter, o *namedSum) { o.form.Del(name) }
		sends[name+" is there twice"] = func(_ *counter, o *namedSum) { o.form.Add(name, "zz") }
		sends[name+" is that of something else"] = func(c *counter, o *namedSum) { o.form.Set(name, another(c, c.owner()).Get(name)) }
		sends[name+" is that of another organization"] = func(c *counter, o *namedSum) {
			c.stripe.Bought(c.box, stripetest.Good, c.price["small"])
			c.takesOver()
			o.form.Set(name, same(c, c.as(c.ben, c.box)).Get(name))
		}
		if len(values[0]) > 3 {
			sends[name+" has one letter changed"] = func(_ *counter, o *namedSum) {
				was := []byte(o.form.Get(name))
				was[len(was)/2] ^= 1
				o.form.Set(name, string(was))
			}
		}
	}
	sends["all is made up"] = func(c *counter, o *namedSum) {
		for name, value := range map[string]string{"at": fmt.Sprint(turn), "moment": fmt.Sprint(turn), "now": fmt.Sprint(turn), "proration_date": fmt.Sprint(turn), "until": "2027-04-01", "today": "1", "sum": "1", "amount": "1", "cents": "1", "monthly": "1",
			"currency": "jpy", "price": c.price["start"], "prices": c.price["start"], "subscription": "sub_never", "customer": "cus_never", "organization": c.box, "by": c.ben.ID, "wish": "zz", "key": "zz", "plan": c.product["small"], "extra": c.product["mail"]} {
			o.form.Set(name, value)
		}
		o.path += "?at=" + fmt.Sprint(turn) + "&today=1&price=" + c.price["start"]
	}
	sends["nothing is sent"] = func(_ *counter, o *namedSum) { o.form = url.Values{} }
	for what, change := range sends {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c, ada, o := begins(t)
			change(c, &o)
			had, was, others := c.billed(), c.saidThere(), c.has(c.box)
			a := ada.post(o.path, o.form)
			if a.status >= 500 || strings.Contains(a.to, "://") {
				t.Fatalf("PAY-R9 it is answered %d, to %q", a.status, a.to)
			}
			switch more := c.billed()[len(had):]; {
			case len(more) == 1 && more[0] == o.today && c.has(c.acme) == has: // what was sent decided nothing
			case len(more) > 0 || c.saidThere() != was:
				t.Errorf("PAY-AC13 the page named %d, taken is %v, and Stripe has %s", o.today, more, c.saidThere())
			}
			c.is("PAY-AC11 the other organization has", c.has(c.box), others)
			c.agrees("PAY-AC13", ada)
		})
	}
	for name, values := range o.form {
		if len(values[0]) > 20 {
			t.Run(name+" has a letter changed anywhere", func(t *testing.T) {
				t.Parallel()
				changedAnywhere(t, name, begins)
			})
		}
	}
	if done, a := c.presses("as it was", ada, o); !done { // or none of this tests anything
		t.Errorf("PAY-AC13 the form as it is does nothing: %.500s", mainOf(a).words)
	}
}

// changedAnywhere changes a long value of such a form in some sixty places, one after another.
// Whatever is in it, it was made by the service and is obeyed whole or not at all. Its last letter
// may have a part that says nothing. A value that isn't needed may be anything.
func changedAnywhere(t *testing.T, name string, begins func(t *testing.T) (*counter, *visitor, namedSum)) {
	t.Helper()
	c, ada, o := begins(t)
	without := maps.Clone(o.form)
	delete(without, name)
	taken := func(form url.Values) []int64 {
		had := len(c.billed())
		_ = ada.post(o.path, form) // whatever it says, what is taken is looked at
		return c.billed()[had:]
	}
	if len(taken(without)) > 0 {
		return
	}
	value, obeyed := o.form.Get(name), 0
	for at := 0; at < len(value); at += 1 + len(value)/60 {
		letters := []byte(value)
		if letters[at] == 'a' {
			letters[at] = 'b'
		} else {
			letters[at] = 'a'
		}
		form := maps.Clone(o.form)
		form[name] = []string{string(letters)}
		if sums := taken(form); len(sums) == 0 {
			continue
		} else if len(sums) > 1 || sums[0] != o.today {
			t.Fatalf("PAY-R9 with letter %d of %q changed %v is taken, and the page named %d", at, name, sums, o.today)
		}
		if obeyed++; obeyed > 2 {
			t.Fatalf("PAY-R9 %q is obeyed with letters changed, the last one is %d of %d", name, at, len(value))
		}
		c, ada, o = begins(t)
		value = o.form.Get(name)
	}
}

// TestTheBankSaysNo: the plan stays, nothing is owed, and with another card it is paid once.
func TestTheBankSaysNo(t *testing.T) { // PAY-AC13, PAY-AC24, design E8, plan.pay.change
	t.Parallel()
	for _, card := range []stripetest.Card{stripetest.Refused, stripetest.Poor, stripetest.Expired, stripetest.Broken, stripetest.Strange} {
		t.Run(string(card), func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, at(2027, 3, 16, 22, 0), "small")
			c.picks(card)
			ada := c.owner()
			paid := c.paidAll()
			o := c.offers(ada, "big")
			for n := range 2 { // she tries it again, on the page that came
				done, a := c.presses("PAY-AC13 with a card that is refused", ada, o)
				if done {
					t.Fatal("PAY-AC13 with a card that is refused it is done")
				}
				a.saysAll(t, "design E8", "Upgrade to the Big plan", bankSaidNo+" to Visa ending in "+string(card), "You keep the Small plan")
				a.saysNone(t, "design E8", "went wrong", "does not open", "Big plan now")
				c.agrees("design E8", ada)
				c.is("PAY-AC13 paid is", c.paidAll(), paid)
				if owed := c.owed(); len(owed) > 0 {
					t.Errorf("design E8 %v is owed", owed)
				}
				if o = c.offerOn(ada, a, upgradeFor); n == 1 {
					// Another card is chosen on Stripe's page, which leads back to this plan.
					to := ada.press(a, otherCard, nil)
					at, _, is := strings.Cut(to.to, "/p/")
					if to.status != http.StatusSeeOther || !is || at != "https://card.example" {
						t.Fatalf("design E8 %q is answered %d, to %q, want to Stripe's page of the card", otherCard, to.status, to.to)
					}
					back := c.leadsBack()
					if want := c.site + ada.root + "/admin" + c.payFor("big"); !strings.HasPrefix(back, want) {
						t.Fatalf("design E8 the page of the card leads back to %q, want %s", back, want)
					}
					c.stripe.Picks(to.to, stripetest.Good)
					b := c.comes(ada, back)
					if got := b.said(t, "Card"); got != "Visa ending in 4242" {
						t.Errorf("PAY-AC24 back with another card the page says %q", got)
					}
					o = c.offerOn(ada, b, upgradeFor)
				}
				c.passes(time.Minute)
			}
			if done, a := c.presses("PAY-AC13 with another card", ada, o); !done {
				t.Fatalf("PAY-AC13 with another card nothing is done: %.600s", mainOf(a).words)
			}
			c.is("PAY-AC13 it has", c.has(c.acme), onBig)
			c.agrees("PAY-AC13", ada)
			if n := len(c.billed()); n != 3 { // the days of February, March, and this
				t.Errorf("PAY-AC13 %d invoices are paid, want 3", n)
			}
		})
	}
}

// leadsBack is where the last page of a card that was opened leads.
func (c *counter) leadsBack() string {
	c.t.Helper()
	for _, one := range slices.Backward(c.stripe.Asked()) {
		if one.Path == "/v1/billing_portal/sessions" {
			return one.Form.Get("return_url")
		}
	}
	c.t.Fatal("PAY-AC24 no page of a card was opened")
	return ""
}

// TestTheBankWantsToKnowWhoItIs: nothing begins and nothing is owed before the owner has said so
// on Stripe's page of that invoice, and then it is there once.
func TestTheBankWantsToKnowWhoItIs(t *testing.T) { // PAY-AC13, design E33
	t.Parallel()
	const waits, toConfirm = "Your bank wants you to confirm the payment", "Confirm the payment"
	asks := func(t *testing.T) (c *counter, ada *visitor, o namedSum, page string) {
		c = aPayer(t, at(2027, 3, 16, 22, 0), "small")
		c.picks(stripetest.Asks)
		ada = c.owner()
		o = c.offers(ada, "big")
		paid := c.paidAll()
		for range 2 { // pressed twice, it is the same page
			a := ada.post(o.path, o.form)
			if a.status != http.StatusSeeOther || !strings.HasPrefix(a.to, "https://invoice.example/i/") || page != "" && a.to != page {
				t.Fatalf("design E33 it is answered %d, to %q (before to %q), want to Stripe's page of the invoice: %.500s", a.status, a.to, page, mainOf(a).words)
			}
			page = a.to
		}
		if owed := c.owed(); !slices.Equal(owed, []int64{o.today}) {
			t.Errorf("design E33 open are %v, want the one that waits, of %d", owed, o.today)
		}
		c.is("PAY-AC13 before it is confirmed paid is", c.paidAll(), paid)
		c.is("PAY-AC13 before it is confirmed it has", c.has(c.acme), onSmall)
		// Our own page says what is to be done, and leads there once more.
		for _, path := range []string{"/plan", c.payFor("big")} {
			b := plainly(ada.at(path))
			b.saysAll(t, "design E33 "+path, waits)
			b.saysNone(t, "design E33 "+path, "invoice.example") // whoever has that address needs no sign-in
			b.claims(t, "design E33 "+path)
			if again := ada.press(b, toConfirm, nil); again.to != page {
				t.Errorf("design E33 from %s it leads to %q, want %s", path, again.to, page)
			}
		}
		return c, ada, o, page
	}
	done := func(c *counter, ada *visitor) {
		c.t.Helper()
		c.is("PAY-AC13 confirmed it has", c.has(c.acme), onBig)
		mainOf(c.agrees("PAY-AC13 confirmed", ada)).saysNone(c.t, "PAY-AC13 confirmed", waits)
		c.itIs(at(2027, 4, 1, 13, 0))
		c.is("PAY-AC13 confirmed paid is", c.paidAll()[strings.LastIndex(c.paidAll(), "1100"):], "1100 3300]")
	}
	t.Run("yes, and the news of it", func(t *testing.T) {
		t.Parallel()
		c, ada, _, page := asks(t)
		c.passes(time.Hour)
		c.must(c.stripe.Pays(page, ""))
		c.takesOver()
		c.picks(stripetest.Good) // so that the next month asks nobody
		done(c, ada)
	})
	t.Run("yes, and no news, and it is seen the night after", func(t *testing.T) {
		t.Parallel()
		c, ada, o, page := asks(t)
		c.must(c.stripe.Pays(page, ""))
		// She comes back by herself. The page of the plan asks nothing by itself (T22).
		asked := len(c.stripe.Asked())
		for range 3 {
			ada.at("/plan").claims(t, "PAY-AC13 before the word is there")
		}
		if n := len(c.stripe.Asked()) - asked; n > 0 {
			t.Errorf("PAY-AC13 the page of the plan that was opened three times asked Stripe %d times", n)
		}
		c.passes(12 * time.Hour)
		c.behind.Round(t.Context())
		c.settled()
		c.is("PAY-AC13 after the night it has", c.has(c.acme), onBig)
		b := plainly(ada.lands(c.notToStripe("PAY-AC15 pressed once more", ada.post(o.path, o.form))))
		b.claims(t, "PAY-AC15 pressed once more")
		c.picks(stripetest.Good)
		done(c, ada)
	})
	t.Run("nobody ever says anything", func(t *testing.T) {
		t.Parallel()
		c, ada, _, page := asks(t)
		c.passes(24 * time.Hour)
		c.takesOver()
		if err := c.stripe.Pays(page, ""); err == nil {
			t.Error("design E33 a day later it can still be paid")
		}
		mainOf(c.agrees("design E33 a day later", ada)).saysNone(t, "design E33 a day later", waits)
		if owed := c.owed(); len(owed) > 0 {
			t.Errorf("design E33 a day later %v is owed", owed)
		}
		// And it can be chosen anew, for the days that are left then.
		c.picks(stripetest.Good)
		c.upgrades(ada, "big")
		c.agrees("PAY-AC13 chosen anew", ada)
	})
	t.Run("she chooses a smaller plan instead", func(t *testing.T) {
		t.Parallel()
		c, ada, _, page := asks(t)
		c.goesDown(ada, "start")
		if err := c.stripe.Pays(page, ""); err == nil {
			t.Error("design E30 what she chose before can still be paid")
		}
		c.takesOver()
		c.is("design E30 Stripe has", c.saidThere(), "Small; then nothing")
		mainOf(c.agrees("design E30", ada)).saysNone(t, "design E30", waits)
	})
}

// TestAnotherChoiceWhileTheBankWaits: what was noted before the first choice is still the owner's
// last word on the extra, whatever became of that choice.
func TestAnotherChoiceWhileTheBankWaits(t *testing.T) { // PAY-AC13, design E30, E33
	t.Parallel()
	for what, one := range map[string]struct {
		does func(c *counter, v *visitor)
		want string
	}{
		"another bigger plan": {func(c *counter, v *visitor) { c.picks(stripetest.Good); c.upgrades(v, "huge") }, "Email, Huge; then Huge"},
		"the first plan":      {func(c *counter, v *visitor) { c.goesDown(v, "start") }, "Email, Small; then nothing"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), "small", "mail")
			c.alsoSells("huge", "Huge", 5500, ofHuge)
			c.picks(stripetest.Asks)
			c.notes("small") // the extra stops
			ada := c.owner()
			o := c.offers(ada, "big")
			page := ada.post(o.path, o.form).to
			if !strings.HasPrefix(page, "https://invoice.example/i/") {
				t.Fatalf("design E33 it leads to %q", page)
			}
			c.passes(time.Minute)
			one.does(c, ada)
			if err := c.stripe.Pays(page, stripetest.Good); err == nil {
				t.Error("design E33 what she chose before can still be paid")
			}
			c.takesOver()
			c.must(c.behind.Look(t.Context(), c.acme))
			c.is("design E30 Stripe has", c.saidThere(), one.want)
			c.agrees("design E30", ada)
			if owed := c.owed(); len(owed) > 0 {
				t.Errorf("design E33 %v is owed", owed)
			}
		})
	}
}

// TestAWayOfPayingWithoutANumber has no gap where its last digits would stand.
func TestAWayOfPayingWithoutANumber(t *testing.T) { // PAY-AC13, PAY-R6, plan.pay.change
	t.Parallel()
	c := aPayer(t, at(2027, 3, 16, 22, 0), "small")
	c.picks(stripetest.ByLink)
	ada := c.owner()
	o := c.offers(ada, "big")
	if got := o.page.said(t, "Card"); got == "" || strings.Contains(got, "ending") {
		t.Errorf("PAY-R6 paid by Link the page says %q", got)
	}
	if done, _ := c.presses("by Link", ada, o); !done {
		t.Error("PAY-AC13 paid by Link nothing is done")
	}
}

// TestWhileAMonthIsUnpaidNothingElseIsBought, nor noted: first what is open is to be paid.
func TestWhileAMonthIsUnpaidNothingElseIsBought(t *testing.T) { // design E30, PAY-R12
	t.Parallel()
	c := aPayer(t, at(2027, 3, 31, 12, 0), "small")
	c.picks(stripetest.Refused)
	ada := c.owner()
	o := c.offers(ada, "big")
	down, form := c.downOn(ada, c.opensPay(ada, "start"))
	c.itIs(at(2027, 4, 1, 12, 0))
	c.takesOver()
	if owed := c.owed(); !slices.Equal(owed, []int64{1100}) {
		t.Fatalf("open are %v, so this tests nothing", owed)
	}
	was := c.saidThere()
	for _, short := range []string{"big", "start"} {
		a := c.opensPay(ada, short)
		for _, one := range buttonsOf(a) {
			if strings.HasPrefix(one, upgradeFor) || strings.HasPrefix(one, goDown) {
				t.Errorf("design E30 with a month unpaid the page of %s has %q", short, one)
			}
		}
	}
	for path, form := range map[string]url.Values{o.path: o.form, down: form} {
		a := plainly(ada.lands(c.notToStripe("design E30 with a month unpaid", ada.post(path, form))))
		if a.status != http.StatusOK {
			t.Errorf("design E30 with a month unpaid it is answered %d", a.status)
		}
		c.is("design E30 with a month unpaid Stripe has", c.saidThere(), was)
	}
	c.is("PAY-R12 it still has", c.has(c.acme), onSmall)
}

// TestWhatWasWithdrawnIsNotChangedTo, nor is the plan they have, nor what is no plan.
func TestWhatWasWithdrawnIsNotChangedTo(t *testing.T) { // PAY-AC4, PAY-AC13, PAY-R3
	t.Parallel()
	c := aPayer(t, at(2027, 3, 16, 22, 0), "small")
	ada := c.owner()
	o := c.offers(ada, "big")
	c.inStripe("POST", "products/"+c.product["big"], "active", "false")
	c.takesOver()
	was, paid, writes := c.saidThere(), c.paidAll(), c.writes()
	for what, id := range map[string]string{"a plan that was withdrawn": c.product["big"], "the plan they have": c.product["small"], "an extra": c.product["mail"], "a price": c.price["big"], "one that never was": "prod_never", "SQL": "'%20OR%201=1%20--"} {
		there := ada.root + "/admin" + thePlans + "/" + id
		for method, a := range map[string]answer{"GET": ada.get(there), "POST": ada.post(there, maps.Clone(o.form))} {
			if a.status >= 500 || strings.Contains(a.to, "://") || strings.Contains(strings.Join(buttonsOf(a), "|"), strings.TrimSpace(upgradeFor)) {
				t.Errorf("PAY-AC4 %s of %s is answered %d, to %q, with %q", method, what, a.status, a.to, buttonsOf(a))
			}
		}
	}
	c.is("PAY-AC4 Stripe has", c.saidThere(), was)
	c.is("PAY-AC4 paid is", c.paidAll(), paid)
	if n := c.writes() - writes; n != 0 {
		t.Errorf("PAY-AC4 something was asked to change at Stripe %d times", n)
	}
}
