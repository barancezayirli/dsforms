package pay

import "time"

// PaidTwice is how much of a payment is to be back, in all, where another subscription is paid
// for from a moment on: the share of its days that the two have in common, by the second, and
// rounded up to the cent. That is the whole sum where the other one was there from its first day
// on, and nothing where its days were over before.
func PaidTwice(p Payment, other time.Time) Money { panic("todo") }
