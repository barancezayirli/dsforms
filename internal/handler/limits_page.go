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
	Rows       []PlanRow
	Lines      []PlanLine
	Mail       string  // where "Ask us for more" leads; "" for who has no button
	Whom       []Piece // which owner to ask, for who has no button
}

// PlanRow is one thing that is used up.
type PlanRow struct {
	Label, Says string // Says is "2 of 5", or a dash
	Known       bool   // the number could be read, so it has a bar
	Percent     int    // how full the bar is, never more than the row
	Over        bool   // the bar and the number stand out
	Note        string // under the bar
}

// PlanLine is one thing that the plan has or has not.
type PlanLine struct {
	Text       string
	In, Agreed bool // Agreed: an exception gave it, beyond the plan and its extras
}
