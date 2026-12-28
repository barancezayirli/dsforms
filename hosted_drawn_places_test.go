package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Where the drawings of the plan's pages have a thing: what stops beside what is too much, the way
// to the invoices, when the counts start again, and what an extra is (T31 of phase 3). The driver is
// in hosted_counter_test.go and hosted_changing_test.go. Every number of a plan is made up.

// listRow is one row of a list: its picture, its words and the links and buttons in it.
type listRow struct {
	icon, says string
	presses    int
}

// listRows are the rows of the lists in <main>, as they stand.
func (a answer) listRows() (all []listRow) {
	for _, one := range strings.Split(mainOf(a).body, "<li")[1:] {
		one, _, _ = strings.Cut("<li"+one, "</li>")
		els, words := readHTML(one)
		row := listRow{says: plainWords(words)}
		for _, el := range els {
			switch el.name {
			case "use":
				row.icon = el.attr("href")
			case "a", "button":
				row.presses++
			}
		}
		all = append(all, row)
	}
	return all
}

// TestWhatStopsStandsUnderWhatIsTooMuch: a smaller plan says what stops with it also while
// something is to go first, as it does once that is gone. By itself it keeps no plan from fitting.
func TestWhatStopsStandsUnderWhatIsTooMuch(t *testing.T) { // PAY-AC6, plan.choose.unfit (third line), plan.pay.down
	t.Parallel()
	const (
		submissions = "Fewer submissions 150 submissions a month instead of 1,700."
		held        = "Spam is held for less long Held for 8 days instead of 19."
		emails      = "Fewer emails 6 emails a month instead of 40."
		noEmails    = "Emails stop No emails are sent any more, about new messages or to your waitlists."
		agents      = "Agents stop Agents can no longer connect."
	)
	// Small has 1700 submissions, 19 held days, 40 emails and agents.
	for what, one := range map[string]struct {
		paid  []string
		has   string // of the smaller plan, beside 2 forms and 4 users
		stops []string
	}{
		"nothing stops":                    {[]string{"small"}, "submissions=1700 held_days=19 emails=40 agents=yes", nil},
		"fewer submissions":                {[]string{"small"}, "submissions=150 held_days=19 emails=40 agents=yes", []string{submissions}},
		"fewer days for held messages":     {[]string{"small"}, "submissions=1700 held_days=8 emails=40 agents=yes", []string{held}},
		"fewer emails":                     {[]string{"small"}, "submissions=1700 held_days=19 emails=6 agents=yes", []string{emails}},
		"no emails":                        {[]string{"small"}, "submissions=1700 held_days=19 emails=0 agents=yes", []string{noEmails}},
		"no emails but those of the extra": {[]string{"small", "mail"}, "submissions=1700 held_days=19 emails=0 agents=yes", []string{"Fewer emails 430 emails a month instead of 470."}},
		"no agents":                        {[]string{"small"}, "submissions=1700 held_days=19 emails=40 agents=no", []string{agents}},
		"all of it":                        {[]string{"small"}, "submissions=150 held_days=8 emails=0 agents=no", []string{submissions, held, noEmails, agents}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), one.paid...)
			c.alsoSells("tight", "Tight", 900, "formward=plan place=4 forms=2 users=4 "+one.has)
			ada := c.owner()
			c.hasForms(ada, 2)
			c.invitesMore(4)
			fits := c.opensPay(ada, "tight")
			if !fits.canBeChosen() {
				t.Fatalf("PAY-AC6 a plan with which only this stops can not be chosen: %.600s", mainOf(fits).words)
			}
			stops := fits.listRows()
			var says []string
			for _, row := range stops {
				says = append(says, row.says)
				if row.presses != 0 || row.icon == "" {
					t.Errorf("plan.choose.unfit a row of what stops has a picture and nothing to press: %+v", row)
				}
			}
			if !slices.Equal(says, one.stops) {
				t.Fatalf("plan.pay.down what stops is %q, want %q", says, one.stops)
			}

			c.hasForms(ada, 3)
			c.invitesMore(6)
			unfit := c.opensPay(ada, "tight")
			unfit.saysAll(t, "plan.choose.unfit", "This does not fit in the Tight plan yet.")
			if unfit.canBeChosen() {
				t.Error("PAY-AC6 a plan that does not fit can be chosen")
			}
			rows := unfit.listRows()
			if len(rows) < 2 || !strings.HasPrefix(rows[0].says, "3 forms, Tight has 2") || !strings.HasPrefix(rows[1].says, "6 users, Tight has 4") {
				t.Fatalf("plan.choose.unfit the rows are %+v, want what is too much first", rows)
			}
			if got := rows[2:]; !slices.Equal(got, stops) {
				t.Errorf("plan.choose.unfit under what is too much stands %+v, want the rows of what stops, as on the page to go down, with nothing to press: %+v", got, stops)
			}
		})
	}
}

// TestThePageOfThePlanIsInTheOrderOfItsDrawing: the invoices are the second button beside the
// first, and when the counts start again stands once, over all the bars.
func TestThePageOfThePlanIsInTheOrderOfItsDrawing(t *testing.T) { // PAY-AC16, PAY-AC23, plan.extra.off, plan.usage.far
	t.Parallel()
	noneOnSale := func(c *counter) {
		for _, short := range []string{"small", "big", "mail"} {
			c.inStripe("POST", "products/"+c.product[short], "active", "false")
		}
		c.takesOver()
	}
	const invoices = "Payment and invoices, btn btn-secondary"
	for what, one := range map[string]struct {
		with    func(c *counter)
		buttons []string
	}{
		"on the first plan": {func(*counter) {}, []string{"See plans, btn btn-primary", invoices}},
		"on a paid one":     {func(c *counter) { c.paysFor(stripetest.Good, "small") }, []string{"Change plan, btn btn-primary", invoices}},
		"with emails too":   {func(c *counter) { c.paysFor(stripetest.Good, "small", "mail") }, []string{"Change plan, btn btn-primary", invoices}},
		"with none on sale": {noneOnSale, []string{askUs + ", btn btn-primary", invoices}},
		"with nobody to ask either": {func(c *counter) {
			noneOnSale(c)
			c.startsAgain(func(d *hostedDeps) { d.paidAt(c.t, c.stripe) })
		}, []string{invoices}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			one.with(c)
			page := plainly(mainOf(c.owner().at("/plan")))

			var clusters [][]string
			for _, piece := range strings.Split(page.body, `<div class="cluster"`)[1:] {
				piece, _, _ = strings.Cut(piece, "</div>")
				if !strings.Contains(piece, "Payment and invoices") {
					continue
				}
				var buttons []string
				for _, link := range strings.Split(piece, "<a ")[1:] {
					link, _, _ = strings.Cut("<a "+link, "</a>")
					els, says := readHTML(link)
					buttons = append(buttons, says+", "+els[0].attr("class"))
				}
				clusters = append(clusters, buttons)
			}
			if len(clusters) != 1 || !slices.Equal(clusters[0], one.buttons) || strings.Count(page.words, "Payment and invoices") != 1 {
				t.Errorf("plan.extra.off the buttons beside the invoices are %q, want one cluster of %q", clusters, one.buttons)
			}

			page.inOrder(t, "plan.extra.off", "What you use", "Counts start again on April 1.", "Submissions this month")
		})
	}
}

// inOrder fails unless each of these stands on the page once, right after the one before.
func (a answer) inOrder(t *testing.T, item string, says ...string) {
	t.Helper()
	for _, one := range says {
		if n := strings.Count(a.words, one); n != 1 {
			t.Errorf("%s %q stands there %d times, want once", item, one, n)
		}
	}
	if want := strings.Join(says, " "); !strings.Contains(a.words, want) {
		t.Errorf("%s it does not say %q in this order: %.500s", item, want, a.words)
	}
}

// TestWhatAnExtraIsStandsOverTheExtras, in the same words on the page of the plan and of the plans.
func TestWhatAnExtraIsStandsOverTheExtras(t *testing.T) { // PAY-AC16, plan.extra.off, plan.choose.three
	t.Parallel()
	ada := aCounter(t, aMarchDay).owner()
	for _, path := range []string{"/plan", thePlans} {
		t.Run(path, func(t *testing.T) {
			plainly(mainOf(ada.at(path))).inOrder(t, "plan.extra.off", "Extras", "Added to any plan. Add or stop one at any time.", "Email "+extraText)
		})
	}
}
