package stripepay_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A subscription whose months are not charged (T62 of phase 6, LCH-R14, design E8 to E8d). What is expected comes
// from planning/designs/phase-6-ready-to-launch.md and planning/research/phase-6-stripe-pause.md.

// months are the bills of the subscription at Stripe, the oldest first.
func (s *shop) months() string {
	var out []string
	for _, one := range slices.Backward(s.all("invoices", "subscription", s.subscription)) {
		out = append(out, fmt.Sprint(one["status"]))
	}
	return strings.Join(out, " ")
}

func (s *shop) pausesIt(t *testing.T) {
	t.Helper()
	if err := s.client.Pause(t.Context(), s.subscription); err != nil {
		t.Fatalf("LCH-R14 to pause it: %v", err)
	}
}

func (s *shop) goesOnWith(t *testing.T) error {
	t.Helper()
	return s.client.GoOn(t.Context(), s.subscription)
}

// TestAPausedSubscriptionSaysSo wherever it is read, and has all else as before: what it is for, until when, what
// is noted for the 1st, and how it is paid.
func TestAPausedSubscriptionSaysSo(t *testing.T) { // LCH-R14, design E8d
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.big, s.extra)
	s.notes(s.small)
	before := s.stands(t)
	if before.Paused {
		t.Error("LCH-R14 one that nobody paused is said to be")
	}
	s.pausesIt(t)
	got := s.stands(t)
	if !got.Paused {
		t.Error("LCH-R14 a paused one doesn't say so")
	}
	if got.Paused = false; fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", before) {
		t.Errorf("LCH-R14 paused it reads\n%+v\nwant what it was\n%+v", got, before)
	}
	all, err := s.subscriptions(t.Context(), "")
	if err != nil || len(all) != 1 || !all[0].Paused {
		t.Errorf("LCH-R14 in the list it is %+v, %v, want paused", all, err)
	}
	if standing := pay.Stands(s.stands(t), s.Now()); !standing.Paused || standing.State != pay.Active || !slices.Equal(ids(standing.Prices), ids(before.Prices)) {
		t.Errorf("LCH-R14 it stands as %+v, want active, paused, and with all it had", standing)
	}
	if err := s.goesOnWith(t); err != nil {
		t.Errorf("LCH-R14 to go on: %v", err)
	}
	if s.stands(t).Paused {
		t.Error("LCH-R14 one that goes on is said to be paused")
	}
}

// TestThePauseIsOfTheMonthsAlone: one month after another is void, and after it the next one is paid.
func TestThePauseIsOfTheMonthsAlone(t *testing.T) { // LCH-R14, design E8
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	s.pausesIt(t)
	s.pausesIt(t) // twice is once
	s.Advance(day(time.March, 5, 12, 0))
	if got := s.months(); got != "paid void void" {
		t.Errorf("LCH-R14 over two months its bills are %s, want paid void void", got)
	}
	for range 2 {
		if err := s.goesOnWith(t); err != nil {
			t.Fatalf("LCH-R14 to go on: %v", err)
		}
	}
	if got := s.months(); got != "paid void void" {
		t.Errorf("design E8c at once its bills are %s", got)
	}
	s.Advance(day(time.April, 1, 12, 0))
	if got := s.months(); got != "paid void void paid" {
		t.Errorf("LCH-R14 after it goes on its bills are %s", got)
	}
}

// TestItIsPausedAndGoesOnWithinADay as often as somebody wants: Stripe keeps the answer of a key for a day, and the
// answer to the first pause is none to the second.
func TestItIsPausedAndGoesOnWithinADay(t *testing.T) { // LCH-R14, design E9
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	for n := range 4 {
		s.pausesIt(t)
		if !s.stands(t).Paused {
			t.Fatalf("design E9 the pause %d of a day doesn't hold", n+1)
		}
		s.Advance(s.Now().Add(time.Minute))
		if err := s.goesOnWith(t); err != nil || s.stands(t).Paused {
			t.Fatalf("design E9 to go on for time %d of a day: %v, paused %v", n+1, err, s.stands(t).Paused)
		}
		s.Advance(s.Now().Add(time.Minute))
	}
}

// TestItGoesOnOnlyOnceTheBillOfThe1stIsVoid: Stripe charges a bill that is still a draft when the pause ends.
func TestItGoesOnOnlyOnceTheBillOfThe1stIsVoid(t *testing.T) { // LCH-R14, design E8c
	t.Parallel()
	for _, one := range []struct {
		at   time.Time
		does bool
	}{
		{day(time.January, 31, 23, 59), true},
		{day(time.February, 1, 0, 0), false}, // our month has begun, and Stripe's not
		{day(time.February, 1, 9, 59), false},
		{day(time.February, 1, 10, 0), false}, // the bill is a draft
		{day(time.February, 1, 10, 59), false},
		{day(time.February, 1, 11, 0), true},
		{day(time.February, 1, 13, 0), true},
		{day(time.February, 28, 23, 59), true},
	} {
		s := opened(t)
		s.bought(stripetest.Good, s.small)
		s.pausesIt(t)
		s.Advance(one.at)
		err := s.goesOnWith(t)
		if one.does && err != nil || !one.does && !errors.Is(err, pay.ErrNotYet) {
			t.Errorf("design E8c at %v to go on is %v, want done %v", one.at, err, one.does)
		}
		if got := s.stands(t).Paused; got == one.does {
			t.Errorf("design E8c at %v it is paused: %v", one.at, got)
		}
		s.Advance(day(time.March, 1, 12, 0))
		want := map[bool]string{true: "paid void paid", false: "paid void void"}[one.does]
		if one.at.Month() == time.January {
			want = "paid paid paid"
		}
		if got := s.months(); got != want {
			t.Errorf("design E8c asked at %v, on 1 March its bills are %s, want %s", one.at, got, want)
		}
	}
}

// TestWhatEndedCanBePausedNoMore, nor goes on: there is nothing to charge, so that is no failure.
func TestWhatEndedCanBePausedNoMore(t *testing.T) { // LCH-R14, design E8b
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	s.pausesIt(t)
	s.Does("DELETE", "subscriptions/"+s.subscription)
	for what, does := range map[string]func() error{"to pause it": func() error { return s.client.Pause(t.Context(), s.subscription) }, "to go on": func() error { return s.goesOnWith(t) }} {
		if err := does(); err != nil {
			t.Errorf("design E8b once it has ended %s is %v, want nothing to do", what, err)
		}
	}
	if err := s.client.Pause(t.Context(), "sub_never"); !errors.Is(err, pay.ErrMissing) {
		t.Errorf("LCH-R14 one that Stripe hasn't got is %v, want missing", err)
	}
}

// TestTheBillOfAPausedMonthWasNeverAsked: it is told from one that was closed because nobody paid it.
func TestTheBillOfAPausedMonthWasNeverAsked(t *testing.T) { // LCH-R14, design E8d
	t.Parallel()
	s := opened(t)
	s.owes(t, stripetest.Refused) // on 1 February
	s.Does("POST", "invoices/"+s.invoice+"/void")
	s.picks(stripetest.Good)
	s.isPaused()
	s.Advance(day(time.March, 1, 12, 0))
	got, err := s.client.Invoices(t.Context(), s.customer)
	if err != nil || len(got) != 3 {
		t.Fatalf("design E8d there are %d bills, %v, want three", len(got), err)
	}
	for n, want := range []pay.InvoiceState{pay.InvoiceNotCharged, pay.InvoiceClosed, pay.InvoicePaid} {
		if got[n].State != want {
			t.Errorf("design E8d the bill of %v, tried %d times, has the state %d, want %d", got[n].At, got[n].Tries, got[n].State, want)
		}
	}
	// It is no payment, and none that is missing.
	if is := s.stands(t); is.Open != nil || len(is.Payments) != 1 {
		t.Errorf("design E8d a void month leaves %+v open and %d payments, want none and the one", is.Open, len(is.Payments))
	}
}
