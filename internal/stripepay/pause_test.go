package stripepay_test

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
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
	if err := s.client.Pause(t.Context(), s.subscription, time.Time{}); err != nil {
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

// TestAPauseSaysOfWhichSuspensionItIs, wherever it is read: by the moment that it was set for. The mark of an earlier
// program says none, and is ours all the same. One without a mark is somebody else's.
func TestAPauseSaysOfWhichSuspensionItIs(t *testing.T) { // LCH-R14, LCH-R15, design E8c, E19
	t.Parallel()
	since := time.Date(2027, time.March, 28, 14, 5, 9, 0, time.FixedZone("zz", 2*60*60))
	for name, one := range map[string]struct {
		mark   []string // set at Stripe with the pause, nil where the client pauses it
		since  time.Time
		byHand bool
	}{
		"of ours":               {nil, since, false},
		"of an earlier program": {[]string{"metadata[formward_pause]", "yes"}, time.Time{}, false},
		"set by hand at Stripe": {[]string{}, time.Time{}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(stripetest.Good, s.small)
			if one.mark != nil {
				s.Does("POST", "subscriptions/"+s.subscription, append([]string{"pause_collection[behavior]", "void"}, one.mark...)...)
			} else if err := s.client.Pause(t.Context(), s.subscription, since); err != nil {
				t.Fatal(err)
			}
			all, err := s.subscriptions(t.Context(), "")
			if err != nil || len(all) != 1 {
				t.Fatalf("the list is %+v, %v", all, err)
			}
			for where, got := range map[string]pay.Subscription{"alone": s.stands(t), "in the list": all[0]} {
				if !got.Paused || !got.PausedFor.Equal(one.since) || got.PausedByHand != one.byHand {
					t.Errorf("design E8c read %s it is paused %v for %v, by hand %v, want for %v, by hand %v", where, got.Paused, got.PausedFor, got.PausedByHand, one.since, one.byHand)
				}
			}
		})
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
	for what, does := range map[string]func() error{"to pause it": func() error { return s.client.Pause(t.Context(), s.subscription, time.Time{}) }, "to go on": func() error { return s.goesOnWith(t) }} {
		if err := does(); err != nil {
			t.Errorf("design E8b once it has ended %s is %v, want nothing to do", what, err)
		}
	}
	if err := s.client.Pause(t.Context(), "sub_never", time.Time{}); !errors.Is(err, pay.ErrMissing) {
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

// TestEveryWordForABillIsReadForWhatItIs: each that Stripe has for one, no word, and one that it may have one day.
// Only "paid" is paid, and only a month that no card was asked for was not charged.
func TestEveryWordForABillIsReadForWhatItIs(t *testing.T) { // LCH-R14, PAY-AC23, design E8d
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	for _, one := range []struct {
		word, why string
		tries     int
		want      pay.InvoiceState
	}{
		{"draft", "subscription_cycle", 0, pay.InvoiceUnsure},
		{"open", "subscription_cycle", 0, pay.InvoiceOpen},
		{"open", "subscription_cycle", 1, pay.InvoiceOpen},
		{"paid", "subscription_cycle", 1, pay.InvoicePaid},
		{"paid", "subscription_cycle", 0, pay.InvoicePaid}, // by a balance
		{"void", "subscription_cycle", 0, pay.InvoiceNotCharged},
		{"void", "subscription_cycle", 1, pay.InvoiceClosed},
		{"void", "subscription_update", 0, pay.InvoiceClosed},
		{"uncollectible", "subscription_cycle", 0, pay.InvoiceClosed},
		{"uncollectible", "subscription_cycle", 4, pay.InvoiceClosed},
		{"", "subscription_cycle", 1, pay.InvoiceUnsure},
		{"zz_new", "subscription_cycle", 1, pay.InvoiceUnsure},
	} {
		s.between.from(func(_ int, r *http.Request) (*http.Response, error, bool) {
			if r.Method != http.MethodGet || r.URL.Path != "/v1/invoices" {
				return nil, nil, false
			}
			return answers(http.StatusOK, "application/json", fmt.Sprintf(`{"object":"list","has_more":false,"url":"/v1/invoices","data":[`+
				`{"id":"in_madeup1","object":"invoice","currency":"usd","amount_due":1000,"created":1800000000,"status":%q,"billing_reason":%q,"attempt_count":%d}]}`,
				one.word, one.why, one.tries)), nil, true
		})
		got, err := s.client.Invoices(t.Context(), s.customer)
		if err != nil || len(got) != 1 {
			t.Fatalf("PAY-AC23 with a bill that is %q there are %d, %v, want the one", one.word, len(got), err)
		}
		if got[0].State != one.want {
			t.Errorf("design E8d a bill that is %q, for %s and tried %d times, has the state %d, want %d", one.word, one.why, one.tries, got[0].State, one.want)
		}
	}
}

// TestOurPauseIsMarkedInTheSameRequest: between two requests a program can be killed, and a pause without the mark is
// taken for somebody else's.
func TestOurPauseIsMarkedInTheSameRequest(t *testing.T) { // LCH-R14, design E8
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	had := fmt.Sprint(s.Does("GET", "subscriptions/"+s.subscription)["metadata"])
	pauses := func() (all []string) {
		for _, one := range s.Asked() {
			if one.Method != http.MethodPost || !strings.HasPrefix(one.Path, "/v1/subscriptions/") {
				continue
			}
			names := slices.Sorted(maps.Keys(one.Form))
			all = append(all, fmt.Sprint(slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, "pause_collection") }), " ",
				slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, "metadata[") })))
		}
		return all
	}
	s.pausesIt(t)
	if got := pauses(); !slices.Equal(got, []string{"true true"}) {
		t.Errorf("design E8 the requests of a pause say (paused, marked) %q, want both in one", got)
	}
	if err := s.goesOnWith(t); err != nil {
		t.Fatal(err)
	}
	if got := pauses(); !slices.Equal(got, []string{"true true", "true true"}) {
		t.Errorf("design E8 with those of going on they say %q, want the mark taken away with the pause", got)
	}
	if got := fmt.Sprint(s.Does("GET", "subscriptions/"+s.subscription)["metadata"]); got != had {
		t.Errorf("design E8 it goes on with the settings %s, want those of before: %s", got, had)
	}
}
