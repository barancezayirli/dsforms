package hosted_test

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A program that stops on its way between Stripe and the copy (T21 of phase 3, PAY-AC32). A
// thing that is paid is given once and its money is taken once, wherever that is. The driver is
// in look_test.go, till_test.go and background_test.go.

// mortal is Stripe for a program that is killed at one of its steps. Each question is one, and
// so is its answer: between the two Stripe has done it, and nobody here knows.
type mortal struct {
	hosted.Till
	life  *life
	asked atomic.Int64
}

func inLife[T any](m *mortal, ask func() (T, error)) (T, error) {
	var none T
	if !m.life.step("") {
		return none, errKilled
	}
	m.asked.Add(1)
	got, err := ask()
	if !m.life.step("") {
		return none, errKilled
	}
	return got, err
}

func (m *mortal) Catalogue(ctx context.Context) ([]pay.Product, error) {
	return inLife(m, func() ([]pay.Product, error) { return m.Till.Catalogue(ctx) })
}

func (m *mortal) Subscription(ctx context.Context, id string) (pay.Subscription, error) {
	return inLife(m, func() (pay.Subscription, error) { return m.Till.Subscription(ctx, id) })
}

func (m *mortal) Subscriptions(ctx context.Context, customer, after string) (some []pay.Subscription, next string, err error) {
	some, err = inLife(m, func() (all []pay.Subscription, err error) {
		all, next, err = m.Till.Subscriptions(ctx, customer, after)
		return all, err
	})
	return some, next, err
}

func (m *mortal) Payer(ctx context.Context, payment string) (string, error) {
	return inLife(m, func() (string, error) { return m.Till.Payer(ctx, payment) })
}

func (m *mortal) Checkout(ctx context.Context, key string, order pay.Order) (pay.Page, error) {
	return inLife(m, func() (pay.Page, error) { return m.Till.Checkout(ctx, key, order) })
}

func (m *mortal) EndCheckout(ctx context.Context, page string) (pay.PageEnd, error) {
	return inLife(m, func() (pay.PageEnd, error) { return m.Till.EndCheckout(ctx, page) })
}

func (m *mortal) ReadCheckout(ctx context.Context, page string) (pay.PageEnd, error) {
	return inLife(m, func() (pay.PageEnd, error) { return m.Till.ReadCheckout(ctx, page) })
}

func (m *mortal) EndNow(ctx context.Context, key, subscription string) error {
	_, err := inLife(m, func() (struct{}, error) { return struct{}{}, m.Till.EndNow(ctx, key, subscription) })
	return err
}

func (m *mortal) Pause(ctx context.Context, subscription string, since time.Time) error {
	_, err := inLife(m, func() (struct{}, error) { return struct{}{}, m.Till.Pause(ctx, subscription, since) })
	return err
}

func (m *mortal) GoOn(ctx context.Context, subscription string) error {
	_, err := inLife(m, func() (struct{}, error) { return struct{}{}, m.Till.GoOn(ctx, subscription) })
	return err
}

func (m *mortal) PayBack(ctx context.Context, key, invoice string) (pay.Money, error) {
	return inLife(m, func() (pay.Money, error) { return m.Till.PayBack(ctx, key, invoice) })
}

func (m *mortal) PayAgain(ctx context.Context, key, invoice string) (pay.Result, error) {
	return inLife(m, func() (pay.Result, error) { return m.Till.PayAgain(ctx, key, invoice) })
}

func (m *mortal) StopTries(ctx context.Context, key, invoice string) error {
	_, err := inLife(m, func() (struct{}, error) { return struct{}{}, m.Till.StopTries(ctx, key, invoice) })
	return err
}

func (m *mortal) ChangeLater(ctx context.Context, key, subscription string, prices []string) error {
	_, err := inLife(m, func() (struct{}, error) { return struct{}{}, m.Till.ChangeLater(ctx, key, subscription, prices) })
	return err
}

func (m *mortal) PayBackPart(ctx context.Context, key, invoice string, inAll pay.Money) (pay.Money, error) {
	return inLife(m, func() (pay.Money, error) { return m.Till.PayBackPart(ctx, key, invoice, inAll) })
}

// killedAnywhere does something in a shop of its own for each step before which something was
// written, sent or asked of Stripe, by a program that is killed there. Unlike killedAtEach, what
// Stripe has then is of the same moment.
func killedAnywhere(t *testing.T, makes func(t *testing.T) *shop, do func(r *running), after func(t *testing.T, s *shop)) {
	t.Helper()
	var at []int
	lives := func(s *shop, ends int) (steps int) {
		m := &mortal{Till: s.client}
		r := s.starts(setup{till: m, ends: ends})
		m.life = r.life
		if ends < 0 {
			asked := int64(0)
			r.life.each = func() {
				if now := m.asked.Load(); r.written() || now > asked || r.life.sent == r.life.at-1 {
					asked, at = now, append(at, r.life.at)
				}
			}
		}
		return r.lives(func() { do(r) })
	}
	steps := lives(makes(t), -1)
	at = append(at, steps) // and before the last thing it does
	t.Logf("of %d steps it is killed at %d", steps, len(at))
	if len(at) < 8 {
		t.Fatal("this tests little")
	}
	for _, n := range slices.Compact(at) {
		t.Run(fmt.Sprint("at step ", n), func(t *testing.T) {
			t.Parallel()
			s := makes(t)
			lives(s, n)
			s.outside.mu.Lock()
			s.life = nil
			s.outside.mu.Unlock()
			after(t, s)
		})
	}
}

// toldAfterAKill is how often whoever runs the service hears in the end of one thing that a killed
// program was at: once, and twice only where the email had gone out and the program was killed
// before it noted that. How many steps lie between the two says nothing, as a night goes on with
// other organizations meanwhile. It is asked before the next start.
func (s *shop) toldAfterAKill() (want int) {
	s.t.Helper()
	want = 1
	s.by(func(m *service.Main) error {
		notes, err := m.Seconds()
		for _, note := range notes {
			if len(s.written()) == 1 && !note.Told {
				want = 2
			}
		}
		return err
	})
	return want
}

// TestKilledAtEachStepOfAFirstPayment, from the news on: after the next start the plan is there,
// paid once, and each message that waited is in the inbox once.
func TestKilledAtEachStepOfAFirstPayment(t *testing.T) { // PAY-AC32, PAY-R7, design E3, E4
	t.Parallel()
	s, r := opensAt(t, 1, march)
	s.comes(0, 0, march.Add(-time.Hour), "m1", "s1", "m2")
	customer, _ := s.buys(0, "small", "mail")
	s.hears(r)
	r.stops()
	s.till = s.client // which is only asked here, so what it has is the same at each step
	killedAtEach(t, s.folder, func(r *running) {
		r.LookAtStripe(context.Background())
		r.LookAtChanges(context.Background())
	}, func(t *testing.T, f *left) {
		one := &shop{folder: f.folder}
		r := f.starts(setup{})
		r.catchesUp()
		r.looks()
		f.is("PAY-AC32 a minute after the next start it has", one.gets(0), "Small with 470 emails")
		f.later(march.Add(16 * time.Hour))
		r.round()
		f.is("PAY-AC32 after the next night it has", one.gets(0), "Small with 470 emails")
		f.is("PAY-AC32 in the inbox are", f.where(0), "m1 in, m2 in, s1 in")
		f.onceEach(append(both(0, "m1", "m2"), welcomed("s1")...)...)
	})
	s.is("PAY-AC32 there are", s.money(customer), "1 taken, 0 back")
}

// TestKilledAtEachStepOfASecondSubscription, which is ended and paid back once.
func TestKilledAtEachStepOfASecondSubscription(t *testing.T) { // PAY-AC32, design E6
	t.Parallel()
	killedAnywhere(t, func(t *testing.T) *shop {
		s, r := opensAt(t, 1, march)
		customer, _ := s.buys(0, "small")
		s.hears(r)
		r.catchesUp()
		s.at(march.Add(time.Hour))
		s.buysAgain(0, customer, "big")
		s.hears(r)
		r.stops()
		return s
	}, func(r *running) { r.LookAtStripe(context.Background()) }, func(t *testing.T, s *shop) {
		first, told := s.standing(0), s.toldAfterAKill()
		r := s.opens()
		for range 2 {
			r.catchesUp()
			s.sleeps(r)
		}
		s.is("PAY-AC32 it has", s.gets(0), onSmall)
		s.is("PAY-AC32 the earlier one is", s.status(first.Subscription), "active")
		s.is("PAY-AC32 there are", s.money(first.Customer), "2 taken, 1 back")
		if n := len(s.written()); n != told {
			t.Errorf("PAY-AC32 whoever runs the service was told %d times, want %d", n, told)
		}
		live, _ := s.stripe.Does("GET", "subscriptions", "customer", first.Customer)["data"].([]any)
		s.is("PAY-AC32 at Stripe go on", fmt.Sprint(len(live)), "1")
	})
}

// TestStripeStopsOnTheWayOfASecondOne: it does what it is asked and its answer is lost, or it
// does nothing. The money comes back once.
func TestStripeStopsOnTheWayOfASecondOne(t *testing.T) { // PAY-AC32, PAY-AC10, design E5, E6
	t.Parallel()
	for _, where := range []string{"DELETE /v1/subscriptions/*", "POST /v1/refunds"} {
		for what, how := range map[string]stripetest.Trouble{"away": stripetest.Away, "its answer lost": stripetest.Lost, "a failure": stripetest.Fails} {
			for _, starts := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, %s, started again %v", where, what, starts), func(t *testing.T) {
					t.Parallel()
					s, r := opensAt(t, 1, march)
					customer, _ := s.buys(0, "small")
					s.hears(r)
					r.catchesUp()
					s.at(march.Add(time.Hour))
					second := s.buysAgain(0, customer, "big")
					s.hears(r)
					s.stripe.Meets(where, how)
					r.catchesUp()
					s.is("PAY-AC32 with Stripe stopped on its way it has", s.gets(0), onSmall)
					if starts {
						r.stops()
						r = s.opens()
					}
					for range 2 {
						r.catchesUp()
						s.sleeps(r)
					}
					s.is("PAY-AC32 it has", s.gets(0), onSmall)
					s.is("PAY-AC32 the later one is", s.status(second), "canceled")
					s.is("PAY-AC32 there are", s.money(customer), "2 taken, 1 back")
					s.hasWritten("with a second subscription", 1)
				})
			}
		}
	}
}

// TestStoppedBetweenThePageAndTheNews: the program ends after the payment page is made, after it
// is paid, and after the news is noted. Stripe tells again what wasn't answered 200.
func TestStoppedBetweenThePageAndTheNews(t *testing.T) { // PAY-AC32, PAY-R7
	t.Parallel()
	for _, step := range []string{"the page is made", "it is paid", "the news is noted", "it is looked at"} {
		for _, told := range []bool{true, false} {
			t.Run(fmt.Sprintf("after %s, told again %v", step, told), func(t *testing.T) {
				t.Parallel()
				s, r := opensAt(t, 1, march)
				s.comes(0, 0, march.Add(-time.Hour), "m1", "m2")
				customer, err := s.client.Customer(context.Background(), "", s.ids[0], "zz-0@people.example")
				s.must(err)
				s.customerIs(0, customer)
				page := s.page(0, customer, "small")
				again := func(now string) {
					if now == step {
						r.stops()
						s.at(s.now().Add(time.Minute))
						r = s.opens()
					}
				}
				began := s.told
				again("the page is made")
				s.must(s.stripe.Pays(page.URL, stripetest.Good))
				again("it is paid")
				s.hears(r)
				again("the news is noted")
				r.catchesUp()
				again("it is looked at")
				if told {
					s.tellsAgain(r, s.stripe.News()[began:]...)
				}
				r.catchesUp()
				r.looks()
				s.is("PAY-AC32 it has", s.gets(0), onSmall)
				s.sleeps(r)
				s.is("PAY-AC32 after the night it has", s.gets(0), onSmall)
				s.is("PAY-AC32 in the inbox are", s.where(0), "m1 in, m2 in")
				s.is("PAY-AC32 there are", s.money(customer), "1 taken, 0 back")
				s.hasTold("PAY-AC32 of what came in", both(0, "m1", "m2")...)
			})
		}
	}
}

// TestAStopAtTheFirstOfSeveralLeavesTheNewsOfAll: each piece of news names its organization, and
// none was looked at when the stop came. All of it is still noted, and the next start sees to it.
func TestAStopAtTheFirstOfSeveralLeavesTheNewsOfAll(t *testing.T) { // PAY-AC30, PAY-AC32, PAY-R16, design E5
	t.Parallel()
	const many = 3
	for _, owed := range []bool{false, true} {
		for _, stopped := range []bool{true, false} {
			t.Run(fmt.Sprintf("a second one is owed money %v, the program stops %v", owed, stopped), func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					s, r := opensAt(t, many, march)
					var customers []string
					for n := range many {
						customer, _ := s.buys(n, "small")
						customers = append(customers, customer)
					}
					if owed { // each has paid twice, and nothing could be given back yet
						for n, customer := range customers {
							s.buysAgain(n, customer, "small")
						}
						s.hears(r)
						mended := s.stripe.Breaks("POST /v1/refunds", stripetest.Fails)
						r.catchesUp()
						mended()
					}
					s.unheard()
					noted := func() (news, seconds int) {
						left, err := s.reading().NewsToLookAt(pay.ACustomer)
						s.must(err)
						second, err := s.reading().Seconds()
						s.must(err)
						return len(left), len(second)
					}
					s.sql(-1, "UPDATE stripe_news SET looked = 1") // only news that names its organization is left
					if news, seconds := noted(); news != 0 || (seconds == many) != owed {
						t.Fatalf("%d of the news are noted and %d are owed money, so this tests nothing", news, seconds)
					}
					for n, customer := range customers {
						s.by(func(m *service.Main) error {
							return m.NoteNews(pay.News{ID: fmt.Sprint("evt_zz", n), Kind: "customer.subscription.updated", About: pay.ACustomer, Organization: s.ids[n], Customer: customer, At: s.now()})
						})
					}

					mended := s.stripe.Breaks("GET /v1/subscriptions*", stripetest.Never)
					asked := len(s.stripe.Asked())
					ctx, cancel := context.WithCancel(t.Context())
					defer cancel()
					turn := make(chan struct{})
					go func() { defer close(turn); r.LookAtStripe(ctx) }()
					support.Passes(time.Second) // a call ends after ten
					if len(s.stripe.Asked()) == asked {
						t.Fatal("Stripe wasn't asked, so this tests nothing")
					}
					if stopped {
						r.stops()
					} else {
						cancel()
					}
					<-turn
					r.settled()
					mended()
					if news, seconds := noted(); news != many || (seconds == many) != owed {
						t.Errorf("PAY-AC30 after a stop at the first of them %d of the news are noted, want %d, and %d are owed money", news, many, seconds)
					}

					if stopped {
						r = s.opens()
					}
					r.catchesUp()
					for n, customer := range customers {
						s.is(fmt.Sprintf("PAY-AC30 after the next look number %d has", n), s.gets(n), onSmall)
						if owed {
							s.is(fmt.Sprintf("PAY-AC32 after the next look of number %d there are", n), s.money(customer), "2 taken, 1 back")
						}
					}
					if news, seconds := noted(); news != 0 || seconds != 0 {
						t.Errorf("PAY-AC30 after the next look %d of the news are still noted, and %d are owed money", news, seconds)
					}
					r.stops()
				})
			})
		}
	}
}
