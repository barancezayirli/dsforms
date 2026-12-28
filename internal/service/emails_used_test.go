package service_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The emails that an organization sent in a month are counted in one place, right before each
// goes out (T19 of phase 3). What is expected comes from planning/specs/payments.md and
// planning/designs/phase-3-payments.md, §2, E14 to E16. Every number is made up.

// aSender is an organization on a plan with so many emails a month.
func (w *world) aSender(name string, emails int) string {
	w.t.Helper()
	id := w.organization(name, w.account(strings.ToLower(name)))
	w.must(w.PutOnPlan(id, big))
	w.emails(big, emails)
	return id
}

// emails is how many a month a plan has from now on.
func (w *world) emails(id string, n int) {
	w.t.Helper()
	_, err := w.SetPlan(id, service.PlanChange{Change: plan.Change{Emails: &n}})
	w.must(err)
}

// hasExtra is support.HasExtra: something that is paid beside the plan.
func (w *world) hasExtra(id, extra string, adds plan.Extra, until time.Time) {
	w.t.Helper()
	w.must(support.HasExtra(w.DB(), id, extra, adds, until))
}

// takes asks for so many emails, one after another, and gives those there were.
func (w *world) takes(id string, n int) (got []service.MonthOf) {
	w.t.Helper()
	for range n {
		of, ok, err := w.TakeEmail(id)
		w.must(err)
		if ok {
			got = append(got, of)
		}
	}
	return got
}

// used fails unless so many of this month are counted, by both questions.
func (w *world) used(what, id string, want int) {
	w.t.Helper()
	got, err := w.EmailsUsed(id)
	w.must(err)
	same(w.t, what+": counted are", got, want)
	uses, err := w.Usage(id)
	w.must(err)
	same(w.t, what+": it uses", uses.Emails, want)
}

func TestNoEmailBeyondTheNumberIsCounted(t *testing.T) { // PAY-R17, PAY-AC18
	t.Parallel()
	for _, n := range []int{0, 1, 3} {
		w := newWorld(t)
		id, other := w.aSender("One", n), w.aSender("Other", n)
		w.used("PAY-R17 at first", id, 0)
		same(t, fmt.Sprintf("PAY-AC18 of %d emails there were", n), len(w.takes(id, n+2)), n)
		w.used(fmt.Sprintf("PAY-AC18 of %d emails", n), id, n)
		w.used("PAY-R17 of the one beside it", other, 0)
	}
	w := newWorld(t)
	if _, ok, err := w.TakeEmail("nothing"); ok || err == nil {
		t.Errorf("PAY-R17 no organization has an email: %v, %v", ok, err)
	}
	if _, err := w.EmailsUsed("nothing"); err == nil {
		t.Error("PAY-R17 of no organization a number is said")
	}
}

// TestTheLastEmailGoesOnce: five programs ask at one moment, and one or two are left.
func TestTheLastEmailGoesOnce(t *testing.T) { // PAY-AC18
	t.Parallel()
	for left := range 3 {
		for range 5 {
			w := newWorld(t)
			id := w.aSender("One", 4+left)
			w.takes(id, 4)
			got := make([]bool, 5)
			var things []func(*service.Main) error
			for i := range got {
				things = append(things, func(m *service.Main) (err error) { _, got[i], err = m.TakeEmail(id); return err })
			}
			for _, err := range w.atOnce(things...) {
				w.must(err)
			}
			n := 0
			for _, one := range got {
				if one {
					n++
				}
			}
			same(t, fmt.Sprintf("PAY-AC18 with %d left, those who asked at one moment had", left), n, left)
			w.used("PAY-AC18 then", id, 4+left)
		}
	}
}

// TestThatNoneIsLeftIsSaidWithoutATurnToWrite: whoever has none left asks again and again, for an
// email that waits, and somebody else has the turn all the while. The last one that is left
// needs a turn.
func TestThatNoneIsLeftIsSaidWithoutATurnToWrite(t *testing.T) { // PAY-AC19, PAY-R17, ORG-AC30
	t.Parallel()
	for name, tc := range map[string]struct {
		has, uses int
		then      int // what the plan has afterwards
	}{
		"none in the plan":      {0, 0, 0},
		"all used":              {3, 3, 3},
		"more used than it has": {3, 3, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			id := w.aSender("One", tc.has)
			w.takes(id, tc.uses)
			w.emails(big, tc.then)
			letGo := dbfail.HoldTurn(t, filepath.Join(w.dir, "service.db"))
			type answer struct {
				ok  bool
				err error
			}
			said := make(chan answer, 1)
			go func() {
				_, ok, err := w.TakeEmail(id)
				said <- answer{ok, err}
			}()
			// A write gives up after 30 seconds, and then it says that it was busy.
			if a := support.Within(t, 20*time.Second, said, "the answer that no email is left, while another writes"); a.ok || a.err != nil {
				t.Errorf("PAY-AC19 with %s there is one: %v, %v; want none, and no error", name, a.ok, a.err)
			}
			letGo()
			w.used("PAY-R17 with "+name, id, tc.uses)
		})
	}
}

// TestOfAHundredThatAskAtOnceNoneIsBeyondTheNumber: twenty in each of five programs, all of which
// find that some are left before the first can be counted.
func TestOfAHundredThatAskAtOnceNoneIsBeyondTheNumber(t *testing.T) { // PAY-AC18, PAY-R17
	t.Parallel()
	const has = 3
	w := newWorld(t)
	id := w.aSender("One", has)
	var got atomic.Int32
	var things []func(*service.Main) error
	for range 5 {
		things = append(things, func(m *service.Main) error {
			var all sync.WaitGroup
			said := make([]error, 20)
			for i := range said {
				all.Go(func() {
					_, ok, err := m.TakeEmail(id)
					if said[i] = err; ok {
						got.Add(1)
					}
				})
			}
			all.Wait()
			return errors.Join(said...)
		})
	}
	for _, err := range w.atOnce(things...) {
		w.must(err)
	}
	same(t, "PAY-AC18 of a hundred that asked at one moment had one", int(got.Load()), has)
	w.used("PAY-AC18 then", id, has)
}

// TestAnEmailThatWasNotSentIsThereAgain, once, and in the month in which it was counted.
func TestAnEmailThatWasNotSentIsThereAgain(t *testing.T) { // PAY-AC18, design E15, PAY-D8
	t.Parallel()
	w := newWorld(t)
	id := w.aSender("One", 2)
	w.now = time.Date(2027, time.March, 31, 23, 59, 59, 0, time.UTC)
	march := w.takes(id, 3)
	same(t, "PAY-AC18 in March there were", len(march), 2)
	same(t, "PAY-AC18 an email is of", march[0], service.MonthOf{Organization: id, Month: "2027-03"})
	w.must(w.GiveEmailBack(march[0]))
	w.used("PAY-AC18 with one given back", id, 1)
	march = append(march[1:], w.takes(id, 2)...)
	same(t, "PAY-AC18 then there is one more, and in all", len(march), 2)

	w.now = w.now.Add(time.Second)
	w.used("PAY-D8 on the 1st", id, 0)
	same(t, "PAY-D8 in April there are", len(w.takes(id, 1)), 1)
	w.must(w.GiveEmailBack(march[0]))
	w.used("PAY-D8 with one of March given back, April", id, 1)
	same(t, "PAY-D8 April has no more than its number, beside the one", len(w.takes(id, 5)), 1)

	w.now = w.now.Add(-time.Second)
	w.used("PAY-AC18 of March are left", id, 1)
}

// TestNothingIsCarriedOver: a month begins with the full number, whether the one before was used
// up or not touched.
func TestNothingIsCarriedOver(t *testing.T) { // PAY-D8, PAY-AC18
	t.Parallel()
	w := newWorld(t)
	id := w.aSender("One", 3)
	for _, month := range []struct {
		first time.Time
		asks  int
	}{
		{time.Date(2027, time.March, 1, 0, 0, 0, 0, time.UTC), 0},
		{time.Date(2027, time.April, 1, 0, 0, 0, 0, time.UTC), 1},
		{time.Date(2027, time.April, 30, 23, 59, 59, 0, time.UTC), 9},
		{time.Date(2027, time.May, 1, 0, 0, 0, 0, time.UTC), 9},
		{time.Date(2028, time.May, 1, 0, 0, 0, 0, time.UTC), 9}, // the same month of another year
	} {
		w.now = month.first
		before, err := w.EmailsUsed(id)
		w.must(err)
		same(t, "PAY-D8 on "+month.first.Format(time.DateTime)+" there were", len(w.takes(id, month.asks)), min(month.asks, 3-before))
	}
}

// TestGivingBackTakesNobodyBelowZero: one that was never counted, or of nobody.
func TestGivingBackTakesNobodyBelowZero(t *testing.T) { // PAY-AC18
	t.Parallel()
	w := newWorld(t)
	id := w.aSender("One", 2)
	for _, of := range []service.MonthOf{{Organization: id, Month: "2027-03"}, {Organization: id, Month: "2027-02"}, {Organization: "nothing", Month: "2027-03"}} {
		_ = w.GiveEmailBack(of) // whether it is refused or does nothing
	}
	w.used("PAY-AC18 after none was given back", id, 0)
	same(t, "PAY-AC18 there are still no more than", len(w.takes(id, 5)), 2)
}

// TestTheNumberIsAskedAtEachEmail: it can change between two, by a command, an exception or
// an extra, and holds at once. What was used stays used.
func TestTheNumberIsAskedAtEachEmail(t *testing.T) { // PAY-AC17, PAY-R18, design E14
	t.Parallel()
	w := newWorld(t)
	id := w.aSender("One", 4)
	more := func(what string, want int) {
		t.Helper()
		same(t, "PAY-AC17 "+what+" there were", len(w.takes(id, 20)), want)
	}
	more("of the plan", 4)
	w.emails(big, 2)
	more("of a smaller plan", 0)
	w.emails(big, 5)
	more("of a bigger plan", 1)
	w.hasExtra(id, "email", plan.Extra{Emails: 3}, time.Time{})
	more("of an extra beside it", 3)
	w.except(id, plan.Change{Emails: ptr(6)}, noon, "a friend")
	more("of an exception with fewer than the two", 0)
	w.except(id, plan.Change{Emails: ptr(10)}, noon, "a friend")
	more("of an exception with more", 2)
	w.now = time.Date(2027, time.March, 15, 0, 0, 0, 0, time.UTC) // its last day is over
	more("of plan and extra, with ten used", 0)
	w.hasExtra(id, "email", plan.Extra{Emails: 7}, time.Time{})
	more("of a bigger extra", 2)
	w.used("PAY-R18 all together", id, 12)
}

// TestWhatIsLeftAfterAnyOrderOfThings: taken and given back, by plans that change, over months.
// However it goes, no month counts more than was asked for within its number, and no fewer than
// went out.
func TestWhatIsLeftAfterAnyOrderOfThings(t *testing.T) { // PAY-AC18, PAY-R17
	t.Parallel()
	seed := rand.Uint64()
	random := rand.New(rand.NewPCG(seed, 0))
	w := newWorld(t)
	id := w.aSender("One", 3)
	number := 3
	out, counted := map[string][]service.MonthOf{}, map[string]int{}
	for step := range 300 {
		month := plan.Month(w.now)
		switch random.IntN(10) {
		case 0:
			w.now = w.now.AddDate(0, 0, random.IntN(20))
		case 1:
			number = random.IntN(6)
			w.emails(big, number)
		case 2, 3:
			months := slices.Sorted(func(yield func(string) bool) {
				for m, all := range out {
					if len(all) > 0 && !yield(m) {
						return
					}
				}
			})
			if len(months) == 0 {
				continue
			}
			of := months[random.IntN(len(months))]
			w.must(w.GiveEmailBack(out[of][0]))
			out[of] = out[of][1:]
			counted[of]--
		default:
			of, ok, err := w.TakeEmail(id)
			w.must(err)
			if want := counted[month] < number; ok != want {
				t.Fatalf("seed %d, step %d: PAY-AC18 with %d of %d counted there is one: %v, want %v", seed, step, counted[month], number, ok, want)
			}
			if ok {
				out[month] = append(out[month], of)
				counted[month]++
			}
		}
		if got, err := w.EmailsUsed(id); err != nil || got != counted[plan.Month(w.now)] {
			t.Fatalf("seed %d, step %d: PAY-R17 counted are %d, %v; want %d", seed, step, got, err, counted[plan.Month(w.now)])
		}
	}
}

// TestAnOrganizationThatIsPutBackKeepsItsCount: what went out went out, whatever its own data
// says then.
func TestAnOrganizationThatIsPutBackKeepsItsCount(t *testing.T) { // PAY-AC18
	t.Parallel()
	w := newWorld(t)
	id := w.aSender("One", 5)
	w.takes(id, 4)
	p, err := w.BeginPutBack(id)
	w.must(err)
	_, err = p.Addresses(nil, nil)
	w.must(err)
	w.must(p.Commit())
	p.Close()
	w.used("PAY-AC18 after it was put back", id, 4)
	same(t, "PAY-AC18 then there is", len(w.takes(id, 5)), 1)
}

// TestANumberThatCanNotBeReadGivesNoEmail: that is neither "used up", which would leave the
// email out for good, nor one more.
func TestANumberThatCanNotBeReadGivesNoEmail(t *testing.T) { // PAY-AC18, design E16
	t.Parallel()
	for _, table := range []string{"emails_used", "extras", "subscription_extras", "plans"} {
		t.Run(table, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			id := w.aSender("One", 5)
			w.takes(id, 1)
			rename := func(from, to string) {
				w.must(second(w.DB().Exec("ALTER TABLE " + from + " RENAME TO " + to)))
			}
			rename(table, "away")
			if _, ok, err := w.TakeEmail(id); ok || err == nil {
				t.Errorf("PAY-AC18 without the table %s the answer is %v, %v; want an error", table, ok, err)
			}
			rename("away", table)
			w.used("PAY-AC18 afterwards", id, 1)
			same(t, "PAY-AC18 afterwards there are", len(w.takes(id, 9)), 4)
		})
	}
}
