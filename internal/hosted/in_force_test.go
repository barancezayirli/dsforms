package hosted_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
)

// What an organization may do can change while the background is at it. Each piece that is let
// in, each notice and each deletion goes by what is in force then, and not by what was when it
// began (ORG-AC20, ORG-R16, E3). The driver is in background_test.go.

// begins has the look or the round done, whichever it is.
func (r *running) begins(who string) {
	if who == look {
		r.LookAtChanges(context.Background())
	} else {
		r.Round(context.Background())
	}
}

// TestAPlanMadeSmallerWhileManyAreLetIn: what is in stays. No more go in than the piece that
// was under way.
func TestAPlanMadeSmallerWhileManyAreLetIn(t *testing.T) { // ORG-AC20, ORG-AC19, E3, E9
	t.Parallel()
	const waits, piece, small = 250, 100, 5
	for _, who := range []string{look, round} {
		t.Run(who, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 1)
			f.sql(0, "UPDATE forms SET email_to = '', webhook_url = ''") // nobody to tell
			f.comes(0, 0, night.Add(-time.Hour), "m1")
			f.many(0, waits-1, "m1")
			f.allows(0, waits)
			r := f.starts(setup{ends: -1})
			before := -1 // how many were in as the plan was made smaller
			r.life.each = func() {
				if before >= 0 || !r.written() {
					return
				}
				var in int
				f.must(r.aside[1].QueryRow("SELECT count(*) FROM submissions WHERE is_held = 0").Scan(&in))
				if in > 0 {
					before = in
					_, err := r.aside[0].Exec("UPDATE exceptions SET messages = ?", small)
					f.must(err)
					r.mu.Lock() // no more is looked for, so it may go fast from here on
					r.own[f.ids[0]].SetMaxIdleConns(2)
					r.mu.Unlock()
					r.base.DB().SetMaxIdleConns(2)
				}
			}
			r.lives(func() { r.begins(who) })
			if before < 0 || before > waits/2 {
				t.Fatalf("the plan was made smaller with %d in, so this tests nothing", before)
			}
			if in := strings.Count(f.where(0), " in"); in > before+piece {
				t.Errorf("ORG-AC20 with a plan of %d messages from when %d were in, %d were let in; want %d at most", small, before, in, before+piece)
			}
		})
	}
}

// TestAPlanThatStopsEmailsWhileTheyGoOut: from the first one on the plan has none, of
// messages or to waitlists. What the plan still has goes out, and nothing comes later.
func TestAPlanThatStopsEmailsWhileTheyGoOut(t *testing.T) { // ORG-R16, ORG-AC20, ORG-AC25
	t.Parallel()
	no := false
	for _, who := range []string{look, round} {
		for first, change := range map[string]plan.Change{"email 0@": {Notices: &no}, "email s": {WaitlistMail: &no}} {
			t.Run(who+", "+strings.Trim(first, "@"), func(t *testing.T) {
				t.Parallel()
				change.Messages = number(9)
				f := waiting(t, "m1", "m2", "m3", "s1", "s2", "s3")
				f.allows(0, 9)
				stopped := false
				f.answersInTurn(func(line string) error {
					if strings.HasPrefix(line, first) && !stopped {
						stopped = true
						f.excepts(0, change)
					}
					return nil
				})
				rest := append(byChat(0, "m1", "m2", "m3"), welcomed("s1", "s2", "s3")...)
				if first == "email s" {
					rest = both(0, "m1", "m2", "m3")
				}
				r := f.starts(setup{})
				is := func(when string) {
					t.Helper()
					n, others := 0, []string{}
					for _, line := range f.all() {
						if strings.HasPrefix(line, first) {
							n++
						} else {
							others = append(others, line)
						}
					}
					if n != 1 {
						t.Errorf("ORG-R16 %s: %d went out as %q, want the first, and none after the plan had them no more", when, n, first)
					}
					f.is("ORG-AC20 "+when+", the rest", strings.Join(others, "\n"), strings.Join(sorted(rest), "\n"))
				}
				r.begins(who)
				r.settled()
				is("at once")
				f.excepts(0, plan.Change{Messages: number(9)})
				for n := range 2 {
					f.later(night.Add(time.Duration(n+1) * day))
					r.round()
				}
				is("with emails in the plan again")
			})
		}
	}
}

// TestAPlanThatCanNotBeReadWhileNoticesGoOut: nobody knows whether the plan sends them, so
// none goes out, and none is lost.
func TestAPlanThatCanNotBeReadWhileNoticesGoOut(t *testing.T) { // ORG-R16, ORG-AC20, E15
	t.Parallel()
	for _, who := range []string{look, round} {
		t.Run(who, func(t *testing.T) {
			t.Parallel()
			f := waiting(t, "m1", "m2", "s1", "s2")
			f.allows(0, 9)
			broken := false
			f.answersInTurn(func(line string) error {
				if !broken {
					broken = true
					f.sql(-1, "ALTER TABLE exceptions RENAME TO away")
				}
				return nil
			})
			r := f.starts(setup{})
			r.begins(who)
			r.settled()
			emails := 0
			for _, line := range f.asTold() {
				if strings.HasPrefix(line, "email") {
					emails++
				}
			}
			if !broken || emails > 1 {
				t.Errorf("ORG-R16 with a plan that can't be read from the first notice on, told were %q; want no email after it", f.asTold())
			}
			f.sql(-1, "ALTER TABLE away RENAME TO exceptions")
			f.later(night.Add(day))
			r.round()
			f.hasTold("ORG-AC20 the night after", append(both(0, "m1", "m2"), welcomed("s1", "s2")...)...)
		})
	}
}

// TestALookThatCouldNotTellOfAllGoesOnWithIt: the plan can't be read from the first message on,
// and nobody signed up, so that nothing else fails. The next look tells of the rest.
func TestALookThatCouldNotTellOfAllGoesOnWithIt(t *testing.T) { // ORG-AC20, E15
	t.Parallel()
	f := waiting(t, "m1", "m2")
	f.allows(0, 9)
	broken := false
	f.answersInTurn(func(string) error {
		if !broken {
			broken = true
			f.sql(-1, "ALTER TABLE exceptions RENAME TO away")
		}
		return nil
	})
	r := f.starts(setup{})
	r.looks()
	if told := f.asTold(); !broken || slices.ContainsFunc(told, func(line string) bool { return strings.HasSuffix(line, " m2") }) {
		t.Fatalf("with a plan that can't be read after m1 these were told: %q", told)
	}
	f.sql(-1, "ALTER TABLE away RENAME TO exceptions")
	r.looks()
	f.hasTold("ORG-AC20 after another look", both(0, "m1", "m2")...)
}

// TestRoomThatComesDuringTheRoundSavesWhatIsOver: the plan is made larger at one of its steps,
// each in its turn. The round reads it once more right before it deletes, so whoever had more
// room by then loses nothing.
func TestRoomThatComesDuringTheRoundSavesWhatIsOver(t *testing.T) { // ORG-AC20, ORG-AC23, E9, E11
	t.Parallel()
	const right = 10 // steps before it: the plan is read, what has room is let in, and it deletes
	f := newFolder(t, 1)
	f.sql(0, "UPDATE forms SET email_to = '', webhook_url = ''", "UPDATE waitlists SET confirm_subject = ''")
	f.comes(0, 0, night.AddDate(0, -1, -1), "m1", "s1")
	f.allows(0, 0)
	raised := func(at int) (there string, gone int) {
		c := f.copied(t)
		r := c.starts(setup{ends: -1})
		r.life.each = func() {
			if r.life.at == at {
				_, err := r.aside[0].Exec("UPDATE exceptions SET messages = 5")
				f.must(err)
			}
			if gone > 0 || !r.written() {
				return
			}
			var left int
			f.must(r.aside[1].QueryRow("SELECT count(*) FROM submissions").Scan(&left))
			if left == 0 {
				gone = r.life.at
			}
		}
		r.lives(func() { r.Round(context.Background()) })
		return c.where(0), gone
	}
	there, gone := raised(0)
	if there != "" || gone < right+4 {
		t.Fatalf("with no room there is %q, and it was deleted at step %d: this tests nothing", there, gone)
	}
	for at := gone - right - 1; at > 0; at -= 2 {
		if there, gone := raised(at); there != "m1 in, s1 in" && gone-at > right {
			t.Errorf("ORG-AC20 with more room from step %d on it deletes at step %d, and there is %q", at, gone, there)
		}
	}
}

// TestRoomThatComesWhileTheRoundTells: the first notice of the round takes a while, and
// meanwhile there is more room. What was not deleted by then is let in.
func TestRoomThatComesWhileTheRoundTells(t *testing.T) { // ORG-AC20, ORG-AC23, E9, E11
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFolder(t, 1)
		f.from(night)
		old := f.now().AddDate(0, -1, -1)
		f.comes(0, 0, old, "m1")
		f.comes(0, 0, old.Add(time.Hour), "m2", "s2")
		f.allows(0, 1)
		waited := ""
		var once sync.Once
		f.answers(func(string) error {
			once.Do(func() {
				time.Sleep(time.Minute)
				waited = f.where(0)
				f.allows(0, 5)
			})
			return nil
		})
		r := f.starts(setup{polls: day})
		r.Round(context.Background())
		r.settled()
		switch waited {
		case "m1 in, m2 waits, s2 waits":
			f.is("ORG-AC20 with more room before anything was deleted there is", f.where(0), "m1 in, m2 in, s2 in")
		case "m1 in": // the notices hold nothing up, and it was over before there was room
		default:
			t.Errorf("a minute into the first notice there is %q", waited)
		}
		r.stops()
	})
}

func sorted(lines []string) []string { return slices.Sorted(slices.Values(lines)) }
