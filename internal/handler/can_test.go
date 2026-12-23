package handler

import (
	"net/http/httptest"
	"testing"

	"github.com/barancezayirli/formward/internal/roles"
)

// TestWhoAsksDecidesWhatTheyMayDo: the pages are the same for everybody who is in an
// organization, so who may do what is asked with the request, and an install says once
// that everybody may do everything.
func TestWhoAsksDecidesWhatTheyMayDo(t *testing.T) { // ORG-AC12, ORG-AC29
	t.Parallel()
	for _, tc := range []struct {
		what     string
		everyone roles.Who
		sent     []roles.Who // with the request
		want     func(roles.Action) bool
	}{
		{"nobody said who it is", roles.Who{}, nil, func(roles.Action) bool { return false }},
		{"a role that is not there", roles.Who{}, []roles.Who{roles.As("")}, func(roles.Action) bool { return false }},
		{"an install", roles.Everything(), nil, func(roles.Action) bool { return true }},
		{"an owner", roles.Who{}, []roles.Who{roles.As(roles.Owner)}, roles.As(roles.Owner).Can},
		{"an admin", roles.Who{}, []roles.Who{roles.As(roles.Admin)}, roles.As(roles.Admin).Can},
		{"a member", roles.Who{}, []roles.Who{roles.As(roles.Member)}, roles.As(roles.Member).Can},
	} {
		b := &Base{Everyone: tc.everyone, SecretKey: testSecretKey}
		r := httptest.NewRequest("GET", "/admin", nil)
		for _, who := range tc.sent {
			r = r.WithContext(roles.With(r.Context(), who))
		}
		page := b.Shell(httptest.NewRecorder(), r, "Forms", "forms")
		for _, action := range roles.Actions {
			if got := b.Can(r, action); got != tc.want(action) {
				t.Errorf("ORG-AC12 %s: the route is told that they may %s: %v", tc.what, action, got)
			}
			if got := page.Can(action); got != tc.want(action) {
				t.Errorf("ORG-AC12 %s: the page is told that they may %s: %v", tc.what, action, got)
			}
		}
	}
}
