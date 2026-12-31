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

// TestWhoComesRightAfterMidnightIsKept: the day of a visitor begins with the clock, and what throws the last one away may come a
// moment later. Here it is half a minute late.
func TestWhoComesRightAfterMidnightIsKept(t *testing.T) { // LCH-R6, LCH-R7, E14, E15
	ownprocess.LogOf(t)
	synctest.Test(t, func(t *testing.T) {
		work := new(underway.Work)
		ahead := func() time.Time { return time.Now().Add(30 * time.Second) }
		c := New(Options{Address: "http://127.0.0.1:1", ID: usagetest.ID, Secret: usagetest.Secret, Work: work, Now: ahead})
		defer func() { work.Stop(); ends(t, work) }()
		midnight := time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
		time.Sleep(time.Until(midnight.Add(-time.Hour))) // the time is made up
		c.Visit(someone(1), ourSite+"/", "")
		before := c.NumberOf(someone(1))
		time.Sleep(time.Until(midnight.Add(-10 * time.Second))) // twenty seconds after midnight, by its clock
		c.Visit(someone(2), ourSite+"/", "")
		number := c.NumberOf(someone(2))
		if before == "" || number == "" {
			t.Fatalf("E15 the visitors have the numbers %q and %q, so this tests nothing", before, number)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := c.NumberOf(someone(2)); got != number {
			t.Errorf("E15 a minute later the visitor has the number %q, and had %q", got, number)
		}
		if got := c.NumberOf(someone(1)); got != "" {
			t.Errorf("E14 whoever was here on the day before still has the number %q", got)
		}
		time.Sleep(24 * time.Hour)
		synctest.Wait()
		c.mu.Lock()
		defer c.mu.Unlock()
		if len(c.secret) != 0 || len(c.seen) != 0 {
			t.Errorf("E14 after the midnight that follows, with nobody there, %d visitors are kept, and a secret of %d bytes", len(c.seen), len(c.secret))
		}
	})
}
