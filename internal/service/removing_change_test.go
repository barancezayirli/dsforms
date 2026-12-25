package service_test

import "testing"

// TestAChangeThatWaitsGoesAtTheFirstStep, so that no look asks Stripe for it beside a deletion.
// What is noted at Stripe already ends with the subscription.
func TestAChangeThatWaitsGoesAtTheFirstStep(t *testing.T) { // PAY-AC37, design E18
	t.Parallel()
	f := aFilledOne(t)
	f.must(f.RenameOrganization(f.id, "Zz"))
	f.must(f.DeleteOrganization(f.id, "Zz", f.ada.ID))
	kept, err := f.PaidChange(f.id)
	f.must(err)
	due, err := f.ChangesDue(noon)
	f.must(err)
	if kept.Key != "" || len(due) != 0 {
		t.Errorf("PAY-AC37 kept is still %q, and due are %v", kept.Key, due)
	}
}
