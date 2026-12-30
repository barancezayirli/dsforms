package hosted_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
)

// Another plan for whoever pays already (T24 of phase 3): the buyer of buyer_test.go, once an
// organization of hers has paid. The tests are in change_*_test.go. The same is gone over by whole
// requests, with every place where it can stop, in hosted_change_*_test.go at the top of the
// repository. What is expected comes from planning/specs/payments.md, the design's E4 to E34, the
// epic's T24, and the drawings plan.pay.change, plan.pay.down and plan.choose.unfit.

const (
	keepIt     = thePlan + "/keep"
	keepMine   = "Keep my plan"
	stillAsked = "Your change is being confirmed."
	payingYet  = "Your payment is being confirmed."
	notDone    = "That could not be done. Your plan is as it was before."
	noSumNow   = "We cannot say what it costs right now. Try again in a few minutes."
	beginning  = "Your new month is just beginning. You can change the plan again from 11:00 UTC today."
	hasBegun   = "Your new month has begun."
	theBank    = "Your bank wants you to confirm the payment."
)

// marchThe and aprilThe are moments of 2027. Stripe has a month turn at 10:00 UTC on the 1st, so a
// quarter of March is left on the 24th at 16:00.
func marchThe(d, hour, minute int) time.Time {
	return time.Date(2027, time.March, d, hour, minute, 0, 0, time.UTC)
}
func aprilThe(d, hour, minute int) time.Time {
	return time.Date(2027, time.April, d, hour, minute, 0, 0, time.UTC)
}

// whoPays is atTheTill where organization 0 has paid for these, as "big mail".
func whoPays(t *testing.T, has string, do func(t *testing.T, b *buyer)) {
	t.Helper()
	atTheTill(t, func(t *testing.T, b *buyer) { b.hasPaid(has); do(t, b) })
}

func (b *buyer) hasPaid(shorts string) {
	b.t.Helper()
	b.buys(0, strings.Fields(shorts)...)
	b.hearsAll()
	b.is("it pays for", b.stripeHas(), shorts)
}

// hearsAll sends what Stripe has to tell, where there is something, and has it looked at.
func (b *buyer) hearsAll() {
	b.t.Helper()
	if len(b.stripe.News()) > b.told {
		b.hears(b.r)
	}
	b.r.catchesUp()
}

// itIs lets time go by until a moment, and what Stripe tells by then come.
func (b *buyer) itIs(at time.Time) {
	b.t.Helper()
	b.goes(time.Until(at))
	b.hearsAll()
}

// stripeHas is what organization 0 pays for at Stripe, and what is noted there for the next 1st:
// "big mail", "big mail; then small", "big; then nothing".
func (b *buyer) stripeHas() string {
	b.t.Helper()
	is, err := b.client.Subscription(context.Background(), b.standing(0).Subscription)
	b.must(err)
	if is.State == pay.Ended {
		return "nothing"
	}
	names := func(all []pay.Price) string {
		var out []string
		for _, short := range []string{"small", "big", "mail"} {
			if slices.ContainsFunc(all, func(p pay.Price) bool { return p.Product == b.product[short] }) {
				out = append(out, short)
			}
		}
		return strings.Join(out, " ")
	}
	switch {
	case !is.EndsAt.IsZero():
		return names(is.Prices) + "; then nothing"
	case !is.NextAt.IsZero():
		return names(is.Prices) + "; then " + names(is.Next)
	}
	return names(is.Prices)
}

// hasNoted has it noted at Stripe that organization 0 pays for these from the 1st on, or for
// nothing, and the service has seen it and heard of it.
func (b *buyer) hasNoted(shorts string) {
	b.t.Helper()
	key, subscription := fmt.Sprint("zz-", b.now().UnixNano()), b.standing(0).Subscription
	if shorts == "nothing" {
		b.must(b.client.CancelAtEnd(context.Background(), key, subscription))
	} else {
		b.must(b.client.ChangeLater(context.Background(), key, subscription, b.priced(strings.Fields(shorts)...)))
	}
	b.must(b.r.Look(context.Background(), b.ids[0]))
	b.hearsAll()
}

// paid is what was taken of organization 0 so far, in cents.
func (b *buyer) paid() int { b.t.Helper(); return b.kept(b.standing(0).Customer) }

var anOffer = regexp.MustCompile(`(?s)name="offer" value="([^"]*)">\s*<button[^>]*?(disabled)?>([^<]*)</button>`)

// offered is the page of a plan with what its button sends, and the button's words.
func (b *buyer) offered(who, short string) (g got, form url.Values, button string) {
	b.t.Helper()
	g = b.opens(who, b.payFor(short))
	m := anOffer.FindStringSubmatch(g.body)
	if g.code != http.StatusOK || m == nil || m[2] != "" {
		b.t.Fatalf("PAY-AC13 the page of %s has nothing to press. It is answered %d, to %q: %s", short, g.code, g.to, g.words)
	}
	return g, url.Values{"offer": {m[1]}}, m[3]
}

// sends is a press of the page of a plan, and lands the page that it leads to within the service.
func (b *buyer) sends(who, short string, form url.Values) got {
	b.t.Helper()
	return b.lands(who, b.asksAt(0, who, "POST", b.payFor(short), form))
}

func (b *buyer) lands(who string, g got) got {
	b.t.Helper()
	if g.code != http.StatusSeeOther || !strings.HasPrefix(g.to, thePlan) {
		astcheck.Seen(b.t, 0, "a press", g.wentWrong("POST"))
		return g
	}
	page := b.opens(who, g.to)
	page.to, page.told = g.to, g.told
	astcheck.Seen(b.t, 0, "a press", page.wentWrong("GET"))
	return page
}

// chooses opens the page of a plan and presses it.
func (b *buyer) chooses(who, short string) got {
	b.t.Helper()
	_, form, _ := b.offered(who, short)
	return b.sends(who, short, form)
}

func (b *buyer) keeps(who string) got {
	b.t.Helper()
	return b.lands(who, b.asksAt(0, who, "POST", keepIt, nil))
}

// reads fails unless a page has all of these words, and none of those that begin with "not: ".
func (b *buyer) reads(what string, g got, words ...string) {
	b.t.Helper()
	for _, one := range words {
		if not, is := strings.CutPrefix(one, "not: "); g.says(strings.TrimPrefix(one, "not: ")) == is {
			b.t.Errorf("%s the page has %q: %v. It is answered %d: %s", what, not, is, g.code, g.words)
		}
	}
}

// lastsUntilDone has what goes on beside the pages do its work for ten seconds.
func (b *buyer) lastsUntilDone() { b.t.Helper(); b.goes(10 * time.Second) }

// lettersTo are the emails of the service itself to somebody, each as one text.
func (f *folder) lettersTo(who string) (all []string) {
	f.outside.mu.Lock()
	defer f.outside.mu.Unlock()
	for _, l := range f.letters {
		if l.to == who {
			text := l.subject + "\n" + fmt.Sprint(l.Letter)
			if l.Button != nil {
				text += "\n" + l.Button.Text + "\n" + l.Button.URL
			}
			all = append(all, strings.NewReplacer("\u2068", "", "\u2069", "").Replace(text))
		}
	}
	return all
}

// hasOneLetter fails unless exactly one came to somebody, with these words in it.
func (b *buyer) hasOneLetter(what, who string, words ...string) {
	b.t.Helper()
	all := b.lettersTo(who)
	if len(all) != 1 {
		b.t.Errorf("%s %s has %d emails, want one: %q", what, who, len(all), all)
		return
	}
	for _, one := range words {
		if !strings.Contains(all[0], one) {
			b.t.Errorf("%s the email to %s doesn't say %q: %s", what, who, one, all[0])
		}
	}
}

// startHasRoom has the plan that costs nothing hold whatever is there.
func (b *buyer) startHasRoom() {
	b.t.Helper()
	b.sets("start", "forms=9|users=9")
	b.hearsAll()
}

// changing is what is kept here of a choice that isn't finished.
func (b *buyer) changing() service.PaidChange {
	b.t.Helper()
	is, err := b.reading().PaidChange(b.ids[0])
	b.must(err)
	return is
}

// otherwise is a Stripe that does with a note for the 1st what it is told to: it ends with an
// error, or says that it is there and it isn't.
type otherwise struct {
	hosted.Till
	mu     sync.Mutex
	err    error
	silent bool
	asked  int // how often something was to be noted
}

func (o *otherwise) is(err error, silent bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.err, o.silent = err, silent
}

func (o *otherwise) times() int { o.mu.Lock(); defer o.mu.Unlock(); return o.asked }

func (o *otherwise) noting(does func() error) error {
	o.mu.Lock()
	o.asked++
	err, silent := o.err, o.silent
	o.mu.Unlock()
	if err != nil || silent {
		return err
	}
	return does()
}

func (o *otherwise) ChangeLater(ctx context.Context, key, subscription string, prices []string) error {
	return o.noting(func() error { return o.Till.ChangeLater(ctx, key, subscription, prices) })
}

func (o *otherwise) CancelAtEnd(ctx context.Context, key, subscription string) error {
	return o.noting(func() error { return o.Till.CancelAtEnd(ctx, key, subscription) })
}

func (o *otherwise) KeepAsIs(ctx context.Context, key, subscription string) error {
	return o.noting(func() error { return o.Till.KeepAsIs(ctx, key, subscription) })
}

// whoPaysOtherwise is whoPays with such a Stripe.
func whoPaysOtherwise(t *testing.T, has string, do func(t *testing.T, b *buyer, o *otherwise)) {
	t.Helper()
	o := &otherwise{}
	atTheTillOf(t, func(is hosted.Till) hosted.Till { o.Till = is; return o }, func(t *testing.T, b *buyer) { b.hasPaid(has); do(t, b, o) })
}

// pricesOf is what these cost, as it is kept of a choice.
func (b *buyer) pricesOf(short string) []pay.Price {
	b.t.Helper()
	cents := map[string]int64{"small": 1100, "big": 3300, "mail": 700}[short]
	return []pay.Price{{ID: b.price[short], Product: b.product[short], Sum: pay.Money{Amount: cents, Currency: "usd"}}}
}
