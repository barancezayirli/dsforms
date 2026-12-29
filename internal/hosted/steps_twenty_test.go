package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What is due of many organizations while a Twenty takes its time (T36; after-a-submit.md R5, AC10
// and AC20, design E3 and E17): each Twenty is somebody else's program, so whoever is told by an email
// or a webhook waits for none, and one that hangs keeps no other organization from its own.

// slowTwenty is a Twenty in which each organization has a key of its own, and hangs for some of them
// until the test lets go.
type slowTwenty struct {
	*folder
	*twentytest.Twenty
	keys  map[int]string
	hangs map[string]bool // by key
	goOn  chan struct{}
	asked atomic.Int64 // by whom it hangs for
	over  atomic.Int64 // whom it hung for and who waited no longer
}

func newSlowTwenty(t *testing.T, organizations int) *slowTwenty {
	t.Helper()
	f := newFolder(t, organizations)
	f.from(night)
	s := &slowTwenty{folder: f, Twenty: twentytest.New(t), keys: map[int]string{}, hangs: map[string]bool{}, goOn: make(chan struct{})}
	s.Before = func(r twentytest.Request) http.HandlerFunc {
		if !s.hangs[r.Key] {
			return nil
		}
		s.asked.Add(1)
		return s.hung
	}
	return s
}

// hung answers nothing until the test lets go: it is asked again then.
func (s *slowTwenty) hung(w http.ResponseWriter, r *http.Request) {
	select {
	case <-s.goOn:
	case <-r.Context().Done():
		s.over.Add(1)
	}
	twentytest.Page(http.StatusBadGateway, "text/plain", "")(w, r)
}

// saves has the form of organization n save people with this key, after the email and the chat.
func (s *slowTwenty) saves(n int, key string) {
	s.t.Helper()
	s.keys[n] = key
	s.fills(n, func(own *store.Store) error {
		_, err := own.AddStep(store.Step{FormID: fmt.Sprint("f", n), Kind: store.StepTwenty, On: true,
			Fields: store.MapTo([]store.Mapped{{From: "email", To: store.ToEmail}, {From: "message", To: store.ToNote}})})
		return errors.Join(own.Connect(store.Connection{Kind: store.StepTwenty, Address: twentytest.Address, Key: key, Since: night}), err)
	})
}

// waits has messages of organization n of which these kinds of steps are due.
func (s *slowTwenty) waits(n int, kinds string, ids ...string) {
	s.t.Helper()
	s.comes(n, support.Plenty, s.now(), ids...)
	s.sql(n, "UPDATE runs SET state = 'waits' WHERE submission_id IN ('"+strings.Join(ids, "','")+"') AND instr('"+kinds+"', kind) > 0")
	if got := s.list(n, "SELECT count(*) FROM runs WHERE state = 'waits' AND submission_id = ?", ids[0]); got != fmt.Sprint(len(strings.Fields(kinds))) {
		s.t.Fatalf("%s steps of %s wait, want %s", got, ids[0], kinds)
	}
}

// goes is a round of what is due of each organization, the first the longest, and a second after it,
// in which nothing that hangs is given up.
func (s *slowTwenty) goes(r *running) {
	s.t.Helper()
	for n, id := range s.ids {
		s.must(r.base.StepsDue(id, s.now().Add(time.Duration(n-len(s.ids))*time.Minute)))
	}
	go r.SendMail(context.Background())
	support.Passes(time.Second)
}

// hangsStill fails where the test looked at nothing: nobody waits for Twenty, or no longer.
func (s *slowTwenty) hangsStill() {
	s.t.Helper()
	if s.asked.Load() == 0 || s.over.Load() != 0 {
		s.t.Fatalf("%d wait for a Twenty that hangs and %d wait no longer, so this tests nothing", s.asked.Load(), s.over.Load())
	}
}

// isSaved holds how many contacts and notes there are.
func (s *slowTwenty) isSaved(what string, people, notes int) {
	s.t.Helper()
	if p, n := len(s.Live(twentytest.People)), len(s.Live(twentytest.Notes)); p != people || n != notes {
		s.t.Errorf("%s: Twenty has %d contacts and %d notes, want %d and %d", what, p, n, people, notes)
	}
}

const (
	// Of what is due so many organizations are told at one moment, and here are more.
	places, organizations = 2, 5

	inTwenty    = "twenty"
	everywhere  = "email slack twenty"
	outsideOfIt = "email slack"
)

// TestNoEmailAndNoWebhookWaitsForATwenty, however many are to be saved in one that does not answer: all
// of them that are due go out while it still hangs.
func TestNoEmailAndNoWebhookWaitsForATwenty(t *testing.T) { // ACT-AC10, ACT-AC20, ACT-R5, design E3, E17
	t.Parallel()
	for what, tt := range map[string]struct {
		does func(s *slowTwenty)
		want []string
	}{
		"of the same organization": {func(s *slowTwenty) {
			s.waits(0, inTwenty, manyIDs("t", 20)...)
			s.waits(0, everywhere, "m1", "m2", "m3")
		}, both(0, "m1", "m2", "m3")},
		"of another one": {func(s *slowTwenty) {
			for n := range organizations - 1 {
				s.waits(n, inTwenty, manyIDs("t", 3)...)
			}
			s.waits(organizations-1, outsideOfIt, "m1", "m2", "m3")
		}, both(organizations-1, "m1", "m2", "m3")},
		"of each of them": {func(s *slowTwenty) {
			for n := range organizations {
				s.waits(n, everywhere, fmt.Sprint("m", n))
			}
		}, func() (all []string) {
			for n := range organizations {
				all = append(all, both(n, fmt.Sprint("m", n))...)
			}
			return all
		}()},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s := newSlowTwenty(t, organizations)
				for n := range organizations {
					key := s.KeyWithout()
					s.hangs[key] = true
					s.saves(n, key)
				}
				tt.does(s)
				r := s.starts(setup{atOnce: places, turns: &twenty.Turns{Guard: s.Guard()}})
				s.goes(r)
				s.hangsStill()
				s.hasTold("ACT-AC10 while Twenty hangs", tt.want...)
				// Nor does what comes due once Twenty is asked: the look before is not over.
				s.waits(0, outsideOfIt, "later")
				s.goes(r)
				s.hangsStill()
				s.hasTold("ACT-AC10 and a step that was due after that", append(both(0, "later"), tt.want...)...)
				close(s.goOn)
				r.stops()
			})
		})
	}
}

// manyIDs are so many ids.
func manyIDs(name string, n int) (all []string) {
	for i := range n {
		all = append(all, fmt.Sprint(name, i))
	}
	return all
}

// TestATwentyThatHangsKeepsNoOtherFromTheirs: one organization has many to be saved in one that does not
// answer, and others share its connection, whose turn does not come. Whoever has another is served
// meanwhile. Those that did not come to their turn are saved later, and had no try.
func TestATwentyThatHangsKeepsNoOtherFromTheirs(t *testing.T) { // ACT-AC20, ACT-R8, design E17
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSlowTwenty(t, organizations)
		hangs, answers := s.KeyWithout(), s.KeyWithout()
		s.hangs[hangs] = true
		for n := range organizations - 1 {
			s.saves(n, hangs)
			s.waits(n, inTwenty, manyIDs("t", 5)...)
		}
		s.saves(organizations-1, answers)
		r := s.starts(setup{atOnce: places, turns: &twenty.Turns{Guard: s.Guard()}})
		s.goes(r)
		s.hangsStill()
		// It comes once the others have what places they get, or it could be before them.
		s.waits(organizations-1, inTwenty, "m1")
		s.goes(r)
		s.hangsStill()
		s.isSaved("ACT-AC20 while the Twenty of the others hangs", 1, 1)
		if n := s.asked.Load(); n != 1 {
			t.Errorf("ACT-R8 %d ask the Twenty that hangs, want one run at a time", n)
		}
		for n := range organizations - 1 {
			if got := s.list(n, "SELECT group_concat(DISTINCT tries) FROM runs WHERE state = 'waits' AND claimed_until = ''"); got != "0" {
				t.Errorf("ACT-AC20 those of organization %d that wait for their turn have the tries %q, want none", n, got)
			}
		}
		r.stops()
	})
}

// TestWhatIsDueGoesOutWhileAHundredAreSaved: one organization has a hundred messages to be saved, which at
// the pace of Twenty takes many minutes. Another is told of each of its own right away meanwhile, and in
// the end all hundred are saved, each once and with one try.
func TestWhatIsDueGoesOutWhileAHundredAreSaved(t *testing.T) { // ACT-AC20, ACT-AC10, ACT-R8, design E3, E17
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const hundred = 100
		s := newSlowTwenty(t, 2)
		s.saves(0, s.KeyWithout())
		s.waits(0, everywhere, manyIDs("t", hundred)...)
		r := s.starts(setup{atOnce: places, turns: &twenty.Turns{Guard: s.Guard()}})
		left := func() string { return s.list(0, "SELECT count(*) FROM runs WHERE state = 'waits'") }
		want := both(0, manyIDs("t", hundred)...)
		rounds := 0
		for ; left() != "0" && rounds < 80; rounds++ { // an hour
			id := fmt.Sprint("m", rounds)
			s.waits(1, outsideOfIt, id)
			want = append(want, both(1, id)...)
			s.goes(r)
			got := s.all()
			if i := slices.IndexFunc(want, func(one string) bool { return !slices.Contains(got, one) }); i >= 0 {
				t.Fatalf("ACT-AC10 a second after round %d %q is not told, with %s steps of the other organization that wait", rounds+1, want[i], left())
			}
			support.Passes(44 * time.Second)
		}
		if rounds < 5 {
			t.Errorf("all are saved after %d rounds, so this tests little", rounds)
		}
		s.hasTold("ACT-AC20 once all is done", want...)
		s.isSaved("ACT-AC20 once all is done", 1, hundred) // all of one visitor
		if got := s.list(0, "SELECT group_concat(DISTINCT state || ' ' || tries) FROM runs WHERE kind = 'twenty'"); got != "done 1" {
			t.Errorf("ACT-AC20 the runs are %q, want each done with one try", got)
		}
		r.stops()
	})
}

// TestTryingAllAgainIsNotedWheneverTheProgramIsKilled, at each step of the press and of the tries: from the
// first moment that a step waits again its organization is noted, or nobody opens it after the start.
func TestTryingAllAgainIsNotedWheneverTheProgramIsKilled(t *testing.T) { // ACT-AC19, ACT-AC14, E5, E58
	t.Parallel()
	f := newFolder(t, 1)
	s := &slowTwenty{folder: f, Twenty: twentytest.New(t), keys: map[int]string{}}
	s.saves(0, s.Key)
	s.comes(0, support.Plenty, night.Add(-day), "m1", "m2")
	s.sql(0, "UPDATE runs SET state = 'failed', why = 'tries', tries = 5, ended_at = '2026-12-21 04:20:00' WHERE kind = 'twenty'")
	var waited atomic.Int64
	t.Cleanup(func() {
		if waited.Load() == 0 {
			t.Error("it was never killed while a step waits, so this tests nothing")
		}
	})
	killedAtEach(t, f, func(r *running) {
		r.meetsWith(0, "/admin/twenty/again", nil, r.asServed)
	}, func(t *testing.T, f *left) {
		if waits := f.list(0, "SELECT count(*) FROM runs WHERE state = 'waits'"); waits != "0" {
			waited.Add(1)
			if f.notes() != "1" {
				t.Errorf("E58 %s steps wait after the button, and nobody is noted to have one", waits)
			}
		}
	})
}

// TestWhoWaitsForOurOwnLineIsNotGivenUp, however long that takes: two organizations share a connection, and
// for thirty hours a message of the one is under way whenever that of the other is looked at. Twenty never
// said that it was asked too often, so the day after which that is given up does not count here.
func TestWhoWaitsForOurOwnLineIsNotGivenUp(t *testing.T) { // ACT-AC20, ACT-R8, ACT-R10, design E17
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const has, wants = 0, 1
		s := newSlowTwenty(t, 2)
		key := s.KeyWithout()
		s.hangs[key] = true
		s.saves(has, key)
		s.saves(wants, key)
		s.waits(wants, inTwenty, "m1")
		r := s.starts(setup{turns: &twenty.Turns{Guard: s.Guard()}})
		looks := func(n int) {
			t.Helper()
			s.must(r.base.StepsDue(s.ids[n], s.now()))
			go r.SendMail(context.Background())
			support.Passes(time.Second)
		}
		stands := func() string { return s.list(wants, "SELECT state || ' ' || tries FROM runs WHERE kind = 'twenty'") }
		ends := func() { s.sql(has, "UPDATE runs SET state = 'done'") } // what hung is not tried again
		for hour := range int64(31) {
			ends()
			s.waits(has, inTwenty, fmt.Sprint("t", hour))
			s.sql(-1, "DELETE FROM steps_due") // or the first look is of both, and either has the line
			looks(has)
			looks(wants)
			if asked, over := s.asked.Load(), s.over.Load(); asked != hour+1 || over != hour {
				t.Fatalf("in hour %d Twenty was asked %d times and %d wait no longer, want that the one has the line and the other asks nothing", hour, asked, over)
			}
			if got := stands(); got != "waits 0" {
				t.Fatalf("ACT-AC20 after %d hours in which it waited for our own line alone the step is %q, want that it waits and had no try", hour, got)
			}
			support.Passes(time.Hour - 2*time.Second)
		}
		ends()
		s.hangs[key] = false
		looks(wants)
		if got := stands(); got != "done 1" {
			t.Errorf("ACT-AC20 once the line is free the step is %q, want done with one try", got)
		}
		s.isSaved("ACT-AC20 once the line is free", 1, 1)
		r.stops()
	})
}

// hasTheLine has somebody be at the line of a connection, without an end, until letGo is called. A run that
// hangs is given up after seconds, and whoever looks right then finds the line free.
func hasTheLine(turns *twenty.Turns, key string) (letGo func()) {
	who := &staysInLine{key: key, isIn: make(chan struct{}), goes: make(chan struct{})}
	go (&twenty.Doer{Of: who, Turns: turns}).Do(context.Background(), store.Run{}, steps.Message{})
	<-who.isIn
	return func() { close(who.goes) }
}

// staysInLine is the connection of a run, which is asked for it once more as soon as it has the line.
type staysInLine struct {
	twenty.Connections
	key        string
	asked      bool
	isIn, goes chan struct{}
}

func (w *staysInLine) Connection(store.StepKind) (store.Connection, bool, error) {
	c := store.Connection{Kind: store.StepTwenty, Address: twentytest.Address, Key: w.key}
	if w.asked {
		close(w.isIn)
		<-w.goes
		c.Key = "" // it is another one by now, so nothing is asked
	}
	w.asked = true
	return c, true, nil
}

// TestWhoFindsTheLineTakenComesAgainAtTheNextLook, and not in a row: another run of the same connection
// has the line for minutes, and the time of the pause that Twenty asked for has passed. Nor does one that
// was never put off.
func TestWhoFindsTheLineTakenComesAgainAtTheNextLook(t *testing.T) { // ACT-AC20, ACT-R8, E17, M2 of the end of phase 4
	t.Parallel()
	for name, before := range map[string]string{
		"put off before": "UPDATE runs SET why = 'put_off', ended_at = '%[1]s', not_before = '%[1]s' WHERE state = 'waits'",
		"never put off":  "",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				const wants, minutes = 0, 4
				s := newSlowTwenty(t, 1)
				key := s.KeyWithout()
				s.saves(wants, key)
				s.waits(wants, inTwenty, "m1")
				if before != "" {
					s.sql(wants, fmt.Sprintf(before, s.now().Format(time.DateTime)))
				}
				s.sql(wants, "CREATE TABLE zz_claims (until)", "CREATE TRIGGER zz_claimed AFTER UPDATE OF claimed_until ON runs WHEN new.claimed_until <> '' BEGIN INSERT INTO zz_claims VALUES (new.claimed_until); END")
				turns := &twenty.Turns{Guard: s.Guard()}
				letGo := hasTheLine(turns, key)
				r := s.starts(setup{clock: time.Now, turns: turns})
				r.Start()
				support.Passes(theLooks + time.Second)
				s.must(r.base.StepsDue(s.ids[wants], s.now()))
				support.Passes(minutes * time.Minute)
				if got := s.list(wants, "SELECT state || ' ' || tries FROM runs WHERE kind = 'twenty'"); got != "waits 0" {
					t.Errorf("E17 while another has the line the step is %q, want that it waits and had no try", got)
				}
				// Each claim says until when it is, which is as long for all.
				all := strings.Split(s.list(wants, "SELECT until FROM zz_claims ORDER BY rowid"), ", ")
				if len(all) < minutes {
					t.Fatalf("in %d minutes it was taken up at %q, so this tests nothing", minutes, all)
				}
				var last time.Time
				for _, one := range all {
					until, err := time.Parse(time.DateTime, one)
					s.must(err)
					if until.Sub(last) < theLooks/2 {
						t.Errorf("E17 it is taken up again %v after the last time, want not before the next look: %q", until.Sub(last), all)
					}
					last = until
				}
				letGo()
				r.stops()
			})
		})
	}
}
