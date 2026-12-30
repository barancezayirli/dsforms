package service_test

import (
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
)

// TestWhatTheNightsKeepOfWhatWasPaid: an empty database has nothing, a database from before gets
// the tables with all it holds, what is kept goes with its organization, and of one that is not
// there nothing is kept.
func TestWhatTheNightsKeepOfWhatWasPaid(t *testing.T) { // LCH-R15
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	id := w.organization("Boxworks", ada)
	for _, table := range []string{"paid_checks", "paid_night"} { // as a version before has it
		_, err := w.DB().Exec("DROP TABLE " + table)
		w.must(err)
	}
	m, err := service.Open(w.dir)
	w.must(err)
	t.Cleanup(func() { _ = m.Close() })
	kept := func() map[string]service.PaidCheck {
		t.Helper()
		all, err := m.PaidChecks()
		w.must(err)
		return all
	}
	night, err := m.PaidNight()
	w.must(err)
	if len(kept()) != 0 || !night.IsZero() {
		t.Errorf("at first there is %v and a night of %v, want nothing", kept(), night)
	}
	at := time.Date(2027, 3, 24, 3, 30, 0, 0, time.UTC)
	want := service.PaidCheck{Looked: at, Differs: "paid Big, has Small", Month: at.Add(time.Hour), Told: true}
	w.must(m.KeepPaidCheck(id, want))
	w.must(m.KeepPaidCheck("no-such-one", want))
	if got := kept(); len(got) != 1 || got[id] != want {
		t.Errorf("kept is %+v, want %+v of the one", got, want)
	}
	for _, moment := range []time.Time{at, at.Add(24 * time.Hour)} {
		w.must(m.PaidNightDone(moment))
		night, err = m.PaidNight()
		w.must(err)
		if !night.Equal(moment) {
			t.Errorf("the last whole night is %v, want %v", night, moment)
		}
	}
	w.must(m.DeleteOrganization(id, "Boxworks", ada.ID))
	if got := kept(); len(got) != 0 {
		t.Errorf("of one that is being deleted there is %+v", got)
	}
	w.must(m.OrganizationGone(id))
	if got := kept(); len(got) != 0 {
		t.Errorf("of a deleted one there is %+v", got)
	}
}
