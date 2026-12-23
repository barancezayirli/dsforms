package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
)

// QuarantinedSince is when this submission's time in quarantine started: HeldAt, or
// CreatedAt when none was recorded.
//
// It is the Go side of the one definition of a held message's age; the SQL
// side is quarantinedSinceExpr. The retention sweep, the MCP clear, the listing order
// and the age the admin shows all read one of the two, so they cannot disagree
// about how long the same message has been held.
func (s Submission) QuarantinedSince() time.Time {
	if s.HeldAt.IsZero() {
		return s.CreatedAt
	}
	return s.HeldAt
}

// Submission represents a form submission.
type Submission struct {
	ID        string
	FormID    string
	Data      map[string]string
	RawData   string // raw JSON stored in the DB; Data is its decoded form
	IP        string
	Read      bool
	CreatedAt time.Time

	// Quarantine state. Always populated *on a read*: every read path selects
	// heldColumns and scans through scanHeld, so these mean the same thing
	// whichever function returned the value. Guarded by
	// TestEverySubmissionReadUsesTheSharedColumnList rather than by this comment.
	//
	// Write paths carry them too, now. CreateSubmission writes SpamScore and
	// HeldThreshold straight from the struct — an accepted submission has a real
	// score, and printing zero for it was the UI stating a number the submission
	// never had. CreateHeldSubmission still takes them as parameters because it
	// also writes the signal rows. A fixture that leaves them zero is saying the
	// message scored nothing, which for a fixture is true.
	//
	// Signals are deliberately NOT stored for accepted submissions. The reader
	// distinguishes "was held, then restored" from "passed" by whether any signal
	// rows exist, so writing them for every sub-threshold hit would make ordinary
	// submissions claim they had been quarantined — a worse statement than the
	// one being fixed, and one that would need a new column to undo.
	//
	// That is deliberate, and it is the alternative to splitting this into
	// separate held and accepted types. The two are one row and one lifecycle —
	// RestoreSubmission turns one into the other with a single UPDATE — so a
	// split would need a conversion, and a conversion is where fields get
	// dropped. Populating every column removes the invalid state instead of
	// renaming it.
	//
	// These are non-zero on a *restored* submission, which is the case that
	// makes the invariant load-bearing: the score and threshold are kept as
	// evidence of a false positive, so a partial read reports score 0 for a row
	// the database says scored 11. That exact mismatch shipped once already.
	// Notified likewise defaults to 1 in the schema, so a partial read claims an
	// accepted submission was never notified.
	IsHeld    bool
	SpamScore int
	// HeldThreshold is the threshold actually applied, whether or not the
	// submission was held — an accepted one is judged against a bar too, and the
	// reader shows the score against it.
	HeldThreshold int
	Notified      bool

	// HeldAt is when the submission entered quarantine: on arrival for spam the
	// filter held, or when someone marked it as spam. Zero when it is not held,
	// or for a row held before this was recorded. Read it through
	// QuarantinedSince, which owns the fallback.
	HeldAt time.Time

	// Hidden is a held one above the allowance for spam: its text, its fields and its
	// address were left out as it was read.
	Hidden bool

	// RuleID names the filter rule that decided how this is stored, "" for none.
	// The two writers count it on the rule in the same turn as the message, so
	// the count and the messages agree and a visitor waits once. It is not a
	// column: a read leaves it empty.
	RuleID string
}

// CreateSubmission creates a new submission. created_at is written explicitly so
// the caller's Submission carries the same timestamp as the stored row — the
// notification email formats its Date header from the in-memory struct, which
// left to the column default would be a zero time.Time. A zero CreatedAt falls
// back to now rather than writing a year 0001 row.
func (s *Store) CreateSubmission(sub Submission) error {
	createdAt := sub.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now()
	}
	// SpamScore and HeldThreshold are written from the struct rather than taken
	// as parameters, which is what CreateHeldSubmission does. This function has
	// one production caller and a long tail of test fixtures that legitimately
	// pass zero, so a signature change would be almost entirely churn — and the
	// struct already carries both fields for reads. Writing them here is what
	// makes them mean the same thing in both directions.
	//
	// The cost is that the two writers now honour the same fields under opposite
	// conventions: this one reads sub.SpamScore, CreateHeldSubmission takes it as
	// a parameter and ignores the field. Nothing in the types says so, which is
	// why both doc comments do.
	tx, err := s.conn().Begin()
	if err != nil {
		return fmt.Errorf("create submission: begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op once Commit succeeds

	if _, err := tx.Exec(
		"INSERT INTO submissions (id, form_id, data, ip, created_at, spam_score, held_threshold) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?)",
		sub.ID, sub.FormID, sub.RawData, sub.IP, dbconn.Timestamp(createdAt),
		sub.SpamScore, sub.HeldThreshold,
	); err != nil {
		return fmt.Errorf("create submission: %w", err)
	}
	if err := countRuleHit(tx, sub.RuleID); err != nil {
		return fmt.Errorf("create submission: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("create submission: commit: %w", err)
	}
	return nil
}

// ListSubmissions returns all submissions for a form.
func (s *Store) ListSubmissions(formID string) ([]Submission, error) {
	return s.querySubmissions("list submissions",
		"SELECT "+heldColumns+" FROM submissions WHERE form_id = ? AND is_held = 0 ORDER BY created_at DESC, id",
		formID)
}

// MarkRead marks a submission as read.
func (s *Store) MarkRead(submissionID string) error {
	if err := s.setRead(submissionID, true); err != nil {
		return fmt.Errorf("mark read: %w", err)
	}
	return nil
}

// MarkUnread puts a submission back in the unread state.
//
// The inverse of MarkRead, and it exists because a client that can only ever
// mark things read can never undo a misclick. The unread badge counts this
// column, so the two stay in step by construction.
func (s *Store) MarkUnread(submissionID string) error {
	if err := s.setRead(submissionID, false); err != nil {
		return fmt.Errorf("mark unread: %w", err)
	}
	return nil
}

// setRead says ErrNotFound when there is no such submission. That no row changed
// does not say so: the database can have been told to leave a row as it is.
func (s *Store) setRead(submissionID string, read bool) error {
	res, err := s.conn().Exec("UPDATE submissions SET read = ? WHERE id = ?", read, submissionID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	var there int
	if err := s.conn().QueryRow("SELECT COUNT(*) FROM submissions WHERE id = ?", submissionID).Scan(&there); err != nil {
		return err
	}
	if there == 0 {
		return ErrNotFound
	}
	return nil
}

// ReadFilter selects which of an inbox's submissions a listing returns.
//
// A defined type rather than a bool, because the question has three answers and
// a bool can only carry two. It arrived as `unreadOnly bool`, and the third case
// was then handled by filtering the returned page in the caller — which thins a
// page that LIMIT and OFFSET have already chosen, so a form whose read
// submissions all sit behind a screenful of unread ones reports having none.
type ReadFilter string

const (
	// ReadAny returns read and unread alike.
	ReadAny ReadFilter = "all"
	// ReadUnread returns only what nobody has opened.
	ReadUnread ReadFilter = "unread"
	// ReadRead returns only what somebody has.
	ReadRead ReadFilter = "read"
)

// clause returns the SQL this filter adds, and whether it is a filter this build
// understands.
//
// Every case is named and the default refuses rather than widening to "all":
// a value we cannot interpret must not quietly return more rows than the caller
// asked for, which for an unrecognised status would mean handing back the whole
// inbox to someone who asked for a subset of it.
func (f ReadFilter) clause() (string, bool) {
	switch f {
	case ReadAny:
		return "", true
	case ReadUnread:
		return " AND read = 0", true
	case ReadRead:
		return " AND read = 1", true
	default:
		return "", false
	}
}

// ListSubmissionsFiltered returns a page of accepted submissions, optionally
// narrowed to one form and to a read state.
//
// It exists because neither existing listing answers "what have I not read?"
// across forms: ListSubmissions and ListSubmissionsPaged are both scoped to a
// single form and neither filters on read. An empty formID means every form.
//
// Held submissions are excluded, like every other inbox read — quarantine is
// reviewed on its own screen, and a message awaiting a spam decision is not
// something anyone has failed to read.
//
// The read state is applied here rather than by the caller, and that is the
// whole point of the type: filtering a returned page is filtering rows that
// LIMIT and OFFSET already chose, so the answer depends on how many rows of the
// other kind happened to sort ahead of them.
//
// The query is built by appending fixed clause strings and binding every value,
// never by interpolating one: the only input that reaches the SQL text is a
// constant chosen by the switch above.
func (s *Store) ListSubmissionsFiltered(formID string, read ReadFilter, forms access.FormScope, limit, offset int) ([]Submission, error) {
	readClause, ok := read.clause()
	if !ok {
		return nil, fmt.Errorf("list submissions filtered: unknown read filter %q", read)
	}

	query := "SELECT " + heldColumns + " FROM submissions WHERE is_held = 0"
	var args []any
	if formID != "" {
		query += " AND form_id = ?"
		args = append(args, formID)
	}
	// In the statement, not applied to the page it returns. Thinning rows that
	// LIMIT and OFFSET have already chosen is the bug this method's own comment
	// above records for the read filter, and here it would read as "the form you
	// are scoped to is empty" — the most convincing wrong answer available.
	scopeClause, scopeArgs := forms.Clause("form_id")
	query += scopeClause
	args = append(args, scopeArgs...)
	query += readClause
	// Tie-broken by id: created_at alone is not stable, and submissions arriving
	// in the same second would let a LIMIT/OFFSET page repeat or skip a row.
	query += " ORDER BY created_at DESC, id LIMIT ? OFFSET ?"
	args = append(args, limit, offset)

	return s.querySubmissions("list submissions filtered", query, args...)
}

// CountAllSubmissions returns the total count of accepted submissions in scope.
func (s *Store) CountAllSubmissions(forms access.FormScope) (int, error) {
	scopeClause, scopeArgs := forms.Clause("form_id")
	var count int
	err := s.conn().QueryRow(
		"SELECT COUNT(*) FROM submissions WHERE is_held = 0"+scopeClause, scopeArgs...).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count all submissions: %w", err)
	}
	return count, nil
}

// MarkAllRead marks all submissions for a form as read.
func (s *Store) MarkAllRead(formID string) error {
	_, err := s.conn().Exec("UPDATE submissions SET read = 1 WHERE form_id = ? AND is_held = 0", formID)
	if err != nil {
		return fmt.Errorf("mark all read: %w", err)
	}
	return nil
}

// DeleteSubmission deletes a submission. ErrNotFound says there was none to
// delete, so that nothing is reported as deleted that was already gone.
func (s *Store) DeleteSubmission(id string) error {
	res, err := s.conn().Exec("DELETE FROM submissions WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete submission: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete submission: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteSubmissions deletes multiple submissions belonging to formID. IDs
// belonging to a different form are silently ignored. A nil/empty ids
// deletes nothing. It returns how many were deleted.
func (s *Store) DeleteSubmissions(formID string, ids []string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]interface{}, 0, len(ids)+1)
	args = append(args, formID)
	for i, id := range ids {
		placeholders[i] = "?"
		args = append(args, id)
	}
	query := "DELETE FROM submissions WHERE form_id = ? AND id IN (" + strings.Join(placeholders, ",") + ")"
	res, err := s.conn().Exec(query, args...)
	if err != nil {
		return 0, fmt.Errorf("delete submissions: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("delete submissions: %w", err)
	}
	return int(n), nil
}

// GetSubmission returns a single submission by ID.
func (s *Store) GetSubmission(id string) (Submission, error) {
	// Reads the quarantine columns too, via the same helpers the held-submission
	// queries use. It previously selected only the pre-quarantine columns, which
	// left SpamScore and IsHeld at zero on every read — and the submission
	// reader renders SpamScore beside the stored signal breakdown, so a restored
	// submission showed "score 0" above weights summing to 11. A handler guard
	// written against IsHeld would likewise have been a silent no-op.
	sub, err := scanHeld(s.conn().QueryRow("SELECT "+heldColumns+" FROM submissions WHERE id = ?", id))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			// Callers distinguish "no such submission" from a real failure.
			return Submission{}, err
		}
		return Submission{}, fmt.Errorf("get submission: %w", err)
	}
	return sub, nil
}

// ListSubmissionsPaged returns a page of submissions for a form.
func (s *Store) ListSubmissionsPaged(formID string, limit, offset int) ([]Submission, error) {
	return s.querySubmissions("list submissions paged",
		"SELECT "+heldColumns+" FROM submissions WHERE form_id = ? AND is_held = 0 ORDER BY created_at DESC, id LIMIT ? OFFSET ?",
		formID, limit, offset)
}

// CountSubmissions returns the total number of submissions for a form.
func (s *Store) CountSubmissions(formID string) (int, error) {
	var count int
	err := s.conn().QueryRow("SELECT COUNT(*) FROM submissions WHERE form_id = ? AND is_held = 0", formID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count submissions: %w", err)
	}
	return count, nil
}

// UnreadCount returns the number of unread submissions for a form.
func (s *Store) UnreadCount(formID string) (int, error) {
	var count int
	err := s.conn().QueryRow(
		"SELECT COUNT(*) FROM submissions WHERE form_id = ? AND read = 0 AND is_held = 0",
		formID,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("unread count: %w", err)
	}
	return count, nil
}

// decodeSubmissionData unmarshals a stored submission payload.
//
// A row whose JSON will not parse is surfaced under a "_raw" key rather than
// dropped: the payload is the whole value of a submission, and showing an
// operator something unreadable beats showing them nothing and no error. This
// was inlined identically at four call sites before it was extracted here.
func decodeSubmissionData(id, rawData string) map[string]string {
	var data map[string]string
	if err := json.Unmarshal([]byte(rawData), &data); err != nil {
		log.Printf("warning: failed to unmarshal submission %s data: %v", id, err)
		return map[string]string{"_raw": rawData}
	}
	return data
}
