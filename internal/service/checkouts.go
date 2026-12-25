package service

import "time"

// Checkout is the one way to the payment page that is open for an organization. It is kept
// before Stripe is asked for a page, so that whoever asks again after a lost answer or a
// restart asks for the same one.
type Checkout struct {
	Key    string // of ours, with which the page is asked for
	By     string // the id of whoever asked for it
	Plan   string // the id of what is to be paid for, "" where it is extras alone
	Extras []string
	Prices []string // Stripe's, of the plan and the extras, as they were asked for
	// Page and URL are Stripe's, "" until it has answered. It can be paid until Until.
	Page, URL string
	Until     time.Time
	Since     time.Time
	// Back is when somebody first came back from it after paying, zero before.
	Back time.Time
}

// Checkout is what is kept for an organization, and the zero one where there is nothing.
func (m *Main) Checkout(organization string) (Checkout, error) { panic("todo") }

// KeepCheckout keeps one in the place of what was there.
func (m *Main) KeepCheckout(organization string, c Checkout) error { panic("todo") }

// CheckoutOver forgets the one with this key: it was paid, ended or ran out. Another one that
// is there by now stays.
func (m *Main) CheckoutOver(organization, key string) error { panic("todo") }
