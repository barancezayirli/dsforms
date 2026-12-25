package service_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
)

// What is paid beside a plan adds to it from the next question on (T19 of phase 3). What is
// expected comes from planning/specs/payments.md and planning/designs/phase-3-payments.md, §2
// and E14. Every number is made up.

// TestAnExtraCountsFromTheMomentItIsThere, for the one that has it, until it ends.
func TestAnExtraCountsFromTheMomentItIsThere(t *testing.T) { // PAY-AC17, PAY-R17
	t.Parallel()
	w := newWorld(t)
	w.emails(small, 0) // the first plan has none
	w.emails(big, 50)
	one, other := w.organization("One", w.account("ada")), w.organization("Other", w.account("omar"))
	w.must(w.PutOnPlan(other, big))
	emails := func(what string, first, second int) {
		t.Helper()
		same(t, "PAY-AC17 "+what, [2]int{w.inForce(one).Emails, w.inForce(other).Emails}, [2]int{first, second})
	}
	emails("without an extra", 0, 50)
	hundred := plan.Extra{Emails: 100}
	w.hasExtra(one, "email", hundred, time.Time{})
	emails("with one on the first plan", 100, 50)
	w.hasExtra(other, "email", hundred, time.Time{})
	emails("with the same on a bigger plan", 100, 150)
	w.hasExtra(other, "more of all", plan.Extra{Forms: 1, Users: 2, Messages: 3, Emails: 4}, time.Time{})
	same(t, "PAY-AC17 with two", w.inForce(other), planned("The big one", 31, 42, 53, 14, 154, true))

	last := time.Date(2027, time.April, 1, 0, 0, 0, 0, time.UTC)
	w.hasExtra(other, "email", hundred, last) // stopped, and paid until then
	w.now = last.Add(-time.Second)
	emails("in the last second of one that was stopped", 100, 154)
	w.now = last
	emails("when it is over", 100, 54)
	w.hasExtra(other, "email", hundred, time.Time{})
	emails("when it is there again", 100, 154)

	// The agreement of one organization, and what its plan has without it.
	w.except(other, plan.Change{Emails: ptr(7)}, last, "a friend")
	emails("with an exception", 100, 7)
	agreed, _, err := w.Agreed(other)
	w.must(err)
	same(t, "PAY-AC17 without its exception it has", agreed.Emails, 154)
	w.now = last.AddDate(0, 0, 1)
	emails("the day after the exception", 100, 154)
}

// TestWhoGetsOrLosesAnExtraIsLookedAt: with more messages the waiting ones come in, as with a
// bigger plan. Whoever is not concerned is left.
func TestWhoGetsOrLosesAnExtraIsLookedAt(t *testing.T) { // PAY-AC17, design §1
	t.Parallel()
	w := newWorld(t)
	one, other := w.organization("One", w.account("ada")), w.organization("Other", w.account("omar"))
	looks := func(what string, want ...string) {
		t.Helper()
		all, err := w.ToLookAt()
		w.must(err)
		var got []string
		for _, look := range all {
			got = append(got, look.Organization)
			w.must(w.LookedAt(look))
		}
		same(t, "PAY-AC17 "+what+" to be looked at are", strings.Join(got, " "), strings.Join(want, " "))
	}
	looks("at first")
	adds := plan.Extra{Messages: 5}
	w.hasExtra(one, "more", adds, time.Time{})
	looks("with an extra", one)
	w.hasExtra(one, "more", adds, noon.Add(time.Hour))
	looks("with one that was stopped", one)
	w.hasExtra(other, "another", adds, time.Time{})
	looks("with another's", other)
	w.must(second(w.DB().Exec("UPDATE extras SET messages = 9 WHERE id = 'more'")))
	looks("with a bigger number of it", one)
	w.must(second(w.DB().Exec("DELETE FROM subscription_extras WHERE organization_id = ?", other)))
	looks("with one taken away", other)
	w.emails(small, 40)
	all, err := w.ToLookAt()
	w.must(err)
	same(t, "PAY-AC17 with more emails in the plan of both there are", len(all), 2)
}

// TestAnExtraThatIsBrokenInTheDataIsAnError and never a number that nobody set. The database may
// refuse to be broken like this, which is as good.
func TestAnExtraThatIsBrokenInTheDataIsAnError(t *testing.T) { // PAY-R17
	t.Parallel()
	for _, column := range []string{"forms", "users", "messages", "emails"} {
		for _, to := range []string{"-1", "'many'"} {
			t.Run(column+" "+to, func(t *testing.T) {
				t.Parallel()
				w := newWorld(t)
				one, other := w.organization("One", w.account("ada")), w.organization("Other", w.account("omar"))
				w.hasExtra(one, "more", plan.Extra{Emails: 5}, time.Time{})
				if _, err := w.DB().Exec(fmt.Sprintf("UPDATE extras SET %s = %s", column, to)); err != nil {
					return // the database refuses it
				}
				if p, err := w.InForce(one); err == nil || p != (plan.InForce{}) {
					t.Errorf("PAY-R17 it answers %+v, %v", p, err)
				}
				if _, ok, err := w.TakeEmail(one); ok || err == nil {
					t.Errorf("PAY-R17 it gives an email: %v, %v", ok, err)
				}
				same(t, "PAY-R17 the forms of the one beside it", w.inForce(other).Forms, 3)
			})
		}
	}
}

// TestADeletedOrganizationLeavesNoCount and no extra behind.
func TestADeletedOrganizationLeavesNoCount(t *testing.T) { // PAY-R17, design §2
	t.Parallel()
	w := newWorld(t)
	one, other := w.aSender("One", 5), w.aSender("Other", 5)
	for _, id := range []string{one, other} {
		w.hasExtra(id, "email", plan.Extra{Emails: 2}, time.Time{})
		w.takes(id, 3)
	}
	w.must(second(w.DB().Exec("DELETE FROM organizations WHERE id = ?", one)))
	for _, table := range []string{"emails_used", "subscription_extras"} {
		var mine, all int
		w.must(w.DB().QueryRow("SELECT count(*) FILTER (WHERE organization_id = ?), count(*) FROM "+table, one).Scan(&mine, &all))
		same(t, "design §2 in "+table+" of the one that is gone, and in all", [2]int{mine, all}, [2]int{0, 1})
	}
	same(t, "design §2 the other has", w.inForce(other).Emails, 7)
	if _, _, err := w.TakeEmail(one); err == nil {
		t.Error("PAY-R17 one that is gone has emails left")
	}
	is(t, "PAY-R17 of one that is gone", second(w.Usage(one)), service.ErrNotFound)
}
