package stripepay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/stripe/stripe-go/v87"

	"github.com/barancezayirli/formward/internal/pay"
)

// mostAnswer is how much of one answer is read. A list of 100 is far below it.
const mostAnswer = 8 << 20

// guard stands between the library and the network: it reads each answer whole and up to a
// limit, and lets none through that isn't what Stripe answers. An empty object would
// otherwise be read as a list with nothing in it.
type guard struct{ next http.RoundTripper }

// noAnswer is why there is none. It keeps no text of what failed, except where that can't hold
// a header of the request.
type noAnswer struct{ why error }

func (n noAnswer) Error() string {
	if n.why == nil {
		return "no answer that can be read"
	}
	return "no answer that can be read: " + n.why.Error()
}

func (n noAnswer) Unwrap() error { return n.why }

func without(err error) noAnswer {
	var network *net.OpError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return noAnswer{context.DeadlineExceeded}
	case errors.Is(err, context.Canceled):
		return noAnswer{context.Canceled}
	case errors.As(err, &network):
		return noAnswer{network}
	}
	return noAnswer{}
}

func (g guard) RoundTrip(r *http.Request) (*http.Response, error) {
	// What was given up before it began isn't sent, whatever stands below.
	if err := r.Context().Err(); errors.Is(err, context.Canceled) {
		return nil, without(err)
	}
	// Only what asks is paced: money that goes back is not held up.
	if r.Method == http.MethodGet {
		if err := pay.Await(r.Context()); err != nil {
			return nil, without(err)
		}
	}
	res, err := g.next.RoundTrip(r)
	if err != nil {
		return nil, without(err)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, mostAnswer+1))
	if closed := res.Body.Close(); err == nil {
		err = closed
	}
	switch {
	case err != nil:
		return nil, without(err)
	case len(body) > mostAnswer, res.StatusCode >= 300 && res.StatusCode < 400:
		return nil, noAnswer{}
	case res.StatusCode < 300:
		var said struct {
			Object string `json:"object"`
		}
		if err := json.Unmarshal(body, &said); err != nil || said.Object == "" {
			return nil, noAnswer{}
		}
	}
	res.Body, res.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	return res, nil
}

// retryAfter is what an answer's Retry-After says in seconds, 0 where it says nothing that can
// be read.
func retryAfter(r *stripe.APIResponse) time.Duration {
	if r == nil {
		return 0
	}
	seconds, err := strconv.ParseUint(r.Header.Get("Retry-After"), 10, 16)
	if err != nil {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

// failed is what a call ends with where Stripe didn't do it. Of what Stripe says only the
// number of the answer is kept, or for a request that is wrong, or that names what Stripe
// hasn't got, the names of the field and of the code: its message can hold a part of the key.
func failed(ctx context.Context, what string, err error) error {
	if ours(err) { // said already, further in
		return err
	}
	var said *stripe.Error
	if errors.As(err, &said) {
		if said.HTTPStatusCode == http.StatusBadRequest && said.Type == stripe.ErrorTypeInvalidRequest {
			kind := pay.ErrRequest
			if said.Code == stripe.ErrorCodeResourceMissing { // something beside is gone, not our fault
				kind = fmt.Errorf("%w: %w", pay.ErrAway, pay.ErrBeside)
			}
			return fmt.Errorf("stripepay: %s: %w (field %s, code %s)", what, kind, named(said.Param), named(string(said.Code)))
		}
		if said.HTTPStatusCode == http.StatusTooManyRequests {
			return fmt.Errorf("stripepay: %s: %w: %w (answer %d)", what, pay.ErrAway, pay.Busy(retryAfter(said.LastResponse)), said.HTTPStatusCode)
		}
		return fmt.Errorf("stripepay: %s: %w (answer %d)", what, pay.ErrAway, said.HTTPStatusCode)
	}
	var none noAnswer
	if errors.As(err, &none) {
		return fmt.Errorf("stripepay: %s: %w: %w", what, pay.ErrAway, none)
	}
	if ended := ctx.Err(); ended != nil {
		return fmt.Errorf("stripepay: %s: %w: %w", what, pay.ErrAway, ended)
	}
	return fmt.Errorf("stripepay: %s: %w", what, pay.ErrAway)
}

// missing is failed for the request that asks for the thing a call is about: only there does
// "Stripe has no such thing" mean that it is gone.
func missing(ctx context.Context, what string, err error) error {
	var said *stripe.Error
	if errors.As(err, &said) && said.HTTPStatusCode == http.StatusNotFound && said.Code == stripe.ErrorCodeResourceMissing {
		return fmt.Errorf("stripepay: %s: %w (answer %d)", what, pay.ErrMissing, said.HTTPStatusCode)
	}
	return failed(ctx, what, err)
}

// ofCustomer is failed for a list of one customer. Stripe refuses a customer that it never had
// as a wrong field "customer", not as a thing that is missing (seen at its test account on
// 2026-12-25; one that was deleted has an empty list).
func ofCustomer(ctx context.Context, what string, err error) error {
	var said *stripe.Error
	if errors.As(err, &said) && said.HTTPStatusCode == http.StatusBadRequest && said.Code == stripe.ErrorCodeResourceMissing &&
		said.Param == "customer" {
		return fmt.Errorf("stripepay: %s: %w (field customer, answer %d)", what, pay.ErrMissing, said.HTTPStatusCode)
	}
	return failed(ctx, what, err)
}

// ours says whether an error is in our own words already.
func ours(err error) bool {
	var paid pay.PaidAlready
	for _, kind := range []error{pay.ErrAway, pay.ErrMissing, pay.ErrRequest, pay.ErrChanged, pay.ErrNotActive, pay.ErrNothingToPay, pay.ErrUnclosed, pay.ErrNotYet} {
		if errors.Is(err, kind) {
			return true
		}
	}
	return errors.As(err, &paid)
}

// aName is what Stripe calls a field or a code, such as items[0][price]. Anything else it
// puts there is left out: it could be a part of what we sent.
var aName = regexp.MustCompile(`^[a-z_]{1,40}(\[([0-9]{1,3}|[a-z_]{1,40})\]){0,6}$`)

func named(name string) string {
	if len(name) > 80 || !aName.MatchString(name) || strings.Contains(name, "sk_") || strings.Contains(name, "rk_") || strings.Contains(name, "whsec") {
		return "not named"
	}
	return name
}

// declined says whether the bank said no, whatever its reason. Where it only wants the
// customer to confirm, that is another answer.
func declined(err error) bool {
	var e *stripe.Error
	return errors.As(err, &e) && e.HTTPStatusCode == http.StatusPaymentRequired && e.Type == stripe.ErrorTypeCard &&
		!strings.HasSuffix(string(e.Code), "_requires_action")
}

// withoutCard says whether a change of a subscription failed for want of a card: Stripe says
// that something is missing and names no field (tried at the test account on 2026-12-25).
func withoutCard(err error) bool {
	var e *stripe.Error
	return errors.As(err, &e) && e.HTTPStatusCode == http.StatusBadRequest && e.Type == stripe.ErrorTypeInvalidRequest &&
		e.Code == stripe.ErrorCodeResourceMissing && e.Param == ""
}

// said says whether Stripe refused with this code.
func said(err error, codes ...string) bool {
	var e *stripe.Error
	if !errors.As(err, &e) {
		return false
	}
	for _, code := range codes {
		if string(e.Code) == code {
			return true
		}
	}
	return false
}

// repeated says whether an answer is one that Stripe kept from an earlier request with the
// same key.
func repeated(r *stripe.APIResponse) bool {
	return r != nil && strings.EqualFold(r.Header.Get("Idempotent-Replayed"), "true")
}

// errStale is a key that Stripe answers only with what it kept: a failure from before, or
// something that has changed since. Whoever asked looks again and takes another key.
var errStale = errors.New("stripe only repeats what it said before")

// stale says whether an error is Stripe's answer to the key, and not to what is asked now.
func stale(err error) bool {
	var e *stripe.Error
	if !errors.As(err, &e) {
		return errors.Is(err, errStale)
	}
	// A refusal that is repeated says nothing of what is there by now.
	return e.Type == stripe.ErrorTypeIdempotency || (e.HTTPStatusCode >= 500 || refusal(e)) && repeated(e.LastResponse)
}

// refusal says whether Stripe says that the request itself is wrong: nothing was made.
func refusal(e *stripe.Error) bool {
	return e.HTTPStatusCode == http.StatusBadRequest && e.Type == stripe.ErrorTypeInvalidRequest
}

// sale is what a sale ends with: out is what failed made of it, and selling the request of it that
// has a price hold. Where that was refused without a word of why, the refusal of a price that
// isn't sold and of one that is held already look the same, so hold says whether what was wanted
// is there. Only where it isn't, is it not sold. Where that can't be asked, nothing is known.
func sale(selling, out error, hold func() (bool, error)) (bool, error) {
	var e *stripe.Error
	if !errors.As(selling, &e) || !refusal(e) || e.Code != "" || e.Param != "" {
		return false, out
	}
	held, err := hold()
	switch {
	case err != nil:
		return false, fmt.Errorf("%w: %w", pay.ErrUnconfirmed, out)
	case held:
		return true, nil
	}
	return false, fmt.Errorf("%w: %w", out, pay.ErrNotSold)
}

// keys is how many keys are made of one, for what Stripe keeps.
const keys = 8

// eachKey has do look and ask with a key made of this one, and once more with another where
// Stripe only repeats itself. A failure that is new is never asked again here: whether it was
// done isn't known.
func eachKey(key string, do func(key string) error) error {
	var err error
	for n := range keys {
		if err = do(key + "/" + strconv.Itoa(n)); !stale(err) {
			break
		}
	}
	return err
}

// inTurn asks, and waits while Stripe is still working on another request with the same key.
func inTurn(ctx context.Context, ask func() error) error {
	for {
		err := ask()
		if !said(err, string(stripe.ErrorCodeIdempotencyKeyInUse)) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// madeNothing says that Stripe answered a request with a refusal by which it made nothing. A key
// that is in use and too many requests are none: the one that holds the key may be taken.
func madeNothing(err error) bool {
	var said *stripe.Error
	return errors.As(err, &said) && said.HTTPStatusCode >= 400 && said.HTTPStatusCode < 500 &&
		said.HTTPStatusCode != http.StatusConflict && said.HTTPStatusCode != http.StatusTooManyRequests
}
