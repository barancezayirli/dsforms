package service_test

import (
	"regexp"
	"testing"
	"time"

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
	w.must(w.RemoveMember(one, ada.ID))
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
