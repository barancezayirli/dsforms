package pay_test

import (
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
)

// The turn that a choice is for, and the hours of a 1st in which the month has begun here and
// not at Stripe.
func TestTheTurnOfAChoice(t *testing.T) { // PAY-R9, design E22
	t.Parallel()
	at := func(m time.Month, d, h int) time.Time { return time.Date(2027, m, d, h, 0, 0, 0, time.UTC) }
	for name, c := range map[string]struct {
		paidUntil, now, turn time.Time
		turning              bool
	}{
		"in the month":               {at(4, 1, 10), at(3, 20, 12), at(4, 1, 10), false},
		"the first hours of the 1st": {at(4, 1, 10), at(4, 1, 0), at(4, 1, 10), true},
		"the news of it was lost":    {at(4, 1, 10), at(4, 2, 12), at(5, 1, 10), false},
		"nothing paid":               {time.Time{}, at(3, 20, 12), at(4, 1, 10), false},
		"a month begins later":       {at(6, 1, 10), at(3, 20, 12), at(6, 1, 10), false},
	} {
		turn := pay.Standing{PaidUntil: c.paidUntil}.Turn(c.now)
		if turning := pay.Turning(turn, c.now); !turn.Equal(c.turn) || turning != c.turning {
			t.Errorf("%s: the turn is %v and turning %v, want %v and %v", name, turn, turning, c.turn, c.turning)
		}
	}
}
