// Package stripepay talks to Stripe, and is alone in knowing how.
package stripepay

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
)

// Address is where the real Stripe answers. Only the program itself names it: a test gives the
// address of its own Stripe (internal/stripepay/stripetest).
var Address = "https://api.stripe.com"

// Options is what a Client needs.
type Options struct {
	Key    string            // STRIPE_KEY
	Secret string            // STRIPE_WEBHOOK_SECRET
	URL    string            // Address, or that of a test
	Direct http.RoundTripper // instead of the network, nil for the network
	Now    func() time.Time  // nil for the clock
}

// Client asks Stripe. Each call ends within 10 seconds, whatever Stripe does, and with
// pay.ErrAway where it got no answer that can be read.
//
// What makes or changes something takes a key: whoever asks for the same once more, because
// an answer was lost or two clicks came, gives the same key, and it is done once.
type Client struct{}

// New is a Client, or an error where something is missing in what it needs.
func New(Options) (*Client, error) { panic("todo") }

// Catalogue is every product with a setting "formward", also those not on sale any more.
func (c *Client) Catalogue(ctx context.Context) ([]pay.Product, error) { panic("todo") }

// Customer is the id of an organization at Stripe. It is made where there is none.
func (c *Client) Customer(ctx context.Context, key, organization, email string) (string, error) {
	panic("todo")
}

// Checkout opens a payment page for the days left until the 1st. It can't be paid after it.
func (c *Client) Checkout(ctx context.Context, key string, order pay.Order) (pay.Page, error) {
	panic("todo")
}

// EndCheckout has a payment page paid no more, and says whether it was before.
func (c *Client) EndCheckout(ctx context.Context, page string) (pay.PageEnd, error) { panic("todo") }

// Subscription is how one stands.
func (c *Client) Subscription(ctx context.Context, id string) (pay.Subscription, error) {
	panic("todo")
}

// Subscriptions are all of a customer, and with "" all of ours there are, the ended ones too.
// Payments, Open, Next and Card are left out: Subscription has them.
func (c *Client) Subscriptions(ctx context.Context, customer string) ([]pay.Subscription, error) {
	panic("todo")
}

// Preview is what it costs to have these prices from now on.
func (c *Client) Preview(ctx context.Context, subscription string, prices []string) (pay.Preview, error) {
	panic("todo")
}

// Change has these prices hold from now on, for the sum that a Preview counted at a moment.
func (c *Client) Change(ctx context.Context, key, subscription string, prices []string, at time.Time) (pay.Result, error) {
	panic("todo")
}

// ChangeLater notes these prices for the next 1st, in the place of what was noted before.
func (c *Client) ChangeLater(ctx context.Context, key, subscription string, prices []string) error {
	panic("todo")
}

// CancelAtEnd notes the end for the next 1st, in the place of what was noted before.
func (c *Client) CancelAtEnd(ctx context.Context, key, subscription string) error { panic("todo") }

// KeepAsIs takes back whatever was noted.
func (c *Client) KeepAsIs(ctx context.Context, key, subscription string) error { panic("todo") }

// EndNow ends one at once, and closes what it still owes.
func (c *Client) EndNow(ctx context.Context, key, subscription string) error { panic("todo") }

// PayAgain has an open invoice tried once more, with the card of the plan.
func (c *Client) PayAgain(ctx context.Context, key, invoice string) (pay.Result, error) {
	panic("todo")
}

// StopTries has Stripe itself try an open invoice no more.
func (c *Client) StopTries(ctx context.Context, key, invoice string) error { panic("todo") }

// CardPage is Stripe's page where a customer changes the card, and can do nothing else.
func (c *Client) CardPage(ctx context.Context, customer, back string) (string, error) { panic("todo") }

// Invoices are all of a customer, the newest first.
func (c *Client) Invoices(ctx context.Context, customer string) ([]pay.Invoice, error) { panic("todo") }

// PayBack gives back all that was paid for an invoice.
func (c *Client) PayBack(ctx context.Context, key, invoice string) error { panic("todo") }

// Payer is the customer of a payment. The news of a dispute names the payment alone.
func (c *Client) Payer(ctx context.Context, payment string) (string, error) { panic("todo") }

// MostNews is how long news may be, in bytes. No more is read.
const MostNews = 1 << 20

// News reads what came to the address for news, with its header "Stripe-Signature".
func (c *Client) News(body io.Reader, signature string) (pay.News, error) { panic("todo") }
