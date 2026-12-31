package service

// The link by which an address outside of an organization ends the emails about its messages
// (ACT-R22, design/phase-4-after-a-submit.md E41). It is in the foot of each of those emails,
// one for an address in an organization, and does nothing but say no.

import (
	"database/sql"
	"errors"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
)

// NoticeEnd is what such a link stands for.
type NoticeEnd struct {
	Organization, Email string
	Own                 bool // of a member by now: the link changes nothing
	Ended               bool // somebody there said no, and nobody yes since
}

// yesStands is the row of an address that messages go to by its own yes, in an organization
// that stays.
const yesStands = ` organization_id = ?1 AND email = ?2 AND said_yes IS NOT NULL
    AND EXISTS (SELECT 1 FROM organizations WHERE id = ?1 AND leaving_at IS NULL)`

// NoticeEndKey is the key of the link of an address, as Written gives it. The first call makes
// it, and each one after it gives the same. An address that no message goes to by its own yes
// has none: ErrNotFound.
func (m *Main) NoticeEndKey(organization, key string) (string, error) {
	var own bool
	var has sql.NullString
	err := m.db.QueryRow(ofTheOrganization, organization, key).Scan(&own)
	if err == nil && !own {
		err = m.db.QueryRow("SELECT end_key FROM notice_addresses WHERE"+yesStands, organization, key).Scan(&has)
	}
	switch {
	case own, errors.Is(err, sql.ErrNoRows):
		return "", ErrNotFound
	case err != nil:
		return "", failed("read the link that ends the emails", err)
	case has.Valid:
		return has.String, nil
	}
	raw, _, err := access.NewLink()
	if err != nil {
		return "", failed("make the link that ends the emails", err)
	}
	// Of two that make one at a moment the second is given the first's.
	err = m.write(func(tx *sql.Tx) error {
		return tx.QueryRow("UPDATE notice_addresses SET end_key = coalesce(end_key, ?3) WHERE"+yesStands+" RETURNING end_key",
			organization, key, raw).Scan(&raw)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", failed("keep the link that ends the emails", err)
	}
	return raw, nil
}

// noticeEnd reads what a link stands for.
func noticeEnd(row func(query string, args ...any) *sql.Row, raw string) (end NoticeEnd, err error) {
	if !access.IsLink(raw) {
		return end, ErrNotFound
	}
	err = row(`SELECT organization_id, email, said_no IS NOT NULL FROM notice_addresses n WHERE end_key = ?
        AND EXISTS (SELECT 1 FROM organizations o WHERE o.id = n.organization_id AND o.leaving_at IS NULL)`,
		raw).Scan(&end.Organization, &end.Email, &end.Ended)
	if errors.Is(err, sql.ErrNoRows) {
		return NoticeEnd{}, ErrNotFound
	}
	if err == nil {
		err = row(ofTheOrganization, end.Organization, end.Email).Scan(&end.Own)
	}
	if err != nil {
		return NoticeEnd{}, err
	}
	return end, nil
}

// LookAtNoticeEnd says what a link stands for, and changes nothing. ErrNotFound is one that
// never was, whatever is wrong with it.
func (m *Main) LookAtNoticeEnd(raw string) (NoticeEnd, error) {
	end, err := noticeEnd(m.db.QueryRow, raw)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return end, failed("look at a link that ends emails", err)
	}
	return end, err
}

// SayNo notes the no of the address of a link, and gives how it stands then. The link works
// on, and a second no is none. For a member it changes nothing.
func (m *Main) SayNo(raw string) (end NoticeEnd, err error) {
	err = m.write(func(tx *sql.Tx) error {
		if end, err = noticeEnd(tx.QueryRow, raw); err != nil || end.Own {
			return err
		}
		// The yes goes, and so does a link that asks for one. A first no begins its own count: an
		// earlier version noted a yes and left the count.
		_, err := tx.Exec("UPDATE notice_addresses SET said_no = coalesce(said_no, ?), said_yes = NULL, "+
			"asked_since_no = iif(said_no IS NULL, 0, asked_since_no), asked_at = iif(said_no IS NULL, NULL, asked_at), "+
			"link_hash = NULL, until = NULL, sent_hash = NULL WHERE organization_id = ? AND email = ?",
			dbconn.Timestamp(m.now()), end.Organization, end.Email)
		end.Ended = true
		return err
	})
	switch {
	case errors.Is(err, ErrNotFound):
		return NoticeEnd{}, ErrNotFound
	case err != nil:
		return NoticeEnd{}, failed("say no to notices", err)
	}
	return end, nil
}
