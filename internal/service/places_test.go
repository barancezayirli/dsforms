package service_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
)

// A plan has so many people, and an invite that waits is one of them (ORG §4). Whether one
// more fits is asked in the write that invites, and again in the one that joins.

// asked is an invite of somebody's, for a week.
func (w *world) asked(id string, by access.User, email string, role service.Role) service.Invite {
	return service.Invite{Organization: id, Email: email, Role: role, By: by.ID, Until: w.now.Add(7 * day)}
}

// noPlace fails unless err says that all the places for people are taken, and how many.
func noPlace(t *testing.T, what string, err error, used, of int) {
	t.Helper()
	var full *plan.FullError
	if !errors.As(err, &full) {
		t.Errorf("%s: %v, want the limit of people", what, err)
		return
	}
	if r := full.Room; r.Limit != plan.Users || r.Used != used || r.Of != of {
		t.Errorf("%s: the refusal says %d of %d %s, want %d of %d users", what, r.Used, r.Of, r.Limit, used, of)
	}
}

func TestAnInviteThatWaitsTakesAPlace(t *testing.T) { // ORG-AC11, ORG-R14
	t.Parallel()
	w := newWorld(t) // the first plan has 4 people
	ada, omar, mia := w.account("ada"), w.account("omar"), w.account("mia")
	id := w.organization("Boxworks", ada)
	w.joins(id, ada, omar, service.Admin)
	w.invites(id, ada, "one@x.example", service.Member)
	two := w.asked(id, omar, "two@x.example", service.Member)
	_, waits, err := w.CreateInvite(two)
	w.must(err)

	// One that waits for the same address somewhere else gives no place here.
	kim := w.account("kim")
	w.invites(w.organization("Other", kim), kim, "four@x.example", service.Member)

	kept := dbfail.Keep(t, w.DB())
	full := func(what string, i service.Invite) {
		t.Helper()
		_, _, err := w.CreateInvite(i)
		noPlace(t, "ORG-AC11 "+what, err, 4, 4)
		if changed := kept.Changed(); changed != "" {
			t.Errorf("ORG-AC11 %s was refused, and changed\n%s", what, changed)
		}
	}
	full("a fifth person", w.asked(id, omar, "three@x.example", service.Member))
	full("a fifth person whom another one invited too", w.asked(id, omar, "four@x.example", service.Member))
	full("a fifth person of an owner's", w.asked(id, ada, "three@x.example", service.Owner))

	// What is wrong with an invite in any case is said first, and tells nobody the numbers.
	_, _, err = w.CreateInvite(w.asked(id, mia, "three@x.example", service.Member))
	is(t, "ORG-AC12 somebody of another one invites", err, service.ErrMayNotInvite)
	_, _, err = w.CreateInvite(w.asked(id, omar, "three@x.example", service.Owner))
	is(t, "ORG-AC12 an admin invites an owner", err, service.ErrMayNotInvite)
	_, _, err = w.CreateInvite(w.asked(id, ada, "OMAR@x.example", service.Member))
	is(t, "ORG-AC11 a member is invited", err, service.ErrAlreadyMember)
	_, _, err = w.CreateInvite(w.asked(id, omar, "one@x.example", service.Member))
	is(t, "ORG-AC13 an admin replaces an owner's", err, service.ErrOwnersInvite)

	// One to an address that has one takes the place of that, and no further one.
	_, waits, err = w.CreateInvite(w.asked(id, ada, "TWO@x.example", service.Admin))
	is(t, "ORG-AC11 an invite is replaced when all places are taken", err, nil)
	same(t, "ORG-AC11 those that wait", w.waiting(id), []string{"TWO@x.example", "one@x.example"})

	// A place that is given back is free at once, whichever way.
	_, err = w.TakeBackInvite(id, waits.ID, ada.ID)
	w.must(err)
	_, _, err = w.CreateInvite(w.asked(id, omar, "three@x.example", service.Member))
	is(t, "ORG-AC11 after one was taken back", err, nil)
	w.must(w.RemoveMember(id, omar.ID, ada.ID)) // and his invite goes with him
	w.invites(id, ada, "four@x.example", service.Member)
	w.invites(id, ada, "five@x.example", service.Member)
	_, _, err = w.CreateInvite(w.asked(id, ada, "six@x.example", service.Member))
	noPlace(t, "ORG-AC11 with one member and three invites", err, 4, 4)
	w.now = w.now.Add(7 * day)
	_, _, err = w.CreateInvite(w.asked(id, ada, "six@x.example", service.Member))
	is(t, "ORG-AC11 after the invites ended", err, nil)

	// Another plan or an exception counts from then on, without a new start.
	other := w.organization("Other", mia)
	w.except(other, plan.Change{Users: ptr(1)}, w.now.Add(day), "a test")
	_, _, err = w.CreateInvite(w.asked(other, mia, "one@x.example", service.Member))
	noPlace(t, "ORG-AC11 where only one fits", err, 1, 1)
	w.must(w.PutOnPlan(other, big))
	w.must(w.EndException(other))
	_, _, err = w.CreateInvite(w.asked(other, mia, "one@x.example", service.Member))
	is(t, "ORG-AC11 on a bigger plan", err, nil)
}

// TestAnInviteIsSentAgainOverThePlan: it takes the place of the one that waits, and none more,
// also where a smaller plan has fewer places than are taken.
func TestAnInviteIsSentAgainOverThePlan(t *testing.T) { // ORG-AC11
	t.Parallel()
	w := newWorld(t)
	ada, omar := w.account("ada"), w.account("omar")
	id := w.organization("Boxworks", ada)
	w.joins(id, ada, omar, service.Admin)
	first := w.invites(id, omar, "one@x.example", service.Member)
	w.invites(id, ada, "two@x.example", service.Member)
	w.except(id, plan.Change{Users: ptr(1)}, w.now.Add(30*day), "a test")
	raw, _, err := w.CreateInvite(w.asked(id, omar, "ONE@x.example", service.Admin))
	is(t, "ORG-AC11 sent again with 4 of 1 taken", err, nil)
	is(t, "ORG-AC11 the link from before", second(w.LookAtInvite(first)), service.ErrNotFound)
	is(t, "ORG-AC11 the new link", second(w.LookAtInvite(raw)), nil)
	_, _, err = w.CreateInvite(w.asked(id, ada, "three@x.example", service.Member))
	noPlace(t, "ORG-AC11 one more", err, 4, 1)
	// One whose time is over has no place to give.
	w.now = w.now.Add(7 * day)
	_, _, err = w.CreateInvite(w.asked(id, ada, "one@x.example", service.Member))
	noPlace(t, "ORG-AC11 again after its week", err, 2, 1)
}

func TestOfTwoInvitesForTheLastPlaceOneIsSent(t *testing.T) { // ORG-AC11
	t.Parallel()
	for range 5 {
		w := newWorld(t)
		ada, omar := w.account("ada"), w.account("omar")
		id := w.organization("Boxworks", ada)
		w.joins(id, ada, omar, service.Admin)
		w.invites(id, ada, "first@x.example", service.Member)
		sends := func(by access.User, email string) func(m *service.Main) error {
			i := w.asked(id, by, email, service.Member)
			return func(m *service.Main) error { return third(m.CreateInvite(i)) }
		}
		got := w.atOnce(sends(ada, "a@x.example"), sends(omar, "b@x.example"), sends(ada, "c@x.example"))
		sent := 0
		for _, err := range got {
			if err == nil {
				sent++
			} else {
				noPlace(t, "ORG-AC11 one that came too late", err, 4, 4)
			}
		}
		same(t, "ORG-AC11 the invites that were sent for one place", sent, 1)
		same(t, "ORG-AC11 those that wait", len(w.waiting(id)), 2)
	}
}

// TestAnInviteWaitsUntilThereIsAPlace: a plan can have fewer people by the time somebody
// joins. The invite's own place is theirs, so it is no further one.
func TestAnInviteWaitsUntilThereIsAPlace(t *testing.T) { // ORG-AC11
	t.Parallel()
	for how, joins := range waysToJoin {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			ada, omar := w.account("ada"), w.account("omar")
			mia := w.account("mia")
			id := w.organization("Boxworks", ada)
			w.joins(id, ada, omar, service.Member)
			raw, made, err := w.CreateInvite(w.asked(id, ada, "mia@x.example", service.Member))
			w.must(err)
			people := func(n int) {
				t.Helper()
				w.except(id, plan.Change{Users: &n}, w.now.Add(30*day), "a test")
			}
			people(2)
			kept := dbfail.Keep(t, w.DB())
			noPlace(t, "ORG-AC11 joining when the last place is gone", second(joins(w.Main, raw, made.ID, mia.ID)), 2, 2)
			if changed := kept.Changed(); changed != "" {
				t.Errorf("ORG-AC11 the refusal changed\n%s", changed)
			}
			same(t, "ORG-AC11 the invite goes on waiting", w.waiting(id), []string{"mia@x.example"})
			people(3) // the last one, which the invite itself holds
			joined, err := joins(w.Main, raw, made.ID, mia.ID)
			if err != nil || joined.Role != service.Member || joined.Organization != id {
				t.Errorf("ORG-AC11 with a place again they join as %+v, %v", joined, err)
			}
			same(t, "ORG-AC11 the people", w.people(id), "ada=owner mia=member omar=member")
		})
	}
}

// waysToJoin is by the link of the letter, and by the invite's id from the menu.
var waysToJoin = map[string]func(m *service.Main, raw, id, userID string) (service.Membership, error){
	"by the link": func(m *service.Main, raw, _, userID string) (service.Membership, error) { return m.Join(raw, userID) },
	"by the menu": func(m *service.Main, _, id, userID string) (service.Membership, error) {
		return m.JoinInvited(id, userID)
	},
}

// TestTheLastPlaceAsPeopleJoinAndAreInvited: whoever has an invite keeps the place, however
// many ask for one at that moment.
func TestTheLastPlaceAsPeopleJoinAndAreInvited(t *testing.T) { // ORG-AC11
	t.Parallel()
	for i := range 5 {
		w := newWorld(t)
		ada, omar, mia := w.account("ada"), w.account("omar"), w.account("mia")
		id := w.organization("Boxworks", ada)
		w.joins(id, ada, omar, service.Admin)
		w.invites(id, ada, "waits@x.example", service.Member)
		raw := w.invites(id, ada, mia.Username, service.Member)
		late := w.asked(id, omar, fmt.Sprintf("late%d@x.example", i), service.Member)
		got := w.atOnce(
			func(m *service.Main) error { return second(m.Join(raw, mia.ID)) },
			func(m *service.Main) error { return third(m.CreateInvite(late)) })
		is(t, "ORG-AC11 whoever was invited joins", got[0], nil)
		noPlace(t, "ORG-AC11 another is invited meanwhile", got[1], 4, 4)
		u, err := w.Usage(id)
		w.must(err)
		same(t, "ORG-R14 the people in use", u.Users, 4)
	}
}

func TestAPlanWithFewerPeopleTakesNobodyOut(t *testing.T) { // ORG-AC11, ORG-R14
	t.Parallel()
	w := newWorld(t)
	ada, omar, mia := w.account("ada"), w.account("omar"), w.account("mia")
	id := w.organization("Boxworks", ada)
	w.joins(id, ada, omar, service.Admin)
	w.joins(id, ada, mia, service.Member)
	w.invites(id, ada, "waits@x.example", service.Member)
	w.except(id, plan.Change{Users: ptr(1)}, w.now.Add(30*day), "a test")
	same(t, "ORG-R14 the people", w.people(id), "ada=owner mia=member omar=admin")
	same(t, "ORG-R14 the invites", w.waiting(id), []string{"waits@x.example"})
	// Whoever is there can be given another role and taken out as before.
	is(t, "ORG-R14 another role", w.SetRole(id, mia.ID, service.Admin, ada.ID), nil)
	is(t, "ORG-R14 out", w.RemoveMember(id, mia.ID, omar.ID), nil)
	_, _, err := w.CreateInvite(w.asked(id, ada, "new@x.example", service.Member))
	noPlace(t, "ORG-AC11 one more", err, 3, 1)
}
