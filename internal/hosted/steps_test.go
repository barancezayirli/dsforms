package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What happens after a submit in an organization that nobody opens (T32 of phase 4;
// after-a-submit.md AC6, AC7, AC12, AC14 and R7, design E1, E5 to E8, E12, E13, E58). The driver
// is in background_test.go.

// ran is how the steps of the one message of organization n that has any stand: the kind, the
// state with why, and the tries.
func (f *folder) ran(n int) string {
	f.t.Helper()
	return f.list(n, "SELECT kind || ' ' || state || CASE why WHEN '' THEN '' ELSE ' ' || why END || ' ' || tries FROM runs ORDER BY place")
}

// dues is what the service does from time to time with whatever is to be done.
func (r *running) dues() {
	r.t.Helper()
	r.LookAtChanges(context.Background())
	r.SendMail(context.Background())
	r.settled()
}

// noEmailGoes has each email fail, as while a mail server is away.
func (f *folder) noEmailGoes() {
	f.answers(func(line string) error {
		if strings.HasPrefix(line, "email ") {
			return errors.New("the mail server is away")
		}
		return nil
	})
}

// TestFreedByTheNightAndByAPlanAtOnce: three weeks after "Not spam" found no room, and nobody
// opened the organization since.
func TestFreedByTheNightAndByAPlanAtOnce(t *testing.T) { // ACT-AC7, ACT-R1, E1, E7
	t.Parallel()
	f := newFolder(t, 1)
	f.allows(0, 0)
	came := night.AddDate(0, 0, -21)
	full := func(at time.Time) store.Allowance { return store.Allow(at, 0, 9, theirDays) }
	f.holds(0, came, full(came), "h1")
	f.comes(0, 0, came, "m1", "s1")
	f.fills(0, func(s *store.Store) error {
		_, err := s.ReleaseHeld([]string{"h1"}, full(came.Add(time.Hour)))
		return err
	})
	f.is("ACT-AC7 in a full month there is", f.where(0), "h1 waits, m1 waits, s1 waits")
	f.is("ACT-R1 while they wait they have runs", f.list(0, "SELECT count(*) FROM runs"), "0")
	f.fills(0, func(s *store.Store) error { // the steps of now, and not of then
		_, err := s.AddStep(store.Step{FormID: "f0", Kind: store.StepWebhook, On: true, Target: "http://hook.example/more"})
		if err != nil {
			return err
		}
		all, err := s.Steps("f0")
		if err != nil {
			return err
		}
		chat := all[1]
		chat.On = false
		return s.SaveStep(chat)
	})
	f.allows(0, 5)
	r := f.starts(setup{})
	var both sync.WaitGroup
	both.Go(func() { r.Round(context.Background()) })
	both.Go(func() { r.LookAtChanges(context.Background()) })
	both.Wait()
	r.settled()
	want := append(byEmail(0, "h1", "m1"), welcomed("s1")...)
	want = append(want, "chat http://hook.example/more h1", "chat http://hook.example/more m1")
	f.is("ACT-AC7 then there is", f.where(0), "h1 in, m1 in, s1 in")
	f.hasTold("ACT-AC7 of what was freed", want...)
	r.dues()
	r.nights(2)
	f.hasTold("ACT-AC7 two nights later", want...)
}

// TestTriesWhereNobodyOpensTheOrganization: its data is closed ten minutes after it was used, and
// opened for each try.
func TestTriesWhereNobodyOpensTheOrganization(t *testing.T) { // ACT-AC12, E4, E58
	t.Parallel()
	after := []time.Duration{0, time.Minute, 10 * time.Minute, time.Hour, 6 * time.Hour}
	for name, tc := range map[string]struct {
		away  time.Duration
		tries int
		ran   string
	}{
		"away for ten minutes": {10 * time.Minute, 3, "email done 3, slack done 1"},
		"away for eight hours": {8 * time.Hour, 5, "email failed tries 5, slack done 1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			byTheClock(t, 1, func(t *testing.T, f *folder) {
				r := f.starts(setup{clock: time.Now, still: true})
				r.Start()
				support.Passes(5 * time.Minute)
				var mu sync.Mutex
				var at []time.Time
				began := time.Now()
				f.answers(func(line string) error {
					mu.Lock()
					defer mu.Unlock()
					if !strings.HasPrefix(line, "email ") {
						return nil
					}
					at = append(at, time.Now())
					if time.Since(began) < tc.away {
						return errors.New("the mail server is away")
					}
					return nil
				})
				r.writesIn(0, "zz-word")
				support.Passes(12 * time.Hour)
				mu.Lock()
				got := at
				mu.Unlock()
				if len(got) != tc.tries {
					t.Fatalf("ACT-AC12 it was tried %d times, want %d: %v", len(got), tc.tries, got)
				}
				last := began
				for i, one := range got {
					// It is noted to the second (dbconn.Timestamp), so that a part of one can be missing.
					if late := one.Sub(last) - after[i]; late <= -time.Second || late > time.Minute {
						t.Errorf("ACT-AC12 try %d was %v after the one before, want %v and at most a minute more", i+1, one.Sub(last), after[i])
					}
					last = one
				}
				f.is("ACT-AC12 how its steps stand", f.ran(0), tc.ran)
				if tc.away > time.Hour && r.opened() == "0x1" {
					t.Error("its data stayed open all the time, so this tests nothing")
				}
				r.stops()
			})
		})
	}
}

// TestWhatCouldNotBeNotedIsFoundByTheNight: the message is taken all the same. The main database
// takes no new row but those of the counts, so it is no matter where such a note stands.
func TestWhatCouldNotBeNotedIsFoundByTheNight(t *testing.T) { // ACT-AC12, ACT-R2, E58
	t.Parallel()
	f := newFolder(t, 1)
	var refuses, takes []string
	for _, table := range strings.Split(f.list(-1, "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite%' AND name NOT IN ('usage', 'emails_used')"), ", ") {
		refuses = append(refuses, fmt.Sprintf("CREATE TRIGGER zz_%s BEFORE INSERT ON %s BEGIN SELECT RAISE(ABORT, 'zz'); END", table, table))
		takes = append(takes, "DROP TRIGGER zz_"+table)
	}
	f.noEmailGoes()
	r := f.starts(setup{}) // which makes a table anew, and its trigger would go with it
	f.sql(-1, refuses...)
	r.writesIn(0, "zz-word")
	r.settled()
	id := f.list(0, "SELECT id FROM submissions WHERE is_held = 0")
	f.hasTold("E58 the message is taken, and at first", byChat(0, id)...)
	f.sql(-1, takes...)
	f.answers(nil)
	r.nights(1)
	f.hasTold("ACT-AC12 after the next night", both(0, id)...)
	f.is("ACT-AC12 how its steps stand", f.ran(0), "email done 2, slack done 1")
}

// TestKilledAtEachStepOfWhatFollowsAMessage: for each way in. What it leaves under way is taken up
// ten minutes later. What is let in by a look or a night is in killed_test.go.
func TestKilledAtEachStepOfWhatFollowsAMessage(t *testing.T) { // ACT-AC14, ACT-R1, E5
	t.Parallel()
	for name, do := range map[string]func(r *running){
		"it arrives": func(r *running) { r.writesIn(0, "zz-word") },
		"Not spam":   func(r *running) { r.meets(0, "/picked", url.Values{"do": {"restore"}, "ids": {"h1"}}) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 1)
			if name == "Not spam" {
				f.holds(0, f.now(), store.Allow(f.now(), 9, 9, theirDays), "h1")
			}
			killedAtEach(t, f, do, func(t *testing.T, f *left) {
				id := f.list(0, "SELECT id FROM submissions WHERE is_held = 0")
				var want []string
				if id != "" {
					want = both(0, id)
					f.is("ACT-R1 it has a run of each step", f.list(0, "SELECT count(*) FROM runs"), "2")
				}
				f.later(night.Add(store.ClaimedFor + time.Minute))
				r := f.starts(setup{})
				r.dues()
				f.onceEach(want...)
				if left := f.list(0, "SELECT kind FROM runs WHERE state != 'done'"); left != "" {
					t.Errorf("ACT-AC14 11 minutes later these are not done: %s", left)
				}
				r.nights(1)
				f.onceEach(want...)
			})
		})
	}
}

// TestWhyAnEmailIsLeftOut: it is there to be read, the chat is told all the same, and room that
// comes later sends nothing. Where the plan can't be read it waits instead, and no try is counted.
func TestWhyAnEmailIsLeftOut(t *testing.T) { // ACT-R7, E12, E13, PAY-E15, PAY-E16
	t.Parallel()
	const breaks, ends = "PRAGMA legacy_alter_table = ON; ALTER TABLE plans RENAME TO zz_plans", "PRAGMA legacy_alter_table = ON; ALTER TABLE zz_plans RENAME TO plans"
	none := 0
	for name, tc := range map[string]struct {
		is    func(f *folder)
		ran   string
		later bool // the email goes out once that is over
	}{
		// What a start would mend is broken once the program runs.
		"the plan has none": {func(f *folder) { f.excepts(0, plan.Change{Messages: number(99), Emails: &none}) }, "email left_out plan", false},
		"they are used up":  {func(f *folder) { f.hasEmails(0, 1); f.usedUp(0, 1) }, "email left_out used_up", false},
		"the address has not said yes": {func(f *folder) {
			f.fills(0, func(s *store.Store) error {
				all, err := s.Steps("f0")
				if err != nil {
					return err
				}
				all[0].Target = "nobody-asked@people.example"
				return s.SaveStep(all[0])
			})
		}, "email left_out not_agreed", false},
		"the address said no": {func(f *folder) {
			const to = "said-no@people.example"
			f.by(func(m *service.Main) error {
				asked, err := m.NewNoticeLink(f.ids[0], to, time.Now().AddDate(50, 0, 0), false, func() (func(), bool) { return func() {}, true })
				if err == nil {
					_, _, err = m.SayYes(asked.Secret)
				}
				if err != nil {
					return err
				}
				key, err := m.NoticeEndKey(f.ids[0], to)
				if err == nil {
					_, err = m.SayNo(key)
				}
				return err
			})
			f.fills(0, func(s *store.Store) error {
				all, err := s.Steps("f0")
				if err != nil {
					return err
				}
				all[0].Target = to
				return s.SaveStep(all[0])
			})
		}, "email left_out said_no", false},
		"the plan can't be read": {func(f *folder) { f.sql(-1, breaks) }, "email waits", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 1)
			r := f.starts(setup{})
			tc.is(f)
			r.writesIn(0, "zz-word")
			r.settled()
			id := f.list(0, "SELECT id FROM submissions")
			f.hasTold("ACT-R7 at first", byChat(0, id)...)
			got := f.list(0, "SELECT trim(kind || ' ' || state || ' ' || why) FROM runs ORDER BY place")
			f.is("ACT-R7 how its steps stand", got, tc.ran+", slack done")
			if tc.later {
				f.is("E13 tries of the email", f.list(0, "SELECT tries FROM runs WHERE kind = 'email'"), "0")
				f.sql(-1, ends)
			}
			f.hasEmails(0, 50)
			f.by(func(m *service.Main) error {
				return support.HadBefore(m.DB(), f.ids[0], "nobody-asked@people.example")
			})
			r.nights(2)
			r.dues()
			want := byChat(0, id)
			if tc.later {
				want = both(0, id)
			}
			f.hasTold("ACT-R7 once there is room again", want...)
		})
	}
}

// TestThePersonOfAStepLeaves while the email to them waits for its next try.
func TestThePersonOfAStepLeaves(t *testing.T) { // ACT-R4, E8
	t.Parallel()
	f := newFolder(t, 1)
	f.noEmailGoes()
	r := f.starts(setup{})
	r.writesIn(0, "zz-word")
	r.settled()
	id := f.list(0, "SELECT id FROM submissions")
	f.is("ACT-AC12 how its steps stand", f.ran(0), "email waits 1, slack done 1")
	f.fills(0, func(s *store.Store) error { _, err := s.StopTelling("0@people.example"); return err })
	f.answers(nil)
	f.later(night.Add(2 * time.Minute))
	r.dues()
	r.nights(2)
	f.hasTold("ACT-R4 after they left", byChat(0, id)...)
	got := f.list(0, "SELECT state || ' ' || (why IN ('off', 'removed')) FROM runs WHERE kind = 'email'")
	f.is("E8 the email is left out, and says so", got, "left_out 1")
}
