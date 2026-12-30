package service_test

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/service"
)

// statement is one of a write that asks nobody.
type statement struct {
	query string
	args  []any
}

func does(query string, args ...any) statement { return statement{query, args} }

// TestEveryRuleOfTheDatabaseIsKeptByItsTrigger goes through the triggers there are. Without
// one of them at least one of the writes below ends in another way, so a trigger that is new
// is red here until there is a write that shows what it does. And what a trigger says when it
// refuses a write has a name in the service, or a person would be told the database's words.
func TestEveryRuleOfTheDatabaseIsKeptByItsTrigger(t *testing.T) { // ORG-AC13, ORG-AC14, ORG-AC35, M4, M5
	t.Parallel()
	w := newWorld(t)
	ada, omar, jon, mia := w.account("ada"), w.account("omar"), w.account("jon"), w.account("mia")
	id := w.organization("Boxworks", ada)
	w.must(w.PutOnPlan(id, big))
	free := w.organization("Free", ada)
	w.joins(id, ada, omar, service.Admin)
	w.joins(id, ada, jon, service.Member)
	w.token(id, omar)
	client, _ := w.app(id, omar)
	w.code(id, omar, client)
	w.link(ada.ID, service.ChangeEmail, time.Hour)
	w.invites(id, ada, "now@x.example", service.Member) // to where omar's email will go
	invited := func(by access.User, email string) string {
		_, i, err := w.CreateInvite(service.Invite{Organization: id, Email: email, Role: service.Member, By: by.ID, Until: noon.Add(time.Hour)})
		w.must(err)
		return i.ID
	}
	w.must(second(w.Suspend(free, "Made up.", service.By{Person: ada.ID}))) // for a line of the log
	hers, his := invited(ada, "hers@x.example"), invited(omar, "his@x.example")

	const when = "2027-03-14 12:00:00"
	account := func(email string) []statement {
		return []statement{does("INSERT INTO terms_accepted (user_id, version, accepted_at) VALUES ('new', '1', ?)", when),
			does("INSERT INTO users (id, username, password, is_default_password) VALUES ('new', ?, 'x', 0)", email)}
	}
	invite := func(by access.User, email string) []statement {
		return []statement{does("INSERT INTO invites (id, organization_id, email, role, invited_by, link_hash, sent_at, until) VALUES ('new', ?, ?, 'member', ?, 'new', ?, ?)",
			id, email, by.ID, when, when)}
	}
	becomes := func(email string) statement {
		return does("UPDATE users SET username = ? WHERE id = ?", email, omar.ID)
	}
	writes := map[string]struct {
		do   []statement
		want error // nil where it is done, with what else ends or changes by it
	}{
		"an account without the terms":          {account("new@x.example")[1:], service.ErrNoTerms},
		"an account without an email":           {account("new"), service.ErrNotAnEmail},
		"an account's email is none":            {[]statement{becomes("new")}, service.ErrNotAnEmail},
		"an invite without an email":            {invite(ada, "new"), service.ErrNotAnEmail},
		"an invite's email is none":             {[]statement{does("UPDATE invites SET email = 'new' WHERE id = ?", his)}, service.ErrNotAnEmail},
		"a link without an email":               {[]statement{does("INSERT INTO email_links (link_hash, user_id, purpose, email, until) VALUES ('new', ?, 'verify', 'new', ?)", mia.ID, when)}, service.ErrNotAnEmail},
		"a link's email is none":                {[]statement{does("UPDATE email_links SET email = 'new'")}, service.ErrNotAnEmail},
		"a line of the log is changed":          {[]statement{does("UPDATE service_log SET ended = 'refused'")}, service.ErrLogStays},
		"a line of the log is deleted":          {[]statement{does("DELETE FROM service_log")}, service.ErrLogStays},
		"a second free organization":            {[]statement{does("INSERT INTO organizations (id, name, plan, made_by, made_at) VALUES ('new', 'New', ?, ?, ?)", small, ada.ID, when)}, service.ErrOneOnFirstPlan},
		"another one becomes free":              {[]statement{does("UPDATE organizations SET plan = ? WHERE id = ?", small, id)}, service.ErrOneOnFirstPlan},
		"the free one gets another plan":        {[]statement{does("UPDATE organizations SET plan = ? WHERE id = ?", big, free)}, nil},
		"the last owner is taken out":           {[]statement{does("DELETE FROM members WHERE organization_id = ? AND user_id = ?", id, ada.ID)}, service.ErrLastOwner},
		"the last owner's account goes":         {[]statement{does("DELETE FROM users WHERE id = ?", ada.ID)}, service.ErrLastOwner},
		"the last owner becomes an admin":       {[]statement{does("UPDATE members SET role = 'admin' WHERE user_id = ?", ada.ID)}, service.ErrLastOwner},
		"a member invites":                      {invite(jon, "new@x.example"), service.ErrMayNotInvite},
		"a member is invited":                   {invite(ada, jon.Username), service.ErrAlreadyMember},
		"an admin's in the place of an owner's": {[]statement{does("UPDATE invites SET invited_by = ?, link_hash = 'new' WHERE id = ?", omar.ID, hers)}, service.ErrOwnersInvite},
		"an admin is taken out":                 {[]statement{does("DELETE FROM members WHERE organization_id = ? AND user_id = ?", id, omar.ID)}, nil},
		"an admin becomes a member":             {[]statement{does("UPDATE members SET role = 'member' WHERE organization_id = ? AND user_id = ?", id, omar.ID)}, nil},
		"taken out, invited at the new email":   {[]statement{becomes("now@x.example"), does("DELETE FROM members WHERE user_id = ?", omar.ID)}, nil},
		"taken out, and back": {[]statement{does("DELETE FROM members WHERE user_id = ?", omar.ID),
			does("INSERT INTO members (organization_id, user_id, role, since) VALUES (?, ?, 'member', ?)", id, omar.ID, when)}, nil},
		"the account goes, invited at its email":     {[]statement{becomes("now@x.example"), does("DELETE FROM users WHERE id = ?", omar.ID)}, nil},
		"the email becomes another, twice":           {[]statement{becomes("now@x.example"), becomes("later@x.example")}, nil},
		"a token for nobody of the organization":     {[]statement{does("INSERT INTO api_tokens (id, user_id, token_hash, organization_id) VALUES ('new', ?, 'new', ?)", mia.ID, id)}, service.ErrNoMember},
		"a code for nobody of the organization":      {[]statement{does("INSERT INTO oauth_auth_codes (code_hash, client_id, user_id, redirect_uri, code_challenge, expires_at, organization_id) VALUES ('new', ?, ?, 'x', 'x', ?, ?)", client, mia.ID, when, id)}, service.ErrNoMember},
		"an app for nobody of the organization":      {[]statement{does("INSERT INTO oauth_grants (id, client_id, user_id, organization_id) VALUES ('new', ?, ?, ?)", client, mia.ID, id)}, service.ErrNoMember},
		"a token of a member":                        {[]statement{does("INSERT INTO api_tokens (id, user_id, token_hash, organization_id) VALUES ('new', ?, 'new', ?)", jon.ID, id)}, nil},
		"an account with an email and the terms":     {account("new@x.example"), nil},
		"an invite of an admin's":                    {invite(omar, "new@x.example"), nil},
		"an admin's in the place of another admin's": {[]statement{does("UPDATE invites SET link_hash = 'new' WHERE id = ?", his)}, nil},
	}

	// done is how a write ends, with a trigger taken away before it: the error, or all rows
	// for one that is to be done.
	done := func(without string, do []statement, wanted error) (rows string, err error) {
		t.Helper()
		tx, err := w.DB().Begin()
		w.must(err)
		defer tx.Rollback() //nolint:errcheck // nothing here is to stay
		if without != "" {
			_, err := tx.Exec("DROP TRIGGER " + without)
			w.must(err)
		}
		for _, one := range do {
			if _, err := tx.Exec(one.query, one.args...); err != nil {
				return "", err
			}
		}
		if wanted != nil {
			return "it is done", nil
		}
		return everyRow(t, tx), nil
	}
	whole := map[string]string{}
	for what, write := range writes {
		rows, err := done("", write.do, write.want)
		if write.want == nil {
			is(t, "M5 "+what, err, nil)
		} else if err == nil {
			t.Errorf("M5 %s, and the database lets it", what)
		} else {
			is(t, "M4 "+what, service.Named(err), write.want)
		}
		whole[what] = fmt.Sprint(rows, err)
	}

	// What only a method can say, since a statement names nobody who asks.
	asks := func() error { return second(w.TakeBackInvite(id, hers, omar.ID)) }
	is(t, "M2 an admin takes back an owner's", asks(), service.ErrOwnersInvite)

	says := regexp.MustCompile(`RAISE\s*\(\s*\w+\s*,\s*'([^']*)'`)
	// first is the writes with those before the others that name the table of a trigger: one of
	// them mostly shows what it does, and each try costs a transaction.
	table := regexp.MustCompile(`(?i)\bON\s+(\w+)`)
	first := func(makes string) []string {
		names := regexp.MustCompile(`\b` + table.FindStringSubmatch(makes)[1] + `\b`)
		all := slices.Sorted(maps.Keys(writes))
		isOf := func(what string) bool {
			return slices.ContainsFunc(writes[what].do, func(one statement) bool { return names.MatchString(one.query) })
		}
		return append(slices.DeleteFunc(slices.Clone(all), func(what string) bool { return !isOf(what) }), slices.DeleteFunc(all, isOf)...)
	}
	kept := dbfail.Keep(t, w.DB())
	triggers := triggersOf(t, w.DB())
	if len(triggers) == 0 {
		t.Fatal("there are no triggers, so this tests nothing")
	}
	for name, makes := range triggers {
		for _, refusal := range says.FindAllStringSubmatch(makes, -1) {
			if said := service.Named(errors.New("constraint failed: " + refusal[1])).Error(); strings.Contains(said, refusal[1]) {
				t.Errorf("M4 the refusal %q of the trigger %s has no name: a person is told %q", refusal[1], name, said)
			}
		}
		shown := false
		for _, what := range first(makes) {
			write := writes[what]
			rows, err := done(name, write.do, write.want)
			if shown = fmt.Sprint(rows, err) != whole[what]; shown {
				break
			}
		}
		if !shown {
			_, err := w.DB().Exec("DROP TRIGGER " + name)
			w.must(err)
			shown = !errors.Is(asks(), service.ErrOwnersInvite)
			_, err = w.DB().Exec(makes)
			w.must(err)
			kept.Back()
		}
		if !shown {
			t.Errorf("M5 every write here ends the same without the trigger %s: add one that shows what it does", name)
		}
	}
}

func triggersOf(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	rows, err := db.Query("SELECT name, sql FROM sqlite_master WHERE type = 'trigger'")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	all := map[string]string{}
	for rows.Next() {
		var name, makes string
		if err := rows.Scan(&name, &makes); err != nil {
			t.Fatal(err)
		}
		all[name] = makes
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return all
}

// everyRow is all that the tables hold, but for what dbfail keeps beside them.
func everyRow(t *testing.T, tx *sql.Tx) string {
	t.Helper()
	read := func(query string) (out []string) {
		t.Helper()
		rows, err := tx.Query(query)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		names, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			row, into := make([]any, len(names)), make([]any, len(names))
			for i := range row {
				into[i] = &row[i]
			}
			if err := rows.Scan(into...); err != nil {
				t.Fatal(err)
			}
			for i, name := range names {
				if name == "created_at" { // by the clock: another second is no difference that a trigger makes
					row[i] = nil
				}
			}
			out = append(out, fmt.Sprint(row...))
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	var all strings.Builder
	for _, table := range read("SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite!_%' ESCAPE '!' AND name NOT LIKE 'zz!_%' ESCAPE '!' ORDER BY name") {
		fmt.Fprintln(&all, table, strings.Join(read("SELECT * FROM "+table), "\n"))
	}
	return all.String()
}
