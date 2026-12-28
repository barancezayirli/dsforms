package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// One email for one state of a month, however often the plan changes and an address is refused,
// and one email at last where nobody was told (T14 of phase 2, ORG-AC24). What the main database
// keeps for it is tested in internal/service/limit_emails_test.go. Without another number a month
// has 9 messages.

// late is the evening before a month ends: the next night is in April.
var late = time.Date(2027, time.March, 31, 22, 0, 0, 0, time.UTC)

const (
	threeWait = "3 messages are waiting for you"
	fourLeft  = "4 submissions left this month"
)

var errLater = errors.New("451 later")

// changes gives organization 0 another number, and lets in what has room.
func (r *running) changes(messages int) {
	r.t.Helper()
	r.allows(0, messages)
	r.looks()
}

// aMonth is what happens to organization 0, and what Ada is told of it.
type aMonth struct {
	at    time.Time // when it begins, by day if it is not said
	had   int       // messages before the program starts, which have room
	of    int       // the first number, 0 is the usual
	does  func(r *running, x *refuses)
	told  []string // to Ada by the end, two nights later
	words string   // in the last of them
}

func TestOneEmailForOneStateOfAMonth(t *testing.T) { // ORG-AC24, ORG-R13
	t.Parallel()
	eachMonth(t, map[string]aMonth{
		"two numbers are refused, and the month turns": {at: late, had: 9, does: func(r *running, x *refuses) {
			r.takes(0, "m-10") // over 9
			r.changes(11)
			r.takes(0, some(11, 14)...) // over 11
			x.refuse("")
		}, told: []string{threeWait}, words: "reached 11 submissions in March"},
		"one is refused, the next is told, and the month turns": {at: late, had: 9, does: func(r *running, x *refuses) {
			r.takes(0, "m-10")
			r.changes(11)
			x.refuse("")
			r.takes(0, some(11, 14)...)
		}, told: []string{oneWaiting}, words: "reached 11 submissions this month"},
		"back to a number that was told, and the month turns": {at: late, had: 9, does: func(r *running, x *refuses) {
			x.refuse("")
			r.takes(0, "m-10")
			x.refuse("zz-ada")
			r.changes(11)
			r.takes(0, "m-11", "m-12")
			r.changes(9)
			x.refuse("")
		}, told: []string{oneWaiting}},
		"back to a number that was told, with a message more, and the month turns": {at: late, had: 9, does: func(r *running, x *refuses) {
			x.refuse("")
			r.takes(0, "m-10")
			x.refuse("zz-ada")
			r.changes(11)
			r.takes(0, "m-11", "m-12")
			r.changes(9)
			r.takes(0, "m-13")
			x.refuse("")
		}, told: []string{oneWaiting}},
		"back to a number that was told, in the middle of the month": {had: 9, does: func(r *running, x *refuses) {
			x.refuse("")
			r.takes(0, "m-10")
			x.refuse("zz-ada")
			r.changes(11)
			r.takes(0, "m-11", "m-12")
			r.changes(9)
			r.takes(0, "m-13")
			x.refuse("")
		}, told: []string{oneWaiting}},
		"a bigger number is refused once, and the month turns": {at: late, had: 9, does: func(r *running, x *refuses) {
			x.refuse("")
			r.takes(0, "m-10")
			x.refuse("zz-ada")
			r.changes(11)
			r.takes(0, "m-11", "m-12")
			x.refuse("")
		}, told: []string{oneWaiting, oneWaiting}, words: "reached 11 submissions in March"},
		"few are left of two numbers, each refused": {had: 15, of: 20, does: func(r *running, x *refuses) {
			r.takes(0, "m-16")
			r.changes(22)
			r.takes(0, "m-17", "m-18")
			x.refuse("")
		}, told: []string{fourLeft}, words: "used 18 of its 22"},
		"few are left, back to a number that was told": {had: 15, of: 20, does: func(r *running, x *refuses) {
			x.refuse("")
			r.takes(0, "m-16")
			x.refuse("zz-ada")
			r.changes(22)
			r.takes(0, "m-17", "m-18")
			r.changes(20)
			x.refuse("")
		}, told: []string{fourLeft}, words: "used 16 of its 20"},
	})
}

// TestWhoWasNotToldOfALimitIsTold: nobody was told, and it is so again. And what is still owed says
// what is so by then.
func TestWhoWasNotToldOfALimitIsTold(t *testing.T) { // ORG-AC24
	t.Parallel()
	eachMonth(t, map[string]aMonth{
		"more room for one night, and none again": {had: 9, does: func(r *running, x *refuses) {
			r.takes(0, "m-10")
			r.changes(12)
			r.nights(1)
			r.changes(9)
			x.refuse("")
			r.takes(0, some(11, 15)...)
		}, told: []string{"5 messages are waiting for you"}, words: "reached 9 submissions this month"},
		"more room for one night, and none again, twice": {had: 9, does: func(r *running, x *refuses) {
			r.takes(0, "m-10")
			r.changes(100)
			r.nights(1)
			r.changes(9)
			x.refuse("")
			r.takes(0, "m-11")
			r.nights(2)
			r.changes(100)
			r.nights(1)
			r.changes(9)
			r.takes(0, "m-12")
		}, told: []string{oneWaiting}},
		"few are left again": {had: 15, of: 20, does: func(r *running, x *refuses) {
			r.takes(0, "m-16")
			r.changes(100)
			r.nights(1)
			r.changes(20)
			x.refuse("")
		}, told: []string{fourLeft}},
		"it may have arrived, and there was more room between": {had: 9, does: func(r *running, x *refuses) {
			x.answers(unsure{})
			r.takes(0, "m-10")
			x.refuse("")
			r.changes(100)
			r.nights(1)
			r.changes(9)
			r.takes(0, "m-11")
		}},

		// What a changed number does to an email that is still owed.
		"the plan changes in the new month, and one waits still": {at: late, had: 9, does: func(r *running, x *refuses) {
			r.takes(0, some(10, 12)...)
			x.refuse("")
			r.later(r.now().Add(3 * time.Hour)) // April
			r.changes(11)
		}, told: []string{oneWaiting}, words: "reached 11 submissions in March"},
		"told in March, and the plan changes in April": {at: late, had: 9, does: func(r *running, x *refuses) {
			x.refuse("")
			r.takes(0, some(10, 12)...)
			r.later(r.now().Add(3 * time.Hour))
			r.changes(11)
		}, told: []string{oneWaiting}},
		"few were left, and now none, but nothing waits": {had: 7, does: func(r *running, x *refuses) {
			r.takes(0, "m-8")
			x.refuse("")
			r.takes(0, "m-9")
		}},
		"the month is used up to the last, and nothing waits": {had: 9, does: func(r *running, x *refuses) {
			x.refuse("")
			r.nights(1)
			r.is("ORG-AC24 noted of a month with nothing to tell", r.list(-1, "SELECT count(*) FROM limit_emails"), "0")
		}},
	})
}

func eachMonth(t *testing.T, months map[string]aMonth) {
	for name, tc := range months {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := ofLimits(t, 1)
			if tc.at.IsZero() {
				tc.at = night.Add(6 * time.Hour)
			}
			if tc.of > 0 {
				f.allows(0, tc.of)
			}
			f.later(tc.at)
			f.comes(0, 100, tc.at.Add(-time.Hour), some(1, tc.had)...)
			x := f.refusing("zz-ada", errLater)
			r := f.starts(setup{})
			tc.does(r, x)
			r.nights(2)
			f.toldOwners("ORG-AC24 "+name+", two nights later", adas(tc.told)...)
			if n := len(f.letters); tc.words != "" && n > 0 && !strings.Contains(f.letters[n-1].Intro, tc.words) {
				t.Errorf("ORG-AC24 %s: the last says %q, want %q", name, f.letters[n-1].Intro, tc.words)
			}
			// Nothing is left that each look would take up again.
			f.is("ORG-AC24 "+name+": still to be sent are", f.list(-1, "SELECT count(*) FROM limit_emails WHERE settled = 0"), "0")
		})
	}
}

// adas is what Ada is told, by the subjects.
func adas(subjects []string) (all []string) {
	for _, one := range subjects {
		all = append(all, toEach(one, "zz-ada")...)
	}
	return all
}

// answers has whoever is refused be answered something else.
func (x *refuses) answers(says error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.says = says
}

// TestTheNumberChangesWhileAnEmailIsUnderWay: another program notes the new number, and then the
// first email is refused. It was about a number that is no more.
func TestTheNumberChangesWhileAnEmailIsUnderWay(t *testing.T) { // ORG-AC24, E4
	t.Parallel()
	for name, says := range map[string]error{"it is refused": errLater, "a stop cuts it off": fmt.Errorf("send: %w", context.Canceled)} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := ofLimits(t, 1)
			f.later(late)
			f.comes(0, 9, late.Add(-time.Hour), some(1, 9)...)
			one, other := f.starts(setup{}), f.starts(setup{})
			var had atomic.Bool
			f.answers(func(line string) error {
				if !strings.HasPrefix(line, "owner ") || !had.CompareAndSwap(false, true) {
					return nil
				}
				other.changes(11)
				other.takes(0, some(11, 14)...) // its email goes out meanwhile
				return says
			})
			one.takes(0, "m-10")
			one.nights(4)
			f.toldOwners("ORG-AC24 "+name+" as the new number is told", toEach(oneWaiting, "zz-ada")...)
		})
	}
}

// TestTheNumberChangesBetweenTwoOwners: the second is told what is so by then, once.
func TestTheNumberChangesBetweenTwoOwners(t *testing.T) { // ORG-AC24
	t.Parallel()
	for name, tc := range map[string]struct {
		at    time.Time
		of    int
		had   int
		then  func(f *folder)
		after bool // a night after it was refused at first
		want  int  // emails to the two, in all
	}{
		"messages wait for another number": {at: night, of: 9, had: 10, want: 3, then: func(f *folder) {
			f.allows(0, 11)
			f.fills(0, func(s *store.Store) error {
				_, err := s.ReleaseWaiting(store.Allow(f.now(), 11, 11, theirDays))
				return err
			})
			f.comes(0, 11, f.now(), "m-11", "m-12")
		}},
		"few are left of another number": {at: night, of: 20, had: 16, want: 3, then: func(f *folder) { f.allows(0, 19) }},
		"there is room for those of last month, and they are not let in yet": {at: late, of: 9, had: 10, after: true, want: 1,
			then: func(f *folder) { f.allows(0, 100) }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := ofLimits(t, 1)
			f.joins(0, "zz-ben", service.Owner)
			f.allows(0, tc.of)
			f.later(tc.at)
			f.comes(0, tc.of, tc.at, some(1, tc.had)...)
			refused, first := tc.after, true
			f.answersInTurn(func(line string) error {
				switch {
				case !strings.HasPrefix(line, "owner "):
				case refused:
					return errLater
				case first:
					first = false
					tc.then(f)
				}
				return nil
			})
			r := f.starts(setup{atOnce: 1})
			r.round()
			refused = false
			r.nights(3)
			if told := f.toOwners(); len(told) != tc.want {
				t.Errorf("ORG-AC24 where %s after the first was told: %q, want %d emails", name, told, tc.want)
			}
		})
	}
}

// TestALimitThroughTrouble: each question to the main database about the email itself is refused
// once, and the next round, at the same moment, tells what was not told. Nothing stays claimed by
// nobody, and nobody hears twice.
func TestALimitThroughTrouble(t *testing.T) { // ORG-AC24, E15
	t.Parallel()
	from := ofLimits(t, 1)
	from.comes(0, 9, night.Add(-time.Hour), some(1, 10)...)
	from.by(func(m *service.Main) error { return m.RoundDone(night.Add(-day)) })
	asked := func(t *testing.T, refused int) (sentAt int) {
		f := from.copied(t)
		r := f.starts(setup{})
		main := dbfail.Watch(t, r.base.DB())
		f.answersInTurn(func(string) error { sentAt = main.Asked(); return nil })
		var refuses func(n int) bool
		if refused > 0 {
			refuses = func(n int) bool { return n == refused }
		}
		main.During(refuses, r.round)
		r.stops()
		f.starts(setup{}).round() // it keeps its connections, and is faster
		f.toldOwners(fmt.Sprintf("E15 with question %d refused", refused), toEach(oneWaiting, "zz-ada")...)
		return sentAt
	}
	sentAt := asked(t, 0)
	if sentAt < 5 {
		t.Fatalf("the email went out after %d questions", sentAt)
	}
	// From the claim, through what the email says, to the note of what became of it.
	for refused := sentAt - 4; refused <= sentAt+1; refused++ {
		t.Run(fmt.Sprint(refused), func(t *testing.T) {
			t.Parallel()
			asked(t, refused)
		})
	}
}

// TestOnlyTheNightTriesAgain: what was refused is not tried anew with every message that comes.
func TestOnlyTheNightTriesAgain(t *testing.T) { // ORG-AC24
	t.Parallel()
	f := ofLimits(t, 1)
	f.comes(0, 9, night, some(1, 9)...)
	tried := 0
	f.answersInTurn(func(line string) error {
		if strings.HasPrefix(line, "owner ") {
			tried++
		}
		return errLater
	})
	r := f.starts(setup{})
	r.takes(0, some(10, 14)...)
	if tried != 1 {
		t.Errorf("ORG-AC24 with five messages that wait an owner's email is tried %d times, want once", tried)
	}
	r.nights(4)
	if tried != 3 {
		t.Errorf("ORG-AC24 four nights later it was tried %d times, want 3", tried)
	}
}

// TestFewAreNotLeftWhileMessagesWait: there is room again, and what waits is not let in yet.
func TestFewAreNotLeftWhileMessagesWait(t *testing.T) { // ORG-AC24, ORG-R13
	t.Parallel()
	f := ofLimits(t, 1)
	f.allows(0, 15)
	f.comes(0, 15, night, some(1, 16)...)
	r := f.starts(setup{})
	f.allows(0, 18)
	r.takes(0, "m-17")
	f.toldOwners("ORG-AC24 with room for 18, and some that wait still")
	r.looks()
	r.nights(1)
	f.toldOwners("ORG-AC24 once they are let in", toEach(oneLeft, "zz-ada")...)
}

// TestAStopKnowsOfTheEmailOfALimit that is under way, as of every email.
func TestAStopKnowsOfTheEmailOfALimit(t *testing.T) { // ORG-AC24, E13
	t.Parallel()
	f := ofLimits(t, 1)
	f.comes(0, 9, night.Add(-time.Hour), some(1, 10)...)
	r := f.starts(setup{})
	under := 0
	f.answersInTurn(func(string) error {
		over, end := context.WithCancel(context.Background())
		end()
		under = r.work.Wait(over)["email"]
		return nil
	})
	r.round()
	if under != 1 {
		t.Errorf("ORG-AC24 while an owner's email is on its way a stop counts %d emails, want 1", under)
	}
}

// TestWithoutAMailServerALimitStaysOwed until there is one again.
func TestWithoutAMailServerALimitStaysOwed(t *testing.T) { // ORG-AC24
	t.Parallel()
	f := ofLimits(t, 1)
	f.comes(0, 9, night.Add(-time.Hour), some(1, 10)...)
	x := f.refusing("zz-ada", errLater)
	r := f.starts(setup{})
	r.round()
	r.stops()
	x.refuse("")
	f.tells = false
	r = f.starts(setup{})
	r.round()
	r.stops()
	f.tells = true
	f.starts(setup{}).round() // at the same moment: nobody has claimed it
	f.toldOwners("ORG-AC24 with a mail server again", toEach(oneWaiting, "zz-ada")...)
}

// TestWithoutAMailServerANightDoesNoWorkForLimits: nothing is noted that nobody could send.
func TestWithoutAMailServerANightDoesNoWorkForLimits(t *testing.T) { // ORG-AC24, E12
	t.Parallel()
	f := ofLimits(t, 1)
	f.comes(0, 9, night.Add(-time.Hour), some(1, 10)...)
	f.tells = false
	f.starts(setup{}).round()
	f.is("ORG-AC24 without a mail server a night notes", f.list(-1, "SELECT count(*) FROM limit_emails"), "0")
}

// holdsFirst has the mail server hold the next email to an owner until let.
func (f *folder) holdsFirst() (let func()) {
	held := make(chan struct{})
	var had atomic.Bool
	f.answers(func(line string) error {
		if strings.HasPrefix(line, "owner ") && had.CompareAndSwap(false, true) {
			<-held
		}
		return nil
	})
	return sync.OnceFunc(func() { close(held) })
}

// TestManyMessagesLeaveOneSendingWaiting: a mail server is slow, every turn is taken, and
// messages go on coming to somebody else who is at the limit. Once there is a turn, one sending
// has been waiting, or none where nothing is due: the main database is asked no more than after
// a single message.
func TestManyMessagesLeaveOneSendingWaiting(t *testing.T) { // ORG-AC24, E12
	t.Parallel()
	from := ofLimits(t, 2)
	for n := range 2 {
		from.comes(n, 9, night, some(1, 9)...)
	}
	for name, tc := range map[string]struct {
		before func(r *running, x *refuses) // with "m-10", which waits
		least  int                          // messages that the many are compared with
	}{
		"nobody was told yet": {nil, 1},
		"all were told":       {func(r *running, _ *refuses) { r.takes(0, "m-10") }, 0},
		"the night is to try again": {func(r *running, x *refuses) {
			x.refuse("zz-ada")
			r.takes(0, "m-10")
		}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			asks := func(messages int) (asked int) {
				synctest.Test(t, func(t *testing.T) {
					f := from.copied(t)
					f.from(night.Add(6 * time.Hour))
					r := f.starts(setup{atOnce: 1, polls: day})
					if x := f.refusing("", errLater); tc.before != nil {
						tc.before(r, x)
					}
					let := f.holdsFirst()
					defer let()
					r.must(r.take(1, "m-10")) // its email has the only turn
					support.Passes(time.Second)
					for _, id := range some(11, 10+messages) {
						r.must(r.take(0, id))
						support.Passes(time.Second)
					}
					asked = dbfail.Watch(t, r.base.DB()).During(nil, func() { let(); support.Passes(time.Second) })
					r.stops()
				})
				return asked
			}
			if few, many := asks(tc.least), asks(4); few == 0 || many != few {
				t.Errorf("ORG-AC24 where %s, 4 messages while every turn is taken leave %d questions for when there is one, want the %d that %d leave", name, many, few, tc.least)
			}
		})
	}
}

// TestTwoThatWaitForATurnAreBothTold: the only turn is taken as two organizations reach their
// limit. The owners of each are told as soon as there is a turn, not by a later look.
func TestTwoThatWaitForATurnAreBothTold(t *testing.T) { // ORG-AC24, ORG-AC9, E12
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := ofLimits(t, 3)
		for n := range 3 {
			f.comes(n, 9, night, some(1, 9)...)
		}
		f.from(night.Add(6 * time.Hour))
		r := f.starts(setup{atOnce: 1, polls: day})
		let := f.holdsFirst()
		defer let()
		for n := range 3 { // the first has the turn, and in the last ones one and two wait
			for _, id := range some(10, 10+max(0, n-1)) {
				r.must(r.take(n, id))
				support.Passes(time.Second)
			}
		}
		let()
		support.Passes(time.Second)
		f.toldOwners("ORG-AC24 with one turn for all",
			append(toEach("1 message is waiting for you", "zz-ada", "zz-ada"), toEach("2 messages are waiting for you", "zz-ada")...)...)
		r.stops()
	})
}

// TestANightThatIsEndedWaitsForNoFurtherTurn: it ends as the first of two owners is told, and
// then the only turn is somebody else's, whose mail server hangs.
func TestANightThatIsEndedWaitsForNoFurtherTurn(t *testing.T) { // ORG-AC24, E13
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := ofLimits(t, 2)
		f.joins(0, "zz-ben", service.Owner)
		f.from(night)
		f.comes(0, 9, f.now(), some(1, 10)...)
		f.comes(1, 9, f.now(), some(1, 9)...)
		r := f.starts(setup{atOnce: 1, polls: day})
		ctx, end := context.WithCancel(context.Background())
		defer end()
		held := make(chan struct{})
		let := sync.OnceFunc(func() { close(held) })
		defer let()
		var owners, others atomic.Int32
		f.answers(func(line string) error {
			if !strings.HasPrefix(line, "owner ") {
				others.Add(1)
				<-held
				return nil
			}
			if owners.Add(1) == 1 {
				support.Passes(time.Second) // until all else of the night is done
				end()
				f.comes(1, 9, f.now(), "m-10")
				f.allows(1, 10)
				go r.LookAtChanges(context.Background())
				support.Passes(time.Second) // until what it lets in waits for the turn that this one has
			}
			return nil
		})
		var ended atomic.Bool
		go func() { r.Round(ctx); ended.Store(true) }()
		support.Passes(time.Minute)
		if owners.Load() != 1 || others.Load() != 1 {
			t.Fatalf("begun are %d emails to owners and %d of another organization, want the first of the night and the one that holds the turn", owners.Load(), others.Load())
		}
		if !ended.Load() {
			t.Error("E13 a night that was ended still waits for a turn, to tell the second owner")
		}
		let()
		r.stops()
	})
}
