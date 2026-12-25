package service_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
)

// TestANoteOfMoneyStaysUntilItIsSettled: a second subscription that is not yet paid back, or not
// told of, is still noted when its organization is gone. One that is done with goes with it.
func TestANoteOfMoneyStaysUntilItIsSettled(t *testing.T) { // PAY-AC37, PAY-AC32
	t.Parallel()
	w, id, who := crew(t)
	back := pay.Money{Amount: 110, Currency: "usd"}
	for _, sub := range []string{"sub_done", "sub_owed", "sub_untold"} {
		w.must(w.NoteSecond(service.Second{Subscription: sub, Organization: id}))
	}
	w.must(w.SecondPaidBack("sub_done", back))
	w.must(w.SecondTold("sub_done"))
	w.must(w.SecondTold("sub_owed"))
	w.must(w.SecondPaidBack("sub_untold", back))
	w.must(w.DeleteOrganization(id, "Boxworks", who["ada"].ID))
	w.must(w.OrganizationGone(id))
	var left string
	w.must(w.DB().QueryRow("SELECT group_concat(subscription, ' ' ORDER BY subscription) FROM second_subscriptions").Scan(&left))
	if left != "sub_owed sub_untold" {
		t.Errorf("PAY-AC37 still noted are %q, want the two that are not settled", left)
	}

	// Settled, they have nothing to stay for: at the latest after the next night nothing names it.
	w.must(w.SecondPaidBack("sub_owed", back))
	w.must(w.SecondTold("sub_untold"))
	w.must(w.RoundDone(w.now))
	if left := dbfail.Left(t, w.DB(), id); len(left) > 0 {
		t.Errorf("PAY-AC37 with all of it settled its id still stands in %q", left)
	}
}
