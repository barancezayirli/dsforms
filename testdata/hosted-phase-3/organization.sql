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
    -- What waited and was let in, and who was told of it (came_in.go). Empty on an install.
    came_in        TEXT NOT NULL DEFAULT ''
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
    chat_until     DATETIME NOT NULL DEFAULT ''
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
    UNIQUE(waitlist_id, email)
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
CREATE INDEX idx_submissions_form_held ON submissions(form_id, is_held);
CREATE INDEX idx_submissions_held ON submissions(is_held);
CREATE INDEX idx_submissions_waiting ON submissions(substr(waits_until, 1, 7), created_at) WHERE is_held = 2;
CREATE INDEX idx_waitlist_entries_waiting ON waitlist_entries(substr(waits_until, 1, 7), created_at) WHERE waits_until <> '';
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
