package service

import (
	"github.com/barancezayirli/formward/internal/sender"
)

// ReadEmail is the one mailbox a text names, as it is kept, and ErrNotAnEmail for what is
// none. A page asks it, so that it takes what the database takes.
func ReadEmail(typed string) (string, error) { return readEmail(typed) }

// readEmail is the one mailbox a text names, as it is kept: the address alone, with its
// domain in small letters. Everything that takes an email reads it here, so that one
// mailbox is one account however it is typed. Capitals before the "@" stay, and A to Z
// make no difference in the database. Anything else is ErrNotAnEmail.
func readEmail(typed string) (string, error) {
	address, err := sender.OneAddress(typed, false)
	if err != nil {
		return "", ErrNotAnEmail
	}
	return address, nil
}
