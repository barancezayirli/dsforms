package service_test

import (
	"errors"
	"testing"

	"github.com/barancezayirli/formward/internal/service"
)

// Somebody who may not delete is told that and nothing else, also where what is paid can't be read.
func TestWhoMayNotDeleteIsToldSoWherePayingCanNotBeRead(t *testing.T) {
	t.Parallel()
	w, id, who := crew(t)
	_, err := w.DB().Exec("ALTER TABLE subscriptions RENAME TO zz_subscriptions")
	w.must(err)
	for _, by := range []string{"mia", "eve"} {
		userID := by
		if u, ok := who[by]; ok {
			userID = u.ID
		}
		if err := w.DeleteOrganization(id, "Boxworks", userID); !errors.Is(err, service.ErrMayNot) {
			t.Errorf("deleted by %s: %v, want ErrMayNot", by, err)
		}
	}
	if err := w.DeleteOrganization(id, "Boxworks", who["ada"].ID); err == nil || errors.Is(err, service.ErrMayNot) {
		t.Errorf("deleted by an owner: %v, want the failure", err)
	}
}
