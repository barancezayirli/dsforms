package stripetest

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
)

var routes map[string]route

func init() { // the routes ask for what asks for them
	routes = map[string]route{
		"GET products":                          {"active", func(r request) (any, *refusal) { return r.lists("product", "products", "active") }},
		"GET products/*":                        byID("product", "product"),
		"POST products":                         {"name tax_code metadata", makeProduct},
		"POST products/*":                       {"name active tax_code metadata", changes("product", "product")},
		"GET prices":                            byList("price", "prices", "active product"),
		"GET prices/*":                          byID("price", "price"),
		"POST prices":                           {"product currency unit_amount unit_amount_decimal billing_scheme tiers_mode tiers[][up_to] tiers[][unit_amount] transform_quantity[divide_by] transform_quantity[round] recurring[interval] recurring[interval_count] recurring[usage_type] recurring[meter] tax_behavior metadata", makePrice},
		"POST prices/*":                         {"active metadata", changes("price", "price")},
		"POST customers":                        {"email name metadata", makeCustomer},
		"GET customers":                         byList("customer", "customers", "email"),
		"GET customers/search":                  {"query", searchCustomers},
		"GET customers/*":                       byID("customer", "customer"),
		"POST customers/*/balance_transactions": {"amount currency description metadata", makeBalance},
		"GET customers/*/balance_transactions":  {"", listBalance},
		"POST customers/*":                      {"email name metadata balance", changeCustomer},
		"POST checkout/sessions":                {checkoutNames, makePage},
		"GET checkout/sessions":                 {"customer status subscription", listPages},
		"GET checkout/sessions/*":               byID("checkout.session", "checkout.session"),
		"POST checkout/sessions/*/expire":       {"", endPage},
		"GET subscriptions":                     {"customer status", listSubscriptions},
		"GET subscriptions/*":                   byID("subscription", "subscription"),
		"POST subscriptions/*":                  {changeNames("") + " payment_behavior cancel_at_period_end cancel_at metadata pause_collection pause_collection[behavior]", changeSubscription},
		"DELETE subscriptions/*":                {"prorate invoice_now", endSubscription},
		"POST subscription_schedules":           {"from_subscription", makeSchedule},
		"GET subscription_schedules/*":          byID("subscription_schedule", "subscription schedule"),
		"POST subscription_schedules/*":         {"end_behavior phases[][start_date] phases[][end_date] phases[][proration_behavior] phases[][items][][price] phases[][items][][quantity] phases[][duration][interval] phases[][duration][interval_count] metadata", changeSchedule},
		"POST subscription_schedules/*/release": {"", release},
		"POST invoices/create_preview":          {"subscription " + changeNames("subscription_details"), preview},
		"GET invoices":                          {"customer subscription status", listInvoices},
		"GET invoices/*":                        byID("invoice", "invoice"),
		"POST invoices/*":                       {"auto_advance metadata", changeInvoice},
		"POST invoices/*/pay":                   {"payment_method", payInvoice},
		"POST invoices/*/void":                  {"", voidInvoice},
		"POST invoices/*/mark_uncollectible":    {"", giveUpInvoice},
		"GET invoices/*/lines":                  {"", listLines},
		"GET subscription_items":                {"subscription", listItems},
		"GET invoiceitems":                      {"customer pending", listWaiting},
		"POST invoiceitems":                     {"customer subscription amount currency description", makeWaiting},
		"DELETE invoiceitems/*":                 {"", dropWaiting},
		"GET invoice_payments":                  {"invoice payment[type] payment[payment_intent]", listInvoicePayments},
		"GET payment_intents/*":                 byID("payment_intent", "payment_intent"),
		"GET charges":                           byList("charge", "charges", "customer payment_intent"),
		"GET charges/*":                         byID("charge", "charge"),
		"GET payment_methods/*":                 byID("payment_method", "PaymentMethod"),
		"POST refunds":                          {"payment_intent charge amount metadata", payBack},
		"GET refunds":                           byList("refund", "refunds", "payment_intent charge"),
		"GET disputes":                          byList("dispute", "disputes", "payment_intent charge"),
		"GET disputes/*":                        byID("dispute", "dispute"),
		"POST disputes/*/close":                 {"", func(r request) (any, *refusal) { return r.s.settleDispute(r.id, "lost") }},
		"POST disputes/*":                       {"evidence[uncategorized_text]", winDispute},
		"POST billing_portal/configurations":    {"business_profile[headline] features[payment_method_update][enabled] features[invoice_history][enabled] features[customer_update][enabled] features[subscription_cancel][enabled] features[subscription_update][enabled] metadata", makePortal},
		"GET billing_portal/configurations":     byList("billing_portal.configuration", "billing_portal/configurations", "active is_default"),
		"POST billing_portal/sessions":          {"customer return_url configuration flow_data[type]", openPortal},
	}
}

const checkoutNames = "mode customer client_reference_id line_items[][price] line_items[][quantity] managed_payments[enabled] metadata " +
	"subscription_data[billing_cycle_anchor_config][day_of_month] subscription_data[billing_cycle_anchor_config][hour] subscription_data[billing_cycle_anchor_config][minute] subscription_data[billing_cycle_anchor_config][second] " +
	"subscription_data[proration_behavior] subscription_data[metadata] success_url cancel_url customer_update[address] customer_update[name] expires_at"

// changeNames are the names a change has, by itself or under another one.
func changeNames(under string) string {
	out := strings.Fields("items[][id] items[][price] items[][quantity] items[][deleted] proration_behavior proration_date")
	if under != "" {
		for n, one := range out {
			first, rest, _ := strings.Cut(one, "[")
			if out[n] = under + "[" + first + "]"; rest != "" {
				out[n] += "[" + rest
			}
		}
	}
	return strings.Join(out, " ")
}

// Sums, lines and invoices.

// share is what the time from one moment to another costs, where whole costs cents.
func share(cents int64, from, end time.Time, whole time.Duration) int64 {
	return int64(math.Round(float64(cents) * float64(end.Sub(from)) / float64(whole)))
}

// first is what the days until the 1st cost at the first payment. Stripe counts them as a part
// of one month from that day on: of 28 days for somebody who comes on 31 January.
func first(cents int64, from, end time.Time) int64 {
	return share(cents, from, end, monthLater(from).Sub(from))
}

// HalfACent says whether what the days until end cost, of a price of so much a month, is exactly so
// many cents and a half. The real Stripe counts such a half up at some moments and down at others,
// by no rule that was found: of 1100, 379.5 is 380 and 896.5 is 896 (tried on 2026-12-25). Here it
// is always counted up, so whoever compares a sum with one of these allows a cent then.
func HalfACent(monthly int64, from, end time.Time) bool {
	left, whole := int64(end.Sub(from)/time.Second), int64(monthLater(from).Sub(from)/time.Second)
	return monthly*left%whole != 0 && 2*monthly*left%whole == 0
}

// monthLater is the same day a month later, or the last one of a month that is too short.
func monthLater(t time.Time) time.Time {
	at := t.AddDate(0, 1, 0)
	if at.Day() != t.Day() {
		at = at.AddDate(0, 0, -at.Day())
	}
	return at
}

func (s *Stripe) called(price obj) string { return text(s.objects[text(price["product"])]["name"]) }

func (s *Stripe) item(sub obj, price string) obj {
	return s.make("si", "subscription_item", obj{"price": s.objects[price], "quantity": int64(1), "subscription": sub["id"], "current_period_start": sub["_from"], "current_period_end": sub["_until"]})
}

// setItems changes what a subscription is for. The month that runs goes with it in its schedule: that phase has the new
// prices, and what is noted after it stays (tried on 2026-12-28).
func (s *Stripe) setItems(sub obj, rows []obj) {
	s.isFor(sub, rows)
	if k := s.objects[text(sub["schedule"])]; k != nil {
		for _, one := range k["phases"].([]obj) {
			if from := whole(sub["_from"]); whole(one["start_date"]) <= from && from < whole(one["end_date"]) {
				one["items"] = pricesOf(rows)
			}
		}
	}
}

// isFor changes it, and leaves its schedule as it was.
func (s *Stripe) isFor(sub obj, rows []obj) {
	sub["items"] = list("subscription_items?subscription="+text(sub["id"]), rows, false)
}

// pricesOf are rows as the phase of a schedule has them.
func pricesOf(rows []obj) (out []obj) {
	for _, one := range rows {
		out = append(out, obj{"price": one["price"].(obj)["id"], "quantity": int64(1)})
	}
	return out
}

func items(sub obj) []obj {
	all, _ := sub["items"].(obj)
	rows, _ := all["data"].([]obj)
	return rows
}

func (s *Stripe) line(sub, row, price obj, cents int64, part bool, from, until time.Time) obj {
	s.made++
	return obj{"id": fmt.Sprintf("il_%014d", s.made), "object": "line_item", "livemode": false, "amount": cents, "currency": sub["currency"], "quantity": int64(1), "description": "",
		"period": obj{"start": from.Unix(), "end": until.Unix()}, "pricing": obj{"type": "price_details", "price_details": obj{"price": price["id"], "product": price["product"]}},
		"parent": obj{"type": "subscription_item_details", "subscription_item_details": obj{"proration": part, "subscription": sub["id"], "subscription_item": row["id"]}}}
}

// within is how many rows of an invoice are in the invoice itself. The rest is asked for by page.
const within = 10

// invoice makes one that is open. What waits on the balance is on it.
func (s *Stripe) invoice(sub obj, reason string, lines []obj) obj {
	number := len(s.all("invoice", nil)) + 1
	waited := s.waiting(sub)
	lines = append(s.linesOf(waited), lines...)
	i := s.make("in", "invoice", s.bill(sub, reason, lines))
	id := text(i["id"])
	i["number"], i["hosted_invoice_url"], i["invoice_pdf"] = fmt.Sprintf("MADEUP01-%04d", number), s.place("invoice", "/i/"+id), s.place("invoice", "/i/"+id+"/pdf")
	i["status"], i["status_transitions"] = "open", obj{"finalized_at": s.unix(), "paid_at": nil, "voided_at": nil}
	i["auto_advance"], i["_subscription"] = true, sub["id"]
	i["lines"] = list("invoices/"+id+"/lines", lines[:min(within, len(lines))], len(lines) > within)
	i["_lines"] = lines
	for _, one := range lines {
		one["_invoice"] = id
	}
	for _, one := range waited { // it is on this one now, and waits no more
		one["invoice"] = id
	}
	if reason != "subscription_cycle" { // the draft of a month does it once it is charged
		s.takesBalance(i)
	}
	sub["latest_invoice"] = id
	return i
}

// takesBalance has an invoice use what the customer has on the balance: no more than it is itself, and
// the rest stays for the next one. So the real Stripe did on 2026-12-25. What is less than the
// smallest sum, and what an invoice credits beyond its own lines, is on the balance after it.
func (s *Stripe) takesBalance(i obj) {
	customer := s.objects[text(i["customer"])]
	total, had := whole(i["total"]), whole(customer["balance"])
	due, left := max(total+had, 0), min(total+had, 0)
	kind := "applied_to_invoice"
	if due > 0 && due < s.smallest {
		due, left, kind = 0, due, "invoice_too_small"
	}
	i["starting_balance"], i["ending_balance"], i["amount_due"], i["amount_remaining"] = had, left, due, due
	if left != had {
		s.moves(customer, left-had, kind, obj{"invoice": i["id"], "currency": i["currency"]})
	}
}

// moves puts a sum on the balance of a customer, or takes it off, and keeps that it did. Below zero is
// what the customer has.
func (s *Stripe) moves(customer obj, cents int64, kind string, says obj) obj {
	customer["balance"] = whole(customer["balance"]) + cents
	o := obj{"amount": cents, "created": s.unix(), "customer": customer["id"], "ending_balance": customer["balance"], "type": kind, "invoice": nil, "description": nil, "metadata": obj{}, "currency": customer["currency"]}
	maps.Copy(o, says)
	return s.make("cbtxn", "customer_balance_transaction", o)
}

func makeBalance(r request) (any, *refusal) {
	c, no := r.s.one("customer", r.id, "customer")
	if no != nil {
		return nil, no
	}
	if r.number("amount") == 0 || r.get("currency") == "" {
		return nil, bad("Missing required param: amount or currency.") // the words are made up
	}
	return r.s.moves(c, r.number("amount"), "adjustment", obj{"currency": r.get("currency"), "description": r.get("description"), "metadata": r.settings("metadata")}), nil
}

func listBalance(r request) (any, *refusal) {
	if _, no := r.s.one("customer", r.id, "customer"); no != nil {
		return nil, no
	}
	return r.page("customers/"+r.id+"/balance_transactions", r.s.all("customer_balance_transaction", func(o obj) bool { return o["customer"] == r.id }))
}

// bill is what an invoice says, whether it is made or only looked at.
func (s *Stripe) bill(sub obj, reason string, lines []obj) obj {
	total := int64(0)
	for _, one := range lines {
		total += whole(one["amount"])
	}
	asked, off := total, obj{} // which an invoice without a discount doesn't name here
	if d, _ := sub["_discount"].(obj); d != nil {
		if reason != "subscription_cycle" && reason != "upcoming" {
			s.t.Errorf("stripetest: a discount was only made for a whole month")
		}
		if len(lines) > 2 {
			s.t.Errorf("stripetest: a discount was only tried of an invoice with one or two lines, and not with %d", len(lines))
		}
		less := min(whole(d["amount"]), total)
		total, off["total_discount_amounts"] = total-less, []any{obj{"amount": less, "discount": d["id"]}}
		seen, given := int64(0), int64(0)
		for _, one := range lines { // each keeps its whole amount, and has its share
			seen += whole(one["amount"])
			share := (2*less*seen+asked)/max(2*asked, 1) - given // rounded so that all of them are the sum
			given += share
			one["discount_amounts"] = []any{obj{"amount": share, "discount": d["id"]}}
		}
	}
	had := whole(s.objects[text(sub["customer"])]["balance"])
	out := obj{"metadata": obj{}, "customer": sub["customer"], "billing_reason": reason, "currency": sub["currency"], "created": s.unix(), "total": total, "subtotal": asked, "starting_balance": had, "ending_balance": min(total+had, 0),
		"amount_due": max(total+had, 0), "amount_paid": int64(0), "amount_remaining": max(total+had, 0), "attempt_count": int64(0), "attempted": false, "next_payment_attempt": nil, "auto_advance": false,
		"period_start": sub["_from"], "period_end": s.unix(), "status": "draft",
		"parent": obj{"type": "subscription_details", "subscription_details": obj{"subscription": sub["id"], "metadata": sub["metadata"]}}, "lines": list("invoices/upcoming/lines", lines[:min(within, len(lines))], len(lines) > within)}
	maps.Copy(out, off)
	return out
}

type outcome int

const (
	paid outcome = iota
	refused
	asks // the bank wants a confirmation
)

// charges takes the sum of an open invoice. present says that the customer is there, and
// confirms what the bank asks.
func (s *Stripe) charges(i, card obj, present bool) outcome {
	sub, due := s.objects[text(i["_subscription"])], whole(i["amount_due"])
	i["attempted"] = true
	if due == 0 {
		s.isPaid(i, sub)
		return paid
	}
	pay, currency := s.objects[text(i["_payment"])], i["currency"]
	if pay == nil {
		pay = s.payment(due, currency, i["customer"])
		pay["_invoice"] = i["id"]
		i["_payment"] = pay["id"]
		s.make("inpay", "invoice_payment", obj{"invoice": i["id"], "amount_paid": nil, "amount_requested": due, "currency": currency, "status": "open", "is_default": true, "payment": obj{"type": "payment_intent", "payment_intent": pay["id"]}})
	}
	if card == nil { // no bank is asked, so the payment has no error of one
		pay["status"], pay["next_action"] = "requires_payment_method", nil
		s.tell("invoice.payment_failed", i)
		return refused
	}
	with, _ := card["_card"].(Card)
	if with == Asks && !present {
		pay["status"], pay["next_action"] = "requires_action", obj{"type": "use_stripe_sdk"}
		s.tell("invoice.payment_action_required", i)
		return asks
	}
	charge := s.charge(pay, card)
	charge["_invoice"] = i["id"]
	if _, no := refusals[with]; no {
		s.tell("invoice.payment_failed", i)
		return refused
	}
	pay["status"], pay["amount_received"], pay["last_payment_error"] = "succeeded", due, nil
	for _, one := range s.all("invoice_payment", func(o obj) bool { return o["invoice"] == i["id"] }) {
		one["status"], one["amount_paid"] = "paid", due
	}
	s.tell("payment_intent.succeeded", pay)
	s.isPaid(i, sub)
	if with == Disputed {
		s.dispute(charge)
	}
	return paid
}

// charge is one try to take the sum of a payment from a card. It is there also where the bank says no.
func (s *Stripe) charge(pay, card obj) obj {
	due := pay["amount"]
	charge := s.make("ch", "charge", obj{"amount": due, "amount_captured": due, "amount_refunded": int64(0), "refunded": false, "disputed": false, "paid": true, "status": "succeeded", "currency": pay["currency"], "customer": pay["customer"], "created": s.unix(),
		"payment_intent": pay["id"], "failure_code": nil, "payment_method": card["id"], "payment_method_details": obj{"type": card["type"]}})
	if card["card"] != nil {
		charge["payment_method_details"] = obj{"type": "card", "card": card["card"]}
	}
	pay["latest_charge"], pay["next_action"] = charge["id"], nil
	with, _ := card["_card"].(Card)
	if why, no := refusals[with]; no {
		charge["status"], charge["paid"], charge["amount_captured"], charge["failure_code"] = "failed", false, int64(0), why.code
		pay["status"], pay["last_payment_error"] = "requires_payment_method", obj{"type": "card_error", "code": why.code, "decline_code": why.decline, "message": why.message}
	}
	return charge
}

// payment is a sum that is to be taken from a customer.
func (s *Stripe) payment(due int64, currency, customer any) obj {
	return s.make("pi", "payment_intent", obj{"amount": due, "amount_received": int64(0), "currency": currency, "customer": customer, "latest_charge": nil, "last_payment_error": nil, "next_action": nil})
}

func (s *Stripe) isPaid(i, sub obj) {
	i["status"], i["amount_paid"], i["amount_remaining"], i["auto_advance"], i["next_payment_attempt"] = "paid", i["amount_due"], int64(0), false, nil
	if whole(i["amount_due"]) > 0 {
		i["attempt_count"] = max(whole(i["attempt_count"]), 1)
	}
	i["status_transitions"].(obj)["paid_at"] = s.unix()
	if then, ok := i["_then"].([]obj); ok { // what waited for this payment
		if sub["pending_update"] != nil {
			s.isFor(sub, then) // the phase of its schedule isn't moved along then (tried on 2026-12-28)
		} else {
			s.setItems(sub, then)
		}
		settings, _ := i["_settings"].(obj)
		mark(sub, settings)
		sub["pending_update"] = nil
	}
	s.owesNothing(sub)
	s.tell("invoice.paid", i)
	if i["billing_reason"] != "subscription_create" {
		s.tell("customer.subscription.updated", sub)
	}
}

// owesNothing has a subscription that was late be active again once nothing of it is open, and says
// whether it did. Its month stays as it is.
func (s *Stripe) owesNothing(sub obj) bool {
	if sub["status"] != "past_due" || len(s.all("invoice", func(o obj) bool { return o["_subscription"] == sub["id"] && o["status"] == "open" })) > 0 {
		return false
	}
	sub["status"] = "active"
	return true
}

func listInvoices(r request) (any, *refusal) {
	return r.ofCustomer("invoices", r.s.all("invoice", func(o obj) bool {
		return r.matches(o, "customer", "status") && (r.get("subscription") == "" || o["_subscription"] == r.get("subscription"))
	}))
}

func listLines(r request) (any, *refusal) {
	i, no := r.s.one("invoice", r.id, "invoice")
	if no != nil {
		return nil, no
	}
	all, _ := i["_lines"].([]obj)
	return r.page("invoices/"+r.id+"/lines", all)
}

func listItems(r request) (any, *refusal) {
	sub, no := r.s.one("subscription", r.get("subscription"), "subscription")
	if no != nil {
		return nil, no
	}
	return r.page("subscription_items", items(sub))
}

func listInvoicePayments(r request) (any, *refusal) {
	return r.page("invoice_payments", r.s.all("invoice_payment", func(o obj) bool {
		of, _ := o["payment"].(obj)
		pay := r.get("payment[payment_intent]")
		return r.matches(o, "invoice") && (pay == "" || of["payment_intent"] == pay)
	}))
}

// What waits for the next invoice: an invoice item, as Stripe calls it. Tried on 2026-12-25 with
// what a change left there with create_prorations. One made by hand has no proration.

// waiting are those of a subscription, the oldest first.
func (s *Stripe) waiting(sub obj) []obj {
	all := s.all("invoiceitem", func(o obj) bool { return o["invoice"] == nil && o["_subscription"] == sub["id"] })
	slices.Reverse(all)
	return all
}

// linesOf are the lines that they become.
func (s *Stripe) linesOf(waited []obj) (lines []obj) {
	for _, one := range waited {
		s.made++
		lines = append(lines, obj{"id": fmt.Sprintf("il_%014d", s.made), "object": "line_item", "livemode": false, "amount": one["amount"], "currency": one["currency"], "quantity": int64(1), "description": one["description"],
			"period": one["period"], "pricing": one["pricing"],
			"parent": obj{"type": "invoice_item_details", "invoice_item_details": obj{"invoice_item": one["id"], "proration": one["proration"], "subscription": one["_subscription"]}}})
	}
	return lines
}

// waits has the lines of a change wait for the next invoice.
func (s *Stripe) waits(sub obj, lines []obj) {
	for _, one := range lines {
		of := one["parent"].(obj)["subscription_item_details"].(obj)
		s.make("ii", "invoiceitem", obj{"amount": one["amount"], "currency": one["currency"], "customer": sub["customer"], "date": s.unix(), "description": one["description"], "invoice": nil, "period": one["period"], "pricing": one["pricing"], "proration": true, "proration_details": one["_credits"], "quantity": int64(1), "_subscription": sub["id"],
			"parent": obj{"type": "subscription_details", "subscription_details": obj{"subscription": sub["id"], "subscription_item": of["subscription_item"]}}})
	}
}

func listWaiting(r request) (any, *refusal) {
	return r.ofCustomer("invoiceitems", r.s.all("invoiceitem", func(o obj) bool {
		pending := r.get("pending")
		return r.matches(o, "customer") && (pending == "" || (pending == "true") == (o["invoice"] == nil))
	}))
}

func makeWaiting(r request) (any, *refusal) {
	sub, no := r.s.one("subscription", r.get("subscription"), "subscription")
	if no != nil {
		return nil, no
	}
	return r.s.make("ii", "invoiceitem", obj{"amount": r.number("amount"), "currency": r.get("currency"), "customer": sub["customer"], "date": r.s.unix(), "description": r.get("description"), "invoice": nil, "period": obj{"start": r.s.unix(), "end": r.s.unix()}, "pricing": nil, "proration": false, "quantity": int64(1),
		"_subscription": sub["id"], "parent": obj{"type": "subscription_details", "subscription_details": obj{"subscription": sub["id"]}}}), nil
}

func dropWaiting(r request) (any, *refusal) {
	one, no := r.s.one("invoiceitem", r.id, "invoiceitem")
	if no != nil {
		return nil, no
	}
	if one["invoice"] != nil {
		return nil, bad("This invoice item is on an invoice already, and can't be deleted.")
	}
	r.s.drop(one)
	return obj{"id": r.id, "object": "invoiceitem", "deleted": true}, nil
}

func changeInvoice(r request) (any, *refusal) {
	i, no := r.s.one("invoice", r.id, "invoice")
	if no != nil {
		return nil, no
	}
	r.marks(i)
	if r.form.Has("auto_advance") {
		if i["auto_advance"] = r.yes("auto_advance"); !r.yes("auto_advance") {
			i["next_payment_attempt"] = nil
		}
	}
	return i, nil
}

func payInvoice(r request) (any, *refusal) {
	i, no := r.s.one("invoice", r.id, "invoice")
	if no != nil {
		return nil, no
	}
	switch i["status"] {
	case "paid":
		return nil, bad("Invoice is already paid")
	case "void":
		return nil, bad("Voided invoices cannot be paid.")
	case "uncollectible":
		r.s.t.Errorf("stripetest: to pay an invoice that was given up was not tried")
	case "draft":
		r.s.t.Errorf("stripetest: to pay an invoice that is still a draft was not tried")
	}
	sub := r.s.objects[text(i["_subscription"])]
	if r.form.Has("payment_method") { // tried on 2026-12-25 with a card that was removed; the words are made up
		if one := r.s.objects[r.get("payment_method")]; one == nil || one["customer"] != nil {
			r.s.t.Errorf("stripetest: to pay with a card by its id was tried with one that was removed alone")
		}
		no := bad("The payment method that was given can't be used here.")
		no.param = "payment_method"
		return nil, no
	}
	card := r.s.cardOf(sub)
	if card == nil { // tried on 2026-12-25, and it counts as a try all the same; the words are made up
		i["attempt_count"] = max(whole(i["attempt_count"]), 1)
		no := refuse(400, "invalid_request_error", "missing", "There is no card to pay this with.")
		no.param = "card"
		return nil, no
	}
	switch r.s.charges(i, card, false) {
	case refused:
		return nil, declined(card)
	case asks:
		return nil, refuse(402, "card_error", "invoice_payment_intent_requires_action", "The invoice payment requires additional action.")
	}
	return i, nil
}

func declined(card obj) *refusal {
	with, _ := card["_card"].(Card)
	why := refusals[with]
	no := refuse(402, "card_error", why.code, why.message)
	no.decline = why.decline
	return no
}

func voidInvoice(r request) (any, *refusal) {
	i, no := r.s.one("invoice", r.id, "invoice")
	if no != nil {
		return nil, no
	}
	if i["status"] == "uncollectible" {
		r.s.t.Errorf("stripetest: to void an invoice that was given up was not tried")
	}
	if i["status"] != "open" {
		return nil, bad("You can only pass in open invoices. This invoice isn't open.")
	}
	r.s.voids(i)
	if sub := r.s.objects[text(i["_subscription"])]; has(i, "_then") && sub["pending_update"] != nil { // the change that waited for it is off
		sub["pending_update"] = nil
		r.s.tell("customer.subscription.updated", sub)
	}
	return i, nil
}

// giveUpInvoice is "uncollectible": Stripe asks for it no more. A month that is given up, or voided, has
// its subscription active at once, and it stays so (tried on 2026-12-27).
func giveUpInvoice(r request) (any, *refusal) {
	i, no := r.s.one("invoice", r.id, "invoice")
	if no != nil {
		return nil, no
	}
	if i["status"] != "open" {
		return nil, bad("You can only pass in open invoices. This invoice isn't open.")
	}
	if has(i, "_then") || whole(i["starting_balance"]) != whole(i["ending_balance"]) {
		r.s.t.Errorf("stripetest: only a month was given up of which a credit paid nothing")
	}
	i["status"], i["auto_advance"], i["next_payment_attempt"] = "uncollectible", false, nil
	i["status_transitions"].(obj)["marked_uncollectible_at"] = r.s.unix()
	r.s.tell("invoice.marked_uncollectible", i)
	r.s.isLateNoMore(i)
	return i, nil
}

// isLateNoMore is for an invoice that is asked for no more.
func (s *Stripe) isLateNoMore(i obj) {
	if sub := s.objects[text(i["_subscription"])]; sub != nil && s.owesNothing(sub) {
		s.tellFrom("customer.subscription.updated", sub, obj{"status": "past_due"})
	}
}

func (s *Stripe) voids(i obj) {
	i["status"], i["auto_advance"], i["next_payment_attempt"] = "void", false, nil
	i["status_transitions"].(obj)["voided_at"] = s.unix()
	if back := whole(i["starting_balance"]) - whole(i["ending_balance"]); back != 0 { // tried on 2026-12-25
		s.moves(s.objects[text(i["customer"])], back, "unapplied_from_invoice", obj{"invoice": i["id"], "currency": i["currency"]})
	}
	if pay := s.objects[text(i["_payment"])]; pay != nil {
		pay["status"], pay["next_action"] = "canceled", nil
		for _, one := range s.all("invoice_payment", func(o obj) bool { return o["invoice"] == i["id"] }) {
			one["status"] = "canceled"
		}
	}
	s.tell("invoice.voided", i)
	s.isLateNoMore(i)
}

// Discounts is somebody who works in Stripe and takes so much off each month of a subscription from the
// next one on. An invoice then says in "total" what is asked, and in its lines what it would cost without, and
// what is taken off (tried on 2026-12-27).
func (s *Stripe) Discounts(subscription string, cents int64) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	sub, no := s.one("subscription", subscription, "subscription")
	if no != nil {
		s.t.Fatalf("stripetest: there is no %q to take something off", subscription)
	}
	s.made++
	sub["_discount"] = obj{"id": fmt.Sprintf("di_%014d", s.made), "amount": cents}
	s.tell("customer.subscription.updated", sub)
}

// Paid back, and disputed.

// changeCustomer is also how somebody at Stripe gives a customer a credit: a balance below zero.
func changeCustomer(r request) (any, *refusal) {
	if r.form.Has("balance") {
		c, no := r.s.one("customer", r.id, "customer")
		if no != nil {
			return nil, no
		}
		r.s.moves(c, r.number("balance")-whole(c["balance"]), "adjustment", nil)
	}
	return changes("customer", "customer")(r)
}

func payBack(r request) (any, *refusal) {
	s := r.s
	pay := s.objects[r.get("payment_intent")]
	id := cmp.Or(r.get("charge"), text(pay["latest_charge"]))
	charge, no := s.one("charge", id, "charge")
	if no != nil {
		return nil, no
	}
	left, disputed := whole(charge["amount"])-whole(charge["amount_refunded"]), false
	// What is disputed has gone back already, by way of the bank. Once a dispute is won it is there
	// again, and is paid back as any other payment, though the charge still says "disputed".
	for _, d := range s.all("dispute", func(o obj) bool {
		return o["charge"] == id && o["status"] != "won" && !isInquiry(text(o["status"]))
	}) {
		left, disputed = max(left-whole(d["amount"]), 0), true
	}
	cents := left
	if r.form.Has("amount") {
		cents = r.number("amount")
	}
	switch {
	case disputed && (r.form.Has("amount") || left == 0):
		return nil, refuse(400, "invalid_request_error", "charge_disputed", "Charge "+id+" has been charged back; cannot issue a refund.")
	case left == 0:
		return nil, refuse(400, "invalid_request_error", "charge_already_refunded", "Charge "+id+" has already been refunded.")
	case cents > left || cents <= 0:
		return nil, bad("Refund amount is greater than unrefunded amount on charge")
	}
	o := s.make("re", "refund", obj{"amount": cents, "created": s.unix(), "status": "succeeded", "payment_intent": charge["payment_intent"], "charge": id, "currency": charge["currency"]})
	if marks := r.settings("metadata"); len(marks) > 0 {
		o["metadata"] = marks
	}
	if card := s.objects[text(charge["payment_method"])]; card != nil && card["_card"] == Slow { // the charge counts it all the same
		o["status"] = "pending"
	}
	charge["amount_refunded"] = whole(charge["amount_refunded"]) + cents
	charge["refunded"] = charge["amount_refunded"] == charge["amount"]
	s.tell("charge.refunded", charge)
	return o, nil
}

// winDispute is how a dispute is won in test mode. The charge says "disputed" for good all the same:
// only the dispute itself says that the sum came back.
func winDispute(r request) (any, *refusal) {
	if r.get("evidence[uncategorized_text]") != "winning_evidence" {
		return r.s.settleDispute(r.id, "lost")
	}
	return r.s.settleDispute(r.id, "won")
}

func (s *Stripe) settleDispute(id, how string) (any, *refusal) {
	d, no := s.one("dispute", id, "dispute")
	if no != nil {
		return nil, no
	}
	switch was := isInquiry(text(d["status"])); {
	case isInquiry(how): // it was one all along, and has taken nothing
		d["balance_transactions"] = []obj{}
	case was: // the bank takes the money now, and the dispute is as old as the inquiry
		d["balance_transactions"] = []obj{s.movement(d, -1, "dispute")}
	}
	// It comes back as a second movement, at the moment at which it is won, and the first stays.
	if moved, _ := d["balance_transactions"].([]obj); how == "won" && len(moved) == 1 {
		d["balance_transactions"] = append(slices.Clone(moved), s.movement(d, 1, "dispute_reversal"))
	}
	d["status"] = how
	if how == "won" || how == "lost" || how == "warning_closed" {
		s.tell("charge.dispute.closed", d)
	} else {
		s.tell("charge.dispute.updated", d)
	}
	return d, nil
}

// isInquiry says that a bank only asks about a payment. The charge says "disputed" all the same, and
// no money has moved. So the real Stripe answered on 2026-12-25.
func isInquiry(status string) bool { return strings.HasPrefix(status, "warning_") }

// movement is the money of a dispute that goes to the bank (-1) or comes back (1), and when. So the real
// Stripe answered on 2026-12-27.
func (s *Stripe) movement(d obj, way int64, category string) obj {
	s.made++
	return obj{"id": fmt.Sprintf("txn_%014d", s.made), "object": "balance_transaction", "amount": way * whole(d["amount"]), "created": s.unix(), "currency": d["currency"], "type": "adjustment", "reporting_category": category}
}

// dispute is opened over a payment now, for what there still is of it. The sum is not the one that was
// paid: it went to another currency and back.
func (s *Stripe) dispute(charge obj) {
	charge["disputed"] = true
	left := whole(charge["amount"]) - whole(charge["amount_refunded"])
	d := s.make("du", "dispute", obj{"amount": int64(math.Round(float64(left) * 0.96)), "created": s.unix(), "status": "needs_response", "reason": "fraudulent", "charge": charge["id"], "payment_intent": charge["payment_intent"], "currency": charge["currency"],
		"evidence_details": obj{"due_by": s.now.AddDate(0, 0, 9).Unix()}})
	d["balance_transactions"] = []obj{s.movement(d, -1, "dispute")}
	s.tell("charge.dispute.created", d)
}

// Disputes is somebody who goes to their bank now over a payment of before, by the id of its charge.
func (s *Stripe) Disputes(charge string) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	is := s.objects[charge]
	if is == nil || is["object"] != "charge" || is["paid"] != true || is["disputed"] == true {
		s.t.Fatalf("stripetest: %q is no payment that can be disputed", charge)
	}
	s.dispute(is)
}

// Decides is what the bank says of the last disputed payment of a customer: the status that the
// dispute has from then on, such as "won", "lost", "under_review", or "warning_needs_response" for one
// that is only an inquiry.
func (s *Stripe) Decides(customer, status string) {
	s.t.Helper()
	s.decides(customer, status, func(d obj) bool {
		charge := s.objects[text(d["charge"])]
		return charge != nil && charge["customer"] == customer
	})
}

// DecidesOf is what the bank says of the dispute over one payment, by the id of its charge.
func (s *Stripe) DecidesOf(charge, status string) {
	s.t.Helper()
	s.decides(charge, status, func(d obj) bool { return d["charge"] == charge })
}

func (s *Stripe) decides(whose, status string, is func(d obj) bool) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	all := s.all("dispute", is)
	if len(all) == 0 {
		s.t.Fatalf("stripetest: no payment of %q is disputed", whose)
	}
	if _, no := s.settleDispute(text(all[len(all)-1]["id"]), status); no != nil {
		s.t.Fatalf("stripetest: %v", no)
	}
}
