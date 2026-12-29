package service

// The link by which an address outside of an organization ends the emails about its messages
// (ACT-R22, design/phase-4-after-a-submit.md E41). It is in the foot of each of those emails,
// one for an address in an organization, and does nothing but say no.

// NoticeEnd is what such a link stands for.
type NoticeEnd struct {
	Organization, Email string
	Own                 bool // of a member by now: the link changes nothing
	Ended               bool // somebody there said no, and nobody yes since
}

// NoticeEndKey is the key of the link of an address, as Written gives it. The first call makes
// it, and each one after it gives the same. An address that no message goes to by its own yes
// has none: ErrNotFound.
func (m *Main) NoticeEndKey(organization, key string) (string, error) { panic("todo") }

// LookAtNoticeEnd says what a link stands for, and changes nothing. ErrNotFound is one that
// never was, whatever is wrong with it.
func (m *Main) LookAtNoticeEnd(raw string) (NoticeEnd, error) { panic("todo") }

// SayNo notes the no of the address of a link, and gives how it stands then. The link works
// on, and a second no is none. For a member it changes nothing.
func (m *Main) SayNo(raw string) (NoticeEnd, error) { panic("todo") }
