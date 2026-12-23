package access

import (
	"errors"
	"time"
)

// Registering an app is open to anybody, and one database is there for every organization, so
// what is kept of apps that nobody has let in is counted for each place they come from.

// ErrPlaceFull is what RegisterFrom says where every app of a place is being looked at.
var ErrPlaceFull = errors.New("this place has as many apps as it may have, and each is being looked at")

// RegisterFrom is CreateOAuthClient for an app that asks from a place, in a shared database.
// Of the apps from there that nobody has let in, most are kept at once: the oldest that nobody
// looks at makes room, and where there is none it is ErrPlaceFull. One that is let in, or whose
// code is on its way, is not counted.
func RegisterFrom(s *Accounts, place, name string, redirectURIs, grantTypes []string, most int) (OAuthClient, error) {
	panic("todo")
}

// LookedAt notes that somebody has the question of an app open, which can be answered until
// then, so that the app stays as long.
func LookedAt(s *Accounts, clientID string, until time.Time) error { panic("todo") }
