package service_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What a plan has or has not, as it is kept (T43 of phase 4): by a command, from Stripe, and agreed
// with one organization. What is expected comes from planning/specs/after-a-submit.md, R23, the
// design's §2, E12, E13 and E72, and the epic's T43. Every plan is made up. What agents alone was
// tested for is tested for each feature in plans_test.go, catalogue_test.go and standing_test.go,
// whose plans have every one or none.

// gives is each feature that an organization has now, in one line.
func (w *world) gives(id string) string {
	w.t.Helper()
	may, err := w.InForce(id)
	w.must(err)
	return support.Features(may.Has)
}

// eachSet calls do with every set of features there is, as a change and in one line.
func eachSet(do func(c plan.Change, names string)) {
	for which := range 1 << len(plan.AllFeatures) { // each bit is a feature that is in it
		var c plan.Change
		in := func(f plan.Feature) bool {
			for i, one := range plan.AllFeatures {
				if one == f {
					return which&(1<<i) != 0
				}
			}
			return false
		}
		for _, f := range plan.AllFeatures {
			c = support.Switch(c, f, in(f))
		}
		do(c, support.Features(in))
	}
}

// TestEachFeatureIsKeptAsItsOwn, whichever others are on: of a plan by command, of an exception, and
// of a plan from Stripe. Each way to ask what an organization has answers the same.
func TestEachFeatureIsKeptAsItsOwn(t *testing.T) { // ACT-R23, ORG-AC16, ORG-AC17, PAY-AC1
	t.Parallel()
	w := newWorld(t)
	one, other := w.organization("One", w.account("ada")), w.organization("Other", w.account("omar"))
	w.must(w.PutOnPlan(other, big))
	until := time.Date(2027, time.March, 31, 0, 0, 0, 0, time.UTC)
	of := func(p plan.Plan) string { return support.Features(plan.InForce{Plan: p}.Has) }
	eachSet(func(c plan.Change, names string) {
		p, err := w.SetPlan(small, service.PlanChange{Change: c})
		w.must(err)
		same(t, "ACT-R23 the answer to a change to "+names, of(p.Plan), names)
		same(t, "ACT-R23 on a plan with "+names+" there is", w.gives(one), names)
		same(t, "ACT-R23 on another plan there is", w.gives(other), "agents twenty freebie own_name")
		all, with, usual, err := w.PlanHas(one)
		w.must(err)
		agreed, _, err := w.Agreed(one)
		w.must(err)
		then, err := w.ThenInForce(one, small, nil, until)
		w.must(err)
		for what, got := range map[string]plan.Plan{"with what was added": all.Plan, "with what was agreed": with, "by itself": usual, "without its exception": agreed, "in a while": then.Plan} {
			same(t, "ACT-R23 of a plan with "+names+", "+what, of(got), names)
		}
	})
	_, err := w.SetPlan(small, service.PlanChange{Change: settings(3, 4, 5, 14, 6, false)})
	w.must(err)
	eachSet(func(c plan.Change, names string) {
		w.except(one, c, until, "a friend")
		same(t, "ACT-R23 with "+names+" agreed on there is", w.gives(one), names)
		kept, err := w.Exceptions()
		w.must(err)
		same(t, "ACT-R23 with "+names+" agreed on it is kept", of(kept[0].Over(plan.Plan{})), names)
		_, with, usual, err := w.PlanHas(one)
		w.must(err)
		same(t, "ACT-R23 with "+names+" agreed on its plan gives", [2]string{of(with), of(usual)}, [2]string{names, ""})
		agreed, _, err := w.Agreed(one)
		w.must(err)
		same(t, "ACT-R23 with "+names+" agreed on it has without that", of(agreed), "")
	})

	sells := bare(t)
	sells.takesOver()
	bought := sells.pays(sells.organization("One", sells.account("ada")), "Small (made up)")
	free := sells.organization("Free", sells.account("omar"))
	eachSet(func(c plan.Change, names string) {
		has := c.Over(plan.Plan{})
		sells.takesOver(func(all *pay.Catalogue) {
			p := &all.Plans[1]
			p.Agents, p.Twenty, p.Freebie, p.OwnName = has.Agents, has.Twenty, has.Freebie, has.OwnName
		})
		same(t, "ACT-R23 with "+names+" in Stripe there is", sells.gives(bought), names)
		_, with, err := sells.WithEachPlan(free)
		sells.must(err)
		for _, p := range with {
			if p.Name == "Small (made up)" {
				same(t, "ACT-R23 with "+names+" in Stripe the free one would have", of(p.Plan), names)
			}
		}
	})
}

// TestAChangeLeavesTheFeaturesThatItDoesNotName, of a plan and of an exception.
func TestAChangeLeavesTheFeaturesThatItDoesNotName(t *testing.T) { // ACT-R23, ORG-AC16, ORG-AC17
	t.Parallel()
	w := newWorld(t)
	one := w.organization("One", w.account("ada"))
	until := time.Date(2027, time.March, 31, 0, 0, 0, 0, time.UTC)
	for _, on := range []bool{true, false} {
		_, err := w.SetPlan(small, service.PlanChange{Change: settings(3, 4, 5, 14, 6, on)})
		w.must(err)
		every := map[bool]string{true: "agents twenty freebie own_name"}[on]
		_, err = w.SetPlan(small, service.PlanChange{Name: ptr("Other words"), Change: planForms(7)})
		w.must(err)
		same(t, "ACT-R23 after a change that names none there is", w.gives(one), every)
		w.except(one, planForms(9), until, "a friend")
		same(t, "ACT-R23 with an exception that names none there is", w.gives(one), every)
		w.must(w.EndException(one))
		for _, f := range plan.AllFeatures {
			want := support.Features(func(one plan.Feature) bool { return on != (one == f) })
			w.except(one, support.Switch(plan.Change{}, f, !on), until, "a friend")
			same(t, "ACT-R23 with an exception for "+string(f)+" alone there is", w.gives(one), want)
			w.must(w.EndException(one))
			_, err := w.SetPlan(small, service.PlanChange{Change: support.Switch(plan.Change{}, f, !on)})
			w.must(err)
			same(t, "ACT-R23 after a change of "+string(f)+" alone there is", w.gives(one), want)
			_, err = w.SetPlan(small, service.PlanChange{Change: support.Switch(plan.Change{}, f, on)})
			w.must(err)
		}
	}
}

// TestWhoeverLosesOrGainsAFeatureHasItSoAtOnce, also as a program beside this one reads it. The
// others are left: whoever agreed on something else keeps that through its last day.
func TestWhoeverLosesOrGainsAFeatureHasItSoAtOnce(t *testing.T) { // ACT-R23, PAY-AC2, design E12
	t.Parallel()
	for _, f := range plan.AllFeatures {
		t.Run(string(f), func(t *testing.T) {
			t.Parallel()
			w := bare(t)
			w.takesOver()
			one := w.pays(w.organization("One", w.account("ada")), "Small (made up)")
			friend := w.pays(w.organization("Friend", w.account("omar")), "Small (made up)")
			other := w.pays(w.organization("Other", w.account("mia")), "Big (made up)")
			beside := w.opened()
			w.except(friend, support.Switch(plan.Change{}, f, true), time.Date(2027, time.March, 31, 0, 0, 0, 0, time.UTC), "a friend")
			w.toLookAt()
			without := func(c *pay.Catalogue) {
				p := &c.Plans[1]
				at := map[plan.Feature]*bool{plan.Agents: &p.Agents, plan.Twenty: &p.Twenty, plan.Freebie: &p.Freebie, plan.OwnName: &p.OwnName}[f]
				if at == nil {
					t.Fatalf("ACT-R23 this test doesn't know the feature %q", f)
				}
				*at = false
			}
			is := func(when string, want ...bool) {
				t.Helper()
				for n, id := range []string{one, friend, other} {
					for _, m := range []*service.Main{w.Main, beside} {
						may, err := m.InForce(id)
						w.must(err)
						if may.Has(f) != want[n] {
							t.Errorf("ACT-R23 %s the %s one has %s: %v, want %v", when, []string{"first", "second", "third"}[n], f, !want[n], want[n])
						}
						if n := may.Forms; n == 0 {
							t.Errorf("ACT-R23 %s it has no forms any more", when)
						}
					}
				}
			}
			is("at first", true, true, true)
			w.takesOver(without)
			is("once Small has it no more", false, true, true)
			same(t, "ACT-R23 to be looked at are, as with each other setting", w.toLookAt(), "Friend One")
			w.now = time.Date(2027, time.March, 31, 23, 59, 59, 0, time.UTC)
			is("in the last second of what was agreed", false, true, true)
			w.now = time.Date(2027, time.April, 1, 0, 0, 0, 0, time.UTC)
			is("the day after", false, false, true)
			w.takesOver()
			is("once Small has it again", true, true, true)
			same(t, "ACT-R23 then to be looked at are", w.toLookAt(), "Friend One")
		})
	}
}

// TestAFeatureThatCanNotBeReadIsAnError, and never a no: a page would say "not in your plan".
func TestAFeatureThatCanNotBeReadIsAnError(t *testing.T) { // ACT-R23, design E13
	t.Parallel()
	for _, f := range plan.AllFeatures {
		for _, table := range []string{"plans", "exceptions"} {
			w := newWorld(t)
			one := w.organization("One", w.account("ada"))
			w.except(one, support.Switch(plan.Change{}, f, true), time.Date(2027, time.March, 31, 0, 0, 0, 0, time.UTC), "a friend")
			// The columns are named by the design's §2.
			if _, err := w.DB().Exec("UPDATE " + table + " SET " + string(f) + " = 'zz-maybe'"); err != nil {
				if strings.Contains(err.Error(), "no such column") {
					t.Errorf("design §2 %s has no column %s: %v", table, f, err)
				}
				continue // the database refuses to be broken like this, which is as good
			}
			if may, err := w.InForce(one); err == nil || may != (plan.InForce{}) {
				t.Errorf("design E13 with %s broken in %s it answers %+v, %v; want an error and no answer", f, table, may, err)
			}
		}
	}
}

// TestADatabaseFromBeforeTheThreeAnswersNo to each of them, for a plan that is there, and leaves an
// exception to the plan. What is set after the update stays at the next start.
func TestADatabaseFromBeforeTheThreeAnswersNo(t *testing.T) { // ACT-R23, design §2, E72
	t.Parallel()
	for from, make := range map[string]func(t *testing.T) (w *world, ids []string){
		"phase 2": func(t *testing.T) (*world, []string) {
			w := ofPhase2(t)
			w.Main = w.opened()
			ids := []string{w.named("on both"), w.named("both, agreed forms")}
			w.must(w.Close())
			return w, ids
		},
		"phase 3": func(t *testing.T) (*world, []string) {
			w := newWorld(t)
			ids := []string{w.organization("One", w.account("ada")), w.organization("Agreed", w.account("omar"))}
			w.except(ids[1], planForms(12), time.Date(2099, time.March, 31, 0, 0, 0, 0, time.UTC), "a friend")
			w.must(w.Close())
			db, err := support.Open(filepath.Join(w.dir, "service.db"))
			w.must(err)
			defer db.Close()
			// The tables as phase 3 left them. The rules that name a column hold it, and a start
			// makes each of them anew.
			for _, table := range []string{"plans", "exceptions"} {
				for _, column := range []string{"twenty", "freebie", "own_name"} {
					var there bool
					w.must(db.QueryRow("SELECT EXISTS (SELECT 1 FROM pragma_table_info(?) WHERE name = ?)", table, column).Scan(&there))
					if there {
						w.must(second(db.Exec("DROP TRIGGER IF EXISTS plans_to_look_at")))
						w.must(second(db.Exec("ALTER TABLE " + table + " DROP COLUMN " + column)))
					}
				}
			}
			return w, ids
		},
	} {
		t.Run(from, func(t *testing.T) {
			t.Parallel()
			w, ids := make(t)
			w.Main = w.opened()
			for n, id := range ids {
				same(t, "ACT-R23 a plan from before has", w.gives(id), "agents")
				same(t, "ACT-R23 the exception from before still says", w.inForce(id).Forms, []int{w.inForce(ids[0]).Forms, 12}[n])
			}
			on, err := w.Organization(ids[0])
			w.must(err)
			_, err = w.SetPlan(on.Plan, service.PlanChange{Change: plan.Change{Twenty: ptr(true), OwnName: ptr(true)}})
			w.must(err)
			w.must(w.Close())
			w.Main = w.opened()
			for _, id := range ids {
				same(t, "ACT-R23 set after the update, and after one more start, it has", w.gives(id), "agents twenty own_name")
			}
		})
	}
}
