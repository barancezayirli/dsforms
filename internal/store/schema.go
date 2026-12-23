package store

import (
	"database/sql"
	"fmt"
	"strings"
)

// execQuerier is the subset of *sql.DB the migration helpers need.
type execQuerier interface {
	Exec(string, ...any) (sql.Result, error)
	QueryRow(string, ...any) *sql.Row
}

const schema = `
CREATE TABLE IF NOT EXISTS users (
    id                  TEXT PRIMARY KEY,
    username            TEXT NOT NULL UNIQUE,
    password            TEXT NOT NULL,
    is_default_password INTEGER NOT NULL DEFAULT 1,
    created_at          DATETIME NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE IF NOT EXISTS forms (
    id             TEXT PRIMARY KEY,
    name           TEXT NOT NULL,
    email_to       TEXT NOT NULL DEFAULT '',
    redirect       TEXT NOT NULL DEFAULT '',
    webhook_url    TEXT NOT NULL DEFAULT '',
    webhook_format TEXT NOT NULL DEFAULT '',
    created_at     DATETIME NOT NULL DEFAULT (datetime('now')),
    -- Per-form spam sensitivity. 0 means inherit the instance default, not a
    -- literal threshold of zero, which would hold every submission.
    spam_threshold INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS submissions (
    id             TEXT PRIMARY KEY,
    form_id        TEXT NOT NULL REFERENCES forms(id) ON DELETE CASCADE,
    data           TEXT NOT NULL,
    ip             TEXT NOT NULL DEFAULT '',
    read           INTEGER NOT NULL DEFAULT 0,
    created_at     DATETIME NOT NULL DEFAULT (datetime('now')),
    -- Quarantine. A held submission is stored but withheld from the form's
    -- inbox until an operator restores or deletes it. notified stays 0 while
    -- held so a restore can send the notification that was withheld.
    is_held        INTEGER NOT NULL DEFAULT 0,
    spam_score     INTEGER NOT NULL DEFAULT 0,
    held_threshold INTEGER NOT NULL DEFAULT 0,
    held_at        DATETIME NOT NULL DEFAULT '',
    notified       INTEGER NOT NULL DEFAULT 1
);

CREATE INDEX IF NOT EXISTS idx_submissions_form_id ON submissions(form_id);
CREATE INDEX IF NOT EXISTS idx_submissions_read ON submissions(read);
CREATE INDEX IF NOT EXISTS idx_submissions_created_at ON submissions(created_at);

-- spam_signals records why one submission was held: which rule fired, on which
-- field, on what text, and for how many points.
--
-- It is a stored record, not a re-computation. The weights and keyword list in
-- internal/screen can be retuned and the threshold is operator-configurable, so
-- re-scoring an old submission at review time would show a reviewer a reason
-- that was never actually applied to it.
--
-- match_text is attacker-supplied: truncated on the way in and escaped on the
-- way out by html/template. It is not named "match" because MATCH is a SQLite
-- operator and the bare word would need quoting at every use site.
CREATE TABLE IF NOT EXISTS spam_signals (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    submission_id TEXT NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
    rule          TEXT NOT NULL,
    field         TEXT NOT NULL DEFAULT '',
    match_text    TEXT NOT NULL DEFAULT '',
    weight        INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_spam_signals_submission_id ON spam_signals(submission_id);

-- filter_rules are the operator's explicit overrides of the scoring filter:
-- allow entries skip scoring entirely, block entries hold on arrival whatever
-- the score, and keyword entries extend the built-in list at the usual weight.
CREATE TABLE IF NOT EXISTS filter_rules (
    id         TEXT PRIMARY KEY,
    kind       TEXT NOT NULL CHECK(kind IN ('block','allow')),
    type       TEXT NOT NULL CHECK(type IN ('email','domain','ip','cidr','keyword')),
    value      TEXT NOT NULL,
    note       TEXT NOT NULL DEFAULT '',
    hits       INTEGER NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT (datetime('now')),
    UNIQUE(kind, type, value)
);
CREATE INDEX IF NOT EXISTS idx_filter_rules_kind ON filter_rules(kind);

CREATE TABLE IF NOT EXISTS sessions (
    token_hash TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at DATETIME NOT NULL DEFAULT (datetime('now')),
    expires_at DATETIME NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sessions_user_id ON sessions(user_id);
CREATE INDEX IF NOT EXISTS idx_sessions_expires_at ON sessions(expires_at);

-- api_tokens are the credentials an MCP client presents. One row is one
-- long-lived bearer token belonging to one user.
--
-- Only the hash is stored, exactly as for sessions: the raw token is returned
-- once at creation and is unrecoverable afterwards, so a database read is not a
-- set of live credentials.
--
-- The ON DELETE CASCADE is the point of binding a token to a user rather than to
-- the instance. Removing someone's account removes their access in the same
-- statement; an instance-wide token would outlive its owner with nobody to
-- answer for what it did.
--
-- expires_at is '' for a token that never expires, matching held_at above rather
-- than introducing the schema's first nullable column. Read the warning on
-- GetAPIToken before writing any comparison against it.
CREATE TABLE IF NOT EXISTS api_tokens (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name         TEXT NOT NULL DEFAULT '',
    token_hash   TEXT NOT NULL UNIQUE,
    scopes       TEXT NOT NULL DEFAULT '',
    -- form_ids bounds the token to a set of forms, comma-separated. Empty means
    -- every form: that is what the column holds for tokens minted before this
    -- existed, and an upgrade must not silently revoke live credentials. Read
    -- it through APIToken.Scope, which is the one place that reading is made.
    form_ids     TEXT NOT NULL DEFAULT '',
    created_at   DATETIME NOT NULL DEFAULT (datetime('now')),
    last_used_at DATETIME NOT NULL DEFAULT '',
    expires_at   DATETIME NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_api_tokens_user_id ON api_tokens(user_id);

-- OAuth: the authorization server MCP clients sign in through when MCP_OAUTH is
-- on. Every secret is stored as a hash, like sessions and api_tokens. The access
-- tokens it issues are api_tokens rows (grant_id set), so nothing here is ever
-- presented to /mcp directly.
--
-- oauth_clients are self-registered (RFC 7591) and public: no secret, PKCE
-- instead. redirect_uris is newline-separated, a character a valid URI cannot
-- hold unescaped. A client with no live grant is pruned after an hour.
CREATE TABLE IF NOT EXISTS oauth_clients (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL,
    redirect_uris TEXT NOT NULL,
    grant_types   TEXT NOT NULL DEFAULT '',
    created_at    DATETIME NOT NULL DEFAULT (datetime('now'))
);

-- A code lives a minute and is redeemed once. The row is kept for a day past
-- its expiry with used_at and grant_id set, so a replay within that day is
-- recognised and revokes what the code issued.
CREATE TABLE IF NOT EXISTS oauth_auth_codes (
    code_hash      TEXT PRIMARY KEY,
    client_id      TEXT NOT NULL REFERENCES oauth_clients(id) ON DELETE CASCADE,
    user_id        TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    redirect_uri   TEXT NOT NULL,
    code_challenge TEXT NOT NULL,
    resource       TEXT NOT NULL DEFAULT '',
    scopes         TEXT NOT NULL DEFAULT '',
    form_ids       TEXT NOT NULL DEFAULT '',
    expires_at     DATETIME NOT NULL,
    used_at        DATETIME NOT NULL DEFAULT '',
    grant_id       TEXT NOT NULL DEFAULT ''
);

-- A grant is one approved connection: what the operator consented to, for which
-- client. It outlives its tokens and is what Connected apps lists and revokes.
-- form_ids follows api_tokens: empty is every form.
CREATE TABLE IF NOT EXISTS oauth_grants (
    id           TEXT PRIMARY KEY,
    client_id    TEXT NOT NULL REFERENCES oauth_clients(id) ON DELETE CASCADE,
    user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    -- The address the approved code went to, which Connected apps shows.
    redirect_uri TEXT NOT NULL DEFAULT '',
    scopes       TEXT NOT NULL DEFAULT '',
    form_ids     TEXT NOT NULL DEFAULT '',
    created_at   DATETIME NOT NULL DEFAULT (datetime('now')),
    last_used_at DATETIME NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_oauth_grants_user_id ON oauth_grants(user_id);

-- Refresh tokens rotate on every use. A used one is kept until it would have
-- expired, because seeing it again is how a stolen copy is detected.
CREATE TABLE IF NOT EXISTS oauth_refresh_tokens (
    token_hash TEXT PRIMARY KEY,
    grant_id   TEXT NOT NULL REFERENCES oauth_grants(id) ON DELETE CASCADE,
    expires_at DATETIME NOT NULL,
    used_at    DATETIME NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_oauth_refresh_tokens_grant ON oauth_refresh_tokens(grant_id);

CREATE TABLE IF NOT EXISTS waitlists (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL,
    redirect        TEXT NOT NULL DEFAULT '',
    confirm_subject TEXT NOT NULL DEFAULT '',
    confirm_body    TEXT NOT NULL DEFAULT '',
    created_at      DATETIME NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE IF NOT EXISTS waitlist_entries (
    id          TEXT PRIMARY KEY,
    waitlist_id TEXT NOT NULL REFERENCES waitlists(id) ON DELETE CASCADE,
    email       TEXT NOT NULL,
    data        TEXT NOT NULL DEFAULT '{}',
    ip          TEXT NOT NULL DEFAULT '',
    created_at  DATETIME NOT NULL DEFAULT (datetime('now')),
    UNIQUE(waitlist_id, email)
);
CREATE INDEX IF NOT EXISTS idx_waitlist_entries_waitlist_id ON waitlist_entries(waitlist_id);
-- Who is there already, in other capitals too. Not unique: a list can hold both
-- spellings.
CREATE INDEX IF NOT EXISTS idx_waitlist_entries_email ON waitlist_entries(waitlist_id, email COLLATE NOCASE);

CREATE TABLE IF NOT EXISTS broadcasts (
    id          TEXT PRIMARY KEY,
    waitlist_id TEXT NOT NULL REFERENCES waitlists(id) ON DELETE CASCADE,
    subject     TEXT NOT NULL DEFAULT '',
    body        TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'sending' CHECK(status IN ('sending','done')),
    created_at  DATETIME NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX IF NOT EXISTS idx_broadcasts_waitlist_id ON broadcasts(waitlist_id);

CREATE TABLE IF NOT EXISTS deliveries (
    id           TEXT PRIMARY KEY,
    broadcast_id TEXT NOT NULL REFERENCES broadcasts(id) ON DELETE CASCADE,
    email        TEXT NOT NULL,
    status       TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','sent','failed')),
    error        TEXT NOT NULL DEFAULT '',
    attempts     INTEGER NOT NULL DEFAULT 0,
    updated_at   DATETIME NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX IF NOT EXISTS idx_deliveries_status ON deliveries(status);
CREATE INDEX IF NOT EXISTS idx_deliveries_broadcast_id ON deliveries(broadcast_id);
`

// runMigrations applies the schema to db. Safe to call on an existing DB (idempotent).
func runMigrations(db *sql.DB) error {
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	return nil
}

// runAlterMigrations adds columns to existing tables. Only "duplicate column"
// errors are ignored; all other errors are returned.
//
// Every column here is also declared in the CREATE TABLE above, so a fresh
// database gets it from the schema and this pass is a no-op; an existing
// database gets it from the ALTER. That double declaration is the established
// pattern in this file (see forms.webhook_url) and is what keeps migrations
// idempotent without a version table.
func runAlterMigrations(db *sql.DB) error {
	alters := []string{
		"ALTER TABLE forms ADD COLUMN webhook_url TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE forms ADD COLUMN webhook_format TEXT NOT NULL DEFAULT ''",
		// Per-form spam sensitivity. 0 means inherit the instance default
		// rather than NULL, matching the no-nullable-columns style of the rest
		// of the schema.
		"ALTER TABLE forms ADD COLUMN spam_threshold INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE submissions ADD COLUMN is_held INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE submissions ADD COLUMN spam_score INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE submissions ADD COLUMN held_threshold INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE submissions ADD COLUMN held_at DATETIME NOT NULL DEFAULT ''",
		"ALTER TABLE submissions ADD COLUMN notified INTEGER NOT NULL DEFAULT 1",
		// Empty is every form, so existing tokens keep the access they have.
		"ALTER TABLE api_tokens ADD COLUMN form_ids TEXT NOT NULL DEFAULT ''",
		// Empty is a token minted by hand. An OAuth access token carries the
		// grant that issued it, so revoking the grant can find it.
		// TestUpgradeFromAnUnscopedTokenTable covers this too: ListAPITokens
		// filters on the column, so a missing ALTER fails it on a legacy table.
		"ALTER TABLE api_tokens ADD COLUMN grant_id TEXT NOT NULL DEFAULT ''",
	}
	for _, q := range alters {
		_, err := db.Exec(q)
		if err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return fmt.Errorf("alter migration: %w", err)
		}
	}

	// Indexes over columns the ALTERs above may have just introduced. They
	// cannot live in the schema constant: that runs before this function, so on
	// an upgrade from a pre-quarantine database the column would not yet exist.
	indexes := []string{
		"CREATE INDEX IF NOT EXISTS idx_submissions_form_held ON submissions(form_id, is_held)",
		"CREATE INDEX IF NOT EXISTS idx_submissions_held ON submissions(is_held)",
		"CREATE INDEX IF NOT EXISTS idx_api_tokens_grant_id ON api_tokens(grant_id)",
	}
	for _, q := range indexes {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("index migration: %w", err)
		}
	}
	return nil
}

// runSearchMigrations creates the FTS5 index and its triggers, then brings the
// index into step with the table. Separate from runMigrations because the
// triggers reference submissions columns that runAlterMigrations may have only
// just added.
func runSearchMigrations(db execQuerier) error {
	if _, err := db.Exec(searchSchema); err != nil {
		return fmt.Errorf("search migrations: %w", err)
	}
	return syncSearchIndex(db)
}
