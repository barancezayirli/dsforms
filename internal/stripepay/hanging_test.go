package stripepay_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Where the release of a schedule that notes nothing doesn't arrive, it stays at Stripe until
// the turn. Everything has to work over one, before the turn and after it.
func TestOverAScheduleThatWasLeftHanging(t *testing.T) { // PAY-AC14, design E34, Q7
	t.Parallel()
	for name, one := range map[string]struct {
		does  func(t *testing.T, s *shop) error
		has   func(s *shop) []string // today
		after func(s *shop) []string // after the turn, nil where it has ended
	}{
		"all as it is": {func(t *testing.T, s *shop) error {
			return s.client.KeepAsIs(t.Context(), "3", s.subscription)
		}, func(s *shop) []string { return sorted(s.small) }, func(s *shop) []string { return sorted(s.small) }},
		"a bigger plan": {func(t *testing.T, s *shop) error {
			_, err := s.client.Change(t.Context(), "3", s.subscription, []string{s.big}, s.Now())
			return err
		}, func(s *shop) []string { return sorted(s.big) }, func(s *shop) []string { return sorted(s.big) }},
		"what one has, paid at once": {func(t *testing.T, s *shop) error {
			_, err := s.client.Change(t.Context(), "3", s.subscription, []string{s.small}, s.Now())
			return err
		}, func(s *shop) []string { return sorted(s.small) }, func(s *shop) []string { return sorted(s.small) }},
		"an extra": {func(t *testing.T, s *shop) error {
			_, err := s.client.Change(t.Context(), "3", s.subscription, []string{s.small, s.extra}, s.Now())
			return err
		}, func(s *shop) []string { return sorted(s.small, s.extra) }, func(s *shop) []string { return sorted(s.small, s.extra) }},
		"a change for the 1st": {func(t *testing.T, s *shop) error {
			return s.client.ChangeLater(t.Context(), "3", s.subscription, []string{s.big})
		}, func(s *shop) []string { return sorted(s.small) }, func(s *shop) []string { return sorted(s.big) }},
		"the end": {func(t *testing.T, s *shop) error {
			return s.client.CancelAtEnd(t.Context(), "3", s.subscription)
		}, func(s *shop) []string { return sorted(s.small) }, func(*shop) []string { return nil }},
		"the end, and it is taken back": {func(t *testing.T, s *shop) error {
			if err := s.client.CancelAtEnd(t.Context(), "3", s.subscription); err != nil {
				return err
			}
			return s.client.KeepAsIs(t.Context(), "4", s.subscription)
		}, func(s *shop) []string { return sorted(s.small) }, func(s *shop) []string { return sorted(s.small) }},
		"a change that is put back": {func(t *testing.T, s *shop) error {
			return s.client.PutBack(t.Context(), "3", s.subscription, []string{s.small})
		}, func(s *shop) []string { return sorted(s.small) }, func(s *shop) []string { return sorted(s.small) }},
	} {
		for _, turned := range []bool{false, true} {
			when := ", before the turn"
			if turned {
				when = ", after the turn"
			}
			t.Run(name+when, func(t *testing.T) {
				t.Parallel()
				s := opened(t)
				s.bought(stripetest.Good, s.small)
				cut := 0
				s.between.from(func(_ int, r *http.Request) (*http.Response, error, bool) {
					if strings.HasSuffix(r.URL.Path, "/release") {
						cut++
						return nil, errCut, true
					}
					return nil, nil, false
				})
				for _, err := range []error{s.client.ChangeLater(t.Context(), "1", s.subscription, []string{s.big}), s.client.KeepAsIs(t.Context(), "2", s.subscription)} {
					if err != nil {
						t.Fatalf("to note and to take it back: %v", err)
					}
				}
				if held := s.Does("GET", "subscriptions/"+s.subscription)["schedule"]; held == nil || cut == 0 {
					t.Fatalf("nothing was left hanging: %v, %d releases cut", held, cut)
				}
				if got := s.stands(t); got.Next != nil || !got.EndsAt.IsZero() {
					t.Errorf("over it, noted is %+v and the end %v", got.Next, got.EndsAt)
				}
				if turned {
					s.Advance(day(time.February, 1, 12, 0))
				}
				if err := one.does(t, s); err != nil {
					t.Fatalf("it is not done: %v", err)
				}
				got := s.stands(t)
				if !slices.Equal(ids(got.Prices), one.has(s)) || got.State != pay.Active {
					t.Errorf("then it stands as %+v", got)
				}
				month := time.February
				if turned {
					month = time.March
				}
				s.Advance(day(month, 1, 12, 0))
				got = s.stands(t)
				switch want := one.after(s); {
				case want == nil && got.State != pay.Ended:
					t.Errorf("it goes on: %+v", got)
				case want != nil && (got.State != pay.Active || !slices.Equal(ids(got.Prices), want) || got.Next != nil):
					t.Errorf("after the 1st it stands as %+v, want %q", got, want)
				}
			})
		}
	}
}

// The answer to the request that takes a note back is lost, and the release never goes: it is
// done all the same, and is not said to have failed.
func TestTakenBackThoughItsAnswerWasLost(t *testing.T) { // PAY-AC14, design E34, Q7
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.big)
	if err := s.client.ChangeLater(t.Context(), "1", s.subscription, []string{s.small}); err != nil {
		t.Fatal(err)
	}
	s.between.from(func(_ int, r *http.Request) (*http.Response, error, bool) {
		switch {
		case r.Method != http.MethodPost || !strings.Contains(r.URL.Path, "/subscription_schedules/"):
			return nil, nil, false
		case !strings.HasSuffix(r.URL.Path, "/release"): // taken, and the answer is cut
			if a, err := s.between.to.RoundTrip(r); err == nil {
				_ = a.Body.Close()
			}
		}
		return nil, errCut, true
	})
	if err := s.client.KeepAsIs(t.Context(), "2", s.subscription); err != nil {
		t.Errorf("it is said not to be done: %v", err)
	}
	if got := s.stands(t); got.Next != nil || !got.EndsAt.IsZero() {
		t.Errorf("noted is %+v and the end %v", got.Next, got.EndsAt)
	}
}

// TestWhatIsPutBackStaysOverASchedule that Stripe doesn't let go, which has this month and the next with the bigger plan:
// only this month's phase goes with what is put back, and the other would bring the bigger plan and its sum on the 1st.
func TestWhatIsPutBackStaysOverASchedule(t *testing.T) { // PAY-AC29, PAY-R13, design E28, Q7
	t.Parallel()
	for how, answer := range map[string]func(s *shop){
		"it is refused": func(s *shop) { s.Breaks("POST /v1/subscription_schedules/*/release", stripetest.Refuses) },
		"it is cut": func(s *shop) {
			s.between.from(func(_ int, r *http.Request) (*http.Response, error, bool) {
				if strings.HasSuffix(r.URL.Path, "/release") {
					return nil, errCut, true
				}
				return nil, nil, false
			})
		},
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(stripetest.Good, s.big)
			left := s.Does("POST", "subscription_schedules", "from_subscription", s.subscription)
			if n := len(left["phases"].([]any)); n != 2 {
				t.Fatalf("the schedule has %d phases, so this tests nothing", n)
			}
			answer(s)
			for _, when := range []string{"at once", "asked once more"} { // it is asked until it ends without an error
				if err := s.client.PutBack(t.Context(), "3", s.subscription, []string{s.small}); err != nil {
					t.Fatalf("%s: %v", when, err)
				}
				if got := s.stands(t); !slices.Equal(ids(got.Prices), sorted(s.small)) || got.Next != nil || !got.EndsAt.IsZero() {
					t.Errorf("%s it stands as %+v, want the small one and nothing noted", when, got)
				}
			}
			if is := s.Does("GET", "subscriptions/"+s.subscription)["schedule"]; is != left["id"] {
				t.Fatalf("its schedule is %v, so this tests nothing", is)
			}
			s.Advance(day(time.February, 1, 12, 0))
			if got := s.stands(t); got.State != pay.Active || !slices.Equal(ids(got.Prices), sorted(s.small)) {
				t.Errorf("on the 1st it stands as %+v, want the small one", got)
			}
			month := s.all("invoices", "subscription", s.subscription)[0]
			small := s.Does("GET", "prices/"+s.small)["unit_amount"]
			if month["billing_reason"] != "subscription_cycle" || month["total"] != small {
				t.Errorf("the 1st takes %v (%v), want %v", month["total"], month["billing_reason"], small)
			}
		})
	}
}

// Only the change of the wish that is named is closed: one that began to wait since stays.
func TestOnlyTheNamedChangeIsClosed(t *testing.T) { // PAY-AC14, design E33, Q7
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	s.picks(stripetest.Asks)
	if _, err := s.client.Change(t.Context(), "zz-newer", s.subscription, []string{s.big}, s.at); err != nil {
		t.Fatal(err)
	}
	if err := s.client.DropWaiting(t.Context(), s.subscription, "zz-older"); err != nil {
		t.Fatal(err)
	}
	if got := s.stands(t).Waiting; got == nil || got.Wish != "zz-newer" {
		t.Fatalf("it waits as %+v", got)
	}
	if err := s.client.DropWaiting(t.Context(), s.subscription, "zz-newer"); err != nil || s.stands(t).Waiting != nil {
		t.Errorf("it isn't closed: %v", err)
	}
}
