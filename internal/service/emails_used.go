package service

// The emails about messages and to waitlists that an organization sent in a month, each to one
// address (PAY-R17). One is counted before it is sent, where one is left, and given back when
// it surely was not sent.

// TakeEmail counts one email of this month. ok is false where none is left, and nothing is
// counted then. of is what GiveEmailBack gives back: an email belongs to the month in which it
// was counted.
func (m *Main) TakeEmail(organization string) (of MonthOf, ok bool, err error) { panic("todo") }

// GiveEmailBack takes one that surely was not sent from the count of its month.
func (m *Main) GiveEmailBack(of MonthOf) error { panic("todo") }

// EmailsUsed is how many emails of this month are counted.
func (m *Main) EmailsUsed(organization string) (int, error) { panic("todo") }
