package handler

// What plan_extra.html is given, and how an extra stands in its row on the pages of the plan.
// internal/hosted makes them (extra.go).

// ExtraStop is the "Stop" of a row: where it sends, and what is asked first.
type ExtraStop struct {
	Action string
	Ask    Question
}

// ExtraData is the page on which an extra is added, or kept.
type ExtraData struct {
	PageData
	Extra          string // its name, and what it gives a month
	Action, Cancel string
	Every, Today   string
	Next, Card     string
	// New says that nothing is paid yet, so that the card is typed at Stripe's page. Pay is the
	// button, "" for none.
	New        bool
	Pay        string
	Offer      string // signed: what this page named
	Said       string // what stands in the way, or what the bank said
	Declined   bool   // the bank said no, and another card can be used
	CardAction string
	Confirm    bool // the bank wants the payment confirmed
	ConfirmBy  string
	KeepPlan   string // where "Keep my plan" sends, for a plan that ends
	Keep       string // where "Keep it" sends, for this extra that ends
	// Closed says that Stripe didn't answer: nothing is named of today. On a first payment
	// WasOpen says that somebody was led to a payment page before.
	NoCard          bool // there is no card to pay with: another one is the way on
	Closed, WasOpen bool
}

// Leaves is what the way out of the page is called, as on the page of a bigger plan.
func (d ExtraData) Leaves() string {
	return leaves(d.Pay != "" || d.KeepPlan != "" || d.Keep != "" || d.Declined || d.NoCard || d.Confirm || d.Closed && !d.New)
}
