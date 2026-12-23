package service

// AddressOf is what a visitor's request is sent to.
type AddressOf string

const (
	AForm     AddressOf = "form"
	AWaitlist AddressOf = "waitlist"
)

// AddAddress notes whose a form or a waitlist is, before that is made in the organization's
// own database. An id is for one of them: ErrAddressTaken.
func (m *Main) AddAddress(organization string, of AddressOf, id string) error { panic("todo") }

// AddressGone notes that the form or waitlist was deleted. Its id stays the organization's, so
// that a visitor gets the right page, and counts toward no limit.
func (m *Main) AddressGone(organization, id string) error { panic("todo") }

// OrganizationAt is whose a form or a waitlist is or was.
func (m *Main) OrganizationAt(id string) (organization string, err error) { panic("todo") }
