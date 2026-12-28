package main

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A change that isn't finished, in a copy of the service that is put back, and beside a newer one
// (T24 of phase 3, the review's M4 and R1). That the copy says when it was made is tested in
// internal/cli (TestACopyKeepsWhatWasChosenWithoutItsPage).

// copied is what a copy of the service made now holds of a change: the row with the moment of the
// copy, and without the page of the bank.
func (c *counter) copied() (folder string) {
	c.t.Helper()
	folder, rows := c.copiedAsItIs()
	if rows != 1 {
		c.t.Fatalf("the copy has %d changes, so this tests nothing", rows)
	}
	return folder
}

// copiedAsItIs is copied, whatever is being changed.
func (c *counter) copiedAsItIs() (folder string, rows int64) {
	c.t.Helper()
	folder = c.folderLike(c.dir)
	there, err := service.Open(folder)
	c.must(err)
	res, err := there.DB().Exec("UPDATE changes SET page = '', copied_at = ? WHERE organization_id = ?", c.now().UnixNano(), c.acme)
	c.must(err)
	rows, err = res.RowsAffected()
	c.must(err)
	c.must(there.Close())
	return folder, rows
}

// putBack is the service on a copy, with the same Stripe, after the first one is gone.
func (c *counter) putBack(folder string) *counter {
	c.t.Helper()
	c.settled()
	return &counter{hosted: c.onAFolderLike(folder, c.asBefore), stripe: c.stripe, product: c.product, price: c.price, letters: c.letters}
}

// TestAChangeOutOfACopyCounts within a day of the copy, and while Stripe has what it was chosen
// from. What was chosen after the copy is newer, and is never undone by it.
func TestAChangeOutOfACopyCounts(t *testing.T) { // PAY-AC13, PAY-AC14, ORG-AC31, design E24
	t.Parallel()
	// She has the end noted, and chooses a bigger plan that the bank wants confirmed.
	waits := func(c *counter, v *visitor) (mended func()) {
		c.sellsHuge()
		c.notes()
		c.picks(stripetest.Asks)
		o := c.offers(v, "huge")
		v.post(o.path, o.form)
		return func() {}
	}
	// She cancels while Stripe can't be reached, and that is the end of the first service.
	cancels := func(c *counter, v *visitor) (mended func()) {
		path, form := c.downOn(v, c.opensPay(v, "start"))
		back := c.stripe.Breaks("POST *", stripetest.Away)
		v.post(path, form)
		return func() { c.work.Stop(); c.settled(); back() }
	}
	nothing := func(*counter, *visitor) {}
	for what, one := range map[string]struct {
		chosen func(c *counter, v *visitor) (mended func()) // before the copy
		since  func(c *counter, v *visitor)                 // after it
		back   time.Duration                                // how long after the copy it is put back
		want   string
	}{
		"noted while the bank waits, after an hour":    {waits, nothing, time.Hour, "Small; then nothing"},
		"noted while the bank waits, after two days":   {waits, nothing, 48 * time.Hour, "Small; then nothing"},
		"never asked of Stripe, after 23 hours":        {cancels, nothing, 23 * time.Hour, "Small; then nothing"},
		"never asked of Stripe, after 25 hours":        {cancels, nothing, 25 * time.Hour, "Small"},
		"another bigger plan was paid since":           {waits, func(c *counter, v *visitor) { c.picks(stripetest.Good); c.upgrades(v, "big") }, time.Hour, "Big"},
		"a bigger plan was paid since, and it goes on": {cancels, func(c *counter, v *visitor) { c.stripeHas("big") }, time.Hour, "Big"},
		"something else was noted since":               {cancels, func(c *counter, v *visitor) { c.stripeNotes("small", "mail") }, time.Hour, "Small; then Email, Small"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), "small")
			ada := c.owner()
			mended := one.chosen(c, ada)
			folder := c.copied()
			mended()
			c.passes(time.Minute)
			one.since(c, ada)
			c.passes(one.back - time.Minute)
			is := c.putBack(folder)
			is.takesOver()
			if one.back < 23*time.Hour { // what waits for the bank waits for a day at most
				is.passes(23*time.Hour + time.Minute - one.back)
				is.takesOver()
			}
			is.behind.Round(t.Context())
			is.takesOver()
			is.is("PAY-AC14 put back it has", is.saidThere(), one.want)
			is.agrees("PAY-AC14 put back", is.owner())
			mainOf(plainly(is.owner().at("/plan"))).saysNone(t, "PAY-AC14 put back", beingAsked)
			// And the first thing that is chosen here holds.
			if one.want == "Small" {
				is.goesDown(is.owner(), "start")
				is.passes(48 * time.Hour)
				is.takesOver()
				is.is("PAY-AC14 chosen after that it has", is.saidThere(), "Small; then nothing")
			}
		})
	}
}

// stripeHas has these paid at Stripe, and stripeNotes has them noted for the 1st, by a service of
// which nothing is left.
func (c *counter) stripeHas(shorts ...string) {
	c.t.Helper()
	at, subscription := c.there()
	_, err := at.Change(c.t.Context(), "zz-since", subscription, c.priced(shorts...), c.now())
	c.must(err)
}

func (c *counter) stripeNotes(shorts ...string) {
	c.t.Helper()
	at, subscription := c.there()
	c.must(at.ChangeLater(c.t.Context(), "zz-since", subscription, c.priced(shorts...)))
}

// TestTheNoOfTheBankIsReadBesideANewerChoice: one owner opens the page that says the no for the first
// time, since Stripe couldn't be reached right after it, and at each moment of it the other one chooses something. The
// newer choice is never undone: not by what was noted before the bigger plan either.
func TestTheNoOfTheBankIsReadBesideANewerChoice(t *testing.T) { // PAY-AC13, PAY-AC14, design E4, E8, E30
	t.Parallel()
	// refused is a payer whose bank said no, with a way to do something at the nth look at the clock.
	refused := func(t *testing.T, at int, meanwhile func(c *counter)) (c *counter, looks func() int) {
		c = aPayer(t, midMarch(), "big")
		c.sellsHuge()
		c.notes("small")
		c.picks(stripetest.Refused)
		var mu sync.Mutex
		counts, n := false, 0
		w := &tillThat{leaves: true} // nobody hears of the no at once
		c.startsAgain(func(d *hostedDeps) {
			c.asBefore(d)
			w.Till, d.till = d.till, w
			was := d.now
			d.now = func() time.Time {
				mu.Lock()
				is := false
				if counts {
					n++
					is = n == at
				}
				mu.Unlock()
				if is {
					done := make(chan struct{})
					go func() { defer close(done); w.is(func() { w.leaves, w.away = false, false }); meanwhile(c) }()
					select {
					case <-done:
					case <-time.After(2 * time.Second): // the page is in the organization's turn, and the choice comes after it
					}
				}
				return was()
			}
		})
		c.takesOver()
		ada := c.owner()
		o := c.offers(ada, "huge")
		ada.post(o.path, o.form)
		mu.Lock()
		counts = true
		mu.Unlock()
		if a := plainly(ada.at("/plan")); at == 0 {
			mainOf(a).saysAll(t, "design E8", bankSaidNo)
		}
		mu.Lock()
		counts = false
		mu.Unlock()
		return c, func() int { mu.Lock(); defer mu.Unlock(); return n }
	}
	_, looks := refused(t, 0, nil)
	many := looks()
	if many == 0 {
		t.Fatal("the page doesn't look at the clock, so this tests nothing")
	}
	for at := range many {
		t.Run(fmt.Sprint("look ", at+1), func(t *testing.T) {
			t.Parallel()
			chosen := make(chan struct{})
			c, looks := refused(t, at+1, func(c *counter) {
				defer close(chosen)
				mia := c.anotherOwner()
				path, form := c.downOn(mia, c.opensPay(mia, "start"))
				mia.lands(c.notToStripe("design E4", mia.post(path, form)))
			})
			if looks() <= at { // on a busy machine the page that was counted looked more often than this one
				return
			}
			c.awaitsIt("the newer choice", chosen)
			for range 2 {
				c.passes(time.Minute)
				c.takesOver()
			}
			c.is("design E4 the last choice is", c.saidThere(), "Big; then nothing")
			c.agrees("design E4", c.owner())
		})
	}
}
