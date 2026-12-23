package service

import (
	"time"

	"github.com/barancezayirli/formward/internal/access"
)

// SignUp makes an account that waits: it can't be used until its email is verified, by the
// link it gives, or by a new password through a link. All of it is made or nothing. An
// account that waits with this email already is replaced, with everything of it; one that is
// verified stays as it is: ErrEmailTaken. One that is never verified lives as long as a
// link that was sent for it, and then its email is free, as if nobody had signed up.
func (m *Main) SignUp(email, password, terms string, until time.Time) (u access.User, link string, err error) {
	panic("todo")
}

// Verify uses a link to verify an email. The account can be used from then on.
func (m *Main) Verify(link string) (access.User, error) {
	panic("todo")
}

// SetPasswordByLink uses a link to choose a new password. It ends every session of the
// account and every other link, and verifies its email, which got this link. A password
// that can't be stored is refused as CheckNewPassword says, and leaves the link as it was.
func (m *Main) SetPasswordByLink(link, password string) (access.User, error) {
	panic("todo")
}

// SetEmailByLink uses a link to change an email, to the one it was sent to. It ends every
// other link of the account, and gives the email from before. ErrEmailTaken when a verified
// account has the new one by now: nothing changes then. An account that waits there makes room.
func (m *Main) SetEmailByLink(link string) (u access.User, before string, err error) {
	panic("todo")
}

// DropUnverified deletes the accounts that were never verified and have no link that works.
func (m *Main) DropUnverified() error {
	panic("todo")
}
