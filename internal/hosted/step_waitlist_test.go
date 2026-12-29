package hosted_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/store"
)

// The step "Add to a waitlist" of what a night lets in (T37 of phase 4; AC21). What it does for the
// person is in hosted_step_waitlist_test.go.

// TestTheNightCountsAsSentWhatWentOut: "sent" is a number of emails and chats. A step that put somebody
// on a waitlist, or found them there, and sent no confirmation is none of them.
func TestTheNightCountsAsSentWhatWentOut(t *testing.T) { // ACT-AC21, ORG-AC20, E14
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	messages, none := theirMessages, 0
	for what, tc := range map[string]struct {
		steps  []string // the waitlists that the form has steps for
		isOn   string   // the one on which the person is already
		emails *int     // of the plan, where it is not as usual
		chat   bool     // the form posts to a chat too
		sent   int
	}{
		"with its confirmation":                          {steps: []string{"w0"}, sent: 1},
		"the list has no confirmation":                   {steps: []string{"quiet"}},
		"there are no emails in the plan":                {steps: []string{"w0"}, emails: &none},
		"on the list already":                            {steps: []string{"w0"}, isOn: "w0"},
		"three lists, of which one confirms, and a chat": {steps: []string{"quiet", "w0", "more"}, isOn: "more", chat: true, sent: 2},
	} {
		f := newFolder(t, 1)
		f.sql(0, "DELETE FROM steps WHERE kind = 'email'")
		if !tc.chat {
			f.sql(0, "DELETE FROM steps")
		}
		f.fills(0, func(s *store.Store) error {
			err := errors.Join(s.CreateWaitlist(store.Waitlist{ID: "quiet", Name: "zz-more"}),
				s.CreateWaitlist(store.Waitlist{ID: "more", Name: "zz-more", ConfirmSubject: "Welcome", ConfirmBody: "zz"}))
			for _, one := range tc.steps {
				_, no := s.AddStep(store.Step{FormID: "f0", Kind: store.StepWaitlist, On: true, Target: one})
				err = errors.Join(err, no)
			}
			if tc.isOn != "" {
				_, no := s.TakeEntry(store.WaitlistEntry{ID: "zz-was", WaitlistID: tc.isOn, Email: "zz-visitor@example.org", RawData: "{}", CreatedAt: night.Add(-2 * day)}, store.NoLimit())
				err = errors.Join(err, no)
			}
			return err
		})
		f.sql(0, "UPDATE waitlist_entries SET confirm_owed = 0") // that one had theirs
		f.comes(0, 0, night.Add(-day), "m1")                     // and waits for room
		f.excepts(0, plan.Change{Messages: &messages, Emails: tc.emails})
		r := f.starts(setup{})
		said := ownprocess.Logged(r.round)
		if ran := f.list(0, "SELECT DISTINCT state FROM runs"); ran != "done" {
			t.Fatalf("ACT-AC21 %s: the steps are %q, want them done", what, ran)
		}
		if went := f.all(); len(went) != tc.sent {
			t.Errorf("ACT-AC21 %s: these went out: %q, want %d", what, went, tc.sent)
		}
		if want := fmt.Sprintf("sent %d, to be tried again 0, given up 0, unsure 0", tc.sent); !strings.Contains(said, want) {
			t.Errorf("ORG-AC20 %s: the log says of the night:\n%s\nwant %q", what, said, want)
		}
		r.stops()
	}
}
