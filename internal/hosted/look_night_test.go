package hosted_test

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What a night costs at Stripe, and what it does when Stripe is slow (review I4 of T21). The
// driver is in look_test.go and till_test.go.

// manyPay is a shop in which so many organizations pay, and it is known here.
func manyPay(t testing.TB, organizations int) (s *shop, r *running, subscriptions []string) {
	t.Helper()
	s, r = opensAt(t, organizations, march)
	for n := range organizations {
		_, one := s.buys(n, "small")
		subscriptions = append(subscriptions, one)
	}
	s.hears(r)
	r.catchesUp()
	return s, r, subscriptions
}

// askedOf are the subscriptions that Stripe was asked about one by one since a request, and how
// many requests there were.
func (s *shop) askedOf(since int) (of map[string]bool, requests int) {
	of = map[string]bool{}
	all := s.stripe.Asked()[since:]
	for _, one := range all {
		if id, single := strings.CutPrefix(one.Path, "/v1/subscriptions/"); single && one.Method == "GET" {
			of[id] = true
		}
	}
	return of, len(all)
}

// TestAQuietNightAsksLittle: Stripe's list says that nothing has changed. Beside it a seventh is
// asked about in full, so that each is once a week, also where the program starts anew each day.
func TestAQuietNightAsksLittle(t *testing.T) { // PAY-AC30, PAY-R16, design E24
	t.Parallel()
	s, r, all := manyPay(t, 7)
	s.quietWeek(t, r, all)
}

// mostRequests are those of a night in which nothing is new, and these are asked about in full. The lists of the
// subscriptions, the products, the prices, what was paid back, what is disputed and what was paid lately are six, and
// one who is asked about in full costs three. The sixth is there since T67 of phase 6: a payment whose news never came,
// and that was undone, shows in no other list, and is to be told of the next night (LCH-AC14). It is one page as long as
// no more than a hundred paid.
func mostRequests(of map[string]bool) int { return 6 + 3*len(of) }

// quietWeek is a week of nights with nothing new for these, each of whom is asked about in full once. Whoever paid
// lately is asked about in full too (T67 of phase 6), so it begins once their last payment is two nights old.
func (s *shop) quietWeek(t *testing.T, r *running, all []string) {
	t.Helper()
	payers := len(all)
	for range 2 {
		s.sleeps(r)
	}
	week, singles := map[string]bool{}, 0
	for night := range 7 {
		before := len(s.stripe.Asked())
		s.sleeps(r)
		of, requests := s.askedOf(before)
		singles += len(of)
		// How many of them fall on a night goes by their ids.
		if most := mostRequests(of); len(of) == payers || requests > most { // one is a seventh, more by chance
			t.Errorf("PAY-AC30 night %d, with %d who pay and nothing new, asks about %d of them, with %d requests, want %d at most", night, payers, len(of), requests, most)
		}
		for id := range of {
			week[id] = true
		}
		r.stops()
		r = s.opens()
	}
	if singles != payers {
		t.Errorf("PAY-AC30 in a week of nights with nothing new %d were asked about in full, want each of %d once", singles, payers)
	}
	for n, id := range all {
		if !week[id] {
			t.Errorf("PAY-AC30 in a week of nights nobody asked in full how number %d stands", n)
		}
	}
}

// goesAway is a Stripe that answers until somebody asks about one subscription by itself.
type goesAway struct {
	hosted.Till
	goes func()
}

func (g goesAway) Subscription(ctx context.Context, id string) (pay.Subscription, error) {
	g.goes()
	return g.Till.Subscription(ctx, id)
}

// TestTheNightStopsAskingAStripeThatIsAway or that has too much to do, once it has read the list:
// the others are for the next night. The log says so once.
func TestTheNightStopsAskingAStripeThatIsAway(t *testing.T) { // PAY-R16, design E24
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	const payers = 8
	for _, tc := range []struct {
		what string
		how  stripetest.Trouble
		most int // are asked about
	}{{"too many questions", stripetest.Busy, 1}, {"no answer", stripetest.Away, 5}, {"failures", stripetest.Fails, 5}} {
		t.Run(tc.what, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { // the calls end after a time of their own
				s, r, all := manyPay(t, payers)
				for _, one := range all {
					s.changesTo(one, "big")
				}
				s.unheard()
				r.stops()
				var mended func()
				r = s.starts(setup{till: goesAway{s.client, sync.OnceFunc(func() { mended = s.stripe.Breaks("* *", tc.how) })}})
				before := len(s.stripe.Asked())
				said := ownprocess.Logged(func() { s.sleeps(r) })
				if of, _ := s.askedOf(before); len(of) == 0 || len(of) > tc.most {
					t.Errorf("PAY-R16 with %s the night asks about %d of %d, want %d at most", tc.what, len(of), payers, tc.most)
				}
				if n := strings.Count(said, "Stripe: its subscriptions couldn't be compared"); n != 1 {
					t.Errorf("PAY-R16 with %s the log says %d times that the comparison stopped, want once:\n%s", tc.what, n, said)
				}
				if mended == nil {
					t.Fatal("nobody asked about any of them, so this tests nothing")
				}
				mended()
				s.sleeps(r)
				for n := range payers {
					s.is(fmt.Sprintf("PAY-AC30 the night after %s number %d has", tc.what, n), s.gets(n), onBig)
				}
				r.stops()
			})
		})
	}
}

// TestAStripeThatHangsHoldsNoNight for a minute, however many there are to ask about.
func TestAStripeThatHangsHoldsNoNight(t *testing.T) { // PAY-R16, design E24
	t.Parallel()
	for what, where := range map[string]string{"each one": "GET /v1/subscriptions/*", "the list": "GET /v1/subscriptions", "all": "* *"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, r, all := manyPay(t, 8) // each has ten seconds for an answer
				for _, one := range all {
					s.changesTo(one, "big")
				}
				s.unheard()
				mended := s.stripe.Breaks(where, stripetest.Never)
				s.nightfall()
				began := time.Now()
				r.round()
				if took := time.Since(began); took >= time.Minute {
					t.Errorf("PAY-R16 the night took %v while Stripe didn't answer", took)
				}
				mended()
				s.sleeps(r)
				s.is("PAY-AC30 the night after it has", s.gets(7), onBig)
				r.stops()
			})
		})
	}
}

// TestTheRestOfTheNightGoesOnBesideStripe: what waits is let in by the limits that are known then,
// and the numbers of the month are taken over, while Stripe still hasn't answered.
func TestTheRestOfTheNightGoesOnBesideStripe(t *testing.T) { // PAY-R16, ORG-AC27
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newShop(t, 1)
		s.sets("small", "submissions=2")
		s.at(march)
		r := s.opens()
		r.catchesUp()
		_, subscription := s.buys(0, "small")
		s.hears(r)
		r.catchesUp()
		s.sql(-1, "DELETE FROM to_look_at") // so that the night has it to do
		s.comes(0, 0, march.Add(-2*time.Hour), "m1")
		s.comes(0, 0, march.Add(-time.Hour), "m2")
		s.comes(0, 0, march, "m3")
		s.changesTo(subscription, "big")
		s.unheard()
		mended := s.stripe.Breaks("GET /v1/subscriptions", stripetest.Never)
		s.nightfall()
		var night sync.WaitGroup
		night.Go(func() { r.Round(t.Context()) })
		support.Passes(5 * time.Second) // Stripe has ten for an answer
		s.is("PAY-R16 while Stripe doesn't answer there is", s.where(0), "m1 in, m2 in, m3 waits")
		if own, main := s.counted(0); own == "" || main != own {
			t.Errorf("ORG-AC27 while Stripe doesn't answer the service counts %q, want %q", main, own)
		}
		night.Wait()
		r.settled()
		s.is("PAY-R16 after the night it has", s.gets(0), onSmall)
		mended()
		s.sleeps(r)
		s.is("PAY-R16 the night after it has", s.gets(0), onBig)
		s.is("PAY-R16 the night after there is", s.where(0), "m1 in, m2 in, m3 in")
		r.stops()
	})
}

// byID are the numbers of the organizations in the order of their ids, as a night goes through them.
func (s *shop) byID() (all []int) {
	for n := range s.ids {
		all = append(all, n)
	}
	slices.SortFunc(all, func(a, b int) int { return strings.Compare(s.ids[a], s.ids[b]) })
	return all
}

// TestEachIsAskedAboutOnceAWeekWhoeverComesAndGoes: which seventh of them a night asks about in
// full doesn't go by who else there is.
func TestEachIsAskedAboutOnceAWeekWhoeverComesAndGoes(t *testing.T) { // PAY-AC30, design E24, second review M2
	t.Parallel()
	s, r, all := manyPay(t, 10)
	order, week := s.byID(), map[string]bool{}
	for night := range 7 { // each day the first of them leaves, and all others move up
		s.stripe.Does("DELETE", "subscriptions/"+all[order[night]])
		s.hears(r)
		r.catchesUp()
		before := len(s.stripe.Asked())
		s.sleeps(r)
		of, _ := s.askedOf(before)
		for id := range of {
			week[id] = true
		}
	}
	for _, n := range order[7:] {
		if !week[all[n]] {
			t.Errorf("PAY-AC30 in a week of nights nobody asked in full how number %d stands", n)
		}
	}
}

// TestSomeThatCanNotBeReadHoldUpNoneForEver: the first three by their ids fail each night, by a
// trouble of their own, and nothing of it says that Stripe is away.
func TestSomeThatCanNotBeReadHoldUpNoneForEver(t *testing.T) { // PAY-AC30, PAY-R16, second review I1
	t.Parallel()
	for what, how := range map[string]stripetest.Trouble{"a failure": stripetest.Fails, "an answer that makes no sense": stripetest.Garbled, "no answer": stripetest.Never} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) { // the calls end after a time of their own
				s, r, all := manyPay(t, 8)
				order := s.byID()
				for _, one := range all {
					s.changesTo(one, "big")
				}
				for _, n := range order[:3] {
					s.stripe.Breaks("GET /v1/subscriptions/"+all[n], how)
				}
				s.unheard()
				for range 2 {
					s.sleeps(r)
				}
				for _, n := range order[3:] {
					s.is(fmt.Sprintf("PAY-AC30 after two nights number %d has", n), s.gets(n), onBig)
				}
				for _, n := range order[:3] {
					s.is(fmt.Sprintf("PAY-R16 number %d, which can't be read, has", n), s.gets(n), onSmall)
				}
				r.stops()
			})
		})
	}
}

// TestNewsOfManyWhileStripeHangs: a turn ends before the next would begin, and whoever can be read
// gets its turn, though the others came first and stay as they are.
func TestNewsOfManyWhileStripeHangs(t *testing.T) { // PAY-AC30, PAY-R16, second review M3
	t.Parallel()
	const many = 12
	t.Run("all of it", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, r := opensAt(t, many, march)
			for n := range many {
				s.buys(n, "small")
			}
			s.hears(r)
			mended := s.stripe.Breaks("GET /v1/subscriptions*", stripetest.Never)
			r.takesATurn("a Stripe that hangs")
			mended()
			r.catchesUp()
			for n := range many {
				s.is(fmt.Sprintf("PAY-AC30 once Stripe answers number %d has", n), s.gets(n), onSmall)
			}
			r.stops()
		})
	})
	t.Run("all but the last", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, r := opensAt(t, many, march)
			var all []string
			for n := range many {
				_, one := s.buys(n, "small")
				all = append(all, one)
			}
			for _, one := range all[:many-1] {
				s.stripe.Breaks("GET /v1/subscriptions/"+one, stripetest.Never)
			}
			s.hears(r)
			for range 6 {
				r.takesATurn("a Stripe that hangs")
				support.Passes(oneTurn)
			}
			s.is("PAY-AC30 after six turns the one that can be read has", s.gets(many-1), onSmall)
			r.stops()
		})
	})
}

// TestManyLooksLeaveNoCrowdBehind: a day's news is of a dozen organizations, and what waits for each
// can't be let in yet, since no database can be opened. That is no goroutine for each of them, and
// once there is room again all of them have it.
func TestManyLooksLeaveNoCrowdBehind(t *testing.T) { // PAY-R16, second review N1
	t.Parallel()
	if !ownprocess.Is(t) { // it counts its goroutines
		return
	}
	const many, most = 12, 8
	synctest.Test(t, func(t *testing.T) {
		s := newShop(t, many+1)
		s.by(func(m *service.Main) error {
			_, err := m.SetPlan("theirs", service.PlanChange{Change: hosted.AllOn(20, 20, 0, theirDays)})
			return err
		})
		s.at(march)
		r := s.starts(setup{till: s.client, open: 1})
		r.catchesUp()
		r.looks()
		for n := range many {
			s.comes(n, 0, s.now(), "m1")
			s.buys(n, "small")
		}
		s.hears(r)
		leave := r.stays(r.orgs.Use, many)
		support.Passes(0)
		before := runtime.NumGoroutine()
		r.LookAtStripe(context.Background())
		support.Passes(0) // what only ends is gone
		if more := runtime.NumGoroutine() - before; more > most {
			t.Errorf("PAY-R16 after %d looks %d goroutines more are waiting, want %d at most", many, more, most)
		}
		leave()
		r.settled()
		r.looks()
		for n := range many {
			s.is(fmt.Sprintf("PAY-R7 paid, and number %d has", n), s.where(n), "m1 in")
		}
		r.stops()
	})
}

// TestWhereANightBeginsGoesByTheDay: with too many questions it stops at one of them each night, and
// the program starts anew before the next. In less than three weeks each of the others had its turn.
func TestWhereANightBeginsGoesByTheDay(t *testing.T) { // PAY-AC30, PAY-R16, design E24, third review I2
	t.Parallel()
	for what, bad := range map[string]struct {
		n   int
		how stripetest.Trouble
	}{"one that is too many questions": {1, stripetest.Busy}, "three that fail": {3, stripetest.Fails}} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) { // the calls end after a time of their own
				s, r, all := manyPay(t, bad.n+3)
				order := s.byID()
				for _, one := range all {
					s.changesTo(one, "big")
				}
				for _, n := range order[:bad.n] {
					s.stripe.Breaks("GET /v1/subscriptions/"+all[n], bad.how)
				}
				s.unheard()
				others := func() (has []string) {
					for _, n := range order[bad.n:] {
						has = append(has, s.gets(n))
					}
					return has
				}
				for night := 0; night < 20 && slices.ContainsFunc(others(), func(one string) bool { return one != onBig }); night++ {
					s.sleeps(r)
					s.unheard()
					r.stops()
					r = s.opens()
				}
				s.is("PAY-AC30 after twenty nights at most the others have", fmt.Sprintf("%q", others()), fmt.Sprintf("%q", []string{onBig, onBig, onBig}))
				r.stops()
			})
		})
	}
}

// oneTurn is how long a turn of the news may take: the next one begins after it.
const oneTurn = 45 * time.Second

// takesATurn is a turn of the news, which ends before the next would begin.
func (r *running) takesATurn(what string) {
	r.t.Helper()
	began := time.Now()
	r.catchesUp()
	if took := time.Since(began); took >= oneTurn {
		r.t.Errorf("PAY-R16 with %s one turn of the news takes %v, and the next would begin after %v", what, took, oneTurn)
	}
}

// TestNewsThatNamesNoOrganizationWhileStripeHangs: a turn has its time for all that it asks, also
// for whom such news is about. Whoever is named comes first, though that news came last.
func TestNewsThatNamesNoOrganizationWhileStripeHangs(t *testing.T) { // PAY-AC30, PAY-R16, third review I3
	t.Parallel()
	const many = 12
	for kind, tc := range map[string]struct {
		news  func(s *shop, n int) pay.News
		where string // what is asked for it
	}{
		"a payment": {func(_ *shop, n int) pay.News { return pay.News{Payment: fmt.Sprint("pi_zz", n)} }, "GET /v1/payment_intents/*"},
		"a customer": {func(s *shop, n int) pay.News {
			return pay.News{Customer: fmt.Sprint(s.stripe.Does("POST", "customers", "email", fmt.Sprint("zz", n, "@people.example"))["id"])}
		}, "GET /v1/subscriptions"},
	} {
		t.Run("only "+kind, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, r := opensAt(t, 1, march)
				for n := range many {
					news := tc.news(s, n)
					news.ID, news.Kind, news.About, news.At = fmt.Sprint("evt_zz", n), "charge.refunded", pay.ACustomer, s.now()
					s.by(func(m *service.Main) error { return m.NoteNews(news) })
				}
				if kind == "a payment" {
					s.buys(0, "small")
					s.hears(r)
				}
				mended := s.stripe.Breaks(tc.where, stripetest.Never)
				r.takesATurn("twelve that name only " + kind)
				if kind == "a payment" {
					s.is("PAY-AC30 whoever other news names has after one turn", s.gets(0), onSmall)
				}
				mended()
				for range 3 {
					r.catchesUp()
				}
				left, err := s.reading().NewsToLookAt(pay.ACustomer)
				s.must(err)
				if len(left) != 0 {
					t.Errorf("PAY-AC30 once Stripe answers %d of the news are still to be looked at", len(left))
				}
				r.stops()
			})
		})
	}
	t.Run("all but the last of the payments", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, r := opensAt(t, 1, march)
			for n := range many - 1 {
				s.by(func(m *service.Main) error {
					return m.NoteNews(pay.News{ID: fmt.Sprint("evt_zz", n), Kind: "charge.refunded", About: pay.ACustomer, Payment: fmt.Sprint("pi_zz", n), At: s.now()})
				})
			}
			s.stripe.Breaks("GET /v1/payment_intents/pi_zz*", stripetest.Never)
			customer, _ := s.buys(0, "small")
			s.unheard()
			paid, _ := s.stripe.Does("GET", "charges", "customer", customer)["data"].([]any)
			if len(paid) != 1 {
				t.Fatalf("there are %d payments, want one", len(paid))
			}
			s.by(func(m *service.Main) error {
				return m.NoteNews(pay.News{ID: "evt_zy", Kind: "charge.dispute.created", About: pay.ACustomer, Payment: fmt.Sprint(paid[0].(map[string]any)["payment_intent"]), At: s.now()})
			})
			for range 6 {
				r.takesATurn("eleven payments that nobody can be asked about")
				support.Passes(oneTurn)
			}
			s.is("PAY-AC30 after six turns whoever made the payment that can be read has", s.gets(0), onSmall)
			r.stops()
		})
	})
}

// TestSomeThatCanNotBeReadAreNoStripeThatIsAway: three in a row fail, and Stripe's list still
// answers. So it is their own trouble, and all others have their turn in the same night.
func TestSomeThatCanNotBeReadAreNoStripeThatIsAway(t *testing.T) { // PAY-AC30, PAY-R16, third review M1
	t.Parallel()
	for what, how := range map[string]stripetest.Trouble{"a failure": stripetest.Fails, "an answer that makes no sense": stripetest.Garbled, "no answer": stripetest.Never} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) { // the calls end after a time of their own
				s, r, all := manyPay(t, 8)
				order := s.byID()
				for _, one := range all {
					s.changesTo(one, "big")
				}
				for _, n := range order[2:5] { // wherever the night begins, others come behind them
					s.stripe.Breaks("GET /v1/subscriptions/"+all[n], how)
				}
				s.unheard()
				s.sleeps(r)
				for n, one := range order {
					want := onBig
					if n >= 2 && n < 5 {
						want = onSmall
					}
					s.is(fmt.Sprintf("PAY-AC30 after one night number %d has", one), s.gets(one), want)
				}
				r.stops()
			})
		})
	}
}

// TestAQuietNightReadsItsNotesOnce: which troubles with Stripe were told of is read in one go, and
// where there is no note none is taken away, however many pay.
func TestAQuietNightReadsItsNotesOnce(t *testing.T) { // PAY-R16, ORG-AC30, design E24, third review M5
	t.Parallel()
	s, r, _ := manyPay(t, 4)
	s.nightfall()
	main := dbfail.Watch(t, r.base.DB())
	asked := main.During(func(int) bool { return false }, r.round)
	notes := 0
	for _, who := range main.Who() {
		if strings.Contains(who, "Warn") {
			notes++
		}
	}
	if asked == 0 || notes > 1 {
		t.Errorf("PAY-R16 in a quiet night with 4 who pay the notes of what was told are asked for %d times, among %d questions, want once", notes, asked)
	}
}
