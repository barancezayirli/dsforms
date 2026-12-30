package hosted_test

import (
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// The main database has a most of connections (design E12), so whoever holds one may not wait for a
// second. What this package hands to a method of it is called here with one connection alone:
// a second that is waited for fails the test with the name of who waits. That of a link is
// TestALinkIsMadeWithOneConnection.

func TestAnAddressThatIsLostIsLookedAtWithOneConnection(t *testing.T) { // T32, E12, ORG-AC19, ORG-AC31
	t.Parallel()
	t.Run("a form that is deleted", func(t *testing.T) {
		t.Parallel()
		l := newLimited(t)
		dbfail.OneConnection(t, l.main.DB())
		makes := func() error { return l.own.CreateForm(store.Form{ID: "f1", Name: "zz"}) }
		l.must(l.limits.Make(false, "f1", makes))
		l.must(l.limits.Delete("f1", func() error { return l.own.DeleteForm("f1") }))
		l.hasOnly("deleted", "")
	})
	t.Run("a round", func(t *testing.T) {
		t.Parallel()
		f := newFolder(t, 1)
		f.later(night.Add(-2 * time.Hour))
		f.by(func(m *service.Main) error { return m.AddAddress(f.ids[0], service.AForm, "zz-f-old") })
		f.later(night)
		f.sql(-1, "UPDATE addresses SET gone = 1 WHERE id IN ('f0', 'w0')")
		gone := func() string { return f.list(-1, "SELECT id FROM addresses WHERE gone = 1 ORDER BY id") }
		r := f.starts(setup{ends: -1, still: true})
		dbfail.OneConnection(t, r.base.DB())
		// f0 is deleted right after its address was given back, so that it is lost once more.
		deleted := false
		asked := r.asks[1].During(func(int) bool {
			if !deleted && gone() == "w0" {
				deleted = true
				// On a connection that was there before: a new one would be a question itself.
				_, err := r.aside[1].Exec("DELETE FROM forms WHERE id = 'f0'")
				f.must(err)
			}
			return false
		}, r.round)
		if !deleted {
			t.Fatalf("no address was given back before one of the %d questions, so this tests nothing", asked)
		}
		f.is("ORG-AC19 after the round these are gone:", gone(), "f0, zz-f-old")
	})
}
