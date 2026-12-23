package hosted_test

import (
	"database/sql/driver"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"modernc.org/sqlite"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What an organization's pages show of its limits is tested in the root package
// (hosted_limits_test.go and the files beside it). Here is what only a moment shows.

// whileRead is done once, while a tally is read: SQL calls it for the row, so that whoever
// reads has the numbers from before it.
var whileRead atomic.Pointer[func()]

func init() {
	sqlite.MustRegisterScalarFunction("zz_while_read", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if do := whileRead.Swap(nil); do != nil {
			(*do)()
		}
		return args[0], nil
	})
}

// TestWhatIsCountedWhileTheTallyIsReadIsCopiedToo: the copy that is under way has the number
// from before, so another has to follow it.
func TestWhatIsCountedWhileTheTallyIsReadIsCopiedToo(t *testing.T) { // ORG-R12, E4
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	main, err := service.Open(dir)
	must(err)
	defer main.Close()
	name, n, yes := "The first one", 9, true
	_, err = main.SetPlan("first", service.PlanChange{Name: &name, First: true, Change: plan.Change{Forms: &n, Users: &n,
		Messages: &n, HeldDays: &n, Notices: &yes, WaitlistMail: &yes, Agents: &yes}})
	must(err)
	ada, err := main.CreateAccount("ada@people.example", "a long passphrase", "2027-01")
	must(err)
	acme, err := main.CreateOrganization("Acme", ada.ID)
	must(err)
	s, err := store.OpenWork(filepath.Join(dir, "own.db"))
	must(err)
	defer s.Close()

	now := time.Now()
	month := plan.Month(now)
	for _, statement := range []string{
		"INSERT INTO tally (month, accepted, held) VALUES ('" + month + "', 1, 0)",
		"ALTER TABLE tally RENAME TO zz_tally",
		"CREATE VIEW tally AS SELECT month, accepted, zz_while_read(held) AS held FROM zz_tally",
	} {
		_, err := s.DB().Exec(statement)
		must(err)
	}
	work := new(underway.Work)
	limits := hosted.NewLimits(main, acme.ID, s, work, func() time.Time { return now })
	another := func() {
		if _, err := s.DB().Exec("UPDATE zz_tally SET accepted = 2"); err != nil {
			t.Error(err)
		}
		limits.Counted()
	}
	whileRead.Store(&another)
	limits.Counted()
	if err := support.Until("the copies to be made", func() (bool, string, error) { return work.Idle(), "one is under way", nil }); err != nil {
		t.Fatal(err)
	}
	if whileRead.Load() != nil {
		t.Fatal("nobody read the tally, so this tests nothing")
	}
	got, err := main.Tally(acme.ID, month)
	must(err)
	if want := (service.Tally{Accepted: 2}); got != want {
		t.Errorf("E4 one was counted while the copy was made, and the service has %+v, want %+v", got, want)
	}
}
