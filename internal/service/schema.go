package service

import (
	"database/sql"
	"fmt"

	"github.com/barancezayirli/formward/internal/access"
)

// What the database says when a write breaks a rule that a trigger keeps (see rules).
const (
	saysNoTerms        = "formward: no terms"
	saysLastOwner      = "formward: last owner"
	saysOneOnFirstPlan = "formward: one on the first plan"
	saysMayNotInvite   = "formward: may not invite"
	saysAlreadyMember  = "formward: a member already"
	saysNoMember       = "formward: no member"
)

// An organization counts as its maker's free one while it is on the first plan, and,
// having been made there (as_made), until it gets another plan.
const counts = `(as_made = 1 OR plan = (SELECT id FROM plans WHERE first = 1))`

const schema = `
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email ON users(username COLLATE NOCASE);

-- Written before the account, in the same write, so that there is no account without it.
CREATE TABLE IF NOT EXISTS terms_accepted (
    user_id     TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED,
    version     TEXT NOT NULL,
    accepted_at DATETIME NOT NULL
);
CREATE TRIGGER IF NOT EXISTS users_accept_terms BEFORE INSERT ON users
WHEN NOT EXISTS (SELECT 1 FROM terms_accepted WHERE user_id = NEW.id)
BEGIN SELECT RAISE(ABORT, '` + saysNoTerms + `'); END;

-- One link of each kind for an account: a newer one takes the place of the earlier.
CREATE TABLE IF NOT EXISTS email_links (
    link_hash TEXT PRIMARY KEY,
    user_id   TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    purpose   TEXT NOT NULL CHECK (purpose IN ('verify', 'reset', 'change')),
    email     TEXT NOT NULL,
    until     DATETIME NOT NULL,
    UNIQUE (user_id, purpose)
);

CREATE TABLE IF NOT EXISTS plans (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL,
    forms         INTEGER NOT NULL,
    users         INTEGER NOT NULL,
    messages      INTEGER NOT NULL,
    held_days     INTEGER NOT NULL,
    notices       INTEGER NOT NULL,
    waitlist_mail INTEGER NOT NULL,
    agents        INTEGER NOT NULL,
    first         INTEGER NOT NULL DEFAULT 0 CHECK (first IN (0, 1))
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_plans_first ON plans(first) WHERE first = 1;

CREATE TABLE IF NOT EXISTS organizations (
    id      TEXT PRIMARY KEY,
    name    TEXT NOT NULL,
    plan    TEXT NOT NULL REFERENCES plans(id),
    made_by TEXT NOT NULL,
    made_at DATETIME NOT NULL,
    as_made INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS idx_organizations_made_by ON organizations(made_by);
CREATE TRIGGER IF NOT EXISTS organizations_one_made BEFORE INSERT ON organizations
WHEN (NEW.as_made = 1 OR NEW.plan = (SELECT id FROM plans WHERE first = 1))
    AND EXISTS (SELECT 1 FROM organizations WHERE made_by = NEW.made_by AND ` + counts + `)
BEGIN SELECT RAISE(ABORT, '` + saysOneOnFirstPlan + `'); END;
CREATE TRIGGER IF NOT EXISTS organizations_one_moved BEFORE UPDATE OF plan ON organizations
WHEN NEW.plan <> OLD.plan AND NEW.plan = (SELECT id FROM plans WHERE first = 1)
    AND EXISTS (SELECT 1 FROM organizations WHERE made_by = NEW.made_by AND id <> OLD.id AND ` + counts + `)
BEGIN SELECT RAISE(ABORT, '` + saysOneOnFirstPlan + `'); END;
CREATE TRIGGER IF NOT EXISTS organizations_another_plan AFTER UPDATE OF plan ON organizations
WHEN NEW.plan <> OLD.plan
BEGIN UPDATE organizations SET as_made = 0 WHERE id = NEW.id; END;

CREATE TABLE IF NOT EXISTS members (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role            TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'member')),
    since           DATETIME NOT NULL,
    PRIMARY KEY (organization_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_members_user ON members(user_id);
-- The last owner stays, also when their account is deleted. An organization that is
-- deleted takes everybody with it.
CREATE TRIGGER IF NOT EXISTS members_last_owner_stays BEFORE DELETE ON members
WHEN OLD.role = 'owner' AND EXISTS (SELECT 1 FROM organizations WHERE id = OLD.organization_id)
    AND NOT EXISTS (SELECT 1 FROM members WHERE organization_id = OLD.organization_id AND role = 'owner' AND user_id <> OLD.user_id)
BEGIN SELECT RAISE(ABORT, '` + saysLastOwner + `'); END;
CREATE TRIGGER IF NOT EXISTS members_last_owner_keeps_the_role BEFORE UPDATE ON members
WHEN OLD.role = 'owner' AND (NEW.role <> 'owner' OR NEW.organization_id <> OLD.organization_id)
    AND NOT EXISTS (SELECT 1 FROM members WHERE organization_id = OLD.organization_id AND role = 'owner' AND user_id <> OLD.user_id)
BEGIN SELECT RAISE(ABORT, '` + saysLastOwner + `'); END;

-- One invite to an address at a time.
CREATE TABLE IF NOT EXISTS invites (
    id              TEXT NOT NULL UNIQUE,
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    email           TEXT NOT NULL COLLATE NOCASE,
    role            TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'member')),
    invited_by      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    link_hash       TEXT NOT NULL UNIQUE,
    sent_at         DATETIME NOT NULL,
    until           DATETIME NOT NULL,
    UNIQUE (organization_id, email)
);
CREATE TRIGGER IF NOT EXISTS invites_by_whom_may BEFORE INSERT ON invites
BEGIN
    SELECT RAISE(ABORT, '` + saysMayNotInvite + `') WHERE NOT EXISTS (SELECT 1 FROM members
        WHERE organization_id = NEW.organization_id AND user_id = NEW.invited_by
        AND (role = 'owner' OR role = 'admin' AND NEW.role <> 'owner'));
    SELECT RAISE(ABORT, '` + saysAlreadyMember + `') WHERE EXISTS (SELECT 1 FROM members m JOIN users u ON u.id = m.user_id
        WHERE m.organization_id = NEW.organization_id AND u.username = NEW.email COLLATE NOCASE);
END;

-- What ends with a person, in the write that takes them out or gives them another role.
CREATE TRIGGER IF NOT EXISTS members_gone AFTER DELETE ON members
BEGIN
    DELETE FROM api_tokens WHERE organization_id = OLD.organization_id AND user_id = OLD.user_id;
    DELETE FROM oauth_auth_codes WHERE organization_id = OLD.organization_id AND user_id = OLD.user_id;
    DELETE FROM oauth_grants WHERE organization_id = OLD.organization_id AND user_id = OLD.user_id;
    DELETE FROM invites WHERE organization_id = OLD.organization_id AND invited_by = OLD.user_id;
END;
CREATE TRIGGER IF NOT EXISTS members_another_role AFTER UPDATE OF role ON members
BEGIN
    DELETE FROM invites WHERE organization_id = NEW.organization_id AND invited_by = NEW.user_id
        AND (NEW.role = 'member' OR NEW.role = 'admin' AND role = 'owner');
END;

-- Only a member has a token, a code or a connected app in an organization.
CREATE TRIGGER IF NOT EXISTS api_tokens_of_a_member BEFORE INSERT ON api_tokens
WHEN NOT EXISTS (SELECT 1 FROM members WHERE organization_id = NEW.organization_id AND user_id = NEW.user_id)
BEGIN SELECT RAISE(ABORT, '` + saysNoMember + `'); END;
CREATE TRIGGER IF NOT EXISTS oauth_auth_codes_of_a_member BEFORE INSERT ON oauth_auth_codes
WHEN NOT EXISTS (SELECT 1 FROM members WHERE organization_id = NEW.organization_id AND user_id = NEW.user_id)
BEGIN SELECT RAISE(ABORT, '` + saysNoMember + `'); END;
CREATE TRIGGER IF NOT EXISTS oauth_grants_of_a_member BEFORE INSERT ON oauth_grants
WHEN NOT EXISTS (SELECT 1 FROM members WHERE organization_id = NEW.organization_id AND user_id = NEW.user_id)
BEGIN SELECT RAISE(ABORT, '` + saysNoMember + `'); END;

-- Whose a form or a waitlist is or was.
CREATE TABLE IF NOT EXISTS addresses (
    id              TEXT PRIMARY KEY CHECK (id <> ''),
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    kind            TEXT NOT NULL CHECK (kind IN ('form', 'waitlist')),
    gone            INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_addresses_organization ON addresses(organization_id);

-- A setting that is NULL is the plan's. last_day is a date in UTC, "2030-12-31".
CREATE TABLE IF NOT EXISTS exceptions (
    organization_id TEXT PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    forms           INTEGER,
    users           INTEGER,
    messages        INTEGER,
    held_days       INTEGER,
    notices         INTEGER,
    waitlist_mail   INTEGER,
    agents          INTEGER,
    why             TEXT NOT NULL,
    last_day        TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS usage (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    month           TEXT NOT NULL,
    accepted        INTEGER NOT NULL,
    held            INTEGER NOT NULL,
    PRIMARY KEY (organization_id, month)
);
`

// migrate brings the main database up to date. A later column goes into schema and into
// dbconn.Alter after it.
func migrate(tx *sql.Tx) error {
	if err := access.MigrateShared(tx); err != nil {
		return err
	}
	if _, err := tx.Exec(schema); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	return nil
}
