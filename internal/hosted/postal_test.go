package hosted_test

import (
	"errors"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// aPostalAddress is made up.
var aPostalAddress = "1 Sample Street\n00000 Exampletown"

// TestNothingIsWrittenToAWaitlistWithoutAnAddress: whoever comes to an organization's waitlists has the
// refusal from there, and need not know of it: the page now, and any other way that is made later.
func TestNothingIsWrittenToAWaitlistWithoutAnAddress(t *testing.T) { // LCH-R17, LCH-AC16, E21
	t.Parallel()
	f := newFolder(t, 2)
	r := f.starts(setup{})
	emptied := ""
	writes := func(n int, id string, postal *string) (err error) {
		f.fills(n, func(s *store.Store) error {
			b := news(n)
			b.ID, b.Postal = id, postal
			_, err = r.Waitlists(f.ids[n], s).BroadcastToWaitlist(b, nil)
			return nil
		})
		return err
	}
	for n := range 2 {
		f.fills(n, func(s *store.Store) error {
			_, err := s.TakeEntry(store.WaitlistEntry{ID: "p1", WaitlistID: news(n).WaitlistID, Email: person(n, 1), RawData: "{}", CreatedAt: night}, store.NoLimit())
			return err
		})
	}
	for what, postal := range map[string]*string{"nothing said of it": nil, "an empty one": &emptied} {
		if err := writes(1, "none", postal); !errors.Is(err, store.ErrNoPostal) {
			t.Errorf("LCH-AC16 with %s an email is written: %v, want %v", what, err, store.ErrNoPostal)
		}
	}
	f.is("LCH-AC16 without an address are written", f.list(1, "SELECT id FROM broadcasts"), "")
	if err := writes(1, "first", &aPostalAddress); err != nil {
		t.Errorf("LCH-AC16 with an address: %v", err)
	}
	if err := writes(1, "next", nil); err != nil {
		t.Errorf("LCH-R17 once it is kept: %v", err)
	}
	f.is("LCH-R17 with an address are written", f.list(1, "SELECT id FROM broadcasts ORDER BY rowid"), "first, next")
	// It is of one organization alone.
	if err := writes(0, "other", nil); !errors.Is(err, store.ErrNoPostal) {
		t.Errorf("LCH-R17 another organization writes with that address: %v", err)
	}
}
