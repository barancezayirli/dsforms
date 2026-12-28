package hosted_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What the pages of paying say (the end of phase 3): of an extra (P3), while a change is put back at Stripe
// (P4), and while the bank waits (D2). The driver is in buyer_test.go.

// TestAnExtraIsNamedTheSameOnBothPages: only emails are for each month, and forms and users are there as
// long as it is paid for.
func TestAnExtraIsNamedTheSameOnBothPages(t *testing.T) { // PAY-AC7, PAY-AC16, plan.extra.add, phase 3 end P3
	t.Parallel()
	for name, tc := range map[string]struct{ settings, says string }{
		"Room": {"forms=5", "Room, 5 forms"},
		"Team": {"users=3", "Team, 3 users"},
		"Post": {"emails=5000", "Post, 5,000 a month"},
		"Both": {"forms=5 emails=5000", "Both, 5 forms and 5,000 emails"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				b.sells("more", name, 500, "formward=extra place=2 "+tc.settings)
				b.hearsAll()
				for where, path := range map[string]string{"payment": b.payFor("small"), "the extra": "/plan/extras/" + b.product["more"]} {
					g := b.opens(ada, path)
					if !g.says(tc.says) || g.says(tc.says+" a month") {
						t.Errorf("PAY-AC16 the page of %s is answered %d and doesn't say %q alone: %s", where, g.code, tc.says, g.words)
					}
				}
			})
		})
	}
}

// TestAPageThatIsOpenedSaysNotThatAPressFailed, while a change that was paid back is put back at Stripe: it
// is the page of what was opened, with nothing to press and when to look again. A press is told that nothing
// was done, as ever.
func TestAPageThatIsOpenedSaysNotThatAPressFailed(t *testing.T) { // PAY-R9, PAY-AC29, design E28, phase 3 end P4
	t.Parallel()
	for what, one := range map[string]struct {
		at   func(b *buyer) string
		name string
	}{
		"a bigger plan":  {func(b *buyer) string { return b.payFor("big") }, "Big"},
		"a smaller plan": {func(b *buyer) string { return b.payFor("start") }, "Start"},
		"an extra":       {(*buyer).extraPage, "Add email"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small", func(t *testing.T, b *buyer) {
				b.goesBack(marchThe(27, 12, 0), "big", func(ready) {}, func() { b.stripe.Breaks(overThe1st[1], stripetest.Away) })
				if kind := b.changing().Kind; kind != service.ChangeBack {
					t.Fatalf("noted is %q, so this tests nothing", kind)
				}
				g := b.opens(ada, one.at(b))
				if g.code != http.StatusOK || !g.says(one.name) || !g.says("in a few minutes") || g.says("could not be done") || strings.Contains(g.body, `name="offer"`) {
					t.Errorf("PAY-R9 opened, the page is answered %d, to %q, want its own page with nothing to press: %s", g.code, g.to, g.words)
				}
				if next := b.opens(ada, thePlan); next.says("could not be done") {
					t.Errorf("PAY-R9 the page of the plan speaks of a press that nobody made: %s", next.words)
				}
				b.reads("PAY-R9 a press", b.lands(ada, b.presses1(one.at(b), nil)), notDone)
			})
		})
	}
}

// thenAway is a Stripe that answers one more question about a subscription once it is told to, and then none.
type thenAway struct {
	hosted.Till
	left atomic.Int32 // how many it answers, 0 for all
}

func (a *thenAway) Subscription(ctx context.Context, id string) (pay.Subscription, error) {
	if n := a.left.Load(); n > 1 {
		a.left.Add(-1)
	} else if n == 1 {
		return pay.Subscription{}, fmt.Errorf("zz: %w", pay.ErrAway)
	}
	return a.Till.Subscription(ctx, id)
}

// TestAPageThatHasThePlanAndTheBankLooksAgain: the bigger plan is theirs a moment before the change is done, or
// for longer where Stripe is away between the two. A page that says both then looks again, and says it no more
// once the change is done.
func TestAPageThatHasThePlanAndTheBankLooksAgain(t *testing.T) { // PAY-AC13, design E33, phase 3 end D2
	t.Parallel()
	var between *thenAway
	atTheTillOf(t, func(is hosted.Till) hosted.Till { between = &thenAway{Till: is}; return between }, func(t *testing.T, b *buyer) {
		b.hasPaid("small")
		b.paysWith(b.standing(0).Customer, stripetest.Asks)
		bank := b.choosesPlan("big")
		b.goes(time.Minute)
		b.must(b.stripe.Pays(strings.TrimPrefix(bank.to, "https://invoice.example"), stripetest.Good))
		between.left.Store(2)
		b.hearsAll()
		both := 0
		for _, path := range []string{thePlan, thePayments, b.payFor("big"), b.payFor("start"), b.extraPage()} {
			g := b.opens(ada, path)
			if !g.says(theBank) {
				continue
			}
			if g.says("Big plan") {
				both++
			}
			if !looksAgain.MatchString(g.body) {
				t.Errorf("design E33 %s says that the bank waits, and doesn't look again: %s", path, g.words)
			}
		}
		if is := b.gets(0); is != onBig || both == 0 {
			t.Fatalf("it has %s, and %d pages say both, so this tests nothing", is, both)
		}
		between.left.Store(0)
		b.goes(time.Minute)
		b.r.catchesUp()
		for _, path := range []string{thePlan, thePayments} {
			if g := b.opens(ada, path); g.says(theBank) || !g.says("Big plan") {
				t.Errorf("design E33 once the change is done %s reads %s", path, g.words)
			}
		}
	})
}

// TestWhereverTheBankWaitsThePageLooksAgain by itself, in one part that all pages have. Once it is confirmed,
// as in another tab, none says it.
func TestWhereverTheBankWaitsThePageLooksAgain(t *testing.T) { // PAY-AC13, PAY-AC16, design E33, phase 3 end D2
	t.Parallel()
	waits := regexp.MustCompile(`(?s)<div data-again="5">\s*<div[^>]*>.*?` + theBank)
	for what, one := range map[string]struct {
		press func(b *buyer) got
		at    func(b *buyer) string
	}{
		"a bigger plan": {func(b *buyer) got { return b.choosesPlan("big") }, func(b *buyer) string { return b.payFor("big") }},
		"an extra":      {(*buyer).adds, (*buyer).extraPage},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small", func(t *testing.T, b *buyer) {
				b.paysWith(b.standing(0).Customer, stripetest.Asks)
				bank := one.press(b)
				if bank.code != http.StatusSeeOther || !strings.HasPrefix(bank.to, "https://invoice.example") {
					t.Fatalf("the press is answered %d, to %q, so no bank waits", bank.code, bank.to)
				}
				b.goes(time.Minute)
				for _, path := range []string{thePlan, thePayments, one.at(b)} {
					g := b.opens(mia, path)
					if n := strings.Count(g.body, theBank); n != 1 || !waits.MatchString(g.body) {
						t.Errorf("design E33 %s says %d times that the bank waits, and looks again for it: %v, want once and true: %s", path, n, waits.MatchString(g.body), g.words)
					}
				}
				b.must(b.stripe.Pays(strings.TrimPrefix(bank.to, "https://invoice.example"), stripetest.Good))
				b.hearsAll()
				for _, path := range []string{thePlan, thePayments, one.at(b)} {
					if g := b.opens(mia, path); g.says(theBank) {
						t.Errorf("design E33 confirmed in another tab, and %s says still that the bank waits: %s", path, g.words)
					}
				}
			})
		})
	}
	t.Run("one part", func(t *testing.T) {
		t.Parallel()
		files, err := filepath.Glob("../../templates/*.html")
		if err != nil {
			t.Fatal(err)
		}
		var has []string
		for _, file := range files {
			text, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if n := strings.Count(string(text), theBank); n > 0 {
				has = append(has, fmt.Sprint(filepath.Base(file), " ", n))
			}
		}
		if len(has) != 1 || !strings.HasSuffix(has[0], " 1") {
			t.Errorf("phase 3 end D2 the words that the bank waits stand in %q, want one part alone", has)
		}
	})
}
