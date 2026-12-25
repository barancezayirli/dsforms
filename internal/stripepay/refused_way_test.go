package stripepay_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/stripepay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// naming adds to each charge that failed the way of paying that it was made with, which a charge
// of Stripe has (https://docs.stripe.com/api/charges/object#charge_object-payment_method) and the
// recorded answers were pared of.
type naming struct{ to http.RoundTripper }

const refusedWay = "pm_MadeUp0000000000000099"

func (n naming) RoundTrip(r *http.Request) (*http.Response, error) {
	answer, err := n.to.RoundTrip(r)
	if err != nil || !strings.Contains(r.URL.Path, "/invoice_payments") {
		return answer, err
	}
	defer answer.Body.Close()
	var said any
	if err := json.NewDecoder(answer.Body).Decode(&said); err != nil {
		return nil, err
	}
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if v["object"] == "charge" && v["status"] == "failed" {
				v["payment_method"] = refusedWay
			}
			for _, one := range v {
				walk(one)
			}
		case []any:
			for _, one := range v {
				walk(one)
			}
		}
	}
	walk(said)
	body, err := json.Marshal(said)
	answer.Body, answer.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	answer.Header.Del("Content-Length")
	return answer, err
}

// TestTheOpenInvoiceNamesWhatTheBankSaidNoTo: from the failed charge of its payment, by what it
// looks like and by Stripe's id of the way of paying. The way that is there now has its own.
func TestTheOpenInvoiceNamesWhatTheBankSaidNoTo(t *testing.T) { // T27 H6, H9
	t.Parallel()
	s := opened(t).owes(t, stripetest.Refused)
	s.client = asking(t, stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: given, Direct: naming{s.between}, Now: s.Now})
	got := s.stands(t)
	if got.Open == nil || got.Open.Refused.Last4 != string(stripetest.Refused) || got.Open.Refused.Kind != "card" || got.Open.RefusedMethod != refusedWay {
		t.Fatalf("T27 H6 the open invoice is %+v", got.Open)
	}
	if got.Method == "" || got.Method == refusedWay {
		t.Errorf("T27 H9 the way of paying that is there is %q", got.Method)
	}
}
