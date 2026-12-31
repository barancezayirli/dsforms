package access

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"

	"github.com/google/uuid"
)

// RefreshTokenPrefix marks a Formward OAuth refresh token on sight, for the same
// reason APITokenPrefix exists: a leaked one should be recognisable as a
// credential by a human and a secret scanner.
const RefreshTokenPrefix = "fwr_"

// Lifetimes of what the authorization server issues.
const (
	// AuthCodeTTL is short because a code only has to survive one redirect and
	// one back-channel request.
	AuthCodeTTL = time.Minute
	// AccessTokenTTL bounds what a stolen access token is worth.
	AccessTokenTTL = time.Hour
	// RefreshTokenTTL is how long a connected client may sit idle. Each refresh
	// issues a new one with a fresh lifetime.
	RefreshTokenTTL = 30 * 24 * time.Hour
	// UnusedClientTTL is how long a self-registered client is kept with no live
	// grant. A real client registers and is approved within the same minute, so
	// an hour is generous; registration is open to anyone, and a short life is
	// what keeps it from being a way to fill the database.
	UnusedClientTTL = time.Hour
	// SpentCodeRetention is how long a redeemed code is kept after it expires,
	// so a late replay is still recognised as one and revokes what it issued.
	SpentCodeRetention = 24 * time.Hour
)

var (
	// ErrCodeReused is a second presentation of an authorization code. What the
	// code issued has already been revoked when this is returned.
	ErrCodeReused = errors.New("authorization code already used")
	// ErrRefreshReused is a rotated-out refresh token presented again. The
	// whole grant has already been revoked when this is returned.
	ErrRefreshReused = errors.New("refresh token already used")
	// ErrCodeRejected is a code the caller's checks refused (PKCE, client,
	// redirect URI, resource). The code is spent all the same.
	ErrCodeRejected = errors.New("authorization code rejected")
	// ErrRevokeFailed is joined to ErrCodeReused or ErrRefreshReused when the
	// replay was detected but revoking what it issued failed. Those tokens may
	// still be live; the caller must say so loudly, not as routine noise.
	ErrRevokeFailed = errors.New("revoking after a replay failed")
)

// OAuthClient is a self-registered MCP client.
type OAuthClient struct {
	ID           string
	Name         string
	RedirectURIs []string
	GrantTypes   []string
	CreatedAt    time.Time
}

// AuthCode is what an authorization code stands for: the consent the operator
// gave, and the request it was given to. It is the input to CreateAuthCode and
// what ExchangeAuthCode hands its caller's check; the grant is always written
// from the stored row, never from a struct a caller could have changed.
type AuthCode struct {
	ClientID      string
	UserID        string
	RedirectURI   string
	CodeChallenge string
	Resource      string
	Scopes        []string
	FormIDs       []string
}

// OAuthGrant is one approved connection, as Connected apps shows it.
type OAuthGrant struct {
	ID         string
	ClientID   string
	ClientName string
	// RedirectURI is the address the approved code was delivered to — the one
	// the operator saw on the consent page, not merely the client's first
	// registered one.
	RedirectURI string
	Scopes      []string
	FormIDs     []string
	CreatedAt   time.Time
	LastUsedAt  time.Time
	// UserID is who let it in.
	UserID string
}

// Scope is the set of forms this grant reaches, read the same way as a token's.
func (g OAuthGrant) Scope() FormScope {
	return ParseFormScope(strings.Join(g.FormIDs, ","))
}

// TokenPair is what the token endpoint hands a client.
type TokenPair struct {
	GrantID   string
	Access    string
	Refresh   string
	ExpiresIn time.Duration
	Scopes    []string
}

// CreateOAuthClient registers a client. redirect_uris is stored newline-joined,
// which is safe only because every URI has passed oauth.ValidateRedirectURI:
// url.Parse refuses control characters, so none can contain a newline.
func (s *Accounts) CreateOAuthClient(name string, redirectURIs, grantTypes []string) (OAuthClient, error) {
	c, err := insertOAuthClient(s.conn(), s.now(), name, redirectURIs, grantTypes)
	if err != nil {
		return OAuthClient{}, fmt.Errorf("create oauth client: %w", err)
	}
	return c, nil
}

// insertOAuthClient is the one way an oauth_clients row is written.
func insertOAuthClient(q dbconn.ExecQuerier, at time.Time, name string, redirectURIs, grantTypes []string) (OAuthClient, error) {
	c := OAuthClient{
		ID:           uuid.New().String(),
		Name:         name,
		RedirectURIs: redirectURIs,
		GrantTypes:   grantTypes,
		CreatedAt:    at.UTC().Truncate(time.Second),
	}
	_, err := q.Exec(
		"INSERT INTO oauth_clients (id, name, redirect_uris, grant_types, created_at) VALUES (?, ?, ?, ?, ?)",
		c.ID, c.Name, strings.Join(redirectURIs, "\n"), joinScopes(grantTypes), dbconn.Timestamp(c.CreatedAt),
	)
	if err != nil {
		return OAuthClient{}, err
	}
	return c, nil
}

// GetOAuthClient returns a registered client, or ErrNotFound.
func (s *Accounts) GetOAuthClient(id string) (OAuthClient, error) {
	var c OAuthClient
	var uris, grants string
	err := s.conn().QueryRow(
		"SELECT id, name, redirect_uris, grant_types, created_at FROM oauth_clients WHERE id = ?", id,
	).Scan(&c.ID, &c.Name, &uris, &grants, &c.CreatedAt)
	if err != nil {
		return OAuthClient{}, fmt.Errorf("get oauth client: %w", err)
	}
	c.RedirectURIs = strings.Split(uris, "\n")
	c.GrantTypes = splitScopes(grants)
	return c, nil
}

// MakeRoomForOAuthClient keeps the number of clients with no live grant below
// max, deleting the oldest first, and reports how many went.
//
// Registration is open, so this is what bounds it. Evicting the oldest rather
// than refusing new registrations means a flood cannot lock legitimate clients
// out: a real client registers and is approved within a minute, so it is never
// the oldest for long. A client with a grant is never evicted.
func (s *Accounts) MakeRoomForOAuthClient(max int) (int64, error) {
	res, err := s.conn().Exec(
		"DELETE FROM oauth_clients WHERE id IN ("+
			"SELECT id FROM oauth_clients WHERE id NOT IN (SELECT client_id FROM oauth_grants) "+
			"ORDER BY created_at DESC, id DESC LIMIT -1 OFFSET ?)",
		max-1,
	)
	if err != nil {
		return 0, fmt.Errorf("make room for oauth client: %w", err)
	}
	n, err := dbconn.Changed(res, nil)
	if err != nil {
		return 0, fmt.Errorf("make room for oauth client: %w", err)
	}
	return int64(n), nil
}

// CreateAuthCode records an approved authorization request and returns the
// code, which is the only time it exists outside the client.
func (s *Accounts) CreateAuthCode(c AuthCode) (string, error) {
	raw, err := newSecret("")
	if err != nil {
		return "", fmt.Errorf("create auth code: %w", err)
	}
	of := s.stamp(s.asking())
	_, err = s.conn().Exec(
		"INSERT INTO oauth_auth_codes (code_hash, client_id, user_id, redirect_uri, code_challenge, resource, scopes, form_ids, expires_at"+of.column+") "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?"+of.mark+")",
		append([]any{hashToken(raw), c.ClientID, c.UserID, c.RedirectURI, c.CodeChallenge, c.Resource,
			joinScopes(c.Scopes), joinScopes(c.FormIDs), dbconn.Timestamp(s.now().Add(AuthCodeTTL))}, of.args...)...,
	)
	if err != nil {
		return "", fmt.Errorf("create auth code: %w", err)
	}
	return raw, nil
}

// ExchangeAuthCode redeems a code and, if accept approves it, issues the grant
// and its first tokens — all in one transaction.
//
// One transaction is the point. Redeeming and issuing separately left a window
// in which a replay saw the code spent but no grant yet, revoked nothing, and
// the grant was issued anyway behind it.
//
// The code is spent before accept runs, so a refused check burns it too: an
// attacker holding an intercepted code gets one guess at the verifier.
//   - unknown or expired: ErrNotFound
//   - seen before: ErrCodeReused, after revoking what it issued (RFC 6749
//     §4.1.2) — the replay may be the attacker, and the tokens out may be theirs
//   - refused by accept: ErrCodeRejected
//
// A spent code is recognised for SpentCodeRetention past its expiry, so a late
// replay is still treated as one. Issuing replaces any grant the same user
// already gave the same client: a client that reconnects would otherwise leave
// its old grant's tokens live behind the new one. Another user's grant for the
// same client is theirs and is left alone.
func (s *Accounts) ExchangeAuthCode(raw string, accept func(AuthCode) bool) (TokenPair, error) {
	if raw == "" {
		return TokenPair{}, fmt.Errorf("exchange auth code: %w", ErrNotFound)
	}
	tx, err := s.conn().Begin()
	if err != nil {
		return TokenPair{}, fmt.Errorf("exchange auth code: %w", err)
	}
	defer dbconn.Undo(tx, "exchange auth code")

	hash := hashToken(raw)
	var c AuthCode
	var scopes, formIDs, grantID string
	var used, live bool
	// used is decided by whether the column is set, never by whether it parses:
	// an unparseable timestamp must not read as "unused" and let a replay in.
	only, asking := s.onlyWhenAsked("organization_id")
	err = tx.QueryRow(
		"SELECT client_id, user_id, redirect_uri, code_challenge, resource, scopes, form_ids, grant_id, "+
			"used_at != '', expires_at > ? FROM oauth_auth_codes WHERE code_hash = ?"+only,
		append([]any{s.moment(), hash}, asking...)...,
	).Scan(&c.ClientID, &c.UserID, &c.RedirectURI, &c.CodeChallenge, &c.Resource, &scopes, &formIDs, &grantID, &used, &live)
	if err != nil {
		return TokenPair{}, fmt.Errorf("exchange auth code: %w", err)
	}
	c.Scopes = splitScopes(scopes)
	c.FormIDs = splitScopes(formIDs)

	if used {
		return TokenPair{}, replayed(tx, grantID, ErrCodeReused)
	}
	if !live {
		return TokenPair{}, fmt.Errorf("exchange auth code: %w", ErrNotFound)
	}

	// Single use rests on the row, not on lock timing: only the request whose
	// UPDATE changes it may go on.
	res, err := tx.Exec("UPDATE oauth_auth_codes SET used_at = ? WHERE code_hash = ? AND used_at = ''",
		s.moment(), hash)
	if err != nil {
		return TokenPair{}, fmt.Errorf("exchange auth code: %w", err)
	}
	if n, err := dbconn.Changed(res, nil); err != nil || n != 1 {
		return TokenPair{}, fmt.Errorf("exchange auth code: %w", ErrCodeReused)
	}

	if !accept(c) {
		if err := tx.Commit(); err != nil {
			return TokenPair{}, fmt.Errorf("exchange auth code: %w", err)
		}
		return TokenPair{}, ErrCodeRejected
	}

	// The grant is of the organization the code was allowed in, whoever exchanges it.
	organization, err := s.organizationOf(tx, "SELECT organization_id FROM oauth_auth_codes WHERE code_hash = ?", hash)
	if err != nil {
		return TokenPair{}, fmt.Errorf("exchange auth code: %w", err)
	}
	of := s.stamp(organization)
	if err := replaceGrants(tx, c.ClientID, c.UserID, of); err != nil {
		return TokenPair{}, fmt.Errorf("exchange auth code: replacing the earlier grant: %w", err)
	}
	if s.shared {
		if err := roomForGrant(tx, c.UserID, organization, c.ClientID); err != nil {
			return TokenPair{}, fmt.Errorf("exchange auth code: %w", err)
		}
	}
	grantID = uuid.New().String()
	if _, err := tx.Exec(
		"INSERT INTO oauth_grants (id, client_id, user_id, redirect_uri, scopes, form_ids, created_at"+of.column+") VALUES (?, ?, ?, ?, ?, ?, ?"+of.mark+")",
		append([]any{grantID, c.ClientID, c.UserID, c.RedirectURI, scopes, formIDs, s.moment()}, of.args...)...,
	); err != nil {
		return TokenPair{}, fmt.Errorf("exchange auth code: %w", err)
	}
	if _, err := tx.Exec("UPDATE oauth_auth_codes SET grant_id = ? WHERE code_hash = ?", grantID, hash); err != nil {
		return TokenPair{}, fmt.Errorf("exchange auth code: %w", err)
	}
	pair, err := s.mintTokens(tx, grantID)
	if err != nil {
		return TokenPair{}, fmt.Errorf("exchange auth code: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return TokenPair{}, fmt.Errorf("exchange auth code: %w", err)
	}
	return pair, nil
}

// replayed revokes what a replayed credential issued and returns sentinel. If
// the revocation fails, ErrRevokeFailed is joined in, because the tokens it
// meant to kill may still be live.
func replayed(tx *sql.Tx, grantID string, sentinel error) error {
	if grantID == "" {
		return sentinel
	}
	if err := revokeGrant(tx, grantID); err != nil {
		return errors.Join(sentinel, ErrRevokeFailed, err)
	}
	if err := tx.Commit(); err != nil {
		return errors.Join(sentinel, ErrRevokeFailed, err)
	}
	return sentinel
}

// RefreshGrant rotates a refresh token: it is spent, and a new access and
// refresh token are issued under the same grant.
//
// The token is bound to the client it was issued to; from any other client it
// is ErrNotFound and is not spent. A token already spent is ErrRefreshReused,
// and the whole grant is revoked first: two parties hold it and there is no
// telling which is legitimate.
//
// The previous access token is left to run out its hour. Deleting it would fail
// a request the client had in flight while it refreshed.
func (s *Accounts) RefreshGrant(raw, clientID string) (TokenPair, error) {
	if raw == "" {
		return TokenPair{}, fmt.Errorf("refresh grant: %w", ErrNotFound)
	}
	tx, err := s.conn().Begin()
	if err != nil {
		return TokenPair{}, fmt.Errorf("refresh grant: %w", err)
	}
	defer dbconn.Undo(tx, "refresh grant")

	hash := hashToken(raw)
	var grantID, grantClient string
	var used bool
	// used by whether it is set, never by whether it parses; see ExchangeAuthCode.
	only, asking := s.onlyWhenAsked("g.organization_id")
	err = tx.QueryRow(
		"SELECT r.grant_id, g.client_id, r.used_at != '' FROM oauth_refresh_tokens r "+
			"JOIN oauth_grants g ON g.id = r.grant_id "+
			"WHERE r.token_hash = ? AND r.expires_at > ?"+only,
		append([]any{hash, s.moment()}, asking...)...,
	).Scan(&grantID, &grantClient, &used)
	if err != nil {
		return TokenPair{}, fmt.Errorf("refresh grant: %w", err)
	}
	if grantClient != clientID {
		return TokenPair{}, fmt.Errorf("refresh grant: %w", ErrNotFound)
	}

	if used {
		return TokenPair{}, replayed(tx, grantID, ErrRefreshReused)
	}

	res, err := tx.Exec("UPDATE oauth_refresh_tokens SET used_at = ? WHERE token_hash = ? AND used_at = ''",
		s.moment(), hash)
	if err != nil {
		return TokenPair{}, fmt.Errorf("refresh grant: %w", err)
	}
	if n, err := dbconn.Changed(res, nil); err != nil || n != 1 {
		return TokenPair{}, fmt.Errorf("refresh grant: %w", ErrRefreshReused)
	}
	pair, err := s.mintTokens(tx, grantID)
	if err != nil {
		return TokenPair{}, fmt.Errorf("refresh grant: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return TokenPair{}, fmt.Errorf("refresh grant: %w", err)
	}
	return pair, nil
}

// mintTokens issues an access token and a refresh token for a grant, reading
// the scopes, forms and client name from the grant itself so a refresh can
// never widen what was consented to.
func (s *Accounts) mintTokens(tx *sql.Tx, grantID string) (TokenPair, error) {
	var userID, scopes, formIDs, clientName string
	err := tx.QueryRow(
		"SELECT g.user_id, g.scopes, g.form_ids, c.name FROM oauth_grants g "+
			"JOIN oauth_clients c ON c.id = g.client_id WHERE g.id = ?",
		grantID,
	).Scan(&userID, &scopes, &formIDs, &clientName)
	if err != nil {
		return TokenPair{}, err
	}

	organization, err := s.organizationOf(tx, "SELECT organization_id FROM oauth_grants WHERE id = ?", grantID)
	if err != nil {
		return TokenPair{}, err
	}
	access, _, err := insertAPIToken(tx, s.now(), userID, clientName, splitScopes(scopes), splitScopes(formIDs), AccessTokenTTL, grantID, s.stamp(organization))
	if err != nil {
		return TokenPair{}, err
	}
	refresh, err := newSecret(RefreshTokenPrefix)
	if err != nil {
		return TokenPair{}, err
	}
	if _, err := tx.Exec(
		"INSERT INTO oauth_refresh_tokens (token_hash, grant_id, expires_at) VALUES (?, ?, ?)",
		hashToken(refresh), grantID, dbconn.Timestamp(s.now().Add(RefreshTokenTTL)),
	); err != nil {
		return TokenPair{}, err
	}
	return TokenPair{
		GrantID:   grantID,
		Access:    access,
		Refresh:   refresh,
		ExpiresIn: AccessTokenTTL,
		Scopes:    splitScopes(scopes),
	}, nil
}

// replaceGrants revokes every grant one user gave one client, in one organization
// where there are many.
func replaceGrants(tx *sql.Tx, clientID, userID string, of stamp) error {
	ids, err := dbconn.All(tx, dbconn.Text, "SELECT id FROM oauth_grants WHERE client_id = ? AND user_id = ?"+of.same, append([]any{clientID, userID}, of.args...)...)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := revokeGrant(tx, id); err != nil {
			return err
		}
	}
	return nil
}

// EndGrant removes a connected app's grant and everything it issued, within the write
// that has asked whether it may.
func EndGrant(q dbconn.ExecQuerier, grantID string) error { return revokeGrant(q, grantID) }

// revokeGrant removes a grant and everything it issued. Its refresh tokens go
// by the foreign key; its access tokens are deleted explicitly, because
// api_tokens.grant_id was added by ALTER with an empty-string default, and
// SQLite only allows an ALTER-added foreign key whose default is NULL.
func revokeGrant(q dbconn.ExecQuerier, grantID string) error {
	if _, err := q.Exec("DELETE FROM api_tokens WHERE grant_id = ?", grantID); err != nil {
		return err
	}
	_, err := q.Exec("DELETE FROM oauth_grants WHERE id = ?", grantID)
	return err
}

// ListOAuthGrants returns one user's connected clients, newest first.
func (s *Accounts) ListOAuthGrants(userID string) ([]OAuthGrant, error) {
	mine, of := s.mine("g.organization_id")
	return s.grants("g.user_id = ?"+mine, append([]any{userID}, of...)...)
}

// EveryGrant is everybody's connected apps in the organization that asks a shared
// database, newest first, each with who let it in. Who may see which is the caller's to say.
func EveryGrant(s *Accounts) ([]OAuthGrant, error) {
	mine, of := s.mine("g.organization_id")
	return s.grants("1 = 1"+mine, of...)
}

// grants lists the connected apps that where finds.
func (s *Accounts) grants(where string, args ...any) ([]OAuthGrant, error) {
	out, err := dbconn.All(s.conn(), func(row dbconn.RowScanner) (g OAuthGrant, err error) {
		var scopes, formIDs string
		var lastUsed any
		if err := row.Scan(&g.ID, &g.ClientID, &g.ClientName, &g.RedirectURI, &scopes, &formIDs, &g.CreatedAt, &lastUsed, &g.UserID); err != nil {
			return g, err
		}
		g.Scopes = splitScopes(scopes)
		g.FormIDs = splitScopes(formIDs)
		g.LastUsedAt = dbconn.TimeValue(lastUsed)
		return g, nil
	},
		"SELECT g.id, g.client_id, c.name, g.redirect_uri, g.scopes, g.form_ids, g.created_at, g.last_used_at, g.user_id "+
			"FROM oauth_grants g JOIN oauth_clients c ON c.id = g.client_id "+
			"WHERE "+where+" ORDER BY g.created_at DESC, g.id",
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("list oauth grants: %w", err)
	}
	return out, nil
}

// RevokeOAuthGrant disconnects one of a user's clients and reports whether a
// grant went. Scoped by owner, like DeleteAPIToken: the id arrives from a form
// post.
func (s *Accounts) RevokeOAuthGrant(userID, id string) (gone bool, err error) {
	err = dbconn.Write(s.conn(), "revoke oauth grant", func(tx *sql.Tx) error {
		var found string
		mine, of := s.mine("organization_id")
		err := tx.QueryRow("SELECT id FROM oauth_grants WHERE id = ? AND user_id = ?"+mine, append([]any{id, userID}, of...)...).Scan(&found)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("revoke oauth grant: %w", err)
		}
		if err := revokeGrant(tx, found); err != nil {
			return fmt.Errorf("revoke oauth grant: %w", err)
		}
		gone = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return gone, nil
}

// CleanExpiredOAuth removes what can no longer be used: codes past
// SpentCodeRetention, expired refresh tokens, expired OAuth access tokens, and
// clients with no live grant older than UnusedClientTTL.
//
// Spent refresh tokens are kept until their own expiry, and spent codes for a
// day past theirs, since replay detection depends on recognising them. Grants
// are kept: they are the operator's record of a connection and go only when
// revoked — and a client with a grant is never pruned. Hand-made tokens are
// never touched, expired or not; those are the operator's to see and revoke.
//
// Every statement runs even if an earlier one fails, so one bad table cannot
// stop the client pruning that keeps registration open.
func (s *Accounts) CleanExpiredOAuth() error { return s.clean(0) }

// CleanKeepingAccess is CleanExpiredOAuth that keeps an app's access for so long after it ran out, so that the
// app can still be told that it did, and renews it.
func CleanKeepingAccess(s *Accounts, after time.Duration) error { return s.clean(after) }

func (s *Accounts) clean(accessKept time.Duration) error {
	codeCutoff := dbconn.Timestamp(s.now().Add(-SpentCodeRetention))
	clientCutoff := dbconn.Timestamp(s.now().Add(-UnusedClientTTL))
	// In a shared database an app stays as long as somebody may still let it in, and
	// from its code to its access.
	clients := "DELETE FROM oauth_clients WHERE created_at < ? AND id NOT IN (SELECT client_id FROM oauth_grants)"
	if s.shared {
		clients = "DELETE FROM oauth_clients WHERE created_at < ? AND " + waitsToBeLetIn + " AND " + notLookedAt
	}
	clientArgs := []any{clientCutoff}
	if s.shared {
		clientArgs = append(clientArgs, s.moment(), s.moment())
	}
	stmts := []struct {
		query string
		args  []any
	}{
		{"DELETE FROM oauth_auth_codes WHERE expires_at <= ?", []any{codeCutoff}},
		{"DELETE FROM oauth_refresh_tokens WHERE expires_at <= ?", []any{s.moment()}},
		{"DELETE FROM api_tokens WHERE grant_id != '' AND expires_at != '' AND expires_at <= ?",
			[]any{dbconn.Timestamp(s.now().Add(-accessKept))}},
		{clients, clientArgs},
	}
	var errs []error
	if s.shared {
		stmts = append(stmts, struct {
			query string
			args  []any
		}{"DELETE FROM oauth_looks WHERE until <= ?", []any{s.moment()}})
	}
	for _, st := range stmts {
		if _, err := s.conn().Exec(st.query, st.args...); err != nil {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("clean expired oauth: %w", err)
	}
	return nil
}
