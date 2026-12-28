package service_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestOldNotesGoWithTheNight: what whoever runs the service was told of, and which owner was told of a
// payment, is forgotten 400 days later. What is still to be sent stays for as long as it is.
func TestOldNotesGoWithTheNight(t *testing.T) { // PAY-R16, phase 3 M9
	t.Parallel()
	const day = 24 * time.Hour
	w := newWorld(t)
	ada := w.account("zz-ada")
	id := w.organization("Boxworks", ada)
	began := w.now
	notes := []struct {
		age  int // in days, on the last night
		left bool
	}{{800, false}, {401, false}, {399, true}, {30, true}, {0, true}}
	last := began.Add(800 * day)
	for _, one := range notes {
		w.now = last.Add(-time.Duration(one.age) * day)
		for _, trouble := range []string{"told/", "owed by hand/sub_madeup/bill/"} {
			w.must(w.NoteWarned(fmt.Sprintf("%s%d\n%s\nzz", trouble, one.age, id)))
		}
		w.must(w.NotePayment(id, w.now, []string{ada.ID}))
		all, err := w.PaymentsDue(id, 9)
		w.must(err)
		for _, email := range all {
			if email.Since.Equal(w.now) {
				w.must(w.PaymentSent(email))
			}
		}
		owed := w.now.Add(time.Minute)
		w.must(w.NotePayment(id, owed, []string{ada.ID}))
	}
	w.now = last
	w.must(w.RoundDone(w.now))

	var told, wantTold []string
	for _, one := range notes {
		if one.left {
			wantTold = append(wantTold, fmt.Sprint(one.age))
		}
		for _, trouble := range []string{"told/", "owed by hand/sub_madeup/bill/"} {
			there, err := w.Warned(fmt.Sprintf("%s%d\n%s\nzz", trouble, one.age, id))
			w.must(err)
			if owed := trouble != "told/"; owed && !there {
				t.Errorf("PAY-R16 what is still to be told of %d days ago is forgotten", one.age)
			} else if !owed && there {
				told = append(told, fmt.Sprint(one.age))
			}
		}
	}
	if got, want := strings.Join(told, " "), strings.Join(wantTold, " "); got != want {
		t.Errorf("phase 3 M9 kept of what was told are those of %s days ago, want %s", got, want)
	}
	var sent, owed int
	w.must(w.DB().QueryRow("SELECT COUNT(*) FILTER (WHERE settled = 1), COUNT(*) FILTER (WHERE settled = 0) FROM payment_emails").Scan(&sent, &owed))
	if sent != len(wantTold) || owed != len(notes) {
		t.Errorf("phase 3 M9 kept are %d emails that were sent and %d that are owed, want %d and %d", sent, owed, len(wantTold), len(notes))
	}
}
