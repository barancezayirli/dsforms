package service_test

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/underway"
)

// An organization is suspended and restored, and the log of it (T62 of phase 6). What is expected comes from
// planning/specs/ready-to-launch.md (LCH-R11, LCH-R13, LCH-R14) and planning/designs/phase-6-ready-to-launch.md
// (§2, E9, E13). What follows from a deed at Stripe and by email is in internal/hosted/suspended_*_test.go.

const because = "It sent spam to people who never asked."

// logged are the lines of the log, each as "who: what about, how it ended".
func (w *world) logged() (all []string) {
	w.t.Helper()
	lines, err := w.ServiceLog()
	w.must(err)
	for _, l := range lines {
		all = append(all, fmt.Sprintf("%s/%s: %s %s, %s", l.By.Person, l.By.Agent, l.Did, l.About, l.End))
		if !l.At.Equal(w.now) {
			w.t.Errorf("LCH-R13 a line is said to be of %v, want %v", l.At, w.now)
		}
	}
	return all
}

func (w *world) logIs(item string, want ...string) {
	w.t.Helper()
	if got := w.logged(); !slices.Equal(got, want) {
		w.t.Errorf("%s the log has:\n%s\nwant:\n%s", item, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// deed is one of them, and fails the test unless it did what it is said to do.
func (w *world) deed(item string, changed bool, err error, want bool, is error) {
	w.t.Helper()
	if changed != want || !errors.Is(err, is) || is == nil && err != nil {
		w.t.Errorf("%s it changed something: %v, %v; want %v, %v", item, changed, err, want, is)
	}
}

func TestAnOrganizationIsSuspendedAndRestored(t *testing.T) { // LCH-R11, LCH-R13, design E9
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	id, other := w.organization("Boxworks", ada), w.organization("Greenfield", w.account("omar"))
	is := func(what, id string, want service.Suspension) {
		t.Helper()
		got, err := w.Suspended(id)
		w.must(err)
		if !got.At.Equal(want.At) || got.Why != want.Why {
			t.Errorf("LCH-R11 %s it stands as %+v, want %+v", what, got, want)
		}
	}
	is("at first", id, service.Suspension{})
	agent := service.By{Person: ada.ID, Agent: "client-1"}

	changed, err := w.Suspend(id, because, agent)
	w.deed("LCH-R11 to suspend it", changed, err, true, nil)
	is("suspended", id, service.Suspension{At: w.now, Why: because})
	is("the other one", other, service.Suspension{})
	since := w.now
	w.now = w.now.Add(time.Hour)
	// Twice, with another reason: nothing is told again, so what the customer was told stays.
	changed, err = w.Suspend(id, "Another reason.", service.By{})
	w.deed("E9 to suspend it twice", changed, err, false, nil)
	is("suspended twice", id, service.Suspension{At: since, Why: because})
	w.now = since // as logged reads it
	lines, err := w.ServiceLog()
	w.must(err)
	if len(lines) != 2 || !lines[0].At.Equal(since) || !lines[1].At.Equal(since.Add(time.Hour)) {
		t.Fatalf("E9 the log has %+v, want both with their time", lines)
	}

	w.now = since.Add(time.Hour)
	changed, err = w.Restore(id, service.By{Person: ada.ID})
	w.deed("LCH-R11 to restore it", changed, err, true, nil)
	is("restored", id, service.Suspension{})
	changed, err = w.Restore(id, service.By{Person: ada.ID})
	w.deed("E9 to restore it twice", changed, err, false, nil)
	changed, err = w.Restore(other, service.By{})
	w.deed("E9 to restore one that is open", changed, err, false, nil)
	lines, err = w.ServiceLog()
	w.must(err)
	var ends []string
	for _, l := range lines {
		ends = append(ends, l.Did+" "+l.End)
	}
	if got, want := strings.Join(ends, ", "), "suspend done, suspend already so, restore done, restore already so, restore already so"; got != want {
		t.Errorf("E9 the log has %s, want %s", got, want)
	}
	changed, err = w.Suspend(id, "Once more.", service.By{})
	w.deed("LCH-R11 to suspend it anew", changed, err, true, nil)
	is("suspended anew", id, service.Suspension{At: w.now, Why: "Once more."})
}

// TestADeedOnWhatIsNotThere, or is being deleted, does nothing and has its line. What was typed for an id can be
// anything, such as an address, so the log has only the id of what is here.
func TestADeedOnWhatIsNotThere(t *testing.T) { // LCH-R13, LCH-AC13, design E9, E13
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	going := w.organization("Boxworks", ada)
	w.must(w.DeleteOrganization(going, "Boxworks", ada.ID))
	var want []string
	for _, id := range []string{going, "", "jane@visitor.example", "../service", "zz\n2027-01-01 zz", "'; DROP TABLE service_log; --", strings.Repeat("9", 5000)} {
		changed, err := w.Suspend(id, because, service.By{})
		w.deed(fmt.Sprintf("E9 to suspend %.40q", id), changed, err, false, service.ErrNotFound)
		changed, err = w.Restore(id, service.By{})
		w.deed(fmt.Sprintf("E9 to restore %.40q", id), changed, err, false, service.ErrNotFound)
		if _, err := w.Suspended(id); !errors.Is(err, service.ErrNotFound) {
			t.Errorf("E9 how %.40q stands is said: %v", id, err)
		}
		about := ""
		if id == going {
			about = going
		}
		want = append(want, "/: suspend "+about+", not there", "/: restore "+about+", not there")
	}
	w.logIs("E13", want...)
}

// TestWithoutAReasonNothingIsSuspended: the owners are told it, so there has to be one that can be read.
func TestWithoutAReasonNothingIsSuspended(t *testing.T) { // LCH-R11, LCH-AC13, design E13
	t.Parallel()
	w := newWorld(t)
	id := w.organization("Boxworks", w.account("ada"))
	for _, why := range []string{"", "  \t\r\n ", "\u200b\u2060", "\u202e"} {
		if changed, err := w.Suspend(id, why, service.By{}); changed || err == nil || errors.Is(err, service.ErrNotFound) {
			t.Errorf("LCH-R11 with the reason %q it is suspended: %v, %v", why, changed, err)
		}
	}
	if got, err := w.Suspended(id); err != nil || !got.At.IsZero() {
		t.Errorf("LCH-R11 it stands as %+v, %v, want open", got, err)
	}
	line := "/: suspend " + id + ", refused"
	w.logIs("E13", line, line, line, line)
}

// TestTwoSuspendItAtTheSameMoment, from two programs: one of them does, and the log has both.
func TestTwoSuspendItAtTheSameMoment(t *testing.T) { // LCH-R11, design E9
	t.Parallel()
	w := newWorld(t)
	id := w.organization("Boxworks", w.account("ada"))
	both := func(do func(m *service.Main, n int) (bool, error)) (did int) {
		t.Helper()
		programs := []*service.Main{w.Main, w.opened()}
		changed, errs := make([]bool, len(programs)), make([]error, len(programs))
		var all sync.WaitGroup
		begin := make(chan struct{})
		for n, m := range programs {
			all.Go(func() { <-begin; changed[n], errs[n] = do(m, n) })
		}
		close(begin)
		all.Wait()
		w.must(errors.Join(errs...))
		for _, one := range changed {
			if one {
				did++
			}
		}
		return did
	}
	reasons := []string{"The one.", "The other."}
	if did := both(func(m *service.Main, n int) (bool, error) { return m.Suspend(id, reasons[n], service.By{}) }); did != 1 {
		t.Errorf("E9 %d of two suspended it, want one", did)
	}
	if is, err := w.Suspended(id); err != nil || !slices.Contains(reasons, is.Why) || is.At.IsZero() {
		t.Errorf("E9 it stands as %+v, %v", is, err)
	}
	if did := both(func(m *service.Main, _ int) (bool, error) { return m.Restore(id, service.By{}) }); did != 1 {
		t.Errorf("E9 %d of two restored it, want one", did)
	}
	got := w.logged()
	slices.Sort(got[:min(2, len(got))])
	slices.Sort(got[min(2, len(got)):])
	of := "/: %s " + id + ", %s"
	want := []string{fmt.Sprintf(of, "suspend", "already so"), fmt.Sprintf(of, "suspend", "done"), fmt.Sprintf(of, "restore", "already so"), fmt.Sprintf(of, "restore", "done")}
	if !slices.Equal(got, want) {
		t.Errorf("E9 the log has %q, want %q", got, want)
	}
}

// TestADeedIsThereWithItsLineOrNot: whichever table refuses its write, nothing of the deed is there. Every other
// place where one write can stop is TestAWriteOfTheMainDatabaseIsThereWholeOrNotAtAll.
func TestADeedIsThereWithItsLineOrNot(t *testing.T) { // LCH-R13
	t.Parallel()
	for _, refuses := range []string{"INSERT ON service_log", "UPDATE ON organizations"} {
		w := newWorld(t)
		id := w.organization("Boxworks", w.account("ada"))
		stands := func() string {
			is, err := w.Suspended(id)
			w.must(err)
			return fmt.Sprint(is, w.logged())
		}
		does := map[string]func() (bool, error){
			"to suspend it": func() (bool, error) { return w.Suspend(id, because, service.By{}) },
			"to restore it": func() (bool, error) { return w.Restore(id, service.By{}) },
		}
		for _, what := range []string{"to suspend it", "to restore it"} {
			before := stands()
			w.exec("CREATE TRIGGER zz_no BEFORE " + refuses + " BEGIN SELECT RAISE(ABORT, 'zz-no'); END")
			if changed, err := does[what](); changed || err == nil {
				t.Errorf("LCH-R13 %s where %s is refused changed something: %v, %v", what, refuses, changed, err)
			}
			w.exec("DROP TRIGGER zz_no")
			if after := stands(); after != before {
				t.Errorf("LCH-R13 %s where %s is refused leaves %s, want %s", what, refuses, after, before)
			}
			changed, err := does[what]()
			w.deed("LCH-R13 "+what+" afterwards", changed, err, true, nil)
		}
	}
}

func (w *world) exec(statement string, args ...any) {
	w.t.Helper()
	if _, err := w.DB().Exec(statement, args...); err != nil {
		w.t.Fatalf("%s: %v", statement, err)
	}
}

// TestTheLogIsOnlyAddedTo, by whatever means, and what it says outlives what it is about.
func TestTheLogIsOnlyAddedTo(t *testing.T) { // LCH-R13, LCH-AC13, design §2, E13
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	id := w.organization("Boxworks", ada)
	for range 2 {
		_, err := w.Suspend(id, because, service.By{Person: ada.ID, Agent: "client-1"})
		w.must(err)
	}
	before := w.logged()
	if len(before) != 2 {
		t.Fatalf("the log has %q, so this tests nothing", before)
	}
	for _, statement := range []string{"DELETE FROM service_log", "DELETE FROM service_log WHERE rowid = 1", "UPDATE service_log SET rowid = rowid + 7"} {
		if _, err := w.DB().Exec(statement); err == nil {
			t.Errorf("LCH-R13 the log takes %q", statement)
		}
	}
	for _, column := range w.columns("service_log") {
		if _, err := w.DB().Exec("UPDATE service_log SET " + column + " = " + column); err == nil {
			t.Errorf("LCH-R13 the log lets %s be changed", column)
		}
	}
	w.logIs("LCH-R13 after that", before...)

	_, err := w.Restore(id, service.By{})
	w.must(err)
	w.must(w.DeleteOrganization(id, "Boxworks", ada.ID))
	w.must(w.OrganizationGone(id))
	w.logIs("LCH-R13 once the organization is gone", append(before, "/: restore "+id+", done")...)
}

func (w *world) columns(table string) (all []string) {
	w.t.Helper()
	rows, err := w.DB().Query("SELECT name FROM pragma_table_info(?)", table)
	w.must(err)
	defer rows.Close()
	for rows.Next() {
		var name string
		w.must(rows.Scan(&name))
		all = append(all, name)
	}
	w.must(rows.Err())
	return all
}

// TestTheLogHoldsNobodysWords: no name, no address and no reason is in any of its columns.
func TestTheLogHoldsNobodysWords(t *testing.T) { // LCH-R13, LCH-AC13, design §2
	t.Parallel()
	w := newWorld(t)
	ada := w.account("zz-ada")
	id := w.organization("zz-Boxworks", ada)
	_, err := w.Suspend(id, "zz-reason of zz-ada@x.example", service.By{Person: ada.ID})
	w.must(err)
	_, err = w.Suspend("zz-nobody@x.example", "zz-reason", service.By{})
	if !errors.Is(err, service.ErrNotFound) {
		t.Errorf("E9 one that is not there is %v", err)
	}
	_, err = w.Suspend(id, "zz-again", service.By{})
	w.must(err)
	_, err = w.Restore(id, service.By{})
	w.must(err)
	columns := w.columns("service_log")
	if len(columns) < 5 {
		t.Fatalf("the log has the columns %q, so this looks at the wrong table", columns)
	}
	for _, column := range columns {
		var said sql.NullString
		w.must(w.DB().QueryRow("SELECT group_concat(CAST(" + column + " AS TEXT), ' ') FROM service_log").Scan(&said))
		if strings.Contains(strings.ToLower(said.String), "zz-") || strings.Contains(said.String, "@") {
			t.Errorf("LCH-AC13 the log has in %s: %s", column, said.String)
		}
	}
}

// TestADatabaseFromBeforeHasNobodySuspended, and goes back to the version before, which writes its rows as it did.
func TestADatabaseFromBeforeHasNobodySuspended(t *testing.T) { // LCH-R14, design §2
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	id := w.organization("Boxworks", ada)
	has := func(when string) {
		t.Helper()
		if got := w.columns("organizations"); !slices.Contains(got, "suspended_at") || !slices.Contains(got, "suspended_why") {
			t.Fatalf("design §2 %s an organization has the columns %q", when, got)
		}
		if got := w.columns("service_log"); len(got) == 0 {
			t.Fatalf("design §2 %s there is no log", when)
		}
	}
	has("made new")
	// As a database of the version before is: what is new is not there, with whatever rule goes by it.
	rules, err := w.DB().Query("SELECT name FROM sqlite_master WHERE type = 'trigger' AND (sql LIKE '%suspended_%' OR sql LIKE '%service_log%')")
	w.must(err)
	var names []string
	for rules.Next() {
		var name string
		w.must(rules.Scan(&name))
		names = append(names, name)
	}
	w.must(errors.Join(rules.Err(), rules.Close()))
	for _, name := range names {
		w.exec("DROP TRIGGER " + name)
	}
	w.exec("DROP TABLE service_log")
	w.exec("ALTER TABLE organizations DROP COLUMN suspended_at")
	w.exec("ALTER TABLE organizations DROP COLUMN suspended_why")

	for _, start := range []string{"after the update", "after one more start"} {
		w.Main = w.opened()
		w.Work = new(underway.Work)
		has(start)
		if is, err := w.Suspended(id); err != nil || !is.At.IsZero() || is.Why != "" {
			t.Errorf("LCH-R14 %s it stands as %+v, %v, want open", start, is, err)
		}
		w.logIs("LCH-R13 " + start)
	}
	// The version before knows none of it, and makes organizations with the columns that it knows.
	w.exec("INSERT INTO organizations (id, name, plan, made_by, made_at, to_make) VALUES ('zz-old', 'Old', ?, ?, ?, 0)", big, "zz-somebody", noon)
	w.exec("UPDATE organizations SET name = 'Older' WHERE id = 'zz-old'")
	if is, err := w.Suspended("zz-old"); err != nil || !is.At.IsZero() {
		t.Errorf("design §2 one that the version before made stands as %+v, %v", is, err)
	}
}

// suspended has an organization be so.
func (w *world) suspended(id string) {
	w.t.Helper()
	changed, err := w.Suspend(id, "It sent spam.", service.By{})
	w.must(err)
	if !changed {
		w.t.Fatal("LCH-R11 it is not suspended")
	}
}

// TestWhoDeletesASuspendedOrganization: an owner, with its name typed, and nobody else. Its lines stay in the log with
// its number alone.
func TestWhoDeletesASuspendedOrganization(t *testing.T) { // LCH-R13, LCH-R14, PAY-AC36
	t.Parallel()
	w, id := soldWorld(t)
	by, err := w.GetUserByID(w.anOwner(id, ""))
	w.must(err)
	owner := by.ID
	w.standsAs(id, w.paid("small"))
	w.suspended(id)
	for name, role := range map[string]service.Role{"zz-admin": service.Admin, "zz-member": service.Member, "zz-nobody": ""} {
		who := w.account(name)
		if role != "" {
			w.joins(id, by, who, role)
		}
		is(t, "PAY-AC36 by "+name, w.DeleteOrganization(id, "One", who.ID), service.ErrMayNot)
	}
	is(t, "PAY-AC36 with another name", w.DeleteOrganization(id, "Two", owner), service.ErrOtherName)
	_, err = w.Suspended(id)
	is(t, "LCH-R14 refused, it is there", err, nil)
	is(t, "LCH-R14 by its owner", w.DeleteOrganization(id, "One", owner), nil)
	w.must(w.OrganizationGone(id))
	lines, err := w.ServiceLog()
	w.must(err)
	if len(lines) != 1 || lines[0].About != id || lines[0].Did != service.DidSuspend || lines[0].End != service.EndDone {
		t.Errorf("LCH-R13 once it is gone the log has %+v, want the one line of its suspension", lines)
	}
}
