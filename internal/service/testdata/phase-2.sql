-- A main database as phase 2 made it, written down by its own program before emails became a
-- number: four plans, one for each way the two switches for emails can stand, and
-- organizations with and without an exception that names them. Every number is made up.
PRAGMA application_id = 1182229587;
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
    notices       INTEGER NOT NULL,
    waitlist_mail INTEGER NOT NULL,
    agents        INTEGER NOT NULL,
    first         INTEGER NOT NULL DEFAULT 0 CHECK (first IN (0, 1))
);
CREATE TABLE organizations (
    id      TEXT PRIMARY KEY,
    name    TEXT NOT NULL,
    plan    TEXT NOT NULL REFERENCES plans(id),
    made_by TEXT NOT NULL,
    made_at DATETIME NOT NULL,
    as_made INTEGER NOT NULL DEFAULT 1,
    to_make INTEGER NOT NULL DEFAULT 0 -- its database was never opened yet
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
    notices         INTEGER,
    waitlist_mail   INTEGER,
    agents          INTEGER,
    why             TEXT NOT NULL,
    last_day        TEXT NOT NULL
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
CREATE TABLE limit_emails (
    organization_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    month           TEXT NOT NULL,
    kind            TEXT NOT NULL CHECK (kind IN ('near', 'over')),
    bound           INTEGER NOT NULL, -- the limit in force
    user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    claimed_until   TEXT NOT NULL DEFAULT '',
    tries           INTEGER NOT NULL DEFAULT 0,
    settled         INTEGER NOT NULL DEFAULT 0, -- nothing more is to be sent
    sent            INTEGER NOT NULL DEFAULT 0, -- it was, or may have arrived
    PRIMARY KEY (organization_id, month, kind, bound, user_id)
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
CREATE UNIQUE INDEX idx_users_email ON users(username COLLATE NOCASE);
CREATE UNIQUE INDEX idx_plans_first ON plans(first) WHERE first = 1;
INSERT INTO users VALUES ('72bf0d82-793c-4dfe-8be9-9a79cb03f2ad', 'on-both@x.example', 'x', 0, '2027-03-14 12:00:00', 0);
INSERT INTO users VALUES ('bb925363-637d-4fc3-a02a-7e0ad4235dda', 'on-messages@x.example', 'x', 0, '2027-03-14 12:00:00', 0);
INSERT INTO users VALUES ('659eb07a-8656-436e-8add-533770c371da', 'on-waitlists@x.example', 'x', 0, '2027-03-14 12:00:00', 0);
INSERT INTO users VALUES ('b498df61-32e1-4e22-aa60-8783999bd51b', 'on-none@x.example', 'x', 0, '2027-03-14 12:00:00', 0);
INSERT INTO users VALUES ('959d23ed-c0d6-4c7a-ad65-3fd55a4fd04a', 'both-agreed-neither@x.example', 'x', 0, '2027-03-14 12:00:00', 0);
INSERT INTO users VALUES ('9acfdf55-4320-48e4-b231-2215214d79d1', 'none-agreed-messages@x.example', 'x', 0, '2027-03-14 12:00:00', 0);
INSERT INTO users VALUES ('6e484546-470b-4d8a-9598-0615ba83a83b', 'both-agreed-forms@x.example', 'x', 0, '2027-03-14 12:00:00', 0);
INSERT INTO users VALUES ('ef76a48e-7880-4948-a472-40862b24ccdc', 'messages-agreed-none-of-them@x.example', 'x', 0, '2027-03-14 12:00:00', 0);
INSERT INTO users VALUES ('9b3d59a2-66f4-4d5f-9fe5-68809063fc70', 'both-agreed-no-messages@x.example', 'x', 0, '2027-03-14 12:00:00', 0);
INSERT INTO terms_accepted VALUES ('72bf0d82-793c-4dfe-8be9-9a79cb03f2ad', '2027-01', '2027-03-14 12:00:00');
INSERT INTO terms_accepted VALUES ('bb925363-637d-4fc3-a02a-7e0ad4235dda', '2027-01', '2027-03-14 12:00:00');
INSERT INTO terms_accepted VALUES ('659eb07a-8656-436e-8add-533770c371da', '2027-01', '2027-03-14 12:00:00');
INSERT INTO terms_accepted VALUES ('b498df61-32e1-4e22-aa60-8783999bd51b', '2027-01', '2027-03-14 12:00:00');
INSERT INTO terms_accepted VALUES ('959d23ed-c0d6-4c7a-ad65-3fd55a4fd04a', '2027-01', '2027-03-14 12:00:00');
INSERT INTO terms_accepted VALUES ('9acfdf55-4320-48e4-b231-2215214d79d1', '2027-01', '2027-03-14 12:00:00');
INSERT INTO terms_accepted VALUES ('6e484546-470b-4d8a-9598-0615ba83a83b', '2027-01', '2027-03-14 12:00:00');
INSERT INTO terms_accepted VALUES ('ef76a48e-7880-4948-a472-40862b24ccdc', '2027-01', '2027-03-14 12:00:00');
INSERT INTO terms_accepted VALUES ('9b3d59a2-66f4-4d5f-9fe5-68809063fc70', '2027-01', '2027-03-14 12:00:00');
INSERT INTO plans VALUES ('both', 'Emails for both', 9, 9, 9, 14, 1, 1, 1, 1);
INSERT INTO plans VALUES ('messages', 'Emails for messages', 9, 9, 9, 14, 1, 0, 1, 0);
INSERT INTO plans VALUES ('waitlists', 'Emails for waitlists', 9, 9, 9, 14, 0, 1, 1, 0);
INSERT INTO plans VALUES ('none', 'Emails for none', 9, 9, 9, 14, 0, 0, 1, 0);
INSERT INTO organizations VALUES ('60262d31-da8b-4c97-a4c3-302ecc8e181b', 'on both', 'both', '72bf0d82-793c-4dfe-8be9-9a79cb03f2ad', '2027-03-14 12:00:00', 1, 1);
INSERT INTO organizations VALUES ('fe4d5f73-9acc-4d57-bf48-5f89e9d300b9', 'on messages', 'messages', 'bb925363-637d-4fc3-a02a-7e0ad4235dda', '2027-03-14 12:00:00', 0, 1);
INSERT INTO organizations VALUES ('e401e271-781a-4153-8810-825e7224a11b', 'on waitlists', 'waitlists', '659eb07a-8656-436e-8add-533770c371da', '2027-03-14 12:00:00', 0, 1);
INSERT INTO organizations VALUES ('2016007b-84d7-4bc1-9747-1fb123d0cb38', 'on none', 'none', 'b498df61-32e1-4e22-aa60-8783999bd51b', '2027-03-14 12:00:00', 0, 1);
INSERT INTO organizations VALUES ('92dd0f4d-e080-4a7a-96b5-f781c3862540', 'both, agreed neither', 'both', '959d23ed-c0d6-4c7a-ad65-3fd55a4fd04a', '2027-03-14 12:00:00', 1, 1);
INSERT INTO organizations VALUES ('b2618313-7272-4845-a749-781b1a598340', 'none, agreed messages', 'none', '9acfdf55-4320-48e4-b231-2215214d79d1', '2027-03-14 12:00:00', 0, 1);
INSERT INTO organizations VALUES ('1a8e8ded-23b6-47df-8ff0-970ed48e4e44', 'both, agreed forms', 'both', '6e484546-470b-4d8a-9598-0615ba83a83b', '2027-03-14 12:00:00', 1, 1);
INSERT INTO organizations VALUES ('e5ccb07b-960e-4221-90a0-39f11ffc4bc7', 'messages, agreed none of them', 'messages', 'ef76a48e-7880-4948-a472-40862b24ccdc', '2027-03-14 12:00:00', 0, 1);
INSERT INTO organizations VALUES ('31aad73b-c649-4b4a-9ff8-87b0a0c715db', 'both, agreed no messages', 'both', '9b3d59a2-66f4-4d5f-9fe5-68809063fc70', '2027-03-14 12:00:00', 1, 1);
INSERT INTO members VALUES ('60262d31-da8b-4c97-a4c3-302ecc8e181b', '72bf0d82-793c-4dfe-8be9-9a79cb03f2ad', 'owner', '2027-03-14 12:00:00', 0);
INSERT INTO members VALUES ('fe4d5f73-9acc-4d57-bf48-5f89e9d300b9', 'bb925363-637d-4fc3-a02a-7e0ad4235dda', 'owner', '2027-03-14 12:00:00', 0);
INSERT INTO members VALUES ('e401e271-781a-4153-8810-825e7224a11b', '659eb07a-8656-436e-8add-533770c371da', 'owner', '2027-03-14 12:00:00', 0);
INSERT INTO members VALUES ('2016007b-84d7-4bc1-9747-1fb123d0cb38', 'b498df61-32e1-4e22-aa60-8783999bd51b', 'owner', '2027-03-14 12:00:00', 0);
INSERT INTO members VALUES ('92dd0f4d-e080-4a7a-96b5-f781c3862540', '959d23ed-c0d6-4c7a-ad65-3fd55a4fd04a', 'owner', '2027-03-14 12:00:00', 0);
INSERT INTO members VALUES ('b2618313-7272-4845-a749-781b1a598340', '9acfdf55-4320-48e4-b231-2215214d79d1', 'owner', '2027-03-14 12:00:00', 0);
INSERT INTO members VALUES ('1a8e8ded-23b6-47df-8ff0-970ed48e4e44', '6e484546-470b-4d8a-9598-0615ba83a83b', 'owner', '2027-03-14 12:00:00', 0);
INSERT INTO members VALUES ('e5ccb07b-960e-4221-90a0-39f11ffc4bc7', 'ef76a48e-7880-4948-a472-40862b24ccdc', 'owner', '2027-03-14 12:00:00', 0);
INSERT INTO members VALUES ('31aad73b-c649-4b4a-9ff8-87b0a0c715db', '9b3d59a2-66f4-4d5f-9fe5-68809063fc70', 'owner', '2027-03-14 12:00:00', 0);
INSERT INTO exceptions VALUES ('92dd0f4d-e080-4a7a-96b5-f781c3862540', NULL, NULL, NULL, NULL, 0, 0, NULL, 'made up', '2099-12-31');
INSERT INTO exceptions VALUES ('b2618313-7272-4845-a749-781b1a598340', NULL, NULL, NULL, NULL, 1, NULL, NULL, 'made up', '2099-12-31');
INSERT INTO exceptions VALUES ('1a8e8ded-23b6-47df-8ff0-970ed48e4e44', 12, NULL, NULL, NULL, NULL, NULL, NULL, 'made up', '2099-12-31');
INSERT INTO exceptions VALUES ('e5ccb07b-960e-4221-90a0-39f11ffc4bc7', NULL, NULL, NULL, NULL, 0, NULL, NULL, 'made up', '2099-12-31');
INSERT INTO exceptions VALUES ('31aad73b-c649-4b4a-9ff8-87b0a0c715db', NULL, NULL, NULL, NULL, 0, NULL, NULL, 'made up', '2099-12-31');
INSERT INTO to_look_at VALUES ('fe4d5f73-9acc-4d57-bf48-5f89e9d300b9', 1, 2939052939737884132);
INSERT INTO to_look_at VALUES ('e401e271-781a-4153-8810-825e7224a11b', 2, -2633764307533239476);
INSERT INTO to_look_at VALUES ('2016007b-84d7-4bc1-9747-1fb123d0cb38', 3, 9126572813982529946);
INSERT INTO to_look_at VALUES ('92dd0f4d-e080-4a7a-96b5-f781c3862540', 4, 7514759921828258914);
INSERT INTO to_look_at VALUES ('b2618313-7272-4845-a749-781b1a598340', 5, -2202092046596402590);
INSERT INTO to_look_at VALUES ('1a8e8ded-23b6-47df-8ff0-970ed48e4e44', 6, -84041907561839556);
INSERT INTO to_look_at VALUES ('e5ccb07b-960e-4221-90a0-39f11ffc4bc7', 7, -6827359445899076935);
INSERT INTO to_look_at VALUES ('31aad73b-c649-4b4a-9ff8-87b0a0c715db', 8, -6108405168989845440);
INSERT INTO limit_emails VALUES ('60262d31-da8b-4c97-a4c3-302ecc8e181b', '2027-03', 'near', 9, '72bf0d82-793c-4dfe-8be9-9a79cb03f2ad', '', 0, 1, 1);
INSERT INTO limit_emails VALUES ('60262d31-da8b-4c97-a4c3-302ecc8e181b', '2027-03', 'over', 9, '72bf0d82-793c-4dfe-8be9-9a79cb03f2ad', '', 0, 1, 1);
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
        SELECT id, (SELECT COALESCE(MAX(since), 0) + 1 FROM to_look_at), random() FROM organizations WHERE id = NEW.id
        ON CONFLICT (organization_id) DO UPDATE SET change = excluded.change;
END;
CREATE TRIGGER exceptions_to_look_at AFTER INSERT ON exceptions
BEGIN
    INSERT INTO to_look_at (organization_id, since, change)
        SELECT id, (SELECT COALESCE(MAX(since), 0) + 1 FROM to_look_at), random() FROM organizations WHERE id = NEW.organization_id
        ON CONFLICT (organization_id) DO UPDATE SET change = excluded.change;
END;
CREATE TRIGGER exceptions_changed_to_look_at AFTER UPDATE ON exceptions
BEGIN
    INSERT INTO to_look_at (organization_id, since, change)
        SELECT id, (SELECT COALESCE(MAX(since), 0) + 1 FROM to_look_at), random() FROM organizations WHERE id = NEW.organization_id
        ON CONFLICT (organization_id) DO UPDATE SET change = excluded.change;
END;
CREATE TRIGGER exceptions_ended_to_look_at AFTER DELETE ON exceptions
BEGIN
    INSERT INTO to_look_at (organization_id, since, change)
        SELECT id, (SELECT COALESCE(MAX(since), 0) + 1 FROM to_look_at), random() FROM organizations WHERE id = OLD.organization_id
        ON CONFLICT (organization_id) DO UPDATE SET change = excluded.change;
END;
CREATE TRIGGER plans_to_look_at AFTER UPDATE OF forms, users, messages, held_days, notices, waitlist_mail, agents ON plans
BEGIN
    INSERT INTO to_look_at (organization_id, since, change)
        SELECT id, (SELECT COALESCE(MAX(since), 0) + 1 FROM to_look_at), random() FROM organizations WHERE plan = NEW.id
        ON CONFLICT (organization_id) DO UPDATE SET change = excluded.change;
END;
CREATE TRIGGER users_accept_terms BEFORE INSERT ON users
WHEN NOT EXISTS (SELECT 1 FROM terms_accepted WHERE user_id = NEW.id)
BEGIN SELECT RAISE(ABORT, 'formward: no terms'); END;
CREATE TRIGGER organizations_one_made BEFORE INSERT ON organizations
WHEN (NEW.as_made = 1 OR NEW.plan = (SELECT id FROM plans WHERE first = 1))
    AND EXISTS (SELECT 1 FROM organizations WHERE made_by = NEW.made_by AND (as_made = 1 OR plan = (SELECT id FROM plans WHERE first = 1)))
BEGIN SELECT RAISE(ABORT, 'formward: one on the first plan'); END;
CREATE TRIGGER organizations_one_moved BEFORE UPDATE OF plan ON organizations
WHEN NEW.plan <> OLD.plan AND NEW.plan = (SELECT id FROM plans WHERE first = 1)
    AND EXISTS (SELECT 1 FROM organizations WHERE made_by = NEW.made_by AND id <> OLD.id AND (as_made = 1 OR plan = (SELECT id FROM plans WHERE first = 1)))
BEGIN SELECT RAISE(ABORT, 'formward: one on the first plan'); END;
CREATE TRIGGER organizations_another_plan AFTER UPDATE OF plan ON organizations
WHEN NEW.plan <> OLD.plan
BEGIN UPDATE organizations SET as_made = 0 WHERE id = NEW.id; END;
CREATE TRIGGER members_last_owner_stays BEFORE DELETE ON members
WHEN OLD.role = 'owner' AND EXISTS (SELECT 1 FROM organizations WHERE id = OLD.organization_id)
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
