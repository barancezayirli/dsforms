// Package service holds the main database of the hosted service: who belongs to which
// organization, what each of them may use and how much of it is used. It never holds a
// message, nor a word, a sender or an address of a visitor (decision record 0004).
//
// What must never break is kept by the database itself, whoever writes to it: an
// organization has an owner, a link works once, an email has one account, one plan at most
// is the first one, and a person has one free organization (CreateOrganization).
package service

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/underway"
)

// ErrNotFound is the answer to an id, a link or an invite that is not there, and to one
// that no longer works. It is the same for another organization's.
var ErrNotFound = access.ErrNotFound

var (
	ErrNoTerms         = errors.New("no version of the terms was accepted")
	ErrEmailTaken      = errors.New("there is an account with this email")
	ErrNotVerified     = errors.New("the email of this account is not verified yet")
	ErrNotAnEmail      = errors.New("this is not an email address")
	ErrNotOpen         = errors.New("there is no plan for new organizations yet")
	ErrNotSold         = errors.New("what is paid is no product that is known here")
	ErrOneOnFirstPlan  = errors.New("whoever made this organization has another free one, from the first plan")
	ErrLastOwner       = errors.New("an organization always has an owner")
	ErrMayNotInvite    = errors.New("this person may not invite somebody with this role")
	ErrOwnersInvite    = errors.New("an owner sent this invite, so only an owner can replace it or take it back")
	ErrNoMember        = errors.New("this person is not a member of the organization")
	ErrAlreadyMember   = errors.New("this person is a member already")
	ErrForSomebodyElse = errors.New("this invite was sent to another address")
	ErrMayNot          = errors.New("this person may not do this in the organization")
	ErrOwnersOnly      = errors.New("only an owner may do this")
	ErrAddressTaken    = errors.New("this address belongs to a form or a waitlist already")
)

// Main is the main database.
type Main struct {
	// Accounts is the people and their sessions. The email is the user name, and its
	// capitals, A to Z, make no difference. Tokens and connected apps belong to one
	// organization: make and list them through For.
	*access.Accounts

	// Agents are the apps and tokens by which whoever runs the service lets agents run it: as those of an
	// organization are kept, in tables of their own, so that neither is ever looked for among the other
	// (agents.go).
	Agents *access.Accounts
	// Key is the secret by which an address that refused an email is kept as a number (daily.go). Set it
	// before use.
	Key []byte

	// Now is the clock. Set it before use; nil is time.Now.
	Now func() time.Time

	// Stepped is told each step of use once its write is done, by the number of whoever it is
	// of (counted.go). It is to hold up nobody. Set it before use; nil is nobody.
	Stepped func(step UseStep, number, plan string)
	// Noting holds the organizations whose first message is being noted at this moment
	// (hosted.Limits.Arrived): the note is written behind the answer to the visitor.
	Noting sync.Map

	db     *dbconn.DB
	agents *sql.DB // the pool of Agents

	// What is noted beside a request is gathered for the whole service and written by one
	// write at a time: the organization each person used last, and the tallies.
	lastUses underway.Gathered[string, string]
	tallies  underway.Gathered[MonthOf, Tally]

	notes notesTogether // of steps and emails that are due
}

// mainID is what the main database carries in PRAGMA application_id. An install's file
// has no number there, and an organization's has another.
const mainID = 0x46776453 // "FwdS"

// mostConnections is how many the main database has at a time. Whoever finds none free waits for
// one: a thousand who ask in the same moment would each open one, with its own schema and pages,
// and SQLite gives little of that back.
//
// So nobody who has one may ask for a second, which with all of them taken would never come: not
// inside a write or a transaction, not while rows are open, and not in what a method is handed to
// call there. Ask on the one you have. Who waits to write has none yet: the turn comes first.
const mostConnections = 64

// Open opens the main database in the folder of the hosted service, service.db, and makes
// it when the service is new. Where it is missing or empty and organizations have databases
// (orgs/<id>.db), or it can't be seen whether they do, that is an error and nothing is made.
func Open(dir string) (*Main, error) {
	if _, err := os.Stat(dir); err != nil {
		return nil, fmt.Errorf("open the main database: %w", err)
	}
	name, err := sqlfile.Clean(filepath.Join(dir, "service.db"))
	if err != nil {
		return nil, fmt.Errorf("open the main database: %w", err)
	}
	address := sqlfile.Address(name, "")
	made, err := isMade(name, address)
	if err != nil {
		return nil, fmt.Errorf("open the main database %s: %w", name, err)
	}
	if !made {
		if err := noOrganizations(dir); err != nil {
			return nil, fmt.Errorf("the main database %s is missing or empty, and no new one is made: %w", name, err)
		}
		if err := dbconn.CreatePrivate(name); err != nil {
			return nil, err
		}
	}
	db, _, err := dbconn.OpenFile(address)
	if err != nil {
		return nil, err
	}
	if err := prepare(db); err != nil {
		return nil, errors.Join(fmt.Errorf("open the main database %s: %w", name, err), db.Close())
	}
	db.SetMaxOpenConns(mostConnections)
	agents, err := dbconn.OpenFileRenamed(address, agentNames, db)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	agents.SetMaxOpenConns(mostAgentConnections)
	m := &Main{Accounts: access.Shared(db), Agents: access.Shared(agents), db: dbconn.Queued(db), agents: agents}
	m.Agents.Clock = m.now
	return m, nil
}

// isMade says whether the main database is there with its tables. A file of another kind
// is an error, and is left as it is.
func isMade(name, address string) (made bool, err error) {
	switch _, err := os.Stat(name); {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, err
	}
	err = dbconn.Look(address, func(db *sql.DB, _ int32) error {
		// The number and the tables in one statement: another that opens it for the first
		// time gives it both, between two looks of ours.
		var number int32
		var tables bool
		if err := db.QueryRow("SELECT application_id, EXISTS (SELECT 1 FROM sqlite_master WHERE type = 'table') FROM pragma_application_id").
			Scan(&number, &tables); err != nil {
			return err
		}
		if number != mainID && (number != 0 || tables) {
			return errors.New("this file is not the main database of the hosted service")
		}
		made = tables
		return nil
	})
	return made, err
}

// noOrganizations is nil when no organization has a database in dir.
func noOrganizations(dir string) error {
	folder := filepath.Join(dir, "orgs")
	files, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("whether organizations have databases can't be seen: %w", err)
	}
	for _, f := range files {
		if strings.HasSuffix(f.Name(), ".db") {
			return fmt.Errorf("organizations have databases in %s: put the main database back", folder)
		}
	}
	return nil
}

// prepare marks and migrates a database that was just opened. The tables come in one
// write, so that they are all there or none.
func prepare(db *sql.DB) error {
	if err := dbconn.Mark(db, mainID); err != nil {
		return err
	}
	return dbconn.Write(db, "prepare the main database", migrate)
}

// Close closes the database.
func (m *Main) Close() error { return errors.Join(m.agents.Close(), m.db.Close()) }

// DB is for a backup of it.
func (m *Main) DB() *sql.DB { return m.db.DB }

// now is the clock's time, to the second, as it is stored.
func (m *Main) now() time.Time {
	now := time.Now
	if m.Now != nil {
		now = m.Now
	}
	return now().UTC().Truncate(time.Second)
}

// write does all that do writes, or nothing of it. Others wait to write until it is done,
// so what do reads is so until then.
func (m *Main) write(do func(tx *sql.Tx) error) error {
	return dbconn.Write(m.db, "write", do)
}

// missing is what is asked for by a name and is not there.
type missing string

func (m missing) Error() string { return "there is " + string(m) }

func (missing) Unwrap() error { return ErrNotFound }

func noOrganization(id string) error { return missing(fmt.Sprintf("no organization %q", id)) }

// rules is what the database says when a write breaks one of its rules, and the error
// that is then.
var rules = []struct {
	says string
	is   error
}{
	{saysNoTerms, ErrNoTerms},
	{saysNotAnEmail, ErrNotAnEmail},
	{saysOwnersInvite, ErrOwnersInvite},
	{saysNoMember, ErrNoMember},
	{saysLastOwner, ErrLastOwner},
	{saysOneOnFirstPlan, ErrOneOnFirstPlan},
	{saysMayNotInvite, ErrMayNotInvite},
	{saysAlreadyMember, ErrAlreadyMember},
	{saysLogStays, ErrLogStays},
	{"UNIQUE constraint failed: members.", ErrAlreadyMember},
	{"UNIQUE constraint failed: users.username", ErrEmailTaken},
	{"UNIQUE constraint failed: addresses.id", ErrAddressTaken},
}

// broken is an error that a person is told by the name of its rule, with its cause kept.
type broken struct{ rule, cause error }

func (b broken) Error() string   { return b.rule.Error() }
func (b broken) Unwrap() []error { return []error{b.rule, b.cause} }

// failed is the error of something that was to be done, named after the rule of the
// database that refused it, when one did.
func failed(doing string, err error) error {
	for _, rule := range rules {
		if strings.Contains(err.Error(), rule.says) {
			return fmt.Errorf("%s: %w", doing, broken{rule.is, err})
		}
	}
	return fmt.Errorf("%s: %w", doing, err)
}
