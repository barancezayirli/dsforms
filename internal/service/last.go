package service

// LastUsed is the organization somebody used last, of those they are still in; when they
// have used none of these, another of theirs. It is ErrNotFound for whoever is in none.
func (m *Main) LastUsed(userID string) (organization string, err error) { panic("todo") }

// SetLastUsed keeps that somebody uses an organization now. It is ErrNoMember for anybody
// who is no member, and then nothing changes.
func (m *Main) SetLastUsed(organization, userID string) error { panic("todo") }
