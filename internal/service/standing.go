package service

import "github.com/barancezayirli/formward/internal/pay"

// Settle writes how the subscription of an organization stands, in one write: its plan, its
// extras and what comes next. It holds from the next question on, and the organization is to be
// looked at where its limits are others now. What is noted for later begins by the clock, with
// nobody writing anything.
//
// One that was asked for earlier than what is kept changes nothing: of two answers of Stripe
// the later asked one counts, whichever came first. One that is kept from a clock that was
// ahead gives way.
//
// Without a plan that is paid the organization is on the first one, also where whoever made it
// has another there. But a plan that was never paid, which was given by hand, stays.
//
// What can't be is refused, and nothing changes: a State that is Unsure, a product that isn't
// known here (ErrNotSold), two plans, or something that is paid with nothing in it.
func (m *Main) Settle(organization string, s pay.Standing) error { panic("todo") }

// Standing is what was settled last, with the id, product and sum of each price. It is the zero
// one, but for a Customer that is known, where nothing was ever paid.
func (m *Main) Standing(organization string) (pay.Standing, error) { panic("todo") }

// KeepCustomer keeps who an organization is at Stripe, before it has paid anything: without it
// nobody could be asked about before Stripe tells something. How it stands stays as it is.
func (m *Main) KeepCustomer(organization, customer string) error { panic("todo") }
