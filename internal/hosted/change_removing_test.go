package hosted_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// endsLate is a Stripe that keeps the end of a subscription waiting.
type endsLate struct {
	hosted.Till
	goOn chan struct{}
}

func (e *endsLate) EndNow(ctx context.Context, key, subscription string) error {
	<-e.goOn
	return e.Till.EndNow(ctx, key, subscription)
}

// TestNoPlanIsChangedOnceTheDeletionHasBegun: the plan was cancelled, and another owner pressed
// for a bigger one, for a smaller one or to keep it, while the organization was still there. Nothing
// is taken for it, and they are answered as for one that isn't there.
func TestNoPlanIsChangedOnceTheDeletionHasBegun(t *testing.T) { // PAY-AC37, PAY-R21, PAY-AC13, design E18
	t.Parallel()
	for what, one := range map[string]struct{ has, short string }{"a bigger plan": {"small", "big"}, "a smaller plan": {"big", "small"}, "to keep it": {has: "small"}} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			late := &endsLate{}
			atTheTillOf(t, func(is hosted.Till) hosted.Till { late.Till, late.goOn = is, make(chan struct{}); return late }, func(t *testing.T, b *buyer) {
				b.hasPaid(one.has)
				b.hasNoted("nothing")
				path, form := keepIt, url.Values(nil)
				if one.short != "" {
					path = b.payFor(one.short)
					_, form, _ = b.offered(mia, one.short)
				}
				paid, customer := b.paid(), b.standing(0).Customer
				asked, letGo := b.stripe.Holds("GET *") // the look that a press begins with
				answer := make(chan got, 1)
				go func() { answer <- b.asksAt(0, mia, "POST", path, form) }()
				<-asked
				b.must(b.r.deletes(0))
				support.Passes(time.Second)
				if len(answer) != 0 {
					t.Fatal("the press is answered already, so this tests nothing")
				}
				letGo()
				g := <-answer
				if now := b.kept(customer); now != paid {
					t.Errorf("PAY-AC37 the press takes %d cents of an organization that is being deleted", now-paid)
				}
				if g.code != http.StatusNotFound {
					t.Errorf("PAY-AC37 the press is answered %d, to %q, want 404: %s", g.code, g.to, g.words)
				}
				if due, err := b.r.base.ChangesDue(b.now()); err != nil || len(due) != 0 {
					t.Errorf("PAY-AC37 of %q a change is still to be made, %v", due, err)
				}
				close(late.goOn)
				b.lastsUntilDone()
				b.r.settled()
				b.nothingOf("once it is deleted", 0)
			})
		})
	}
}
