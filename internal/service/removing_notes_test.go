package service_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/service"
)

// TestANoteOfMoneyStaysUntilItIsSettled: a second subscription that is not yet paid back, or not
// told of, is still noted when its organization is gone. One that is done with goes with it.
func TestANoteOfMoneyStaysUntilItIsSettled(t *testing.T) { // PAY-AC37, PAY-AC32
	t.Parallel()
	w, id, who := crew(t)
	for _, sub := range []string{"sub_done", "sub_owed", "sub_untold"} {
		w.must(w.NoteSecond(service.Second{Subscription: sub, Organization: id}))
	}
	w.must(w.SecondPaidBack("sub_done"))
	w.must(w.SecondTold("sub_done"))
	w.must(w.SecondTold("sub_owed"))
	w.must(w.SecondPaidBack("sub_untold"))
	w.must(w.DeleteOrganization(id, "Boxworks", who["ada"].ID))
	w.must(w.OrganizationGone(id))
	var left string
	w.must(w.DB().QueryRow("SELECT group_concat(subscription, ' ' ORDER BY subscription) FROM second_subscriptions").Scan(&left))
	if left != "sub_owed sub_untold" {
		t.Errorf("PAY-AC37 still noted are %q, want the two that are not settled", left)
	}
}
