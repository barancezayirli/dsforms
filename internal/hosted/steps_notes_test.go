package hosted_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The note that a step of a message is due is taken away by whoever ends the last of them, so
// that no round opens an organization that has nothing waiting (T32 of phase 4).

func TestNoRoundOpensWhoseStepsAreDone(t *testing.T) { // ORG-AC30, E12, ACT-AC12
	t.Parallel()
	const many = 50
	f := newFolder(t, many)
	r := f.starts(setup{})
	for n := range many {
		r.arrives(n, fmt.Sprint("zz-word ", n))
	}
	r.settled()
	f.is("ACT-AC12 notes of steps that are due", f.list(-1, "SELECT count(*) FROM steps_due"), "0")
	opened := r.opened()
	f.later(night.Add(2 * time.Minute))
	r.dues()
	r.dues()
	f.is("ORG-AC30 opened after two rounds", r.opened(), opened)
}

// arrives is a message to organization n by its page, with the limits that the service gives its
// pages: writesIn has limits of its own, which take no note away.
func (r *running) arrives(n int, words string) {
	r.t.Helper()
	r.must(r.orgs.Use(context.Background(), r.ids[n], func(o *orgs.Org) error {
		all := chi.NewRouter()
		all.Post("/f/{formID}", (&handler.SubmitHandler{Store: o.Store, Notifier: r.Mail(o.ID, emails{r.outside}), Webhook: chats{r.outside},
			Work: o.Work, Limits: r.Limits(o), Screener: screen.New(100), BaseURL: "https://forms.example"}).Handle)
		req := httptest.NewRequest(http.MethodPost, fmt.Sprint("/f/f", n), strings.NewReader(url.Values{"message": {words}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		all.ServeHTTP(w, req)
		if w.Code != http.StatusFound {
			return fmt.Errorf("the message is answered %d: %.200s", w.Code, w.Body)
		}
		return nil
	}))
}

// TestANoteStaysForAMessageThatIsNotYetWritten: a round finds nothing waiting, and the message
// that made the note is still on its way.
func TestANoteStaysForAMessageThatIsNotYetWritten(t *testing.T) { // ACT-AC14
	t.Parallel()
	f := newFolder(t, 1)
	r := f.starts(setup{})
	letGo := dbfail.HoldTurn(t, f.file(0))
	written := make(chan struct{})
	go func() { defer close(written); r.arrives(0, "zz-word") }()
	notes := func() string { return f.list(-1, "SELECT count(*) FROM steps_due") }
	support.Comes(t, "the message to be noted", func() (any, bool) { is := notes(); return is, is == "1" })
	f.later(night.Add(2 * time.Minute))
	r.SendMail(t.Context())
	over, cancel := context.WithCancel(t.Context())
	cancel()
	support.Comes(t, "the round to end", func() (any, bool) { left := r.work.Wait(over); return left, len(left) == 0 })
	f.is("ACT-AC14 notes while the message is on its way", notes(), "1")
	letGo()
	<-written
	r.settled()
	f.is("ACT-AC14 notes once it is stored and told of", notes(), "0")
}

// TestANoteWrittenAfterItsMessageIsDoneIsTakenAway: another has the turn to write to the main
// database for longer than a message waits for its note.
func TestANoteWrittenAfterItsMessageIsDoneIsTakenAway(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	f := newFolder(t, 1)
	r := f.starts(setup{})
	letGo := dbfail.HoldTurn(t, f.file(-1))
	defer letGo()
	// The steps of a message write to the main database themselves, so the message here is
	// one that is refused: noted, and over before the note is written.
	r.must(r.orgs.Use(context.Background(), r.ids[0], func(o *orgs.Org) error {
		r.Limits(o).Coming(night.Add(time.Minute))()
		return nil
	}))
	letGo()
	r.settled()
	f.is("ORG-AC30 notes once the note is written", f.list(-1, "SELECT count(*) FROM steps_due"), "0")
}
