package access

import (
	"database/sql"
	"strings"
	"testing"
)

// The zero value denying is the property every scoped query rests on. If a read
// path added later forgets to set a scope, it must return nothing and be
// noticed, not quietly hand back every form's submissions.
func TestTheZeroFormScopeMatchesNothing(t *testing.T) {
	t.Parallel()

	var unset FormScope
	tests := []struct {
		name  string
		scope FormScope
		want  bool // does it allow a form?
	}{
		{"zero value", unset, false},
		{"OnlyForms(nil)", OnlyForms(nil), false},
		{"OnlyForms(empty)", OnlyForms([]string{}), false},
		{"OnlyForms of another form", OnlyForms([]string{"other"}), false},
		{"OnlyForms of this form", OnlyForms([]string{"f1"}), true},
		{"AllForms", AllForms(), true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.scope.Allows("f1"); got != tc.want {
				t.Errorf("Allows(f1) = %v, want %v", got, tc.want)
			}
		})
	}
}

// clause is the half Allows cannot check: a scope that says no to Allows but
// emits no SQL would filter nothing at all.
func TestTheZeroFormScopeEmitsARefusingClause(t *testing.T) {
	t.Parallel()

	var unset FormScope
	for _, tc := range []struct {
		name  string
		scope FormScope
	}{
		{"zero value", unset},
		{"OnlyForms(nil)", OnlyForms(nil)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sql, args := tc.scope.Clause("form_id")
			if strings.TrimSpace(sql) == "" {
				t.Fatalf("clause = %q with args %v — an empty clause filters nothing", sql, args)
			}
			if len(args) != 0 {
				t.Errorf("args = %v, want none for a scope that matches nothing", args)
			}
		})
	}

	if sql, args := AllForms().Clause("form_id"); sql != "" || len(args) != 0 {
		t.Errorf("AllForms clause = %q %v, want no clause at all", sql, args)
	}

	sql, args := OnlyForms([]string{"a", "b"}).Clause("s.form_id")
	if !strings.Contains(sql, "s.form_id") {
		t.Errorf("clause = %q, want it to name the column it was given", sql)
	}
	if n := strings.Count(sql, "?"); n == 0 || len(args) != n {
		t.Errorf("clause = %q with args %v, want one for each sign", sql, args)
	}
}

// ParseFormScope is the one place "" is read as every form. It has to be,
// because that is what the column holds for every token that existed before
// scoping did, and an upgrade must not silently revoke access.
func TestParseFormScope(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		stored    string
		allowsAny bool
		allowsF1  bool
	}{
		{"empty is every form, for the upgrade path", "", true, true},
		{"whitespace only is also every form", "   ", true, true},
		{"one id", "f1", false, true},
		{"several ids", "f2,f1", false, true},
		{"padded ids", " f2 , f1 ", false, true},
		{"another form's id", "f2", false, false},
		{"separators with nothing between them grant nothing", ",,", false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			scope := ParseFormScope(tc.stored)
			if got := scope.Allows("anything-at-all"); got != tc.allowsAny {
				t.Errorf("Allows(arbitrary) = %v, want %v", got, tc.allowsAny)
			}
			if got := scope.Allows("f1"); got != tc.allowsF1 {
				t.Errorf("Allows(f1) = %v, want %v", got, tc.allowsF1)
			}
		})
	}
}

// A scoped token is the reason this type exists, so the round trip through
// storage has to preserve exactly which forms it named.
func TestAPITokensCarryTheirForms(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	u := admin(t, s)

	_, scoped, err := s.CreateAPIToken(u.ID, "one form", []string{"read"}, []string{"f2", "f1"}, 0)
	if err != nil {
		t.Fatalf("CreateAPIToken: %v", err)
	}
	if len(scoped.FormIDs) != 2 {
		t.Fatalf("FormIDs = %v, want both", scoped.FormIDs)
	}

	raw, _, err := s.CreateAPIToken(u.ID, "every form", []string{"read"}, nil, 0)
	if err != nil {
		t.Fatalf("CreateAPIToken: %v", err)
	}
	// nil is "every form" on the way in, because that is what the admin form
	// sends when the operator leaves it at All forms.
	back, err := s.GetAPIToken(raw)
	if err != nil {
		t.Fatalf("GetAPIToken: %v", err)
	}
	if len(back.FormIDs) != 0 {
		t.Errorf("FormIDs = %v, want none recorded", back.FormIDs)
	}
	if !back.Scope().Allows("anything") {
		t.Error("a token created with no forms named cannot reach any form")
	}

	listed, err := s.ListAPITokens(u.ID)
	if err != nil {
		t.Fatalf("ListAPITokens: %v", err)
	}
	var found bool
	for _, tok := range listed {
		if tok.ID == scoped.ID {
			found = true
			if tok.Scope().Allows("f3") || !tok.Scope().Allows("f1") {
				t.Errorf("listed scope is wrong: %v", tok.FormIDs)
			}
		}
	}
	if !found {
		t.Fatalf("the scoped token is not in the listing")
	}
}

// TestUpgradeFromAnUnscopedTokenTable is the migration test that matters here.
//
// Every other test starts from the current schema, so none of them would notice
// if the form_ids ALTER stopped running — and the failure mode is not a missing
// feature but a revoked credential: a token minted before scoping existed has
// no form_ids column to read, and if the upgrade left it empty *and* empty
// meant "no forms", every MCP client an operator has would stop working on
// restart with nothing to say why.
func TestUpgradeFromAnUnscopedTokenTable(t *testing.T) {
	t.Parallel()
	path := t.TempDir() + "/legacy.db"

	// users and api_tokens exactly as they were before scoping.
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}
	if _, err := legacy.Exec(`
		CREATE TABLE users (
			id TEXT PRIMARY KEY, username TEXT NOT NULL UNIQUE,
			password TEXT NOT NULL,
			is_default_password INTEGER NOT NULL DEFAULT 1,
			created_at DATETIME NOT NULL DEFAULT (datetime('now'))
		);
		CREATE TABLE api_tokens (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			name TEXT NOT NULL DEFAULT '',
			token_hash TEXT NOT NULL UNIQUE,
			scopes TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT (datetime('now')),
			last_used_at DATETIME NOT NULL DEFAULT '',
			expires_at DATETIME NOT NULL DEFAULT ''
		);
		INSERT INTO users (id, username, password, is_default_password) VALUES ('u1', 'olduser', 'x', 0);
		INSERT INTO api_tokens (id, user_id, name, token_hash, scopes)
			VALUES ('t1', 'u1', 'laptop', 'somehash', 'read,write');
	`); err != nil {
		t.Fatalf("seed legacy schema: %v", err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatalf("close legacy db: %v", err)
	}

	s, err := New(path)
	if err != nil {
		t.Fatalf("New() on a pre-scoping database failed: %v", err)
	}
	defer s.Close()

	tokens, err := s.ListAPITokens("u1")
	if err != nil {
		t.Fatalf("ListAPITokens: %v", err)
	}
	if len(tokens) != 1 {
		t.Fatalf("tokens = %d, want the one that was already there", len(tokens))
	}
	if len(tokens[0].FormIDs) != 0 {
		t.Errorf("FormIDs = %v, want none recorded", tokens[0].FormIDs)
	}
	if !tokens[0].Scope().All() {
		t.Error("a token that predates scoping no longer reaches every form — " +
			"upgrading in place has revoked a live credential")
	}
	if !tokens[0].Scope().Allows("any-form-at-all") {
		t.Error("the migrated token reaches no form")
	}
}
