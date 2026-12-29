package service

// The addresses outside of an organization that its forms write to. One gets the new messages
// only after it said yes, by the button of a link that was sent there.

import (
	"database/sql"
	"errors"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sender"
)

// Written is the one address that a form's address names, as the sender of an email reads it,
// folded by sender.Folded: what is kept of it and compared. ok is false for what no email goes to.
func Written(typed string) (key string, ok bool) {
	_, address, err := sender.ReadAddress(typed)
	if err != nil {
		return "", false
	}
	return sender.Folded(sender.WithoutDot(address)), true
}

// NoticeAddress is how an address stands with an organization.
type NoticeAddress struct {
	Own     bool      // of a member, now or from before: nothing is asked
	SaidYes time.Time // zero where nobody said yes
	SaidNo  bool      // somebody there said no, and nobody yes since: no link goes by itself
	LinkOut bool      // a link is out that still works
}

// Gets says whether the address gets a message that came then: one of a member gets each,
// another those that came once it said yes.
func (a NoticeAddress) Gets(came time.Time) bool {
	return a.Own || !a.SaidYes.IsZero() && !came.Before(a.SaidYes)
}

// Needs says whether a yes is still needed.
func (a NoticeAddress) Needs() bool { return !a.Own && a.SaidYes.IsZero() }

const ofTheOrganization = `SELECT EXISTS (
    SELECT 1 FROM members m JOIN users u ON u.id = m.user_id
        WHERE m.organization_id = ?1 AND u.username = ?2 COLLATE NOCASE
    UNION ALL
    SELECT 1 FROM former_emails f JOIN members m ON m.organization_id = f.organization_id AND m.user_id = f.user_id
        WHERE f.organization_id = ?1 AND f.email = ?2 COLLATE NOCASE
        -- but one that somebody else has by now, who is no member and has shown that the
        -- address is theirs: a sign-up that waits showed nothing
        AND NOT EXISTS (SELECT 1 FROM users u WHERE u.username = ?2 COLLATE NOCASE AND u.waits = 0
            AND u.id NOT IN (SELECT user_id FROM members WHERE organization_id = ?1)))`

// NoticeAddress says how an address, as Written gives it, stands with an organization.
func (m *Main) NoticeAddress(organization, key string) (a NoticeAddress, err error) {
	if err := m.db.QueryRow(ofTheOrganization, organization, key).Scan(&a.Own); err != nil {
		return a, failed("is an address of the organization", err)
	}
	if a.Own {
		return a, nil
	}
	a, _, err = noticeRow(m.db.QueryRow, organization, key, m.now())
	if err != nil {
		return a, failed("read a notice address", err)
	}
	return a, nil
}

// keptLink is the newest link as its row has it.
type keptLink struct {
	hash  sql.NullString
	until sql.NullTime
}

// noticeRow reads the row of an address. A link is out that still works and was handed over,
// or may have been.
func noticeRow(row func(query string, args ...any) *sql.Row, organization, key string, now time.Time) (a NoticeAddress, link keptLink, err error) {
	var said, no sql.NullTime
	var sent sql.NullString // the hash of the link that was handed over
	err = row("SELECT said_yes, link_hash, until, sent_hash, said_no FROM notice_addresses WHERE organization_id = ? AND email = ?",
		organization, key).Scan(&said, &link.hash, &link.until, &sent, &no)
	if errors.Is(err, sql.ErrNoRows) {
		return a, keptLink{}, nil
	}
	a.SaidYes, a.SaidNo, a.LinkOut = said.Time, no.Valid, link.hash.String != "" && link.hash == sent && link.until.Time.After(now)
	return a, link, err
}

// NoticeLink is a link that was just kept and has still to be sent.
type NoticeLink struct {
	Secret string
	// Sent notes that it was handed over, or may have been.
	Sent func() error
	// Undo puts back what was there, for a link that surely was not sent.
	Undo func() error
}

// ErrNoLinkDue is what NewNoticeLink answers where none is to be sent: the address needs no
// yes, or a link is out and no other was asked for. ErrNoMoreLinks is its answer where the
// address got its emails for now.
var (
	ErrNoLinkDue   = errors.New("no link is due")
	ErrNoMoreLinks = errors.New("no more emails go to this address now")
)

// NewNoticeLink keeps a new link for an address, as Written gives it, in place of the one
// before. With again false none is made while one is out, or after a no. take is asked in the same write,
// once a link is due, for one of the emails that the address gets; back gives it back where
// the link is not kept.
func (m *Main) NewNoticeLink(organization, key string, until time.Time, again bool, take func() (back func(), ok bool)) (link NoticeLink, err error) {
	raw, hash, err := access.NewLink()
	if err != nil {
		return link, failed("make a notice link", err)
	}
	var was keptLink
	back := func() {}
	err = m.write(func(tx *sql.Tx) error {
		if err := stays(tx, organization); err != nil {
			return err
		}
		a := NoticeAddress{}
		if err := tx.QueryRow(ofTheOrganization, organization, key).Scan(&a.Own); err != nil {
			return err
		}
		if !a.Own {
			if a, was, err = noticeRow(tx.QueryRow, organization, key, m.now()); err != nil {
				return err
			}
		}
		// After a no only the button asks.
		if !a.Needs() || (a.LinkOut || a.SaidNo) && !again {
			return ErrNoLinkDue
		}
		taken, ok := take()
		if !ok {
			return ErrNoMoreLinks
		}
		back = taken
		_, err := tx.Exec("INSERT INTO notice_addresses (organization_id, email, link_hash, until) VALUES (?, ?, ?, ?) "+
			"ON CONFLICT (organization_id, email) DO UPDATE SET link_hash = excluded.link_hash, until = excluded.until",
			organization, key, hash, dbconn.Timestamp(until))
		return err
	})
	switch {
	case errors.Is(err, ErrNoLinkDue), errors.Is(err, ErrNoMoreLinks):
		return link, err
	case err != nil:
		back()
		return link, failed("keep a notice link", err)
	}
	link.Secret = raw
	link.Sent = func() error {
		// Noted also where a newer one was kept meanwhile, which may yet be refused and give its
		// place back; but never over the note of the newest.
		if _, err := m.db.Exec("UPDATE notice_addresses SET sent_hash = ? WHERE organization_id = ? AND email = ? "+
			"AND (link_hash = ? OR link_hash IS NOT sent_hash)", hash, organization, key, hash); err != nil {
			return failed("note a notice link as sent", err)
		}
		return nil
	}
	link.Undo = func() error {
		var beforeUntil any
		if was.until.Valid {
			beforeUntil = dbconn.Timestamp(was.until.Time)
		}
		// Only while it is still the newest.
		if _, err := m.db.Exec("UPDATE notice_addresses SET link_hash = ?, until = ? WHERE organization_id = ? AND email = ? AND link_hash = ?",
			was.hash, beforeUntil, organization, key, hash); err != nil {
			return failed("take back a notice link", err)
		}
		return nil
	}
	return link, nil
}

// NoticeQuestion is what the newest link of an address asks.
type NoticeQuestion struct {
	Organization, Email string
	Over                bool // its time is over
}

// LookAtNoticeLink says what a link asks. ErrNotFound is one that was used, replaced or never was.
func (m *Main) LookAtNoticeLink(raw string) (q NoticeQuestion, err error) {
	err = m.db.QueryRow("SELECT organization_id, email, until <= ? FROM notice_addresses WHERE link_hash = ?",
		dbconn.Timestamp(m.now()), access.LinkHash(raw)).Scan(&q.Organization, &q.Email, &q.Over)
	if errors.Is(err, sql.ErrNoRows) {
		return q, ErrNotFound
	}
	if err != nil {
		return q, failed("look at a notice link", err)
	}
	return q, nil
}

// SayYes notes the yes of the address of a link that still works, which then works no more.
func (m *Main) SayYes(raw string) (organization, email string, err error) {
	now := dbconn.Timestamp(m.now())
	err = m.write(func(tx *sql.Tx) error {
		return tx.QueryRow("UPDATE notice_addresses SET said_yes = ?, said_no = NULL, link_hash = NULL, until = NULL, sent_hash = NULL "+
			"WHERE link_hash = ? AND until > ? RETURNING organization_id, email", now, access.LinkHash(raw), now).Scan(&organization, &email)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrNotFound
	}
	if err != nil {
		return "", "", failed("say yes to notices", err)
	}
	return organization, email, nil
}
