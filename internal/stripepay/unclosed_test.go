package stripepay_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

const theClosing = "POST /v1/invoices/*/void"

// refusals are what a caller reads as "Stripe won't do what was asked".
var refusals = []error{pay.ErrRequest, pay.ErrNotSold, pay.ErrNotActive, pay.ErrChanged, pay.ErrMissing}

// TestWhatIsNotedAndNotClosedIsNoRefusal: a bigger plan waits for the bank, and something is noted for the 1st. Whether the
// note was taken and whether the bigger plan was closed with it are two answers.
func TestWhatIsNotedAndNotClosedIsNoRefusal(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-R8, design E30, E33
	t.Parallel()
	for way, one := range map[string]struct {
		before func(ctx context.Context, s *shop) error // what was noted before, nil for nothing
		does   func(ctx context.Context, s *shop) error
		noted  func(s *shop, has pay.Subscription) bool
		asks   string // the request that notes it
	}{
		"a smaller plan": {
			does: func(ctx context.Context, s *shop) error {
				return s.client.ChangeLater(ctx, "2", s.subscription, []string{s.small})
			},
			noted: func(s *shop, has pay.Subscription) bool { return slices.Equal(ids(has.Next), []string{s.small}) },
			asks:  "POST /v1/subscription_schedules/*",
		},
		"the end": {
			does:  func(ctx context.Context, s *shop) error { return s.client.CancelAtEnd(ctx, "2", s.subscription) },
			noted: func(_ *shop, has pay.Subscription) bool { return !has.EndsAt.IsZero() },
			asks:  "POST /v1/subscriptions/*",
		},
		"all as it is": {
			before: func(ctx context.Context, s *shop) error { return s.client.CancelAtEnd(ctx, "1", s.subscription) },
			does:   func(ctx context.Context, s *shop) error { return s.client.KeepAsIs(ctx, "2", s.subscription) },
			noted:  func(_ *shop, has pay.Subscription) bool { return has.EndsAt.IsZero() && len(has.Next) == 0 },
			asks:   "POST /v1/subscriptions/*",
		},
		"what there was before": { // it takes the note back first, and goes on once nothing waits
			before: func(ctx context.Context, s *shop) error { return s.client.CancelAtEnd(ctx, "1", s.subscription) },
			does: func(ctx context.Context, s *shop) error {
				return s.client.PutBack(ctx, "2", s.subscription, []string{s.big})
			},
			noted: func(_ *shop, has pay.Subscription) bool { return has.EndsAt.IsZero() && len(has.Next) == 0 },
			asks:  "POST /v1/subscriptions/*",
		},
	} {
		waits := func(t *testing.T) *shop {
			t.Helper()
			s := opened(t)
			s.bought(stripetest.Good, s.big)
			if one.before != nil {
				if err := one.before(t.Context(), s); err != nil {
					t.Fatal(err)
				}
			}
			s.picks(stripetest.Asks)
			if made, err := s.client.Change(t.Context(), "zz-waits", s.subscription, []string{s.big, s.extra}, s.Now()); err != nil || made.Page == "" {
				t.Fatalf("it ends with %+v, %v, want a page of the bank", made, err)
			}
			return s
		}
		for what, closing := range map[string]struct {
			breaks         []stripetest.Trouble
			unclosed, away bool
		}{
			"closed":                   {},
			"the closing is refused":   {[]stripetest.Trouble{stripetest.Names, stripetest.Refuses}, true, false},
			"the closing gets no word": {[]stripetest.Trouble{stripetest.Away, stripetest.Fails}, true, true},
		} {
			hows := closing.breaks
			if hows == nil {
				hows = []stripetest.Trouble{-1}
			}
			for _, how := range hows {
				t.Run(way+", "+what+map[stripetest.Trouble]string{stripetest.Refuses: ", no field is named", stripetest.Fails: ", 500"}[how], func(t *testing.T) {
					t.Parallel()
					s := waits(t)
					if how >= 0 {
						s.Breaks(theClosing, how)
					}
					err := one.does(t.Context(), s)
					if (err == nil) == closing.unclosed || errors.Is(err, pay.ErrUnclosed) != closing.unclosed || errors.Is(err, pay.ErrAway) != closing.away {
						t.Errorf("PAY-AC13 it ends with %v, want that it is unclosed: %v, and without an answer: %v", err, closing.unclosed, closing.away)
					}
					for _, no := range refusals {
						if errors.Is(err, no) {
							t.Errorf("PAY-AC14 it is noted, and the answer is %v, which is read as %q", err, no)
						}
					}
					has := s.stands(t)
					if !one.noted(s, has) || (has.Waiting != nil) != closing.unclosed {
						t.Errorf("PAY-AC14 Stripe has noted %v, the end %v, and that something waits is %v, want it noted and %v", ids(has.Next), !has.EndsAt.IsZero(), has.Waiting != nil, closing.unclosed)
					}
				})
			}
		}
		t.Run(way+", the note is refused", func(t *testing.T) {
			t.Parallel()
			s := waits(t)
			s.Meets(one.asks, stripetest.Names)
			if err := one.does(t.Context(), s); !errors.Is(err, pay.ErrRequest) || errors.Is(err, pay.ErrUnclosed) {
				t.Errorf("PAY-AC14 Stripe refuses the note, and it ends with %v, want a refusal", err)
			}
			if strings.Contains(one.asks, "schedules") && len(s.stands(t).Next) > 0 {
				t.Error("PAY-AC14 what was refused is noted")
			}
		})
	}
}
