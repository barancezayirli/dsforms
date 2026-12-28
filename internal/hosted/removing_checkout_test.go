package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Somebody stands on the payment page while the organization is deleted (T29 of phase 3). The page
// that is kept as open is closed at Stripe before the last of the organization goes. What was paid
// on it by then is money for nobody, as any other (nobody_test.go): it is ended, whoever runs the
// service is told once, and what was taken after the deletion goes back by itself. The driver is in removing_test.go and
// look_stops_test.go.

// opensPage is an owner of organization n who was led to the payment page, and stands there.
func (s *shop) opensPage(n int) (page pay.Page, customer string) {
	s.t.Helper()
	customer = s.stripe.Does("POST", "customers", "metadata[organization]", s.ids[n])["id"].(string)
	s.customerIs(n, customer)
	page = s.page(n, customer, "small")
	way := service.Checkout{Key: fmt.Sprint("way-", n), By: s.ada, Plan: s.product["small"], Prices: s.priced("small"), Since: s.now()}
	s.by(func(m *service.Main) error {
		return errors.Join(m.KeepCheckout(s.ids[n], way), m.KeepPage(s.ids[n], way.Key, page))
	})
	s.unheard()
	return page, customer
}

// onThePage is a shop of two organizations on the first plan, with somebody of each on the
// payment page.
func onThePage(t *testing.T) (s *shop, pages []pay.Page, customers []string) {
	t.Helper()
	s, r := opensAt(t, 2, march)
	r.stops()
	for n := range s.ids {
		page, customer := s.opensPage(n)
		pages, customers = append(pages, page), append(customers, customer)
	}
	return s, pages, customers
}

func (s *shop) pageIs(page pay.Page) string {
	s.t.Helper()
	return fmt.Sprint(s.stripe.Does("GET", "checkout/sessions/"+page.ID)["status"])
}

// isClosed fails unless the page can't be paid any more, long before it runs out by itself.
func (s *shop) isClosed(when string, page pay.Page) {
	s.t.Helper()
	if !s.now().Before(page.Until) {
		s.t.Fatalf("%s the page has run out by itself, so this tests nothing", when)
	}
	s.is("PAY-AC37 "+when+" the payment page is", s.pageIs(page), "expired")
	if err := s.stripe.Pays(page.URL, stripetest.Good); err == nil {
		s.t.Errorf("PAY-AC37 %s it can still be paid", when)
	}
	s.unheard()
}

// wasEnded fails unless the one payment of organization 0 is for a subscription that has ended, and
// went back or not.
func (s *shop) wasEnded(when, customer string, back bool) {
	s.t.Helper()
	s.is("PAY-AC37 "+when+" its subscription is", s.ofThem(0), "canceled")
	s.is("PAY-AC37 "+when+" there are", s.money(customer), map[bool]string{true: "1 taken, 1 back", false: "1 taken, 0 back"}[back])
}

// namesIt is about the email to whoever runs the service: they find the payment by it.
func (s *shop) namesIt(mail, customer string) {
	s.t.Helper()
	all, _ := s.stripe.Does("GET", "subscriptions", "customer", customer, "status", "all")["data"].([]any)
	if len(all) != 1 {
		s.t.Fatalf("the customer has %d subscriptions, want one", len(all))
	}
	s.names("of what was paid as it was deleted", mail, "A payment for nobody", fmt.Sprint(all[0].(map[string]any)["id"]))
}

// TestThePaymentPageIsClosedWithTheOrganization: whoever stands on it can't pay any more. That of
// another organization stays open, and nobody is written to.
func TestThePaymentPageIsClosedWithTheOrganization(t *testing.T) { // PAY-AC37, PAY-R21, design E23
	t.Parallel()
	s, pages, customers := onThePage(t)
	r := s.opens()
	s.must(r.deletes(0))
	r.settled()
	s.isClosed("once it is deleted", pages[0])
	s.nothingOf("once it is deleted", 0)
	s.sleeps(r)
	s.is("PAY-AC37 the page of the other one is", s.pageIs(pages[1]), "open")
	s.is("PAY-AC37 there are", s.money(customers[0]), "0 taken, 0 back")
	s.hasWritten("where nothing was paid", 0)
}

// TestOneThatStripeNeverAnsweredForIsClosedToo: it was asked for and is there, and here only the
// key is known with which it was asked for.
func TestOneThatStripeNeverAnsweredForIsClosedToo(t *testing.T) { // PAY-AC37, PAY-AC15, design E7
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		b.stripe.Meets("POST /v1/checkout/sessions", stripetest.Lost)
		b.says1("PAY-AC10 with the answer lost", b.goesOn(ada, "small"), noPageNow)
		if way := b.way(); way.Key == "" || way.Page != "" || len(b.canBePaid()) != 1 {
			t.Fatalf("%+v is kept and %q can be paid, so this tests nothing", way, b.canBePaid())
		}
		b.must(b.r.deletes(0))
		b.goes(time.Second)
		b.r.settled()
		b.onlyOpen("once it is deleted", "")
		b.nothingOf("once it is deleted", 0)
	})
}

// TestAPaymentAtAnyMomentOfADeletion: before and after each question that the deletion asks of
// Stripe. Where it is known to be paid before the button does anything, nothing is deleted. Where
// the page is closed by then, nobody can pay. In between it is ended, and told of once. It goes back
// where the organization was deleted by then.
func TestAPaymentAtAnyMomentOfADeletion(t *testing.T) { // PAY-AC37, PAY-AC36, PAY-AC32, design E18, E23
	t.Parallel()
	// deletes presses the button in a shop of its own, where moment comes before and after each question.
	deletes := func(t *testing.T, moment func(s *shop, page pay.Page, at int)) (s *shop, r *running, customer string, steps int, err error) {
		s, pages, customers := onThePage(t)
		l := &life{}
		l.each = func() { moment(s, pages[0], l.at) }
		r = s.starts(setup{till: &mortal{Till: s.client, life: l}})
		err = r.deletes(0)
		r.settled()
		l.mu.Lock()
		defer l.mu.Unlock()
		l.each = nil
		return s, r, customers[0], l.at, err
	}
	_, _, _, steps, err := deletes(t, func(*shop, pay.Page, int) {})
	if err != nil || steps < 4 {
		t.Fatalf("the deletion asks %d questions, %v", steps/2, err)
	}
	const refused, ended, tooLate = "it is refused", "it is ended", "nobody can pay any more"
	var mu sync.Mutex
	ends := map[string]int{}
	t.Run("paid", func(t *testing.T) {
		for n := range steps {
			t.Run(fmt.Sprint("at moment ", n+1), func(t *testing.T) {
				t.Parallel()
				var paid, there error
				s, r, customer, _, err := deletes(t, func(s *shop, page pay.Page, at int) {
					if at == n+1 { // a second after what was before it, and one before what is after it
						s.at(s.now().Add(time.Second))
						_, there = s.reading().Organization(s.ids[0])
						paid = s.stripe.Pays(page.URL, stripetest.Good)
						s.at(s.now().Add(time.Second))
					}
				})
				end := ended
				switch {
				case errors.Is(err, service.ErrPaidFor):
					end = refused
				case err != nil:
					t.Fatal(err)
				case paid != nil:
					end = tooLate
				}
				mu.Lock()
				ends[end]++
				mu.Unlock()
				s.stripeTellsAll(r)
				r.catchesUp()
				for range 2 {
					s.sleeps(r)
				}
				if end == refused {
					s.is("PAY-AC36 paid just before, it has", s.gets(0), onSmall)
					s.is("PAY-AC36 paid just before, there are", s.money(customer), "1 taken, 0 back")
					s.hasWritten("of one that is there and pays", 0)
					return
				}
				s.nothingButNews("nights later", 0)
				if end == tooLate {
					s.is("PAY-AC37 where nobody could pay there are", s.money(customer), "0 taken, 0 back")
					s.hasWritten("where nobody could pay", 0)
					return
				}
				s.wasEnded("paid meanwhile,", customer, there != nil)
				s.namesIt(s.hasWritten("of what was paid meanwhile", 1), customer)
			})
		}
	})
	if !t.Failed() && (ends[ended] == 0 || ends[tooLate] == 0) {
		t.Errorf("the payments ended as %v, so this doesn't test both", ends)
	}
}

// TestAPageIsClosedOnceStripeAnswers: it was away when the button was pressed. The organization is
// found by nobody meanwhile, and the next night or the next start closes the page. What was paid
// on it until then is ended.
func TestAPageIsClosedOnceStripeAnswers(t *testing.T) { // PAY-AC37, PAY-R16, design E18
	t.Parallel()
	for _, paid := range []bool{false, true} {
		for what, goesOn := range map[string]func(s *shop, r *running) *running{
			"the night": func(s *shop, r *running) *running { s.sleeps(r); return r },
			"the next start": func(s *shop, r *running) *running {
				r.stops()
				s.by(func(m *service.Main) error { return m.RoundDone(s.now()) }) // so that no night is due
				r = s.opens()
				r.Start()
				support.Comes(s.t, "nothing to be left to do", func() (any, bool) {
					all, err := r.base.BeingDeleted()
					return fmt.Sprint(all, err), err == nil && len(all) == 0
				})
				return r
			},
		} {
			t.Run(fmt.Sprintf("%s, paid %v", what, paid), func(t *testing.T) {
				t.Parallel()
				s, pages, customers := onThePage(t)
				mended := s.stripe.Breaks("* *", stripetest.Away)
				r := s.opens()
				s.must(r.deletes(0))
				r.settled()
				r.nobodyFinds("while Stripe is away", 0)
				if all, err := r.base.BeingDeleted(); err != nil || len(all) != 1 {
					t.Errorf("PAY-AC37 with the page still open %d deletions are, want 1: %v", len(all), err)
				}
				if paid {
					s.at(s.now().Add(time.Minute))
					s.must(s.stripe.Pays(pages[0].URL, stripetest.Good))
					s.unheard()
				}
				mended()
				r = goesOn(s, r)
				if paid {
					s.wasEnded("after "+what, customers[0], true)
					s.namesIt(s.hasWritten("after "+what, 1), customers[0])
				} else {
					s.isClosed("after "+what, pages[0])
					s.hasWritten("after "+what, 0)
				}
				r.settled()
				s.nothingOf("after "+what, 0)
				s.is("PAY-AC37 the page of the other one is", s.pageIs(pages[1]), "open")
				r.stops()
			})
		}
	}
}

// TestKilledAtEachStepOfClosingAPage: after the next night the page is closed, or what was paid on
// it is ended, and told of, wherever the program stopped.
func TestKilledAtEachStepOfClosingAPage(t *testing.T) { // PAY-AC37, PAY-AC32, design E18
	t.Parallel()
	for _, paid := range []bool{false, true} {
		t.Run(fmt.Sprint("paid ", paid), func(t *testing.T) {
			t.Parallel()
			killedAnywhere(t, func(t *testing.T) *shop {
				s, pages, _ := onThePage(t)
				s.by(func(m *service.Main) error { return m.DeleteOrganization(s.ids[0], called(0), s.ada) })
				s.at(s.now().Add(time.Hour))
				if paid {
					s.must(s.stripe.Pays(pages[0].URL, stripetest.Good))
					s.unheard()
				}
				return s
			}, func(r *running) {
				r.Round(context.Background())
				r.settled()
			}, func(t *testing.T, s *shop) {
				s.t = t
				told := 0
				if paid {
					told = s.toldAfterAKill()
				}
				sessions, _ := s.stripe.Does("GET", "checkout/sessions", "limit", "100")["data"].([]any)
				r := s.opens()
				s.sleeps(r)
				for _, one := range sessions {
					is := one.(map[string]any)
					id, customer := fmt.Sprint(is["id"]), fmt.Sprint(is["customer"])
					if customer == s.standing(1).Customer {
						s.is("PAY-AC37 the page of the other one is", s.pageIs(pay.Page{ID: id}), "open")
						continue
					}
					if paid {
						s.wasEnded("after the next night", customer, true)
						continue
					}
					s.isClosed("after the next night", pay.Page{ID: id, URL: "/c/" + id, Until: time.Unix(int64(is["expires_at"].(float64)), 0)})
				}
				s.sleeps(r)
				s.nothingOf("nights later", 0)
				s.hasWritten("nights later", told)
			})
		})
	}
}

// TestAPageThatIsOverHoldsNothingBack: it ran out by itself, or Stripe has none of this id. The
// organization is gone at once, and nobody hears of a page.
func TestAPageThatIsOverHoldsNothingBack(t *testing.T) { // PAY-AC37, design E18
	t.Parallel()
	for what, over := range map[string]func(s *shop, page pay.Page){
		"it ran out": func(s *shop, page pay.Page) { s.at(page.Until.Add(time.Hour)) },
		"Stripe has none of this id": func(s *shop, _ pay.Page) {
			s.by(func(m *service.Main) error {
				return m.KeepPage(s.ids[0], "way-0", pay.Page{ID: "cs_test_zzNoSuchOne", URL: "https://pay.example/c/none", Until: s.now().Add(time.Hour)})
			})
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s, pages, customers := onThePage(t)
			over(s, pages[0])
			s.unheard()
			r := s.opens()
			s.must(r.deletes(0))
			r.settled()
			s.nothingOf("where "+what, 0)
			s.sleeps(r)
			s.is("PAY-AC37 there are", s.money(customers[0]), "0 taken, 0 back")
			s.hasWritten("where "+what, 0)
		})
	}
}

// slowForm is a form that comes once it is sent.
type slowForm struct{ sent <-chan struct{} }

func (f slowForm) Read([]byte) (int, error) {
	<-f.sent
	return 0, io.EOF
}

// TestNoPageIsOpenedOnceTheDeletionHasBegun: another owner pressed "Go on to payment" while the
// organization was still there, and gets the turn once the page that was open is closed. They are
// answered as for one that isn't there, as by any press that comes later.
func TestNoPageIsOpenedOnceTheDeletionHasBegun(t *testing.T) { // PAY-AC37, PAY-R21, PAY-AC15, design E7, E18
	t.Parallel()
	for what, short := range map[string]string{"the same choice again": "small", "another choice": "big"} {
		for when, waits := range map[string]bool{"waiting for the turn": true, "after the closing": false} {
			t.Run(what+", "+when, func(t *testing.T) {
				t.Parallel()
				atTheTill(t, func(t *testing.T, b *buyer) {
					first := b.ofStripe("before the deletion", b.goesOn(ada, "small"))
					b.opens(mia, b.payFor(short)) // which names the prices
					sent, answer := make(chan struct{}), make(chan got, 1)
					go func() { answer <- b.sendsAt(0, mia, "POST", b.payFor(short), slowForm{sent}) }()
					support.Passes(time.Second)
					closed, letGo := b.stripe.Holds("POST /v1/checkout/sessions/*/expire")
					b.must(b.r.deletes(0))
					<-closed
					if b.pageOf(first.id).status != "expired" || len(answer) != 0 {
						t.Fatal("the page is still open, or the press is answered already, so this tests nothing")
					}
					if !waits {
						letGo()
						support.Passes(time.Second)
					}
					close(sent)
					support.Passes(time.Second)
					letGo()
					g := <-answer
					b.r.settled()
					b.onlyOpen("once it is deleted", "")
					if g.code != http.StatusNotFound {
						t.Errorf("PAY-AC37 the press is answered %d, to %q, want 404: %s", g.code, g.to, g.words)
					}
					b.nothingOf("once it is deleted", 0)
				})
			})
		}
	}
}

// TestARefusalForGoodHoldsNoDeletion: the page was asked for and never answered, and Stripe won't
// ever open one of this kind, nor has it one. So nobody can pay, and the organization goes.
func TestARefusalForGoodHoldsNoDeletion(t *testing.T) { // PAY-AC37, PAY-AC30, design E18
	t.Parallel()
	is := func(s *shop) string {
		s.t.Helper()
		one, err := s.client.Customer(context.Background(), "", s.ids[0], "zz-0@people.example")
		s.must(err)
		return one
	}
	for what, asked := range map[string]func(s *shop) (customer string, prices []string){
		"for a customer that never was": func(s *shop) (string, []string) { return "cus_ofthesandbox", s.priced("small") },
		"for a customer that was deleted": func(s *shop) (string, []string) {
			one := is(s)
			s.stripe.Deletes(one)
			return one, s.priced("small")
		},
		"for a price that never was": func(s *shop) (string, []string) { return is(s), []string{"price_ofthesandbox"} },
		"for a plan that is sold no more": func(s *shop) (string, []string) {
			s.stripe.Does("POST", "products/"+s.product["small"], "active", "false")
			return is(s), s.priced("small")
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, march)
			customer, prices := asked(s)
			s.customerIs(0, customer)
			s.by(func(m *service.Main) error {
				return m.KeepCheckout(s.ids[0], service.Checkout{Key: "way", By: s.ada, Plan: s.product["small"], Prices: prices, Since: s.now()})
			})
			s.unheard()
			s.must(r.deletes(0))
			r.settled()
			s.nothingOf("with a page asked "+what, 0)
			s.hasWritten("with a page asked "+what, 0)
		})
	}
}

// TestARefusalHoldsADeletionOnlyWhileAPageCanBePaid: Stripe doesn't let the service close a page,
// or ask after it, and goes on so. The organization stays while somebody could still pay there,
// and goes once the page has run out by itself.
func TestARefusalHoldsADeletionOnlyWhileAPageCanBePaid(t *testing.T) { // PAY-AC37, design E18
	t.Parallel()
	for refused, answered := range map[string]bool{ // one each, as nothing is asked after a refusal
		"GET /v1/checkout/sessions/*":         true,  // how the page stands
		"POST /v1/checkout/sessions/*/expire": true,  // Stripe itself says later that it has run out
		"GET /v1/checkout/sessions":           false, // is there one after all
		"POST /v1/checkout/sessions":          false,
	} {
		t.Run(refused, func(t *testing.T) {
			t.Parallel()
			s, pages, customers := onThePage(t)
			if !answered {
				s.by(func(m *service.Main) error {
					return m.KeepCheckout(s.ids[0], service.Checkout{Key: "way", By: s.ada, Plan: s.product["small"], Prices: s.priced("small"), Since: s.now()})
				})
			}
			defer s.stripe.Breaks(refused, stripetest.Forbids)() // which fails where nothing asks it
			r := s.opens()
			s.must(r.deletes(0))
			r.settled()
			if all, err := r.base.BeingDeleted(); err != nil || len(all) != 1 {
				t.Errorf("PAY-AC37 while the page can be paid %d deletions are, want 1: %v", len(all), err)
			}
			s.at(pages[0].Until.Add(2 * time.Hour)) // an hour more, as a press is led there again for that long
			s.sleeps(r)
			s.nothingOf("once the page has run out", 0)
			s.is("PAY-AC37 there are", s.money(customers[0]), "0 taken, 0 back")
		})
	}
}
