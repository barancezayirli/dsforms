package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/postbox"
)

// What has to be true on and after a journey by chance (hosted_journey_test.go), read from Stripe
// alone: what is paid for there, what was taken and what was given back.

// bought is a subscription as somebody sees it who works at Stripe.
type bought struct {
	id, customer string
	plan         string
	emails       int
	began, ended time.Time // ended is zero while it goes on
	until        time.Time
	ends         bool // with the month
}

func moment(is any) time.Time {
	if n, ok := is.(float64); ok {
		return time.Unix(int64(n), 0).UTC()
	}
	return time.Time{}
}

// bought are all of an organization that there ever were, the oldest first.
func (j *journey) bought(id string) (all []bought) {
	j.t.Helper()
	rows, _ := j.inStripe("GET", "subscriptions", "status", "all", "limit", "100")["data"].([]any)
	for _, row := range slices.Backward(rows) {
		is := row.(map[string]any)
		if is["metadata"].(map[string]any)["organization"] != id {
			continue
		}
		b := bought{id: is["id"].(string), customer: is["customer"].(string), plan: "Start", began: moment(is["created"]), ended: moment(is["ended_at"]), ends: is["cancel_at"] != nil}
		for _, item := range is["items"].(map[string]any)["data"].([]any) {
			one := item.(map[string]any)
			b.until = moment(one["current_period_end"])
			product := j.inStripe("GET", "products/"+one["price"].(map[string]any)["product"].(string))
			settings := product["metadata"].(map[string]any)
			if settings["formward"] == "plan" {
				b.plan = product["name"].(string)
			}
			n := 0
			_, err := fmt.Sscan(settings["emails"].(string), &n)
			j.must(err)
			b.emails += n
		}
		all = append(all, b)
	}
	return all
}

// payment is money that was taken.
type payment struct {
	of, charge  string // the subscription
	from, until time.Time
	sum, back   int64
}

// payments are all of an organization, the oldest first.
func (j *journey) payments(id string) (all []payment) {
	j.t.Helper()
	asked := map[string]bool{}
	for _, b := range j.bought(id) {
		if asked[b.customer] {
			continue
		}
		asked[b.customer] = true
		rows, _ := j.inStripe("GET", "invoices", "customer", b.customer, "limit", "100")["data"].([]any)
		for _, row := range slices.Backward(rows) {
			is := row.(map[string]any)
			p := payment{of: is["parent"].(map[string]any)["subscription_details"].(map[string]any)["subscription"].(string)}
			for _, line := range is["lines"].(map[string]any)["data"].([]any) {
				of := line.(map[string]any)["period"].(map[string]any)
				p.from, p.until = moment(of["start"]), moment(of["end"])
			}
			for _, by := range j.inStripe("GET", "invoice_payments", "invoice", is["id"].(string))["data"].([]any) {
				with := by.(map[string]any)["payment"].(map[string]any)["payment_intent"].(string)
				for _, one := range j.inStripe("GET", "charges", "payment_intent", with)["data"].([]any) {
					if charge := one.(map[string]any); charge["paid"] == true {
						p.charge, p.sum, p.back = charge["id"].(string), int64(charge["amount"].(float64)), int64(charge["amount_refunded"].(float64))
						all = append(all, p)
					}
				}
			}
		}
	}
	return all
}

// sees notes which plans Stripe has had for each: a page may be behind, and never ahead.
func (j *journey) sees() {
	j.t.Helper()
	for id := range j.owners {
		for _, b := range j.bought(id) {
			j.had[id][b.plan] = true
		}
	}
}

func (j *journey) paidNow(id string) (all []bought) {
	return slices.DeleteFunc(j.bought(id), func(b bought) bool { return !b.ended.IsZero() })
}

var (
	isOnThePlan = regexp.MustCompile(`is on the (\w+) plan( now)?\.`)
	nextPayment = regexp.MustCompile(`Next payment on (\w+ \d+, \d+)\.`)
)

const confirmsYet = "Your payment is being confirmed"

// saysTrue holds a page against Stripe. A page can be behind, by the time in which nobody has
// told us, but nothing on it was never so.
func (j *journey) saysTrue(id string, a answer) {
	j.t.Helper()
	words := mainOf(a).words
	for _, other := range []string{j.acme, j.box2()} {
		if other != id && strings.Contains(words, j.called(other)) {
			j.t.Errorf("PAY-R5 a page of %s names %s: %.400s", j.called(id), j.called(other), words)
		}
	}
	now := j.paidNow(id)
	all := j.bought(id)
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, b := range all {
		j.had[id][b.plan] = true
	}
	for _, said := range isOnThePlan.FindAllStringSubmatch(words, -1) {
		if !j.had[id][said[1]] {
			j.t.Errorf("PAY-R7 %s says %q, and Stripe never had %s pay for that", a.path, said[0], j.called(id))
		}
	}
	if strings.Contains(words, "Nothing was paid") && len(now) > 0 {
		j.t.Errorf("PAY-AC9 %s says that nothing was paid, and %s pays for %s: %.400s", a.path, j.called(id), now[0].plan, words)
	}
	for _, said := range nextPayment.FindAllStringSubmatch(words, -1) {
		if day, err := time.Parse("January 2, 2006", said[1]); err != nil || day.Day() != 1 {
			j.t.Errorf("PAY-D7 %s says %q", a.path, said[0])
		}
	}
}

// isTrue is asked after a quiet day.
func (j *journey) isTrue() {
	j.t.Helper()
	customers := map[string]string{}
	for _, id := range []string{j.acme, j.box2()} {
		name, now := j.called(id), j.paidNow(id)
		if len(now) > 1 {
			j.t.Errorf("PAY-R14 %s pays for %d subscriptions at once: %+v", name, len(now), now)
			continue
		}
		want := onStart
		if len(now) == 1 {
			want = fmt.Sprintf("%s with %d emails", now[0].plan, now[0].emails)
		}
		j.is("PAY-R14 Stripe has "+name+" pay for "+want+", and here it has", j.has(id), want)
		for _, b := range j.bought(id) {
			if of, is := customers[b.customer]; is && of != id {
				j.t.Errorf("PAY-R14 the customer of %s pays for %s too", name, j.called(of))
			}
			customers[b.customer] = id
		}
		j.isPaidOnce(id)

		v := j.owners[id][0].as()
		page, ok := j.shows(id, v, v.root+"/admin/plan")
		if !ok {
			j.t.Errorf("PAY-R14 %s has no page of its plan", name)
			continue
		}
		plan, _, _ := strings.Cut(want, " ")
		mainOf(page).saysAll(j.t, "PAY-R14 a day later", "is on the "+plan+" plan")
		mainOf(page).saysNone(j.t, "PAY-AC8 a day later", confirmsYet)
		if len(now) == 1 {
			if !now[0].ends {
				mainOf(page).saysAll(j.t, "PAY-D7 a day later", "Next payment on "+now[0].until.Format("January 2, 2006"))
			}
			continue
		}
		// Whoever pays for nothing can buy, whatever became of an earlier try.
		if short := "small"; j.wire != nil {
			opened := j.opensPay(v, short)
			if opened.buttonOf(goOn) == nil {
				j.t.Errorf("PAY-R14 %s pays for nothing, and can't buy: %s says %.400s", name, opened.path, mainOf(opened).words)
				continue
			}
			path, form := j.ticks(v, opened, goOn)
			p := j.ofStripe("PAY-R14 a day later, buying for "+name, v.post(path, form))
			j.pays(p)
			j.comesTo(id, j.owners[id][0], p.Back)
			j.is("PAY-AC7 bought a day later "+name+" has", j.has(id), onSmall)
		}
	}
	waiting, err := j.main.NewsToLookAt(pay.ACustomer)
	j.must(err)
	if len(waiting) > 0 {
		j.t.Errorf("design E3 a day later %d news still wait: %+v", len(waiting), waiting)
	}
	j.emailsAreTrue()
}

// isPaidOnce fails where money is kept for days that were paid for twice, or where more was given
// back than those days cost. Of two subscriptions at once the earlier one stands.
func (j *journey) isPaidOnce(id string) {
	j.t.Helper()
	all := j.bought(id)
	for _, p := range j.payments(id) {
		at := slices.IndexFunc(all, func(b bought) bool { return b.id == p.of })
		mine, twice := all[at], int64(0)
		var beside time.Time // since when an earlier one is paid too
		for _, other := range all[:at] {
			if stood := other.ended.IsZero() || !mine.ended.IsZero() && other.ended.After(mine.ended); stood && beside.IsZero() {
				beside = other.began
			}
		}
		if from := laterOf(beside, p.from); !beside.IsZero() && from.Before(p.until) {
			days, share := p.until.Unix()-p.from.Unix(), p.until.Unix()-from.Unix()
			twice = (p.sum*share + days - 1) / days
		}
		hand := j.byHand[p.charge]
		least, most := max(twice, hand), min(twice+hand, p.sum)
		if j.ended[p.of] { // whoever ended it before we saw it has nothing given back by us
			least = hand
		}
		if p.back < least-1 || p.back > most+1 {
			j.t.Errorf("PAY-R14, PAY-AC15 of the %d that %s paid for %s to %s in %s, %d were given back, want %d: %d are for days that were paid for twice, and %d were given back by hand. Of it there were %+v",
				p.sum, j.called(id), p.from.Format("Jan 2 15:04"), p.until.Format("Jan 2"), p.of, p.back, least, twice, hand, all)
		}
	}
}

func laterOf(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// emailsAreTrue knows each email that a journey can bring, and what has to be so for it.
func (j *journey) emailsAreTrue() {
	j.t.Helper()
	seconds := map[string]int{} // of each organization, those that were ended beside another
	for id := range j.owners {
		all := j.bought(id)
		for n, b := range all {
			if !b.ended.IsZero() && slices.ContainsFunc(all[:n], func(other bought) bool {
				return other.ended.IsZero() || other.ended.After(b.ended) || other.ended.Equal(b.ended)
			}) {
				seconds[id]++
			}
		}
	}
	told := map[string]int{}
	for _, m := range j.box.Got() {
		mail, err := postbox.Read(m.Raw)
		j.must(err)
		of := ""
		for id := range j.owners {
			if strings.Contains(mail.Text, id) {
				of = id
			}
		}
		switch {
		case strings.HasPrefix(mail.Subject, "News zz-"): // it was on its way before the journey began
		case mail.Subject == "A second subscription was ended" && of != "":
			told[of]++
		default:
			j.t.Errorf("PAY-R14 on a journey nobody has a reason for the email %q to %q:\n%s", mail.Subject, m.To, mail.Text)
		}
	}
	for id := range j.owners {
		if told[id] > seconds[id] {
			j.t.Errorf("design E6 whoever runs the service was told %d times that a second subscription of %s was ended, and there were %d", told[id], j.called(id), seconds[id])
		}
	}
}
