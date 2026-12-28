package main

import (
	"cmp"
	"fmt"
	"io"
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
	does        pressIt
	wrong       string          // the product that isn't sold, "" where something else is refused
	refuses     string          // the request that is refused then
	card        stripetest.Card // "" for a good one
	says        string          // what the owner reads then, "" for couldNotBe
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
	"a bigger plan that the bank refuses, it was to end": {paid: []string{"small"}, notes: []string{}, does: up("big"), card: stripetest.Refused,
		says: bankSaidNo + " to Visa ending in " + string(stripetest.Refused) + ". You keep the Small plan.", stays: "Small; then nothing"},
	"an extra, a smaller plan was noted": {paid: []string{"big"}, notes: []string{"small"}, does: addsTheEmail, wrong: "mail",
		stays: "Big; then Small", then: "Small", april: []int64{1100}},
	"cancelling, a smaller plan was noted": {paid: []string{"big"}, notes: []string{"small"}, does: pressing(cancelAt), refuses: anyNote,
		stays: "Big; then Small", then: "Small", april: []int64{1100}},
	"keeping the plan, it was to end": {paid: []string{"big"}, notes: []string{}, does: pressing(keepAt), refuses: anyNote, stays: "Big; then nothing"},
	"keeping the plan, an extra was stopped and then all was to end": {paid: []string{"big", "mail"}, first: func(c *counter, v *visitor) {
		stopsTheEmail(c, v)
		pressing(cancelAt)(c, v)
	}, does: pressing(keepAt), refuses: "POST /v1/subscription_schedules/*", stays: "Big, Email; then nothing"},
	"a smaller plan while a bigger one waits for the bank, it was to end": {paid: []string{"big"}, notes: []string{}, waits: true, does: down("small"), wrong: "small",
		stays: "Big; then nothing"},
}

// anyNote is a request that notes something, of the subscription itself or of its schedule.
const anyNote = "POST /v1/subscription*/*"

// pressIt is what an owner does, with the answer to it.
type pressIt func(c *counter, v *visitor) answer

func down(short string) pressIt {
	return func(c *counter, v *visitor) answer { c.t.Helper(); return c.sendsOn(v, c.payFor(short), goDown) }
}

func up(short string) pressIt {
	return func(c *counter, v *visitor) answer { c.t.Helper(); return c.sendsOn(v, c.payFor(short), upgradeFor) }
}

func pressing(path string) pressIt {
	return func(c *counter, v *visitor) answer { c.t.Helper(); return v.post(v.root+"/admin"+path, nil) }
}

func addsTheEmail(c *counter, v *visitor) answer {
	c.t.Helper()
	return c.sendsOn(v, c.extraAt("mail"), addFor)
}

func stopsTheEmail(c *counter, v *visitor) answer {
	c.t.Helper()
	return pressing(c.extraAt("mail")+"/stop")(c, v)
}

func keepsTheEmail(c *counter, v *visitor) answer {
	c.t.Helper()
	return pressing(c.extraAt("mail")+"/keep")(c, v)
}

// reads is the page on which an owner ends who does that.
func (c *counter) reads(one pressIt, v *visitor) answer {
	c.t.Helper()
	return plainly(must(c.t, v.lands(c.notToStripe("design E7", one(c, v))), http.StatusOK))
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
	if one.waits { // what waits for the bank waits for a day at most, where nothing was chosen after it
		c.passes(25 * time.Hour)
		c.takesOver()
	}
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
				func(c *counter) { _ = one.does(c, c.owner()) },
				func(c *counter) { c.staysNoted(name) })
		})
	}
}

// crossed is a way to Stripe on which something goes wrong at one request that changes something: its answer is lost once
// it was done, or it is refused, and all that come after it too.
type crossed struct {
	http.RoundTripper
	mu      sync.Mutex
	lives   bool // from here on they are counted
	nth     int  // which it is, 0 for none
	refuses bool
	after   func(asked string) // looks at Stripe after each of them, nil for no look
	asked   []string
}

func (l *crossed) RoundTrip(r *http.Request) (*http.Response, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.lives || r.Method == http.MethodGet || r.URL.Path == "/v1/invoices/create_preview" {
		return l.RoundTripper.RoundTrip(r)
	}
	l.asked = append(l.asked, r.Method+" "+r.URL.Path)
	if l.refuses && l.nth > 0 && len(l.asked) >= l.nth {
		const said = `{"error": {"type": "invalid_request_error", "message": "This can't be done as it was asked."}}`
		return &http.Response{StatusCode: http.StatusBadRequest, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(said)), Request: r}, nil
	}
	a, err := l.RoundTripper.RoundTrip(r)
	if l.after != nil {
		l.after(l.asked[len(l.asked)-1])
	}
	if !l.refuses && len(l.asked) == l.nth && err == nil {
		a.Body.Close()
		return nil, errDead
	}
	return a, err
}

// goesThrough has a next start of the program go by such a way, which counts from here on.
func (c *counter) goesThrough(l *crossed) {
	c.t.Helper()
	l.RoundTripper = c.stripe.Transport()
	c.startsAgain(func(d *hostedDeps) {
		c.asBefore(d)
		d.paidThrough(c.t, l)
	})
	c.takesOver()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lives = true
}

func (l *crossed) all() []string { l.mu.Lock(); defer l.mu.Unlock(); return slices.Clone(l.asked) }

// TestAnAnswerIsLostWhereSomethingIsRefused, each of them in turn.
func TestAnAnswerIsLostWhereSomethingIsRefused(t *testing.T) { // PAY-AC14, PAY-R8, PAY-R16, design E7, E30, Q7
	t.Parallel()
	for name, one := range notedBefore {
		lives := func(t *testing.T, nth int) (asked []string) {
			t.Helper()
			c := hasNotedBefore(t, name)
			l := &crossed{nth: nth}
			c.goesThrough(l)
			if nth == 0 {
				a := c.reads(one.does, c.owner())
				a.saysAll(t, "design E7 refused", cmp.Or(one.says, couldNotBe))
				mainOf(a).saysNone(t, "design E7 refused", beingAsked)
			} else {
				_ = one.does(c, c.owner())
			}
			c.settled()
			asked = l.all()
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

// aNote is what can be noted for the 1st beside the Big plan with the extra emails.
type aNote struct {
	notes []string // as counter.notes takes it, nil for nothing
	stays string   // what Stripe has then
	april int64    // what the 1st takes, 0 for nothing
}

var eachNote = map[string]aNote{
	"nothing":          {nil, "Big, Email", 4000},
	"the end":          {[]string{}, "Big, Email; then nothing", 0},
	"a smaller plan":   {[]string{"small", "mail"}, "Big, Email; then Email, Small", 1800},
	"a stopped extra":  {[]string{"big"}, "Big, Email; then Big", 3300},
	"both of the last": {[]string{"small"}, "Big, Email; then Small", 1100}, // which a second one of them leads to
}

// replaces is each of them put in the place of another by an owner: what is pressed, and what is noted then. An extra of a
// plan that ends has nothing to stop, so that one is no choice.
var replaces = map[string]map[string]struct {
	does pressIt
	then string
}{
	"nothing": {"the end": {pressing(cancelAt), "the end"}, "a smaller plan": {down("small"), "a smaller plan"}, "a stopped extra": {stopsTheEmail, "a stopped extra"}},
	"the end": {"nothing": {pressing(keepAt), "nothing"}, "a smaller plan": {down("small"), "a smaller plan"}},
	"a smaller plan": {"nothing": {pressing(keepAt), "nothing"}, "the end": {pressing(cancelAt), "the end"},
		"a stopped extra": {stopsTheEmail, "both of the last"}},
	"a stopped extra": {"nothing": {keepsTheEmail, "nothing"}, "the end": {pressing(cancelAt), "the end"},
		"a smaller plan": {down("small"), "both of the last"}},
	"both of the last": {"the plan": {pressing(keepAt), "a stopped extra"}, "the end": {pressing(cancelAt), "the end"},
		"the extra": {func(c *counter, v *visitor) { pressing(c.extraAt("mail")+"/keep")(c, v) }, "a smaller plan"}},
}

// TestANoteIsReplacedInOneStep: at no moment does Stripe have neither what was noted before nor what takes its place,
// whichever request is refused, with all after it, whichever answer is lost, and wherever the program is killed. The 1st
// takes what is noted, which is what was chosen last wherever Stripe refused nothing and it was written down.
func TestANoteIsReplacedInOneStep(t *testing.T) { // PAY-AC14, PAY-AC16, PAY-AC25, PAY-AC32, PAY-R8, design E30, E34, Q7
	t.Parallel()
	for from, all := range replaces {
		for to, one := range all {
			before, then := eachNote[from], eachNote[one.then]
			makes := func(t *testing.T) *counter {
				t.Helper()
				c := aPayer(t, midMarch(), "big", "mail")
				if before.notes != nil {
					c.notes(before.notes...)
				}
				c.is("at first Stripe has", c.saidThere(), before.stays)
				return c
			}
			either := func(c *counter, when string) (is aNote) {
				c.t.Helper()
				switch got := c.saidThere(); got {
				case before.stays:
					return before
				case then.stays:
				default:
					c.t.Errorf("design E30 %s Stripe has %q, want %q or %q", when, got, before.stays, then.stays)
				}
				return then
			}
			// ends has the time go on over the 1st.
			ends := func(c *counter) {
				c.t.Helper()
				is, had := either(c, "in the end"), len(c.billed())
				c.agrees("design E30 in the end", c.owner())
				c.turnsTo(theFirst(13, 0))
				got, want := c.billed()[had:], []int64{is.april}
				if is.april == 0 {
					want = nil
				}
				if !slices.Equal(got, want) || len(c.owed()) > 0 {
					c.t.Errorf("PAY-R8 with %q noted paid is %v for April, and open are %v, want %v and none", is.stays, got, c.owed(), want)
				}
			}
			goesOn := func(c *counter) {
				c.t.Helper()
				c.passes(time.Minute)
				c.takesOver()
				c.passes(time.Hour)
				c.behind.Round(c.t.Context())
				c.settled()
			}
			lives := func(t *testing.T, nth int, refuses bool) (asked []string) {
				t.Helper()
				c := makes(t)
				l := &crossed{nth: nth, refuses: refuses, after: func(asked string) { either(c, "after "+asked) }}
				c.goesThrough(l)
				a := c.reads(one.does, c.owner())
				c.settled()
				asked = l.all()
				if is := c.saidThere(); strings.Contains(a.words, couldNotBe) != (is == before.stays) {
					t.Errorf("design E7 Stripe has %q, and they read: %s", is, mainOf(a).words)
				}
				goesOn(c)
				if nth == 0 || !refuses {
					c.is("PAY-AC14 taken, Stripe has", c.saidThere(), then.stays)
				}
				if len(asked) < nth {
					t.Fatalf("only %v were asked, so nothing goes wrong with one", asked)
				}
				l.mu.Lock()
				l.nth = 0 // it refuses nothing any more
				l.mu.Unlock()
				ends(c)
				return asked
			}
			t.Run(from+" by "+to, func(t *testing.T) {
				t.Parallel()
				var asked []string
				t.Run("all are taken", func(t *testing.T) { asked = lives(t, 0, true) })
				if len(asked) == 0 {
					t.Fatal("Stripe was asked to change nothing, so this tests nothing")
				}
				for n := range asked {
					t.Run(fmt.Sprintf("refused from request %d on", n+1), func(t *testing.T) {
						t.Parallel()
						lives(t, n+1, true)
					})
					t.Run(fmt.Sprintf("answer %d is lost", n+1), func(t *testing.T) {
						t.Parallel()
						lives(t, n+1, false)
					})
				}
				t.Run("killed", func(t *testing.T) {
					t.Parallel()
					killedAtEach(t, makes, func(c *counter) { _ = one.does(c, c.owner()) }, func(c *counter) {
						either(c, "at the kill")
						kept, err := c.main.PaidChange(c.acme)
						c.must(err)
						goesOn(c)
						if kept.Key != "" { // it was written down, so it is done
							c.is("PAY-AC32 after the kill Stripe has", c.saidThere(), then.stays)
						}
						ends(c)
					})
				})
			})
		}
	}
}
