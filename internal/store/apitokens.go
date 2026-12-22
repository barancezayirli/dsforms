package store

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/safe"
	"github.com/google/uuid"
)

// APITokenPrefix marks a Formward API token on sight.
//
// It is not a security control — the entropy is entirely in the part after it.
// It exists so a token pasted into a config file, a log, or a commit is
// recognisable as a credential by a human and by a secret scanner, which is how
// a leaked one gets revoked before it is used.
const APITokenPrefix = "fwd_"

// APIToken is one API credential, as read back. It deliberately has no field for
// the token itself: the raw value exists only in the return of CreateAPIToken
// and in the client that stored it.
type APIToken struct {
	ID     string
	UserID string
	Name   string

	// Scopes is what this token may do. Stored as one comma-separated column and
	// returned already split. The store does not validate the values — it does
	// not own the vocabulary — so an unrecognised scope arrives here intact and
	// is refused at the point of use. That direction matters: a scope this layer
	// does not understand must grant nothing, never everything.
	Scopes []string

	// FormIDs bounds the token to these forms. Empty means every form, and it
	// has to: that is what the column holds for every token minted before
	// scoping existed, and an upgrade that silently revoked live credentials
	// would be worse than the feature is good. Read it through Scope() rather
	// than testing the slice, so that reading lives in one place.
	FormIDs []string

	CreatedAt time.Time

	// LastUsedAt is the zero time until the token is first presented. It is what
	// lets an operator tell a token they forgot about from one in daily use.
	LastUsedAt time.Time

	// ExpiresAt is the zero time for a token that never expires.
	ExpiresAt time.Time
}

// Expired reports whether the token's expiry has passed at the given time. A
// token with no expiry is never expired.
//
// A method rather than a comparison at each call site, because "zero means
// never" is exactly the kind of convention that gets forgotten by the third
// caller — and forgetting it here reads as "expired in 1970".
func (t APIToken) Expired(now time.Time) bool {
	return !t.ExpiresAt.IsZero() && !now.Before(t.ExpiresAt)
}

// Scope is the set of forms this token may reach.
//
// A method for the same reason Expired is one: "empty means every form" is a
// convention, and a convention re-derived at each call site is one that will be
// got backwards somewhere. ParseFormScope owns it; this is how callers get to
// it without touching the column format.
func (t APIToken) Scope() FormScope {
	return ParseFormScope(strings.Join(t.FormIDs, ","))
}

// apiTokenColumns is the shared select list, in the order scanAPIToken reads it.
const apiTokenColumns = `id, user_id, name, scopes, form_ids, created_at, last_used_at, expires_at`

// scanAPIToken reads one row of apiTokenColumns.
//
// last_used_at and expires_at are scanned into `any`, not into a string or a
// time.Time, because this driver returns *both* types from one column. The
// column is declared DATETIME, so modernc.org/sqlite converts a parseable value
// to a time.Time — but the "unset" value for these two is ” rather than NULL,
// and that comes back as a plain string.
//
// Scanning either concrete type is therefore wrong in one direction and silently
// so. A *string gets database/sql's conversion of the time.Time, which is
// Go's "2026-09-19 00:54:48 +0000 UTC" layout, not the sqliteTime layout it was
// written in — so it parses to the zero time and every token reads as never
// used. That is not hypothetical: it is what this function did until
// TestTouchAPITokenRecordsLastUse caught it. A *time.Time fails outright on ”.
//
// Pinned by TestTheDriverReturnsTimeOrStringFromADatetimeColumn, because this is
// the driver's behaviour rather than ours, and it is the kind of thing that
// changes under a dependency bump without any of our own code moving.
func scanAPIToken(sc rowScanner) (APIToken, error) {
	var t APIToken
	var scopes, formIDs string
	var lastUsed, expires any
	if err := sc.Scan(&t.ID, &t.UserID, &t.Name, &scopes, &formIDs, &t.CreatedAt, &lastUsed, &expires); err != nil {
		return APIToken{}, err
	}
	t.Scopes = splitScopes(scopes)
	t.FormIDs = splitScopes(formIDs)
	t.LastUsedAt = sqliteTimeValue(lastUsed)
	t.ExpiresAt = sqliteTimeValue(expires)
	return t, nil
}

// sqliteTimeValue reads a timestamp column that may be unset.
//
// Anything it cannot make sense of is the zero time. That is the safe direction
// for both fields it serves: an unreadable expiry must not become a real
// instant, since a wrong one is either a permanently dead token or — far worse —
// a permanently live one.
func sqliteTimeValue(v any) time.Time {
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

// splitScopes decodes the scopes column. Blank entries are dropped so that "",
// "read,", and " read " all mean the same thing, and nil is returned for none —
// a token with no scopes can do nothing, which is the safe reading of an empty
// column.
func splitScopes(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// joinScopes is splitScopes' inverse, normalising on the way in so the stored
// column is already in the form splitScopes returns.
func joinScopes(scopes []string) string {
	return strings.Join(splitScopes(strings.Join(scopes, ",")), ",")
}

// CreateAPIToken mints a token for a user and returns the raw value, which is
// the only time it exists outside the client.
//
// expiry of zero (or less than zero at the caller's risk) means the token never
// expires; a negative duration produces an already-expired token, which is what
// the tests use instead of sleeping.
// formIDs bounds the token to those forms; nil or empty means every form, and
// the admin form sends nil when the operator leaves it at "All forms".
func (s *Store) CreateAPIToken(userID, name string, scopes, formIDs []string, expiry time.Duration) (string, APIToken, error) {
	raw, tok, err := insertAPIToken(s.conn(), userID, name, scopes, formIDs, expiry, "")
	if err != nil {
		return "", APIToken{}, fmt.Errorf("create api token: %w", err)
	}
	return raw, tok, nil
}

// insertAPIToken is the one way an api_tokens row is written, by hand or by an
// OAuth grant, so a token from either path is the same thing to everything
// that reads it. q is the database or a transaction. grantID is "" for a token
// minted by hand.
func insertAPIToken(q execQuerier, userID, name string, scopes, formIDs []string, expiry time.Duration, grantID string) (string, APIToken, error) {
	if userID == "" {
		// The foreign key would not catch this: '' is a value, not a missing
		// one, and no users row has it — but neither does anything else, so the
		// token would be unrevokable by deleting any account.
		return "", APIToken{}, fmt.Errorf("userID must not be empty")
	}

	raw, err := newSecret(APITokenPrefix)
	if err != nil {
		return "", APIToken{}, err
	}

	tok := APIToken{
		ID:        uuid.New().String(),
		UserID:    userID,
		Name:      name,
		Scopes:    splitScopes(joinScopes(scopes)),
		FormIDs:   splitScopes(joinScopes(formIDs)),
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}
	// Written explicitly rather than left to the column default, so the returned
	// struct carries the same instant as the stored row.
	expiresAt := ""
	if expiry != 0 {
		tok.ExpiresAt = tok.CreatedAt.Add(expiry)
		expiresAt = sqliteTimestamp(tok.ExpiresAt)
	}

	_, err = q.Exec(
		"INSERT INTO api_tokens (id, user_id, name, token_hash, scopes, form_ids, created_at, expires_at, grant_id) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		tok.ID, tok.UserID, tok.Name, hashToken(raw), joinScopes(scopes), joinScopes(formIDs),
		sqliteTimestamp(tok.CreatedAt), expiresAt, grantID,
	)
	if err != nil {
		return "", APIToken{}, err
	}
	return raw, tok, nil
}

// GetAPIToken returns the token for a raw value, if it exists and has not
// expired. An unknown, revoked or expired token is ErrNotFound — the caller
// answers 401 for all three, and distinguishing them in the error would be a
// distinction available to whoever is guessing.
//
// The expiry guard needs both halves. expires_at is TEXT, so `expires_at >
// datetime('now')` compares strings: ” sorts below every real timestamp, and a
// guard written with that clause alone rejects exactly the tokens that never
// expire. The sessions table gets away with the single clause because every
// session has a real expiry.
func (s *Store) GetAPIToken(raw string) (APIToken, error) {
	if raw == "" {
		return APIToken{}, fmt.Errorf("get api token: %w", ErrNotFound)
	}
	tok, err := scanAPIToken(s.conn().QueryRow(
		"SELECT "+apiTokenColumns+" FROM api_tokens "+
			"WHERE token_hash = ? AND (expires_at = '' OR expires_at > datetime('now'))",
		hashToken(raw),
	))
	if err != nil {
		return APIToken{}, fmt.Errorf("get api token: %w", err)
	}
	return tok, nil
}

// ListAPITokens returns one user's hand-made tokens, newest first. It cannot
// return another user's, and there is no unscoped variant on purpose.
//
// Access tokens issued through OAuth are left out: one is minted every hour a
// connected client refreshes, and they would bury the operator's own. Their
// grant is listed instead, by ListOAuthGrants.
func (s *Store) ListAPITokens(userID string) ([]APIToken, error) {
	rows, err := s.conn().Query(
		"SELECT "+apiTokenColumns+" FROM api_tokens WHERE user_id = ? AND grant_id = '' ORDER BY created_at DESC, id",
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list api tokens: %w", err)
	}
	defer rows.Close()

	var out []APIToken
	for rows.Next() {
		tok, err := scanAPIToken(rows)
		if err != nil {
			return nil, fmt.Errorf("list api tokens: %w", err)
		}
		out = append(out, tok)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list api tokens: %w", err)
	}
	return out, nil
}

// DeleteAPIToken revokes one of a user's own tokens and reports whether a row
// went.
//
// Scoped by owner as well as by id, per AGENTS.md §5: the id arrives from a form
// post, and an id-only DELETE would revoke another user's credential and report
// success. Deleting nothing is not an error — a double-submitted revoke is the
// ordinary way to reach it.
func (s *Store) DeleteAPIToken(userID, id string) (bool, error) {
	res, err := s.conn().Exec("DELETE FROM api_tokens WHERE user_id = ? AND id = ?", userID, id)
	if err != nil {
		return false, fmt.Errorf("delete api token: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("delete api token: %w", err)
	}
	return n > 0, nil
}

// TouchAPIToken records that a token was just used.
//
// Callers treat a failure here as a log line, never as a failed request: the
// request was already authenticated, and refusing it because a bookkeeping
// column would not write turns a cosmetic problem into an outage.
//
// An OAuth access token also stamps its grant. The token itself rotates out
// within the hour, taking its own last_used_at with it; the grant is what the
// operator looks at to tell a connection in use from a forgotten one.
func (s *Store) TouchAPIToken(id string) error {
	at := time.Now()
	return s.recordUse(id, func() time.Time { return at })
}

// recordUse writes down a use of a token. at is asked for its time once the turn
// to write is there. A newer use that is already written down stays.
func (s *Store) recordUse(id string, at func() time.Time) error {
	tx, err := s.conn().Begin()
	if err != nil {
		return fmt.Errorf("touch api token: begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op once Commit succeeds
	now := sqliteTimestamp(at())
	if _, err := tx.Exec("UPDATE api_tokens SET last_used_at = ? WHERE id = ? AND last_used_at < ?", now, id, now); err != nil {
		return fmt.Errorf("touch api token: %w", err)
	}
	if _, err := tx.Exec(
		"UPDATE oauth_grants SET last_used_at = ? WHERE id = (SELECT grant_id FROM api_tokens WHERE id = ? AND grant_id != '') "+
			"AND last_used_at < ?",
		now, id, now,
	); err != nil {
		return fmt.Errorf("touch api token grant: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("touch api token: commit: %w", err)
	}
	return nil
}

// TouchAPITokenLater is TouchAPIToken without the wait for a turn to write, for a
// request that should not be held up by it. At most one such write waits for each
// token, and it records the last use there was when its turn comes. One that
// still waits when the program stops is lost: the time of a last use only informs.
func (s *Store) TouchAPITokenLater(id string) {
	s.touchMu.Lock()
	defer s.touchMu.Unlock()
	_, waits := s.touching[id]
	if s.touching == nil {
		s.touching = make(map[string]time.Time)
	}
	s.touching[id] = time.Now()
	if waits {
		return
	}
	go func() {
		taken := false
		take := func() time.Time {
			s.touchMu.Lock()
			defer s.touchMu.Unlock()
			at := s.touching[id]
			delete(s.touching, id)
			taken = true
			return at
		}
		safe.Do("record the last use of a token", func() {
			if err := s.recordUse(id, take); err != nil {
				log.Printf("recording the last use of token %s: %v", id, err)
			}
		})
		if !taken {
			take()
		}
	}()
}
