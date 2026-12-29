package main

import (
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The first payment, from the page of the plans to the inbox (T22 of phase 3). The driver is in
// hosted_counter_test.go; several at once and a Stripe that is away are in
// hosted_pay_twice_test.go, and who may do it in hosted_pay_who_test.go.

// TestTheSumOnThePageIsTheSumThatIsPaid, for the days that are left, whatever the hour and the
// month: what the page says, what the payment page asks for and what the invoice has.
func TestTheSumOnThePageIsTheSumThatIsPaid(t *testing.T) { // PAY-AC7, PAY-R9, PAY-D7, plan.pay.first
	t.Parallel()
	at := func(year int, month time.Month, day, hour, minute, second int) time.Time {
		return time.Date(year, month, day, hour, minute, second, 0, time.UTC)
	}
	for what, one := range map[string]struct {
		now  time.Time
		next string
	}{
		"in the middle of January":         {at(2027, 1, 20, 12, 0, 0), "February 1, 2027"},
		"in the middle of February":        {at(2027, 2, 14, 7, 13, 59), "March 1, 2027"},
		"on the 1st, before 10:00 UTC":     {at(2027, 4, 1, 3, 0, 0), "April 1, 2027"},
		"on the 1st, at 10:00 UTC":         {at(2027, 4, 1, 10, 0, 0), "May 1, 2027"},
		"on the 31st":                      {at(2027, 3, 31, 1, 2, 3), "April 1, 2027"},
		"at the turn of the year":          {at(2027, 12, 31, 23, 59, 59), "January 1, 2028"},
		"on the last day of a leap year's": {at(2028, 2, 29, 12, 0, 0), "March 1, 2028"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, one.now)
			ada, ben := c.owner(), c.as(c.ben, c.box)
			for who, extras := range map[*visitor][]string{ada: nil, ben: {"mail"}} {
				page := c.opensPay(who, "big")
				page.saysAll(t, "plan.pay.first", "Upgrade to the Big plan", "You type your card on the page of Stripe", "The receipt comes from Link")
				if got := page.said(t, "Plan"); got != "Big" {
					t.Errorf("plan.pay.first the plan is %q", got)
				}
				if got := page.said(t, "Every month"); got != "$33.00, tax included" {
					t.Errorf("PAY-AC7 every month is %q", got)
				}
				if got := page.said(t, "Next payment"); got != one.next {
					t.Errorf("PAY-AC7 the next payment is on %q, want %s", got, one.next)
				}
				path, form := c.ticks(who, page, goOn, extras...)
				p := c.ofStripe(what, who.post(path, form))
				today, sum := page.said(t, "Today"), p.Cents
				if extras != nil { // each of the two is named, and rounded by itself
					box := regexp.MustCompile(`\$7\.00 a month, \$([\d.]+) today`).FindStringSubmatch(page.reads())
					if box == nil {
						t.Fatalf("plan.pay.first the extra doesn't say what it costs: %.600s", mainOf(page).words)
					}
					sum -= centsIn(t, box[1])
				}
				if !strings.HasPrefix(today, dollars(sum)+", ") {
					t.Errorf("PAY-AC7 the page says %q today, and the payment page asks for %s, %s of it for the plan", today, dollars(p.Cents), dollars(sum))
				}
				if near := strings.Contains(today, "or with the payment on the 1st"); near != (sum < 100) || !near && !strings.HasSuffix(today, "for the days left this month") {
					t.Errorf("design E27 the page says %q today", today)
				}
				c.pays(p)
				if got := c.pageBy(p.URL, p.ID).Cents; got != p.Cents {
					t.Errorf("PAY-AC7 the payment page asked for %d, and the invoice has %d", p.Cents, got)
				}
			}
			// The next month is paid whole, on the 1st at 10:00 UTC.
			before := len(c.invoices())
			turn, _ := time.Parse("January 2, 2006", one.next)
			c.itIs(turn.Add(10*time.Hour - time.Second))
			if n := len(c.invoices()); n != before {
				t.Errorf("PAY-AC7 a second before 10:00 UTC on the 1st %d months are charged", n-before)
			}
			c.itIs(turn.Add(13 * time.Hour))
			got := c.invoices()[before:]
			slices.Sort(got)
			if !slices.Equal(got, []int64{3300, 4000}) {
				t.Errorf("PAY-AC7 on the 1st %v is charged, want the plan alone for one, and with the extra for the other", got)
			}
		})
	}
}

// invoices are the sums of all of them, the oldest first, without what a small first sum adds.
func (c *counter) invoices() (all []int64) {
	c.t.Helper()
	rows, _ := c.inStripe("GET", "invoices", "limit", "100")["data"].([]any)
	for _, one := range slices.Backward(rows) {
		all = append(all, int64(one.(map[string]any)["total"].(float64)))
	}
	return all
}

func centsIn(t *testing.T, dollars string) int64 {
	t.Helper()
	if dollars == "0" {
		return 0
	}
	var whole, cents int64
	if _, err := fmt.Sscanf(dollars, "%d.%02d", &whole, &cents); err != nil {
		t.Fatalf("%q is no sum: %v", dollars, err)
	}
	return whole*100 + cents
}

// TestTimeThatPassesNeverMakesItDearer: between the page and the button hours can go by. Then
// the days left are fewer. Over the 1st the whole new month is to be paid, and that is said first.
func TestTimeThatPassesNeverMakesItDearer(t *testing.T) { // PAY-AC7, PAY-R9, design E26
	t.Parallel()
	c := aCounter(t, time.Date(2027, 1, 31, 20, 0, 0, 0, time.UTC))
	ada := c.owner()
	page := c.opensPay(ada, "big")
	was := centsIn(t, strings.TrimPrefix(strings.SplitN(page.said(t, "Today"), ",", 2)[0], "$"))
	path, form := c.ticks(ada, page, goOn)
	c.passes(3 * time.Hour)
	p := c.ofStripe("three hours later", ada.post(path, form))
	if p.Cents > was {
		t.Errorf("PAY-AC7 the page said %d, and three hours later %d is asked for", was, p.Cents)
	}

	c.itIs(time.Date(2027, 2, 1, 10, 0, 1, 0, time.UTC))
	ada = c.owner()
	c.is("design E26 when the month has turned open are", fmt.Sprint(len(c.open())), "0")
	a := plainly(ada.lands(c.notToStripe("PAY-R9 when the month has turned", ada.post(path, form))))
	if got := a.said(t, "Today"); !strings.HasPrefix(got, "$33.00") {
		t.Errorf("PAY-R9 the page that comes says %q today, want the whole new month", got)
	}
	a.saysAll(t, "design E26", "March 1, 2027", goOn)
	path, form = c.ticks(ada, a, goOn)
	if p := c.ofStripe("with the new sum named", ada.post(path, form)); p.Cents != 3300 {
		t.Errorf("PAY-AC7 the payment page asks for %d, want 3300", p.Cents)
	}
}

// notToStripe fails where an answer leads to a payment page.
func (c *counter) notToStripe(what string, a answer) answer {
	c.t.Helper()
	if strings.Contains(a.to, "://") || a.status >= 500 {
		c.t.Fatalf("%s it is answered %d, to %q, want a page of ours", what, a.status, a.to)
	}
	return a
}

var inTheInbox = regexp.MustCompile(`Your (\d+) waiting messages? (?:is|are) in the inbox\.`)

// TestAnOwnerPaysAndHasThePlan: the page says so once, with how many of the messages that waited
// came in, where there were some. They are in the inbox by then, the oldest first.
func TestAnOwnerPaysAndHasThePlan(t *testing.T) { // PAY-AC7, PAY-R7, plan.choose.done
	t.Parallel()
	for waiting, one := range map[int]struct{ in, room int }{0: {0, 0}, 1: {1, 0}, 42: {42, 0}, 5: {2, 5}} {
		t.Run(fmt.Sprint(waiting, " wait"), func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			if one.room > 0 { // there are three of this month in Acme, or none where they are older
				c.inStripe("POST", "products/"+c.product["small"], "metadata[submissions]", fmt.Sprint(c.ofThisMonth()+one.in))
				c.takesOver()
			}
			if waiting > 0 {
				c.waitsSince(1, "zz-acme-f", "", waiting)
			}
			ada := c.owner()
			a := c.buys(ada, "small")
			c.is("PAY-AC7 paid and back it has", c.has(c.acme), onSmall)
			if a.path != ada.root+"/admin/plan" && !strings.HasPrefix(a.path, ada.root+"/admin/plan?") {
				t.Errorf("plan.choose.done it ends at %s, want the page of the plan", a.path)
			}
			a.saysAll(t, "plan.choose.done", "Acme zz-acme is on the Small plan now.", "13 forms", "Next payment on April 1, 2027.")
			said := inTheInbox.FindStringSubmatch(a.reads())
			switch {
			case one.in == 0 && said != nil:
				t.Errorf("PAY-AC7 nothing waited, and it says %q", said[0])
			case one.in > 0 && (said == nil || said[1] != fmt.Sprint(one.in)):
				t.Errorf("PAY-AC7 of %d that waited %d came in, and it says %q: %.500s", waiting, one.in, said, mainOf(a).words)
			}
			if in := c.cameIn(); len(in) != one.in {
				t.Errorf("PAY-AC7 %d are in the inbox, want %d", len(in), one.in)
			} else if one.room > 0 && !slices.Equal(in, []string{"qq-zz-acme-f-1-0", "qq-zz-acme-f-1-1"}) {
				t.Errorf("PAY-AC7 with room for two %q are in, want the oldest", in)
			}
			again := plainly(ada.at("/plan"))
			again.saysAll(t, "plan.choose.done", "Acme zz-acme is on the Small plan.")
			mainOf(again).saysNone(t, "plan.choose.done, a second time", "plan now", "in the inbox")
			if to := again.link(t, "Change plan"); to != ada.root+"/admin"+thePlans {
				t.Errorf("PAY-AC7 with a plan that is paid the page leads to %q", to)
			}
			plainly(ada.at(thePlans)).cardOf(t, "Small").saysAll(t, "plan.choose.three", "your plan")
			if way, err := c.main.Checkout(c.acme); err != nil || way.Key != "" {
				t.Errorf("design §2 paid, the way to the payment page is still kept: %+v, %v", way, err)
			}
		})
	}
}

// ofThisMonth is how many messages Acme has had this month.
func (c *counter) ofThisMonth() (n int) {
	c.t.Helper()
	c.in(c.acme, func(s *store.Store) {
		tally, err := s.Tally(c.now().UTC().Format("2006-01"))
		c.must(err)
		n = tally.Accepted
	})
	return n
}

// cameIn are those of waitsSince that are in the inbox.
func (c *counter) cameIn() (ids []string) {
	c.t.Helper()
	c.in(c.acme, func(s *store.Store) {
		rows, err := s.DB().Query("SELECT id FROM submissions WHERE id LIKE 'qq-%' ORDER BY id")
		c.must(err)
		defer rows.Close()
		for rows.Next() {
			var id string
			c.must(rows.Scan(&id))
			ids = append(ids, id)
		}
		c.must(rows.Err())
	})
	var in []string
	for _, id := range ids {
		if a := c.owner().get(rootOf(c.acme) + "/admin/forms/zz-acme-f/submissions/" + id); a.status == http.StatusOK {
			in = append(in, id)
		}
	}
	return in
}

// TestAPageOverTheTurnOfAMonth: opened last evening, it is paid after midnight, or it can't be
// any more. The new month is paid once.
func TestAPageOverTheTurnOfAMonth(t *testing.T) { // PAY-AC7, PAY-AC13, design E26
	t.Parallel()
	turn := time.Date(2027, 2, 1, 10, 0, 0, 0, time.UTC)
	for what, one := range map[string]struct {
		opened, paid time.Time
		open         bool
		new          string // what another page asks for, where this one can't be paid
	}{
		"after midnight":                       {turn.Add(-14 * time.Hour), turn.Add(-9 * time.Hour), true, ""},
		"after the turn":                       {turn.Add(-14 * time.Hour), turn.Add(time.Minute), false, "$11.00"},
		"opened minutes before, soon after":    {turn.Add(-10 * time.Minute), turn.Add(10 * time.Minute), true, ""},
		"opened minutes before, an hour later": {turn.Add(-10 * time.Minute), turn.Add(time.Hour), false, "$10.98"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, one.opened)
			ada := c.owner()
			p := c.ofStripe(what, c.goesOn(ada, "small"))
			c.itIs(one.paid)
			err := c.stripe.Pays(p.URL, stripetest.Good)
			if (err == nil) != one.open {
				t.Fatalf("design E26 %s it can be paid: %v (%v), want %v", what, err == nil, err, one.open)
			}
			if !one.open {
				a := c.comes(ada, p.Left)
				a.saysAll(t, "design E26 "+what, "Choose a plan")
				c.is("design E26 "+what+" it has", c.has(c.acme), onStart)
				if got := c.opensPay(ada, "small").said(t, "Today"); !strings.HasPrefix(got, one.new+",") {
					t.Errorf("design E26 the new page says %q today, want %s", got, one.new)
				}
				return
			}
			c.comes(ada, p.Back)
			c.is("PAY-AC7 "+what+" it has", c.has(c.acme), onSmall)
			c.itIs(turn.Add(24 * time.Hour))
			whole := 0
			for _, sum := range c.invoices() {
				if sum == 1100 {
					whole++
				}
			}
			if whole != 1 {
				t.Errorf("PAY-AC7 %s the invoices are %v, want the new month in one of them", what, c.invoices())
			}
		})
	}
}

// TestBackBeforeStripesWord: the page says that the payment is being confirmed, and nothing of
// how it ended, however long it takes; after a while that it goes on by itself. The old limits hold until Stripe says otherwise.
func TestBackBeforeStripesWord(t *testing.T) { // PAY-AC8, design E2, plan.pay.waits
	t.Parallel()
	const (
		waits = "Your payment is being confirmed. It usually takes a few seconds, and you can leave this page."
		still = "Your payment is still being confirmed. This goes on by itself, and you can leave this page."
	)
	for what, how := range map[string]stripetest.Trouble{"Stripe answers errors": stripetest.Fails, "Stripe can't be reached": stripetest.Away} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			ada, mia := c.owner(), c.anotherOwner()
			c.waitsSince(1, "zz-acme-f", "", 3)
			p := c.ofStripe(what, c.goesOn(ada, "small"))
			c.pays(p)
			mended := c.stripe.Breaks("GET *", how)
			a := c.comes(ada, p.Back)
			a.saysAll(t, "plan.pay.waits", waits, "Acme zz-acme is on the Start plan.", "of 70", "3 forms")
			a.claims(t, "plan.pay.waits "+what)
			for _, one := range []struct {
				later time.Duration
				says  string
			}{{time.Second, waits}, {90 * time.Second, "being confirmed."}, {time.Hour, still}} {
				later := one.later
				c.passes(later)
				for _, v := range []*visitor{ada, mia} { // the page is of the organization, not of a browser
					b := plainly(v.at("/plan"))
					b.saysAll(t, fmt.Sprint("PAY-AC8 ", later, " later"), one.says)
					b.claims(t, fmt.Sprint("PAY-AC8 ", later, " later"))
				}
				c.is("PAY-AC8 meanwhile it has", c.has(c.acme), onStart)
			}
			// Everybody else's page has no word of it.
			c.becomes(c.mia, c.acme, "admin")
			plainly(mainOf(mia.at("/plan"))).saysNone(t, "PAY-AC8, PAY-R5", "being confirmed")
			plainly(mainOf(c.as(c.ben, c.box).at("/plan"))).saysNone(t, "PAY-AC8", "being confirmed")

			mended()
			c.takesOver() // that it is found without news is tested in internal/hosted/await_test.go
			done := plainly(ada.at("/plan"))
			c.is("PAY-AC8 with Stripe's word it has", c.has(c.acme), onSmall)
			mainOf(done).saysNone(t, "PAY-AC8 with Stripe's word", "being confirmed")
			done.saysAll(t, "PAY-AC8 with Stripe's word", "is on the Small plan")
			c.is("PAY-AC15 paid is", c.paidAll(), "1 with [423]")
		})
	}
}

// untilItHas opens the page of the plan until the plan is there and nothing is being confirmed any
// more, as somebody who looks again and again, or whose page does: who asks Stripe then may be the
// page or the service itself. The plan is there a moment before the note that it is being confirmed
// goes.
func (c *counter) untilItHas(v *visitor, want string) (a answer) {
	c.t.Helper()
	tries := 0
	// The service looks beside the page, by the clock of this computer: every four seconds.
	support.Comes(c.t, "PAY-AC8 the page of the plan to have "+want, func() (any, bool) {
		if tries++; tries > 1 && tries <= 20 {
			c.passes(5 * time.Second)
		}
		has := c.has(c.acme) // read first, so that the page is of a moment at which it was there
		a = plainly(v.at("/plan"))
		words := mainOf(a).words
		return fmt.Sprintf("%s: %.400s", has, words), has == want && !strings.Contains(words, beingAsked)
	})
	return a
}

// TestTheWordComesByNewsWhileNobodyLooks, and the page is right at the next look.
func TestTheWordComesByNewsWhileNobodyLooks(t *testing.T) { // PAY-AC8, PAY-R14
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada := c.owner()
	p := c.ofStripe("PAY-AC8", c.goesOn(ada, "small"))
	c.pays(p) // and she never comes back
	plainly(mainOf(ada.at("/plan"))).claims(t, "PAY-AC8 before anybody has looked")
	c.takesOver()
	c.is("PAY-AC8 with the news it has", c.has(c.acme), onSmall)
	a := plainly(ada.at("/plan"))
	a.saysAll(t, "PAY-AC8", "Acme zz-acme is on the Small plan")
	c.comes(ada, p.Back).saysAll(t, "PAY-AC8 and the way back, an hour later", "is on the Small plan")
	c.comes(ada, p.Left).saysNone(t, "PAY-AC9 the other way back, once it is paid", "Nothing was paid", "nothing changed")
}

// TestTheWayBackGivesNothing to somebody who opens it by hand, whatever they write behind it.
func TestTheWayBackGivesNothing(t *testing.T) { // PAY-AC8, PAY-R7
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada, ben := c.owner(), c.as(c.ben, c.box)
	theirs := c.ofStripe("PAY-AC8", ben.post(c.ticks(ben, c.opensPay(ben, "big"), goOn)))
	plainly(mainOf(ada.at("/plan"))).saysNone(t, "PAY-AC8", "being confirmed")
	back := strings.Replace(theirs.Back, rootOf(c.box), rootOf(c.acme), 1)
	c.comes(ada, back).claims(t, "PAY-AC8 with nothing asked for")
	c.is("PAY-AC8 without a payment it has", c.has(c.acme), onStart)

	mine := c.ofStripe("PAY-AC8", c.goesOn(ada, "small"))
	c.pays(theirs)
	joint := "?"
	if strings.Contains(mine.Back, "?") {
		joint = "&"
	}
	sub := c.inStripe("GET", "checkout/sessions/"+theirs.ID)["subscription"]
	for what, more := range map[string]string{"nothing": "", "a made-up payment": "session_id=cs_test_never&payment_intent=pi_never", "its own open one": "session_id=" + mine.ID,
		"the one that another organization paid": fmt.Sprintf("session_id=%s&subscription=%s&customer=%s&organization=%s&plan=%s", theirs.ID, sub, c.inStripe("GET", "checkout/sessions/"+theirs.ID)["customer"], c.box, c.product["big"])} {
		a := c.comes(ada, mine.Back+joint+more)
		a.claims(t, "PAY-AC8 with "+what)
		a.saysNone(t, "PAY-AC8 with "+what, "Big plan", "Boxworks", "zz-box", "is on the Small plan")
		c.is("PAY-AC8 with "+what+" behind it, it has", c.has(c.acme), onStart)
	}
	c.is("PAY-AC8 and the other has what it paid", func() string { c.comesTo(ben, theirs.Back); return c.has(c.box) }(), onBig)
	// The page that is still open says no word for ever.
	c.passes(25 * time.Hour)
	c.behind.LookAtStripe(t.Context())
	plainly(mainOf(c.owner().at("/plan"))).saysNone(t, "PAY-AC8 when the page has run out", "being confirmed")
	c.pages(1)
}

// comesTo is comes for a link of another organization.
func (c *counter) comesTo(v *visitor, link string) answer {
	c.t.Helper()
	return plainly(v.lands(v.get(strings.TrimPrefix(link, c.site))))
}

// pages fails unless so many subscriptions are there.
func (c *counter) pages(want int) {
	c.t.Helper()
	if got := c.paidAll(); !strings.HasPrefix(got, fmt.Sprint(want, " with ")) {
		c.t.Errorf("there are %s, want %d subscriptions", got, want)
	}
}

// TestBackWithoutPaying: nothing was paid and nothing changed, on that day and by the same link on
// another one. Stripe is asked before that is said.
func TestBackWithoutPaying(t *testing.T) { // PAY-AC9, plan.pay.nothing, design E29
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada := c.owner()
	p := c.ofStripe("PAY-AC9", c.goesOn(ada, "small"))
	a := c.comes(ada, p.Left)
	a.saysAll(t, "plan.pay.nothing", "Nothing was paid, and nothing changed.", "Choose a plan")
	if a.plansOn("Small") == nil {
		t.Errorf("plan.pay.nothing the plans aren't on it: %.300s", mainOf(a).words)
	}
	mended := c.stripe.Breaks("* *", stripetest.Fails)
	a = c.comes(ada, p.Left)
	a.claims(t, "PAY-AC9 while Stripe answers errors")
	a.saysAll(t, "PAY-AC9 while Stripe answers errors", "Choose a plan")
	mended()

	c.passes(49 * time.Hour)
	ada = c.owner()
	c.comes(ada, p.Left).saysAll(t, "PAY-AC9 two days later, by the old link", "Nothing was paid, and nothing changed.")
	c.is("PAY-AC9 it has", c.has(c.acme), onStart)
	if again := c.ofStripe("PAY-AC9 the same choice, two days later", c.goesOn(ada, "small")); again.Status != "open" {
		t.Errorf("PAY-AC9 the payment page is %s", again.Status)
	} else {
		c.pays(again)
	}
	c.is("PAY-AC15 paid is", c.paidAll(), "1 with [350]")
}

// TestAPageThatWasLeftCanNotBePaidAfterAnotherChoice.
func TestAPageThatWasLeftCanNotBePaidAfterAnotherChoice(t *testing.T) { // PAY-AC9, PAY-AC15, design E29
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada := c.owner()
	first := c.ofStripe("the first choice", c.goesOn(ada, "small"))
	c.comes(ada, first.Left)
	second := c.ofStripe("with an extra", c.goesOn(ada, "small", "mail"))
	third := c.ofStripe("another plan", c.goesOn(ada, "big"))
	for what, p := range map[string]page{"first": first, "second": second} {
		if err := c.stripe.Pays(p.URL, stripetest.Good); err == nil {
			t.Errorf("PAY-AC9 the %s page can still be paid", what)
		}
	}
	c.pays(third)
	c.comes(ada, third.Back)
	c.is("PAY-AC15 it has", c.has(c.acme), onBig)
	c.pages(1)
}

// TestWhatAFormSendsDecidesWhichPlanAndNothingElse.
func TestWhatAFormSendsDecidesWhichPlanAndNothingElse(t *testing.T) { // PAY-R5, PAY-R9, PAY-AC7
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada := c.owner()
	page := c.opensPay(ada, "big")
	path, honest := c.ticks(ada, page, goOn, "mail")
	for name, values := range honest {
		for _, value := range values {
			if regexp.MustCompile(`price_|cus_|sub_|https?:|\d{3,}`).MatchString(strings.ReplaceAll(value, c.product["mail"], "")) {
				t.Errorf("PAY-R9 the form sends %s=%q: no price, sum, moment or customer is to come from it", name, value)
			}
		}
	}
	sent := url.Values{}
	for name, values := range honest {
		sent[name] = slices.Clone(values)
	}
	for name, value := range map[string]string{"price": c.price["start"], "prices": c.price["small"], "line_items[0][price]": c.price["start"], "amount": "1", "sum": "1", "today": "0", "cents": "1", "currency": "jpy",
		"at": "2020-01-01", "now": "0", "moment": "0", "until": "0", "customer": "cus_never", "email": "eve@people.example", "organization": c.box, "org": c.box, "by": c.ben.ID,
		"back": "https://eve.example/", "left": "https://eve.example/", "success_url": "https://eve.example/", "cancel_url": "https://eve.example/", "next": "//eve.example/", "key": "zz", "plan": c.product["small"]} {
		sent.Set(name, value)
	}
	hostile := ada.post(path+"?success_url=https://eve.example/&price="+c.price["start"], sent)
	p := c.ofStripe("PAY-R9 with made-up fields", hostile)
	is := c.inStripe("GET", "checkout/sessions/"+p.ID)
	customer := c.inStripe("GET", "customers/"+fmt.Sprint(is["customer"]))
	for what, got := range map[string][2]string{
		"the sum":          {fmt.Sprint(p.Cents), "1538"}, // 1269 and 269
		"the organization": {fmt.Sprint(customer["metadata"].(map[string]any)["organization"]), c.acme},
		"the email":        {fmt.Sprint(customer["email"]), c.ada.Username},
		"the way back":     {fmt.Sprint(strings.HasPrefix(p.Back, site+rootOf(c.acme)+"/admin/plan")), "true"},
		"the other way":    {fmt.Sprint(strings.HasPrefix(p.Left, site+rootOf(c.acme)+"/admin/plan")), "true"},
	} {
		if got[0] != got[1] {
			t.Errorf("PAY-R9 with made-up fields %s is %s, want %s", what, got[0], got[1])
		}
	}
	if strings.Contains(p.Back+p.Left, "eve.example") {
		t.Errorf("PAY-R9 the payment page leads to %q and %q", p.Back, p.Left)
	}
	c.pays(p)
	c.comes(ada, p.Back)
	c.is("PAY-R9 it has", c.has(c.acme), "Big with 840 emails")
}

// TestTheWayBackIsOnTheServicesOwnAddress, whatever host a request names.
func TestTheWayBackIsOnTheServicesOwnAddress(t *testing.T) { // PAY-R9, design §3
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada := c.owner()
	path, form := c.ticks(ada, c.opensPay(ada, "small"), goOn)
	req := httptest.NewRequest("POST", site+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", urlencoded)
	req.Header.Set("X-Forwarded-Host", "eve.example")
	req.Host = "eve.example"
	a := ada.send(req)
	if strings.Contains(a.to, "eve.example") {
		t.Errorf("PAY-R9 it leads to %q", a.to)
	}
	for _, p := range c.opened() {
		if !strings.HasPrefix(p.Back, site+"/") || !strings.HasPrefix(p.Left, site+"/") {
			t.Errorf("PAY-R9 a payment page leads back to %q and %q", p.Back, p.Left)
		}
	}
}

// TestWhatIsNotSoldIsNotPaidFor: a plan or an extra that never was, one of the other kind, the
// plan they have, the one that is free, and what was withdrawn since the page was opened.
func TestWhatIsNotSoldIsNotPaidFor(t *testing.T) { // PAY-AC4, PAY-AC7, PAY-R9
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada := c.owner()
	path, form := c.ticks(ada, c.opensPay(ada, "small"), goOn, "mail")
	for what, short := range map[string]string{"the plan they have, which is free": c.product["start"], "an extra": c.product["mail"], "a price": c.price["small"], "one that never was": "prod_never",
		"a path": "..%2f..%2fplan", "a wrong letter": "%ff", "SQL": "'%20OR%201=1%20--"} {
		asked := len(c.stripe.Asked())
		at := ada.root + "/admin" + thePlans + "/" + short
		for method, a := range map[string]answer{"GET": ada.get(at), "POST": ada.post(at, form)} {
			if a.status >= 500 || strings.Contains(a.to, "://") || a.buttonOf(goOn) != nil {
				t.Errorf("PAY-R9 %s of %s is answered %d, to %q", method, what, a.status, a.to)
			}
		}
		if n := len(c.stripe.Asked()) - asked; n != 0 {
			t.Errorf("PAY-R9 for %s Stripe is asked %d times", what, n)
		}
	}
	// An extra that she ticked and that is withdrawn is not left out in silence.
	c.inStripe("POST", "products/"+c.product["mail"], "active", "false")
	c.takesOver()
	a := plainly(ada.lands(c.notToStripe("PAY-R9 with the extra withdrawn", ada.post(path, form))))
	a.saysAll(t, "PAY-R9 with the extra withdrawn", "Upgrade to the Small plan", goOn)
	a.saysNone(t, "PAY-R9 with the extra withdrawn", "430 a month")
	// And then the plan itself.
	c.inStripe("POST", "products/"+c.product["small"], "active", "false")
	c.takesOver()
	b := plainly(ada.lands(c.notToStripe("PAY-R9 with the plan withdrawn", ada.post(path, nil))))
	if b.buttonOf(goOn) != nil {
		t.Errorf("PAY-AC4 a plan that was withdrawn can be paid for: %.300s", mainOf(b).words)
	}
	if n := len(c.opened()); n != 0 {
		t.Errorf("PAY-R9 %d payment pages were opened", n)
	}
}

// TestAPriceThatChangedMeanwhileIsNamedFirst: whether the service knows of the change already or
// hears of it only as it asks for the payment page, with a plan and with an extra.
func TestAPriceThatChangedMeanwhileIsNamedFirst(t *testing.T) { // PAY-AC15, PAY-R9, design E7
	t.Parallel()
	for what, known := range map[string]bool{"the service has heard of it": true, "it has not": false} {
		for _, short := range []string{"small", "mail"} {
			t.Run(what+", "+short, func(t *testing.T) {
				t.Parallel()
				c := aCounter(t, aMarchDay)
				ada := c.owner()
				path, form := c.ticks(ada, c.opensPay(ada, "small"), goOn, "mail")
				c.costs(short, 1950)
				if known {
					c.takesOver()
				}
				a := plainly(ada.lands(c.notToStripe("PAY-R9 with another price", ada.post(path, form))))
				a.saysAll(t, "PAY-R9 with another price", "$19.50", goOn)
				if box := a.box("Email, 430 a month"); box == nil || !box.has("checked") {
					t.Error("PAY-R9 on the page that comes the extra isn't ticked any more")
				}
				if n := len(c.open()); n != 0 {
					t.Errorf("PAY-R9 %d payment pages are open before the new price was named", n)
				}
				path, form = c.ticks(ada, a, goOn, "mail")
				p := c.ofStripe("with the new price named", ada.post(path, form))
				want := map[string]int64{"small": 1950 + 700, "mail": 1100 + 1950}[short]
				c.pays(p)
				c.comes(ada, p.Back)
				c.itIs(time.Date(2027, 4, 1, 12, 0, 0, 0, time.UTC))
				if all := c.invoices(); all[len(all)-1] != want {
					t.Errorf("PAY-R9 the next month costs %v, want %d", all, want)
				}
			})
		}
	}
}

// TestWhoPaysAlreadyGetsNoSecondPaymentPage: a change of what is paid is no first payment.
func TestWhoPaysAlreadyGetsNoSecondPaymentPage(t *testing.T) { // PAY-AC15, PAY-AC32, design E6
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada := c.owner()
	path, form := c.ticks(ada, c.opensPay(ada, "big"), goOn)
	c.buys(ada, "small")
	for _, short := range []string{"small", "big"} {
		a := c.notToStripe("PAY-AC15 with a plan that is paid", ada.post(strings.Replace(path, c.product["big"], c.product[short], 1), form))
		plainly(ada.lands(a)).saysAll(t, "PAY-AC15 with a plan that is paid", "already has a paid plan")
	}
	if n := len(c.open()); n != 0 {
		t.Errorf("PAY-AC15 beside a plan that is paid %d payment pages are open", n)
	}
	c.is("PAY-AC15 it has", c.has(c.acme), onSmall)
	c.is("PAY-AC15 paid is", c.paidAll(), "1 with [423]")
}

// ofACard is what looks like the number of a card: 13 to 19 digits, in groups or not.
var ofACard = regexp.MustCompile(`\b(?:\d[ -]?){12,18}\d\b`)

// isACard says whether digits are the number of a card, by its check digit.
func isACard(digits string) bool {
	sum, n := 0, 0
	for i := len(digits) - 1; i >= 0; i-- {
		if digits[i] < '0' || digits[i] > '9' {
			continue
		}
		d := int(digits[i] - '0')
		if n%2 == 1 {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum, n = sum+d, n+1
	}
	return n >= 13 && sum%10 == 0
}

// TestOfACardThereIsAtMostItsBrandAndItsEnd, in any page, file or log of the service, once
// somebody has paid. Nor is anything of Stripe's in the log.
func TestOfACardThereIsAtMostItsBrandAndItsEnd(t *testing.T) { // PAY-AC12, PAY-R6, PAY-R15
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	if !isACard("4242 4242 4242 4242") || isACard("4242 4242 4242 4243") {
		t.Fatal("the test doesn't know a card when it sees one")
	}
	log := ownprocess.LogOf(t)
	c := aCounter(t, aMarchDay)
	ada := c.owner()
	var pages strings.Builder
	for _, path := range []string{"/plan", thePlans, c.payFor("small")} {
		pages.WriteString(ada.at(path).body)
	}
	a := c.goesOn(ada, "small", "mail")
	fmt.Fprint(&pages, a.header, a.body)
	p := c.ofStripe("PAY-AC12", a)
	c.pays(p)
	pages.WriteString(c.comes(ada, p.Back).body)
	c.takesOver()
	for _, path := range []string{"", "/plan", thePlans, "/organization"} {
		pages.WriteString(ada.at(path).body)
	}
	c.is("PAY-AC12 it has", c.has(c.acme), "Small with 470 emails")
	card := c.inStripe("GET", "subscriptions", "limit", "1")["data"].([]any)[0].(map[string]any)
	places := map[string]string{"a page": pages.String(), "the log": log.String()}
	c.must(filepath.WalkDir(c.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		places[filepath.Base(path)] = string(content)
		return err
	}))
	for where, text := range places {
		for _, found := range ofACard.FindAllString(text, -1) {
			if isACard(found) && strings.ContainsAny(found[:1], "3456") { // no card begins otherwise, and a time does
				t.Errorf("PAY-AC12 %s holds the number of a card", where)
			}
		}
	}
	said := log.String()
	for _, one := range []string{p.ID, p.URL, "cs_test", "cus_", "sub_", "price_", "prod_", "pay.example", c.ada.Username, stripetest.Key, stripetest.Secret, fmt.Sprint(card["customer"])} {
		if strings.Contains(said, one) {
			t.Errorf("PAY-R15 the log says %q:\n%s", one, said)
		}
	}
	for _, one := range []string{fmt.Sprint(card["id"]), fmt.Sprint(card["customer"]), stripetest.Key} {
		if strings.Contains(pages.String(), one) {
			t.Errorf("PAY-R15 a page says %q", one)
		}
	}
}
