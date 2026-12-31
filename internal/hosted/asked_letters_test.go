package hosted_test

import (
	"context"
	"errors"
	"net/textproto"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The emails of deletions that whoever runs the service said yes to, and those of suspensions, while the mail server is
// away or refuses an address (T68 of phase 6). What is expected comes from LCH-R11 and LCH-R12, the design's E9 and E12,
// and what was decided at the review of the task: each is tried less and less, up to once a day, for 30 days.

var (
	serverAway = errors.New("the mail server is away")
	noSuchBox  = &textproto.Error{Code: 550, Msg: "5.1.1 no such mailbox"}
)

// saysYes asks for a deletion and says yes to it.
func (r *running) saysYes(what, about string) {
	r.t.Helper()
	r.must(r.DeleteAsked(context.Background(), r.asksToDelete(what, about), readMark, r.theOwner()))
	r.settled()
}

// goesFor is the service by itself for so long, with a look at each step and the round of each night. It gives the moments
// at which tries grew.
func (r *running) goesFor(long, step time.Duration, tries func() int) (at []time.Time) {
	r.t.Helper()
	until := r.now().Add(long)
	night := r.now().Truncate(day).Add(day + 3*time.Hour)
	for r.now().Before(until) {
		r.later(r.now().Add(step))
		before := tries()
		if !r.now().Before(night) {
			r.round()
			night = night.Add(day)
		}
		r.looks()
		if tries() > before {
			at = append(at, r.now())
		}
	}
	return at
}

// toBen is each deed whose email goes to Ben, who owns organization 0 beside Ada: what is done, and whether he has it.
var toBen = map[string]struct {
	does func(r *running)
	told func(f *folder) int
}{
	"an organization is deleted": {func(r *running) { r.saysYes(service.AskOrganization, r.ids[0]) },
		func(f *folder) int { return times(f.ofDeletions(), "zz-ben") }},
	"an account is deleted": {func(r *running) { r.saysYes(service.AskAccount, r.idOf("zz-ben")) },
		func(f *folder) int { return times(f.ofDeletions(), "zz-ben") }},
	"an organization is suspended": {func(r *running) { r.suspends(0); r.looks() },
		func(f *folder) int { return times(f.ofDeeds(), "zz-ben: suspended") }},
}

// ---- how often it is tried ----

// TestAnEmailThatDoesNotGoIsTriedLessAndLess: soon at first, once a day in the end, and a few dozen times in all.
// It holds up nobody else's.
func TestAnEmailThatDoesNotGoIsTriedLessAndLess(t *testing.T) { // LCH-R11, LCH-R12, design E9, E12
	t.Parallel()
	for what, deed := range toBen {
		for why, says := range map[string]error{"the address is refused": noSuchBox, "the server is away": serverAway} {
			t.Run(what+", "+why, func(t *testing.T) {
				t.Parallel()
				f := newFolder(t, 2)
				f.tells = true
				f.joins(0, "zz-ben", service.Owner)
				f.joins(0, "zz-cleo", service.Member)
				f.joins(1, "zz-dan", service.Owner)
				x := f.refusing("zz-ben", says)
				r := f.starts(setup{})
				tries := func() int { return x.of("zz-ben") }
				began := f.now()
				deed.does(r)
				if tries() == 0 {
					t.Fatal("LCH-R12 it is not tried at once")
				}
				at := append([]time.Time{began}, r.goesFor(2*time.Hour, often, tries)...)
				if len(at) < 4 || len(at) > 15 {
					t.Fatalf("LCH-R12 in the first two hours it is tried %d times, want soon again and then less and less", len(at))
				}
				// Whoever comes later is told at once, whatever waits.
				r.saysYes(service.AskAccount, r.idOf("zz-cleo"))
				r.suspends(1)
				r.looks()
				if times(f.ofDeletions(), "zz-cleo") != 1 || times(f.ofDeeds(), "zz-dan: suspended") != 1 {
					t.Errorf("LCH-R12 one address is refused, and of the others these are told: %q and %q", f.ofDeletions(), f.ofDeeds())
				}
				at = append(at, r.goesFor(day, 5*time.Minute, tries)...)
				at = append(at, r.goesFor(28*day, 20*time.Minute, tries)...)
				if n := tries(); n > 60 {
					t.Errorf("LCH-R12 in 30 days it is tried %d times, want a few dozen", n)
				}
				for i := 1; i < len(at); i++ {
					if gap := at[i].Sub(at[i-1]); gap > day+time.Hour {
						t.Errorf("LCH-R12 after try %d it isn't tried for %v, want once a day at least", i, gap)
					}
				}
				if last := f.now().Sub(at[len(at)-1]); last > day+time.Hour {
					t.Errorf("LCH-R12 it isn't tried any more after %v, want for 30 days", at[len(at)-1].Sub(began))
				}
				r.goesFor(2*day, time.Hour, tries)
				if over := r.goesFor(3*day, time.Hour, tries); len(over) > 0 {
					t.Errorf("LCH-R12 after 32 days it is still tried: %v", over)
				}
				if deed.told(f) != 0 {
					t.Error("LCH-R12 it went to a server that refused it, so this tests nothing")
				}
				r.stops()
			})
		}
	}
}

// TestAMailServerThatIsBackAfterAnHourIsUsedWithinTheNext, for each that waits, and by a program that was started meanwhile.
func TestAMailServerThatIsBackAfterAnHourIsUsedWithinTheNext(t *testing.T) { // LCH-R11, LCH-R12, design E9, E12
	t.Parallel()
	for what, deed := range toBen {
		for _, again := range []bool{false, true} {
			t.Run(what+map[bool]string{true: ", and a new start"}[again], func(t *testing.T) {
				t.Parallel()
				f := newFolder(t, 1)
				f.tells = true
				f.joins(0, "zz-ben", service.Owner)
				x := f.refusing("zz-", serverAway)
				r := f.starts(setup{})
				deed.does(r)
				r.goesFor(time.Hour, often, func() int { return 0 })
				if n := x.of("zz-ben"); n < 3 || n > 15 {
					t.Errorf("LCH-R12 while the server is away for an hour it is tried %d times, want a few", n)
				}
				if again {
					r.stops()
					r = f.starts(setup{})
				}
				f.answers(nil)
				r.goesFor(75*time.Minute, often, func() int { return 0 })
				if n := deed.told(f); n != 1 {
					t.Errorf("LCH-R12 the server is back for 75 minutes, and Ben has %d emails, want one", n)
				}
				r.goesFor(3*day, time.Hour, func() int { return 0 })
				if n := deed.told(f); n != 1 {
					t.Errorf("LCH-R12 three days later Ben has %d emails, want one", n)
				}
				r.stops()
			})
		}
	}
}

// TestAnEmailThatWaitsLongHasTheNextOneWait: that it is suspended is tried seldom by the time it is opened again, and that it
// is open, which is new, is not told before.
func TestAnEmailThatWaitsLongHasTheNextOneWait(t *testing.T) { // LCH-R11, design E9
	t.Parallel()
	f := newFolder(t, 1)
	f.tells = true
	f.refusing("zz-", serverAway)
	r := f.starts(setup{})
	r.suspends(0)
	r.goesFor(10*time.Hour, 5*time.Minute, func() int { return 0 })
	f.answers(nil)
	r.restores(0)
	r.looks()
	if told := f.ofDeeds(); len(told) > 0 && told[0] != "zz-ada: suspended" {
		t.Fatalf("design E9 she is told %q before that it was suspended", told[0])
	}
	r.goesFor(2*day, 5*time.Minute, func() int { return 0 })
	f.is("design E9 with the server back she is told", strings.Join(f.ofDeeds(), ", "), "zz-ada: suspended, zz-ada: open again")
	r.stops()
}

// ---- which letter it is ----

// TestAnEmailThatComesInThePlaceOfAnotherIsStillSent: a program has read whom to tell, and its first email hangs. Meanwhile
// another one sends the second, and somebody else's deletion takes its place in the database. That one is theirs still.
func TestAnEmailThatComesInThePlaceOfAnotherIsStillSent(t *testing.T) { // LCH-R12, design E12
	t.Parallel()
	f := newFolder(t, 2)
	f.tells = true
	f.joins(0, "zz-ben", service.Owner)
	f.joins(1, "zz-cleo", service.Member)
	cleo := f.idOf("zz-cleo")
	first, second := f.starts(setup{}), f.starts(setup{})
	atTheServer, goOn := make(chan string, 1), make(chan struct{})
	var held, back atomic.Bool
	f.answers(func(line string) error {
		switch {
		case strings.Contains(line, "zz-cleo@") && !back.Load():
			return serverAway // hers has to be in the database still as the first program goes on
		case strings.HasSuffix(line, " is deleted") && held.CompareAndSwap(false, true):
			atTheServer <- line
			<-goOn
		}
		return nil
	})
	f.must(first.DeleteAsked(context.Background(), f.asksToDelete(service.AskOrganization, f.ids[0]), readMark, f.theOwner()))
	support.Within(t, 20*time.Second, atTheServer, "the first email at the mail server")
	second.looks()
	places := func() string {
		return f.list(-1, "SELECT group_concat(rowid, ' ') FROM (SELECT rowid FROM deletion_letters ORDER BY rowid)")
	}
	was := places()
	second.saysYes(service.AskAccount, cleo)
	if now := places(); was != "1" || now != "1 2" {
		t.Fatalf("the places in the database are %q and then %q, so this tests nothing", was, now)
	}
	close(goOn)
	first.settled()
	back.Store(true)
	first.goesFor(3*time.Hour, 5*time.Minute, func() int { return 0 })
	f.is("LCH-R12 these are told", strings.Join(f.ofDeletions(), ", "), "zz-ada, zz-ben, zz-cleo")
	first.stops()
	second.stops()
}

// ---- both, one after the other ----

// TestBothDeletionsOfOnePersonAreTold: first their organization is deleted and then their account, with the mail server away.
// Each has its email in the end, once, also where the program that sends them was started since.
func TestBothDeletionsOfOnePersonAreTold(t *testing.T) { // LCH-R12, design E12
	t.Parallel()
	for how, again := range map[string]bool{"by the same program": false, "by the next one": true} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 2)
			f.tells = true
			f.joins(0, "zz-ben", service.Owner)
			f.refusing("zz-", serverAway)
			r := f.starts(setup{})
			r.saysYes(service.AskOrganization, f.ids[0])
			r.goesFor(20*time.Minute, often, func() int { return 0 })
			r.saysYes(service.AskAccount, f.idOf("zz-ben"))
			r.goesFor(20*time.Minute, often, func() int { return 0 })
			if again {
				r.stops()
				r = f.starts(setup{})
			}
			f.answers(nil)
			r.goesFor(day+time.Hour, 5*time.Minute, func() int { return 0 })
			var subjects []string
			for _, one := range f.lettersTo("zz-ben@people.example") {
				subject, _, _ := strings.Cut(one, "\n")
				subjects = append(subjects, subject)
			}
			slices.Sort(subjects)
			f.is("LCH-R12 Ben is told", strings.Join(subjects, ", "), "Your account is deleted, zz-name 0 is deleted")
			f.is("LCH-R12 with the server back these are told", strings.Join(f.ofDeletions(), ", "), "zz-ada, zz-ben, zz-ben")
			f.is("LCH-R12 all are told, and in the database are left", f.list(-1, "SELECT email FROM deletion_letters"), "")
			r.stops()
		})
	}
}

// TestWhoeverDeletesTheirOwnAccountIsWrittenToNoMore: their organization was deleted by us, the email of it waits, and
// they delete their account themselves. Nothing of them stays, and the other owner is told.
func TestWhoeverDeletesTheirOwnAccountIsWrittenToNoMore(t *testing.T) { // LCH-R12, PAY-AC38, design E12
	t.Parallel()
	f := newFolder(t, 2)
	f.tells = true
	f.joins(0, "zz-ben", service.Owner)
	f.refusing("zz-", serverAway)
	r := f.starts(setup{})
	r.saysYes(service.AskOrganization, f.ids[0])
	f.is("two are to be told, or this tests nothing", f.list(-1, "SELECT count(*) FROM deletion_letters"), "2")
	f.by(func(m *service.Main) error {
		ben, err := m.GetUserByUsername("zz-ben@people.example")
		return errors.Join(err, m.DeleteAccount(ben))
	})
	f.is("LCH-R12 with his account gone these are to be told", f.list(-1, "SELECT email FROM deletion_letters"), "zz-ada@people.example")
	f.answers(nil)
	r.goesFor(day+time.Hour, 5*time.Minute, func() int { return 0 })
	f.is("LCH-R12 these are told", strings.Join(f.ofDeletions(), ", "), "zz-ada")
	r.stops()
}
