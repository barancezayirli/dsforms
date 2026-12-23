package dbconn

import (
	"database/sql"
	"time"
)

// ExecQuerier is the subset of *sql.DB the migration helpers need.
type ExecQuerier interface {
	Exec(string, ...any) (sql.Result, error)
	QueryRow(string, ...any) *sql.Row
}

// RowScanner is *sql.Row or *sql.Rows.
type RowScanner interface{ Scan(...any) error }

// sqliteTime is the text layout SQLite's own datetime('now') produces. Times
// written from Go must use it: created_at columns are TEXT, so ORDER BY compares
// them as strings and a different layout (RFC3339's "T" separator, say) would
// sort inconsistently against rows written by the column default.
const sqliteTime = "2006-01-02 15:04:05"

// Timestamp renders t in the layout SQLite's own datetime('now') produces.
//
// Every timestamp written from Go goes through this. Handing the driver a
// time.Time instead stringifies it with an offset ("2026-09-09T17:22:49.9-07:00"
// or "… +0000 UTC" depending on the value), which date() and datetime() cannot
// parse — and since these columns are TEXT, a range comparison against a
// differently-formatted value is a string comparison that is silently
// meaningless. That has been the cause of three separate bugs here.
//
// The .UTC() is unconditional rather than left to the caller. Several call sites
// were correct only because the value could be traced back to a time.Now().UTC()
// a few lines up, which is not a property anyone should have to re-derive.
func Timestamp(t time.Time) string {
	return t.UTC().Format(sqliteTime)
}

// TimeValue reads a timestamp column that may be unset.
//
// Anything it cannot make sense of is the zero time. That is the safe direction
// for both fields of a token it serves: an unreadable expiry must not become a real
// instant, since a wrong one is either a permanently dead token or — far worse —
// a permanently live one.
func TimeValue(v any) time.Time {
	switch v := v.(type) {
	case time.Time:
		return v.UTC()
	case string:
		if t, err := time.Parse(sqliteTime, v); err == nil {
			return t.UTC()
		}
		return time.Time{}
	case []byte:
		if t, err := time.Parse(sqliteTime, string(v)); err == nil {
			return t.UTC()
		}
		return time.Time{}
	case nil:
		return time.Time{}
	default:
		// Named rather than left to fall through a type switch's silent end:
		// a new driver type arriving here is a fact worth knowing, and the zero
		// time is the safe answer while we do not know it.
		return time.Time{}
	}
}
