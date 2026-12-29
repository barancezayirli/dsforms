package hosted_test

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Whoever waited for a turn reads the main database while it has it: each reading has a
// connection of its own, with a memory of its own, and hundreds may have waited (design E12).
// Here each reading takes a second of synctest's clock, so that those that go on together are
// counted. The organizations are few: a folder of three is copied (oftenMade), and one more than
// may read is enough. The driver is in background_test.go.

// owesAPayment has a payment of organization n be missing since then, and Ada be told of it.
func (f *folder) owesAPayment(n int, since time.Time) {
	f.t.Helper()
	id, at, late := f.ids[n], fmt.Sprint(since.UnixNano()), fmt.Sprint(int(pay.Late))
	f.sql(-1, "INSERT INTO subscriptions (organization_id, customer, subscription, state, prices, next, next_at, paid_until, failed, asked) "+
		"VALUES ('"+id+"', 'zz-cus-"+id+"', 'zz-sub-"+id+"', "+late+", '[]', 'null', 0, 0, "+at+", 0)",
		"INSERT INTO missing_payments (organization_id, subscription, since, invoice, disputed, confirm, tried, refused_kind, refused_brand, refused_last4) "+
			"VALUES ('"+id+"', 'zz-sub-"+id+"', "+at+", '', 0, 0, '', '', '', '')")
	f.by(func(m *service.Main) error { return m.NotePayment(id, since, []string{f.ada}) })
}

// TestWhoWaitedForATurnReadsWhatIsDueInIt: every turn is taken by an email that hangs, and
// more organizations have something to tell their owners. When the turns come free no more
// of them read at once than there are turns, and every owner is told of each thing once. An email
// takes a turn of its own, so a turn that is held while it waits for one is never given back.
func TestWhoWaitedForATurnReadsWhatIsDueInIt(t *testing.T) { // ORG-AC24, ORG-AC30, E12
	t.Parallel()
	const turns, many = 1, 2
	synctest.Test(t, func(t *testing.T) {
		f := ofLimits(t, turns+many)
		f.from(night.Add(6 * time.Hour))
		for n := range turns + many {
			f.comes(n, theirMessages, f.now(), some(1, theirMessages)...)
			if n >= turns {
				f.owesAPayment(n, f.now().Add(-time.Hour))
			}
		}
		hangs := make(chan struct{})
		let := sync.OnceFunc(func() { close(hangs) })
		defer let()
		f.answers(func(string) error { <-hangs; return nil })
		r := f.starts(setup{open: 2 * (turns + many), atOnce: turns, polls: day})
		for n := range turns + many {
			r.must(r.take(n, "m-new"))
			support.Passes(time.Second)
		}
		f.outside.mu.Lock()
		under := f.busy["owner"]
		f.outside.mu.Unlock()
		if under != turns {
			t.Fatalf("%d emails are under way, want one in each of the %d turns: whoever keeps one while it waits for another gives neither back", under, turns)
		}
		most := dbfail.Watch(t, r.base.DB()).Slowly(time.Second)
		let()
		support.Passes(time.Hour)
		if got := most(); got > turns || got == 0 {
			t.Errorf("E12 %d read the main database at one moment, want no more than the %d turns, and one at least", got, turns)
		}
		f.hasTold("ORG-AC24 an hour after the turns came free", slices.Concat(
			slices.Repeat(toEach(oneWaiting, "zz-ada"), turns+many), slices.Repeat(toEach(didNotGo, "zz-ada"), many))...)
		r.stops()
	})
}

// TestANightReadsWhatIsDueInATurn: every turn is taken by an email that hangs while the round goes
// through all the others, each of which has something to tell its owner. Of what is due nothing is
// read before a turn is free: the round alone reads, one thing after another, and where Stripe is
// set up so does the look at it beside the round. Then each is told once.
func TestANightReadsWhatIsDueInATurn(t *testing.T) { // ORG-AC24, ORG-AC30, PAY-AC41, E12
	t.Parallel()
	const turns = 1
	for what, tc := range map[string]struct {
		opens func(t *testing.T, n int) *folder
		owes  func(f *folder, n int) // before the night
		tells string
		reads int // at one moment, with nobody in a turn
		many  int // organizations with something to tell: more than reads
	}{
		"of a limit": {ofLimitsAtNight, func(f *folder, n int) { f.comes(n, theirMessages, f.now().Add(-day), some(1, theirMessages+1)...) }, oneWaiting, 1, 2},
		// Stripe answers nothing, so that the night's comparison with it reads and changes nothing.
		"of a payment": {func(t *testing.T, n int) *folder {
			s := newShop(t, n)
			s.till = s.client
			s.stripe.Breaks("GET *", stripetest.Refuses)
			return s.folder
		}, func(f *folder, n int) { f.owesAPayment(n, f.now().Add(-time.Hour)) }, didNotGo, 2, 3},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := tc.opens(t, turns+tc.many)
				f.from(night)
				for n := range turns + tc.many {
					if n < turns {
						f.comes(n, theirMessages, f.now(), some(1, theirMessages)...)
					} else {
						tc.owes(f, n)
					}
				}
				hangs := make(chan struct{})
				let := sync.OnceFunc(func() { close(hangs) })
				defer let()
				f.answers(func(string) error { <-hangs; return nil })
				r := f.starts(setup{open: 2 * (turns + tc.many), atOnce: turns, still: true})
				for n := range turns {
					r.must(r.take(n, "m-new"))
				}
				support.Passes(time.Second)
				q := dbfail.Watch(t, r.base.DB())
				q.Slowly(time.Second)
				over := begins(func() { r.Round(context.Background()) })
				support.Passes(5 * time.Second) // what the round begins with beside itself is done
				most := q.Slowly(time.Second)
				support.Passes(time.Hour)
				if got := most(); got > tc.reads || got == 0 {
					t.Errorf("E12 with every turn taken %d read the main database at one moment, want at most %d, and one at least", got, tc.reads)
				}
				most = q.Slowly(time.Second)
				let()
				support.Passes(time.Hour)
				if got := most(); got > turns+tc.reads || got == 0 {
					t.Errorf("E12 once the turns came free %d read the main database at one moment, want at most %d in the turns and %d beside them, and one at least", got, turns, tc.reads)
				}
				support.Within(t, support.Hangs, over, "the round to end")
				f.hasTold("ORG-AC24 after the night", slices.Concat(
					slices.Repeat(toEach(oneWaiting, "zz-ada"), turns), slices.Repeat(toEach(tc.tells, "zz-ada"), tc.many))...)
				r.stops()
			})
		})
	}
}

func ofLimitsAtNight(t *testing.T, n int) *folder { return ofLimits(t, n) }

// TestWhoTellsOfAnExportReadsInTheTurnOfItsFile: many files were asked for, and two are made at
// a time. Whom the email of each goes to is read before the next begins, and each is sent once.
func TestWhoTellsOfAnExportReadsInTheTurnOfItsFile(t *testing.T) { // PAY-AC33, E12, E20
	t.Parallel()
	const turns, many = 2, 3
	synctest.Test(t, func(t *testing.T) {
		f := newFolder(t, many)
		f.from(night)
		goes := make(chan struct{})
		let := sync.OnceFunc(func() { close(goes) })
		defer let()
		w := &numbered{then: func(context.Context, int64, string) error { <-goes; return nil }}
		z := f.zips(w, nil)
		for n := range many {
			z.asks(n)
		}
		support.Passes(time.Second)
		if n := w.begun.Load(); n != turns {
			t.Fatalf("%d files are begun, want one in each of the %d turns, or this tests something else", n, turns)
		}
		most := dbfail.Watch(t, z.base.DB()).Slowly(time.Second)
		let()
		support.Passes(time.Hour)
		if got := most(); got > turns || got == 0 {
			t.Errorf("E12 %d read the main database at one moment, want no more than the %d turns, and one at least", got, turns)
		}
		f.hasTold("PAY-AC33 an hour later", slices.Repeat(toEach(itIsReady, "zz-ada"), many)...)
		z.stops()
	})
}

// TestAStartReadsInATurnWhomAnExportIsToldTo: the program before had no mail server, so that the
// next start owes the email of every file at one moment. No more of them read than may be made,
// and each is sent once, also while the first of them hang.
func TestAStartReadsInATurnWhomAnExportIsToldTo(t *testing.T) { // PAY-AC33, E12, E20
	t.Parallel()
	const turns, many = 2, 3
	synctest.Test(t, func(t *testing.T) {
		f := newFolder(t, many)
		f.from(night)
		z := f.zips(new(numbered), func(o *hosted.ExportOptions) { o.Accounts = &hosted.Accounts{} })
		for n := range many {
			z.makes(n)
		}
		z.stops()
		f.hasTold("PAY-AC33 without a mail server")
		hangs := make(chan struct{})
		let := sync.OnceFunc(func() { close(hangs) })
		defer let()
		f.answers(func(string) error { <-hangs; return nil })
		z = f.zips(new(numbered), nil)
		most := dbfail.Watch(t, z.base.DB()).Slowly(time.Second)
		z.zips.Recover()
		support.Passes(time.Hour)
		if got := most(); got > turns || got == 0 {
			t.Errorf("E12 at a start %d read the main database at one moment, want no more than the %d turns, and one at least", got, turns)
		}
		f.outside.mu.Lock()
		under := f.busy["owner"]
		f.outside.mu.Unlock()
		if under != many {
			t.Errorf("E20 while no email is taken %d are under way, want all %d: one that hangs keeps no other from its turn", under, many)
		}
		let()
		support.Passes(time.Minute)
		f.hasTold("PAY-AC33 after the start", slices.Repeat(toEach(itIsReady, "zz-ada"), many)...)
		z.stops()
	})
}

// TestAnEmailThatHangsHoldsUpNoExport: its turn is for making the file, and a mail server that
// takes no email for an hour keeps nobody from having theirs.
func TestAnEmailThatHangsHoldsUpNoExport(t *testing.T) { // PAY-AC33, E20
	t.Parallel()
	const many = 3 // two are made at a time
	synctest.Test(t, func(t *testing.T) {
		f := newFolder(t, many)
		f.from(night)
		hangs := make(chan struct{})
		let := sync.OnceFunc(func() { close(hangs) })
		defer let()
		f.answers(func(string) error { <-hangs; return nil })
		w := new(numbered)
		z := f.zips(w, nil)
		for n := range many {
			z.asks(n)
		}
		support.Passes(time.Hour)
		if n := w.begun.Load(); n != many {
			t.Errorf("PAY-AC33 while no email goes out %d files are made, want all %d", n, many)
		}
		let()
		support.Passes(time.Minute)
		f.hasTold("PAY-AC33 once the mail server takes them", slices.Repeat(toEach(itIsReady, "zz-ada"), many)...)
		z.stops()
	})
}
