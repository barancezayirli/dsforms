package service_test

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
	_ "modernc.org/sqlite"
)

// The driver of this package's tests: a main database in a folder of its own, on a clock
// the test sets. What is expected comes from the spec (planning/specs/organizations.md),
// the design (planning/designs/phase-2-organizations.md) and the epic's T3.

const passphrase = "a long passphrase"

// The plans here have made-up numbers, and none is one of the service's.
const (
	small = "small" // the first one
	big   = "big"
)

// noon is what the clock says when a test begins, in the middle of a month.
var noon = time.Date(2027, time.March, 14, 12, 0, 0, 0, time.UTC)

type world struct {
	*service.Main
	t   testing.TB
	dir string // HOSTED_DIR
	now time.Time
}

// bare is a new service: no plan, nobody in it.
func bare(t testing.TB) *world {
	t.Helper()
	w := &world{t: t, dir: t.TempDir(), now: noon}
	w.Main = w.opened()
	return w
}

// opened opens the same database once more, as another program beside the server does. It has
// one connection, so whoever holds it and asks for a second is found at once (design E12):
// dbfail.OneConnection.
func (w *world) opened() *service.Main {
	w.t.Helper()
	m, err := service.Open(w.dir)
	if err != nil {
		w.t.Fatal(err)
	}
	m.Now = func() time.Time { return w.now }
	w.t.Cleanup(func() { m.Close() })
	dbfail.OneConnection(w.t, m.DB())
	return m
}

// newWorld is a service with the plans small, which is the first one, and big.
func newWorld(t testing.TB) *world {
	t.Helper()
	w := bare(t)
	w.plan(small, settings(3, 4, 5, 14, 6, true))
	w.plan(big, settings(30, 40, 50, 14, 60, true))
	return w
}

func (w *world) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

// settings is a change that says everything: has is for each feature.
func settings(forms, users, messages, days, emails int, has bool) plan.Change {
	c := plan.Change{Forms: &forms, Users: &users, Messages: &messages, HeldDays: &days, Emails: &emails}
	for _, f := range plan.AllFeatures {
		c = support.Switch(c, f, has)
	}
	return c
}

func (w *world) plan(id string, c plan.Change) service.Plan {
	w.t.Helper()
	name := "The " + id + " one"
	p, err := w.SetPlan(id, service.PlanChange{Name: &name, Change: c})
	w.must(err)
	return p
}

// account is a new one. Its email is name@x.example.
func (w *world) account(name string) access.User {
	w.t.Helper()
	u, err := w.CreateAccount(name+"@x.example", passphrase, "2027-01")
	w.must(err)
	if u.ID == "" {
		w.t.Fatal("the account that was made has no id")
	}
	return u
}

func (w *world) organization(name string, by access.User) string {
	w.t.Helper()
	o, err := w.CreateOrganization(name, by.ID)
	w.must(err)
	return o.ID
}

// invites has an owner or an admin invite somebody, and gives the link.
func (w *world) invites(organization string, by access.User, email string, role service.Role) string {
	w.t.Helper()
	raw, _, err := w.CreateInvite(service.Invite{Organization: organization, Email: email, Role: role, By: by.ID,
		Until: w.now.Add(7 * 24 * time.Hour)})
	w.must(err)
	return raw
}

// joins makes somebody a member, by an invite.
func (w *world) joins(organization string, by, who access.User, role service.Role) {
	w.t.Helper()
	_, err := w.Join(w.invites(organization, by, who.Username, role), who.ID)
	w.must(err)
}

// tally is what was copied of an organization's month.
func (w *world) tally(organization, month string) service.Tally {
	w.t.Helper()
	accepted, held, err := support.Tally(w.DB(), organization, month)
	w.must(err)
	return service.Tally{Accepted: accepted, Held: held}
}

// people says who is what in an organization: "ada=owner mia=member", by name.
func (w *world) people(organization string) string {
	w.t.Helper()
	all, err := w.Members(organization)
	w.must(err)
	var out []string
	for _, one := range all {
		name, _, _ := strings.Cut(one.Email, "@")
		out = append(out, name+"="+string(one.Role))
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// waiting is who was invited and has not answered, by address.
func (w *world) waiting(organization string) (emails []string) {
	w.t.Helper()
	all, err := w.Invites(organization)
	w.must(err)
	for _, one := range all {
		emails = append(emails, one.Email)
	}
	slices.Sort(emails)
	return emails
}

func (w *world) token(organization string, of access.User) string {
	w.t.Helper()
	raw, _, err := w.For(organization).CreateAPIToken(of.ID, "Laptop", []string{"read"}, nil, 0)
	w.must(err)
	return raw
}

// app is an app that somebody connected to an organization.
func (w *world) app(organization string, of access.User) (client string, pair access.TokenPair) {
	w.t.Helper()
	c, err := w.CreateOAuthClient("Claude", []string{"https://claude.example/cb"}, []string{"authorization_code", "refresh_token"})
	w.must(err)
	pair, err = w.ExchangeAuthCode(w.code(organization, of, c.ID), acceptAll)
	w.must(err)
	return c.ID, pair
}

// code is what somebody's "Allow" gives an app, to be exchanged once.
func (w *world) code(organization string, of access.User, client string) string {
	w.t.Helper()
	raw, err := w.For(organization).CreateAuthCode(access.AuthCode{ClientID: client, UserID: of.ID,
		RedirectURI: "https://claude.example/cb", CodeChallenge: "c", Scopes: []string{"read"}})
	w.must(err)
	return raw
}

func acceptAll(access.AuthCode) bool { return true }

// lives says whether a token is accepted, and where. An error other than "not found" ends
// the test: it would look like an ended token.
func (w *world) lives(raw string) (organization string, ok bool) {
	w.t.Helper()
	organization, _, err := w.OrganizationOfToken(raw)
	if err != nil && !errors.Is(err, service.ErrNotFound) {
		w.t.Fatal(err)
	}
	return organization, err == nil
}

// columnOf is the column of a table that holds a value, so that a test can write to it
// beside the program without knowing what it is called.
func columnOf(t testing.TB, db *sql.DB, table, value string) string {
	t.Helper()
	return columnWhere(t, db, table, "CAST(%s AS TEXT) = ?", value)
}

// columnWith is one that holds it somewhere, and not in the id of an organization.
func columnWith(t testing.TB, db *sql.DB, table, value, id string) string {
	t.Helper()
	return columnWhere(t, db, table, "instr(replace(%s, '"+id+"', ''), ?) > 0", value)
}

func columns(t testing.TB, db *sql.DB, table string) (names []string) {
	t.Helper()
	rows, err := db.Query("SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return names
}

func columnWhere(t testing.TB, db *sql.DB, table, test, value string) string {
	t.Helper()
	names := columns(t, db, table)
	for _, name := range names {
		var is bool
		if err := db.QueryRow(fmt.Sprintf("SELECT EXISTS (SELECT 1 FROM %s WHERE "+test+")", table, name), value).Scan(&is); err != nil {
			t.Fatal(err)
		}
		if is {
			return name
		}
	}
	t.Fatalf("no column of %s holds %q; it has %q", table, value, names)
	return ""
}

func ptr[T any](v T) *T { return &v }

// is fails unless this is the error, or none for nil.
func is(t testing.TB, what string, got, want error) {
	t.Helper()
	if !errors.Is(got, want) || want == nil && got != nil {
		t.Errorf("%s: %v, want %v", what, got, want)
	}
}

func same(t testing.TB, what string, got, want any) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%s: %v, want %v", what, got, want)
	}
}

func mainFile(dir string) string { return filepath.Join(dir, "service.db") }
