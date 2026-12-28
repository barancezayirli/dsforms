package hosted_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The night, where Stripe says that it has too many questions (phase 3 end, P2b): the comparison waits as
// long as Stripe says and goes on. That it stops where this lasts is in look_night_test.go too. The clock is
// that of the bubble, so nothing here is waited for.

// theNight is a round at its hour, and how long it takes.
func (s *shop) theNight(r *running) time.Duration {
	s.t.Helper()
	s.nightfall()
	began := time.Now()
	r.round()
	return time.Since(began)
}

// pauses are how long it was after each answer that there are too many questions until the next question.
func (s *shop) pauses(since int) (all []time.Duration) {
	asked := s.stripe.Asked()[since:]
	for i, one := range asked[:max(len(asked)-1, 0)] {
		if one.Status == http.StatusTooManyRequests {
			all = append(all, asked[i+1].At.Sub(one.At))
		}
	}
	return all
}

// TestTheNightWaitsWhereStripeHasTooManyQuestions, and by its end each has what it pays for.
func TestTheNightWaitsWhereStripeHasTooManyQuestions(t *testing.T) { // PAY-AC30, PAY-R16, design E24, phase 3 end P2b
	t.Parallel()
	const payers = 6
	for what, tc := range map[string]struct {
		after       string // as Stripe says when to ask again
		of          func(subscriptions []string) (busy []string)
		least, most time.Duration // of each wait
	}{
		"for one of them, in 7 seconds":             {"7", func(all []string) []string { return []string{"/" + all[2]} }, 7 * time.Second, 9 * time.Second},
		"for one of them, with no word of when":     {"", func(all []string) []string { return []string{"/" + all[2]} }, time.Second, 10 * time.Second},
		"for one of them, with no sense in it":      {"soon", func(all []string) []string { return []string{"/" + all[2]} }, time.Second, 10 * time.Second},
		"for one of them, with a time that is past": {"-3", func(all []string) []string { return []string{"/" + all[2]} }, time.Second, 10 * time.Second},
		"for one of them, in a day":                 {"86400", func(all []string) []string { return []string{"/" + all[2]} }, time.Second, 40 * time.Second},
		"for three of them, in 2 seconds":           {"2", func(all []string) []string { return []string{"/" + all[0], "/" + all[2], "/" + all[5]} }, 2 * time.Second, 4 * time.Second},
		"for the list, in 7 seconds":                {"7", func([]string) []string { return []string{""} }, 7 * time.Second, 9 * time.Second},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, r, all := manyPay(t, payers)
				for _, one := range all {
					s.changesTo(one, "big")
				}
				s.unheard()
				busy := tc.of(all)
				s.stripe.SaysWhen(tc.after)
				for _, one := range busy {
					s.stripe.Meets("GET /v1/subscriptions"+one, stripetest.Busy)
				}
				before := len(s.stripe.Asked())
				if took := s.theNight(r); took >= time.Minute {
					t.Errorf("PAY-R16 the round takes %v, want less than a minute", took)
				}
				waits := s.pauses(before)
				if len(waits) != len(busy) || slices.Min(append(waits, tc.most)) < tc.least || slices.Max(append(waits, 0)) > tc.most {
					t.Errorf("PAY-R16 after %d answers of too many questions the night waits %v, each want %v to %v", len(busy), waits, tc.least, tc.most)
				}
				for n := range payers {
					s.is(fmt.Sprintf("PAY-AC30 after this night number %d has", n), s.gets(n), onBig)
				}
				r.stops()
			})
		})
	}
}

// TestTheNightWaitsNotForeverForAStripeThatStaysBusy: it stops, has asked about one alone and not often, and
// the next night finds all of them.
func TestTheNightWaitsNotForeverForAStripeThatStaysBusy(t *testing.T) { // PAY-AC30, PAY-R16, design E24, phase 3 end P2b
	t.Parallel()
	const payers = 6
	for _, after := range []string{"", "1", "30", "86400"} {
		t.Run(fmt.Sprintf("Retry-After %q", after), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, r, all := manyPay(t, payers)
				for _, one := range all {
					s.changesTo(one, "big")
				}
				s.unheard()
				s.stripe.SaysWhen(after)
				mended := s.stripe.Breaks("GET /v1/subscriptions/*", stripetest.Busy)
				before := len(s.stripe.Asked())
				if took := s.theNight(r); took >= time.Minute {
					t.Errorf("PAY-R16 the round takes %v, want less than a minute", took)
				}
				refused := 0
				for _, one := range s.stripe.Asked()[before:] {
					if one.Status == http.StatusTooManyRequests {
						refused++
					}
				}
				if of, _ := s.askedOf(before); len(of) != 1 || refused < 2 || refused > 10 {
					t.Errorf("PAY-R16 a Stripe that stays busy is asked about %d of %d, and refuses %d times. Want one, and 2 to 10 times", len(of), payers, refused)
				}
				mended()
				s.sleeps(r)
				for n := range payers {
					s.is(fmt.Sprintf("PAY-AC30 the night after it number %d has", n), s.gets(n), onBig)
				}
				r.stops()
			})
		})
	}
}

// TestAStopEndsTheWaitOfTheNight, however long Stripe asks for.
func TestAStopEndsTheWaitOfTheNight(t *testing.T) { // PAY-R16, phase 3 end P2b
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s, r, all := manyPay(t, 3)
		for _, one := range all {
			s.changesTo(one, "big")
		}
		s.unheard()
		s.stripe.SaysWhen("20")
		s.stripe.Meets("GET /v1/subscriptions/*", stripetest.Busy)
		s.nightfall()
		ended := make(chan struct{})
		go func() { defer close(ended); r.Round(t.Context()) }()
		s.goes(time.Second)
		synctest.Wait()
		select {
		case <-ended:
			t.Error("PAY-R16 the night is over a second after Stripe said to ask again in twenty")
		default:
		}
		began := time.Now()
		r.work.Stop()
		<-ended
		if took := time.Since(began); took >= time.Second {
			t.Errorf("PAY-R16 the program ends %v after it was asked to, want at once", took)
		}
		r.stops()
	})
}

// TestNobodyElseWaitsWhereStripeHasTooManyQuestions: a page, a press and a turn of the news have their
// answer at once, whenever Stripe says to ask again.
func TestNobodyElseWaitsWhereStripeHasTooManyQuestions(t *testing.T) { // PAY-R16, PAY-AC10, phase 3 end P2b
	t.Parallel()
	whoPays(t, "small", func(t *testing.T, b *buyer) {
		b.stripe.SaysWhen("5")
		mended := b.stripe.Breaks(all, stripetest.Busy)
		b.inNoTime("the page of payment", func() { b.reads("PAY-AC10", b.opens(ada, thePayments), "can't be shown now") })
		b.inNoTime("the page of a bigger plan", func() { b.reads("PAY-AC10", b.opens(ada, b.payFor("big")), noSumNow) })
		b.inNoTime("to cancel", func() { b.presses1(thePlan+"/cancel", nil) })
		mended()
		b.changesTo(b.standing(0).Subscription, "big")
		mended = b.stripe.Breaks(all, stripetest.Busy)
		b.inNoTime("a turn of the news", func() { b.hears(b.r); b.r.LookAtStripe(t.Context()) })
		mended()
		b.r.catchesUp()
	})
}

// TestOneThatIsGoneIsOneHoweverOftenTheNightAsks: Stripe has no such subscription of one organization, and
// too many questions a step later, about what is owed of a second one. Asked again it is still one that is
// gone, and no trouble with the account: nobody is told of that, and the second night believes the end.
func TestOneThatIsGoneIsOneHoweverOftenTheNightAsks(t *testing.T) { // PAY-AC30, PAY-R16, design E24, E25, phase 3 end P2b
	t.Parallel()
	const trouble = "Stripe says that it has no such subscription"
	for what, tc := range map[string]struct {
		night int // in which of the two Stripe is busy
		all   bool
	}{
		"once in the first night":     {1, false},
		"all through the first night": {1, true},
		"once in the second night":    {2, false},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, r := opensAt(t, 2, march)
				customer, first := s.buys(0, "small")
				s.buys(1, "big")
				s.hears(r)
				r.catchesUp()
				s.at(march.Add(time.Hour))
				mended := s.stripe.Breaks("POST /v1/refunds", stripetest.Fails)
				second := s.buysAgain(0, customer, "small")
				s.unheard()
				_ = s.lookedAt(r, 0)
				s.is("PAY-AC32 the second one is", s.status(second), "canceled")
				s.is("PAY-AC32 and while it can't be given back there are", s.money(customer), "2 taken, 0 back")
				s.unheard()
				s.stripe.Forgets(first)
				for night := 1; night <= 2; night++ {
					over := func() {}
					if about := "GET /v1/subscriptions/" + second; night == tc.night && tc.all {
						over = s.stripe.Breaks(about, stripetest.Busy)
					} else if night == tc.night {
						s.stripe.Meets(about, stripetest.Busy) // for the news, which comes first and waits for nothing
						s.stripe.Meets(about, stripetest.Busy) // for the comparison
					}
					took := s.theNight(r)
					over()
					if waited := took >= time.Second; waited != (night == tc.night) {
						t.Fatalf("in night %d the comparison waited and asked again: %v, so this tests nothing", night, waited)
					}
					for _, one := range s.written() {
						if strings.Contains(one, trouble) {
							t.Errorf("design E25 with one alone that is gone, after night %d whoever runs the service reads:\n%s", night, one)
						}
					}
					s.is(fmt.Sprintf("design E25 gone at Stripe, after night %d it has", night), s.gets(0), []string{onSmall, onStart}[night-1])
				}
				s.is("design E25 the other one has", s.gets(1), onBig)
				mended()
				r.stops()
			})
		})
	}
}
