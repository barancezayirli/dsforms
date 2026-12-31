package service_test

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
)

// What the main database keeps for the work that nobody asks for (T13 of phase 2): when the
// last round was, whom to look at after a change, and who has emails to send.

func TestWhenTheLastRoundWas(t *testing.T) { // ORG-AC27
	t.Parallel()
	w := newWorld(t)
	later := func() time.Time { return noon.Add(48 * time.Hour) } // than all of them
	w.Now = later
	was := func(what string, want time.Time) {
		t.Helper()
		got, err := w.LastRound()
		w.must(err)
		if !got.Equal(want) {
			t.Errorf("ORG-AC27 %s the last round was at %v, want %v", what, got, want)
		}
	}
	was("before the first", time.Time{})
	w.must(w.RoundDone(noon))
	was("after the first", noon)
	w.must(w.RoundDone(noon.Add(24 * time.Hour)))
	w.must(w.RoundDone(noon.Add(time.Hour))) // of a program that took longer
	was("after one that came late", noon.Add(24*time.Hour))
	w.Main = w.opened()
	w.Now = later
	was("after a start", noon.Add(24*time.Hour))
}

// TestALastRoundInTheFutureIsPutRight: a clock that was ahead left it. Kept, no round would
// be known for as long as it was ahead.
func TestALastRoundInTheFutureIsPutRight(t *testing.T) { // ORG-AC27, E11
	t.Parallel()
	w := newWorld(t)
	now := noon
	w.Now = func() time.Time { return now }
	for _, ahead := range []time.Duration{time.Second, 24 * time.Hour, 365 * 24 * time.Hour} {
		now = noon.Add(ahead)
		w.must(w.RoundDone(now))
		now = noon
		w.must(w.RoundDone(noon.Add(-time.Minute))) // it takes its time, and notes when it began
		got, err := w.LastRound()
		w.must(err)
		if !got.Equal(noon.Add(-time.Minute)) {
			t.Errorf("E11 with the last round noted %v ahead, the next leaves it at %v, want its own", ahead, got)
		}
	}
	w.must(w.RoundDone(noon.Add(-time.Hour)))
	if got, err := w.LastRound(); err != nil || !got.Equal(noon.Add(-time.Minute)) {
		t.Errorf("ORG-AC27 one that came late leaves it at %v, %v; want the later one", got, err)
	}
}

// several is a service with three organizations, the first two on the plan big.
func several(t *testing.T) (w *world, ids []string) {
	t.Helper()
	w = newWorld(t)
	for i, name := range []string{"ada", "ben", "eve"} {
		ids = append(ids, w.organization("Of "+name, w.account(name)))
		if i < 2 {
			w.must(w.PutOnPlan(ids[i], big))
		}
	}
	return w, ids
}

// looks takes every note away, and says of whom they were, the longest noted first.
func (w *world) looks(ids []string) string {
	w.t.Helper()
	all, err := w.ToLookAt()
	w.must(err)
	var of []string
	for _, one := range all {
		w.must(w.LookedAt(one))
		of = append(of, fmt.Sprint(slices.Index(ids, one.Organization)))
	}
	return strings.Join(of, " ")
}

// TestAChangeOfWhatAnOrganizationMayDoIsNoted: whatever changes it, and of those alone whom it
// concerns.
func TestAChangeOfWhatAnOrganizationMayDoIsNoted(t *testing.T) { // ORG-AC20, ORG-R10, E9
	t.Parallel()
	w, ids := several(t)
	w.looks(ids)
	more := func(n int) plan.Change { return plan.Change{Messages: &n} }
	for _, step := range []struct {
		what string
		do   func()
		want string
	}{
		{"another plan", func() { w.must(w.PutOnPlan(ids[2], big)) }, "2"},
		{"an exception", func() { w.except(ids[1], more(99), noon.AddDate(0, 1, 0), "a friend") }, "1"},
		{"another exception", func() { w.except(ids[1], more(98), noon.AddDate(0, 1, 0), "a friend") }, "1"},
		{"the end of an exception", func() { w.must(w.EndException(ids[1])) }, "1"},
		{"a plan of which nobody has more", func() { w.plan(small, more(77)) }, ""},
		{"more of a plan that three have", func() { w.plan(big, more(77)) }, "0 1 2"},
		{"nothing", func() {}, ""},
	} {
		step.do()
		got := strings.Fields(w.looks(ids))
		slices.Sort(got)
		same(t, "ORG-AC20 after "+step.what+" these are to be looked at", strings.Join(got, " "), step.want)
	}
}

// TestALaterChangeStaysNoted: it came after what was looked at. What was noted first comes first,
// and a start loses nothing.
func TestALaterChangeStaysNoted(t *testing.T) { // ORG-AC20, E9
	t.Parallel()
	w, ids := several(t)
	w.looks(ids)
	w.must(w.PutOnPlan(ids[2], big))
	w.now = w.now.Add(time.Minute)
	w.except(ids[0], planForms(9), noon.AddDate(0, 1, 0), "a friend")
	all, err := w.ToLookAt()
	w.must(err)
	if len(all) != 2 || all[0].Organization != ids[2] || all[1].Organization != ids[0] {
		t.Fatalf("ORG-AC20 to be looked at are %v, want %s and then %s", all, ids[2], ids[0])
	}
	w.except(ids[0], planForms(10), noon.AddDate(0, 1, 0), "a friend") // while it is looked at
	for _, one := range all {
		w.must(w.LookedAt(one))
	}
	w.Main = w.opened()
	same(t, "ORG-AC20 still to be looked at", w.looks(ids), "0")
	same(t, "ORG-AC20 after that", w.looks(ids), "")
}

// TestAChangeAndItsNoteAreOneWrite: the note can't be made, and the change is not there.
func TestAChangeAndItsNoteAreOneWrite(t *testing.T) { // ORG-AC20, E4
	t.Parallel()
	w, ids := several(t)
	w.except(ids[1], planForms(9), noon.AddDate(0, 1, 0), "a friend")
	w.looks(ids)
	was := fmt.Sprint(w.inForce(ids[0]), w.inForce(ids[1]), w.inForce(ids[2]))
	for what, do := range map[string]func() error{
		"another plan": func() error { return w.PutOnPlan(ids[2], big) },
		"an exception": func() error {
			return w.SetException(service.Exception{Organization: ids[0], Exception: plan.Exception{Change: planForms(5), LastDay: noon}, Why: "x"})
		},
		"the end of an exception": func() error { return w.EndException(ids[1]) },
		"more of a plan":          func() error { return second(w.SetPlan(big, service.PlanChange{Change: planForms(77)})) },
	} {
		for _, op := range []string{"INSERT", "UPDATE", "DELETE"} {
			_, err := w.DB().Exec("CREATE TRIGGER IF NOT EXISTS zz_" + op + " BEFORE " + op + " ON to_look_at BEGIN SELECT RAISE(ABORT, 'zz-no-note'); END")
			w.must(err)
		}
		if err := do(); err == nil {
			t.Errorf("ORG-AC20 %s is said to be done, and nobody looks at it", what)
		}
		_, err := w.DB().Exec("DROP TRIGGER zz_INSERT; DROP TRIGGER zz_UPDATE; DROP TRIGGER zz_DELETE")
		w.must(err)
		same(t, "ORG-AC20 after "+what+" without a note in force are", fmt.Sprint(w.inForce(ids[0]), w.inForce(ids[1]), w.inForce(ids[2])), was)
	}
}

// has is who has an email to send now, the longest due first.
func (w *world) has(ids []string) (of string, notes []service.DueMail) {
	w.t.Helper()
	notes, err := w.MailToSend()
	w.must(err)
	var all []string
	for _, one := range notes {
		all = append(all, fmt.Sprint(slices.Index(ids, one.Organization)))
	}
	return strings.Join(all, " "), notes
}

// TestWhoHasAnEmailToSend: at its moment and not before it, the longest due first, and an
// earlier moment stays.
func TestWhoHasAnEmailToSend(t *testing.T) { // ORG-AC30, design §3
	t.Parallel()
	w, ids := several(t)
	who := func(what, want string) []service.DueMail {
		t.Helper()
		got, notes := w.has(ids)
		same(t, "ORG-AC30 "+what+" these have one to send", got, want)
		return notes
	}
	who("at first", "")
	w.must(w.MailDue(ids[0], noon))
	w.must(w.MailDue(ids[1], noon.Add(-time.Minute)))
	w.must(w.MailDue(ids[2], noon.Add(time.Hour)))
	w.must(w.MailDue(ids[1], noon.Add(time.Hour)))
	who("at noon", "1 0")
	w.now = noon.Add(time.Hour - time.Second)
	who("a second before the third is due", "1 0")
	w.now = noon.Add(time.Hour)
	notes := who("an hour later", "1 0 2")
	if !notes[0].Due.Equal(noon.Add(-time.Minute)) {
		t.Errorf("ORG-AC30 the first is due at %v, want a minute before noon", notes[0].Due)
	}

	w.must(w.MailDue(ids[0], w.now)) // one more, after the notes were read
	for _, one := range notes {
		w.must(w.MailSent(one))
	}
	who("after they were sent, but for one that came meanwhile", "0")
	w.Main = w.opened()
	who("after a start", "0")
	is(t, "ORG-AC30 an organization that never was", w.MailDue("zz-none", noon), service.ErrNotFound)
}

// TestANoteOfAClockThatWasWrongIsDue: nobody rightly waits for longer than seven hours (dbconn.FarAhead), so what is noted for
// later than that was noted by a clock that was ahead. It is so of an email and of a step.
func TestANoteOfAClockThatWasWrongIsDue(t *testing.T) { // LCH-R3, ACT-AC12, ORG-AC30
	t.Parallel()
	for what, one := range map[string]struct {
		note func(w *world, organization string, at time.Time) error
		due  func(w *world) ([]service.DueNote, error)
	}{
		"an email": {func(w *world, id string, at time.Time) error { return w.MailDue(id, at) }, func(w *world) ([]service.DueNote, error) { return w.MailToSend() }},
		"a step":   {func(w *world, id string, at time.Time) error { return w.StepsDue(id, at) }, func(w *world) ([]service.DueNote, error) { return w.StepsToDo() }},
	} {
		w, ids := several(t)
		w.must(one.note(w, ids[0], noon.Add(7*time.Hour)))
		w.must(one.note(w, ids[1], noon.Add(7*time.Hour+time.Second)))
		w.must(one.note(w, ids[2], noon.AddDate(1, 0, 0)))
		has := func() string {
			notes, err := one.due(w)
			w.must(err)
			var all []string
			for _, note := range notes {
				all = append(all, fmt.Sprint(slices.Index(ids, note.Organization)))
			}
			slices.Sort(all)
			return strings.Join(all, " ")
		}
		same(t, "LCH-R3 of "+what+", with one in seven hours, one a second later and one in a year, due are", has(), "1 2")
		w.now = noon.Add(7 * time.Hour)
		same(t, "LCH-R3 of "+what+", seven hours later due are", has(), "0 2")
	}
}

// TestANoteMadeAtTheMomentOneIsTakenAwayStays, by programs of their own.
func TestANoteMadeAtTheMomentOneIsTakenAwayStays(t *testing.T) { // ORG-AC30, ORG-AC20
	t.Parallel()
	for range 10 {
		w, ids := several(t)
		w.looks(ids)
		w.must(w.MailDue(ids[0], noon))
		w.must(w.PutOnPlan(ids[2], big))
		_, mails := w.has(ids)
		looks, err := w.ToLookAt()
		w.must(err)
		var once sync.Once
		for _, err := range dbfail.Together(t, w.Main, w.opened,
			func(m *service.Main) error { return m.MailSent(mails[0]) },
			func(m *service.Main) error { return m.MailDue(ids[0], noon) },
			func(m *service.Main) error { return m.LookedAt(looks[0]) },
			func(m *service.Main) error { return m.PutOnPlan(ids[2], small) },
		) {
			if err != nil {
				once.Do(func() { t.Errorf("at the same moment: %v", err) })
			}
		}
		if got, _ := w.has(ids); got != "0" {
			t.Fatalf("ORG-AC30 noted at the same moment, %q have an email to send", got)
		}
		same(t, "ORG-AC20 changed at the same moment, to be looked at", w.looks(ids), "2")
	}
}
