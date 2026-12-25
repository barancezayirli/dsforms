package store

import "fmt"

// Contents is how much is in the data file, and so in a copy of it.
type Contents struct {
	Forms     int
	Messages  int // held ones too
	Waitlists int
}

// Contents counts what is in the data file.
func (s *Store) Contents() (Contents, error) {
	var c Contents
	err := s.conn().QueryRow("SELECT (SELECT COUNT(*) FROM forms), (SELECT COUNT(*) FROM submissions WHERE "+arrived+"), (SELECT COUNT(*) FROM waitlists)").
		Scan(&c.Forms, &c.Messages, &c.Waitlists)
	if err != nil {
		return Contents{}, fmt.Errorf("count what is in the data file: %w", err)
	}
	return c, nil
}

// Whole is Contents with the messages that wait too, and how many are on the waitlists.
func (s *Store) Whole() (c Contents, people int, err error) {
	err = s.conn().QueryRow("SELECT (SELECT COUNT(*) FROM forms), (SELECT COUNT(*) FROM submissions), (SELECT COUNT(*) FROM waitlists), "+
		"(SELECT COUNT(*) FROM waitlist_entries)").Scan(&c.Forms, &c.Messages, &c.Waitlists, &people)
	if err != nil {
		return Contents{}, 0, fmt.Errorf("count all that is in the data file: %w", err)
	}
	return c, people, nil
}
