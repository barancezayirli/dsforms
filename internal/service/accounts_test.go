package service_test

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/underway"
)

func TestAnAccountKeepsTheTermsItAccepted(t *testing.T) { // ORG-AC2
	t.Parallel()
	w := bare(t)
	ada, err := w.CreateAccount("ada@x.example", passphrase, "2027-01")
	w.must(err)
	w.now = noon.Add(30 * 24 * time.Hour) // the terms change
	omar, err := w.CreateAccount("omar@x.example", passphrase, "2027-04, second try")
	w.must(err)
	for _, one := range []struct {
		who  access.User
		want service.Terms
	}{{ada, service.Terms{Version: "2027-01", At: noon}}, {omar, service.Terms{Version: "2027-04, second try", At: w.now}}} {
		got, err := w.AcceptedTerms(one.who.ID)
		if err != nil || got.Version != one.want.Version || !got.At.Equal(one.want.At) {
			t.Errorf("ORG-AC2 %s accepted %+v, %v; want %+v", one.who.Username, got, err, one.want)
		}
	}
	_, err = w.AcceptedTerms("nobody")
	is(t, "ORG-AC2 what nobody accepted", err, service.ErrNotFound)
}

func TestNoAccountIsMadeWithoutTheTerms(t *testing.T) { // ORG-AC2
	t.Parallel()
	w := bare(t)
	w.account("ada")
	for what, terms := range map[string]string{"none": "", "blanks": " \t\u00a0\uFEFF"} {
		_, err := w.CreateAccount("eve@x.example", passphrase, terms)
		is(t, "ORG-AC2 with "+what, err, service.ErrNoTerms)
	}
	// The ways that go round it, in the program and beside it.
	if err := w.Accounts.CreateUser("eve@x.example", passphrase); err == nil {
		t.Error("ORG-AC2 an account is made as in an install, without the terms")
	}
	if _, err := w.DB().Exec("INSERT INTO users (id, username, password, is_default_password) VALUES ('e', 'eve@x.example', 'x', 0)"); err == nil {
		t.Error("ORG-AC2 the database takes an account without the terms")
	}
	people, err := w.ListUsers()
	w.must(err)
	if len(people) != 1 {
		t.Errorf("ORG-AC2 there are the accounts %+v, want ada alone", people)
	}
}

func TestAPasswordThatCanNotBeStoredMakesNoAccount(t *testing.T) { // ORG-AC2
	t.Parallel()
	w := bare(t)
	_, err := w.CreateAccount("ada@x.example", "short", "2027-01")
	is(t, "ORG-AC2 a short password", err, access.ErrPasswordTooShort)
	_, err = w.CreateAccount("ada@x.example", strings.Repeat("long", 40), "2027-01")
	is(t, "ORG-AC2 a long password", err, access.ErrPasswordTooLong)
	_, err = w.CreateAccount("ada@x.example", passphrase, "2027-01")
	is(t, "ORG-AC2 the next try", err, nil)
}

// TestAnEmailHasOneAccountWhateverItsCapitals: A to Z and a to z are one letter, as on a
// waitlist (internal/store/capitals_test.go), and every other letter is itself.
func TestAnEmailHasOneAccountWhateverItsCapitals(t *testing.T) { // ORG-AC2, ORG-R4
	t.Parallel()
	for _, tt := range []struct {
		first, again string
		same         bool
	}{
		{"Ada@x.example", "ada@x.example", true},
		{"ada@x.example", "ada@X.EXAMPLE", true},
		{"Zoe.Q-9+Shop@Mail.Example", "zOE.q-9+sHOP@mAIL.eXAMPLE", true},
		{"Jürgen@x.example", "jüRGEN@x.example", true},

		{"jürgen@x.example", "jÜrgen@x.example", false},
		{"ken@x.example", "\u212Aen@x.example", false},         // the sign for kelvin, whose small letter is k
		{"ken@think.example", "ken@thin\u212A.example", true},  // in a domain it is a k (UTS 46)
		{"ken@think.example", "ken@th\u0130nk.example", false}, // and this an i with a dot of its own, another domain
		{"jo_e@x.example", "joXe@x.example", false},
		{"jo%@x.example", "joanne@x.example", false},
		{"ada@x.example", "ada+shop@x.example", false},
	} {
		w := bare(t)
		first, err := w.CreateAccount(tt.first, passphrase, "2027-01")
		w.must(err)
		again, err := w.CreateAccount(tt.again, "another passphrase", "2027-02")
		found, foundErr := w.GetUserByUsername(tt.again)
		signedIn, signErr := w.CheckPassword(tt.again, passphrase)
		if !tt.same {
			if err != nil || again.ID == first.ID || foundErr != nil || found.ID != again.ID || !errors.Is(signErr, access.ErrWrongPassword) {
				t.Errorf("ORG-AC2 %s after %s: %v, found %v %v, and the other's password: %v; want two accounts", tt.again, tt.first, err, found.ID, foundErr, signErr)
			}
			continue
		}
		is(t, "ORG-AC2 "+tt.again+" after "+tt.first, err, service.ErrEmailTaken)
		if foundErr != nil || found.ID != first.ID {
			t.Errorf("ORG-R4 %s is found as %+v, %v; want the account of %s", tt.again, found, foundErr, tt.first)
		}
		if signErr != nil || signedIn.ID != first.ID {
			t.Errorf("ORG-R4 %s signs in as %+v, %v; want the account of %s", tt.again, signedIn, signErr, tt.first)
		}
		if got, err := w.AcceptedTerms(first.ID); err != nil || got.Version != "2027-01" {
			t.Errorf("ORG-AC2 the refused one changed the terms: %+v, %v", got, err)
		}
	}
}

// TestTheDatabaseItselfKeepsTheRules, whoever writes to it: a page, a command, or a
// statement that somebody adds later and that asks nobody.
func TestTheDatabaseItselfKeepsTheRules(t *testing.T) { // ORG-AC13, ORG-AC2, ORG-AC35
	t.Parallel()
	w := newWorld(t)
	ada, omar := w.account("ada"), w.account("omar")
	id := w.organization("Boxworks", ada)
	w.joins(id, ada, omar, service.Admin)
	w.must(w.PutOnPlan(id, big))
	second := w.organization("Second", ada) // on the first plan, now that the other is not

	role := columnOf(t, w.DB(), "members", string(service.Owner))
	who := columnOf(t, w.DB(), "members", ada.ID)
	where := columnOf(t, w.DB(), "members", id)
	onPlan := columnOf(t, w.DB(), "organizations", big)
	for what, statement := range map[string]struct {
		query string
		args  []any
	}{
		"ORG-AC13 the last owner is deleted":            {"DELETE FROM members WHERE " + where + " = ? AND " + who + " = ?", []any{id, ada.ID}},
		"ORG-AC13 everybody is deleted":                 {"DELETE FROM members", nil},
		"ORG-AC13 the last owner becomes an admin":      {"UPDATE members SET " + role + " = 'admin' WHERE " + who + " = ?", []any{ada.ID}},
		"ORG-AC13 a role that there is none of":         {"UPDATE members SET " + role + " = 'Owner' WHERE " + who + " = ?", []any{ada.ID}},
		"ORG-AC13 the account of the last owner goes":   {"DELETE FROM users WHERE id = ?", []any{ada.ID}},
		"ORG-AC2 one email in other capitals":           {"UPDATE users SET username = 'ADA@x.EXAMPLE' WHERE id = ?", []any{omar.ID}},
		"ORG-AC35 a second one of ada's gets the first": {"UPDATE organizations SET " + onPlan + " = ? WHERE id = ?", []any{small, id}},
		"ORG-AC35 a second one of ada's is made there":  {anotherRow(t, w.DB(), "organizations", "id"), []any{"another", second}},
	} {
		if _, err := w.DB().Exec(statement.query, statement.args...); err == nil {
			t.Errorf("%s, and the database lets it", what)
		}
		same(t, what+", the people", w.people(id), "ada=owner omar=admin")
		same(t, what+", those of the other", w.people(second), "ada=owner")
		if o, err := w.Organization(id); err != nil || o.Plan != big {
			t.Fatalf("%s, and it is %+v, %v", what, o, err)
		}
		all, err := w.Organizations()
		w.must(err)
		same(t, what+", the organizations", len(all), 2)
	}
}

// anotherRow puts a row like one that is there into a table, with another id: it takes the
// new id and that of the row.
func anotherRow(t *testing.T, db *sql.DB, table, id string) string {
	t.Helper()
	all := columnsBut(t, db, table, id)
	return "INSERT INTO " + table + " (" + id + all + ") SELECT ?" + all + " FROM " + table + " WHERE " + id + " = ?"
}

// columnsBut is the columns of a table without some, each after a comma.
func columnsBut(t *testing.T, db *sql.DB, table string, not ...string) (all string) {
	t.Helper()
	for _, name := range columns(t, db, table) {
		if !slices.Contains(not, name) {
			all += ", " + name
		}
	}
	return all
}

// TestOnlyOnePlanCanBeTheFirst, whoever writes to the database.
func TestOnlyOnePlanCanBeTheFirst(t *testing.T) { // ORG-AC16
	t.Parallel()
	w := newWorld(t)
	name := "The " + small + " one"
	_, err := w.SetPlan("twin", service.PlanChange{Name: &name, Change: settings(3, 4, 5, 14, true, true, true)})
	w.must(err)
	if _, err := w.DB().Exec(anotherRow(t, w.DB(), "plans", "id"), "copy", "twin"); err != nil {
		t.Fatalf("a copy of a plan that isn't the first one is refused, so the next one says nothing: %v", err)
	}
	if _, err := w.DB().Exec(anotherRow(t, w.DB(), "plans", "id"), "second", small); err == nil {
		t.Error("ORG-AC16 the database takes a second first plan")
	}
	// All that is not the same in twin and in the first plan is that one of them is it.
	marks := 0
	for _, column := range columns(t, w.DB(), "plans") {
		of := func(id string) string { return "(SELECT " + column + " FROM plans WHERE id = '" + id + "')" }
		var differs bool
		w.must(w.DB().QueryRow("SELECT " + of(small) + " IS NOT " + of("twin")).Scan(&differs))
		if column == "id" || !differs {
			continue
		}
		marks++
		if _, err := w.DB().Exec("UPDATE plans SET " + column + " = " + of(small) + " WHERE id = 'twin'"); err == nil {
			t.Errorf("ORG-AC16 the database marks a second plan as the first one, by %s", column)
		}
	}
	same(t, "the columns that mark the first plan", marks, 1)
	plans, err := w.Plans()
	w.must(err)
	for _, p := range plans {
		same(t, "ORG-AC16 "+p.ID+" is the first one", p.First, p.ID == small)
	}
}

// TestAnAccountThatGoes takes nobody's organization with it, and leaves none without an owner.
func TestAnAccountThatGoes(t *testing.T) { // ORG-AC13, ORG-AC14
	t.Parallel()
	w := newWorld(t)
	ada, omar, eve := w.account("ada"), w.account("omar"), w.account("eve")
	id := w.organization("Boxworks", ada)
	w.joins(id, ada, omar, service.Admin)
	its := w.token(id, omar)
	w.invites(id, omar, "mia@x.example", service.Member)

	is(t, "ORG-AC13 the account of the last owner", w.DeleteUser(ada.ID), service.ErrLastOwner)
	is(t, "ORG-AC14 an admin's account", w.DeleteUser(omar.ID), nil)
	is(t, "ORG-AC14 one in no organization", w.DeleteUser(eve.ID), nil)
	same(t, "ORG-AC14 the people left", w.people(id), "ada=owner")
	same(t, "ORG-AC14 the invites left", w.waiting(id), []string{})
	if _, ok := w.lives(its); ok {
		t.Error("ORG-AC14 the token of an account that is gone still works")
	}
	if _, err := w.CreateAccount("eve@x.example", passphrase, "2027-01"); err != nil {
		t.Errorf("ORG-AC2 the email of an account that is gone can't sign up: %v", err)
	}
}

// TestAThiefOfTheMainDatabaseGetsOnlyHashes: whoever reads the file can't sign in with it.
func TestAThiefOfTheMainDatabaseGetsOnlyHashes(t *testing.T) { // ORG-AC29
	t.Parallel()
	w := newWorld(t)
	ada, omar := w.account("ada"), w.account("omar")
	id := w.organization("Boxworks", ada)
	session, err := w.CreateSession(ada, time.Hour)
	w.must(err)
	_, app := w.app(id, ada)
	client, err := w.CreateOAuthClient("Another", []string{"https://other.example/cb"}, []string{"authorization_code"})
	w.must(err)
	secrets := map[string]string{
		"the password": passphrase, "a session": session, "a token": w.token(id, ada),
		"an app's token": app.Access, "an app's second token": app.Refresh, "a code": w.code(id, ada, client.ID),
		"an invite": w.invites(id, ada, "mia@x.example", service.Member),
	}
	_, secrets["a link to verify"] = w.waits("wen@x.example", theirs, time.Hour)
	for _, what := range []service.LinkFor{service.ResetPassword, service.ChangeEmail} {
		secrets["a link to "+string(what)], err = w.CreateLink(service.Link{UserID: omar.ID, For: what, Email: "omar@x.example", Until: w.now.Add(time.Hour)})
		w.must(err)
	}
	seen := map[string]string{}
	for what, secret := range secrets {
		if len(secret) < 16 {
			t.Fatalf("%s is %q: too short to be a secret", what, secret)
		}
		if other, there := seen[secret]; there {
			t.Errorf("ORG-AC29 %s is %s", what, other)
		}
		seen[secret] = what
	}

	var all []byte
	for _, name := range []string{"service.db", "service.db-wal"} {
		content, err := os.ReadFile(filepath.Join(w.dir, name))
		w.must(err)
		all = append(all, content...)
	}
	if !bytes.Contains(all, []byte("mia@x.example")) {
		t.Fatal("the address of an invite is not in the files, so this reads something else")
	}
	for what, secret := range secrets {
		_, bare, _ := strings.Cut(secret, "_") // without what marks a token
		if bytes.Contains(all, []byte(secret)) || bare != "" && bytes.Contains(all, []byte(bare)) {
			t.Errorf("ORG-AC29 %s stands in the main database as it is", what)
		}
	}
}

func TestATokenAndAnAppBelongToOneOrganization(t *testing.T) { // ORG-AC14, ORG-R9
	t.Parallel()
	w := newWorld(t)
	ada, omar := w.account("ada"), w.account("omar")
	one, other := w.organization("One", ada), w.organization("Other", omar)
	w.joins(other, omar, ada, service.Member)

	made := w.token(one, ada)
	client, app := w.app(one, ada)
	next, err := w.RefreshGrant(app.Refresh, client)
	w.must(err)
	for what, raw := range map[string]string{"a token": made, "an app's": app.Access, "an app's, renewed": next.Access} {
		if at, ok := w.lives(raw); !ok || at != one {
			t.Errorf("ORG-R9 %s is of %q, %v; want %q", what, at, ok, one)
		}
		if tok, err := w.For(one).GetAPIToken(raw); err != nil || tok.UserID != ada.ID {
			t.Errorf("ORG-R9 %s in its organization: %+v, %v", what, tok, err)
		}
		_, err := w.For(other).GetAPIToken(raw)
		is(t, "ORG-R9 "+what+" in another one of its owner's", err, service.ErrNotFound)
	}

	// The other organization neither sees them nor can end them.
	tokens, err := w.For(other).ListAPITokens(ada.ID)
	w.must(err)
	grants, err := w.For(other).ListOAuthGrants(ada.ID)
	w.must(err)
	if len(tokens)+len(grants) != 0 {
		t.Errorf("ORG-R9 the other organization lists %+v and %+v", tokens, grants)
	}
	tokens, err = w.For(one).ListAPITokens(ada.ID)
	w.must(err)
	grants, err = w.For(one).ListOAuthGrants(ada.ID)
	w.must(err)
	if len(tokens) != 1 || len(grants) != 1 {
		t.Fatalf("ORG-R9 its own lists %+v and %+v, want one of each", tokens, grants)
	}
	gone, err := w.For(other).DeleteAPIToken(ada.ID, tokens[0].ID)
	is(t, "ORG-R9 ending a token of another organization", err, nil)
	same(t, "ORG-R9 ending a token of another organization", gone, false)
	gone, err = w.For(other).RevokeOAuthGrant(ada.ID, grants[0].ID)
	is(t, "ORG-R9 ending an app of another organization", err, nil)
	same(t, "ORG-R9 ending an app of another organization", gone, false)

	// The same app in a second organization is a second connection.
	pair, err := w.ExchangeAuthCode(w.code(other, ada, client), acceptAll)
	w.must(err)
	for raw, want := range map[string]string{made: one, next.Access: one, pair.Access: other} {
		if at, ok := w.lives(raw); !ok || at != want {
			t.Errorf("ORG-R9 with one app in two organizations a token is of %q, %v; want %q", at, ok, want)
		}
	}
}

func TestATokenIsOnlyForAMemberAndNeverForNoOrganization(t *testing.T) { // ORG-R9
	t.Parallel()
	w := newWorld(t)
	ada, eve := w.account("ada"), w.account("eve")
	id := w.organization("Boxworks", ada)
	client, _ := w.app(id, ada)
	for what, tc := range map[string]struct {
		in *access.Accounts
		of access.User
	}{
		"for nobody of it":             {w.For(id), eve},
		"in an organization of no one": {w.For("nothing"), ada},
		"in one without a name":        {w.For(""), ada},
		"in none, as in an install":    {w.Accounts, ada},
	} {
		if raw, _, err := tc.in.CreateAPIToken(tc.of.ID, "Laptop", []string{"read"}, nil, 0); err == nil {
			at, ok := w.lives(raw)
			t.Errorf("ORG-R9 a token is made %s: at %q, %v", what, at, ok)
		}
		if _, err := tc.in.CreateAuthCode(access.AuthCode{ClientID: client, UserID: tc.of.ID}); err == nil {
			t.Errorf("ORG-R9 an app is let in %s", what)
		}
	}
	for _, raw := range []string{"", "fwd_made-up"} {
		if at, ok := w.lives(raw); ok || at != "" {
			t.Errorf("ORG-R9 the token %q is of %q, %v", raw, at, ok)
		}
	}
	past, _, err := w.For(id).CreateAPIToken(ada.ID, "Old", []string{"read"}, nil, -time.Hour)
	w.must(err)
	if _, ok := w.lives(past); ok {
		t.Error("ORG-R9 a token whose time is over works")
	}
}

// TestTheUseOfATokenIsWrittenBeforeAStop: a stop waits for what goes on in the background of
// the one main database, for whichever organization it was begun.
func TestTheUseOfATokenIsWrittenBeforeAStop(t *testing.T) { // ORG-R9
	t.Parallel()
	w := newWorld(t)
	w.Work = &underway.Work{}
	ada := w.account("ada")
	id := w.organization("Boxworks", ada)
	raw := w.token(id, ada)
	tok, err := w.For(id).GetAPIToken(raw)
	w.must(err)
	w.For(id).TouchAPITokenLater(tok.ID)
	if left := w.Work.Wait(t.Context()); len(left) != 0 {
		t.Fatalf("a stop still waits for %v", left)
	}
	if tok, err = w.For(id).GetAPIToken(raw); err != nil || tok.LastUsedAt.IsZero() {
		t.Errorf("ORG-R9 the stop didn't wait for the use of the token: %+v, %v", tok, err)
	}
}
