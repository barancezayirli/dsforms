package handler

// What plan.html is given. internal/hosted makes it (Organization.Plan).

// PlanData is the page of an organization's plan.
type PlanData struct {
	PageData
	Name, Plan string // the organization's, set apart, and its plan's
	Has        string // the heading of what the plan has
	Agreed     string // what an exception changes, and until when; "" without one
	Near       string // how many messages are left, where few are
	Boxes      []map[string]any
	Again      string // when the counts start again, said over all the rows
	Rows       []PlanRow
	Lines      []PlanLine
	// Extras are what can be added beside the plan, for an owner where Stripe is set up.
	Extras []ExtraOffer
	Mail   string  // where "Ask us for more" leads; "" for who has no button
	Whom   []Piece // which owner to ask, for who has no button
	// Where Stripe is set up, for an owner: Sells has something to choose from, and Paid says
	// that a plan is paid, with the day of the next payment. Waits says that a payment isn't
	// confirmed yet, and WaitsLong that it has said so for a while.
	Sells, Paid, Waits, WaitsLong bool
	NextOn                        string
	Billing                       string // payment and invoices, "" where there is no way to it
	// Of a plan that was changed: where the payment that the bank wants confirmed is chosen
	// again, what is being confirmed, what is noted for the 1st and what takes that back.
	Confirm, ConfirmBy, Changing, Noted, Keep, Refused string
}

// PlanRow is one thing that is used up.
type PlanRow struct {
	Label, Says string // Says is "2 of 5", or a dash
	Known       bool   // the number could be read, so it has a bar
	Percent     int    // how full the bar is, never more than the row
	Over        bool   // the bar and the number stand out
	Note        string // under the bar
}

// Reads is what is read out beside a line, which a mark shows to who sees it.
func (l PlanLine) Reads() string {
	if l.In {
		return ": included"
	}
	return ": not included"
}

// Note is the word beside a line that an exception gave.
func (l PlanLine) Note() string {
	if l.Agreed {
		return "agreed"
	}
	return ""
}

// PlanLine is one thing that the plan has or has not.
type PlanLine struct {
	Text       string
	In, Agreed bool // Agreed: an exception gave it, beyond the plan and its extras
}

// SeePlans and AskUs are what the buttons of the plan's page say.
func (PlanData) SeePlans() string { return SeePlans }

// AskUs is said on the button that writes to us.
func (PlanData) AskUs() string { return askUs }
