package main

import (
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Days that go by while nobody hears of them, for whatever ends or begins with a month.

// aWhile is what goes on between two moments, with a look every few hours and a round each night.
type aWhile struct{ away, off, anew bool }

// aroundIt are the ways in which nobody hears of a day.
var aroundIt = map[string]aWhile{
	"no news comes":                         {},
	"Stripe is away":                        {away: true},
	"the service is off":                    {off: true},
	"the service begins anew at every noon": {anew: true},
}

// goesBy lets time pass until a moment, and has that look and round once it is over. No news of
// Stripe arrives. at is called at each stop on the way where the service is there.
func (c *counter) goesBy(how aWhile, until time.Time, at func(now time.Time)) {
	c.t.Helper()
	mended := func() {}
	if how.away {
		mended = c.stripe.Breaks("* *", stripetest.Away)
	}
	for next := c.now().UTC().Truncate(12 * time.Hour).Add(12 * time.Hour); next.Before(until) && !how.off; next = next.Add(12 * time.Hour) {
		c.itIs(next)
		if how.anew && next.Hour() == 12 {
			c.startsAgain(c.asBefore)
		}
		if next.Hour() == 0 {
			at(next) // before anything was looked at
		}
		if next.Hour() == 0 && !how.anew {
			c.itIs(next.Add(3*time.Hour + 30*time.Minute))
			c.behind.Round(c.t.Context())
		}
		c.behind.LookAtStripe(c.t.Context())
		c.settled()
		at(c.now().UTC())
	}
	c.itIs(until)
	mended()
	if how.off || how.anew {
		c.startsAgain(c.asBefore)
	}
	c.behind.LookAtStripe(c.t.Context())
	c.behind.Round(c.t.Context())
	c.settled()
}
