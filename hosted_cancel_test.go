package main

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The way out of a plan, and the way back into it (T26 of phase 3). A plan that was cancelled
// goes on until midnight UTC of the last day of its month, whoever cancelled it and where, and
// "Keep the plan" takes that back until then. Stripe itself takes ten hours more (design E22),
// so what is pressed in those hours is held against what is said here. The driver is in
// hosted_counter_test.go and hosted_billing_test.go.

// unended is what Stripe has of a subscription of Acme that is there, and when it ends: zero where
// it goes on. there is false where Acme has none. Two at once fail the test.
func (c *counter) unended() (there bool, end time.Time) {
	c.t.Helper()
	rows, _ := c.inStripe("GET", "subscriptions", "limit", "100")["data"].([]any)
	for _, one := range rows {
		is := one.(map[string]any)
		if is["metadata"].(map[string]any)["organization"] != c.acme {
			continue
		}
		if there {
			c.t.Error("PAY-R14 Acme has two subscriptions at once")
		}
		there = true
		if at, _ := is["cancel_at"].(float64); at != 0 {
			end = time.Unix(int64(at), 0).UTC()
		}
	}
	return there, end
}

// untilADay is in the head of a page once the plan ends.
var untilADay = regexp.MustCompile(`plan until \w+ \d+, \d{4}`)

// saysTheSame fails unless the page of payment and invoices says of the plan what Stripe has.
func (c *counter) saysTheSame(what string, v *visitor) answer {
	c.t.Helper()
	there, end := c.unended()
	turn := end.Truncate(24 * time.Hour)
	a := c.bill(v)
	buttons := func(cancel, keep bool) {
		if (a.buttonOf(cancelPlan) != nil) != cancel || (a.buttonOf(keepPlan) != nil) != keep {
			c.t.Errorf("PAY-AC25 %s it has the buttons %q; to cancel is right: %v, to keep: %v", what, buttonsOf(a), cancel, keep)
		}
	}
	switch {
	case !there, !end.IsZero() && !c.now().Before(turn):
		c.is("PAY-AC25 "+what+" it has", c.has(c.acme), onStart)
		a.saysAll(c.t, "PAY-AC25 "+what, "is on the Start plan.")
		a.saysNone(c.t, "PAY-AC25 "+what, "every month", "You keep the plan", "Your plan ends on")
		buttons(false, false)
	case !end.IsZero():
		last := turn.AddDate(0, 0, -1)
		a.saysAll(c.t, "plan.billing.cancelled "+what, "plan until "+last.Format("January 2, 2006")+".",
			"Your plan ends on "+last.Format("January 2")+". After that "+c.nameOf(c.acme)+" is on Start, and nothing is deleted.")
		a.saysNone(c.t, "plan.billing.cancelled "+what, "every month")
		c.is("plan.billing.cancelled "+what+" the next payment is", a.said(c.t, "Next payment"), "None")
		buttons(false, true)
	default:
		a.saysAll(c.t, "PAY-AC25 "+what, "every month.")
		a.saysNone(c.t, "PAY-AC25 "+what, "Your plan ends")
		if found := untilADay.FindString(a.reads()); found != "" {
			c.t.Errorf("PAY-AC25 %s the page says %q, and the plan goes on", what, found)
		}
		next := time.Date(c.now().Year(), c.now().Month(), 1, 10, 0, 0, 0, time.UTC)
		if !c.now().Before(next) {
			next = next.AddDate(0, 1, 0)
		}
		says := next.Format("January 2, 2006")
		if _, noted, _ := c.stands(); len(noted) > 0 { // then its sum stands there too: hosted_billing_noted_test.go
			if got := a.said(c.t, "Next payment"); !strings.HasPrefix(got, says) || !strings.Contains(got, "$") {
				c.t.Errorf("PAY-AC25 %s the next payment is %q, want %s and its sum", what, got, says)
			}
		} else {
			c.is("PAY-AC25 "+what+" the next payment is", a.said(c.t, "Next payment"), says)
		}
		buttons(true, false)
	}
	return a
}

// cancels goes all the way of a browser without a script: the button, the question and its yes.
func (c *counter) cancels(v *visitor) answer {
	c.t.Helper()
	asked := v.press(c.bill(v), cancelPlan, nil)
	if asked.status != http.StatusOK {
		c.t.Fatalf("PAY-AC25 %q is answered %d, to %q, want the question", cancelPlan, asked.status, asked.to)
	}
	return c.lands(v, v.press(plainly(mainOf(asked)), cancelPlan, nil))
}

// lands is the page of ours after a press, without the menu.
func (c *counter) lands(v *visitor, a answer) answer {
	c.t.Helper()
	return plainly(mainOf(must(c.t, v.lands(a), http.StatusOK)))
}

// toCancel and toStay send what the yes and the button send, from whatever page is open.
func toCancel(v *visitor) answer { return v.post(v.root+"/admin"+cancelAt, nil) }
func toStay(v *visitor) answer   { return v.post(v.root+"/admin"+stayAt, nil) }

// changesThere is how often something was made or changed at Stripe.
func (c *counter) changesThere() (n int) {
	for _, one := range c.stripe.Asked() {
		if one.Method != http.MethodGet && !strings.HasSuffix(one.Path, "/create_preview") {
			n++
		}
	}
	return n
}

// holds is what of Acme's nobody may lose: its forms, messages and people.
func (c *counter) holds(v *visitor) string {
	c.t.Helper()
	forms, err := c.main.Forms(c.acme)
	c.must(err)
	people, err := c.main.People(c.acme)
	c.must(err)
	return fmt.Sprintf("%d forms, %d people, %d of this month, %q", forms, people, c.ofThisMonth(), c.cameIn())
}

// ---- cancel ----

// TestAPlanIsCancelledAndEndsWithItsMonth, on any day: it asks first and names the last day, plan
// and extra work until midnight UTC of it, and then the first plan holds. Nothing is deleted and
// nothing more is charged.
func TestAPlanIsCancelledAndEndsWithItsMonth(t *testing.T) { // PAY-AC25, PAY-R8, design E22, plan.billing.cancelled
	t.Parallel()
	for on, last := range map[time.Time]time.Time{
		utc(time.February, 28, 23, 59): utc(time.February, 28, 0, 0),
		utc(time.March, 1, 10, 30):     utc(time.March, 31, 0, 0), // the month is there, and not charged yet
		aMarchDay:                      utc(time.March, 31, 0, 0),
		utc(time.March, 31, 23, 58):    utc(time.March, 31, 0, 0),
		utc(time.December, 30, 12, 0):  utc(time.December, 31, 0, 0),
	} {
		t.Run(on.Format("January 2 15:04"), func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, on.AddDate(0, 0, -on.Day()-10))
			c.beginsToPay(stripetest.Good, "small", "mail")
			c.turnsTo(on)
			ada := c.forYears(c.ada)
			holds := func() string { c.settled(); return c.holds(ada) }
			before, invoices := c.saysTheSame("before", ada), c.holds(ada)
			day := last.Format("January 2")
			before.saysAll(t, "plan.billing.extra", "Small plan and Email, $18.00 every month.", "You keep the plan and its extras until "+day+".")

			f := before.formTo("/admin" + cancelAt)
			if f == nil {
				t.Fatalf("PAY-AC25 there is nothing to cancel with: %.500s", before.words)
			}
			title, text := strings.NewReplacer("\u2068", "", "\u2069", "").Replace(f.attr("data-confirm-title")), strings.NewReplacer("\u2068", "", "\u2069", "").Replace(f.attr("data-confirm"))
			for _, one := range []string{"until " + day, "Acme zz-acme is on Start", "nothing is deleted"} {
				if !strings.Contains(text, one) {
					t.Errorf("PAY-AC25 the question doesn't say %q: %q", one, text)
				}
			}
			if !strings.Contains(title, "Cancel the plan") || f.attr("data-confirm-yes") != cancelPlan || f.attr("data-confirm-no") != keepPlan {
				t.Errorf("PAY-AC25 the question is %q, with %q and %q; want its two buttons told apart: %q, %q", title, f.attr("data-confirm-yes"), f.attr("data-confirm-no"), cancelPlan, keepPlan)
			}
			// Without a script the same is asked on a page of its own, and nothing is done yet.
			was := c.changesThere()
			asked := ada.press(before, cancelPlan, nil)
			page := plainly(mainOf(asked))
			// Up to there word for word. What stops comes after it, and has its rows on the page: hosted_stops_test.go.
			same, _, _ := strings.Cut(text, "nothing is deleted")
			page.saysAll(t, "PAY-AC25 the question", title, same+"nothing is deleted")
			if asked.status != http.StatusOK || c.changesThere() != was {
				t.Errorf("PAY-AC25 asked first, it is answered %d, and Stripe was changed %d times", asked.status, c.changesThere()-was)
			}
			if to := page.link(t, keepPlan); to != ada.root+"/admin"+billingAt {
				t.Errorf("PAY-AC25 the question leads back to %q", to)
			}
			c.saysTheSame("with the question open", ada)

			charged := c.paidAll()
			ada.lands(ada.press(page, cancelPlan, nil))
			if _, end := c.unended(); !end.Equal(last.AddDate(0, 0, 1).Add(10 * time.Hour)) {
				t.Errorf("PAY-AC25 at Stripe it ends at %v, want with the month", end)
			}
			after := c.saysTheSame("right after", ada)
			after.saysAll(t, "plan.billing.cancelled", "Small plan until "+last.Format("January 2, 2006")+".")
			c.is("plan.billing.cancelled the card is", after.said(t, "Card"), "Visa ending in 4242")
			if got, want := len(after.invoiceRows()), len(before.invoiceRows()); got != want {
				t.Errorf("plan.billing.cancelled it has %d invoices, want %d", got, want)
			}
			plan := plainly(mainOf(ada.at("/plan")))
			plan.saysAll(t, "PAY-AC25 the page of the plan", "is on the Small plan", day)
			plan.saysNone(t, "PAY-AC25 the page of the plan", "Next payment on")

			c.itIs(last.Add(24*time.Hour - time.Second))
			c.takesOver()
			c.is("PAY-R8 in the last second it has", c.has(c.acme), "Small with 470 emails")
			c.saysTheSame("in the last second", ada)
			c.itIs(last.Add(24 * time.Hour))
			c.takesOver()
			c.is("PAY-R8 at midnight it has", c.has(c.acme), onStart)
			c.saysTheSame("at midnight", ada)
			if on.Day() == 1 {
				charged = c.paidAll() // the month that began had its own to pay
			}
			c.turnsTo(last.AddDate(0, 2, 5))
			c.is("PAY-AC25 two months later it has", c.has(c.acme), onStart)
			if got, _, _ := strings.Cut(c.paidAll(), " with "); got != "0" || strings.TrimLeft(c.paidAll(), "0123456789 ") != strings.TrimLeft(charged, "0123456789 ") {
				t.Errorf("PAY-AC25 two months later there are %s, and before %s: want nothing more charged", c.paidAll(), charged)
			}
			c.saysTheSame("two months later", ada)
			if got := holds(); strings.Split(got, " of this month, ")[1] != strings.Split(invoices, " of this month, ")[1] || strings.Split(got, " people")[0] != strings.Split(invoices, " people")[0] {
				t.Errorf("PAY-AC25 of its own it has %s, and had %s", got, invoices)
			}
		})
	}
}

// TestCancelledInTheHoursBeforeStripeTakesTheMonth: it is the 1st, the month that was paid is over
// and nothing of the new one is. So it ends at once, the question says that, and nothing is
// charged.
func TestCancelledInTheHoursBeforeStripeTakesTheMonth(t *testing.T) { // PAY-AC25, PAY-R9, design E22
	t.Parallel()
	for _, on := range []time.Time{utc(time.April, 1, 0, 0), utc(time.April, 1, 9, 59)} {
		t.Run(on.Format("15:04"), func(t *testing.T) {
			t.Parallel()
			c := aPayingOne(t, aMarchDay, "small", "mail")
			c.itIs(on)
			c.takesOver()
			ada := c.forYears(c.ada)
			c.is("design E22 on the 1st it has", c.has(c.acme), "Small with 470 emails")
			had := c.paidAll()
			f := c.bill(ada).formTo("/admin" + cancelAt)
			if f == nil {
				t.Fatal("PAY-AC25 there is nothing to cancel with")
			}
			if text := f.attr("data-confirm"); !regexp.MustCompile(`(?i)\b(at once|now|today)\b`).MatchString(text) || strings.Contains(text, "until") {
				t.Errorf("PAY-R9 the question is %q, want that it ends at once", text)
			}
			c.cancels(ada)
			c.settled()
			c.is("PAY-AC25 it has", c.has(c.acme), onStart)
			c.saysTheSame("right after", ada)
			c.turnsTo(utc(time.May, 2, 12, 0))
			c.is("PAY-AC25 paid is", strings.TrimLeft(c.paidAll(), "0123456789 "), strings.TrimLeft(had, "0123456789 "))
			c.pages(0)
		})
	}
}

// TestThePageAndItsQuestionSayTheSameOfTheEnd: until when they keep the plan stands beside "Cancel" and
// in the question behind it. Both name the same day, or both say that it ends at once, as in the hours
// of a 1st before Stripe takes the month, and so it is.
func TestThePageAndItsQuestionSayTheSameOfTheEnd(t *testing.T) { // PAY-AC25, PAY-R9, design E22
	t.Parallel()
	named, atOnce := regexp.MustCompile(`until (\w+ \d+)`), regexp.MustCompile(`(?i)\b(at once|now|today)\b`)
	for on, last := range map[time.Time]string{ // "" where it ends at once
		utc(time.March, 31, 23, 59): "March 31",
		utc(time.April, 1, 0, 0):    "",
		utc(time.April, 1, 5, 0):    "",
		utc(time.April, 1, 9, 59):   "",
		utc(time.April, 1, 10, 1):   "April 30",
	} {
		for _, paid := range [][]string{{"small"}, {"small", "mail"}, {"mail"}} {
			t.Run(on.Format("January 2 15:04")+", "+strings.Join(paid, " and "), func(t *testing.T) {
				t.Parallel()
				c := aPayingOne(t, aMarchDay, paid...)
				had := c.has(c.acme)
				c.itIs(on)
				c.takesOver()
				ada := c.forYears(c.ada)
				page := c.bill(ada)
				f := page.formTo("/admin" + cancelAt)
				if f == nil {
					t.Fatalf("PAY-AC25 there is nothing to cancel with: %q", buttonsOf(page))
				}
				_, beside, is := strings.Cut(page.words, "Send them to me")
				if !is {
					beside = page.words
				}
				_, beside, _ = strings.Cut(beside, "Cancel ")
				beside, _, _ = strings.Cut(beside, cancelPlan)
				asked := plainly(mainOf(ada.press(page, cancelPlan, nil)))
				for where, words := range map[string]string{"beside the button": beside, "the box": f.attr("data-confirm"), "the page that asks": asked.words} {
					day := ""
					if found := named.FindStringSubmatch(words); found != nil {
						day = found[1]
					}
					if day != last || atOnce.MatchString(words) != (last == "") {
						t.Errorf("PAY-R9 %s it says %q, want an end %q, and at once where that is empty", where, words, last)
					}
				}
				c.cancels(ada)
				c.settled()
				want := had
				if last == "" {
					want = onStart
				}
				c.is("PAY-AC25 cancelled, it has", c.has(c.acme), want)
				c.saysTheSame("cancelled", ada)
			})
		}
	}
}

// TestCancelAlwaysWorks: whatever is there that the first plan has no room for, whatever is noted,
// owed or no longer sold.
func TestCancelAlwaysWorks(t *testing.T) { // PAY-AC25, PAY-R8, PAY-AC6, design E30, E34
	t.Parallel()
	for what, does := range map[string]func(c *counter, subscription string){
		"with more forms and people than the first plan has": func(c *counter, _ string) {
			ada := c.forYears(c.ada)
			for n := range 5 {
				if a := ada.post(ada.root+"/admin/forms/new", url.Values{"name": {fmt.Sprint("Form ", n)}}); a.status >= 400 || a.to == "" {
					c.t.Fatalf("form %d is answered %d", n, a.status)
				}
				_, _, err := c.main.CreateInvite(service.Invite{Organization: c.acme, Email: fmt.Sprintf("zz-%d@people.example", n), Role: service.Member, By: c.ada.ID, Until: c.now().Add(1000 * time.Hour)})
				c.must(err)
			}
		},
		"with a smaller plan noted": func(c *counter, subscription string) {
			c.must(c.aside().ChangeLater(c.t.Context(), "zz-later", subscription, []string{c.price["mail"]}))
		},
		"with a plan that is no longer sold": func(c *counter, _ string) {
			c.inStripe("POST", "products/"+c.product["small"], "active", "false")
			c.takesOver()
		},
		"with a month that was not paid": func(c *counter, _ string) {
			c.paysNextWith(stripetest.Refused)
			c.turnsTo(utc(time.April, 1, 12, 0))
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			_, subscription := c.beginsToPay(stripetest.Good, "small", "mail")
			does(c, subscription)
			c.must(c.behind.Look(t.Context(), c.acme))
			ada := c.forYears(c.ada)
			had := c.holds(ada)
			c.cancels(ada)
			if there, end := c.unended(); !there || end.IsZero() {
				t.Fatalf("PAY-AC25 at Stripe it ends at %v", end)
			}
			c.saysTheSame("right after", ada)
			last := c.now()
			c.itIs(time.Date(last.Year(), last.Month()+1, 1, 0, 0, 0, 0, time.UTC))
			c.takesOver()
			c.is("PAY-AC25 with the month over it has", c.has(c.acme), onStart)
			c.saysTheSame("with the month over", ada)
			if got := c.holds(ada); strings.Split(got, " of this month")[0][:9] != strings.Split(had, " of this month")[0][:9] {
				t.Errorf("PAY-AC25 of its own it has %s, and had %s", got, had)
			}
			c.turnsTo(c.now().AddDate(0, 1, 5))
			c.pages(0)
		})
	}
}

// ---- keep ----

// TestAPlanThatWasCancelledIsKept: before its last day is over plan and extra go on as if nothing
// had been, also pressed twice, and the month is paid once.
func TestAPlanThatWasCancelledIsKept(t *testing.T) { // PAY-AC25, design E9, plan.billing.cancelled
	t.Parallel()
	for _, on := range []time.Time{aMarchDay.Add(time.Minute), utc(time.March, 31, 23, 59)} {
		t.Run(on.Format("January 2 15:04"), func(t *testing.T) {
			t.Parallel()
			c := aPayingOne(t, aMarchDay, "small", "mail")
			ada := c.forYears(c.ada)
			c.cancels(ada)
			c.itIs(on)
			path, form := ada.fills(c.bill(ada), keepPlan, nil)
			for _, when := range []string{"kept", "pressed again", "and once more by hand"} {
				a := c.lands(ada, ada.post(path, form))
				a.claims(t, "PAY-AC25 "+when)
				if _, end := c.unended(); !end.IsZero() {
					t.Fatalf("PAY-AC25 %s at Stripe it ends at %v", when, end)
				}
				c.saysTheSame(when, ada).saysAll(t, "PAY-AC25 "+when, "Small plan and Email, $18.00 every month.")
			}
			c.turnsTo(utc(time.April, 2, 12, 0))
			c.is("PAY-AC25 in April it has", c.has(c.acme), "Small with 470 emails")
			if rows := c.bill(ada).invoiceRows(); len(rows) != 2 || rows[0].says != "April 1, 2027 $18.00 paid" {
				t.Errorf("PAY-AC25 April is paid as %q, want once", saidOf(rows))
			}
			c.pages(1)
			// And cancelled again it ends again.
			c.cancels(ada)
			c.saysTheSame("cancelled again", ada).saysAll(t, "PAY-AC25", "Your plan ends on April 30.")
		})
	}
}

// TestKeptTooLate: the plan has ended with its last day, though Stripe would still take it back
// for ten hours and then charge a month of which nobody was told a sum.
func TestKeptTooLate(t *testing.T) { // PAY-AC25, PAY-R9, design E9, E22
	t.Parallel()
	for _, late := range []time.Duration{0, time.Minute, 9*time.Hour + 59*time.Minute, 10*time.Hour + time.Minute, 40 * 24 * time.Hour} {
		t.Run(late.String(), func(t *testing.T) {
			t.Parallel()
			c := aPayingOne(t, aMarchDay, "small")
			ada := c.forYears(c.ada)
			c.cancels(ada)
			path, form := ada.fills(c.bill(ada), keepPlan, nil) // a page that stays open
			had := c.paidAll()
			c.itIs(utc(time.April, 1, 0, 0).Add(late))
			for _, news := range []string{"before any news", "after the news"} {
				a := c.lands(ada, c.notToStripe("PAY-AC25", ada.post(path, form)))
				a.saysAll(t, "PAY-AC25 "+news, "has ended")
				if to := a.link(t, "See plans"); to != ada.root+"/admin"+thePlans {
					t.Errorf("PAY-AC25 %s it leads to %q, want to the plans", news, to)
				}
				c.is("PAY-AC25 "+news+" it has", c.has(c.acme), onStart)
				c.takesOver()
			}
			c.saysTheSame("then", ada)
			c.turnsTo(c.now().AddDate(0, 1, 0))
			c.is("PAY-AC25 a month later it has", c.has(c.acme), onStart)
			c.is("PAY-AC25 a month later paid is", strings.TrimLeft(c.paidAll(), "0123456789 "), strings.TrimLeft(had, "0123456789 "))
			c.pages(0)
		})
	}
}

// TestAnOldPageTouchesNoNewPlan: what was open before the plan ended is pressed once another one
// is paid for. To keep it changes nothing, and to cancel cancels what there is, and says so.
func TestAnOldPageTouchesNoNewPlan(t *testing.T) { // PAY-AC25, design E9
	t.Parallel()
	c := aCounter(t, aMarchDay)
	_, first := c.beginsToPay(stripetest.Good, "small")
	ada := c.forYears(c.ada)
	c.cancels(ada)
	keep, form := ada.fills(c.bill(ada), keepPlan, nil)
	c.inStripe("DELETE", "subscriptions/"+first)
	c.passes(time.Hour)
	c.beginsToPay(stripetest.Good, "big")
	c.is("it has", c.has(c.acme), onBig)
	c.lands(ada, ada.post(keep, form))
	c.saysTheSame("kept by an old page", ada).saysAll(t, "PAY-AC25", "Big plan, $33.00 every month.")
	c.is("PAY-AC25 it has", c.has(c.acme), onBig)

	// A page of March is pressed in April: the day it named is over, and the page after it names
	// the one that holds.
	path, yes := ada.fills(plainly(mainOf(ada.press(c.bill(ada), cancelPlan, nil))), cancelPlan, nil)
	c.turnsTo(utc(time.April, 15, 12, 0))
	c.lands(ada, ada.post(path, yes)).saysAll(t, "PAY-AC25 cancelled by an old page", "Your plan ends on April 30.")
	for range 2 { // and again
		c.lands(ada, ada.post(path, yes))
		c.saysTheSame("cancelled by an old page", ada)
	}
	c.itIs(utc(time.May, 1, 12, 0))
	c.takesOver()
	c.lands(ada, c.notToStripe("PAY-AC25", ada.post(path, yes))).claims(t, "PAY-AC25 cancelled when it is over")
	c.saysTheSame("cancelled when it is over", ada)
}

// ---- at Stripe, and at the same moment ----

// TestCancelledAtStripe, by a customer at Link or by whoever works there: our page says the same
// as if it had been cancelled here. What was ended at once is on the first plan.
func TestCancelledAtStripe(t *testing.T) { // PAY-AC25, PAY-AC30, design E25
	t.Parallel()
	pageOf := func(c *counter, v *visitor) string { return strings.ReplaceAll(c.bill(v).words, c.acme, "ID") }
	here := aPayingOne(t, aMarchDay, "small", "mail")
	here.cancels(here.owner())
	there := aCounter(t, aMarchDay)
	_, subscription := there.beginsToPay(stripetest.Good, "small", "mail")
	there.inStripe("POST", "subscriptions/"+subscription, "cancel_at_period_end", "true")
	there.takesOver()
	ada := there.forYears(there.ada)
	there.saysTheSame("cancelled there", ada)
	if a, b := pageOf(there, ada), pageOf(here, here.owner()); a != b {
		t.Errorf("design E25 cancelled at Stripe the page says\n%s\nand cancelled here\n%s", a, b)
	}
	// It is kept here all the same, and taken back there.
	there.lands(ada, ada.press(there.bill(ada), keepPlan, nil))
	there.saysTheSame("kept here", ada)
	there.cancels(ada)
	there.inStripe("POST", "subscriptions/"+subscription, "cancel_at_period_end", "false")
	there.takesOver()
	there.saysTheSame("kept there", ada)

	open := there.bill(ada)
	there.inStripe("DELETE", "subscriptions/"+subscription)
	there.takesOver()
	there.settled()
	there.is("design E25 ended at once it has", there.has(there.acme), onStart)
	a := there.saysTheSame("ended at once", ada)
	if n := len(a.invoiceRows()); n != 1 {
		t.Errorf("PAY-AC23 ended at once it has %d invoices, want 1", n)
	}
	path, yes := ada.fills(open, cancelPlan, nil)
	yes.Del("ask")
	there.lands(ada, there.notToStripe("PAY-AC25", ada.post(path, yes)))
	there.saysTheSame("cancelled here too", ada)
}

// TestCancelBesideAnotherChange: one owner cancels, and while Stripe works on it the plan is
// changed by another one, and the other way round. Both pages end by saying what Stripe has.
func TestCancelBesideAnotherChange(t *testing.T) { // PAY-AC25, design E4, E30
	t.Parallel()
	big := func(c *counter, subscription string) error {
		_, err := c.aside().Change(c.t.Context(), "zz-more", subscription, []string{c.price["big"]}, c.now())
		return err
	}
	less := func(c *counter, subscription string) error {
		return c.aside().ChangeLater(c.t.Context(), "zz-less", subscription, []string{c.price["mail"]})
	}
	for what, meanwhile := range map[string]func(c *counter, subscription string) error{"a bigger plan": big, "a smaller plan": less} {
		for _, held := range []string{"GET /v1/subscriptions/*", "POST /v1/subscriptions/*"} {
			t.Run(what+", "+held, func(t *testing.T) {
				t.Parallel()
				c := aCounter(t, aMarchDay)
				_, subscription := c.beginsToPay(stripetest.Good, "small", "mail")
				ada, mia := c.forYears(c.ada), c.anotherForYears()
				path, yes := ada.fills(c.bill(ada), cancelPlan, nil)
				yes.Del("ask")
				arrived, letGo := c.stripe.Holds(held)
				got := make(chan answer, 1)
				go func() { got <- ada.post(path, yes) }()
				c.awaitsIt("the end to come to Stripe", arrived)
				if err := meanwhile(c, subscription); err != nil {
					t.Logf("the other one ends with %v", err) // which is one way to end
				}
				letGo()
				c.lands(ada, <-got)
				c.takesOver()
				c.settled()
				one, other := c.saysTheSame("for who cancelled", ada), c.saysTheSame("for the other one", mia)
				if one.said(t, "Next payment") != other.said(t, "Next payment") {
					t.Error("design E4 the two pages say different things")
				}
				c.pages(1)
				c.turnsTo(utc(time.April, 1, 12, 0))
				c.saysTheSame("on the 1st", mia)
			})
		}
	}
}

// TestTwoOwnersPressAtOnce: one cancels and one keeps, or both cancel. Whichever holds, both pages
// say it.
func TestTwoOwnersPressAtOnce(t *testing.T) { // PAY-AC25, design E4, E5
	t.Parallel()
	for what, both := range map[string][2]func(*visitor) answer{
		"both cancel": {toCancel, toCancel}, "both keep": {toStay, toStay}, "one cancels and one keeps": {toCancel, toStay},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayingOne(t, aMarchDay, "small", "mail")
			ada, mia := c.forYears(c.ada), c.anotherForYears()
			if what != "both cancel" {
				c.cancels(ada)
			}
			for range 5 {
				for _, a := range atOnce(func() answer { return both[0](ada) }, func() answer { return both[1](mia) }) {
					c.notToStripe("PAY-AC25 "+what, a)
				}
				c.takesOver()
				c.settled()
				c.saysTheSame(what+", for one", ada)
				c.saysTheSame(what+", for the other", mia)
			}
			_, end := c.unended()
			if what == "both cancel" && end.IsZero() || what == "both keep" && !end.IsZero() {
				t.Errorf("PAY-AC25 %s: at Stripe it ends at %v", what, end)
			}
			c.pages(1)
		})
	}
}

// ---- while Stripe is away ----

// TestStripeIsAwayWhenSomebodyCancels, or keeps. Nobody is told that it was done, or that nothing
// was, unless it is so: it is written down, and the page says that it is being confirmed. Pressed
// again it is the same. That it is done without that is in hosted_cancel_days_test.go.
func TestStripeIsAwayWhenSomebodyCancels(t *testing.T) { // PAY-AC25, PAY-R16, design E5, E7
	t.Parallel()
	for name, press := range map[string]func(*visitor) answer{"cancel": toCancel, "keep": toStay} {
		for how, trouble := range awayFor {
			t.Run(name+", Stripe "+how, func(t *testing.T) {
				t.Parallel()
				c := aPayingOne(t, aMarchDay, "small", "mail")
				ada := c.forYears(c.ada)
				if name == "keep" {
					c.cancels(ada)
				}
				_, had := c.unended()
				mended := c.stripe.Breaks("* *", trouble)
				a := c.lands(ada, press(ada))
				if _, end := c.unended(); !end.Equal(had) {
					t.Fatalf("at Stripe it ends at %v, and did at %v", end, had)
				}
				a.saysAll(t, "design E7", beingAsked)
				a.saysNone(t, "design E7", "was cancelled", "is cancelled", "goes on as before", "went wrong", "has ended", "Stripe")
				mended()
				c.lands(ada, press(ada))
				if _, end := c.unended(); end.IsZero() != (name == "keep") {
					t.Errorf("PAY-AC25 pressed again, at Stripe it ends at %v", end)
				}
				c.saysTheSame("pressed again", ada)
			})
		}
		t.Run(name+", and the answer is lost", func(t *testing.T) {
			t.Parallel()
			c := aPayingOne(t, aMarchDay, "small", "mail")
			ada := c.forYears(c.ada)
			if name == "keep" {
				c.cancels(ada)
			}
			c.stripe.Meets("POST /v1/subscriptions/*", stripetest.Lost)
			a := c.lands(ada, press(ada))
			a.saysNone(t, "design E5", "othing was changed", "othing changed", "was not cancelled", "went wrong")
			if _, end := c.unended(); end.IsZero() != (name == "keep") {
				t.Fatalf("this tests no answer that was lost: at Stripe it ends at %v", end)
			}
			c.takesOver()
			c.settled()
			c.saysTheSame("once Stripe has told of it", ada)
			c.lands(ada, press(ada))
			c.saysTheSame("pressed again", ada)
		})
	}
}

// ---- whose ----

// TestAFormCancelsItsOwnPlanAlone, whatever it names.
func TestAFormCancelsItsOwnPlanAlone(t *testing.T) { // PAY-R5, PAY-AC25
	t.Parallel()
	c := aCounter(t, aMarchDay)
	c.beginsToPay(stripetest.Good, "small")
	customer, theirs := c.stripe.Bought(c.box, stripetest.Good, c.price["big"])
	c.takesOver()
	c.settled()
	ada := c.forYears(c.ada)
	names := url.Values{"subscription": {theirs}, "customer": {customer}, "organization": {c.box}, "id": {theirs}}
	ends := func() any { return c.inStripe("GET", "subscriptions/"+theirs)["cancel_at"] }
	c.lands(ada, ada.post(ada.root+"/admin"+cancelAt, names))
	c.saysTheSame("with other names in the form", ada)
	if ends() != nil {
		t.Errorf("PAY-R5 the plan of the other organization ends at %v", ends())
	}
	c.inStripe("POST", "subscriptions/"+theirs, "cancel_at_period_end", "true")
	c.lands(ada, ada.post(ada.root+"/admin"+stayAt, names))
	c.saysTheSame("kept with other names in the form", ada)
	if ends() == nil {
		t.Error("PAY-R5 the plan of the other organization was kept")
	}
	c.takesOver()
	c.itIs(utc(time.April, 1, 0, 0))
	c.takesOver()
	c.is("PAY-AC25 this one has", c.has(c.acme), onSmall)
	c.is("PAY-AC25 the other one has", c.has(c.box), onStart)
}

// TestAThirdFreeOrganizationIsNotMade: whoever pays has made another one, which is on the first
// plan. The one that was cancelled falls back all the same, both stay, and no third is made.
func TestAThirdFreeOrganizationIsNotMade(t *testing.T) { // PAY-AC25, PAY-D11
	t.Parallel()
	c := aPayingOne(t, aMarchDay, "small")
	ada := c.forYears(c.ada)
	makes := func(name string) answer {
		return plainly(ada.lands(ada.post(ada.root+"/admin/organizations/new", url.Values{"name": {name}})))
	}
	must(t, makes("Another one"), http.StatusOK)
	both := []string{"Acme zz-acme", "Another one"}
	areNow(t, "PAY-D11 beside the one that she pays for she has", c.organizationsOf(c.ada), both)
	c.cancels(ada)
	c.itIs(utc(time.April, 1, 0, 0))
	c.takesOver()
	c.settled()
	other := c.organizationNamed(c.ada.Username, "Another one")
	for _, id := range []string{c.acme, other} {
		c.is("PAY-D11 it has", c.has(id), onStart)
		ada.root = rootOf(id)
		plainly(ada.at("/plan")).saysAll(t, "PAY-D11", "is on the Start plan")
	}
	// Where something is sold, it names the free one that she has: here either of the two.
	free := regexp.MustCompile(regexp.QuoteMeta(strings.TrimSuffix(freeOne, ".")) + `: (Acme zz-acme|Another one) ?\.`)
	for what, a := range map[string]answer{"asked for": plainly(ada.at("/organizations/new")), "sent all the same": makes("A third one")} {
		if !free.MatchString(mainOf(a).words) {
			t.Errorf("PAY-D11 a third one, %s: the page doesn't name the free one: %.400s", what, mainOf(a).words)
		}
	}
	areNow(t, "PAY-D11 then she has", c.organizationsOf(c.ada), both)
}
