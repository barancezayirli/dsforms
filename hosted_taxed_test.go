package main

import (
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A smaller plan that Stripe doesn't sell (Q7 of the QA of phase 3), chosen by whoever had something noted for the 1st:
// that stays noted, wherever the program stops and whichever answer is lost. What Stripe answers was tried
// (planning/research/phase-3-stripe.md, 2026-12-28). The rest of Q7 is in internal/hosted/taxed_test.go.

const ofMiddle = "formward=plan place=5 forms=22 users=16 submissions=2600 held_days=21 emails=90 agents=yes"

// notedBefore is what there is and what is noted, the smaller plan that isn't sold, and what the 1st brings.
var notedBefore = map[string]struct {
	paid, notes []string
	wrong       string
	stays, then string // what Stripe has until the 1st, and from then on
	april       []int64
}{
	"it was to end":        {[]string{"big"}, []string{}, "small", "Big; then nothing", "", nil},
	"a smaller plan":       {[]string{"big"}, []string{"small"}, "middle", "Big; then Small", "Small", []int64{1100}},
	"an extra was to stop": {[]string{"big", "mail"}, []string{"big"}, "small", "Big, Email; then Big", "Big", []int64{3300}},
}

// hasNotedBefore is an organization with that, once Stripe doesn't sell the plan that it will choose.
func hasNotedBefore(t *testing.T, name string) *counter {
	t.Helper()
	one := notedBefore[name]
	c := aPayer(t, midMarch(), one.paid...)
	c.alsoSells("middle", "Middle", 2200, ofMiddle)
	c.notes(one.notes...)
	c.is("at first Stripe has", c.saidThere(), one.stays)
	c.inStripe("POST", "products/"+c.product[one.wrong], "tax_code", stripetest.Untaxed)
	return c
}

// staysNoted fails unless what was noted is, an hour and a round later, and comes on the 1st.
func (c *counter) staysNoted(name string) {
	c.t.Helper()
	one := notedBefore[name]
	c.passes(time.Minute)
	c.takesOver()
	c.passes(time.Hour)
	c.behind.Round(c.t.Context())
	c.settled()
	c.is("design E30 Stripe has", c.saidThere(), one.stays)
	ada := c.owner()
	c.agrees("design E30", ada)
	plainly(mainOf(ada.at("/plan"))).saysNone(c.t, "design E30", beingAsked)

	had := len(c.billed())
	c.turnsTo(theFirst(13, 0))
	c.is("PAY-AC14 on April 1 Stripe has", c.saidThere(), one.then)
	if got := c.billed()[had:]; !slices.Equal(got, one.april) || len(c.owed()) > 0 {
		c.t.Errorf("PAY-AC14 for April paid is %v, and open are %v, want %v and none", got, c.owed(), one.april)
	}
	c.agrees("PAY-AC14 on April 1", ada)
}

// TestKilledWhereASmallerPlanIsNotSold at each of its steps.
func TestKilledWhereASmallerPlanIsNotSold(t *testing.T) { // PAY-AC32, PAY-AC14, PAY-R8, design E30, E34, Q7
	t.Parallel()
	for name, one := range notedBefore {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			killedAtEach(t, func(t *testing.T) *counter { return hasNotedBefore(t, name) },
				func(c *counter) { c.sendsDown(c.owner(), one.wrong) },
				func(c *counter) { c.staysNoted(name) })
		})
	}
}

// losesOne is a way to Stripe on which the answer to one request that changes something is lost, once it was done.
type losesOne struct {
	http.RoundTripper
	mu    sync.Mutex
	lives bool // from here on they are counted
	nth   int  // the one that is lost, 0 for none
	asked []string
}

func (l *losesOne) RoundTrip(r *http.Request) (*http.Response, error) {
	a, err := l.RoundTripper.RoundTrip(r)
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.lives || r.Method == http.MethodGet || r.URL.Path == "/v1/invoices/create_preview" {
		return a, err
	}
	if l.asked = append(l.asked, r.URL.Path); len(l.asked) == l.nth && err == nil {
		a.Body.Close()
		return nil, errDead
	}
	return a, err
}

// TestAnAnswerIsLostWhereASmallerPlanIsNotSold, each of them in turn.
func TestAnAnswerIsLostWhereASmallerPlanIsNotSold(t *testing.T) { // PAY-AC14, PAY-R8, PAY-R16, design E7, E30, Q7
	t.Parallel()
	for name, one := range notedBefore {
		lives := func(t *testing.T, nth int) (asked []string) {
			t.Helper()
			c := hasNotedBefore(t, name)
			l := &losesOne{RoundTripper: c.stripe.Transport(), nth: nth}
			c.startsAgain(func(d *hostedDeps) {
				c.asBefore(d)
				d.paidThrough(t, l)
			})
			c.takesOver()
			l.mu.Lock()
			l.lives = true
			l.mu.Unlock()
			c.sendsDown(c.owner(), one.wrong)
			c.settled()
			l.mu.Lock()
			asked = slices.Clone(l.asked)
			l.mu.Unlock()
			if nth > 0 && len(asked) < nth {
				t.Fatalf("only %v were asked, so none of them is lost", asked)
			}
			c.staysNoted(name)
			return asked
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var asked []string
			t.Run("none is lost", func(t *testing.T) { asked = lives(t, 0) })
			if !slices.ContainsFunc(asked, func(path string) bool { return strings.HasPrefix(path, "/v1/subscription_schedules") }) {
				t.Fatalf("Stripe was asked for no schedule, only for %v, so this tests nothing", asked)
			}
			for n, path := range asked {
				t.Run(fmt.Sprintf("answer %d, of %s", n+1, filepath.Base(filepath.Dir(path))), func(t *testing.T) {
					t.Parallel()
					lives(t, n+1)
				})
			}
		})
	}
}
