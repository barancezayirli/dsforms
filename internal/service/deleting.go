package service

import "github.com/barancezayirli/formward/internal/access"

// OnlyOwnerOf are the organizations that have nobody but this person as an owner, by name:
// while there is one, their account stays.
func (m *Main) OnlyOwnerOf(userID string) ([]Organization, error) { panic("todo") }

// DeleteAccount deletes the account of u with all that is theirs alone, in one write: they
// leave every organization as RemoveMember has them leave one, and no address outside of an
// organization that is theirs says yes to messages any more. It is the last account too.
//
// u is as CheckPassword gave it: where the password is another by now it is ErrWrongPassword.
// The only owner of an organization stays: ErrLastOwner. One that is gone is ErrNotFound.
func (m *Main) DeleteAccount(u access.User) error { panic("todo") }
