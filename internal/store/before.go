package store

import "fmt"

// AcceptedBefore says whether a message was accepted before the one with this id, and whether
// any was at all for an id that no accepted message has. Messages that are deleted are not found.
func (s *Store) AcceptedBefore(id string) (there bool, err error) {
	err = s.db.QueryRow("SELECT EXISTS (SELECT 1 FROM submissions WHERE is_held = 0 AND rowid < "+
		"COALESCE((SELECT rowid FROM submissions WHERE is_held = 0 AND id = ?), 9223372036854775807))", id).Scan(&there)
	if err != nil {
		return false, fmt.Errorf("whether a message was accepted before: %w", err)
	}
	return there, nil
}
