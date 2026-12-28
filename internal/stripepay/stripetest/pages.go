package stripetest

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// What is sold.

func makeProduct(r request) (any, *refusal) {
	r.knowsTax()
	o := r.s.make("prod", "product", obj{"name": r.get("name"), "active": true, "tax_code": opt(r.get("tax_code")), "metadata": r.settings("metadata")})
	r.s.tell("product.created", o)
	return o, nil
}

// Taxed and Untaxed are what a product can be to Stripe's tax. Managed Payments sells the first,
// software for a business, and refuses the second, services in general (tried on 2026-12-28).
const (
	Taxed   = "txcd_10103001"
	Untaxed = "txcd_20030000"
)

// knowsTax fails the test where a product gets a tax code that was not tried.
func (r request) knowsTax() {
	if r.form.Has("tax_code") && !slices.Contains([]string{Taxed, Untaxed, "txcd_99999999", ""}, r.get("tax_code")) { // the third is goods in general
		r.s.t.Errorf("stripetest: the tax code %q was not tried with the real Stripe", r.get("tax_code"))
	}
}

// taxChanges refuses to have a product that Managed Payments has sold be one that it doesn't take:
// tried with none and with services in general. One that a payment page is open for, or that is only
// noted for the 1st, does change. What Stripe does then on that page, and at the turn, was not tried.
func (r request) taxChanges(product obj) *refusal {
	r.knowsTax()
	if r.get("tax_code") != Taxed && r.s.wasSold(product) {
		return bad("This product's tax code cannot be updated to a Managed Payments ineligible code because the product has already been used with Managed Payments.")
	}
	return nil
}

// wasSold says that a subscription has or had it: it is on an invoice.
func (s *Stripe) wasSold(product obj) bool {
	return len(s.all("invoice", func(i obj) bool {
		lines, _ := i["_lines"].([]obj)
		return slices.ContainsFunc(lines, func(line obj) bool {
			of, _ := line["pricing"].(obj)["price_details"].(obj)
			return of["product"] == product["id"]
		})
	})) > 0
}

// What Stripe says of a product that Managed Payments doesn't sell. Only the words up to the colon
// that is followed by "made up" are its own.
const (
	taxMissing    = "the product tax code is missing"
	taxIneligible = "this product tax code is ineligible for Managed Payments"
)

// managed refuses to sell what has this price by Managed Payments where its product has no tax code,
// or none that is right for it. where is what the words begin with. Its key is used up by that: mended,
// the product is refused under the same key for a day.
func (s *Stripe) managed(price obj, where string) *refusal {
	says := ""
	switch code, _ := s.objects[text(price["product"])]["tax_code"].(string); {
	case code == Taxed:
		return nil
	case whole(price["unit_amount"]) == 0:
		s.t.Errorf("stripetest: to sell what costs nothing without a right tax code was not tried")
		return nil
	case code == "":
		says = taxMissing
	default:
		says = taxIneligible
	}
	no := bad("%s%s: made up is what follows", where, says)
	no.tried = true
	return no
}

func makePrice(r request) (any, *refusal) {
	if _, no := r.s.one("product", r.get("product"), "product"); no != nil {
		return nil, no
	}
	o := r.s.make("price", "price", obj{"product": r.get("product"), "currency": r.get("currency"), "unit_amount": nil, "unit_amount_decimal": nil, "active": true, "type": "one_time", "recurring": nil,
		"billing_scheme": cmp.Or(r.get("billing_scheme"), "per_unit"), "tiers_mode": opt(r.get("tiers_mode")), "transform_quantity": nil,
		"tax_behavior": cmp.Or(r.get("tax_behavior"), "unspecified"), "metadata": r.settings("metadata")})
	if sum := cmp.Or(r.get("unit_amount_decimal"), r.get("unit_amount")); sum != "" {
		o["unit_amount_decimal"] = sum
		if cents, err := strconv.ParseInt(sum, 10, 64); err == nil { // there is no whole sum for parts of a cent
			o["unit_amount"] = cents
		}
	}
	if every := r.get("recurring[interval]"); every != "" {
		o["type"], o["recurring"] = "recurring", obj{"interval": every, "interval_count": max(r.number("recurring[interval_count]"), 1), "usage_type": cmp.Or(r.get("recurring[usage_type]"), "licensed")}
	}
	if by := r.number("transform_quantity[divide_by]"); by > 0 {
		o["transform_quantity"] = obj{"divide_by": by, "round": r.get("transform_quantity[round]")}
	}
	r.s.tell("price.created", o)
	return o, nil
}

// changes sets what is simply written down: a name, whether it is sold, its settings.
func changes(object, called string) func(r request) (any, *refusal) {
	return func(r request) (any, *refusal) {
		o, no := r.s.one(object, r.id, called)
		if no != nil {
			return nil, no
		}
		was := obj{}
		if r.form.Has("tax_code") {
			if no := r.taxChanges(o); no != nil {
				return nil, no
			}
			if now := opt(r.get("tax_code")); o["tax_code"] != now { // it names tax_details too, and what is in them wasn't kept
				was["tax_code"], o["tax_code"] = o["tax_code"], now
			}
		}
		for _, name := range []string{"name", "email"} {
			if r.form.Has(name) {
				o[name] = r.get(name)
			}
		}
		if r.form.Has("active") {
			o["active"] = r.yes("active")
		}
		had, _ := o["metadata"].(obj)
		before := obj{}
		for k, v := range r.settings("metadata") {
			if had[k] != v {
				before[k] = had[k] // null where it is new
			}
		}
		r.marks(o)
		if len(before) > 0 {
			was["metadata"] = before
		}
		if len(was) == 0 {
			was = nil
		}
		r.s.tellFrom(object+".updated", o, was)
		return o, nil
	}
}

// The customer.

func makeCustomer(r request) (any, *refusal) {
	o := r.s.make("cus", "customer", obj{"email": opt(r.get("email")), "name": opt(r.get("name")), "metadata": r.settings("metadata"), "balance": int64(0),
		"invoice_settings": obj{"default_payment_method": nil}, "_made": r.s.unix()})
	r.s.tell("customer.created", o)
	return o, nil
}

var bySetting = regexp.MustCompile(`^metadata\['([^']+)'\]:'([^']*)'$`)

// searchCustomers doesn't find what was made in the last minute, as Stripe says of its search.
func searchCustomers(r request) (any, *refusal) {
	m := bySetting.FindStringSubmatch(strings.ReplaceAll(r.get("query"), `"`, "'"))
	if m == nil {
		r.s.t.Errorf("stripetest: a search for %q was not tried with the real Stripe", r.get("query"))
		return nil, bad("Invalid query")
	}
	found := r.s.all("customer", func(o obj) bool {
		settings, _ := o["metadata"].(obj)
		return o["deleted"] != true && settings[m[1]] == m[2] && r.s.unix()-whole(o["_made"]) >= 60
	})
	return obj{"object": "search_result", "data": found, "has_more": false, "url": "/v1/customers/search"}, nil
}

// The payment page.

// pagesFor refuses a customer that never was, and one that was deleted, for the list of the pages
// as for a new one. That is unlike ofCustomer (planning/research/phase-3-stripe.md, 2026-12-25).
func (r request) pagesFor(customer string) *refusal {
	c, no := r.s.one("customer", customer, "customer")
	if no == nil && c["deleted"] == true {
		no = missing("customer", customer)
	}
	if no != nil {
		no.status, no.param = 400, "customer"
	}
	return no
}

func listPages(r request) (any, *refusal) {
	if customer := r.get("customer"); customer != "" {
		if no := r.pagesFor(customer); no != nil {
			return nil, no
		}
	}
	return r.lists("checkout.session", "checkout/sessions", "customer", "status", "subscription")
}

func makePage(r request) (any, *refusal) {
	s := r.s
	if no := r.pagesFor(r.get("customer")); no != nil {
		return nil, no
	}
	var prices []string
	const anchor = "subscription_data[billing_cycle_anchor_config]"
	past := func(from time.Time) time.Duration { // what isn't said of the hour is as it was at the sign-up
		minute, second := int64(from.Minute()), int64(from.Second())
		if r.form.Has(anchor + "[minute]") {
			minute = r.number(anchor + "[minute]")
		}
		if r.form.Has(anchor + "[second]") {
			second = r.number(anchor + "[second]")
		}
		return time.Duration(minute)*time.Minute + time.Duration(second)*time.Second
	}
	total, currency := int64(0), ""
	for n, row := range r.rows("line_items") {
		price, no := s.one("price", row["price"], "price")
		if no != nil {
			no.status, no.param = 400, fmt.Sprintf("line_items[%d][price]", n)
			return nil, no
		}
		if price["active"] != true || s.objects[text(price["product"])]["active"] != true {
			return nil, bad("The price specified is inactive. This field only accepts active prices.")
		}
		if whole(price["unit_amount"]) == 0 {
			s.t.Errorf("stripetest: a payment page was not tried with what costs nothing")
		}
		if no := s.managed(price, ""); no != nil {
			return nil, no
		}
		prices = append(prices, row["price"])
		if price["unit_amount"] == nil || price["recurring"] == nil || price["transform_quantity"] != nil || currency != "" && price["currency"] != currency {
			s.t.Errorf("stripetest: a payment page was only tried with whole sums for each month, in one currency")
		}
		currency = text(price["currency"])
		total += first(whole(price["unit_amount"]), s.now, turn(s.now, past(s.now)))
	}
	if r.get("mode") != "subscription" || !r.yes("managed_payments[enabled]") || r.get(anchor+"[day_of_month]") != "1" || r.get(anchor+"[hour]") != "10" || r.get("subscription_data[proration_behavior]") != "create_prorations" {
		s.t.Errorf("stripetest: a payment page is for a subscription with Stripe as the seller, from the 1st at 10:00 UTC, for the days left. Asked was %v", r.form)
	}
	until := s.now.Add(24 * time.Hour)
	if r.form.Has("expires_at") {
		if until = time.Unix(r.number("expires_at"), 0); until.Before(s.now.Add(30 * time.Minute)) {
			return nil, bad("The `expires_at` timestamp must be at least 30 minutes from Checkout Session creation.")
		}
	}
	o := s.make("cs_test", "checkout.session", obj{"mode": "subscription", "status": "open", "payment_status": "unpaid", "customer": r.get("customer"), "subscription": nil, "invoice": nil,
		"client_reference_id": opt(r.get("client_reference_id")), "metadata": r.settings("metadata"), "amount_total": total, "amount_subtotal": total, "currency": currency,
		"expires_at": until.Unix(), "created": s.unix(), "success_url": r.get("success_url"), "cancel_url": r.get("cancel_url"), "managed_payments": obj{"enabled": true},
		"_prices": prices, "_settings": r.settings("subscription_data[metadata]"), "_opened": s.now, "_past": past})
	o["url"] = s.place("pay", "/c/"+text(o["id"]))
	return o, nil
}

func endPage(r request) (any, *refusal) {
	o, no := r.s.one("checkout.session", r.id, "checkout.session")
	if no != nil {
		return nil, no
	}
	if o["status"] != "open" {
		return nil, bad("Only Checkout Sessions with a status in [\"open\"] can be expired. This Checkout Session has a status of `%s`.", o["status"])
	}
	r.s.runsOut(o)
	return o, nil
}

func (s *Stripe) runsOut(o obj) {
	o["status"], o["url"] = "expired", nil
	s.tell("checkout.session.expired", o)
}

// Pays is a customer who pays: at the address of a payment page, or at that of an open invoice.
// There the card "" is the one the plan is paid with, and the bank gets the confirmation that
// it waits for. A card that is typed there pays this invoice alone, and the plan keeps its own.
func (s *Stripe) Pays(at string, with Card) error {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.objects[at[strings.LastIndex(at, "/")+1:]]
	switch {
	case o != nil && o["object"] == "checkout.session":
		return s.paysPage(o, with)
	case o != nil && o["object"] == "invoice":
		return s.paysInvoice(o, with)
	}
	s.t.Fatalf("stripetest: %q is no page to pay at", at)
	return nil
}

func (s *Stripe) paysPage(o obj, with Card) error {
	if o["status"] != "open" {
		return fmt.Errorf("the payment page is %s", o["status"])
	}
	if _, no := refusals[with]; no {
		return ErrRefused
	}
	// One that was opened before the 1st is for the whole new month after it.
	past := o["_past"].(func(time.Time) time.Duration)(s.now)
	from, next := s.now, turn(s.now, past)
	if s.now.Sub(next.AddDate(0, -1, 0)) < s.now.Sub(o["_opened"].(time.Time)) {
		from = next.AddDate(0, -1, 0)
	}
	customer := text(o["customer"])
	card := s.keeps(customer, with)
	sub := s.make("sub", "subscription", obj{"status": "active", "customer": customer, "metadata": o["_settings"], "cancel_at_period_end": false, "cancel_at": nil, "canceled_at": nil, "ended_at": nil,
		"billing_cycle_anchor": next.Unix(), "created": s.unix(), "start_date": from.Unix(), "currency": o["currency"], "default_payment_method": card["id"], "latest_invoice": nil, "schedule": nil,
		"collection_method": "charge_automatically", "pending_update": nil, "managed_payments": obj{"enabled": true}, "_from": from.Unix(), "_until": next.Unix()})
	var rows, lines []obj
	prices, _ := o["_prices"].([]string)
	for _, price := range prices {
		if s.managed(s.objects[price], "") != nil {
			s.t.Errorf("stripetest: to pay on a page for a product whose tax code was changed since was not tried")
		}
		row := s.item(sub, price)
		rows = append(rows, row)
		p := s.objects[price]
		line := s.line(sub, row, p, first(whole(p["unit_amount"]), from, next), true, from, next)
		if line["description"] = "Time on " + s.called(p) + " after " + from.Format("02 Jan 2006"); from.Before(s.now) {
			line["description"] = "Time on " + s.called(p) + " from " + from.Format("02 Jan 2006") + " until " + next.Format("02 Jan 2006")
		}
		row["_paid"] = line
		lines = append(lines, line)
	}
	s.setItems(sub, rows)
	i := s.invoice(sub, "subscription_create", lines)
	i["period_start"], i["period_end"] = min(s.unix(), from.Unix()), min(s.unix(), from.Unix())
	s.charges(i, card, true)
	i["attempt_count"] = int64(0)
	o["status"], o["payment_status"], o["subscription"], o["invoice"], o["url"] = "complete", "paid", sub["id"], i["id"], nil
	o["amount_total"], o["amount_subtotal"] = i["total"], i["total"]
	s.tell("customer.subscription.created", sub)
	s.tell("checkout.session.completed", o)
	return nil
}

func (s *Stripe) paysInvoice(i obj, with Card) error {
	if i["status"] != "open" {
		return fmt.Errorf("the invoice is %s", i["status"])
	}
	sub := s.objects[text(i["_subscription"])]
	card := s.cardOf(sub)
	if with != "" {
		card = s.keeps(text(sub["customer"]), with)
	}
	if s.charges(i, card, true) != paid {
		return ErrRefused
	}
	return nil
}

// keeps is a new way of paying of a customer.
func (s *Stripe) keeps(customer string, with Card) obj {
	o := obj{"type": "card", "customer": customer, "card": obj{"brand": "visa", "last4": string(with)}, "_card": with}
	if with == ByLink || with == PoorLink {
		o["type"] = "link"
		delete(o, "card")
	}
	return s.make("pm", "payment_method", o)
}

// Picks is a customer on Stripe's page of their card. It types a new one, chooses it for the
// plan and saves. On the short form of that page (payment_method_update) it is the
// customer's from then on, and the plan keeps the one it is paid with.
func (s *Stripe) Picks(at string, with Card) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	o, customer := s.cardPage(at)
	was := customer["invoice_settings"]
	card := s.chooses(customer, with)
	if o["_short"] != true {
		for _, sub := range s.all("subscription", func(sub obj) bool { return sub["customer"] == customer["id"] && sub["status"] != "canceled" }) {
			sub["default_payment_method"] = card["id"]
			s.tell("customer.subscription.updated", sub)
		}
	}
	s.tellFrom("customer.updated", customer, obj{"invoice_settings": was})
}

// Chooses is a customer who has a new card for whatever has none of its own. Each of their plans keeps
// the one it is paid with.
func (s *Stripe) Chooses(customer string, with Card) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	was := s.objects[customer]["invoice_settings"]
	s.chooses(s.objects[customer], with)
	s.tellFrom("customer.updated", s.objects[customer], obj{"invoice_settings": was})
}

func (s *Stripe) chooses(customer obj, with Card) obj {
	card := s.keeps(text(customer["id"]), with)
	s.tell("payment_method.attached", card)
	customer["invoice_settings"] = obj{"default_payment_method": card["id"]}
	return card
}

// theirs is the card that a customer has chosen, nil for none.
func (s *Stripe) theirs(customer any) obj {
	settings, _ := s.objects[text(customer)]["invoice_settings"].(obj)
	return s.objects[text(settings["default_payment_method"])]
}

// Detaches takes the cards of a customer away, and stays in the moment after it: the subscription
// goes on naming the one it was paid with, digits and all, and only the card itself says that it
// is nobody's any more. Nothing is told yet. Removes ends the moment.
func (s *Stripe) Detaches(customer string) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.detaches(customer)
}

func (s *Stripe) detaches(customer string) {
	s.objects[customer]["invoice_settings"] = obj{"default_payment_method": nil}
	for _, card := range s.all("payment_method", func(o obj) bool { return o["customer"] == customer }) {
		card["customer"] = nil
	}
}

// Removes takes the cards of a customer away, and off what is paid with them, with the news of
// both, as it was over a turn on 2026-12-25, and with the customer's own where they had chosen one
// (tried on 2026-12-28).
func (s *Stripe) Removes(customer string) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	alone, was := s.theirs(customer), s.objects[customer]["invoice_settings"]
	s.detaches(customer)
	for _, sub := range s.all("subscription", func(sub obj) bool { return sub["customer"] == customer && sub["status"] != "canceled" }) {
		if card := s.unnames(sub); card != nil && alone != nil && card["id"] == alone["id"] {
			alone = nil
		}
	}
	if alone != nil {
		s.tell("payment_method.detached", alone)
	}
	s.tellsChoice(customer, was)
}

// tellsChoice tells that the card a customer had chosen is not that any more, where they had one.
func (s *Stripe) tellsChoice(customer string, was any) {
	if before, _ := was.(obj); before["default_payment_method"] != nil && s.theirs(customer) == nil {
		s.tellFrom("customer.updated", s.objects[customer], obj{"invoice_settings": was})
	}
}

// DetachesOwn is Detaches for the card alone that a subscription names. Another one of the customer's stays.
func (s *Stripe) DetachesOwn(subscription string) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.detachesOwn(s.objects[subscription])
}

func (s *Stripe) detachesOwn(sub obj) {
	card := s.objects[text(sub["default_payment_method"])]
	if card == nil {
		s.t.Fatal("stripetest: the subscription names no card that could be taken away")
	}
	if theirs := s.theirs(sub["customer"]); theirs != nil && theirs["id"] == card["id"] {
		s.objects[text(sub["customer"])]["invoice_settings"] = obj{"default_payment_method": nil}
	}
	card["customer"] = nil
}

// RemovesOwn is Removes for that card alone.
func (s *Stripe) RemovesOwn(subscription string) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	sub := s.objects[subscription]
	was := s.objects[text(sub["customer"])]["invoice_settings"]
	s.detachesOwn(sub)
	s.unnames(sub)
	s.tellsChoice(text(sub["customer"]), was)
}

// unnames takes a card that was removed off a subscription, with the news of both. nil for none.
func (s *Stripe) unnames(sub obj) obj {
	card := s.objects[text(sub["default_payment_method"])]
	if card == nil {
		return nil
	}
	sub["default_payment_method"] = nil
	s.tell("payment_method.detached", card)
	s.tell("customer.subscription.updated", sub)
	return card
}

// cardOf is what a subscription is paid with: its own card, else the one that the customer has chosen.
// One that was removed is nobody's, and counts in neither place.
func (s *Stripe) cardOf(sub obj) obj {
	for _, card := range []obj{s.objects[text(sub["default_payment_method"])], s.theirs(sub["customer"])} {
		if card != nil && card["customer"] != nil {
			return card
		}
	}
	return nil
}

// Adds is a customer who types a new card on that page and leaves. It is among theirs then, and
// the plan is paid with the one it was paid with: nothing about it is told.
func (s *Stripe) Adds(at string, with Card) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	_, customer := s.cardPage(at)
	s.keeps(text(customer["id"]), with)
}

// cardPage is a page of a customer's card, and whose it is.
func (s *Stripe) cardPage(at string) (page, customer obj) {
	s.t.Helper()
	o := s.objects[at[strings.LastIndex(at, "/")+1:]]
	if o == nil || o["object"] != "billing_portal.session" {
		s.t.Fatalf("stripetest: %q is no page of a customer's card", at)
	}
	return o, s.objects[text(o["customer"])]
}

// The page of the card.

func makePortal(r request) (any, *refusal) {
	may := obj{}
	for _, one := range []string{"payment_method_update", "invoice_history", "customer_update", "subscription_cancel", "subscription_update"} {
		may[one] = obj{"enabled": r.yes("features[" + one + "][enabled]")}
	}
	return r.s.make("bpc", "billing_portal.configuration", obj{"active": true, "is_default": false, "features": may, "metadata": r.settings("metadata")}), nil
}

func openPortal(r request) (any, *refusal) {
	s := r.s
	c, no := s.one("customer", r.get("customer"), "customer")
	if no == nil && c["deleted"] == true { // as for a payment page (tried on 2026-12-27)
		no = missing("customer", r.get("customer"))
	}
	if no != nil {
		no.status, no.param = 400, "customer"
		return nil, no
	}
	by, no := s.one("billing_portal.configuration", r.get("configuration"), "configuration")
	if no != nil { // without one it is that of the account, which can pause and cancel
		s.t.Errorf("stripetest: the page of the card is opened with %q, and not with a setting of our own", r.get("configuration"))
		return nil, no
	}
	may, _ := by["features"].(obj)
	for name, want := range map[string]bool{"payment_method_update": true, "subscription_cancel": false, "subscription_update": false} {
		if may[name].(obj)["enabled"] != want {
			s.t.Errorf("stripetest: on the page of the card %s is %v, want %v", name, !want, want)
		}
	}
	o := s.make("bps", "billing_portal.session", obj{"customer": r.get("customer"), "configuration": by["id"], "return_url": opt(r.get("return_url")), "_short": r.form.Has("flow_data[type]")})
	o["url"] = s.place("card", "/p/"+text(o["id"]))
	return o, nil
}
