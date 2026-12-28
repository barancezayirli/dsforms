package hosted_test

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A month that isn't paid (T27 of phase 3), where two things meet: it is paid at each moment of
// being ended or tried again, and the program stops at each of them. Whatever it was, in the end
// the organization has the plan or its money, and never both or neither (PAY-R14). The driver is
// in failed_test.go and look_stops_test.go.

// between stands on the way to Stripe. While it is set, meets is told of each request before it
// goes out, by its number: with cut it doesn't arrive, and with lost only its answer is.
type between struct {
	to http.RoundTripper

	mu    sync.Mutex
	came  []string
	meets func(n int) (cut, lost bool)
}

func (b *between) RoundTrip(r *http.Request) (*http.Response, error) {
	b.mu.Lock()
	meets := b.meets
	if meets != nil {
		b.came = append(b.came, r.Method+" "+r.URL.Path)
	}
	n := len(b.came)
	b.mu.Unlock()
	cut, lost := false, false
	if meets != nil {
		cut, lost = meets(n)
	}
	if cut {
		if r.Body != nil {
			_ = r.Body.Close()
		}
		return nil, errors.New("the connection was cut")
	}
	answer, err := b.to.RoundTrip(r)
	if lost && err == nil {
		_ = answer.Body.Close()
		return nil, errors.New("the connection was cut")
	}
	return answer, err
}

func (b *between) from(meets func(n int) (cut, lost bool)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.came, b.meets = nil, meets
}

// requests are those that came since from.
func (b *between) requests() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.came)
}

// opensBetween is opensAt for one organization, with this way to Stripe.
func opensBetween(t testing.TB, day time.Time) (b *between, s *shop, r *running) {
	t.Helper()
	s = newShop(t, 1)
	b = s.goesBetween()
	s.at(day)
	r = s.opens()
	r.catchesUp()
	return b, s, r
}

// goesBetween has the service of a shop ask its Stripe by this way.
func (s *shop) goesBetween() *between {
	s.t.Helper()
	b := &between{to: s.stripe.Transport()}
	client, err := stripepay.New(stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: "https://stripe.invalid", Direct: b, Now: s.now})
	s.must(err)
	s.client = client
	return b
}

// ready is a shop at a moment in which the next minute has something to do.
type ready struct {
	*between
	*shop
	r                      *running
	customer, subscription string
}

// owingUntil is owing at a later moment.
func owingUntil(at time.Time) func(t *testing.T) ready {
	return func(t *testing.T) ready {
		b, s, r := opensBetween(t, firstTry.AddDate(0, 0, -9))
		customer, subscription := s.owes(r, stripetest.Refused)
		s.leapsTo(r, at.Add(-2*time.Hour))
		s.at(at)
		return ready{b, s, r, customer, subscription}
	}
}

// asksOfAMinute are the requests to Stripe that the next minute of such a shop takes.
func asksOfAMinute(t *testing.T, makes func(t *testing.T) ready) []string {
	t.Helper()
	x := makes(t)
	x.from(func(int) (bool, bool) { return false, false })
	x.r.minute()
	came := x.requests()
	t.Logf("it asks %d times: %s", len(came), strings.Join(came, ", "))
	if !slices.ContainsFunc(came, changes) {
		t.Fatal("nothing is changed at Stripe in that minute, so this tests nothing")
	}
	return came
}

func changes(request string) bool { return !strings.HasPrefix(request, "GET ") }

// atEachRequest does something in a shop of its own for each of them, and after the last one.
func atEachRequest(t *testing.T, makes func(t *testing.T) ready, do func(t *testing.T, n int, x ready)) {
	t.Helper()
	for n := range len(asksOfAMinute(t, makes)) + 1 {
		t.Run(fmt.Sprint(n+1), func(t *testing.T) {
			t.Parallel()
			do(t, n+1, makes(t))
		})
	}
}

// atEachStop has the program stop at each of them, and gives what was started after it. A request
// that changes something has arrived or not. Of one that only reads it doesn't matter.
func atEachStop(t *testing.T, makes func(t *testing.T) ready, do func(t *testing.T, stopped string, r *running, x ready)) {
	t.Helper()
	for n, one := range asksOfAMinute(t, makes) {
		for _, arrives := range []bool{false, true} {
			if arrives && !changes(one) {
				continue
			}
			t.Run(fmt.Sprintf("%d arrives %v", n+1, arrives), func(t *testing.T) {
				t.Parallel()
				x := makes(t)
				do(t, fmt.Sprintf("stopped at request %d, which arrived: %v,", n+1, arrives), x.stopsAt(n+1, arrives), x)
			})
		}
	}
}

// stopsAt has the program do its minute and stop at a request, which arrives or not, and begins it
// again with no news. Then it has a minute, a night and another minute.
func (x ready) stopsAt(n int, arrives bool) *running {
	x.t.Helper()
	x.from(func(is int) (cut, lost bool) { return is > n || is == n && !arrives, is == n && arrives })
	x.r.minute()
	x.r.stops()
	x.from(nil)
	x.unheard()
	r := x.opens()
	r.minute()
	x.sleeps(r)
	r.minute()
	return r
}

// TestPaidWhileItIsBeingEnded, on Stripe's page of the invoice, before each request that the end
// takes: they have the plan, or their money back, with the news of it and without.
func TestPaidWhileItIsBeingEnded(t *testing.T) { // PAY-AC27, PAY-R14, design E11
	t.Parallel()
	for _, told := range []bool{true, false} {
		t.Run(fmt.Sprint("told ", told), func(t *testing.T) {
			t.Parallel()
			atEachRequest(t, owingUntil(twoWeeks.Add(time.Minute)), func(t *testing.T, n int, x ready) {
				page, paid := x.invoices(x.customer, "open")[0], false
				x.from(func(is int) (bool, bool) {
					if is == n {
						paid = x.stripe.Pays(page, stripetest.Good) == nil
					}
					return false, false
				})
				x.r.minute()
				x.from(nil)
				if told {
					x.hears(x.r)
				} else {
					x.unheard()
				}
				x.r.minute()
				x.sleeps(x.r)
				x.leapsTo(x.r, twoWeeks.Add(2*day))
				got := fmt.Sprintf("%s, %s, %s", x.gets(0), x.status(x.subscription), x.money(x.customer))
				want := []string{onStart + ", canceled, 1 taken, 0 back"}
				if paid {
					want = []string{hadAll + ", active, 2 taken, 0 back", onStart + ", canceled, 2 taken, 1 back"}
				}
				if !slices.Contains(want, got) {
					t.Errorf("PAY-R14 paid (%v) before request %d there is %q, want one of %q", paid, n, got, want)
				}
				if got == want[0] && paid {
					x.stillHas("PAY-AC28 paid just in time", x.subscription)
				} else {
					x.isOver(x.r, "PAY-AC27 paid too late or not at all", x.customer, x.subscription)
				}
			})
		})
	}
}

// TestPaidWhileItIsTriedAgain: on the seventh day, on Stripe's page and by our own try with a card
// that is good by now. The month is paid once.
func TestPaidWhileItIsTriedAgain(t *testing.T) { // PAY-AC28, PAY-R14
	t.Parallel()
	atEachRequest(t, func(t *testing.T) ready {
		x := owingUntil(firstTry.Add(7*day + time.Minute))(t)
		x.paysWith(x.customer, stripetest.Slow) // in that minute: else it is tried before
		return x
	}, func(t *testing.T, n int, x ready) {
		page := x.invoices(x.customer, "open")[0]
		x.from(func(is int) (bool, bool) {
			if is == n {
				_ = x.stripe.Pays(page, stripetest.Good) // or else ours was first
			}
			return false, false
		})
		x.r.minute()
		x.from(nil)
		x.leapsTo(x.r, firstTry.Add(9*day))
		x.stillHas("PAY-AC28 paid in two ways at once", x.subscription)
		x.is("PAY-R14 the money is", x.money(x.customer), "2 taken, 0 back")
	})
}

// TestStoppedWhileItIsBeingEnded: at each request, before it arrives and once it has. The next
// start closes what is still open there, and notes the first plan.
func TestStoppedWhileItIsBeingEnded(t *testing.T) { // PAY-AC27, PAY-AC32, PAY-R14, design E11
	t.Parallel()
	atEachStop(t, owingUntil(twoWeeks.Add(time.Minute)), func(t *testing.T, stopped string, r *running, x ready) {
		x.isOver(r, "PAY-AC27 "+stopped, x.customer, x.subscription)
		x.is("PAY-R14 "+stopped+" the money is", x.money(x.customer), "1 taken, 0 back")
	})
}

// TestTriedAgainOnceThroughAStop: at each request of the seventh day. The bank is asked once.
func TestTriedAgainOnceThroughAStop(t *testing.T) { // PAY-AC26, PAY-R14, design E11
	t.Parallel()
	atEachStop(t, owingUntil(firstTry.Add(7*day+time.Minute)), func(t *testing.T, stopped string, r *running, x ready) {
		x.leapsTo(r, firstTry.Add(9*day))
		x.is("design E11 "+stopped+" the cards were", x.cards(x.customer), "4242, 0341 no, 0341 no")
		x.is("design E11 "+stopped+" it has", x.gets(0), hadAll)
	})
}

// The next three are of what this program writes, sends and asks: it is killed at each step of
// it, and the next start does what is missing. Each owner is told once.

func TestKilledAtEachStepOfAMonthThatFails(t *testing.T) { // PAY-AC26, PAY-AC32
	t.Parallel()
	killedOwing(t, firstTry.Add(5*time.Minute), []string{"zz-ada", "zz-ben"}, func(s *shop, r *running, customer, _ string) {
		s.leapsTo(r, firstTry.Add(3*day))
		s.is("design E11 the cards were", s.cards(customer), "4242, 0341 no")
		s.is("PAY-AC26 it has", s.gets(0), hadAll)
	})
}

func TestKilledAtEachStepOfTheSeventhDay(t *testing.T) { // PAY-AC26, PAY-AC32, design E11
	t.Parallel()
	killedOwing(t, firstTry.Add(7*day+time.Minute), []string{"zz-ada"}, func(s *shop, r *running, customer, _ string) {
		s.leapsTo(r, firstTry.Add(9*day))
		s.is("design E11 the cards were", s.cards(customer), "4242, 0341 no, 0341 no")
		s.is("PAY-AC26 it has", s.gets(0), hadAll)
	})
}

func TestKilledAtEachStepOfTheEnd(t *testing.T) { // PAY-AC27, PAY-AC32
	t.Parallel()
	killedOwing(t, twoWeeks.Add(time.Minute), []string{"zz-ada"}, func(s *shop, r *running, customer, subscription string) {
		s.isOver(r, "PAY-AC27", customer, subscription)
	})
}

func killedOwing(t *testing.T, at time.Time, owners []string, check func(s *shop, r *running, customer, subscription string), prepares ...func(s *shop, r *running, customer string)) {
	t.Helper()
	of := &sync.Map{} // of each shop, the customer and the subscription
	killedAnywhere(t, func(t *testing.T) *shop {
		s, r := opensAt(t, 1, firstTry.AddDate(0, 0, -9))
		for _, name := range owners[1:] {
			s.joins(0, name, service.Owner)
		}
		var customer, subscription string
		if at.Before(firstTry.Add(day)) { // nobody here has heard of it yet
			customer, subscription = s.buys(0, "small", "mail")
			s.paysWith(customer, stripetest.Refused)
			s.hears(r)
			r.minute()
			s.at(at)
			s.hears(r)
		} else {
			customer, subscription = s.owes(r, stripetest.Refused)
			s.leapsTo(r, at.Add(-2*time.Hour))
			s.at(at)
		}
		for _, do := range prepares {
			do(s, r, customer)
		}
		r.stops()
		of.Store(s, [2]string{customer, subscription})
		return s
	}, func(r *running) { r.minute() }, func(t *testing.T, s *shop) {
		// One that was handed over and isn't noted yet may have arrived: it goes out once more rather
		// than never. They go one after another, so there is one of these at most.
		noted, err := strconv.Atoi(s.list(-1, "SELECT count(*) FROM payment_emails WHERE sent = 1"))
		s.must(err)
		unsure := len(s.toOwners()) - noted
		if unsure < 0 || unsure > 1 {
			t.Errorf("PAY-AC26 as it is killed %q are out and %d are noted, want one more at most", s.toOwners(), noted)
		}
		r := s.opens()
		r.minute()
		s.sleeps(r)
		r.minute()
		is, _ := of.Load(s)
		check(s, r, is.([2]string)[0], is.([2]string)[1])
		told, want := s.toOwners(), toEach(didNotGo, owners...)
		if once := slices.Compact(slices.Clone(told)); !slices.Equal(once, want) || len(told) > len(want)+unsure {
			t.Errorf("PAY-AC26 the owners were told %q, want each once", told)
		}
	})
}
