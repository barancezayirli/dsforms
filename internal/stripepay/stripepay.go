// Package stripepay talks to Stripe, and is alone in knowing how.
package stripepay

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/stripe/stripe-go/v87"
)

// Address is where the real Stripe answers. Only the program itself names it: a test gives the
// address of its own Stripe (internal/stripepay/stripetest).
const Address = "https://api.stripe.com"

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
type Client struct {
	sc     *stripe.Client
	secret *string // a pointer, so that a Client that is printed says none of it
	live   bool    // the key is of Stripe's live mode
	now    func() time.Time
}

// New is a Client, or an error where something is missing in what it needs.
func New(o Options) (*Client, error) {
	switch {
	case o.Key == "":
		return nil, errors.New("stripepay: there is no key")
	case o.Secret == "":
		return nil, errors.New("stripepay: there is no secret for the news")
	case o.URL == "":
		return nil, errors.New("stripepay: there is no address")
	}
	next := o.Direct
	if next == nil {
		next = http.DefaultTransport
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	// The library tries nothing again by itself, writes no log of its own and follows no
	// redirect: it would do the first past the ten seconds, and the second with what Stripe
	// says, which can hold a part of the key.
	backends := stripe.NewBackendsWithConfig(&stripe.BackendConfig{
		URL:               stripe.String(o.URL),
		HTTPClient:        &http.Client{Transport: guard{next}},
		MaxNetworkRetries: stripe.Int64(0),
		LeveledLogger:     &stripe.LeveledLogger{Level: stripe.LevelNull},
		EnableTelemetry:   stripe.Bool(false),
	})
	secret := o.Secret
	return &Client{sc: stripe.NewClient(o.Key, stripe.WithBackends(backends)), secret: &secret, live: liveKey(o.Key), now: now}, nil
}

// Real is the Client of the program, which asks the real Stripe. It alone names Address.
func Real(key, secret string) (*Client, error) {
	return New(Options{Key: key, Secret: secret, URL: Address})
}

// most is how long one call may take, whatever it asks of Stripe on its way.
const most = 10 * time.Second

func within(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, most)
}

// anID is what an id of Stripe looks like. Nothing else is put into an address.
var anID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
