package handler

import "strings"

// What plan_change.html and plan_down.html are given. internal/hosted makes them
// (Organization.PayPage, for whoever pays already).

// Unfit is one thing of an organization that a plan has no room for.
type Unfit struct {
	Icon, Says, Do string
	Open, To       string // the button and where it leads
}

// Stops is one thing that is less with what is chosen.
type Stops struct{ Icon, Head, Says string }

// ChangeData is the page of a bigger plan.
type ChangeData struct {
	PageData
	Stops          []Stops
	Plan           string // its name
	Action, Cancel string
	Every, Today   string
	Next, Card     string
	Extras         string   // those that are paid beside the plan, "" for none
	Notes          []string // what else is noted, and what becomes of it
	Offer          string   // signed: what this page named
	Pay            string   // the button, "" where there is none
	Said           string   // what the bank said, "" for nothing
	CardAction     string   // where "Use another card" sends
	Confirm        bool     // the bank wants the payment confirmed
	ConfirmBy      string   // until when
	Closed         bool     // Stripe couldn't say what it costs
	NoCard         bool     // there is no card to pay with: another one is the way on
}

// DownData is the page of a smaller plan, and of one of either size that has no room for what
// the organization has.
type DownData struct {
	PageData
	Plan           string
	Action, Cancel string
	Now, From      string // what is now, and the key of the row below: "From April 1"
	Then           string
	Notes          []string
	Offer          string
	On             string // the button
	Stops          []Stops
	Unfit          []Unfit
	Fits           string
}

// CardName says how somebody pays: "Visa ending in 4242", or "Link".
func CardName(kind, brand, last4 string) string {
	if kind != "card" {
		return titled(kind)
	}
	name, known := map[string]string{"amex": "American Express", "american_express": "American Express", "jcb": "JCB",
		"unionpay": "UnionPay", "diners": "Diners Club", "diners_club": "Diners Club", "eftpos_au": "eftpos"}[brand]
	if !known {
		name = titled(brand)
	}
	if name == "" {
		name = "Card"
	}
	if last4 == "" {
		return name
	}
	return name + " ending in " + last4
}

func titled(word string) string {
	if word == "" {
		return ""
	}
	return strings.ToUpper(word[:1]) + strings.ReplaceAll(word[1:], "_", " ")
}

// What plan_billing.html is given: payment and invoices (Organization.Billing).

// BillData is the page of payment and invoices.
type BillData struct {
	// Confirm leads to the payment that the bank wants confirmed, and ConfirmBy says until when.
	Confirm, ConfirmBy string
	Then               string // what is noted for the next 1st, where something else is
	Open               string // what is owed for a month that is unpaid
	KeepHidden         bool   // while a bigger plan isn't finished there is nothing to keep
	PageData
	Says string // under the heading: what is paid, or what the organization is on

	// Ends says that the plan was cancelled, "" where it goes on.
	Ends     string
	Changing string // a choice is still being confirmed

	// Nothing: no payment was ever asked for, and Plans leads to what is sold.
	Nothing  bool
	Plans    string // "" where there is a plan that is paid
	Away     bool   // the invoices can't be read now
	Invoices []BillRow
	Pager    Pagination
	URL      string // of the pages of the list, up to the number

	Paid                 bool // something is paid: then how, and the way out
	Card, Next, Receipts string
	SendToMe             bool
	Keeps                string // until when the plan is theirs, "" where it ends already
	Cancel               bool
	Ask                  Question
}

// BillRow is one invoice.
type BillRow struct{ Date, Sum, State, File string }

// FixData is what plan_fix.html is given: a payment that is missing (hosted.Organization.Fix).
type FixData struct {
	PageData
	Heading, Says string
	// Open and Card are what is owed and the card of the plan, "" where there is neither.
	Open, Card string
	// Press is the name of this page's press, so that two clicks ask the bank once.
	Press string
	// Pay says that there is something to pay, Same that the card there is can be tried
	// again, and Confirm that the bank wants it confirmed.
	Pay, Same, Confirm bool
	Next               []FixStep
}

// FixStep is one line of what happens next.
type FixStep struct{ Day, Says string }

// OwedNotice is what every page says while a payment is missing, with the way to put it right.
func OwedNotice(says, link, to string) map[string]any {
	return map[string]any{"Kind": "info", "Icon": "credit-card", "Text": says, "Link": to, "LinkText": link}
}

// SeePlans is what the button that leads to the plans says.
func (BillData) SeePlans() string { return SeePlans }

// Leaves is what the way out of the page is called. Where nothing else can be pressed it leads
// back: "Cancel" would be read there as cancelling the plan.
func (d ChangeData) Leaves() string {
	return leaves(d.Pay != "" || d.Said != "" && d.CardAction != "" || d.NoCard || d.Confirm || d.Closed)
}

// Leaves is the same of a page of a smaller plan that has no button to go on with.
func (d DownData) Leaves() string { return leaves(false) }

func leaves(somethingToPress bool) string {
	if somethingToPress {
		return "Cancel"
	}
	return "Back to the plan"
}
