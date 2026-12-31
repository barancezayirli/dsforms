package service_test

import (
	"errors"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
)

// What is kept of a deletion that an agent asks for (T68 of phase 6; LCH-R12, design E11 and E12). The page is in
// hosted_owner_delete_test.go, and the emails in internal/hosted/asked_test.go.

// deletesAsked asks for a deletion and says yes to it.
func (w *world) deletesAsked(what, about string, by service.By) {
	w.t.Helper()
	q, err := w.AskDeletion(what, about, "Made up.", by)
	w.must(err)
	w.must(w.DeleteAsked(q.ID, q.ReasonMark(), by))
}

// owed are the emails of deletions that are still to go, as "mia@x.example Hers".
func (w *world) owed() (all []string, letters []service.Letter) {
	w.t.Helper()
	letters, err := w.LettersOfDeletions()
	w.must(err)
	for _, one := range letters {
		all = append(all, one.Email+" "+one.Name)
	}
	return all, letters
}

// TestAnEmailThatWentTakesNoOtherWithIt: whoever read the list earlier notes that one went which another program has
// noted already, and in its place in the database stands a newer one by then.
func TestAnEmailThatWentTakesNoOtherWithIt(t *testing.T) { // LCH-R12, design E12
	t.Parallel()
	w := newWorld(t)
	runs, ada, ben := service.By{Person: w.account("eve").ID}, w.account("ada"), w.account("ben")
	one, two := w.organization("One", ada), w.organization("Two", ben)
	w.joins(one, ada, ben, service.Owner)
	at := func() string {
		var row string
		w.must(w.DB().QueryRow("SELECT coalesce(group_concat(rowid, ' '), '') FROM (SELECT rowid FROM deletion_letters ORDER BY rowid)").Scan(&row))
		return row
	}

	w.deletesAsked(service.AskOrganization, one, runs)
	_, read := w.owed()
	if len(read) != 2 {
		t.Fatalf("LCH-R12 of two owners these are to be told: %+v", read)
	}
	// Of one deletion the other's stays.
	w.must(w.LetterSent(read[0]))
	is, left := w.owed()
	if len(is) != 1 || left[0].Email != read[1].Email {
		t.Fatalf("LCH-R12 one of two went, and these are left: %q", is)
	}
	was := at()
	w.must(w.LetterSent(read[1]))

	w.deletesAsked(service.AskOrganization, two, runs)
	w.deletesAsked(service.AskAccount, ada.ID, runs)
	if now := at(); now != "1 2" || was != "1" && was != "2" {
		t.Fatalf("the newer ones have the places %q, and the older one had %q, so this tests nothing", now, was)
	}
	for _, old := range read {
		w.must(w.LetterSent(old))
	}
	if is, _ := w.owed(); len(is) != 2 {
		t.Errorf("LCH-R12 two newer emails are still to go, and once the older ones are noted again there are %q", is)
	}
	// Another email to the same person is another one, too.
	_, now := w.owed()
	for _, one := range now {
		for _, old := range read {
			if one.Mark() == old.Mark() {
				t.Errorf("LCH-R12 two emails are noted under one name: %q", one.Mark())
			}
		}
		w.must(w.LetterSent(one))
	}
	if is, _ := w.owed(); len(is) != 0 {
		t.Errorf("LCH-R12 all went, and these are left: %q", is)
	}
}

// TestNobodyDeletesTheirOwnAccountByAYes: whoever says it runs the service by then, and it was asked for as somebody else did.
func TestNobodyDeletesTheirOwnAccountByAYes(t *testing.T) { // LCH-R12, design E10
	t.Parallel()
	w := newWorld(t)
	eve, mia := w.account("eve"), w.account("mia")
	q, err := w.AskDeletion(service.AskAccount, mia.ID, "Made up.", service.By{Person: eve.ID})
	w.must(err)
	if err := w.DeleteAsked(q.ID, q.ReasonMark(), service.By{Person: mia.ID}); err == nil || errors.Is(err, service.ErrNotFound) {
		t.Errorf("LCH-R12 whoever runs the service says yes to their own account, and is answered %v", err)
	}
	if _, err := w.GetUserByID(mia.ID); err != nil {
		t.Errorf("LCH-R12 the account of whoever runs the service: %v", err)
	}
	if owed, _ := w.owed(); len(owed) > 0 {
		t.Errorf("LCH-R12 nothing was deleted, and these are to be told: %q", owed)
	}
}

// TestAnOnlyOwnersAccountIsNotAskedFor: their organization goes first. One that is being deleted holds nobody up, as
// nobody can ask for it any more.
func TestAnOnlyOwnersAccountIsNotAskedFor(t *testing.T) { // LCH-R12, LCH-R13, PAY-R22, design E11
	t.Parallel()
	w := newWorld(t)
	runs, ada, ben := service.By{Person: w.account("eve").ID, Agent: "agent"}, w.account("ada"), w.account("ben")
	one, two := w.organization("One", ben), w.organization("Two", ada)
	w.joins(one, ben, ada, service.Owner)
	asks := func(what string, want error, end string) {
		t.Helper()
		_, err := w.AskDeletion(service.AskAccount, ada.ID, "Made up.", runs)
		if !errors.Is(err, want) || (err == nil) != (want == nil) {
			t.Errorf("LCH-R12 %s it is %v, want %v", what, err, want)
		}
		var asked int
		w.must(w.DB().QueryRow("SELECT count(*) FROM deletions_asked WHERE about = ?", ada.ID).Scan(&asked))
		if (asked > 0) != (want == nil) {
			t.Errorf("LCH-R12 %s there are %d questions", what, asked)
		}
		var line string
		w.must(w.DB().QueryRow("SELECT did || ' | ' || about || ' | ' || ended FROM service_log ORDER BY rowid DESC LIMIT 1").Scan(&line))
		if want := service.DidAskDelete + " | " + ada.ID + " | " + end; line != want {
			t.Errorf("LCH-R13 %s the log ends with %q, want %q", what, line, want)
		}
		w.now = w.now.Add(time.Minute)
	}
	asks("while there is one that nobody else owns", service.ErrLastOwner, service.EndRefused)
	_, err := w.DB().Exec("UPDATE organizations SET leaving_at = ? WHERE id = ?", "2027-01-01 00:00:00", two)
	w.must(err)
	asks("once that one is being deleted", nil, service.EndDone)
}
