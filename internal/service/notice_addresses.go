package service

// The addresses outside of an organization that its forms write to. One gets the new messages
// only after it said yes, by the button of a link that was sent there.

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sender"
)

// Written is the one address that a form's address names, as the sender of an email reads it,
// in small letters: what is kept of it and compared. ok is false for what no email goes to.
func Written(typed string) (key string, ok bool) {
	_, address, err := sender.ReadAddress(typed)
	if err != nil {
		return "", false
	}
	return strings.ToLower(sender.WithoutDot(address)), true
}

// NoticeAddress is how an address stands with an organization.
type NoticeAddress struct {
	Own     bool      // of a member, now or from before: nothing is asked
	SaidYes time.Time // zero where nobody said yes
	LinkOut bool      // a link is out that still works
}

// Needs says whether a yes is still needed.
func (a NoticeAddress) Needs() bool { return !a.Own && a.SaidYes.IsZero() }

const ofTheOrganization = `SELECT EXISTS (
    SELECT 1 FROM members m JOIN users u ON u.id = m.user_id
        WHERE m.organization_id = ?1 AND u.username = ?2 COLLATE NOCASE
    UNION ALL
    SELECT 1 FROM former_emails f JOIN members m ON m.organization_id = f.organization_id AND m.user_id = f.user_id
        WHERE f.organization_id = ?1 AND f.email = ?2 COLLATE NOCASE)`

// NoticeAddress says how an address, as Written gives it, stands with an organization.
func (m *Main) NoticeAddress(organization, key string) (a NoticeAddress, err error) {
	if err := m.db.QueryRow(ofTheOrganization, organization, key).Scan(&a.Own); err != nil {
		return a, failed("is an address of the organization", err)
	}
	if a.Own {
		return a, nil
	}
	a, err = noticeRow(m.db.QueryRow, organization, key, m.now())
	if err != nil {
		return a, failed("read a notice address", err)
	}
	return a, nil
}

func noticeRow(row func(query string, args ...any) *sql.Row, organization, key string, now time.Time) (a NoticeAddress, err error) {
	var said sql.NullTime
	err = row("SELECT said_yes, COALESCE(link_hash <> '' AND until > ?, 0) FROM notice_addresses WHERE organization_id = ? AND email = ?",
		dbconn.Timestamp(now), organization, key).Scan(&said, &a.LinkOut)
	if errors.Is(err, sql.ErrNoRows) {
		return a, nil
	}
	a.SaidYes = said.Time
	return a, err
}

// NoticeLink is a link that was just kept and has still to be sent.
type NoticeLink struct {
	Secret string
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
// before. With again false none is made while one is out. take is asked in the same write,
// once a link is due, for one of the emails that the address gets; back gives it back where
// the link is not kept.
func (m *Main) NewNoticeLink(organization, key string, until time.Time, again bool, take func() (back func(), ok bool)) (link NoticeLink, err error) {
	raw, hash, err := access.NewLink()
	if err != nil {
		return link, failed("make a notice link", err)
	}
	var wasHash sql.NullString
	var wasUntil sql.NullTime
	back := func() {}
	err = m.write(func(tx *sql.Tx) error {
		a := NoticeAddress{}
		if err := tx.QueryRow(ofTheOrganization, organization, key).Scan(&a.Own); err != nil {
			return err
		}
		if !a.Own {
			if a, err = noticeRow(tx.QueryRow, organization, key, m.now()); err != nil {
				return err
			}
		}
		if !a.Needs() || a.LinkOut && !again {
			return ErrNoLinkDue
		}
		err := tx.QueryRow("SELECT link_hash, until FROM notice_addresses WHERE organization_id = ? AND email = ?",
			organization, key).Scan(&wasHash, &wasUntil)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		taken, ok := take()
		if !ok {
			return ErrNoMoreLinks
		}
		back = taken
		_, err = tx.Exec("INSERT INTO notice_addresses (organization_id, email, link_hash, until) VALUES (?, ?, ?, ?) "+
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
	link.Undo = func() error {
		var beforeUntil any
		if wasUntil.Valid {
			beforeUntil = dbconn.Timestamp(wasUntil.Time)
		}
		// Only while it is still the newest.
		if _, err := m.db.Exec("UPDATE notice_addresses SET link_hash = ?, until = ? WHERE organization_id = ? AND email = ? AND link_hash = ?",
			wasHash, beforeUntil, organization, key, hash); err != nil {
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
	err = m.db.QueryRow("UPDATE notice_addresses SET said_yes = ?, link_hash = NULL, until = NULL "+
		"WHERE link_hash = ? AND until > ? RETURNING organization_id, email", now, access.LinkHash(raw), now).Scan(&organization, &email)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrNotFound
	}
	if err != nil {
		return "", "", failed("say yes to notices", err)
	}
	return organization, email, nil
}
