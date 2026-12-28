package hosted_test

import (
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/pay"
)

// slowToSay is a Stripe that takes long over each subscription, and answers all the same.
type slowToSay struct{ hosted.Till }

func (s slowToSay) Subscription(ctx context.Context, id string) (pay.Subscription, error) {
	time.Sleep(15 * time.Second)
	return s.Till.Subscription(ctx, id)
}

// TestAComparisonHasItsTime: one that answers slowly holds no night for as long as there are to
// ask about. Who is left is for the nights after, which begin elsewhere.
func TestAComparisonHasItsTime(t *testing.T) { // PAY-R16, design E24, third review M1
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s, r, all := manyPay(t, 8)
		for _, one := range all {
			s.changesTo(one, "big")
		}
		s.unheard()
		r.stops()
		r = s.starts(setup{till: slowToSay{s.client}})
		s.nightfall()
		began := time.Now()
		r.round()
		if took := time.Since(began); took >= time.Minute {
			t.Errorf("PAY-R16 the night took %v with answers of 15s each", took)
		}
		for range 10 {
			s.sleeps(r)
		}
		for n := range all {
			s.is(fmt.Sprintf("PAY-AC30 after ten more nights number %d has", n), s.gets(n), onBig)
		}
		r.stops()
	})
}
