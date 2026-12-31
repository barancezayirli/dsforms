package store

import (
	"errors"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/screen"
)

// What a visitor sends is stored a moment after its form or waitlist was looked up. Where that went in between, there is
// nothing to store it in, and nothing failed (T76 of phase 6).

// goingTo are the ways into the database of what comes to this form or this waitlist.
func (b *box) goingTo(rule string) map[string]struct {
	waitlist bool
	take     func(to string) (any, error)
} {
	message := func(a Allowance) func(string) (any, error) {
		return func(to string) (any, error) {
			sub := b.typed("late", to)
			sub.RuleID, sub.SentKey = rule, "zz-key"
			return b.TakeSubmission(sub, a)
		}
	}
	held := func(a Allowance) func(string) (any, error) {
		return func(to string) (any, error) {
			sub := b.typed("late", to)
			sub.RuleID = rule
			return b.TakeHeldSubmission(sub, 9, 6, reasons, a)
		}
	}
	person := func(by JoinedBy, a Allowance) func(string) (any, error) {
		return func(to string) (any, error) {
			e := b.person("late", to)
			e.By = by
			return b.TakeEntry(e, a)
		}
	}
	type way = struct {
		waitlist bool
		take     func(to string) (any, error)
	}
	return map[string]way{
		"a message on an install":               {false, message(NoLimit())},
		"a message that is let in":              {false, message(b.limits(100, 100))},
		"a message that waits for room":         {false, message(b.limits(0, 100))},
		"a held message on an install":          {false, held(NoLimit())},
		"a held message":                        {false, held(b.limits(100, 100))},
		"a held message that is hidden":         {false, held(b.limits(100, 0))},
		"a sign-up on an install":               {true, person(ThePerson, NoLimit())},
		"a sign-up":                             {true, person(ThePerson, b.limits(100, 100))},
		"a sign-up that waits for room":         {true, person(ThePerson, b.limits(0, 100))},
		"a step that puts somebody on the list": {true, person(AStep, Allowance{})},
	}
}

// withARule is a box in which both forms and both lists have something, the month is counted, and a rule has hits.
func withARule(t *testing.T) (b *box, rule string) {
	t.Helper()
	b, _ = inFile(t)
	one, err := b.AddFilterRule(screen.KindBlock, screen.TypeKeyword, "zz-word", "")
	b.must(err)
	b.comes("m1", 100)
	b.spam("h1", 100)
	b.joins("p1", 100)
	return b, one.ID
}

// TestWhatComesToOneThatIsGoneIsNotFound, and neither kept nor counted.
func TestWhatComesToOneThatIsGoneIsNotFound(t *testing.T) { // LCH-R18
	t.Parallel()
	b, rule := withARule(t)
	b.must(b.DeleteForm("f1"))
	b.must(b.DeleteWaitlist("w1"))
	kept := dbfail.Keep(t, b.DB())
	for what, way := range b.goingTo(rule) {
		for _, to := range []string{map[bool]string{false: "f1", true: "w1"}[way.waitlist], "zz-never"} {
			got, err := way.take(to)
			if !errors.Is(err, ErrNotFound) {
				t.Errorf("LCH-R18 %s to %s, which is not there: %v, %v; want ErrNotFound", what, to, got, err)
			}
			if out, ok := got.(Outcome); ok && out != "" || !ok && got != (Joined{}) {
				t.Errorf("LCH-R18 %s to %s is said to be %+v", what, to, got)
			}
			if is := kept.Changed(); is != "" {
				t.Fatalf("LCH-R18 %s to %s, which is not there, changed this:\n%s", what, to, is)
			}
		}
	}
}

// TestWhatCanNotBeStoredInOneThatIsThereIsAFailure, and so it is where nobody can say whether it is there.
func TestWhatCanNotBeStoredInOneThatIsThereIsAFailure(t *testing.T) { // LCH-R18
	t.Parallel()
	for when, is := range map[string]struct{ first, word string }{
		"the database refuses it": {`CREATE TRIGGER zz_no_message BEFORE INSERT ON submissions BEGIN SELECT RAISE(ABORT, 'zz-refused'); END;
			CREATE TRIGGER zz_no_person BEFORE INSERT ON waitlist_entries BEGIN SELECT RAISE(ABORT, 'zz-refused'); END`, "zz-refused"},
		// The save fails, and so does the look whether they are there.
		"nobody can say whether it is there": {"PRAGMA legacy_alter_table = ON; PRAGMA foreign_keys = OFF; ALTER TABLE forms RENAME TO zz_forms; ALTER TABLE waitlists RENAME TO zz_waitlists; PRAGMA foreign_keys = ON", "no such table"},
	} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			b, rule := withARule(t)
			if _, err := b.DB().Exec(is.first); err != nil {
				t.Fatal(err)
			}
			kept := dbfail.Keep(t, b.DB())
			for what, way := range b.goingTo(rule) {
				_, err := way.take(map[bool]string{false: "f1", true: "w1"}[way.waitlist])
				if err == nil || errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), is.word) {
					t.Errorf("LCH-R18 %s, and %s: %v; want the failure, with %q", what, when, err, is.word)
				}
			}
			if is := kept.Changed(); is != "" {
				t.Errorf("LCH-R18 %s, and this changed:\n%s", when, is)
			}
		})
	}
}
