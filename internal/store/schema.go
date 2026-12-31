package store

import (
	"database/sql"
	"fmt"

	"github.com/barancezayirli/formward/internal/dbconn"
)

const schema = `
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
    ready_colours  TEXT NOT NULL DEFAULT '',
    -- 1 once a message of it was deleted (agent_setup.go): it had one, also when none is left.
    had_messages   INTEGER NOT NULL DEFAULT 0,
    -- The token of the agent that made it, and when: create_form gives it back for a while.
    made_by        TEXT NOT NULL DEFAULT '',
    made_at        TEXT NOT NULL DEFAULT ''
);

-- The fields chosen for a form, in the owner's order. Kept also while any field is accepted:
-- forms.chosen_fields is 1 where only these are (fields.go). forms.trap is the name of the field
-- that people don't see.
CREATE TABLE IF NOT EXISTS form_fields (
    form_id  TEXT NOT NULL REFERENCES forms(id) ON DELETE CASCADE,
    place    INTEGER NOT NULL,
    name     TEXT NOT NULL,
    kind     TEXT NOT NULL CHECK(kind IN ('text','email','number','long')),
    required INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY(form_id, place)
);

-- What happens after a submit, from top to bottom (steps.go). kind has no CHECK, because
-- a later version has more of them.
CREATE TABLE IF NOT EXISTS steps (
    id      TEXT PRIMARY KEY,
    form_id TEXT NOT NULL REFERENCES forms(id) ON DELETE CASCADE,
    place   INTEGER NOT NULL,
    kind    TEXT NOT NULL,
    is_on   INTEGER NOT NULL DEFAULT 1,
    target  TEXT NOT NULL DEFAULT '',
    fields  TEXT NOT NULL DEFAULT '{}',
    -- The key of the tag that it runs for, '' for every message (tags.go). is_on of such a step is
    -- 0, for the version before, and on_for_tag says whether it is on.
    only_tag   TEXT NOT NULL DEFAULT '',
    on_for_tag INTEGER NOT NULL DEFAULT 0,
    -- 1 until a person has turned on what an agent set up, and by whom and when it was made.
    waits      INTEGER NOT NULL DEFAULT 0,
    added_by   TEXT NOT NULL DEFAULT '',
    added_at   DATETIME NOT NULL DEFAULT '',
    -- The token by which it did: an agent takes back only what that one set up.
    added_token TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_steps_form_id ON steps(form_id, place);

-- What a step of one kind is connected with, one for each kind (connections.go). lost_at is ''
-- while it holds.
CREATE TABLE IF NOT EXISTS connections (
    kind      TEXT PRIMARY KEY,
    address   TEXT NOT NULL,
    api_key   TEXT NOT NULL,
    key_until DATETIME NOT NULL DEFAULT '',
    since     DATETIME NOT NULL DEFAULT '',
    lost_at   DATETIME NOT NULL DEFAULT '',
    lost_why  TEXT NOT NULL DEFAULT ''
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

-- The tags on messages (tags.go). One row for each message and key.
CREATE TABLE IF NOT EXISTS tags (
    submission_id TEXT NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
    form_id       TEXT NOT NULL,
    key           TEXT NOT NULL,
    name          TEXT NOT NULL,
    by_agent      INTEGER NOT NULL DEFAULT 0,
    tagged_at     DATETIME NOT NULL DEFAULT '',
    PRIMARY KEY(submission_id, key)
);
CREATE INDEX IF NOT EXISTS idx_tags_form ON tags(form_id, key, submission_id);

-- One step of one message (runs.go). It stays when its step is removed, so step_id refers
-- to nothing.
CREATE TABLE IF NOT EXISTS runs (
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
    -- 1 of a run that a tag made (tags.go). Every other is owed for its message: its step ran for
    -- every message, and no tag given, taken off or asked for since changes that.
    for_tag       INTEGER NOT NULL DEFAULT 0,
    UNIQUE(submission_id, step_id)
);
CREATE INDEX IF NOT EXISTS idx_runs_waiting ON runs(not_before) WHERE state = 'waits';
CREATE INDEX IF NOT EXISTS idx_runs_step ON runs(step_id, state, ended_at);

-- What the owner of this data chose about how it is shown to visitors (settings.go). A name
-- that is not here was never chosen.
CREATE TABLE IF NOT EXISTS settings (
    name  TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- What a form gives to whoever fills it in (freebies.go): a file, or a link where that is not ''.
-- The id stays when it is replaced. One that is given after another was removed has a new one.
CREATE TABLE IF NOT EXISTS freebies (
    form_id TEXT PRIMARY KEY REFERENCES forms(id) ON DELETE CASCADE,
    id      TEXT NOT NULL UNIQUE,
    link    TEXT NOT NULL DEFAULT '',
    name    TEXT NOT NULL DEFAULT '',
    size    INTEGER NOT NULL DEFAULT 0,
    file    TEXT NOT NULL DEFAULT '',
    subject TEXT NOT NULL DEFAULT '',
    body    TEXT NOT NULL DEFAULT '',
    since   DATETIME NOT NULL DEFAULT '',
    -- A link that an agent, link_by, set at link_at, and that nobody is given until a person has
    -- turned it on. link_name is what visitors read for it then.
    link_waits TEXT NOT NULL DEFAULT '',
    link_name  TEXT NOT NULL DEFAULT '',
    link_by    TEXT NOT NULL DEFAULT '',
    link_at    DATETIME NOT NULL DEFAULT ''
);

-- The bytes of the file, in pieces from 1. Every file that is saved has a number of its own, so
-- that whoever is reading one never gets pieces of the next.
CREATE TABLE IF NOT EXISTS freebie_files (
    freebie_id TEXT NOT NULL REFERENCES freebies(id) ON DELETE CASCADE,
    file       TEXT NOT NULL,
    piece      INTEGER NOT NULL,
    bytes      BLOB NOT NULL,
    PRIMARY KEY (freebie_id, file, piece)
);

-- Who got a freebie: one for each message that was let in. It stays when the freebie is removed,
-- so freebie_id refers to nothing. key opens the page with it until until, and on_page says that
-- the visitor was led there.
CREATE TABLE IF NOT EXISTS gifts (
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
CREATE INDEX IF NOT EXISTS idx_gifts_person ON gifts(form_id, person);

-- The keys of the emails of a freebie (freebie_mail.go), each with its own end: whoever is sent it
-- again keeps the one before. No page and no file of an organization tells them.
CREATE TABLE IF NOT EXISTS gift_keys (
    key           TEXT PRIMARY KEY,
    submission_id TEXT NOT NULL REFERENCES gifts(submission_id) ON DELETE CASCADE,
    until         DATETIME NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_gift_keys_gift ON gift_keys(submission_id);

-- runs_taken_off notes that the person a run's step put on a waitlist was taken off it by
-- whoever owns the list. It is written in the write that takes them off.
CREATE TABLE IF NOT EXISTS runs_taken_off (
    run_id      TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    waitlist_id TEXT NOT NULL,
    PRIMARY KEY (run_id, waitlist_id)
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

CREATE TABLE IF NOT EXISTS waitlists (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL,
    redirect        TEXT NOT NULL DEFAULT '',
    confirm_subject TEXT NOT NULL DEFAULT '',
    confirm_body    TEXT NOT NULL DEFAULT '',
    created_at      DATETIME NOT NULL DEFAULT (datetime('now')),
    -- As forms.came_in.
    came_in TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS waitlist_entries (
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
CREATE INDEX IF NOT EXISTS idx_waitlist_entries_waitlist_id ON waitlist_entries(waitlist_id);
-- Who is there already, in other capitals too. Not unique: a list can hold both
-- spellings.
CREATE INDEX IF NOT EXISTS idx_waitlist_entries_email ON waitlist_entries(waitlist_id, email COLLATE NOCASE);

-- Who left and was removed since: a hash of the address, and nothing else of them.
CREATE TABLE IF NOT EXISTS waitlist_left (
    waitlist_id TEXT NOT NULL REFERENCES waitlists(id) ON DELETE CASCADE,
    person      TEXT NOT NULL,
    left_at     DATETIME NOT NULL DEFAULT '',
    PRIMARY KEY (waitlist_id, person)
);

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
    updated_at   DATETIME NOT NULL DEFAULT (datetime('now')),
    -- waits_until is until when an email that was not taken for now waits for its next try.
    waits_until  DATETIME NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_deliveries_status ON deliveries(status);
CREATE INDEX IF NOT EXISTS idx_deliveries_broadcast_id ON deliveries(broadcast_id);

CREATE TABLE IF NOT EXISTS tally (
    month    TEXT PRIMARY KEY,
    accepted INTEGER NOT NULL DEFAULT 0,
    held     INTEGER NOT NULL DEFAULT 0
);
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
		"ALTER TABLE submissions ADD COLUMN waits_until DATETIME NOT NULL DEFAULT ''",
		"ALTER TABLE submissions ADD COLUMN held_until DATETIME NOT NULL DEFAULT ''",
		"ALTER TABLE submissions ADD COLUMN unread_text INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE waitlist_entries ADD COLUMN waits_until DATETIME NOT NULL DEFAULT ''",
		"ALTER TABLE submissions ADD COLUMN chat_notice INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE submissions ADD COLUMN send_tries INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE submissions ADD COLUMN sending_until DATETIME NOT NULL DEFAULT ''",
		"ALTER TABLE submissions ADD COLUMN chat_tries INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE submissions ADD COLUMN chat_until DATETIME NOT NULL DEFAULT ''",
		"ALTER TABLE waitlist_entries ADD COLUMN confirm_owed INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE waitlist_entries ADD COLUMN send_tries INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE waitlist_entries ADD COLUMN sending_until DATETIME NOT NULL DEFAULT ''",
		"ALTER TABLE forms ADD COLUMN came_in TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE waitlists ADD COLUMN came_in TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE waitlist_entries ADD COLUMN left_at DATETIME NOT NULL DEFAULT ''",
		"ALTER TABLE waitlist_entries ADD COLUMN leave_key TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE forms ADD COLUMN steps_made INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE forms ADD COLUMN chosen_fields INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE forms ADD COLUMN trap TEXT NOT NULL DEFAULT '_honeypot'",
		"ALTER TABLE forms ADD COLUMN ready_title TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE forms ADD COLUMN ready_button TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE forms ADD COLUMN ready_thanks TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE forms ADD COLUMN ready_colours TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE forms ADD COLUMN had_messages INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE forms ADD COLUMN made_by TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE forms ADD COLUMN made_at TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE submissions ADD COLUMN sent_key TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE steps ADD COLUMN only_tag TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE steps ADD COLUMN on_for_tag INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE steps ADD COLUMN waits INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE steps ADD COLUMN added_by TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE steps ADD COLUMN added_at DATETIME NOT NULL DEFAULT ''",
		"ALTER TABLE steps ADD COLUMN added_token TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE freebies ADD COLUMN link_waits TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE freebies ADD COLUMN link_name TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE freebies ADD COLUMN link_by TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE freebies ADD COLUMN link_at DATETIME NOT NULL DEFAULT ''",
		"ALTER TABLE runs ADD COLUMN for_tag INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE deliveries ADD COLUMN waits_until DATETIME NOT NULL DEFAULT ''",
	}
	// Indexes over columns the ALTERs above may have just introduced. They
	// cannot live in the schema constant: that runs before this function, so on
	// an upgrade from a pre-quarantine database the column would not yet exist.
	indexes := []string{
		"CREATE INDEX IF NOT EXISTS idx_submissions_form_held ON submissions(form_id, is_held)",
		"CREATE INDEX IF NOT EXISTS idx_submissions_held ON submissions(is_held)",
		// The emails to a list that go next, in their order. It takes the place of an index that did
		// not know of waiting.
		"CREATE INDEX IF NOT EXISTS idx_deliveries_due ON deliveries(status, waits_until, attempts)",
		"DROP INDEX IF EXISTS idx_deliveries_next",
		// The oldest that wait, month by month (waiting_next.go).
		"CREATE INDEX IF NOT EXISTS idx_submissions_waiting ON submissions(substr(waits_until, 1, 7), created_at) WHERE is_held = 2",
		"CREATE INDEX IF NOT EXISTS idx_waitlist_entries_waiting ON waitlist_entries(substr(waits_until, 1, 7), created_at) WHERE waits_until <> ''",
		"CREATE INDEX IF NOT EXISTS idx_waitlist_entries_owed ON waitlist_entries(confirm_owed) WHERE confirm_owed = 1",
		// A look at a link reads its row alone, whatever the list holds.
		"CREATE INDEX IF NOT EXISTS idx_waitlist_entries_leave_key ON waitlist_entries(waitlist_id, leave_key) WHERE leave_key <> ''",
	}
	return dbconn.Alter(db, alters, indexes)
}

// offForBefore switches off again, for the version before, what it switched on of the steps that
// it must not run: it knows no tag, and nothing of a step that waits for a person. A database
// without the columns is no work of ours, and whoever judges it says so (Usable).
func offForBefore(db *sql.DB) error {
	const on = " FROM steps WHERE is_on <> 0 AND (only_tag <> '' OR waits = 1) OR on_for_tag <> 0 AND waits = 1"
	q := dbconn.Queued(db)
	var columns int
	if err := q.QueryRow("SELECT COUNT(*) FROM pragma_table_info('steps') WHERE name IN ('is_on', 'on_for_tag', 'only_tag', 'waits')").Scan(&columns); err != nil {
		return fmt.Errorf("steps for the version before: %w", err)
	}
	if columns < 4 {
		return nil
	}
	var any bool
	if err := q.QueryRow("SELECT EXISTS (SELECT 1" + on + ")").Scan(&any); err != nil {
		return fmt.Errorf("steps for the version before: %w", err)
	}
	if !any {
		return nil
	}
	if _, err := q.Exec("UPDATE steps SET is_on = 0, on_for_tag = CASE WHEN waits = 1 THEN 0 ELSE on_for_tag END WHERE id IN (SELECT id" + on + ")"); err != nil {
		return fmt.Errorf("steps for the version before: %w", err)
	}
	return nil
}

// runSearchMigrations creates the FTS5 index and its triggers, then brings the
// index into step with the table. Separate from runMigrations because the
// triggers reference submissions columns that runAlterMigrations may have only
// just added.
func runSearchMigrations(db dbconn.ExecQuerier) error {
	if _, err := db.Exec(searchSchema); err != nil {
		return fmt.Errorf("search migrations: %w", err)
	}
	return syncSearchIndex(db)
}
