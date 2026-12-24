package service_test

import (
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/service"
)

// plain is what an id may be made of: it stands in an address, a cookie and a file's name.
var plain = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

func TestTwoOrganizationsCanHaveOneName(t *testing.T) { // ORG-AC29, ORG-R6
	t.Parallel()
	w := newWorld(t)
	seen := map[string]bool{}
	for _, name := range []string{"Boxworks", "Boxworks", "../../service", "o/a?b#c", "Ünï <b>cödé</b>", "'; DROP TABLE members; --"} {
		w.now = w.now.Add(time.Minute)
		by := w.account("maker" + string(rune('a'+len(seen))))
		o, err := w.CreateOrganization(name, by.ID)
		if err != nil {
			t.Errorf("ORG-R6 %q: %v", name, err)
			continue
		}
		if !plain.MatchString(o.ID) || seen[o.ID] {
			t.Errorf("ORG-AC29 %q has the id %q: want 16 to 64 letters, digits, - and _, and its own", name, o.ID)
		}
		seen[o.ID] = true
		got, err := w.Organization(o.ID)
		if err != nil || got.Name != name || got.Plan != small || got.MadeBy != by.ID || !got.MadeAt.Equal(w.now) {
			t.Errorf("ORG-R5 %q is kept as %+v, %v", name, got, err)
		}
		same(t, "ORG-AC13 the people of a new one", len(w.people(o.ID)) > 0, true)
		same(t, "ORG-AC13 what whoever made it is", role(w, o.ID, by.ID), service.Owner)
	}
	all, err := w.Organizations()
	w.must(err)
	if len(all) != len(seen) || all[0].Name != "Boxworks" || all[len(all)-1].Name != "'; DROP TABLE members; --" {
		t.Errorf("ORG-R5 all of them are %+v", all)
	}
	_, err = w.Organization("boxworks")
	is(t, "ORG-R6 one that never was", err, service.ErrNotFound)
}

// role is what somebody is, or "" for nobody there.
func role(w *world, organization, userID string) service.Role {
	w.t.Helper()
	got, err := w.Role(organization, userID)
	if err != nil {
		is(w.t, "a role that is none", err, service.ErrNotFound)
	}
	return got
}

func TestAnotherNameIsForOneOrganizationAlone(t *testing.T) { // ORG-R5
	t.Parallel()
	w := newWorld(t)
	one, other := w.organization("Boxworks", w.account("ada")), w.organization("Boxworks", w.account("omar"))
	w.must(w.RenameOrganization(one, "Greenfield"))
	is(t, "ORG-R6 a name for none", w.RenameOrganization("nothing", "x"), service.ErrNotFound)
	for id, want := range map[string]string{one: "Greenfield", other: "Boxworks"} {
		if o, err := w.Organization(id); err != nil || o.Name != want {
			t.Errorf("ORG-R5 it is called %q, %v; want %q", o.Name, err, want)
		}
	}
}

// TestAServiceIsNotOpenUntilItHasAPlan, and then it is without a new start.
func TestAServiceIsNotOpenUntilItHasAPlan(t *testing.T) { // ORG-AC16, ORG-D10
	t.Parallel()
	w := bare(t)
	ada := w.account("ada")
	_, err := w.FirstPlan()
	is(t, "ORG-AC16 the first plan of a new service", err, service.ErrNotOpen)
	_, err = w.CreateOrganization("Boxworks", ada.ID)
	is(t, "ORG-AC16 an organization without a plan", err, service.ErrNotOpen)

	_, err = w.opened().SetPlan(small, service.PlanChange{Name: ptr("Small"), Change: settings(1, 1, 1, 1, true, true, true)})
	w.must(err)
	if p, err := w.FirstPlan(); err != nil || p.ID != small || !p.First || p.Name != "Small" {
		t.Errorf("ORG-AC16 with one plan the first one is %+v, %v", p, err)
	}
	o, err := w.CreateOrganization("Boxworks", ada.ID)
	if err != nil || o.Plan != small {
		t.Errorf("ORG-AC16 with a plan: %+v, %v", o, err)
	}
}

func TestAnOrganizationIsMadeByAnAccount(t *testing.T) { // ORG-AC13
	t.Parallel()
	w := newWorld(t)
	if o, err := w.CreateOrganization("Boxworks", "nobody"); err == nil {
		t.Errorf("ORG-AC13 nobody made %+v", o)
	}
	all, err := w.Organizations()
	w.must(err)
	same(t, "ORG-AC13 the organizations", len(all), 0)
}

// TestOneOrganizationOnTheFirstPlan for whoever made it, or each new one is a new free
// allowance (ORG-D11).
func TestOneOrganizationOnTheFirstPlan(t *testing.T) { // ORG-AC35
	t.Parallel()
	w := newWorld(t)
	ada, omar := w.account("ada"), w.account("omar")
	one := w.organization("One", ada)
	again := func(what string, want error) {
		t.Helper()
		_, err := w.CreateOrganization("Another", ada.ID)
		is(t, "ORG-AC35 a second one, "+what, err, want)
	}
	again("with the first there", service.ErrOneOnFirstPlan)

	// Being in one that somebody else made counts for nothing.
	theirs := w.organization("Theirs", omar)
	w.joins(theirs, omar, ada, service.Owner)
	mia := w.account("mia")
	w.joins(one, ada, mia, service.Owner)
	w.organization("Mia's", mia)

	// Handed to a colleague, it is still the one that ada made.
	w.must(w.RemoveMember(one, ada.ID, ada.ID))
	again("after the first was handed on", service.ErrOneOnFirstPlan)

	w.must(w.SetException(service.Exception{Organization: one, Exception: exception(t, planForms(9), noon.Add(48*time.Hour)), Why: "a friend"}))
	again("with an exception for the first", service.ErrOneOnFirstPlan)

	w.must(w.PutOnPlan(one, big))
	again("when the first has a bigger plan", nil)
	is(t, "ORG-AC35 the first one back on the first plan", w.PutOnPlan(one, small), service.ErrOneOnFirstPlan)
	if o, err := w.Organization(one); err != nil || o.Plan != big {
		t.Errorf("ORG-AC35 after the refusal it is %+v, %v", o, err)
	}
}

// TestANewFirstPlanGivesNobodyASecondFreeOrganization: one that was made on the first plan
// counts for whoever made it until it gets another plan, whichever is the first one by then.
func TestANewFirstPlanGivesNobodyASecondFreeOrganization(t *testing.T) { // ORG-AC35, ORG-D11
	t.Parallel()
	w := newWorld(t)
	w.plan("mid", settings(6, 6, 6, 14, true, true, true))
	ada, omar, mia := w.account("ada"), w.account("omar"), w.account("mia")
	paid := w.organization("Paid", ada)
	w.must(w.PutOnPlan(paid, "mid"))
	free := w.organization("Free", ada)
	handed := w.organization("Handed on", omar)
	w.joins(handed, omar, mia, service.Owner)
	w.must(w.RemoveMember(handed, omar.ID, omar.ID))
	makes := func(what string, who access.User, want error) {
		t.Helper()
		_, err := w.CreateOrganization("Another", who.ID)
		is(t, "ORG-AC35 "+what, err, want)
	}

	first := func(id string) { _, err := w.SetPlan(id, service.PlanChange{First: true}); w.must(err) }
	first(big)
	makes("with one on the old first plan", ada, service.ErrOneOnFirstPlan)
	makes("with one on the old first plan that was handed on", omar, service.ErrOneOnFirstPlan)
	is(t, "ORG-AC35 another one of hers is put on the new first plan", w.PutOnPlan(paid, big), service.ErrOneOnFirstPlan)

	// The database itself, whoever writes to it.
	onPlan := columnOf(t, w.DB(), "organizations", "mid")
	if _, err := w.DB().Exec("UPDATE organizations SET "+onPlan+" = ? WHERE id = ?", big, paid); err == nil {
		t.Error("ORG-AC35 the database puts a second one on the new first plan")
	}
	rest := columnsBut(t, w.DB(), "organizations", "id", onPlan)
	if _, err := w.DB().Exec("INSERT INTO organizations (id, "+onPlan+rest+") SELECT 'another', ?"+rest+" FROM organizations WHERE id = ?", big, free); err == nil {
		t.Error("ORG-AC35 the database takes a second one, made on the new first plan")
	}
	all, err := w.Organizations()
	w.must(err)
	var got []string
	for _, o := range all {
		got = append(got, o.Name+" "+o.Plan)
	}
	slices.Sort(got)
	same(t, "ORG-AC35 after the refusals there are", got, []string{"Free small", "Handed on small", "Paid mid"})

	makes("whoever it was handed to makes a first one", mia, nil)
	w.must(w.PutOnPlan(free, small)) // the plan it has: no other one
	makes("after it was put on the plan it has", ada, service.ErrOneOnFirstPlan)
	w.must(w.PutOnPlan(free, "mid"))
	w.must(w.PutOnPlan(handed, "mid"))
	first("mid") // now both of ada's stand on the first plan, and stay there (ORG-D10)
	makes("when a plan she was given becomes the first one", ada, service.ErrOneOnFirstPlan)
	first(big)
	makes("after both got another plan", ada, nil)
	makes("after the one handed on got another plan", omar, nil)
}

func TestAnotherPlanIsOnlyForTheOneItIsGivenTo(t *testing.T) { // ORG-AC16
	t.Parallel()
	w := newWorld(t)
	one, other := w.organization("One", w.account("ada")), w.organization("Other", w.account("omar"))
	w.must(w.PutOnPlan(one, big))
	is(t, "ORG-AC16 a plan that is none", w.PutOnPlan(other, "bigg"), service.ErrNotFound)
	is(t, "ORG-AC16 an organization that is none", w.PutOnPlan("nothing", big), service.ErrNotFound)
	for id, want := range map[string]int{one: 30, other: 3} {
		if p, err := w.InForce(id); err != nil || p.Forms != want {
			t.Errorf("ORG-AC16 it has %d forms, %v; want %d", p.Forms, err, want)
		}
	}
}
