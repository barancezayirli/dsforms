package stripepay_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The same wish once more after something has happened to it, and wishes that meet (design §4, E5
// and E34).

// TestAPageThatWasPaidIsNotOpenedOnceMore: nobody pays twice for one wish. Only a page that
// can't be paid any more has another one after it.
func TestAPageThatWasPaidIsNotOpenedOnceMore(t *testing.T) { // PAY-AC10, design E5, review I1
	t.Parallel()
	for _, opens := range []struct {
		name string
		at   time.Time
	}{
		{"far from the 1st", day(time.January, 20, 12, 0)},
		{"on the evening before the 1st", day(time.January, 31, 20, 0)}, // the page has an end then, another one each time it is asked for
	} {
		for _, later := range []time.Duration{0, time.Minute, 25 * time.Hour} { // Stripe keeps a key for a day
			for _, was := range []string{"paid", "ended"} {
				t.Run(opens.name+", "+was+", after "+later.String(), func(t *testing.T) {
					t.Parallel()
					s := opened(t)
					s.Advance(opens.at)
					s.customer = s.Does("POST", "customers", "metadata[organization]", "org-1")["id"].(string)
					first, err := s.client.Checkout(t.Context(), aKey, s.order(s.small))
					if err != nil {
						t.Fatal(err)
					}
					if was == "paid" {
						err = s.Pays(first.URL, stripetest.Good)
					} else {
						_, err = s.client.EndCheckout(t.Context(), first.ID)
					}
					if err != nil {
						t.Fatal(err)
					}
					s.Advance(s.Now().Add(later))
					got, err := s.client.Checkout(t.Context(), aKey, s.order(s.small))
					if was == "ended" {
						if err != nil || got.ID == first.ID || got.URL == "" || s.openPages() != 1 {
							t.Errorf("it opens %+v, %v, want a new page", got, err)
						}
						return
					}
					began := s.all("subscriptions", "customer", s.customer, "status", "all")
					if len(began) != 1 {
						t.Fatalf("%d subscriptions began, want one", len(began))
					}
					var already pay.PaidAlready
					if !errors.As(err, &already) || already.Subscription != began[0]["id"] || got != (pay.Page{}) {
						t.Errorf("it opens %+v, %v with %q, want no page, and that %v is paid already", got, err, already.Subscription, began[0]["id"])
					}
					if there := len(s.all("checkout/sessions")); there != 1 {
						t.Errorf("there are %d payment pages, want the one that was paid", there)
					}
				})
			}
		}
	}
}

// TestTwoOwnersOfOneOrganizationGetOneCustomerAndOnePage, each with an email of their own.
func TestTwoOwnersOfOneOrganizationGetOneCustomerAndOnePage(t *testing.T) { // PAY-AC10, design E5, review I2
	t.Parallel()
	type got struct {
		customer string
		page     pay.Page
	}
	buys := func(t *testing.T, s *shop, email string) (g got) {
		var err error
		if g.customer, err = s.client.Customer(t.Context(), aKey, "org-1", email); err != nil {
			t.Errorf("%s is %v", email, err)
			return g
		}
		order := s.order(s.small)
		order.Customer = g.customer
		if g.page, err = s.client.Checkout(t.Context(), aKey, order); err != nil {
			t.Errorf("the page for %s is %v", email, err)
		}
		return g
	}
	for _, at := range []struct {
		name string
		time time.Time
	}{{"far from the 1st", day(time.January, 20, 12, 0)}, {"on the evening before the 1st", day(time.January, 31, 20, 0)}} {
		for _, how := range []string{"at once", "a second apart"} {
			t.Run(how+", "+at.name, func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					s := opened(t)
					s.Advance(at.time)
					var both [2]got
					if how == "at once" {
						done, letGo := s.Holds("POST *")
						var all sync.WaitGroup
						all.Go(func() { both[0] = buys(t, s, "ada@example.com") })
						<-done
						all.Go(func() { both[1] = buys(t, s, "eve@example.com") })
						time.Sleep(time.Second)
						letGo()
						all.Wait()
					} else {
						both[0] = buys(t, s, "ada@example.com")
						s.Advance(s.Now().Add(time.Second))
						both[1] = buys(t, s, "eve@example.com")
					}
					if both[0] != both[1] || both[0].page.URL == "" {
						t.Errorf("one gets %+v and the other %+v", both[0], both[1])
					}
					if there := s.all("customers"); len(there) != 1 || there[0]["email"] != "ada@example.com" && there[0]["email"] != "eve@example.com" {
						t.Errorf("the customers are %v, want one with the email of an owner", there)
					}
					if there := len(s.all("checkout/sessions")); there != 1 {
						t.Errorf("there are %d payment pages, want one", there)
					}
				})
			})
		}
	}
}

// TestAnOldChangeTakesBackNothingThatCameAfterIt: somebody goes back in the browser and sends
// it again. Its moment is the one of its own preview, before whatever was chosen since. Within
// the day it gets its first answer once more, and later that things have changed.
func TestAnOldChangeTakesBackNothingThatCameAfterIt(t *testing.T) { // PAY-AC10, design E34, review M2
	t.Parallel()
	turns := day(time.February, 1, 10, 0)
	buys := func(prices func(s *shop) []string) (then func(*testing.T, *shop) error, is func(*shop, pay.Subscription) bool) {
		return func(t *testing.T, s *shop) error {
				got, err := s.client.Change(t.Context(), "later", s.subscription, prices(s), s.Now())
				if got.Outcome != pay.Done {
					t.Errorf("the later one ends with %+v", got)
				}
				return err
			}, func(s *shop, got pay.Subscription) bool {
				return slices.Equal(ids(got.Prices), sorted(prices(s)...)) && got.Next == nil
			}
	}
	bigger, isBigger := buys(func(s *shop) []string { return []string{s.big} })
	extra, isExtra := buys(func(s *shop) []string { return []string{s.middle, s.extra} })
	for _, one := range []struct {
		name string
		card stripetest.Card
		then func(t *testing.T, s *shop) error
		is   func(s *shop, got pay.Subscription) bool
	}{
		{"a bigger plan is bought", stripetest.Good, bigger, isBigger},
		{"an extra is bought", stripetest.Good, extra, isExtra},
		{"a smaller plan is noted", stripetest.Good, func(t *testing.T, s *shop) error {
			return s.client.ChangeLater(t.Context(), "later", s.subscription, []string{s.small})
		}, func(s *shop, got pay.Subscription) bool {
			return slices.Equal(ids(got.Prices), []string{s.middle}) && slices.Equal(ids(got.Next), []string{s.small}) && got.NextAt.Equal(turns)
		}},
		{"the end is noted", stripetest.Good, func(t *testing.T, s *shop) error { return s.client.CancelAtEnd(t.Context(), "later", s.subscription) },
			func(s *shop, got pay.Subscription) bool {
				return slices.Equal(ids(got.Prices), []string{s.middle}) && got.EndsAt.Equal(turns)
			}},
		{"an extra waits for the bank", stripetest.Asks, func(t *testing.T, s *shop) error {
			got, err := s.client.Change(t.Context(), "later", s.subscription, []string{s.middle, s.extra}, s.Now())
			if got.Outcome != pay.ToConfirm {
				t.Errorf("the extra ends with %+v, want that it waits", got)
			}
			return err
		}, func(s *shop, got pay.Subscription) bool {
			return slices.Equal(ids(got.Prices), []string{s.middle}) && got.Waiting != nil && slices.Equal(ids(got.Waiting.Prices), sorted(s.middle, s.extra))
		}},
	} {
		for _, later := range []time.Duration{time.Minute, 22 * time.Hour, 25 * time.Hour} {
			if one.card == stripetest.Asks && later > 23*time.Hour {
				continue // Stripe drops it by itself by then
			}
			t.Run(one.name+", sent again after "+later.String(), func(t *testing.T) {
				t.Parallel()
				s := opened(t)
				_, s.middle = s.Sells("Middle (made up)", 2000, map[string]string{"formward": "plan", "place": "3"})
				s.bought(one.card, s.small)
				old := func() (pay.Result, error) {
					return s.client.Change(t.Context(), aKey, s.subscription, []string{s.middle}, s.at)
				}
				got, err := old()
				if err == nil && got.Outcome == pay.ToConfirm {
					err = s.Pays(got.Page, "")
				}
				if err != nil {
					t.Fatal(err)
				}
				s.Advance(s.Now().Add(time.Hour))
				if err := one.then(t, s); err != nil {
					t.Fatal(err)
				}
				s.Advance(s.Now().Add(later))
				before := s.has()
				got, err = old()
				if later < 23*time.Hour {
					if err != nil || got != (pay.Result{Outcome: pay.Done}) {
						t.Errorf("the old one ends with %+v, %v, want that it is done, as at first", got, err)
					}
				} else if !errors.Is(err, pay.ErrChanged) || errors.Is(err, pay.ErrAway) || got != (pay.Result{}) {
					t.Errorf("the old one ends with %+v, %v, want that things have changed", got, err)
				}
				if after := s.has(); after != before {
					t.Errorf("Stripe has\n%s\nwant what it had:\n%s", after, before)
				}
				if got := s.stands(t); !one.is(s, got) {
					t.Errorf("it stands as %+v", got)
				}
			})
		}
	}
}

// TestTheNextChoiceDropsAChangeThatWaits for the bank: its invoice is closed, and it can't be
// paid by somebody who still has its page open.
func TestTheNextChoiceDropsAChangeThatWaits(t *testing.T) { // PAY-AC10, design E33 and E34, review M3
	t.Parallel()
	for _, one := range []struct {
		name string
		do   func(t *testing.T, s *shop) error
		ends bool
		less bool // the extra stops on the 1st
	}{
		{"all as it is", func(t *testing.T, s *shop) error { return s.client.KeepAsIs(t.Context(), "2", s.subscription) }, false, false},
		{"the end on the 1st", func(t *testing.T, s *shop) error { return s.client.CancelAtEnd(t.Context(), "2", s.subscription) }, true, false},
		{"the present plan, at once", func(t *testing.T, s *shop) error {
			got, err := s.client.Change(t.Context(), "2", s.subscription, []string{s.small, s.extra}, s.Now())
			if err == nil && got != (pay.Result{Outcome: pay.Done}) {
				t.Errorf("it ends with %+v", got)
			}
			return err
		}, false, false},
		{"the present plan, from the 1st on", func(t *testing.T, s *shop) error {
			return s.client.ChangeLater(t.Context(), "2", s.subscription, []string{s.small, s.extra})
		}, false, false},
		{"less, from the 1st on", func(t *testing.T, s *shop) error {
			return s.client.ChangeLater(t.Context(), "2", s.subscription, []string{s.small})
		}, false, true},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(stripetest.Asks, s.small, s.extra)
			waits, err := s.client.Change(t.Context(), aKey, s.subscription, []string{s.big, s.extra}, s.at)
			if err != nil || waits.Outcome != pay.ToConfirm {
				t.Fatalf("the change ends with %+v, %v, want that it waits", waits, err)
			}
			s.Advance(s.Now().Add(time.Hour))
			for n := range 2 { // twice is the same as once
				if err := one.do(t, s); err != nil {
					t.Errorf("time %d: %v", n+1, err)
				}
			}
			got := s.stands(t)
			if got.Waiting != nil || got.Open != nil || !slices.Equal(ids(got.Prices), sorted(s.small, s.extra)) || slices.Equal(ids(got.Next), []string{s.small}) != one.less || got.State != pay.Active || got.EndsAt.IsZero() == one.ends {
				t.Errorf("it stands as %+v", got)
			}
			if open := s.all("invoices", "status", "open"); len(open) != 0 {
				t.Errorf("open is still %v", open)
			}
			if err := s.Pays(waits.Page, ""); err == nil {
				t.Error("the change was paid after all")
			}
			s.taken(t, 576)
			s.picks(stripetest.Good)
			s.Advance(day(time.February, 1, 12, 0))
			switch {
			case one.ends:
				s.taken(t, 576)
			case one.less:
				s.taken(t, 1000, 576)
			default:
				s.taken(t, 1500, 576)
			}
		})
	}
}

// neverCame has somebody send a change that is lost on its way to Stripe. The old page is still
// open, and send sends it from there once more.
func (s *shop) neverCame(t *testing.T) (send func() (pay.Result, error)) {
	t.Helper()
	s.bought(stripetest.Good, s.small, s.extra)
	send = func() (pay.Result, error) {
		return s.client.Change(t.Context(), aKey, s.subscription, []string{s.big, s.extra}, s.at)
	}
	isCutOff(t, s, send)
	return send
}

// isCutOff sends a change that is lost on its way to Stripe.
func isCutOff(t *testing.T, s *shop, send func() (pay.Result, error)) {
	t.Helper()
	before := s.has()
	s.between.from(func(_ int, r *http.Request) (*http.Response, error, bool) {
		return nil, errCut, r.Method == http.MethodPost
	})
	if got, err := send(); !errors.Is(err, pay.ErrAway) || got != (pay.Result{}) {
		t.Fatalf("cut off, it ends with %+v, %v", got, err)
	}
	s.between.from(nil)
	if after := s.has(); after != before {
		t.Fatalf("Stripe has\n%s\nso the change came to it", after)
	}
}

// thenKept is what somebody chooses and takes back, which leaves no trace at Stripe.
var thenKept = map[string]func(t *testing.T, s *shop) error{
	"less from the 1st on": func(t *testing.T, s *shop) error {
		return errors.Join(s.client.ChangeLater(t.Context(), "less", s.subscription, s.without(s.extra)), s.client.KeepAsIs(t.Context(), "keep", s.subscription))
	},
	"the end on the 1st": func(t *testing.T, s *shop) error {
		return errors.Join(s.client.CancelAtEnd(t.Context(), "end", s.subscription), s.client.KeepAsIs(t.Context(), "keep", s.subscription))
	},
}

// without are the prices that hold now, but for one.
func (s *shop) without(price string) (out []string) {
	for _, one := range s.all("subscriptions", "customer", s.customer)[0]["items"].(map[string]any)["data"].([]any) {
		if id := one.(map[string]any)["price"].(map[string]any)["id"].(string); id != price {
			out = append(out, id)
		}
	}
	return out
}

// TestAChangeThatNeverCameIsNotMadeLongAfter: what was taken back or kept since can't be seen at
// Stripe, so after an hour nobody knows whether it is still wanted.
func TestAChangeThatNeverCameIsNotMadeLongAfter(t *testing.T) { // PAY-AC10, design E34
	t.Parallel()
	since := maps.Clone(thenKept)
	since["nothing"] = func(*testing.T, *shop) error { return nil }
	for name, then := range since {
		for _, age := range []time.Duration{time.Hour + time.Second, 2 * time.Hour, 25 * time.Hour} { // Stripe keeps a key for a day
			t.Run(name+" since, sent again after "+age.String(), func(t *testing.T) {
				t.Parallel()
				s := opened(t)
				send := s.neverCame(t)
				s.Advance(s.at.Add(30 * time.Minute))
				if err := then(t, s); err != nil {
					t.Fatal(err)
				}
				s.Advance(s.at.Add(age))
				before := s.has()
				for n := range 2 {
					if got, err := send(); !errors.Is(err, pay.ErrChanged) || errors.Is(err, pay.ErrAway) || got != (pay.Result{}) {
						t.Errorf("time %d ends with %+v, %v, want that things have changed", n+1, got, err)
					}
				}
				if after := s.has(); after != before {
					t.Errorf("Stripe has\n%s\nwant what it had:\n%s", after, before)
				}
				s.taken(t, 576)
			})
		}
	}
}

// TestAChangeThatNeverCameIsMadeWithinTheHour, once, for the sum that its page said.
func TestAChangeThatNeverCameIsMadeWithinTheHour(t *testing.T) { // PAY-AC10, PAY-AC13, design E5
	t.Parallel()
	for _, age := range []time.Duration{0, time.Minute, time.Hour} {
		t.Run("after "+age.String(), func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			send := s.neverCame(t)
			s.Advance(s.at.Add(age))
			for n := range 2 {
				if got, err := send(); err != nil || got != (pay.Result{Outcome: pay.Done}) {
					t.Errorf("time %d ends with %+v, %v, want that it is done", n+1, got, err)
				}
			}
			s.taken(t, 769, 576) // 286 of the 744 hours are left: 1153 for the bigger plan, and 384 of the small one come back
			if got := s.stands(t); !slices.Equal(ids(got.Prices), sorted(s.big, s.extra)) {
				t.Errorf("it stands as %+v", got)
			}
		})
	}
}

// TestAChangeThatWasMadeSaysSoAtAnyAge, or leads to its page once more while the bank is asked.
func TestAChangeThatWasMadeSaysSoAtAnyAge(t *testing.T) { // PAY-AC10, design E5 and E33
	t.Parallel()
	since := maps.Clone(thenKept)
	since["nothing"] = func(*testing.T, *shop) error { return nil }
	for name, then := range since {
		for _, card := range []stripetest.Card{stripetest.Good, stripetest.Asks} {
			for _, age := range []time.Duration{2 * time.Hour, 25 * time.Hour, 20 * 24 * time.Hour} { // the last is in the month after
				if card == stripetest.Asks && (name != "nothing" || age > 23*time.Hour) {
					continue // that drops it
				}
				t.Run(fmt.Sprint(name, " since, with the card ", card, ", sent again after ", age), func(t *testing.T) {
					t.Parallel()
					s := opened(t)
					s.bought(card, s.small, s.extra)
					send := func() (pay.Result, error) {
						return s.client.Change(t.Context(), aKey, s.subscription, []string{s.big, s.extra}, s.at)
					}
					first, err := send()
					if err != nil || (first.Outcome == pay.ToConfirm) != (card == stripetest.Asks) {
						t.Fatalf("at first it ends with %+v, %v", first, err)
					}
					s.Advance(s.at.Add(30 * time.Minute))
					if err := then(t, s); err != nil {
						t.Fatal(err)
					}
					s.Advance(s.at.Add(age))
					before := s.has()
					if got, err := send(); err != nil || got != first {
						t.Errorf("it ends with %+v, %v, want %+v as at first", got, err, first)
					}
					if after := s.has(); after != before {
						t.Errorf("Stripe has\n%s\nwant what it had:\n%s", after, before)
					}
				})
			}
		}
	}
}

// confirms has the customer confirm a change at the bank, where the card asks for it.
func (s *shop) confirms(t *testing.T, got pay.Result, err error) {
	t.Helper()
	if err == nil && got.Outcome == pay.ToConfirm {
		err = s.Pays(got.Page, "")
	} else if got.Outcome != pay.Done {
		t.Errorf("it ends with %+v", got)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// notMade is each way in which a bigger plan with an extra comes to nothing.
var notMade = []struct {
	name string
	card stripetest.Card
	does func(t *testing.T, s *shop, send func() (pay.Result, error))
}{
	{"it never came", stripetest.Good, isCutOff},
	{"it never came, and the bank asks about the next one", stripetest.Asks, isCutOff},
	{"the bank said no", stripetest.Good, func(t *testing.T, s *shop, send func() (pay.Result, error)) {
		s.picks(stripetest.Refused)
		if got, err := send(); err != nil || got.Outcome != pay.Refused {
			t.Fatalf("refused, it ends with %+v, %v", got, err)
		}
		s.picks(stripetest.Good)
	}},
	{"nobody confirmed it", stripetest.Asks, func(t *testing.T, s *shop, send func() (pay.Result, error)) {
		if got, err := send(); err != nil || got.Outcome != pay.ToConfirm {
			t.Fatalf("it ends with %+v, %v, want that it waits", got, err)
		}
	}},
}

// TestAChangeIsNotTakenForAnother: a bigger plan with an extra came to nothing, and the plan
// alone was paid after it. All that was paid is a part of the first wish, which doesn't make it
// done: the organization would have an extra that nobody pays.
func TestAChangeIsNotTakenForAnother(t *testing.T) { // PAY-AC10, design E5 and E34
	t.Parallel()
	for _, one := range notMade {
		for _, later := range []time.Duration{time.Minute, 2 * time.Hour, 25 * time.Hour} {
			t.Run(one.name+", sent again after "+later.String(), func(t *testing.T) {
				t.Parallel()
				s := opened(t)
				s.bought(one.card, s.small)
				send := func() (pay.Result, error) {
					return s.client.Change(t.Context(), aKey, s.subscription, []string{s.big, s.extra}, s.at)
				}
				one.does(t, s, send)
				s.Advance(s.Now().Add(10 * time.Minute))
				got, err := s.client.Change(t.Context(), "the plan alone", s.subscription, []string{s.big}, s.Now())
				s.confirms(t, got, err)
				s.Advance(s.Now().Add(later))
				s.staysChanged(t, send, s.big)
			})
		}
	}
}

// staysChanged sends an old change again, which finds that things have changed and does nothing.
func (s *shop) staysChanged(t *testing.T, send func() (pay.Result, error), prices ...string) {
	t.Helper()
	before := s.has()
	if got, err := send(); !errors.Is(err, pay.ErrChanged) || errors.Is(err, pay.ErrAway) || got != (pay.Result{}) {
		t.Errorf("the old one ends with %+v, %v, want that things have changed", got, err)
	}
	if after := s.has(); after != before {
		t.Errorf("Stripe has\n%s\nwant what it had:\n%s", after, before)
	}
	if got := s.stands(t); !slices.Equal(ids(got.Prices), sorted(prices...)) {
		t.Errorf("it stands as %+v", got)
	}
}

// TestAChangeConfirmedOnItsPageIsMade: Stripe finishes it, and we weren't there.
func TestAChangeConfirmedOnItsPageIsMade(t *testing.T) { // PAY-AC10, design E33
	t.Parallel()
	for _, one := range []struct {
		name  string
		next  bool // an extra is bought after it
		later time.Duration
		done  bool
	}{
		{"soon", false, time.Minute, true},
		{"the next day", false, 25 * time.Hour, true},
		{"in the next month", false, 20 * 24 * time.Hour, true},
		{"soon, with an extra bought since", true, time.Minute, true},
		{"the next day, with an extra bought since", true, 25 * time.Hour, false},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(stripetest.Asks, s.small)
			send := func() (pay.Result, error) {
				return s.client.Change(t.Context(), aKey, s.subscription, []string{s.big}, s.at)
			}
			got, err := send()
			if got.Outcome != pay.ToConfirm {
				t.Fatalf("it ends with %+v, %v, want that it waits", got, err)
			}
			s.Advance(s.Now().Add(10 * time.Minute))
			s.confirms(t, got, err)
			s.picks(stripetest.Good) // this bank would ask about the next month too
			has := []string{s.big}
			if one.next {
				s.Advance(s.Now().Add(10 * time.Minute))
				has = append(has, s.extra)
				got, err := s.client.Change(t.Context(), "an extra", s.subscription, has, s.Now())
				s.confirms(t, got, err)
			}
			s.Advance(s.Now().Add(one.later))
			if !one.done {
				s.staysChanged(t, send, has...)
				return
			}
			before := s.has()
			if got, err := send(); err != nil || got != (pay.Result{Outcome: pay.Done}) {
				t.Errorf("sent again it ends with %+v, %v, want that it is done", got, err)
			}
			if after := s.has(); after != before {
				t.Errorf("Stripe has\n%s\nwant what it had:\n%s", after, before)
			}
		})
	}
}

// TestTwoChangesAreToldApartByTheWholeKey, and not by how it begins.
func TestTwoChangesAreToldApartByTheWholeKey(t *testing.T) { // PAY-AC10, design E5
	t.Parallel()
	long := strings.Repeat("a-wish-", 30) // 210 letters
	for _, keys := range [][2]string{{"wish-1", "wish-10"}, {"wish-10", "wish-1"}, {"wish-1", "wish-1/0"}, {"wish-1", "Wish-1"}, {"wish-1", "a wish-1"}, {long + "1", long + "2"}} {
		for _, card := range []stripetest.Card{stripetest.Good, stripetest.Asks} {
			t.Run(fmt.Sprintf("%.12s (%d) and %.12s (%d), with the card %s", keys[0], len(keys[0]), keys[1], len(keys[1]), card), func(t *testing.T) {
				t.Parallel()
				s := opened(t)
				s.bought(card, s.small)
				s.Advance(s.Now().Add(10 * time.Minute))
				made := func() (pay.Result, error) {
					return s.client.Change(t.Context(), keys[1], s.subscription, []string{s.big}, s.at.Add(10*time.Minute))
				}
				got, err := made()
				s.confirms(t, got, err)
				s.Advance(s.Now().Add(2 * time.Hour))
				if got, err := made(); err != nil || got != (pay.Result{Outcome: pay.Done}) {
					t.Errorf("the one that was made ends with %+v, %v, want that it is done", got, err)
				}
				s.staysChanged(t, func() (pay.Result, error) {
					return s.client.Change(t.Context(), keys[0], s.subscription, []string{s.big, s.extra}, s.at)
				}, s.big)
			})
		}
	}
}

// TestWhatAChangeLeavesAtStripeHoldsNoSecret, and takes nothing away that we need there.
func TestWhatAChangeLeavesAtStripeHoldsNoSecret(t *testing.T) { // PAY-R15
	t.Parallel()
	for _, card := range []stripetest.Card{stripetest.Good, stripetest.Asks} {
		t.Run("with the card "+string(card), func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.bought(card, s.small)
			looks := func(when string) {
				for _, where := range []string{"subscriptions", "invoices", "customers"} {
					all, err := json.Marshal(s.all(where))
					if err != nil {
						t.Fatal(err)
					}
					for _, secret := range []string{stripetest.Key, stripetest.Secret} {
						for _, part := range []string{secret[:12], secret[len(secret)-8:]} {
							if strings.Contains(string(all), part) {
								t.Errorf("%s, the %s hold a part of a secret", when, where)
							}
						}
					}
				}
				if got := s.stands(t); got.Organization != "org-1" {
					t.Errorf("%s, it is of the organization %q", when, got.Organization)
				}
			}
			got, err := s.client.Change(t.Context(), aKey, s.subscription, []string{s.big}, s.at)
			looks("asked for")
			s.confirms(t, got, err)
			looks("made")
		})
	}
}
