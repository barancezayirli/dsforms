package stripepay_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A dearer price with no card left is answered as a thing that is missing, with no field named
// (tried at the test account on 2026-12-25): nothing changed, and nothing is wrong with Stripe.
func TestABiggerPlanWithoutACardIsRefused(t *testing.T) { // PAY-AC14, PAY-R16
	t.Parallel()
	for field, away := range map[string]bool{"": false, `,"param":"items[0][price]"`: true} {
		s := opened(t)
		s.bought(stripetest.Good, s.small)
		s.between.from(func(_ int, r *http.Request) (*http.Response, error, bool) {
			if r.Method != http.MethodPost || r.URL.Path != "/v1/subscriptions/"+s.subscription {
				a, err := s.between.to.RoundTrip(r)
				return a, err, true
			}
			return answers(400, "application/json", `{"error":{"type":"invalid_request_error","code":"resource_missing"`+field+`}}`), nil, true
		})
		got, err := s.client.Change(t.Context(), aKey, s.subscription, []string{s.big}, s.Now())
		if away {
			if !errors.Is(err, pay.ErrAway) {
				t.Errorf("with a field named it is %+v, %v, want away", got, err)
			}
		} else if err != nil || got.Outcome != pay.Refused {
			t.Errorf("with no field named it is %+v, %v, want refused", got, err)
		}
	}
}
