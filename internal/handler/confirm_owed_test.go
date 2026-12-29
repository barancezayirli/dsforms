package handler

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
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
