package stripetest

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"
)

// The subscription.

func listSubscriptions(r request) (any, *refusal) {
	return r.ofCustomer("subscriptions", r.s.all("subscription", func(o obj) bool {
		status := r.get("status")
		return r.matches(o, "customer") && (status == "all" || status == "" && o["status"] != "canceled" || o["status"] == status)
	}))
}

// change is what a request makes of the items, and what it costs today.
func (r request) change(sub obj, under string) (rows, lines []obj, no *refusal) {
	s, named := r.s, func(name string) string {
		if under == "" {
			return name
		}
		return under + "[" + name + "]"
	}
	end, at := time.Unix(whole(sub["_until"]), 0).UTC(), s.now
	if r.form.Has(named("proration_date")) {
		at = time.Unix(r.number(named("proration_date")), 0).UTC()
		if at.Unix() < whole(sub["_from"]) || at.After(end) {
			return nil, nil, bad("Invalid proration_date: it is outside of the current period.")
		}
	}
	costs := func(price obj) int64 {
		return share(whole(price["unit_amount"]), at, end, end.Sub(end.AddDate(0, -1, 0)))
	}
	rows = slices.Clone(items(sub))
	// With "none" nothing is asked or credited, and Stripe goes on counting what was paid for the
	// row before as paid for it: the way back up costs nothing then (tried on 2026-12-25).
	quiet := r.get(named("proration_behavior")) == "none"
	for nth, row := range r.rows(named("items")) {
		if row["deleted"] == "true" {
			n := slices.IndexFunc(rows, func(o obj) bool { return o["id"] == row["id"] })
			if n < 0 {
				return nil, nil, missing("subscription_item", row["id"])
			}
			gone := rows[n]
			rows = slices.Delete(slices.Clone(rows), n, n+1)
			if was, _ := gone["price"].(obj); !quiet {
				line := s.line(sub, gone, was, -unused(gone, at, end), true, at, end)
				credits(line, gone, at, end) // as with a price that is replaced: of an item that goes the days were not looked at
				line["description"] = "Unused time on " + s.called(was) + " after " + at.Format("02 Jan 2006")
				lines = append(lines, line)
			}
			continue
		}
		price, no := s.one("price", row["price"], "price")
		if no != nil {
			no.status = 400
			return nil, nil, no
		}
		more := func(old obj, cents int64, says string, of obj) {
			line := s.line(sub, old, of, cents, true, at, end)
			line["description"] = says + " time on " + s.called(of) + " after " + at.Format("02 Jan 2006")
			lines = append(lines, line)
		}
		// It takes none that is not sold any more, but for the one that is there already. A
		// schedule does take it.
		is := func(o obj) bool { return o["id"] == row["id"] && o["price"].(obj)["id"] == price["id"] }
		if of := s.objects[text(price["product"])]; !slices.ContainsFunc(rows, is) && (price["active"] == false || of["active"] == false) {
			no := bad("The price specified is inactive. This field only accepts active prices.")
			if price["active"] == false { // of a product that is off sale it names no field
				no.param = fmt.Sprintf("%s[%d][price]", named("items"), nth)
			}
			return nil, nil, no
		}
		if under == "" && !slices.ContainsFunc(rows, is) { // a preview takes it, and has a sum
			if no := s.managed(price, fmt.Sprintf("Invalid subscription_items[%d]: ", nth)); no != nil {
				return nil, nil, no
			}
		}
		if row["id"] == "" {
			// A second one with the same price is refused, with neither code nor param, and whatever has it already is
			// left as it is (tried on 2026-12-28). Whether a preview says so was not tried.
			if n := slices.IndexFunc(rows, func(o obj) bool { return o["price"].(obj)["id"] == price["id"] }); n >= 0 && under == "" {
				return nil, nil, bad("A new item with Price `%s` can't be added to this Subscription because an existing Subscription Item `%s` is already using that Price.", price["id"], rows[n]["id"])
			}
			// From before the plan changed in that month it writes the lines of the whole month anew, and not one for the
			// new item alone (tried on 2026-12-28). Nothing here does.
			if !quiet && slices.ContainsFunc(rows, func(o obj) bool { return at.Unix() < whole(o["_changed"]) }) {
				s.t.Errorf("stripetest: to add an item from before another one changed in that month writes all of it anew, which this one doesn't")
			}
			added := s.item(sub, row["price"])
			rows = append(rows, added)
			if quiet {
				continue
			}
			more(added, costs(price), "Remaining", price)
			added["_paid"] = lines[len(lines)-1]
			continue
		}
		n := slices.IndexFunc(rows, func(o obj) bool { return o["id"] == row["id"] })
		if n < 0 {
			return nil, nil, missing("subscription_item", row["id"])
		}
		was, _ := rows[n]["price"].(obj)
		if was["id"] == price["id"] {
			continue
		}
		next := obj{}
		for k, v := range rows[n] {
			next[k] = v
		}
		next["price"] = price
		rows[n] = next
		if quiet {
			continue
		}
		// From a day before what was there last: also what is left of the ones before that, from that day on. There is a
		// line for each of them first, for the time until the next one was there. An invoice has it also over 0 cents, and
		// of those that wait there was none (tried on 2026-12-28).
		billed := r.get(named("proration_behavior")) == "always_invoice"
		var before []obj
		for _, one := range former(rows[n]) {
			from := time.Unix(whole(one["from"]), 0)
			if cents := unused(one, at, end) - unused(one, from, end); at.Before(from) && (cents != 0 || billed) {
				more(next, -cents, "Unused", one["price"].(obj))
				credits(lines[len(lines)-1], one, at, from)
			}
			before = append(before, obj{"_paid": one["_paid"], "price": one["price"], "from": min(whole(one["from"]), at.Unix())})
		}
		if next["_paid"] != nil {
			before = append(before, obj{"_paid": next["_paid"], "price": was, "from": at.Unix()})
		}
		next["_former"], next["_changed"] = before, max(whole(next["_changed"]), at.Unix())
		more(next, -unused(next, at, end), "Unused", was)
		credits(lines[len(lines)-1], next, at, end)
		more(next, costs(price), "Remaining", price)
		next["_paid"] = lines[len(lines)-1]
	}
	return rows, lines, nil
}

// former are the prices that a row had before in this month, each with what was paid for it, and from when on that was
// credited (tried on 2026-12-28).
func former(row obj) []obj {
	all, _ := row["_former"].([]obj)
	return all
}

// credits has a line of unused time begin no sooner than what was paid for the row did. Then it names the invoice that it was
// paid with, as each line does that waits (tried on 2026-12-28). On any other invoice there is no such name (recorded).
func credits(line, row obj, at, until time.Time) {
	paid, _ := row["_paid"].(obj)
	over, _ := paid["period"].(obj)
	line["period"] = obj{"start": max(at.Unix(), whole(over["start"])), "end": until.Unix()}
	if paid["_invoice"] == nil {
		return
	}
	line["_credits"] = obj{"credited_items": obj{"invoice": paid["_invoice"]}}
	if at.Unix() < whole(over["start"]) {
		line["parent"].(obj)["subscription_item_details"].(obj)["proration_details"] = line["_credits"]
	}
}

// unused is the part of what was paid for a row that is still to come. It is of the sum that
// was charged, which isn't always that share of the price.
func unused(row obj, at, end time.Time) int64 {
	line, _ := row["_paid"].(obj)
	over, _ := line["period"].(obj)
	if over == nil { // it was added with "none", so nothing was paid for it
		return 0
	}
	if begins := time.Unix(whole(over["start"]), 0); at.Before(begins) { // never more than was paid (tried on 2026-12-28)
		at = begins
	}
	return share(whole(line["amount"]), at, end, time.Duration(whole(over["end"])-whole(over["start"]))*time.Second)
}

func preview(r request) (any, *refusal) {
	sub, no := r.s.one("subscription", r.get("subscription"), "subscription")
	if no != nil {
		return nil, no
	}
	const under = "subscription_details"
	if r.get(under+"[proration_behavior]") != "always_invoice" {
		r.s.t.Errorf("stripetest: a preview was only tried with always_invoice")
	}
	_, lines, no := r.change(sub, under)
	if no != nil {
		return nil, no
	}
	next := len(lines) == 0 // nothing changes: the answer is the invoice of the next month, and not of today
	if next {
		if at := whole(sub["cancel_at"]); at != 0 && at <= whole(sub["_until"]) { // with a later end it is taken to be as without one: not tried
			return nil, refuse(404, "invalid_request_error", "invoice_upcoming_none", fmt.Sprintf("No upcoming invoices for customer: %s", sub["customer"]))
		}
		if sub["status"] != "active" || sub["pending_update"] != nil || paused(sub) {
			r.s.t.Errorf("stripetest: a preview of nothing was only tried where all is paid and nothing waits")
		}
		rows, _ := r.s.next(sub)
		lines = r.s.month(sub, rows, time.Unix(whole(sub["_until"]), 0).UTC())
	}
	lines = append(r.s.linesOf(r.s.waiting(sub)), lines...)
	out := r.s.bill(sub, "upcoming", lines)
	r.s.made++
	out["id"], out["object"], out["livemode"] = fmt.Sprintf("upcoming_in_%014d", r.s.made), "invoice", false
	out["status_transitions"] = obj{"finalized_at": nil, "paid_at": nil, "voided_at": nil}
	out["number"], out["hosted_invoice_url"], out["invoice_pdf"] = nil, nil, nil
	if next {
		until := whole(sub["_until"])
		out["created"], out["period_end"], out["next_payment_attempt"], out["auto_advance"] = until, until, until+int64(time.Hour/time.Second), true
		return out, nil
	}
	at := r.s.unix()
	if r.form.Has(under + "[proration_date]") {
		at = r.number(under + "[proration_date]")
	}
	out["parent"].(obj)["subscription_details"].(obj)["subscription_proration_date"] = at
	return out, nil
}

func changeSubscription(r request) (any, *refusal) {
	s := r.s
	sub, no := s.one("subscription", r.id, "subscription")
	if no != nil {
		return nil, no
	}
	if sub["status"] == "canceled" {
		if only := r.settings("metadata"); len(only) > 0 && len(only) == len(r.form) { // its own words, below
			r.marks(sub)
			s.tell("customer.subscription.updated", sub)
			return sub, nil
		}
		return nil, refuse(400, "invalid_request_error", "invalid_canceled_subscription_fields", "A canceled subscription can only update its cancellation_details and metadata.")
	}
	if r.form.Has("pause_collection") || r.form.Has("pause_collection[behavior]") {
		r.pauses(sub)
	}
	if r.form.Has("cancel_at_period_end") {
		if sub["schedule"] != nil {
			return nil, bad("The subscription is managed by the subscription schedule `%s`, and updating any cancelation behavior directly is not allowed.", sub["schedule"])
		}
		end := r.yes("cancel_at_period_end")
		sub["cancel_at_period_end"], sub["cancel_at"], sub["canceled_at"] = end, nil, nil
		if end {
			sub["cancel_at"], sub["canceled_at"] = sub["_until"], s.unix()
		}
	}
	if r.form.Has("cancel_at") {
		if no := r.endsLater(sub); no != nil {
			return nil, no
		}
	}
	if len(r.rows("items")) == 0 {
		r.marks(sub)
	} else if no := r.changeItems(sub); no != nil {
		return nil, no
	}
	s.tell("customer.subscription.updated", sub)
	return sub, nil
}

// pauses has the bills of the months be void, or charged again (tried on 2026-12-30). It is only a mark: the status
// stays, months go on beginning, and what is noted begins with them. It doesn't reach what is open already, nor a
// change that is paid at once.
func (r request) pauses(sub obj) {
	s, on := r.s, r.form.Has("pause_collection[behavior]")
	switch {
	case slices.ContainsFunc(slices.Collect(maps.Keys(r.form)), func(name string) bool {
		// Settings of one's own beside it are by Stripe's documentation, https://docs.stripe.com/api/subscriptions/update,
		// and are still to be tried at the real one.
		return !strings.HasPrefix(name, "pause_collection") && !strings.HasPrefix(name, "expand[") && !strings.HasPrefix(name, "metadata[")
	}):
		s.t.Errorf("stripetest: a pause was only tried by itself, and not with %v", r.form)
	case on && r.get("pause_collection[behavior]") != "void", !on && r.get("pause_collection") != "":
		s.t.Errorf("stripetest: a pause was only tried that voids the bills, and to take it off, not with %v", r.form)
	case sub["pending_update"] != nil:
		s.t.Errorf("stripetest: a pause was not tried while a change waits for the bank")
	case !on && paused(sub) && s.now.Day() == 1 && s.now.Hour() < 10:
		s.t.Errorf("stripetest: to go on was not tried on a 1st before the month turns")
	}
	if sub["pause_collection"] = nil; on {
		sub["pause_collection"] = obj{"behavior": "void", "resumes_at": nil}
	}
}

func paused(sub obj) bool { return sub["pause_collection"] != nil }

// endsLater notes the end for a moment, as somebody does by hand: that of the month, or a later one. The
// one that was noted last counts, by whichever name (tried on 2026-12-27).
func (r request) endsLater(sub obj) *refusal {
	at := r.number("cancel_at")
	if r.get("cancel_at") == "min_period_end" {
		at = whole(sub["_until"])
	}
	switch {
	case sub["schedule"] != nil:
		return bad("The subscription is managed by the subscription schedule `%s`, and updating any cancelation behavior directly is not allowed.", sub["schedule"])
	case at < whole(sub["_until"]) || r.form.Has("cancel_at_period_end") || len(r.rows("items")) > 0:
		r.s.t.Errorf("stripetest: an end was only tried by itself, for the end of the month or later, and not with %v", r.form)
	}
	sub["cancel_at"], sub["cancel_at_period_end"], sub["canceled_at"] = at, false, r.s.unix()
	return nil
}

func (r request) changeItems(sub obj) *refusal {
	s, how := r.s, r.get("payment_behavior")
	rows, lines, no := r.change(sub, "")
	if no != nil {
		return no
	}
	if kind := r.get("proration_behavior"); how == "" && (kind == "none" || kind == "create_prorations") {
		if k := s.objects[text(sub["schedule"])]; kind != "none" && (k != nil && k["end_behavior"] != "release" || sub["pending_update"] != nil) {
			s.t.Errorf("stripetest: to put something back was only tried where no end is noted and nothing waits for the bank")
		}
		if paused(sub) {
			s.t.Errorf("stripetest: to put something back was not tried under a pause")
		}
		s.setItems(sub, rows)
		s.waits(sub, lines)
		r.marks(sub)
		return nil
	}
	if len(lines) == 0 {
		r.marks(sub)
		return nil
	}
	cost := int64(0)
	for _, one := range lines {
		cost += whole(one["amount"])
	}
	switch {
	case r.get("proration_behavior") != "always_invoice" || how != "error_if_incomplete" && how != "pending_if_incomplete":
		s.t.Errorf("stripetest: a change was only tried that is paid at once, or put back without a payment, not with %v", r.form)
	case sub["status"] != "active":
		s.t.Errorf("stripetest: a change of a subscription that is %s was not tried", sub["status"])
	case cost <= 0 && r.isLate(items(sub)): // what is left over is on the customer's balance (tried on 2026-12-28)
	case cost <= 0 && !(how == "error_if_incomplete" && ofNothing(lines) && monthly(rows) > monthly(items(sub))):
		s.t.Errorf("stripetest: a change that costs %d today was not tried: less begins on the 1st, with a schedule", cost)
	}
	for _, one := range s.waiting(sub) {
		cost += whole(one["amount"])
	}
	card := s.cardOf(sub)
	if card == nil { // tried on 2026-12-25: with no param; the words are made up
		return refuse(400, "invalid_request_error", "resource_missing", "There is no card to pay this with.")
	}
	// Another change takes the place of one that waits for the bank, also where it fails itself.
	if sub["pending_update"] != nil {
		s.drops(sub)
	}
	with, _ := card["_card"].(Card)
	taken := cost+whole(s.objects[text(sub["customer"])]["balance"]) >= s.smallest
	if how == "error_if_incomplete" && taken {
		if _, no := refusals[with]; no { // nothing has changed, but the try stays among the customer's charges
			s.charge(s.payment(cost+whole(s.objects[text(sub["customer"])]["balance"]), sub["currency"], sub["customer"]), card)
			return declined(card)
		}
		if with == Asks {
			return refuse(402, "card_error", "subscription_payment_intent_requires_action", "Payment for this subscription requires additional user action, but the requested payment behavior doesn't save the invoice or PaymentIntent.")
		}
	}
	// The invoice has the settings of the request at once, the subscription only when it is paid.
	had, settings := sub["metadata"], r.settings("metadata")
	r.marks(sub)
	i := s.invoice(sub, "subscription_update", lines)
	sub["metadata"] = had
	i["_then"], i["_settings"] = rows, settings
	if s.charges(i, card, false) == paid {
		return nil
	}
	// It names what is to change, and not what stays.
	was := items(sub)
	changed := slices.DeleteFunc(slices.Clone(rows), func(o obj) bool {
		return slices.ContainsFunc(was, func(w obj) bool {
			return w["id"] == o["id"] && w["price"].(obj)["id"] == o["price"].(obj)["id"]
		})
	})
	// It waits for 23 hours, but never beyond the month: at its turn it is gone.
	if paused(sub) {
		s.t.Errorf("stripetest: that the bank asks for a confirmation was not tried under a pause")
	}
	waits := obj{"expires_at": min(s.now.Add(23*time.Hour).Unix(), whole(sub["_until"])), "subscription_items": changed, "metadata": nil}
	if len(settings) > 0 {
		waits["metadata"] = settings
	}
	sub["pending_update"] = waits
	if _, no := refusals[with]; no { // it leaves an invoice that is tried again: never use it for that
		i["attempt_count"], i["next_payment_attempt"] = int64(1), s.now.Add(47*time.Hour).Unix()
	}
	return nil
}

// isLate says that a change was asked for before something that was bought meanwhile: it is for days from before that.
func (r request) isLate(rows []obj) bool {
	return r.form.Has("proration_date") && slices.ContainsFunc(rows, func(row obj) bool {
		line, _ := row["_paid"].(obj)
		over, _ := line["period"].(obj)
		return over != nil && r.number("proration_date") < whole(over["start"])
	})
}

// ofNothing says that each line is 0: of more in the last minutes before the turn nothing is left to
// pay. The real Stripe does that at once, with an invoice of 0 that is paid (tried on 2026-12-25).
func ofNothing(lines []obj) bool {
	return !slices.ContainsFunc(lines, func(one obj) bool { return whole(one["amount"]) != 0 })
}

// monthly is what rows cost a month.
func monthly(rows []obj) (cents int64) {
	for _, one := range rows {
		cents += whole(one["price"].(obj)["unit_amount"])
	}
	return cents
}

// drops takes away a change that waited for the bank.
func (s *Stripe) drops(sub obj) {
	sub["pending_update"] = nil
	for _, i := range s.all("invoice", func(o obj) bool { return o["_subscription"] == sub["id"] && o["status"] == "open" && has(o, "_then") }) {
		s.voids(i)
	}
}

func endSubscription(r request) (any, *refusal) {
	sub, no := r.s.one("subscription", r.id, "subscription")
	if no != nil {
		return nil, no
	}
	if sub["status"] == "canceled" {
		return nil, missing("subscription", r.id)
	}
	if r.yes("prorate") || r.yes("invoice_now") {
		r.s.t.Errorf("stripetest: to end a subscription with an invoice was not tried")
	}
	k := sub["schedule"]
	r.s.ends(sub)
	sub["schedule"] = k // it is canceled too, and stays named (tried on 2026-12-28)
	return sub, nil
}

// ends leaves an open invoice as it is, but Stripe tries it no more. A month that is still a draft stays
// one for good: nothing is taken for it, and once its hour is over it says so (nextDue).
func (s *Stripe) ends(sub obj) {
	if sub["pending_update"] != nil {
		s.drops(sub)
	}
	if k := s.objects[text(sub["schedule"])]; k != nil {
		k["status"], k["current_phase"], sub["schedule"] = "canceled", nil, nil
	}
	sub["status"], sub["ended_at"] = "canceled", s.unix()
	if sub["canceled_at"] == nil {
		sub["canceled_at"] = s.unix()
	}
	for _, i := range s.all("invoice", func(o obj) bool {
		return o["_subscription"] == sub["id"] && o["status"] == "open"
	}) {
		i["auto_advance"], i["next_payment_attempt"] = false, nil
	}
	s.tell("customer.subscription.deleted", sub)
}

// What is noted for the end of the month.

func makeSchedule(r request) (any, *refusal) {
	s := r.s
	sub, no := s.one("subscription", r.get("from_subscription"), "subscription")
	if no != nil {
		return nil, no
	}
	if sub["schedule"] != nil {
		return nil, bad("You cannot migrate a subscription that is already attached to a schedule: `%s`.", sub["schedule"])
	}
	if sub["status"] == "canceled" { // tried on 2026-12-30
		return nil, bad("You cannot migrate a subscription that is currently in the `canceled` status. It must be in `active, past_due, unpaid, trialing, paused` status to be released.")
	}
	if sub["status"] != "active" && sub["status"] != "past_due" { // which stays so, with its invoices
		s.t.Errorf("stripetest: to note something for a subscription that is %s was not tried", sub["status"])
	}
	now := pricesOf(items(sub))
	// Over a cancellation it goes on to the end, and only cancel_at still says so.
	end, phase := "release", func(from, until any) obj {
		return obj{"start_date": from, "end_date": until, "items": now, "proration_behavior": "create_prorations"}
	}
	phases := []obj{phase(sub["_from"], sub["_until"])}
	if at := whole(sub["cancel_at"]); at != 0 { // also one in a later month, which the phase goes on to
		phases[0]["end_date"], end, sub["cancel_at_period_end"] = at, "cancel", false
	} else {
		phases = append(phases, phase(sub["_until"], time.Unix(whole(sub["_until"]), 0).UTC().AddDate(0, 1, 0).Unix()))
	}
	k := s.make("sub_sched", "subscription_schedule", obj{"created": s.unix(), "status": "active", "subscription": sub["id"], "released_subscription": nil, "customer": sub["customer"], "end_behavior": end,
		"current_phase": obj{"start_date": sub["_from"], "end_date": phases[0]["end_date"]},
		"phases":        phases})
	sub["schedule"] = k["id"]
	s.tellFrom("customer.subscription.updated", sub, obj{"schedule": nil})
	return k, nil
}

func changeSchedule(r request) (any, *refusal) {
	s := r.s
	k, no := s.one("subscription_schedule", r.id, "subscription schedule")
	if no != nil {
		return nil, no
	}
	if k["status"] != "active" {
		return nil, bad("You cannot update a subscription schedule that is currently in the `%s` status.", k["status"])
	}
	first, sub := k["phases"].([]obj)[0], s.objects[text(k["subscription"])]
	month, later := first["end_date"], toLaterEnd(k, sub)
	if later {
		month = sub["_until"]
	}
	var phases []obj
	for n := 0; r.form.Has(fmt.Sprintf("phases[%d][items][0][price]", n)); n++ {
		of := fmt.Sprintf("phases[%d]", n)
		one := obj{"start_date": r.number(of + "[start_date]"), "end_date": r.number(of + "[end_date]"), "proration_behavior": r.get(of + "[proration_behavior]")}
		if n > 0 {
			one["start_date"] = phases[n-1]["end_date"]
			one["end_date"] = time.Unix(whole(one["start_date"]), 0).UTC().AddDate(0, 1, 0).Unix()
			if r.get(of+"[duration][interval]") != "month" {
				s.t.Errorf("stripetest: a phase was only tried for one month")
			}
		}
		var now []obj
		for nth, row := range r.rows(of + "[items]") {
			price, no := s.one("price", row["price"], "price")
			if no != nil {
				no.status = 400
				return nil, no
			}
			if !slices.ContainsFunc(items(sub), func(o obj) bool { return o["price"].(obj)["id"] == price["id"] }) {
				if no := s.managed(price, ""); no != nil { // for a missing one it has the same words
					no.message = fmt.Sprintf("Invalid phases[%d].items[%d]: %s: made up is what follows", n, nth, taxIneligible)
					return nil, no // and its key is used up (tried on 2026-12-28)
				}
			}
			now = append(now, obj{"price": price["id"], "quantity": int64(1)})
		}
		one["items"] = now
		phases = append(phases, one)
	}
	ends := r.get("end_behavior") == "cancel"
	alone := len(phases) == 1 && !later && (ends || r.get("end_behavior") == "release") // this month and then its end, or nothing noted any more (tried on 2026-12-28)
	if !alone && (len(phases) != 2 || phases[1]["proration_behavior"] != "none" || r.get("end_behavior") != "release") || phases[0]["start_date"] != first["start_date"] || phases[0]["end_date"] != month {
		s.t.Errorf("stripetest: a schedule was only tried with this month as it is, and then its end, or released after it or after one month more, with nothing to pay between them. Asked was %v", r.form)
	}
	if alone && sub["status"] != "active" && sub["status"] != "past_due" { // which stays so, with its invoice (tried on 2026-12-28)
		s.t.Errorf("stripetest: to have this month alone in a schedule was not tried for a subscription that is %s", sub["status"])
	}
	r.changesNow(sub, phases[0]["items"].([]obj))
	k["phases"], k["end_behavior"] = phases, r.get("end_behavior")
	if len(r.settings("metadata")) > 0 { // in the same step, and what is refused leaves the former ones (tried on 2026-12-28)
		r.marks(k)
	}
	if later { // released after the phases, it ends no more (tried on 2026-12-27)
		k["current_phase"] = obj{"start_date": phases[0]["start_date"], "end_date": month}
	}
	sub["cancel_at"], sub["canceled_at"] = nil, nil // also the end of this month (tried on 2026-12-28)
	if ends {
		sub["cancel_at"], sub["canceled_at"] = month, s.unix() // and cancel_at_period_end stays false
	}
	s.tell("subscription_schedule.updated", k) // and nothing of the subscription
	return k, nil
}

// changesNow has a subscription be for what a schedule says of the month that runs. Where that is a former price it is
// taken too: that one holds at once, and what was paid beyond it is credited on the next invoice (tried on 2026-12-28).
func (r request) changesNow(sub obj, phase []obj) {
	var was, now []string
	for _, one := range items(sub) {
		if id := one["price"].(obj)["id"]; !slices.ContainsFunc(phase, func(p obj) bool { return p["price"] == id }) {
			was = append(was, text(one["id"]))
		}
	}
	for _, one := range phase {
		if !slices.ContainsFunc(items(sub), func(o obj) bool { return o["price"].(obj)["id"] == one["price"] }) {
			now = append(now, text(one["price"]))
		}
	}
	if len(was)+len(now) == 0 {
		return
	}
	if len(was) != 1 || len(now) != 1 {
		r.s.t.Errorf("stripetest: a schedule was only tried to change one price of the month that runs, and not %v to %v", was, now)
		return
	}
	r.form = url.Values{"items[0][id]": was, "items[0][price]": now}
	rows, lines, no := r.change(sub, "")
	if no != nil {
		r.s.t.Errorf("stripetest: a schedule was not tried to have the month that runs be for %v: %s", now, no.message)
		return
	}
	r.s.setItems(sub, rows)
	r.s.waits(sub, lines)
}

// notesNothing says that a schedule has this month alone and ends with it. What is changed at once while such a one is
// on stays so on the 1st (tried on 2026-12-28).
func notesNothing(k obj) bool { return len(k["phases"].([]obj)) == 1 && k["end_behavior"] == "release" }

// toLaterEnd says that a schedule was made over an end in a later month, and has no phases of ours yet.
func toLaterEnd(k, sub obj) bool {
	return whole(k["phases"].([]obj)[0]["end_date"]) > whole(sub["_until"])
}

func release(r request) (any, *refusal) {
	k, no := r.s.one("subscription_schedule", r.id, "subscription schedule")
	if no != nil {
		return nil, no
	}
	if k["status"] != "active" {
		return nil, bad("You cannot release a subscription schedule that is currently in the `%s` status. It must be in `not_started, active` status to be released.", k["status"])
	}
	if toLaterEnd(k, r.s.objects[text(k["subscription"])]) {
		r.s.t.Errorf("stripetest: to release a schedule up to an end in a later month was not tried")
	}
	r.s.releases(k) // an end that it was made over stays (tried on 2026-12-28)
	return k, nil
}

func (s *Stripe) releases(k obj) {
	sub := s.objects[text(k["subscription"])]
	k["status"], k["released_subscription"], k["subscription"], k["current_phase"], sub["schedule"] = "released", sub["id"], nil, nil, nil
	s.tellFrom("customer.subscription.updated", sub, obj{"schedule": k["id"]})
}

// nextDue is the next thing that time brings, and nil where nothing is on its way.
func (s *Stripe) nextDue() (at time.Time, do func()) {
	is := func(when int64, what func()) {
		if t := time.Unix(when, 0).UTC(); do == nil || t.Before(at) {
			at, do = t, what
		}
	}
	for _, id := range s.order {
		o := s.objects[id]
		switch o["object"] {
		case "checkout.session":
			if o["status"] == "open" {
				is(whole(o["expires_at"]), func() { s.runsOut(o) })
			}
		case "subscription":
			if o["status"] == "canceled" {
				continue
			}
			if wait, ok := o["pending_update"].(obj); ok {
				is(whole(wait["expires_at"]), func() { s.drops(o); s.tell("customer.subscription.updated", o) })
			}
			is(whole(o["_until"]), func() { s.turns(o) })
		case "invoice":
			if o["status"] == "draft" { // a month is charged an hour after it began, unless it ended
				if o["auto_advance"] != true {
					continue
				}
				is(whole(o["created"])+3600, func() {
					if s.objects[text(o["_subscription"])]["status"] == "canceled" { // tried on 2026-12-25
						o["auto_advance"], o["next_payment_attempt"] = false, nil
						return
					}
					s.takesMonth(o)
				})
			} else if next := whole(o["next_payment_attempt"]); o["status"] == "open" && next > 0 {
				is(next, func() { s.tries(o) })
			}
		}
	}
	return at, do
}

// turns begins a new month, or ends what was to end.
func (s *Stripe) turns(sub obj) {
	from := time.Unix(whole(sub["_until"]), 0).UTC()
	if at := whole(sub["cancel_at"]); at != 0 && at <= from.Unix() {
		k := s.objects[text(sub["schedule"])]
		if k == nil {
			s.ends(sub)
			return
		}
		// Of a schedule that was made over the end. Before that it says subscription_schedule.expiring,
		// at a moment that wasn't kept (tried on 2026-12-28).
		s.tell("subscription_schedule.updated", k)
		s.ends(sub)
		k["status"] = "completed"
		s.tell("subscription_schedule.completed", k)
		s.tell("subscription_schedule.canceled", k)
		return
	}
	rows, begins := s.next(sub)
	// A product whose tax code was changed since it was noted begins all the same (tried on 2026-12-28).
	if k := s.objects[text(sub["schedule"])]; begins != nil {
		k["current_phase"] = obj{"start_date": begins["start_date"], "end_date": begins["end_date"]}
	} else if k != nil { // its last month is over
		if toLaterEnd(k, sub) {
			s.t.Errorf("stripetest: a turn under a schedule up to an end in a later month was not tried")
		}
		s.releases(k)
	}
	before := sub["_from"]
	sub["_from"], sub["_until"] = from.Unix(), from.AddDate(0, 1, 0).Unix()
	if at := whole(sub["cancel_at"]); at != 0 && at < whole(sub["_until"]) {
		s.t.Errorf("stripetest: an end in the middle of a month, which makes that month a short one, was not tried")
	}
	lines := s.month(sub, rows, from)
	for n, row := range rows {
		row["current_period_start"], row["current_period_end"], row["_paid"] = sub["_from"], sub["_until"], lines[n]
		row["_former"], row["_changed"] = nil, nil
	}
	s.setItems(sub, rows)
	i := s.invoice(sub, "subscription_cycle", lines)
	i["period_start"] = before
	i["_then_says"] = obj{"number": i["number"], "hosted_invoice_url": i["hosted_invoice_url"], "invoice_pdf": i["invoice_pdf"], "next_payment_attempt": nil}
	i["number"], i["hosted_invoice_url"], i["invoice_pdf"], i["ending_balance"], i["next_payment_attempt"] = nil, nil, nil, nil, s.now.Add(time.Hour).Unix()
	i["status"], i["status_transitions"].(obj)["finalized_at"] = "draft", nil
	s.tell("invoice.created", i)
	s.tell("customer.subscription.updated", sub)
	if begins != nil {
		s.tell("subscription_schedule.updated", s.objects[text(sub["schedule"])])
	}
}

// next is what the next month is for, and the phase of a schedule that begins with it.
func (s *Stripe) next(sub obj) (rows []obj, begins obj) {
	had := items(sub)
	if k := s.objects[text(sub["schedule"])]; k != nil {
		for _, one := range k["phases"].([]obj) {
			if whole(one["start_date"]) == whole(sub["_until"]) {
				begins = one
			}
		}
	}
	if begins == nil {
		return slices.Clone(had), nil
	}
	for _, one := range begins["items"].([]obj) {
		same := slices.IndexFunc(had, func(o obj) bool { return o["price"].(obj)["id"] == one["price"] })
		if same >= 0 {
			rows = append(rows, had[same])
		} else {
			rows = append(rows, s.item(sub, text(one["price"])))
		}
	}
	return rows, begins
}

// month is what a whole month of these rows costs.
func (s *Stripe) month(sub obj, rows []obj, from time.Time) (lines []obj) {
	for _, row := range rows {
		price := row["price"].(obj)
		cents := whole(price["unit_amount"])
		line := s.line(sub, row, price, cents, false, from, from.AddDate(0, 1, 0))
		line["description"] = fmt.Sprintf("1 × %s (at $%d.%02d / month)", s.called(price), cents/100, cents%100)
		lines = append(lines, line)
	}
	return lines
}

func (s *Stripe) takesMonth(i obj) {
	i["status"], i["status_transitions"].(obj)["finalized_at"] = "open", s.unix()
	maps.Copy(i, i["_then_says"].(obj))
	if sub := s.objects[text(i["_subscription"])]; paused(sub) {
		s.voidsMonth(i)
		return
	}
	s.takesBalance(i)
	s.tries(i)
}

// voidsMonth is what becomes of a month's bill under a pause: it is open for no time, and no card is asked. The news of
// it comes in this order (tried on 2026-12-30).
func (s *Stripe) voidsMonth(i obj) {
	lines, _ := i["_lines"].([]obj)
	waited := slices.ContainsFunc(lines, func(one obj) bool { return one["parent"].(obj)["type"] == "invoice_item_details" })
	if waited || whole(s.objects[text(i["customer"])]["balance"]) != 0 {
		s.t.Errorf("stripetest: a month was not tried under a pause with something on the balance, or that waited for it")
	}
	i["ending_balance"] = i["starting_balance"]
	pay := s.payment(whole(i["amount_due"]), i["currency"], i["customer"])
	pay["_invoice"], pay["status"], i["_payment"] = i["id"], "requires_confirmation", pay["id"]
	s.tell("payment_intent.created", pay)
	pay["status"] = "canceled"
	s.tell("payment_intent.canceled", pay)
	s.tell("invoice.updated", i)
	s.tell("invoice.finalized", i)
	s.voids(i)
}

// tries is a payment that Stripe takes by itself.
func (s *Stripe) tries(i obj) {
	sub := s.objects[text(i["_subscription"])]
	i["next_payment_attempt"] = nil
	switch s.charges(i, s.cardOf(sub), false) {
	case paid:
		return
	case refused:
		n := whole(i["attempt_count"]) + 1 // also without a card; whether it goes on trying then was not tried
		if i["attempt_count"] = n; n < 4 {
			i["next_payment_attempt"] = s.now.Add(46 * time.Hour).Unix()
		}
	}
	if i["billing_reason"] == "subscription_cycle" {
		sub["status"] = "past_due"
	}
	s.tell("customer.subscription.updated", sub)
}
