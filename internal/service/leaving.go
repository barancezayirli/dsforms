package service

// Leavers are the addresses of those who are out of an organization and may still get the
// new messages of its forms: it is noted in the write that takes somebody out, and stays until
// LeaverDone. Whoever joins again is none.
func (m *Main) Leavers(organization string) ([]string, error) { panic("todo") }

// LeaverDone notes that an address gets no new message of an organization any more.
func (m *Main) LeaverDone(organization, email string) error { panic("todo") }
