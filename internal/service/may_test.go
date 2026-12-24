package service_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/service"
)

// Who may change the people of an organization (ORG §5a): asked in the write that changes
// them, of the role somebody has then.

// crew is an organization with two of each role, and somebody who owns another one.
func crew(t *testing.T) (w *world, id string, who map[string]access.User) {
	t.Helper()
	w, who = newWorld(t), map[string]access.User{}
	for _, name := range []string{"ada", "bob", "omar", "nina", "mia", "lea", "eve"} {
		who[name] = w.account(name)
	}
	id = w.organization("Boxworks", who["ada"])
	w.must(w.PutOnPlan(id, big))
	w.organization("Elsewhere", who["eve"])
	for name, role := range map[string]service.Role{"bob": service.Owner, "omar": service.Admin, "nina": service.Admin, "mia": service.Member, "lea": service.Member} {
		w.joins(id, who["ada"], who[name], role)
	}
	return w, id, who
}

func TestWhoMayChangeWhom(t *testing.T) { // ORG-AC12, ORG-AC11, ORG-R7
	t.Parallel()
	w, id, who := crew(t)
	const everybody = "ada=owner bob=owner lea=member mia=member nina=admin omar=admin"
	same(t, "who is there", w.people(id), everybody)
	kept := dbfail.Keep(t, w.DB())
	const o, a, m = service.Owner, service.Admin, service.Member
	may, not, owners := error(nil), service.ErrMayNot, service.ErrOwnersOnly
	const removed = service.Role("")
	for _, tc := range []struct {
		by, whom string
		to       service.Role
		want     error
	}{
		{"ada", "bob", a, may}, {"ada", "bob", m, may}, {"ada", "bob", removed, may},
		{"ada", "omar", o, may}, {"ada", "omar", m, may}, {"ada", "omar", removed, may},
		{"ada", "mia", o, may}, {"ada", "mia", a, may}, {"ada", "mia", removed, may},
		{"ada", "ada", a, may}, {"ada", "ada", m, may}, {"ada", "ada", removed, may},
		{"omar", "ada", a, owners}, {"omar", "ada", m, owners}, {"omar", "ada", o, owners}, {"omar", "ada", removed, owners},
		{"omar", "nina", m, may}, {"omar", "nina", removed, may}, {"omar", "nina", o, owners},
		{"omar", "mia", a, may}, {"omar", "mia", removed, may}, {"omar", "mia", o, owners},
		{"omar", "omar", m, may}, {"omar", "omar", removed, may}, {"omar", "omar", o, owners},
		{"mia", "ada", m, not}, {"mia", "ada", removed, not}, {"mia", "omar", m, not}, {"mia", "omar", removed, not},
		{"mia", "lea", a, not}, {"mia", "lea", removed, not}, {"mia", "mia", o, not}, {"mia", "mia", a, not}, {"mia", "mia", m, not},
		{"mia", "mia", removed, may}, // leaving is for everybody
		{"eve", "mia", a, not}, {"eve", "mia", removed, not}, {"eve", "ada", m, not}, {"eve", "ada", removed, not},
		{"eve", "eve", o, not}, {"nobody", "mia", removed, not}, {"", "mia", a, not},
		// Who may not is told that, and not whether somebody is there.
		{"mia", "eve", removed, not}, {"mia", "nobody", a, not},
		{"ada", "eve", removed, service.ErrNotFound}, {"omar", "eve", m, service.ErrNotFound}, {"omar", "nobody", o, service.ErrNotFound},
	} {
		what := fmt.Sprintf("ORG-AC12 %s makes %s %q", tc.by, tc.whom, tc.to)
		idOf := func(name string) string {
			if u, ok := who[name]; ok {
				return u.ID
			}
			return name
		}
		if tc.to == removed {
			is(t, what, w.RemoveMember(id, idOf(tc.whom), idOf(tc.by)), tc.want)
		} else {
			is(t, what, w.SetRole(id, idOf(tc.whom), tc.to, idOf(tc.by)), tc.want)
		}
		got := map[string]service.Role{}
		all, err := w.Members(id)
		w.must(err)
		for _, one := range all {
			got[one.UserID] = one.Role
		}
		want := tc.to
		if tc.want != nil {
			want = map[string]service.Role{"ada": o, "bob": o, "omar": a, "nina": a, "mia": m, "lea": m}[tc.whom]
		}
		if got[idOf(tc.whom)] != want {
			t.Errorf("%s: they are %q now, want %q", what, got[idOf(tc.whom)], want)
		}
		if changed := kept.Changed(); tc.want != nil && changed != "" {
			t.Errorf("%s was refused, and changed\n%s", what, changed)
		}
		kept.Back()
	}
	same(t, "in the end", w.people(id), everybody)
}

// TestTheRoleOfTheMomentDecides: what two people do to each other ends as one of the two
// orders would have it, and never as both.
func TestTheRoleOfTheMomentDecides(t *testing.T) { // ORG-AC12, ORG-AC13, E2
	t.Parallel()
	type do = func(m *service.Main, id string, who map[string]access.User) error
	removes := func(by, whom string) do {
		return func(m *service.Main, id string, who map[string]access.User) error {
			return m.RemoveMember(id, who[whom].ID, who[by].ID)
		}
	}
	makes := func(by, whom string, role service.Role) do {
		return func(m *service.Main, id string, who map[string]access.User) error {
			return m.SetRole(id, who[whom].ID, role, who[by].ID)
		}
	}
	invites := func(m *service.Main, id string, who map[string]access.User) error {
		_, _, err := m.CreateInvite(service.Invite{Organization: id, Email: "new@x.example", Role: service.Member, By: who["omar"].ID, Until: noon.Add(1e12)})
		return err
	}
	for what, tc := range map[string]struct {
		first, second do
		// What the two answer and who is there when the first comes first, and the other way.
		ends [2]string
	}{
		"two admins remove each other": {removes("omar", "nina"), removes("nina", "omar"),
			[2]string{"<nil>, may not: ada omar", "may not, <nil>: ada nina"}},
		"an admin becomes a member as he removes somebody": {makes("ada", "omar", service.Member), removes("omar", "nina"),
			[2]string{"<nil>, may not: ada nina omar", "<nil>, <nil>: ada omar"}},
		"an admin is removed as he makes somebody one": {removes("ada", "omar"), makes("omar", "nina", service.Member),
			[2]string{"<nil>, may not: ada nina", "<nil>, <nil>: ada nina"}},
		"an admin becomes a member as he invites": {makes("ada", "omar", service.Member), invites,
			[2]string{"<nil>, may not: ada nina omar", "<nil>, <nil>: ada nina omar"}},
		"somebody becomes an owner as an admin removes them": {makes("ada", "nina", service.Owner), removes("omar", "nina"),
			[2]string{"<nil>, owners only: ada nina omar", "not there, <nil>: ada omar"}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			for range 5 {
				w := newWorld(t)
				who := map[string]access.User{"ada": w.account("ada"), "omar": w.account("omar"), "nina": w.account("nina")}
				id := w.organization("Boxworks", who["ada"])
				w.joins(id, who["ada"], who["omar"], service.Admin)
				w.joins(id, who["ada"], who["nina"], service.Admin)
				at := func(do do) func(m *service.Main) error {
					return func(m *service.Main) error { return do(m, id, who) }
				}
				var said []string
				for _, err := range w.atOnce(at(tc.first), at(tc.second)) {
					said = append(said, refusalOf(t, err))
				}
				var there []string
				all, err := w.Members(id)
				w.must(err)
				for _, one := range all {
					there = append(there, one.Email[:len(one.Email)-len("@x.example")])
				}
				slices.Sort(there)
				if end := fmt.Sprintf("%s, %s: %s", said[0], said[1], strings.Join(there, " ")); end != tc.ends[0] && end != tc.ends[1] {
					t.Errorf("E2 %s ends as %q, want one of %q", what, end, tc.ends)
				}
				if waits := w.waiting(id); len(waits) > 0 && role(w, id, who["omar"].ID) != service.Admin {
					t.Errorf("ORG-D15 an invite of who may send none waits: %q", waits)
				}
			}
		})
	}
}

// refusalOf is an error in a word, for a table.
func refusalOf(t *testing.T, err error) string {
	t.Helper()
	for of, word := range map[error]string{service.ErrMayNot: "may not", service.ErrMayNotInvite: "may not", service.ErrOwnersOnly: "owners only", service.ErrNotFound: "not there"} {
		if errors.Is(err, of) {
			return word
		}
	}
	return fmt.Sprint(err)
}
