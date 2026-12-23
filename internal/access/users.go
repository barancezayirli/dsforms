package access

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// User represents a user account.
type User struct {
	ID                string
	Username          string
	IsDefaultPassword bool
	CreatedAt         time.Time
	passwordHash      string
}

// Marked gives sign what tells an account and the password it has now: its id and what is
// stored of the password, which leaves this package no other way. The same password chosen
// anew is another one. sign must be one that nobody can undo or repeat without its key.
func (u User) Marked(sign func(text string) string) string {
	return sign(u.ID + "\x00" + u.passwordHash)
}

// GetUserByUsername looks up a user by username.
func (s *Accounts) GetUserByUsername(username string) (User, error) {
	var u User
	var isDefault int
	err := s.conn().QueryRow(
		"SELECT id, username, password, is_default_password, created_at FROM users WHERE username = ?"+s.sameName(),
		username,
	).Scan(&u.ID, &u.Username, &u.passwordHash, &isDefault, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, fmt.Errorf("user not found: %w", err)
	}
	if err != nil {
		return User{}, fmt.Errorf("get user by username: %w", err)
	}
	u.IsDefaultPassword = isDefault == 1
	return u, nil
}

// GetUserByID looks up a user by ID.
func (s *Accounts) GetUserByID(id string) (User, error) {
	u, err := scanUser(s.conn().QueryRow(userByID, id))
	if err != nil {
		return User{}, fmt.Errorf("get user by id: %w", err)
	}
	return u, nil
}

const userByID = "SELECT id, username, password, is_default_password, created_at FROM users WHERE id = ?"

func scanUser(row dbconn.RowScanner) (u User, err error) {
	var isDefault int
	err = row.Scan(&u.ID, &u.Username, &u.passwordHash, &isDefault, &u.CreatedAt)
	u.IsDefaultPassword = isDefault == 1
	return u, err
}

// ListUsers returns all users.
func (s *Accounts) ListUsers() ([]User, error) {
	rows, err := s.conn().Query(
		"SELECT id, username, password, is_default_password, created_at FROM users ORDER BY created_at, id",
	)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	var users []User
	for rows.Next() {
		var u User
		var isDefault int
		if err := rows.Scan(&u.ID, &u.Username, &u.passwordHash, &isDefault, &u.CreatedAt); err != nil {
			return nil, fmt.Errorf("list users: %w", err)
		}
		u.IsDefaultPassword = isDefault == 1
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	return users, nil
}

// MinPasswordLength is the shortest password this instance will store.
//
// Enforced on write, in this package, because that is where all four *operator*
// ways of setting a password converge: the admin form, the account page,
// `formward user add` and `formward user set-password`. There was no check on any
// of them, so an account could be created with an EMPTY password and would then
// log in normally with full admin rights — verified against a running instance
// before this was added.
//
// The default-admin seed is a fifth path and does not converge here: it hashes
// and INSERTs directly, so it is exempt by construction rather than by
// permission. That is deliberate — see the note on login below — but it means
// "every path that sets a password is checked" is false as stated, and the
// exemption is worth knowing about before adding a sixth.
//
// Twelve, not eight, because the markup said twelve first and the two never
// agreed: the Nocturne port put "minimum 12 characters" into account.html and
// users_new.html on 2026-09-09, a day before any minimum existed in code, and
// when one arrived it was 8. Both numbers were picked a day apart, so neither
// is a long-standing promise — but 12 is the one operators were shown, and
// raising the check is the direction that does not weaken anything. Neither
// page states it now; both call minPassword, which reads this.
//
// Deliberately not enforced on login. Existing accounts may hold shorter
// passwords, and rejecting them at the door would lock people out of their own
// data to fix a problem they cannot then log in to fix. Note this is not only
// an upgrade concern: the seed in FirstAdmin writes a 5-character password, so a fresh
// install starts with one too.
const MinPasswordLength = 12

// ErrPasswordTooShort and ErrPasswordTooLong are CheckNewPassword's answers.
var ErrPasswordTooShort = fmt.Errorf("password must be at least %d characters", MinPasswordLength)

// maxPasswordBytes is the longest password bcrypt takes.
const maxPasswordBytes = 72

// ErrPasswordTooLong is the answer to a new password that bcrypt cannot take.
var ErrPasswordTooLong = fmt.Errorf("password must be at most %d bytes", maxPasswordBytes)

// ErrWrongPassword is the answer of CheckPassword, CreateSession and
// ChangePassword alike: to a wrong password, to an unknown username, to a user
// who is gone and to a password that has been changed since it was checked.
var ErrWrongPassword = errors.New("wrong username or password")

// CheckNewPassword says whether a password can be stored. Its length is counted
// in bytes. It is not asked at sign-in.
func CheckNewPassword(password string) error {
	if len(password) < MinPasswordLength {
		return ErrPasswordTooShort
	}
	if len(password) > maxPasswordBytes {
		return ErrPasswordTooLong
	}
	return nil
}

// HashPassword is the hash to store for a new password, or CheckNewPassword's
// answer, unwrapped.
func HashPassword(password string) (string, error) {
	if err := CheckNewPassword(password); err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), passwordCost())
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

// passwordCost is the bcrypt strength of a stored password. The cheap one cannot
// reach a released program: testing.Testing() is false in any binary not built by
// `go test`. It is deliberately not a setting.
func passwordCost() int {
	if testing.Testing() {
		return bcrypt.MinCost
	}
	return 12
}

// unknownUserHash is what CheckPassword compares with when there is no user: a
// fixed string in bcrypt's form at passwordCost(), so nothing is hashed for it.
func unknownUserHash() []byte {
	return fmt.Appendf(nil, "$2a$%02d$%s", passwordCost(), strings.Repeat(".", 53))
}

// CreateUser creates a new user with a bcrypt-hashed password.
func (s *Accounts) CreateUser(username, password string) error {
	_, err := CreateUserWith(s, username, password, time.Now(), nil)
	return err
}

// CreateUserWith makes a user as CreateUser does, and writes with also what has to be
// there whenever the user is: all of it or nothing. at is when the user is made. It gives
// the user as CheckPassword would.
//
// A function, as what else there is here for a shared database: every method of Accounts
// is asked by the tests of an install what it says in trouble.
func CreateUserWith(s *Accounts, username, password string, at time.Time, also func(tx *sql.Tx, id string) error) (User, error) {
	u, err := NewUser(username, password, at)
	if err != nil {
		return User{}, err
	}
	tx, err := s.conn().Begin()
	if err != nil {
		return User{}, fmt.Errorf("create user: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op once Commit succeeds
	if also != nil {
		if err := also(tx, u.ID); err != nil {
			return User{}, fmt.Errorf("create user: %w", err)
		}
	}
	if err := InsertUser(tx, u); err != nil {
		return User{}, fmt.Errorf("create user: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return User{}, fmt.Errorf("create user: %w", err)
	}
	return u, nil
}

// NewUser is a user that is not stored yet, with the password hashed, for a write that
// InsertUser is a part of. A password that can't be stored is refused as CheckNewPassword
// says.
func NewUser(username, password string, at time.Time) (User, error) {
	hash, err := HashPassword(password)
	if err != nil {
		return User{}, err
	}
	return User{ID: uuid.New().String(), Username: username, CreatedAt: at.UTC().Truncate(time.Second), passwordHash: hash}, nil
}

// InsertUser stores a user that NewUser made.
func InsertUser(tx *sql.Tx, u User) error {
	_, err := tx.Exec(
		"INSERT INTO users (id, username, password, is_default_password, created_at) VALUES (?, ?, ?, 0, ?)",
		u.ID, u.Username, u.passwordHash, dbconn.Timestamp(u.CreatedAt),
	)
	return err
}

// UserIn reads a user in a write, as it leaves them: with it they can sign in.
func UserIn(tx *sql.Tx, id string) (User, error) {
	u, err := scanUser(tx.QueryRow(userByID, id))
	if err != nil {
		return User{}, fmt.Errorf("get user by id: %w", err)
	}
	return u, nil
}

// UpdatePassword stores a user's new password whatever the stored one is, for
// the command that sets one. A page uses ChangePassword.
func (s *Accounts) UpdatePassword(userID, newPassword string) error {
	hash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	stored, err := s.storePassword(userID, hash, nil)
	if err != nil {
		return fmt.Errorf("update password: %w", err)
	}
	if !stored {
		return fmt.Errorf("update password: user not found")
	}
	return nil
}

// ChangePassword stores a new password for a user CheckPassword returned, while
// the password that was checked is still the stored one, and ends every session
// of that user. It returns the user with the new password.
func (s *Accounts) ChangePassword(u User, newPassword string) (User, error) {
	hash, err := HashPassword(newPassword)
	if err != nil {
		return User{}, err
	}
	stored, err := s.storePassword(u.ID, hash, &u.passwordHash)
	if err != nil {
		return User{}, fmt.Errorf("change password: %w", err)
	}
	if !stored {
		return User{}, fmt.Errorf("change password: %w", ErrWrongPassword)
	}
	u.passwordHash, u.IsDefaultPassword = hash, false
	return u, nil
}

// storePassword stores a password hash, clears IsDefaultPassword and ends every
// session of the user. All of it happens or none of it does. API tokens and
// connected apps are left as they are. With checked, it happens only while that
// is the stored hash. It answers false when there is no such row.
func (s *Accounts) storePassword(userID, hash string, checked *string) (bool, error) {
	tx, err := s.conn().Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	stored, err := StorePasswordIn(tx, userID, hash, checked)
	if err != nil || !stored {
		return false, err
	}
	return true, tx.Commit()
}

// StorePasswordIn stores a hash that HashPassword made, clears IsDefaultPassword and ends
// every session of the user, as a part of a write. With checked, it does so only while that
// is the stored hash. It answers false when there is no such row.
func StorePasswordIn(tx *sql.Tx, userID, hash string, checked *string) (bool, error) {
	query, args := "UPDATE users SET password = ?, is_default_password = 0 WHERE id = ?", []any{hash, userID}
	if checked != nil {
		query, args = query+" AND password = ?", append(args, *checked)
	}
	result, err := tx.Exec(query, args...)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err != nil || n == 0 {
		return false, err
	}
	if _, err := tx.Exec("DELETE FROM sessions WHERE user_id = ?", userID); err != nil {
		return false, fmt.Errorf("end sessions: %w", err)
	}
	return true, nil
}

// DeleteUser deletes a user. Fails if it's the last remaining user.
func (s *Accounts) DeleteUser(id string) error {
	tx, err := s.conn().Begin()
	if err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	defer tx.Rollback()

	var count int
	if err := tx.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	if count <= 1 {
		return fmt.Errorf("cannot delete the last user")
	}
	result, err := tx.Exec("DELETE FROM users WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return fmt.Errorf("delete user: user not found")
	}
	return tx.Commit()
}

// HasDefaultPassword checks if a user still has the default password.
func (s *Accounts) HasDefaultPassword(userID string) (bool, error) {
	var isDefault int
	err := s.conn().QueryRow(
		"SELECT is_default_password FROM users WHERE id = ?",
		userID,
	).Scan(&isDefault)
	if err != nil {
		return false, fmt.Errorf("has default password: %w", err)
	}
	return isDefault == 1, nil
}

// CheckPassword verifies a plaintext password against the stored hash for a user.
// An unknown username costs one comparison, as a wrong password does, and gets
// the same answer.
func (s *Accounts) CheckPassword(username, password string) (User, error) {
	u, err := s.GetUserByUsername(username)
	if errors.Is(err, sql.ErrNoRows) {
		// The result is not used: no username, so no password is right.
		_ = bcrypt.CompareHashAndPassword(unknownUserHash(), []byte(password))
		return User{}, fmt.Errorf("check password: %w", ErrWrongPassword)
	}
	if err != nil {
		return User{}, fmt.Errorf("check password: %w", err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.passwordHash), []byte(password)); err != nil {
		if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			err = ErrWrongPassword
		}
		return User{}, fmt.Errorf("check password: %w", err)
	}
	return u, nil
}

// Initials returns up to two uppercase letters for the avatar in the sidebar
// and the submission reader. Falls back to "?" so the avatar circle is never
// empty — an empty circle reads as a rendering bug rather than a person.
func (u User) Initials() string {
	fields := strings.Fields(strings.ReplaceAll(u.Username, ".", " "))
	switch {
	case len(fields) == 0:
		return "?"
	case len(fields) == 1:
		r := []rune(fields[0])
		if len(r) == 1 {
			return strings.ToUpper(string(r[0]))
		}
		return strings.ToUpper(string(r[0:2]))
	default:
		return strings.ToUpper(string([]rune(fields[0])[0:1]) + string([]rune(fields[1])[0:1]))
	}
}
