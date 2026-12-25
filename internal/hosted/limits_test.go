package hosted_test

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"modernc.org/sqlite"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What holds an organization to its plan, asked of the package alone. What its pages show of
// that, and what a visitor is told, is tested in the root package (hosted_limits_test.go and
// the files beside it).

// limited is an organization with a plan of made up numbers, each another one.
type limited struct {
	t    *testing.T
	main *service.Main
	own  *store.Store
	id   string
	dir  string
	// service is the work of the whole service, and work the part of it that is the
	// organization's, which can't be closed while any of it is under way.
	service *underway.Work
	work    *underway.Work
	now     time.Time
	limits  *hosted.Limits
}

const (
	planForms, planMessages, planDays = 1, 9, 4
	usualDays                         = 30 // of an install
)

func newLimited(t *testing.T) *limited {
	t.Helper()
	dir := t.TempDir()
	l := &limited{t: t, dir: dir, service: new(underway.Work), now: time.Now()}
	l.work = l.service.Part()
	var err error
	l.main, err = service.Open(dir)
	l.must(err)
	l.main.Work = l.service
	t.Cleanup(func() { _ = l.main.Close() })
	name := "The first one"
	_, err = l.main.SetPlan("first", service.PlanChange{Name: &name, First: true, Change: hosted.AllOn(planForms, 3, planMessages, planDays)})
	l.must(err)
	ada, err := l.main.CreateAccount("ada@people.example", "a long passphrase", "2027-01")
	l.must(err)
	acme, err := l.main.CreateOrganization("Acme", ada.ID)
	l.must(err)
	l.id = acme.ID
	l.own, err = store.OpenWork(filepath.Join(dir, "own.db"))
	l.must(err)
	t.Cleanup(func() { _ = l.own.Close() })
	l.limits = hosted.NewLimits(l.main, l.id, l.own, l.work, func() time.Time { return l.now })
	return l
}

func (l *limited) must(err error) {
	l.t.Helper()
	if err != nil {
		l.t.Fatal(err)
	}
}

// exec changes the organization's own database.
func (l *limited) exec(statement string, args ...any) {
	l.t.Helper()
	_, err := l.own.DB().Exec(statement, args...)
	l.must(err)
}

// copiedTally is what the service has of a month.
func (l *limited) copiedTally(month string) service.Tally { return l.copiedTallyOf(l.id, month) }

// copiedTallyOf is that of any organization.
func (l *limited) copiedTallyOf(organization, month string) service.Tally {
	l.t.Helper()
	accepted, held, err := support.Tally(l.main.DB(), organization, month)
	l.must(err)
	return service.Tally{Accepted: accepted, Held: held}
}

// settled waits until every copy that was begun is made.
func (l *limited) settled() {
	l.t.Helper()
	l.must(support.Until("the copies to be made", func() (bool, string, error) { return l.service.Idle(), "one is under way", nil }))
}

// has is every address of the organization that counts, in the order of the alphabet.
func (l *limited) has() string {
	l.t.Helper()
	all, err := l.main.Addresses(l.id)
	l.must(err)
	var ids []string
	for _, a := range all {
		ids = append(ids, string(a.Of)+" "+a.ID)
	}
	slices.Sort(ids)
	return strings.Join(ids, ", ")
}

func (l *limited) hasOnly(when, want string) {
	l.t.Helper()
	if got := l.has(); got != want {
		l.t.Errorf("%s the addresses of the organization are %q, want %q", when, got, want)
	}
}

// makes makes a form, which has to go well.
func (l *limited) makes(id string) {
	l.t.Helper()
	l.must(l.limits.Make(false, id, func() error { return nil }))
}

// allows is what its limits say now.
func (l *limited) allows(when string, messages, days int) {
	l.t.Helper()
	if got, want := l.limits.Allowance(), store.Allow(l.now, messages, messages, days); got != want {
		l.t.Errorf("%s the allowance is %+v, want %+v", when, got, want)
	}
	if got, ok := l.limits.HeldDays(usualDays); got != days || !ok {
		l.t.Errorf("%s a held message is kept for %d days, %v, want %d", when, got, ok, days)
	}
}

func TestThePlanIsAskedAtEachQuestion(t *testing.T) { // ORG-AC16, ORG-AC17, ORG-AC21, ORG-R10
	t.Parallel()
	l := newLimited(t)
	l.allows("at first", planMessages, planDays)
	messages, days := 5, 7
	_, err := l.main.SetPlan("first", service.PlanChange{Change: plan.Change{Messages: &messages}})
	l.must(err)
	l.allows("with a smaller plan", messages, planDays)
	l.must(l.main.SetException(service.Exception{Organization: l.id, Why: "zz", Exception: plan.Exception{Change: plan.Change{HeldDays: &days}, LastDay: l.now.AddDate(0, 0, 9)}}))
	l.allows("with an exception", messages, days)
	l.must(l.main.EndException(l.id))
	l.now = l.now.AddDate(0, 1, 0)
	l.allows("a month later", messages, planDays)
}

// TestAPlanThatCanNotBeReadLetsNothingIn: nor is the usual time of an install given in place
// of the plan's.
func TestAPlanThatCanNotBeReadLetsNothingIn(t *testing.T) { // ORG-AC19, ORG-AC21, E15
	t.Parallel()
	l := newLimited(t)
	shut := func(when string, limits *hosted.Limits) {
		t.Helper()
		if got := limits.Allowance(); !got.Unread() {
			t.Errorf("E15 %s the allowance is %+v, want the one that lets nothing in", when, got)
		}
		if days, ok := limits.HeldDays(usualDays); ok || days == usualDays {
			t.Errorf("E15 %s a held message is said to be kept for %d days, %v", when, days, ok)
		}
	}
	asked := dbfail.Watch(t, l.main.DB()).During(func(int) bool { return true }, func() { shut("with a database that can't be read", l.limits) })
	if asked != 2 {
		t.Errorf("the main database was asked %d times for two questions", asked)
	}
	shut("for an organization that never was", hosted.NewLimits(l.main, "zz-none", l.own, l.work, nil))
	l.allows("once it can be read again", planMessages, planDays)
}

// TestLimitsThatNobodyMadeLetNothingIn: such a program may stop at the question, and it never
// takes a message in, keeps one for as long as an install, or makes a form.
func TestLimitsThatNobodyMadeLetNothingIn(t *testing.T) { // ORG-AC19, ORG-AC29, E15
	t.Parallel()
	for what, limits := range map[string]*hosted.Limits{"nil": nil, "the zero value": {}} {
		for question, letsIn := range map[string]func() bool{
			"Allowance": func() bool { return !limits.Allowance().Unread() },
			"HeldDays":  func() bool { _, ok := limits.HeldDays(usualDays); return ok },
			"Make": func() (made bool) {
				defer func() { _ = recover() }()
				_ = limits.Make(false, "f1", func() error { made = true; return nil })
				return made
			},
		} {
			func() {
				defer func() { _ = recover() }()
				if letsIn() {
					t.Errorf("E15 %s of limits: %s lets something in", what, question)
				}
			}()
		}
	}
}

// TestAnAddressIsThereBeforeWhatItLeadsTo: a crash in between leaves an address without a
// form, never a form that no visitor can reach.
func TestAnAddressIsThereBeforeWhatItLeadsTo(t *testing.T) { // ORG-AC19, ORG-AC18
	t.Parallel()
	l := newLimited(t)
	for _, one := range []struct {
		waitlist bool
		id, has  string
	}{{false, "f1", "form f1"}, {true, "w1", "form f1, waitlist w1"}} {
		written := false
		l.must(l.limits.Make(one.waitlist, one.id, func() error {
			written = true
			l.hasOnly("while "+one.id+" is written", one.has)
			return nil
		}))
		if !written {
			t.Errorf("%s was not made", one.id)
		}
		l.hasOnly("with "+one.id, one.has)
		if whose, err := l.main.OrganizationAt(one.id); whose != l.id || err != nil {
			t.Errorf("%s leads to the organization %q, %v, want %q", one.id, whose, err, l.id)
		}
	}
}

func TestAFormOverThePlanIsNotMade(t *testing.T) { // ORG-AC18
	t.Parallel()
	l := newLimited(t)
	l.makes("f1")
	written := false
	write := func() error { written = true; return nil }
	err := l.limits.Make(false, "f2", write)
	want := plan.Room{Limit: plan.Forms, Used: planForms, Of: planForms}
	if full := (*plan.FullError)(nil); !errors.As(err, &full) || full.Room != want {
		t.Errorf("ORG-AC18 one more form than the plan has is answered %v, want that it is full: %+v", err, want)
	}
	if written {
		t.Error("ORG-AC18 it is made all the same")
	}
	l.hasOnly("ORG-AC18 after it", "form f1")
	if err := l.limits.Make(true, "w1", write); err != nil || !written {
		t.Errorf("a waitlist, which no plan counts, is answered %v, made: %v", err, written)
	}
}

// TestOfManyFormsForOnePlaceOneIsMade, on a page and by an agent at the same moment.
func TestOfManyFormsForOnePlaceOneIsMade(t *testing.T) { // ORG-AC18
	t.Parallel()
	l := newLimited(t)
	const many = 8
	written := support.Shut()
	var refused atomic.Int32
	made, err := written.Rush(many, func(n int) {
		err := l.limits.Make(false, string(rune('a'+n)), func() error { written.Pass(); return nil })
		if full := (*plan.FullError)(nil); errors.As(err, &full) {
			refused.Add(1)
		} else if err != nil {
			t.Errorf("form %d: %v", n, err)
		}
	})
	l.must(err)
	if made != planForms || int(refused.Load()) != many-planForms {
		t.Errorf("ORG-AC18 of %d at once %d are made and %d refused, want %d and the others", many, made, refused.Load(), planForms)
	}
}

var errNotDone = errors.New("the disk is full")

// TestAFormThatIsThereKeepsItsAddress: the organization was put back from a copy between a delete
// and the note of it, or an error came after a form was made. No visitor would reach it any more.
func TestAFormThatIsThereKeepsItsAddress(t *testing.T) { // ORG-AC31, ORG-AC19
	t.Parallel()
	l := newLimited(t)
	makes := func(waitlist bool, id string) error {
		if waitlist {
			return l.own.CreateWaitlist(store.Waitlist{ID: id, Name: "zz"})
		}
		return l.own.CreateForm(store.Form{ID: id, Name: "zz"})
	}
	own := dbfail.Watch(t, l.own.DB())
	deletes := func(waitlist bool, id string) error {
		if waitlist {
			return l.own.DeleteWaitlist(id)
		}
		return l.own.DeleteForm(id)
	}
	for _, one := range []struct {
		waitlist bool
		id, has  string
	}{{false, "f1", "form f1"}, {true, "w1", "waitlist w1"}} {
		l.must(l.limits.Make(one.waitlist, one.id, func() error { return makes(one.waitlist, one.id) }))
		l.must(l.limits.Delete(one.id, func() error { return errors.Join(deletes(one.waitlist, one.id), makes(one.waitlist, one.id)) }))
		l.hasOnly("ORG-AC31 deleted, and there again before it was noted,", one.has)

		// Whether it is still there can't be asked: then nothing is taken from it.
		asked := own.During(func(int) bool { return true }, func() { l.must(l.limits.Delete(one.id, func() error { return nil })) })
		if asked == 0 {
			t.Errorf("ORG-AC31 whether %s is there again was not asked", one.id)
		}
		l.hasOnly("ORG-AC31 where it can't be asked whether it is there", one.has)

		l.must(l.limits.Delete(one.id, func() error { return deletes(one.waitlist, one.id) }))
		l.hasOnly("deleted for good", "")
		if err := l.limits.Make(one.waitlist, one.id+"-2", func() error { return errors.Join(makes(one.waitlist, one.id+"-2"), errNotDone) }); !errors.Is(err, errNotDone) {
			t.Errorf("an error after %s was made is answered %v", one.id, err)
		}
		l.hasOnly("ORG-AC19 made, and with an error after it,", one.has+"-2")
		l.must(l.limits.Delete(one.id+"-2", func() error { return deletes(one.waitlist, one.id+"-2") }))
	}
}

func TestAFormThatCanNotBeMadeGivesItsPlaceBack(t *testing.T) { // ORG-AC18, ORG-AC19
	t.Parallel()
	l := newLimited(t)
	fails := func() error { return errNotDone }
	if err := l.limits.Make(false, "f1", fails); !errors.Is(err, errNotDone) {
		t.Errorf("a form that can't be made is answered %v, want %v", err, errNotDone)
	}
	l.hasOnly("after a form that can't be made", "")
	l.makes("f2") // the only place there is
	l.must(l.limits.Delete("f2", func() error { return nil }))

	// The address is a write of its own, and so is taking it back, which now fails too.
	asked := dbfail.Watch(t, l.main.DB()).During(func(n int) bool { return n > 1 }, func() {
		if err := l.limits.Make(false, "f3", fails); !errors.Is(err, errNotDone) || !strings.Contains(err.Error(), dbfail.Word) {
			t.Errorf("a form that can't be made, nor its address taken back, is answered %v, want both reasons", err)
		}
	})
	if asked != 2 {
		t.Errorf("the main database was asked %d times, want 2", asked)
	}
	l.hasOnly("until the address can be taken back", "form f3")
}

func TestWithoutAnAddressNothingIsMade(t *testing.T) { // ORG-AC19, E15
	t.Parallel()
	l := newLimited(t)
	dbfail.Watch(t, l.main.DB()).During(func(int) bool { return true }, func() {
		for id, waitlist := range map[string]bool{"f1": false, "w1": true} {
			err := l.limits.Make(waitlist, id, func() error { t.Errorf("%s was made, and no visitor can reach it", id); return nil })
			if err == nil {
				t.Errorf("%s has no address and nobody is told", id)
			}
		}
	})
	l.hasOnly("afterwards", "")
}

// TestADeletedFormGivesItsPlaceBack: its address goes after it, stays the organization's, and
// is no other form's.
func TestADeletedFormGivesItsPlaceBack(t *testing.T) { // ORG-AC18, ORG-AC19
	t.Parallel()
	l := newLimited(t)
	l.makes("f1")
	l.must(l.limits.Delete("f1", func() error { l.hasOnly("while the form is deleted", "form f1"); return nil }))
	l.hasOnly("without the form", "")
	if whose, err := l.main.OrganizationAt("f1"); whose != l.id || err != nil {
		t.Errorf("the address of a deleted form is that of %q, %v, want %q", whose, err, l.id)
	}
	if err := l.limits.Make(false, "f1", func() error { return nil }); !errors.Is(err, service.ErrAddressTaken) {
		t.Errorf("another form at that address is answered %v, want %v", err, service.ErrAddressTaken)
	}
	l.makes("f2")
}

func TestWhatWasNotDeletedKeepsItsAddress(t *testing.T) { // ORG-AC18, ORG-AC9, E1
	t.Parallel()
	l := newLimited(t)
	l.makes("f1")
	if err := l.limits.Delete("f1", func() error { return errNotDone }); !errors.Is(err, errNotDone) {
		t.Errorf("a form that can't be deleted is answered %v, want %v", err, errNotDone)
	}
	l.hasOnly("with a form that can't be deleted", "form f1")

	ben, err := l.main.CreateAccount("ben@people.example", "a long passphrase", "2027-01")
	l.must(err)
	other, err := l.main.CreateOrganization("Other", ben.ID)
	l.must(err)
	l.must(hosted.NewLimits(l.main, other.ID, l.own, l.work, nil).Delete("f1", func() error { return nil }))
	l.hasOnly("E1 after another organization deleted what has this id there", "form f1")
}

// TestWhatWasDeletedIsDeletedThoughItsAddressStays: nobody is told that it is still there. It
// counts toward the plan until the address is taken back.
func TestWhatWasDeletedIsDeletedThoughItsAddressStays(t *testing.T) { // ORG-AC18, E4
	t.Parallel()
	l := newLimited(t)
	l.makes("f1")
	deleted := false
	asked := dbfail.Watch(t, l.main.DB()).During(func(int) bool { return true }, func() {
		if err := l.limits.Delete("f1", func() error { deleted = true; return nil }); err != nil {
			t.Errorf("a form that was deleted is answered %v", err)
		}
	})
	if !deleted || asked != 1 {
		t.Errorf("the form was deleted: %v; its address was asked for %d times, want once", deleted, asked)
	}
	l.hasOnly("while it can't be noted", "form f1")
}

// TestACopyThatFailsComesWithTheNext: the whole month is copied, as the organization counted it.
func TestACopyThatFailsComesWithTheNext(t *testing.T) { // ORG-AC19, ORG-R12, E4
	t.Parallel()
	l := newLimited(t)
	month := plan.Month(l.now)
	l.exec("INSERT INTO tally (month, accepted, held) VALUES (?, 2, 1), ('2001-01', 7, 7)", month)
	copied := func(when string, want service.Tally) {
		t.Helper()
		got := l.copiedTally(month)
		if got != want {
			t.Errorf("E4 %s the service has %+v, want %+v", when, got, want)
		}
	}
	for whose, db := range map[string]*dbfail.Queries{"the main database": dbfail.Watch(t, l.main.DB()), "its own": dbfail.Watch(t, l.own.DB())} {
		if asked := db.During(func(int) bool { return true }, func() { l.limits.Counted(); l.settled() }); asked != 1 {
			t.Errorf("%s was asked %d times, want once", whose, asked)
		}
		copied("while "+whose+" can't be reached", service.Tally{})
	}
	l.exec("UPDATE tally SET accepted = 3 WHERE month = ?", month)
	l.limits.Counted()
	l.settled()
	copied("after the next message", service.Tally{Accepted: 3, Held: 1})
	if old := l.copiedTally("2001-01"); old != (service.Tally{}) {
		t.Errorf("of a month that is over it has %+v", old)
	}
}

// TestLimitsWithoutAClockGoByTheComputers, as the service makes them.
func TestLimitsWithoutAClockGoByTheComputers(t *testing.T) { // ORG-R12
	t.Parallel()
	l := newLimited(t)
	months := []string{plan.Month(l.now), plan.Month(l.now.Add(time.Hour))} // it may end meanwhile
	for _, month := range slices.Compact(months) {
		l.exec("INSERT INTO tally (month, accepted, held) VALUES (?, 2, 0)", month)
	}
	hosted.NewLimits(l.main, l.id, l.own, l.work, nil).Counted()
	l.settled()
	for _, month := range months {
		if l.copiedTally(month) == (service.Tally{Accepted: 2}) {
			return
		}
	}
	t.Errorf("nothing was copied for %v", months)
}

// ---- what only a moment shows ----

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
	l := newLimited(t)
	month := plan.Month(l.now)
	l.exec("INSERT INTO tally (month, accepted, held) VALUES (?, 1, 0)", month)
	l.exec("ALTER TABLE tally RENAME TO zz_tally")
	l.exec("CREATE VIEW tally AS SELECT month, accepted, zz_while_read(held) AS held FROM zz_tally")
	another := func() {
		if _, err := l.own.DB().Exec("UPDATE zz_tally SET accepted = 2"); err != nil {
			t.Error(err)
		}
		l.limits.Counted()
	}
	whileRead.Store(&another)
	l.limits.Counted()
	l.settled()
	if whileRead.Load() != nil {
		t.Fatal("nobody read the tally, so this tests nothing")
	}
	got := l.copiedTally(month)
	if want := (service.Tally{Accepted: 2}); got != want {
		t.Errorf("E4 one was counted while the copy was made, and the service has %+v, want %+v", got, want)
	}
}

// TestManyMessagesLeaveOneWriteWaiting: somebody else writes to the main database, and messages go
// on coming to many organizations. One write waits, whose turn all their tallies wait for, and
// it is the service's: none of the organizations is busy with it, so each can be closed. One
// that is gone meanwhile keeps no other's out.
func TestManyMessagesLeaveOneWriteWaiting(t *testing.T) { // ORG-AC30, ORG-R12, E12
	t.Parallel()
	l := newLimited(t)
	month := plan.Month(l.now)
	const messages = 10
	type one struct {
		id     string
		work   *underway.Work
		own    *store.Store
		limits *hosted.Limits
	}
	var all []one
	for n := range 10 {
		id := "zz-gone"
		if n != 4 {
			who, err := l.main.CreateAccount(fmt.Sprintf("p%d@people.example", n), "a long passphrase", "2027-01")
			l.must(err)
			made, err := l.main.CreateOrganization(fmt.Sprint("Nr ", n), who.ID)
			l.must(err)
			id = made.ID
		}
		own, err := store.OpenWork(filepath.Join(t.TempDir(), "own.db"))
		l.must(err)
		t.Cleanup(func() { _ = own.Close() })
		_, err = own.DB().Exec("INSERT INTO tally (month, accepted, held) VALUES (?, 0, ?)", month, n)
		l.must(err)
		it := one{id: id, work: l.service.Part(), own: own}
		it.limits = hosted.NewLimits(l.main, it.id, own, it.work, func() time.Time { return l.now })
		all = append(all, it)
	}

	letGo := dbfail.HoldTurn(t, filepath.Join(l.dir, "service.db"))
	for range messages {
		for _, it := range all {
			_, err := it.own.DB().Exec("UPDATE tally SET accepted = accepted + 1")
			l.must(err)
			it.limits.Counted()
		}
	}
	// The wait of a write is longer than this, so that it has not given up by then.
	for _, it := range all {
		now, done := context.WithTimeout(context.Background(), 10*time.Second)
		if left := it.work.Wait(now); len(left) > 0 {
			t.Errorf("ORG-AC30 while the main database is busy an organization can't be closed: these are under way %v", left)
			done()
			break
		}
		done()
	}
	// What an organization has done is counted there first and in the service a moment later. A
	// write of its own for each would still wait by the end of this.
	now, cancel := context.WithCancel(context.Background())
	cancel()
	support.Comes(t, fmt.Sprintf("ORG-AC30 one write alone to wait for the main database after %d messages in each of %d organizations", messages, len(all)), func() (any, bool) {
		left := 0
		for _, n := range l.service.Wait(now) {
			left += n
		}
		return left, left == 1
	})
	letGo()
	l.settled()
	for n, it := range all {
		if it.id == "zz-gone" {
			continue
		}
		got := l.copiedTallyOf(it.id, month)
		if want := (service.Tally{Accepted: messages, Held: n}); got != want {
			t.Errorf("ORG-R12 of organization %d the service has %+v, want %+v", n, got, want)
		}
	}
}

// TestAnEarlierReadingNeverReplacesALaterOne: a tally is read, and before it is handed on
// another message comes and is counted. What was read first is never what stays, whichever of
// the two is handed on first.
func TestAnEarlierReadingNeverReplacesALaterOne(t *testing.T) { // ORG-R12, E4
	l := newLimited(t)
	month := plan.Month(l.now)
	l.exec("INSERT INTO tally (month, accepted, held) VALUES (?, 1, 0)", month)
	l.exec("ALTER TABLE tally RENAME TO zz_tally")
	l.exec("CREATE VIEW tally AS SELECT month, accepted, zz_while_read(held) AS held FROM zz_tally")
	letGo := dbfail.HoldTurn(t, filepath.Join(l.dir, "service.db"))
	again := make(chan struct{})
	first := func() {
		if _, err := l.own.DB().Exec("UPDATE zz_tally SET accepted = 2"); err != nil {
			t.Error(err)
		}
		second := func() { close(again) }
		whileRead.Store(&second)
		l.limits.Counted()
		// The later reading may be made and handed on now, while this one still has the number
		// from before. Where it waits for this one instead, as it may, this one goes on.
		select {
		case <-again:
			<-time.After(50 * time.Millisecond)
		case <-time.After(300 * time.Millisecond):
		}
	}
	whileRead.Store(&first)
	l.limits.Counted()
	select {
	case <-again:
	case <-time.After(20 * time.Second):
		t.Fatal("E4 after 20 seconds the later message is not read")
	}
	now, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	l.work.Wait(now) // both are handed on
	letGo()
	l.settled()
	got := l.copiedTally(month)
	if want := (service.Tally{Accepted: 2}); got != want {
		t.Errorf("E4 the service has %+v, want the later reading, %+v", got, want)
	}
}
