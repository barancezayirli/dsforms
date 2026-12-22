package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/screen"
)

// SpamSignal is one stored reason a submission was held: which rule fired, on
// which field, on what text, and for how many points.
//
// Separate from screen.Signal because this one is a row: it is scanned from the
// database, carries whatever an older binary wrote, and is rendered rather than
// computed. The Check field is typed by internal/screen all the same, so the value
// set has one definition — the same reason store returns screen.Rule directly.
type SpamSignal struct {
	Check  screen.Check
	Field  string
	Match  string
	Weight int
}

// NavCounts are the badge numbers the sidebar shows on every page.
type NavCounts struct {
	Unread   int
	Held     int
	Waitlist int

	// WaitlistKnown is false when the counts were taken under a form scope.
	// Waitlist entries do not belong to a form, so a scoped call cannot answer
	// that question — and a zero it did not measure is the manufactured number
	// this codebase keeps having to take back out, the same reason
	// PositionKnown exists on the reader.
	WaitlistKnown bool
}

// ErrSubmissionGone means there is no such submission at all — deleted, purged
// by the retention sweep, or never real.
//
// It exists because ErrNotFound on the quarantine path answers two different
// questions with one value: "this row is no longer held" and "this row does not
// exist". A caller that cannot tell them apart has to guess, and guessing wrong
// tells an operator their submission is safe in the inbox when it has been
// permanently deleted.
var ErrSubmissionGone = errors.New("submission does not exist")

// classifyMissingHeld turns a missing held row into the specific reason, so the
// caller can say something true. Called only once a held lookup has already come
// back empty.
func (s *Store) classifyMissingHeld(id string) error {
	var isHeld int
	switch err := s.conn().QueryRow("SELECT is_held FROM submissions WHERE id = ?", id).Scan(&isHeld); {
	case errors.Is(err, ErrNotFound):
		return fmt.Errorf("submission %s: %w", id, ErrSubmissionGone)
	case err != nil:
		return fmt.Errorf("submission %s: classifying a missing held row: %w", id, err)
	default:
		// The row is there and accepted, which is what a second restore looks
		// like. ErrNotFound stays the sentinel for that case.
		return fmt.Errorf("submission %s: not held: %w", id, ErrNotFound)
	}
}

// heldColumns is the shared select list for held submissions. Kept in one place
// so the column order can never drift between the list and single-row scans.
const heldColumns = `id, form_id, data, ip, read, created_at, is_held, spam_score, held_threshold, notified, held_at`

// quarantinedSinceExpr is when a submission's time in quarantine started, in SQL:
// held_at, or created_at where none was recorded. Submission.QuarantinedSince is the
// same rule in Go.
//
// The fallback is not optional. An empty held_at sorts before every timestamp,
// so a bare "held_at < ?" would select such a row for any cutoff at all and the
// sweep would delete it at once.
const quarantinedSinceExpr = `(CASE WHEN held_at = '' THEN created_at ELSE held_at END)`

// heldColumnsFor is heldColumns qualified with a table alias, for the queries
// that join forms and would otherwise have an ambiguous "id".
func heldColumnsFor(alias string) string {
	cols := strings.Split(heldColumns, ", ")
	for i, c := range cols {
		cols[i] = alias + "." + c
	}
	return strings.Join(cols, ", ")
}

// rowScanner is *sql.Row or *sql.Rows.
type rowScanner interface{ Scan(...any) error }

// scanHeld reads one row of heldColumns. sc is *sql.Row or *sql.Rows.
func scanHeld(sc rowScanner) (Submission, error) {
	return scanHeldExtra(sc)
}

// scanHeldWithFormName reads heldColumns plus a joined form name.
//
// A concrete function rather than a variadic: the destinations after
// heldColumns are positional, so a JOIN that put f.name *before* the shared list
// would shift every destination by one with no error at all — database/sql
// scans the TEXT form name into ID quite happily, and you get a list where
// every id is a form name. There is exactly one extra column in this codebase,
// so owning both the column and its destination here removes the hazard rather
// than documenting it.
func scanHeldWithFormName(sc rowScanner) (Submission, string, error) {
	var formName string
	sub, err := scanHeldExtra(sc, &formName)
	return sub, formName, err
}

// heldColumnsWithFormName is the select list scanHeldWithFormName expects, with
// the extra column last. Built here so the list and the destinations cannot
// drift apart.
func heldColumnsWithFormName(alias string) string {
	return heldColumnsFor(alias) + ", f.name"
}

func scanHeldExtra(sc rowScanner, extra ...any) (Submission, error) {
	var (
		sub      Submission
		rawData  string
		readInt  int
		heldInt  int
		notified int
	)
	// held_at is scanned into any for the reason scanAPIToken gives: the driver
	// hands back a time.Time for a real value and a plain string for the ''
	// that means "not held".
	var heldAt any
	dest := []any{&sub.ID, &sub.FormID, &rawData, &sub.IP, &readInt, &sub.CreatedAt,
		&heldInt, &sub.SpamScore, &sub.HeldThreshold, &notified, &heldAt}
	if err := sc.Scan(append(dest, extra...)...); err != nil {
		return Submission{}, err
	}
	sub.HeldAt = sqliteTimeValue(heldAt)
	sub.RawData = rawData
	sub.Read = readInt == 1
	sub.IsHeld = heldInt == 1
	sub.Notified = notified == 1
	sub.Data = decodeSubmissionData(sub.ID, rawData)
	return sub, nil
}

// querySubmissions runs a heldColumns query and scans every row.
//
// Routing the four read paths through scanHeld left three byte-identical loop
// bodies around it, differing only in the query, the args and the error string —
// the third copy of a shape the modularity rule says to consolidate at the
// second. what prefixes the wrapped error, so each caller keeps its own context.
func (s *Store) querySubmissions(what, query string, args ...any) ([]Submission, error) {
	rows, err := s.conn().Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	defer rows.Close()

	var subs []Submission
	for rows.Next() {
		sub, err := scanHeld(rows)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", what, err)
		}
		subs = append(subs, sub)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	return subs, nil
}

// CreateHeldSubmission stores a submission that crossed the spam threshold,
// together with the breakdown that put it there.
//
// threshold is the value actually applied at hold time, not today's setting —
// an operator can move the threshold afterwards, and the quarantine meter has
// to keep showing what this submission was judged against.
//
// The row is written with notified = 0 so RestoreSubmission can tell that the
// notification was withheld and still owes sending.
//
// score and threshold come from the parameters, and sub.SpamScore /
// sub.HeldThreshold are ignored. That is now the opposite of its sibling:
// CreateSubmission writes those two fields straight from the struct, because an
// accepted submission has a real score and the reader was printing zero for it.
// Two writers, the same two fields, opposite conventions — nothing in the types
// says which, so passing a populated Submission here silently stores the
// parameters instead. This comment is the warning, and the reason the struct's
// own doc names both rules in one place.
func (s *Store) CreateHeldSubmission(sub Submission, score, threshold int, signals []SpamSignal) error {
	raw := sub.RawData
	if raw == "" {
		b, err := json.Marshal(sub.Data)
		if err != nil {
			return fmt.Errorf("create held submission: marshal data: %w", err)
		}
		raw = string(b)
	}

	createdAt := sub.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now()
	}
	createdAt = createdAt.UTC()

	tx, err := s.conn().Begin()
	if err != nil {
		return fmt.Errorf("create held submission: begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op once Commit succeeds

	if _, err := tx.Exec(`
		INSERT INTO submissions (id, form_id, data, ip, read, created_at, is_held, spam_score, held_threshold, held_at, notified)
		VALUES (?, ?, ?, ?, 0, ?, 1, ?, ?, ?, 0)`,
		sub.ID, sub.FormID, raw, sub.IP, sqliteTimestamp(createdAt), score, threshold, sqliteTimestamp(createdAt),
	); err != nil {
		return fmt.Errorf("create held submission: %w", err)
	}

	for _, sig := range signals {
		if _, err := tx.Exec(`
			INSERT INTO spam_signals (submission_id, rule, field, match_text, weight)
			VALUES (?, ?, ?, ?, ?)`,
			sub.ID, sig.Check, sig.Field, sig.Match, sig.Weight,
		); err != nil {
			return fmt.Errorf("create held submission: signal %s: %w", sig.Check, err)
		}
	}

	if err := countRuleHit(tx, sub.RuleID); err != nil {
		return fmt.Errorf("create held submission: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("create held submission: commit: %w", err)
	}
	return nil
}

// HeldSubmissions returns a page of the quarantine queue, most recently held
// first. A message marked as spam today sorts above spam held on arrival last
// week, however long ago it was submitted.
func (s *Store) HeldSubmissions(forms FormScope, limit, offset int) ([]Submission, error) {
	return s.HeldSubmissionsWhere(HeldFilter{Forms: forms}, limit, offset)
}

// HeldSubmissionsWhere lists the held submissions f selects, most recently
// held first, so the last row is the one closest to the retention sweep.
//
// It takes the same filter ClearHeld does, built by the same where(): what is
// listed here is exactly what a clear with that filter would delete.
func (s *Store) HeldSubmissionsWhere(f HeldFilter, limit, offset int) ([]Submission, error) {
	where, args := f.where()
	args = append(args, limit, offset)
	return s.querySubmissions("held submissions",
		"SELECT "+heldColumns+" FROM submissions"+where+
			" ORDER BY "+quarantinedSinceExpr+" DESC, id LIMIT ? OFFSET ?",
		args...)
}

// CountHeld counts the held submissions f selects: the number ClearHeld must
// be given to delete them.
func (s *Store) CountHeld(f HeldFilter) (int, error) {
	n, err := countHeldWhere(s.conn(), f)
	if err != nil {
		return 0, fmt.Errorf("count held: %w", err)
	}
	return n, nil
}

func countHeldWhere(q execQuerier, f HeldFilter) (int, error) {
	where, args := f.where()
	var n int
	if err := q.QueryRow("SELECT COUNT(*) FROM submissions"+where, args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// GetHeldSubmission returns one held submission by id.
func (s *Store) GetHeldSubmission(id string) (Submission, error) {
	sub, err := scanHeld(s.conn().QueryRow(
		"SELECT "+heldColumns+" FROM submissions WHERE id = ? AND is_held = 1", id))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			// Which kind of missing? A double-clicked restore and a submission
			// the retention sweep deleted both land here, and they need opposite
			// messages.
			return Submission{}, s.classifyMissingHeld(id)
		}
		return Submission{}, fmt.Errorf("get held submission: %w", err)
	}
	return sub, nil
}

// HeldCount returns the number of submissions currently awaiting review.
func (s *Store) HeldCount() (int, error) {
	var n int
	if err := s.conn().QueryRow("SELECT COUNT(*) FROM submissions WHERE is_held = 1").Scan(&n); err != nil {
		return 0, fmt.Errorf("held count: %w", err)
	}
	return n, nil
}

// SubmissionSignals returns the stored breakdown for a submission, in insertion
// order — which is the order internal/screen emitted them, and the order the
// quarantine panel renders them.
func (s *Store) SubmissionSignals(submissionID string) ([]SpamSignal, error) {
	rows, err := s.conn().Query(
		"SELECT rule, field, match_text, weight FROM spam_signals WHERE submission_id = ? ORDER BY id",
		submissionID,
	)
	if err != nil {
		return nil, fmt.Errorf("submission signals: %w", err)
	}
	defer rows.Close()

	var out []SpamSignal
	for rows.Next() {
		var sig SpamSignal
		if err := rows.Scan(&sig.Check, &sig.Field, &sig.Match, &sig.Weight); err != nil {
			return nil, fmt.Errorf("submission signals: %w", err)
		}
		out = append(out, sig)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("submission signals: %w", err)
	}
	return out, nil
}

// RestoreSubmission moves a held submission back into its form as unread and
// returns it, so the caller can send the notification that was withheld.
//
// The spam_signals rows are deliberately kept. They are the evidence of a false
// positive, and someone tuning the filter later needs to see what it got wrong.
func (s *Store) RestoreSubmission(id string) (Submission, error) {
	// UPDATE … RETURNING rather than update-then-select. With two statements the
	// row is already restored by the time the re-read runs, so a failure there
	// returned an error for a submission that *was* restored — and the handler
	// told the operator "could not be restored", pointing them at the queue
	// while the submission sat unread in the inbox with its notification never
	// sent. One statement removes the window entirely.
	//
	// The AND is_held = 1 guard is what makes this idempotent: a double-click or
	// a resubmitted POST affects no rows and returns ErrNotFound rather than
	// restoring twice and sending the withheld notification twice.
	sub, err := scanHeld(s.conn().QueryRow(
		"UPDATE submissions SET is_held = 0, read = 0, held_at = '' WHERE id = ? AND is_held = 1 "+
			"RETURNING "+heldColumns, id))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			// The AND is_held = 1 guard makes a second restore affect no rows.
			// Same question as above: already restored, or gone entirely?
			return Submission{}, s.classifyMissingHeld(id)
		}
		return Submission{}, fmt.Errorf("restore submission: %w", err)
	}
	return sub, nil
}

// MarkSpam moves an already-accepted submission into quarantine because an
// operator said so, and returns it.
//
// It is the inverse of RestoreSubmission and is built the same way, for the same
// reasons: one UPDATE … RETURNING rather than update-then-read, so there is no
// window in which the row is held but the caller is told it failed; and an
// `AND is_held = 0` guard, which is what makes a double-clicked mark affect no
// rows instead of writing a second signal.
//
// Three columns are deliberately left alone, and each has a failure behind it:
//
//   - notified. This submission was accepted, so its email and webhook already
//     went. RestoreSubmission's caller re-sends whatever the hold withheld,
//     gated on notified — so clearing it here would make every later restore
//     deliver a second copy of a notification the recipient already has.
//
//   - spam_score and held_threshold. They record what the filter actually
//     thought and what bar it applied. Overwriting them would make the
//     quarantine meter state a number this submission never had, which is the
//     defect a partial read shipped once already. A manually held submission
//     therefore shows a score *below* its threshold, which is the truth: no
//     check fired, a person decided.
//
// read is set to 0 on purpose: a submission pulled out for review has not been
// read by anyone, and a restore should return it to the inbox as unread.
//
// The signal row is what stops this from being an unexplained hold. The
// quarantine breakdown renders signals, and the reader distinguishes "was held,
// then restored" from "simply passed" by whether any exist — so a held row with
// none reads as held for no recorded reason. Weight is zero because no rule
// fired and the score is unchanged; a non-zero weight would make the breakdown
// sum to more than the score beside it.
func (s *Store) MarkSpam(id, actor string) (Submission, error) {
	tx, err := s.conn().Begin()
	if err != nil {
		return Submission{}, fmt.Errorf("mark spam: begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op once Commit succeeds

	sub, err := scanHeld(tx.QueryRow(
		"UPDATE submissions SET is_held = 1, read = 0, held_at = ? WHERE id = ? AND is_held = 0 "+
			"RETURNING "+heldColumns,
		sqliteTimestamp(time.Now()), id,
	))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			// Same two questions as the restore path, opposite way round: the
			// row is already held, or it does not exist at all.
			//
			// Classified through tx, not through s.conn(). An in-memory store
			// caps the pool at one connection, so asking the Store for a second
			// one while this transaction still holds the first deadlocks the
			// call outright — it does not fail, it hangs, which is how this was
			// found. Using the open transaction is also the more correct read:
			// it sees the same snapshot the UPDATE just failed against.
			return Submission{}, classifyMarkSpamMiss(tx, id)
		}
		return Submission{}, fmt.Errorf("mark spam: %w", err)
	}

	if _, err := tx.Exec(
		"INSERT INTO spam_signals (submission_id, rule, field, match_text, weight) VALUES (?, ?, '', ?, 0)",
		id, string(screen.CheckManual), actor,
	); err != nil {
		return Submission{}, fmt.Errorf("mark spam: signal: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return Submission{}, fmt.Errorf("mark spam: commit: %w", err)
	}
	return sub, nil
}

// classifyMarkSpamMiss turns a mark that affected no rows into the specific
// reason. It is classifyMissingHeld's mirror: there, a present row means
// "already restored"; here, a present row means "already held".
//
// It takes the querier rather than hanging off *Store precisely so its one
// caller can hand it the open transaction — see the note at that call site.
func classifyMarkSpamMiss(q execQuerier, id string) error {
	var isHeld int
	switch err := q.QueryRow("SELECT is_held FROM submissions WHERE id = ?", id).Scan(&isHeld); {
	case errors.Is(err, ErrNotFound):
		return fmt.Errorf("submission %s: %w", id, ErrSubmissionGone)
	case err != nil:
		return fmt.Errorf("submission %s: classifying a failed mark: %w", id, err)
	default:
		// The row exists and is already held, which is what a second mark looks
		// like. ErrNotFound stays the sentinel for "nothing to do here".
		return fmt.Errorf("submission %s: already held: %w", id, ErrNotFound)
	}
}

// MarkNotified records that a restored submission's withheld notification has
// been sent, so a second restore cannot send it twice.
func (s *Store) MarkNotified(id string) error {
	if _, err := s.conn().Exec("UPDATE submissions SET notified = 1 WHERE id = ?", id); err != nil {
		return fmt.Errorf("mark notified: %w", err)
	}
	return nil
}

// DeleteHeld permanently removes held submissions and reports how many rows
// actually went. The is_held = 1 guard scopes the delete to the quarantine
// queue: an accepted submission's id arriving on this path is either a bug or
// someone probing, and either way it must not take a real submission with it.
// spam_signals follow via ON DELETE CASCADE.
//
// The count is returned rather than left to the caller because that guard makes
// len(ids) a different number: ids the retention sweep already purged, or that
// another admin acted on, match nothing. Reporting the length of the request
// tells the operator "20 deleted" when 12 went.
// forms bounds the delete: an id outside the scope matches nothing, and the
// returned count is what actually went rather than what was asked for, which
// the caller already relies on.
func (s *Store) DeleteHeld(ids []string, forms FormScope) (int, error) {
	// Batched because SQLite caps bound parameters at 32766 (SQLITE_MAX_VARIABLE_NUMBER).
	// One IN (?,?,…) over an unbounded list fails outright with "too many SQL
	// variables" — which is how "Empty quarantine" used to break on exactly the
	// large queue that needed emptying. Callers here are bounded by a page of
	// checkboxes, but the limit is a property of the statement, not the caller.
	// To clear the whole queue use DeleteAllHeld, which binds nothing.
	const batch = 500

	total := 0
	for len(ids) > 0 {
		n := batch
		if len(ids) < n {
			n = len(ids)
		}
		chunk := ids[:n]
		ids = ids[n:]

		placeholders := make([]string, len(chunk))
		args := make([]any, 0, len(chunk))
		for i, id := range chunk {
			placeholders[i] = "?"
			args = append(args, id)
		}
		scopeClause, scopeArgs := forms.clause("form_id")
		args = append(args, scopeArgs...)
		query := "DELETE FROM submissions WHERE is_held = 1 AND id IN (" +
			strings.Join(placeholders, ",") + ")" + scopeClause
		// The running total is returned *with* the error, not discarded. Each
		// batch autocommits on its own, so a failure in batch three leaves the
		// first two permanently deleted — and returning 0 there tells the
		// operator nothing went when a thousand rows did. That is the same
		// untruth this function's count was added to prevent, inverted.
		res, err := s.conn().Exec(query, args...)
		if err != nil {
			return total, fmt.Errorf("delete held: after %d rows: %w", total, err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return total, fmt.Errorf("delete held: after %d rows: %w", total, err)
		}
		total += int(affected)
	}
	return total, nil
}

// HeldFilter selects quarantined submissions for a set-based delete. The zero
// value selects nothing: Forms is a FormScope, whose zero value matches no form,
// so a filter built without a scope can never mean "all of them".
type HeldFilter struct {
	Forms FormScope
	// HeldBefore, when set, keeps only spam that entered quarantine strictly
	// before it, by quarantinedSinceExpr: when the message was held, on arrival or by
	// someone marking it as spam, and not when it was submitted.
	HeldBefore time.Time
}

// where is the one place a set-based held query's WHERE clause is built, so the
// admin's empty-quarantine, the retention sweep, the MCP clear and the listing
// a client reads before clearing cannot drift apart on what "held" or "older
// than" means. (DeleteHeld, which deletes by id, builds its own.)
func (f HeldFilter) where() (string, []any) {
	clause, args := f.Forms.clause("form_id")
	clause = " WHERE is_held = 1" + clause
	if !f.HeldBefore.IsZero() {
		clause += " AND " + quarantinedSinceExpr + " < ?"
		args = append(args, sqliteTimestamp(f.HeldBefore))
	}
	return clause, args
}

// deleteHeldWhere deletes everything f selects on q and reports how many went.
func deleteHeldWhere(q execQuerier, f HeldFilter) (int, error) {
	where, args := f.where()
	res, err := q.Exec("DELETE FROM submissions"+where, args...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return int(n), nil
}

// CountMismatchError is ClearHeld refusing: the quarantine does not hold the
// number of submissions the caller expected, so nothing was deleted.
type CountMismatchError struct {
	Expected, Actual int
}

func (e *CountMismatchError) Error() string {
	return fmt.Sprintf("quarantine holds %d matching submissions, not %d; nothing was deleted", e.Actual, e.Expected)
}

// ClearHeld deletes every held submission f selects, but only if there are
// exactly expected of them, and reports how many went.
//
// The count and the delete share one transaction, which is the point of the
// guard: if spam was held, restored or deleted after the caller counted, the
// number it brings no longer matches and nothing goes. It is a check on the
// count, not on identity — one restore and one arrival in between leave the
// number unchanged — so it narrows the window; it does not prove the caller
// saw every row. Quarantine can hold false positives, which is why a caller
// should list with the same filter before clearing.
func (s *Store) ClearHeld(f HeldFilter, expected int) (int, error) {
	tx, err := s.conn().Begin()
	if err != nil {
		return 0, fmt.Errorf("clear held: begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op once Commit succeeds

	actual, err := countHeldWhere(tx, f)
	if err != nil {
		return 0, fmt.Errorf("clear held: count: %w", err)
	}
	if actual != expected {
		return 0, &CountMismatchError{Expected: expected, Actual: actual}
	}
	n, err := deleteHeldWhere(tx, f)
	if err != nil {
		return 0, fmt.Errorf("clear held: delete: %w", err)
	}
	// The transaction holds the write lock from BEGIN, so these cannot differ.
	// That rests on one DSN flag (_txlock=immediate); if it is ever lost, this
	// refuses and rolls back rather than deleting a number nobody agreed to.
	if n != actual {
		return 0, fmt.Errorf("clear held: counted %d but deleted %d; nothing was committed", actual, n)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("clear held: commit: %w", err)
	}
	return n, nil
}

// DeleteAllHeld empties the quarantine in one statement and reports how many
// rows went.
//
// Enumerating ids to delete them all is both slower and bounded by SQLite's
// parameter limit; a set-based DELETE has neither problem. The returned count is
// what the operator is shown, so it must be the real RowsAffected rather than
// the length of a list we happened to fetch first.
func (s *Store) DeleteAllHeld() (int, error) {
	n, err := deleteHeldWhere(s.conn(), HeldFilter{Forms: AllForms()})
	if err != nil {
		return 0, fmt.Errorf("delete all held: %w", err)
	}
	return n, nil
}

// PurgeHeldOlderThan deletes held submissions that entered quarantine before
// cutoff and returns how many went. A message marked as spam gets the full
// retention window from the day it was marked, however old the message is.
// Rows with no held_at recorded fall back to created_at; see quarantinedSinceExpr.
// The caller supplies the cutoff rather than a duration so the sweep is
// testable without sleeping.
func (s *Store) PurgeHeldOlderThan(cutoff time.Time) (int, error) {
	n, err := deleteHeldWhere(s.conn(), HeldFilter{Forms: AllForms(), HeldBefore: cutoff})
	if err != nil {
		return 0, fmt.Errorf("purge held: %w", err)
	}
	return n, nil
}

// NavCounts returns the sidebar badge numbers in one round trip. It runs on
// every admin page render, so it is deliberately a few indexed COUNTs and
// nothing more.
//
// Under a form scope it returns two of them: a waitlist entry belongs to no
// form, so that count is left unmeasured and WaitlistKnown says so rather than
// reporting a zero nothing looked for.
func (s *Store) NavCounts(forms FormScope) (NavCounts, error) {
	scopeClause, scopeArgs := forms.clause("form_id")
	args := append(append([]any{}, scopeArgs...), scopeArgs...)

	n := NavCounts{WaitlistKnown: forms.All()}
	query := `
		SELECT
			(SELECT COUNT(*) FROM submissions WHERE read = 0 AND is_held = 0` + scopeClause + `),
			(SELECT COUNT(*) FROM submissions WHERE is_held = 1` + scopeClause + `)`
	// Still one statement on the path the admin takes. The waitlist subquery is
	// added rather than run separately, so scoping did not quietly turn every
	// page render into two round trips.
	if n.WaitlistKnown {
		query += `,
			(SELECT COUNT(*) FROM waitlist_entries)`
	}

	row := s.conn().QueryRow(query, args...)
	var err error
	if n.WaitlistKnown {
		err = row.Scan(&n.Unread, &n.Held, &n.Waitlist)
	} else {
		err = row.Scan(&n.Unread, &n.Held)
	}
	if err != nil {
		return NavCounts{}, fmt.Errorf("nav counts: %w", err)
	}
	return n, nil
}

// HeldCountForForm returns how many of one form's submissions are in
// quarantine, for the "Held" stat on the form detail page.
func (s *Store) HeldCountForForm(formID string) (int, error) {
	var n int
	err := s.conn().QueryRow("SELECT COUNT(*) FROM submissions WHERE form_id = ? AND is_held = 1", formID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("held count for form: %w", err)
	}
	return n, nil
}

// Neighbours locates a submission within its form's list so the reader drawer
// can show "3 of 612" and step to the adjacent one without closing.
//
// The ordering must match ListSubmissionsPaged exactly (newest first, held rows
// excluded), or the drawer's up/down arrows would walk a different sequence
// from the table behind them. Newer is the row above (a lower row number).
func (s *Store) Neighbours(formID, subID string) (newerID, olderID string, position, total int, err error) {
	var newer, older *string
	err = s.conn().QueryRow(`
		WITH ordered AS (
			SELECT id, ROW_NUMBER() OVER (ORDER BY created_at DESC, id) AS rn
			FROM submissions WHERE form_id = ? AND is_held = 0
		)
		SELECT
			COALESCE((SELECT rn FROM ordered WHERE id = ?), 0),
			(SELECT COUNT(*) FROM ordered),
			(SELECT id FROM ordered WHERE rn = (SELECT rn FROM ordered WHERE id = ?) - 1),
			(SELECT id FROM ordered WHERE rn = (SELECT rn FROM ordered WHERE id = ?) + 1)`,
		formID, subID, subID, subID,
	).Scan(&position, &total, &newer, &older)
	if err != nil {
		return "", "", 0, 0, fmt.Errorf("submission neighbours: %w", err)
	}
	if newer != nil {
		newerID = *newer
	}
	if older != nil {
		olderID = *older
	}
	return newerID, olderID, position, total, nil
}
