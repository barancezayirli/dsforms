package handler

import (
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/roles"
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
