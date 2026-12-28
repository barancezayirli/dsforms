package main

import (
	"context"
	"net/url"
	"sync"
	"testing"
	"time"

	ofservice "github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/pay"
)

// What is chosen of a plan while something else of the same organization waits for a slow Stripe,
// longer than a page may take (T24 of phase 3, the review's R2). That Stripe is away is something
// else: then a choice is written down, as in hosted_change_waits_test.go.

// slowTill is a way to Stripe that does what it is asked, and keeps one answer back however long
// whoever asks would wait.
type slowTill struct {
	ofservice.Till
	mu   sync.Mutex
	call string // the next one of these is kept back
	done chan struct{}
	free chan struct{}
}

// holds keeps back the answer to the next such call. done is closed once it was done.
func (s *slowTill) holds(call string) (done <-chan struct{}, letGo func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.call, s.done, s.free = call, make(chan struct{}), make(chan struct{})
	free := s.free
	return s.done, sync.OnceFunc(func() { close(free) })
}

func (s *slowTill) is(call string) {
	s.mu.Lock()
	if s.call != call {
		s.mu.Unlock()
		return
	}
	s.call = ""
	done, free := s.done, s.free
	s.mu.Unlock()
	close(done)
	<-free
}

func (s *slowTill) Change(ctx context.Context, wish, subscription string, prices []string, at time.Time) (pay.Result, error) {
	defer s.is("a bigger plan is paid")
	return s.Till.Change(ctx, wish, subscription, prices, at)
}

func (s *slowTill) CancelAtEnd(ctx context.Context, key, subscription string) error {
	defer s.is("the first plan is noted")
	return s.Till.CancelAtEnd(ctx, key, subscription)
}

func (s *slowTill) Subscriptions(ctx context.Context, customer, after string) ([]pay.Subscription, string, error) {
	defer s.is("a look")
	return s.Till.Subscriptions(ctx, customer, after)
}

// TestAChoiceThatDoesNotGetItsTurnChangesNothing: ten seconds go by while the other owner's choice,
// or a look of the service, is under way. The page says that it could not be done, nothing of it is
// written down to be done later, and what was under way ends as if nobody had pressed anything.
func TestAChoiceThatDoesNotGetItsTurnChangesNothing(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-R16, design E4, E7
	t.Parallel()
	chooses := func(c *counter, v *visitor, short string) (string, url.Values) {
		if short == "" {
			return v.root + "/admin" + keepAt, nil
		}
		return c.downOn(v, c.opensPay(v, short))
	}
	for held, first := range map[string]struct {
		notes  []string // nil for nothing noted
		second []string // what the other owner presses meanwhile: a smaller plan, or "" to keep it
		ends   string
	}{
		"a bigger plan is paid":   {[]string{"small"}, []string{"", "start"}, "Huge"},
		"the first plan is noted": {nil, []string{"", "small"}, "Big; then nothing"},
		"a look":                  {[]string{"small"}, []string{"", "start"}, "Big; then Small"},
	} {
		for _, second := range first.second {
			t.Run(held+", and pressed is "+map[bool]string{true: "keep", false: second}[second == ""], func(t *testing.T) {
				t.Parallel()
				c := aPayer(t, midMarch(), "big")
				c.sellsHuge()
				if first.notes != nil {
					c.notes(first.notes...)
				}
				slow := &slowTill{}
				c.startsAgain(func(d *hostedDeps) {
					c.asBefore(d)
					slow.Till, d.till = d.till, slow
				})
				ada, mia := c.owner(), c.anotherOwner()
				path, form := chooses(c, mia, second)
				var begins func()
				switch held {
				case "a bigger plan is paid":
					o := c.offers(ada, "huge")
					begins = func() { ada.post(o.path, o.form) }
				case "the first plan is noted":
					path, form := chooses(c, ada, "start")
					begins = func() { ada.post(path, form) }
				default:
					begins = func() { _ = c.behind.Look(context.WithoutCancel(t.Context()), c.acme) }
				}
				asked, letGo := slow.holds(held)
				defer letGo()
				over := make(chan struct{})
				go func() { defer close(over); begins() }()
				c.awaitsIt("Stripe to be asked: "+held, asked)

				got := make(chan answer, 1)
				go func() { got <- mia.post(path, form) }()
				var a answer
				select {
				case a = <-got:
				case <-time.After(20 * time.Second):
					t.Fatal("design E7 after 20 seconds it is not answered")
				}
				b := plainly(mia.lands(c.notToStripe("design E7", a)))
				notice(t, b, couldNotBe)
				letGo()
				c.awaitsIt("what was under way", over)
				c.settled()
				for range 2 { // and nothing of it comes later
					c.passes(time.Minute)
					c.behind.LookAtStripe(t.Context())
					c.settled()
				}
				c.is("PAY-AC14 in the end Stripe has", c.saidThere(), first.ends)
				mainOf(c.agrees("PAY-AC14 in the end", c.owner())).saysNone(t, "PAY-AC14 in the end", beingAsked)
			})
		}
	}
}
