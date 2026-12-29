CREATE TABLE users (
    id                  TEXT PRIMARY KEY,
    username            TEXT NOT NULL UNIQUE,
    password            TEXT NOT NULL,
    is_default_password INTEGER NOT NULL DEFAULT 1,
    created_at          DATETIME NOT NULL DEFAULT (datetime('now'))
, waits INTEGER NOT NULL DEFAULT 0);
CREATE TABLE sessions (
    token_hash TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at DATETIME NOT NULL DEFAULT (datetime('now')),
    expires_at DATETIME NOT NULL
);
CREATE TABLE api_tokens (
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
, grant_id TEXT NOT NULL DEFAULT '', organization_id TEXT NOT NULL DEFAULT '');
CREATE TABLE oauth_clients (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL,
    redirect_uris TEXT NOT NULL,
    grant_types   TEXT NOT NULL DEFAULT '',
    created_at    DATETIME NOT NULL DEFAULT (datetime('now'))
, place TEXT NOT NULL DEFAULT '');
CREATE TABLE oauth_auth_codes (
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
, organization_id TEXT NOT NULL DEFAULT '');
CREATE TABLE oauth_grants (
    id           TEXT PRIMARY KEY,
    client_id    TEXT NOT NULL REFERENCES oauth_clients(id) ON DELETE CASCADE,
    user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    -- The address the approved code went to, which Connected apps shows.
    redirect_uri TEXT NOT NULL DEFAULT '',
    scopes       TEXT NOT NULL DEFAULT '',
    form_ids     TEXT NOT NULL DEFAULT '',
    created_at   DATETIME NOT NULL DEFAULT (datetime('now')),
    last_used_at DATETIME NOT NULL DEFAULT ''
, organization_id TEXT NOT NULL DEFAULT '');
CREATE TABLE oauth_refresh_tokens (
    token_hash TEXT PRIMARY KEY,
    grant_id   TEXT NOT NULL REFERENCES oauth_grants(id) ON DELETE CASCADE,
    expires_at DATETIME NOT NULL,
    used_at    DATETIME NOT NULL DEFAULT ''
);
CREATE TABLE oauth_looks (client_id TEXT NOT NULL, user_id TEXT NOT NULL, until DATETIME NOT NULL, PRIMARY KEY (client_id, user_id));
CREATE TABLE terms_accepted (
    user_id     TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED,
    version     TEXT NOT NULL,
    accepted_at DATETIME NOT NULL
);
CREATE TABLE email_links (
    link_hash TEXT PRIMARY KEY,
    user_id   TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    purpose   TEXT NOT NULL CHECK (purpose IN ('verify', 'reset', 'change')),
    email     TEXT NOT NULL,
    until     DATETIME NOT NULL,
    UNIQUE (user_id, purpose)
);
CREATE TABLE plans (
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
    on_sale       INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE organizations (
    id      TEXT PRIMARY KEY,
    name    TEXT NOT NULL,
    plan    TEXT NOT NULL REFERENCES plans(id),
    made_by TEXT NOT NULL,
    made_at DATETIME NOT NULL,
    as_made INTEGER NOT NULL DEFAULT 1,
    to_make INTEGER NOT NULL DEFAULT 0, -- its database was never opened yet
    leaving_at DATETIME -- since when it is being deleted: nobody finds it from then on
);
CREATE TABLE members (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role            TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'member')),
    since           DATETIME NOT NULL,
    used            INTEGER NOT NULL DEFAULT 0, -- the highest of a person's is the one used last
    PRIMARY KEY (organization_id, user_id)
);
CREATE TABLE invites (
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
CREATE TABLE leavers (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    email           TEXT NOT NULL COLLATE NOCASE,
    PRIMARY KEY (organization_id, email)
);
CREATE TABLE former_emails (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    email           TEXT NOT NULL COLLATE NOCASE,
    PRIMARY KEY (organization_id, user_id, email)
);
CREATE TABLE notice_addresses (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    email           TEXT NOT NULL CHECK (email <> '') COLLATE NOCASE,
    link_hash       TEXT,
    until           DATETIME,
    sent_hash       TEXT,
    said_yes        DATETIME,
    PRIMARY KEY (organization_id, email)
);
CREATE TABLE addresses (
    id              TEXT PRIMARY KEY CHECK (id <> ''),
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    kind            TEXT NOT NULL CHECK (kind IN ('form', 'waitlist')),
    added_at        DATETIME NOT NULL DEFAULT '1970-01-01 00:00:00',
    gone            INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE exceptions (
    organization_id TEXT PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    forms           INTEGER,
    users           INTEGER,
    messages        INTEGER,
    held_days       INTEGER,
    agents          INTEGER,
    why             TEXT NOT NULL,
    last_day        TEXT NOT NULL,
    emails          INTEGER
);
CREATE TABLE extras (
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
CREATE TABLE stripe_news (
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
CREATE TABLE stripe_mistakes (
    product TEXT NOT NULL, -- Stripe's id, '' for one of the whole list
    said    TEXT NOT NULL,
    told    INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (product, said)
);
CREATE TABLE subscription_extras (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    extra           TEXT NOT NULL REFERENCES extras(id) ON DELETE CASCADE,
    until           DATETIME,
    PRIMARY KEY (organization_id, extra)
);
CREATE TABLE second_subscriptions (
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
CREATE TABLE stripe_warnings (
    trouble TEXT PRIMARY KEY,
    told_at DATETIME NOT NULL
);
CREATE TABLE deleted_organizations (
    id         TEXT PRIMARY KEY,
    deleted_at DATETIME NOT NULL
);
CREATE TABLE subscriptions (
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
CREATE TABLE checkouts (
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
CREATE TABLE changes (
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
CREATE TABLE watched_purchases (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    wish            TEXT NOT NULL CHECK (wish <> ''),
    chosen          TEXT NOT NULL, -- the change as it was chosen
    chosen_at       INTEGER NOT NULL,
    due             INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (organization_id, wish)
);
CREATE TABLE stopped_extras (
    organization_id TEXT PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    subscription    TEXT NOT NULL,
    products        TEXT NOT NULL
);
CREATE TABLE emails_used (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    month           TEXT NOT NULL,
    emails          INTEGER NOT NULL,
    PRIMARY KEY (organization_id, month)
);
CREATE TABLE usage (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    month           TEXT NOT NULL,
    accepted        INTEGER NOT NULL,
    held            INTEGER NOT NULL,
    PRIMARY KEY (organization_id, month)
);
CREATE TABLE rounds (
    id      INTEGER PRIMARY KEY CHECK (id = 1),
    done_at DATETIME NOT NULL
);
CREATE TABLE to_look_at (
    organization_id TEXT PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    since           INTEGER NOT NULL, -- the lowest was noted first
    change          INTEGER NOT NULL
);
CREATE TABLE mail_due (
    organization_id TEXT PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    due             DATETIME NOT NULL,
    note            INTEGER NOT NULL
);
CREATE TABLE exports (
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
CREATE TABLE limit_emails (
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
CREATE TABLE missing_payments (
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
CREATE TABLE payment_emails (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    since           INTEGER NOT NULL,
    user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    claimed_until   TEXT NOT NULL DEFAULT '',
    tries           INTEGER NOT NULL DEFAULT 0,
    settled         INTEGER NOT NULL DEFAULT 0,
    sent            INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (organization_id, since, user_id)
);
CREATE INDEX idx_sessions_user_id ON sessions(user_id);
CREATE INDEX idx_sessions_expires_at ON sessions(expires_at);
CREATE INDEX idx_api_tokens_user_id ON api_tokens(user_id);
CREATE INDEX idx_oauth_grants_user_id ON oauth_grants(user_id);
CREATE INDEX idx_oauth_refresh_tokens_grant ON oauth_refresh_tokens(grant_id);
CREATE INDEX idx_api_tokens_grant_id ON api_tokens(grant_id);
CREATE INDEX idx_oauth_looks_user ON oauth_looks(user_id);
CREATE INDEX idx_oauth_clients_place ON oauth_clients(place);
CREATE INDEX idx_api_tokens_organization ON api_tokens(organization_id, user_id);
CREATE INDEX idx_oauth_auth_codes_organization ON oauth_auth_codes(organization_id, user_id);
CREATE INDEX idx_oauth_grants_organization ON oauth_grants(organization_id, user_id);
CREATE INDEX idx_organizations_made_by ON organizations(made_by);
CREATE INDEX idx_members_user ON members(user_id);
CREATE INDEX idx_invites_email ON invites(email);
CREATE INDEX idx_notice_addresses_link ON notice_addresses(link_hash);
CREATE INDEX idx_addresses_organization ON addresses(organization_id);
CREATE INDEX idx_addresses_live ON addresses(organization_id, kind) WHERE gone = 0;
CREATE INDEX idx_stripe_news_waiting ON stripe_news(about, noted_at) WHERE looked = 0;
CREATE INDEX idx_subscription_extras_extra ON subscription_extras(extra);
CREATE INDEX idx_exports_organization ON exports(organization_id);
CREATE UNIQUE INDEX idx_users_email ON users(username COLLATE NOCASE);
CREATE UNIQUE INDEX idx_plans_first ON plans(first) WHERE first = 1;
CREATE UNIQUE INDEX idx_plans_product ON plans(product) WHERE product <> '';
CREATE UNIQUE INDEX idx_extras_product ON extras(product) WHERE product <> '';
CREATE UNIQUE INDEX idx_exports_making ON exports(organization_id) WHERE state = 'making';
CREATE TRIGGER users_new_email BEFORE INSERT ON users
WHEN NEW.username NOT GLOB '?*@?*' OR NEW.username GLOB '*[' || char(1) || '-' || char(32) || char(127) || '-' || char(160) || char(5760) || char(8192) || '-' || char(8202) ||
    char(8232, 8233, 8239, 8287, 12288, 65279) || ']*' OR instr(CAST(NEW.username AS BLOB), x'00') > 0
BEGIN SELECT RAISE(ABORT, 'formward: not an email'); END;
CREATE TRIGGER users_changed_email BEFORE UPDATE OF username ON users
WHEN NEW.username NOT GLOB '?*@?*' OR NEW.username GLOB '*[' || char(1) || '-' || char(32) || char(127) || '-' || char(160) || char(5760) || char(8192) || '-' || char(8202) ||
    char(8232, 8233, 8239, 8287, 12288, 65279) || ']*' OR instr(CAST(NEW.username AS BLOB), x'00') > 0
BEGIN SELECT RAISE(ABORT, 'formward: not an email'); END;
CREATE TRIGGER invites_new_email BEFORE INSERT ON invites
WHEN NEW.email NOT GLOB '?*@?*' OR NEW.email GLOB '*[' || char(1) || '-' || char(32) || char(127) || '-' || char(160) || char(5760) || char(8192) || '-' || char(8202) ||
    char(8232, 8233, 8239, 8287, 12288, 65279) || ']*' OR instr(CAST(NEW.email AS BLOB), x'00') > 0
BEGIN SELECT RAISE(ABORT, 'formward: not an email'); END;
CREATE TRIGGER invites_changed_email BEFORE UPDATE OF email ON invites
WHEN NEW.email NOT GLOB '?*@?*' OR NEW.email GLOB '*[' || char(1) || '-' || char(32) || char(127) || '-' || char(160) || char(5760) || char(8192) || '-' || char(8202) ||
    char(8232, 8233, 8239, 8287, 12288, 65279) || ']*' OR instr(CAST(NEW.email AS BLOB), x'00') > 0
BEGIN SELECT RAISE(ABORT, 'formward: not an email'); END;
CREATE TRIGGER email_links_new_email BEFORE INSERT ON email_links
WHEN NEW.email NOT GLOB '?*@?*' OR NEW.email GLOB '*[' || char(1) || '-' || char(32) || char(127) || '-' || char(160) || char(5760) || char(8192) || '-' || char(8202) ||
    char(8232, 8233, 8239, 8287, 12288, 65279) || ']*' OR instr(CAST(NEW.email AS BLOB), x'00') > 0
BEGIN SELECT RAISE(ABORT, 'formward: not an email'); END;
CREATE TRIGGER email_links_changed_email BEFORE UPDATE OF email ON email_links
WHEN NEW.email NOT GLOB '?*@?*' OR NEW.email GLOB '*[' || char(1) || '-' || char(32) || char(127) || '-' || char(160) || char(5760) || char(8192) || '-' || char(8202) ||
    char(8232, 8233, 8239, 8287, 12288, 65279) || ']*' OR instr(CAST(NEW.email AS BLOB), x'00') > 0
BEGIN SELECT RAISE(ABORT, 'formward: not an email'); END;
CREATE TRIGGER organizations_to_look_at AFTER UPDATE OF plan ON organizations
BEGIN
    INSERT INTO to_look_at (organization_id, since, change)
        SELECT id, (SELECT COALESCE(MAX(since), 0) + 1 FROM to_look_at), random() FROM organizations WHERE leaving_at IS NULL AND (id = NEW.id)
        ON CONFLICT (organization_id) DO UPDATE SET change = excluded.change;
END;
CREATE TRIGGER exceptions_to_look_at AFTER INSERT ON exceptions
BEGIN
    INSERT INTO to_look_at (organization_id, since, change)
        SELECT id, (SELECT COALESCE(MAX(since), 0) + 1 FROM to_look_at), random() FROM organizations WHERE leaving_at IS NULL AND (id = NEW.organization_id)
        ON CONFLICT (organization_id) DO UPDATE SET change = excluded.change;
END;
CREATE TRIGGER exceptions_changed_to_look_at AFTER UPDATE ON exceptions
BEGIN
    INSERT INTO to_look_at (organization_id, since, change)
        SELECT id, (SELECT COALESCE(MAX(since), 0) + 1 FROM to_look_at), random() FROM organizations WHERE leaving_at IS NULL AND (id = NEW.organization_id)
        ON CONFLICT (organization_id) DO UPDATE SET change = excluded.change;
END;
CREATE TRIGGER exceptions_ended_to_look_at AFTER DELETE ON exceptions
BEGIN
    INSERT INTO to_look_at (organization_id, since, change)
        SELECT id, (SELECT COALESCE(MAX(since), 0) + 1 FROM to_look_at), random() FROM organizations WHERE leaving_at IS NULL AND (id = OLD.organization_id)
        ON CONFLICT (organization_id) DO UPDATE SET change = excluded.change;
END;
CREATE TRIGGER plans_to_look_at AFTER UPDATE OF forms, users, messages, held_days, agents, emails ON plans
BEGIN
    INSERT INTO to_look_at (organization_id, since, change)
        SELECT id, (SELECT COALESCE(MAX(since), 0) + 1 FROM to_look_at), random() FROM organizations WHERE leaving_at IS NULL AND (plan = NEW.id)
        ON CONFLICT (organization_id) DO UPDATE SET change = excluded.change;
END;
CREATE TRIGGER extras_had_to_look_at AFTER INSERT ON subscription_extras
BEGIN
    INSERT INTO to_look_at (organization_id, since, change)
        SELECT id, (SELECT COALESCE(MAX(since), 0) + 1 FROM to_look_at), random() FROM organizations WHERE leaving_at IS NULL AND (id = NEW.organization_id)
        ON CONFLICT (organization_id) DO UPDATE SET change = excluded.change;
END;
CREATE TRIGGER extras_had_changed_to_look_at AFTER UPDATE ON subscription_extras
BEGIN
    INSERT INTO to_look_at (organization_id, since, change)
        SELECT id, (SELECT COALESCE(MAX(since), 0) + 1 FROM to_look_at), random() FROM organizations WHERE leaving_at IS NULL AND (id = NEW.organization_id)
        ON CONFLICT (organization_id) DO UPDATE SET change = excluded.change;
END;
CREATE TRIGGER extras_had_ended_to_look_at AFTER DELETE ON subscription_extras
BEGIN
    INSERT INTO to_look_at (organization_id, since, change)
        SELECT id, (SELECT COALESCE(MAX(since), 0) + 1 FROM to_look_at), random() FROM organizations WHERE leaving_at IS NULL AND (id = OLD.organization_id)
        ON CONFLICT (organization_id) DO UPDATE SET change = excluded.change;
END;
CREATE TRIGGER extras_to_look_at AFTER UPDATE OF forms, users, messages, emails ON extras
BEGIN
    INSERT INTO to_look_at (organization_id, since, change)
        SELECT id, (SELECT COALESCE(MAX(since), 0) + 1 FROM to_look_at), random() FROM organizations WHERE leaving_at IS NULL AND (id IN (SELECT organization_id FROM subscription_extras WHERE extra = NEW.id))
        ON CONFLICT (organization_id) DO UPDATE SET change = excluded.change;
END;
CREATE TRIGGER users_accept_terms BEFORE INSERT ON users
WHEN NOT EXISTS (SELECT 1 FROM terms_accepted WHERE user_id = NEW.id)
BEGIN SELECT RAISE(ABORT, 'formward: no terms'); END;
CREATE TRIGGER organizations_one_made BEFORE INSERT ON organizations
WHEN (NEW.as_made = 1 OR NEW.plan = (SELECT id FROM plans WHERE first = 1))
    AND EXISTS (SELECT 1 FROM organizations WHERE made_by = NEW.made_by AND leaving_at IS NULL AND (as_made = 1 OR plan = (SELECT id FROM plans WHERE first = 1)))
BEGIN SELECT RAISE(ABORT, 'formward: one on the first plan'); END;
CREATE TRIGGER organizations_one_moved BEFORE UPDATE OF plan ON organizations
WHEN NEW.plan <> OLD.plan AND NEW.plan = (SELECT id FROM plans WHERE first = 1)
    AND EXISTS (SELECT 1 FROM organizations WHERE made_by = NEW.made_by AND id <> OLD.id AND leaving_at IS NULL AND (as_made = 1 OR plan = (SELECT id FROM plans WHERE first = 1)))
    AND NOT EXISTS (SELECT 1 FROM subscriptions WHERE organization_id = OLD.id AND falls = 1)
BEGIN SELECT RAISE(ABORT, 'formward: one on the first plan'); END;
CREATE TRIGGER organizations_another_plan AFTER UPDATE OF plan ON organizations
WHEN NEW.plan <> OLD.plan
BEGIN UPDATE organizations SET as_made = 0 WHERE id = NEW.id; END;
CREATE TRIGGER members_last_owner_stays BEFORE DELETE ON members
WHEN OLD.role = 'owner' AND EXISTS (SELECT 1 FROM organizations WHERE id = OLD.organization_id AND leaving_at IS NULL)
    AND NOT EXISTS (SELECT 1 FROM members WHERE organization_id = OLD.organization_id AND role = 'owner' AND user_id <> OLD.user_id)
BEGIN SELECT RAISE(ABORT, 'formward: last owner'); END;
CREATE TRIGGER members_last_owner_keeps_the_role BEFORE UPDATE ON members
WHEN OLD.role = 'owner' AND (NEW.role <> 'owner' OR NEW.organization_id <> OLD.organization_id)
    AND NOT EXISTS (SELECT 1 FROM members WHERE organization_id = OLD.organization_id AND role = 'owner' AND user_id <> OLD.user_id)
BEGIN SELECT RAISE(ABORT, 'formward: last owner'); END;
CREATE TRIGGER invites_by_whom_may BEFORE INSERT ON invites
BEGIN
    SELECT RAISE(ABORT, 'formward: may not invite') WHERE NOT EXISTS (SELECT 1 FROM members
        WHERE organization_id = NEW.organization_id AND user_id = NEW.invited_by
        AND (role = 'owner' OR role = 'admin' AND NEW.role <> 'owner'));
    SELECT RAISE(ABORT, 'formward: a member already') WHERE EXISTS (SELECT 1 FROM members m JOIN users u ON u.id = m.user_id
        WHERE m.organization_id = NEW.organization_id AND u.username = NEW.email COLLATE NOCASE);
END;
CREATE TRIGGER members_gone AFTER DELETE ON members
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
    -- A yes that one of their addresses said here ends with them.
    DELETE FROM notice_addresses WHERE organization_id = OLD.organization_id AND email IN
        (SELECT email FROM former_emails WHERE organization_id = OLD.organization_id AND user_id = OLD.user_id);
    INSERT OR IGNORE INTO leavers (organization_id, email)
        SELECT organization_id, email FROM former_emails
        WHERE organization_id = OLD.organization_id AND user_id = OLD.user_id
        AND EXISTS (SELECT 1 FROM organizations WHERE id = OLD.organization_id)
        AND email NOT IN (SELECT u.username FROM members m JOIN users u ON u.id = m.user_id
            WHERE m.organization_id = OLD.organization_id);
END;
CREATE TRIGGER members_back AFTER INSERT ON members
BEGIN
    DELETE FROM leavers WHERE organization_id = NEW.organization_id
        AND (email = (SELECT username FROM users WHERE id = NEW.user_id)
            OR email IN (SELECT email FROM former_emails WHERE organization_id = NEW.organization_id AND user_id = NEW.user_id))
        AND email NOT IN (SELECT u.username FROM former_emails f JOIN users u ON u.id = f.user_id
            WHERE f.organization_id = NEW.organization_id
            AND u.id NOT IN (SELECT user_id FROM members WHERE organization_id = NEW.organization_id));
END;
CREATE TRIGGER members_another_role AFTER UPDATE OF role ON members
BEGIN
    DELETE FROM invites WHERE organization_id = NEW.organization_id AND invited_by = NEW.user_id
        AND (NEW.role = 'member' OR NEW.role = 'admin' AND role = 'owner');
END;
CREATE TRIGGER api_tokens_of_a_member BEFORE INSERT ON api_tokens
WHEN NOT EXISTS (SELECT 1 FROM members WHERE organization_id = NEW.organization_id AND user_id = NEW.user_id)
BEGIN SELECT RAISE(ABORT, 'formward: no member'); END;
CREATE TRIGGER oauth_auth_codes_of_a_member BEFORE INSERT ON oauth_auth_codes
WHEN NOT EXISTS (SELECT 1 FROM members WHERE organization_id = NEW.organization_id AND user_id = NEW.user_id)
BEGIN SELECT RAISE(ABORT, 'formward: no member'); END;
CREATE TRIGGER oauth_grants_of_a_member BEFORE INSERT ON oauth_grants
WHEN NOT EXISTS (SELECT 1 FROM members WHERE organization_id = NEW.organization_id AND user_id = NEW.user_id)
BEGIN SELECT RAISE(ABORT, 'formward: no member'); END;
CREATE TRIGGER users_gone BEFORE DELETE ON users
BEGIN
    DELETE FROM members WHERE user_id = OLD.id;
END;
CREATE TRIGGER users_another_email AFTER UPDATE OF username ON users
WHEN OLD.username <> NEW.username COLLATE NOCASE
BEGIN
    DELETE FROM invites WHERE email = OLD.username
        AND organization_id IN (SELECT organization_id FROM members WHERE user_id = NEW.id);
    INSERT OR IGNORE INTO former_emails (organization_id, user_id, email)
        SELECT organization_id, NEW.id, OLD.username FROM members WHERE user_id = NEW.id;
    DELETE FROM leavers WHERE email = NEW.username
        AND organization_id IN (SELECT organization_id FROM members WHERE user_id = NEW.id);
END;
CREATE TRIGGER invites_owners_stay BEFORE UPDATE ON invites
WHEN OLD.until > NEW.sent_at
    AND EXISTS (SELECT 1 FROM members WHERE organization_id = OLD.organization_id AND user_id = OLD.invited_by AND role = 'owner')
    AND NOT EXISTS (SELECT 1 FROM members WHERE organization_id = NEW.organization_id AND user_id = NEW.invited_by AND role = 'owner')
BEGIN SELECT RAISE(ABORT, 'formward: the invite of an owner'); END;
