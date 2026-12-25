package pay

import "time"

// Standing is what an organization has by its subscription, as Stripe said when it was asked.
type Standing struct {
	Subscription, Customer string
	State                  State
	// Prices are those of the plan and the extras that count at Asked. There are none where the
	// subscription gives nothing.
	Prices []Price
	// NextAt is when something else begins that is noted already, and Next what counts from
	// then on: nothing where the subscription ends then. NextAt is zero where all goes on.
	Next   []Price
	NextAt time.Time
	// PaidUntil is Stripe's. What was paid goes on after it, until Stripe says otherwise.
	PaidUntil time.Time
	Failed    time.Time // since when a payment is missing, zero where none is
	Disputed  bool      // what is missing was paid, and the bank took it back until that is decided
	Card      Card
	Asked     time.Time // when Stripe was asked: of two, the one that was asked later counts
}

// Stands says what a subscription gives, when Stripe was asked about it at a moment.
//
// Stripe turns a month at 10:00 UTC of the 1st, and here it turns at 00:00: what is noted for
// the 1st begins ten hours before Stripe itself says so. Anything that is noted for another day
// begins at its own time. Once an end has come the State is Ended, whatever Stripe says.
//
// Late counts like Active. A change that waits for the bank counts for nothing. With a State
// that is Unsure nothing is known, neither that something counts nor that nothing does.
func Stands(s Subscription, asked time.Time) Standing { panic("todo") }
