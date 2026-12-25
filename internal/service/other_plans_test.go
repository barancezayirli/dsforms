package service_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
)

// What a limit's way to more asks of the main database (T23 of phase 3): what each plan that is
// sold would give this organization, and whose plans a second organization leads to.

// TestWhatEachPlanWouldGiveAnOrganization: with what it pays beside its plan, and what was agreed
// with it, since both would stay. Its own plan, the one that costs nothing and one that isn't sold
// any more are none that it could go to.
func TestWhatEachPlanWouldGiveAnOrganization(t *testing.T) { // PAY-AC40, PAY-R23, PAY-R17, design E14
	t.Parallel()
	w, one := soldWorld(t)
	other := w.organization("Other", w.account("omar"))
	each := func(what, id, has string, want ...string) {
		t.Helper()
		reads := func(p plan.InForce) string {
			return fmt.Sprintf("%s: %d %d %d %d %v", strings.TrimSuffix(p.Name, " (made up)"), p.Forms, p.Users, p.Messages, p.Emails, p.Agents)
		}
		now, with, err := w.WithEachPlan(id)
		w.must(err)
		got := map[string]bool{}
		for _, p := range with {
			got[reads(p)] = true
		}
		all := map[string]bool{}
		for _, p := range want {
			all[p] = true
		}
		same(t, "PAY-AC40 "+what+" it has", reads(now), has)
		same(t, "PAY-AC40 "+what+" it could have", got, all)
	}
	each("on the first plan", one, "Start: 3 4 5 6 false", "Small: 13 14 15 16 true", "Big: 33 34 35 36 true")
	w.standsAs(one, w.paid("small", "mail"))
	each("on a plan with more emails", one, "Small: 13 14 15 446 true", "Big: 33 34 35 466 true")
	w.except(one, plan.Change{Forms: ptr(20)}, time.Date(2090, time.March, 31, 0, 0, 0, 0, time.UTC), "a friend")
	each("with forms agreed on", one, "Small: 20 14 15 446 true", "Big: 20 34 35 466 true")
	each("beside it another", other, "Start: 3 4 5 6 false", "Small: 13 14 15 16 true", "Big: 33 34 35 36 true")
	w.takesOver(func(c *pay.Catalogue) { c.Plans = c.Plans[:2] })
	each("once the big one isn't sold, one on the small", one, "Small: 20 14 15 446 true")
	each("once the big one isn't sold, one on the first", other, "Start: 3 4 5 6 false", "Small: 13 14 15 16 true")
}

// TestWhoseFreeOrganizationLeadsToPlans: that of whoever made it and owns it now. Anybody else
// couldn't change its plan, or would learn of an organization that isn't theirs.
func TestWhoseFreeOrganizationLeadsToPlans(t *testing.T) { // PAY-AC40, ORG-D18, ORG-AC35
	t.Parallel()
	w := newWorld(t)
	ada, omar := w.account("ada"), w.account("omar")
	are := func(when, hers, his string) {
		t.Helper()
		for _, one := range []struct{ who, id, want string }{{"ada", ada.ID, hers}, {"omar", omar.ID, his}} {
			id, err := w.FreeOneOwned(one.id)
			w.must(err)
			same(t, "PAY-AC40 "+when+" that of "+one.who, id, one.want)
		}
	}
	are("before there is any", "", "")
	first := w.organization("First", ada)
	are("with hers", first, "")
	w.joins(first, ada, omar, service.Owner)
	are("with a second owner", first, "")
	w.must(w.SetRole(first, ada.ID, service.Admin, omar.ID))
	are("once she is an admin there", "", "")
	w.must(w.SetRole(first, ada.ID, service.Owner, omar.ID))
	w.must(w.PutOnPlan(first, big))
	are("once it is on another plan", "", "")
	second := w.organization("Second", ada)
	are("with a second one that is free", second, "")
	w.must(w.RemoveMember(first, omar.ID, ada.ID))
	are("after he left hers", second, "")
}
