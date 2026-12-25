package stripetest

import (
	"cmp"
	"fmt"
	"math"
	"strings"
	"time"
)

// smallest is the smallest sum that Stripe takes, in cents. Less waits on the balance.
const smallest = 50

var routes map[string]route

func init() { // the routes ask for what asks for them
	routes = map[string]route{
		"GET products":                          {"active", func(r request) (any, *refusal) { return r.lists("product", "products", "active") }},
		"GET products/*":                        byID("product", "product"),
		"POST products":                         {"name tax_code metadata", makeProduct},
		"POST products/*":                       {"name active metadata", changes("product", "product")},
		"GET prices":                            byList("price", "prices", "active product"),
		"GET prices/*":                          byID("price", "price"),
		"POST prices":                           {"product currency unit_amount recurring[interval] recurring[interval_count] tax_behavior metadata", makePrice},
		"POST prices/*":                         {"active metadata", changes("price", "price")},
		"POST customers":                        {"email name metadata", makeCustomer},
		"GET customers":                         byList("customer", "customers", "email"),
		"GET customers/search":                  {"query", searchCustomers},
		"GET customers/*":                       byID("customer", "customer"),
		"POST customers/*":                      {"email name metadata", changes("customer", "customer")},
		"POST checkout/sessions":                {checkoutNames, makePage},
		"GET checkout/sessions":                 byList("checkout.session", "checkout/sessions", "customer status subscription"),
		"GET checkout/sessions/*":               byID("checkout.session", "checkout.session"),
		"POST checkout/sessions/*/expire":       {"", endPage},
		"GET subscriptions":                     {"customer status", listSubscriptions},
		"GET subscriptions/*":                   byID("subscription", "subscription"),
		"POST subscriptions/*":                  {changeNames("") + " payment_behavior cancel_at_period_end metadata", changeSubscription},
		"DELETE subscriptions/*":                {"prorate invoice_now", endSubscription},
		"POST subscription_schedules":           {"from_subscription", makeSchedule},
		"GET subscription_schedules/*":          byID("subscription_schedule", "subscription schedule"),
		"POST subscription_schedules/*":         {"end_behavior phases[][start_date] phases[][end_date] phases[][proration_behavior] phases[][items][][price] phases[][items][][quantity] phases[][duration][interval] phases[][duration][interval_count]", changeSchedule},
		"POST subscription_schedules/*/release": {"", release},
		"POST invoices/create_preview":          {"subscription " + changeNames("subscription_details"), preview},
		"GET invoices":                          {"customer subscription status", listInvoices},
		"GET invoices/*":                        byID("invoice", "invoice"),
		"POST invoices/*":                       {"auto_advance", changeInvoice},
		"POST invoices/*/pay":                   {"", payInvoice},
		"POST invoices/*/void":                  {"", voidInvoice},
		"GET invoice_payments":                  {"invoice payment[type] payment[payment_intent]", listInvoicePayments},
		"GET payment_intents/*":                 byID("payment_intent", "payment_intent"),
		"GET charges/*":                         byID("charge", "charge"),
		"GET payment_methods/*":                 byID("payment_method", "PaymentMethod"),
		"POST refunds":                          {"payment_intent charge amount", payBack},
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
	out := strings.Fields("items[][id] items[][price] items[][quantity] proration_behavior proration_date")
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

func (s *Stripe) setItems(sub obj, rows []obj) {
	sub["items"] = list("subscription_items?subscription="+text(sub["id"]), rows, false)
}

func items(sub obj) []obj {
	all, _ := sub["items"].(obj)
	rows, _ := all["data"].([]obj)
	return rows
}

func (s *Stripe) line(sub, row, price obj, cents int64, part bool, from, until time.Time) obj {
	s.made++
	return obj{"id": fmt.Sprintf("il_%014d", s.made), "object": "line_item", "livemode": false, "amount": cents, "currency": "usd", "quantity": int64(1), "description": "",
		"period": obj{"start": from.Unix(), "end": until.Unix()}, "pricing": obj{"type": "price_details", "price_details": obj{"price": price["id"], "product": price["product"]}},
		"parent": obj{"type": "subscription_item_details", "subscription_item_details": obj{"proration": part, "subscription": sub["id"], "subscription_item": row["id"]}}}
}

// invoice makes one that is open. What waits on the balance is on it.
func (s *Stripe) invoice(sub obj, reason string, lines []obj) obj {
	customer := s.objects[text(sub["customer"])]
	number := len(s.all("invoice", nil)) + 1
	i := s.make("in", "invoice", s.bill(sub, reason, lines))
	id := text(i["id"])
	i["number"], i["hosted_invoice_url"], i["invoice_pdf"] = fmt.Sprintf("MADEUP01-%04d", number), "https://invoice.example/i/"+id, "https://invoice.example/i/"+id+"/pdf"
	i["status"], i["status_transitions"] = "open", obj{"finalized_at": s.unix(), "paid_at": nil, "voided_at": nil}
	i["auto_advance"], i["_subscription"] = true, sub["id"]
	i["lines"] = list("invoices/"+id+"/lines", lines, false)
	if due := whole(i["amount_due"]); due < smallest {
		i["ending_balance"], i["amount_due"], i["amount_remaining"] = due, int64(0), int64(0)
	}
	customer["balance"] = i["ending_balance"]
	sub["latest_invoice"] = id
	return i
}

// bill is what an invoice says, whether it is made or only looked at.
func (s *Stripe) bill(sub obj, reason string, lines []obj) obj {
	total := int64(0)
	for _, one := range lines {
		total += whole(one["amount"])
	}
	had := whole(s.objects[text(sub["customer"])]["balance"])
	return obj{"customer": sub["customer"], "billing_reason": reason, "currency": "usd", "created": s.unix(), "total": total, "subtotal": total, "starting_balance": had, "ending_balance": int64(0),
		"amount_due": total + had, "amount_paid": int64(0), "amount_remaining": total + had, "attempt_count": int64(0), "attempted": false, "next_payment_attempt": nil, "auto_advance": false,
		"period_start": sub["_from"], "period_end": s.unix(), "status": "draft",
		"parent": obj{"type": "subscription_details", "subscription_details": obj{"subscription": sub["id"], "metadata": sub["metadata"]}}, "lines": list("invoices/upcoming/lines", lines, false)}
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
	pay := s.objects[text(i["_payment"])]
	if pay == nil {
		pay = s.make("pi", "payment_intent", obj{"amount": due, "amount_received": int64(0), "currency": "usd", "customer": i["customer"], "latest_charge": nil, "last_payment_error": nil, "next_action": nil, "_invoice": i["id"]})
		i["_payment"] = pay["id"]
		s.make("inpay", "invoice_payment", obj{"invoice": i["id"], "amount_paid": nil, "amount_requested": due, "currency": "usd", "status": "open", "is_default": true, "payment": obj{"type": "payment_intent", "payment_intent": pay["id"]}})
	}
	with, _ := card["_card"].(Card)
	if with == Asks && !present {
		pay["status"], pay["next_action"] = "requires_action", obj{"type": "use_stripe_sdk"}
		s.tell("invoice.payment_action_required", i)
		return asks
	}
	charge := s.make("ch", "charge", obj{"amount": due, "amount_captured": due, "amount_refunded": int64(0), "refunded": false, "disputed": false, "paid": true, "status": "succeeded", "currency": "usd", "customer": i["customer"],
		"payment_intent": pay["id"], "failure_code": nil, "payment_method_details": obj{"type": card["type"]}, "_invoice": i["id"]})
	if card["card"] != nil {
		charge["payment_method_details"] = obj{"type": "card", "card": card["card"]}
	}
	pay["latest_charge"], pay["next_action"] = charge["id"], nil
	if with == Refused {
		charge["status"], charge["paid"], charge["amount_captured"], charge["failure_code"] = "failed", false, int64(0), "card_declined"
		pay["status"], pay["last_payment_error"] = "requires_payment_method", obj{"type": "card_error", "code": "card_declined", "decline_code": "generic_decline", "message": "Your card was declined."}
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
		charge["disputed"] = true
		// The sum is not the one that was paid: it went to another currency and back.
		d := s.make("du", "dispute", obj{"amount": int64(math.Round(float64(due) * 0.96)), "status": "needs_response", "reason": "fraudulent", "charge": charge["id"], "payment_intent": pay["id"], "currency": "usd",
			"evidence_details": obj{"due_by": s.now.AddDate(0, 0, 9).Unix()}})
		s.tell("charge.dispute.created", d)
	}
	return paid
}

func (s *Stripe) isPaid(i, sub obj) {
	i["status"], i["amount_paid"], i["amount_remaining"], i["auto_advance"], i["next_payment_attempt"] = "paid", i["amount_due"], int64(0), false, nil
	if whole(i["amount_due"]) > 0 {
		i["attempt_count"] = max(whole(i["attempt_count"]), 1)
	}
	i["status_transitions"].(obj)["paid_at"] = s.unix()
	if then, ok := i["_then"].([]obj); ok { // what waited for this payment
		s.setItems(sub, then)
		sub["pending_update"] = nil
	}
	if sub["status"] == "past_due" && len(s.all("invoice", func(o obj) bool { return o["_subscription"] == sub["id"] && o["status"] == "open" })) == 0 {
		sub["status"] = "active"
	}
	s.tell("invoice.paid", i)
	if i["billing_reason"] != "subscription_create" {
		s.tell("customer.subscription.updated", sub)
	}
}

func listInvoices(r request) (any, *refusal) {
	return r.page("invoices", r.s.all("invoice", func(o obj) bool {
		return r.matches(o, "customer", "status") && (r.get("subscription") == "" || o["_subscription"] == r.get("subscription"))
	}))
}

func listInvoicePayments(r request) (any, *refusal) {
	return r.page("invoice_payments", r.s.all("invoice_payment", func(o obj) bool {
		of, _ := o["payment"].(obj)
		pay := r.get("payment[payment_intent]")
		return r.matches(o, "invoice") && (pay == "" || of["payment_intent"] == pay)
	}))
}

func changeInvoice(r request) (any, *refusal) {
	i, no := r.s.one("invoice", r.id, "invoice")
	if no != nil {
		return nil, no
	}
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
	case "draft":
		r.s.t.Errorf("stripetest: to pay an invoice that is still a draft was not tried")
	}
	sub := r.s.objects[text(i["_subscription"])]
	switch r.s.charges(i, r.s.objects[text(sub["default_payment_method"])], false) {
	case refused:
		return nil, declined()
	case asks:
		return nil, refuse(402, "card_error", "invoice_payment_intent_requires_action", "The invoice payment requires additional action.")
	}
	return i, nil
}

func declined() *refusal {
	no := refuse(402, "card_error", "card_declined", "Your card was declined.")
	no.decline = "generic_decline"
	return no
}

func voidInvoice(r request) (any, *refusal) {
	i, no := r.s.one("invoice", r.id, "invoice")
	if no != nil {
		return nil, no
	}
	if i["status"] != "open" {
		return nil, bad("You can only pass in open invoices. This invoice isn't open.")
	}
	r.s.voids(i)
	return i, nil
}

func (s *Stripe) voids(i obj) {
	i["status"], i["auto_advance"], i["next_payment_attempt"] = "void", false, nil
	i["status_transitions"].(obj)["voided_at"] = s.unix()
	if pay := s.objects[text(i["_payment"])]; pay != nil {
		pay["status"], pay["next_action"] = "canceled", nil
		for _, one := range s.all("invoice_payment", func(o obj) bool { return o["invoice"] == i["id"] }) {
			one["status"] = "canceled"
		}
	}
	s.tell("invoice.voided", i)
}

// Paid back, and disputed.

func payBack(r request) (any, *refusal) {
	s := r.s
	pay := s.objects[r.get("payment_intent")]
	id := cmp.Or(r.get("charge"), text(pay["latest_charge"]))
	charge, no := s.one("charge", id, "charge")
	if no != nil {
		return nil, no
	}
	left := whole(charge["amount"]) - whole(charge["amount_refunded"])
	cents := left
	if r.form.Has("amount") {
		cents = r.number("amount")
	}
	switch {
	case charge["disputed"] == true: // as Stripe documents it, not tried
		return nil, refuse(400, "invalid_request_error", "charge_disputed", "The charge has been charged back.")
	case left == 0:
		return nil, refuse(400, "invalid_request_error", "charge_already_refunded", "Charge "+id+" has already been refunded.")
	case cents > left || cents <= 0:
		return nil, bad("Refund amount is greater than unrefunded amount on charge")
	}
	o := s.make("re", "refund", obj{"amount": cents, "status": "succeeded", "payment_intent": charge["payment_intent"], "charge": id, "currency": "usd"})
	charge["amount_refunded"], charge["refunded"] = whole(charge["amount_refunded"])+cents, cents == left
	s.tell("charge.refunded", charge)
	return o, nil
}

// winDispute is how a dispute is won in test mode, as Stripe documents it, not tried.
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
	d["status"] = how
	s.tell("charge.dispute.closed", d)
	return d, nil
}
