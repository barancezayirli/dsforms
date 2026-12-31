package service

// What the database says when a write breaks a rule that a trigger keeps (see rules).
const (
	saysNoTerms        = "formward: no terms"
	saysLastOwner      = "formward: last owner"
	saysOneOnFirstPlan = "formward: one on the first plan"
	saysMayNotInvite   = "formward: may not invite"
	saysAlreadyMember  = "formward: a member already"
	saysLogStays       = "formward: the log is only added to"
	saysNoMember       = "formward: no member"
	saysNotAnEmail     = "formward: not an email"
	saysOwnersInvite   = "formward: the invite of an owner"
)

// An organization counts as its maker's free one while it is on the first plan, and,
// having been made there (as_made), until it gets another plan.
const counts = `leaving_at IS NULL AND (as_made = 1 OR plan = (SELECT id FROM plans WHERE first = 1))`

const tables = `

-- Written before the account, in the same write, so that there is no account without it.
-- One row for each version that somebody accepted: the earlier ones stay.
CREATE TABLE IF NOT EXISTS terms_accepted (
    user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED,
    version     TEXT NOT NULL,
    accepted_at DATETIME NOT NULL,
    PRIMARY KEY (user_id, version)
);

-- What many are told by email, each once: new terms, another text about privacy, a company that
-- helps to run the service, a text of whoever runs it. subject and text are kept of what the
-- program can't write again; of a text about privacy and a company that helps, subject is the day
-- from which it holds. dropped is what a newer one took the place of.
CREATE TABLE IF NOT EXISTS announcements (
    id      TEXT PRIMARY KEY,
    kind    TEXT NOT NULL CHECK (kind IN ('terms', 'privacy', 'helper', 'text')),
    subject TEXT NOT NULL DEFAULT '',
    text    TEXT NOT NULL DEFAULT '',
    dropped INTEGER NOT NULL DEFAULT 0
);

-- Whom one of them is for, and what became of their email. told_at is when the email that went
-- was written, or, where none did, the first that the mail server refused.
CREATE TABLE IF NOT EXISTS announced_to (
    announcement  TEXT NOT NULL REFERENCES announcements(id) ON DELETE CASCADE,
    user_id       TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    claimed_until TEXT NOT NULL DEFAULT '',
    tries         INTEGER NOT NULL DEFAULT 0,
    settled       INTEGER NOT NULL DEFAULT 0,
    sent          INTEGER NOT NULL DEFAULT 0,
    told_at       DATETIME,
    PRIMARY KEY (announcement, user_id)
);

-- What the program was started with before, so that only what is new is told. A row without a
-- name says that its kind has been seen, also where there was nothing of it.
CREATE TABLE IF NOT EXISTS announced_before (
    kind TEXT NOT NULL,
    name TEXT NOT NULL,
    PRIMARY KEY (kind, name)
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
    leaving_at DATETIME, -- since when it is being deleted: nobody finds it from then on
    suspended_at DATETIME, -- since when it is suspended (suspended.go)
    suspended_why TEXT NOT NULL DEFAULT '' -- the reason that its owners were last told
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

-- What is counted of an account's use (counted.go): the number by which its steps are told,
-- '' for none yet, whether it said at its sign-up that it isn't to be counted, and whether
-- its sign-up is over.
CREATE TABLE IF NOT EXISTS counted_accounts (
    user_id   TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    number    TEXT NOT NULL DEFAULT '',
    refused   INTEGER NOT NULL DEFAULT 0,
    signed_up INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_counted_accounts_number ON counted_accounts(number) WHERE number <> '';

-- Which first steps of an organization are over: told, or not to be told, since it had such
-- a thing before. It is here, so that a copy that is put back takes no step again.
CREATE TABLE IF NOT EXISTS counted_organizations (
    organization_id TEXT PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    first_form      INTEGER NOT NULL DEFAULT 0,
    first_message   INTEGER NOT NULL DEFAULT 0
);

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
    -- The links sent since the no, and when the last was: what holds back the next.
    asked_since_no  INTEGER NOT NULL DEFAULT 0,
    asked_at        DATETIME,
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

-- What the nightly look at what was paid keeps of each organization (paid_checks.go), and when
-- the last night began that was whole. Times are nanoseconds, 0 for none.
CREATE TABLE IF NOT EXISTS paid_checks (
    organization_id TEXT PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    looked          INTEGER NOT NULL DEFAULT 0,
    due             INTEGER NOT NULL DEFAULT 0,
    differs         TEXT NOT NULL DEFAULT '',
    month           INTEGER NOT NULL DEFAULT 0,
    told            INTEGER NOT NULL DEFAULT 0,
    owed            TEXT NOT NULL DEFAULT '',
    months          TEXT NOT NULL DEFAULT '' -- as JSON, written with how the subscription stands
);

CREATE TABLE IF NOT EXISTS paid_night (
    id    INTEGER PRIMARY KEY CHECK (id = 1),
    whole INTEGER NOT NULL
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

-- The numbers of a day (daily.go): no name, no address and no text. mark tells apart the addresses that
-- refused an email, and is 0 for everything else.
CREATE TABLE IF NOT EXISTS daily (
    day             TEXT NOT NULL,
    what            TEXT NOT NULL,
    organization_id TEXT NOT NULL DEFAULT '',
    mark            INTEGER NOT NULL DEFAULT 0,
    n               INTEGER NOT NULL,
    PRIMARY KEY (day, what, organization_id, mark)
);
CREATE INDEX IF NOT EXISTS idx_daily_organization ON daily(organization_id);

-- A deletion that the agent of whoever runs the service asked for (asked.go). about is the id of the
-- organization or the account, and stays; the reason goes once it is answered or too old.
CREATE TABLE IF NOT EXISTS deletions_asked (
    id          TEXT PRIMARY KEY,
    what        TEXT NOT NULL CHECK (what IN ('organization', 'account')),
    about       TEXT NOT NULL,
    reason      TEXT NOT NULL DEFAULT '',
    person      TEXT NOT NULL,
    agent       TEXT NOT NULL DEFAULT '',
    asked_at    DATETIME NOT NULL,
    until       DATETIME NOT NULL,
    answered    TEXT NOT NULL DEFAULT '' CHECK (answered IN ('', 'delete', 'keep')),
    answered_at DATETIME
);
CREATE INDEX IF NOT EXISTS idx_deletions_asked_about ON deletions_asked(about);

-- Who is still to be told of such a deletion, by email. Nothing of what was deleted is left to say it, so the
-- row has the address, the name and the reason, and goes once the email went.
CREATE TABLE IF NOT EXISTS deletion_letters (
    id      INTEGER PRIMARY KEY, -- a key of its own: the rows of a copy keep it
    asked   TEXT NOT NULL,
    user_id TEXT NOT NULL,
    email   TEXT NOT NULL,
    name    TEXT NOT NULL DEFAULT '', -- of the organization, '' where it was their account
    reason  TEXT NOT NULL,
    at      DATETIME NOT NULL,
    UNIQUE (asked, user_id)
);

-- What whoever runs the service did, and what the server did at Stripe for it (suspended.go). It
-- is only added to, and stays when what it is about is gone.
CREATE TABLE IF NOT EXISTS service_log (
    at     DATETIME NOT NULL,
    person TEXT NOT NULL DEFAULT '',
    agent  TEXT NOT NULL DEFAULT '',
    did    TEXT NOT NULL,
    about  TEXT NOT NULL DEFAULT '',
    ended  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_service_log_about ON service_log(about);
CREATE INDEX IF NOT EXISTS idx_service_log_did ON service_log(did, about);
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
	noted("suspended_to_look_at", "UPDATE OF suspended_at ON organizations", "id = NEW.id"),
	`CREATE TRIGGER service_log_is_not_changed BEFORE UPDATE ON service_log
BEGIN SELECT RAISE(ABORT, '`+saysLogStays+`'); END`,
	`CREATE TRIGGER service_log_is_not_deleted BEFORE DELETE ON service_log
BEGIN SELECT RAISE(ABORT, '`+saysLogStays+`'); END`,
	noted("exceptions_to_look_at", "INSERT ON exceptions", "id = NEW.organization_id"),
	noted("exceptions_changed_to_look_at", "UPDATE ON exceptions", "id = NEW.organization_id"),
	noted("exceptions_ended_to_look_at", "DELETE ON exceptions", "id = OLD.organization_id"),
	noted("plans_to_look_at", "UPDATE OF forms, users, messages, held_days, agents, emails, twenty, freebie, own_name ON plans", "plan = NEW.id"),
	noted("extras_had_to_look_at", "INSERT ON subscription_extras", "id = NEW.organization_id"),
	noted("extras_had_changed_to_look_at", "UPDATE ON subscription_extras", "id = NEW.organization_id"),
	noted("extras_had_ended_to_look_at", "DELETE ON subscription_extras", "id = OLD.organization_id"),
	noted("extras_to_look_at", "UPDATE OF forms, users, messages, emails ON extras",
		"id IN (SELECT organization_id FROM subscription_extras WHERE extra = NEW.id)")),
	// An account that gets another email is no more the one that was named to run the service, and what
	// its agents were given doesn't come back with the email. With the account it goes anyway.
	`CREATE TRIGGER users_another_email_ends_agents AFTER UPDATE OF username ON users
WHEN OLD.username <> NEW.username COLLATE NOCASE
BEGIN
    DELETE FROM owner_tokens WHERE user_id = NEW.id;
    DELETE FROM owner_auth_codes WHERE user_id = NEW.id;
    DELETE FROM owner_grants WHERE user_id = NEW.id;
END`,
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
    -- asks for one. The row stays: a no is the address's own, and the link in an email from
    -- before still ends what a later yes starts.
    UPDATE notice_addresses SET said_yes = NULL, link_hash = NULL, until = NULL, sent_hash = NULL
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
