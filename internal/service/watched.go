package service

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// Watched is a purchase that may have been made though nobody said so: the change as it was
// chosen, when, and whether something else was chosen since.
type Watched struct {
	Change     PaidChange
	ChosenAt   time.Time
	Superseded bool
	Due        time.Time
}

// Watch notes a purchase before it is asked for. It is due at once.
func (m *Main) Watch(organization string, c PaidChange) error {
	text, err := json.Marshal(c)
	if err != nil {
		return fmt.Errorf("note a purchase to look for: %w", err)
	}
	res, err := m.db.Exec("INSERT OR REPLACE INTO watched_purchases (organization_id, wish, chosen, chosen_at, superseded, due) "+
		"SELECT id, ?, ?, ?, 0, 0 FROM organizations WHERE id = ? AND leaving_at IS NULL", c.Key, string(text), inNanos(m.now()), organization)
	if err := dbconn.Reached(res, err, noOrganization(organization)); err != nil {
		return fmt.Errorf("note a purchase to look for: %w", err)
	}
	return nil
}

// Watched are the purchases of an organization that are looked for.
func (m *Main) Watched(organization string) ([]Watched, error) {
	out, err := dbconn.All(m.db, scanWatched,
		"SELECT chosen, chosen_at, superseded, due FROM watched_purchases WHERE organization_id = ? ORDER BY chosen_at, wish LIMIT ?", organization, mostNews)
	if err != nil {
		return nil, fmt.Errorf("list the purchases that are looked for: %w", err)
	}
	return out, nil
}

func scanWatched(row dbconn.RowScanner) (w Watched, err error) {
	var text string
	var chosen, due int64
	if err := row.Scan(&text, &chosen, &w.Superseded, &due); err != nil {
		return w, err
	}
	w.ChosenAt, w.Due = fromNanos(chosen), fromNanos(due)
	return w, json.Unmarshal([]byte(text), &w.Change)
}

// ChosenSince notes that something else was chosen since each purchase but that of this wish.
func (m *Main) ChosenSince(organization, wish string) error {
	if _, err := m.db.Exec("UPDATE watched_purchases SET superseded = 1 WHERE organization_id = ? AND wish <> ?", organization, wish); err != nil {
		return fmt.Errorf("note a choice since a purchase: %w", err)
	}
	return nil
}

// LookedFor has a purchase be looked for again at due.
func (m *Main) LookedFor(organization, wish string, due time.Time) error {
	if _, err := m.db.Exec("UPDATE watched_purchases SET due = ? WHERE organization_id = ? AND wish = ?", inNanos(due), organization, wish); err != nil {
		return fmt.Errorf("put off the look for a purchase: %w", err)
	}
	return nil
}

// WatchOver forgets a purchase that is looked for.
func (m *Main) WatchOver(organization, wish string) error {
	if _, err := m.db.Exec("DELETE FROM watched_purchases WHERE organization_id = ? AND wish = ?", organization, wish); err != nil {
		return fmt.Errorf("forget a purchase that was looked for: %w", err)
	}
	return nil
}
