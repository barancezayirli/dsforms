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
