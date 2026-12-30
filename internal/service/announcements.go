package service

// What many are told by email, each once. What is noted here the service that runs sends, one
// email after another; each row is claimed right before it goes, as every email that goes out
// by itself is.

import (
	"database/sql"
	"errors"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// The kinds of announcement.
const (
	newTerms   = "terms"
	newPrivacy = "privacy"
	newHelper  = "helper"
	newText    = "text"
)

// announcementID is the id of one announcement: its kind, and what tells it from the others of it.
func announcementID(kind, name string) string { return kind + "-" + name }

// Whom an announcement is for. Who waits to verify their address may be anybody, and is told nothing.
const (
	everyAccount = "SELECT id FROM users WHERE waits = 0"
	everyOwner   = "SELECT DISTINCT m.user_id FROM members m JOIN organizations o ON o.id = m.organization_id WHERE m.role = 'owner' AND o.leaving_at IS NULL"
)

// dropOthers leaves the announcements of a kind that a newer one takes the place of.
func dropOthers(tx *sql.Tx, kind, keep string) error {
	_, err := tx.Exec("UPDATE announcements SET dropped = (id <> ?1) WHERE kind = ?2", keep, kind)
	return err
}

// addAnnouncement notes one announcement, when it isn't there, and says whether it was.
func addAnnouncement(tx *sql.Tx, id, kind, subject, text string) (was bool, err error) {
	n, err := dbconn.Changed(tx.Exec("INSERT OR IGNORE INTO announcements (id, kind, subject, text) VALUES (?, ?, ?, ?)", id, kind, subject, text))
	return n == 0, err
}

// addressTo notes whom an announcement is for: who, a query of user ids, whose arguments
// follow. Who is noted already stays as they are.
func addressTo(tx *sql.Tx, id, who string, args ...any) error {
	_, err := tx.Exec("INSERT OR IGNORE INTO announced_to (announcement, user_id) SELECT ?, * FROM ("+who+")", append([]any{id}, args...)...)
	return err
}

// NoteTerms is what the program says of the terms it runs with: what is left to tell of any
// other version is left, and, where this one is to be told by now (due), everybody is noted who
// has not accepted it.
func (m *Main) NoteTerms(version string, due bool) error {
	id := announcementID(newTerms, version)
	err := m.write(func(tx *sql.Tx) error {
		if err := dropOthers(tx, newTerms, id); err != nil || !due {
			return err
		}
		if _, err := addAnnouncement(tx, id, newTerms, "", ""); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT OR IGNORE INTO announced_to (announcement, user_id) SELECT ?1, id FROM users WHERE waits = 0 AND NOT EXISTS "+
			"(SELECT 1 FROM terms_accepted WHERE user_id = users.id AND "+accepts+")", id, version)
		return err
	})
	if err != nil {
		return failed("note the new terms", err)
	}
	return nil
}

// Seen is one thing the program runs with that is told of when it is new: the version of the
// text about privacy, or a company that helps. Text is what the email says of it.
type Seen struct{ Name, Text string }

// NotePrivacy is NoteNew of the text about privacy, which everybody is told of. Only the newest
// is told.
func (m *Main) NotePrivacy(now Seen, due bool) error {
	return m.noteNew(newPrivacy, []Seen{now}, everyAccount, due, true)
}

// NoteHelpers is NoteNew of the companies that help to run the service, which owners are told
// of, each by itself.
func (m *Main) NoteHelpers(now []Seen) error {
	return m.noteNew(newHelper, now, everyOwner, true, false)
}

// noteNew notes what of now was never there before, for those of who. The first time a kind is
// seen at all, nothing of it is new. What is not due yet is left to a later time.
func (m *Main) noteNew(kind string, now []Seen, who string, due, newestAlone bool) error {
	err := m.write(func(tx *sql.Tx) error {
		var before bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM announced_before WHERE kind = ?)", kind).Scan(&before); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT OR IGNORE INTO announced_before (kind, name) VALUES (?, '')", kind); err != nil {
			return err
		}
		for _, one := range now {
			id := announcementID(kind, one.Name)
			if newestAlone {
				if err := dropOthers(tx, kind, id); err != nil {
					return err
				}
			}
			var seen bool
			if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM announced_before WHERE kind = ? AND name = ?)", kind, one.Name).Scan(&seen); err != nil {
				return err
			}
			if seen || before && !due {
				continue
			}
			if _, err := tx.Exec("INSERT INTO announced_before (kind, name) VALUES (?, ?)", kind, one.Name); err != nil {
				return err
			}
			if !before {
				continue
			}
			if _, err := addAnnouncement(tx, id, kind, "", one.Text); err != nil {
				return err
			}
			if err := addressTo(tx, id, who); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return failed("note what is new", err)
	}
	return nil
}

// Announcement is one email of many: what it is about, and for whom. Name is what announcementID was made of.
type Announcement struct{ ID, Kind, Name, Subject, Text, User string }

// Terms, Privacy, Helper and Told say of which kind an announcement is.
func (n Announcement) Terms() bool   { return n.Kind == newTerms }
func (n Announcement) Privacy() bool { return n.Kind == newPrivacy }
func (n Announcement) Helper() bool  { return n.Kind == newHelper }

// announcedAtOnce is how many emails are read at a time.
const announcedAtOnce = 500

// AnnouncementsDue is the emails that are due, that nobody is sending and that were not tried more than
// tried times: those after after, a page at a time.
func (m *Main) AnnouncementsDue(tried int, after Announcement) ([]Announcement, error) {
	at, far := dbconn.Moment(m.now())
	out, err := dbconn.All(m.db, func(r dbconn.RowScanner) (n Announcement, err error) {
		err = r.Scan(&n.ID, &n.Kind, &n.Name, &n.Subject, &n.Text, &n.User)
		return n, err
	}, "SELECT n.id, n.kind, substr(n.id, length(n.kind) + 2), n.subject, n.text, t.user_id FROM announced_to t JOIN announcements n ON n.id = t.announcement "+
		"WHERE n.dropped = 0 AND t.settled = 0 AND t.tries <= ? AND "+dbconn.Unclaimed("t.claimed_until")+
		" AND (t.announcement, t.user_id) > (?, ?) ORDER BY t.announcement, t.user_id LIMIT ?", tried, at, far, after.ID, after.User, announcedAtOnce)
	if err != nil {
		return nil, failed("list the emails of announcements", err)
	}
	return out, nil
}

// AnnouncedTo is the address that an email goes to, and whether it is still for them: they have an
// account, have not accepted terms they are told of, and own something where owners are told.
func (m *Main) AnnouncedTo(n Announcement) (to string, holds bool, err error) {
	still, args := "1", []any{n.User}
	switch n.Kind {
	case newTerms:
		still, args = "NOT "+hasAccepted, append(args, n.Name)
	case newHelper, newText:
		still = "?1 IN (" + everyOwner + ")"
	}
	err = m.db.QueryRow("SELECT username, "+still+" FROM users WHERE id = ?1", args...).Scan(&to, &holds)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, failed("read whom an announcement is for", err)
	}
	return to, holds, nil
}

func (n Announcement) row() ownerEmail {
	return ownerEmail{"announced_to", " WHERE announcement = ? AND user_id = ?", []any{n.ID, n.User}}
}

// ClaimAnnouncement claims an email until a moment, as ClaimLimit does.
func (m *Main) ClaimAnnouncement(n Announcement, until time.Time, tried int) (bool, error) {
	mine, err := m.claimEmail(n.row(), until, tried)
	if err != nil {
		return false, failed("claim the email of an announcement", err)
	}
	return mine, nil
}

func (m *Main) setAnnouncement(n Announcement, set string) error {
	if err := m.setEmail(n.row(), set); err != nil {
		return failed("note the email of an announcement", err)
	}
	return nil
}

// SettleAnnouncement, UnclaimAnnouncement and AnnouncementSent note what became of a claimed email. When it was sent is
// kept: from then on somebody was told.
func (m *Main) SettleAnnouncement(n Announcement) error  { return m.setAnnouncement(n, settledEmail) }
func (m *Main) UnclaimAnnouncement(n Announcement) error { return m.setAnnouncement(n, unclaimedEmail) }
func (m *Main) AnnouncementSent(n Announcement) error {
	return m.setAnnouncement(n, sentEmail+", told_at = '"+dbconn.Timestamp(m.now())+"'")
}

// AnnouncementFailed counts a try that the mail server refused, and says whether it was given up.
func (m *Main) AnnouncementFailed(n Announcement) (givenUp int, err error) {
	if givenUp, err = m.emailFailed(n.row()); err != nil {
		return 0, failed("count the email of an announcement", err)
	}
	return givenUp, nil
}
