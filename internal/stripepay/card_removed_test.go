package stripepay_test

import (
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A subscription whose card was removed (T27 of phase 3). What Stripe answers then was tried at a
// test account on 2026-12-25: the subscription goes on naming the card for a moment, a payment is
// refused as a request and counted, and a dearer plan too, with a code that else says that
// something is gone. The driver is in driver_test.go.

// removals are the moment in which the card is still named, and what comes after it.
var removals = map[string]func(s *shop){
	"still named": func(s *shop) { s.Detaches(s.customer) },
	"removed":     func(s *shop) { s.Removes(s.customer) },
}

// TestACardThatWasRemovedIsNone, also while Stripe goes on naming it with its digits. With another
// one that is named.
func TestACardThatWasRemovedIsNone(t *testing.T) { // PAY-AC24, PAY-R12
	t.Parallel()
	for when, removes := range removals {
		s := opened(t)
		s.bought(stripetest.Good, s.small)
		if got := s.stands(t).Card; got.Last4 != "4242" {
			t.Fatalf("the card is %+v, so this tests nothing", got)
		}
		removes(s)
		if got := s.stands(t).Card; got != (pay.Card{}) {
			t.Errorf("PAY-AC24 %s, the card is %+v, want none", when, got)
		}
		s.picks(stripetest.Slow)
		if got := s.stands(t).Card; got.Last4 != "7726" {
			t.Errorf("PAY-AC24 %s, and with another one, the card is %+v, want that", when, got)
		}
	}
}

// TestAPaymentWithoutACardIsRefusedAsARequest: Stripe isn't away, and no bank said no. It is so each
// time, and with a card again it is paid.
func TestAPaymentWithoutACardIsRefusedAsARequest(t *testing.T) { // PAY-R12, PAY-R14, design E11
	t.Parallel()
	for when, removes := range removals {
		s := opened(t).owes(t, stripetest.Refused)
		removes(s)
		for _, key := range []string{"day 7", "day 8"} {
			if got, err := s.client.PayAgain(t.Context(), key, s.invoice); !errors.Is(err, pay.ErrRequest) || errors.Is(err, pay.ErrAway) || got != (pay.Result{}) {
				t.Errorf("PAY-R12 %s, on %s it ends with %+v, %v", when, key, got, err)
			}
		}
		s.picks(stripetest.Good)
		if got, err := s.client.PayAgain(t.Context(), "day 9", s.invoice); err != nil || got.Outcome != pay.Done {
			t.Errorf("PAY-R14 %s, and with a card again, it ends with %+v, %v", when, got, err)
		}
	}
}

// TestThatTheBankAsksIsToldByItsOwnSigns, and not by how many tries Stripe counts: it counts one
// for a month that found no card, and for a payment without one.
func TestThatTheBankAsksIsToldByItsOwnSigns(t *testing.T) { // PAY-R12, design E33
	t.Parallel()
	confirm := func(s *shop) bool { return pay.Stands(s.stands(t), s.Now()).Confirm }

	s := opened(t)
	s.bought(stripetest.Good, s.small)
	s.Removes(s.customer)
	s.Advance(day(time.February, 1, 12, 0))
	got := s.stands(t)
	if got.State != pay.Late || got.Open == nil || got.Open.Tries != 1 {
		t.Fatalf("design E11 a month that found no card stands as %+v with %+v, want late with an open invoice, tried once", got, got.Open)
	}
	if confirm(s) {
		t.Error("design E33 a month found no card, and the bank is said to want it confirmed")
	}
	if _, err := s.client.PayAgain(t.Context(), "1", got.Open.ID); !errors.Is(err, pay.ErrRequest) {
		t.Errorf("PAY-R12 without a card it ends with %v", err)
	}
	if confirm(s) {
		t.Error("design E33 it was tried without a card, and the bank is said to want it confirmed")
	}

	s.picks(stripetest.Asks)
	if got, err := s.client.PayAgain(t.Context(), "2", got.Open.ID); err != nil || got.Outcome != pay.ToConfirm {
		t.Fatalf("design E33 with a card whose bank asks it ends with %+v, %v", got, err)
	}
	if !confirm(s) {
		t.Error("design E33 the bank wants it confirmed, after a try without a card, and nothing says so")
	}

	// And where the bank had said no to another card before.
	s = opened(t).owes(t, stripetest.Refused)
	if confirm(s) {
		t.Error("design E33 the bank said no, and is said to want it confirmed")
	}
	s.picks(stripetest.Asks)
	if got, err := s.client.PayAgain(t.Context(), "3", s.invoice); err != nil || got.Outcome != pay.ToConfirm {
		t.Fatalf("design E33 with another card whose bank asks it ends with %+v, %v", got, err)
	}
	if !confirm(s) {
		t.Error("design E33 the bank wants it confirmed, after it said no to another card, and nothing says so")
	}
}

// TestABiggerPlanWithoutACard changes nothing, and is refused: to ask again later is in vain, so
// Stripe isn't away.
func TestABiggerPlanWithoutACard(t *testing.T) { // PAY-AC13, PAY-R9, design E8
	t.Parallel()
	for when, removes := range removals {
		s := opened(t)
		s.bought(stripetest.Good, s.small)
		removes(s)
		for what, to := range map[string][]string{"a bigger plan": {s.big}, "an extra": {s.small, s.extra}} {
			if got, err := s.client.Change(t.Context(), what, s.subscription, to, s.at); err != nil || got != (pay.Result{Outcome: pay.Refused}) {
				t.Errorf("PAY-AC13 %s, %s ends with %+v, %v, want refused", when, what, got, err)
			}
			if is := s.stands(t); !slices.Equal(ids(is.Prices), sorted(s.small)) || is.Waiting != nil || is.Open != nil {
				t.Errorf("PAY-AC13 %s, after %s it stands as %+v, want it as it was", when, what, is)
			}
		}
		s.picks(stripetest.Good)
		if got, err := s.client.Change(t.Context(), "again", s.subscription, []string{s.big}, s.at); err != nil || got.Outcome != pay.Done {
			t.Errorf("PAY-AC13 %s, and with a card again, it ends with %+v, %v", when, got, err)
		}
	}
}

// TestWhatElseIsGoneIsNoCard: the same code with a field says that something else is gone, and that
// nothing is known. A guard: it is so already.
func TestWhatElseIsGoneIsNoCard(t *testing.T) { // PAY-R16, PAY-AC10
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	s.between.from(func(_ int, r *http.Request) (*http.Response, error, bool) {
		if r.Method != http.MethodPost {
			return nil, nil, false
		}
		return answers(400, "application/json", `{"error":{"type":"invalid_request_error","code":"resource_missing","param":"items[0][price]"}}`), nil, true
	})
	if got, err := s.client.Change(t.Context(), aKey, s.subscription, []string{s.big}, s.at); !errors.Is(err, pay.ErrAway) || got != (pay.Result{}) {
		t.Errorf("PAY-R16 with a price that is gone it ends with %+v, %v, want that nothing is known", got, err)
	}
}

// TestWhatWasClosedMeanwhileIsNotAway: somebody closes the invoice between our look and our request,
// and Stripe refuses the request as a wrong one. To close it is done then, and to pay it takes
// nothing. A guard: it is so already.
func TestWhatWasClosedMeanwhileIsNotAway(t *testing.T) { // PAY-R12, PAY-AC27
	t.Parallel()
	meanwhile := func(s *shop, request string) (refused *int) {
		refused = new(int)
		s.between.from(func(_ int, r *http.Request) (*http.Response, error, bool) {
			if r.Method != http.MethodPost || r.URL.Path != "/v1/invoices/"+s.invoice+request {
				return nil, nil, false
			}
			if got := s.Does("POST", "invoices/"+s.invoice+"/void"); got["status"] != "void" && *refused == 0 {
				t.Errorf("closing it beside ends with %v", got)
			}
			a, err := s.between.to.RoundTrip(r)
			if err == nil && a.StatusCode == http.StatusBadRequest {
				*refused++
			}
			return a, err, true
		})
		return refused
	}

	s := opened(t).owes(t, stripetest.Refused)
	refused := meanwhile(s, "/void")
	if err := s.client.EndNow(t.Context(), aKey, s.subscription); err != nil {
		t.Errorf("PAY-AC27 what was closed meanwhile is closed with %v", err)
	}
	if *refused != 1 {
		t.Errorf("Stripe refused to close it twice %d times, want once, or this tests nothing", *refused)
	}

	s = opened(t).owes(t, stripetest.Refused)
	refused = meanwhile(s, "/pay")
	if got, err := s.client.PayAgain(t.Context(), aKey, s.invoice); err == nil || errors.Is(err, pay.ErrAway) || got != (pay.Result{}) {
		t.Errorf("PAY-R12 to pay what was closed meanwhile ends with %+v, %v, want a refusal that isn't for being away", got, err)
	}
	if *refused != 1 {
		t.Errorf("Stripe refused to be paid %d times, want once, or this tests nothing", *refused)
	}
	if got, err := s.client.PayAgain(t.Context(), "later", s.invoice); !errors.Is(err, pay.ErrNothingToPay) || got != (pay.Result{}) {
		t.Errorf("PAY-R12 to pay what is closed ends with %+v, %v", got, err)
	}
}
