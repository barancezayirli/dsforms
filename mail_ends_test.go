package main

import (
	"context"
	"testing"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestTheEndOfATryEndsItsTalk: a mail server says nothing any more, and the time that a try has comes to
// its end. Every email that goes out by itself hears of that, not only the notice (review of the end of
// phase 4). Here a stop ends all tries at once, for eight minutes can't pass in a test that talks to a
// server; that it is eight is TestHowLongATryHas of internal/steps. Ended by a stop it was no try.
func TestTheEndOfATryEndsItsTalk(t *testing.T) { // ACT-AC12, ACT-AC14, ACT-R2, E4, E5
	t.Parallel()
	ofRun := "SELECT state || ', ' || tries || ' tries' || CASE claimed_until WHEN '' THEN '' ELSE ', claimed' END FROM runs WHERE kind = "
	for name, tc := range map[string]struct {
		owes   func(t *testing.T, s *store.Store)
		sends  bool   // somebody fills in the form then; else it is owed since before the start
		is     string // how it stands
		before string // while the server is silent, and
		after  string // once it was ended
	}{
		"a notice": {func(t *testing.T, s *store.Store) {
			ofSteps(t, s, "f1", "email "+theirOwner)
		}, true, ofRun + "'email'", "waits, 1 tries, claimed", "waits, 0 tries"},
		"a freebie": {func(t *testing.T, s *store.Store) {
			givesFile(t, s, "f1", "list.pdf", priceList)
		}, true, ofRun + "'freebie'", "waits, 1 tries, claimed", "waits, 0 tries"},
		"the confirmation of a step": {func(t *testing.T, s *store.Store) {
			ofSteps(t, s, "f1", "waitlist w1")
		}, true, ofRun + "'waitlist'", "waits, 1 tries, claimed", "waits, 0 tries"},
		"a confirmation that is owed": {func(t *testing.T, s *store.Store) {
			if _, err := s.TakeEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "w1", Email: theirSignUp, RawData: "{}"}, store.NoLimit()); err != nil {
				t.Fatal(err)
			}
			if _, err := s.DB().Exec("UPDATE waitlist_entries SET confirm_owed = 1"); err != nil {
				t.Fatal(err)
			}
		}, false, "SELECT 'owed ' || confirm_owed || ', ' || send_tries || ' tries' || CASE sending_until WHEN '' THEN '' ELSE ', claimed' END FROM waitlist_entries",
			"owed 1, 0 tries, claimed", "owed 1, 0 tries"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			asked := make(chan struct{}, 9)
			box := postbox.Open(t, &postbox.Box{Step: func(step string) string {
				if step != "MAIL" {
					return ""
				}
				asked <- struct{}{}
				return "hold"
			}})
			path := t.TempDir() + "/own.db"
			s := installAt(t, oneCache(path))
			aForm(t, s, "f1", "Quote request")
			if err := s.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Launch", ConfirmSubject: "You are in", ConfirmBody: "Thank you."}); err != nil {
				t.Fatal(err)
			}
			tc.owes(t, s)
			closeAll(t, s)
			sending, ends := context.WithCancel(context.Background())
			defer ends()
			// The sender itself hears of no stop, so that only what a try hands on can end the talk.
			m := &mail.Mailer{Host: box.Host, Port: box.Port, From: "Boxworks <hello@boxworks.example>", BaseURL: site}
			r, s := withItsRounds(t, serverDeps{mailer: m, sendMailer: m, sending: sending, cfg: config.Config{DBPath: path}})
			if tc.sends {
				fillsIn(t, r, 1, "f1", chrome, typedBy("Ada", theirVisits).Encode())
			}
			support.Within(t, support.Hangs, asked, "the mail server to be asked")
			if is := value(t, s.DB(), tc.is); is != tc.before {
				t.Fatalf("while the server says nothing it is %q, want %q", is, tc.before)
			}
			ends()
			support.Comes(t, "ACT-AC12 the talk to end with its try", func() (any, bool) {
				is := value(t, s.DB(), tc.is)
				return is, is == tc.after
			})
		})
	}
}
