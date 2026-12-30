package access

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// The hosted service keeps the people of every organization in one database. There a
// token, a code and a connected app belong to one organization, which an install's file
// has no word for: its tables are as they were.

// Shared is the people of a database that MigrateShared has brought up to date. What
// belongs to an organization is made, found, listed and ended through Of alone; exchanging
// a code and renewing an app's access work here too, for the organization the code or the
// grant has.
func Shared(db *sql.DB) *Accounts {
	s := In(db)
	s.shared = true
	return s
}

// MigrateShared is Migrate for a database where the people of many organizations are.
func MigrateShared(db dbconn.ExecQuerier) error {
	if err := Migrate(db); err != nil {
		return err
	}
	return dbconn.Alter(db, []string{
		// 1 for an account that waits for its email to be verified (service.SignUp).
		"ALTER TABLE users ADD COLUMN waits INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE api_tokens ADD COLUMN organization_id TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE oauth_auth_codes ADD COLUMN organization_id TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE oauth_grants ADD COLUMN organization_id TEXT NOT NULL DEFAULT ''",
		// Where an app registered from.
		"ALTER TABLE oauth_clients ADD COLUMN place TEXT NOT NULL DEFAULT ''",
	}, []string{
		// Who has the question of which app open, and until when it can be answered.
		"CREATE TABLE IF NOT EXISTS oauth_looks (client_id TEXT NOT NULL, user_id TEXT NOT NULL, until DATETIME NOT NULL, PRIMARY KEY (client_id, user_id))",
		"CREATE INDEX IF NOT EXISTS idx_oauth_looks_user ON oauth_looks(user_id)",
		"CREATE INDEX IF NOT EXISTS idx_oauth_clients_place ON oauth_clients(place)",
		// Somebody's in one organization, to end them together.
		"CREATE INDEX IF NOT EXISTS idx_api_tokens_organization ON api_tokens(organization_id, user_id)",
		"CREATE INDEX IF NOT EXISTS idx_oauth_auth_codes_organization ON oauth_auth_codes(organization_id, user_id)",
		"CREATE INDEX IF NOT EXISTS idx_oauth_grants_organization ON oauth_grants(organization_id, user_id)",
	})
}

// Of is the accounts of a shared database as one organization asks them. It is good for
// as long as the one it was made of, and has its Work.
func Of(s *Accounts, organization string) *Accounts {
	return &Accounts{Work: s.Work, Clock: s.Clock, db: s.db, shared: s.shared, organization: &organization, uses: s.uses}
}

// TokenAndOrganization is the token for a raw value, as GetAPIToken gives it, in whichever
// organization of a shared database it is, and that one's id.
func TokenAndOrganization(s *Accounts, raw string) (string, APIToken, error) {
	var organization string
	row := s.conn().QueryRow("SELECT "+apiTokenColumns+", organization_id FROM api_tokens WHERE "+liveToken, hashToken(raw), s.moment())
	token, err := scanAPIToken(andThen{row, &organization})
	if err != nil {
		return "", APIToken{}, fmt.Errorf("get api token: %w", err)
	}
	return organization, token, nil
}

// andThen reads one column more than what reads the row asks for.
type andThen struct {
	row  dbconn.RowScanner
	more any
}

func (a andThen) Scan(into ...any) error { return a.row.Scan(append(into, a.more)...) }

// sameName is how a user name is compared: in a shared database it is an email address,
// whose capitals, A to Z, make no difference.
func (s *Accounts) sameName() string {
	if s.shared {
		return " COLLATE NOCASE"
	}
	return ""
}

// asking is the organization that asks, "" for none.
func (s *Accounts) asking() string {
	if s.organization == nil {
		return ""
	}
	return *s.organization
}

// mine narrows a statement to what the organization that asks may see, which is nothing
// when none does. An install's database has one owner, so there is nothing to narrow.
func (s *Accounts) mine(column string) (string, []any) {
	if !s.shared {
		return "", nil
	}
	return " AND " + column + " = ?", []any{s.asking()}
}

// onlyWhenAsked is mine for what the token endpoint does, which knows no organization.
func (s *Accounts) onlyWhenAsked(column string) (string, []any) {
	if s.organization == nil {
		return "", nil
	}
	return s.mine(column)
}

// stamp is what a statement on a shared database says about whose a row is, and nothing
// in an install.
type stamp struct {
	column, mark string // to add to the columns and the marks of an INSERT
	same         string // to add to a WHERE
	args         []any
}

func (s *Accounts) stamp(organization string) stamp {
	if !s.shared {
		return stamp{}
	}
	return stamp{column: ", organization_id", mark: ", ?", same: " AND organization_id = ?", args: []any{organization}}
}

// organizationOf reads whose a row is, which only a shared database says.
func (s *Accounts) organizationOf(tx *sql.Tx, query, key string) (organization string, err error) {
	if !s.shared {
		return "", nil
	}
	err = tx.QueryRow(query, key).Scan(&organization)
	return organization, err
}

// NewLink is a new secret to send in a link, with no mark of what it is, and the hash
// that is kept of it.
func NewLink() (raw, hash string, err error) {
	raw, err = newSecret("")
	if err != nil {
		return "", "", err
	}
	return raw, hashToken(raw), nil
}

// IsLink says whether a text has the shape of a secret that NewLink makes. No other is
// looked up or kept.
func IsLink(raw string) bool {
	return len(raw) == 2*secretBytes && strings.Trim(raw, "0123456789abcdef") == ""
}

// LinkHash is what is kept of a secret that came back.
func LinkHash(raw string) string { return hashToken(raw) }
