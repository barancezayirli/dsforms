package main

import (
	"go/ast"
	"go/parser"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What stops is named on every way on which a plan gets smaller or loses something, before anybody
// agrees to it or while it can still be put right (review M1, M2 and M5 of T43 of phase 4). There is one
// list of it: what is expected comes from planning/specs/after-a-submit.md, R23, planning/specs/payments.md,
// AC6 and R9, and the drawing plan.pay.down. The driver is in hosted_counter_test.go and hosted_changing_test.go.

// aWayDown is one of them: who is on it, from which plan to which, and what each place says that names
// what stops there.
type aWayDown struct {
	from, to string
	begins   func(t *testing.T) (*counter, *visitor)
	says     func(t *testing.T, c *counter, v *visitor) map[string]string
}

// stopping are the rows of a page, as one text.
func (a answer) stopping() string {
	var all []string
	for _, row := range a.listRows() {
		all = append(all, row.says)
	}
	return strings.Join(all, "\n")
}

// thePage is a way whose page is that of a plan to choose, with the rows of what stops.
func thePage(short string) func(*testing.T, *counter, *visitor) map[string]string {
	return func(_ *testing.T, c *counter, v *visitor) map[string]string {
		return map[string]string{"the page before it": c.opensPay(v, short).stopping()}
	}
}

// theQuestion is what is asked before a plan is cancelled: in the box over the page, which is all that
// the form of the button brings along for it, and on the page of its own without a script.
func theQuestion(t *testing.T, c *counter, v *visitor) map[string]string {
	t.Helper()
	page := c.bill(v)
	asked := must(t, v.press(page, cancelPlan, nil), 200)
	return map[string]string{"the box": page.forItsBox(t, "/plan/cancel"), "the page that asks": plainly(mainOf(asked)).stopping()}
}

// forItsBox is what a form says and brings along for its question: the words in it, and its data- attributes.
func (a answer) forItsBox(t *testing.T, path string) string {
	t.Helper()
	for _, one := range strings.Split(a.body, "<form")[1:] {
		one, _, _ = strings.Cut("<form"+one, "</form>")
		els, words := readHTML(one)
		if !strings.HasSuffix(els[0].attr("action"), path) {
			continue
		}
		for _, el := range els {
			for _, at := range el.attrs {
				if strings.HasPrefix(at.name, "data-") {
					words += "\n" + at.value
				}
			}
		}
		return plainWords(words)
	}
	t.Fatalf("PAY-AC25 %s has no form to %s", a.path, path)
	return ""
}

// whatHappensNext is the page of a payment that is missing.
func whatHappensNext(t *testing.T, c *counter, v *visitor) map[string]string {
	t.Helper()
	return map[string]string{"what happens next": next(t, c.fix(v))}
}

func paysAndLooks(day time.Time, shorts ...string) func(*testing.T) (*counter, *visitor) {
	return func(t *testing.T) (*counter, *visitor) {
		c := aPayer(t, midMarch(), shorts...)
		c.itIs(day)
		c.takesOver()
		return c, c.forYears(c.ada)
	}
}

func monthFailsWith(card stripetest.Card) func(*testing.T) (*counter, *visitor) {
	return func(t *testing.T) (*counter, *visitor) { return aFailedOne(t, card, "small") }
}

// waysDown are all of them. One that is added to the program is found by TestEachWayDownIsKnown.
var waysDown = map[string]aWayDown{
	"a smaller plan":              {"big", "small", paysAndLooks(midMarch(), "big"), thePage("small")},
	"cancelled":                   {"small", "start", paysAndLooks(midMarch(), "small"), theQuestion},
	"cancelled, and over at once": {"small", "start", paysAndLooks(utc(time.April, 1, 5, 0), "small"), theQuestion},
	"a month that was refused":    {"small", "start", monthFailsWith(stripetest.Refused), whatHappensNext},
	"a month the bank asks about": {"small", "start", monthFailsWith(stripetest.Asks), whatHappensNext},
	"a month that is disputed":    {"small", "start", monthFailsWith(stripetest.Disputed), whatHappensNext},
	"a bigger plan that is disputed": {"big", "small", func(t *testing.T) (*counter, *visitor) {
		c := aPayer(t, midMarch(), "small")
		c.paysNextWith(stripetest.Disputed)
		ada := c.forYears(c.ada)
		c.upgrades(ada, "big")
		c.takesOver()
		c.settled()
		return c, ada
	}, whatHappensNext},
	"a dearer plan": {"small", "big", paysAndLooks(midMarch(), "small"), thePage("big")},
	"a dearer plan that does not fit yet": {"small", "narrow", func(t *testing.T) (*counter, *visitor) {
		c, ada := paysAndLooks(midMarch(), "small")(t)
		c.alsoSells("narrow", "Narrow", 9900, "formward=plan place=5 forms=1 users=21 submissions=7100 held_days=29 emails=410 agents=yes")
		c.hasForms(ada, 2)
		return c, ada
	}, thePage("narrow")},
	"the first plan that is paid": {"start", "small", func(t *testing.T) (*counter, *visitor) {
		c := aCounter(t, aMarchDay)
		c.inStripe("POST", "products/"+c.product["mail"], "active", "false") // with it: TestAnExtraToTickCanKeepTheEmails
		c.takesOver()
		return c, c.forYears(c.ada)
	}, thePage("small")},
}

// emails finds that emails stop, in a row of the list or in a sentence.
var emails = regexp.MustCompile(`(?i)\be?mails?\b`)

// losesIn is what a text says that stops: the features, and email.
func losesIn(t *testing.T, says string) string {
	t.Helper()
	all := support.Features(func(f plan.Feature) bool { return wordOf(t, f).MatchString(says) })
	if emails.MatchString(says) {
		all += " email"
	}
	return strings.TrimSpace(all)
}

// hasOnly gives a plan in Stripe these features, and emails or none.
func (c *counter) hasOnly(short string, has func(what string) bool) {
	c.t.Helper()
	c.inStripe("POST", "products/"+c.product[short], "metadata[emails]", map[bool]string{true: "40", false: "0"}[has("email")])
	c.sets(short, func(f plan.Feature) bool { return has(string(f)) })
}

// TestEachWayDownNamesWhatStops, each thing that does and nothing that doesn't: the features, one that is
// added later too, and email.
func TestEachWayDownNamesWhatStops(t *testing.T) { // ACT-R23, PAY-AC6, PAY-R9, PAY-AC25, PAY-AC26, PAY-D10
	t.Parallel()
	losses := map[string]string{"": ""} // what stops, by what neither plan has
	all := "email"
	for _, f := range slices.Backward(plan.AllFeatures) {
		all = string(f) + " " + all
	}
	for _, one := range strings.Fields(all) {
		losses[one] = ""
	}
	for name, way := range waysDown {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, v := way.begins(t)
			check := func(lost, neither string) {
				t.Helper()
				c.hasOnly(way.from, func(what string) bool { return !slices.Contains(strings.Fields(neither), what) })
				c.hasOnly(way.to, func(what string) bool { return !slices.Contains(strings.Fields(lost+" "+neither), what) })
				if got, want := c.hasNow(c.acme), support.Features(func(f plan.Feature) bool { return !strings.Contains(neither, string(f)) }); got != want {
					t.Fatalf("ACT-R23 it has %q now, want %q, or this tests nothing", got, want)
				}
				for where, says := range way.says(t, c, v) {
					if got := losesIn(t, says); got != lost {
						t.Errorf("ACT-R23 where %q stops and neither plan has %q, %s names %q: %.700q", lost, neither, where, got, says)
					}
				}
			}
			for lost := range losses {
				check(lost, "")
			}
			check(all, "")
			check("", all)
		})
	}
}

// TestCancellingAsksWithTheRowsOfGoingDown: what stops stands there as on the page of a smaller plan, the
// numbers too, and with the extras gone, which nobody keeps who cancels.
func TestCancellingAsksWithTheRowsOfGoingDown(t *testing.T) { // PAY-AC25, PAY-R9, PAY-AC6, plan.pay.down
	t.Parallel()
	c := aPayer(t, midMarch(), "small", "mail")
	ada := c.owner()
	want := []string{
		"Fewer submissions 70 submissions a month instead of 1,700.",
		"Spam is held for less long Held for 9 days instead of 19.",
		"Emails stop No emails are sent any more, about new messages or to your waitlists.",
		"Agents stop Agents can no longer connect.",
	}
	page := c.bill(ada)
	asked := plainly(mainOf(must(t, ada.press(page, cancelPlan, nil), 200)))
	asked.saysAll(t, "PAY-AC25 the page that asks", "Cancel the plan?", "nothing is deleted")
	rows := asked.listRows()
	if got := strings.Split(asked.stopping(), "\n"); !slices.Equal(got, want) {
		t.Errorf("plan.pay.down the page that asks has the rows %q, want %q", got, want)
	}
	for _, row := range rows {
		if row.icon == "" || row.presses != 0 {
			t.Errorf("plan.pay.down a row of what stops has a picture and nothing to press: %+v", row)
		}
	}
	box := page.forItsBox(t, "/plan/cancel")
	for _, words := range []string{"70 submissions", "9 days"} {
		if !strings.Contains(box, words) {
			t.Errorf("PAY-AC25 the box over the page doesn't say %q: %q", words, box)
		}
	}
}

// TestWhatStopsIsSaidInAFewWords on the page of a payment that is missing: each thing by its name in one
// sentence, and of the name of the service that it shows again. A bigger plan that is disputed has the
// same sentence, about the plan that they go back to.
func TestWhatStopsIsSaidInAFewWords(t *testing.T) { // ACT-R23, PAY-AC26, PAY-D10, plan.failed.pay, review N1 of T43
	t.Parallel()
	of := map[string]string{
		"":                                     "",
		"email":                                " Email stops.",
		"agents":                               " Agents stop.",
		"twenty":                               " Twenty stops.",
		"freebie":                              " The freebie stops.",
		"own_name":                             " The Formward name shows again.",
		"email agents":                         " Email and agents stop.",
		"twenty freebie":                       " Twenty and the freebie stop.",
		"freebie own_name":                     " The freebie stops, and the Formward name shows again.",
		"agents own_name":                      " Agents stop, and the Formward name shows again.",
		"email agents twenty":                  " Email, agents and Twenty stop.",
		"email agents twenty freebie":          " Email, agents, Twenty and the freebie stop.",
		"email twenty freebie own_name":        " Email, Twenty and the freebie stop, and the Formward name shows again.",
		"email agents twenty freebie own_name": " Email, agents, Twenty and the freebie stop, and the Formward name shows again.",
	}
	for name, goes := range map[string]string{
		"a month that was refused":       "Acme zz-acme goes to the Start plan.",
		"a month that is disputed":       "Acme zz-acme goes to the Start plan.",
		"a bigger plan that is disputed": "Acme zz-acme goes back to the Small plan.",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			way := waysDown[name]
			c, v := way.begins(t)
			for lost, says := range of {
				c.hasOnly(way.from, func(string) bool { return true })
				c.hasOnly(way.to, func(what string) bool { return !slices.Contains(strings.Fields(lost), what) })
				for where, got := range way.says(t, c, v) {
					if want := goes + says + " Nothing is deleted."; !strings.Contains(got, want) {
						t.Errorf("ACT-R23 where %q stops, %s is %q, want %q", lost, where, got, want)
					}
				}
			}
		})
	}
}

// TestAnExtraThatStopsIsNamedWithTheRest: where email was bought beside a bigger plan and both are
// disputed, it comes first in the one sentence. Alone it keeps the sentence that is drawn.
func TestAnExtraThatStopsIsNamedWithTheRest(t *testing.T) { // ACT-R23, PAY-D10, plan.failed.disputed, review N1 of T43
	t.Parallel()
	c := aPayer(t, midMarch(), "small")
	ada := c.forYears(c.ada)
	c.adds(ada, "mail")
	c.upgrades(ada, "big")
	for _, one := range c.inStripe("GET", "charges")["data"].([]any)[:2] { // the last two: the month stays paid
		c.stripe.Disputes(one.(map[string]any)["id"].(string))
	}
	c.takesOver()
	c.settled()
	c.hasOnly("big", func(what string) bool { return what != "email" })
	for lost, says := range map[string]string{
		"":                               " and Email stops.",
		"agents":                         ". Email and agents stop.",
		"own_name":                       ". Email stops, and the Formward name shows again.",
		"agents twenty freebie":          ". Email, agents, Twenty and the freebie stop.",
		"agents twenty freebie own_name": ". Email, agents, Twenty and the freebie stop, and the Formward name shows again.",
	} {
		c.hasOnly("small", func(what string) bool { return what != "email" && !slices.Contains(strings.Fields(lost), what) })
		want := "Acme zz-acme goes back to the Small plan" + says + " Nothing is deleted."
		if got := next(t, c.fix(ada)); !strings.Contains(got, want) {
			t.Errorf("ACT-R23 where email and %q stop, the page has %q, want %q", lost, got, want)
		}
	}
}

// TestAnExtraToTickCanKeepTheEmails: the page before the first payment doesn't say that emails stop while
// an extra on it adds some, ticked or not. What else stops stands there, and so do the emails where no
// extra on it has any.
func TestAnExtraToTickCanKeepTheEmails(t *testing.T) { // ACT-R23, PAY-AC7, plan.pay.first, review N4 of T43
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada := c.forYears(c.ada)
	c.hasOnly("start", func(string) bool { return true })
	c.hasOnly("small", func(what string) bool { return what != "email" && what != "agents" })
	c.alsoSells("room", "Room", 500, "formward=extra place=2 forms=5")
	if page := c.opensPay(ada, "small"); page.box("Email, 430 a month") == nil {
		t.Fatalf("PAY-AC7 there is no extra to tick, or this tests nothing: %.700s", page.reads())
	} else if got := losesIn(t, page.stopping()); got != "agents" {
		t.Errorf("ACT-R23 with an extra to tick that adds emails, the page says that %q stops, want agents alone: %q", got, page.stopping())
	}
	c.inStripe("POST", "products/"+c.product["mail"], "active", "false")
	c.takesOver()
	if page := c.opensPay(ada, "small"); page.box("Email, 430 a month") != nil || !strings.Contains(page.reads(), "Room") {
		t.Fatalf("PAY-AC7 the extra without emails is not the only one, or this tests nothing: %.700s", page.reads())
	} else if got := losesIn(t, page.stopping()); got != "agents email" {
		t.Errorf("ACT-R23 with no extra to tick that adds emails, the page says that %q stops, want agents and emails: %q", got, page.stopping())
	}
}

// TestAPaymentPageThatDoesNotOpenSaysWhetherEmailsStop: there is no box to tick on it any more, so what
// was ticked before counts.
func TestAPaymentPageThatDoesNotOpenSaysWhetherEmailsStop(t *testing.T) { // ACT-R23, PAY-AC10, plan.pay.closed, review N4 of T43
	t.Parallel()
	for name, of := range map[string]struct {
		ticked []string
		stops  string
	}{
		"nothing was ticked":              {nil, "agents email"},
		"an extra with emails was ticked": {[]string{"mail"}, "agents"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			ada := c.forYears(c.ada)
			c.hasOnly("start", func(string) bool { return true })
			c.hasOnly("small", func(what string) bool { return what != "email" && what != "agents" })
			path, form := c.ticks(ada, c.opensPay(ada, "small"), goOn, of.ticked...)
			c.stripe.Breaks("* *", stripetest.Away)
			page := plainly(ada.post(path, form))
			page.saysAll(t, "plan.pay.closed", "The payment page does not open right now.")
			if got := losesIn(t, page.stopping()); got != of.stops {
				t.Errorf("ACT-R23 the page says that %q stops, want %q: %q", got, of.stops, page.stopping())
			}
		})
	}
}

// ---- one that is added later ----

// wayOf are the functions that take a choice about a plan, or reckon with a plan that ends by itself, each
// with the way in waysDown on which what stops is named, or with why there is none after "no: ".
var wayOf = map[string]string{
	"billing.go Cancel":           "cancelled; cancelled, and over at once",
	"change_press.go change":      "a smaller plan; a dearer plan; a dearer plan that does not fit yet",
	"pay.go wayTo":                "the first plan that is paid",
	"failed_pages.go fixData":     "a month that was refused; a month the bank asks about; a month that is disputed; a bigger plan that is disputed",
	"failed_pages.go owedNotice":  "no: the notice over each page, which leads to that of fixData",
	"failed_pages.go cameBack":    "no: back from the page of the card, to that of fixData or to the plan",
	"failed_mail.go paymentEmail": "no: whether an email is still due",
	"failed_mail.go failureOf":    "no: the email, which leads to the page of fixData and names what its drawing does",
	"suspended.go endsUnpaid":     "no: the end for each of those that ask it, with the days of a suspension",
	"failed.go whatIsMissing":     "no: which emails are due, and nothing that anybody reads",
	"failed.go undoPaidBack":      "no: a bigger plan that was paid back is taken off again, as whoever gave it back wanted",
	"late.go backToNewer":         "no: what was paid too late for is put back to what was chosen since",
	"change.go finishOne":         "no: does what was chosen on another page",
	"change.go boughtSince":       "no: reads what was paid for on another page",
	"keep.go Keep":                "no: they keep what they have",
	"extra.go addAtOnce":          "no: an extra only adds",
	"extra.go stopOrKeep":         "no: one extra, whose question says what it takes along: TestAnExtraIsStopped",
	"pay.go endPage":              "no: closes a page on which nothing was paid",
}

// takesOrEnds says that something writes a change of what is paid down, opens a payment page, or reckons
// with the end of what isn't paid.
func takesOrEnds(n ast.Node) bool {
	switch n := n.(type) {
	case *ast.CompositeLit:
		of, ok := n.Type.(*ast.SelectorExpr)
		return ok && of.Sel.Name == "PaidChange" && slices.ContainsFunc(n.Elts, func(one ast.Expr) bool {
			set, ok := one.(*ast.KeyValueExpr)
			if !ok {
				return false
			}
			key, ok := set.Key.(*ast.Ident)
			return ok && key.Name == "Kind"
		})
	case *ast.CallExpr:
		of, ok := n.Fun.(*ast.SelectorExpr)
		return ok && (of.Sel.Name == "EndsUnpaid" || of.Sel.Name == "endsUnpaid" || of.Sel.Name == "lapsesOf" || of.Sel.Name == "Checkout" && len(n.Args) == 3)
	}
	return false
}

// TestEachWayDownIsKnown: a function that makes a plan smaller, or has it end, and that nobody thought of
// is found by what it writes or asks.
func TestEachWayDownIsKnown(t *testing.T) { // ACT-R23, PAY-R9
	t.Parallel()
	for text, is := range map[string]bool{
		"service.PaidChange{Key: k, Kind: service.ChangeLess}": true, "pay.EndsUnpaid(since)": true, "b.endsUnpaid(id, since, disputed)": true, "b.lapsesOf(prices)": true, "o.till().Checkout(ctx, key, order)": true,
		"service.PaidChange{}": false, "service.PaidChange{Held: held}": false, "o.Main.Checkout(o.ID)": false, "service.Checkout{Key: k}": false,
	} {
		n, err := parser.ParseExpr(text)
		if err != nil {
			t.Fatal(err)
		}
		if takesOrEnds(n) != is {
			t.Errorf("that %s takes a choice or reckons with an end is %v", text, !is)
		}
	}
	found := map[string]bool{}
	for path, f := range everyFile(t) {
		if !strings.HasPrefix(path, "internal/hosted/") {
			continue
		}
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok {
				ast.Inspect(fn, func(n ast.Node) bool {
					if n != nil && takesOrEnds(n) {
						found[strings.TrimPrefix(path, "internal/hosted/")+" "+fn.Name.Name] = true
					}
					return true
				})
			}
		}
	}
	for _, place := range slices.Sorted(maps.Keys(found)) {
		if wayOf[place] == "" {
			t.Errorf("ACT-R23 %s takes a choice about a plan or reckons with its end, and nothing says where what stops is named: have its page ask the one list, and add the way to waysDown", place)
		}
	}
	proven := map[string]bool{}
	for place, ways := range wayOf {
		if !found[place] {
			t.Errorf("%s does nothing of the kind any more: take it off the list (%s)", place, ways)
		}
		if strings.HasPrefix(ways, "no: ") {
			continue
		}
		for _, way := range strings.Split(ways, "; ") {
			if _, is := waysDown[way]; !is {
				t.Errorf("%s is said to be %q, which waysDown hasn't", place, way)
			}
			proven[way] = true
		}
	}
	for way := range waysDown {
		if !proven[way] {
			t.Errorf("no function is on the way %q", way)
		}
	}
}
