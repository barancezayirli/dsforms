package stripepay_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What became of a dispute (T27 of phase 3). A charge says for good that it was disputed, so only
// the dispute itself says since when, and whether it was won or lost. The driver is in
// driver_test.go. What is expected comes from the design's E32, PAY-R13 and PAY-D10.

// decides has the bank decide the one dispute there is.
func (s *shop) decides(t *testing.T, won bool) {
	t.Helper()
	all := s.all("disputes")
	if len(all) != 1 {
		t.Fatalf("there are %d disputes, want one", len(all))
	}
	id := all[0]["id"].(string)
	if won {
		s.Does("POST", "disputes/"+id, "evidence[uncategorized_text]", "winning_evidence")
	} else {
		s.Does("POST", "disputes/"+id+"/close")
	}
}

// TestADisputeIsOpenUntilItIsDecided: until then the money is with the bank. Won, it is as if
// nothing had been, and lost, as if all of it was paid back, though the bank took another sum.
func TestADisputeIsOpenUntilItIsDecided(t *testing.T) { // PAY-R13, PAY-D10, design E32
	t.Parallel()
	for what, want := range map[string]struct {
		back int64 // of 384
		open bool
	}{"open": {0, true}, "won": {0, false}, "lost": {384, false}} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.Advance(day(time.January, 20, 12, 0))
			s.bought(stripetest.Disputed, s.small)
			since := s.Now()
			s.picks(stripetest.Good)
			s.Advance(day(time.February, 2, 12, 0)) // the next month is paid
			if what != "open" {
				s.decides(t, what == "won")
			}
			got := s.stands(t)
			if len(got.Payments) != 2 || got.State != pay.Active {
				t.Fatalf("design E32 %s, it stands as %+v, want it paid twice", what, got)
			}
			first, next := got.Payments[1], got.Payments[0]
			if first.Disputed != want.open || first.PaidBack != usd(want.back) || first.Sum != usd(384) {
				t.Errorf("design E32 %s, the payment is %+v, want disputed: %v, and %d of 384 back", what, first, want.open, want.back)
			}
			if at := first.DisputedAt; at.Equal(since) != want.open || at.IsZero() == want.open {
				t.Errorf("design E32 %s, it is disputed since %v, want %v only while it is open", what, at, since)
			}
			if next.Disputed || next.PaidBack.Amount != 0 || !next.DisputedAt.IsZero() {
				t.Errorf("design E32 %s, the next payment is %+v, want it as it was", what, next)
			}
		})
	}
}

// TestADisputeThatCanNotBeReadIsNoneThatWasWon, nor lost: nobody knows, and all stays as it is.
func TestADisputeThatCanNotBeReadIsNoneThatWasWon(t *testing.T) { // PAY-R16, PAY-AC10, design E32
	t.Parallel()
	const ofStripe = "application/json"
	for what, trouble := range map[string]func() (*http.Response, error){
		"away":       func() (*http.Response, error) { return nil, errCut },
		"in trouble": func() (*http.Response, error) { return answers(500, ofStripe, `{"error":{"type":"api_error"}}`), nil },
		"unreadable": func() (*http.Response, error) { return answers(200, ofStripe, `{"object":"list","da`), nil },
	} {
		s := opened(t)
		s.bought(stripetest.Disputed, s.small)
		s.between.from(func(_ int, r *http.Request) (*http.Response, error, bool) {
			if !strings.HasPrefix(r.URL.Path, "/v1/disputes") {
				return nil, nil, false
			}
			answer, err := trouble()
			return answer, err, true
		})
		if got, err := s.client.Subscription(t.Context(), s.subscription); !errors.Is(err, pay.ErrAway) {
			t.Errorf("PAY-R16 with Stripe %s about its disputes it says %+v, %v, want that it is away", what, got.Payments, err)
		}
		s.between.from(nil)
		if got := s.stands(t).Payments; len(got) != 1 || !got[0].Disputed {
			t.Errorf("PAY-R16 with Stripe back it says %+v, want one that is disputed", got)
		}
	}
}

// TestSinceWhenAMonthIsOpen: Stripe makes its invoice at 10:00 UTC and tries to take it at 11:00.
// Later tries, by Stripe or by us, don't move that.
func TestSinceWhenAMonthIsOpen(t *testing.T) { // PAY-AC27, design E11
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	s.picks(stripetest.Refused)
	s.Advance(day(time.February, 1, 11, 0))
	first := day(time.February, 1, 11, 0)
	for _, then := range []time.Time{first, day(time.February, 4, 12, 0), day(time.February, 9, 12, 0)} {
		s.Advance(then)
		got := s.stands(t)
		if got.State != pay.Late || got.Open == nil || !got.Open.OpenSince.Equal(first) || !got.Open.At.Equal(first.Add(-time.Hour)) {
			t.Fatalf("design E11 on %v it stands as %v with %+v open, want late, and open since %v", then, got.State, got.Open, first)
		}
		if then.Day() == 4 {
			if again, err := s.client.PayAgain(t.Context(), aKey, got.Open.ID); err != nil || again.Outcome != pay.Refused {
				t.Fatalf("our own try ends with %+v, %v", again, err)
			}
		}
	}
}
