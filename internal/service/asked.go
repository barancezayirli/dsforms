package service

import "time"

// Asked is a deletion that the owner's agent has asked for, and that a person answers (T68 of phase 6). About is the id
// of the organization or the account.
type Asked struct {
	ID, What, About, Reason string
	At, Until               time.Time
}

// What can be asked for.
const (
	AskOrganization = "organization"
	AskAccount      = "account"
)

// AskDeletion notes that somebody's agent asks for a deletion, and gives the question. Nothing is deleted by it.
func (m *Main) AskDeletion(what, about, reason string, by By) (Asked, error) { panic("todo") }
