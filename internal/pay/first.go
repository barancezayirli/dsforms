package pay

import "time"

// Shown is a sum as a page shows a price: "$1,234.50" and "$0", with the sign of the dollar,
// the euro and the pound, and the code behind any other currency as String has it.
func (m Money) Shown() string { panic("todo") }

// MaybeLater says that a sum that is due today may be taken with the next payment instead:
// what Stripe says of one that is less than twice the Smallest, and more than nothing.
func (m Money) MaybeLater() bool { panic("todo") }

// NextPayment is the first moment after now at which a month is paid: 10:00 UTC on a 1st, which
// is the 1st for whoever lives between Honolulu and Auckland.
func NextPayment(now time.Time) time.Time { panic("todo") }

// DaysLeft is what a price of so much a month costs at the first payment, from now until
// NextPayment. Stripe counts it as a share of one month that begins now, by the second: of 28
// days for somebody who comes on 31 January. Each price is rounded by itself.
func DaysLeft(monthly Money, now time.Time) Money { panic("todo") }
