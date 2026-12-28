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

// What Stripe refuses (Q7 of the QA of phase 3), chosen by whoever had something noted for the 1st: that stays noted, wherever the program stops and whichever answer is lost. What Stripe answers was tried
// (planning/research/phase-3-stripe.md, 2026-12-28). The rest of Q7 is in internal/hosted/taxed_test.go.

const ofMiddle = "formward=plan place=5 forms=22 users=16 submissions=2600 held_days=21 emails=90 agents=yes"

// notedBefore is what there is and what is noted, what is chosen then and Stripe refuses, and what the 1st brings.
var notedBefore = map[string]struct {
	paid, notes []string
	first       func(c *counter, v *visitor) // what an owner chose before, nil for nothing beside the notes
	waits       bool                         // a bigger plan waits for the bank since
	does        func(c *counter, v *visitor)
	wrong       string          // the product that isn't sold, "" where something else is refused
	refuses     string          // the request that is refused then
	card        stripetest.Card // "" for a good one
	stays, then string          // what Stripe has until the 1st, and from then on
	april       []int64
}{
	"a smaller plan, it was to end": {paid: []string{"big"}, notes: []string{}, does: down("small"), wrong: "small", stays: "Big; then nothing"},
	"a smaller plan, a smaller one was noted": {paid: []string{"big"}, notes: []string{"small"}, does: down("middle"), wrong: "middle",
		stays: "Big; then Small", then: "Small", april: []int64{1100}},
	"a smaller plan, an extra was to stop": {paid: []string{"big", "mail"}, notes: []string{"big"}, does: down("small"), wrong: "small",
		stays: "Big, Email; then Big", then: "Big", april: []int64{3300}},
	"a bigger plan, it was to end": {paid: []string{"small"}, notes: []string{}, does: up("big"), wrong: "big", stays: "Small; then nothing"},
	"a bigger plan, an extra was to stop": {paid: []string{"small", "mail"}, notes: []string{"small"}, does: up("big"), wrong: "big",
		stays: "Email, Small; then Small", then: "Small", april: []int64{1100}},
	"a bigger plan that the bank refuses, it was to end": {paid: []string{"small"}, notes: []string{}, does: up("big"), card: stripetest.Refused, stays: "Small; then nothing"},
	"an extra, a smaller plan was noted": {paid: []string{"big"}, notes: []string{"small"}, does: (*counter).sendsEmail, wrong: "mail",
		stays: "Big; then Small", then: "Small", april: []int64{1100}},
	"cancelling, a smaller plan was noted": {paid: []string{"big"}, notes: []string{"small"}, does: pressing(cancelAt), refuses: "POST /v1/subscriptions/*",
		stays: "Big; then Small", then: "Small", april: []int64{1100}},
	"keeping the plan, it was to end": {paid: []string{"big"}, notes: []string{}, does: pressing(keepAt), refuses: "POST /v1/subscriptions/*", stays: "Big; then nothing"},
	"keeping the plan, an extra was stopped and then all was to end": {paid: []string{"big", "mail"}, first: func(c *counter, v *visitor) {
		pressing(c.extraAt("mail")+"/stop")(c, v)
		pressing(cancelAt)(c, v)
	}, does: pressing(keepAt), refuses: "POST /v1/subscription_schedules/*", stays: "Big, Email; then nothing"},
	"a smaller plan while a bigger one waits for the bank, it was to end": {paid: []string{"big"}, notes: []string{}, waits: true, does: down("small"), wrong: "small",
		stays: "Big; then nothing"},
}

func down(short string) func(c *counter, v *visitor) {
	return func(c *counter, v *visitor) { c.t.Helper(); c.sendsDown(v, short) }
}

func up(short string) func(c *counter, v *visitor) {
	return func(c *counter, v *visitor) { c.t.Helper(); c.sends(v, short) }
}

func pressing(path string) func(c *counter, v *visitor) {
	return func(c *counter, v *visitor) { c.t.Helper(); v.post(v.root+"/admin"+path, nil) }
}

// sendsEmail is sends for the extra.
func (c *counter) sendsEmail(v *visitor) {
	c.t.Helper()
	page := plainly(v.get(v.root + "/admin" + c.extraAt("mail")))
	for _, one := range buttonsOf(page) {
		if strings.HasPrefix(one, addFor) {
			v.post(v.fills(page, one, nil))
			return
		}
	}
}

// hasNotedBefore is an organization with that, once Stripe refuses what it will choose.
func hasNotedBefore(t *testing.T, name string) *counter {
	t.Helper()
	one := notedBefore[name]
	c := aPayer(t, midMarch(), one.paid...)
	c.alsoSells("middle", "Middle", 2200, ofMiddle)
	if one.notes != nil {
		c.notes(one.notes...)
	}
	if one.first != nil {
		one.first(c, c.owner())
		c.settled()
	}
	c.is("at first Stripe has", c.saidThere(), one.stays)
	if one.waits {
		c.sellsHuge()
		c.picks(stripetest.Asks)
		c.sends(c.owner(), "huge")
		c.settled()
		if c.subscription()["pending_update"] == nil {
			t.Fatal("nothing waits for the bank, so this tests nothing")
		}
	}
	if one.wrong != "" {
		c.inStripe("POST", "products/"+c.product[one.wrong], "tax_code", stripetest.Untaxed)
	}
	if one.card != "" {
		c.picks(one.card)
	}
	if one.refuses != "" {
		c.stripe.Breaks(one.refuses, stripetest.Refuses)
		method, path, _ := strings.Cut(one.refuses, " ") // once here, for a program that is killed before it asks
		r, err := http.NewRequestWithContext(t.Context(), method, "https://stripe.invalid"+strings.ReplaceAll(path, "*", "zz"), nil)
		c.must(err)
		r.Header.Set("Authorization", "Bearer "+stripetest.Key)
		a, err := c.stripe.Transport().RoundTrip(r)
		c.must(err)
		c.must(a.Body.Close())
		if a.StatusCode != http.StatusBadRequest {
			t.Fatalf("it is answered %d, want 400", a.StatusCode)
		}
	}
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

// TestKilledWhereSomethingIsRefused at each of its steps.
func TestKilledWhereSomethingIsRefused(t *testing.T) { // PAY-AC32, PAY-AC14, PAY-R8, design E30, E34, Q7
	t.Parallel()
	for name, one := range notedBefore {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			killedAtEach(t, func(t *testing.T) *counter { return hasNotedBefore(t, name) },
				func(c *counter) { one.does(c, c.owner()) },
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

// TestAnAnswerIsLostWhereSomethingIsRefused, each of them in turn.
func TestAnAnswerIsLostWhereSomethingIsRefused(t *testing.T) { // PAY-AC14, PAY-R8, PAY-R16, design E7, E30, Q7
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
			one.does(c, c.owner())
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
			if len(asked) == 0 {
				t.Fatal("Stripe was asked to change nothing, so this tests nothing")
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
