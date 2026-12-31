package takeout_test

import (
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// TestTheFileSaysWhoLeftAndWhen, and has no link by which somebody leaves.
func TestTheFileSaysWhoLeftAndWhen(t *testing.T) { // ACT-AC42, E57
	t.Parallel()
	o := newOffice(t)
	o.must(o.own.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Launch"}))
	o.joins(o.own, "w1", "e-stays", "stays@visitors.example", 3*time.Hour, nil)
	o.joins(o.own, "w1", "e-left", "left@visitors.example", 2*time.Hour, map[string]string{"city": "Oslo"})
	var keys []string
	for _, who := range []string{"stays@visitors.example", "left@visitors.example"} {
		key, err := o.own.LeaveKey("w1", who)
		o.must(err)
		keys = append(keys, key)
	}
	o.must(o.own.Leave("w1", keys[1], noon.Add(-time.Hour)))

	f := o.takes()
	people := f.people("w1")
	for who, want := range map[string]string{"stays@visitors.example": "", "left@visitors.example": noon.Add(-time.Hour).UTC().Format("2006-01-02T15:04:05Z")} {
		if got := people.cell(people.row("email", who), "left_at"); got != want {
			t.Errorf("ACT-AC42 the file says that %s left at %q, want %q", who, got, want)
		}
	}
	if got := people.field(people.row("email", "left@visitors.example"), "city"); got != "Oslo" {
		t.Errorf("ACT-AC42 of who left the file has %q, want all they typed", got)
	}
	f.hasNone("ACT-AC42", keys...)
}

// TestTheFileNamesNobodyWhoWasRemoved: each email that was sent has as many rows as before, and one of nobody.
func TestTheFileNamesNobodyWhoWasRemoved(t *testing.T) { // LCH-R3, PAY-AC34
	t.Parallel()
	o := newOffice(t)
	o.someOfAll()
	_, err := o.own.DB().Exec("UPDATE deliveries SET error = '550 <SECOND@visitors.example> no such user' WHERE email = 'second@visitors.example'")
	o.must(err)
	o.must(o.own.DeleteEntry("w1", "e2"))
	f := o.takes()
	f.hasNone("LCH-R3", "second@visitors.example", "SECOND@visitors.example")
	to := f.sheet("sent-to.csv")
	gone := to.row("email", "")
	if len(to.rows) != 2 || to.cell(gone, "status") != "failed" || to.cell(gone, "attempts") != "5" || to.cell(gone, "sent_id") != "b1" {
		t.Errorf("LCH-R3 whom it was sent to is %q, want two rows, that of who was removed without an address", to.rows)
	}
}
