package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/screen"
)

// What comes over the limit of a month waits: it is kept for a month, and until it is let
// in nothing tells more of it than how many there are. This file decides that. It reads no
// plan: it is given an Allowance.

// Where a message is, as is_held has it. An organization's file alone ever has one that
// waits.
const (
	stateInbox = 0
	stateHeld  = 1
	stateWaits = 2
)

// What a read leaves out is who waits. Every statement that does not already ask for one of
// the other two states, or for the list, takes its condition from here.
const (
	arrived = "is_held <> 2"     // messages that do not wait
	onList  = "waits_until = ''" // sign-ups that do not wait
	// offList is those that do, in the words of their index: SQLite does not read NOT
	// (onList) by it.
	offList = "waits_until <> ''"
)

// Allowance is what holds at one moment: how many messages a month, how many held ones of a
// month can be read, and for how many days a held one is kept. The zero Allowance has room
// for nothing and loses nothing: a message waits, and a held one can't be read and is kept
// as long as an install keeps it.
type Allowance struct {
	now                      time.Time // zero is the moment it is used
	messages, held, heldDays int
	dated                    bool // a held one gets a last day of its own, heldDays on
	unlimited                bool
	// around is what Around set, nil for nothing. A pointer, so that two can be compared.
	around *func() (over func())
}

// Around has ReleaseWaiting call begins where there is somebody to let in, before that is
// written, and what begins gives once it is, or is not.
func (a Allowance) Around(begins func() (over func())) Allowance {
	a.around = &begins
	return a
}

// Unread says that what is allowed could not be read: this is the zero Allowance.
func (a Allowance) Unread() bool { return a == Allowance{} }

// NoLimit is the Allowance of an install: nothing waits, nothing is hidden, nothing is
// counted, and a held message has no last day of its own.
func NoLimit() Allowance { return Allowance{unlimited: true} }

// Allow is an Allowance with limits. now is the moment it holds at, whose month in UTC is
// the one that is counted. 0 is none, and so is less.
func Allow(now time.Time, messages, held, heldDays int) Allowance {
	return Allowance{now: now, messages: max(messages, 0), held: max(held, 0), heldDays: max(heldDays, 0), dated: true}
}

// orNow is t, and now when t says nothing.
func orNow(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now()
	}
	return t
}

// heldUntil is the last moment of one that is held at heldAt, "" for one without.
func (a Allowance) heldUntil(heldAt time.Time) string {
	if !a.dated {
		return ""
	}
	return dbconn.Timestamp(heldAt.UTC().AddDate(0, 0, a.heldDays))
}

// admit takes a place of month for one, when there is one, and counts it. It is the only
// thing that decides by an Allowance whether there is room. q is the write that stores
// what is counted, so that nobody else takes the place between the two.
func (a Allowance) admit(q dbconn.ExecQuerier, month string, one Tally) (bool, error) {
	ok, err := a.room(q, month, one)
	if err != nil || !ok || a.unlimited {
		return ok, err
	}
	return true, count(q, month, one)
}

// room says whether month has a place for one, and takes none.
func (a Allowance) room(q dbconn.ExecQuerier, month string, one Tally) (bool, error) {
	if a.unlimited {
		return true, nil
	}
	used, err := tallyOf(q, month)
	if err != nil {
		return false, err
	}
	full := (one.Accepted > 0 && used.Accepted >= a.messages) || (one.Held > 0 && used.Held >= a.held)
	return !full, nil
}

// count adds to the tally of a month. Nothing takes from it.
func count(q dbconn.ExecQuerier, month string, more Tally) error {
	_, err := q.Exec(`INSERT INTO tally (month, accepted, held) VALUES (?, ?, ?)
		ON CONFLICT (month) DO UPDATE SET accepted = accepted + excluded.accepted, held = held + excluded.held`,
		month, more.Accepted, more.Held)
	if err != nil {
		return fmt.Errorf("count in %s: %w", month, err)
	}
	return nil
}

func tallyOf(q dbconn.ExecQuerier, month string) (Tally, error) {
	var t Tally
	err := q.QueryRow("SELECT accepted, held FROM tally WHERE month = ?", month).Scan(&t.Accepted, &t.Held)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Tally{}, fmt.Errorf("tally of %s: %w", month, err)
	}
	return t, nil
}

// monthAfter is until when one that begins to wait at t is kept: the same time of day a
// month later, or on the last day of a month that has no such day. So it is always in the
// next month, which is how ReleaseWaiting knows the month in which one began to wait.
func monthAfter(t time.Time) time.Time {
	t = t.UTC()
	later := t.AddDate(0, 1, 0)
	if later.Day() != t.Day() {
		later = later.AddDate(0, 0, -later.Day())
	}
	return later
}

// write does what do does in one write, which has its turn from its start, or none of it.
func (s *Store) write(what string, do func(tx *sql.Tx) error) error {
	return dbconn.Write(s.conn(), what, func(tx *sql.Tx) error {
		if err := do(tx); err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		return nil
	})
}

// Outcome is where a message went.
type Outcome string

const (
	InInbox    Outcome = "in the inbox"
	Waits      Outcome = "waits"
	Held       Outcome = "held"
	HeldHidden Outcome = "held, and can't be read"
	// Again is a filled-in form that came before: nothing was stored or counted.
	Again Outcome = "taken before"
)

// Tally is how many messages and sign-ups of a month were let in, and how many held ones
// came within the allowance for them.
type Tally struct{ Accepted, Held int }

// Tally is that of a month, "2027-01". One without any has the zero Tally.
func (s *Store) Tally(month string) (Tally, error) {
	return tallyOf(s.conn(), month)
}

// TakeSubmission stores a message that passed the filter, in the inbox or among those that
// wait, and counts it in the same write. created_at is written explicitly, so that the
// caller's Submission carries the same timestamp as the row: the notification email makes
// its Date header from the value in memory. SpamScore and HeldThreshold are written from
// the struct, which is the opposite of TakeHeldSubmission: that one takes them as
// parameters.
func (s *Store) TakeSubmission(sub Submission, a Allowance) (Outcome, error) {
	createdAt := orNow(sub.CreatedAt)
	var out Outcome
	err := s.write("take submission", func(tx *sql.Tx) error {
		if before, err := tookBefore(tx, sub, sub.RawData, orNow(a.now)); before || err != nil {
			out = Again
			return err
		}
		now := orNow(a.now)
		in, err := a.admit(tx, plan.Month(now), Tally{Accepted: 1})
		if err != nil {
			return err
		}
		out = InInbox
		state, notified, waitsUntil, ruleID := stateInbox, 1, "", sub.RuleID
		if !in {
			// Nothing was told of it yet. And it counts on no rule: a rule for one
			// address would tell who waits.
			out = Waits
			state, notified, waitsUntil, ruleID = stateWaits, 0, dbconn.Timestamp(monthAfter(now)), ""
		}
		if _, err := tx.Exec(
			"INSERT INTO submissions (id, form_id, data, ip, created_at, spam_score, held_threshold, is_held, notified, waits_until, sent_key) "+
				"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			sub.ID, sub.FormID, sub.RawData, sub.IP, dbconn.Timestamp(createdAt),
			sub.SpamScore, sub.HeldThreshold, state, notified, waitsUntil, sub.SentKey,
		); err != nil {
			return err
		}
		if in {
			if err := addRuns(tx, sub.FormID, sub.ID, true, true); err != nil {
				return err
			}
		}
		return countRuleHit(tx, ruleID)
	})
	if err != nil {
		return "", err
	}
	return out, nil
}

// TakeHeldSubmission stores a message that the filter holds, together with the breakdown
// that put it there, and until when it is kept. Above the allowance it is hidden, whatever
// is deleted later. score and threshold come from the parameters, and sub.SpamScore and
// sub.HeldThreshold are ignored.
func (s *Store) TakeHeldSubmission(sub Submission, score, threshold int, signals []SpamSignal, a Allowance) (Outcome, error) {
	raw := sub.RawData
	if raw == "" {
		b, err := json.Marshal(sub.Data)
		if err != nil {
			return "", fmt.Errorf("take held submission: marshal data: %w", err)
		}
		raw = string(b)
	}
	createdAt := orNow(sub.CreatedAt)

	var out Outcome
	err := s.write("take held submission", func(tx *sql.Tx) error {
		if before, err := tookBefore(tx, sub, raw, orNow(a.now)); before || err != nil {
			out = Again
			return err
		}
		readable, err := a.admit(tx, plan.Month(orNow(a.now)), Tally{Held: 1})
		if err != nil {
			return err
		}
		out = Held
		unread, ruleID := 0, sub.RuleID
		if !readable {
			// Counted on no rule, as one that waits: a rule for one address would
			// tell whose it is.
			out, unread, ruleID = HeldHidden, 1, ""
		}
		// notified = 0, so that a release knows the notification was withheld.
		if _, err := tx.Exec(`
			INSERT INTO submissions (id, form_id, data, ip, created_at, is_held, spam_score, held_threshold, held_at, notified, held_until, unread_text, sent_key)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?)`,
			sub.ID, sub.FormID, raw, sub.IP, dbconn.Timestamp(createdAt), stateHeld, score, threshold,
			dbconn.Timestamp(createdAt), a.heldUntil(createdAt), unread, sub.SentKey,
		); err != nil {
			return err
		}
		// threshold is the one applied now: it can be moved afterwards, and the
		// quarantine shows what this one was judged against.
		for _, sig := range signals {
			if _, err := tx.Exec(
				"INSERT INTO spam_signals (submission_id, rule, field, match_text, weight) VALUES (?, ?, ?, ?, ?)",
				sub.ID, sig.Check, sig.Field, sig.Match, sig.Weight,
			); err != nil {
				return fmt.Errorf("signal %s: %w", sig.Check, err)
			}
		}
		return countRuleHit(tx, ruleID)
	})
	if err != nil {
		return "", err
	}
	return out, nil
}

// triedAgainWithin is how long after a message another try of the same filled-in form is
// known for one. It bounds what is looked through at every such post to the messages of that time.
const triedAgainWithin = 24 * time.Hour

// tookBefore says whether these words of this filled-in form are stored already, wherever
// they are now. It is asked within the write that would store them: of two tries at once, the
// second finds the first.
func tookBefore(tx *sql.Tx, sub Submission, raw string, now time.Time) (bool, error) {
	if sub.SentKey == "" {
		return false, nil
	}
	var before bool
	err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM submissions INDEXED BY idx_submissions_created_at "+
		"WHERE created_at >= ? AND form_id = ? AND sent_key = ? AND data = ?)",
		dbconn.Timestamp(now.Add(-triedAgainWithin)), sub.FormID, sub.SentKey, raw).Scan(&before)
	return before, err
}

// Joined is what became of a sign-up.
type Joined struct {
	Position int
	Already  bool // the address was on the list, or waits for it
	Waits    bool
	Back     bool // they had left, and this put them back in their old place
	Left     bool // they left the list, so a step doesn't add them: nothing was changed
}

// TakeEntry puts a sign-up on a waitlist, unless its address is there already. Addresses
// that differ only in A to Z and a to z are one person's, and the one that was typed first
// is kept. It gives the position of that person, the oldest where the list has both
// spellings. It counts like a message, and over the limit it has its position and waits.
func (s *Store) TakeEntry(e WaitlistEntry, a Allowance) (Joined, error) {
	if e.Email == "" {
		return Joined{}, fmt.Errorf("take entry: email must not be empty")
	}
	rawData := e.RawData
	if rawData == "" {
		rawData = "{}"
	}
	// One write: of two who join at once, the second finds the first. And a sign-up
	// is not kept when its place can't be told, or the visitor would hear that it
	// was not taken and never get the confirmation.
	var j Joined
	err := s.write("take entry", func(tx *sql.Tx) error {
		// NOCASE folds A to Z alone, and not LIKE: _ and % are letters of an address.
		var row int64
		var left bool
		err := tx.QueryRow(`SELECT rowid, NOT (`+onList+`), left_at <> '' FROM waitlist_entries
			WHERE waitlist_id = ? AND email = ? COLLATE NOCASE ORDER BY rowid LIMIT 1`,
			e.WaitlistID, e.Email).Scan(&row, &j.Waits, &left)
		switch {
		case err == nil && left && e.By == AStep:
			j = Joined{Left: true}
			return nil
		case err == nil && left:
			// Back in the old place: to the website this is a new one, and to the plan nothing.
			if err := comeBack(tx, e.WaitlistID, e.Email); err != nil {
				return fmt.Errorf("come back: %w", err)
			}
			j.Back = true
		case err == nil:
			j.Already = true
		case errors.Is(err, sql.ErrNoRows):
			if e.By == AStep {
				if gone, err := removedLeft(tx, e.WaitlistID, e.Email); err != nil || gone {
					j.Left = gone
					return err
				}
			}
			now := orNow(a.now)
			in, err := a.admit(tx, plan.Month(now), Tally{Accepted: 1})
			if err != nil {
				return err
			}
			waitsUntil := ""
			if !in {
				j.Waits, waitsUntil = true, dbconn.Timestamp(monthAfter(now))
			}
			res, err := tx.Exec(
				"INSERT INTO waitlist_entries (id, waitlist_id, email, data, ip, created_at, waits_until) VALUES (?, ?, ?, ?, ?, ?, ?)",
				e.ID, e.WaitlistID, e.Email, rawData, e.IP, dbconn.Timestamp(orNow(e.CreatedAt)), waitsUntil,
			)
			if err != nil {
				return err
			}
			if row, err = res.LastInsertId(); err != nil {
				return fmt.Errorf("its row: %w", err)
			}
		default:
			return fmt.Errorf("look for the address: %w", err)
		}
		// Who typed it themselves is on the list, whatever was before.
		if e.By == ThePerson {
			if err := forget(tx, e.WaitlistID, e.Email); err != nil {
				return fmt.Errorf("that they left: %w", err)
			}
		}
		// Those who wait have their places too.
		err = tx.QueryRow("SELECT COUNT(*) FROM waitlist_entries WHERE waitlist_id = ? AND rowid <= ?",
			e.WaitlistID, row).Scan(&j.Position)
		if err != nil {
			return fmt.Errorf("position: %w", err)
		}
		return nil
	})
	if err != nil {
		return Joined{Already: j.Already}, err
	}
	return j, nil
}

// NextPosition is the position that the next one to sign up gets: after all who signed up,
// those who wait among them (ORG-D3).
func (s *Store) NextPosition(waitlistID string) (int, error) {
	var n int
	err := s.conn().QueryRow("SELECT COUNT(*) + 1 FROM waitlist_entries WHERE waitlist_id = ?", waitlistID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("next position: %w", err)
	}
	return n, nil
}

// HoldByHand moves an accepted message into quarantine because somebody said it is spam,
// and returns it. One that somebody could read stays readable, takes nothing of the
// allowance, and stays counted.
//
// It is the inverse of ReleaseHeld: one UPDATE … RETURNING rather than update-then-read, so
// there is no window in which the row is held but the caller is told it failed; and an
// "AND is_held = 0" guard, which is what makes a double-clicked mark affect no rows instead
// of writing a second signal.
//
// Three columns are deliberately left alone, and each has a failure behind it:
//
//   - notified. This message was accepted, so its email and webhook already went. Whoever
//     releases it sends what a hold withheld, gated on notified, so clearing it here would
//     make every later release deliver a second copy.
//
//   - spam_score and held_threshold. They record what the filter actually thought and what
//     bar it applied. A message held by hand therefore shows a score below its threshold,
//     which is the truth: no check fired, a person decided.
//
// read is set to 0 on purpose: what was pulled out for review has not been read by anyone,
// and a release returns it to the inbox as unread.
//
// The signal row keeps this from being an unexplained hold: a held row with none reads as
// held for no recorded reason. Its weight is zero, or the breakdown would sum to more than
// the score beside it.
func (s *Store) HoldByHand(id, actor string, a Allowance) (Submission, error) {
	var sub Submission
	err := s.write("mark spam", func(tx *sql.Tx) (err error) {
		heldAt := orNow(a.now)
		sub, err = scanHeld(tx.QueryRow(
			"UPDATE submissions SET is_held = ?, read = 0, held_at = ?, held_until = ?, unread_text = 0 "+
				"WHERE id = ? AND is_held = ? RETURNING "+heldColumns,
			stateHeld, dbconn.Timestamp(heldAt), a.heldUntil(heldAt), id, stateInbox,
		))
		if errors.Is(err, ErrNotFound) {
			// Asked through tx: an in-memory store has one connection, and a second
			// question beside this write would wait for it for good.
			return classifyMarkSpamMiss(tx, id)
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(
			"INSERT INTO spam_signals (submission_id, rule, field, match_text, weight) VALUES (?, ?, '', ?, 0)",
			id, string(screen.CheckManual), actor,
		); err != nil {
			return fmt.Errorf("signal: %w", err)
		}
		return leaveOutRuns(tx, id, heldAt)
	})
	if err != nil {
		return Submission{}, err
	}
	return sub, nil
}

// Released is what became of held messages that are no spam.
type Released struct {
	In      []Submission // in the inbox, the oldest first; one with Notified has nothing left to send
	Took    int          // how many of them took a place of the month; one held by hand has none
	Waiting int
	Until   time.Time // until when those that wait are kept
}

// heldByHand says that a person put this one among the held: it was in the inbox before,
// so it is counted already.
func heldByHand(q dbconn.ExecQuerier, id string) (bool, error) {
	var n int
	err := q.QueryRow("SELECT COUNT(*) FROM spam_signals WHERE submission_id = ? AND rule = ?",
		id, string(screen.CheckManual)).Scan(&n)
	return n > 0, err
}

// GoesIn says whether ReleaseHeld would put this held message in the inbox now, and changes
// nothing. Where what is allowed could not be read it says no.
func (s *Store) GoesIn(id string, a Allowance) (bool, error) {
	switch {
	case a.unlimited:
		return true, nil
	case a.Unread():
		return false, nil
	}
	in, err := heldByHand(s.conn(), id)
	if err == nil && !in {
		in, err = a.room(s.conn(), plan.Month(orNow(a.now)), Tally{Accepted: 1})
	}
	if err != nil {
		return false, fmt.Errorf("would submission %s go in: %w", id, err)
	}
	return in, nil
}

// ReleaseHeld gives these held messages back in one write, the oldest first. One that was
// never counted counts now, or waits from now on when the month is full. An id that is not
// held is passed over, so a second release sends nothing again. The spam_signals rows are
// kept: they are the evidence of a false positive.
func (s *Store) ReleaseHeld(ids []string, a Allowance) (Released, error) {
	var out Released
	err := s.write("release held", func(tx *sql.Tx) error {
		// The ids go in as one parameter, however many they are.
		held, err := dbconn.All(tx, scanHeld, "SELECT "+heldColumns+
			" FROM submissions WHERE is_held = ? AND id"+dbconn.InList+" ORDER BY created_at, rowid",
			stateHeld, dbconn.List(ids))
		if err != nil {
			return err
		}
		now := orNow(a.now)
		for _, h := range held {
			in, err := heldByHand(tx, h.ID)
			if err != nil {
				return err
			}
			if !in {
				if in, err = a.admit(tx, plan.Month(now), Tally{Accepted: 1}); err != nil {
					return err
				}
				if in {
					out.Took++
				}
			}
			if !in {
				until := monthAfter(now)
				if _, err := tx.Exec(
					"UPDATE submissions SET is_held = ?, waits_until = ?, read = 0, held_at = '', held_until = '', unread_text = 0 WHERE id = ?",
					stateWaits, dbconn.Timestamp(until), h.ID,
				); err != nil {
					return err
				}
				out.Waiting++
				out.Until = until
				continue
			}
			sub, err := toInbox(tx, h.ID, stateHeld)
			if err != nil {
				return err
			}
			out.In = append(out.In, sub)
		}
		return nil
	})
	if err != nil {
		return Released{}, err
	}
	return out, nil
}

// WaitingDay is how many wait for one form or waitlist that came on one day and are kept
// until one day. Both are the start of a day in UTC.
type WaitingDay struct {
	FormID, WaitlistID string // one of the two
	Came, Until        time.Time
	Count              int
}

// Waiting is how many wait, those that go first at the front. A waitlist belongs to no
// form, so its sign-ups are in it for AllForms alone.
func (s *Store) Waiting(forms access.FormScope) ([]WaitingDay, error) {
	ofForms, args := forms.Clause("form_id")
	query := "SELECT form_id, '' AS waitlist_id, date(created_at) AS came, date(waits_until) AS until, COUNT(*) " +
		"FROM submissions WHERE is_held = ?" + ofForms + " GROUP BY form_id, came, until"
	args = append([]any{stateWaits}, args...)
	// A waitlist belongs to no form. The "+" has its rows read by the index of those
	// that wait, not by that of their list.
	if forms.All() {
		query += " UNION ALL SELECT '', waitlist_id, date(created_at) AS came, date(waits_until) AS until, COUNT(*) " +
			"FROM waitlist_entries WHERE " + offList + " GROUP BY +waitlist_id, came, until"
	}
	days, err := dbconn.All(s.conn(), func(row dbconn.RowScanner) (d WaitingDay, err error) {
		var came, until string
		if err := row.Scan(&d.FormID, &d.WaitlistID, &came, &until, &d.Count); err != nil {
			return d, err
		}
		if d.Came, err = time.Parse(dayKey, came); err != nil {
			return d, err
		}
		d.Until, err = time.Parse(dayKey, until)
		return d, err
	}, query+" ORDER BY until, came, form_id, waitlist_id", args...)
	if err != nil {
		return nil, fmt.Errorf("waiting: %w", err)
	}
	return days, nil
}

// OldestWaiting is when the oldest message that waits for a form came, zero with none.
func (s *Store) OldestWaiting(formID string) (time.Time, error) {
	var oldest any
	err := s.conn().QueryRow("SELECT MIN(created_at) FROM submissions WHERE form_id = ? AND is_held = ?", formID, stateWaits).Scan(&oldest)
	if err != nil {
		return time.Time{}, fmt.Errorf("the oldest that waits for %s: %w", formID, err)
	}
	return dbconn.TimeValue(oldest), nil
}

// Piece is how many rows one write of the work of a night changes at most, so that a
// visitor or a page waits for no more than that one.
const Piece = 100

// LetIn is what was let in, the oldest first.
type LetIn struct {
	Messages []Submission
	Entries  []WaitlistEntry
	Months   []string // in which they are counted, each once
}

// ReleaseWaiting lets in what waits, the oldest first, messages and sign-ups together, a
// Piece at most: fewer is all that there is room for. Each counts in the month in which it
// began to wait: so a new month alone frees none, and more room frees as many as there is
// more. Each is answered once, and noted as still to be told of.
func (s *Store) ReleaseWaiting(a Allowance) (LetIn, error) {
	var out LetIn
	// Asked before the turn to write: with nobody to let in there is no write.
	if next, err := a.next(s.conn()); err != nil || len(next) == 0 {
		if err != nil {
			err = fmt.Errorf("release waiting: %w", err)
		}
		return out, err
	}
	if a.around != nil {
		defer (*a.around)()()
	}
	err := s.write("release waiting", func(tx *sql.Tx) error {
		next, err := a.next(tx)
		if err != nil {
			return err
		}
		came := map[[2]string]int{}      // by form and waitlist
		oldest := map[string]time.Time{} // of the messages of each form
		for _, w := range next {
			in, err := a.admit(tx, w.month, Tally{Accepted: 1})
			if err != nil {
				return err
			}
			if !in {
				continue
			}
			if !slices.Contains(out.Months, w.month) {
				out.Months = append(out.Months, w.month)
			}
			if w.waitlist == "" {
				sub, err := toInbox(tx, w.id, stateWaits)
				if err != nil {
					return err
				}
				out.Messages = append(out.Messages, sub)
				came[[2]string{sub.FormID, ""}]++
				if first, ok := oldest[sub.FormID]; !ok || sub.CreatedAt.Before(first) {
					oldest[sub.FormID] = sub.CreatedAt
				}
				continue
			}
			entry, err := toList(tx, w.waitlist, w.id)
			if err != nil {
				return err
			}
			out.Entries = append(out.Entries, entry)
			came[[2]string{"", w.waitlist}]++
		}
		for to, many := range came {
			if err := noteCameIn(tx, to[0], to[1], many, orNow(a.now)); err != nil {
				return err
			}
			if first, ok := oldest[to[0]]; ok {
				if err := noteOldest(tx, to[0], first); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return LetIn{}, err
	}
	return out, nil
}

// inPieces has piece delete, a Piece at most each time, until there is nothing left of it or
// a stop begins, and says how many went.
func (s *Store) inPieces(piece func() (int, error)) (total int, err error) {
	for {
		n, err := piece()
		total += n
		if err != nil || n < Piece || s.Work.Stopped() {
			return total, err
		}
	}
}

// DropWaiting deletes what has waited for more than a month, and says how many went.
func (s *Store) DropWaiting(now time.Time) (int, error) {
	over := dbconn.Timestamp(now)
	gone, err := s.inPieces(func() (gone int, err error) {
		err = s.write("drop waiting", func(tx *sql.Tx) error {
			messages, err := dbconn.Changed(tx.Exec("DELETE FROM submissions WHERE rowid IN "+
				"(SELECT rowid FROM submissions WHERE is_held = ? AND waits_until < ? LIMIT ?)", stateWaits, over, Piece))
			if err != nil {
				return err
			}
			entries, err := dbconn.Changed(tx.Exec("DELETE FROM waitlist_entries WHERE rowid IN "+
				"(SELECT rowid FROM waitlist_entries WHERE "+offList+" AND waits_until < ? LIMIT ?)", over, Piece-messages))
			gone = messages + entries
			return err
		})
		if err != nil {
			return 0, err
		}
		return gone, nil
	})
	return gone, err
}

// DropHeld deletes the held messages whose own last day is over, and says how many went.
// One without is PurgeHeldOlderThan's, and only such a one is.
func (s *Store) DropHeld(now time.Time) (int, error) {
	n, err := s.inPieces(func() (int, error) {
		return dbconn.Changed(s.conn().Exec("DELETE FROM submissions WHERE rowid IN "+
			"(SELECT rowid FROM submissions WHERE is_held = ? AND held_until <> '' AND held_until < ? LIMIT ?)",
			stateHeld, dbconn.Timestamp(now), Piece))
	})
	if err != nil {
		return n, fmt.Errorf("drop held: %w", err)
	}
	return n, nil
}

// toInbox puts a message of the state from in the inbox, and reads it. One that was never
// in the inbox gets the runs of the steps that are on now, in this write. One that somebody
// marked as spam was there before: only what waited then takes up again.
func toInbox(tx *sql.Tx, id string, from int) (Submission, error) {
	was, err := scanHeld(tx.QueryRow("SELECT "+heldColumns+" FROM submissions WHERE id = ? AND is_held = ?", id, from))
	if err != nil {
		return Submission{}, err
	}
	// Only one that was let in before has runs.
	var ran bool
	if err = takeUpRuns(tx, id); err == nil {
		err = tx.QueryRow("SELECT EXISTS (SELECT 1 FROM runs WHERE submission_id = ?)", id).Scan(&ran)
	}
	// One that was marked before it ever had a run is told as one that was never in the inbox.
	if err == nil && !ran {
		// What a version from before the steps still had to tell is named by two columns.
		err = addRuns(tx, was.FormID, id, !was.Notified, was.ChatOwed || !was.Notified && !was.ChatTold)
	}
	if err != nil {
		return Submission{}, err
	}
	return scanHeld(tx.QueryRow(
		"UPDATE submissions SET is_held = ?, read = 0, held_at = '', held_until = '', unread_text = 0, waits_until = '' "+
			// One that nobody was told of is now to be told of.
			", chat_notice = CASE WHEN notified = 0 AND chat_notice = 0 THEN ? ELSE chat_notice END "+
			"WHERE id = ? AND is_held = ? RETURNING "+heldColumns,
		stateInbox, chatOwed, id, from))
}

// toList puts a sign-up that waits on its waitlist, and reads it as the list has it.
func toList(tx *sql.Tx, waitlistID, id string) (WaitlistEntry, error) {
	if _, err := tx.Exec("UPDATE waitlist_entries SET waits_until = '', confirm_owed = 1 WHERE id = ?", id); err != nil {
		return WaitlistEntry{}, err
	}
	return listed(tx, waitlistID, id)
}

// listed is one sign-up that is on its waitlist, with its position.
func listed(tx *sql.Tx, waitlistID, id string) (WaitlistEntry, error) {
	entries, err := scanEntries(tx, entrySelectWithPosition+" AND e.id = ?", waitlistID, id)
	if err != nil {
		return WaitlistEntry{}, err
	}
	if len(entries) != 1 {
		return WaitlistEntry{}, fmt.Errorf("sign-up %s: %w", id, ErrNotFound)
	}
	return entries[0], nil
}
