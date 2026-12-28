package service_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/barancezayirli/formward/internal/service"
)

// TestWhoIsInACopyOfTheMainDatabase: a database is asked for of each organization that was opened
// once, and is left for each that is there. One that is being deleted is in neither.
func TestWhoIsInACopyOfTheMainDatabase(t *testing.T) { // PAY-AC37, ORG-AC31, design E18
	t.Parallel()
	w := newWorld(t)
	does := func(query string) {
		_, err := w.DB().Exec(query)
		w.must(err)
	}
	ada := w.account("ada")
	opened := w.organization("Boxworks", ada)
	does("UPDATE organizations SET to_make = 0, plan = '" + big + "'")
	never := w.organization("Acme", ada)
	does("UPDATE organizations SET plan = '" + big + "'")
	leaving := w.organization("Pub", ada)
	does("UPDATE organizations SET to_make = 0 WHERE id = '" + leaving + "'")
	copied := func() string {
		path := filepath.Join(t.TempDir(), "service.db")
		does("VACUUM INTO '" + path + "'")
		return path
	}
	before := copied()
	w.must(w.DeleteOrganization(leaving, "Pub", ada.ID))
	after := copied()
	content, err := os.ReadFile(after)
	w.must(err)
	for what, tt := range map[string]struct {
		asks        func(string) ([]string, error)
		then, later []string
	}{
		"have a database": {service.MadeIn, []string{opened, leaving}, []string{opened}},
		"stay":            {service.StaysIn, []string{opened, never, leaving}, []string{opened, never}},
	} {
		for path, want := range map[string][]string{before: tt.then, after: tt.later} {
			got, err := tt.asks(path)
			slices.Sort(want)
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("PAY-AC37 those that %s in it are %q, want %q: %v", what, got, want, err)
			}
		}
		nowhere := filepath.Join(t.TempDir(), "service.db")
		if got, err := tt.asks(nowhere); err == nil {
			t.Errorf("ORG-AC31 of a copy that isn't there it is said that %q %s", got, what)
		}
		if _, err := os.Stat(nowhere); err == nil {
			t.Error("ORG-AC31 the asking made a database")
		}
	}
	if now, err := os.ReadFile(after); err != nil || !slices.Equal(now, content) {
		t.Errorf("ORG-AC31 the copy changed as it was read: %v", err)
	}
}
