package service

import "github.com/barancezayirli/formward/internal/access"

// Whose tokens and connected apps somebody may see and end in an organization is what
// package roles says of their role now: an owner everybody's, an admin their own and those
// of members, a member their own.

// TokenOf is a token, with the email of whoever made it.
type TokenOf struct {
	access.APIToken
	Email string
}

// AppOf is a connected app, with the person who let it in.
type AppOf struct {
	access.OAuthGrant
	UserID, Email string
}

// TokensFor lists the tokens and connected apps of an organization that userID may end. It is
// ErrNotFound for somebody who is not in it.
func (m *Main) TokensFor(organization, userID string) ([]TokenOf, []AppOf, error) { panic("todo") }

// EndToken ends a token of an organization, where by may do that now. It is ErrNotFound for
// one that by may not end, as for one that never was.
func (m *Main) EndToken(organization, id, by string) error { panic("todo") }

// EndApp is EndToken for a connected app, with all it was given.
func (m *Main) EndApp(organization, id, by string) error { panic("todo") }
