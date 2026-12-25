package service

import (
	"time"

	"github.com/barancezayirli/formward/internal/pay"
)

// What has to outlive a stop, and a restore too: a second subscription that is being ended and
// paid back, in the table second_subscriptions, and which troubles with Stripe whoever runs the
// service was told of, in stripe_warnings. Neither is news of Stripe, and both are in a copy.

// Second is a subscription that an organization paid for beside another one.
type Second struct {
	Subscription, Customer, Organization string
	At                                   time.Time // when it was noted first
	Since                                time.Time // when another one began to be paid for the same days (pay.PaidTwice)
	PaidBack, Told                       bool
	Back                                 pay.Money // what came back, where PaidBack
}

// NoteSecond keeps that one is to be ended, before anything is done. Noted again it stays as it
// is, with what was done of it.
func (m *Main) NoteSecond(s Second) error { panic("todo") }

// Seconds are those that aren't both paid back and told of, the longest noted first.
func (m *Main) Seconds() ([]Second, error) { panic("todo") }

// SecondPaidBack says that it is ended and nothing is left to give back, and what came back in all:
// the email says it, also where that goes out later.
func (m *Main) SecondPaidBack(subscription string, back pay.Money) error { panic("todo") }

// SecondTold says that whoever runs the service knows of it.
func (m *Main) SecondTold(subscription string) error { panic("todo") }

// NoSecond takes the note back: the other one is gone, and this one stands.
func (m *Main) NoSecond(subscription string) error { panic("todo") }

// Warned says whether whoever runs the service was told of a trouble that isn't over.
func (m *Main) Warned(trouble string) (bool, error) { panic("todo") }

// NoteWarned says that they were told, and WarningOver that the trouble is over.
func (m *Main) NoteWarned(trouble string) error { panic("todo") }

func (m *Main) WarningOver(trouble string) error { panic("todo") }
