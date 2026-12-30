package handler

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/savedform"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What a visitor and whoever presses "Not spam" see of the steps (T32 of phase 4;
// after-a-submit.md R1, R2, AC5 and AC6, design E1, E2, E3, E7).

// lateWriter is a visitor far away: the answer needs a second to be written.
type lateWriter struct {
	*httptest.ResponseRecorder
	has *atomic.Bool
}

func (w lateWriter) WriteHeader(status int) {
	time.Sleep(time.Second)
	w.ResponseRecorder.WriteHeader(status)
	w.has.Store(true)
}

// begun is whoever does a step: it notes when it was asked, and whether the visitor had the
// answer by then. It answers after a while.
type begun struct {
	*sync.Mutex
	name  string
	all   *[]string
	since time.Time
	has   *atomic.Bool
	takes time.Duration
}

func (b begun) asked() error {
	b.Lock()
	*b.all = append(*b.all, fmt.Sprint(time.Since(b.since).Round(time.Second), " ", b.name, " ", b.has.Load()))
	b.Unlock()
	time.Sleep(b.takes)
	return nil
}

func (b begun) SendNotification(store.Form, store.Submission) error { return b.asked() }

func (b begun) Send(store.Form, store.Submission) error { return b.asked() }

// TestTheVisitorIsAnsweredBeforeAnyStepBegins: also where the first never answers. The next begins
// ten seconds after it.
func TestTheVisitorIsAnsweredBeforeAnyStepBegins(t *testing.T) { // ACT-AC5, ACT-R2, E3
	t.Parallel()
	now := time.Now()
	for name, tc := range map[string]struct {
		takes time.Duration
		want  string
	}{
		"each answers":            {0, "[1s email true 1s chat true]"},
		"the first never answers": {time.Hour, "[1s email true 11s chat true]"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				time.Sleep(time.Until(now)) // SQLite has the clock of outside
				h, s, _ := quarantineHandler(t)
				defer s.Close()
				if err := savedform.Save(s, store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com", WebhookURL: "https://hooks.example/a", WebhookFormat: "slack"}); err != nil {
					t.Fatal(err)
				}
				var all []string
				one := begun{new(sync.Mutex), "email", &all, time.Now(), new(atomic.Bool), tc.takes}
				h.Notifier = one
				one.name, one.takes = "chat", 0
				h.Webhook = one
				r := chi.NewRouter()
				r.Post("/f/{formID}", h.Handle)
				req := httptest.NewRequest(http.MethodPost, "/f/f1", strings.NewReader("message=A+price%2C+please"))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				r.ServeHTTP(lateWriter{httptest.NewRecorder(), one.has}, req)
				if waited := time.Since(one.since).Round(time.Second); waited != time.Second {
					t.Errorf("ACT-AC5 the visitor waited %v for the answer, want the second that it takes to write", waited)
				}
				support.Passes(time.Minute)
				one.Lock()
				got := fmt.Sprint(all)
				one.Unlock()
				if got != tc.want {
					t.Errorf("ACT-AC5 the steps began as %s, want %s", got, tc.want)
				}
				support.Passes(2 * time.Hour)
			})
		})
	}
}

// fullMonth has room for no message.
type fullMonth struct{ NoLimits }

func (fullMonth) Allowance() store.Allowance { return store.Allow(time.Now(), 0, 99, 30) }

// TestNobodyLearnsThatAMessageWasHeld: the answer is the same, byte for byte, and so are its heads.
// Only a message that is let in has a run of each step.
func TestNobodyLearnsThatAMessageWasHeld(t *testing.T) { // ACT-R1, E2
	t.Parallel()
	fine := url.Values{"message": {"A price, please"}}
	spam := url.Values{"message": {"[url=http://x.example]buy[/url]"}}
	trap := url.Values{"message": {"A price, please"}, "_honeypot": {"zz"}}
	for form, one := range map[string]store.Form{
		"our page":         {EmailTo: "me@example.com"},
		"the owner's page": {EmailTo: "me@example.com", Redirect: "https://owner.example/thanks"},
		"a page alone":     {Redirect: "/thanks"},
		"no step":          {},
	} {
		for _, accept := range []string{"text/html", "application/json"} {
			t.Run(form+", "+accept, func(t *testing.T) {
				t.Parallel()
				var want string
				for i, tc := range []struct {
					what   string
					sent   url.Values
					limits Limits
					runs   int
				}{{"accepted", fine, NoLimits{}, 1}, {"held", spam, NoLimits{}, 0}, {"trapped", trap, NoLimits{}, 0}, {"over the limit", fine, fullMonth{}, 0}} {
					h, s, _ := quarantineHandler(t)
					defer s.Close()
					one := one
					one.ID, one.Name = "f1", "Contact"
					if err := savedform.Save(s, one); err != nil {
						t.Fatal(err)
					}
					h.Limits = tc.limits
					r := chi.NewRouter()
					r.Post("/f/{formID}", h.Handle)
					req := httptest.NewRequest(http.MethodPost, "/f/f1", strings.NewReader(tc.sent.Encode()))
					req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
					req.Header.Set("Accept", accept)
					w := httptest.NewRecorder()
					r.ServeHTTP(w, req)
					got := fmt.Sprint(w.Code, w.Header(), w.Body)
					if i == 0 {
						want = got
					}
					if got != want || w.Code >= 400 {
						t.Errorf("ACT-R1 %s is answered\n%s\nand an accepted one\n%s", tc.what, got, want)
					}
					runs := tc.runs
					if one.EmailTo == "" {
						runs = 0
					}
					var n int
					if err := s.DB().QueryRow("SELECT count(*) FROM runs").Scan(&n); err != nil || n != runs {
						t.Errorf("ACT-R1 %s has %d runs (%v), want %d", tc.what, n, err, runs)
					}
				}
			})
		}
	}
}

// TestAMessageWhoseStepsCanNotBeWrittenIsNotThere, and the visitor is not told that it worked.
func TestAMessageWhoseStepsCanNotBeWrittenIsNotThere(t *testing.T) { // ACT-R1, E1
	t.Parallel()
	h, s, m := quarantineHandler(t)
	defer s.Close()
	if _, err := s.DB().Exec("CREATE TRIGGER zz BEFORE INSERT ON runs BEGIN SELECT RAISE(ABORT, 'zz'); END"); err != nil {
		t.Fatal(err)
	}
	w := submitTo(t, h, "f1", map[string]string{"message": "A price, please"}, "203.0.113.5")
	if w.Code != http.StatusInternalServerError {
		t.Errorf("ACT-R1 the visitor is answered %d, want 500", w.Code)
	}
	var n int
	if err := s.DB().QueryRow("SELECT count(*) FROM submissions").Scan(&n); err != nil || n != 0 {
		t.Errorf("ACT-R1 there are %d messages (%v), want none", n, err)
	}
	if m.callCount() != 0 {
		t.Error("ACT-R1 an email went out for a message that is not there")
	}
}

// TestNotSpamPressedTwiceAtOnce, alone and among ticked ones, does what the steps say now.
func TestNotSpamPressedTwiceAtOnce(t *testing.T) { // ACT-AC6, E1, E7
	t.Parallel()
	alone := [2]string{"/admin/quarantine/h1/restore", ""}
	ticked := [2]string{"/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": {"h1", "h2"}}.Encode()}
	for name, press := range map[string][2][2]string{"alone": {alone, alone}, "ticked": {ticked, ticked}, "each once": {alone, ticked}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			now := time.Now()
			synctest.Test(t, func(t *testing.T) {
				time.Sleep(time.Until(now)) // SQLite has the clock of outside
				m := newMockMailer()
				s, wh, r := setupQuarantineWithMailer(t, m)
				defer s.Close()
				seedHeld(t, s, "h1", 6, nil)
				seedHeld(t, s, "h2", 6, nil)
				all, err := s.Steps("f1")
				if err != nil || len(all) != 1 {
					t.Fatalf("the form has the steps %v, %v", all, err)
				}
				all[0].Target = "now@example.com"
				if err := s.SaveStep(all[0]); err != nil {
					t.Fatal(err)
				}
				for _, on := range []bool{true, false} {
					if _, err := s.AddStep(store.Step{FormID: "f1", Kind: store.StepWebhook, On: on, Target: fmt.Sprint("https://crm.example/", on)}); err != nil {
						t.Fatal(err)
					}
				}
				var both sync.WaitGroup
				for _, one := range press {
					both.Go(func() {
						if w := doAdminRequest(t, s, r, "POST", one[0], one[1]); w.Code != http.StatusSeeOther {
							t.Errorf("ACT-AC6 it is answered %d, want 303", w.Code)
						}
					})
				}
				both.Wait()
				support.Passes(time.Minute)
				messages := 2
				if name == "alone" {
					messages = 1
				}
				m.mu.Lock()
				defer m.mu.Unlock()
				wh.mu.Lock()
				defer wh.mu.Unlock()
				if len(m.calls) != messages || len(wh.calls) != messages {
					t.Fatalf("ACT-AC6 of %d messages there went out %d emails and %d webhooks, want each once", messages, len(m.calls), len(wh.calls))
				}
				for i := range messages {
					if to, hook := m.calls[i].Form.EmailTo, wh.calls[i].Form.WebhookURL; to != "now@example.com" || hook != "https://crm.example/true" {
						t.Errorf("ACT-AC6 it went to %s and %s, want what the steps say now", to, hook)
					}
				}
			})
		})
	}
}
