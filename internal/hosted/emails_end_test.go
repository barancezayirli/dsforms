package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// silentEmails is a mail server that says nothing any more: a send that can be ended goes on until then, and
// says that it was ended, as the program's own sender does. One that nobody can end is over at once.
type silentEmails struct {
	emails
	whole bool // it was handed all of the email before
}

func (s silentEmails) ends(ctx context.Context) error {
	<-ctx.Done()
	if s.whole {
		return fmt.Errorf("%w: %w", context.Canceled, noAnswer{})
	}
	return fmt.Errorf("zz-silent: %w", context.Canceled)
}

func (s silentEmails) Sending(ctx context.Context) func(store.Form, store.Submission) error {
	return func(store.Form, store.Submission) error { return s.ends(ctx) }
}

func (s silentEmails) SendingOutside(ctx context.Context) func(store.Form, store.Submission, string, string) error {
	return func(store.Form, store.Submission, string, string) error { return s.ends(ctx) }
}

func (s silentEmails) SendingLetter(ctx context.Context) func(to, subject string, l letter.Letter) error {
	return func(string, string, letter.Letter) error { return s.ends(ctx) }
}

// TestEveryEmailThatGoesOutByItselfHasEightMinutes, whatever the service puts around its sender: the count
// of the month, the name of the plan. Then its try has failed, and the next one follows; one that the server
// was handed whole may have arrived, and counts as sent. That an install does the same is in
// mail_ends_test.go of the program and in confirm_owed_test.go of internal/handler.
func TestEveryEmailThatGoesOutByItselfHasEightMinutes(t *testing.T) { // ACT-AC12, ACT-R2, E4, E5, M1 of the end of phase 4
	t.Parallel()
	ofRun := "SELECT state || ', ' || tries || ' tries' || CASE claimed_until WHEN '' THEN '' ELSE ', claimed' END FROM runs WHERE kind = "
	for name, tc := range map[string]struct {
		owes          func(f *folder)
		is            string // how it stands
		before, after string // the end of the eight minutes
		whole         string // after them, where the server was handed all of it
	}{
		"a notice": {func(f *folder) {
			f.sql(0, "UPDATE runs SET state = 'waits' WHERE kind = 'email'")
		}, ofRun + "'email'", "waits, 1 tries, claimed", "waits, 1 tries", "done, 1 tries"},
		"the confirmation of a step": {func(f *folder) {
			f.sql(0, "UPDATE runs SET state = 'waits', kind = 'waitlist' WHERE kind = 'email'",
				"UPDATE steps SET kind = 'waitlist', target = 'w0' WHERE kind = 'email'")
		}, ofRun + "'waitlist'", "waits, 1 tries, claimed", "waits, 1 tries", "done, 1 tries"},
		"a confirmation that is owed": {func(f *folder) {
			f.sql(0, "UPDATE waitlist_entries SET confirm_owed = 1")
		}, "SELECT 'owed ' || confirm_owed || ', ' || send_tries || ' tries' || CASE sending_until WHEN '' THEN '' ELSE ', claimed' END FROM waitlist_entries WHERE id = 's1'",
			"owed 1, 0 tries, claimed", "owed 1, 1 tries", "owed 0, 0 tries"},
	} {
		for _, whole := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, handed over whole %v", name, whole), func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					f := newFolder(t, 1)
					f.from(night)
					f.comes(0, support.Plenty, f.now(), "m1", "s1")
					tc.owes(f)
					f.answers(func(string) error { return errors.New("zz-not-ended") })
					r := f.starts(setup{emails: silentEmails{emails{f.outside}, whole}})
					f.must(r.base.StepsDue(f.ids[0], f.now()))
					go r.SendMail(context.Background())
					support.Passes(8*time.Minute - time.Second)
					f.is("ACT-R2 a second before the eight minutes are over", f.list(0, tc.is), tc.before)
					support.Passes(2 * time.Second)
					f.is("ACT-AC12 a second after them", f.list(0, tc.is), map[bool]string{false: tc.after, true: tc.whole}[whole])
					r.stops()
				})
			})
		}
	}
}
