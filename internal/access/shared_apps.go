package access

// Registering an app is open to anybody, and one database is there for every organization, so
// what is kept of apps that nobody has let in is counted for each place they come from.

// RegisterFrom is CreateOAuthClient for an app that asks from a place, in a shared database.
// Of the apps from there that nobody has let in, most are kept at once: the oldest makes
// room. One that is let in, whose code is on its way or whose question somebody has open is
// not among them.
func RegisterFrom(s *Accounts, place, name string, redirectURIs, grantTypes []string, most int) (OAuthClient, error) {
	panic("todo")
}

// LookedAt notes that somebody has the question of an app open now, so that it stays until
// they have answered.
func LookedAt(s *Accounts, clientID string) error { panic("todo") }
