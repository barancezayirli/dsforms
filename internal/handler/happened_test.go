package handler

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/roles"
	runs "github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
)

// TestWhoMayOnlyReadSeesWhatHappenedWithoutAButton. Every role there is may mark a message, so
// this is one that may nothing but read. That the address refuses is in the table of the routes.
func TestWhoMayOnlyReadSeesWhatHappenedWithoutAButton(t *testing.T) { // ACT-AC13, ORG-D1, ORG-E1
	t.Parallel()
	in := newInside(t)
	if err := in.s.CreateForm(store.Form{ID: "f1", Name: "Contact", WebhookURL: "https://hooks.example/zz-chat", WebhookFormat: "slack"}); err != nil {
		t.Fatal(err)
	}
	if _, err := in.s.TakeSubmission(store.Submission{ID: "m1", FormID: "f1", Data: map[string]string{"message": "Tea boxes"}, CreatedAt: time.Now()}, store.NoLimit()); err != nil {
		t.Fatal(err)
	}
	if _, err := in.s.DB().Exec("UPDATE runs SET state = 'failed', why = 'tries', tries = 5, said = 'It was not taken', ended_at = '2026-12-21 04:20:00'"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		as    roles.Role
		again bool
	}{{"", true}, {roles.Member, true}, {"only reads", false}} {
		if in.as = tc.as; in.as != "" { // in an organization
			in.forms.Everyone = roles.Who{}
		}
		a := in.get("/admin/forms/f1/submissions/m1")
		if a.code != 200 || !strings.Contains(a.words, "What happened next") || !strings.Contains(a.words, "Dec 21, 04:20") {
			t.Errorf("ACT-AC13 as %q the page (%d) says %q, want what happened", tc.as, a.code, a.words)
		}
		if has := strings.Contains(a.words, "Try again") || strings.Contains(a.body, "/again"); has != tc.again {
			t.Errorf("ACT-AC13 as %q the page offers \"Try again\": %v, want %v", tc.as, has, tc.again)
		}
	}
}

// changedMeanwhile is a store in which something becomes of a message right before a press is noted, and
// something right after, before anybody reads what became of it.
type changedMeanwhile struct {
	AdminStore
	becomes, then func()
}

func (c changedMeanwhile) AgainRun(id string, now time.Time) (bool, error) {
	c.becomes()
	defer c.then()
	return c.AdminStore.AgainRun(id, now)
}

// TestTryAgainIsAnsweredByWhatIsSoAsItIsNoted, not by what was read a moment before (review H1): nothing is
// sent and the reason and the time stay. The same from an old page is in happened_old_page_test.go of the program.
func TestTryAgainIsAnsweredByWhatIsSoAsItIsNoted(t *testing.T) { // ACT-AC13, E7, E8, E10, E11
	t.Parallel()
	const at = "/admin/forms/f1/submissions/m1/runs/zz-run/again"
	for name, tc := range map[string]struct {
		becomes string // what is done to the database, or "" for being marked as spam
		kind    string // of the notice, "" for a page that is not there
		told    string
		then    string // what is done to it right after the press, if anything
	}{
		"switched off":      {"UPDATE steps SET is_on = 0", "error", "This step is switched off. Nothing was sent.", ""},
		"removed":           {"DELETE FROM steps", "error", "This step was removed. Nothing was sent.", ""},
		"done by another":   {"UPDATE runs SET state = 'done', why = '', said = 'Sent'", "success", "It was sent before.", ""},
		"asked by another":  {"UPDATE runs SET state = 'waits', why = '', said = '', ended_at = ''", "success", "It is being sent already.", ""},
		"its tag is gone":   {"UPDATE steps SET only_tag = 'sales lead', on_for_tag = 1, is_on = 0; UPDATE runs SET for_tag = 1", "error", "Nothing was sent.", ""},
		"marked as spam":    {"", "", "", ""},
		"deleted meanwhile": {"DELETE FROM submissions", "", "", ""},
		"tried by another, and failed": {"UPDATE runs SET state = 'waits', why = '', said = '', ended_at = '', tries = 5", "error", "It was tried just now and failed.",
			"UPDATE runs SET state = 'failed', why = 'tries', said = 'It was not taken', ended_at = '2026-12-22 05:06:07'"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := newInside(t)
			if err := in.s.CreateForm(store.Form{ID: "f1", Name: "Contact", WebhookURL: "https://hooks.example/zz-chat", WebhookFormat: "slack"}); err != nil {
				t.Fatal(err)
			}
			if _, err := in.s.TakeSubmission(store.Submission{ID: "m1", FormID: "f1", Data: map[string]string{"message": "Tea boxes"}, CreatedAt: time.Now()}, store.NoLimit()); err != nil {
				t.Fatal(err)
			}
			does := func(statement string) {
				if _, err := in.s.DB().Exec(statement); err != nil {
					t.Error(err)
				}
			}
			does("UPDATE runs SET id = 'zz-run', state = 'failed', why = 'refused', tries = 1, said = 'It was not taken', ended_at = '2026-12-21 04:20:00'")
			is := func() (row string) {
				if err := in.s.DB().QueryRow("SELECT coalesce(group_concat(state || ' ' || why || ' ' || said || ' ' || tries || ' ' || ended_at), 'none') FROM runs").Scan(&row); err != nil {
					t.Fatal(err)
				}
				return row
			}
			before := ""
			in.forms.Store = changedMeanwhile{in.forms.Store, func() {
				if tc.becomes != "" {
					does(tc.becomes)
				} else if _, err := in.s.HoldByHand("m1", "admin", store.NoLimit()); err != nil {
					t.Error(err)
				}
				before = is()
			}, func() {
				if tc.then != "" {
					does(tc.then)
					before = is()
				}
			}}
			in.forms.Runner = &runs.Runner{Data: in.s, Work: in.submit.Work} // which does no step
			in.r.With(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					next.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), in.me)))
				})
			}).Post("/admin/forms/{formID}/submissions/{subID}/runs/{runID}/again", in.forms.TryAgain)

			a := in.post(at, nil)
			switch {
			case tc.kind == "" && (a.code != http.StatusNotFound || !strings.Contains(a.words, "not in the inbox") || a.told != ""):
				t.Errorf("E10 it is answered %d, told %q: %.300q; want 404, and that the message is not in the inbox", a.code, a.told, a.words)
			case tc.kind != "" && (a.code != http.StatusSeeOther || a.kind != tc.kind || a.told != tc.told):
				t.Errorf("ACT-AC13 it is answered %d and told %q (%s), want %q (%s)", a.code, a.told, a.kind, tc.told, tc.kind)
			}
			if now := is(); before == "" || now != before {
				t.Errorf("ACT-AC13 as it was pressed the run was %q, and it is %q; want nothing noted", before, now)
			}
		})
	}
}
