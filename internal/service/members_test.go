package service_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/service"
)

func TestTheLastOwnerStays(t *testing.T) { // ORG-AC13, ORG-R8
	t.Parallel()
	w := newWorld(t)
	ada, omar, mia := w.account("ada"), w.account("omar"), w.account("mia")
	id := w.organization("Boxworks", ada)
	w.joins(id, ada, omar, service.Admin)
	w.joins(id, ada, mia, service.Member)
	elsewhere := w.organization("Elsewhere", omar) // whose owner is no owner here

	is(t, "ORG-AC13 the last owner is removed", w.RemoveMember(id, ada.ID, ada.ID), service.ErrLastOwner)
	is(t, "ORG-AC13 the last owner becomes an admin", w.SetRole(id, ada.ID, service.Admin, ada.ID), service.ErrLastOwner)
	is(t, "ORG-AC13 the last owner becomes a member", w.SetRole(id, ada.ID, service.Member, ada.ID), service.ErrLastOwner)
	is(t, "ORG-AC13 the last owner stays one", w.SetRole(id, ada.ID, service.Owner, ada.ID), nil)
	same(t, "ORG-AC13 after the refusals", w.people(id), "ada=owner mia=member omar=admin")
	same(t, "ORG-AC13 in the other one", w.people(elsewhere), "omar=owner")

	w.must(w.SetRole(id, omar.ID, service.Owner, ada.ID))
	is(t, "ORG-AC13 one of two owners leaves", w.RemoveMember(id, ada.ID, ada.ID), nil)
	is(t, "ORG-AC13 then the other", w.RemoveMember(id, omar.ID, omar.ID), service.ErrLastOwner)
	same(t, "ORG-AC13 in the end", w.people(id), "mia=member omar=owner")
}

func TestARoleIsWhatItIsNow(t *testing.T) { // ORG-AC14, E2
	t.Parallel()
	w := newWorld(t)
	ada, omar := w.account("ada"), w.account("omar")
	id, theirs := w.organization("Boxworks", ada), w.organization("Theirs", omar)
	beside := w.opened() // a command, or another tab
	for _, step := range []struct {
		what string
		do   func() error
		want service.Role
	}{
		{"before the invite", func() error { return nil }, ""},
		{"joined", func() error { w.joins(id, ada, omar, service.Member); return nil }, service.Member},
		{"made an admin", func() error { return beside.SetRole(id, omar.ID, service.Admin, ada.ID) }, service.Admin},
		{"made an owner", func() error { return beside.SetRole(id, omar.ID, service.Owner, ada.ID) }, service.Owner},
		{"made a member", func() error { return beside.SetRole(id, omar.ID, service.Member, ada.ID) }, service.Member},
		{"removed", func() error { return beside.RemoveMember(id, omar.ID, ada.ID) }, ""},
	} {
		w.must(step.do())
		same(t, "E2 "+step.what, role(w, id, omar.ID), step.want)
		same(t, "E2 "+step.what+", in his own", role(w, theirs, omar.ID), service.Owner)
		all, err := w.MembershipsOf(omar.ID)
		w.must(err)
		got := map[string]service.Role{}
		for _, one := range all {
			got[one.Organization] = one.Role
		}
		want := map[string]service.Role{theirs: service.Owner}
		if step.want != "" {
			want[id] = step.want
		}
		same(t, "ORG-R5 "+step.what+", all of his", got, want)
	}
	for _, who := range []string{omar.ID, "nobody", ""} {
		_, errOf := w.Role(id, who)
		_, errNone := w.Role("nothing", who)
		is(t, "ORG-R6 a role in one that is there", errOf, service.ErrNotFound)
		is(t, "ORG-R6 a role in one that never was", errNone, service.ErrNotFound)
	}
}

func TestARoleThatIsNoneIsRefused(t *testing.T) { // ORG-AC13
	t.Parallel()
	w := newWorld(t)
	ada, omar := w.account("ada"), w.account("omar")
	id := w.organization("Boxworks", ada)
	w.joins(id, ada, omar, service.Admin)
	for _, none := range []service.Role{"", "Owner", "root"} {
		if err := w.SetRole(id, omar.ID, none, ada.ID); err == nil {
			t.Errorf("ORG-AC13 the role %q is given", none)
		}
		if _, _, err := w.CreateInvite(service.Invite{Organization: id, Email: "mia@x.example", Role: none, By: ada.ID, Until: w.now.Add(1e12)}); err == nil {
			t.Errorf("ORG-AC13 somebody is invited as %q", none)
		}
	}
	is(t, "ORG-AC13 a role for nobody of it", w.SetRole(id, "nobody", service.Admin, ada.ID), service.ErrNotFound)
	is(t, "ORG-AC13 taking out nobody of it", w.RemoveMember(id, "nobody", ada.ID), service.ErrNotFound)
	same(t, "ORG-AC13 the people", w.people(id), "ada=owner omar=admin")
}

// TestWhatEndsWithAPerson: their tokens, connected apps and half made connections of this
// organization, for good; those of their other organizations stay.
func TestWhatEndsWithAPerson(t *testing.T) { // ORG-AC14, ORG-R9
	t.Parallel()
	w := newWorld(t)
	ada, omar := w.account("ada"), w.account("omar")
	here, there := w.organization("Here", ada), w.organization("There", omar)
	w.joins(here, ada, omar, service.Admin)
	session, err := w.CreateSession(omar, 1e12)
	w.must(err)

	type of struct {
		token, code, client string
		app                 access.TokenPair
	}
	made := func(id string, who access.User) (o of) {
		o.token = w.token(id, who)
		o.client, o.app = w.app(id, who)
		o.code = w.code(id, who, o.client)
		return o
	}
	his, elsewhere, hers := made(here, omar), made(there, omar), made(here, ada)

	w.must(w.RemoveMember(here, omar.ID, ada.ID))
	ended := func(when string) {
		t.Helper()
		for what, raw := range map[string]string{"token": his.token, "app": his.app.Access} {
			if at, ok := w.lives(raw); ok {
				t.Errorf("ORG-AC14 %s, his %s works, in %q", when, what, at)
			}
		}
		_, err := w.RefreshGrant(his.app.Refresh, his.client)
		is(t, "ORG-AC14 "+when+", his app renews its access", err, service.ErrNotFound)
		if _, err := w.ExchangeAuthCode(his.code, acceptAll); err == nil {
			t.Errorf("ORG-AC14 %s, what he allowed before lets an app in", when)
		}
	}
	ended("after he was removed")
	w.joins(here, ada, omar, service.Owner)
	ended("invited again")
	tokens, err := w.For(here).ListAPITokens(omar.ID)
	w.must(err)
	grants, err := w.For(here).ListOAuthGrants(omar.ID)
	w.must(err)
	same(t, "ORG-AC14 what is listed as his", len(tokens)+len(grants), 0)

	for whose, o := range map[string]of{"his in the other organization": elsewhere, "hers": hers} {
		for what, raw := range map[string]string{"token": o.token, "app": o.app.Access} {
			if _, ok := w.lives(raw); !ok {
				t.Errorf("ORG-AC14 the %s, %s, ended too", what, whose)
			}
		}
		_, err := w.RefreshGrant(o.app.Refresh, o.client)
		is(t, "ORG-AC14 the app, "+whose+", renews its access", err, nil)
		_, err = w.ExchangeAuthCode(o.code, acceptAll)
		is(t, "ORG-AC14 what was allowed, "+whose, err, nil)
	}
	if who, err := w.GetSession(session); err != nil || who != omar.ID {
		t.Errorf("ORG-AC14 he is signed out of his other organizations: %v", err)
	}
}

// TestInvitesEndWithWhoeverMayNoLongerSendThem, or somebody removed comes back by one (ORG-D15).
func TestInvitesEndWithWhoeverMayNoLongerSendThem(t *testing.T) { // ORG-AC14
	t.Parallel()
	for what, tc := range map[string]struct {
		is   service.Role
		do   func(w *world, id, who string) error
		left []string // of an invite as an owner, if he may send it, and one as a member
	}{
		"an admin is removed":       {service.Admin, (*world).removes, nil},
		"an owner is removed":       {service.Owner, (*world).removes, nil},
		"an admin becomes a member": {service.Admin, becomes(service.Member), nil},
		"an owner becomes a member": {service.Owner, becomes(service.Member), nil},
		// An admin may not invite an owner (ORG §5a).
		"an owner becomes an admin": {service.Owner, becomes(service.Admin), []string{"asmember@x.example"}},
		"an admin becomes an owner": {service.Admin, becomes(service.Owner), []string{"asmember@x.example"}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			ada, omar, eve := w.account("ada"), w.account("omar"), w.account("eve")
			id, his := w.organization("Boxworks", ada), w.organization("His", omar)
			w.must(w.PutOnPlan(id, big)) // with a place for everybody
			w.joins(id, ada, omar, tc.is)
			back := w.invites(id, omar, "asmember@x.example", service.Member)
			if tc.is == service.Owner {
				w.invites(id, omar, "eve@x.example", service.Owner)
			}
			w.invites(id, ada, "hers@x.example", service.Member)
			w.invites(his, omar, "other@x.example", service.Owner)
			w.must(tc.do(w, id, omar.ID))
			want := append([]string{"hers@x.example"}, tc.left...)
			slices.Sort(want)
			same(t, "ORG-AC14 those that wait", w.waiting(id), want)
			same(t, "ORG-AC14 those of his own", w.waiting(his), []string{"other@x.example"})
			if tc.left == nil {
				_, err := w.LookAtInvite(back)
				is(t, "ORG-AC14 one that ended", err, service.ErrNotFound)
				_, err = w.Join(back, eve.ID)
				is(t, "ORG-AC14 joining by one that ended", err, service.ErrNotFound)
			}
		})
	}
}

// TestNobodyComesBackByAnInviteFromBefore they were taken out, or their account was deleted:
// not by one that went to the address they have by then, nor by one to an address they had.
func TestNobodyComesBackByAnInviteFromBefore(t *testing.T) { // ORG-AC14, M1
	t.Parallel()
	for how, goes := range map[string]func(w *world, id, who string) error{
		"taken out":           (*world).removes,
		"the account deleted": func(w *world, _, who string) error { return w.DeleteUser(who) },
	} {
		for when, later := range map[string][]string{
			"the address they have": {"now@x.example"},
			"an address they had":   {"now@x.example", "later@x.example"},
		} {
			t.Run(how+", an invite to "+when, func(t *testing.T) {
				t.Parallel()
				w := newWorld(t)
				ada, omar, eve := w.account("ada"), w.account("omar"), w.account("eve")
				id, other := w.organization("Boxworks", ada), w.organization("Other", eve)
				w.joins(id, ada, omar, service.Member)
				back := w.invites(id, ada, "NOW@x.example", service.Admin)
				w.invites(id, ada, "hers@x.example", service.Member)
				elsewhere := w.invites(other, eve, "now@x.example", service.Member)
				for _, email := range later {
					w.emailBecomes(omar, email)
				}
				w.must(goes(w, id, omar.ID))
				same(t, "M1 the invites that wait", w.waiting(id), []string{"hers@x.example"})

				again := omar
				if how == "taken out" {
					w.emailBecomes(omar, "now@x.example")
				} else {
					again = w.account("now")
				}
				_, err := w.Join(back, again.ID)
				is(t, "M1 joining by the invite from before", err, service.ErrNotFound)
				same(t, "M1 the people", w.people(id), "ada=owner")

				// An invite from after that is a new one, and another organization's is its own.
				w.joins(id, ada, access.User{ID: again.ID, Username: "now@x.example"}, service.Member)
				same(t, "M1 invited again", w.people(id), "ada=owner now=member")
				if how == "taken out" && len(later) == 1 {
					_, err = w.Join(elsewhere, again.ID)
					is(t, "M1 the other organization's", err, nil)
				}
			})
		}
	}
}

// emailBecomes gives an account another email, as T7 will.
func (w *world) emailBecomes(who access.User, email string) {
	w.t.Helper()
	_, err := w.DB().Exec("UPDATE users SET username = ? WHERE id = ?", email, who.ID)
	w.must(err)
}

// anOwner is one of an organization, and another than who.
func (w *world) anOwner(id, who string) string {
	w.t.Helper()
	all, err := w.Members(id)
	w.must(err)
	for _, one := range all {
		if one.Role == service.Owner && one.UserID != who {
			return one.UserID
		}
	}
	w.t.Fatalf("%s has no other owner than %s", id, who)
	return ""
}

func (w *world) removes(id, who string) error { return w.RemoveMember(id, who, w.anOwner(id, who)) }

func becomes(role service.Role) func(w *world, id, who string) error {
	return func(w *world, id, who string) error { return w.SetRole(id, who, role, w.anOwner(id, who)) }
}

// TestWhateverHappensAnOrganizationHasAnOwner has five people and two organizations go
// through anything that can be done, in any order, and after each step compares all that is
// there with what the rules say: who is what, whose tokens work, which invites wait.
func TestWhateverHappensAnOrganizationHasAnOwner(t *testing.T) { // ORG-AC13, ORG-AC14
	t.Parallel()
	seed := rand.Uint64()
	random := rand.New(rand.NewPCG(seed, 0))
	w := newWorld(t)
	var people []access.User
	for _, name := range []string{"ada", "omar", "mia", "eve", "jon"} {
		people = append(people, w.account(name))
	}
	roles := []service.Role{service.Owner, service.Admin, service.Member}
	type invite struct {
		to, by int
		role   service.Role
		raw    string
		id     string
	}
	type organization struct {
		id      string
		is      map[int]service.Role
		tokens  map[string]int // those that work, and whose they are
		invites []invite
	}
	all := []*organization{}
	for i := range 2 {
		all = append(all, &organization{id: w.organization("Boxworks", people[i]), is: map[int]service.Role{i: service.Owner}, tokens: map[string]int{}})
	}
	for _, o := range all {
		w.must(w.PutOnPlan(o.id, big)) // with a place for everybody
	}
	var gone []string // tokens that ended
	owners := func(o *organization) (n int) {
		for _, one := range o.is {
			if one == service.Owner {
				n++
			}
		}
		return n
	}
	may := func(role, to service.Role) bool {
		return role == service.Owner || role == service.Admin && to != service.Owner
	}

	var steps []string
	for range 250 {
		o, who, as, by := all[random.IntN(2)], random.IntN(len(people)), roles[random.IntN(3)], random.IntN(len(people))
		now, member := o.is[who]
		// change is what §5a says of somebody who gives a member another role or takes them out.
		change := func(owners bool) error {
			switch asks := o.is[by]; {
			case asks != service.Owner && asks != service.Admin:
				return service.ErrMayNot
			case !member:
				return service.ErrNotFound
			case asks == service.Admin && owners:
				return service.ErrOwnersOnly
			}
			return nil
		}
		var step string
		var got, want error
		switch random.IntN(6) {
		case 0:
			step = fmt.Sprint(by, " removes ", who)
			got = w.RemoveMember(o.id, people[who].ID, people[by].ID)
			want = change(now == service.Owner)
			if by == who && member {
				want = nil // they leave
			}
			switch {
			case want != nil:
			case now == service.Owner && owners(o) == 1:
				want = service.ErrLastOwner
			default:
				delete(o.is, who)
				for raw, of := range o.tokens {
					if of == who {
						delete(o.tokens, raw)
						gone = append(gone, raw)
					}
				}
			}
		case 1:
			step = fmt.Sprint(by, " makes ", who, " ", as)
			got = w.SetRole(o.id, people[who].ID, as, people[by].ID)
			want = change(now == service.Owner || as == service.Owner)
			switch {
			case want != nil:
			case now == service.Owner && as != service.Owner && owners(o) == 1:
				want = service.ErrLastOwner
			default:
				o.is[who] = as
			}
		case 2:
			step = fmt.Sprint("a token for ", who)
			var raw string
			raw, _, got = w.For(o.id).CreateAPIToken(people[who].ID, "x", nil, nil, 0)
			if !member {
				if got == nil {
					t.Fatalf("seed %d: ORG-R9 a token for nobody of it, after %q", seed, steps)
				}
				got = nil // any error is right
			} else {
				o.tokens[raw] = who
			}
		case 3:
			step = fmt.Sprint(by, " invites ", who, " as ", as)
			var raw string
			var made service.Invite
			waits := slices.IndexFunc(o.invites, func(i invite) bool { return i.to == who })
			raw, made, got = w.CreateInvite(service.Invite{Organization: o.id, Email: people[who].Username, Role: as, By: people[by].ID, Until: w.now.Add(1e15)})
			switch {
			case !may(o.is[by], as):
				want = service.ErrMayNotInvite
			case member:
				want = service.ErrAlreadyMember
			case waits >= 0 && o.is[o.invites[waits].by] == service.Owner && o.is[by] != service.Owner:
				want = service.ErrOwnersInvite
			default:
				o.invites = slices.DeleteFunc(o.invites, func(i invite) bool { return i.to == who })
				o.invites = append(o.invites, invite{who, by, as, raw, made.ID})
			}
		case 4:
			if len(o.invites) == 0 {
				continue
			}
			i := o.invites[random.IntN(len(o.invites))]
			step = fmt.Sprint(i.to, " joins as ", i.role)
			_, got = w.Join(i.raw, people[i.to].ID)
			o.is[i.to] = i.role
			o.invites = slices.DeleteFunc(o.invites, func(other invite) bool { return other.to == i.to })
		case 5:
			if len(o.invites) == 0 {
				continue
			}
			i := o.invites[random.IntN(len(o.invites))]
			step = fmt.Sprint(who, " takes back what ", i.by, " sent to ", i.to)
			_, got = w.TakeBackInvite(o.id, i.id, people[who].ID)
			switch {
			case !may(now, service.Member):
				want = service.ErrMayNotInvite
			case o.is[i.by] == service.Owner && now != service.Owner:
				want = service.ErrOwnersInvite
			default:
				o.invites = slices.DeleteFunc(o.invites, func(other invite) bool { return other.id == i.id })
			}
		}
		steps = append(steps, step)
		o.invites = slices.DeleteFunc(o.invites, func(i invite) bool { return !may(o.is[i.by], i.role) })
		if !errors.Is(got, want) || want == nil && got != nil {
			t.Fatalf("seed %d: it answers %v, want %v, after %q", seed, got, want, steps)
		}
		for n, o := range all {
			var is, waits []string
			for one, role := range o.is {
				name, _, _ := strings.Cut(people[one].Username, "@")
				is = append(is, name+"="+string(role))
			}
			for _, i := range o.invites {
				waits = append(waits, people[i.to].Username)
			}
			slices.Sort(is)
			slices.Sort(waits)
			if got := w.people(o.id); got != strings.Join(is, " ") || !strings.Contains(got, "=owner") {
				t.Fatalf("seed %d: ORG-AC13 in %d there are %s, want %s, after %q", seed, n, got, is, steps)
			}
			if got := w.waiting(o.id); !slices.Equal(got, waits) {
				t.Fatalf("seed %d: ORG-AC14 in %d these invites wait: %q, want %q, after %q", seed, n, got, waits, steps)
			}
			for raw, of := range o.tokens {
				if at, ok := w.lives(raw); !ok || at != o.id {
					t.Fatalf("seed %d: ORG-AC14 in %d a token of %d ended, after %q", seed, n, of, steps)
				}
			}
		}
		for _, raw := range gone {
			if _, ok := w.lives(raw); ok {
				t.Fatalf("seed %d: ORG-AC14 a token works again, after %q", seed, steps)
			}
		}
	}
}
