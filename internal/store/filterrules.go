package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/screen"
	"github.com/google/uuid"
)

// ErrRuleExists is AddFilterRule's answer to a rule that is there already.
var ErrRuleExists = errors.New("already exists")

// InvalidRuleError is AddFilterRule's answer to a rule that can't be one: its
// text says what is wrong with what was typed.
type InvalidRuleError struct{ error }

// AddFilterRule validates a rule and stores its normalised form.
//
// Validation happens here rather than only in the handler so that every path
// into the table — an admin form, a "Block this sender" button in the
// quarantine drawer, a future CLI — gets the same normalisation. Storing an
// unnormalised value would quietly defeat both the UNIQUE constraint and the
// plain string comparison that filter.Match relies on.
func (s *Store) AddFilterRule(kind, ruleType, value, note string) (screen.Rule, error) {
	if kind != screen.KindBlock && kind != screen.KindAllow {
		return screen.Rule{}, fmt.Errorf("add filter rule: %w", InvalidRuleError{fmt.Errorf("unknown kind %q", kind)})
	}
	normalised, err := screen.ValidateRule(ruleType, value)
	if err != nil {
		return screen.Rule{}, fmt.Errorf("add filter rule: %w", InvalidRuleError{err})
	}

	rule := screen.Rule{
		ID:        uuid.New().String(),
		Kind:      kind,
		Type:      ruleType,
		Value:     normalised,
		Note:      strings.TrimSpace(note),
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}

	_, err = s.conn().Exec(
		"INSERT INTO filter_rules (id, kind, type, value, note, hits, created_at) VALUES (?, ?, ?, ?, ?, 0, ?)",
		rule.ID, rule.Kind, rule.Type, rule.Value, rule.Note, sqliteTimestamp(rule.CreatedAt),
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return screen.Rule{}, fmt.Errorf("add filter rule: %s %q %w", ruleType, normalised, ErrRuleExists)
		}
		return screen.Rule{}, fmt.Errorf("add filter rule: %w", err)
	}
	return rule, nil
}

// ListFilterRules returns every rule, newest first within each kind.
//
// The whole table is read at once because it is operator-curated and small —
// tens of rows, not thousands — and the submit path needs all of it on every
// submission anyway to decide allow-before-block.
func (s *Store) ListFilterRules() ([]screen.Rule, error) {
	rows, err := s.conn().Query(
		"SELECT id, kind, type, value, note, hits, created_at FROM filter_rules ORDER BY kind, created_at DESC")
	if err != nil {
		return nil, fmt.Errorf("list filter rules: %w", err)
	}
	defer rows.Close()

	var out []screen.Rule
	for rows.Next() {
		var r screen.Rule
		if err := rows.Scan(&r.ID, &r.Kind, &r.Type, &r.Value, &r.Note, &r.Hits, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("list filter rules: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list filter rules: %w", err)
	}
	return out, nil
}

// DeleteFilterRule removes one rule and reports whether a row actually went.
//
// The count matters because the handler flashes a confirmation: telling an
// operator "Rule removed" when nothing was removed leaves them believing a
// blocked sender is still blocked, or an allowlisted one is no longer exempt.
// Same defect DeleteHeld was fixed for, on the screen where the consequence is
// about what gets through the filter.
func (s *Store) DeleteFilterRule(id string) (bool, error) {
	res, err := s.conn().Exec("DELETE FROM filter_rules WHERE id = ?", id)
	if err != nil {
		return false, fmt.Errorf("delete filter rule: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("delete filter rule: %w", err)
	}
	return n > 0, nil
}

// countRuleHit records that a rule decided a submission, so the operator can see
// which rules are doing work and which are stale. "" is no rule. One that is gone
// by now counts nothing and is no error: the message is stored all the same.
func countRuleHit(tx *sql.Tx, id string) error {
	if id == "" {
		return nil
	}
	if _, err := tx.Exec("UPDATE filter_rules SET hits = hits + 1 WHERE id = ?", id); err != nil {
		return fmt.Errorf("increment rule hits: %w", err)
	}
	return nil
}
