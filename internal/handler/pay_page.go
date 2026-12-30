package handler

import (
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// What plan_choose.html and plan_pay.html are given, and the words of them that depend on a
// number. internal/hosted makes them (Organization.ChoosePlan and PayPage).

// PlanCard is one plan on the page of the plans.
type PlanCard struct {
	ID, Name string
	Price    string // "" for one that was never sold
	Theirs   bool
	To       string // where its button leads; "" where there is nothing to press
	Down     bool   // the button is "Go down", else "Upgrade"
	Lines    []PlanLine
	// On the website, in the place of the two above: the free plan is begun with and another one
	// is chosen. Where that leads is Choose, for the free one too.
	Free   bool
	Choose string
}

// ForSale is what the page of the prices on the website shows. With no plan, nothing is sold.
type ForSale struct {
	Plans  []PlanCard
	Extras []ExtraOffer
	// OwnPrice is what a server of one's own costs: nothing, in the currency of the plans.
	OwnPrice string
}

// ExtraOffer is one extra that is sold.
type ExtraOffer struct {
	Icon                   string // of the sprite: an envelope where it gives emails
	ID, Name, Gives, Price string
	Emails                 bool   // it gives emails and nothing else, which has a sentence of its own
	Each                   string // what stands beside its name: "5,000 a month", "5 forms"
	// How it stands for the organization, in its row: Theirs says that they pay for it, On
	// that it goes on, and Until is the last day of one that ends.
	Theirs, On bool
	Until      string
	Add        string     // where "Add" leads, "" where nothing is added
	Stop       *ExtraStop // nil for no "Stop"
	Keep       string     // where "Keep it" sends, "" for no button
}

// ChooseData is the page of the plans.
type ChooseData struct {
	PageData
	Plans  []PlanCard
	Extras []ExtraOffer
	Left   bool // somebody came back without paying, and Stripe says that nothing was
	Again  bool // Stripe wasn't asked about that now: the page looks again
}

// ExtraPick is an extra with its box to tick, or, where the page can only be tried again,
// with what was ticked.
type ExtraPick struct {
	ExtraOffer
	Today  string
	Ticked bool
}

// PayData is the page before the payment page.
type PayData struct {
	PageData
	Stops              []Stops
	Plan               string // its name
	Action, Cancel     string
	Every, Today, Next string
	Extras             []ExtraPick
	Closed, WasOpen    bool // Stripe didn't open one; and somebody was led to one before
	Withdrawn          string
}

// Gives says what an extra adds: "5,000 emails".
func Gives(forms, users, messages, emails int) string {
	var all []string
	add := func(n int, one, many string) {
		if n > 0 {
			all = append(all, sender.Counted(n, one, many))
		}
	}
	add(forms, "form", "forms")
	add(users, "user", "users")
	add(messages, "submission", "submissions")
	add(emails, "email", "emails")
	return sqlfile.List(all)
}

// TodaySays is what is paid today, with why it is that. With later the sum may be taken with
// the next payment.
func TodaySays(sum string, later bool) string {
	if later {
		return sum + ", today or with the payment on the 1st"
	}
	return sum + ", for the days left this month"
}

// ExtraWithdrawn is said where an extra that somebody ticked is not sold any more.
const ExtraWithdrawn = "An extra that you ticked is not sold any more."

// CameIn says how many of the messages that waited are in the inbox now, "" for none.
func CameIn(messages int) string {
	switch {
	case messages <= 0:
		return ""
	case messages == 1:
		return "Your 1 waiting message is in the inbox."
	}
	return "Your " + sender.Count(messages) + " waiting messages are in the inbox."
}
