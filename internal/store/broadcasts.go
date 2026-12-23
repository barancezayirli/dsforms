package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/google/uuid"
)

// Broadcast represents one bulk message to a waitlist.
type Broadcast struct {
	ID         string
	WaitlistID string
	Subject    string
	Body       string
	Status     string // "sending" | "done"
	CreatedAt  time.Time
}

// IsSending reports whether the broadcast is still being delivered.
func (b Broadcast) IsSending() bool { return b.Status == BroadcastStatusSending }

// BroadcastSummary is a Broadcast with per-status delivery counts.
type BroadcastSummary struct {
	Broadcast
	Total   int
	Sent    int
	Failed  int
	Pending int
}

// Delivery represents one recipient's delivery within a broadcast.
type Delivery struct {
	ID          string
	BroadcastID string
	Email       string
	Status      string // "pending" | "sent" | "failed"
	Error       string
	Attempts    int
	UpdatedAt   time.Time
}

// Broadcast and delivery status values.
const (
	BroadcastStatusSending = "sending"
	BroadcastStatusDone    = "done"

	DeliveryStatusPending = "pending"
	DeliveryStatusSent    = "sent"
	DeliveryStatusFailed  = "failed"
)

// ReasonSentUnsaved is how the reason begins that an older version kept for a
// delivery whose email went out while that could not be written down.
const ReasonSentUnsaved = "delivered, but the result could not be saved"

// ReasonUnconfirmed is kept for an email of which nobody knows whether it
// arrived. Its delivery is given up, so that it is not sent twice.
const ReasonUnconfirmed = "The mail server did not confirm this email, so it may have arrived."

// ReasonRestored is kept for an email that waited in a backup, which does not
// know whom it reached afterwards.
const ReasonRestored = "Restored from a backup, so it may have been sent already."

// Why a broadcast to a waitlist was not made.
var (
	ErrNobody       = errors.New("nobody is on the waitlist")
	ErrCountChanged = errors.New("the number of people has changed")
)

// BroadcastToWaitlist makes a broadcast for everyone who is on its waitlist as it
// is made, and says how many those are. shown, unless nil, is the number that
// whoever sends it was shown: with another number nothing is made. With
// ErrNobody and ErrCountChanged the number is that of now.
func (s *Store) BroadcastToWaitlist(b Broadcast, shown *int) (int, error) {
	tx, err := s.conn().Begin()
	if err != nil {
		return 0, fmt.Errorf("broadcast to waitlist: %w", err)
	}
	defer tx.Rollback()

	// Written first: that takes the lock, so nobody joins or leaves between the
	// reading of the people and the end.
	if err := insertBroadcast(tx, b); err != nil {
		return 0, fmt.Errorf("broadcast to waitlist: %w", err)
	}
	rows, err := tx.Query("SELECT email FROM waitlist_entries WHERE waitlist_id = ? AND "+onList+" ORDER BY rowid DESC", b.WaitlistID)
	if err != nil {
		return 0, fmt.Errorf("broadcast to waitlist: its people: %w", err)
	}
	defer rows.Close()
	var emails []string
	for rows.Next() {
		var email string
		if err := rows.Scan(&email); err != nil {
			return 0, fmt.Errorf("broadcast to waitlist: its people: %w", err)
		}
		emails = append(emails, email)
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("broadcast to waitlist: its people: %w", err)
	}
	switch {
	case len(emails) == 0:
		return 0, ErrNobody
	case shown != nil && *shown != len(emails):
		return len(emails), ErrCountChanged
	}
	if err := insertDeliveries(tx, b.ID, emails); err != nil {
		return 0, fmt.Errorf("broadcast to waitlist: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("broadcast to waitlist: %w", err)
	}
	return len(emails), nil
}

func insertBroadcast(tx *sql.Tx, b Broadcast) error {
	_, err := tx.Exec(
		"INSERT INTO broadcasts (id, waitlist_id, subject, body, status) VALUES (?, ?, ?, ?, 'sending')",
		b.ID, b.WaitlistID, b.Subject, b.Body,
	)
	return err
}

func insertDeliveries(tx *sql.Tx, broadcastID string, emails []string) error {
	for _, email := range emails {
		_, err := tx.Exec(
			"INSERT INTO deliveries (id, broadcast_id, email) VALUES (?, ?, ?)",
			uuid.New().String(), broadcastID, email,
		)
		if err != nil {
			return fmt.Errorf("delivery: %w", err)
		}
	}
	return nil
}

// GetBroadcast returns a broadcast by ID.
func (s *Store) GetBroadcast(id string) (Broadcast, error) {
	var b Broadcast
	err := s.conn().QueryRow(
		"SELECT id, waitlist_id, subject, body, status, created_at FROM broadcasts WHERE id = ?",
		id,
	).Scan(&b.ID, &b.WaitlistID, &b.Subject, &b.Body, &b.Status, &b.CreatedAt)
	if err != nil {
		return Broadcast{}, fmt.Errorf("get broadcast: %w", err)
	}
	return b, nil
}

// GetBroadcastSummary returns a broadcast with per-status delivery counts.
func (s *Store) GetBroadcastSummary(id string) (BroadcastSummary, error) {
	b, err := s.GetBroadcast(id)
	if err != nil {
		return BroadcastSummary{}, err
	}
	sum := BroadcastSummary{Broadcast: b}
	err = s.conn().QueryRow(`
		SELECT
			COUNT(*),
			COUNT(CASE WHEN status = 'sent' THEN 1 END),
			COUNT(CASE WHEN status = 'failed' AND NOT `+underWay+` THEN 1 END),
			COUNT(CASE WHEN status = 'pending' OR `+underWay+` THEN 1 END)
		FROM deliveries WHERE broadcast_id = ?`, id,
	).Scan(&sum.Total, &sum.Sent, &sum.Failed, &sum.Pending)
	if err != nil {
		return BroadcastSummary{}, fmt.Errorf("get broadcast summary: %w", err)
	}
	return sum, nil
}

// ListBroadcasts returns all broadcasts for a waitlist (newest first) with counts.
func (s *Store) ListBroadcasts(waitlistID string) ([]BroadcastSummary, error) {
	rows, err := s.conn().Query(`
		SELECT b.id, b.waitlist_id, b.subject, b.body, b.status, b.created_at,
			COUNT(d.id),
			COUNT(CASE WHEN d.status = 'sent' THEN 1 END),
			COUNT(CASE WHEN d.status = 'failed' AND NOT `+underWayOf("d.")+` THEN 1 END),
			COUNT(CASE WHEN d.status = 'pending' OR `+underWayOf("d.")+` THEN 1 END)
		FROM broadcasts b
		LEFT JOIN deliveries d ON d.broadcast_id = b.id
		WHERE b.waitlist_id = ?
		GROUP BY b.id
		ORDER BY b.created_at DESC, b.id DESC`, waitlistID)
	if err != nil {
		return nil, fmt.Errorf("list broadcasts: %w", err)
	}
	defer rows.Close()

	var out []BroadcastSummary
	for rows.Next() {
		var sum BroadcastSummary
		if err := rows.Scan(&sum.ID, &sum.WaitlistID, &sum.Subject, &sum.Body, &sum.Status, &sum.CreatedAt,
			&sum.Total, &sum.Sent, &sum.Failed, &sum.Pending); err != nil {
			return nil, fmt.Errorf("list broadcasts: %w", err)
		}
		out = append(out, sum)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list broadcasts: %w", err)
	}
	return out, nil
}

// ReasonNoMailer is kept as the reason of a delivery that nothing was set up to
// send: it was never tried.
const ReasonNoMailer = "email sending not configured"

// FailedTries is after how many attempts a broadcast's deliveries were given up,
// when that is one number and true of each of them. It is 0 when they differ,
// when one was never tried, and when none failed.
func (s *Store) FailedTries(broadcastID string) (int, error) {
	var n int
	err := s.conn().QueryRow(`
		SELECT CASE WHEN MIN(attempts) = MAX(attempts) AND SUM(error = ?) = 0 THEN MAX(attempts) ELSE 0 END
		FROM deliveries WHERE broadcast_id = ? AND status = 'failed' AND NOT `+underWay+`
		HAVING COUNT(*) > 0`, ReasonNoMailer, broadcastID).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("failed tries: %w", err)
	}
	return n, nil
}

// ListFailedDeliveries returns the first limit of a broadcast's deliveries that
// were given up, in the order they were made. Of each it gives the address and
// the reason and how often it was tried.
func (s *Store) ListFailedDeliveries(broadcastID string, limit int) ([]Delivery, error) {
	// A mail server's reason can be a megabyte: only its start is read.
	rows, err := s.conn().Query(
		"SELECT email, substr(error, 1, 1000), attempts FROM deliveries WHERE broadcast_id = ? AND status = 'failed' AND NOT "+underWay+" ORDER BY rowid LIMIT ?",
		broadcastID, limit)
	if err != nil {
		return nil, fmt.Errorf("list failed deliveries: %w", err)
	}
	defer rows.Close()

	var out []Delivery
	for rows.Next() {
		var d Delivery
		if err := rows.Scan(&d.Email, &d.Error, &d.Attempts); err != nil {
			return nil, fmt.Errorf("list failed deliveries: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list failed deliveries: %w", err)
	}
	return out, nil
}

// NextPendingDeliveries returns up to limit pending deliveries (oldest first).
func (s *Store) NextPendingDeliveries(limit int) ([]Delivery, error) {
	rows, err := s.conn().Query(
		"SELECT id, broadcast_id, email, status, error, attempts, updated_at FROM deliveries WHERE status = 'pending' ORDER BY rowid LIMIT ?",
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("next pending deliveries: %w", err)
	}
	defer rows.Close()

	var out []Delivery
	for rows.Next() {
		var d Delivery
		if err := rows.Scan(&d.ID, &d.BroadcastID, &d.Email, &d.Status, &d.Error, &d.Attempts, &d.UpdatedAt); err != nil {
			return nil, fmt.Errorf("next pending deliveries: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("next pending deliveries: %w", err)
	}
	return out, nil
}

// Recipient is what a broadcast says about the person a delivery goes to, and
// the name of the waitlist they are on.
type Recipient struct {
	Waitlist string // the waitlist's name
	Name     string // "" when they gave none, or are no longer on the waitlist
	Position int    // as entryPosition counts it; 0 when no longer on the waitlist
}

// DeliveryRecipient reads who a delivery goes to.
func (s *Store) DeliveryRecipient(deliveryID string) (Recipient, error) {
	var r Recipient
	var data string
	err := s.conn().QueryRow(`
		SELECT w.name, COALESCE(e.data, ''),
		       (SELECT COUNT(*) FROM waitlist_entries e2
		        WHERE e2.waitlist_id = e.waitlist_id AND e2.rowid <= e.rowid)
		FROM deliveries d
		JOIN broadcasts b ON b.id = d.broadcast_id
		JOIN waitlists w ON w.id = b.waitlist_id
		LEFT JOIN waitlist_entries e ON e.waitlist_id = w.id AND e.email = d.email AND e.`+onList+`
		WHERE d.id = ?`, deliveryID,
	).Scan(&r.Waitlist, &data, &r.Position)
	if errors.Is(err, sql.ErrNoRows) {
		return Recipient{}, fmt.Errorf("delivery recipient: %w", ErrNotFound)
	}
	if err != nil {
		return Recipient{}, fmt.Errorf("delivery recipient: %w", err)
	}
	if data == "" {
		return r, nil
	}
	var fields map[string]string
	if err := json.Unmarshal([]byte(data), &fields); err != nil {
		log.Printf("warning: failed to unmarshal the entry of delivery %s: %v", deliveryID, err)
		return r, nil
	}
	r.Name = sender.NameTyped(fields)
	return r, nil
}

// reasonUnderWay marks a delivery whose email is with the mail server. Until its
// answer is written the row reads as given up, because it may have arrived:
// whatever ends the program then, it is not sent again, not by this version and
// not by an older one, which shows these words.
const reasonUnderWay = "The mail server has not confirmed this email yet, so it may have arrived."

// underWayOf is true of such a delivery, whose columns are named after table. No
// answer of a mail server is this reason, for each of those begins with words of
// ours.
func underWayOf(table string) string {
	return "(" + table + "status = 'failed' AND " + table + "error = '" + reasonUnderWay + "')"
}

var underWay = underWayOf("")

// sentByAnOlderVersion is true of a delivery that an older version left waiting,
// though it knew that the email had gone out.
const sentByAnOlderVersion = "(status = 'pending' AND instr(error, '" + ReasonSentUnsaved + "') = 1)"

// StartDelivery writes down that a delivery's email is about to be handed to the
// mail server, and says false when there is no such delivery to send any more.
func (s *Store) StartDelivery(id string) (bool, error) {
	res, err := s.conn().Exec(`
		UPDATE deliveries
		SET status = 'failed', attempts = attempts + 1, error = ?, updated_at = datetime('now')
		WHERE id = ? AND status = 'pending'`, reasonUnderWay, id)
	if err != nil {
		return false, fmt.Errorf("start delivery: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("start delivery: %w", err)
	}
	return n > 0, nil
}

// ReturnDelivery takes a start back for an email that cannot have arrived: it
// waits to be sent again, and no try is counted.
func (s *Store) ReturnDelivery(id string) error {
	_, err := s.conn().Exec(`
		UPDATE deliveries
		SET status = 'pending', attempts = attempts - 1, error = '',
		    updated_at = datetime('now')
		WHERE id = ? AND `+underWay, id)
	if err != nil {
		return fmt.Errorf("return delivery: %w", err)
	}
	return nil
}

// SettleDeliveries puts right what no send will. It is for whoever sends, between
// two sends and with every answer it knows written down: then none is to come for
// what is under way, because the program that had it ended, and it is given up.
// What an older version knew to be sent is marked as sent, so that it never goes
// again.
func (s *Store) SettleDeliveries() error {
	// Asked first, so that nobody waits for the turn to write with nothing to do.
	var any bool
	if err := s.conn().QueryRow("SELECT EXISTS (SELECT 1 FROM deliveries WHERE " + underWay + " OR " + sentByAnOlderVersion + ")").Scan(&any); err != nil {
		return fmt.Errorf("settle deliveries: %w", err)
	}
	if !any {
		return nil
	}
	_, err := s.conn().Exec(`
		UPDATE deliveries
		SET status = CASE WHEN status = 'pending' THEN 'sent' ELSE status END,
		    error = CASE WHEN status = 'pending' THEN '' ELSE ? END,
		    updated_at = datetime('now')
		WHERE `+underWay+" OR "+sentByAnOlderVersion, ReasonUnconfirmed)
	if err != nil {
		return fmt.Errorf("settle deliveries: %w", err)
	}
	return nil
}

// endWaitingEmails ends, in the database at path, which is not the one in
// service, every email to a waitlist that is under way. Who was not sent one by
// then is marked as given up.
func endWaitingEmails(path string) (err error) {
	db, _, err := dbconn.OpenFile(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	// What a start would put right first: some of these are known to have gone.
	if err := (&Store{db: db}).SettleDeliveries(); err != nil {
		return err
	}
	if _, err := db.Exec("UPDATE deliveries SET status = 'failed', error = ?, updated_at = datetime('now') WHERE status = 'pending'", ReasonRestored); err != nil {
		return fmt.Errorf("end waiting deliveries: %w", err)
	}
	if _, err := db.Exec("UPDATE broadcasts SET status = ? WHERE status = ?", BroadcastStatusDone, BroadcastStatusSending); err != nil {
		return fmt.Errorf("end waiting broadcasts: %w", err)
	}
	return nil
}

// MarkDeliverySent marks a delivery as sent.
func (s *Store) MarkDeliverySent(id string) error {
	// A try that was counted at its start was no failed one.
	_, err := s.conn().Exec(
		"UPDATE deliveries SET status = 'sent', error = '', attempts = attempts - "+underWay+", updated_at = datetime('now') WHERE id = ?",
		id)
	if err != nil {
		return fmt.Errorf("mark delivery sent: %w", err)
	}
	return nil
}

// MarkDeliveryFailed records a failed attempt, which a start has counted
// already. The delivery stays 'pending' (eligible for retry) until attempts reach
// maxAttempts, then becomes 'failed'. One that has ended never waits again,
// however late an answer comes.
func (s *Store) MarkDeliveryFailed(id, errMsg string, maxAttempts int) error {
	_, err := s.conn().Exec(`
		UPDATE deliveries
		SET attempts = attempts + 1 - `+underWay+`,
		    error = ?,
		    status = CASE WHEN attempts + 1 - `+underWay+` >= ? THEN 'failed' ELSE 'pending' END,
		    updated_at = datetime('now')
		WHERE id = ? AND (status = 'pending' OR `+underWay+`)`, errMsg, maxAttempts, id)
	if err != nil {
		return fmt.Errorf("mark delivery failed: %w", err)
	}
	return nil
}

// HasPendingDeliveries reports whether a broadcast still has pending deliveries,
// or one under way.
func (s *Store) HasPendingDeliveries(broadcastID string) (bool, error) {
	var n int
	err := s.conn().QueryRow(
		"SELECT COUNT(*) FROM deliveries WHERE broadcast_id = ? AND (status = 'pending' OR "+underWay+")",
		broadcastID,
	).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("has pending deliveries: %w", err)
	}
	return n > 0, nil
}

// ListSendingBroadcasts returns the IDs of broadcasts still in 'sending' state.
func (s *Store) ListSendingBroadcasts() ([]string, error) {
	rows, err := s.conn().Query("SELECT id FROM broadcasts WHERE status = 'sending'")
	if err != nil {
		return nil, fmt.Errorf("list sending broadcasts: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("list sending broadcasts: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list sending broadcasts: %w", err)
	}
	return ids, nil
}

// MarkBroadcastDone marks a broadcast as done.
func (s *Store) MarkBroadcastDone(id string) error {
	_, err := s.conn().Exec("UPDATE broadcasts SET status = 'done' WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("mark broadcast done: %w", err)
	}
	return nil
}
