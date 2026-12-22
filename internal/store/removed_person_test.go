package store

import (
	"errors"
	"fmt"
	"slices"
	"testing"
)

// emailsOf are the deliveries of every email, as "b1 a@x.com sent".
func emailsOf(t *testing.T, s *Store) (out []string) {
	t.Helper()
	rows, err := s.DB().Query("SELECT broadcast_id || ' ' || email || ' ' || status FROM deliveries ORDER BY broadcast_id, email")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var one string
		if err := rows.Scan(&one); err != nil {
			t.Fatal(err)
		}
		out = append(out, one)
	}
	return out
}

func TestWhatStillWaitsForARemovedPersonGoesWithThem(t *testing.T) { // GRD-AC27, decided for T13: A5
	t.Parallel()
	// Two waitlists with the same two people. Of w1 one email is under way and one is over.
	fill := func() *Store {
		s := mustNew(t)
		for _, list := range []string{"w1", "w2"} {
			if err := s.CreateWaitlist(Waitlist{ID: list, Name: list}); err != nil {
				t.Fatal(err)
			}
			for _, who := range []string{"a", "b"} {
				if _, _, err := s.CreateEntry(WaitlistEntry{ID: list + who, WaitlistID: list, Email: who + "@x.com", RawData: `{}`}); err != nil {
					t.Fatal(err)
				}
			}
		}
		for _, b := range []Broadcast{{ID: "going", WaitlistID: "w1"}, {ID: "over", WaitlistID: "w1"}, {ID: "failed", WaitlistID: "w1"}, {ID: "other", WaitlistID: "w2"}} {
			if err := s.CreateBroadcast(b, []string{"a@x.com", "b@x.com"}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.DB().Exec("UPDATE deliveries SET status = CASE broadcast_id WHEN 'over' THEN 'sent' ELSE 'failed' END WHERE broadcast_id IN ('over', 'failed')"); err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := fill()
	before := emailsOf(t, s)
	if err := s.DeleteEntry("w2", "w1a"); !errors.Is(err, ErrNotFound) || !slices.Equal(emailsOf(t, s), before) {
		t.Errorf("a person of another waitlist: %v, and the emails are %q", err, emailsOf(t, s))
	}
	if err := s.DeleteEntry("w1", "w1a"); err != nil {
		t.Fatal(err)
	}
	want := slices.DeleteFunc(slices.Clone(before), func(one string) bool { return one == "going a@x.com pending" })
	if got := emailsOf(t, s); !slices.Equal(got, want) {
		t.Errorf("GRD-AC27 after a person is removed the emails are\n%q\nwant\n%q", got, want)
	}
	if sum, err := s.GetBroadcastSummary("going"); err != nil || sum.Total != 1 || sum.Pending != 1 {
		t.Errorf("GRD-AC27 the email under way is %+v (%v), want one person, who waits", sum, err)
	}

	// Both go, or neither: whichever of the two tables can't be written.
	for _, table := range []string{"waitlist_entries", "deliveries"} {
		s := fill()
		if _, err := s.DB().Exec(fmt.Sprintf("CREATE TRIGGER refuses BEFORE DELETE ON %s BEGIN SELECT raise(ABORT, 'refused'); END", table)); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteEntry("w1", "w1a"); err == nil {
			t.Errorf("GRD-AC27 %s can't be written, and the person counts as removed", table)
		}
		if n, err := s.CountEntries("w1"); err != nil || n != 2 || !slices.Equal(emailsOf(t, s), before) {
			t.Errorf("GRD-AC27 %s can't be written: %d people are left, and the emails are %q; want all as before (%v)", table, n, emailsOf(t, s), err)
		}
	}
}
