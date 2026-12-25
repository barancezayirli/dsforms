package service_test

import (
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
)

// TestOneExportAtATimeAndOneThatIsReady: asked twice at once one is noted; the ready one stays
// while the next is made and when it fails, and goes when the next is ready.
func TestOneExportAtATimeAndOneThatIsReady(t *testing.T) { // PAY-AC33, E20
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	id := w.organization("Acme", ada)
	began := make(chan bool, 8)
	asks := func(m *service.Main) error {
		_, yes, err := m.AskExport(id, ada.ID)
		began <- yes
		return err
	}
	for _, err := range w.atOnce(asks, asks, asks, asks, asks, asks, asks, asks) {
		w.must(err)
	}
	n := 0
	for range cap(began) {
		if <-began {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("PAY-AC33 %d of those who asked at once began one, want 1", n)
	}
	has := func(want ...string) (all []service.Export) {
		t.Helper()
		all, err := w.ExportsOf(id)
		w.must(err)
		var states []string
		for _, e := range all {
			states = append(states, e.State)
		}
		slices.Sort(states)
		if !slices.Equal(states, want) {
			t.Fatalf("PAY-AC33 there are %q, want %q", states, want)
		}
		return all
	}
	first := has(service.ExportMaking)[0].ID
	until := time.Date(2031, 1, 8, 23, 59, 59, 0, time.UTC)
	w.must(w.ExportBegun(first))
	replaced, err := w.ExportDone(first, "acme.zip", 5, until)
	w.must(err)
	if got := has(service.ExportReady)[0]; len(replaced) != 0 || got.Tries != 1 || got.Name != "acme.zip" || got.Size != 5 || !got.Until.Equal(until) {
		t.Fatalf("PAY-AC33 it is %+v, in the place of %q", got, replaced)
	}
	is(t, "PAY-AC33 a ready one is begun", w.ExportBegun(first), service.ErrNotFound)
	second, _, err := w.AskExport(id, ada.ID)
	w.must(err)
	w.must(w.ExportStopped(second.ID))
	has(service.ExportFailed, service.ExportReady)
	third, _, err := w.AskExport(id, ada.ID)
	w.must(err)
	has(service.ExportMaking, service.ExportReady)
	replaced, err = w.ExportDone(third.ID, "acme.zip", 6, until)
	w.must(err)
	if got := has(service.ExportReady); got[0].ID != third.ID || !slices.Equal(replaced, []string{first}) {
		t.Errorf("PAY-AC33 there is %+v, in the place of %q", got, replaced)
	}

	// A database from before this table gets it, with what it has.
	_, err = w.DB().Exec("DROP TABLE exports")
	w.must(err)
	w.Main = w.opened()
	has()
	same(t, "PAY-AC33 who is in the organization after the start", w.people(id), "ada=owner")
}
