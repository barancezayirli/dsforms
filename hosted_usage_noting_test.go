package main

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/usage/usagetest"
)

// The note of a first message is written behind the answer (T69 of phase 6; LCH-R6, E15, E16): what the messages find that come
// meanwhile, and after a note that failed.

// fromBefore has the main database forget what it noted for the count, as of accounts and organizations from before it.
func (c *counting) fromBefore() {
	c.t.Helper()
	c.panelForgets()
	for _, table := range []string{"counted_accounts", "counted_organizations"} {
		_, err := c.main.DB().Exec("DELETE FROM " + table)
		c.must(err)
	}
}

// TestMessagesThatComeWhileTheFirstIsNotedLeaveItAlone: of an organization from before, a second one finds the first in the inbox and
// would say that there were messages all along. Each organization has a first one of its own under way.
func TestMessagesThatComeWhileTheFirstIsNotedLeaveItAlone(t *testing.T) { // LCH-R6, E15, E16
	t.Parallel()
	c := thatCounts(t)
	var forms []string
	for n := range 3 {
		forms = append(forms, c.makesForm(c.comesIn(c.someone(), fmt.Sprintf("olive-%d@people.example", n)), "Quotes"))
	}
	c.fromBefore()
	for _, as := range []string{"CREATE TABLE zz_notes (id TEXT)", "CREATE TRIGGER zz_i AFTER INSERT ON counted_organizations BEGIN INSERT INTO zz_notes VALUES (NEW.organization_id); END",
		"CREATE TRIGGER zz_u AFTER UPDATE ON counted_organizations BEGIN INSERT INTO zz_notes VALUES (NEW.organization_id); END"} {
		_, err := c.main.DB().Exec(as)
		c.must(err)
	}
	letGo := dbfail.HoldTurn(t, filepath.Join(c.dir, "service.db"))
	for n := range 4 { // the second is there while the first has no note yet, and so are the others
		for i, form := range forms {
			c.isWritten(form, 10*n+i)
		}
	}
	letGo()
	c.areTold("LCH-R6", "once the turn is free", firstOne, firstOne, firstOne)
	// Which of two notes is written first is chance, so there may be no second one.
	if n := value(t, c.main.DB(), "SELECT count(*) FROM zz_notes"); n != "3" {
		t.Errorf("E15 for the first messages of three organizations there are %s notes, want one for each", n)
	}
	for i, form := range forms {
		c.isWritten(form, 100+i)
	}
	haveThreeNumbers(t, c.areTold("LCH-R6", "with later ones", firstOne, firstOne, firstOne))
}

func haveThreeNumbers(t *testing.T, all []usagetest.Came) {
	t.Helper()
	numbers := map[string]bool{}
	for _, one := range all {
		numbers[one.Number] = true
	}
	if len(numbers) != 3 {
		t.Errorf("E15 three organizations of three people have %d numbers", len(numbers))
	}
}

// TestAFirstMessageThatCouldNotBeNotedIsAskedAboutAgain with the next one, without a start in between: nobody was told yet.
func TestAFirstMessageThatCouldNotBeNotedIsAskedAboutAgain(t *testing.T) { // LCH-R6, E15, E16
	t.Parallel()
	c := thatCounts(t)
	form := c.makesForm(c.comesIn(c.someone(), olive), "Quotes")
	c.panelForgets()
	breaks := func(as string) {
		_, err := c.main.DB().Exec(as)
		c.must(err)
	}
	breaks("CREATE TRIGGER zz_count BEFORE UPDATE ON counted_organizations BEGIN SELECT RAISE(ABORT, 'zz-count'); END")
	c.isWritten(form, 1)
	c.areTold("E16", "with a note that failed")
	breaks("DROP TRIGGER zz_count")
	c.isWritten(form, 2)
	c.areTold("E15", "with the next message", firstOne)
	c.isWritten(form, 3)
	c.areTold("LCH-R6", "with one more", firstOne)
}
