package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What waits is let in when an organization gets more, and what it missed is sent (T13 of
// phase 2). The driver is in background_test.go.

// waiting is a folder of two in which these wait in the first, one an hour after the other,
// and one message in the second. Nothing that was changed until now is news.
func waiting(t testing.TB, ids ...string) *folder {
	t.Helper()
	f := newFolder(t, 2)
	for n := range 2 {
		f.allows(n, 0)
	}
	r := f.starts(setup{})
	r.looks()
	r.stops()
	for i, id := range ids {
		f.comes(0, 0, night.Add(time.Duration(i-len(ids))*time.Hour), id)
	}
	f.comes(1, 0, night.Add(-time.Hour), "m1")
	return f
}

// TestMoreRoomLetsTheOldestInWithoutAPage: by whatever gives more, messages and sign-ups
// together, as many as the number that holds now. Nobody else is opened for it.
func TestMoreRoomLetsTheOldestInWithoutAPage(t *testing.T) { // ORG-AC20, ORG-R13, ORG-D4, E9
	t.Parallel()
	bigger := func(f *folder, m *service.Main, id string, messages int) error {
		name := "Bigger"
		_, err := m.SetPlan(id, service.PlanChange{Name: &name, Change: hosted.AllOn(20, 20, messages, 20)})
		return err
	}
	for name, gives := range map[string]func(f *folder, m *service.Main) error{
		"an exception": func(f *folder, m *service.Main) error {
			return m.SetException(service.Exception{Organization: f.ids[0], Why: "zz", Exception: plan.Exception{Change: plan.Change{Messages: number(3)}, LastDay: night.AddDate(1, 0, 0)}})
		},
		"another plan": func(f *folder, m *service.Main) error {
			return errors.Join(m.EndException(f.ids[0]), bigger(f, m, "bigger", 3), m.PutOnPlan(f.ids[0], "bigger"))
		},
		"more of its own plan": func(f *folder, m *service.Main) error {
			if err := errors.Join(m.EndException(f.ids[0]), bigger(f, m, "bigger", 0), m.PutOnPlan(f.ids[0], "bigger")); err != nil {
				return err
			}
			all, err := m.ToLookAt()
			for _, one := range all { // what was noted so far
				err = errors.Join(err, m.LookedAt(one))
			}
			return errors.Join(err, bigger(f, m, "bigger", 3))
		},
		"the end of an exception": func(f *folder, m *service.Main) error {
			return errors.Join(bigger(f, m, "bigger", 3), m.PutOnPlan(f.ids[0], "bigger"), m.EndException(f.ids[0]))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := waiting(t, "m1", "s1", "m2", "s2", "m3")
			r := f.starts(setup{})
			f.by(func(m *service.Main) error { return gives(f, m) })
			r.looks()
			f.is("ORG-AC20 there is", f.where(0), "m1 in, m2 in, m3 waits, s1 in, s2 waits")
			f.hasTold("ORG-AC20 of what was let in", append(both(0, "m1", "m2"), welcomed("s1")...)...)
			own, main := f.counted(0)
			f.is("ORG-AC27 it counted", own, "2027-03: 3 and 0")
			f.is("ORG-AC27 the service has", main, own)
			f.is("E9 these were opened", r.opened(), "0x1")

			r.looks()
			r.round()
			f.hasTold("ORG-AC20 when it is looked at again", append(both(0, "m1", "m2"), welcomed("s1")...)...)
			f.is("ORG-AC20 the other one has", f.where(1), "m1 waits")
		})
	}
}

// TestAsMuchAsThereIsRoomFor: more, but not for all; then more again.
func TestAsMuchAsThereIsRoomFor(t *testing.T) { // ORG-AC20, E9
	t.Parallel()
	f := waiting(t, "m1", "s1", "m2", "m3")
	r := f.starts(setup{})
	for _, step := range []struct {
		messages int
		want     string
	}{
		{1, "m1 in, m2 waits, m3 waits, s1 waits"},
		{3, "m1 in, m2 in, m3 waits, s1 in"},
		{2, "m1 in, m2 in, m3 waits, s1 in"}, // less takes nothing back
		{3, "m1 in, m2 in, m3 waits, s1 in"},
		{30, "m1 in, m2 in, m3 in, s1 in"},
	} {
		f.allows(0, step.messages)
		r.looks()
		f.is(fmt.Sprintf("ORG-AC20 with %d messages a month there is", step.messages), f.where(0), step.want)
	}
	f.hasTold("ORG-AC20 of all", append(both(0, "m1", "m2", "m3"), welcomed("s1")...)...)
}

// TestWhatIsLetInAtOnceIsOneRelease, however many pieces it takes and however long: the clock goes
// on between them. It is news as one, and the next release is another. By a change, and by night.
func TestWhatIsLetInAtOnceIsOneRelease(t *testing.T) { // ORG-AC20, ORG-R13
	t.Parallel()
	for how, does := range map[string]func(r *running){"a change": (*running).looks, "the round": (*running).round} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			f := waiting(t, "m1", "s1")
			// Nobody is told of the many: to tell of each by itself is most of the work.
			f.sql(0, "DELETE FROM steps")
			f.many(0, 4*store.Piece, "m1")
			f.many(0, 2*store.Piece, "s1")
			var asked atomic.Int64
			r := f.starts(setup{noMail: true, clock: func() time.Time { return f.now().Add(time.Duration(asked.Add(1)) * 37 * time.Millisecond) }})
			releases := func(when string, want ...int) {
				t.Helper()
				for _, table := range []string{"forms", "waitlists"} {
					got := f.list(0, "SELECT json_extract(one.value, '$.in') FROM "+table+", json_each(came_in, '$.releases') AS one")
					total := map[string]int{"forms": 4*store.Piece + 1, "waitlists": 2*store.Piece + 1}[table]
					var all []string
					for _, n := range want {
						all = append(all, fmt.Sprint(total+n))
					}
					f.is("ORG-AC20 "+when+", how many had come in after each release, of "+table, got, strings.Join(all, ", "))
				}
			}
			f.allows(0, 10*store.Piece)
			does(r)
			releases("after one release", 0)

			f.allows(0, 6*store.Piece+2) // what is there now, so that two more wait
			f.comes(0, 6*store.Piece+2, f.now().Add(time.Hour), "m2", "s2")
			f.later(night.Add(2 * time.Hour))
			f.allows(0, 10*store.Piece)
			does(r)
			releases("after the next one", 0, 1)
		})
	}
}

// TestWithinAMinuteOfTheChange: a command beside the service gives more, and nobody opens a
// page. The clock is synctest's.
func TestWithinAMinuteOfTheChange(t *testing.T) { // ORG-AC20, ORG-R10, E9
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFolder(t, 2)
		time.Sleep(time.Until(night.Add(6 * time.Hour)))
		now := time.Now().UTC()
		f.later(now)
		for n := range 2 {
			f.allows(n, 0)
		}
		f.by(func(m *service.Main) error { return m.RoundDone(now) })
		r := f.starts(setup{clock: time.Now})
		r.Start()
		time.Sleep(5 * time.Minute)
		f.comes(0, 0, now, "m1", "s1")
		f.allows(0, 5)
		support.Passes(time.Minute)
		f.is("ORG-AC20 a minute later there is", f.where(0), "m1 in, s1 in")
		f.hasTold("ORG-AC20 a minute later", append(both(0, "m1"), welcomed("s1")...)...)
		r.stops()
	})
}

// TestAChangeThatCouldNotBeLookedAtStaysNoted: the organization can't be opened, or what it
// may do can't be read. It is let in as soon as that is over.
func TestAChangeThatCouldNotBeLookedAtStaysNoted(t *testing.T) { // ORG-AC20, E3, E15
	t.Parallel()
	for name, tc := range map[string]struct {
		n            int
		breaks, ends string
	}{
		"its database": {0, "ALTER TABLE tally RENAME TO zz_tally; CREATE VIEW tally AS SELECT * FROM zz_none", "DROP VIEW tally; ALTER TABLE zz_tally RENAME TO tally"},
		"the plans":    {-1, "PRAGMA legacy_alter_table = ON; ALTER TABLE plans RENAME TO zz_plans", "PRAGMA legacy_alter_table = ON; ALTER TABLE zz_plans RENAME TO plans"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := waiting(t, "m1", "s1")
			f.allows(0, 5)
			r := f.starts(setup{})
			f.sql(tc.n, tc.breaks)
			r.looks()
			f.is("E15 meanwhile there is", f.where(0), "m1 waits, s1 waits")
			f.sql(tc.n, tc.ends)
			r.looks()
			f.is("ORG-AC20 a minute later there is", f.where(0), "m1 in, s1 in")
			f.hasTold("ORG-AC20 of it", append(both(0, "m1"), welcomed("s1")...)...)
		})
	}
}

// TestNewOnesAndThoseThatWaitTogetherKeepTheLimit: visitors write while the others are let
// in, from the first to the last of them.
func TestNewOnesAndThoseThatWaitTogetherKeepTheLimit(t *testing.T) { // ORG-AC20, ORG-AC19, E5, E9
	t.Parallel()
	const old, fresh, limit = 12, 24, 20
	f := newFolder(t, 1)
	f.allows(0, 0)
	var ids []string
	for i := range old {
		ids = append(ids, fmt.Sprintf("m%02d", i))
	}
	f.comes(0, 0, night.Add(-day), ids...)
	r := f.starts(setup{})
	f.allows(0, limit)
	visitors, err := store.OpenWorkThere(f.file(0))
	f.must(err)
	defer visitors.Close()
	var all sync.WaitGroup
	all.Go(func() { r.LookAtChanges(context.Background()) })
	all.Go(func() { r.Round(context.Background()) })
	for i := range fresh {
		all.Go(func() {
			if _, err := visitors.TakeSubmission(message(0, fmt.Sprintf("n%02d", i), night), store.Allow(night, limit, 9, theirDays)); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	r.settled()
	r.round() // what came while the others were let in and found room, or waits
	got := f.where(0)
	if in := strings.Count(got, " in"); in != limit || strings.Count(got, " waits") != old+fresh-limit {
		t.Errorf("ORG-AC20 %d are in, want %d and the others waiting: %s", in, limit, got)
	}
	own, _ := f.counted(0)
	f.is("ORG-AC20 it counted", own, fmt.Sprintf("2027-03: %d and 0", limit))
}

// TestANoticeGoesWhereTheFormSaysNow: not where it said when the message came. One goes
// after the other, however many they are.
func TestANoticeGoesWhereTheFormSaysNow(t *testing.T) { // ORG-AC20, ORG-R13, ORG-D15
	t.Parallel()
	const many = 20
	f := newFolder(t, 1)
	var ids, want []string
	for i := range many {
		ids = append(ids, fmt.Sprintf("m%02d", i))
		want = append(want, "email new@people.example "+ids[i], "chat http://hook.example/new "+ids[i])
	}
	f.comes(0, 0, night.Add(-day), ids...)
	f.comes(0, 0, night.Add(-day), "s1", "s2")
	f.by(func(m *service.Main) error { return support.HadBefore(m.DB(), f.ids[0], "new@people.example") })
	f.sql(0, support.EmailTo("", "new@people.example"), support.ChatTo("", "slack", "http://hook.example/new"))
	f.allows(0, 2*many)
	f.starts(setup{}).looks()
	f.hasTold("ORG-AC20 of what was let in", append(want, welcomed("s1", "s2")...)...)
	for way, most := range f.most {
		if most != 1 {
			t.Errorf("ORG-AC20 %d went out by %s at one moment, want one after the other", most, way)
		}
	}
	var said string
	for _, part := range f.text["s2@example.org"].Body {
		said += part.Text
	}
	if !strings.Contains(said, "You are number 2.") {
		t.Errorf("ORG-D3 the second to sign up is told %q, want the number they were told then", said)
	}
}

// TestWhatHadNobodyToTellIsNotToldLater: a form without an email or a chat, or a waitlist
// without a confirmation, gets one after the message or sign-up was let in.
func TestWhatHadNobodyToTellIsNotToldLater(t *testing.T) { // ORG-AC20, ORG-D15
	t.Parallel()
	const noEmail, noChat, noWords = support.NoEmail, support.NoChat, "UPDATE waitlists SET confirm_subject = ''"
	for name, tc := range map[string]struct {
		without []string
		want    []string
	}{
		"no email":        {[]string{noEmail}, append(byChat(0, "m1"), welcomed("s1")...)},
		"no chat":         {[]string{noChat}, append(byEmail(0, "m1"), welcomed("s1")...)},
		"no confirmation": {[]string{noWords}, both(0, "m1")},
		"none of them":    {[]string{noEmail, noChat, noWords}, nil},
	} {
		for _, who := range []string{look, round} {
			if who == round && tc.want != nil {
				continue // it goes the same way, and one is enough
			}
			t.Run(name+", "+who, func(t *testing.T) {
				t.Parallel()
				f := waiting(t, "m1", "s1")
				f.sql(0, tc.without...)
				f.allows(0, 5)
				r := f.starts(setup{})
				r.sendsBy(who)
				f.is("ORG-AC20 there is", f.where(0), "m1 in, s1 in")
				f.hasTold("ORG-D15 with who was there to be told", tc.want...)
				f.by(func(m *service.Main) error { return support.HadBefore(m.DB(), f.ids[0], "late@people.example") })
				f.sql(0, support.EmailTo("", "late@people.example"), support.ChatTo("", "slack", "http://hook.example/late"), "UPDATE waitlists SET confirm_subject = 'Late'")
				f.allows(0, 6)
				r.looks()
				f.later(night.Add(day))
				r.round()
				f.hasTold("ORG-D15 with somebody there by now", tc.want...)
			})
		}
	}
}

// TestAPlanWithoutEmailsSendsNone, and one with few no more than those: the chat is told all the
// same, and nothing comes later, when the plan has emails again.
func TestAPlanWithoutEmailsSendsNone(t *testing.T) { // ORG-AC20, ORG-AC25, ORG-R16, PAY-R18, PAY-D9
	t.Parallel()
	for name, tc := range map[string]struct {
		emails int
		want   []string
	}{
		"none at all": {0, byChat(0, "m1")},
		"one alone":   {1, both(0, "m1")}, // messages are told of first
		"as many":     {2, append(both(0, "m1"), welcomed("s1")...)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := waiting(t, "m1", "s1")
			f.excepts(0, plan.Change{Messages: number(5), Emails: &tc.emails})
			r := f.starts(setup{})
			r.looks()
			f.is("ORG-AC20 there is", f.where(0), "m1 in, s1 in")
			f.hasTold("ORG-R16 with that plan", tc.want...)
			f.allows(0, 5)
			f.later(night.Add(day))
			r.looks()
			r.round()
			f.hasTold("ORG-R16 with emails again", tc.want...)
		})
	}
}

// TestEachWayOfSendingIsNotedOnItsOwn: the mail server takes nothing for a while. The chat is
// told once, and the email goes out with a later round. Marked as spam and given back, there
// is nothing left to tell.
func TestEachWayOfSendingIsNotedOnItsOwn(t *testing.T) { // ORG-AC20, ORG-R13
	t.Parallel()
	for name, tc := range map[string]struct {
		refused, first string
		rest           []string
	}{
		"no email arrives": {"email", "chat", append(byEmail(0, "m1"), welcomed("s1")...)},
		"no chat answers":  {"chat", "email", byChat(0, "m1")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := waiting(t, "m1", "s1")
			f.answers(func(line string) error {
				if strings.HasPrefix(line, tc.refused) {
					return errors.New("not now")
				}
				return nil
			})
			f.allows(0, 5)
			r := f.starts(setup{})
			r.looks()
			for _, line := range f.asTold() {
				if !strings.HasPrefix(line, tc.first) {
					t.Fatalf("it was refused and told all the same: %s", line)
				}
			}
			f.answers(nil)
			f.later(night.Add(day))
			r.round()
			all := append(both(0, "m1"), welcomed("s1")...)
			f.hasTold("ORG-AC20 the night after, with what was missing: "+strings.Join(tc.rest, ", "), all...)

			for range 2 {
				f.fills(0, func(s *store.Store) error {
					a := store.Allow(f.now(), 5, 5, theirDays)
					if _, err := s.HoldByHand("m1", "zz-ada", a); err != nil {
						return err
					}
					_, err := s.ReleaseHeld([]string{"m1"}, a)
					return err
				})
				f.later(f.now().Add(day))
				r.round()
			}
			f.hasTold("ORG-AC20 marked as spam and given back twice", all...)
		})
	}
}

// TestANoticeThatNeverArrivesIsGivenUp: it is tried again, and not every night for good.
func TestANoticeThatNeverArrivesIsGivenUp(t *testing.T) { // ORG-AC20
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	f := waiting(t, "m1", "s1")
	var mu sync.Mutex
	tries := map[string]int{}
	f.answers(func(line string) error {
		mu.Lock()
		defer mu.Unlock()
		tries[line]++
		return errors.New("no such address")
	})
	// Each of the three, the email, the chat and the confirmation, was tried so many times, and
	// the confirmation no more than an email that is no step.
	tried := func(when string, want int) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		ways := 0
		for line, n := range tries {
			ways++
			want := want
			if strings.HasSuffix(line, " Welcome") {
				want = min(want, mailedAtMost)
			}
			if n != want {
				t.Errorf("ORG-AC20 %s %q was tried %d times, want %d", when, line, n, want)
			}
		}
		if ways != 3 {
			t.Errorf("ORG-AC20 %s these were tried: %v; want an email, a chat and a confirmation", when, tries)
		}
	}
	f.allows(0, 5)
	r := f.starts(setup{})
	r.looks()
	tried("at once", 1)
	counts := regexp.MustCompile(`to be tried again (\d+), given up (\d+)`)
	var said []string // by the log of each night
	for n, want := range []int{2, 3, 4, 5, 5, 5} {
		f.later(f.now().Add(day))
		night := ownprocess.Logged(r.round)
		if is := counts.FindStringSubmatch(night); is != nil {
			night = is[1] + " again, " + is[2] + " given up"
		}
		said = append(said, night)
		tried(fmt.Sprint("after round ", n+1), want)
	}
	// Those that are given up are counted in the night that does so, in other words than those
	// that are tried again, and in no later one: the confirmation in the second, the two steps in
	// the fourth.
	if want := []string{"3 again, 0 given up", "2 again, 1 given up", "2 again, 0 given up", "0 again, 2 given up", "0 again, 0 given up", "0 again, 0 given up"}; !slices.Equal(said, want) {
		t.Errorf("ORG-AC20 the log of six nights is %q, want %q", said, want)
	}
}

// TestEachKindOfEmailIsTriedThreeTimes, and a step of a message five times: a message, its chat,
// a sign-up and the email of a limit are tried at once, by the next nights, and never again. An invite and the links of an
// account go out when somebody asks for them, and are no work of the nights.
func TestEachKindOfEmailIsTriedThreeTimes(t *testing.T) { // ORG-AC20, ORG-AC24
	t.Parallel()
	f := waiting(t, "m1", "s1")
	f.tells, f.asked = true, "hello@forms.example"
	kinds := map[string]string{"email 0@": "a message", "chat http://hook.example/0": "its chat", "email s1@": "a sign-up", "owner zz-ada@": "a limit"}
	var mu sync.Mutex
	tried := map[string]int{}
	f.answers(func(line string) error {
		for begins, kind := range kinds {
			if strings.HasPrefix(line, begins) {
				mu.Lock()
				defer mu.Unlock()
				tried[kind]++
				return errors.New("550 no such address")
			}
		}
		return nil
	})
	f.allows(0, 2) // both are let in, and the month is full
	f.allows(1, 9) // the same owner has it, and hears nothing of it
	r := f.starts(setup{})
	r.looks()
	r.takes(0, "m2") // of which the owner is told
	for night := range triedAtMost + 2 {
		for _, kind := range kinds {
			most := mailedAtMost
			if kind == "a message" || kind == "its chat" {
				most = triedAtMost
			}
			want := min(night+1, most)
			if mu.Lock(); tried[kind] != want {
				t.Errorf("ORG-AC20 %s was tried %d times after %d nights, want %d", kind, tried[kind], night, want)
			}
			mu.Unlock()
		}
		r.nights(1)
	}
}

// TestWhatNotSpamLeftUnsentIsSentByTheRound: the program died after a person gave held
// messages back. One that was in the inbox before had its notice then.
func TestWhatNotSpamLeftUnsentIsSentByTheRound(t *testing.T) { // ORG-AC20, ORG-AC27
	t.Parallel()
	f := newFolder(t, 1)
	came := night.Add(-day)
	f.comes(0, 9, came, "m-read", "s-read")
	f.holds(0, came, store.Allow(came, 9, 9, theirDays), "h1", "h2", "h-stays")
	f.fills(0, func(s *store.Store) error {
		a := store.Allow(night.Add(-time.Hour), 9, 9, theirDays)
		if _, err := s.HoldByHand("m-read", "zz-ada", a); err != nil {
			return err
		}
		out, err := s.ReleaseHeld([]string{"h1", "h2", "m-read"}, a)
		if len(out.In) != 3 {
			t.Errorf("given back were %d, want 3", len(out.In))
		}
		return err
	})
	r := f.starts(setup{})
	r.round()
	f.hasTold("ORG-AC20 after the round", both(0, "h1", "h2")...)
	f.is("ORG-AC20 there is", f.where(0), "h-stays held, h1 in, h2 in, m-read in, s-read in")
	f.later(night.Add(day))
	r.round()
	f.hasTold("ORG-AC20 the night after", both(0, "h1", "h2")...)
}

// TestWithoutAMailServerTheChatIsTold.
func TestWithoutAMailServerTheChatIsTold(t *testing.T) { // ORG-AC20
	t.Parallel()
	f := waiting(t, "m1", "s1")
	f.allows(0, 5)
	r := f.starts(setup{noMail: true})
	r.looks()
	f.is("ORG-AC20 there is", f.where(0), "m1 in, s1 in")
	f.hasTold("ORG-AC20 without a mail server", byChat(0, "m1")...)
	r.stops()

	// With one again nothing of then is sent.
	f.later(night.Add(day))
	r = f.starts(setup{})
	r.round()
	f.hasTold("ORG-AC20 a night later, with a mail server,", byChat(0, "m1")...)
}

// TestAMessageThatIsDeletedMeanwhileIsNoTrouble to the rest: the first notice of another is under
// way as it goes.
func TestAMessageThatIsDeletedMeanwhileIsNoTrouble(t *testing.T) { // ORG-AC20
	t.Parallel()
	f := waiting(t, "m1", "m2", "m3", "s1")
	f.allows(0, 9)
	gone := false
	f.answersInTurn(func(string) error {
		if !gone {
			gone = true
			f.sql(0, "DELETE FROM submissions WHERE id = 'm2'")
		}
		return nil
	})
	r := f.starts(setup{})
	r.looks()
	f.hasTold("ORG-AC20 with m2 deleted", append(both(0, "m1", "m3"), welcomed("s1")...)...)
	f.is("ORG-AC20 then still to be looked at are", f.list(-1, "SELECT count(*) FROM to_look_at"), "0")
}
