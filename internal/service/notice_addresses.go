package service

// The addresses outside of an organization that its forms write to. One gets the new messages
// only after it said yes, by the button of a link that was sent there.

import (
	"database/sql"
	"encoding/json"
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
	// AskAgain is when an address that said no may be asked once more, and zero where that is
	// now. NeverAgain says that it had its three links since and is not asked any more.
	AskAgain   time.Time
	NeverAgain bool
}

// Gets says whether the address gets a message that came then: one of a member gets each,
// another those that came once it said yes.
func (a NoticeAddress) Gets(came time.Time) bool {
	return a.Own || !a.SaidYes.IsZero() && !came.Before(a.SaidYes)
}

// Needs says whether a yes is still needed.
func (a NoticeAddress) Needs() bool { return !a.Own && a.SaidYes.IsZero() }

// ownedBy is SQL that says whether address, itself SQL, is one of the organization ?1: that of
// a member, now or from before.
func ownedBy(address string) string {
	return `EXISTS (
    SELECT 1 FROM members m JOIN users u ON u.id = m.user_id
        WHERE m.organization_id = ?1 AND u.username = ` + address + ` COLLATE NOCASE
    UNION ALL
    SELECT 1 FROM former_emails f JOIN members m ON m.organization_id = f.organization_id AND m.user_id = f.user_id
        WHERE f.organization_id = ?1 AND f.email = ` + address + ` COLLATE NOCASE
        -- but one that somebody else has by now, who is no member and has shown that the
        -- address is theirs: a sign-up that waits showed nothing
        AND NOT EXISTS (SELECT 1 FROM users u WHERE u.username = ` + address + ` COLLATE NOCASE AND u.waits = 0
            AND u.id NOT IN (SELECT user_id FROM members WHERE organization_id = ?1)))`
}

var ofTheOrganization = "SELECT " + ownedBy("?2")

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

// NoticeAddresses is NoticeAddress of each of these, as Written gives them, by one question.
// One of which nothing is kept is not in it.
func (m *Main) NoticeAddresses(organization string, keys []string) (map[string]NoticeAddress, error) {
	asked, err := json.Marshal(keys)
	if err != nil {
		return nil, failed("read notice addresses", err)
	}
	now := m.now()
	type one struct {
		key    string
		stands NoticeAddress
	}
	out := map[string]NoticeAddress{}
	err = dbconn.Each(m.db, func(row dbconn.RowScanner) (o one, err error) {
		var own bool
		o.stands, _, err = scanNotice(row.Scan, now, &o.key, &own)
		if own { // as NoticeAddress says it: what they answered counts for nothing here
			o.stands = NoticeAddress{Own: true}
		}
		return o, err
	}, func(o one) error {
		out[o.key] = o.stands
		return nil
	}, "SELECT n.email, "+ownedBy("n.email")+", "+noticeColumns+" FROM json_each(?2) asked "+
		"CROSS JOIN notice_addresses n ON n.organization_id = ?1 AND n.email = asked.value", organization, string(asked))
	if err != nil {
		return nil, failed("read notice addresses", err)
	}
	return out, nil
}

// How often an address that said no is asked: the time between two links, and how many in all.
const (
	betweenAsking = 24 * time.Hour
	askedAfterNo  = 3
)

// keptLink is the newest link as its row has it, and the links counted since the no.
type keptLink struct {
	hash  sql.NullString
	until sql.NullTime
	asked int
	at    sql.NullTime // when the last of those was
}

// noticeColumns are what scanNotice reads of a row.
const noticeColumns = "said_yes, link_hash, until, sent_hash, said_no, asked_since_no, asked_at"

// scanNotice reads a row of an address, after what stands before those columns. A link is out
// that still works and was handed over, or may have been. No row is an address of which nothing
// is kept.
func scanNotice(scan func(into ...any) error, now time.Time, before ...any) (a NoticeAddress, link keptLink, err error) {
	var said, no sql.NullTime
	var sent sql.NullString // the hash of the link that was handed over
	err = scan(append(before, &said, &link.hash, &link.until, &sent, &no, &link.asked, &link.at)...)
	if errors.Is(err, sql.ErrNoRows) {
		return a, keptLink{}, nil
	}
	a.SaidYes, a.SaidNo, a.LinkOut = said.Time, no.Valid, link.hash.String != "" && link.hash == sent && link.until.Time.After(now)
	a.NeverAgain = a.SaidNo && link.asked >= askedAfterNo
	if again := link.at.Time.Add(betweenAsking); a.SaidNo && !a.NeverAgain && link.at.Valid && again.After(now) {
		a.AskAgain = again
	}
	return a, link, err
}

// noticeRow reads the row of an address.
func noticeRow(row func(query string, args ...any) *sql.Row, organization, key string, now time.Time) (a NoticeAddress, link keptLink, err error) {
	return scanNotice(row("SELECT "+noticeColumns+" FROM notice_addresses WHERE organization_id = ? AND email = ?",
		organization, key).Scan, now)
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
	// ErrNotAskedNow is its answer to the button where the address said no and had a link in the
	// last 24 hours, or three since. NoticeAddress says which.
	ErrNotAskedNow = errors.New("this address said no, and is not asked now")
)

// NewNoticeLink keeps a new link for an address, as Written gives it, in place of the one
// before. With again false none is made while one is out, or after a no. take is asked in the same write,
// once a link is due, for one of the emails that the address gets; back gives it back where
// the link is not kept. A link after a no is counted in that write, so that of two at one moment
// the second finds it, and one whose sending is never heard of stays counted.
func (m *Main) NewNoticeLink(organization, key string, until time.Time, again bool, take func() (back func(), ok bool)) (link NoticeLink, err error) {
	raw, hash, err := access.NewLink()
	if err != nil {
		return link, failed("make a notice link", err)
	}
	var was keptLink
	var counted any // the moment noted, where this link was counted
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
		if a.NeverAgain || !a.AskAgain.IsZero() {
			return ErrNotAskedNow
		}
		taken, ok := take()
		if !ok {
			return ErrNoMoreLinks
		}
		back = taken
		_, err := tx.Exec("INSERT INTO notice_addresses (organization_id, email, link_hash, until) VALUES (?, ?, ?, ?) "+
			"ON CONFLICT (organization_id, email) DO UPDATE SET link_hash = excluded.link_hash, until = excluded.until",
			organization, key, hash, dbconn.Timestamp(until))
		if err != nil || !a.SaidNo {
			return err
		}
		counted = dbconn.Timestamp(m.now())
		_, err = tx.Exec("UPDATE notice_addresses SET asked_since_no = ?, asked_at = ? WHERE organization_id = ? AND email = ?",
			was.asked+1, counted, organization, key)
		return err
	})
	switch {
	case errors.Is(err, ErrNoLinkDue), errors.Is(err, ErrNotAskedNow), errors.Is(err, ErrNoMoreLinks):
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
		moment := func(t sql.NullTime) any {
			if !t.Valid {
				return nil
			}
			return dbconn.Timestamp(t.Time)
		}
		err := m.write(func(tx *sql.Tx) error {
			// Only while it is still the newest. A no has ended it, and brings none back.
			if _, err := tx.Exec("UPDATE notice_addresses SET link_hash = ?, until = ? WHERE organization_id = ? AND email = ? AND link_hash = ?",
				was.hash, moment(was.until), organization, key, hash); err != nil || counted == nil {
				return err
			}
			// Its count goes back also then, but not over that of a later link or of a yes.
			_, err := tx.Exec("UPDATE notice_addresses SET asked_since_no = ?, asked_at = ? WHERE organization_id = ? AND email = ? "+
				"AND asked_since_no = ? AND asked_at = ?", was.asked, moment(was.at), organization, key, was.asked+1, counted)
			return err
		})
		if err != nil {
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
	NeverAgain          bool // no other goes there: the address said no, and had its three links since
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
		return tx.QueryRow("UPDATE notice_addresses SET said_yes = ?, said_no = NULL, asked_since_no = 0, asked_at = NULL, "+
			"link_hash = NULL, until = NULL, sent_hash = NULL "+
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
