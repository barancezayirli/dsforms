package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What is under way as an organization is suspended, what a night does with it meanwhile, and the email of each
// deed to its owners (T62 of phase 6). What is expected comes from planning/specs/ready-to-launch.md (LCH-R11,
// LCH-R14), the design's E7 and E9, and the drawing email.service. The drivers are in background_test.go,
// killed_test.go and waitlist_mail_test.go; suspends, restores and turn are in suspended_money_test.go.

// TestSlow_AListOfAThousandStopsAsItIsSuspended: the one that is with the mail server goes out, and no other. Restored,
// each of the others has it once.
func TestSlow_AListOfAThousandStopsAsItIsSuspended(t *testing.T) { // LCH-R14, design E7
	t.Parallel()
	listStops(t, 1000, 1, 2, 500, 999, 1000)
}

// TestAShortListStopsAsItIsSuspended is the same of twenty, beside every change.
func TestAShortListStopsAsItIsSuspended(t *testing.T) { // LCH-R14, design E7
	t.Parallel()
	listStops(t, 20, 1, 2, 10, 19, 20)
}

// listStops has a list for so many people be suspended as each of these is with the mail server.
func listStops(t *testing.T, people int, at ...int) {
	t.Helper()
	for _, stops := range at {
		t.Run(fmt.Sprint("at the ", stops), func(t *testing.T) {
			t.Parallel()
			byTheClock(t, 1, func(t *testing.T, f *folder) {
				f.usualRoom()
				f.writes(0, people)
				f.due(f.now(), 0)
				out := 0
				f.answersInTurn(func(line string) error {
					if strings.HasSuffix(line, " News") {
						if out++; out == stops {
							f.suspends(0)
						}
					}
					return nil
				})
				r := f.starts(setup{clock: time.Now, atOnce: 1})
				r.Start()
				support.Passes(2 * day)
				if got := f.toPeople(); len(got) != stops {
					t.Errorf("design E7 suspended at the %dth, %d went out", stops, len(got))
				}
				f.restores(0)
				support.Passes(day)
				f.eachOnce("design E7 restored", newsOf(0, people))
				r.stops()
			})
		})
	}
}

// usualRoom has organization 0 have emails for all that a test sends.
func (f *folder) usualRoom() { f.hasEmails(0, support.Plenty) }

// toPeople is what was told but to the owners.
func (f *folder) toPeople() []string {
	return slices.DeleteFunc(f.asTold(), func(line string) bool { return strings.HasPrefix(line, "owner ") })
}

func (f *folder) eachOnce(what string, want []string) {
	f.t.Helper()
	got, want := f.toPeople(), slices.Clone(want)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		f.t.Errorf("%s %d went out, %d of them different ones, want %d each once", what, len(got), len(slices.Compact(slices.Clone(got))), len(want))
	}
}

// TestSeveralAtOnceStopAsItIsSuspended: with many places for emails those that are under way are few, and all that
// is not under way waits.
func TestSeveralAtOnceStopAsItIsSuspended(t *testing.T) { // LCH-R14, design E7
	t.Parallel()
	const people, places = 24, 4
	byTheClock(t, 2, func(t *testing.T, f *folder) {
		f.usualRoom()
		f.hasEmails(1, support.Plenty)
		f.writes(0, people)
		f.writes(1, people)
		f.due(f.now(), 0, 1)
		out := 0
		f.answersInTurn(func(line string) error {
			if strings.HasSuffix(line, "@0.example.org News") {
				if out++; out == 10 {
					f.suspends(0)
				}
			}
			return nil
		})
		r := f.starts(setup{clock: time.Now, atOnce: places})
		r.Start()
		support.Passes(day)
		theirs := 0
		for _, line := range f.toPeople() {
			if strings.Contains(line, "@0.example.org") {
				theirs++
			}
		}
		if theirs < 10 || theirs > 10+places {
			t.Errorf("design E7 suspended at the 10th, %d went out, want at most the %d that were under way too", theirs, places)
		}
		if got := len(f.toPeople()) - theirs; got != people {
			t.Errorf("LCH-R14 of another one %d went out, want all %d", got, people)
		}
		f.restores(0)
		support.Passes(day)
		f.eachOnce("design E7 restored", append(newsOf(0, people), newsOf(1, people)...))
		r.stops()
	})
}

// TestKilledWhileWhatWasUnderWayStops: a list of five and the steps of a message are on their way as it is
// suspended, and the program is killed at any step around that. The next one sends nothing until it is restored.
func TestKilledWhileWhatWasUnderWayStops(t *testing.T) { // LCH-R14, design E7
	t.Parallel()
	const people = 5
	f := newFolder(t, 1)
	f.usualRoom()
	f.writes(0, people)
	f.due(f.now(), 0)
	f.comes(0, 9, f.now(), "m1")
	killedAtEach(t, f, func(r *running) {
		out := 0
		r.answersInTurn(func(line string) error {
			if strings.HasSuffix(line, " News") {
				if out++; out == 2 {
					r.suspends(0)
				}
			}
			return nil
		})
		r.LookAtChanges(context.Background())
		r.SendMail(context.Background())
		r.settled()
	}, func(t *testing.T, f *left) {
		is := service.Suspension{}
		f.by(func(m *service.Main) (err error) { is, err = m.Suspended(f.ids[0]); return err })
		had := len(f.toPeople())
		f.later(f.now().Add(2 * time.Hour)) // when a claim of the killed one is over
		r := f.starts(setup{})
		if is.At.IsZero() { // killed before the deed: then it is done now
			f.suspends(0)
		}
		r.dues()
		r.dues()
		if got := len(f.toPeople()); got != had {
			t.Errorf("design E7 suspended, the next program sends %d more: %q", got-had, f.toPeople()[had:])
		}
		f.restores(0)
		r.dues()
		r.dues()
		f.later(f.now().Add(2 * time.Hour))
		r.dues()
		times, sent := map[string]int{}, 0
		for _, line := range f.toPeople() {
			if strings.HasSuffix(line, " News") {
				sent++
				if times[line]++; times[line] > 1 {
					t.Errorf("design E7 somebody has the email twice: %s", line)
				}
			}
		}
		// Whether the one that was with the mail server as the program was killed went out nobody knows, and it is
		// not sent twice (PAY-AC19).
		if sent < people-1 {
			t.Errorf("design E7 restored, %d of the list went out in all, want %d, or one less", sent, people)
		}
	})
}

// TestTheStepsOfAMessageWait: the email of a message failed, and is due again; its chat is told. Suspended, nothing
// is tried. Restored before the last try would have been, it goes once; days after that it is given up.
func TestTheStepsOfAMessageWait(t *testing.T) { // LCH-R14, design E7
	t.Parallel()
	for name, tc := range map[string]struct {
		stands time.Duration
		goes   bool
	}{
		"restored within the hour": {40 * time.Minute, true},
		"restored after five days": {5 * day, false}, // the last try is about seven hours after the first
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			byTheClock(t, 1, func(t *testing.T, f *folder) {
				f.usualRoom()
				r := f.starts(setup{clock: time.Now})
				r.Start()
				support.Passes(5 * time.Minute)
				var mu sync.Mutex
				away, tried := true, 0
				f.answers(func(line string) error {
					mu.Lock()
					defer mu.Unlock()
					if strings.HasPrefix(line, "owner ") {
						return nil
					}
					tried++
					if away && strings.HasPrefix(line, "email ") {
						return errors.New("the mail server is away")
					}
					return nil
				})
				r.arrives(0, "zz-word")
				support.Passes(30 * time.Second)
				f.suspends(0)
				mu.Lock()
				before := tried
				away = false
				mu.Unlock()
				if before != 2 {
					t.Fatalf("before the deed %d tries were made, want one of each way, or this tests nothing", before)
				}
				support.Passes(tc.stands)
				mu.Lock()
				got := tried
				mu.Unlock()
				if got != before {
					t.Errorf("design E7 while it is suspended %d more were tried", got-before)
				}
				f.restores(0)
				support.Passes(12 * time.Hour)
				emails := slices.DeleteFunc(f.toPeople(), func(line string) bool { return !strings.HasPrefix(line, "email ") })
				if want := map[bool]int{true: 1, false: 0}[tc.goes]; len(emails) != want {
					t.Errorf("design E7 %s, %d emails of the message went out, want %d", name, len(emails), want)
				}
				if got := len(f.toPeople()) - len(emails); got != 1 {
					t.Errorf("design E7 %s, the chat was told %d times, want once", name, got)
				}
				if got := f.ran(0); strings.Contains(got, " waits") {
					t.Errorf("design E7 %s, half a day later its steps stand as %q, want none that waits", name, got)
				}
				r.stops()
			})
		})
	}
}

// TestOnlyAStepThatWaitedAsItWasSuspendedIsGivenUp: what counts is since when the step waits, and not when its message
// came. One that somebody has done after the opening has all its tries. The last try is about seven hours after the first.
func TestOnlyAStepThatWaitedAsItWasSuspendedIsGivenUp(t *testing.T) { // LCH-R14, design E7
	t.Parallel()
	notSpam := func(r *running) {
		r.meetsWith(0, "/picked", url.Values{"do": {"restore"}, "ids": {"h1"}}, r.asServed)
	}
	for name, tc := range map[string]struct {
		came          time.Duration // before the suspension
		before, after func(r *running)
		goes          bool
	}{
		"Not spam after the opening":                                         {time.Hour, nil, notSpam, true},
		"Not spam just before the suspension, of a message that is days old": {5 * day, notSpam, nil, false},
		"Try again after the opening": {time.Hour, notSpam, func(r *running) {
			run := r.list(0, "SELECT id FROM runs WHERE kind = 'email'")
			r.meetsWith(0, "/admin/forms/f0/submissions/h1/runs/"+run+"/again", nil, r.asServed)
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			byTheClock(t, 1, func(t *testing.T, f *folder) {
				f.usualRoom()
				f.holds(0, f.now().Add(-tc.came), store.Allow(f.now(), 9, 9, theirDays), "h1")
				r := f.starts(setup{clock: time.Now})
				r.Start()
				support.Passes(5 * time.Minute)
				var fails atomic.Int64 // so many emails of the message from now on
				fails.Store(1)
				f.answers(func(line string) error {
					if strings.HasPrefix(line, "email ") && fails.Add(-1) >= 0 {
						return errors.New("the mail server is away")
					}
					return nil
				})
				if tc.before != nil {
					tc.before(r)
				}
				support.Passes(30 * time.Second)
				f.suspends(0)
				support.Passes(2 * day)
				f.restores(0)
				support.Passes(time.Hour)
				if tc.after != nil {
					fails.Store(2) // the first two tries of it, whatever was before
					tc.after(r)
				}
				support.Passes(12 * time.Hour)
				emails := slices.DeleteFunc(f.toPeople(), func(line string) bool { return !strings.HasPrefix(line, "email ") })
				if want := map[bool]int{true: 1, false: 0}[tc.goes]; len(emails) != want {
					t.Errorf("design E7 %d emails of the message went out, want %d; its steps stand as %q", len(emails), want, f.ran(0))
				}
				r.stops()
			})
		})
	}
}

// TestNoStrangerHasAnEmailOfLongAgo: a message came just before the suspension, and none of its steps was tried. What goes to
// an address that its sender typed is not done once the message is older than all tries of a step last together, which is
// 7 hours and 11 minutes (design E5 of phase 4): an organization that was suspended for a flood would write to strangers
// weeks later. Its people press "Try again" for whoever is none. Their own places are told all the same, however late.
func TestNoStrangerHasAnEmailOfLongAgo(t *testing.T) { // LCH-R14, design E7
	t.Parallel()
	const gift, listed = "Your guide", "Welcome"
	for name, tc := range map[string]struct {
		stands time.Duration
		off    bool // nobody suspended it: the service was off for that long
		held   bool // the filter held it, and it is "Not spam" once it is open again
		waits  bool // it waited for room in the plan, which there is once it is open again
		late   bool
	}{
		"open again within the tries":              {stands: 7 * time.Hour},
		"open again once they are over":            {stands: 8 * time.Hour, late: true},
		"open again after weeks":                   {stands: 20 * day, late: true},
		"held, and \"Not spam\" after the opening": {stands: 5 * day, held: true},
		"the service was off, and not suspended":   {stands: 5 * day, off: true},
		"let in after weeks, and suspended since":  {stands: 20 * day, waits: true, late: true},
		"let in within the tries, and suspended":   {stands: 7 * time.Hour, waits: true},
		"let in after weeks, and never suspended":  {stands: 20 * day, waits: true, off: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 1)
			f.usualRoom()
			f.fills(0, func(s *store.Store) error {
				_, no := s.AddStep(store.Step{FormID: "f0", Kind: store.StepWaitlist, On: true, Target: "w0"})
				return errors.Join(no, s.SaveFreebie(store.Freebie{FormID: "f0", Link: "https://boxworks.example/guide", Name: "The guide", Subject: gift, Text: "Here it is."}, nil))
			})
			f.fills(0, func(s *store.Store) (err error) {
				room := 9
				if tc.waits {
					room = 0
				}
				a := store.Allow(f.now(), room, 9, theirDays)
				if tc.held {
					_, err = s.TakeHeldSubmission(message(0, "m1", f.now()), 9, 5, nil, a)
				} else {
					_, err = s.TakeSubmission(message(0, "m1", f.now()), a)
				}
				return err
			})
			if tc.waits {
				f.is("before there is room its steps are", f.list(0, "SELECT count(*) FROM runs"), "0")
			}
			f.by(func(m *service.Main) error { return m.StepsDue(f.ids[0], f.now()) })
			if !tc.off {
				f.suspends(0)
			}
			f.later(f.now().Add(tc.stands))
			if !tc.off {
				f.restores(0)
			}
			if tc.waits {
				nine, plenty := 9, support.Plenty
				f.excepts(0, plan.Change{Messages: &nine, Emails: &plenty})
			}
			r := f.starts(setup{})
			if tc.held {
				r.meetsWith(0, "/picked", url.Values{"do": {"restore"}, "ids": {"m1"}}, r.asServed)
			}
			r.dues()
			r.dues()

			went := func(words string) (n int) {
				for _, line := range f.toPeople() {
					if strings.Contains(line, words) {
						n++
					}
				}
				return n
			}
			toThem := map[bool]int{true: 0, false: 1}[tc.late]
			for what, want := range map[string]int{gift: toThem, listed: toThem, "chat ": 1} {
				if got := went(what); got != want {
					t.Errorf("design E7 %d of %q went out, want %d: %q", got, what, want, f.toPeople())
				}
			}
			if all := len(f.toPeople()); all != 2+2*toThem {
				t.Errorf("design E7 in all these went out: %q, want the two of its own places and %d to the visitor", f.toPeople(), 2*toThem)
			}
			states := "SELECT kind || ' ' || state || ' ' || why FROM runs WHERE kind IN ('freebie', 'waitlist') ORDER BY kind"
			if !tc.late {
				f.is("design E7 what goes to the visitor is", f.list(0, "SELECT DISTINCT state || CASE state WHEN 'done' THEN '' ELSE kind || why || said END FROM runs"), "done")
				r.stops()
				return
			}
			f.is("design E7 what goes to the visitor is", f.list(0, states), "freebie failed waited, waitlist failed waited")
			f.is("design E7 and of the others", f.list(0, "SELECT DISTINCT state FROM runs WHERE kind NOT IN ('freebie', 'waitlist')"), "done")
			r.meetsWith(0, "/admin/forms/f0/freebie/recipients/m1/again", nil, r.asServed)
			r.meetsWith(0, "/admin/forms/f0/submissions/m1/runs/"+f.list(0, "SELECT id FROM runs WHERE kind = 'waitlist'")+"/again", nil, r.asServed)
			r.dues()
			if went(gift) != 1 || went(listed) != 1 {
				t.Errorf("design E7 after \"Try again\" these went out: %q, want one of each to the visitor", f.toPeople())
			}
			f.is("design E7 and then every step is", f.list(0, "SELECT DISTINCT state FROM runs"), "done")
			r.stops()
		})
	}
}

// TestASignUpOfLongAgoIsNotWrittenTo: the same of who signed up on a website, which makes no step. They stay on the list.
func TestASignUpOfLongAgoIsNotWrittenTo(t *testing.T) { // LCH-R14, design E7
	t.Parallel()
	for stands, want := range map[time.Duration]int{7 * time.Hour: 1, 8 * time.Hour: 0, 20 * day: 0} {
		t.Run(fmt.Sprint("open again after ", stands), func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 1)
			f.usualRoom()
			f.fills(0, func(s *store.Store) error {
				_, err := s.TakeEntry(signUp(0, "s1", f.now()), store.Allow(f.now(), 9, 9, theirDays))
				return errors.Join(err, s.OweConfirmation("s1"))
			})
			f.by(func(m *service.Main) error { return m.StepsDue(f.ids[0], f.now()) })
			f.suspends(0)
			f.later(f.now().Add(stands))
			f.restores(0)
			r := f.starts(setup{})
			r.dues()
			r.nights(1)
			if got := f.toPeople(); len(got) != want {
				t.Errorf("design E7 these went out: %q, want %d", got, want)
			}
			f.is("design E7 they are on the list, and owed", f.list(0, "SELECT count(*) || ' ' || sum(confirm_owed) FROM waitlist_entries WHERE left_at = ''"), "1 0")
			r.stops()
		})
	}
}

// TestNoKindOfStepIsDone while it is suspended: a kind that is added is in this by itself.
func TestNoKindOfStepIsDone(t *testing.T) { // LCH-R14, design E7
	t.Parallel()
	kinds := slices.Sorted(maps.Values(astcheck.Constants(t, "../store", "StepKind")))
	kinds = slices.DeleteFunc(kinds, func(one string) bool { return one == string(store.StepPage) }) // where a visitor lands, which has no run
	if len(kinds) < 6 {
		t.Fatalf("there are only the kinds %q, so this tests little", kinds)
	}
	f := newFolder(t, 2)
	for n := range 2 {
		f.comes(n, 9, f.now(), "m1")
		for i, kind := range kinds {
			f.sql(n, fmt.Sprintf("INSERT INTO runs (id, submission_id, step_id, kind, place) VALUES ('zz-%s', 'm1', 'zz-step-%d', '%s', %d)", kind, i, kind, 90+i))
		}
		f.by(func(m *service.Main) error { return m.StepsDue(f.ids[n], f.now()) })
	}
	untried := func(n int) string {
		return f.list(n, "SELECT kind FROM runs WHERE id LIKE 'zz-%' AND state = 'waits' AND tries = 0 AND claimed_until = '' ORDER BY kind")
	}
	r := f.starts(setup{})
	f.suspends(0)
	r.turn()
	r.nights(1)
	f.is("design E7 suspended, these steps were not tried:", untried(0), strings.Join(kinds, ", "))
	if left := untried(1); strings.Count(left, ",") > 1 {
		t.Errorf("of one that is open these were not tried either, so this tests little: %s", left)
	}
	r.stops()
}

// TestAStepUnderWayIsTheLast: the first step of a message is with the server outside as it is suspended, so that is
// done, and the other one waits. Restored, each is done once.
func TestAStepUnderWayIsTheLast(t *testing.T) { // LCH-R14, design E7
	t.Parallel()
	byTheClock(t, 1, func(t *testing.T, f *folder) {
		f.usualRoom()
		r := f.starts(setup{clock: time.Now, atOnce: 1})
		r.Start()
		support.Passes(5 * time.Minute)
		var once sync.Once
		f.answersInTurn(func(line string) error {
			if !strings.HasPrefix(line, "owner ") {
				once.Do(func() { f.suspends(0) })
			}
			return nil
		})
		r.arrives(0, "zz-word")
		r.arrives(0, "zz-more")
		support.Passes(20 * time.Minute)
		if got := len(f.toPeople()); got < 1 || got > 2 {
			t.Errorf("design E7 %d steps were done, want the one that was under way, and at most one beside it: %q", got, f.toPeople())
		}
		f.restores(0)
		support.Passes(time.Hour)
		got := f.toPeople()
		slices.Sort(got)
		if len(got) != 4 || len(slices.Compact(got)) != 4 {
			t.Errorf("design E7 restored, these were told: %q, want an email and a chat of each, once", got)
		}
		r.stops()
	})
}

// TestAConfirmationWaits: somebody signed up a moment before, and the email to them is still to go out.
func TestAConfirmationWaits(t *testing.T) { // LCH-R14, design E7
	t.Parallel()
	byTheClock(t, 1, func(t *testing.T, f *folder) {
		f.usualRoom()
		away := true
		f.answersInTurn(func(line string) error {
			if away && strings.HasSuffix(line, " Welcome") {
				return errors.New("the mail server is away")
			}
			return nil
		})
		r := f.starts(setup{clock: time.Now})
		r.Start()
		r.meets(0, "/w/w0", url.Values{"email": {"zz-new@example.org"}})
		support.Passes(10 * time.Second)
		f.suspends(0)
		f.outside.mu.Lock()
		away = false
		f.outside.mu.Unlock()
		support.Passes(2 * time.Hour)
		f.is("design E7 suspended, there went out", f.went(), "0 emails of messages, 0 to a chat, 0 confirmations, 0 of the waitlist")
		f.restores(0)
		support.Passes(day)
		f.is("design E7 restored, there went out", f.went(), "0 emails of messages, 0 to a chat, 1 confirmations, 0 of the waitlist")
		r.stops()
	})
}

// TestTheNightsOfASuspendedOrganization: what is too old is deleted as in any other, and nobody is told of anything
// that waits, such as a message that is let in.
func TestTheNightsOfASuspendedOrganization(t *testing.T) { // LCH-R14, design E7
	t.Parallel()
	f := newFolder(t, 2)
	for n := range 2 {
		f.holds(n, night, store.Allow(night, 9, 9, theirDays), "h1")
		f.comes(n, 0, night, "m1") // no room for it
	}
	r := f.starts(setup{})
	f.suspends(0)
	r.turn()
	r.nights(theirDays + 2)
	if got := f.where(0); strings.Contains(got, "h1") {
		t.Errorf("design E7 a held message is there after %d days: %s", theirDays+2, got)
	}
	if got := f.where(1); strings.Contains(got, "h1") {
		t.Fatalf("one that is open has %s, so this tests nothing", got)
	}
	for _, line := range f.toPeople() {
		if strings.Contains(line, "hook.example/0") || strings.Contains(line, " 0@people.example") || strings.HasPrefix(line, "email 0@") {
			t.Errorf("LCH-R14 while it is suspended somebody is told: %s", line)
		}
	}
	if len(f.toPeople()) == 0 {
		t.Error("nobody of the other one is told either, so this tests nothing")
	}
	f.restores(0)
	r.dues()
	r.nights(1)
	if got := f.where(0); !strings.Contains(got, "m1 in") {
		t.Errorf("design E7 restored, what waited is not let in: %s", got)
	}
}

// ---- the email of each deed ----

// TestTheOwnersAreToldOfEachDeedOnce, each by an email of their own, with the reason. Nobody else of it is, and
// nobody of another organization.
func TestTheOwnersAreToldOfEachDeedOnce(t *testing.T) { // LCH-R11, email.service, design E9
	t.Parallel()
	f := newFolder(t, 2)
	f.tells = true
	for name, role := range map[string]service.Role{"zz-ben": service.Owner, "zz-cleo": service.Admin, "zz-dan": service.Member} {
		f.joins(0, name, role)
	}
	r := f.starts(setup{})
	f.suspends(0)
	r.turn()
	r.turn()
	deeds := func(want ...string) {
		t.Helper()
		got := f.ofDeeds()
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("LCH-R11 these were told: %q, want %q", got, want)
		}
	}
	deeds("zz-ada: suspended", "zz-ben: suspended")
	letters := f.lettersTo("zz-ben@people.example")
	if len(letters) == 0 {
		t.Fatal("LCH-R11 Ben has no email")
	}
	for _, words := range []string{"zz-name 0 is suspended", "Its forms don't accept messages for now. Nothing is deleted.", itsReason,
		"You think this is a mistake? Answer this email. You can still sign in and export everything."} {
		if !strings.Contains(letters[0], words) {
			t.Errorf("email.service it doesn't say %q: %s", words, letters[0])
		}
	}
	// The same deed once more is none, and has no email.
	f.by(func(m *service.Main) error {
		_, err := m.Suspend(f.ids[0], "Another reason.", service.By{})
		return err
	})
	r.turn()
	r.nights(1)
	deeds("zz-ada: suspended", "zz-ben: suspended")

	f.restores(0)
	r.turn()
	r.turn()
	r.nights(1)
	deeds("zz-ada: suspended", "zz-ben: suspended", "zz-ada: open again", "zz-ben: open again")
	letters = f.lettersTo("zz-ben@people.example")
	for _, words := range []string{"zz-name 0 is open again", "Its forms accept messages again. Everything is as it was before.", "Open zz-name 0", "/o/" + f.ids[0] + "/admin"} {
		if last := letters[len(letters)-1]; !strings.Contains(last, words) {
			t.Errorf("email.service it doesn't say %q: %s", words, last)
		}
	}
	f.suspends(0) // anew
	r.turn()
	deeds("zz-ada: suspended", "zz-ben: suspended", "zz-ada: open again", "zz-ben: open again", "zz-ada: suspended", "zz-ben: suspended")
	r.stops()
}

// TestWhoIsToldOfADeedIsSettledAtTheDeed: nobody who becomes an owner later is told what happened before.
func TestWhoIsToldOfADeedIsSettledAtTheDeed(t *testing.T) { // LCH-R11, design E9
	t.Parallel()
	f := newFolder(t, 1)
	f.tells = true
	r := f.starts(setup{})
	f.suspends(0)
	f.joins(0, "zz-eve", service.Owner) // before the service has come to the deed
	r.turn()
	f.joins(0, "zz-fay", service.Owner) // and after
	r.turn()
	r.nights(2)
	f.is("LCH-R11 of the suspension these are told", strings.Join(f.ofDeeds(), ", "), "zz-ada: suspended")
	f.restores(0)
	f.joins(0, "zz-gus", service.Owner)
	r.turn()
	r.nights(2)
	got := f.ofDeeds()
	slices.Sort(got)
	f.is("LCH-R11 with the opening these are told", strings.Join(got, ", "), "zz-ada: open again, zz-ada: suspended, zz-eve: open again, zz-fay: open again")
	r.stops()
}

// TestWhoIsNoOwnerAnyMoreIsNotTold of a deed whose email waited for the mail server, and whoever still is, is.
func TestWhoIsNoOwnerAnyMoreIsNotTold(t *testing.T) { // LCH-R11, design E9
	t.Parallel()
	f := newFolder(t, 1)
	f.tells = true
	f.joins(0, "zz-ben", service.Owner)
	f.answers(func(string) error { return errors.New("451 later") })
	r := f.starts(setup{})
	f.suspends(0)
	r.turn()
	f.becomes(0, "zz-ben", service.Admin)
	f.answers(nil)
	for range 6 {
		f.later(f.now().Add(30 * time.Minute))
		r.turn()
	}
	f.is("design E9 with Ben an admin these are told", strings.Join(f.ofDeeds(), ", "), "zz-ada: suspended")
	r.stops()
}

// TestADeedIsToldOnceWhereverItStandsInTheLog: an email that went has its name by its deed, and not by how many lines
// are before it.
func TestADeedIsToldOnceWhereverItStandsInTheLog(t *testing.T) { // LCH-R11, design E9
	t.Parallel()
	f := newFolder(t, 1)
	f.tells = true
	r := f.starts(setup{})
	f.suspends(0)
	r.turn()
	f.restores(0)
	r.turn()
	const once = "zz-ada: suspended, zz-ada: open again"
	f.is("LCH-R11 these are told", strings.Join(f.ofDeeds(), ", "), once)
	f.sql(-1, "INSERT INTO service_log (rowid, at, did, about, ended) VALUES (-1, '2026-12-01 00:00:00', 'suspend', 'zz-gone', 'done')")
	r.turn()
	r.nights(1)
	f.is("LCH-R11 with one more line before them these are told", strings.Join(f.ofDeeds(), ", "), once)
	r.stops()
}

// TestTheEmailOfADeedWaitsForTheMailServer, or for the program, and then goes once.
func TestTheEmailOfADeedWaitsForTheMailServer(t *testing.T) { // LCH-R11, design E9
	t.Parallel()
	f := newFolder(t, 1)
	f.tells = true
	r := f.starts(setup{})
	f.answers(func(string) error { return errors.New("the mail server is away") })
	f.suspends(0)
	r.turn()
	r.stops()
	if got := f.ofDeeds(); len(got) != 0 {
		t.Fatalf("with no mail server these were told: %q", got)
	}
	f.answers(nil)
	r = f.starts(setup{})
	for range 6 {
		f.later(f.now().Add(30 * time.Minute))
		r.turn()
	}
	f.is("LCH-R11 with the mail server back", strings.Join(f.ofDeeds(), ", "), "zz-ada: suspended")
	// Both before the next minute: each is a deed, and they are told in their order.
	r.stops()
	f.restores(0)
	f.suspends(0)
	r = f.starts(setup{})
	r.turn()
	r.turn()
	f.is("LCH-R11 of two deeds within a minute", strings.Join(f.ofDeeds(), ", "), "zz-ada: suspended, zz-ada: open again, zz-ada: suspended")
	r.stops()
}

// TestNobodyReadsThatItIsOpenBeforeThatItWasSuspended: the mail server takes the second email of a round, and not the first.
func TestNobodyReadsThatItIsOpenBeforeThatItWasSuspended(t *testing.T) { // LCH-R11, design E9
	t.Parallel()
	f := newFolder(t, 1)
	f.tells = true
	f.suspends(0)
	f.restores(0)
	var asked atomic.Int32
	f.answers(func(string) error {
		if asked.Add(1) == 1 {
			return errors.New("451 later")
		}
		return nil
	})
	r := f.starts(setup{})
	for range 6 {
		r.turn()
		f.later(f.now().Add(30 * time.Minute))
	}
	f.is("design E9 with the first one refused once these are told", strings.Join(f.ofDeeds(), ", "), "zz-ada: suspended, zz-ada: open again")
	r.stops()
}

// TestAStartBesideAProgramThatStillSendsSendsNoSecondOne: a new version starts while the mail server has the old one wait.
func TestAStartBesideAProgramThatStillSendsSendsNoSecondOne(t *testing.T) { // LCH-R11, design E9
	t.Parallel()
	f := newFolder(t, 1)
	f.tells = true
	f.suspends(0)
	hangs, has := make(chan struct{}), make(chan struct{})
	let := sync.OnceFunc(func() { close(hangs) })
	t.Cleanup(let)
	var asked atomic.Int32
	f.answers(func(string) error {
		if asked.Add(1) == 1 {
			close(has)
			<-hangs
		}
		return nil
	})
	old := f.starts(setup{})
	old.LookAtChanges(context.Background())
	select {
	case <-has:
	case <-time.After(20 * time.Second):
		t.Fatal("the first program wrote to nobody in 20 seconds")
	}
	next := f.starts(setup{})
	next.turn()
	let()
	old.settled()
	next.turn()
	f.is("design E9 of two programs", strings.Join(f.ofDeeds(), ", "), "zz-ada: suspended")
	old.stops()
	next.stops()
}

// TestTwoAtTheSameMomentSendOneEmail: two programs do the deed, and the service looks at it twice at once.
func TestTwoAtTheSameMomentSendOneEmail(t *testing.T) { // LCH-R11, design E9
	t.Parallel()
	f := newFolder(t, 1)
	f.tells = true
	r := f.starts(setup{})
	twice := func(do func()) {
		var all sync.WaitGroup
		for range 2 {
			all.Go(do)
		}
		all.Wait()
	}
	one, other := f.main(), f.main()
	mains := make(chan *service.Main, 2)
	mains <- one
	mains <- other
	errs := make(chan error, 2)
	twice(func() { _, err := (<-mains).Suspend(f.ids[0], itsReason, service.By{}); errs <- err })
	f.must(errors.Join(<-errs, <-errs))
	twice(func() { r.LookAtChanges(context.Background()); r.SendMail(context.Background()) })
	r.settled()
	r.turn()
	f.is("design E9 of two at the same moment", strings.Join(f.ofDeeds(), ", "), "zz-ada: suspended")
	r.stops()
}

// TestKilledAtEachStepOfTellingOfADeed: the next program tells it, once but where the one before was killed right
// after it was handed over.
func TestKilledAtEachStepOfTellingOfADeed(t *testing.T) { // LCH-R11, LCH-R13, design E9
	t.Parallel()
	f := newFolder(t, 1)
	f.tells = true
	f.suspends(0)
	killedAtEach(t, f, func(r *running) { r.LookAtChanges(context.Background()); r.SendMail(context.Background()); r.settled() }, func(t *testing.T, f *left) {
		had := 0
		for _, line := range f.asTold() {
			if strings.HasPrefix(line, "owner ") {
				had++
			}
		}
		f.tells = true
		r := f.starts(setup{})
		for range 6 {
			f.later(f.now().Add(30 * time.Minute))
			r.turn()
		}
		all := 0
		for _, line := range f.asTold() {
			if strings.HasPrefix(line, "owner ") {
				all++
			}
		}
		if unsure := had == 1 && f.at-f.sent <= lost; all != 1 && !(unsure && all == 2) {
			t.Errorf("design E9 %d emails of the deed went out, want one", all)
		}
		r.stops()
	})
}
