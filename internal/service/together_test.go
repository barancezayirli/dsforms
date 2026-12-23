package service_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// holdsTheTurn keeps the one turn there is to write from every program, until it lets go.
func (w *world) holdsTheTurn() (letGo func()) {
	w.t.Helper()
	db, err := sql.Open("sqlite", sqlfile.Address(filepath.Join(w.dir, "service.db"), "mode=rw&_pragma=busy_timeout(5000)"))
	w.must(err)
	db.SetMaxOpenConns(1)
	_, err = db.Exec("BEGIN IMMEDIATE")
	w.must(err)
	w.t.Cleanup(func() { db.Close() })
	return func() {
		w.t.Helper()
		w.must(db.Close()) // which rolls back what it began, and it wrote nothing
	}
}

// atOnce has things done at the same moment, each by a program of its own, such as the server
// and the commands beside it: the writes of one program wait for each other before they begin. They all begin while a third has the turn to write, so each has
// looked at what there is before any of them could change it. What they answer comes in the
// order of the things.
func (w *world) atOnce(things ...func(m *service.Main) error) []error {
	w.t.Helper()
	programs := []*service.Main{w.Main}
	for len(programs) < len(things) {
		programs = append(programs, w.opened())
	}
	letGo := w.holdsTheTurn()
	type answer struct {
		n   int
		err error
	}
	answers := make(chan answer, len(things))
	for n, do := range things {
		go func() { answers <- answer{n, do(programs[n])} }()
	}
	// Each has a connection when it has begun, or has answered already.
	const patience = 20 * time.Second // a write waits for longer
	begun := func() int {
		n := len(answers)
		for _, one := range programs {
			n += one.DB().Stats().InUse
		}
		return n
	}
	for deadline := time.Now().Add(patience); begun() < len(things); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			w.t.Fatalf("after %s only %d of %d have begun", patience, begun(), len(things))
		}
	}
	letGo()
	out := make([]error, len(things))
	for range things {
		one := <-answers
		out[one.n] = one.err
	}
	return out
}

// oneOf fails unless one of them was done and each other one was refused with refusal.
func oneOf(t *testing.T, what string, got []error, refusal error) {
	t.Helper()
	done := 0
	for _, err := range got {
		switch {
		case err == nil:
			done++
		case !errors.Is(err, refusal):
			t.Errorf("%s: one is refused with %v, want %v", what, err, refusal)
		}
	}
	if done != 1 {
		t.Errorf("%s: %d are done, want one: %v", what, done, got)
	}
}

// TestTwoOwnersAtTheSameMoment is what a check on a page can't keep: one of the two is
// refused, and an owner is left.
func TestTwoOwnersAtTheSameMoment(t *testing.T) { // ORG-AC13
	t.Parallel()
	type do = func(id string, ada, omar access.User) func(m *service.Main) error
	removes := func(second bool) do {
		return func(id string, ada, omar access.User) func(m *service.Main) error {
			who := ada
			if second {
				who = omar
			}
			return func(m *service.Main) error { return m.RemoveMember(id, who.ID) }
		}
	}
	lowers := func(role service.Role) do {
		return func(id string, ada, omar access.User) func(m *service.Main) error {
			return func(m *service.Main) error { return m.SetRole(id, omar.ID, role) }
		}
	}
	for what, two := range map[string][2]do{
		"both leave":                             {removes(false), removes(true)},
		"they remove each other":                 {removes(true), removes(false)},
		"one leaves and the other is made less":  {removes(false), lowers(service.Member)},
		"one is made an admin, the other leaves": {lowers(service.Admin), removes(false)},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			for range 5 {
				w := newWorld(t)
				ada, omar := w.account("ada"), w.account("omar")
				id := w.organization("Boxworks", ada)
				w.joins(id, ada, omar, service.Owner)
				oneOf(t, "ORG-AC13 "+what, w.atOnce(two[0](id, ada, omar), two[1](id, ada, omar)), service.ErrLastOwner)
				all, err := w.Members(id)
				w.must(err)
				if !slices.ContainsFunc(all, func(m service.Membership) bool { return m.Role == service.Owner }) {
					t.Errorf("ORG-AC13 %s: no owner is left, but %+v", what, all)
				}
			}
		})
	}
}

func TestALinkUsedTwiceAtTheSameMoment(t *testing.T) { // ORG-AC29
	t.Parallel()
	w := newWorld(t)
	ada, mia := w.account("ada"), w.account("mia")
	id := w.organization("Boxworks", ada)

	raw := w.link(ada.ID, service.ResetPassword, time.Hour)
	use := func(m *service.Main) error { _, err := m.UseLink(raw, service.ResetPassword); return err }
	oneOf(t, "ORG-AC29 a link in four tabs", w.atOnce(use, use, use, use), service.ErrNotFound)

	invite := w.invites(id, ada, "mia@x.example", service.Admin)
	join := func(m *service.Main) error { _, err := m.Join(invite, mia.ID); return err }
	oneOf(t, "ORG-AC13 an invite in four tabs", w.atOnce(join, join, join, join), service.ErrNotFound)
	same(t, "ORG-AC13 the people", w.people(id), "ada=owner mia=admin")
}

// TestAnInviteTakenBackAsSomebodyJoins lets them in or not, and says which.
func TestAnInviteTakenBackAsSomebodyJoins(t *testing.T) { // ORG-AC14
	t.Parallel()
	for range 10 {
		w := newWorld(t)
		ada, mia := w.account("ada"), w.account("mia")
		id := w.organization("Boxworks", ada)
		raw, invite, err := w.CreateInvite(service.Invite{Organization: id, Email: mia.Username, Role: service.Member, By: ada.ID, Until: noon.Add(time.Hour)})
		w.must(err)
		var taken bool
		got := w.atOnce(
			func(m *service.Main) error { _, err := m.Join(raw, mia.ID); return err },
			func(m *service.Main) (err error) { taken, err = m.TakeBackInvite(id, invite.ID, ada.ID); return err })
		is(t, "ORG-R7 taking it back", got[1], nil)
		people, want := w.people(id), "ada=owner mia=member"
		if taken {
			is(t, "ORG-R7 joining by one that was taken back", got[0], service.ErrNotFound)
			want = "ada=owner"
		} else {
			is(t, "ORG-R7 joining", got[0], nil)
		}
		same(t, "ORG-R7 the people", people, want)
	}
}

// TestAnOwnerAndAnAdminInviteOneAddressAtTheSameMoment: the owner's is the one that waits,
// whichever comes first.
func TestAnOwnerAndAnAdminInviteOneAddressAtTheSameMoment(t *testing.T) { // ORG-AC14, M2
	t.Parallel()
	for range 5 {
		w := newWorld(t)
		ada, omar := w.account("ada"), w.account("omar")
		id := w.organization("Boxworks", ada)
		w.joins(id, ada, omar, service.Admin)
		invites := func(by access.User, role service.Role) func(m *service.Main) error {
			return func(m *service.Main) error {
				_, _, err := m.CreateInvite(service.Invite{Organization: id, Email: "eve@x.example", Role: role, By: by.ID, Until: noon.Add(time.Hour)})
				return err
			}
		}
		got := w.atOnce(invites(ada, service.Admin), invites(omar, service.Member))
		is(t, "M2 the owner's", got[0], nil)
		if got[1] != nil {
			is(t, "M2 the admin's", got[1], service.ErrOwnersInvite)
		}
		all, err := w.Invites(id)
		w.must(err)
		if len(all) != 1 || all[0].By != ada.ID || all[0].Role != service.Admin {
			t.Errorf("M2 these wait: %+v, want the owner's alone", all)
		}
	}
}

func TestOneEmailSignsUpTwiceAtTheSameMoment(t *testing.T) { // ORG-AC2
	t.Parallel()
	w := newWorld(t)
	signUp := func(email string) func(m *service.Main) error {
		return func(m *service.Main) error { _, err := m.CreateAccount(email, passphrase, "2027-01"); return err }
	}
	oneOf(t, "ORG-AC2 one email in capitals and without", w.atOnce(signUp("ada@x.example"), signUp("Ada@x.example"), signUp("ADA@X.EXAMPLE")), service.ErrEmailTaken)
	people, err := w.ListUsers()
	w.must(err)
	same(t, "ORG-AC2 the accounts", len(people), 1)
}

func TestTwoOrganizationsAreMadeAtTheSameMoment(t *testing.T) { // ORG-AC35
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	makes := func(m *service.Main) error { _, err := m.CreateOrganization("Boxworks", ada.ID); return err }
	oneOf(t, "ORG-AC35 in three tabs", w.atOnce(makes, makes, makes), service.ErrOneOnFirstPlan)
	all, err := w.Organizations()
	w.must(err)
	same(t, "ORG-AC35 the organizations", len(all), 1)
	one := all[0].ID

	got := w.atOnce(makes, func(m *service.Main) error { _, err := m.SetPlan(big, service.PlanChange{First: true}); return err })
	is(t, "ORG-AC35 as another plan becomes the first one", got[0], service.ErrOneOnFirstPlan)
	is(t, "ORG-AC35 another plan becomes the first one", got[1], nil)
	_, err = w.SetPlan(small, service.PlanChange{First: true})
	w.must(err)

	w.must(w.PutOnPlan(one, big))
	oneOf(t, "ORG-AC35 as the first one is put back", w.atOnce(makes, func(m *service.Main) error { return m.PutOnPlan(one, small) }), service.ErrOneOnFirstPlan)
}

// TestNothingIsLeftOfSomebodyWhoIsRemovedMeanwhile: what they make at that moment ends with
// the rest, or is refused.
func TestNothingIsLeftOfSomebodyWhoIsRemovedMeanwhile(t *testing.T) { // ORG-AC14
	t.Parallel()
	for range 10 {
		w := newWorld(t)
		ada, omar := w.account("ada"), w.account("omar")
		id := w.organization("Boxworks", ada)
		w.joins(id, ada, omar, service.Admin)
		client, _ := w.app(id, omar)
		code := w.code(id, omar, client)
		var token string
		var app access.TokenPair
		got := w.atOnce(
			func(m *service.Main) (err error) {
				token, _, err = m.For(id).CreateAPIToken(omar.ID, "x", nil, nil, 0)
				return nil
			},
			func(m *service.Main) (err error) { app, err = m.ExchangeAuthCode(code, acceptAll); return nil },
			func(m *service.Main) error { return m.RemoveMember(id, omar.ID) },
			func(m *service.Main) error {
				_, _, err := m.CreateInvite(service.Invite{Organization: id, Email: "back@x.example", Role: service.Member, By: omar.ID, Until: noon.Add(time.Hour)})
				if errors.Is(err, service.ErrMayNotInvite) {
					return nil
				}
				return err
			})
		same(t, "ORG-AC14 removed, and an invite sent meanwhile", got, []error{nil, nil, nil, nil})
		for what, raw := range map[string]string{"token": token, "app": app.Access} {
			if _, ok := w.lives(raw); ok {
				t.Errorf("ORG-AC14 his %s, made as he was removed, works", what)
			}
		}
		same(t, "ORG-AC14 the invites that wait", w.waiting(id), []string{})
		same(t, "ORG-AC14 the people", w.people(id), "ada=owner")
	}
}

func TestTwoCommandsForOnePlanAtTheSameMoment(t *testing.T) { // ORG-AC16
	t.Parallel()
	w := newWorld(t)
	set := func(id string, c service.PlanChange) func(m *service.Main) error {
		return func(m *service.Main) error { _, err := m.SetPlan(id, c); return err }
	}
	got := w.atOnce(set(small, service.PlanChange{Change: plan.Change{Forms: ptr(7)}}), set(small, service.PlanChange{Change: plan.Change{Users: ptr(8)}}),
		set(big, service.PlanChange{First: true}), set(small, service.PlanChange{First: true}))
	same(t, "ORG-AC16 their answers", got, make([]error, 4))
	plans, err := w.Plans()
	w.must(err)
	same(t, "ORG-AC16 both changes", []int{plans[1].Forms, plans[1].Users}, []int{7, 8})
	if plans[0].First == plans[1].First {
		t.Errorf("ORG-AC16 the first plan is %+v", plans)
	}
}

func TestCopiesOfACountAtTheSameMoment(t *testing.T) { // ORG-R12
	t.Parallel()
	w := newWorld(t)
	id := w.organization("Boxworks", w.account("ada"))
	var copies []func(m *service.Main) error
	for _, n := range []int{3, 9, 1, 7} {
		copies = append(copies, func(m *service.Main) error {
			return m.CopyTally(id, "2027-03", service.Tally{Accepted: n, Held: 10 - n})
		})
	}
	same(t, "E4 their answers", w.atOnce(copies...), make([]error, len(copies)))
	got, err := w.Tally(id, "2027-03")
	w.must(err)
	same(t, "E4 the count", got, service.Tally{Accepted: 9, Held: 9})
}

func TestTwoOrganizationsTakeOneAddress(t *testing.T) { // ORG-R6
	t.Parallel()
	w := newWorld(t)
	one, other := w.organization("One", w.account("ada")), w.organization("Other", w.account("omar"))
	got := w.atOnce(func(m *service.Main) error { return m.AddAddress(one, service.AForm, "f1") },
		func(m *service.Main) error { return m.AddAddress(other, service.AForm, "f1") })
	oneOf(t, "ORG-R6 one id for two", got, service.ErrAddressTaken)
	want := one
	if got[0] != nil {
		want = other
	}
	at, err := w.OrganizationAt("f1")
	if err != nil || at != want {
		t.Errorf("ORG-R6 it leads to %q, %v; want %q", at, err, want)
	}
}
