package handler

import (
	"context"
	"errors"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
	"github.com/go-chi/chi/v5"
)

// cantSay is the store of a waitlist that can't be read for the row of who came back.
type cantSay struct{ *store.Store }

func (cantSay) EntryOf(string, string) (store.WaitlistEntry, error) {
	return store.WaitlistEntry{}, errors.New("zz-busy")
}

// TestAConfirmationThatCanNotBeOwedIsLogged: whose row it is can't be read, and not at the second
// time either, so nobody is owed it. The log names the list, and nobody.
func TestAConfirmationThatCanNotBeOwedIsLogged(t *testing.T) { // T40 of phase 4, D4; ACT-AC46, ACT-R20
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	const who = "hannah@example.com"
	s, id := aList(t, workshop)
	if _, err := s.TakeEntry(store.WaitlistEntry{ID: "zz-row", WaitlistID: id, Email: who, RawData: "{}"}, store.NoLimit()); err != nil {
		t.Fatal(err)
	}
	key, err := s.LeaveKey(id, who)
	if err == nil {
		err = s.Leave(id, key, time.Now())
	}
	if err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	sent, work := newMockMailer(), new(underway.Work)
	r.Post("/w/{waitlistID}", (&WaitlistSubmitHandler{Limits: NoLimits{}, Store: cantSay{s}, Mailer: sent, BaseURL: ourSite, Work: work}).Handle)
	said := ownprocess.Logged(func() {
		if w := postWaitlist(r, id, url.Values{"email": {who}}, "application/json"); w.Code != http.StatusOK {
			t.Fatalf("joining is answered %d: %s", w.Code, w.Body)
		}
		within, done := context.WithTimeout(t.Context(), support.Hangs)
		defer done()
		if left := work.Wait(within); len(left) > 0 {
			t.Errorf("under way are still %v", left)
		}
	})
	var line string
	for _, one := range strings.Split(said, "\n") {
		if strings.Contains(one, id) && strings.Contains(one, "confirmation") {
			line = one
		}
	}
	if line == "" {
		t.Errorf("D4 no line says that a confirmation of the list %s is lost:\n%s", id, said)
	}
	if n := sent.letterCount(); n != 0 {
		t.Errorf("D4 %d confirmations went out, want none without its link", n)
	}
	for _, never := range []string{who, key} {
		if strings.Contains(strings.ToLower(said), strings.ToLower(never)) {
			t.Errorf("ACT-R20 the log has %q:\n%s", never, said)
		}
	}
}

// settlesAtOnce is the store of an install that has just started: what is claimed is settled right after,
// as the first round does, which runs beside the sign-ups.
type settlesAtOnce struct{ *store.Store }

func (s settlesAtOnce) ClaimEntry(id string, now time.Time, tried int) (store.WaitlistEntry, bool, error) {
	e, mine, err := s.Store.ClaimEntry(id, now, tried)
	return e, mine, errors.Join(err, s.SettleConfirmations())
}

// TestAStartDoesNotSettleAFirstConfirmationThatWasRefusedForNow: nothing was taken, so nothing may have
// arrived. It is owed, with that one try counted.
func TestAStartDoesNotSettleAFirstConfirmationThatWasRefusedForNow(t *testing.T) { // T40 of phase 4, F1 with D1; ACT-R20
	t.Parallel()
	s, err := store.New(":memory:") // one of its own, as it settles all that is claimed there
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	const id = "w1"
	if err := s.CreateWaitlist(store.Waitlist{ID: id, Name: workshop.Name, ConfirmSubject: workshop.ConfirmSubject, ConfirmBody: workshop.ConfirmBody}); err != nil {
		t.Fatal(err)
	}
	work, sent := new(underway.Work), newFailingMockMailer(&textproto.Error{Code: 451, Msg: "zz-later"})
	r := chi.NewRouter()
	owed := &Confirmations{Store: settlesAtOnce{s}, Mail: sent, Work: work, Site: ourSite, Rounds: true}
	r.Post("/w/{waitlistID}", (&WaitlistSubmitHandler{Limits: NoLimits{}, Store: settlesAtOnce{s}, Mailer: sent, BaseURL: ourSite, Work: work, Owed: owed}).Handle)
	if w := postWaitlist(r, id, url.Values{"email": {"hannah@example.com"}}, "application/json"); w.Code != http.StatusOK {
		t.Fatalf("joining is answered %d: %s", w.Code, w.Body)
	}
	within, done := context.WithTimeout(t.Context(), support.Hangs)
	defer done()
	if left := work.Wait(within); len(left) > 0 {
		t.Errorf("under way are still %v", left)
	}
	var is, tries int
	if err := s.DB().QueryRow("SELECT confirm_owed, send_tries FROM waitlist_entries WHERE waitlist_id = ?", id).Scan(&is, &tries); err != nil {
		t.Fatal(err)
	}
	if is != 1 || tries != 1 {
		t.Errorf("F1 it is owed: %d, after %d tries, want it owed (1) after 1", is, tries)
	}
}

// TestNothingIsKeptOfAConfirmationThatIsOver: one that was not taken at first is kept in memory, so that it
// is not tried again at once. However it ends then, nothing of it stays there until the program starts anew.
func TestNothingIsKeptOfAConfirmationThatIsOver(t *testing.T) { // ACT-AC12, E30
	t.Parallel()
	run := func(s *store.Store, statement string) error { _, err := s.DB().Exec(statement); return err }
	for how, ends := range map[string]func(s *store.Store, sent *mockMailer) error{
		"it goes out":              func(_ *store.Store, sent *mockMailer) error { sent.sendErr = nil; return nil },
		"it is refused for good":   func(_ *store.Store, sent *mockMailer) error { sent.sendErr = &textproto.Error{Code: 550}; return nil },
		"it is given up":           func(*store.Store, *mockMailer) error { return nil },
		"they left":                func(s *store.Store, _ *mockMailer) error { return s.Leave("w1", "zz-key", time.Now()) },
		"they were taken off":      func(s *store.Store, _ *mockMailer) error { return s.DeleteEntry("w1", "e1") },
		"the list says no more":    func(s *store.Store, _ *mockMailer) error { return run(s, "UPDATE waitlists SET confirm_subject = ''") },
		"the waitlist was deleted": func(s *store.Store, _ *mockMailer) error { return s.DeleteWaitlist("w1") },
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, err := store.OpenWork(":memory:")
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				must := func(err error) {
					t.Helper()
					if err != nil {
						t.Fatal(err)
					}
				}
				list := workshop
				list.ID = "w1"
				must(s.CreateWaitlist(list))
				_, err = s.TakeEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "w1", Email: "hannah@example.com", RawData: "{}"}, store.NoLimit())
				must(err)
				must(run(s, "UPDATE waitlist_entries SET confirm_owed = 1, leave_key = 'zz-key'"))
				sent := newFailingMockMailer(errors.New("connection refused"))
				owed := &Confirmations{Store: s, Mail: sent, Work: new(underway.Work), Site: ourSite, Rounds: true}
				round := func() { owed.All(func() bool { return false }) }
				round()
				if len(owed.left) != 1 {
					t.Fatalf("after the first try %d are kept, so this tests nothing", len(owed.left))
				}
				must(ends(s, sent))
				for range store.SendTries + 1 {
					time.Sleep(time.Hour)
					round()
				}
				if len(owed.left) != 0 {
					t.Errorf("ACT-AC12 once %s %d are kept in memory, want none", how, len(owed.left))
				}
			})
		})
	}
}
