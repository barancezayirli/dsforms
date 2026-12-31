package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/google/uuid"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sender"
)

// Broadcast represents one bulk message to a waitlist.
type Broadcast struct {
	ID         string
	WaitlistID string
	Subject    string
	Body       string
	Status     string // "sending" | "done"
	CreatedAt  time.Time

	// Postal is the postal address that was typed beside it, which is kept with it and used from then
	// on: nil leaves the one that is kept, "" takes it away. NeedsPostal makes nothing where none is
	// kept then (ErrNoPostal). Neither is of the broadcast, and neither is read back.
	Postal      *string
	NeedsPostal bool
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
	WaitsUntil  time.Time // one that was not taken for now is tried again from then on; zero is any time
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
	ErrNoPostal     = errors.New("no postal address is kept")
)

// BroadcastToWaitlist makes a broadcast for everyone who is on its waitlist as it
// is made, and says how many those are. shown, unless nil, is the number that
// whoever sends it was shown: with another number nothing is made. With
// ErrNobody and ErrCountChanged the number is that of now.
func (s *Store) BroadcastToWaitlist(b Broadcast, shown *int) (int, error) {
	// With ErrCountChanged the number is that of now, with any other refusal none.
	var people int
	err := dbconn.Write(s.conn(), "broadcast to waitlist", func(tx *sql.Tx) error {
		// Written first: that takes the lock, so nobody joins or leaves between the
		// reading of the people and the end.
		if err := insertBroadcast(tx, b); err != nil {
			return fmt.Errorf("broadcast to waitlist: %w", err)
		}
		emails, err := dbconn.All(tx, dbconn.Text, "SELECT email FROM waitlist_entries WHERE waitlist_id = ? AND "+onList+" AND left_at = '' ORDER BY rowid DESC", b.WaitlistID)
		if err != nil {
			return fmt.Errorf("broadcast to waitlist: its people: %w", err)
		}
		switch {
		case len(emails) == 0:
			return ErrNobody
		case shown != nil && *shown != len(emails):
			people = len(emails)
			return ErrCountChanged
		}
		if err := keepPostal(tx, b.Postal, b.NeedsPostal); err != nil {
			return fmt.Errorf("broadcast to waitlist: %w", err)
		}
		if err := insertDeliveries(tx, b.ID, emails); err != nil {
			return fmt.Errorf("broadcast to waitlist: %w", err)
		}
		people = len(emails)
		return nil
	})
	if err != nil && !errors.Is(err, ErrCountChanged) {
		return 0, err
	}
	return people, err
}

func insertBroadcast(tx *sql.Tx, b Broadcast) error {
	_, err := tx.Exec(
		"INSERT INTO broadcasts (id, waitlist_id, subject, body, status) VALUES (?, ?, ?, ?, '"+BroadcastStatusSending+"')",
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

// countsOf are the numbers of a BroadcastSummary over its deliveries, in the order of its
// fields. table is what stands before their columns. One that is under way still waits.
func countsOf(table string) string {
	status, under := table+"status", underWayOf(table)
	return "COUNT(" + table + "id), " +
		"COUNT(CASE WHEN " + status + " = '" + DeliveryStatusSent + "' THEN 1 END), " +
		"COUNT(CASE WHEN " + status + " = '" + DeliveryStatusFailed + "' AND NOT " + under + " THEN 1 END), " +
		"COUNT(CASE WHEN " + status + " = '" + DeliveryStatusPending + "' OR " + under + " THEN 1 END)"
}

// GetBroadcastSummary returns a broadcast with per-status delivery counts.
func (s *Store) GetBroadcastSummary(id string) (BroadcastSummary, error) {
	b, err := s.GetBroadcast(id)
	if err != nil {
		return BroadcastSummary{}, err
	}
	sum := BroadcastSummary{Broadcast: b}
	err = s.conn().QueryRow(`
		SELECT `+countsOf("")+`
		FROM deliveries WHERE broadcast_id = ?`, id,
	).Scan(&sum.Total, &sum.Sent, &sum.Failed, &sum.Pending)
	if err != nil {
		return BroadcastSummary{}, fmt.Errorf("get broadcast summary: %w", err)
	}
	return sum, nil
}

// ListBroadcasts returns all broadcasts for a waitlist (newest first) with counts.
func (s *Store) ListBroadcasts(waitlistID string) ([]BroadcastSummary, error) {
	out, err := dbconn.All(s.conn(), func(row dbconn.RowScanner) (sum BroadcastSummary, err error) {
		err = row.Scan(&sum.ID, &sum.WaitlistID, &sum.Subject, &sum.Body, &sum.Status, &sum.CreatedAt,
			&sum.Total, &sum.Sent, &sum.Failed, &sum.Pending)
		return sum, err
	}, `
		SELECT b.id, b.waitlist_id, b.subject, b.body, b.status, b.created_at,
			`+countsOf("d.")+`
		FROM broadcasts b
		LEFT JOIN deliveries d ON d.broadcast_id = b.id
		WHERE b.waitlist_id = ?
		GROUP BY b.id
		ORDER BY b.created_at DESC, b.id DESC`, waitlistID)
	if err != nil {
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
		FROM deliveries WHERE broadcast_id = ? AND status = '`+DeliveryStatusFailed+`' AND NOT `+underWay+`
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
	out, err := dbconn.All(s.conn(), func(row dbconn.RowScanner) (d Delivery, err error) {
		return d, row.Scan(&d.Email, &d.Error, &d.Attempts)
	},
		"SELECT email, substr(error, 1, 1000), attempts FROM deliveries WHERE broadcast_id = ? AND status = '"+DeliveryStatusFailed+"' AND NOT "+underWay+" ORDER BY rowid LIMIT ?",
		broadcastID, limit)
	if err != nil {
		return nil, fmt.Errorf("list failed deliveries: %w", err)
	}
	return out, nil
}

// NextPendingDeliveries are those to be sent next: first those that a clock which was ahead put
// off (dbconn.PutOff), which are due, then the ones that wait for nothing, the fewest tries first
// and then the oldest, and after them those that wait, the soonest first. So one that was refused
// goes behind all others, however few are taken at a time, and once the first of what is given
// waits, all of it does.
func (s *Store) NextPendingDeliveries(limit int) ([]Delivery, error) {
	_, far := moment(time.Now())
	take := func(which string, most int) ([]Delivery, error) {
		return dbconn.All(s.conn(), func(row dbconn.RowScanner) (d Delivery, err error) {
			var waits any
			err = row.Scan(&d.ID, &d.BroadcastID, &d.Email, &d.Status, &d.Error, &d.Attempts, &d.UpdatedAt, &waits)
			d.WaitsUntil = dbconn.TimeValue(waits)
			return d, err
		},
			"SELECT id, broadcast_id, email, status, error, attempts, updated_at, waits_until FROM deliveries WHERE status = '"+DeliveryStatusPending+
				"' AND waits_until "+which+" ? ORDER BY waits_until, attempts, rowid LIMIT ?", far, most)
	}
	// Two questions, so that each is answered by the index in its order.
	out, err := take(">", limit)
	if err == nil && len(out) < limit {
		var rest []Delivery
		rest, err = take("<=", limit-len(out))
		out = append(out, rest...)
	}
	if err != nil {
		return nil, fmt.Errorf("next pending deliveries: %w", err)
	}
	return out, nil
}

// Waits says whether a delivery is not to be tried at now.
func (d Delivery) Waits(now time.Time) bool { return dbconn.PutOff(d.WaitsUntil, now) }

// NextTries are the people of an email to a waitlist who wait for their next try.
type NextTries struct {
	Count int
	At    time.Time // when the first of them is tried
	// Later says that each was told by their mail server to try later: a 4yz of RFC 5321 at
	// RCPT or after it, which is of that one address.
	Later bool
}

// toldLater is true of a reason that is an answer to try later about the address that it was sent
// to, as internal/mail words them.
const toldLater = "(error GLOB 'send mail: RCPT: 4[0-9][0-9] *' OR error GLOB 'send mail: data: 4[0-9][0-9] *' OR " +
	"error GLOB 'send mail: text: 4[0-9][0-9] *' OR error GLOB 'send mail: end of text: 4[0-9][0-9] *' OR " +
	"error GLOB 'send mail: the mail server refused the email: 4[0-9][0-9] *')"

// NextTries are those of a broadcast who wait at now for their next try.
func (s *Store) NextTries(broadcastID string, now time.Time) (NextTries, error) {
	at, far := moment(now)
	var out NextTries
	var first any
	var later int
	err := s.conn().QueryRow("SELECT COUNT(*), MIN(waits_until), COALESCE(SUM("+toldLater+"), 0) FROM deliveries "+
		"WHERE broadcast_id = ? AND status = '"+DeliveryStatusPending+"' AND waits_until > ? AND waits_until <= ?",
		broadcastID, at, far).Scan(&out.Count, &first, &later)
	if err != nil {
		return NextTries{}, fmt.Errorf("next tries: %w", err)
	}
	out.At, out.Later = dbconn.TimeValue(first), out.Count > 0 && later == out.Count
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
	return "(" + table + "status = '" + DeliveryStatusFailed + "' AND " + table + "error = '" + reasonUnderWay + "')"
}

var underWay = underWayOf("")

// sentByAnOlderVersion is true of a delivery that an older version left waiting,
// though it knew that the email had gone out.
const sentByAnOlderVersion = "(status = '" + DeliveryStatusPending + "' AND instr(error, '" + ReasonSentUnsaved + "') = 1)"

// StartDelivery writes down that a delivery's email is about to be handed to the
// mail server, and says false when there is no such delivery to send any more.
func (s *Store) StartDelivery(id string) (bool, error) {
	n, err := dbconn.Changed(s.conn().Exec(`
		UPDATE deliveries
		SET status = '`+DeliveryStatusFailed+`', attempts = attempts + 1, error = ?, updated_at = datetime('now')
		WHERE id = ? AND status = '`+DeliveryStatusPending+`'`, reasonUnderWay, id))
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
		SET status = '`+DeliveryStatusPending+`', attempts = attempts - 1, error = '',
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
		SET status = CASE WHEN status = '`+DeliveryStatusPending+`' THEN '`+DeliveryStatusSent+`' ELSE status END,
		    error = CASE WHEN status = '`+DeliveryStatusPending+`' THEN '' ELSE ? END,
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
func endWaitingEmails(path string) error {
	return inStaged(path, func(db *sql.DB) error {
		// What a start would put right first: some of these are known to have gone.
		if err := (&Store{db: db}).SettleDeliveries(); err != nil {
			return err
		}
		if _, err := db.Exec("UPDATE deliveries SET status = '"+DeliveryStatusFailed+"', error = ?, updated_at = datetime('now') WHERE status = '"+DeliveryStatusPending+"'", ReasonRestored); err != nil {
			return fmt.Errorf("end waiting deliveries: %w", err)
		}
		if _, err := db.Exec("UPDATE broadcasts SET status = ? WHERE status = ?", BroadcastStatusDone, BroadcastStatusSending); err != nil {
			return fmt.Errorf("end waiting broadcasts: %w", err)
		}
		return nil
	})
}

// MarkDeliverySent marks a delivery as sent.
func (s *Store) MarkDeliverySent(id string) error {
	// A try that was counted at its start was no failed one.
	_, err := s.conn().Exec(
		"UPDATE deliveries SET status = '"+DeliveryStatusSent+"', error = '', attempts = attempts - "+underWay+", updated_at = datetime('now') WHERE id = ?",
		id)
	if err != nil {
		return fmt.Errorf("mark delivery sent: %w", err)
	}
	return nil
}

// MarkDeliveryFailed records a failed attempt, which a start has counted
// already. The delivery stays 'pending' (eligible for retry) until attempts reach
// maxAttempts, then becomes 'failed'. One that has ended never waits again,
// however late an answer comes. next is when it is tried again, and the zero time for any time.
func (s *Store) MarkDeliveryFailed(id, errMsg string, maxAttempts int, next time.Time) error {
	// One write, so that no try is counted without its wait. A part of a second is rounded up, as
	// none is kept.
	until := ""
	if !next.IsZero() {
		until = dbconn.Timestamp(next.Add(time.Second - 1))
	}
	_, err := s.conn().Exec(`
		UPDATE deliveries
		SET attempts = attempts + 1 - `+underWay+`,
		    error = ?,
		    waits_until = ?,
		    status = CASE WHEN attempts + 1 - `+underWay+` >= ? THEN '`+DeliveryStatusFailed+`' ELSE '`+DeliveryStatusPending+`' END,
		    updated_at = datetime('now')
		WHERE id = ? AND (status = '`+DeliveryStatusPending+`' OR `+underWay+`)`, errMsg, until, maxAttempts, id)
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
		"SELECT COUNT(*) FROM deliveries WHERE broadcast_id = ? AND (status = '"+DeliveryStatusPending+"' OR "+underWay+")",
		broadcastID,
	).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("has pending deliveries: %w", err)
	}
	return n > 0, nil
}

// ListSendingBroadcasts returns the IDs of broadcasts still in 'sending' state.
func (s *Store) ListSendingBroadcasts() ([]string, error) {
	ids, err := dbconn.All(s.conn(), dbconn.Text, "SELECT id FROM broadcasts WHERE status = '"+BroadcastStatusSending+"'")
	if err != nil {
		return nil, fmt.Errorf("list sending broadcasts: %w", err)
	}
	return ids, nil
}

// MarkBroadcastDone marks a broadcast as done.
func (s *Store) MarkBroadcastDone(id string) error {
	_, err := s.conn().Exec("UPDATE broadcasts SET status = '"+BroadcastStatusDone+"' WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("mark broadcast done: %w", err)
	}
	return nil
}
