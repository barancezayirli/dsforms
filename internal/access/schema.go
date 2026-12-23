package access

import (
	"database/sql"
	"fmt"

	"github.com/barancezayirli/formward/internal/dbconn"
)

const peopleSchema = `
CREATE TABLE IF NOT EXISTS users (
    id                  TEXT PRIMARY KEY,
    username            TEXT NOT NULL UNIQUE,
    password            TEXT NOT NULL,
    is_default_password INTEGER NOT NULL DEFAULT 1,
    created_at          DATETIME NOT NULL DEFAULT (datetime('now'))
);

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
-- expires_at is '' for a token that never expires, matching submissions.held_at rather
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
`

// Migrate brings the tables of people, sessions, tokens and connected apps up to date.
// Safe to call on an existing DB (idempotent).
func Migrate(db *sql.DB) error {
	if _, err := db.Exec(peopleSchema); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	alters := []string{
		// Empty is every form, so existing tokens keep the access they have.
		"ALTER TABLE api_tokens ADD COLUMN form_ids TEXT NOT NULL DEFAULT ''",
		// Empty is a token minted by hand. An OAuth access token carries the
		// grant that issued it, so revoking the grant can find it.
		// TestUpgradeFromAnUnscopedTokenTable covers this too: ListAPITokens
		// filters on the column, so a missing ALTER fails it on a legacy table.
		"ALTER TABLE api_tokens ADD COLUMN grant_id TEXT NOT NULL DEFAULT ''",
	}
	indexes := []string{
		"CREATE INDEX IF NOT EXISTS idx_api_tokens_grant_id ON api_tokens(grant_id)",
	}
	return dbconn.Alter(db, alters, indexes)
}
