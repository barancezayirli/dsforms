package store

import (
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
)

// seedForm creates a form to hang submissions off. Every quarantine test needs
// one because submissions.form_id is a foreign key and the DB is opened with
// foreign_keys(1).
func seedForm(t *testing.T, s *Store, id string) {
	t.Helper()
	if err := s.CreateForm(Form{ID: id, Name: "Contact", EmailTo: "me@example.com"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}
}

func heldFixture(id, formID string, score int, at time.Time) Submission {
	return Submission{
		ID:        id,
		FormID:    formID,
		Data:      map[string]string{"name": "Bot", "message": "[url=http://x]buy[/url]"},
		RawData:   `{"name":"Bot","message":"[url=http://x]buy[/url]"}`,
		IP:        "203.0.113.7",
		CreatedAt: at,
	}
}

func TestCreateHeldSubmissionStoresScoreAndSignals(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")

	now := time.Now().UTC().Truncate(time.Second)
	signals := []SpamSignal{
		{Check: "markup", Field: "message", Match: "[url=", Weight: 6},
		{Check: "extra_links", Field: "", Match: "", Weight: 2},
	}
	if _, err := s.TakeHeldSubmission(heldFixture("s1", "f1", 8, now), 8, 6, signals, NoLimit()); err != nil {
		t.Fatalf("TakeHeldSubmission: %v", err)
	}

	held, err := s.HeldSubmissions(access.AllForms(), 10, 0)
	if err != nil {
		t.Fatalf("HeldSubmissions: %v", err)
	}
	if len(held) != 1 {
		t.Fatalf("got %d held, want 1", len(held))
	}
	if held[0].SpamScore != 8 {
		t.Errorf("SpamScore = %d, want 8", held[0].SpamScore)
	}
	if held[0].HeldThreshold != 6 {
		t.Errorf("HeldThreshold = %d, want 6 (the threshold actually applied)", held[0].HeldThreshold)
	}
	if !held[0].IsHeld {
		t.Error("IsHeld = false, want true")
	}
	if held[0].Notified {
		t.Error("Notified = true; a held submission must not be marked notified — restore relies on it")
	}

	got, err := s.SubmissionSignals("s1")
	if err != nil {
		t.Fatalf("SubmissionSignals: %v", err)
	}
	if !reflect.DeepEqual(got, signals) {
		t.Errorf("SubmissionSignals =\n  %+v\nwant\n  %+v", got, signals)
	}
}

// A held submission must not appear in the form's normal submission list, or
// quarantine would leak spam into the inbox it exists to keep clean.
func TestHeldSubmissionsAreHiddenFromTheInbox(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")

	now := time.Now().UTC()
	if _, err := s.TakeSubmission(Submission{
		ID: "clean", FormID: "f1", Data: map[string]string{"name": "Jane"},
		RawData: `{"name":"Jane"}`, CreatedAt: now,
	}, NoLimit()); err != nil {
		t.Fatalf("TakeSubmission: %v", err)
	}
	if _, err := s.TakeHeldSubmission(heldFixture("spam", "f1", 8, now), 8, 6, nil, NoLimit()); err != nil {
		t.Fatalf("TakeHeldSubmission: %v", err)
	}

	subs, err := s.ListSubmissions("f1")
	if err != nil {
		t.Fatalf("ListSubmissions: %v", err)
	}
	if len(subs) != 1 || subs[0].ID != "clean" {
		t.Fatalf("ListSubmissions returned %d rows (%v), want just the clean one", len(subs), subs)
	}

	total, err := s.CountSubmissions("f1")
	if err != nil {
		t.Fatalf("CountSubmissions: %v", err)
	}
	if total != 1 {
		t.Errorf("CountSubmissions = %d, want 1 — held rows must not inflate the form's total", total)
	}

	paged, err := s.ListSubmissionsPaged("f1", 10, 0)
	if err != nil {
		t.Fatalf("ListSubmissionsPaged: %v", err)
	}
	if len(paged) != 1 {
		t.Errorf("ListSubmissionsPaged returned %d rows, want 1", len(paged))
	}
}

func TestRestoreSubmission(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")

	now := time.Now().UTC()
	signals := []SpamSignal{{Check: "keyword", Field: "message", Match: "casino", Weight: 5}}
	if _, err := s.TakeHeldSubmission(heldFixture("s1", "f1", 8, now), 8, 6, signals, NoLimit()); err != nil {
		t.Fatalf("TakeHeldSubmission: %v", err)
	}

	back, err := s.ReleaseHeld([]string{"s1"}, NoLimit())
	if err != nil || len(back.In) != 1 {
		t.Fatalf("ReleaseHeld: %+v, %v", back, err)
	}
	restored := back.In[0]
	if restored.ID != "s1" {
		t.Errorf("returned submission ID = %q, want s1", restored.ID)
	}
	if restored.Read {
		t.Error("a restored submission must land unread — it has never been seen")
	}

	held, err := s.HeldSubmissions(access.AllForms(), 10, 0)
	if err != nil {
		t.Fatalf("HeldSubmissions: %v", err)
	}
	if len(held) != 0 {
		t.Errorf("got %d held after restore, want 0", len(held))
	}

	subs, err := s.ListSubmissions("f1")
	if err != nil {
		t.Fatalf("ListSubmissions: %v", err)
	}
	if len(subs) != 1 || subs[0].ID != "s1" {
		t.Fatalf("restored submission did not return to the form: %v", subs)
	}

	// The breakdown is history: it survives the restore so a later reviewer can
	// still see why the filter got it wrong.
	got, err := s.SubmissionSignals("s1")
	if err != nil {
		t.Fatalf("SubmissionSignals: %v", err)
	}
	if len(got) != 1 {
		t.Errorf("signals were discarded on restore: got %d, want 1", len(got))
	}
}

func TestGivingBackAnUnknownIDGivesNothingBack(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	if back, err := s.ReleaseHeld([]string{"nope"}, NoLimit()); err != nil || len(back.In) != 0 || back.Waiting != 0 {
		t.Errorf("ReleaseHeld on an unknown id gives %+v, %v; want nothing", back, err)
	}
	if _, err := s.GetHeldSubmission("nope"); !errors.Is(err, ErrSubmissionGone) {
		t.Errorf("GetHeldSubmission on an unknown id says %v, want ErrSubmissionGone", err)
	}
}

func TestDeleteHeldCascadesSignals(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")

	now := time.Now().UTC()
	for _, id := range []string{"a", "b", "c"} {
		if _, err := s.TakeHeldSubmission(heldFixture(id, "f1", 8, now), 8, 6,
			[]SpamSignal{{Check: "markup", Field: "message", Match: "[url=", Weight: 6}}, NoLimit()); err != nil {
			t.Fatalf("TakeHeldSubmission(%s): %v", id, err)
		}
	}

	n, err := s.DeleteHeld([]string{"a", "b"}, access.AllForms())
	if err != nil {
		t.Fatalf("DeleteHeld: %v", err)
	}
	if n != 2 {
		t.Errorf("DeleteHeld reported %d rows, want 2", n)
	}

	held, err := s.HeldSubmissions(access.AllForms(), 10, 0)
	if err != nil {
		t.Fatalf("HeldSubmissions: %v", err)
	}
	if len(held) != 1 || held[0].ID != "c" {
		t.Fatalf("got %v, want only c remaining", held)
	}
	// ON DELETE CASCADE should have taken the signals with them.
	sig, err := s.SubmissionSignals("a")
	if err != nil {
		t.Fatalf("SubmissionSignals: %v", err)
	}
	if len(sig) != 0 {
		t.Errorf("signals for a deleted submission survived: %v", sig)
	}
}

// DeleteHeld must refuse to touch accepted submissions even when handed their
// ids — the quarantine bulk action is scoped to the queue, and an id from
// another form arriving on that endpoint is either a bug or an attack.
func TestDeleteHeldIgnoresAcceptedSubmissions(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")

	if _, err := s.TakeSubmission(Submission{
		ID: "clean", FormID: "f1", Data: map[string]string{"name": "Jane"},
		RawData: `{"name":"Jane"}`, CreatedAt: time.Now().UTC(),
	}, NoLimit()); err != nil {
		t.Fatalf("TakeSubmission: %v", err)
	}
	// The reported count is now the direct evidence the is_held guard held: an
	// accepted submission's id matches nothing, so nothing is deleted and
	// nothing is claimed.
	n, err := s.DeleteHeld([]string{"clean"}, access.AllForms())
	if err != nil {
		t.Fatalf("DeleteHeld: %v", err)
	}
	if n != 0 {
		t.Errorf("DeleteHeld reported %d rows for an accepted submission, want 0", n)
	}
	subs, err := s.ListSubmissions("f1")
	if err != nil {
		t.Fatalf("ListSubmissions: %v", err)
	}
	if len(subs) != 1 {
		t.Error("DeleteHeld deleted an accepted submission")
	}
}

func TestDeleteHeldEmptyIsNoOp(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	n, err := s.DeleteHeld(nil, access.AllForms())
	if err != nil {
		t.Errorf("DeleteHeld(nil) = %v, want nil", err)
	}
	if n != 0 {
		t.Errorf("DeleteHeld(nil) reported %d rows, want 0", n)
	}
}

func TestHeldCount(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")

	now := time.Now().UTC()
	for _, id := range []string{"a", "b"} {
		if _, err := s.TakeHeldSubmission(heldFixture(id, "f1", 8, now), 8, 6, nil, NoLimit()); err != nil {
			t.Fatalf("TakeHeldSubmission: %v", err)
		}
	}
	n, err := s.HeldCount()
	if err != nil {
		t.Fatalf("HeldCount: %v", err)
	}
	if n != 2 {
		t.Errorf("HeldCount = %d, want 2", n)
	}
}

// TestUpgradeFromPreQuarantineSchema is the migration test that matters. Every
// other test starts from the current schema, so none of them would notice if
// runAlterMigrations stopped working — but a real deployment upgrading in place
// starts from a submissions table with none of the quarantine columns, and an
// index declared over a column that does not exist yet fails the whole open.
func TestUpgradeFromPreQuarantineSchema(t *testing.T) {
	t.Parallel()
	path := t.TempDir() + "/legacy.db"

	// The submissions/forms tables exactly as they were before this feature.
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}
	if _, err := legacy.Exec(`
		CREATE TABLE forms (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, email_to TEXT NOT NULL DEFAULT '',
			redirect TEXT NOT NULL DEFAULT '', created_at DATETIME NOT NULL DEFAULT (datetime('now'))
		);
		CREATE TABLE submissions (
			id TEXT PRIMARY KEY,
			form_id TEXT NOT NULL REFERENCES forms(id) ON DELETE CASCADE,
			data TEXT NOT NULL, ip TEXT NOT NULL DEFAULT '',
			read INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL DEFAULT (datetime('now'))
		);
		INSERT INTO forms (id, name) VALUES ('f1', 'Contact');
		INSERT INTO submissions (id, form_id, data) VALUES ('old1', 'f1', '{"name":"Jane"}');
	`); err != nil {
		t.Fatalf("seed legacy schema: %v", err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatalf("close legacy db: %v", err)
	}

	s, err := New(path)
	if err != nil {
		t.Fatalf("New() on a pre-quarantine database failed: %v", err)
	}
	defer s.Close()

	// The pre-existing row must survive, and must not have become held.
	subs, err := s.ListSubmissions("f1")
	if err != nil {
		t.Fatalf("ListSubmissions: %v", err)
	}
	if len(subs) != 1 || subs[0].ID != "old1" {
		t.Fatalf("legacy submission lost in migration: %v", subs)
	}

	// And the new machinery must work against the upgraded file.
	if _, err := s.TakeHeldSubmission(heldFixture("new1", "f1", 8, time.Now().UTC()), 8, 6,
		[]SpamSignal{{Check: "markup", Field: "message", Match: "[url=", Weight: 6}}, NoLimit()); err != nil {
		t.Fatalf("TakeHeldSubmission after upgrade: %v", err)
	}
	held, err := s.HeldSubmissions(access.AllForms(), 10, 0)
	if err != nil {
		t.Fatalf("HeldSubmissions after upgrade: %v", err)
	}
	if len(held) != 1 {
		t.Fatalf("got %d held after upgrade, want 1", len(held))
	}
	// The accepted-path write, on an upgraded database. This function was widened
	// from five columns to seven, and the columns it gained come from the ALTER
	// pass on an existing database rather than from the CREATE — which is exactly
	// the difference this test exists to cover, and the path it did not exercise.
	if _, err := s.TakeSubmission(Submission{
		ID: "upgraded-accepted", FormID: "f1", RawData: `{"name":"Ana"}`,
		SpamScore: 3, HeldThreshold: 6,
	}, NoLimit()); err != nil {
		t.Fatalf("TakeSubmission on an upgraded database: %v", err)
	}
	if got, err := s.GetSubmission("upgraded-accepted"); err != nil {
		t.Fatalf("GetSubmission: %v", err)
	} else if got.SpamScore != 3 || got.HeldThreshold != 6 {
		t.Errorf("upgraded row: SpamScore=%d HeldThreshold=%d, want 3 and 6",
			got.SpamScore, got.HeldThreshold)
	}

}

// TestDeleteHeldExceedsSQLiteVariableLimit covers the bound-parameter ceiling.
// SQLite caps variables at 32766, and "Empty quarantine" used to hand every held
// id to a single IN (?,?,…) — so on a queue large enough to actually need
// emptying, the button failed outright and the operator had no other way to
// clear it. 30-day retention plus one spam run gets you there.
//
// The ids do not need to exist: the statement binds every one of them before
// SQLite looks at a single row, so a list of mostly-absent ids reproduces the
// failure exactly while keeping the fixture to three inserts.
func TestDeleteHeldExceedsSQLiteVariableLimit(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")

	now := time.Now().UTC()
	real := []string{"a", "b", "c"}
	for _, id := range real {
		if _, err := s.TakeHeldSubmission(heldFixture(id, "f1", 6, now), 6, 6, nil, NoLimit()); err != nil {
			t.Fatalf("TakeHeldSubmission(%s): %v", id, err)
		}
	}

	ids := append([]string{}, real...)
	for i := 0; i < 40000; i++ {
		ids = append(ids, fmt.Sprintf("absent%06d", i))
	}

	n, err := s.DeleteHeld(ids, access.AllForms())
	if err != nil {
		t.Fatalf("DeleteHeld with %d ids: %v", len(ids), err)
	}
	// 40 000 of the ids are absent, so a count of len(ids) would be a lie the
	// operator sees. Only the real rows may be counted.
	if n != len(real) {
		t.Errorf("DeleteHeld reported %d rows, want %d (absent ids must not count)", n, len(real))
	}
	left, err := s.HeldCount()
	if err != nil {
		t.Fatalf("HeldCount: %v", err)
	}
	if left != 0 {
		t.Errorf("%d held rows remain; the batches did not cover every id", left)
	}
}

// TestMarkNotifiedRecordsDelivery covers the column directly.
//
// It was reachable only through the restore handler, and not really even there:
// a message is given back while it is held alone, so a second restore finds
// none and the handler bails before the !sub.Notified guard. The
// idempotency test therefore proved the is_held guard, not the notified column,
// and would have passed identically with MarkNotified as a no-op.
//
// The flag means "the withheld notification was actually delivered", which is
// why the restore path sets it only after a successful send.
func TestMarkNotifiedRecordsDelivery(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	if err := s.CreateForm(Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}

	now := time.Now().UTC()
	if _, err := s.TakeHeldSubmission(heldFixture("h1", "f1", 8, now), 8, 6, nil, NoLimit()); err != nil {
		t.Fatalf("TakeHeldSubmission: %v", err)
	}

	// A held submission has notified = 0: that is the whole point of holding it.
	held, err := s.GetHeldSubmission("h1")
	if err != nil {
		t.Fatalf("GetHeldSubmission: %v", err)
	}
	if held.Notified {
		t.Fatal("a held submission must not be marked notified")
	}

	if _, err := s.ReleaseHeld([]string{"h1"}, NoLimit()); err != nil {
		t.Fatalf("ReleaseHeld: %v", err)
	}
	if err := s.MarkNotified("h1"); err != nil {
		t.Fatalf("MarkNotified: %v", err)
	}

	got, err := s.GetSubmission("h1")
	if err != nil {
		t.Fatalf("GetSubmission: %v", err)
	}
	if !got.Notified {
		t.Error("MarkNotified did not set the column")
	}
}

// HeldCountForForm drives the "—" vs "0" distinction on the form detail page.
func TestHeldCountForForm(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	for _, id := range []string{"f1", "f2"} {
		if err := s.CreateForm(Form{ID: id, Name: id}); err != nil {
			t.Fatalf("CreateForm: %v", err)
		}
	}
	now := time.Now().UTC()
	for _, id := range []string{"a", "b"} {
		if _, err := s.TakeHeldSubmission(heldFixture(id, "f1", 8, now), 8, 6, nil, NoLimit()); err != nil {
			t.Fatalf("TakeHeldSubmission: %v", err)
		}
	}

	n, err := s.HeldCountForForm("f1")
	if err != nil {
		t.Fatalf("HeldCountForForm: %v", err)
	}
	if n != 2 {
		t.Errorf("f1 held = %d, want 2", n)
	}
	// Scoped per form, not global — the stat sits on one form's page.
	if n, err := s.HeldCountForForm("f2"); err != nil || n != 0 {
		t.Errorf("f2 held = %d (%v), want 0", n, err)
	}
}

// The unguarded delete, which the admin's empty-quarantine and the sweep use:
// a filter with no scope must reach nothing here too, where no count guard
// would stop it.
func TestDeleteHeldWhereWithNoScopeDeletesNothing(t *testing.T) {
	t.Parallel()
	s := clearFixture(t)
	for _, f := range []HeldFilter{{}, {Forms: access.OnlyForms(nil)}} {
		n, err := deleteHeldWhere(s.conn(), f)
		if err != nil || n != 0 {
			t.Errorf("deleted %d (%v), want 0", n, err)
		}
	}
	if left := remaining(t, s); len(left) != 5 {
		t.Errorf("%d rows left, want all 5", len(left))
	}
}
