CREATE TABLE users (
    id                  TEXT PRIMARY KEY,
    username            TEXT NOT NULL UNIQUE,
    password            TEXT NOT NULL,
    is_default_password INTEGER NOT NULL DEFAULT 1,
    created_at          DATETIME NOT NULL DEFAULT (datetime('now'))
);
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
, grant_id TEXT NOT NULL DEFAULT '');
CREATE TABLE oauth_clients (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL,
    redirect_uris TEXT NOT NULL,
    grant_types   TEXT NOT NULL DEFAULT '',
    created_at    DATETIME NOT NULL DEFAULT (datetime('now'))
);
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
);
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
);
CREATE TABLE oauth_refresh_tokens (
    token_hash TEXT PRIMARY KEY,
    grant_id   TEXT NOT NULL REFERENCES oauth_grants(id) ON DELETE CASCADE,
    expires_at DATETIME NOT NULL,
    used_at    DATETIME NOT NULL DEFAULT ''
);
CREATE TABLE forms (
    id             TEXT PRIMARY KEY,
    name           TEXT NOT NULL,
    email_to       TEXT NOT NULL DEFAULT '',
    redirect       TEXT NOT NULL DEFAULT '',
    webhook_url    TEXT NOT NULL DEFAULT '',
    webhook_format TEXT NOT NULL DEFAULT '',
    created_at     DATETIME NOT NULL DEFAULT (datetime('now')),
    -- Per-form spam sensitivity. 0 means inherit the instance default, not a
    -- literal threshold of zero, which would hold every submission.
    spam_threshold INTEGER NOT NULL DEFAULT 0,
    -- 1 once the three settings above were made steps. Only that reads them; whoever saves
    -- steps still writes them, for the version before (docs/upgrading.md).
    steps_made     INTEGER NOT NULL DEFAULT 0,
    -- What waited and was let in, and who was told of it (came_in.go). Empty on an install.
    came_in        TEXT NOT NULL DEFAULT '',
    chosen_fields  INTEGER NOT NULL DEFAULT 0,
    trap           TEXT NOT NULL DEFAULT '_honeypot',
    -- The words and colours of the ready-made form. Empty is the usual ones.
    ready_title    TEXT NOT NULL DEFAULT '',
    ready_button   TEXT NOT NULL DEFAULT '',
    ready_thanks   TEXT NOT NULL DEFAULT '',
    ready_colours  TEXT NOT NULL DEFAULT ''
);
CREATE TABLE form_fields (
    form_id  TEXT NOT NULL REFERENCES forms(id) ON DELETE CASCADE,
    place    INTEGER NOT NULL,
    name     TEXT NOT NULL,
    kind     TEXT NOT NULL CHECK(kind IN ('text','email','number','long')),
    required INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY(form_id, place)
);
CREATE TABLE steps (
    id      TEXT PRIMARY KEY,
    form_id TEXT NOT NULL REFERENCES forms(id) ON DELETE CASCADE,
    place   INTEGER NOT NULL,
    kind    TEXT NOT NULL,
    is_on   INTEGER NOT NULL DEFAULT 1,
    target  TEXT NOT NULL DEFAULT '',
    fields  TEXT NOT NULL DEFAULT '{}'
);
CREATE TABLE connections (
    kind      TEXT PRIMARY KEY,
    address   TEXT NOT NULL,
    api_key   TEXT NOT NULL,
    key_until DATETIME NOT NULL DEFAULT '',
    since     DATETIME NOT NULL DEFAULT '',
    lost_at   DATETIME NOT NULL DEFAULT '',
    lost_why  TEXT NOT NULL DEFAULT ''
);
CREATE TABLE submissions (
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
    notified       INTEGER NOT NULL DEFAULT 1,
    -- What an organization's plan needs. On an install they stay empty.
    -- waits_until is until when a message over the limit of its month is kept.
    -- is_held is 2 then, so that no question for accepted or for held messages
    -- finds it. held_until is the end of a held one that has days of its own.
    -- unread_text is 1 for a held one above the allowance for spam: its text is
    -- told to nobody.
    waits_until    DATETIME NOT NULL DEFAULT '',
    held_until     DATETIME NOT NULL DEFAULT '',
    unread_text    INTEGER NOT NULL DEFAULT 0,
    -- What is still to be told of one that was given back or let in. notified says
    -- it of the email. chat_notice is 1 while the chat is to be told and 2 once it
    -- was, so that it is told once. send_tries counts the attempts that failed, and
    -- sending_until keeps a second sender away while one is at it.
    chat_notice    INTEGER NOT NULL DEFAULT 0,
    send_tries     INTEGER NOT NULL DEFAULT 0,
    sending_until  DATETIME NOT NULL DEFAULT '',
    -- The same two for the chat.
    chat_tries     INTEGER NOT NULL DEFAULT 0,
    chat_until     DATETIME NOT NULL DEFAULT '',
    -- The digest of the key of a filled-in ready-made form, "" for any other message.
    sent_key       TEXT NOT NULL DEFAULT ''
);
CREATE TABLE runs (
    id            TEXT PRIMARY KEY,
    submission_id TEXT NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
    step_id       TEXT NOT NULL,
    kind          TEXT NOT NULL,
    place         INTEGER NOT NULL,
    state         TEXT NOT NULL DEFAULT 'waits' CHECK(state IN ('waits','done','failed','left_out')),
    why           TEXT NOT NULL DEFAULT '',
    tries         INTEGER NOT NULL DEFAULT 0,
    not_before    DATETIME NOT NULL DEFAULT '',
    claimed_until DATETIME NOT NULL DEFAULT '',
    said          TEXT NOT NULL DEFAULT '',
    ended_at      DATETIME NOT NULL DEFAULT '',
    UNIQUE(submission_id, step_id)
);
CREATE TABLE settings (
    name  TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
CREATE TABLE freebies (
    form_id TEXT PRIMARY KEY REFERENCES forms(id) ON DELETE CASCADE,
    id      TEXT NOT NULL UNIQUE,
    link    TEXT NOT NULL DEFAULT '',
    name    TEXT NOT NULL DEFAULT '',
    size    INTEGER NOT NULL DEFAULT 0,
    file    TEXT NOT NULL DEFAULT '',
    subject TEXT NOT NULL DEFAULT '',
    body    TEXT NOT NULL DEFAULT '',
    since   DATETIME NOT NULL DEFAULT ''
);
CREATE TABLE freebie_files (
    freebie_id TEXT NOT NULL REFERENCES freebies(id) ON DELETE CASCADE,
    file       TEXT NOT NULL,
    piece      INTEGER NOT NULL,
    bytes      BLOB NOT NULL,
    PRIMARY KEY (freebie_id, file, piece)
);
CREATE TABLE gifts (
    submission_id TEXT PRIMARY KEY REFERENCES submissions(id) ON DELETE CASCADE,
    form_id       TEXT NOT NULL REFERENCES forms(id) ON DELETE CASCADE,
    freebie_id    TEXT NOT NULL,
    name          TEXT NOT NULL DEFAULT '',
    email         TEXT NOT NULL DEFAULT '',
    key           TEXT NOT NULL UNIQUE,
    on_page       INTEGER NOT NULL DEFAULT 0,
    until         DATETIME NOT NULL,
    person        TEXT NOT NULL DEFAULT '' -- everything that reaches email's box, in one spelling
);
CREATE TABLE gift_keys (
    key           TEXT PRIMARY KEY,
    submission_id TEXT NOT NULL REFERENCES gifts(submission_id) ON DELETE CASCADE,
    until         DATETIME NOT NULL
);
CREATE TABLE runs_taken_off (
    run_id      TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    waitlist_id TEXT NOT NULL,
    PRIMARY KEY (run_id, waitlist_id)
);
CREATE TABLE spam_signals (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    submission_id TEXT NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
    rule          TEXT NOT NULL,
    field         TEXT NOT NULL DEFAULT '',
    match_text    TEXT NOT NULL DEFAULT '',
    weight        INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE filter_rules (
    id         TEXT PRIMARY KEY,
    kind       TEXT NOT NULL CHECK(kind IN ('block','allow')),
    type       TEXT NOT NULL CHECK(type IN ('email','domain','ip','cidr','keyword')),
    value      TEXT NOT NULL,
    note       TEXT NOT NULL DEFAULT '',
    hits       INTEGER NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT (datetime('now')),
    UNIQUE(kind, type, value)
);
CREATE TABLE waitlists (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL,
    redirect        TEXT NOT NULL DEFAULT '',
    confirm_subject TEXT NOT NULL DEFAULT '',
    confirm_body    TEXT NOT NULL DEFAULT '',
    created_at      DATETIME NOT NULL DEFAULT (datetime('now')),
    -- As forms.came_in.
    came_in TEXT NOT NULL DEFAULT ''
);
CREATE TABLE waitlist_entries (
    id          TEXT PRIMARY KEY,
    waitlist_id TEXT NOT NULL REFERENCES waitlists(id) ON DELETE CASCADE,
    email       TEXT NOT NULL,
    data        TEXT NOT NULL DEFAULT '{}',
    ip          TEXT NOT NULL DEFAULT '',
    created_at  DATETIME NOT NULL DEFAULT (datetime('now')),
    -- Until when a sign-up over the limit of its month is kept, empty for one
    -- that is on the list.
    waits_until DATETIME NOT NULL DEFAULT '',
    -- 1 while a sign-up that was let in is owed its confirmation; send_tries and
    -- sending_until as for a message.
    confirm_owed  INTEGER NOT NULL DEFAULT 0,
    send_tries    INTEGER NOT NULL DEFAULT 0,
    sending_until DATETIME NOT NULL DEFAULT '',
    -- When they left by their link, empty for who gets the emails, and the key of that
    -- link, empty until the first email to them (leaving.go).
    left_at   DATETIME NOT NULL DEFAULT '',
    leave_key TEXT NOT NULL DEFAULT '',
    UNIQUE(waitlist_id, email)
);
CREATE TABLE waitlist_left (
    waitlist_id TEXT NOT NULL REFERENCES waitlists(id) ON DELETE CASCADE,
    person      TEXT NOT NULL,
    left_at     DATETIME NOT NULL DEFAULT '',
    PRIMARY KEY (waitlist_id, person)
);
CREATE TABLE broadcasts (
    id          TEXT PRIMARY KEY,
    waitlist_id TEXT NOT NULL REFERENCES waitlists(id) ON DELETE CASCADE,
    subject     TEXT NOT NULL DEFAULT '',
    body        TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'sending' CHECK(status IN ('sending','done')),
    created_at  DATETIME NOT NULL DEFAULT (datetime('now'))
);
CREATE TABLE deliveries (
    id           TEXT PRIMARY KEY,
    broadcast_id TEXT NOT NULL REFERENCES broadcasts(id) ON DELETE CASCADE,
    email        TEXT NOT NULL,
    status       TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','sent','failed')),
    error        TEXT NOT NULL DEFAULT '',
    attempts     INTEGER NOT NULL DEFAULT 0,
    updated_at   DATETIME NOT NULL DEFAULT (datetime('now'))
);
CREATE TABLE tally (
    month    TEXT PRIMARY KEY,
    accepted INTEGER NOT NULL DEFAULT 0,
    held     INTEGER NOT NULL DEFAULT 0
);
CREATE VIRTUAL TABLE submissions_fts USING fts5(
    data,
    content='submissions',
    content_rowid='rowid'
);
CREATE INDEX idx_sessions_user_id ON sessions(user_id);
CREATE INDEX idx_sessions_expires_at ON sessions(expires_at);
CREATE INDEX idx_api_tokens_user_id ON api_tokens(user_id);
CREATE INDEX idx_oauth_grants_user_id ON oauth_grants(user_id);
CREATE INDEX idx_oauth_refresh_tokens_grant ON oauth_refresh_tokens(grant_id);
CREATE INDEX idx_api_tokens_grant_id ON api_tokens(grant_id);
CREATE INDEX idx_steps_form_id ON steps(form_id, place);
CREATE INDEX idx_runs_waiting ON runs(not_before) WHERE state = 'waits';
CREATE INDEX idx_runs_step ON runs(step_id, state, ended_at);
CREATE INDEX idx_gifts_person ON gifts(form_id, person);
CREATE INDEX idx_gift_keys_gift ON gift_keys(submission_id);
CREATE INDEX idx_submissions_form_id ON submissions(form_id);
CREATE INDEX idx_submissions_read ON submissions(read);
CREATE INDEX idx_submissions_created_at ON submissions(created_at);
CREATE INDEX idx_spam_signals_submission_id ON spam_signals(submission_id);
CREATE INDEX idx_filter_rules_kind ON filter_rules(kind);
CREATE INDEX idx_waitlist_entries_waitlist_id ON waitlist_entries(waitlist_id);
CREATE INDEX idx_waitlist_entries_email ON waitlist_entries(waitlist_id, email COLLATE NOCASE);
CREATE INDEX idx_broadcasts_waitlist_id ON broadcasts(waitlist_id);
CREATE INDEX idx_deliveries_status ON deliveries(status);
CREATE INDEX idx_deliveries_broadcast_id ON deliveries(broadcast_id);
CREATE INDEX idx_deliveries_next ON deliveries(status, attempts);
CREATE INDEX idx_submissions_form_held ON submissions(form_id, is_held);
CREATE INDEX idx_submissions_held ON submissions(is_held);
CREATE INDEX idx_submissions_waiting ON submissions(substr(waits_until, 1, 7), created_at) WHERE is_held = 2;
CREATE INDEX idx_waitlist_entries_waiting ON waitlist_entries(substr(waits_until, 1, 7), created_at) WHERE waits_until <> '';
CREATE INDEX idx_waitlist_entries_owed ON waitlist_entries(confirm_owed) WHERE confirm_owed = 1;
CREATE INDEX idx_waitlist_entries_leave_key ON waitlist_entries(waitlist_id, leave_key) WHERE leave_key <> '';
CREATE TRIGGER submissions_fts_ai AFTER INSERT ON submissions BEGIN
    INSERT INTO submissions_fts(rowid, data) VALUES (new.rowid, new.data);
END;
CREATE TRIGGER submissions_fts_ad AFTER DELETE ON submissions BEGIN
    INSERT INTO submissions_fts(submissions_fts, rowid, data) VALUES ('delete', old.rowid, old.data);
END;
CREATE TRIGGER submissions_fts_au AFTER UPDATE ON submissions BEGIN
    INSERT INTO submissions_fts(submissions_fts, rowid, data) VALUES ('delete', old.rowid, old.data);
    INSERT INTO submissions_fts(rowid, data) VALUES (new.rowid, new.data);
END;
