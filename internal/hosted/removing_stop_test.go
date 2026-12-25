package hosted_test

import (
	"context"
	"path"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestAStopEndsWhatADeletionAsksStripe, whoever began the deletion and whatever it asks: the
// program has a few seconds for its end, and Stripe may take longer for an answer. That is no
// failure, and the next start goes on with it.
func TestAStopEndsWhatADeletionAsksStripe(t *testing.T) { // PAY-AC37, PAY-R16, E13, design E18
	t.Parallel()
	for began, does := range map[string]func(s *shop, r *running){
		"the button": func(s *shop, r *running) { s.must(r.deletes(0)) },
		"the start": func(s *shop, r *running) {
			s.must(r.base.DeleteOrganization(s.ids[0], called(0), s.ada))
			r.Start()
		},
		"the night": func(s *shop, r *running) {
			s.must(r.base.DeleteOrganization(s.ids[0], called(0), s.ada))
			r.work.Go("", func() { r.Round(context.Background()) })
		},
	} {
		for asked, match := range map[string]string{"to end it": "DELETE /v1/subscriptions/*", "which there are": "GET /v1/subscriptions"} {
			t.Run(began+", "+asked, func(t *testing.T) {
				t.Parallel()
				if !ownprocess.Is(t) { // it reads the log
					return
				}
				synctest.Test(t, func(t *testing.T) {
					s := cancelled(t, 2)
					r := s.opens()
					mended := s.stripe.Breaks(match, stripetest.Never)
					does(s, r)
					support.Passes(3 * time.Second) // a call ends after ten
					if !s.waitsFor(match) {
						t.Errorf("Stripe isn't asked %s, so this tests nothing", asked)
					}
					began := time.Now()
					said := ownprocess.Logged(r.stops)
					took := time.Since(began)
					if took > time.Second {
						t.Errorf("PAY-R16 a stop waits %v for an answer of Stripe, want a second at most", took)
					}
					if strings.Contains(said, "deleting organization") {
						t.Errorf("PAY-R16 the log calls it a failure that a stop ended it:\n%s", said)
					}
					mended()
					r = s.opens()
					r.Start()
					support.Passes(3 * time.Second)
					r.stops()
					s.nothingOf("after the next start", 0)
					s.is("PAY-AC37 it is", s.ofThem(0), "canceled")
				})
			})
		}
	}
}

// waitsFor says whether a call of this kind has no answer yet.
func (s *shop) waitsFor(match string) bool {
	return slices.ContainsFunc(s.stripe.Asked(), func(one stripetest.Asked) bool {
		is, err := path.Match(match, one.Method+" "+one.Path)
		s.must(err)
		return is && one.Status == 0
	})
}
