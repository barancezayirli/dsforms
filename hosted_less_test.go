package main

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A smaller plan from the 1st on, one that doesn't fit yet, what stands beside a choice, and who
// may choose (T24 of phase 3). The driver is in hosted_changing_test.go, a bigger plan in
// hosted_change_test.go.

// canBeChosen says whether a page of a plan has a button that does it.
func (a answer) canBeChosen() bool {
	return slices.ContainsFunc(buttonsOf(a), func(one string) bool {
		if !strings.HasPrefix(one, goDown) && !strings.HasPrefix(one, upgradeFor) {
			return false
		}
		f := a.buttonOf(one)
		return f != nil && !f.disabled
	})
}

// TestASmallerPlanBeginsOnThe1st, at midnight UTC and not before, whatever Stripe says of it that
// night. Nothing is paid for the change, then or later.
func TestASmallerPlanBeginsOnThe1st(t *testing.T) { // PAY-AC14, PAY-R8, design E9, E22, plan.pay.down
	t.Parallel()
	for what, one := range map[string]struct {
		now        time.Time
		paid       []string
		to         string
		last, next string
		then       string // what the page says of it
		has        string
		sum        int64 // on the 1st
	}{
		"in the middle of a month":               {midMarch(), []string{"big"}, "small", "March 31", "April 1", "Small, $11.00 every month, tax included", onSmall, 1100},
		"on the last day":                        {at(2027, 3, 31, 23, 30), []string{"big"}, "small", "March 31", "April 1", "Small, $11.00 every month, tax included", onSmall, 1100},
		"in February":                            {at(2027, 2, 27, 1, 0), []string{"big"}, "small", "February 28", "March 1", "Small, $11.00 every month, tax included", onSmall, 1100},
		"at the turn of the year":                {at(2027, 12, 5, 1, 0), []string{"big"}, "small", "December 31", "January 1", "Small, $11.00 every month, tax included", onSmall, 1100},
		"to the first plan":                      {midMarch(), []string{"small"}, "start", "March 31", "April 1", "Start, $0 every month", onStart, 0},
		"to the first plan, and the extra stays": {midMarch(), []string{"big", "mail"}, "start", "March 31", "April 1", "$7.00 every month, tax included", "Start with 430 emails", 700},
		"to a smaller one, and the extra stays":  {midMarch(), []string{"big", "mail"}, "small", "March 31", "April 1", "$18.00 every month, tax included", "Small with 470 emails", 1800},
		"on the day on which the month was paid": {at(2027, 3, 1, 12, 0), []string{"big"}, "small", "March 31", "April 1", "Small, $11.00 every month, tax included", onSmall, 1100},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, one.now, one.paid...)
			ada := c.owner()
			writes, was := c.writes(), c.has(c.acme)
			if to := plainly(ada.at(thePlans)).cardOf(t, map[string]string{"small": "Small", "start": "Start"}[one.to]).link(t, "Go down"); to != ada.root+"/admin"+c.payFor(one.to) {
				t.Errorf("PAY-AC14 the button leads to %q", to)
			}
			name := strings.SplitN(one.has, " ", 2)[0]
			page := c.opensPay(ada, one.to)
			page.saysAll(t, "plan.pay.down", "Go down to the "+name+" plan", "Nothing is paid today, and nothing is deleted.", goDown+one.next)
			if got, want := page.said(t, "Now"), strings.SplitN(was, " ", 2)[0]; !strings.HasPrefix(got, want) || !strings.HasSuffix(got, ", until "+one.last) {
				t.Errorf("plan.pay.down it says %q of now, want %s, until %s", got, want, one.last)
			}
			if got := page.said(t, "From "+one.next); !strings.HasPrefix(got, name) || !strings.Contains(got, one.then) {
				t.Errorf("plan.pay.down it says %q from %s on, want %q in it", got, one.next, one.then)
			} else if mail := strings.Contains(one.has, "430") || strings.Contains(one.has, "470"); mail != strings.Contains(got, "Email") {
				t.Errorf("PAY-R9 it says %q from %s on, and that the extra stays is %v", got, one.next, mail)
			}
			if to := page.link(t, keepMine); to != ada.root+"/admin/plan" {
				t.Errorf("plan.pay.down %q leads to %q", keepMine, to)
			}
			if n := c.writes() - writes; n != 0 {
				t.Errorf("PAY-AC14 to open the page changes something at Stripe, %d times", n)
			}

			paid := c.paidAll()
			a := c.goesDown(ada, one.to)
			a.claims(t, "PAY-AC14")
			c.is("PAY-AC14 until the 1st it has", c.has(c.acme), was)
			c.agrees("PAY-AC14", ada)
			turn := time.Date(one.now.Year(), one.now.Month()+1, 1, 0, 0, 0, 0, time.UTC)
			c.itIs(turn.Add(-time.Second))
			c.is("PAY-AC14 a second before midnight it has", c.has(c.acme), was)
			c.is("PAY-AC14 until the 1st paid is", c.paidAll(), paid)
			mended := c.stripe.Breaks("* *", stripetest.Away)
			c.itIs(turn)
			c.is("design E22 at midnight, with Stripe away, it has", c.has(c.acme), one.has)
			ada = c.owner()
			plainly(ada.at("/plan")).saysAll(t, "design E22", "is on the "+name+" plan")
			c.behind.Round(t.Context())
			c.is("design E22 after a night without Stripe it has", c.has(c.acme), one.has)
			mended()
			c.itIs(turn.Add(13 * time.Hour))
			c.takesOver()
			c.is("PAY-AC14 in the new month it has", c.has(c.acme), one.has)
			if one.sum == 0 { // it pays for nothing any more, so nothing is there to pay for
				c.is("PAY-AC14 on the 1st paid is", c.paidAll(), strings.Replace(paid, "1 with", "0 with", 1))
			} else {
				c.is("PAY-AC14 on the 1st paid is", c.paidAll(), strings.TrimSuffix(paid, "]")+fmt.Sprintf(" %d]", one.sum))
				if all := c.billed(); all[len(all)-1] != one.sum {
					t.Errorf("PAY-AC14 the invoices are %v, want %d in the last one, with nothing for the change", all, one.sum)
				}
			}
			c.agrees("PAY-AC14 in the new month", ada)
			// And no sum for it comes a month later either.
			c.itIs(turn.AddDate(0, 1, 0).Add(13 * time.Hour))
			if all := c.billed(); one.sum > 0 && all[len(all)-1] != one.sum || one.sum == 0 && strings.Contains(c.paidAll(), " 0]") {
				t.Errorf("PAY-AC14 a month later the invoices are %v", all)
			}
		})
	}
}

// TestASmallerPlanInTheMorningOfThe1st: the new month has begun for whoever uses it, and Stripe
// takes its payment at ten. What is chosen in between is of the month that begins, and is paid so.
func TestASmallerPlanInTheMorningOfThe1st(t *testing.T) { // PAY-AC14, design E22
	t.Parallel()
	for short, one := range map[string]struct{ has, paid string }{
		"small": {onSmall, "1 with [1269 1100]"},
		"start": {onStart, "0 with [1269]"},
	} {
		t.Run(short, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, at(2027, 4, 1, 5, 0), "big")
			ada := c.owner()
			path, form := c.downNow(ada, c.opensPay(ada, short)) // it is done at once, so the button may name no day
			ada.lands(c.notToStripe("design E22", ada.post(path, form)))
			c.agrees("design E22 that morning", ada)
			c.itIs(at(2027, 4, 1, 13, 0))
			c.takesOver()
			c.is("PAY-AC14 after the payment it has", c.has(c.acme), one.has)
			c.is("PAY-AC14 paid is", c.paidAll(), one.paid)
			c.agrees("PAY-AC14 after the payment", ada)
		})
	}
}

// TestAfterTheFirstPlanItIsPaidAnew, by the payment page: nothing of what was is there.
func TestAfterTheFirstPlanItIsPaidAnew(t *testing.T) { // PAY-AC14, PAY-AC7, PAY-D11
	t.Parallel()
	c := aPayer(t, midMarch(), "small")
	// Whoever goes back to the first plan may have another organization on it.
	c.becomes(c.mia, c.box, roles.Owner)
	c.becomes(c.mia, c.acme, roles.Owner)
	mia := c.as(c.mia, c.acme)
	c.goesDown(mia, "start")
	c.itIs(at(2027, 4, 20, 12, 0))
	c.takesOver()
	c.is("PAY-D11 it has", c.has(c.acme), onStart)
	c.is("PAY-D11 the other one has", c.has(c.box), onStart)
	mia = c.as(c.mia, c.acme)
	c.buys(mia, "big")
	c.is("PAY-AC7 paid anew it has", c.has(c.acme), onBig)
	c.pages(1)
}

// TestKeepMyPlan: as if nothing had been chosen, at the price that was paid before.
func TestKeepMyPlan(t *testing.T) { // PAY-AC14, PAY-R8, design E9, E12
	t.Parallel()
	for what, short := range map[string]string{"a smaller one was chosen": "small", "the first one was chosen": "start"} {
		for when, later := range map[string]time.Duration{"at once": time.Second, "in the last second": at(2027, 4, 1, 0, 0).Add(-time.Second).Sub(midMarch())} {
			t.Run(what+", "+when, func(t *testing.T) {
				t.Parallel()
				c := aPayer(t, midMarch(), "big")
				ada, mia := c.owner(), c.anotherOwner()
				paid := c.paidAll()
				c.goesDown(ada, short)
				c.costs("big", 3900) // for whoever buys it from now on
				c.takesOver()
				c.passes(later)
				path, form := mia.fills(plainly(mia.at("/plan")), keepMine, nil) // the other owner has the page too
				a := c.keeps(ada)
				a.saysAll(t, "PAY-AC14 kept", "is on the Big plan")
				a.claims(t, "PAY-AC14 kept")
				c.is("PAY-AC14 kept, Stripe has", c.saidThere(), "Big")
				c.agrees("PAY-AC14 kept", ada)
				mia.lands(c.notToStripe("PAY-AC14 kept twice", mia.post(path, form)))
				c.is("PAY-AC14 kept twice, Stripe has", c.saidThere(), "Big")
				c.itIs(at(2027, 4, 1, 13, 0))
				c.takesOver()
				c.is("PAY-AC14 the next month it has", c.has(c.acme), onBig)
				c.is("PAY-AC14 the next month paid is", c.paidAll(), strings.TrimSuffix(paid, "]")+" 3300]")
			})
		}
	}
}

// TestKeepMyPlanComesTooLate: after midnight the smaller plan has begun, and Stripe itself takes
// ten hours more. What was kept then would be paid for with nobody having been told a sum.
func TestKeepMyPlanComesTooLate(t *testing.T) { // PAY-AC14, design E22
	t.Parallel()
	for what, short := range map[string]string{"a smaller one": "small", "the first one": "start"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), "big")
			ada := c.owner()
			c.goesDown(ada, short)
			path, form := ada.fills(plainly(ada.at("/plan")), keepMine, nil)
			c.itIs(at(2027, 4, 1, 0, 1))
			has := c.has(c.acme)
			a := plainly(c.owner().lands(c.notToStripe("PAY-AC14 a minute after", c.owner().post(path, form))))
			a.saysAll(t, "PAY-AC14 a minute after", "is on the "+strings.SplitN(has, " ", 2)[0]+" plan")
			c.is("PAY-AC14 a minute after it has", c.has(c.acme), has)
			c.itIs(at(2027, 4, 1, 13, 0))
			c.takesOver()
			c.is("PAY-AC14 that day it has", c.has(c.acme), has)
			// The first is of 214 of the 672 hours of February.
			want := map[string]string{"small": "1 with [1051 3300 1100]", "start": "0 with [1051 3300]"}[short]
			c.is("PAY-AC14 with nothing for the plan that was over paid is", c.paidAll(), want)
		})
	}
}

// TestMoreComesBetweenTheChoiceAndThe1st: the smaller plan begins all the same. All that is there
// works, and nothing new can be made.
func TestMoreComesBetweenTheChoiceAndThe1st(t *testing.T) { // PAY-AC14, design E10
	t.Parallel()
	c := aPayer(t, midMarch(), "small")
	ada := c.owner()
	c.goesDown(ada, "start")
	c.hasForms(ada, 5)
	c.invitesMore(6)
	c.itIs(at(2027, 4, 1, 13, 0))
	c.takesOver()
	c.is("design E10 it has", c.has(c.acme), onStart)
	ada = c.owner()
	c.agrees("design E10", ada)
	if n, err := c.main.Forms(c.acme); err != nil || n != 5 {
		t.Errorf("design E10 there are %d forms, %v, want all 5", n, err)
	}
	if n, err := c.main.People(c.acme); err != nil || n != 6 {
		t.Errorf("design E10 there are %d places taken, %v, want all 6", n, err)
	}
	if a := c.browser().post("/f/zz-acme-f", url.Values{"message": {"zz-new"}}); a.status >= 400 {
		t.Errorf("design E10 a message to a form is answered %d", a.status)
	}
	if got := c.fate(c.acme, "zz-new"); got.In != 1 {
		t.Errorf("design E10 the message is %+v, want it in the inbox", got)
	}
	ada.at("/forms/zz-acme-f")
	if a := ada.at("/forms/new"); a.formTo("/admin/forms/new") != nil {
		t.Error("design E10 a new form can be made")
	}
	if a := ada.at("/members/invite"); a.formTo("/admin/members/invite") != nil {
		t.Error("design E10 somebody more can be invited")
	}
}

// places is how much of forms and people somebody has.
type places struct{ forms, people int }

// TestWhatDoesNotFitCanNotBeChosen: neither on the page nor by a form that is sent. The page says
// how much is to go, and exactly as much as the plan allows fits.
func TestWhatDoesNotFitCanNotBeChosen(t *testing.T) { // PAY-AC6, PAY-R10, design E14, plan.choose.unfit
	t.Parallel()
	except := func(c plan.Change, last time.Time) func(c *counter) {
		return func(of *counter) {
			lasts, err := plan.NewException(c, last)
			of.must(err)
			of.must(of.main.SetException(service.Exception{Organization: of.acme, Exception: lasts, Why: "a test"}))
		}
	}
	nothing := func(*counter) {}
	inMay := at(2027, 5, 1, 0, 0)
	extra := func(c *counter) {
		c.alsoSells("more", "More", 900, "formward=extra place=2 forms=2 users=1")
		client, subscription := c.there()
		_, err := client.Change(c.t.Context(), "zz-more", subscription, c.priced("small", "more"), c.now())
		c.must(err)
		c.takesOver()
	}
	// Start has 3 forms and 4 users.
	for what, one := range map[string]struct {
		has  places
		with func(c *counter)
		goes places   // what is to go
		says []string // of it
	}{
		"exactly as much as it allows":       {places{3, 4}, nothing, places{0, 0}, nil},
		"one form too many":                  {places{4, 2}, nothing, places{1, 0}, []string{"4 forms, Start has 3", "Delete 1 form.", "Export their messages first if you need them."}},
		"many forms too many":                {places{8, 4}, nothing, places{5, 0}, []string{"8 forms, Start has 3", "Delete 5 forms."}},
		"an invite too many":                 {places{1, 5}, nothing, places{0, 1}, []string{"5 users, Start has 4", "invite"}},
		"both":                               {places{5, 7}, nothing, places{2, 3}, []string{"5 forms, Start has 3", "Delete 2 forms.", "7 users, Start has 4"}},
		"an exception for just as many":      {places{5, 7}, except(plan.Change{Forms: number(5), Users: number(7)}, inMay), places{0, 0}, nil},
		"an exception for one form less":     {places{5, 4}, except(plan.Change{Forms: number(4)}, inMay), places{1, 0}, []string{"Delete 1 form."}},
		"an exception for less than it has":  {places{3, 4}, except(plan.Change{Forms: number(2)}, inMay), places{1, 0}, []string{"Delete 1 form."}},
		"an exception for submissions alone": {places{4, 4}, except(plan.Change{Messages: number(9)}, inMay), places{1, 0}, []string{"Delete 1 form."}},
		"an exception that ends before then": {places{5, 4}, except(plan.Change{Forms: number(5)}, at(2027, 3, 31, 0, 0)), places{2, 0}, []string{"Delete 2 forms."}},
		"an extra that stays has the room":   {places{5, 5}, extra, places{0, 0}, nil},
		"an extra that stays, and one more":  {places{6, 6}, extra, places{1, 1}, []string{"Delete 1 form."}},
		"an extra that stops has none then":  {places{5, 5}, func(c *counter) { extra(c); c.notes("small") }, places{2, 1}, []string{"Delete 2 forms."}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), "small")
			ada := c.owner()
			honest, form := c.downOn(ada, c.opensPay(ada, "start"))
			c.hasForms(ada, one.has.forms) // the page was opened when it fitted
			c.invitesMore(one.has.people)
			one.with(c)
			page := c.opensPay(ada, "start")
			fits := one.goes == places{}
			if page.canBeChosen() != fits {
				t.Fatalf("PAY-AC6 that it can be chosen is %v, want %v: %.700s", !fits, fits, mainOf(page).words)
			}
			page.saysAll(t, "plan.choose.unfit", "Go down to the Start plan")
			if fits {
				page.saysNone(t, "PAY-AC6", "does not fit", "Delete")
				c.goesDown(ada, "start")
				c.agrees("PAY-AC6", ada)
				if _, next, _ := c.stands(); next == nil {
					t.Error("PAY-AC6 it fits, and nothing is noted")
				}
				return
			}
			page.saysAll(t, "plan.choose.unfit", append(one.says, "This does not fit in the Start plan yet.")...)
			if to := page.link(t, keepMine); to != ada.root+"/admin/plan" {
				t.Errorf("plan.choose.unfit %q leads to %q", keepMine, to)
			}
			for limit, there := range map[bool][2]string{one.goes.forms > 0: {"Open forms", "/admin/forms"}, one.goes.people > 0: {"Open members", "/admin/members"}} {
				if limit && page.link(t, there[0]) != ada.root+there[1] {
					t.Errorf("plan.choose.unfit %q leads to %q", there[0], page.link(t, there[0]))
				}
			}
			if one.goes.forms == 0 {
				page.saysNone(t, "PAY-AC6 the forms fit", "Delete")
			}
			// The form of the page from before is refused at the click, and so is that of this page, whose
			// button is off. One that names no offer at all is of the page of a first payment, in a tab from
			// before there was a plan: that reads what has become of it, but for a note, which is said first.
			unfit, paidFor := "does not fit in the Start plan yet", "already has a paid plan."
			if _, next, _ := c.stands(); next != nil {
				paidFor = unfit
			}
			off := page.buttonOf(goDown + "April 1")
			if off == nil || !off.disabled || !off.values.Has("offer") || off.values.Get("offer") != "" {
				t.Fatalf("PAY-AC6 the page has no button that is off, with no offer, but %+v", off)
			}
			writes, was := c.writes(), c.saidThere()
			for _, one := range []struct {
				of, says string
				sent     url.Values
			}{{"the page from before", unfit, form}, {"this page", unfit, off.values}, {"a first payment", paidFor, url.Values{}}} {
				a := plainly(ada.lands(c.notToStripe("PAY-AC6 sent by "+one.of, ada.post(honest, one.sent))))
				a.saysAll(t, "PAY-AC6 sent by "+one.of, one.says)
			}
			c.is("PAY-AC6 sent all the same, Stripe has", c.saidThere(), was)
			if n := c.writes() - writes; n != 0 {
				t.Errorf("PAY-AC6 something was asked to change at Stripe %d times", n)
			}
			// As much goes as the page says, and it can be chosen.
			c.goesAway(ada, one.goes)
			if !c.opensPay(ada, "start").canBeChosen() {
				t.Fatalf("PAY-AC6 with %+v gone it can't be chosen: %.600s", one.goes, mainOf(c.opensPay(ada, "start")).words)
			}
			c.goesDown(ada, "start")
			c.agrees("PAY-AC6", ada)
		})
	}
}

// goesAway deletes forms and takes back invites.
func (c *counter) goesAway(v *visitor, n places) {
	c.t.Helper()
	var ids []string
	c.in(c.acme, func(s *store.Store) {
		all, err := s.ListForms(access.AllForms())
		c.must(err)
		for _, one := range all {
			ids = append(ids, one.ID)
		}
	})
	for _, id := range ids[:n.forms] {
		if a := v.post(v.root+"/admin/forms/"+id+"/delete", nil); a.status >= 400 {
			c.t.Fatalf("to delete a form is answered %d", a.status)
		}
	}
	invites, err := c.main.Invites(c.acme)
	c.must(err)
	for _, one := range invites[:n.people] {
		_, err := c.main.TakeBackInvite(c.acme, one.ID, c.ada.ID)
		c.must(err)
	}
}

// TestEveryChangeHasToFit: the price says when it begins, and nothing else. A dearer plan can be
// too small, and a cheaper one can have more of everything.
func TestEveryChangeHasToFit(t *testing.T) { // PAY-AC6, PAY-D14, PAY-R10
	t.Parallel()
	c := aPayer(t, midMarch(), "small")
	c.alsoSells("odd", "Odd", 5500, "formward=plan place=4 forms=2 users=90 submissions=9900 held_days=29 emails=900 agents=yes")
	c.alsoSells("deal", "Deal", 900, "formward=plan place=5 forms=99 users=99 submissions=99000 held_days=99 emails=990 agents=yes")
	c.alsoSells("twin", "Twin", 1100, "formward=plan place=6 forms=14 users=12 submissions=1700 held_days=19 emails=50 agents=yes")
	ada := c.owner()
	c.hasForms(ada, 2)
	path, form := c.offers(ada, "odd").path, c.offers(ada, "odd").form
	c.hasForms(ada, 3)
	page := c.opensPay(ada, "odd")
	if page.canBeChosen() {
		t.Errorf("PAY-D14 a dearer plan that is too small can be chosen: %q", buttonsOf(page))
	}
	page.saysAll(t, "PAY-D14", "Upgrade to the Odd plan", "This does not fit in the Odd plan yet.", "3 forms, Odd has 2", "Delete 1 form.")
	page.saysNone(t, "PAY-D14 nothing is taken away from a plan that isn't chosen", keepMine)
	if to := page.link(t, "Cancel"); to != ada.root+"/admin"+thePlans && to != ada.root+"/admin/plan" {
		t.Errorf("PAY-D14 %q leads to %q", "Cancel", to)
	}
	paid := c.paidAll()
	plainly(ada.lands(c.notToStripe("PAY-D14", ada.post(path, form)))).saysAll(t, "PAY-D14 sent all the same", "does not fit in the Odd plan yet")
	c.is("PAY-D14 paid is", c.paidAll(), paid)

	// Of the same price, it is no more either, and nothing is to pay today.
	for _, short := range []string{"twin", "deal"} {
		page := c.opensPay(ada, short)
		page.saysNone(t, "PAY-D14 the smaller sum", " stop")
		c.goesDown(ada, short)
		c.is("PAY-D14 until the 1st it has", c.has(c.acme), onSmall)
		c.agrees("PAY-D14", ada)
	}
	c.is("PAY-D14 paid is", c.paidAll(), paid)
	c.is("design E30 the last choice holds", c.saidThere(), "Small; then Deal")
	c.itIs(at(2027, 4, 1, 0, 0))
	c.is("PAY-D14 from the 1st it has", c.has(c.acme), "Deal with 990 emails")
}

// TestTheLimitsAreThoseOfTheClick: a plan that got smaller in Stripe since the page was opened.
func TestTheLimitsAreThoseOfTheClick(t *testing.T) { // PAY-AC6, PAY-AC2
	t.Parallel()
	c := aPayer(t, midMarch(), "big")
	ada := c.owner()
	c.hasForms(ada, 5)
	path, form := c.downOn(ada, c.opensPay(ada, "small"))
	c.inStripe("POST", "products/"+c.product["small"], "metadata[forms]", "4")
	c.takesOver()
	plainly(ada.lands(c.notToStripe("PAY-AC6", ada.post(path, form)))).saysAll(t, "PAY-AC6 at the click", "5 forms, Small has 4", "Delete 1 form.")
	c.is("PAY-AC6 at the click Stripe has", c.saidThere(), "Big")
}

// TestWhatStopsIsSaidAndStopsNobody: agents, emails, days of held messages and submissions.
func TestWhatStopsIsSaidAndStopsNobody(t *testing.T) { // PAY-AC6, PAY-R9, plan.choose.unfit
	t.Parallel()
	const same = "formward=plan place=2 forms=31 users=21 submissions=7100 held_days=29 emails=410 agents=yes"
	for what, one := range map[string]struct{ from, to, says string }{
		"no agents any more":         {"agents=yes", "agents=no", "agents"},
		"fewer emails":               {"emails=410", "emails=17", "17 emails"},
		"no emails any more":         {"emails=410", "emails=0", "emails"},
		"fewer days":                 {"held_days=29", "held_days=8", "8 days"},
		"fewer submissions":          {"submissions=7100", "submissions=1", "1 submission"},
		"nothing but a smaller sum":  {"", "", ""},
		"more of everything it gets": {"emails=410", "emails=900", ""},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), "big")
			c.alsoSells("less", "Less", 500, strings.Replace(same, one.from, one.to, 1))
			ada := c.owner()
			page := mainOf(c.opensPay(ada, "less"))
			words := strings.ToLower(plainly(page).reads())
			for _, thing := range []string{"agent", "email", "day", "submission"} {
				if is := regexp.MustCompile(`\b` + thing + `s?\b`).MatchString(words); is != strings.Contains(one.says, thing) {
					t.Errorf("PAY-R9 that the page speaks of %q is %v: %.500s", thing, is, words)
				}
			}
			if !strings.Contains(words, one.says) {
				t.Errorf("plan.choose.unfit, the third line: the page doesn't say %q: %.500s", one.says, words)
			}
			c.goesDown(ada, "less")
			c.is("PAY-AC6 Stripe has", c.saidThere(), "Big; then Less")
		})
	}
}

// TestTheLastChoiceHoldsWhereItIsMore, and where it is less, and the page names before what else is noted, and what becomes of it.
// The table says what is to hold now and from the 1st on, for each way a change can end.
func TestTheLastChoiceHoldsWhereItIsMore(t *testing.T) { // PAY-AC14, PAY-R9, design E30, E33, E34
	t.Parallel()
	theLastChoiceHolds(t, true)
}

func TestTheLastChoiceHoldsWhereItIsLess(t *testing.T) { // PAY-AC14, PAY-R9, design E30, E34
	t.Parallel()
	theLastChoiceHolds(t, false)
}

func theLastChoiceHolds(t *testing.T, more bool) {
	t.Helper()
	const goOnAsBefore = "as before"
	for what, one := range map[string]struct {
		paid, notes []string
		choose      string   // "" to keep the plan
		names       []string // of what was noted, on the page before
		want        string
	}{
		"nothing noted, more":                      {[]string{"small", "mail"}, nil, "big", []string{"Email"}, "Big, Email"},
		"the extra stops, more":                    {[]string{"small", "mail"}, []string{"small"}, "big", []string{"Email", "March 31"}, "Big, Email; then Big"},
		"a smaller plan, more":                     {[]string{"small", "mail"}, []string{"mail"}, "big", []string{"Start", "Email"}, "Big, Email"},
		"the end of both, more":                    {[]string{"small", "mail"}, []string{}, "big", []string{"Start", "Email"}, "Big, Email"},
		"the end, more":                            {[]string{"small"}, []string{}, "big", []string{"Start"}, "Big"},
		"the extra stops, less":                    {[]string{"big", "mail"}, []string{"big"}, "small", []string{"Email", "March 31"}, "Big, Email; then Small"},
		"the extra stops, to the first plan":       {[]string{"big", "mail"}, []string{"big"}, "start", []string{"Email", "March 31"}, "Big, Email; then nothing"},
		"a smaller plan, another one":              {[]string{"big", "mail"}, []string{"mail"}, "small", []string{"Email"}, "Big, Email; then Email, Small"},
		"the end, a smaller plan":                  {[]string{"big", "mail"}, []string{}, "small", []string{"Start", "Email"}, "Big, Email; then Email, Small"},
		"a smaller plan, kept":                     {[]string{"big", "mail"}, []string{"mail", "small"}, "", nil, "Big, Email"},
		"a smaller plan and the extra stops, kept": {[]string{"big", "mail"}, []string{"small"}, "", nil, "Big, Email; then Big"},
	} {
		if (one.choose == "big") != more {
			continue
		}
		ends := []string{"paid"}
		if what == "the extra stops, more" || what == "the end of both, more" { // a note that goes on, and one that goes
			ends = append(ends, "refused", "confirmed", "never confirmed")
		}
		for _, end := range ends {
			t.Run(what+", "+end, func(t *testing.T) {
				t.Parallel()
				c := aPayer(t, midMarch(), one.paid...)
				c.picks(map[string]stripetest.Card{"paid": stripetest.Good, "refused": stripetest.Refused, "confirmed": stripetest.Asks, "never confirmed": stripetest.Asks}[end])
				if one.notes != nil {
					c.notes(one.notes...)
				}
				before, want, ada := c.saidThere(), one.want, c.owner()
				named := int64(-1)
				switch one.choose {
				case "":
					c.keeps(ada)
				case "big":
					o := c.offers(ada, "big")
					mainOf(o.page).saysAll(t, "design E30 the page before", one.names...)
					named = o.monthly
					if end == "paid" {
						if done, a := c.presses("design E30", ada, o); !done {
							t.Fatalf("design E30 nothing was done: %.500s", mainOf(a).words)
						}
						break
					}
					a := ada.post(o.path, o.form)
					if end == "refused" {
						want, named = goOnAsBefore, -1
						break
					}
					if !strings.HasPrefix(a.to, "https://invoice.example/i/") {
						t.Fatalf("design E33 it leads to %q", a.to)
					}
					if end == "confirmed" {
						c.passes(5 * time.Minute)
						c.must(c.stripe.Pays(a.to, ""))
					} else {
						want, named = goOnAsBefore, -1
						c.passes(24 * time.Hour)
					}
				default:
					page := c.opensPay(ada, one.choose)
					mainOf(page).saysAll(t, "design E30 the page before", one.names...)
					named = c.namedFrom(page)
					c.goesDown(ada, one.choose)
				}
				if want == goOnAsBefore {
					want = before
				}
				// Nobody presses anything more, and with the next look all is noted that is to be.
				c.takesOver()
				c.passes(time.Minute)
				c.behind.LookAtStripe(t.Context())
				c.behind.Round(t.Context())
				c.is("design E30 Stripe has", c.saidThere(), want)
				c.agrees("design E30", ada)
				if c.picks(stripetest.Good); c.saidThere() != want {
					t.Errorf("design E30 with another card Stripe has %s", c.saidThere())
				}
				c.itIs(at(2027, 4, 1, 13, 0))
				c.takesOver()
				_, then, is := strings.Cut(want, "; then ")
				if !is {
					then = want
				}
				c.is("design E30 from the 1st Stripe has", c.saidThere(), strings.TrimPrefix(then, "nothing"))
				c.agrees("design E30 from the 1st", c.owner())
				if all := c.billed(); named > 0 && all[len(all)-1] != named {
					t.Errorf("PAY-R9 the page said %d for every month, and on the 1st %v is paid", named, all)
				}
			})
		}
	}
}

// namedFrom is the sum of every month that the page of a smaller plan names.
func (c *counter) namedFrom(page answer) int64 {
	c.t.Helper()
	for _, word := range strings.Fields(page.said(c.t, "From April 1")) {
		if strings.HasPrefix(word, "$") {
			return centsOf(c.t, word)
		}
	}
	c.t.Fatalf("PAY-R9 the page names no sum: %q", page.said(c.t, "From April 1"))
	return 0
}

// TestNobodyButAnOwnerChangesWhatIsPaid, with what an owner's pages would send: the sum that was
// named, the smaller plan, what is taken back, and the way to another card.
func TestNobodyButAnOwnerChangesWhatIsPaid(t *testing.T) { // PAY-R5, PAY-AC11, PAY-R8
	t.Parallel()
	c := aPayer(t, midMarch(), "small")
	ada := c.owner()
	more := c.offers(ada, "big")
	down, form := c.downOn(ada, c.opensPay(ada, "start"))
	c.goesDown(ada, "start")
	keep, kept := ada.fills(plainly(ada.at("/plan")), keepMine, nil)
	c.nobodyElseSends(ada, map[string]url.Values{more.path: more.form, down: form, keep: kept, ada.root + "/admin" + c.payFor("big") + "/card": {}})
	c.keeps(ada) // it is as it was, for whoever may
	c.is("PAY-AC11 kept by the owner Stripe has", c.saidThere(), "Small")
}

// nobodyElseSends has everybody but an owner send what the pages of ada would, by its address:
// nothing is changed, at Acme or at an organization of their own.
func (c *counter) nobodyElseSends(ada *visitor, sent map[string]url.Values) {
	c.t.Helper()
	was, writes, paid := c.saidThere(), c.writes(), c.paidAll()
	gone := c.as(c.mia, c.acme)
	c.becomes(c.mia, c.box, roles.Owner)
	all := map[string]*visitor{"an admin": c.as(c.mia, c.acme), "the owner of another one": c.as(c.ben, c.box), "somebody of none": c.as(c.jon, c.box), "nobody who is signed in": c.browser()}
	c.settled()
	c.becomes(c.mia, c.acme, roles.Admin)
	tries := func(who string, v *visitor) {
		c.t.Helper()
		for path, form := range sent {
			a := v.post(path, form)
			if a.status == http.StatusOK || strings.Contains(a.to, "://") {
				c.t.Errorf("PAY-AC11 %s sends %s and is answered %d, to %q", who, path, a.status, a.to)
			}
			// And at an organization of their own, where they have one.
			if v.root != "" && v.root != ada.root {
				if b := v.post(strings.Replace(path, ada.root, v.root, 1), form); b.status >= 500 || strings.Contains(b.to, "://") {
					c.t.Errorf("PAY-AC11 %s sends it to their own and is answered %d, to %q", who, b.status, b.to)
				}
			}
		}
	}
	for who, v := range all {
		tries(who, v)
	}
	c.becomes(c.mia, c.acme, roles.Member)
	tries("a member", gone)
	c.must(c.main.RemoveMember(c.acme, c.mia.ID, c.ada.ID))
	tries("one who was there", gone)
	c.is("PAY-R8 Stripe has", c.saidThere(), was)
	c.is("PAY-R8 paid is", c.paidAll(), paid)
	if n := c.writes() - writes; n != 0 {
		c.t.Errorf("PAY-AC11 something was asked to change at Stripe %d times", n)
	}
}

// TestWithNothingToChangeNothingIsChanged: a form of paying that is sent where nobody pays, and
// one that keeps a plan for which nothing is noted.
func TestWithNothingToChangeNothingIsChanged(t *testing.T) { // PAY-AC14, PAY-R5
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada := c.owner()
	writes := c.writes()
	for _, path := range []string{keepAt, c.payFor("big") + "/card", c.payFor("start"), c.payFor("never") + "/card"} {
		a := ada.post(ada.root+"/admin"+path, nil)
		if a.status >= 500 || strings.Contains(a.to, "://") {
			t.Errorf("PAY-AC14 where nobody pays %s is answered %d, to %q", path, a.status, a.to)
		}
	}
	c.is("PAY-AC14 it has", c.has(c.acme), onStart)
	c.paysFor(stripetest.Good, "small")
	writes = c.writes() - writes
	was := c.writes()
	ada.lands(c.notToStripe("PAY-AC14 with nothing noted", ada.post(ada.root+"/admin"+keepAt, nil)))
	c.is("PAY-AC14 with nothing noted Stripe has", c.saidThere(), "Small")
	if n := c.writes() - was; n != 0 || writes != 0 {
		t.Errorf("PAY-AC14 with nothing to change something was asked to change at Stripe %d and %d times", writes, n)
	}
	c.agrees("PAY-AC14", ada)
}
