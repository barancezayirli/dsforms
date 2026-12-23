package access

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// Registering an app is open to anybody, and one database is there for every organization, so
// what is kept of apps that nobody has let in has a number for each place they come from, for
// all places together, and for each person who looks at them. So has what a person lets in.

var (
	// ErrPlaceFull is what RegisterFrom says where every app of a place is being looked at.
	ErrPlaceFull = errors.New("this place has as many apps as it may have, and each is being looked at")
	// ErrManyApps and ErrManyTokens are what is said to somebody who has as many connected
	// apps, or tokens, in one organization of a shared database as a person may have.
	ErrManyApps   = errors.New("this person has as many connected apps here as they may have")
	ErrManyTokens = errors.New("this person has as many tokens here as they may have")
)

// What a person has in one organization of a shared database. An install has no numbers.
const (
	MostApps   = 50
	MostTokens = 100
	// looksHeld is how many apps one person's looking keeps: those they opened last.
	looksHeld = 3
)

// codeOnItsWay are the apps that somebody has let in and that have not fetched their access.
const codeOnItsWay = "SELECT client_id FROM oauth_auth_codes WHERE used_at = '' AND expires_at > datetime('now')"

// waitsToBeLetIn says of a row of oauth_clients that nobody has let it in.
const waitsToBeLetIn = "id NOT IN (SELECT client_id FROM oauth_grants) AND id NOT IN (" + codeOnItsWay + ")"

// lookedAt says of a row of oauth_clients of a shared database that somebody has its
// question open, and notLookedAt that nobody has.
const (
	lookedAt    = "id IN (SELECT client_id FROM oauth_looks WHERE until > datetime('now'))"
	notLookedAt = "id NOT IN (SELECT client_id FROM oauth_looks WHERE until > datetime('now'))"
)

// RegisterFrom is CreateOAuthClient for an app that asks from a place, in a shared database.
// Of the apps from there that nobody has let in, most are kept at once: the oldest that nobody
// looks at makes room, and where there is none it is ErrPlaceFull. One that is let in, or whose
// code is on its way, is not counted.
//
// Of those of every place together, all are kept at once: room is made from the place that has
// the most, and a place with room of its own is never refused.
func RegisterFrom(s *Accounts, place, name string, redirectURIs, grantTypes []string, most, all int) (OAuthClient, error) {
	tx, err := s.conn().Begin()
	if err != nil {
		return OAuthClient{}, fmt.Errorf("register an app: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op once Commit succeeds

	if err := roomInPlace(tx, place, most); err != nil {
		return OAuthClient{}, fmt.Errorf("register an app: %w", err)
	}
	if err := roomInAll(tx, all); err != nil {
		return OAuthClient{}, fmt.Errorf("register an app: %w", err)
	}
	c, err := insertOAuthClient(tx, name, redirectURIs, grantTypes)
	if err != nil {
		return OAuthClient{}, fmt.Errorf("register an app: %w", err)
	}
	if _, err := tx.Exec("UPDATE oauth_clients SET place = ? WHERE id = ?", place, c.ID); err != nil {
		return OAuthClient{}, fmt.Errorf("register an app: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return OAuthClient{}, fmt.Errorf("register an app: %w", err)
	}
	return c, nil
}

// roomInPlace makes room for one more app of a place.
func roomInPlace(tx *sql.Tx, place string, most int) error {
	var there int
	if err := tx.QueryRow("SELECT count(*) FROM oauth_clients WHERE place = ? AND "+waitsToBeLetIn, place).Scan(&there); err != nil {
		return err
	}
	over := there - most + 1
	if over <= 0 {
		return nil
	}
	res, err := tx.Exec("DELETE FROM oauth_clients WHERE id IN (SELECT id FROM oauth_clients WHERE place = ? AND "+
		waitsToBeLetIn+" AND "+notLookedAt+" ORDER BY created_at, id LIMIT ?)", place, over)
	if err != nil {
		return fmt.Errorf("make room: %w", err)
	}
	gone, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("make room: %w", err)
	}
	if gone < int64(over) {
		return ErrPlaceFull
	}
	return nil
}

// roomInAll makes room for one more app among those of every place: from the place that has
// the most, what nobody looks at first, and the oldest first.
func roomInAll(tx *sql.Tx, all int) error {
	var there int
	if err := tx.QueryRow("SELECT count(*) FROM oauth_clients WHERE " + waitsToBeLetIn).Scan(&there); err != nil {
		return err
	}
	over := there - all + 1
	if over <= 0 {
		return nil
	}
	_, err := tx.Exec("DELETE FROM oauth_clients WHERE id IN (SELECT c.id FROM oauth_clients c "+
		"JOIN (SELECT place, count(*) AS n FROM oauth_clients WHERE "+waitsToBeLetIn+" GROUP BY place) p ON p.place = c.place "+
		"WHERE c."+waitsToBeLetIn+" ORDER BY p.n DESC, c."+lookedAt+", c.created_at, c.id LIMIT ?)", over)
	if err != nil {
		return fmt.Errorf("make room among all: %w", err)
	}
	return nil
}

// LookedAt notes that a person has the question of an app open, which can be answered until
// then, so that the app stays as long: an hour from its registering at most, and only while it
// is one of the last that they opened.
func LookedAt(s *Accounts, clientID, userID string, until time.Time) error {
	tx, err := s.conn().Begin()
	if err != nil {
		return fmt.Errorf("note that an app is looked at: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op once Commit succeeds

	// Replacing gives the row a new rowid, so that the rows are in the order of opening.
	if _, err := tx.Exec("INSERT OR REPLACE INTO oauth_looks (client_id, user_id, until) "+
		"SELECT id, ?, min(?, datetime(created_at, ?)) FROM oauth_clients WHERE id = ?",
		userID, dbconn.Timestamp(until), fmt.Sprintf("+%d seconds", int(UnusedClientTTL.Seconds())), clientID); err != nil {
		return fmt.Errorf("note that an app is looked at: %w", err)
	}
	if _, err := tx.Exec("DELETE FROM oauth_looks WHERE user_id = ? AND rowid NOT IN "+
		"(SELECT rowid FROM oauth_looks WHERE user_id = ? ORDER BY rowid DESC LIMIT ?)", userID, userID, looksHeld); err != nil {
		return fmt.Errorf("note that an app is looked at: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("note that an app is looked at: %w", err)
	}
	return nil
}

// LetGo says that a person looks at the question of an app no more.
func LetGo(s *Accounts, clientID, userID string) error {
	if _, err := s.conn().Exec("DELETE FROM oauth_looks WHERE client_id = ? AND user_id = ?", clientID, userID); err != nil {
		return fmt.Errorf("let an app go: %w", err)
	}
	return nil
}

// RoomForApp is ErrManyApps where a person can't let one more app in, in the organization
// that asks a shared database. One that they let in already takes its own place. The grant
// asks it again, in the write that makes it.
func RoomForApp(s *Accounts, userID, clientID string) error {
	if err := roomForGrant(s.conn(), userID, s.asking(), clientID); err != nil {
		return fmt.Errorf("room for an app: %w", err)
	}
	return nil
}

func roomForGrant(q interface {
	QueryRow(query string, args ...any) *sql.Row
}, userID, organization, clientID string) error {
	var there int
	if err := q.QueryRow("SELECT count(*) FROM oauth_grants WHERE user_id = ? AND organization_id = ? AND client_id != ?",
		userID, organization, clientID).Scan(&there); err != nil {
		return err
	}
	if there >= MostApps {
		return ErrManyApps
	}
	return nil
}
