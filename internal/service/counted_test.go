package service_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/service"
)

// TestOfAnOrganizationThatIsBeingDeletedNothingIsCounted: a message or a form that was on its way as its owner deleted it takes no
// step, and leaves no line that nobody would ever take away (T69 of phase 6; the way from outside is in hosted_usage_plans_test.go).
func TestOfAnOrganizationThatIsBeingDeletedNothingIsCounted(t *testing.T) { // LCH-R6, PAY-AC37, E15
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	id := w.organization("Boxworks", ada)
	told := 0
	w.Stepped = func(service.UseStep, string, string) { told++ }
	counts := func(when string) {
		t.Helper()
		// In this turn: once it is noted that there were messages, none is the first any more.
		for what, does := range []func(string) error{w.FirstFormMade, w.FirstMessageCame, w.HadMessages} {
			if err := does(id); err != nil {
				t.Errorf("E15 %s number %d of a form, a message and those from before is answered %v", when, what+1, err)
			}
		}
	}
	w.must(w.DeleteOrganization(id, "Boxworks", ada.ID))
	counts("while it is being deleted")
	w.must(w.OrganizationGone(id))
	counts("once it is gone")
	var rows int
	w.must(w.DB().QueryRow("SELECT count(*) FROM counted_organizations WHERE organization_id = ?", id).Scan(&rows))
	if rows != 0 || told != 0 {
		t.Errorf("PAY-AC37 of one that is deleted there are %d rows, and %d steps are told", rows, told)
	}
	// And of one that is there they are.
	id = w.organization("Stays", ada)
	counts("while it is there")
	if told != 2 {
		t.Errorf("E15 of one that is there %d steps are told, want 2", told)
	}
}
