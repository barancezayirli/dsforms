package access

import (
	"database/sql"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"

	"github.com/google/uuid"

	"github.com/barancezayirli/formward/internal/sender"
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
	// GrantID is the consent of the app that the token is of, "" for one that a person made. An
	// app gets a new token within the hour, so it is known by this.
	GrantID string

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

// Scope is the set of forms this token may reach.
//
// A method because "empty means every form" is a convention, and a convention
// re-derived at each call site is one that will be got backwards somewhere. ParseFormScope owns it; this is how callers get to
// it without touching the column format.
func (t APIToken) Scope() FormScope {
	return ParseFormScope(strings.Join(t.FormIDs, ","))
}

// apiTokenColumns is the shared select list, in the order scanAPIToken reads it.
const apiTokenColumns = `id, user_id, name, scopes, form_ids, created_at, last_used_at, expires_at, grant_id`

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
func scanAPIToken(sc dbconn.RowScanner) (APIToken, error) {
	var t APIToken
	var scopes, formIDs string
	var lastUsed, expires any
	if err := sc.Scan(&t.ID, &t.UserID, &t.Name, &scopes, &formIDs, &t.CreatedAt, &lastUsed, &expires, &t.GrantID); err != nil {
		return APIToken{}, err
	}
	t.Scopes = splitScopes(scopes)
	t.FormIDs = splitScopes(formIDs)
	t.LastUsedAt = dbconn.TimeValue(lastUsed)
	t.ExpiresAt = dbconn.TimeValue(expires)
	return t, nil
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
func (s *Accounts) CreateAPIToken(userID, name string, scopes, formIDs []string, expiry time.Duration) (string, APIToken, error) {
	if !s.shared {
		raw, tok, err := insertAPIToken(s.conn(), s.now(), userID, name, scopes, formIDs, expiry, "", stamp{})
		if err != nil {
			return "", APIToken{}, fmt.Errorf("create api token: %w", err)
		}
		return raw, tok, nil
	}
	// Somebody has so many of their own in an organization. One that ran out doesn't count.
	var raw string
	var tok APIToken
	err := dbconn.Write(s.conn(), "create api token", func(tx *sql.Tx) (err error) {
		var there int
		if err := tx.QueryRow("SELECT count(*) FROM api_tokens WHERE user_id = ? AND organization_id = ? AND grant_id = '' AND "+unexpired,
			userID, s.asking(), s.moment()).Scan(&there); err != nil {
			return fmt.Errorf("create api token: %w", err)
		}
		if there >= MostTokens {
			return ErrManyTokens
		}
		if raw, tok, err = insertAPIToken(tx, s.now(), userID, name, scopes, formIDs, expiry, "", s.stamp(s.asking())); err != nil {
			return fmt.Errorf("create api token: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", APIToken{}, err
	}
	return raw, tok, nil
}

// insertAPIToken is the one way an api_tokens row is written, by hand or by an
// OAuth grant, so a token from either path is the same thing to everything
// that reads it. q is the database or a transaction. grantID is "" for a token
// minted by hand. of says whose it is where that is asked.
func insertAPIToken(q dbconn.ExecQuerier, at time.Time, userID, name string, scopes, formIDs []string, expiry time.Duration, grantID string, of stamp) (string, APIToken, error) {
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
		Name:      sender.TrimBlank(name),
		Scopes:    splitScopes(joinScopes(scopes)),
		FormIDs:   splitScopes(joinScopes(formIDs)),
		CreatedAt: at.UTC().Truncate(time.Second),
	}
	// Written explicitly rather than left to the column default, so the returned
	// struct carries the same instant as the stored row.
	expiresAt := ""
	if expiry != 0 {
		tok.ExpiresAt = tok.CreatedAt.Add(expiry)
		expiresAt = dbconn.Timestamp(tok.ExpiresAt)
	}

	_, err = q.Exec(
		"INSERT INTO api_tokens (id, user_id, name, token_hash, scopes, form_ids, created_at, expires_at, grant_id"+of.column+") "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?"+of.mark+")",
		append([]any{tok.ID, tok.UserID, tok.Name, hashToken(raw), joinScopes(scopes), joinScopes(formIDs),
			dbconn.Timestamp(tok.CreatedAt), expiresAt, grantID}, of.args...)...,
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
func (s *Accounts) GetAPIToken(raw string) (APIToken, error) {
	if raw == "" {
		return APIToken{}, fmt.Errorf("get api token: %w", ErrNotFound)
	}
	mine, of := s.mine("organization_id")
	tok, err := scanAPIToken(s.conn().QueryRow(
		"SELECT "+apiTokenColumns+" FROM api_tokens WHERE "+liveToken+mine,
		append([]any{hashToken(raw), s.moment()}, of...)...,
	))
	if err != nil {
		return APIToken{}, fmt.Errorf("get api token: %w", err)
	}
	return tok, nil
}

// liveToken is what finds a token by the hash of its raw value, while it has not expired.
const liveToken = "token_hash = ? AND " + unexpired

// unexpired says of a token that it has not run out, at the moment that is sent with it.
const unexpired = "(expires_at = '' OR expires_at > ?)"

// ListAPITokens returns one user's hand-made tokens, newest first. It cannot
// return another user's, and there is no unscoped variant on purpose.
//
// Access tokens issued through OAuth are left out: one is minted every hour a
// connected client refreshes, and they would bury the operator's own. Their
// grant is listed instead, by ListOAuthGrants.
func (s *Accounts) ListAPITokens(userID string) ([]APIToken, error) {
	mine, of := s.mine("organization_id")
	return s.handMade("user_id = ?"+mine, append([]any{userID}, of...)...)
}

// EveryToken is ListAPITokens for everybody's in the organization that asks a shared
// database. Who may see which is the caller's to say.
func EveryToken(s *Accounts) ([]APIToken, error) {
	mine, of := s.mine("organization_id")
	return s.handMade("1 = 1"+mine, of...)
}

// handMade lists the hand-made tokens that where finds, newest first.
func (s *Accounts) handMade(where string, args ...any) ([]APIToken, error) {
	out, err := dbconn.All(s.conn(), scanAPIToken,
		"SELECT "+apiTokenColumns+" FROM api_tokens WHERE "+where+" AND grant_id = '' ORDER BY created_at DESC, id",
		args...,
	)
	if err != nil {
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
func (s *Accounts) DeleteAPIToken(userID, id string) (bool, error) {
	mine, of := s.mine("organization_id")
	n, err := dbconn.Changed(s.conn().Exec("DELETE FROM api_tokens WHERE user_id = ? AND id = ?"+mine, append([]any{userID, id}, of...)...))
	if err != nil {
		return false, fmt.Errorf("delete api token: %w", err)
	}
	return n > 0, nil
}

// recordUses writes down the uses of many tokens in one write. uses is asked for them once the
// turn to write is there. A token whose use is refused is left as it was, the log has it,
// and the others are written. Where the write fails as a whole what it had goes with the next
// one (underway.Gathered).
func (s *Accounts) recordUses(uses func() map[string]time.Time) {
	var all map[string]time.Time
	err := dbconn.Write(s.conn(), "record the last uses", func(tx *sql.Tx) error {
		all = uses()
		for id, at := range all {
			if _, err := tx.Exec("SAVEPOINT one_use"); err != nil {
				return err
			}
			if err := recordUse(tx, id, at); err != nil {
				log.Printf("recording the last use of token %s: %v", id, err)
				delete(all, id)
				if _, err := tx.Exec("ROLLBACK TO one_use"); err != nil {
					return err
				}
			}
			if _, err := tx.Exec("RELEASE one_use"); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		log.Printf("recording the last use of %d tokens: %v", len(uses()), err)
		return
	}
	clear(all)
}

// recordUse writes down a use of a token. A newer use that is already written down stays.
//
// An OAuth access token also stamps its grant. The token itself rotates out
// within the hour, taking its own last_used_at with it; the grant is what the
// operator looks at to tell a connection in use from a forgotten one.
func recordUse(tx dbconn.ExecQuerier, id string, at time.Time) error {
	now := dbconn.Timestamp(at)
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
	return nil
}

// TouchAPITokenLater records that a token was just used, without holding up the
// request: it was already authenticated, so a failure is a log line. One write
// has all tokens that were used meanwhile, and records the last use there was of
// each when its turn comes. A stop waits for it.
func (s *Accounts) TouchAPITokenLater(id string) {
	s.uses.Later(s.Work, "token use", id, s.now(), s.recordUses)
}

// EndedToken says whether raw is a token of this person's that is there and has run out. Whoever holds one is
// told to renew it, and is no stranger.
func (s *Accounts) EndedToken(userID, raw string) (ended bool, err error) {
	mine, of := s.mine("organization_id")
	err = s.conn().QueryRow("SELECT EXISTS (SELECT 1 FROM api_tokens WHERE token_hash = ? AND user_id = ? AND NOT "+
		unexpired+mine+")", append([]any{hashToken(raw), userID, s.moment()}, of...)...).Scan(&ended)
	if err != nil {
		return false, fmt.Errorf("whether a token has run out: %w", err)
	}
	return ended, nil
}

// TouchAPIToken is TouchAPITokenLater that has written when it returns: for a token that is used seldom,
// whose person sees at once that it was.
func (s *Accounts) TouchAPIToken(id string) error {
	return dbconn.Write(s.conn(), "record the last use", func(tx *sql.Tx) error { return recordUse(tx, id, s.now()) })
}
