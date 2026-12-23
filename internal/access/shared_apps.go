package access

import (
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// Registering an app is open to anybody, and one database is there for every organization, so
// what is kept of apps that nobody has let in is counted for each place they come from.

var (
	// ErrPlaceFull is what RegisterFrom says where every app of a place is being looked at.
	ErrPlaceFull = errors.New("this place has as many apps as it may have, and each is being looked at")
	// ErrManyApps and ErrManyTokens are what is said to somebody who has as many connected
	// apps, or tokens, in one organization of a shared database as a person may have.
	ErrManyApps   = errors.New("this person has as many connected apps here as they may have")
	ErrManyTokens = errors.New("this person has as many tokens here as they may have")
)

// codeOnItsWay are the apps that somebody has let in and that have not fetched their access.
const codeOnItsWay = "SELECT client_id FROM oauth_auth_codes WHERE used_at = '' AND expires_at > datetime('now')"

// waitsToBeLetIn says of a row of oauth_clients that nobody has let it in.
const waitsToBeLetIn = "id NOT IN (SELECT client_id FROM oauth_grants) AND id NOT IN (" + codeOnItsWay + ")"

// notLookedAt says of a row of oauth_clients of a shared database that nobody has its
// question open.
const notLookedAt = "looked_until <= datetime('now')"

// RegisterFrom is CreateOAuthClient for an app that asks from a place, in a shared database.
// Of the apps from there that nobody has let in, most are kept at once: the oldest that nobody
// looks at makes room, and where there is none it is ErrPlaceFull. One that is let in, or whose
// code is on its way, is not counted.
//
// Of those of every place together, all are kept at once.
func RegisterFrom(s *Accounts, place, name string, redirectURIs, grantTypes []string, most, all int) (OAuthClient, error) {
	tx, err := s.conn().Begin()
	if err != nil {
		return OAuthClient{}, fmt.Errorf("register an app: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op once Commit succeeds

	var there int
	if err := tx.QueryRow("SELECT count(*) FROM oauth_clients WHERE place = ? AND "+waitsToBeLetIn, place).Scan(&there); err != nil {
		return OAuthClient{}, fmt.Errorf("register an app: %w", err)
	}
	if over := there - most + 1; over > 0 {
		res, err := tx.Exec("DELETE FROM oauth_clients WHERE id IN (SELECT id FROM oauth_clients WHERE place = ? AND "+
			waitsToBeLetIn+" AND "+notLookedAt+" ORDER BY created_at, id LIMIT ?)", place, over)
		if err != nil {
			return OAuthClient{}, fmt.Errorf("register an app: make room: %w", err)
		}
		gone, err := res.RowsAffected()
		if err != nil {
			return OAuthClient{}, fmt.Errorf("register an app: make room: %w", err)
		}
		if gone < int64(over) {
			return OAuthClient{}, ErrPlaceFull
		}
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

// LookedAt notes that a person has the question of an app open, which can be answered until
// then, so that the app stays as long.
func LookedAt(s *Accounts, clientID, userID string, until time.Time) error {
	if _, err := s.conn().Exec("UPDATE oauth_clients SET looked_until = ? WHERE id = ?", dbconn.Timestamp(until), clientID); err != nil {
		return fmt.Errorf("note that an app is looked at: %w", err)
	}
	return nil
}

// LetGo says that a person looks at the question of an app no more.
func LetGo(s *Accounts, clientID, userID string) error { panic("todo") }
