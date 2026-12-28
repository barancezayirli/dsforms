package service_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/service"
)

// TestTheServiceComparesTheNameAsItIsKept: a letter that is written as one sign or as two looks the
// same, and the script of the page sends the kept one. The service itself takes no other letters,
// and none that only look alike; with blanks at its ends the name is still the name.
func TestTheServiceComparesTheNameAsItIsKept(t *testing.T) { // PAY-AC36
	t.Parallel()
	const one, two = "Caf\u00e9 Z\u00fcrich", "Cafe\u0301 Zu\u0308rich"
	for kept, other := range map[string]string{one: two, two: one} {
		w := newWorld(t)
		ada := w.account("ada")
		id := w.organization(kept, ada)
		was := dbfail.Keep(t, w.DB())
		for _, typed := range []string{other, "Cafe Zurich", "caf\u00e9 z\u00fcrich", "\u0421af\u00e9 Z\u00fcrich", kept + "\u200b"} {
			is(t, "PAY-AC36 "+kept+" as "+typed, w.DeleteOrganization(id, typed, ada.ID), service.ErrOtherName)
		}
		if changed := was.Changed(); changed != "" {
			t.Errorf("PAY-AC36 refused, it changed\n%s", changed)
		}
		is(t, "PAY-AC36 "+kept+" copied, with blanks", w.DeleteOrganization(id, " \t"+kept+"  ", ada.ID), nil)
	}
}
