package service

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

// TestOneExportAtATimeAndOneThatIsReady: asked twice at once one is noted; the ready one stays
// while the next is made and when it fails, and goes when the next is ready.
func TestOneExportAtATimeAndOneThatIsReady(t *testing.T) { // PAY-AC33, E20
	t.Parallel()
	dir := t.TempDir()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err = m.db.Exec("INSERT INTO plans (id, name, forms, users, messages, held_days, agents, first) VALUES ('p', 'P', 1, 1, 1, 1, 0, 1)")
	must(err)
	_, err = m.db.Exec("INSERT INTO organizations (id, name, plan, made_by, made_at) VALUES ('o', 'O', 'p', 'u', '2031-01-01 00:00:00')")
	must(err)

	var asked [8]bool
	var all sync.WaitGroup
	for i := range asked {
		all.Add(1)
		go func() {
			defer all.Done()
			_, yes, err := m.AskExport("o", "u")
			if err != nil {
				t.Error(err)
			}
			asked[i] = yes
		}()
	}
	all.Wait()
	if n := len(slices.DeleteFunc(asked[:], func(yes bool) bool { return !yes })); n != 1 {
		t.Fatalf("%d of those who asked at once began one, want 1", n)
	}
	has := func(want ...string) (all []Export) {
		t.Helper()
		all, err := m.ExportsOf("o")
		must(err)
		var states []string
		for _, e := range all {
			states = append(states, e.State)
		}
		slices.Sort(states)
		if !slices.Equal(states, want) {
			t.Fatalf("there are %q, want %q", states, want)
		}
		return all
	}
	first := has(ExportMaking)[0].ID
	until := time.Date(2031, 1, 8, 23, 59, 59, 0, time.UTC)
	must(m.ExportBegun(first))
	replaced, err := m.ExportDone(first, "o.zip", 5, until)
	must(err)
	if got := has(ExportReady)[0]; len(replaced) != 0 || got.Tries != 1 || got.Name != "o.zip" || got.Size != 5 || !got.Until.Equal(until) {
		t.Fatalf("it is %+v, in the place of %q", got, replaced)
	}
	if err := m.ExportBegun(first); !errors.Is(err, ErrNotFound) {
		t.Errorf("a ready one is begun: %v", err)
	}
	second, _, err := m.AskExport("o", "u")
	must(err)
	must(m.ExportStopped(second.ID))
	has(ExportFailed, ExportReady)
	third, _, err := m.AskExport("o", "u")
	must(err)
	has(ExportMaking, ExportReady)
	replaced, err = m.ExportDone(third.ID, "o.zip", 6, until)
	must(err)
	if got := has(ExportReady); got[0].ID != third.ID || !slices.Equal(replaced, []string{first}) {
		t.Errorf("there is %+v, in the place of %q", got, replaced)
	}

	// A database from before this table gets it, with what it has.
	_, err = m.db.Exec("DROP TABLE exports")
	must(err)
	must(m.Close())
	m, err = Open(dir)
	must(err)
	has()
	if _, err := m.Organization("o"); err != nil {
		t.Errorf("after the start the organization is %v", err)
	}
}
