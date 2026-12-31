package service

// What whoever runs the service can look up about it: organizations, accounts, how it is doing and who may
// misuse it. Nothing here reads a message: the main database holds none.

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/sender"
)

const (
	// Found is how many organizations or accounts a page of a search has at the most.
	Found = 50
	// longestFind is as long as anything is that can be searched for, in bytes: an email address has no more.
	longestFind = 320
	// mostOrganizationsNamed bounds the organizations named beside one account.
	mostOrganizationsNamed = 100
)

// ErrNoPage is an "after" that begins no page, as of one that is gone since.
var ErrNoPage error = missing("no page after that one any more: search again from the start")

// searched is what is searched for, as it is compared: without the blanks around it. ok is false for what
// nothing can have: SQLite would read a text with a NUL only as far as that.
func searched(find string) (text string, ok bool) {
	text = sender.TrimBlank(find)
	return text, len(text) <= longestFind && utf8.ValidString(text) && !strings.ContainsRune(text, 0)
}

// FoundOrganization is one as a search finds it.
type FoundOrganization struct {
	ID, Name, Plan string
	Made           time.Time
	People         int // with the invites that wait, as a plan counts them
	Suspended      bool
	PlanIs         string // PlanFree, PlanPaid or PlanGiven
	PaysExtras     bool   // something is paid beside the plan
	PaymentMissing bool
	Over           []plan.Room // each limit of which more is used than there is
}

// How an organization has its plan: it costs nothing, it is paid for, or somebody gave it one that others pay for.
const (
	PlanFree  = "free"
	PlanPaid  = "paid"
	PlanGiven = "given"
)

// ErrFormGone is a form that was here and is deleted.
var ErrFormGone error = missing("that form is deleted")

// FindOver is FindOrganizations of those alone that use more than a limit of theirs.
func (m *Main) FindOver(find, after string) (page []FoundOrganization, total int, next string, err error) {
	panic("todo")
}

// FindByForm is the organization that a form with exactly this id is of: ErrFormGone for one that is deleted, and
// ErrNotFound for one that never was, is a waitlist, or goes with its organization.
func (m *Main) FindByForm(form string) (FoundOrganization, error) { panic("todo") }

const foundColumns = "o.id, o.name, p.name, o.made_at, " + isSuspended

const foundFrom = " FROM organizations o JOIN plans p ON p.id = o.plan "

// byName is the order of a search, and ofOrganizations what it finds: by a part of the name, or of the email
// of somebody in it, in any capitals. What was typed is no pattern.
const (
	byName          = "lower(trim(o.name)), o.id"
	ofOrganizations = "o.leaving_at IS NULL AND (? = '' OR instr(folded(o.name), folded(?)) > 0 OR EXISTS " +
		"(SELECT 1 FROM members f JOIN users u ON u.id = f.user_id WHERE f.organization_id = o.id AND instr(folded(u.username), folded(?)) > 0))"
)

func (m *Main) scanFound(sc dbconn.RowScanner) (o FoundOrganization, err error) {
	err = sc.Scan(&o.ID, &o.Name, &o.Plan, &o.Made, &o.Suspended)
	return o, err
}

// FindOrganizations is a page of those that find is a part of, "" for all, by name. after is "" or the last
// id of the page before, total how many there are in all and next what to ask the next page with, "".
func (m *Main) FindOrganizations(find, after string) (page []FoundOrganization, total int, next string, err error) {
	text, ok := searched(find)
	if !ok {
		return nil, 0, "", nil
	}
	of := []any{text, text, text}
	where := ofOrganizations
	args := of
	if after != "" {
		if err := m.beginsAfter("SELECT 1 FROM organizations WHERE id = ? AND leaving_at IS NULL", after); err != nil {
			return nil, 0, "", fmt.Errorf("find organizations: %w", err)
		}
		where += " AND (" + byName + ") > (SELECT lower(trim(name)), id FROM organizations WHERE id = ?)"
		args = append(append([]any{}, of...), after)
	}
	page, err = dbconn.All(m.db, m.scanFound, "SELECT "+foundColumns+foundFrom+"WHERE "+where+" ORDER BY "+byName+" LIMIT ?",
		append(args, Found+1)...)
	if err == nil {
		err = m.db.QueryRow("SELECT count(*) FROM organizations o WHERE "+ofOrganizations, of...).Scan(&total)
	}
	if len(page) > Found {
		page = page[:Found]
		next = page[Found-1].ID
	}
	for i := 0; err == nil && i < len(page); i++ {
		page[i].People, err = m.people(m.db.QueryRow, page[i].ID, "")
	}
	if err != nil {
		return nil, 0, "", fmt.Errorf("find organizations: %w", err)
	}
	return page, total, next, nil
}

// beginsAfter is ErrNoPage where what a page would begin after isn't there.
func (m *Main) beginsAfter(query, after string) error {
	var one int
	err := m.db.QueryRow(query, after).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoPage
	}
	return err
}

// Account is one as a search finds it.
type Account struct {
	ID, Email     string
	Since         time.Time
	Confirmed     bool
	Organizations []string // the ids of those they are in
}

const byEmail = "lower(username), id"

// FindAccounts is FindOrganizations of the accounts, by a part of their email, also one that waits to be
// confirmed or is in no organization.
func (m *Main) FindAccounts(find, after string) (page []Account, total int, next string, err error) {
	text, ok := searched(find)
	if !ok {
		return nil, 0, "", nil
	}
	of := []any{text, text}
	where := "(? = '' OR instr(folded(username), folded(?)) > 0)"
	args := of
	if after != "" {
		if err := m.beginsAfter("SELECT 1 FROM users WHERE id = ?", after); err != nil {
			return nil, 0, "", fmt.Errorf("find accounts: %w", err)
		}
		args = append(append([]any{}, of...), after)
	}
	filter := where
	if after != "" {
		filter += " AND (" + byEmail + ") > (SELECT lower(username), id FROM users WHERE id = ?)"
	}
	page, err = dbconn.All(m.db, func(sc dbconn.RowScanner) (a Account, err error) {
		err = sc.Scan(&a.ID, &a.Email, &a.Since, &a.Confirmed)
		return a, err
	}, "SELECT id, username, created_at, waits = 0 FROM users WHERE "+filter+" ORDER BY "+byEmail+" LIMIT ?", append(args, Found+1)...)
	if err == nil {
		err = m.db.QueryRow("SELECT count(*) FROM users WHERE "+where, of...).Scan(&total)
	}
	if len(page) > Found {
		page = page[:Found]
		next = page[Found-1].ID
	}
	for i := 0; err == nil && i < len(page); i++ {
		page[i].Organizations, err = dbconn.All(m.db, dbconn.Text,
			"SELECT f.organization_id FROM members f JOIN organizations o ON o.id = f.organization_id "+
				"WHERE f.user_id = ? AND o.leaving_at IS NULL ORDER BY f.organization_id LIMIT ?", page[i].ID, mostOrganizationsNamed)
	}
	if err != nil {
		return nil, 0, "", fmt.Errorf("find accounts: %w", err)
	}
	return page, total, next, nil
}

// Owner is one who owns an organization.
type OwnerOf struct{ ID, Email string }

// Looked is one organization as whoever runs the service is told of it.
type Looked struct {
	FoundOrganization
	Owners                 []OwnerOf
	Forms, Waitlists       int
	Messages, Held, Emails int // of this month; Messages counts the held ones too
	Limits                 plan.Plan
	LimitsLastDay          time.Time // of the exception that holds, zero without one
	SuspendedSince         time.Time
	SuspendedWhy           string
	PaymentMissingSince    time.Time
}

// mostOwners bounds the owners of one organization that are named.
const mostOwners = 100

// Look is one organization, ErrNotFound for one that isn't here or is being deleted.
func (m *Main) Look(organization string) (Looked, error) {
	var is Looked
	err := func() (err error) {
		var found sql.NullString
		if err := m.db.QueryRow("SELECT id FROM organizations WHERE id = ? AND leaving_at IS NULL", organization).Scan(&found); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return noOrganization(organization)
			}
			return err
		}
		if is.FoundOrganization, err = m.scanFound(m.db.QueryRow("SELECT "+foundColumns+foundFrom+"WHERE o.id = ?", organization)); err != nil {
			return err
		}
		if is.People, err = m.people(m.db.QueryRow, organization, ""); err != nil {
			return err
		}
		if is.Owners, err = dbconn.All(m.db, func(sc dbconn.RowScanner) (o OwnerOf, err error) { return o, sc.Scan(&o.ID, &o.Email) },
			"SELECT u.id, u.username FROM members f JOIN users u ON u.id = f.user_id WHERE f.organization_id = ? AND f.role = ? "+
				"ORDER BY "+"lower(u.username), u.id LIMIT ?", organization, Owner, mostOwners); err != nil {
			return err
		}
		if is.Forms, err = formsOf(m.db.QueryRow, organization); err != nil {
			return err
		}
		if err := m.db.QueryRow(formsThere, organization, AWaitlist).Scan(&is.Waitlists); err != nil {
			return err
		}
		used, err := m.Usage(organization)
		if err != nil {
			return err
		}
		is.Messages, is.Held, is.Emails = used.Messages+used.Held, used.Held, used.Emails
		may, err := m.partsOf(m.db.QueryRow, organization)
		if err != nil {
			return err
		}
		is.Limits = may.with(may.plan.Plan).Plan
		if may.exception.Holds(may.now) {
			is.LimitsLastDay = may.exception.LastDay
		}
		suspended, err := m.Suspended(organization)
		if err != nil {
			return err
		}
		is.SuspendedSince, is.SuspendedWhy = suspended.At, suspended.Why
		missing, err := m.Missing(organization)
		if err != nil {
			return err
		}
		is.PaymentMissingSince = missing.Since
		return nil
	}()
	if err != nil {
		return Looked{}, fmt.Errorf("look at an organization: %w", err)
	}
	return is, nil
}
