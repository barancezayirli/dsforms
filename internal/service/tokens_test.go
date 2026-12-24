package service_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Whose tokens and connected apps somebody sees and may end (§5a of the spec). What the page
// makes of it is in hosted_tokens_test.go of the root package.

// office is an organization with two people in each role, each with a token and an app.
type office struct {
	*world
	id     string
	people map[string]access.User
	role   map[string]service.Role
	raw    map[string][2]string // the secret of the token and of the app
	of     map[string][2]string // their ids
}

func anOffice(t *testing.T) office {
	t.Helper()
	w := newWorld(t)
	w.plan(small, settings(30, 40, 50, 14, true, true, true))
	o := office{world: w, people: map[string]access.User{}, raw: map[string][2]string{}, of: map[string][2]string{},
		role: map[string]service.Role{"ada": service.Owner, "omar": service.Owner, "ben": service.Admin, "eve": service.Admin, "mia": service.Member, "jon": service.Member}}
	for name := range o.role {
		o.people[name] = w.account(name)
	}
	o.id = w.organization("Boxworks", o.people["ada"])
	for name, role := range o.role {
		if name != "ada" {
			w.joins(o.id, o.people["ada"], o.people[name], role)
		}
		o.gives(name)
	}
	return o
}

// gives somebody a token and an app.
func (o office) gives(name string) {
	o.t.Helper()
	raw, made, err := o.For(o.id).CreateAPIToken(o.people[name].ID, name, []string{"read"}, nil, 0)
	o.must(err)
	_, pair := o.app(o.id, o.people[name])
	o.raw[name], o.of[name] = [2]string{raw, pair.Access}, [2]string{made.ID, pair.GrantID}
}

func (o office) mayEnd(name string) (whose []string) {
	for other, role := range o.role {
		if other == name || o.role[name] == service.Owner || o.role[name] == service.Admin && role == service.Member {
			whose = append(whose, other)
		}
	}
	slices.Sort(whose)
	return whose
}

func TestWhoseTokensSomebodySees(t *testing.T) { // ORG-AC15, ORG-R7
	t.Parallel()
	o := anOffice(t)
	other := o.organization("Elsewhere", o.people["mia"])
	o.token(other, o.people["mia"])
	o.app(other, o.people["mia"])
	for name, u := range o.people {
		tokens, apps, err := o.TokensFor(o.id, u.ID)
		o.must(err)
		var ofTokens, ofApps []string
		for _, one := range tokens {
			ofTokens = append(ofTokens, one.Name)
			if want := o.people[one.Name]; one.Email != want.Username || one.UserID != want.ID || one.ID != o.of[one.Name][0] || !slices.Equal(one.Scopes, []string{"read"}) {
				t.Errorf("ORG-AC15 %s sees the token %+v of %s", name, one, one.Name)
			}
		}
		for _, one := range apps {
			for owner, them := range o.people {
				if them.ID == one.UserID {
					ofApps = append(ofApps, owner)
					if one.Email != them.Username || one.ID != o.of[owner][1] || one.ClientName != "Claude" {
						t.Errorf("ORG-AC15 %s sees the app %+v of %s", name, one, owner)
					}
				}
			}
		}
		slices.Sort(ofTokens)
		slices.Sort(ofApps)
		same(t, "ORG-AC15 whose tokens "+name+" sees", ofTokens, o.mayEnd(name))
		same(t, "ORG-AC15 whose apps "+name+" sees", ofApps, o.mayEnd(name))
	}
	stranger := o.account("sam")
	for what, who := range map[string]string{"somebody who is not in it": stranger.ID, "nobody": "", "one that never was": "zz-never"} {
		tokens, apps, err := o.TokensFor(o.id, who)
		is(t, "ORG-AC15 "+what, err, service.ErrNotFound)
		same(t, "ORG-AC15 "+what+" sees", len(tokens)+len(apps), 0)
	}
}

func TestWhoseTokensSomebodyEnds(t *testing.T) { // ORG-AC15, ORG-R7
	t.Parallel()
	o := anOffice(t)
	other := o.organization("Elsewhere", o.people["jon"])
	o.joins(other, o.people["jon"], o.people["ada"], service.Owner)
	ends := []func(id, by string) error{func(id, by string) error { return o.EndToken(o.id, id, by) }, func(id, by string) error { return o.EndApp(o.id, id, by) }}
	for by, u := range o.people {
		for of := range o.people {
			for kind, end := range ends {
				what := fmt.Sprintf("ORG-AC15 %s ends the %s of %s", by, []string{"token", "app"}[kind], of)
				may := slices.Contains(o.mayEnd(by), of)
				var want error
				if !may {
					want = service.ErrNotFound
				}
				is(t, what, end(o.of[of][kind], u.ID), want)
				if _, lives := o.lives(o.raw[of][kind]); lives == may {
					t.Errorf("%s: it lives: %v", what, lives)
				}
				if may {
					is(t, what+" twice", end(o.of[of][kind], u.ID), service.ErrNotFound)
				}
			}
			o.gives(of)
		}
	}
	// Named with another organization, where she is an owner too.
	is(t, "ORG-AC15 a token, by an owner of another organization", o.EndToken(other, o.of["mia"][0], o.people["ada"].ID), service.ErrNotFound)
	is(t, "ORG-AC15 an app, by an owner of another organization", o.EndApp(other, o.of["mia"][1], o.people["ada"].ID), service.ErrNotFound)
	for kind, raw := range o.raw["mia"] {
		if in, lives := o.lives(raw); !lives || in != o.id {
			t.Errorf("ORG-AC15 hers ended from another organization: %s", []string{"the token", "the app"}[kind])
		}
	}
}

// TestTheAccessOfAnAppIsNoToken: it is on no list, and ends with its app alone.
func TestTheAccessOfAnAppIsNoToken(t *testing.T) { // ORG-AC15, ORG-R7
	t.Parallel()
	o := anOffice(t)
	var id string
	o.must(o.DB().QueryRow("SELECT id FROM api_tokens WHERE grant_id = ?", o.of["mia"][1]).Scan(&id))
	for _, by := range []string{"mia", "ada"} {
		is(t, "ORG-AC15 "+by+" ends the access of an app as a token", o.EndToken(o.id, id, o.people[by].ID), service.ErrNotFound)
		is(t, "ORG-AC15 "+by+" ends a token as an app", o.EndApp(o.id, o.of["mia"][0], o.people[by].ID), service.ErrNotFound)
	}
	for kind, raw := range o.raw["mia"] {
		if _, lives := o.lives(raw); !lives {
			t.Errorf("ORG-AC15 %s ended all the same", []string{"the token", "the app"}[kind])
		}
	}
}

// TestAnAppOfSomebodyWhoIsRemovedGoesByAge: nobody has let it in any more.
func TestAnAppOfSomebodyWhoIsRemovedGoesByAge(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	o := anOffice(t)
	client := func(name string) (id string) {
		o.must(o.DB().QueryRow("SELECT client_id FROM oauth_grants WHERE id = ?", o.of[name][1]).Scan(&id))
		return id
	}
	gone, stays := client("mia"), client("jon")
	_, err := o.DB().Exec("UPDATE oauth_clients SET created_at = datetime('now', '-2 hours')")
	o.must(err)
	o.must(o.RemoveMember(o.id, o.people["mia"].ID, o.people["ada"].ID))
	o.must(o.CleanExpiredOAuth())
	_, err = o.GetOAuthClient(gone)
	is(t, "E16 the app of somebody who was removed", err, service.ErrNotFound)
	_, err = o.GetOAuthClient(stays)
	is(t, "E16 the app of somebody who is a member", err, nil)
}

// TestWhoMayEndATokenIsReadAsItIsEnded: her role changes while the ending waits for its turn
// to write, so that what was read before would let her.
func TestWhoMayEndATokenIsReadAsItIsEnded(t *testing.T) { // ORG-AC15, E2, E5
	t.Parallel()
	o := anOffice(t)
	beside := o.opened()
	for kind, end := range []func(id, by string) error{func(id, by string) error { return o.EndToken(o.id, id, by) }, func(id, by string) error { return o.EndApp(o.id, id, by) }} {
		what := []string{"a token", "an app"}[kind]
		o.must(o.SetRole(o.id, o.people["ben"].ID, service.Admin, o.people["ada"].ID))
		tx, err := beside.DB().Begin()
		o.must(err)
		_, err = tx.Exec("UPDATE members SET role = 'member' WHERE organization_id = ? AND user_id = ?", o.id, o.people["ben"].ID)
		o.must(err)
		done := make(chan error, 1)
		go func() { done <- end(o.of["mia"][kind], o.people["ben"].ID) }()
		o.must(support.Until("the ending to begin", func() (bool, string, error) {
			n := o.DB().Stats().InUse
			return n > 0 || len(done) > 0, fmt.Sprint(n, " connections in use"), nil
		}))
		o.must(tx.Commit())
		is(t, "E2 made a member while he ends "+what, <-done, service.ErrNotFound)
		if _, lives := o.lives(o.raw["mia"][kind]); !lives {
			t.Errorf("E2 made a member while he ends %s, it is gone", what)
		}
	}
}
