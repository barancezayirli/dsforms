package service

// The deletions that the agent of whoever runs the service asks for (T68 of phase 6). The agent notes a
// question, and nothing else happens. A person answers it, once: the yes is one write with the first step
// of the deletion, the note of whom to tell and the line of the log.

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/google/uuid"
)

// Asked is a deletion that the owner's agent has asked for, and that a person answers. About is the id
// of the organization or the account.
type Asked struct {
	ID, What, About, Reason string
	At, Until               time.Time
	Answered                string // DidDelete or DidKeep, "" while nobody has
}

// ReasonMark is what stands for the reason on a page that shows it: a yes counts only for the reason that was
// read.
func (q Asked) ReasonMark() string {
	sum := sha256.Sum256([]byte(q.Reason))
	return hex.EncodeToString(sum[:])
}

// What can be asked for.
const (
	AskOrganization = "organization"
	AskAccount      = "account"
)

// What the log says of a question, and also the answer that is noted with it.
const (
	DidAskDelete = "ask to delete"
	DidDelete    = "delete"
	DidKeep      = "keep"
)

// questionOpen is how long a question can be answered.
const questionOpen = 24 * time.Hour

var (
	// ErrNotAskable is that a deletion can't be asked for.
	ErrNotAskable = errors.New("that can't be asked for: name \"organization\" or \"account\" with its id; the account that runs the service is never deleted this way")
	// ErrAnswered and ErrTooLate are a question that is closed, ErrGone one whose subject is not there any more.
	ErrAnswered = errors.New("the question is answered already")
	ErrTooLate  = errors.New("the question is older than a day")
	ErrGone     = errors.New("what was asked about is not there any more")
	// ErrReasonChanged is a yes to another reason than the question has by now.
	ErrReasonChanged = errors.New("the reason was changed since it was read")
)

var noQuestion = missing("no such question")

// mostFirst is how many organizations are named that go before an account.
const mostFirst = 10

// OnlyOwnerError is ErrLastOwner with what has to be deleted, or get another owner, before the account: the
// first of those by name, and how many more there are. One that is being deleted is none of them.
type OnlyOwnerError struct {
	First []Organization // the id and the name of each
	More  int
}

func (*OnlyOwnerError) Error() string { return "they are the only owner of an organization" }
func (*OnlyOwnerError) Unwrap() error { return ErrLastOwner }

// onlyOwner is what an account can't be asked for, nil where nothing stands in the way.
func onlyOwner(tx *sql.Tx, account string) (*OnlyOwnerError, error) {
	var all int
	first, err := dbconn.All(tx, func(sc dbconn.RowScanner) (o Organization, err error) { return o, sc.Scan(&o.ID, &o.Name, &all) },
		"SELECT o.id, o.name, COUNT(*) OVER () FROM organizations o WHERE o.leaving_at IS NULL AND "+theirsAlone+
			" ORDER BY o.name COLLATE NOCASE, o.id LIMIT ?2", account, mostFirst)
	if err != nil || len(first) == 0 {
		return nil, err
	}
	return &OnlyOwnerError{First: first, More: all - len(first)}, nil
}

// there is the query of whether something of this kind can be deleted, and is there.
var there = map[string]string{
	AskOrganization: "SELECT EXISTS (SELECT 1 FROM organizations WHERE id = ? AND leaving_at IS NULL)",
	AskAccount:      "SELECT EXISTS (SELECT 1 FROM users WHERE id = ?)",
}

// AskDeletion notes that somebody's agent asks for a deletion, and gives the question. Nothing is deleted by
// it. Asked again while it is open it is the same question with the newer reason, and its time is not longer.
// What it refuses has its line in the log too: ErrNotFound, ErrNotAskable, what ReasonToTell says, or an
// *OnlyOwnerError for the account of an only owner.
func (m *Main) AskDeletion(what, about, reason string, by By) (q Asked, err error) {
	why, told := ReasonToTell(reason)
	var no error // why nothing is asked for, which is in the log too
	err = m.write(func(tx *sql.Tx) error {
		now := m.now().UTC().Truncate(time.Second)
		end, subject := EndDone, "" // the log names only what is there
		no = nil
		switch query, known := there[what]; {
		case !known || about == "":
			end, no = EndRefused, ErrNotAskable
		default:
			var is bool
			if err := tx.QueryRow(query, about).Scan(&is); err != nil {
				return err
			}
			switch {
			case !is:
				end, no = EndNotThere, missing("no such organization or account")
			case what == AskAccount && about == by.Person:
				subject, end, no = about, EndRefused, ErrNotAskable
			case told != nil:
				subject, end, no = about, EndRefused, told
			default:
				subject = about
				if what == AskAccount {
					first, err := onlyOwner(tx, about)
					if err != nil {
						return err
					}
					if first != nil {
						end, no = EndRefused, first
					}
				}
			}
		}
		if end == EndDone {
			q = Asked{ID: uuid.NewString(), What: what, About: about, Reason: why, At: now, Until: now.Add(questionOpen)}
			err := tx.QueryRow("SELECT id, asked_at, until FROM deletions_asked WHERE about = ? AND what = ? AND answered = '' AND reason <> '' AND until > ? AND until <= ?",
				about, what, dbconn.Timestamp(now), dbconn.Timestamp(now.Add(questionOpen))).Scan(&q.ID, &q.At, &q.Until)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				_, err = tx.Exec("INSERT INTO deletions_asked (id, what, about, reason, person, agent, asked_at, until) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
					q.ID, what, about, why, by.Person, by.Agent, dbconn.Timestamp(q.At), dbconn.Timestamp(q.Until))
			case err == nil:
				q.At, q.Until = q.At.UTC(), q.Until.UTC()
				_, err = tx.Exec("UPDATE deletions_asked SET reason = ?, person = ?, agent = ? WHERE id = ?", why, by.Person, by.Agent, q.ID)
			}
			if err != nil {
				return err
			}
		}
		_, err := logLine(tx, now, by, DidAskDelete, subject, end)
		return err
	})
	switch {
	case err != nil:
		return Asked{}, failed("ask for a deletion", err)
	case no != nil:
		return Asked{}, no
	}
	return q, nil
}

// Question is the deletion that was asked for under this id, ErrNotFound where there never was one. With
// ErrAnswered, ErrTooLate or ErrGone it can't be answered any more.
func (m *Main) Question(id string) (Asked, error) {
	q, err := m.openQuestion(m.db.QueryRow, id)
	if err != nil {
		err = fmt.Errorf("read a question of a deletion: %w", err)
	}
	return q, err
}

// openQuestion is Question, read by ask.
func (m *Main) openQuestion(ask func(string, ...any) *sql.Row, id string) (q Asked, err error) {
	err = ask("SELECT id, what, about, reason, asked_at, until, answered FROM deletions_asked WHERE id = ?", id).
		Scan(&q.ID, &q.What, &q.About, &q.Reason, &q.At, &q.Until, &q.Answered)
	if errors.Is(err, sql.ErrNoRows) {
		return Asked{}, noQuestion
	}
	if err != nil {
		return Asked{}, err
	}
	q.At, q.Until = q.At.UTC(), q.Until.UTC()
	// One that would be open for longer than a day was asked for by a clock that was ahead.
	switch left := q.Until.Sub(m.now()); {
	case q.Answered != "":
		return q, ErrAnswered
	case left <= 0 || left > questionOpen:
		return q, ErrTooLate
	}
	var is bool
	if err := ask(there[q.What], q.About).Scan(&is); err != nil {
		return q, err
	}
	switch {
	case !is:
		return q, ErrGone
	case q.Reason == "": // let go of, as its day seemed over
		return q, ErrTooLate
	}
	return q, nil
}

// answer closes a question, and writes the line of it. The reason goes: whom it is told has it by then.
func (m *Main) answer(tx *sql.Tx, q Asked, with string, by By) error {
	now := m.now()
	if _, err := tx.Exec("UPDATE deletions_asked SET answered = ?, answered_at = ?, reason = '' WHERE id = ?", with, dbconn.Timestamp(now), q.ID); err != nil {
		return err
	}
	_, err := logLine(tx, now, by, with, q.About, EndDone)
	return err
}

// KeepAsked ends a question with a no: nothing is deleted, and it can't be answered again.
func (m *Main) KeepAsked(id string, by By) error {
	err := m.write(func(tx *sql.Tx) error {
		q, err := m.openQuestion(tx.QueryRow, id)
		if err != nil {
			return err
		}
		return m.answer(tx, q, DidKeep, by)
	})
	if err != nil {
		return failed("keep what was to be deleted", err)
	}
	return nil
}

// DeleteAsked is the yes: the first step of the deletion, as DeleteOrganization and DeleteAccount do it, with
// those who are to be told and the line of the log, in one write. An organization that pays for something that
// goes on stays unless it is suspended (ErrPaidFor), and the account of an only owner stays (ErrLastOwner).
// read is the mark of the reason that whoever says it has read (ErrReasonChanged). Nobody deletes their own
// account this way (ErrNotAskable). Whoever calls it goes on with the deletion as after those two.
func (m *Main) DeleteAsked(id, read string, by By) error {
	asked, err := m.Question(id)
	if err != nil {
		return err
	}
	var account access.User
	if asked.What == AskAccount {
		// ErrNotFound is for the write to say, as ErrGone.
		if account, err = m.GetUserByID(asked.About); err != nil && !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("delete what was asked for: %w", err)
		}
	}
	var moved planStep
	err = m.write(func(tx *sql.Tx) error {
		q, err := m.openQuestion(tx.QueryRow, id)
		if err != nil {
			return err
		}
		switch {
		case q.ReasonMark() != read:
			return ErrReasonChanged
		case q.What == AskAccount && q.About == by.Person:
			return ErrNotAskable
		}
		at := dbconn.Timestamp(m.now())
		if q.What == AskAccount {
			if err := deleteAccount(tx, account); err != nil {
				return err
			}
			// After the deletion, which ends every note of their address.
			if _, err := tx.Exec("INSERT INTO deletion_letters (asked, user_id, email, name, reason, at) VALUES (?, ?, ?, '', ?, ?)",
				q.ID, account.ID, account.Username, q.Reason, at); err != nil {
				return err
			}
			return m.answer(tx, q, DidDelete, by)
		}
		var name string
		var suspended bool
		if err := tx.QueryRow("SELECT name, suspended_at IS NOT NULL FROM organizations WHERE id = ?", q.About).Scan(&name, &suspended); err != nil {
			return err
		}
		stands, err := m.standingBy(tx.QueryRow, q.About)
		if err != nil {
			return err
		}
		if stands.GoesOn() && !suspended {
			return ErrPaidFor
		}
		if _, err := tx.Exec("INSERT INTO deletion_letters (asked, user_id, email, name, reason, at) "+
			"SELECT ?, u.id, u.username, ?, ?, ? FROM members f JOIN users u ON u.id = f.user_id WHERE f.organization_id = ? AND f.role = ?",
			q.ID, name, q.Reason, at, q.About, Owner); err != nil {
			return err
		}
		if moved, err = m.removeOrganization(tx, q.About); err != nil {
			return err
		}
		return m.answer(tx, q, DidDelete, by)
	})
	if err != nil {
		return failed("delete what was asked for", err)
	}
	m.stepped(moved.step, moved.number, moved.plan)
	return nil
}

// Letter is an email that somebody is still to get of a deletion that was asked for. Name is that of the
// organization, "" where it was their account that went.
type Letter struct {
	Row                 int64
	Asked, UserID       string
	Email, Name, Reason string
	At                  time.Time
}

// Mark is the name under which it is noted that the email went. No other email ever has it: a row's number
// is used again, and the question's id is not.
func (l Letter) Mark() string { return "deletion/" + l.Asked + "/" + strconv.FormatInt(l.Row, 10) }

// mostLetters is how many are listed at once. What is left comes with the next look.
const mostLetters = 1000

// LettersOfDeletions are those that are still to go, the oldest first.
func (m *Main) LettersOfDeletions() ([]Letter, error) {
	out, err := dbconn.All(m.db, func(sc dbconn.RowScanner) (l Letter, err error) {
		err = sc.Scan(&l.Row, &l.Asked, &l.UserID, &l.Email, &l.Name, &l.Reason, &l.At)
		l.At = l.At.UTC()
		return l, err
	}, "SELECT id, asked, user_id, email, name, reason, at FROM deletion_letters ORDER BY at, id LIMIT ?", mostLetters)
	if err != nil {
		return nil, fmt.Errorf("list whom to tell of a deletion: %w", err)
	}
	return out, nil
}

// LetterSent removes one that went, and with it the name, the address and the reason.
func (m *Main) LetterSent(l Letter) error {
	err := m.write(func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM deletion_letters WHERE asked = ? AND user_id = ?", l.Asked, l.UserID); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM stripe_warnings WHERE trouble = ?", l.Mark()+"/sending")
		return err
	})
	if err != nil {
		return failed("note that an email of a deletion went", err)
	}
	return nil
}

// LetterDays is for how many days an email of a deletion is tried, as the privacy page says.
const LetterDays = 30

const lettersKept = LetterDays * 24 * time.Hour

// LetGoOfQuestions removes the reasons of questions that nobody answers any more, and the emails that could
// not be sent for too long.
func (m *Main) LetGoOfQuestions() error {
	err := m.write(func(tx *sql.Tx) error {
		now := m.now()
		if _, err := tx.Exec("UPDATE deletions_asked SET reason = '' WHERE reason <> '' AND until <= ?", dbconn.Timestamp(now)); err != nil {
			return err
		}
		// One that a clock dated ahead counts from now on, so that it is kept no longer than any.
		if _, err := tx.Exec("UPDATE deletion_letters SET at = ? WHERE at > ?", dbconn.Timestamp(now), dbconn.Timestamp(now)); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM deletion_letters WHERE at < ?", dbconn.Timestamp(now.Add(-lettersKept)))
		return err
	})
	if err != nil {
		return failed("let go of old questions", err)
	}
	return nil
}
