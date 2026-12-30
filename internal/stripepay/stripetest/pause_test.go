package stripetest

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// A paused subscription, as the real Stripe answered on 2026-12-30 (planning/research/phase-6-stripe-pause.md). The
// sums are those that it took for the same prices at the same moments.

const paysNot, goesOn = "pause_collection[behavior]", "pause_collection"

type pausing struct {
	*Stripe
	small, big, extra, customer, sub string
}

// pausingFrom is somebody who pays for the small plan since 20 January.
func pausingFrom(t testing.TB, s *Stripe) *pausing {
	p := &pausing{Stripe: s}
	_, p.small = s.Sells("Small (made up)", 1000, nil)
	_, p.big = s.Sells("Big (made up)", 3000, nil)
	_, p.extra = s.Sells("Extra (made up)", 500, nil)
	p.customer, p.sub = s.Bought("org-a", Good, p.small)
	return p
}

func (p *pausing) pause()  { p.Does("POST", "subscriptions/"+p.sub, paysNot, "void") }
func (p *pausing) resume() { p.Does("POST", "subscriptions/"+p.sub, goesOn, "") }

// on is that moment of 2027.
func (p *pausing) on(month time.Month, day, hour, minute int) {
	p.Advance(time.Date(2027, month, day, hour, minute, 0, 0, time.UTC))
}

// bills are those of the subscription, the oldest first: what became of each, what was asked and what was taken.
func (p *pausing) bills() string {
	var out []string
	for _, one := range slices.Backward(ofIt(p.Stripe, "invoices", p.sub)) {
		i := one.(map[string]any)
		out = append(out, fmt.Sprintf("%v %v/%v", i["status"], i["amount_paid"], i["total"]))
	}
	return strings.Join(out, ", ")
}

// is says how the subscription stands: its state, and whether it is paused.
func (p *pausing) is() string {
	is := p.Does("GET", "subscriptions/"+p.sub)
	if by, _ := is["pause_collection"].(map[string]any); by != nil {
		return fmt.Sprintf("%v, paused by %v", is["status"], by["behavior"])
	}
	return fmt.Sprint(is["status"])
}

func (p *pausing) want(t *testing.T, when, is, bills string) {
	t.Helper()
	if got := p.is(); got != is {
		t.Errorf("%s it is %s, want %s", when, got, is)
	}
	if got := p.bills(); got != bills {
		t.Errorf("%s its bills are %s, want %s", when, got, bills)
	}
}

func TestAMonthUnderAPauseIsADraftForAnHourAndThenVoid(t *testing.T) { // LCH-R14, design E8, tried on 2026-12-30
	t.Parallel()
	p := pausingFrom(t, New(t))
	told := len(p.News())
	p.pause()
	if got := kindsOf(p.News()[told:]); !slices.Equal(got, []string{"customer.subscription.updated"}) {
		t.Errorf("of the pause it tells %q", got)
	}
	p.want(t, "after the pause", "active, paused by void", "paid 384/384")
	p.on(time.February, 1, 9, 59)
	told = len(p.News())
	p.on(time.February, 1, 10, 59)
	p.want(t, "a minute before eleven", "active, paused by void", "paid 384/384, draft 0/1000")
	if got := kindsOf(p.News()[told:]); !slices.Equal(got, []string{"invoice.created", "customer.subscription.updated"}) {
		t.Errorf("of the turn it tells %q", got)
	}
	told = len(p.News())
	p.on(time.February, 1, 11, 0)
	p.want(t, "at eleven", "active, paused by void", "paid 384/384, void 0/1000")
	want := []string{"payment_intent.created", "payment_intent.canceled", "invoice.updated", "invoice.finalized", "invoice.voided"}
	if got := kindsOf(p.News()[told:]); !slices.Equal(got, want) {
		t.Errorf("at eleven it tells %q, want %q", got, want)
	}
	month := ofIt(p.Stripe, "invoices", p.sub)[0].(map[string]any)
	if month["attempt_count"] != float64(0) || month["next_payment_attempt"] != nil {
		t.Errorf("the void bill was tried %v times, next at %v", month["attempt_count"], month["next_payment_attempt"])
	}
	charges := p.Does("GET", "charges", "customer", p.customer)["data"].([]any)
	if balance := p.Does("GET", "customers/"+p.customer)["balance"]; len(charges) != 1 || balance != nil && balance != float64(0) {
		t.Errorf("there are %d charges and %v on the balance, want the one of before and nothing", len(charges), balance)
	}
	p.on(time.March, 1, 12, 0)
	p.want(t, "a month later", "active, paused by void", "paid 384/384, void 0/1000, void 0/1000")
}

func TestWhenAPauseBeginsAndEndsOverTheHourOfTheDraft(t *testing.T) { // LCH-R14, design E8c, tried on 2026-12-30
	t.Parallel()
	for name, one := range map[string]struct {
		does  func(p *pausing)
		bills string // on 1 March at noon
	}{
		"paused while there is a draft": {func(p *pausing) { p.on(time.February, 1, 10, 30); p.pause() }, "void 0/1000, void 0/1000"},
		"paused once it is paid":        {func(p *pausing) { p.on(time.February, 1, 11, 30); p.pause() }, "paid 1000/1000, void 0/1000"},
		"on again within the month":     {func(p *pausing) { p.pause(); p.on(time.January, 25, 12, 0); p.resume() }, "paid 1000/1000, paid 1000/1000"},
		"on again after a void month":   {func(p *pausing) { p.pause(); p.on(time.February, 14, 12, 0); p.resume() }, "void 0/1000, paid 1000/1000"},
		"on again after the void":       {func(p *pausing) { p.pause(); p.on(time.February, 1, 13, 0); p.resume() }, "void 0/1000, paid 1000/1000"},
		"on again while it is a draft":  {func(p *pausing) { p.pause(); p.on(time.February, 1, 10, 30); p.resume() }, "paid 1000/1000, paid 1000/1000"},
		"twice": {func(p *pausing) {
			p.pause()
			p.resume()
			p.pause()
			p.pause()
			p.on(time.February, 2, 12, 0)
			p.resume()
			p.resume()
		}, "void 0/1000, paid 1000/1000"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := pausingFrom(t, New(t))
			one.does(p)
			before := p.bills()
			if paidNow := strings.Count(before, "paid"); strings.HasPrefix(name, "on again") && paidNow != 1 {
				t.Errorf("at once it takes something: %s", before)
			}
			p.on(time.March, 1, 12, 0)
			if got := p.bills(); got != "paid 384/384, "+one.bills {
				t.Errorf("its bills are %s, want %s", got, one.bills)
			}
		})
	}
}

func TestAChangeIsPaidAtOnceUnderAPause(t *testing.T) { // LCH-R14, design E8, tried on 2026-12-30
	t.Parallel()
	change := func(p *pausing, form ...string) {
		p.Does("POST", "subscriptions/"+p.sub, append(form, "proration_behavior", "always_invoice", "payment_behavior", "error_if_incomplete")...)
	}
	item := func(p *pausing) string {
		return p.Does("GET", "subscriptions/"+p.sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)["id"].(string)
	}
	p := pausingFrom(t, New(t))
	p.pause()
	change(p, "items[0][id]", item(p), "items[0][price]", p.big)
	p.want(t, "after the bigger plan", "active, paused by void", "paid 384/384, paid 769/769")
	change(p, "items[0][price]", p.extra)
	p.want(t, "after the extra", "active, paused by void", "paid 384/384, paid 769/769, paid 192/192")

	for _, goes := range []bool{false, true} {
		p := pausingFrom(t, New(t))
		p.pause()
		p.on(time.February, 14, 12, 0)
		if goes {
			p.resume()
		}
		change(p, "items[0][id]", item(p), "items[0][price]", p.big)
		var lines []any
		for _, one := range ofIt(p.Stripe, "invoices", p.sub)[0].(map[string]any)["lines"].(map[string]any)["data"].([]any) {
			lines = append(lines, one.(map[string]any)["amount"])
		}
		if got := fmt.Sprint(lines); got != "[-533 1598]" || !strings.HasSuffix(p.bills(), "void 0/1000, paid 1065/1065") {
			t.Errorf("in a void month, on again %v, it has the lines %s and the bills %s", goes, got, p.bills())
		}
	}
}

func TestWhatWasOpenBeforeIsNotTouchedByAPause(t *testing.T) { // LCH-R14, design E8, tried on 2026-12-30
	t.Parallel()
	late := func(t *testing.T) (*pausing, string) {
		p := pausingFrom(t, New(t))
		p.picks(p.customer, Refused)
		p.on(time.February, 1, 12, 0)
		p.pause()
		p.want(t, "late and paused", "past_due, paused by void", "paid 384/384, open 0/1000")
		return p, ofIt(p.Stripe, "invoices", p.sub)[0].(map[string]any)["id"].(string)
	}
	t.Run("Stripe tries it again and takes it", func(t *testing.T) {
		t.Parallel()
		p, _ := late(t)
		p.picks(p.customer, Good)
		p.on(time.February, 4, 12, 0)
		p.want(t, "after the next try", "active, paused by void", "paid 384/384, paid 1000/1000")
	})
	t.Run("asked for no more it stays open over the 1st, and is paid when it is asked for", func(t *testing.T) {
		t.Parallel()
		p, open := late(t)
		p.Does("POST", "invoices/"+open, "auto_advance", "false")
		p.picks(p.customer, Good)
		p.on(time.March, 1, 12, 0)
		p.want(t, "after the 1st", "past_due, paused by void", "paid 384/384, open 0/1000, void 0/1000")
		p.Does("POST", "invoices/"+open+"/pay")
		p.want(t, "after our try", "active, paused by void", "paid 384/384, paid 1000/1000, void 0/1000")
	})
	t.Run("voided it is active at once", func(t *testing.T) {
		t.Parallel()
		p, open := late(t)
		p.Does("POST", "invoices/"+open+"/void")
		p.want(t, "after the void", "active, paused by void", "paid 384/384, void 0/1000")
	})
}

func TestWhatIsNotedBeginsUnderAPause(t *testing.T) { // LCH-R14, design E8b, tried on 2026-12-30
	t.Parallel()
	for _, before := range []bool{true, false} { // noted before the pause, or while it is on
		p := pausingFrom(t, New(t))
		if !before {
			p.pause()
		}
		k := p.Does("POST", "subscription_schedules", "from_subscription", p.sub)
		p.Does("POST", "subscription_schedules/"+k["id"].(string), phasesTo(k, p.extra)...) // 500 a month
		if before {
			p.pause()
		}
		p.on(time.February, 1, 12, 0)
		p.want(t, "with something smaller noted", "active, paused by void", "paid 384/384, void 0/500")
		p.on(time.March, 1, 12, 0) // its schedule is let go here, and the pause stays
		p.want(t, "a month later", "active, paused by void", "paid 384/384, void 0/500, void 0/500")
	}

	p := pausingFrom(t, New(t))
	p.Does("POST", "subscriptions/"+p.sub, "cancel_at_period_end", "true")
	p.pause()
	p.on(time.February, 1, 12, 0)
	p.want(t, "with an end noted", "canceled, paused by void", "paid 384/384")
	status, said, err := try(t.Context(), p.Stripe, "POST", "/v1/subscriptions/"+p.sub, "", goesOn, "")
	if err != nil || status != 400 || !strings.Contains(said, `"invalid_canceled_subscription_fields"`) {
		t.Errorf("to go on after the end is answered %d %s, %v", status, said, err)
	}
}

// TestSomethingIsPutBackUnderAPause: the pause stays, and nothing is billed for it.
func TestSomethingIsPutBackUnderAPause(t *testing.T) { // LCH-R14, LCH-R15, tried on 2026-12-30
	t.Parallel()
	p := pausingFrom(t, New(t))
	p.pause()
	bills := p.bills()
	got := p.Does("POST", "subscriptions/"+p.sub, "items[0][price]", p.extra, "proration_behavior", "none")
	if got["error"] != nil || got["pause_collection"] == nil || !strings.Contains(fmt.Sprint(got["items"]), p.extra) || p.bills() != bills {
		t.Errorf("it is %v with the bills %q, want the other price, the pause and the bills %q", got, p.bills(), bills)
	}
}

func TestWhatWasNotTriedOfAPauseFailsTheTest(t *testing.T) { // LCH-R14, design E8
	t.Parallel()
	for _, one := range []struct {
		name, says string
		does       func(p *pausing)
	}{
		{"with a date to go on", "was not tried", func(p *pausing) {
			p.Does("POST", "subscriptions/"+p.sub, paysNot, "void", "pause_collection[resumes_at]", "1")
		}},
		{"with something else", "by itself", func(p *pausing) {
			p.Does("POST", "subscriptions/"+p.sub, paysNot, "void", "cancel_at_period_end", "true")
		}},
		{"that keeps the bills as drafts", "that voids the bills", func(p *pausing) { p.Does("POST", "subscriptions/"+p.sub, paysNot, "keep_as_draft") }},
		{"to go on before the turn of a 1st", "before the month turns", func(p *pausing) { p.pause(); p.on(time.February, 1, 9, 0); p.resume() }},
		{"with something on the balance", "on the balance", func(p *pausing) {
			p.pause()
			p.Does("POST", "customers/"+p.customer, "balance", "-300")
			p.on(time.February, 1, 12, 0)
		}},
		{"with something that waits for the bill", "waited for it", func(p *pausing) {
			p.pause()
			p.Does("POST", "invoiceitems", "customer", p.customer, "subscription", p.sub, "amount", "70", "currency", "usd", "description", "made up")
			p.on(time.February, 1, 12, 0)
		}},
		{"while a change waits for the bank", "waits for the bank", func(p *pausing) { p.waitsForTheBank(); p.pause() }},
		{"that the bank asks", "asks for a confirmation", func(p *pausing) { p.pause(); p.waitsForTheBank() }},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			w := &watched{TB: t}
			if one.does(pausingFrom(t, New(w))); !strings.Contains(fmt.Sprint(w.said), one.says) {
				t.Errorf("it says %q, want something of %q", w.said, one.says)
			}
		})
	}
}

// waitsForTheBank buys the extra with a card whose bank asks.
func (p *pausing) waitsForTheBank() {
	p.picks(p.customer, Asks)
	p.Does("POST", "subscriptions/"+p.sub, "items[0][price]", p.extra, "proration_behavior", "always_invoice", "payment_behavior", "pending_if_incomplete")
}
