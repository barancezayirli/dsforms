package service_test

import (
	_ "embed"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

//go:embed testdata/phase-2.sql
var phase2 string

// ofPhase2 is a service with the main database that phase 2 left, not opened yet.
func ofPhase2(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, dir: t.TempDir(), now: noon}
	db, err := support.Open(filepath.Join(w.dir, "service.db"))
	w.must(err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, one := range []string{"PRAGMA foreign_keys = OFF", phase2} {
		_, err := db.Exec(one)
		w.must(err)
	}
	return w
}

// named is the id of an organization of that database, by the name that says what it had.
func (w *world) named(name string) (id string) {
	w.t.Helper()
	w.must(w.DB().QueryRow("SELECT id FROM organizations WHERE name = ?", name).Scan(&id))
	return id
}

// TestPlansFromBeforeGetANumber: the 1,000 of the design where they had emails of either kind, and
// 0 where they had none. An exception that named one of the two leaves what the organization
// had. A number that is set later stays at the next start.
func TestPlansFromBeforeGetANumber(t *testing.T) { // PAY-R17, design §2
	t.Parallel()
	const given = 1000
	w := ofPhase2(t)
	had := map[string]int{
		"on both": given, "on messages": given, "on waitlists": given, "on none": 0,
		"both, agreed neither": 0, "both, agreed forms": given, "both, agreed no messages": given,
		"messages, agreed none of them": 0, "none, agreed messages": given,
	}
	for start := range 2 {
		w.Main = w.opened()
		plans, err := w.Plans()
		w.must(err)
		got := map[string]int{}
		for _, p := range plans {
			got[p.ID] = p.Emails
		}
		same(t, "PAY-R17 the plans have", got, map[string]int{"both": given, "messages": given, "waitlists": given, "none": 0})
		for name, want := range had {
			if is := w.inForce(w.named(name)).Emails; is != want {
				t.Errorf("PAY-R17 after start %d the organization %q has %d emails, want %d", start+1, name, is, want)
			}
		}
		w.must(w.Close())
	}

	w.Main = w.opened()
	for id, emails := range map[string]int{"both": 0, "none": 70} {
		w.emails(id, emails)
	}
	w.must(w.EndException(w.named("both, agreed neither")))
	w.must(w.Close())
	w.Main = w.opened()
	for name, want := range map[string]int{"on both": 0, "on none": 70, "on messages": given, "both, agreed neither": 0} {
		if is := w.inForce(w.named(name)).Emails; is != want {
			t.Errorf("PAY-R17 with other numbers set, the next start leaves %q with %d emails, want %d", name, is, want)
		}
	}
}

// TestADatabaseFromBeforeKeepsAllElse: what else a plan and an exception say, who was told of a
// limit, and the rules.
func TestADatabaseFromBeforeKeepsAllElse(t *testing.T) { // PAY-R17, design §2
	t.Parallel()
	w := ofPhase2(t)
	w.Main = w.opened()
	id := w.named("on both")
	same(t, "design §2 a plan is", w.inForce(id), but(planned("Emails for both", 9, 9, 9, 14, 1000, true), from3))
	same(t, "design §2 the exception of another has", w.inForce(w.named("both, agreed forms")).Forms, 12)
	all, err := w.Exceptions()
	w.must(err)
	same(t, "design §2 the exceptions are", len(all), 5)
	owner := w.anOwnerOf(id)
	for _, kind := range []string{service.NearLimit, service.OverLimit} {
		w.must(w.NoteLimit(service.LimitEmail{Organization: id, Month: "2027-03", Kind: kind, Limit: 9}, []string{owner.ID}, false))
	}
	due, err := w.LimitsDue(id, 0)
	w.must(err)
	same(t, "PAY-AC20 an owner who was told of a limit hears of it again", len(due), 0)

	// The new tables know their organizations, and a new plan is refused what it was.
	same(t, "PAY-R17 of its emails there are", len(w.takes(id, 2)), 2)
	w.hasExtra(id, "email", plan.Extra{Emails: 5}, time.Time{})
	same(t, "PAY-AC17 with an extra it has", w.inForce(id).Emails, 1005)
	if _, err := w.SetPlan("both", service.PlanChange{Change: plan.Change{Emails: ptr(-1)}}); err == nil {
		t.Error("PAY-R17 a plan has fewer emails than none")
	}
}

// TestAStartOnADatabaseFromBeforeIsWholeOrNot: where it can't change the one table or the other,
// it either needs not to or fails, with all of it as it was. The next start does the rest.
func TestAStartOnADatabaseFromBeforeIsWholeOrNot(t *testing.T) { // PAY-R17, design §2
	t.Parallel()
	for _, table := range []string{"plans", "exceptions"} {
		t.Run(table, func(t *testing.T) {
			t.Parallel()
			w := ofPhase2(t)
			db, err := support.Open(filepath.Join(w.dir, "service.db"))
			w.must(err)
			defer db.Close()
			w.must(second(db.Exec("CREATE TRIGGER zz_refuses BEFORE UPDATE ON " + table + " BEGIN SELECT RAISE(ABORT, 'zz'); END")))
			if m, err := service.Open(w.dir); err == nil {
				w.must(m.Close())
			} else {
				for _, one := range []string{"plans", "exceptions"} {
					var switches, numbers int
					w.must(db.QueryRow("SELECT count(*) FILTER (WHERE name IN ('notices', 'waitlist_mail')), count(*) FILTER (WHERE name = 'emails') FROM pragma_table_info(?)", one).
						Scan(&switches, &numbers))
					same(t, "design §2 a start that failed leaves of switches and numbers in "+one, [2]int{switches, numbers}, [2]int{2, 0})
				}
				w.must(second(db.Exec("DROP TRIGGER zz_refuses")))
			}
			w.Main = w.opened()
			same(t, "PAY-R17 the next start gives a plan", w.inForce(w.named("on messages")).Emails, 1000)
			same(t, "PAY-R17 the next start gives an exception", w.inForce(w.named("none, agreed messages")).Emails, 1000)
			same(t, "PAY-R17 the next start leaves the forms of an exception", w.inForce(w.named("both, agreed forms")).Forms, 12)
			for _, one := range []string{"plans", "exceptions"} {
				names := columns(t, w.DB(), one)
				if slices.Contains(names, "notices") || slices.Contains(names, "waitlist_mail") || !slices.Contains(names, "emails") {
					t.Errorf("design §2 the columns of %s are %q, want the number in the place of the switches", one, names)
				}
			}
		})
	}
}
