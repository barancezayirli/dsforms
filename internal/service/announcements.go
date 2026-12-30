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

// Kind is what an announcement is about. A later version of the program may note one that this
// one doesn't know: nobody is sent it.
type Kind string

// The kinds of announcement.
const (
	NewTerms   Kind = "terms"
	NewPrivacy Kind = "privacy"
	NewHelper  Kind = "helper"
	NewText    Kind = "text"
)

// announcementID is the id of one announcement: its kind, and what tells it from the others of it.
func announcementID(kind Kind, name string) string { return string(kind) + "-" + name }

// Whom an announcement is for. Who waits to verify their address may be anybody: they are noted, and
// sent nothing until they have verified it (AnnouncementsDue).
const (
	everyAccount = "SELECT id FROM users"
	everyOwner   = "SELECT DISTINCT m.user_id FROM members m JOIN organizations o ON o.id = m.organization_id WHERE m.role = 'owner' AND o.leaving_at IS NULL"
)

// dropOthers leaves the announcements of a kind that a newer one takes the place of.
func dropOthers(tx *sql.Tx, kind Kind, keep string) error {
	_, err := tx.Exec("UPDATE announcements SET dropped = (id <> ?1) WHERE kind = ?2", keep, kind)
	return err
}

// addAnnouncement notes one announcement, when it isn't there, and says whether it was.
func addAnnouncement(tx *sql.Tx, id string, kind Kind, subject, text string) (was bool, err error) {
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
	id := announcementID(NewTerms, version)
	err := m.write(func(tx *sql.Tx) error {
		if err := dropOthers(tx, NewTerms, id); err != nil || !due {
			return err
		}
		if _, err := addAnnouncement(tx, id, NewTerms, "", ""); err != nil {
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
// text about privacy, or a company that helps. Text is what the email says of it, and Begins the
// day from which it holds.
type Seen struct {
	Name, Text string
	Begins     time.Time
	// Noted, where set, becomes true as this is noted for somebody to be told.
	Noted *bool
}

// NotePrivacy is NoteNew of the text about privacy, which everybody is told of. Only the newest
// is told.
func (m *Main) NotePrivacy(now Seen, due bool) error {
	return m.noteNew(NewPrivacy, []Seen{now}, everyAccount, due, true)
}

// NoteHelpers is NoteNew of the companies that help to run the service, which owners are told
// of, each by itself.
func (m *Main) NoteHelpers(now []Seen) error {
	return m.noteNew(NewHelper, now, everyOwner, true, false)
}

// noteNew notes what of now was never there before, for those of who. The first time a kind is
// seen at all, nothing of it is new. What is not due yet is left to a later time.
func (m *Main) noteNew(kind Kind, now []Seen, who string, due, newestAlone bool) error {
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
			if _, err := addAnnouncement(tx, id, kind, one.Begins.Format(time.DateOnly), one.Text); err != nil {
				return err
			}
			if err := addressTo(tx, id, who); err != nil {
				return err
			}
			if one.Noted != nil {
				*one.Noted = true
			}
		}
		return nil
	})
	if err != nil {
		return failed("note what is new", err)
	}
	return nil
}

// Announcement is one email of many: what it is about, and for whom. Name is what announcementID
// was made of. Subject is that of a text of whoever runs the service, and of the others that have
// one the day from which they hold, as 2027-01-15. Accepted is the newest version of the terms that
// the person accepted, "" for none. Written is when the email was written, which whoever sends it
// sets; the zero time is now.
type Announcement struct {
	ID            string
	Kind          Kind
	Name, Subject string
	Text, User    string
	Accepted      string
	Written       time.Time
}

// newestAccepted orders the versions that somebody accepted, the newest day first, and after the
// days whatever else stands there.
const newestAccepted = "version GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]' DESC, version DESC"

// announcedAtOnce is how many emails are read at a time.
const announcedAtOnce = 500

// AnnouncementsDue is the emails that are due, that nobody is sending, that were not tried more than
// tried times and whose address is verified: those after after, a page at a time.
func (m *Main) AnnouncementsDue(tried int, after Announcement) ([]Announcement, error) {
	at, far := dbconn.Moment(m.now())
	out, err := dbconn.All(m.db, func(r dbconn.RowScanner) (n Announcement, err error) {
		err = r.Scan(&n.ID, &n.Kind, &n.Name, &n.Subject, &n.Text, &n.User, &n.Accepted)
		return n, err
	}, "SELECT n.id, n.kind, substr(n.id, length(n.kind) + 2), n.subject, n.text, t.user_id, "+
		"COALESCE((SELECT version FROM terms_accepted WHERE user_id = t.user_id ORDER BY "+newestAccepted+" LIMIT 1), '') "+
		"FROM announced_to t JOIN announcements n ON n.id = t.announcement JOIN users u ON u.id = t.user_id AND u.waits = 0 "+
		"WHERE n.dropped = 0 AND t.settled = 0 AND t.tries <= ? AND "+dbconn.Unclaimed("t.claimed_until")+
		" AND (t.announcement, t.user_id) > (?, ?) ORDER BY t.announcement, t.user_id LIMIT ?", tried, at, far, after.ID, after.User, announcedAtOnce)
	if err != nil {
		return nil, failed("list the emails of announcements", err)
	}
	return out, nil
}

// AnnouncedTo is the address that an email goes to, and whether it is still for them: they have an
// account, have not accepted terms they are told of, and own something where owners are told. An
// announcement of no known kind is for nobody.
func (m *Main) AnnouncedTo(n Announcement) (to string, holds bool, err error) {
	still, args := "0", []any{n.User}
	switch n.Kind {
	case NewTerms:
		still, args = "NOT "+hasAccepted, append(args, n.Name)
	case NewPrivacy:
		still = "1"
	case NewHelper, NewText:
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
	return ownerEmail{table: "announced_to", where: " WHERE announcement = ? AND user_id = ?", key: []any{n.ID, n.User}}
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

// SettleAnnouncement, UnclaimAnnouncement and AnnouncementSent note what became of a claimed email. When the email that
// went was written is kept: that is when somebody was told, and it named its day from then.
func (m *Main) SettleAnnouncement(n Announcement) error  { return m.setAnnouncement(n, settledEmail) }
func (m *Main) UnclaimAnnouncement(n Announcement) error { return m.setAnnouncement(n, unclaimedEmail) }
func (m *Main) AnnouncementSent(n Announcement) error {
	return m.setAnnouncement(n, sentEmail+", told_at = '"+m.written(n)+"'")
}

// written is when the email of an announcement was written, as a column keeps a moment.
func (m *Main) written(n Announcement) string {
	if n.Written.IsZero() {
		return dbconn.Timestamp(m.now())
	}
	return dbconn.Timestamp(n.Written)
}

// AnnouncementFailed counts a try that the mail server refused, and says whether it was given up.
// Where none of them went, the first is when somebody was told: they are asked in the app all the same.
func (m *Main) AnnouncementFailed(n Announcement) (givenUp int, err error) {
	row := n.row()
	row.failed = ", told_at = COALESCE(told_at, '" + m.written(n) + "')"
	if givenUp, err = m.emailFailed(row); err != nil {
		return 0, failed("count the email of an announcement", err)
	}
	return givenUp, nil
}
