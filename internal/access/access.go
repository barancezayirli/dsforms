// Package access holds who may come in: people and their passwords, sessions, API
// tokens and the grants of connected apps.
package access

import (
	"database/sql"
	"fmt"
	"log"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// ErrNotFound is what every lookup here returns when the row does not exist.
var ErrNotFound = sql.ErrNoRows

// Accounts is the people of one database, with what lets them and their apps in.
type Accounts struct {
	// Work counts what is done in the background. Set it before use; nil
	// counts nothing.
	Work *underway.Work
	// Clock says what time it is, for what is made and what has run out; nil is the computer's.
	// Set it before use.
	Clock func() time.Time

	db *sql.DB

	// shared says that the people of many organizations are here (see Shared), and
	// organization which of them is asking; nil is none.
	shared       bool
	organization *string

	uses *underway.Gathered[string, time.Time] // of each token, waiting to be written
}

// In is the people of a database that Migrate has brought up to date.
func In(db *sql.DB) *Accounts {
	return &Accounts{db: db, uses: &underway.Gathered[string, time.Time]{}}
}

func (s *Accounts) now() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
}

// moment is now as it is stored, to stand beside a time in a statement.
func (s *Accounts) moment() string { return dbconn.Timestamp(s.now()) }

// conn is what the queries of this package go through.
func (s *Accounts) conn() *dbconn.DB { return dbconn.Queued(s.db) }

// Tables are the tables that Migrate and MigrateShared make, and so those of a file that
// has people.
var Tables = []string{
	"users", "sessions", "api_tokens",
	"oauth_clients", "oauth_auth_codes", "oauth_grants", "oauth_refresh_tokens",
	"oauth_looks", // of a shared database alone
}

// FirstAdmin gives a database without a person its first admin, and warns while
// anybody has the default password.
func FirstAdmin(db *sql.DB) error {
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		return fmt.Errorf("count users: %w", err)
	}

	if count == 0 {
		hash, err := bcrypt.GenerateFromPassword([]byte("admin"), passwordCost())
		if err != nil {
			return fmt.Errorf("hash default password: %w", err)
		}
		id := uuid.New().String()
		// Another may have made one since the count: the server and a command beside it.
		_, err = db.Exec(
			"INSERT INTO users (id, username, password, is_default_password) "+
				"SELECT ?, ?, ?, 1 WHERE NOT EXISTS (SELECT 1 FROM users)",
			id, "admin", string(hash),
		)
		if err != nil {
			return fmt.Errorf("seed default user: %w", err)
		}
	}

	var hasDefault int
	if err := db.QueryRow("SELECT COUNT(*) FROM users WHERE is_default_password = 1").Scan(&hasDefault); err != nil {
		return fmt.Errorf("look for the default password: %w", err)
	}
	if hasDefault > 0 {
		log.Println("⚠  WARNING: Default admin credentials are active (admin/admin). Change your password immediately at /admin/users.")
	}

	return nil
}
