package hosted_test

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What became of an email is noted where it is owed as soon as it is known: whatever else is to
// be done after it waits for nobody, and nobody has it twice (T19 of phase 3). The driver is in
// background_test.go. What is expected comes from planning/specs/payments.md and
// planning/designs/phase-3-payments.md, E14 to E16. Every number of a plan is made up.

// anEmail is one of each kind that is counted: how it comes about in organization 0, and the
// question whose answer says that nothing of it is owed any more.
type anEmail struct {
	before func(f *folder)
	goes   func(r *running)
	owed   string
	done   string
}

// ofEachKind has none of a message or a sign-up that is new: those are told of as they are
// stored, and are owed an email only when nobody can say whether it may go.
func ofEachKind() map[string]anEmail {
	came := night.Add(-day)
	lookedAt := func(r *running) { r.LookAtChanges(context.Background()) }
	return map[string]anEmail{
		"a message after Not spam": {
			before: func(f *folder) { f.holds(0, came, store.Allow(came, 9, 9, theirDays), "h1") },
			goes:   func(r *running) { r.meets(0, "/picked", url.Values{"do": {"restore"}, "ids": {"h1"}}) },
			owed:   "SELECT state FROM runs WHERE kind = 'email'", done: "done",
		},
		"a message that was let in": {
			before: func(f *folder) { f.comes(0, 0, came, "m1") },
			goes:   lookedAt,
			owed:   "SELECT state FROM runs WHERE kind = 'email'", done: "done",
		},
		"a sign-up that was let in": {
			before: func(f *folder) { f.comes(0, 0, came, "s1") },
			goes:   lookedAt,
			owed:   "SELECT confirm_owed FROM waitlist_entries WHERE waits_until = ''", done: "0",
		},
		"an email to a waitlist": {
			before: func(f *folder) {
				f.writes(0, 1)
				f.sql(0, "UPDATE waitlist_entries SET confirm_owed = 0")
				f.due(f.now(), 0)
			},
			goes: func(r *running) { r.SendMail(context.Background()) },
			owed: "SELECT status FROM deliveries", done: "sent",
		},
	}
}

// TestWhatBecameOfAnEmailIsNotedBeforeTheOwnersAreTold: it leaves one of the month, and from the
// moment it is handed over somebody else has the main database's turn to write. The owners hear of
// it once, and the email goes once, also when the program ends before that.
func TestWhatBecameOfAnEmailIsNotedBeforeTheOwnersAreTold(t *testing.T) { // PAY-AC20, PAY-R17, ORG-AC20, ORG-AC30
	t.Parallel()
	for kind, one := range ofEachKind() {
		for ends, then := range map[string]func(f *folder, r *running, letGo func()) (*folder, *running){
			"it goes on": func(f *folder, r *running, letGo func()) (*folder, *running) {
				letGo()
				r.settled()
				f.toldOwners("PAY-AC20 once the main database can be written to", toEach(emailsLeft(1), "zz-ada")...)
				return f, r
			},
			"it is stopped": func(f *folder, r *running, letGo func()) (*folder, *running) {
				r.work.Stop()
				letGo()
				r.stops()
				return f, f.starts(setup{})
			},
			"it is killed": func(f *folder, r *running, letGo func()) (*folder, *running) {
				left := f.copied(f.t)
				left.told = f.asTold()
				letGo()
				r.stops()
				return left, left.starts(setup{})
			},
		} {
			t.Run(kind+", and "+ends, func(t *testing.T) {
				t.Parallel()
				f := ofLimits(t, 1)
				f.sql(0, support.NoChat)
				one.before(f)
				f.hasEmails(0, 5) // and more messages, so there is something to look at
				f.usedUp(0, 3)
				var letGo func()
				var once sync.Once
				held := make(chan struct{})
				f.answers(func(line string) error {
					if strings.HasPrefix(line, "email ") {
						once.Do(func() { letGo = dbfail.HoldTurn(t, f.file(-1)); close(held) })
					}
					return nil
				})
				r := f.starts(setup{})
				gone := make(chan struct{})
				go func() { defer close(gone); one.goes(r) }()
				support.Within(t, support.Hangs, held, "the email to be handed over")
				support.Comes(t, "what became of the email to be noted, while another writes to the main database", func() (any, bool) {
					is := f.list(0, one.owed)
					return is, is == one.done
				})
				last, next := then(f, r, letGo)
				support.Within(t, support.Hangs, gone, "the end of what sent it")
				next.nights(2)
				if out := last.emailsOut(); len(out) != 1 {
					t.Errorf("ORG-AC20 the email went out %d times: %q", len(out), out)
				}
				last.toldOwners("PAY-AC20 two nights later", toEach(emailsLeft(1), "zz-ada")...)
				last.countsEmails("PAY-R17 in the end", 0, 4)
				next.stops()
			})
		}
	}
}

// TestWhatIsLeftOutIsNotedWhileAnotherWrites: with none left nothing is counted, so nothing waits
// for the main database, and it is not sent later either.
func TestWhatIsLeftOutIsNotedWhileAnotherWrites(t *testing.T) { // PAY-AC18, PAY-R18, ORG-AC30
	t.Parallel()
	one := ofEachKind()["a message after Not spam"]
	f := newFolder(t, 1)
	f.sql(0, support.NoChat)
	one.before(f)
	f.hasEmails(0, 3)
	f.usedUp(0, 3)
	r := f.starts(setup{})
	letGo := dbfail.HoldTurn(t, f.file(-1))
	one.goes(r)
	support.Comes(t, "that it is left out to be noted, while another writes to the main database", func() (any, bool) {
		is := f.list(0, "SELECT state || ' ' || why FROM runs WHERE kind = 'email'")
		return is, is == "left_out used_up" // ACT-R7
	})
	letGo()
	f.hasEmails(0, 9)
	r.looks()
	r.nights(1)
	if out := f.emailsOut(); len(out) != 0 {
		t.Errorf("PAY-AC18 there went out %q, want nothing, also not later", out)
	}
	f.countsEmails("PAY-AC18 of what was left out", 0, 3)
	r.stops()
}
