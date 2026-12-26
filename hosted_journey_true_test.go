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
	status       string // Stripe's word
	plan         string
	emails       int
	began, ended time.Time // ended is zero while it goes on
	until        time.Time
	ends         bool // with the month
	mail         bool // the extra is paid
	noted        bool // something else is to begin with the next month, and nextMail that email is in it
	nextMail     bool
	nextPlan     string
	scheduled    bool // a schedule is on it, also one of which nothing is left to begin
}

// mailStops says that email is paid and ends with the month, with the rest or by itself.
func (b bought) mailStops() bool { return b.mail && (b.ends || b.noted && !b.nextMail) }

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
		b := bought{id: is["id"].(string), customer: is["customer"].(string), status: is["status"].(string), plan: "Start", began: moment(is["created"]), ended: moment(is["ended_at"]), ends: is["cancel_at"] != nil}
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
			b.mail = b.mail || product["id"] == j.product["mail"]
		}
		if k, _ := is["schedule"].(string); k != "" && b.ended.IsZero() {
			b.scheduled, b.nextPlan = true, "Start"
			for _, one := range j.inStripe("GET", "subscription_schedules/"+k)["phases"].([]any) {
				phase := one.(map[string]any)
				if moment(phase["start_date"]).Before(b.until) {
					continue
				}
				b.noted = true
				for _, row := range phase["items"].([]any) {
					price := j.inStripe("GET", "prices/"+fmt.Sprint(row.(map[string]any)["price"]))
					b.nextMail = b.nextMail || price["product"] == j.product["mail"]
					for short, name := range map[string]string{"small": "Small", "big": "Big"} {
						if price["product"] == j.product[short] {
							b.nextPlan = name
						}
					}
				}
			}
		}
		all = append(all, b)
	}
	return all
}

// payment is money that was taken.
type payment struct {
	of, charge  string // the subscription
	from, until time.Time
	at          time.Time // when it was taken
	sum, back   int64
	change      bool   // in the middle of a month
	bank        string // what became of its dispute, "" where there never was one
}

// taken says that the bank has the money of a dispute: it is still to decide, or has.
func (p payment) taken() bool {
	return p.bank != "" && p.bank != "won" && !strings.HasPrefix(p.bank, "warning_")
}

// payments are all of an organization, the oldest first.
func (j *journey) payments(id string) (all []payment) {
	j.t.Helper()
	asked, bank := map[string]bool{}, map[string]string{}
	for _, row := range j.inStripe("GET", "disputes", "limit", "100")["data"].([]any) {
		is := row.(map[string]any)
		bank[is["charge"].(string)] = is["status"].(string)
	}
	for _, b := range j.bought(id) {
		if asked[b.customer] {
			continue
		}
		asked[b.customer] = true
		rows, _ := j.inStripe("GET", "invoices", "customer", b.customer, "limit", "100")["data"].([]any)
		for _, row := range slices.Backward(rows) {
			is := row.(map[string]any)
			p := payment{of: is["parent"].(map[string]any)["subscription_details"].(map[string]any)["subscription"].(string), change: is["billing_reason"] == "subscription_update"}
			for _, line := range is["lines"].(map[string]any)["data"].([]any) {
				of := line.(map[string]any)["period"].(map[string]any)
				p.from, p.until = moment(of["start"]), moment(of["end"])
			}
			for _, by := range j.inStripe("GET", "invoice_payments", "invoice", is["id"].(string))["data"].([]any) {
				with := by.(map[string]any)["payment"].(map[string]any)["payment_intent"].(string)
				for _, one := range j.inStripe("GET", "charges", "payment_intent", with)["data"].([]any) {
					if charge := one.(map[string]any); charge["paid"] == true {
						p.charge, p.sum, p.back = charge["id"].(string), int64(charge["amount"].(float64)), int64(charge["amount_refunded"].(float64))
						p.at, p.bank = moment(charge["created"]), bank[p.charge]
						all = append(all, p)
					}
				}
			}
		}
	}
	return all
}

// month is an invoice of a whole month that Stripe has tried to take.
type month struct {
	of, state string    // the subscription, and Stripe's word
	since     time.Time // when it was first tried
}

func (j *journey) months(b bought) (all []month) {
	j.t.Helper()
	for _, is := range j.theInvoices(b.customer) {
		of := is["parent"].(map[string]any)["subscription_details"].(map[string]any)["subscription"].(string)
		if since := moment(is["status_transitions"].(map[string]any)["finalized_at"]); of == b.id && is["billing_reason"] == "subscription_cycle" && !since.IsZero() {
			all = append(all, month{of: of, state: is["status"].(string), since: since})
		}
	}
	return all
}

// missing are the moments since which a payment of a subscription is missing: an open month, or one
// that the bank has back until it decides. Two weeks after the first of them the plan ends.
func (j *journey) missing(id string, b bought) (since []time.Time) {
	j.t.Helper()
	for _, one := range j.months(b) {
		if one.state == "open" {
			since = append(since, one.since)
		}
	}
	for _, p := range j.payments(id) {
		if p.of == b.id && p.taken() && p.bank != "lost" && p.back < p.sum {
			since = append(since, p.at)
		}
	}
	slices.SortFunc(since, time.Time.Compare)
	return since
}

// isOver is since when a subscription is to be over for want of its money: a month of which all went
// back, one that was lost to the bank, or one that was never paid. It is zero where there is none.
func (j *journey) isOver(id string, b bought) (since time.Time) {
	j.t.Helper()
	first := func(at time.Time) {
		if since.IsZero() || at.Before(since) {
			since = at
		}
	}
	for _, one := range j.months(b) {
		if one.state == "void" || one.state == "uncollectible" {
			first(one.since)
		}
	}
	for _, p := range j.payments(id) {
		// All of a month that is over ends nothing any more (PAY-AC29).
		back := j.byHand[p.charge] >= p.sum && p.sum > 0 && j.backAt[p.charge].Before(p.until.Truncate(24*time.Hour))
		if p.of == b.id && !p.change && (p.bank == "lost" || back) {
			first(p.at)
		}
		// Two weeks of a dispute that nobody has decided end the plan, whatever that payment was for.
		// One that is won after that brings nothing back (design, E32).
		decided, is := j.decided[p.charge]
		open := p.taken() && p.bank != "lost" || is && decided.After(b.ended)
		if p.of == b.id && open && !b.ended.Before(p.at.Add(14*24*time.Hour)) {
			first(p.at)
		}
	}
	return since
}

// sees notes which plans Stripe has had for each: a page may be behind, and never ahead.
func (j *journey) sees() {
	j.t.Helper()
	for id := range j.owners {
		if !j.isThere(id) {
			delete(j.owners, id)
			j.gone[id] = j.now()
			continue
		}
		for _, b := range j.bought(id) {
			j.had[id][b.plan] = true
		}
	}
}

func (j *journey) isThere(id string) bool {
	_, err := j.main.Organization(id)
	return err == nil
}

func (j *journey) paidNow(id string) (all []bought) {
	return slices.DeleteFunc(j.bought(id), func(b bought) bool { return !b.ended.IsZero() })
}

// hasNow is paidNow without one that ended with the month: for the service that is over as the 1st
// begins, and Stripe ends it ten hours later.
func (j *journey) hasNow(id string) []bought {
	return slices.DeleteFunc(j.paidNow(id), func(b bought) bool { return b.ends && !j.now().Before(b.until.Truncate(24*time.Hour)) })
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
	now, all := j.paidNow(id), j.bought(id)
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, b := range all {
		j.had[id][b.plan] = true
		if b.noted && !j.now().Before(b.until.Truncate(24*time.Hour)) { // Stripe turns the month ten hours after us
			j.had[id][b.nextPlan] = true
		}
	}
	for _, said := range isOnThePlan.FindAllStringSubmatch(words, -1) {
		if !j.had[id][said[1]] {
			j.t.Errorf("PAY-R7 %s says %q, and Stripe never had %s pay for that", a.path, said[0], j.called(id))
		}
	}
	now = slices.DeleteFunc(now, func(b bought) bool { return j.madeThere[b.id] })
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
		if _, is := j.gone[id]; is {
			j.isGoneThere(id)
			continue
		}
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
		j.theRightOneStands(id)
		j.asTheyWished(id)
		if len(now) == 1 && now[0].plan != "Start" { // which has no room for any, with email or without
			for one, where := range j.messages(id) {
				if where != "in" {
					j.t.Errorf("PAY-R7, PAY-AC14 a day later %s has paid for %s, and message %s %s", name, now[0].plan, one, where)
				}
			}
		}

		v := j.owners[id][0].as()
		page, ok := j.shows(id, v, v.root+"/admin/plan")
		if !ok {
			j.t.Errorf("PAY-R14 %s has no page of its plan", name)
			continue
		}
		j.paymentIsTrue(id, v, now)
		j.whatIsMissingIsSaid(id, v, now)
		late := len(now) == 1 && (now[0].status != "active" || len(j.missing(id, now[0])) > 0)
		if row, there := j.ofEmail(page); there && late { // nothing is sold to whoever owes a month
			if row.linkOrNone("Add") != "" {
				j.t.Errorf("PAY-R12 a payment of %s is missing, and email is offered: %.200q\n%s", name, row.reads(), j.listed(id))
			}
		} else if there {
			has := len(now) == 1 && now[0].mail && now[0].status == "active"
			stops := has && now[0].mailStops()
			if (row.buttonOf(stopsIt) != nil) != (has && !stops) || (row.buttonOf(keepsIt) != nil) != stops {
				j.t.Errorf("PAY-AC16 a day later the row of email of %s is %.200q; it is paid: %v, and stops: %v\n%s", name, row.reads(), has, stops, j.listed(id))
			}
		}
		plan, _, _ := strings.Cut(want, " ")
		mainOf(page).saysAll(j.t, "PAY-R14 a day later", "is on the "+plan+" plan")
		mainOf(page).saysNone(j.t, "PAY-AC8 a day later", confirmsYet)
		if len(now) == 1 {
			if !now[0].ends && !late { // whatIsMissingIsSaid has the others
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

// asTheyWished fails where a page said after a press that the plan or email ends, or that it goes on,
// and Stripe has the other. What is over by now was kept too late, or was to end.
func (j *journey) asTheyWished(id string) {
	j.t.Helper()
	is, there := j.wished[id]
	if !there {
		return
	}
	all := j.bought(id)
	for _, b := range all {
		if b.id != is.of && (b.ended.IsZero() || b.ended.After(is.at)) {
			return // which of the two stands is another matter
		}
	}
	for _, b := range all {
		if b.id != is.of {
			continue
		}
		what, there, ends := "a plan", b.ended.IsZero(), b.ends
		if is.about == theEmail {
			what, there, ends = "email", there && b.mail, b.mailStops()
		}
		j.done["came to: "+what+" that was "+map[bool]string{true: map[int]string{thePlan: "cancelled", theEmail: "stopped"}[is.about], false: "kept"}[is.ends]+" here"]++
		if there && ends != is.ends {
			j.t.Errorf("PAY-AC25, PAY-AC16, PAY-R16 on %s the page of %s said that %s ends: %v; at Stripe it ends: %v\n%s", is.at.Format("January 2 15:04"), j.called(id), what, is.ends, ends, j.listed(id))
		}
	}
}

// paymentIsTrue holds the page of payment and invoices against Stripe, a quiet day later.
func (j *journey) paymentIsTrue(id string, v *visitor, now []bought) {
	j.t.Helper()
	page, ok := j.shows(id, v, v.root+"/admin"+billingAt)
	if !ok {
		j.t.Errorf("PAY-AC23 %s has no page of payment", j.called(id))
		return
	}
	cancel, keep := len(now) == 1 && !now[0].ends, len(now) == 1 && now[0].ends
	if (page.buttonOf(cancelPlan) != nil) != cancel || (page.buttonOf(keepPlan) != nil) != keep {
		j.t.Errorf("PAY-AC25 a day later the page of %s has the buttons %q; to cancel is right: %v, to keep: %v", j.called(id), buttonsOf(page), cancel, keep)
	}
	if len(now) != 1 {
		return
	}
	j.is("PAY-R11 the receipts of "+j.called(id)+" go", page.said(j.t, "Receipts to"), fmt.Sprint(j.inStripe("GET", "customers/"+now[0].customer)["email"]))
	there := slices.DeleteFunc(j.theInvoices(now[0].customer), func(one map[string]any) bool { return one["status"] == "draft" })
	rows := mainOf(page).invoiceRows()
	if len(rows) != len(there) {
		j.t.Errorf("PAY-AC23 the page of %s has the invoices %q, and Stripe has %d", j.called(id), saidOf(rows), len(there))
		return
	}
	for n, one := range there {
		want := moment(one["created"]).Format("January 2, 2006") + " " + dollars(int64(one["amount_due"].(float64))) + " "
		if says := rows[n].says; !strings.HasPrefix(says, want) || strings.HasSuffix(says, " not paid") != (one["status"] == "open") {
			j.t.Errorf("PAY-AC23 %s has the invoice %q, and Stripe has %q, %v", j.called(id), says, want, one["status"])
		}
		if to := v.get(rows[n].file).to; to != one["invoice_pdf"] {
			j.t.Errorf("PAY-AC23 the file of %q of %s is at %q, want %v", rows[n].says, j.called(id), to, one["invoice_pdf"])
		}
	}
}

// toldOf says that whoever runs the service was told that a subscription paid for nobody.
func (j *journey) toldOf(subscription string) bool {
	j.t.Helper()
	return slices.ContainsFunc(j.box.Got(), func(m postbox.Mail) bool {
		mail := m.Open(j.t)
		return mail.Subject == "A payment for nobody" && strings.Contains(mail.Text, subscription)
	})
}

// isGoneThere fails where something of an organization that was deleted goes on at Stripe, is owed, or
// was paid since and is kept, and nobody was told of it (design, E23).
func (j *journey) isGoneThere(id string) {
	j.t.Helper()
	j.done["came to: an organization that is deleted"]++
	for _, b := range j.bought(id) {
		if b.ended.IsZero() {
			j.t.Errorf("PAY-AC37 %s is deleted since %v, and %s goes on at Stripe:\n%s", j.called(id), j.gone[id].UTC(), b.id, j.listed(id))
		}
		for _, one := range j.months(b) {
			if one.state == "open" {
				j.t.Errorf("PAY-AC37 %s is deleted since %v, and a month since %v is owed", j.called(id), j.gone[id].UTC(), one.since)
			}
		}
	}
	for _, p := range j.payments(id) {
		if p.at.After(j.gone[id]) && p.back < p.sum && !j.toldOf(p.of) {
			j.t.Errorf("PAY-AC37 %s is deleted since %v, and of the %d that were taken on %v %d went back:\n%s", j.called(id), j.gone[id].UTC(), p.sum, p.at, p.back, j.listed(id))
		}
	}
}

// whatIsMissingIsSaid: an owner reads on every page of a payment that is missing, and until when all
// goes on, for two weeks and no longer. Where none is, nothing says so.
func (j *journey) whatIsMissingIsSaid(id string, v *visitor, now []bought) {
	j.t.Helper()
	page, ok := j.shows(id, v, v.root+"/admin/forms")
	if !ok {
		j.t.Errorf("PAY-R12 %s has no page of its forms", j.called(id))
		return
	}
	var says []string
	for _, one := range strings.Split(notices(page), " | ") {
		if strings.Contains(one, "he payment of ") {
			says = append(says, one)
		}
	}
	var since []time.Time
	if len(now) == 1 {
		since = j.missing(id, now[0])
	}
	if len(since) == 0 {
		if len(says) > 0 {
			j.t.Errorf("PAY-AC28 a day later no payment of %s is missing, and it reads %q:\n%s", j.called(id), says, j.listed(id))
		}
		return
	}
	j.done["came to: a payment that is missing, and is said"]++
	ends := since[0].Add(14 * 24 * time.Hour)
	if j.now().After(ends.Add(time.Hour)) {
		j.t.Errorf("PAY-AC27 a payment of %s is missing since %v, and its plan goes on:\n%s", j.called(id), since[0], j.listed(id))
	}
	if len(says) != 1 || !strings.Contains(says[0], since[0].Format("January 2")) || !strings.Contains(says[0], ends.Format("January 2")) {
		j.t.Errorf("PAY-AC26 a payment of %s is missing since %v, and its owner reads %q:\n%s", j.called(id), since[0], says, j.listed(id))
	}
}

// goesOnAtStripe says whether a subscription hasn't ended.
func (j *journey) goesOnAtStripe(id string) bool {
	is := j.stripe.Does("GET", "subscriptions/"+id)
	return is["error"] == nil && is["ended_at"] == nil
}

// span is a time that somebody has paid for.
type span struct{ from, until int64 }

// inCommon is how many seconds of one are in any of the others.
func inCommon(one span, others []span) (seconds int64) {
	edges := []int64{one.from, one.until}
	for _, o := range others {
		edges = append(edges, min(max(o.from, one.from), one.until), min(max(o.until, one.from), one.until))
	}
	slices.Sort(edges)
	for n := range edges[1:] {
		from, until := edges[n], edges[n+1]
		if slices.ContainsFunc(others, func(o span) bool { return o.from <= from && o.until >= until }) {
			seconds += until - from
		}
	}
	return seconds
}

// isPaidOnce fails where money is kept for days that were paid for twice, or where more was given
// back than those days cost. Of a payment of one that the service ended there go back the days that
// another one paid for and keeps, and those after the end (design E6). A sum that somebody gave
// back by hand may have come before or after that, so it is in between.
func (j *journey) isPaidOnce(id string) {
	j.t.Helper()
	all, paid := j.bought(id), j.payments(id)
	for _, p := range paid {
		mine := all[slices.IndexFunc(all, func(b bought) bool { return b.id == p.of })]
		var keeps, had []span // of the others, as it is now, and before anything came back
		for _, o := range paid {
			if o.of != p.of && o.sum > 0 {
				from, until := o.from.Unix(), o.until.Unix()
				had = append(had, span{from, until})
				// One that its customer ended, and that somebody made at Stripe for a customer of its
				// own, is known here no more: the service has one customer for each organization.
				by := all[slices.IndexFunc(all, func(b bought) bool { return b.id == o.of })]
				if o.taken() {
					continue
				}
				if by.customer == mine.customer || by.ended.IsZero() || j.ours[by.id] {
					keeps = append(keeps, span{from, from + (until-from)*(o.sum-o.back)/o.sum})
				}
			}
		}
		if !mine.ended.IsZero() {
			after := span{mine.ended.Unix(), p.until.Unix()}
			keeps, had = append(keeps, after), append(had, after)
		}
		one, hand := span{p.from.Unix(), p.until.Unix()}, j.byHand[p.charge]
		part := func(others []span) int64 {
			return (p.sum*inCommon(one, others) + one.until - one.from - 1) / (one.until - one.from)
		}
		least, most := max(part(keeps), hand), min(part(had)+hand, p.sum)
		if over := j.isOver(id, mine); !over.IsZero() && j.ours[p.of] { // it ended for want of its money
			least = hand
			if p.at.After(over) { // and nobody has both lost the plan and paid
				least, most = p.sum, p.sum
			}
		}
		if p.taken() { // what the bank has can't be given back
			least, most = 0, p.sum
		}
		if !j.ours[p.of] { // whoever ended it before the service saw it needn't have anything back
			least = hand
		}
		if mine.ended.IsZero() { // it stands, so nothing of it is too much
			most = hand
		}
		// What a journey came to, so that it is seen when none comes there any more.
		switch {
		case !j.ours[p.of]:
		case part(had) >= p.sum:
			j.done["came to: all of a payment goes back"]++
		case part(had) > 0:
			j.done["came to: a part of a payment goes back"]++
		}
		if p.back < least-1 || p.back > most+1 {
			j.t.Errorf("PAY-AC32, PAY-R14 of the %d that %s paid for %s to %s in %s, %d were given back, want %d to %d, of which %d by hand. It had:\n%s",
				p.sum, j.called(id), p.from.Format("Jan 2 15:04"), p.until.Format("Jan 2"), p.of, p.back, least, most, hand, j.listed(id))
		}
	}
}

// listed is all that an organization had at Stripe, for whoever reads a failure.
func (j *journey) listed(id string) string {
	var out []string
	for _, b := range j.bought(id) {
		ended := "goes on"
		if !b.ended.IsZero() {
			ended = fmt.Sprintf("ended %s, by the service %v", b.ended.Format("Jan 2 15:04"), j.ours[b.id])
		}
		out = append(out, fmt.Sprintf("  %s of %s: %s since %s, %s, noted to end %v, %s", b.id, b.customer, b.plan, b.began.Format("Jan 2 15:04"), b.status, b.ends, ended))
		for _, p := range j.payments(id) {
			if p.of == b.id {
				out = append(out, fmt.Sprintf("    %d for %s to %s, %d back", p.sum, p.from.Format("Jan 2 15:04"), p.until.Format("Jan 2 15:04"), p.back))
			}
		}
	}
	return strings.Join(out, "\n")
}

// theRightOneStands fails where the service ended one that was paid, beside one whose month
// nobody has paid for since then.
func (j *journey) theRightOneStands(id string) {
	j.t.Helper()
	now, paid := j.paidNow(id), j.payments(id)
	if len(now) == 1 && now[0].status == "past_due" {
		j.done["came to: a month that isn't paid"]++
	}
	if len(now) != 1 || now[0].status != "past_due" {
		return
	}
	since := j.missing(id, now[0])
	for _, b := range j.bought(id) {
		if !j.ours[b.id] || len(since) == 0 || since[0].After(b.ended) { // nothing was missing yet as it was ended
			continue
		}
		has := func(one bought) bool {
			return slices.ContainsFunc(paid, func(p payment) bool { return p.of == one.id && !p.from.After(b.ended) && p.until.After(b.ended) })
		}
		if has(b) && !has(now[0]) && now[0].began.Before(b.ended) {
			j.t.Errorf("PAY-R14, PAY-AC32 of %s the one that was paid was ended, and one stands that wasn't:\n%s", j.called(id), j.listed(id))
		}
	}
}

// ofALateWish are the emails about what was chosen for the 1st, or kept, while Stripe couldn't be reached,
// up to the turn of the month: to whoever runs the service, and to each owner.
var ofALateWish = []string{"A change was noted a month late", "Your plan changes a month later", "A plan was not kept in time", "Your plan could not be kept", "An extra was not kept in time", "Email could not be kept"}

// ofAPayment are the emails to an owner about a payment that is missing.
var ofAPayment = []string{"Your payment did not go through", "Your payment is disputed", "Confirm your payment"}

var untilWhen = regexp.MustCompile(`On \w+ \d+ `)

// endsOf are the days on which a plan of an organization would have ended for want of a payment.
func (j *journey) endsOf(id string) (all []string) {
	j.t.Helper()
	ends := func(since time.Time) { all = append(all, since.Add(14*24*time.Hour).Format("On January 2 ")) }
	for _, b := range j.bought(id) {
		for _, one := range j.months(b) {
			ends(one.since)
		}
	}
	for _, p := range j.payments(id) {
		if p.bank != "" {
			ends(p.at)
		}
	}
	return all
}

// wasForNobody says that an email names a subscription that went on after its organization was deleted,
// and that the service hadn't heard of then: one that it knew it has ended with the deletion.
func (j *journey) wasForNobody(text string) bool {
	j.t.Helper()
	for id, since := range j.gone {
		if slices.ContainsFunc(j.bought(id), func(b bought) bool {
			return strings.Contains(text, b.id) && !j.knew[b.id] && (b.ended.IsZero() || !b.ended.Before(since))
		}) {
			return true
		}
	}
	return false
}

// emailsAreTrue knows each email that a journey can bring, and what has to be so for it.
func (j *journey) emailsAreTrue() {
	j.t.Helper()
	// Of each organization, those that the service ended, or somebody else in the same moment:
	// then what comes back is the service's.
	seconds := map[string]int{}
	for id := range j.names {
		paid := j.payments(id)
		for _, b := range j.bought(id) {
			if j.ours[b.id] || slices.ContainsFunc(paid, func(p payment) bool { return p.of == b.id && p.back > j.byHand[p.charge] }) {
				seconds[id]++
			}
		}
	}
	told, same := map[string]int{}, map[string]int{}
	for _, m := range j.box.Got() {
		mail, err := postbox.Read(m.Raw)
		j.must(err)
		of := ""
		for id, name := range j.names {
			if strings.Contains(mail.Text, id) || strings.Contains(mail.Text, name) {
				of = id
			}
		}
		same[fmt.Sprint(m.To, mail.Subject, mail.Text)]++
		switch {
		case strings.HasPrefix(mail.Subject, "News zz-"): // it was on its way before the journey began
		case mail.Subject == "A second subscription was ended" && of != "":
			told[of]++
		case slices.Contains(ofALateWish, mail.Subject) && j.pressed[of]:
			j.done["came to: a wish that Stripe heard of too late"]++
			if same[fmt.Sprint(m.To, mail.Subject, mail.Text)] > 1 {
				j.t.Errorf("PAY-R16 %q went to %q twice:\n%s", mail.Subject, m.To, mail.Text)
			}
		case slices.Contains(ofAPayment, mail.Subject) && of != "":
			j.done["came to: an email about a payment"]++
			until := untilWhen.FindString(mail.Text)
			if !slices.Contains(j.endsOf(of), until) {
				j.t.Errorf("PAY-AC26 of %s no payment was missing until that day, and %q went to %q:\n%s\n%s", j.called(of), mail.Subject, m.To, mail.Text, j.listed(of))
			}
			if one := fmt.Sprint(m.To, of, until); same[one] > 0 {
				j.t.Errorf("PAY-AC26 %q of one payment of %s went to %q for the second time:\n%s", mail.Subject, j.called(of), m.To, mail.Text)
			}
			same[fmt.Sprint(m.To, of, until)]++
		case mail.Subject == "A payment for nobody" && j.wasForNobody(mail.Text):
			j.done["came to: a payment for nobody"]++
			if same[fmt.Sprint(m.To, mail.Subject, mail.Text)] > 1 {
				j.t.Errorf("PAY-AC37 %q went to %q twice:\n%s", mail.Subject, m.To, mail.Text)
			}
		case mail.Subject == "3 messages are waiting for you" && j.waited > 0:
		case mail.Subject == "Stripe hasn't said how some organizations stand" && j.most >= 7: // after a week
		case mail.Subject == "Stripe's list couldn't be read for a week" && j.most >= 7:
		default:
			j.t.Errorf("PAY-R14 on a journey nobody has a reason for the email %q to %q:\n%s", mail.Subject, m.To, mail.Text)
		}
	}
	for id := range j.names {
		if told[id] > seconds[id] {
			j.t.Errorf("design E6 whoever runs the service was told %d times that a second subscription of %s was ended, and there were %d:\n%s", told[id], j.called(id), seconds[id], j.listed(id))
		}
	}
}
