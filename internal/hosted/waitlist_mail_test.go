package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The emails to waitlists of organizations that nobody opened (T13 of phase 2). The driver is
// in background_test.go; that workers take turns is tested in internal/broadcaster.

// writes has an organization write to the so many people who are on its list: they signed up
// as p1@example.org and on. Nothing is noted of it.
func (f *folder) writes(n, people int) {
	f.t.Helper()
	f.fills(n, func(s *store.Store) error {
		for i := range people {
			if _, err := s.TakeEntry(store.WaitlistEntry{ID: fmt.Sprint("p", i+1), WaitlistID: fmt.Sprint("w", n), Email: person(n, i+1), RawData: "{}", CreatedAt: night}, store.NoLimit()); err != nil {
				return err
			}
		}
		_, err := s.BroadcastToWaitlist(news(n), nil)
		return err
	})
}

func news(n int) store.Broadcast {
	return store.Broadcast{ID: fmt.Sprint("b", n), WaitlistID: fmt.Sprint("w", n), Subject: "News", Body: "We open soon."}
}

func person(n, i int) string { return fmt.Sprintf("p%d@%d.example.org", i, n) }

// newsOf is what is told when each of them has the email.
func newsOf(n, people int) (all []string) {
	for i := range people {
		all = append(all, "email "+person(n, i+1)+" News")
	}
	return all
}

// due notes that these have an email to send at a moment.
func (f *folder) due(at time.Time, all ...int) {
	f.t.Helper()
	f.by(func(m *service.Main) (err error) {
		for _, n := range all {
			err = errors.Join(err, m.MailDue(f.ids[n], at))
		}
		return err
	})
}

// noted is which organizations the service has noted, whenever theirs is due.
func (f *folder) noted() string {
	f.t.Helper()
	var all []string
	f.by(func(m *service.Main) error {
		m.Now = func() time.Time { return f.now().AddDate(9, 0, 0) }
		notes, err := m.MailToSend()
		for _, one := range notes {
			all = append(all, fmt.Sprint(slices.Index(f.ids, one.Organization)))
		}
		return err
	})
	slices.Sort(all)
	return strings.Join(all, " ")
}

// sends is what the service does from time to time with the emails that are due, until so many
// notices were told.
func (r *running) sends(told int) {
	r.t.Helper()
	r.SendMail(context.Background())
	r.must(support.Until(fmt.Sprintf("%d notices", told), func() (bool, string, error) {
		got := len(r.asTold())
		return got >= told, fmt.Sprint(got), nil
	}))
	r.settled()
}

// forgets waits until only these are noted.
func (r *running) forgets(what, want string) {
	r.t.Helper()
	if err := support.Until(what+", the notes to be of: "+want, func() (bool, string, error) {
		got := r.noted()
		return got == want, got, nil
	}); err != nil {
		r.t.Error(err)
	}
}

// TestOnlyThoseWithAnEmailToSendAreOpened: after a start nobody asks for a page. One whose
// email is due later is opened then.
func TestOnlyThoseWithAnEmailToSendAreOpened(t *testing.T) { // ORG-AC30, ORG-AC20, design §3
	t.Parallel()
	f := newFolder(t, 8)
	for _, n := range []int{2, 5, 6} {
		f.writes(n, 3)
	}
	f.due(night.Add(-time.Hour), 2)
	f.due(night, 5)
	f.due(night.Add(time.Hour), 6)
	r := f.starts(setup{})
	r.sends(6)
	f.hasTold("ORG-AC30 at the start", append(newsOf(2, 3), newsOf(5, 3)...)...)
	f.is("ORG-AC30 opened were", r.opened(), "2x1 5x1")
	r.forgets("ORG-AC30 after them", "6")

	f.later(night.Add(time.Hour))
	r.sends(9)
	f.hasTold("ORG-AC30 an hour later", append(append(newsOf(2, 3), newsOf(5, 3)...), newsOf(6, 3)...)...)
	r.forgets("ORG-AC30 an hour later", "")
}

// TestANoteWithNothingToSendOpensOnce, and goes: the program died before the email was queued.
func TestANoteWithNothingToSendOpensOnce(t *testing.T) { // ORG-AC30
	t.Parallel()
	f := newFolder(t, 3)
	f.due(night, 1)
	r := f.starts(setup{})
	r.sends(0)
	r.forgets("ORG-AC30 with nothing to send", "")
	f.is("ORG-AC30 opened were", r.opened(), "1x1")
	r.stops()
	r = f.starts(setup{})
	r.sends(0)
	f.is("ORG-AC30 opened after the next start were", r.opened(), "")
	f.hasTold("ORG-AC30 to anybody")
}

// TestANoteThatCanNotBeTakenAwayStays: the emails went, each once, and the note goes as soon as it
// can. The log says whose it is.
func TestANoteThatCanNotBeTakenAwayStays(t *testing.T) { // ORG-AC30, E15
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	said := ownprocess.LogOf(t)
	f := newFolder(t, 2)
	f.writes(1, 2)
	f.due(night, 1)
	r := f.starts(setup{polls: time.Millisecond}) // it drops a trigger that it doesn't know
	f.sql(-1, "CREATE TRIGGER zz_no BEFORE DELETE ON mail_due BEGIN SELECT RAISE(ABORT, 'zz-no'); END")
	r.SendMail(context.Background()) // not sends, which waits for a moment with nothing under way: with these polls there is hardly one
	r.must(support.Until("2 notices", func() (bool, string, error) {
		got := len(r.asTold())
		return got >= 2, fmt.Sprint(got), nil
	}))
	r.must(support.Until("the note to be tried twice", func() (bool, string, error) {
		n := strings.Count(said.String(), "organization "+f.ids[1]+": take a note of an email away")
		return n >= 2, fmt.Sprint(n), nil
	}))
	f.is("E15 while no note can be taken away there is the one of", f.list(-1, "SELECT organization_id FROM mail_due"), f.ids[1])
	f.sql(-1, "DROP TRIGGER zz_no")
	r.forgets("E15 once it can be taken away", "")
	f.hasTold("ORG-AC30 of all this", newsOf(1, 2)...)
}

// TestManyWithEmailsStayUnderTheNumberThatMayBeOpen: all get their turn, and some are open.
func TestManyWithEmailsStayUnderTheNumberThatMayBeOpen(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	const many, open, atOnce = 24, 5, 3
	f := newFolder(t, many)
	var all []int
	var want []string
	for n := range many {
		f.writes(n, 2)
		all = append(all, n)
		want = append(want, newsOf(n, 2)...)
	}
	f.due(night, all...)
	r := f.starts(setup{open: open, atOnce: atOnce})
	var most atomic.Int32
	f.answers(func(string) error {
		now, _ := r.orgs.Count()
		for {
			had := most.Load()
			if int32(now) <= had || most.CompareAndSwap(had, int32(now)) {
				return nil
			}
		}
	})
	if err := support.Until("each to have its emails", func() (bool, string, error) {
		r.SendMail(context.Background())
		got := len(f.asTold())
		return got >= len(want), fmt.Sprint(got), nil
	}); err != nil {
		t.Error(err)
	}
	r.settled()
	f.hasTold("ORG-AC30 of all", want...)
	if got := most.Load(); got == 0 || got > open {
		t.Errorf("E12 %d were open at one moment, want at most %d", got, open)
	}
	if got := f.most["email"]; got > atOnce {
		t.Errorf("ORG-AC20 %d emails were under way at one moment, want at most %d", got, atOnce)
	}
	r.forgets("ORG-AC30 after them", "")
}

// TestEmailsLeaveHalfTheRoomToVisitors: many have emails to send, and the mail server answers
// none of them for a while. However often it looks, no more than half of those that may be
// open are opened for that.
func TestEmailsLeaveHalfTheRoomToVisitors(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	const many, open = 9, 6
	f := newFolder(t, many)
	var all []int
	for n := range many {
		f.writes(n, 1)
		all = append(all, n)
	}
	f.due(night, all...)
	r := f.starts(setup{open: open, polls: day})
	answers := make(chan struct{})
	f.answers(func(string) error { <-answers; return nil })
	ctx, done := context.WithTimeout(context.Background(), 10*time.Second) // for one that waits for a place
	defer done()
	for look := range 3 {
		r.SendMail(ctx)
		if got := len(strings.Fields(r.opened())); got > open/2 || got == 0 {
			t.Errorf("E12 after look %d of the emails %d were opened, want %d of %d at most", look+1, got, open/2, open)
		}
	}
	close(answers)
	if err := support.Until("each to have its email", func() (bool, string, error) {
		r.SendMail(context.Background())
		got := len(f.asTold())
		return got >= many, fmt.Sprint(got), nil
	}); err != nil {
		t.Error(err)
	}
}

// TestAnEmailIsNotedBeforeItIsQueued: where it can't be noted it is not queued, and whoever
// writes it is told.
func TestAnEmailIsNotedBeforeItIsQueued(t *testing.T) { // ORG-AC30, E4
	t.Parallel()
	f := newFolder(t, 2)
	r := f.starts(setup{})
	queued := false
	r.must(r.Queue(f.ids[1], func() error {
		queued = true
		f.is("ORG-AC30 while it is queued these are noted", f.noted(), "1")
		return nil
	}))
	if !queued {
		t.Error("ORG-AC30 it was not queued")
	}
	if err := r.Queue(f.ids[1], func() error { return errNotDone }); !errors.Is(err, errNotDone) {
		t.Errorf("one that can't be queued is answered %v, want %v", err, errNotDone)
	}
	r.stops()

	r = f.starts(setup{ends: 1})
	var err error
	r.lives(func() {
		err = r.Queue(f.ids[0], func() error { t.Error("ORG-AC30 it is queued, and nobody would know after a crash"); return nil })
	})
	if err == nil {
		t.Error("ORG-AC30 an email that can't be noted is said to be queued")
	}
}

// aList is the waitlists of an organization, which says when an email is written to one.
type aList struct {
	*store.Store
	written func()
}

func (l aList) BroadcastToWaitlist(b store.Broadcast, shown *int) (int, error) {
	l.written()
	return l.Store.BroadcastToWaitlist(b, shown)
}

// TestThePagesNoteAnEmailBeforeItIsWritten: what they write to a waitlist goes the same way,
// with the number of people and the refusal as the waitlist gives them, and nothing is written
// that can't be noted.
func TestThePagesNoteAnEmailBeforeItIsWritten(t *testing.T) { // ORG-AC30, E4
	t.Parallel()
	f := newFolder(t, 2)
	r := f.starts(setup{})
	const people = 3
	noted := []string{}
	writes := func(b store.Broadcast, shown int) (n int, err error) {
		b.Postal = &aPostalAddress // without one they write nothing (T72 of phase 6)
		f.fills(1, func(s *store.Store) error {
			n, err = r.Waitlists(f.ids[1], aList{s, func() { noted = append(noted, f.noted()) }}).BroadcastToWaitlist(b, &shown)
			return nil
		})
		return n, err
	}
	f.fills(1, func(s *store.Store) error {
		for i := range people {
			if _, err := s.TakeEntry(store.WaitlistEntry{ID: fmt.Sprint("p", i), WaitlistID: "w1", Email: person(1, i), RawData: "{}", CreatedAt: night}, store.NoLimit()); err != nil {
				return err
			}
		}
		return nil
	})
	if _, err := writes(news(1), people-1); err == nil {
		t.Error("ORG-AC30 an email to more people than the page showed is written, and nobody is told")
	}
	if n, err := writes(news(1), people); n != people || err != nil {
		t.Errorf("ORG-AC30 an email to %d people is written to %d, %v", people, n, err)
	}
	if want := []string{"1", "1"}; !slices.Equal(noted, want) {
		t.Errorf("ORG-AC30 as each was written these were noted: %q, want %q", noted, want)
	}
	f.is("ORG-AC30 written are", f.list(1, "SELECT id FROM broadcasts"), "b1")

	r.must(r.base.Close())
	again := news(1)
	again.ID = "b2"
	if _, err := writes(again, people); err == nil {
		t.Error("ORG-AC30 an email that can't be noted is said to be written")
	}
	f.is("ORG-AC30 written are, when nothing can be noted,", f.list(1, "SELECT id FROM broadcasts"), "b1")
}

// TestTheNoteStaysUntilTheEmailWent: the sender has nothing to do just as the next email is
// queued. What the service has noted is there as long as somebody has not got it.
func TestTheNoteStaysUntilTheEmailWent(t *testing.T) { // ORG-AC30, E4
	t.Parallel()
	const times = 15
	f := newFolder(t, 1)
	f.fills(0, func(s *store.Store) error {
		_, err := s.TakeEntry(store.WaitlistEntry{ID: "p1", WaitlistID: "w0", Email: person(0, 1), RawData: "{}"}, store.NoLimit())
		return err
	})
	r := f.starts(setup{})
	gate := make(chan struct{})
	f.answers(func(string) error { <-gate; return nil })
	for i := range times {
		r.must(r.orgs.Use(context.Background(), f.ids[0], func(o *orgs.Org) error { // which wakes its sender
			return r.Queue(o.ID, func() error {
				b := news(0)
				b.ID = fmt.Sprint("b", i)
				_, err := o.Store.BroadcastToWaitlist(b, nil)
				return err
			})
		}))
		f.is(fmt.Sprintf("ORG-AC30 email %d is not sent, and noted are", i+1), f.noted(), "0")
		select {
		case gate <- struct{}{}:
		case <-time.After(20 * time.Second):
			t.Fatalf("ORG-AC30 after 20 seconds nobody sends email %d", i+1)
		}
		r.must(support.Until("the email to arrive", func() (bool, string, error) {
			got := len(f.asTold())
			return got > i, fmt.Sprint(got), nil
		}))
	}
	r.forgets("ORG-AC30 after the last", "")
}

// TestOneThatWritesToThousandsHoldsUpNoOther: with room for one email at a time the other
// organization's goes out after one or two more of the many. An email takes a second of
// synctest's clock, which goes on when everybody waits.
func TestOneThatWritesToThousandsHoldsUpNoOther(t *testing.T) { // ORG-AC20, design §3
	t.Parallel()
	const many, before = 30, 5
	synctest.Test(t, func(t *testing.T) {
		f := newFolder(t, 2)
		f.writes(0, many)
		f.writes(1, 1)
		f.due(night, 0)
		r := f.starts(setup{atOnce: 1})
		f.answers(func(string) error { time.Sleep(time.Second); return nil })
		var all sync.WaitGroup
		all.Go(func() { r.SendMail(context.Background()) })
		r.must(support.Until("the first few", func() (bool, string, error) {
			got := len(f.asTold())
			return got >= before, fmt.Sprint(got), nil
		}))
		f.due(night, 1)
		all.Go(func() { r.SendMail(context.Background()) })
		r.must(support.Until("all emails", func() (bool, string, error) {
			got := len(f.asTold())
			return got == many+1, fmt.Sprint(got), nil
		}))
		all.Wait()
		r.settled()
		if at := slices.Index(f.asTold(), newsOf(1, 1)[0]); at < before || at > before+3 {
			t.Errorf("ORG-AC20 after %d of the many the other one's email went out as number %d, want it among the next", before, at+1)
		}
		if f.most["email"] != 1 {
			t.Errorf("ORG-AC20 %d were under way at one moment, want one", f.most["email"])
		}
		r.stops()
	})
}

// TestAnEmailGoesOutWhileNobodyLooks: the service that was started does it by itself. The clock
// is synctest's.
func TestAnEmailGoesOutWhileNobodyLooks(t *testing.T) { // ORG-AC30, ORG-AC20
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFolder(t, 3)
		time.Sleep(time.Until(night.Add(6 * time.Hour)))
		f.later(time.Now())
		f.by(func(m *service.Main) error { return m.RoundDone(time.Now()) })
		f.writes(1, 2)
		f.due(time.Now(), 1)
		r := f.starts(setup{clock: time.Now})
		r.Start()
		support.Passes(time.Minute)
		f.hasTold("ORG-AC30 a minute after the start", newsOf(1, 2)...)
		f.is("ORG-AC30 opened were", r.opened(), "1x1")
		f.writes(2, 1)
		f.due(time.Now().Add(30*time.Minute), 2)
		support.Passes(29 * time.Minute)
		f.is("ORG-AC30 before it is due opened were", r.opened(), "1x1")
		support.Passes(2 * time.Minute)
		f.hasTold("ORG-AC30 when it is due", append(newsOf(1, 2), newsOf(2, 1)...)...)
		r.stops()
	})
}
