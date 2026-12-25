package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// An extra that is stopped works to the end of the month that is paid, and can be kept until then
// (T25 of phase 3), beside whatever else is noted for the 1st. The driver is in
// hosted_extras_test.go.

// TestAnExtraIsStopped: asked first, and then it counts until the last day at midnight UTC.
// Nothing is paid for that, then or later. After it, email is paid anew.
func TestAnExtraIsStopped(t *testing.T) { // PAY-AC16, PAY-R8, design E9, E22, plan.extra.stop, .ending
	t.Parallel()
	for what, one := range map[string]struct {
		now        time.Time
		paid       []string
		last, next string
		says       string // of what there is after it
		had, has   string
		sum        int64 // on the 1st
	}{
		"beside a plan with emails": {midMarch(), []string{"small", "mail"}, "March 31", "April 1", "After that you have 40 emails a month.", mailOnMid, onSmall, 1100},
		"beside a plan without":     {midMarch(), []string{"none", "mail"}, "March 31", "April 1", "After that no emails go out about new messages or to your waitlists. Messages still arrive in the inbox.", "None with 430 emails", "None with 0 emails", 500},
		"alone, on the first plan":  {midMarch(), []string{"mail"}, "March 31", "April 1", "After that no emails go out about new messages or to your waitlists. Messages still arrive in the inbox.", mailOnMain, onStart, 0},
		"in February":               {at(2027, 2, 27, 1, 0), []string{"small", "mail"}, "February 28", "March 1", "After that you have 40 emails a month.", mailOnMid, onSmall, 1100},
		"on the last day":           {at(2027, 12, 31, 23, 30), []string{"small", "mail"}, "December 31", "January 1", "After that you have 40 emails a month.", mailOnMid, onSmall, 1100},
		"on the day it was paid":    {at(2027, 3, 1, 12, 0), []string{"mail"}, "March 31", "April 1", "After that no emails go out", mailOnMain, onStart, 0},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayerBesideNone(t, one.now, one.paid...)
			ada := c.owner()
			c.is("PAY-AC16 before, it has", c.has(c.acme), one.had)
			paid := c.paidAll()
			own := c.allAgrees("plan.extra.on", ada)
			f := own.formTo(c.extraAt("mail") + "/stop")
			if f == nil || f.attr("data-confirm-title") != "Stop email?" || f.attr("data-confirm-yes") != "Stop on "+one.last || f.attr("data-confirm-no") != "Keep email" {
				t.Fatalf("plan.extra.stop the page has no form that asks %q, with %q and %q: %+v", "Stop email?", "Stop on "+one.last, "Keep email", f)
			}
			// The box and the page of its own ask the same.
			for from, words := range map[string]string{"the box": f.attr("data-confirm"), "the page": mainOf(c.asksToStop(ada, "Email")).reads()} {
				for _, want := range []string{"It works until " + one.last + ", which is paid.", one.says} {
					if !strings.Contains(plainWords(words), want) {
						t.Errorf("plan.extra.stop %s says %q, want %q", from, words, want)
					}
				}
				if strings.Contains(words, "no emails go out") != strings.Contains(one.says, "no emails go out") {
					t.Errorf("plan.extra.stop %s says %q of what comes after it", from, words)
				}
			}

			c.stops(ada, "Email")
			c.is("PAY-AC16 stopped, it has", c.has(c.acme), one.had)
			a := c.allAgrees("plan.extra.ending", ada)
			a.rowOf(t, "Email").saysAll(t, "plan.extra.ending", "until "+one.last, "430 emails for $7.00 a month.")
			// What the next payment is: that of the plan, and none where nothing goes on.
			if is := strings.Contains(a.words, "Next payment on"); is != (one.sum > 0) {
				t.Errorf("PAY-R9 that the page names a next payment is %v, and on the 1st %d is taken", is, one.sum)
			}

			turn := time.Date(one.now.Year(), one.now.Month()+1, 1, 0, 0, 0, 0, time.UTC)
			c.itIs(turn.Add(-time.Second))
			c.is("PAY-AC16 a second before midnight it has", c.has(c.acme), one.had)
			mended := c.stripe.Breaks("* *", stripetest.Away)
			c.itIs(turn)
			c.is("design E22 at midnight, with Stripe away, it has", c.has(c.acme), one.has)
			c.behind.Round(t.Context())
			c.is("design E22 after a night without Stripe it has", c.has(c.acme), one.has)
			mended()
			c.itIs(turn.Add(13 * time.Hour))
			c.takesOver()
			if one.sum > 0 {
				paid = strings.TrimSuffix(paid, "]") + fmt.Sprintf(" %d]", one.sum)
			} else {
				paid = strings.Replace(paid, "1 with", "0 with", 1)
			}
			c.is("PAY-AC16 on the 1st paid is", c.paidAll(), paid)
			c.is("PAY-AC16 in the new month it has", c.has(c.acme), one.has)
			ada = c.owner()
			c.allAgrees("PAY-AC16 in the new month", ada)

			// Then it is added anew, at the price of now, and paid once more.
			c.costs("mail", 900)
			c.takesOver()
			if one.sum > 0 {
				if o := c.offersExtra(ada, "mail"); o.monthly != 900 {
					t.Errorf("design E12 added anew it costs %d a month, want 900", o.monthly)
				}
				c.adds(ada, "mail")
			} else {
				p := c.ofStripe("PAY-AC16", ada.press(c.opensExtra(ada, "mail"), goOn, nil))
				c.pays(p)
				c.comes(ada, p.Back)
			}
			c.is("PAY-AC16 added anew it has", c.has(c.acme), one.had)
			if now := c.paidAll(); strings.Count(now, " ") != strings.Count(paid, " ")+1 {
				t.Errorf("PAY-AC16 added anew paid is %s, and before it was %s", now, paid)
			}
			c.allAgrees("PAY-AC16 added anew", ada)
		})
	}
}

// aPayerBesideNone is aPayer, with a plan "none" on sale that has no emails.
func aPayerBesideNone(t *testing.T, day time.Time, shorts ...string) *counter {
	t.Helper()
	c := aCounter(t, time.Date(day.Year(), day.Month()-1, 20, 12, 0, 0, 0, time.UTC))
	c.alsoSells("none", "None", 500, "formward=plan place=4 forms=14 users=12 submissions=1700 held_days=19 emails=0 agents=yes")
	c.paysFor(stripetest.Good, shorts...)
	c.itIs(day)
	c.takesOver()
	return c
}

// plainWords is a text without the signs that set a name apart.
func plainWords(text string) string { return plainly(answer{words: text}).words }

// TestAnExtraIsKeptAfterAll: as if nothing had been chosen, at the price that was paid before,
// and once however often it is asked. To add it again in that month is the same.
func TestAnExtraIsKeptAfterAll(t *testing.T) { // PAY-AC16, PAY-R3, PAY-R8, design E9, E12, plan.extra.ending
	t.Parallel()
	inTheLastSecond := at(2027, 4, 1, 0, 0).Add(-time.Second).Sub(midMarch())
	for what, one := range map[string]struct {
		paid  []string
		later time.Duration
		by    string // the button, or what else asks for it
		next  int64
	}{
		"at once":                                   {[]string{"small", "mail"}, time.Second, keepsIt, 1800},
		"in the last second":                        {[]string{"small", "mail"}, inTheLastSecond, keepsIt, 1800},
		"alone, on the first plan":                  {[]string{"mail"}, time.Hour, keepsIt, 700},
		"alone, in the last second":                 {[]string{"mail"}, inTheLastSecond, keepsIt, 700},
		"added again, from a page that was open":    {[]string{"small"}, time.Hour, "an old page", 1800},
		"added again, by the address":               {[]string{"small", "mail"}, time.Hour, "the address", 1800},
		"added again, by the address, on the first": {[]string{"mail"}, time.Hour, "the address", 700},
		"it isn't sold any more":                    {[]string{"small", "mail"}, time.Hour, "withdrawn", 1800},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), one.paid...)
			ada, mia := c.owner(), c.anotherOwner()
			var old namedSum
			if one.by == "an old page" {
				old = c.offersExtra(ada, "mail")
				c.adds(ada, "mail")
			}
			paid, has, there := c.paidAll(), c.has(c.acme), c.saidThere()
			c.stops(ada, "Email")
			c.costs("mail", 900) // for whoever buys it from now on
			if one.by == "withdrawn" {
				c.inStripe("POST", "products/"+c.product["mail"], "active", "false")
			}
			c.takesOver()
			c.passes(one.later)
			path, form := mia.fills(plainly(mia.at("/plan")).rowOf(t, "Email"), keepsIt, nil)
			var a answer
			switch one.by {
			case "an old page":
				a = plainly(ada.lands(c.notToStripe(what, ada.post(old.path, old.form))))
			case "the address":
				// Its page has no sum and no way to pay, but where it is kept.
				page := plainly(ada.lands(ada.get(ada.root + "/admin" + c.extraAt("mail"))))
				for _, no := range buttonsOf(page) {
					if no == goOn || strings.HasPrefix(no, addFor) {
						t.Errorf("PAY-AC16 one that ends is to be paid again: %q", no)
					}
				}
				if page.buttonOf(keepsIt) == nil {
					t.Fatalf("PAY-AC16 at %s one that ends can't be kept: %q", page.path, buttonsOf(page))
				}
				a = plainly(ada.lands(c.notToStripe(what, ada.press(page, keepsIt, nil))))
			default:
				a = c.keepsExtra(ada, "Email")
			}
			a.claims(t, "PAY-AC16 kept")
			c.is("PAY-AC16 kept, Stripe has", c.saidThere(), there)
			c.is("PAY-AC16 kept, paid is", c.paidAll(), paid)
			c.allAgrees("PAY-AC16 kept", ada).rowOf(t, "Email").saysAll(t, "design E12", "$7.00 a month")
			mia.lands(c.notToStripe("PAY-AC16 kept twice", mia.post(path, form)))
			c.is("PAY-AC16 kept twice, Stripe has", c.saidThere(), there)
			c.itIs(at(2027, 4, 1, 13, 0))
			c.takesOver()
			c.is("PAY-AC16 the next month it has", c.has(c.acme), has)
			c.is("PAY-AC16 the next month paid is", c.paidAll(), strings.TrimSuffix(paid, "]")+fmt.Sprintf(" %d]", one.next))
		})
	}
}

// TestAnExtraIsKeptTooLate: after midnight it is over, and Stripe itself takes ten hours more.
// What was kept then would be paid for with nobody having been told a sum.
func TestAnExtraIsKeptTooLate(t *testing.T) { // PAY-AC16, design E22
	t.Parallel()
	for what, one := range map[string]struct {
		paid []string
		has  string
		sums string
	}{ // the first is of 214 of the 672 hours of February
		"beside a plan": {[]string{"small", "mail"}, onSmall, "1 with [573 1800 1100]"},
		"alone":         {[]string{"mail"}, onStart, "0 with [223 700]"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), one.paid...)
			ada := c.owner()
			c.stops(ada, "Email")
			path, form := ada.fills(plainly(ada.at("/plan")).rowOf(t, "Email"), keepsIt, nil)
			c.itIs(at(2027, 4, 1, 0, 1))
			a := plainly(c.owner().lands(c.notToStripe("PAY-AC16 a minute after", c.owner().post(path, form))))
			mainOf(a).saysNone(t, "PAY-AC16 a minute after", "430 emails a month", "470 emails a month")
			c.is("PAY-AC16 a minute after it has", c.has(c.acme), one.has)
			c.itIs(at(2027, 4, 1, 13, 0))
			c.takesOver()
			c.is("PAY-AC16 that day it has", c.has(c.acme), one.has)
			c.is("PAY-AC16 with nothing for the extra that was over paid is", c.paidAll(), one.sums)
		})
	}
}

// ---- beside what else is noted ----

// TestAnExtraBesideAPlanThatChanges: a smaller plan, the first one, an end. The table says what is
// to hold now and from the 1st on, and nobody presses anything more.
func TestAnExtraBesideAPlanThatChanges(t *testing.T) { // PAY-AC16, PAY-AC14, design E9, E30
	t.Parallel()
	bothHold(t, map[string]besideIt{
		"a smaller plan, then stopped":                {[]string{"big", "mail"}, []string{"small", "mail"}, []anExtraPress{toStop("Email")}, "Big, Email; then Small"},
		"stopped, then a smaller plan":                {[]string{"big", "mail"}, nil, []anExtraPress{toStop("Email"), toGoDown("small")}, "Big, Email; then Small"},
		"the first plan, then stopped":                {[]string{"big", "mail"}, []string{"mail"}, []anExtraPress{toStop("Email")}, "Big, Email; then nothing"},
		"a smaller plan, stopped and kept":            {[]string{"big", "mail"}, []string{"small", "mail"}, []anExtraPress{toStop("Email"), toKeep("Email")}, "Big, Email; then Email, Small"},
		"the first plan, stopped and kept":            {[]string{"big", "mail"}, []string{"mail"}, []anExtraPress{toStop("Email"), toKeep("Email")}, "Big, Email; then Email"},
		"all ends, and the extra is kept":             {[]string{"big", "mail"}, []string{}, []anExtraPress{toKeep("Email")}, "Big, Email; then Email"},
		"a smaller plan, and one is added":            {[]string{"big"}, []string{"small"}, []anExtraPress{toAdd("mail")}, "Big, Email; then Email, Small"},
		"the first plan with one, another is added":   {[]string{"big", "room"}, []string{"room"}, []anExtraPress{toAdd("mail")}, "Big, Email, Room; then Email, Room"},
		"stopped, and the smaller plan is taken back": {[]string{"big", "mail"}, []string{"small", "mail"}, []anExtraPress{toStop("Email"), func(c *counter, v *visitor) { c.keeps(v) }}, "Big, Email; then Big"},
	})
}

// TestAnExtraBesideAnother: one is added, stopped or kept while another is stopped.
func TestAnExtraBesideAnother(t *testing.T) { // PAY-AC16, design E9, E30
	t.Parallel()
	bothHold(t, map[string]besideIt{
		"one is stopped, another is added":    {[]string{"small", "room"}, nil, []anExtraPress{toStop("Room"), toAdd("mail")}, "Email, Room, Small; then Email, Small"},
		"one is stopped, another too":         {[]string{"small", "room", "mail"}, nil, []anExtraPress{toStop("Room"), toStop("Email")}, "Email, Room, Small; then Small"},
		"both are stopped, on the first plan": {[]string{"room", "mail"}, nil, []anExtraPress{toStop("Room"), toStop("Email")}, "Email, Room; then nothing"},
		"both are stopped, and one is kept":   {[]string{"room", "mail"}, []string{}, []anExtraPress{toKeep("Room")}, "Email, Room; then Room"},
		"alone, one is added":                 {[]string{"mail"}, nil, []anExtraPress{toAdd("room")}, "Email, Room"},
		"alone and stopped, one is added":     {[]string{"mail"}, nil, []anExtraPress{toStop("Email"), toAdd("room")}, "Email, Room; then Room"},
	})
}

// anExtraPress is one press of an owner: an extra is stopped, kept or added, or the plan goes down.
type anExtraPress func(c *counter, v *visitor)

func toStop(name string) anExtraPress    { return func(c *counter, v *visitor) { c.stops(v, name) } }
func toKeep(name string) anExtraPress    { return func(c *counter, v *visitor) { c.keepsExtra(v, name) } }
func toAdd(short string) anExtraPress    { return func(c *counter, v *visitor) { c.adds(v, short) } }
func toGoDown(short string) anExtraPress { return func(c *counter, v *visitor) { c.goesDown(v, short) } }

// besideIt is what is paid and noted before, what an owner presses then, and what holds after it.
type besideIt struct {
	paid, notes []string
	does        []anExtraPress
	want        string
}

func bothHold(t *testing.T, all map[string]besideIt) {
	t.Helper()
	for what, one := range all {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, time.Date(2027, 2, 20, 12, 0, 0, 0, time.UTC))
			c.sellsRoom()
			c.paysFor(stripetest.Good, one.paid...)
			c.itIs(midMarch())
			c.takesOver()
			if one.notes != nil {
				c.notes(one.notes...)
			}
			ada := c.owner()
			c.allAgrees("design E30 before", ada)
			for _, do := range one.does {
				do(c, ada)
				c.allAgrees("design E30 meanwhile", ada)
				c.passes(time.Minute)
			}
			c.takesOver()
			c.behind.Round(t.Context())
			c.is("design E30 Stripe has", c.saidThere(), one.want)
			c.allAgrees("design E30", ada)
			now, then, is := strings.Cut(one.want, "; then ")
			if !is {
				then = now
			}
			c.itIs(at(2027, 4, 1, 0, 0)) // here it is the 1st, and at Stripe not yet
			plan, emails := c.gives(strings.Split(then, ", "))
			c.is("design E22 at midnight it has", c.has(c.acme), fmt.Sprintf("%s with %d emails", plan, emails))
			c.itIs(at(2027, 4, 1, 13, 0))
			c.takesOver()
			c.is("design E30 from the 1st Stripe has", c.saidThere(), strings.TrimPrefix(then, "nothing"))
			c.allAgrees("design E30 from the 1st", c.owner())
			want := int64(0)
			for name, cents := range map[string]int64{"Small": 1100, "Big": 3300, "Email": 700, "Room": 300} {
				if slices.Contains(strings.Split(then, ", "), name) {
					want += cents
				}
			}
			if all := c.billed(); want > 0 && all[len(all)-1] != want {
				t.Errorf("PAY-R8 on the 1st the invoices are %v, want %d in the last one", all, want)
			}
		})
	}
}

// TestNothingIsAddedToAPlanThatEnds: "Keep the plan" comes first, on the page and for a form that
// was open before. After that it can be added.
func TestNothingIsAddedToAPlanThatEnds(t *testing.T) { // PAY-AC16, design E9, the epic's T25
	t.Parallel()
	c := aPayer(t, midMarch(), "small")
	ada := c.owner()
	o := c.offersExtra(ada, "mail")
	c.notes()
	c.passes(time.Second)
	done, a := c.presses("PAY-AC16 while the plan runs out", ada, o)
	if done {
		t.Fatalf("PAY-AC16 it was added to a plan that ends: %s", c.saidThere())
	}
	for when, page := range map[string]answer{"sent": a, "opened": plainly(ada.lands(ada.get(ada.root + "/admin" + c.extraAt("mail"))))} {
		page.saysAll(t, "PAY-AC16 "+when+" while the plan runs out", "March 31")
		if page.buttonOf(keepMine) == nil && page.buttonOf("Keep the plan") == nil {
			t.Errorf("PAY-AC16 %s while the plan runs out %s has no way to keep it: %q", when, page.path, buttonsOf(page))
		}
		for _, one := range buttonsOf(page) {
			if one == goOn || strings.HasPrefix(one, addFor) {
				t.Errorf("PAY-AC16 %s while the plan runs out it has %q", when, one)
			}
		}
	}
	c.allAgrees("PAY-AC16 while the plan runs out", ada)
	c.keeps(ada)
	c.adds(ada, "mail")
	c.is("PAY-AC16 with the plan kept Stripe has", c.saidThere(), "Email, Small")
}

// TestAnExtraWhileAMonthIsUnpaid: first what is open is to be paid, so none is added. The page
// has no button for it, and a form that was open before changes nothing.
func TestAnExtraWhileAMonthIsUnpaid(t *testing.T) { // PAY-AC16, PAY-R12, design E30
	t.Parallel()
	c := aPayer(t, at(2027, 3, 31, 12, 0), "small", "mail")
	c.sellsRoom()
	c.picks(stripetest.Refused)
	ada := c.owner()
	o := c.offersExtra(ada, "room")
	stop, form := c.saysYes(ada, c.asksToStop(ada, "Email"))
	c.itIs(at(2027, 4, 1, 12, 0))
	c.takesOver()
	if owed := c.owed(); !slices.Equal(owed, []int64{1800}) {
		t.Fatalf("open are %v, so this tests nothing", owed)
	}
	was := c.saidThere()
	page := plainly(ada.lands(ada.get(ada.root + "/admin" + c.extraAt("room"))))
	for _, one := range buttonsOf(page) {
		if one == goOn || strings.HasPrefix(one, addFor) {
			t.Errorf("design E30 with a month unpaid the page of an extra has %q", one)
		}
	}
	for path, form := range map[string]url.Values{o.path: o.form, stop: form} {
		if a := plainly(ada.lands(c.notToStripe("design E30 with a month unpaid", ada.post(path, form)))); a.status != http.StatusOK {
			t.Errorf("design E30 with a month unpaid %s is answered %d", path, a.status)
		}
		c.is("design E30 with a month unpaid Stripe has", c.saidThere(), was)
	}
	c.is("PAY-R12 it still has", c.has(c.acme), mailOnMid)
	plainly(ada.at("/plan")).rowOf(t, "Email").saysAll(t, "PAY-R12", "on")
}

// TestAnExtraThatIsNoLongerSold is still theirs, at its price, and can be stopped. When it is over
// it is nowhere any more, and nobody else ever saw it.
func TestAnExtraThatIsNoLongerSold(t *testing.T) { // PAY-AC4, PAY-AC16, PAY-R3
	t.Parallel()
	c := aPayer(t, midMarch(), "small", "mail")
	c.inStripe("POST", "products/"+c.product["mail"], "active", "false")
	c.takesOver()
	ada, ben := c.owner(), c.as(c.ben, c.box)
	c.is("PAY-R3 it has", c.has(c.acme), mailOnMid)
	c.allAgrees("PAY-R3", ada).rowOf(t, "Email").saysAll(t, "PAY-R3", "430 emails for $7.00 a month.")
	for _, path := range []string{"/plan", thePlans} {
		plainly(mainOf(ben.at(path))).saysNone(t, "PAY-AC4 somebody else, "+path, "Extras", "430 emails")
	}
	c.stops(ada, "Email")
	c.allAgrees("PAY-R3 stopped", ada)
	c.itIs(at(2027, 4, 1, 13, 0))
	c.takesOver()
	ada = c.owner()
	c.is("PAY-R3 when it is over it has", c.has(c.acme), onSmall)
	plainly(mainOf(c.allAgrees("PAY-R3 when it is over", ada))).saysNone(t, "PAY-R3 when it is over", "Extras")
}

// TestAnExtraThatGivesFormsIsStopped, also where more were made with it: whoever stops one stops
// paying. The question says how many there are to be, all that is there works, and none is new.
func TestAnExtraThatGivesFormsIsStopped(t *testing.T) { // PAY-AC16, PAY-R8, design E10
	t.Parallel()
	c := aCounter(t, time.Date(2027, 2, 20, 12, 0, 0, 0, time.UTC))
	c.sellsRoom()
	c.paysFor(stripetest.Good, "room")
	c.itIs(midMarch())
	c.takesOver()
	ada := c.owner()
	c.hasForms(ada, 5) // the first plan has three
	mainOf(c.asksToStop(ada, "Room")).saysAll(t, "plan.extra.stop", "Stop Room?", "It works until March 31, which is paid.", "After that you have 3 forms.")
	c.stops(ada, "Room")
	c.itIs(at(2027, 4, 1, 13, 0))
	c.takesOver()
	ada = c.owner()
	c.allAgrees("design E10", ada)
	if n, err := c.main.Forms(c.acme); err != nil || n != 5 {
		t.Errorf("design E10 there are %d forms, %v, want all 5", n, err)
	}
	thanked(t, "a message", writes(t, c.hosted, 1, "/f/zz-acme-f", chrome, "name=Joe&message=zz-still"))
	if got := c.fate(c.acme, "zz-still"); got.In != 1 {
		t.Errorf("design E10 the message is %+v, want it in the inbox", got)
	}
	if a := ada.at("/forms/new"); a.formTo("/admin/forms/new") != nil {
		t.Error("design E10 a new form can be made")
	}
}

// ---- who may ----

// TestNobodyButAnOwnerTouchesAnExtra, with what an owner's pages would send: to add one, to stop
// one, to keep one, and to another card.
func TestNobodyButAnOwnerTouchesAnExtra(t *testing.T) { // PAY-AC16, PAY-AC11, PAY-R5
	t.Parallel()
	c := aPayer(t, midMarch(), "small", "mail")
	c.sellsRoom()
	ada := c.owner()
	// An admin sees what there is and what is used of it, and no price and no button.
	c.becomes(c.mia, c.acme, roles.Admin)
	a := plainly(mainOf(c.as(c.mia, c.acme).at("/plan")))
	a.saysAll(t, "plan.usage.admin", emailRow, "of 470", "470 emails a month", whoCan)
	a.saysNone(t, "plan.usage.admin", "$", "Add", stopsIt, keepsIt)
	if strings.Contains(a.body, extrasAt) {
		t.Error("PAY-R5 the page leads an admin to an extra")
	}

	add := c.offersExtra(ada, "room")
	stop, stopped := c.saysYes(ada, c.asksToStop(ada, "Email"))
	c.stops(ada, "Email")
	keep, kept := ada.fills(plainly(ada.at("/plan")).rowOf(t, "Email"), keepsIt, nil)
	sent := map[string]url.Values{add.path: add.form, stop: stopped, keep: kept, ada.root + "/admin" + c.extraAt("room") + "/card": {}}
	if len(sent) != 4 {
		t.Fatalf("the four ways have the addresses %q", slices.Collect(maps.Keys(sent)))
	}
	c.nobodyElseSends(ada, sent)
	c.keepsExtra(ada, "Email") // it is as it was, for whoever may
	c.is("PAY-AC11 kept by the owner Stripe has", c.saidThere(), "Email, Small")
}

// TestWithNoExtraNothingIsStoppedOrKept: forms that are sent where there is nothing to change.
func TestWithNoExtraNothingIsStoppedOrKept(t *testing.T) { // PAY-AC16, PAY-R5
	t.Parallel()
	for what, one := range map[string]struct {
		paid []string
		want string
	}{"who pays nothing": {nil, ""}, "who pays for a plan alone": {[]string{"small"}, "Small"}, "who has it, and it goes on": {[]string{"small", "mail"}, "Email, Small"}} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			if one.paid != nil {
				c.paysFor(stripetest.Good, one.paid...)
			}
			ada, writes := c.owner(), c.writes()
			ways := []string{c.extraAt("mail") + "/keep", extrasAt + "/prod_never/keep", extrasAt + "/prod_never/stop", extrasAt + "/" + c.product["small"] + "/stop"}
			if len(one.paid) < 2 {
				ways = append(ways, c.extraAt("mail")+"/stop")
			}
			for _, path := range ways {
				a := ada.post(ada.root+"/admin"+path, nil)
				if a.status >= 500 || strings.Contains(a.to, "://") || a.status == http.StatusNotFound && strings.HasPrefix(path, c.extraAt("mail")) {
					t.Errorf("PAY-AC16 %s is answered %d, to %q", path, a.status, a.to)
				}
				c.is("PAY-AC16 after "+path+" Stripe has", c.saidThere(), one.want)
			}
			if n := c.writes() - writes; n != 0 {
				t.Errorf("PAY-AC16 with nothing to change something was asked to change at Stripe %d times", n)
			}
			// Whoever has it already is not asked to pay for it again.
			if len(one.paid) == 2 {
				paid := c.paidAll()
				a := plainly(ada.lands(ada.get(ada.root + "/admin" + c.extraAt("mail"))))
				for _, no := range buttonsOf(a) {
					if no == goOn || strings.HasPrefix(no, addFor) {
						t.Errorf("PAY-AC16 one that is there already can be paid again: %q", no)
					}
				}
				ada.lands(c.notToStripe("PAY-AC16 added where it is there", ada.post(ada.root+"/admin"+c.extraAt("mail"), nil)))
				c.is("PAY-AC16 paid is", c.paidAll(), paid)
			}
		})
	}
}
