package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The plans on the website (T64 of phase 6): the page of the prices, for whoever reads what the service costs. What is
// expected comes from the spec (LCH-R2, LCH-AC2), E1 to E3 of the design, and the drawing web.pricing.month of batch-6, whose
// words are in planning/design/sketch/gen/b6.py. The driver is the counter of hosted_counter_test.go. Where "Choose this" leads
// is in hosted_choose_this_test.go; how the page looks is in e2e/website.spec.ts and e2e/every-service-page.spec.ts. What
// holds for every page of the website is asked of it in hosted_website_test.go. Every plan, name and price is made up.

// thePrices is the address of the plans on the website.
const thePrices = "/pricing"

// onTheWebsite is that page, as somebody sees it who was never here.
func (c *counter) onTheWebsite() answer {
	c.t.Helper()
	return plainly(must(c.t, c.browser().get(thePrices), http.StatusOK))
}

// benChooses is the page "Choose a plan" for Ben, whose organization has the first plan and never paid.
func (c *counter) benChooses() answer { c.t.Helper(); return plainly(c.as(c.ben, c.box).at(thePlans)) }

// forSale is what a page says is sold: each plan as "name | price | what it has, line by line", and each extra as its sentence.
type forSale struct{ plans, extras []string }

var (
	thePrice  = regexp.MustCompile(`(?s)class="price"[^>]*>(.*?)</`)
	anExtra   = regexp.MustCompile(`(?s)<li data-extra="[^"]*">.*?</li>`)
	aLineOfIt = regexp.MustCompile(`(?s)<li\b.*?</li>`)
)

// offers reads that off the website and off "Choose a plan" alike.
func (a answer) offers(t *testing.T) (all forSale) {
	t.Helper()
	says := func(text string) string {
		_, words := readHTML(text)
		return plainly(answer{words: words}).reads()
	}
	for _, card := range strings.Split(a.body, `data-plan="`)[1:] {
		card = `<div data-plan="` + card
		head, price, list := headingsOf(answer{body: card}), thePrice.FindStringSubmatch(card), firstOf(answer{body: card}, "ul").body
		if len(head) == 0 || price == nil {
			t.Fatalf("LCH-AC2 a plan on %s has no heading or no price: %.400q", a.path, card)
		}
		var lines []string
		for _, line := range aLineOfIt.FindAllString(list, -1) {
			lines = append(lines, says(line))
		}
		all.plans = append(all.plans, plainly(answer{words: head[0][2:]}).reads()+" | "+says(price[1])+" | "+strings.Join(lines, ", "))
	}
	for _, row := range anExtra.FindAllString(a.body, -1) {
		all.extras = append(all.extras, strings.TrimSuffix(says(row), " Add")) // which only an owner in the app can press
	}
	return all
}

const (
	// What each of the plans of the counter has, by the settings that it has in Stripe (ofStart, ofSmall and ofBig).
	// Beside each line stands, for whoever has the page read to them, what the tick or the cross says.
	hasStart = "3 forms: included, 4 users: included, 70 submissions a month: included, 0 emails a month: not included, Agents: not included"
	hasSmall = "13 forms: included, 12 users: included, 1,700 submissions a month: included, 40 emails a month: included, Agents: included"
	hasBig   = "31 forms: included, 21 users: included, 7,100 submissions a month: included, 410 emails a month: included, Agents: included"
	// And the rest, which none of them has.
	noneOfIt  = ", Twenty: not included, Freebie: not included, Without the Formward name: not included"
	allOfIt   = ", Twenty: included, Freebie: included, Without the Formward name: included"
	ofAnEmail = "Email Emails about new messages, and emails to your waitlists. "
)

// TestTheWebsiteHasThePageOfThePrices: the plans side by side, one's own server beside them, and questions people ask.
func TestTheWebsiteHasThePageOfThePrices(t *testing.T) { // LCH-AC1, LCH-AC2, web.pricing.month
	t.Parallel()
	c := aCounter(t, aMarchDay)
	a := c.onTheWebsite()
	if got, want := headingsOf(a), []string{"1 Free to start, free to host yourself", "2 Start", "2 Small", "2 Big", "2 Your own server", "2 Extras", "2 Questions people ask", "2 Put your first form to work"}; !slices.Equal(got, want) {
		t.Errorf("LCH-AC1 the headings are %q\nand drawn, with the extras, %q", got, want)
	}
	inThisOrder(t, "LCH-AC1", mainOf(a), "Free to start, free to host yourself",
		"Start", "$0", "3 forms", "Start free",
		"Small", "$11.00", "a month", "13 forms", "Choose this",
		"Big", "$33.00", "a month", "31 forms", "Choose this",
		"Your own server", "$0", "you run it", "Every feature", "No limits", "Open source", "How to install",
		"Extras", "430 emails for $7.00 a month",
		"Questions people ask",
		"What if I get more messages than my plan has?", "Your form keeps working. The new messages are kept for a month, and you read them after an upgrade.",
		"Can I leave?", "Yes. Export everything first. You cancel in the app, and keep the plan to the end of the month.",
		"Is the free one on my own server smaller?", "No. It has every feature and no limits. Hosted adds organizations with roles, because we run it for many.",
		"Does spam count?", "No. What the spam filter holds does not use up your plan.",
		"Put your first form to work")
	// The words that the drawing leaves open are none of a page.
	mainOf(a).saysNone(t, "LCH-AC1", "to be decided", "One line on", "Some forms", "Second plan", "your plan ")
	_, under, _ := strings.Cut(a.body, "</h1>")
	if under, _, _ = strings.Cut(under, "data-plan="); len(firstOf(answer{body: under}, "p").reads()) < 20 {
		t.Errorf("LCH-AC1 under the heading stands %q, and drawn is a line on what every plan has", firstOf(answer{body: under}, "p").reads())
	}
	if to := a.cardOf(t, "Start").link(t, "Start free"); to != "/signup" {
		t.Errorf("LCH-R2 the free plan leads to %q, want /signup", to)
	}
	for _, name := range []string{"Small", "Big"} {
		if to := a.cardOf(t, name).link(t, "Choose this"); strings.HasPrefix(to, "//") || !strings.HasPrefix(to, "/") {
			t.Errorf("LCH-R2 %q of %s leads to %q, want a page of ours", "Choose this", name, to)
		}
	}
	if to := mainOf(a).link(t, "How to install"); withoutPlace(to) != selfHosting {
		t.Errorf("LCH-AC1 one's own server leads to %q, want %s", to, selfHosting)
	}
	// Whoever is signed in may read it too, and it is the same.
	if in := c.owner().get(thePrices); in.status != http.StatusOK || in.body != a.body {
		t.Errorf("LCH-R1 an owner who is signed in gets %d, and the same page: %v", in.status, in.body == a.body)
	}
}

// inYen has everything that is sold cost so many yen, which have no cents, by the short names.
func (c *counter) inYen(costs map[string]int) {
	c.t.Helper()
	for short, yen := range costs {
		c.inAnotherCurrency(short, "jpy", yen)
	}
}

// inAnotherCurrency gives what is sold a price in the smallest pieces of that currency, in the place of the one it had.
func (c *counter) inAnotherCurrency(short, currency string, pieces int) {
	c.t.Helper()
	was := c.price[short]
	c.price[short], _ = c.inStripe("POST", "prices", "product", c.product[short], "currency", currency, "unit_amount", fmt.Sprint(pieces), "recurring[interval]", "month", "tax_behavior", "inclusive")["id"].(string)
	c.inStripe("POST", "prices/"+was, "active", "false")
}

// TestTheWebsiteAndChooseAPlanShowTheSame: whatever is set up in Stripe, and as soon as it is changed there, without a restart.
func TestTheWebsiteAndChooseAPlanShowTheSame(t *testing.T) { // LCH-AC2, LCH-R2, E3
	t.Parallel()
	const start, small, big = "Start | $0 | " + hasStart + noneOfIt, "Small | $11.00 | " + hasSmall + noneOfIt, "Big | $33.00 | " + hasBig + noneOfIt
	email := []string{ofAnEmail + "430 emails for $7.00 a month."}
	stops := func(c *counter, shorts ...string) {
		for _, short := range shorts {
			c.inStripe("POST", "products/"+c.product[short], "active", "false")
		}
	}
	for what, one := range map[string]struct {
		changes func(c *counter)
		want    forSale
	}{
		"three plans and an extra": {func(*counter) {}, forSale{[]string{start, small, big}, email}},
		"one plan, and no extra":   {func(c *counter) { stops(c, "small", "big", "mail") }, forSale{[]string{start}, nil}},
		"two plans":                {func(c *counter) { stops(c, "big") }, forSale{[]string{start, small}, email}},
		"four plans, the last with all there is, and two extras": {func(c *counter) {
			c.product["huge"], _ = c.stripe.Sells("Huge", 99_999_999, stripeSettings("formward=plan place=4 forms=1000000 users=1 submissions=1 held_days=29 emails=1 agents=yes twenty=yes freebie=yes own_name=yes"))
			c.product["more"], _ = c.stripe.Sells("More of it", 150, stripeSettings("formward=extra place=2 forms=1 users=2"))
		}, forSale{[]string{start, small, big, "Huge | $999,999.99 | 1,000,000 forms: included, 1 user: included, 1 submission a month: included, 1 email a month: included, Agents: included" + allOfIt},
			append(slices.Clone(email), "More of it 1 form and 2 users for $1.50 a month.")}},
		"a plan off sale, which somebody has": {func(c *counter) {
			c.must(c.main.PutOnPlan(c.acme, c.product["small"]))
			stops(c, "small")
		}, forSale{[]string{start, big}, email}},
		"the places changed": {func(c *counter) { c.inStripe("POST", "products/"+c.product["big"], "metadata[place]", "0") }, forSale{[]string{big, start, small}, email}},
		"another name, price and limit": {func(c *counter) {
			c.inStripe("POST", "products/"+c.product["small"], "name", "Little", "metadata[forms]", "17")
			c.costs("small", 1250)
			c.costs("mail", 99)
		}, forSale{[]string{start, "Little | $12.50 | " + strings.Replace(hasSmall, "13 forms", "17 forms", 1) + noneOfIt, big}, []string{ofAnEmail + "430 emails for $0.99 a month."}}},
		"in yen": {func(c *counter) { c.inYen(map[string]int{"start": 0, "small": 1500, "big": 4800, "mail": 900}) },
			forSale{[]string{"Start | 0 JPY | " + hasStart + noneOfIt, "Small | 1500 JPY | " + hasSmall + noneOfIt, "Big | 4800 JPY | " + hasBig + noneOfIt}, []string{ofAnEmail + "430 emails for 900 JPY a month."}}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			// Both were read before, by whoever keeps the pages open: what is changed is there at the next look.
			reader := c.browser()
			before := must(t, reader.get(thePrices), http.StatusOK).offers(t)
			if was := (forSale{[]string{start, small, big}, email}); fmt.Sprintf("%q", before) != fmt.Sprintf("%q", was) {
				t.Fatalf("LCH-AC2 before the change the website offers\n%q\nwant\n%q", before, was)
			}
			one.changes(c)
			c.takesOver()
			website, app := must(t, reader.get(thePrices), http.StatusOK), c.benChooses()
			for where, got := range map[string]forSale{"the website": website.offers(t), "Choose a plan": app.offers(t)} {
				if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", one.want) {
					t.Errorf("LCH-AC2 %s offers\n%q\nwant\n%q", where, got, one.want)
				}
			}
			if what == "in yen" && strings.Contains(website.body, "$") {
				t.Errorf("E24 the prices are in yen, and the website has a sum in dollars: %.900s", mainOf(website).reads())
			}
			if one.want.extras == nil {
				mainOf(website).saysNone(t, "LCH-AC2 with no extra on sale", "Extras")
			}
			if n := strings.Count(website.body, "Your own server"); n == 0 {
				t.Error("LCH-AC1 one's own server is no longer beside the plans")
			}
		})
	}
}

// ---- when Stripe gives nothing ----

// notRight are changes in Stripe that make its list one that can't be taken over, each beside another change that is right.
var notRight = map[string]func(c *counter){
	"a number that is none":  func(c *counter) { c.inStripe("POST", "products/"+c.product["small"], "metadata[forms]", "many") },
	"a plan without a price": func(c *counter) { c.inStripe("POST", "prices/"+c.price["small"], "active", "false") },
	"no first plan":          func(c *counter) { c.inStripe("POST", "products/"+c.product["start"], "active", "false") },
	"one price with three decimals, in a currency that is not known here": func(c *counter) { c.inAnotherCurrency("small", "kwd", 3_500) },
	"every price with three decimals": func(c *counter) {
		for short, pieces := range map[string]int{"start": 0, "small": 3_500, "big": 9_990, "mail": 2_005} {
			c.inAnotherCurrency(short, "kwd", pieces)
		}
	},
	"an extra that adds nothing": func(c *counter) {
		c.stripe.Sells("Nothing", 300, stripeSettings("formward=extra place=3"))
	},
}

// TestTheLastPlansStayWhenStripeGivesNoRightList: whole, and nothing of the wrong one, also after a restart.
func TestTheLastPlansStayWhenStripeGivesNoRightList(t *testing.T) { // LCH-R2, LCH-AC2, E3
	t.Parallel()
	ways := map[string]func(c *counter){
		"Stripe doesn't answer": func(c *counter) { c.stripe.Breaks("* *", stripetest.Away) },
		"Stripe says 500":       func(c *counter) { c.stripe.Breaks("* *", stripetest.Fails) },
	}
	for what, wrong := range notRight {
		ways[what] = wrong
	}
	for what, breaks := range ways {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			website, app := c.onTheWebsite().body, mainOf(c.benChooses()).body
			same := func(when string) {
				t.Helper()
				if now := c.onTheWebsite(); now.body != website {
					t.Errorf("LCH-AC2 %s the website is another one: %q", when, now.offers(t))
				}
				if now := mainOf(c.benChooses()).body; now != app {
					t.Errorf(`E3 %s "Choose a plan" is another one: %.900s`, when, now)
				}
			}
			// What is right among it is not taken either: nobody can tell what else was meant.
			c.inStripe("POST", "products/"+c.product["big"], "name", "Bigger", "metadata[forms]", "99")
			breaks(c)
			c.takesOver()
			same("then")
			c.startsAgain(func(d *hostedDeps) { withContact(d); d.paidAt(t, c.stripe) })
			same("after a restart, before Stripe is asked,")
			c.takesOver()
			same("after a restart, when Stripe was asked,")
		})
	}
}

var aSum = regexp.MustCompile(`[$€£]\s?\d|\d\s?(?:[$€£]|USD|EUR|JPY|KWD)`)

// plansCome fails unless the page says that there are no plans yet, and has the two ways to begin all the same.
func plansCome(t *testing.T, when string, a answer) {
	t.Helper()
	main := plainly(mainOf(a))
	if a.status != http.StatusOK || !regexp.MustCompile(`(?i)\bplans (?:are coming|come) soon\b`).MatchString(main.reads()) {
		t.Errorf("E3 %s the page of the prices (%d) does not say that plans come soon: %.600s", when, a.status, main.reads())
	}
	if found := aSum.FindString(main.reads()); found != "" {
		t.Errorf("LCH-AC2 %s it names the price %q", when, found)
	}
	if n := strings.Count(a.body, "data-plan"); n != 0 {
		t.Errorf("E3 %s it shows %d plans", when, n)
	}
	// Those of its own, not the ones of the box at the end of every page.
	own, _, _ := strings.Cut(main.body, "Put your first form to work")
	page := answer{path: a.path, body: own}
	for words, to := range map[string]string{"Start free": "/signup", "Host it yourself": selfHosting} {
		if got := page.link(t, words); got != to {
			t.Errorf("E3 %s %q leads to %q, want %s", when, words, got, to)
		}
	}
	main.saysNone(t, "E3 "+when, "Choose this", "Extras", "The first one") // the plan that a command made
}

func TestBeforeAnythingIsOnSaleThePageSaysThatPlansCome(t *testing.T) { // LCH-R2, LCH-AC2, E3
	t.Parallel()
	never := theService(t, withContact)
	plansCome(t, "Stripe was never set up:", never.browser().get(thePrices))

	s, small := aStripe(t)
	h := theService(t, func(d *hostedDeps) { withContact(d); d.paidAt(t, s) })
	plansCome(t, "Stripe was not asked yet:", h.browser().get(thePrices))
	mended := s.Breaks("* *", stripetest.Away)
	h.behind.LookAtStripe(t.Context())
	plansCome(t, "Stripe is away from the start:", h.browser().get(thePrices))
	mended()
	s.Does("POST", "products/"+small, "metadata[forms]", "many")
	h.behind.LookAtStripe(t.Context())
	plansCome(t, "the first list is wrong:", h.browser().get(thePrices))
	s.Does("POST", "products/"+small, "metadata[forms]", "13")
	h.behind.LookAtStripe(t.Context())
	if got := h.browser().get(thePrices).offers(t); len(got.plans) != 2 || len(got.extras) != 1 {
		t.Errorf("LCH-AC2 once the list is right the website offers %q, want two plans and an extra", got)
	}

	// Whoever takes Stripe's settings away sells nothing any more: "Choose a plan" is not there, and nothing leads to it.
	c := aCounter(t, aMarchDay)
	c.startsAgain(withContact)
	plansCome(t, "Stripe is no longer set up:", c.browser().get(thePrices))
}

// ---- what it costs to look ----

// TestAThousandVisitsAskStripeNothing, wait for nobody and are the same: while Stripe is away, and while another write has its
// turn at the database, which a page that notes anything would wait for.
func TestAThousandVisitsAskStripeNothing(t *testing.T) { // LCH-R2
	t.Parallel()
	c := aCounter(t, aMarchDay)
	want := c.onTheWebsite().body
	c.costs("small", 1250) // so that Stripe is asked, once more, and does not answer
	c.stripe.Breaks("* *", stripetest.Away)
	c.takesOver()
	asked := len(c.stripe.Asked())
	dbfail.HoldTurn(t, filepath.Join(c.dir, "service.db"))
	if a := c.browser().get(thePrices); a.status != http.StatusOK { // before a thousand wait as long
		t.Fatalf("LCH-R2 while another write has its turn the page answers %d: it waits for that turn, and it writes nothing", a.status)
	}
	var visits sync.WaitGroup
	var others sync.Map
	n := c.opens(func() {
		for range 20 {
			visits.Go(func() {
				for range 50 {
					w := httptest.NewRecorder()
					c.ServeHTTP(w, httptest.NewRequest("GET", c.site+thePrices, nil))
					if got := strings.ReplaceAll(w.Body.String(), "<wbr>", ""); w.Code != http.StatusOK || got != want || len(w.Result().Cookies()) != 0 {
						others.Store(fmt.Sprintf("%d with %d cookies: %.200q", w.Code, len(w.Result().Cookies()), got), true)
					}
				}
			})
		}
		visits.Wait()
	})
	others.Range(func(one, _ any) bool {
		t.Errorf("LCH-R2 of a thousand visits one is answered %v", one)
		return true
	})
	if now := c.stripe.Asked(); len(now) != asked {
		t.Errorf("LCH-R2 a thousand visits ask Stripe %d times, first %v", len(now)-asked, now[asked])
	}
	if n != 0 {
		t.Errorf("LCH-R2 a thousand visits open %d databases of organizations", n)
	}
}

// TestAVisitReadsTheSameHoweverMuchIsSold: a page is quick because it reads little, which is counted here, since no clock of a
// test is.
func TestAVisitReadsTheSameHoweverMuchIsSold(t *testing.T) { // LCH-R2
	t.Parallel()
	c := aCounter(t, aMarchDay)
	q := dbfail.Watch(t, c.main.DB())
	reads := func() int {
		return q.During(nil, func() { must(t, c.browser().get(thePrices), http.StatusOK) })
	}
	few := reads()
	q.Unwatched(func() {
		for n := range 20 {
			c.stripe.Sells(fmt.Sprintf("Plan %d", n), 5000+n, stripeSettings(fmt.Sprintf("formward=plan place=%d forms=1 users=1 submissions=1 held_days=9 emails=0 agents=no", 10+n)))
			c.stripe.Sells(fmt.Sprintf("Extra %d", n), 500+n, stripeSettings(fmt.Sprintf("formward=extra place=%d forms=1", 10+n)))
		}
		c.takesOver()
	})
	if many := reads(); few == 0 || few > 3 || many != few {
		t.Errorf("LCH-R2 a visit asks the main database %d times with three plans and %d times with 23, want the same, and three at most", few, many)
	}
	if n := len(c.onTheWebsite().offers(t).plans); n != 23 {
		t.Errorf("there are %d plans on the page, so this tests nothing", n)
	}
}

// TestWhenThePlansCantBeReadThePageSaysSo: a broken database is no service without plans, and nobody is shown a part of them.
func TestWhenThePlansCantBeReadThePageSaysSo(t *testing.T) { // LCH-R2, E3
	t.Parallel()
	c := aCounter(t, aMarchDay)
	whole := c.onTheWebsite().body
	var a answer
	broken := 0
	dbfail.Watch(t, c.main.DB()).Each(t, func() { a = c.browser().get(thePrices) }, func(refused string) {
		if a.status == http.StatusOK && a.body == whole {
			return
		}
		broken++
		if a.status != http.StatusInternalServerError && a.status != http.StatusServiceUnavailable || !strings.Contains(a.reads(), trouble) {
			t.Errorf("E3 a query is refused: %s: the page answers %d, want that something went wrong: %.300s", refused, a.status, a.reads())
		}
		if strings.Contains(strings.ToLower(a.reads()), "soon") || aSum.MatchString(a.reads()) || strings.Contains(a.body, dbfail.Word) {
			t.Errorf("E3 a query is refused: %s: the page says %.300s", refused, a.reads())
		}
	})
	if broken == 0 {
		t.Error("whichever query is refused, the page is shown, so this tests nothing")
	}
}

// TestAListThatIsTakenOverDuringAVisitIsShownWhole: the old one or the new one, at whichever query of the visit it comes.
func TestAListThatIsTakenOverDuringAVisitIsShownWhole(t *testing.T) { // LCH-R2, E3
	t.Parallel()
	c := aCounter(t, aMarchDay)
	q := dbfail.Watch(t, c.main.DB())
	is := []func(){
		func() {
			c.inStripe("POST", "products/"+c.product["small"], "name", "Small")
			c.inStripe("POST", "products/"+c.product["mail"], "name", "Email", "metadata[emails]", "430")
		},
		func() {
			c.inStripe("POST", "products/"+c.product["small"], "name", "Little")
			c.inStripe("POST", "products/"+c.product["mail"], "name", "Letters", "metadata[emails]", "555")
		},
	}
	page := map[string]string{} // each of the two as it is by itself, by which it is
	for n, sets := range is {
		q.Unwatched(func() { sets(); c.takesOver(); page[c.onTheWebsite().body] = fmt.Sprint("list ", n) })
	}
	if len(page) != 2 {
		t.Fatalf("the two lists give %d pages, so this tests nothing", len(page))
	}
	queries, came := 1, 0
	for at := 1; at <= queries; at++ {
		q.Unwatched(func() { is[at%2](); c.takesOver(); is[1-at%2]() })
		var a answer
		queries = q.During(func(n int) bool {
			if n == at {
				came++
				q.Unwatched(c.takesOver)
			}
			return false
		}, func() { a = c.browser().get(thePrices) })
		if page[a.body] == "" {
			t.Errorf("E3 another list is taken over at query %d of a visit, and the page (%d) is neither the old one nor the new one: %q", at, a.status, a.offers(t))
		}
	}
	if came == 0 {
		t.Error("no visit asked the main database, so this tests nothing")
	}
}

// ---- what somebody typed in Stripe ----

// TestWhatIsTypedInStripeIsTextOnTheWebsite: the names of the plans and the extras, whatever is in them and however long.
func TestWhatIsTypedInStripeIsTextOnTheWebsite(t *testing.T) { // LCH-R2
	t.Parallel()
	long := strings.TrimSpace(strings.Repeat("Größe und mehr ", 16)) + strings.Repeat("W", 11) // 250 letters
	names := map[string]string{                                                                // what a page says of each
		`<script>alert(1)</script>`:                        `<script>alert(1)</script>`,
		`"><img src=x onerror=alert(2)>`:                   `"><img src=x onerror=alert(2)>`,
		`</h2></div></main><a href="//evil.example">x</a>`: `</h2></div></main><a href="//evil.example">x</a>`,
		`' onmouseover='alert(3)`:                          `' onmouseover='alert(3)`,
		`{{.Plans}} &lt;b&gt; &amp;`:                       `{{.Plans}} &lt;b&gt; &amp;`,
		"Pro\u202Egnp\u2066.exe":                           "Prognp.exe",
		"خطة كبيرة":                                        "خطة كبيرة",
		long:                                               long,
	}
	c := aCounter(t, aMarchDay)
	quiet, place := c.onTheWebsite(), 10
	for name := range names {
		place++
		for _, one := range []string{"plan users=1 submissions=1 held_days=9 emails=0 agents=no", "extra"} {
			c.stripe.Sells(name, 5000+place, stripeSettings(fmt.Sprintf("forms=1 place=%d formward=%s", place, one)))
		}
	}
	c.takesOver()
	a := c.onTheWebsite()
	got := a.offers(t)
	if len(got.plans) != 3+len(names) || len(got.extras) != 1+len(names) {
		t.Fatalf("LCH-R2 the page has %d plans and %d extras, want %d and %d", len(got.plans), len(got.extras), 3+len(names), 1+len(names))
	}
	for typed, says := range names {
		if !slices.ContainsFunc(got.plans, func(one string) bool { return strings.HasPrefix(one, says+" | $50.") }) {
			t.Errorf("LCH-R2 no plan is called %q as it was typed (%q): %.900q", says, typed, got.plans)
		}
		if !slices.ContainsFunc(got.extras, func(one string) bool { return strings.HasPrefix(one, says+" 1 form for $50.") }) {
			t.Errorf("LCH-R2 no extra is called %q as it was typed (%q): %.900q", says, typed, got.extras)
		}
	}
	// Nothing of it became a part of the page: the same elements as before, but for those of a card and a row.
	kinds := func(a answer) map[string]bool {
		all := map[string]bool{}
		for _, el := range a.elements {
			all[el.name] = true
			for _, at := range el.attrs {
				if strings.HasPrefix(at.name, "on") || strings.Contains(at.value, "alert(") {
					t.Errorf("LCH-R2 a <%s> of the page has %s=%q", el.name, at.name, at.value)
				}
				if at.name == "href" && strings.Contains(at.value, "evil.example") {
					t.Errorf("LCH-R2 a <%s> of the page leads to %q", el.name, at.value)
				}
			}
		}
		return all
	}
	before := kinds(quiet)
	for name := range kinds(a) {
		if !before[name] {
			t.Errorf("LCH-R2 the names bring a <%s> into the page", name)
		}
	}
	for _, once := range []string{"<main", "</main>", "<footer", "<h1"} {
		if n := strings.Count(a.body, once); n != 1 {
			t.Errorf("LCH-R2 with these names the page has %d of %s, want one", n, once)
		}
	}
	if strings.ContainsAny(a.body, "\u202E\u2066") {
		t.Error("LCH-R2 a name turns the direction of what comes after it")
	}
	if now, was := metaOf(a), metaOf(quiet); now["title"] != was["title"] || now["description"] != was["description"] {
		t.Errorf("LCH-R2 what the page says of itself changes with the names: %q and %q", now["title"], now["description"])
	}
}
