package hosted_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What is paid is what counts (T21 of phase 3): the running service looks at Stripe, whoever or
// whatever gives the reason. The days are in look_days_test.go, what is there twice or gone in
// look_odd_test.go, and a program that stops on its way in look_stops_test.go. The shop is in
// till_test.go. What is expected comes from planning/specs/payments.md, the design's §2, §3 and
// E1 to E6, E22 to E25, and the epic's T21. Every name, number and price is made up.

// march is a day on which things are paid here, eleven days before a month turns.
var march = time.Date(2027, time.March, 20, 12, 0, 0, 0, time.UTC)

// opensAt is a shop on a day, and a program that has read what is sold.
func opensAt(t testing.TB, organizations int, day time.Time) (*shop, *running) {
	t.Helper()
	s := newShop(t, organizations)
	s.at(day)
	r := s.opens()
	r.catchesUp()
	return s, r
}

// at moves the clock of the service and that of Stripe to a moment.
func (s *shop) at(to time.Time) {
	s.t.Helper()
	s.later(to)
	s.stripe.Advance(to)
}

// goes lets time pass here and at Stripe, in a folder whose clock goes on by itself.
func (s *shop) goes(d time.Duration) {
	s.t.Helper()
	support.Passes(d)
	s.stripe.Advance(s.now())
}

// sleeps is the next night, with its round.
func (s *shop) sleeps(r *running) {
	s.t.Helper()
	s.nightfall()
	r.round()
}

// nightfall is the next moment of a round, without one.
func (s *shop) nightfall() {
	s.t.Helper()
	next := time.Date(s.now().Year(), s.now().Month(), s.now().Day(), 3, 30, 0, 0, time.UTC)
	if !next.After(s.now()) {
		next = next.AddDate(0, 0, 1)
	}
	s.at(next)
}

// priced are the ids of the prices of what is sold under these short names.
func (s *shop) priced(products ...string) (all []string) {
	for _, one := range products {
		all = append(all, s.price[one])
	}
	return all
}

// buys is organization n on a payment page, for the first time. The news of it isn't sent.
func (s *shop) buys(n int, products ...string) (customer, subscription string) {
	s.t.Helper()
	return s.stripe.Bought(s.ids[n], stripetest.Good, s.priced(products...)...)
}

// page is a payment page that is open for a customer.
func (s *shop) page(n int, customer string, products ...string) pay.Page {
	s.t.Helper()
	page, err := s.client.Checkout(context.Background(), fmt.Sprint("wish-", len(s.stripe.Asked())), pay.Order{Customer: customer, Organization: s.ids[n], Prices: s.priced(products...),
		Back: "https://forms.example/back", Left: "https://forms.example/left"})
	s.must(err)
	return page
}

// changesTo is a bigger plan or one more extra, paid at once.
func (s *shop) changesTo(subscription string, products ...string) {
	s.t.Helper()
	got, err := s.client.Change(context.Background(), fmt.Sprint("change-", len(s.stripe.Asked())), subscription, s.priced(products...), s.now())
	if err != nil {
		s.t.Fatalf("changing to %v: %+v, %v", products, got, err)
	}
}

// reading is the main database for a look at it. To open it each time takes long.
func (s *shop) reading() *service.Main {
	s.t.Helper()
	if s.aside == nil {
		s.aside = s.main()
	}
	return s.aside
}

// gets is what organization n may use now, by the clock.
func (s *shop) gets(n int) string {
	s.t.Helper()
	p, err := s.reading().InForce(s.ids[n])
	s.must(err)
	return fmt.Sprintf("%s with %d emails", p.Name, p.Emails)
}

func (s *shop) standing(n int) pay.Standing {
	s.t.Helper()
	is, err := s.reading().Standing(s.ids[n])
	s.must(err)
	return is
}

func (s *shop) customerIs(n int, customer string) {
	s.t.Helper()
	s.by(func(m *service.Main) error { return m.KeepCustomer(s.ids[n], customer) })
}

// lookedAt is somebody who is back from the payment page, or any other reason.
func (s *shop) lookedAt(r *running, n int) error {
	s.t.Helper()
	err := r.Look(context.Background(), s.ids[n])
	r.settled()
	return err
}

// status is Stripe's word for a subscription.
func (s *shop) status(subscription string) string {
	s.t.Helper()
	return fmt.Sprint(s.stripe.Does("GET", "subscriptions/"+subscription)["status"])
}

// money is how many payments of a customer were taken, and how many of them given back whole.
func (s *shop) money(customer string) string {
	s.t.Helper()
	taken, back := 0, 0
	all, _ := s.stripe.Does("GET", "charges", "customer", customer, "limit", "100")["data"].([]any)
	for _, one := range all {
		c := one.(map[string]any)
		if c["paid"] != true {
			continue
		}
		taken++
		if c["amount_refunded"] == c["amount"] {
			back++
		} else if c["amount_refunded"] != 0.0 {
			s.t.Errorf("of a payment of %v only %v was given back", c["amount"], c["amount_refunded"])
		}
	}
	return fmt.Sprintf("%d taken, %d back", taken, back)
}

// back is what was given back of each payment of a customer in cents, the oldest first.
func (s *shop) back(customer string) string {
	s.t.Helper()
	var out []string
	all, _ := s.stripe.Does("GET", "charges", "customer", customer, "limit", "100")["data"].([]any)
	for _, one := range slices.Backward(all) {
		if c := one.(map[string]any); c["paid"] == true {
			out = append(out, fmt.Sprint(c["amount_refunded"]))
		}
	}
	return strings.Join(out, " ")
}

// kept is what was taken of a customer and not given back, in cents.
func (s *shop) kept(customer string) (cents int) {
	s.t.Helper()
	all, _ := s.stripe.Does("GET", "charges", "customer", customer, "limit", "100")["data"].([]any)
	for _, one := range all {
		if c := one.(map[string]any); c["paid"] == true {
			cents += int(c["amount"].(float64) - c["amount_refunded"].(float64))
		}
	}
	return cents
}

// asks is how many requests came that these words stand in, such as "GET /v1/subscriptions".
func (s *shop) asks(where string) (n int) {
	for _, one := range s.stripe.Asked() {
		if strings.Contains(one.Method+" "+one.Path, where) {
			n++
		}
	}
	return n
}

// tellsAgain sends news that may have been sent before.
func (s *shop) tellsAgain(r *running, all ...stripetest.News) {
	s.t.Helper()
	for _, one := range all {
		if got := r.posts(bytes.NewReader(one.Body), s.proof(one.Body)); got != http.StatusOK {
			s.t.Fatalf("PAY-AC30 genuine news %s is answered %d, want 200", one.Kind, got)
		}
	}
}

const (
	onStart = "Start with 0 emails"
	onSmall = "Small with 40 emails"
	onBig   = "Big with 410 emails"
)

// TestNewsIsAReasonToAskAndNothingElse: once, twice, a hundred times and the older after the
// newer. The plan is the one that Stripe names when it is asked.
func TestNewsIsAReasonToAskAndNothingElse(t *testing.T) { // PAY-AC30, PAY-R14, design E1
	t.Parallel()
	s, r := opensAt(t, 1, march)
	began := s.told
	_, subscription := s.buys(0, "small")
	s.hears(r)
	r.catchesUp()
	s.is("PAY-AC30 with the news it has", s.gets(0), onSmall)

	s.at(march.Add(time.Hour))
	s.changesTo(subscription, "big")
	all := s.stripe.News()[began:]
	s.unheard()
	for i := len(all) - 1; i >= 0; i-- { // the newest first
		s.tellsAgain(r, all[i])
		r.catchesUp()
		s.is("PAY-AC30 with the news in the wrong order it has", s.gets(0), onBig)
	}
	if n := s.waits(pay.ACustomer); n != 0 {
		t.Errorf("design E3 looked at, %d news still wait", n)
	}
	asked := len(s.stripe.Asked())
	for range 100 {
		s.tellsAgain(r, all[0], all[len(all)-1])
	}
	r.catchesUp()
	s.is("PAY-AC30 with it a hundred times it has", s.gets(0), onBig)
	if n := len(s.stripe.Asked()) - asked; n != 0 {
		t.Errorf("design E1 for news that was looked at Stripe is asked %d times", n)
	}
}

// TestManyNewsOfOneOrganizationAreOneLook: Stripe tells of one payment in eight ways.
func TestManyNewsOfOneOrganizationAreOneLook(t *testing.T) { // PAY-AC30, design E3
	t.Parallel()
	s, r := opensAt(t, 1, march)
	_, subscription := s.buys(0, "small")
	if n := len(s.stripe.News()) - s.told; n < 3 {
		t.Fatalf("Stripe tells of a payment in %d ways, so this tests nothing", n)
	}
	s.hears(r)
	r.catchesUp()
	s.is("PAY-AC30 it has", s.gets(0), onSmall)
	if n := s.asks("GET /v1/subscriptions/" + subscription); n != 1 {
		t.Errorf("design E3 for the news of one payment Stripe is asked how it stands %d times, want once", n)
	}
}

// TestThePlanIsThereWithinAMinute, by the running service and with nobody who opens a page.
func TestThePlanIsThereWithinAMinute(t *testing.T) { // PAY-AC30, PAY-R14, design E2
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newShop(t, 2)
		s.from(march)
		s.roundAt(s.now().Add(-time.Hour))
		s.goes(0)
		r := s.starts(setup{till: s.client, polls: day, clock: time.Now})
		r.Start()
		s.goes(time.Minute)
		before := s.gets(1)
		s.buys(0, "small", "mail")
		s.hears(r)
		s.goes(time.Minute)
		s.is("PAY-AC30 a minute after the news it has", s.gets(0), "Small with 470 emails")

		// Of the second one no news ever comes.
		s.buys(1, "big")
		s.unheard()
		s.goes(time.Hour)
		s.is("design E3 without a reason nobody looks, and it has", s.gets(1), before)
		s.goes(15 * time.Hour) // the round is among them
		s.is("PAY-AC30 after the next night it has", s.gets(1), onBig)
		s.is("PAY-AC30 the first one has", s.gets(0), "Small with 470 emails")
		r.stops()
	})
}

// TestSomebodyBackFromThePaymentPageNeedsNoNews: the page looks by itself. It counts when Stripe
// says "paid" and not when the page was opened or left.
func TestSomebodyBackFromThePaymentPageNeedsNoNews(t *testing.T) { // PAY-AC30, PAY-R7, design E2
	t.Parallel()
	s, r := opensAt(t, 2, march)
	before := s.gets(0)
	for n := range 2 {
		customer, err := s.client.Customer(context.Background(), "", s.ids[n], fmt.Sprint("zz-", n, "@people.example"))
		s.must(err)
		s.customerIs(n, customer)
	}
	page, left := s.page(0, s.standing(0).Customer, "small", "mail"), s.page(1, s.standing(1).Customer, "small")
	for range 3 { // it is open, and somebody has gone back without paying
		s.must(s.lookedAt(r, 0))
		s.is("PAY-R7 with a page that isn't paid it has", s.gets(0), before)
	}
	s.must(s.stripe.Pays(page.URL, stripetest.Good))
	s.is("PAY-R7 paid, and nobody has looked, it has", s.gets(0), before)
	s.must(s.lookedAt(r, 0))
	s.is("PAY-AC30 back from the page it has", s.gets(0), "Small with 470 emails")

	s.at(march.Add(25 * time.Hour)) // the other page has run out
	if err := s.stripe.Pays(left.URL, stripetest.Good); err == nil {
		t.Fatal("the page can still be paid, so this tests nothing")
	}
	s.hears(r)
	r.catchesUp()
	s.sleeps(r)
	s.is("PAY-R7 with a page that has run out it has", s.gets(1), before)
	s.is("PAY-R7 the first one has", s.gets(0), "Small with 470 emails")
}

// TestACardThatIsRefusedPaysNothing, on the page of the first payment.
func TestACardThatIsRefusedPaysNothing(t *testing.T) { // PAY-R7
	t.Parallel()
	s, r := opensAt(t, 1, march)
	before := s.gets(0)
	customer, err := s.client.Customer(context.Background(), "", s.ids[0], "zz-0@people.example")
	s.must(err)
	s.customerIs(0, customer)
	page := s.page(0, customer, "small")
	if err := s.stripe.Pays(page.URL, stripetest.Refused); err == nil {
		t.Fatal("the card is good, so this tests nothing")
	}
	s.must(s.lookedAt(r, 0))
	s.sleeps(r)
	s.is("PAY-R7 with a card that was refused it has", s.gets(0), before)
	s.is("PAY-R7 with a card that was refused there are", s.money(customer), "0 taken, 0 back")
}

// TestNewsThatCanNotBeWorkedOnNow: what can't be noted is told again, and what is noted waits
// until Stripe answers.
func TestNewsThatCanNotBeWorkedOnNow(t *testing.T) { // PAY-AC30, PAY-R16, design E3
	t.Parallel()
	for what, how := range map[string]stripetest.Trouble{"no answer": stripetest.Away, "a failure": stripetest.Fails, "half an answer": stripetest.Garbled, "too many questions": stripetest.Busy} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) { // the calls end after a time of their own
				s, r := opensAt(t, 1, march)
				before := s.gets(0)
				s.buys(0, "small")
				s.sql(-1, "CREATE TRIGGER zz BEFORE INSERT ON stripe_news BEGIN SELECT RAISE(ABORT, 'zz'); END")
				news := s.stripe.News()[s.told]
				if got := r.posts(bytes.NewReader(news.Body), s.proof(news.Body)); got < 500 {
					t.Errorf("PAY-AC30 news that can't be noted is answered %d, want a 5xx", got)
				}
				s.sql(-1, "DROP TRIGGER zz")

				mended := s.stripe.Breaks("* *", how)
				s.hears(r) // answered 200
				for range 3 {
					r.catchesUp()
				}
				s.sleeps(r)
				s.is("PAY-R16 while Stripe is away it has", s.gets(0), before)
				if n := s.waits(pay.ACustomer); n == 0 {
					t.Error("design E3 the news is gone, and nobody has looked")
				}
				r.stops() // it is noted, so another program goes on with it
				mended()
				r = s.opens()
				r.catchesUp()
				s.is("PAY-AC30 when it answers again it has", s.gets(0), onSmall)
				if n := s.waits(pay.ACustomer); n != 0 {
					t.Errorf("design E3 looked at, %d news still wait", n)
				}
				r.stops()
			})
		})
	}
}

// TestTwoLooksAtOneOrganization: the first one has its answer, which is older, only after the
// plan was changed and the second one was asked for. One at another organization doesn't wait.
func TestTwoLooksAtOneOrganization(t *testing.T) { // PAY-AC30, design E4
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s, r := opensAt(t, 2, march)
		_, subscription := s.buys(0, "small")
		s.buys(1, "small")
		s.hears(r)
		r.catchesUp()
		s.at(march.Add(time.Minute))
		other := s.standing(1).Subscription

		done, letGo := s.stripe.Holds("GET /v1/subscriptions/" + subscription)
		defer letGo()
		var both sync.WaitGroup
		both.Go(func() { _ = r.Look(context.Background(), s.ids[0]) })
		support.Within(t, support.Hangs, done, "the first look to have its answer")
		s.later(march.Add(2 * time.Minute))
		s.changesTo(subscription, "big")
		s.changesTo(other, "big")
		asked := len(s.stripe.Asked())
		both.Go(func() { _ = r.Look(context.Background(), s.ids[0]) })
		support.Passes(time.Second) // as far as it can come beside the first
		if n := len(s.stripe.Asked()) - asked; n != 0 {
			t.Errorf("design E4 while the first look waits for its answer the second one has asked Stripe %d times", n)
		}
		apart := make(chan error, 1)
		both.Go(func() { apart <- r.Look(context.Background(), s.ids[1]) })
		support.Passes(time.Second)
		select {
		case err := <-apart:
			if err != nil {
				t.Errorf("design E4 the look at another one: %v", err)
			}
			s.is("design E4 while the first one is looked at the other has", s.gets(1), onBig)
		default:
			t.Error("design E4 the look at another one waits for the first")
		}
		letGo()
		both.Wait()
		r.settled()
		s.is("PAY-AC30 the older answer came last, and it has", s.gets(0), onBig)
		r.stops()
	})
}

// TestAnAnswerIsAsOldAsItsQuestion, however long it was on its way: Stripe may have changed since.
func TestAnAnswerIsAsOldAsItsQuestion(t *testing.T) { // PAY-AC30, design E4
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s, r := opensAt(t, 1, march)
		_, subscription := s.buys(0, "small")
		s.hears(r)
		r.catchesUp()
		for n, where := range []string{"GET /v1/subscriptions", "GET /v1/subscriptions/" + subscription} {
			began := march.Add(time.Duration(n+1) * time.Hour)
			s.later(began)
			done, letGo := s.stripe.Holds(where)
			var look sync.WaitGroup
			look.Go(func() { _ = r.Look(context.Background(), s.ids[0]) })
			support.Within(t, support.Hangs, done, "Stripe to have its answer")
			s.later(began.Add(8 * time.Second))
			letGo()
			look.Wait()
			if at := s.standing(0).Asked; at.After(began) {
				t.Errorf("design E4 with %s asked at %v kept is that it was asked at %v", where, began, at)
			}
		}
		r.stops()
	})
}

// TestManyLooksAtOnce, at two organizations and by every way there is, while they are changed.
func TestManyLooksAtOnce(t *testing.T) { // PAY-AC30, design E4
	t.Parallel()
	s, r := opensAt(t, 2, march)
	_, one := s.buys(0, "small")
	_, other := s.buys(1, "small")
	s.hears(r)
	r.catchesUp()
	var all sync.WaitGroup
	for n := range 16 {
		all.Go(func() {
			switch n % 4 {
			case 0:
				r.LookAtStripe(context.Background())
			case 1:
				r.Round(context.Background())
			default:
				_ = r.Look(context.Background(), s.ids[n%4-2])
			}
		})
	}
	s.changesTo(one, "big")
	s.changesTo(other, "small", "mail")
	all.Wait()
	s.at(march.Add(time.Minute))
	s.hears(r)
	r.catchesUp()
	s.is("PAY-AC30 the first one has", s.gets(0), onBig)
	s.is("PAY-AC30 the other one has", s.gets(1), "Small with 470 emails")
}

// TestNewsOfWhatIsNotOurs is answered 200, changes nothing, and nobody tries it again.
func TestNewsOfWhatIsNotOurs(t *testing.T) { // PAY-AC30, PAY-AC31, design E23
	t.Parallel()
	s, r := opensAt(t, 1, march)
	before := s.gets(0)
	// Of another product on the account: a customer and a subscription without our setting.
	theirs := s.stripe.Does("POST", "customers", "email", "other@example.com")["id"].(string)
	_, price := s.stripe.Sells("Of another shop", 900, nil)
	_, strange := s.stripe.Bought("", stripetest.Good, price)
	s.hears(r)
	r.catchesUp()
	// A customer that nobody here knows, with no word of whose it is.
	for n, news := range []pay.News{
		{Kind: "customer.updated", Customer: theirs}, {Kind: "customer.updated", Customer: "cus_nobody"},
		{Kind: "charge.dispute.created", Payment: "pi_nobody"}, {Kind: "customer.subscription.updated", Organization: "nobody", Customer: "cus_nobody", Subscription: "sub_nobody"},
	} {
		news.ID, news.About, news.At = fmt.Sprint("evt_zz", n), pay.ACustomer, s.now()
		s.by(func(m *service.Main) error { return m.NoteNews(news) })
	}
	r.catchesUp()
	if n := s.waits(pay.ACustomer); n != 0 {
		t.Errorf("PAY-AC30 of news about nobody here %d wait to be tried again", n)
	}
	asked := len(s.stripe.Asked())
	r.catchesUp()
	if n := len(s.stripe.Asked()) - asked; n != 0 {
		t.Errorf("PAY-AC30 for news about nobody here Stripe is asked again, %d times", n)
	}
	s.sleeps(r)
	s.is("PAY-AC30 it has", s.gets(0), before)
	s.is("design E23 the subscription of another shop is", s.status(strange), "active")
	s.hasWritten("about another shop", 0)
}

// TestADisputeNamesOnlyThePayment, so Stripe is asked whose it is.
func TestADisputeNamesOnlyThePayment(t *testing.T) { // PAY-AC30, design E1
	t.Parallel()
	s, r := opensAt(t, 1, march)
	_, subscription := s.buys(0, "small")
	s.hears(r)
	r.catchesUp()
	s.changesTo(subscription, "big")
	s.unheard() // of which nothing is told
	payments, _ := s.stripe.Does("GET", "charges")["data"].([]any)
	payment := payments[0].(map[string]any)["payment_intent"].(string)
	s.by(func(m *service.Main) error {
		return m.NoteNews(pay.News{ID: "evt_zz", Kind: "charge.dispute.created", About: pay.ACustomer, Payment: payment, At: s.now()})
	})
	r.catchesUp()
	s.is("design E1 with the news of a dispute it has", s.gets(0), onBig)
	if n := s.waits(pay.ACustomer); n != 0 {
		t.Errorf("design E1 looked at, %d news still wait", n)
	}
}

// TestACopyFromBeforeAPaymentIsPutBack: by the next night it has what it paid for, whether the
// copy knows its customer or nothing at all.
func TestACopyFromBeforeAPaymentIsPutBack(t *testing.T) { // PAY-AC30, design E24
	t.Parallel()
	s, r := opensAt(t, 3, march)
	_, first := s.buys(0, "small")
	s.hears(r)
	r.catchesUp()
	r.stops()
	before := s.folder.copied(t)

	r = s.opens()
	s.at(march.Add(time.Hour))
	s.changesTo(first, "small", "mail")
	s.buys(1, "big")
	s.hears(r)
	r.catchesUp()
	s.is("first of all it has", s.gets(1), onBig)
	r.stops()

	old := *s
	old.folder, old.aside = before, nil
	old.later(s.now())
	other := old.gets(2)
	s = &old
	r = s.opens()
	s.is("with the copy it has", s.gets(0), onSmall)
	s.sleeps(r)
	s.is("design E24 after a night it has", s.gets(0), "Small with 470 emails")
	s.is("design E24 one the copy knew nothing of has", s.gets(1), onBig)
	s.is("design E24 one that never paid has", s.gets(2), other)
	s.hasWritten("after a copy was put back", 0)
}

// TestTheNightFindsOursAmongManyOthers: Stripe's list has more than one page, and none of the
// first has anything of ours.
func TestTheNightFindsOursAmongManyOthers(t *testing.T) { // PAY-AC30, design E24
	t.Parallel()
	s, r := opensAt(t, 1, march)
	s.buys(0, "small")
	_, price := s.stripe.Sells("Of another shop", 900, nil)
	for range 230 { // Stripe has the newest first
		s.stripe.Bought("", stripetest.Good, price)
	}
	s.unheard()
	before := s.gets(0)
	mended := s.stripe.Breaks("GET /v1/subscriptions", stripetest.Away)
	s.sleeps(r)
	s.is("design E24 with no list it has", s.gets(0), before)
	mended()
	s.sleeps(r)
	s.is("design E24 behind two pages of others it has", s.gets(0), onSmall)
}

// TestWhatChangesAtStripeWithoutUs: somebody works in Stripe itself, or a customer at Link, and
// the news never comes. After the night it is as Stripe says, and nothing is deleted.
func TestWhatChangesAtStripeWithoutUs(t *testing.T) { // PAY-AC30, PAY-R14, design E25
	t.Parallel()
	for what, tc := range map[string]struct {
		do   func(s *shop, subscription string)
		has  string
		noon string // on the 1st
	}{
		"changed":               {func(s *shop, id string) { s.changesTo(id, "big") }, onBig, onBig},
		"cancelled for the 1st": {func(s *shop, id string) { s.must(s.client.CancelAtEnd(context.Background(), "", id)) }, onSmall, onStart},
		"something else noted for the 1st": {func(s *shop, id string) {
			s.must(s.client.ChangeLater(context.Background(), "zz", id, s.priced("small", "mail")))
		}, onSmall, "Small with 470 emails"},
		"ended at once": {func(s *shop, id string) {
			if got := s.stripe.Does("DELETE", "subscriptions/"+id); got["error"] != nil {
				s.t.Fatal(got)
			}
		}, onStart, onStart},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, march)
			_, subscription := s.buys(0, "small")
			s.hears(r)
			r.catchesUp()
			for i := range 6 {
				s.comes(0, 9, s.now(), fmt.Sprint("m", i))
			}
			s.sql(0, "INSERT INTO forms (id, name, email_to) VALUES ('zz1', 'a', 'a@x.example'), ('zz2', 'b', 'b@x.example'), ('zz3', 'c', 'c@x.example'), ('zz4', 'd', 'd@x.example')")
			forms, messages := s.list(0, "SELECT count(*) FROM forms"), s.list(0, "SELECT count(*) FROM submissions")
			tc.do(s, subscription)
			s.unheard()
			s.sleeps(r)
			s.is("design E25 "+what+" it has", s.gets(0), tc.has)
			s.at(time.Date(2027, 4, 1, 12, 0, 0, 0, time.UTC))
			s.unheard()
			s.is("design E25 "+what+", on the 1st, it has", s.gets(0), tc.noon)
			s.sleeps(r)
			s.is("design E25 "+what+", after the 1st, it has", s.gets(0), tc.noon)
			s.is("PAY-R14 its forms are", s.list(0, "SELECT count(*) FROM forms"), forms)
			s.is("PAY-R14 its messages are", s.list(0, "SELECT count(*) FROM submissions"), messages)
			s.hasWritten("about what the customer does", 0)
		})
	}
}

// TestOneThatCanNotBeReadHoldsUpNobody: neither in the night nor by the news.
func TestOneThatCanNotBeReadHoldsUpNobody(t *testing.T) { // PAY-AC30, PAY-R16
	t.Parallel()
	for _, night := range []bool{false, true} {
		for bad := range 3 {
			t.Run(fmt.Sprint("at night ", night, ", number ", bad), func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) { // the calls end after a time of their own
					s, r := opensAt(t, 3, march)
					before := s.gets(bad)
					var subscriptions []string
					for n := range 3 {
						_, one := s.buys(n, "small")
						subscriptions = append(subscriptions, one)
					}
					mended := s.stripe.Breaks("GET /v1/subscriptions/"+subscriptions[bad], stripetest.Fails)
					look := r.catchesUp
					if night {
						s.unheard()
						look = func() { s.sleeps(r) }
					} else {
						s.hears(r)
					}
					look()
					for n := range 3 {
						want := onSmall
						if n == bad {
							want = before
						}
						s.is(fmt.Sprintf("PAY-R16 with number %d not to be read, %d has", bad, n), s.gets(n), want)
					}
					mended()
					look()
					s.is("PAY-R16 when it can be read again it has", s.gets(bad), onSmall)
					r.stops()
				})
			})
		}
	}
}

// bent is a Stripe that says something else of each subscription.
type bent struct {
	hosted.Till
	bend func(s *pay.Subscription)
}

func (b bent) Subscription(ctx context.Context, id string) (pay.Subscription, error) {
	s, err := b.Till.Subscription(ctx, id)
	if err == nil {
		b.bend(&s)
	}
	return s, err
}

func (b bent) Subscriptions(ctx context.Context, customer, after string) ([]pay.Subscription, string, error) {
	all, next, err := b.Till.Subscriptions(ctx, customer, after)
	for i := range all {
		b.bend(&all[i])
	}
	return all, next, err
}

// oddities are what nobody expects of Stripe.
func oddities(s *shop) map[string]func(*pay.Subscription) {
	_, price := s.stripe.Sells("zz-strange name", 987654, nil)
	strange := pay.Price{ID: price, Product: "prod_zzstrange", Sum: pay.Money{Amount: 987654, Currency: "usd"}, Every: "month", Count: 1, TaxIncluded: true, Monthly: true}
	return map[string]func(*pay.Subscription){
		"a state without a name":    func(s *pay.Subscription) { s.State, s.Word = pay.Unsure, "paused" },
		"a product that isn't ours": func(s *pay.Subscription) { s.Prices = []pay.Price{strange} },
		"one more of its products":  func(s *pay.Subscription) { s.Prices = append(s.Prices, strange) },
		"nothing in it":             func(s *pay.Subscription) { s.Prices = nil },
		"a sum below nothing":       func(s *pay.Subscription) { s.Prices[0].Sum.Amount = -987654 },
		"a price without a product": func(s *pay.Subscription) { s.Prices[0].Product = "" },
	}
}

// TestWhatNobodyExpectsChangesNothing, and the log says so without an id, a name or a sum, and
// not each minute.
func TestWhatNobodyExpectsChangesNothing(t *testing.T) { // PAY-R14, PAY-R15, PAY-R16
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	for _, paid := range []bool{false, true} {
		s, r := opensAt(t, 2, march)
		odd := oddities(s)
		s.unheard()
		if paid {
			s.buys(0, "small", "mail")
			s.hears(r)
			r.catchesUp()
		}
		customer, subscription := s.buys(1, "small") // whatever is wrong with the one, the other has it
		if !paid {
			customer, subscription = s.buys(0, "small", "mail")
		}
		s.unheard()
		r.stops()
		before := s.gets(0)
		for what, bend := range odd {
			r := s.starts(setup{till: bent{s.client, func(one *pay.Subscription) {
				if one.Organization == s.ids[0] {
					bend(one)
				}
			}}})
			said := ownprocess.Logged(func() {
				for range 3 {
					_ = s.lookedAt(r, 0)
					r.catchesUp()
				}
				s.sleeps(r)
			})
			s.is(fmt.Sprintf("PAY-R14 (paid before: %v) with %s it has", paid, what), s.gets(0), before)
			s.is("PAY-R14 the other one has", s.gets(1), onSmall)
			if !strings.Contains(said, "Stripe") {
				t.Errorf("PAY-R16 with %s the log says nothing of it:\n%s", what, said)
			}
			if n := strings.Count(said, "\n"); n > 6 {
				t.Errorf("PAY-R16 with %s the log has %d lines:\n%s", what, n, said)
			}
			for _, word := range []string{customer, subscription, "sub_", "cus_", "prod_", "price_", "987654", "zz-", "@", stripetest.Key} {
				if strings.Contains(said, word) {
					t.Errorf("PAY-R15 with %s the log names %q:\n%s", what, word, said)
				}
			}
			r.stops()
		}
	}
}

// TestTheBankIsStillThinking: a first payment that isn't confirmed gives nothing, and neither
// does a bigger plan, which waits beside the one that is paid.
func TestTheBankIsStillThinking(t *testing.T) { // PAY-R7, PAY-AC11, design E33
	t.Parallel()
	s, r := opensAt(t, 2, march)
	before := s.gets(0)
	s.buys(0, "small")
	_, asks := s.stripe.Bought(s.ids[1], stripetest.Asks, s.price["small"])
	s.unheard()
	r.stops()
	thinks := s.starts(setup{till: bent{s.client, func(one *pay.Subscription) {
		if one.Organization == s.ids[0] {
			one.State, one.Word = pay.NotBegun, "incomplete"
		}
	}}})
	s.sleeps(thinks)
	s.is("PAY-R7 while the bank is still thinking it has", s.gets(0), before)
	thinks.stops()
	r = s.opens()
	s.sleeps(r)
	s.is("PAY-R7 when the bank has said yes it has", s.gets(0), onSmall)
	s.is("PAY-R7 the other one has", s.gets(1), onSmall)

	got, err := s.client.Change(context.Background(), "wish-zz", asks, s.priced("big"), s.now())
	s.must(err)
	if got.Page == "" {
		t.Fatalf("the bank asks for nothing (%+v), so this tests nothing", got)
	}
	s.hears(r)
	r.catchesUp()
	s.is("design E33 while a bigger plan waits for the bank it has", s.gets(1), onSmall)
	s.must(s.stripe.Pays(got.Page, ""))
	s.hears(r)
	r.catchesUp()
	s.is("design E33 when the bank has said yes it has", s.gets(1), onBig)
}

// TestAnotherOrganizationsSubscriptionIsNotMine: the customer of the one has something that is
// in the name of the other.
func TestAnotherOrganizationsSubscriptionIsNotMine(t *testing.T) { // PAY-AC30, PAY-R15
	t.Parallel()
	s, r := opensAt(t, 2, march)
	customer, _ := s.buys(0, "small")
	s.hears(r)
	r.catchesUp()
	s.must(s.stripe.Pays(s.page(1, customer, "big").URL, stripetest.Good))
	s.unheard()
	for range 2 {
		if err := s.lookedAt(r, 0); err != nil {
			t.Error(err)
		}
	}
	s.is("PAY-R15 it has", s.gets(0), onSmall)
	s.is("PAY-R15 it is paid by", s.money(customer), "2 taken, 0 back")
}

// TestWhoeverHasNoCustomerAsksNothing: nor does a service without Stripe.
func TestWhoeverHasNoCustomerAsksNothing(t *testing.T) { // PAY-AC5, PAY-R4, design E3
	t.Parallel()
	s, r := opensAt(t, 1, march)
	asked, before := len(s.stripe.Asked()), s.gets(0)
	s.must(s.lookedAt(r, 0))
	if n := len(s.stripe.Asked()) - asked; n != 0 {
		t.Errorf("design E3 about one that Stripe doesn't know it is asked %d times", n)
	}
	r.stops()
	without := s.starts(setup{})
	s.must(s.lookedAt(without, 0))
	without.catchesUp()
	without.round()
	s.is("PAY-R4 without Stripe it has", s.gets(0), before)
	if n := len(s.stripe.Asked()) - asked; n != 0 {
		t.Errorf("PAY-R4 without Stripe it is asked %d times", n)
	}
}

// TestAStopDoesNotWaitForStripe longer than a call takes, and leaves all as it was.
func TestAStopDoesNotWaitForStripe(t *testing.T) { // PAY-R16
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s, r := opensAt(t, 3, march)
		before := s.gets(0)
		for n := range 3 {
			s.buys(n, "small")
		}
		s.hears(r)
		mended := s.stripe.Breaks("* *", stripetest.Never)
		began := time.Now()
		var look sync.WaitGroup
		look.Go(func() { r.LookAtStripe(context.Background()) })
		support.Passes(time.Second)
		r.stops()
		look.Wait()
		if took := time.Since(began); took > 20*time.Second { // a call ends after ten, and there may be another

			t.Errorf("PAY-R16 the stop took %v while Stripe didn't answer", took)
		}
		mended()
		s.is("PAY-R16 stopped on its way it has", s.gets(0), before)
		r = s.opens()
		r.catchesUp()
		s.is("PAY-AC30 after the next start it has", s.gets(2), onSmall)
		r.stops()
	})
}
