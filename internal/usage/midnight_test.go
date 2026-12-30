package usage

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/usage/usagetest"
)

// TestAtMidnightNothingIsLeftOfTheDay, whether or not anybody comes then: with its secret and an address it could be found out who
// was here. The time is made up, and each event is refused at once, since nobody listens at this address.
func TestAtMidnightNothingIsLeftOfTheDay(t *testing.T) { // LCH-R7, E14
	ownprocess.LogOf(t)
	synctest.Test(t, func(t *testing.T) {
		work := new(underway.Work)
		c := New(Options{Address: "http://127.0.0.1:1", ID: usagetest.ID, Secret: usagetest.Secret, Work: work, Now: time.Now})
		defer func() { work.Stop(); ends(t, work) }()
		is := func(when string, kept bool) {
			t.Helper()
			synctest.Wait()
			c.mu.Lock()
			defer c.mu.Unlock()
			secret := false
			for _, one := range c.secret {
				secret = secret || one != 0
			}
			if secret != kept || len(c.seen) > 0 != kept {
				t.Errorf("E14 %s the secret of the day is there: %v, and %d visitors are; want %v", when, secret, len(c.seen), kept)
			}
		}
		midnight := func() time.Time { return time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour) }
		time.Sleep(time.Until(midnight().Add(-2 * time.Hour))) // the time is made up
		c.Visit(someone(1), ourSite+"/", "")
		first := c.NumberOf(someone(1))
		is("in the evening", true)
		time.Sleep(time.Until(midnight().Add(-time.Second)))
		is("a second before midnight", true)
		time.Sleep(2 * time.Second)
		is("a second after midnight", false)
		if got := c.NumberOf(someone(1)); got != "" {
			t.Errorf("E15 after midnight a visitor of the day before has the number %q", got)
		}
		time.Sleep(72 * time.Hour)
		c.Visit(someone(1), ourSite+"/", "")
		if got := c.NumberOf(someone(1)); got == "" || got == first {
			t.Errorf("E14 days later the visitor has the number %q, and had %q", got, first)
		}
		is("with a visit days later", true)
		time.Sleep(time.Until(midnight().Add(time.Second)))
		is("after the midnight that follows", false)
	})
}
