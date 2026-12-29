package service

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
)

// What the database says when a write breaks a rule that a trigger keeps (see rules).
const (
	saysNoTerms        = "formward: no terms"
	saysLastOwner      = "formward: last owner"
	saysOneOnFirstPlan = "formward: one on the first plan"
	saysMayNotInvite   = "formward: may not invite"
	saysAlreadyMember  = "formward: a member already"
	saysNoMember       = "formward: no member"
	saysNotAnEmail     = "formward: not an email"
	saysOwnersInvite   = "formward: the invite of an owner"
)

// An organization counts as its maker's free one while it is on the first plan, and,
// having been made there (as_made), until it gets another plan.
const counts = `leaving_at IS NULL AND (as_made = 1 OR plan = (SELECT id FROM plans WHERE first = 1))`

const tables = `

-- Written before the account, in the same write, so that there is no account without it.
CREATE TABLE IF NOT EXISTS terms_accepted (
    user_id     TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED,
    version     TEXT NOT NULL,
    accepted_at DATETIME NOT NULL
);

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
    agents        INTEGER NOT NULL,
    first         INTEGER NOT NULL DEFAULT 0 CHECK (first IN (0, 1)),
    emails        INTEGER NOT NULL DEFAULT 0, -- for one month
    product       TEXT NOT NULL DEFAULT '', -- Stripe's id, '' for one that was made by command
    price         TEXT NOT NULL DEFAULT '', -- Stripe's id, '' for one that isn't sold
    cents         INTEGER NOT NULL DEFAULT 0, -- for a month, in the smallest part of the currency
    currency      TEXT NOT NULL DEFAULT '',
    place         INTEGER NOT NULL DEFAULT 0,
    on_sale       INTEGER NOT NULL DEFAULT 0,
    twenty        INTEGER NOT NULL DEFAULT 0,
    freebie       INTEGER NOT NULL DEFAULT 0,
    own_name      INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS organizations (
    id      TEXT PRIMARY KEY,
    name    TEXT NOT NULL,
    plan    TEXT NOT NULL REFERENCES plans(id),
    made_by TEXT NOT NULL,
    made_at DATETIME NOT NULL,
    as_made INTEGER NOT NULL DEFAULT 1,
    to_make INTEGER NOT NULL DEFAULT 0, -- its database was never opened yet
    leaving_at DATETIME -- since when it is being deleted: nobody finds it from then on
);
CREATE INDEX IF NOT EXISTS idx_organizations_made_by ON organizations(made_by);

CREATE TABLE IF NOT EXISTS members (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role            TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'member')),
    since           DATETIME NOT NULL,
    used            INTEGER NOT NULL DEFAULT 0, -- the highest of a person's is the one used last
    PRIMARY KEY (organization_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_members_user ON members(user_id);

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
CREATE INDEX IF NOT EXISTS idx_invites_email ON invites(email);

-- Who is out of an organization and whose address its forms may still write to.
CREATE TABLE IF NOT EXISTS leavers (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    email           TEXT NOT NULL COLLATE NOCASE,
    PRIMARY KEY (organization_id, email)
);

-- The addresses somebody had while they were in an organization, apart from the one they have
-- now. Its forms can still write to one of them.
CREATE TABLE IF NOT EXISTS former_emails (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    email           TEXT NOT NULL COLLATE NOCASE,
    PRIMARY KEY (organization_id, user_id, email)
);

-- The addresses outside of an organization that its forms write to: the hash of the newest
-- link that asks, until when it works, the hash of the one that was handed over (or may have
-- been), and
-- when somebody there said yes.
CREATE TABLE IF NOT EXISTS notice_addresses (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    email           TEXT NOT NULL CHECK (email <> '') COLLATE NOCASE,
    link_hash       TEXT,
    until           DATETIME,
    sent_hash       TEXT,
    said_yes        DATETIME,
    said_no         DATETIME,
    end_key         TEXT,
    PRIMARY KEY (organization_id, email)
);
CREATE INDEX IF NOT EXISTS idx_notice_addresses_link ON notice_addresses(link_hash);

-- Whose a form or a waitlist is or was.
CREATE TABLE IF NOT EXISTS addresses (
    id              TEXT PRIMARY KEY CHECK (id <> ''),
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    kind            TEXT NOT NULL CHECK (kind IN ('form', 'waitlist')),
    added_at        DATETIME NOT NULL DEFAULT '1970-01-01 00:00:00',
    gone            INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_addresses_organization ON addresses(organization_id);
-- What is gone stays for good, and is not read to count or list what is there.
CREATE INDEX IF NOT EXISTS idx_addresses_live ON addresses(organization_id, kind) WHERE gone = 0;

-- A setting that is NULL is the plan's. last_day is a date in UTC, "2030-12-31".
CREATE TABLE IF NOT EXISTS exceptions (
    organization_id TEXT PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    forms           INTEGER,
    users           INTEGER,
    messages        INTEGER,
    held_days       INTEGER,
    agents          INTEGER,
    why             TEXT NOT NULL,
    last_day        TEXT NOT NULL,
    emails          INTEGER,
    twenty          INTEGER,
    freebie         INTEGER,
    own_name        INTEGER
);

-- What can be paid beside a plan, and what it adds to it (plan.Extra).
CREATE TABLE IF NOT EXISTS extras (
    id       TEXT PRIMARY KEY CHECK (id <> ''),
    name     TEXT NOT NULL,
    forms    INTEGER NOT NULL DEFAULT 0,
    users    INTEGER NOT NULL DEFAULT 0,
    messages INTEGER NOT NULL DEFAULT 0,
    emails   INTEGER NOT NULL DEFAULT 0,
    product  TEXT NOT NULL DEFAULT '',
    price    TEXT NOT NULL DEFAULT '',
    cents    INTEGER NOT NULL DEFAULT 0,
    currency TEXT NOT NULL DEFAULT '',
    place    INTEGER NOT NULL DEFAULT 0,
    on_sale  INTEGER NOT NULL DEFAULT 0
);

-- What Stripe told (news.go): that it told it, and whom it names. Never what it said of them.
CREATE TABLE IF NOT EXISTS stripe_news (
    id           TEXT PRIMARY KEY,
    kind         TEXT NOT NULL,
    about        INTEGER NOT NULL,
    organization TEXT NOT NULL,
    customer     TEXT NOT NULL,
    subscription TEXT NOT NULL,
    payment      TEXT NOT NULL,
    at           DATETIME NOT NULL,
    noted_at     DATETIME NOT NULL,
    looked       INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_stripe_news_waiting ON stripe_news(about, noted_at) WHERE looked = 0;

-- What is wrong in Stripe now, and whether whoever runs the service was told (catalogue.go).
CREATE TABLE IF NOT EXISTS stripe_mistakes (
    product TEXT NOT NULL, -- Stripe's id, '' for one of the whole list
    said    TEXT NOT NULL,
    told    INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (product, said)
);

-- Who has which extra, one of each. until is when one that was stopped ends, NULL one that
-- goes on.
CREATE TABLE IF NOT EXISTS subscription_extras (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    extra           TEXT NOT NULL REFERENCES extras(id) ON DELETE CASCADE,
    until           DATETIME,
    PRIMARY KEY (organization_id, extra)
);
CREATE INDEX IF NOT EXISTS idx_subscription_extras_extra ON subscription_extras(extra);

-- What of Stripe has to outlive a stop (outlives.go): a second subscription that is ended and
-- paid back, and the troubles that whoever runs the service was told of.
CREATE TABLE IF NOT EXISTS second_subscriptions (
    subscription TEXT PRIMARY KEY,
    customer     TEXT NOT NULL,
    organization TEXT NOT NULL, -- no reference: it is owed also when that one is gone
    noted_at     DATETIME NOT NULL,
    paid_back    INTEGER NOT NULL DEFAULT 0,
    told         INTEGER NOT NULL DEFAULT 0,
    back_cents    INTEGER NOT NULL DEFAULT 0, -- what came back, where paid_back
    back_currency TEXT NOT NULL DEFAULT '',
    owed          TEXT NOT NULL DEFAULT '', -- by invoice, as JSON, once worked out
    tried         INTEGER NOT NULL DEFAULT 0, -- as those of changes
    due           INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS stripe_warnings (
    trouble TEXT PRIMARY KEY,
    told_at DATETIME NOT NULL
);

-- The organizations that an owner deleted (deleted.go). Kept when the rest of them is gone.
CREATE TABLE IF NOT EXISTS deleted_organizations (
    id         TEXT PRIMARY KEY,
    deleted_at DATETIME NOT NULL
);

-- How the subscription of an organization stands, as Stripe said when it was asked
-- (standing.go). Times are nanoseconds, 0 for none.
CREATE TABLE IF NOT EXISTS subscriptions (
    organization_id TEXT PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    customer        TEXT NOT NULL DEFAULT '',
    subscription    TEXT NOT NULL DEFAULT '',
    state           INTEGER NOT NULL DEFAULT 0, -- pay.State
    prices          TEXT NOT NULL DEFAULT 'null',
    next            TEXT NOT NULL DEFAULT 'null', -- what counts from next_at on
    next_at         INTEGER NOT NULL DEFAULT 0,
    next_plan       TEXT NOT NULL DEFAULT '', -- "" the organization's, "*" the first one, or an id
    next_extras     TEXT NOT NULL DEFAULT '[]',
    paid_until      INTEGER NOT NULL DEFAULT 0,
    failed          INTEGER NOT NULL DEFAULT 0,
    card_kind       TEXT NOT NULL DEFAULT '',
    card_brand      TEXT NOT NULL DEFAULT '',
    card_last4      TEXT NOT NULL DEFAULT '',
    asked           INTEGER NOT NULL DEFAULT 0,
    paid_plan       INTEGER NOT NULL DEFAULT 0, -- the organization's plan is one that was paid
    falls           INTEGER NOT NULL DEFAULT 0 -- set only within the write that leaves that plan
);

-- The one way to the payment page that is open for an organization (checkouts.go). Times are
-- nanoseconds, 0 for none.
CREATE TABLE IF NOT EXISTS checkouts (
    organization_id TEXT PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    key             TEXT NOT NULL CHECK (key <> ''),
    user_id         TEXT NOT NULL,
    plan            TEXT NOT NULL,
    extras          TEXT NOT NULL,
    prices          TEXT NOT NULL,
    page            TEXT NOT NULL,
    url             TEXT NOT NULL,
    until           INTEGER NOT NULL,
    since           INTEGER NOT NULL,
    back            INTEGER NOT NULL
);

-- What an owner chose to change of what is paid and isn't finished (changes.go), one for each
-- subscription of an organization. It is written before Stripe is asked. before and after are prices: null where
-- nothing is noted, [] where nothing is paid then. Times are nanoseconds, 0 for none.
CREATE TABLE IF NOT EXISTS changes (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    key             TEXT NOT NULL CHECK (key <> ''),
    kind            TEXT NOT NULL,
    plan            TEXT NOT NULL,
    prices          TEXT NOT NULL,
    before          TEXT NOT NULL,
    after           TEXT NOT NULL,
    turn            INTEGER NOT NULL,
    page            TEXT NOT NULL,
    until           INTEGER NOT NULL,
    copied_at       INTEGER NOT NULL DEFAULT 0, -- when the copy was made that the row comes from
    held            TEXT NOT NULL DEFAULT 'null', -- the prices that were paid when it was chosen
    later           TEXT NOT NULL DEFAULT 'null', -- the prices wished from next_from on, as after
    next_from       INTEGER NOT NULL DEFAULT 0, -- the 1st that later is for
    subscription    TEXT NOT NULL DEFAULT '', -- whose choice it is; '' in older rows: of whichever stands
    chosen_at       INTEGER NOT NULL DEFAULT 0, -- when this one was first kept
    tried           INTEGER NOT NULL DEFAULT 0, -- how often it couldn't be finished
    due             INTEGER NOT NULL DEFAULT 0, -- when it is asked of Stripe again
    asked_at        INTEGER NOT NULL DEFAULT 0, -- when it was chosen, which stays once it is answered
    PRIMARY KEY (organization_id, subscription)
);

-- A purchase of which no answer said whether it was made: it is looked for by its wish for as long
-- as it may still be taken, whatever is chosen meanwhile (watched.go).
CREATE TABLE IF NOT EXISTS watched_purchases (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    wish            TEXT NOT NULL CHECK (wish <> ''),
    chosen          TEXT NOT NULL, -- the change as it was chosen
    chosen_at       INTEGER NOT NULL,
    due             INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (organization_id, wish)
);

-- The extras that an owner stopped, by their products (changes.go): a stop is of the
-- subscription in which it was chosen.
CREATE TABLE IF NOT EXISTS stopped_extras (
    organization_id TEXT PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    subscription    TEXT NOT NULL,
    products        TEXT NOT NULL
);

-- How many emails about messages and to waitlists were counted in a month (emails_used.go).
CREATE TABLE IF NOT EXISTS emails_used (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    month           TEXT NOT NULL,
    emails          INTEGER NOT NULL,
    PRIMARY KEY (organization_id, month)
);

CREATE TABLE IF NOT EXISTS usage (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    month           TEXT NOT NULL,
    accepted        INTEGER NOT NULL,
    held            INTEGER NOT NULL,
    PRIMARY KEY (organization_id, month)
);

-- When the last nightly round that reached every organization was done.
CREATE TABLE IF NOT EXISTS rounds (
    id      INTEGER PRIMARY KEY CHECK (id = 1),
    done_at DATETIME NOT NULL
);

-- Whose plan or exception was changed, until the service has looked at what waits there.
CREATE TABLE IF NOT EXISTS to_look_at (
    organization_id TEXT PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    since           INTEGER NOT NULL, -- the lowest was noted first
    change          INTEGER NOT NULL
);

-- Who has an email to a waitlist to send, and from when.
CREATE TABLE IF NOT EXISTS mail_due (
    organization_id TEXT PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    due             DATETIME NOT NULL,
    note            INTEGER NOT NULL
);

-- Who has a step of a message to be done, and from when.
CREATE TABLE IF NOT EXISTS steps_due (
    organization_id TEXT PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    due             DATETIME NOT NULL,
    note            INTEGER NOT NULL
);

-- The files with everything of an organization (exports.go). user_id is who asked: a file
-- stays when their account goes, so it refers to nothing. until is the last moment of a
-- ready one.
CREATE TABLE IF NOT EXISTS exports (
    id              TEXT PRIMARY KEY,
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id         TEXT NOT NULL,
    asked_at        DATETIME NOT NULL,
    state           TEXT NOT NULL CHECK (state IN ('making', 'ready', 'failed')),
    begun           INTEGER NOT NULL DEFAULT 0,
    name            TEXT NOT NULL DEFAULT '',
    size            INTEGER NOT NULL DEFAULT 0,
    until           DATETIME NOT NULL DEFAULT '',
    -- How often the email that it is there may still be sent: 0 where none is owed.
    mail            INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_exports_organization ON exports(organization_id);

-- Which owner was told of which limit of a month (limit_emails.go).
CREATE TABLE IF NOT EXISTS limit_emails (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    month           TEXT NOT NULL,
    kind            TEXT NOT NULL CHECK (kind IN ('near', 'over', 'emails-near', 'emails-over')),
    bound           INTEGER NOT NULL, -- the limit in force
    user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    claimed_until   TEXT NOT NULL DEFAULT '',
    tries           INTEGER NOT NULL DEFAULT 0,
    settled         INTEGER NOT NULL DEFAULT 0, -- nothing more is to be sent
    sent            INTEGER NOT NULL DEFAULT 0, -- it was, or may have arrived
    PRIMARY KEY (organization_id, month, kind, bound, user_id)
);

-- A payment that is missing, while it is (missing.go). since is when it was first tried, or
-- when a dispute began, and due when it is to be looked at again. tried is the card that the
-- bank was last asked with, and refused_* the one that it last said no to. refused_at is when
-- it first did so to that one. refused_of is the moment since and the card that refused_at is
-- of: beside another moment or card it says nothing.
CREATE TABLE IF NOT EXISTS missing_payments (
    organization_id TEXT PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    subscription    TEXT NOT NULL,
    since           INTEGER NOT NULL,
    invoice         TEXT NOT NULL,
    disputed        INTEGER NOT NULL,
    confirm         INTEGER NOT NULL,
    open_cents      INTEGER NOT NULL DEFAULT 0, -- what the open invoice is over
    open_currency   TEXT NOT NULL DEFAULT '',
    method          TEXT NOT NULL DEFAULT '', -- Stripe's id of the way of paying that is there now
    tried           TEXT NOT NULL,
    refused_kind    TEXT NOT NULL,
    refused_brand   TEXT NOT NULL,
    refused_last4   TEXT NOT NULL,
    refused_at      INTEGER NOT NULL DEFAULT 0,
    refused_of      TEXT NOT NULL DEFAULT '',
    seventh         INTEGER NOT NULL DEFAULT 0, -- the try of the seventh day is done
    ending          INTEGER NOT NULL DEFAULT 0, -- it is being ended for want of it
    due             INTEGER NOT NULL DEFAULT 0
);

-- Which owner was told of which failed payment, as limit_emails does it.
CREATE TABLE IF NOT EXISTS payment_emails (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    since           INTEGER NOT NULL,
    user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    claimed_until   TEXT NOT NULL DEFAULT '',
    tries           INTEGER NOT NULL DEFAULT 0,
    settled         INTEGER NOT NULL DEFAULT 0,
    sent            INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (organization_id, since, user_id)
);
`

// ownersInvite says whether an invite i is an owner's: one whose sender is an owner now,
// and whose time is not over at the moment that is bound to it.
const ownersInvite = `(i.until > ? AND EXISTS (SELECT 1 FROM members
    WHERE organization_id = i.organization_id AND user_id = i.invited_by AND role = 'owner'))`

// emails is every column that keeps an email address.
var emails = []struct{ table, column string }{{"users", "username"}, {"invites", "email"}, {"email_links", "email"}}

// blanks are the signs no email has: the control characters, and every kind of space.
const blanks = `char(1) || '-' || char(32) || char(127) || '-' || char(160) || char(5760) || char(8192) || '-' || char(8202) ||
    char(8232, 8233, 8239, 8287, 12288, 65279)`

// emailTriggers refuse what is no email, whoever writes it (see readEmail for who does).
func emailTriggers() (all []string) {
	for _, e := range emails {
		for _, on := range []struct{ name, when string }{{"new", "INSERT"}, {"changed", "UPDATE OF " + e.column}} {
			value := "NEW." + e.column
			all = append(all, "CREATE TRIGGER "+e.table+"_"+on.name+"_email BEFORE "+on.when+" ON "+e.table+
				"\nWHEN "+value+" NOT GLOB '?*@?*' OR "+value+" GLOB '*[' || "+blanks+" || ']*'"+
				" OR instr(CAST("+value+" AS BLOB), x'00') > 0"+
				"\nBEGIN SELECT RAISE(ABORT, '"+saysNotAnEmail+"'); END")
		}
	}
	return all
}

// noted makes a trigger that notes, in the write that changes what an organization may do,
// that it is to be looked at: whoever writes it. of selects those it concerns. One that
// is noted already keeps its place.
func noted(name, when, of string) string {
	return "CREATE TRIGGER " + name + " AFTER " + when + `
BEGIN
    INSERT INTO to_look_at (organization_id, since, change)
        SELECT id, (SELECT COALESCE(MAX(since), 0) + 1 FROM to_look_at), random() FROM organizations WHERE leaving_at IS NULL AND (` + of + `)
        ON CONFLICT (organization_id) DO UPDATE SET change = excluded.change;
END`
}

// indexes are those that keep a rule.
var indexes = []string{
	"CREATE UNIQUE INDEX idx_users_email ON users(username COLLATE NOCASE)",
	"CREATE UNIQUE INDEX idx_plans_first ON plans(first) WHERE first = 1",
	"CREATE UNIQUE INDEX idx_plans_product ON plans(product) WHERE product <> ''",
	"CREATE UNIQUE INDEX idx_extras_product ON extras(product) WHERE product <> ''",
	"CREATE UNIQUE INDEX idx_exports_making ON exports(organization_id) WHERE state = 'making'",
	// The key of the link that ends the emails of an address is that address's alone.
	"CREATE UNIQUE INDEX idx_notice_addresses_end ON notice_addresses(end_key) WHERE end_key IS NOT NULL",
}

// triggers are the rules. A start makes anew each that a database has with another text, so
// that a corrected one reaches a database that is there.
var triggers = append(append(emailTriggers(),
	noted("organizations_to_look_at", "UPDATE OF plan ON organizations", "id = NEW.id"),
	noted("exceptions_to_look_at", "INSERT ON exceptions", "id = NEW.organization_id"),
	noted("exceptions_changed_to_look_at", "UPDATE ON exceptions", "id = NEW.organization_id"),
	noted("exceptions_ended_to_look_at", "DELETE ON exceptions", "id = OLD.organization_id"),
	noted("plans_to_look_at", "UPDATE OF forms, users, messages, held_days, agents, emails, twenty, freebie, own_name ON plans", "plan = NEW.id"),
	noted("extras_had_to_look_at", "INSERT ON subscription_extras", "id = NEW.organization_id"),
	noted("extras_had_changed_to_look_at", "UPDATE ON subscription_extras", "id = NEW.organization_id"),
	noted("extras_had_ended_to_look_at", "DELETE ON subscription_extras", "id = OLD.organization_id"),
	noted("extras_to_look_at", "UPDATE OF forms, users, messages, emails ON extras",
		"id IN (SELECT organization_id FROM subscription_extras WHERE extra = NEW.id)")),
	`CREATE TRIGGER users_accept_terms BEFORE INSERT ON users
WHEN NOT EXISTS (SELECT 1 FROM terms_accepted WHERE user_id = NEW.id)
BEGIN SELECT RAISE(ABORT, '`+saysNoTerms+`'); END`,
	`CREATE TRIGGER organizations_one_made BEFORE INSERT ON organizations
WHEN (NEW.as_made = 1 OR NEW.plan = (SELECT id FROM plans WHERE first = 1))
    AND EXISTS (SELECT 1 FROM organizations WHERE made_by = NEW.made_by AND `+counts+`)
BEGIN SELECT RAISE(ABORT, '`+saysOneOnFirstPlan+`'); END`,
	`CREATE TRIGGER organizations_one_moved BEFORE UPDATE OF plan ON organizations
WHEN NEW.plan <> OLD.plan AND NEW.plan = (SELECT id FROM plans WHERE first = 1)
    AND EXISTS (SELECT 1 FROM organizations WHERE made_by = NEW.made_by AND id <> OLD.id AND `+counts+`)
    AND NOT EXISTS (SELECT 1 FROM subscriptions WHERE organization_id = OLD.id AND falls = 1)
BEGIN SELECT RAISE(ABORT, '`+saysOneOnFirstPlan+`'); END`,
	`CREATE TRIGGER organizations_another_plan AFTER UPDATE OF plan ON organizations
WHEN NEW.plan <> OLD.plan
BEGIN UPDATE organizations SET as_made = 0 WHERE id = NEW.id; END`,
	// The last owner stays, also when their account is deleted. An organization that is
	// being deleted takes everybody with it.
	`CREATE TRIGGER members_last_owner_stays BEFORE DELETE ON members
WHEN OLD.role = 'owner' AND EXISTS (SELECT 1 FROM organizations WHERE id = OLD.organization_id AND leaving_at IS NULL)
    AND NOT EXISTS (SELECT 1 FROM members WHERE organization_id = OLD.organization_id AND role = 'owner' AND user_id <> OLD.user_id)
BEGIN SELECT RAISE(ABORT, '`+saysLastOwner+`'); END`,
	`CREATE TRIGGER members_last_owner_keeps_the_role BEFORE UPDATE ON members
WHEN OLD.role = 'owner' AND (NEW.role <> 'owner' OR NEW.organization_id <> OLD.organization_id)
    AND NOT EXISTS (SELECT 1 FROM members WHERE organization_id = OLD.organization_id AND role = 'owner' AND user_id <> OLD.user_id)
BEGIN SELECT RAISE(ABORT, '`+saysLastOwner+`'); END`,
	`CREATE TRIGGER invites_by_whom_may BEFORE INSERT ON invites
BEGIN
    SELECT RAISE(ABORT, '`+saysMayNotInvite+`') WHERE NOT EXISTS (SELECT 1 FROM members
        WHERE organization_id = NEW.organization_id AND user_id = NEW.invited_by
        AND (role = 'owner' OR role = 'admin' AND NEW.role <> 'owner'));
    SELECT RAISE(ABORT, '`+saysAlreadyMember+`') WHERE EXISTS (SELECT 1 FROM members m JOIN users u ON u.id = m.user_id
        WHERE m.organization_id = NEW.organization_id AND u.username = NEW.email COLLATE NOCASE);
END`,
	// What ends with a person, in the write that takes them out or gives them another role,
	// and the invites to their address: none from before lets them back in.
	`CREATE TRIGGER members_gone AFTER DELETE ON members
BEGIN
    DELETE FROM api_tokens WHERE organization_id = OLD.organization_id AND user_id = OLD.user_id;
    DELETE FROM oauth_auth_codes WHERE organization_id = OLD.organization_id AND user_id = OLD.user_id;
    DELETE FROM oauth_grants WHERE organization_id = OLD.organization_id AND user_id = OLD.user_id;
    DELETE FROM invites WHERE organization_id = OLD.organization_id AND (invited_by = OLD.user_id
        OR email = (SELECT username FROM users WHERE id = OLD.user_id));
    -- They leave with every address they had here, but one that a member has now.
    INSERT OR IGNORE INTO former_emails (organization_id, user_id, email)
        SELECT OLD.organization_id, id, username FROM users WHERE id = OLD.user_id
        AND EXISTS (SELECT 1 FROM organizations WHERE id = OLD.organization_id);
    -- A yes that one of their addresses said here ends with them, and so does a link that
    -- asks for one. A no stays: it is the address's own.
    DELETE FROM notice_addresses WHERE organization_id = OLD.organization_id AND said_no IS NULL AND email IN
        (SELECT email FROM former_emails WHERE organization_id = OLD.organization_id AND user_id = OLD.user_id);
    UPDATE notice_addresses SET link_hash = NULL, until = NULL, sent_hash = NULL
        WHERE organization_id = OLD.organization_id AND email IN
        (SELECT email FROM former_emails WHERE organization_id = OLD.organization_id AND user_id = OLD.user_id);
    INSERT OR IGNORE INTO leavers (organization_id, email)
        SELECT organization_id, email FROM former_emails
        WHERE organization_id = OLD.organization_id AND user_id = OLD.user_id
        AND EXISTS (SELECT 1 FROM organizations WHERE id = OLD.organization_id)
        AND email NOT IN (SELECT u.username FROM members m JOIN users u ON u.id = m.user_id
            WHERE m.organization_id = OLD.organization_id);
END`,
	// Whoever is back gets the messages again, at every address they had: but one that
	// somebody else has by now, who was here and is out.
	`CREATE TRIGGER members_back AFTER INSERT ON members
BEGIN
    DELETE FROM leavers WHERE organization_id = NEW.organization_id
        AND (email = (SELECT username FROM users WHERE id = NEW.user_id)
            OR email IN (SELECT email FROM former_emails WHERE organization_id = NEW.organization_id AND user_id = NEW.user_id))
        AND email NOT IN (SELECT u.username FROM former_emails f JOIN users u ON u.id = f.user_id
            WHERE f.organization_id = NEW.organization_id
            AND u.id NOT IN (SELECT user_id FROM members WHERE organization_id = NEW.organization_id));
END`,
	`CREATE TRIGGER members_another_role AFTER UPDATE OF role ON members
BEGIN
    DELETE FROM invites WHERE organization_id = NEW.organization_id AND invited_by = NEW.user_id
        AND (NEW.role = 'member' OR NEW.role = 'admin' AND role = 'owner');
END`,
	// Only a member has a token, a code or a connected app in an organization.
	`CREATE TRIGGER api_tokens_of_a_member BEFORE INSERT ON api_tokens
WHEN NOT EXISTS (SELECT 1 FROM members WHERE organization_id = NEW.organization_id AND user_id = NEW.user_id)
BEGIN SELECT RAISE(ABORT, '`+saysNoMember+`'); END`,
	`CREATE TRIGGER oauth_auth_codes_of_a_member BEFORE INSERT ON oauth_auth_codes
WHEN NOT EXISTS (SELECT 1 FROM members WHERE organization_id = NEW.organization_id AND user_id = NEW.user_id)
BEGIN SELECT RAISE(ABORT, '`+saysNoMember+`'); END`,
	`CREATE TRIGGER oauth_grants_of_a_member BEFORE INSERT ON oauth_grants
WHEN NOT EXISTS (SELECT 1 FROM members WHERE organization_id = NEW.organization_id AND user_id = NEW.user_id)
BEGIN SELECT RAISE(ABORT, '`+saysNoMember+`'); END`,
	// An account that goes is taken out first, while its address is still there to ask: all
	// that ends with a membership ends so.
	`CREATE TRIGGER users_gone BEFORE DELETE ON users
BEGIN
    DELETE FROM members WHERE user_id = OLD.id;
END`,
	// An address somebody leaves lets nobody back into the organizations they are in, and
	// stays known there as theirs. The one they take is a member's, and no leaver's.
	`CREATE TRIGGER users_another_email AFTER UPDATE OF username ON users
WHEN OLD.username <> NEW.username COLLATE NOCASE
BEGIN
    DELETE FROM invites WHERE email = OLD.username
        AND organization_id IN (SELECT organization_id FROM members WHERE user_id = NEW.id);
    INSERT OR IGNORE INTO former_emails (organization_id, user_id, email)
        SELECT organization_id, NEW.id, OLD.username FROM members WHERE user_id = NEW.id;
    DELETE FROM leavers WHERE email = NEW.username
        AND organization_id IN (SELECT organization_id FROM members WHERE user_id = NEW.id);
END`,
	// An owner's invite is replaced by an owner alone, until its time is over.
	`CREATE TRIGGER invites_owners_stay BEFORE UPDATE ON invites
WHEN OLD.until > NEW.sent_at
    AND EXISTS (SELECT 1 FROM members WHERE organization_id = OLD.organization_id AND user_id = OLD.invited_by AND role = 'owner')
    AND NOT EXISTS (SELECT 1 FROM members WHERE organization_id = NEW.organization_id AND user_id = NEW.invited_by AND role = 'owner')
BEGIN SELECT RAISE(ABORT, '`+saysOwnersInvite+`'); END`,
)

// migrate brings the main database up to date, in the one write it is given. A later column
// goes into tables and into dbconn.Alter after them; a rule is changed where it stands.
func migrate(tx *sql.Tx) error {
	if err := access.MigrateShared(tx); err != nil {
		return err
	}
	if _, err := tx.Exec(tables); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	var asked bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM pragma_table_info('changes') WHERE name = 'asked_at')").Scan(&asked); err != nil {
		return err
	}
	if err := dbconn.Alter(tx, []string{
		"ALTER TABLE addresses ADD COLUMN added_at DATETIME NOT NULL DEFAULT '1970-01-01 00:00:00'",
		"ALTER TABLE members ADD COLUMN used INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE organizations ADD COLUMN to_make INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE organizations ADD COLUMN leaving_at DATETIME",
		"ALTER TABLE plans ADD COLUMN product TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE plans ADD COLUMN price TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE plans ADD COLUMN cents INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE plans ADD COLUMN currency TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE plans ADD COLUMN place INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE plans ADD COLUMN on_sale INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE extras ADD COLUMN product TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE extras ADD COLUMN price TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE extras ADD COLUMN cents INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE extras ADD COLUMN currency TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE extras ADD COLUMN place INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE extras ADD COLUMN on_sale INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE exports ADD COLUMN mail INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE missing_payments ADD COLUMN refused_at INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE missing_payments ADD COLUMN refused_of TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE changes ADD COLUMN later TEXT NOT NULL DEFAULT 'null'",
		"ALTER TABLE changes ADD COLUMN next_from INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE changes ADD COLUMN subscription TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE changes ADD COLUMN chosen_at INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE changes ADD COLUMN tried INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE changes ADD COLUMN due INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE changes ADD COLUMN asked_at INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE second_subscriptions ADD COLUMN tried INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE second_subscriptions ADD COLUMN due INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE plans ADD COLUMN twenty INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE plans ADD COLUMN freebie INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE plans ADD COLUMN own_name INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE exceptions ADD COLUMN twenty INTEGER",
		"ALTER TABLE exceptions ADD COLUMN freebie INTEGER",
		"ALTER TABLE exceptions ADD COLUMN own_name INTEGER",
		"ALTER TABLE notice_addresses ADD COLUMN said_no DATETIME",
		"ALTER TABLE notice_addresses ADD COLUMN end_key TEXT",
	}, nil); err != nil {
		return err
	}
	// A row from before the column was chosen when it was first kept.
	if !asked {
		if _, err := tx.Exec("UPDATE changes SET asked_at = chosen_at"); err != nil {
			return fmt.Errorf("note when what is changing was chosen: %w", err)
		}
	}
	if err := keyChanges(tx); err != nil {
		return fmt.Errorf("give each subscription its own change: %w", err)
	}
	if err := numberEmails(tx); err != nil {
		return fmt.Errorf("give the plans their number of emails: %w", err)
	}
	if err := makeRules(tx); err != nil {
		return fmt.Errorf("make the rules: %w", err)
	}
	return nil
}

// makeRules gives the database the triggers of this version, and no other, and the indexes
// that keep a rule. What is there as this version makes it is left: every change of the
// schema makes every connection read the whole of it anew.
func makeRules(tx *sql.Tx) error {
	old, err := makeAsWritten(tx, "trigger", triggers)
	if err != nil {
		return err
	}
	for _, name := range old {
		if _, err := tx.Exec("DROP TRIGGER " + quoted(name)); err != nil {
			return err
		}
	}
	// An index that is none of these belongs to a table, and stays.
	_, err = makeAsWritten(tx, "index", indexes)
	return err
}

// makeAsWritten makes each of wanted, a trigger or an index (kind), that the database
// doesn't have with this text, and names those it has of the kind that none of wanted is.
func makeAsWritten(tx *sql.Tx, kind string, wanted []string) (others []string, err error) {
	has, err := definitionsOf(tx, kind)
	if err != nil {
		return nil, err
	}
	for _, makes := range wanted {
		words := strings.Fields(makes)
		name := words[slices.Index(words, strings.ToUpper(kind))+1]
		old, there := has[name]
		delete(has, name)
		if old.text == makes {
			continue
		}
		if there {
			if _, err := tx.Exec("DROP " + kind + " " + quoted(old.name)); err != nil {
				return nil, err
			}
		}
		if _, err := tx.Exec(makes); err != nil {
			return nil, err
		}
	}
	for _, one := range has {
		others = append(others, one.name)
	}
	return others, nil
}

// quoted is a name in quotes as SQL writes one: it is what the database says it is.
func quoted(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

// definition is one thing of a schema: its name as it is stored, and the text it was made by.
type definition struct{ name, text string }

// definitionsOf is everything of a kind that was made by a text, by its name in small
// letters: SQLite takes a name in capitals for the same one. Its lower() folds what it
// does there, A to Z. Those of this version are written in small letters.
func definitionsOf(tx *sql.Tx, kind string) (map[string]definition, error) {
	rows, err := tx.Query("SELECT lower(name), name, sql FROM sqlite_master WHERE type = ? AND sql IS NOT NULL", kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all := map[string]definition{}
	for rows.Next() {
		var key string
		var one definition
		if err := rows.Scan(&key, &one.name, &one.text); err != nil {
			return nil, err
		}
		all[key] = one
	}
	return all, rows.Err()
}
