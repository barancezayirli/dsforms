package service

// What whoever runs the service can look up about it: organizations, accounts, how it is doing and who may
// misuse it. Nothing here reads a message: the main database holds none.

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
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
	// PlanUnreadable is one whose plan, extras or other limits can't be read as they are kept: nobody can say what it may.
	PlanUnreadable = "unreadable"
)

// ErrFormGone is a form that was here and is deleted.
var ErrFormGone error = missing("that form is deleted")

// byName is the order of a search, and ofOrganizations what it finds: by a part of the name, or of the email
// of somebody in it, in any capitals. What was typed is no pattern.
const (
	byName          = "lower(trim(o.name)), o.id"
	ofOrganizations = "o.leaving_at IS NULL AND (? = '' OR instr(folded(o.name), folded(?)) > 0 OR EXISTS " +
		"(SELECT 1 FROM members f JOIN users u ON u.id = f.user_id WHERE f.organization_id = o.id AND instr(folded(u.username), folded(?)) > 0))"
)

// foundRow is one organization as organizationsBy reads it: how a search gives it, and what it uses.
type foundRow struct {
	FoundOrganization
	of     parts
	used   plan.Usage // Messages are those that count toward the limit, without the held ones
	broken error      // why it is PlanUnreadable, nil for one that can be read
}

// organizationsBy is the one query of organizations as they are told of: where says which and in what order,
// and also is one more column, read to more. The plan is the one of this moment, not the one in the row.
func (m *Main) organizationsBy(also string, alsoArgs []any, where string, whereArgs ...any) (query string, args []any) {
	now := m.now()
	month, at := plan.Month(now), dbconn.Timestamp(now)
	query = "SELECT " + planColumns + ", " + extrasNow + ", e.organization_id IS NOT NULL, " + exceptionColumns +
		", o.id, o.name, o.made_at, " + isSuspended +
		", COALESCE((SELECT paid_plan FROM subscriptions WHERE organization_id = o.id), 0)" +
		", EXISTS (SELECT 1 FROM missing_payments WHERE organization_id = o.id)" +
		", " + formsOfEach + ", " + peopleOfEach +
		", COALESCE(t.accepted, 0), COALESCE(t.held, 0), COALESCE(n.emails, 0), " + also +
		" FROM organizations o" + planNow + " LEFT JOIN exceptions e ON e.organization_id = o.id" +
		" LEFT JOIN usage t ON t.organization_id = o.id AND t.month = ?" +
		" LEFT JOIN emails_used n ON n.organization_id = o.id AND n.month = ? WHERE " + where
	args = append([]any{at, inNanos(now), AForm, at, ""}, alsoArgs...)
	args = append(args, inNanos(now), inNanos(now), month, month)
	return query, append(args, whereArgs...)
}

// cut is what a search that asked for one more than a page holds gives: the page, and in next the id of its
// last one where there is more, "" where there is none.
func cut[T any](page []T, id func(T) string) ([]T, string) {
	if len(page) <= Found {
		return page, ""
	}
	return page[:Found], id(page[Found-1])
}

// scanFound reads a row of organizationsBy, its last column to also. One whose plan, extras or other limits are
// broken in the data hides no other: it is read as PlanUnreadable and over nothing, with why in broken and in the log.
func (m *Main) scanFound(sc dbconn.RowScanner, also any) (o foundRow, err error) {
	var p Plan
	var had string
	var excepted, paid bool
	var kept keptException
	into := append(append(p.into(), &had, &excepted), kept.into()...)
	into = append(into, &o.ID, &o.Name, &o.Made, &o.Suspended, &paid, &o.PaymentMissing,
		&o.used.Forms, &o.used.Users, &o.used.Messages, &o.used.Held, &o.used.Emails, also)
	if err := sc.Scan(into...); err != nil {
		return foundRow{}, err
	}
	extras, err := readExtras(had)
	if err == nil {
		err = p.sound()
	}
	var e plan.Exception
	if err == nil && excepted {
		e, err = kept.exception(o.ID)
	}
	o.Plan, o.People = p.Name, o.used.Users
	if err != nil {
		o.PlanIs, o.broken = PlanUnreadable, fmt.Errorf("organization %s can't be read: %w", o.ID, err)
		log.Print(o.broken)
		return o, nil
	}
	o.of = parts{plan: p, extras: extras, exception: e, now: m.now()}
	o.PaysExtras = len(extras) > 0
	switch {
	case p.Sum.Amount == 0:
		o.PlanIs = PlanFree
	case paid:
		o.PlanIs = PlanPaid
	default:
		o.PlanIs = PlanGiven
	}
	may := o.of.with(p.Plan)
	for _, l := range []plan.Limit{plan.Forms, plan.Users, plan.Messages, plan.Emails} {
		if room := may.Room(l, o.used); room.Used > room.Of {
			o.Over = append(o.Over, room)
		}
	}
	return o, nil
}

// oneFound is organizationsBy of one that is there, ErrNotFound for one that isn't or is being deleted.
func (m *Main) oneFound(organization string) (foundRow, error) {
	query, args := m.organizationsBy("0", nil, "o.id = ? AND o.leaving_at IS NULL", organization)
	var none int
	o, err := m.scanFound(m.db.QueryRow(query, args...), &none)
	if errors.Is(err, sql.ErrNoRows) {
		err = noOrganization(organization)
	}
	return o, err
}

// after is the condition of an organization that comes behind the one with this id.
const after = "(" + byName + ") > (SELECT lower(trim(name)), id FROM organizations WHERE id = ?)"

// beforeOf checks that there is a page after that one.
func (m *Main) beforeOf(last string) error {
	if last == "" {
		return nil
	}
	return m.beginsAfter("SELECT 1 FROM organizations WHERE id = ? AND leaving_at IS NULL", last)
}

// FindOrganizations is a page of those that find is a part of, "" for all, by name. after is "" or the last
// id of the page before, total how many there are in all and next what to ask the next page with, "".
func (m *Main) FindOrganizations(find, last string) (page []FoundOrganization, total int, next string, err error) {
	text, ok := searched(find)
	if !ok {
		return nil, 0, "", nil
	}
	of := []any{text, text, text}
	if err := m.beforeOf(last); err != nil {
		return nil, 0, "", fmt.Errorf("find organizations: %w", err)
	}
	where, args := ofOrganizations, of
	if last != "" {
		where, args = where+" AND "+after, append(append([]any{}, of...), last)
	}
	query, args := m.organizationsBy("0", nil, where+" ORDER BY "+byName+" LIMIT ?", append(args, Found+1)...)
	page, err = dbconn.All(m.db, func(sc dbconn.RowScanner) (FoundOrganization, error) {
		var none int
		o, err := m.scanFound(sc, &none)
		return o.FoundOrganization, err
	}, query, args...)
	if err == nil {
		err = m.db.QueryRow("SELECT count(*) FROM organizations o WHERE "+ofOrganizations, of...).Scan(&total)
	}
	if err != nil {
		return nil, 0, "", fmt.Errorf("find organizations: %w", err)
	}
	page, next = cut(page, func(o FoundOrganization) string { return o.ID })
	return page, total, next, nil
}

// FindOver is FindOrganizations of those alone that use more than a limit of theirs, and of those that nobody can
// judge (PlanUnreadable).
func (m *Main) FindOver(find, last string) (page []FoundOrganization, total int, next string, err error) {
	text, ok := searched(find)
	if !ok {
		return nil, 0, "", nil
	}
	if err := m.beforeOf(last); err != nil {
		return nil, 0, "", fmt.Errorf("find those over a limit: %w", err)
	}
	// What is in force is for plan.Effective to say, so each one that matches is read, and only a page is kept.
	query, args := m.organizationsBy("? = '' OR COALESCE("+after+", 0)", []any{last, last},
		ofOrganizations+" ORDER BY "+byName, text, text, text)
	type row struct {
		o     FoundOrganization
		later bool
	}
	err = dbconn.Each(m.db, func(sc dbconn.RowScanner) (r row, err error) {
		o, err := m.scanFound(sc, &r.later)
		r.o = o.FoundOrganization
		return r, err
	}, func(r row) error {
		if len(r.o.Over) == 0 && r.o.PlanIs != PlanUnreadable {
			return nil
		}
		total++
		if r.later && len(page) <= Found {
			page = append(page, r.o)
		}
		return nil
	}, query, args...)
	if err != nil {
		return nil, 0, "", fmt.Errorf("find those over a limit: %w", err)
	}
	page, next = cut(page, func(o FoundOrganization) string { return o.ID })
	return page, total, next, nil
}

// FindByForm is the organization that a form with exactly this id is of: ErrFormGone for one that is deleted, and
// ErrNotFound for one that never was, is a waitlist, or goes with its organization.
func (m *Main) FindByForm(form string) (FoundOrganization, error) {
	none := missing("no such form")
	// SQLite would read a text with a NUL only as far as that.
	if len(form) > longestFind || strings.ContainsRune(form, 0) {
		return FoundOrganization{}, none
	}
	var organization string
	var gone bool
	err := m.db.QueryRow("SELECT a.organization_id, a.gone FROM addresses a JOIN organizations o ON o.id = a.organization_id "+
		"WHERE a.id = ? AND a.kind = ? AND o.leaving_at IS NULL", form, AForm).Scan(&organization, &gone)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return FoundOrganization{}, none
	case err != nil:
		return FoundOrganization{}, fmt.Errorf("find by a form: %w", err)
	case gone:
		return FoundOrganization{}, ErrFormGone
	}
	o, err := m.oneFound(organization)
	if err != nil {
		return FoundOrganization{}, fmt.Errorf("find by a form: %w", err)
	}
	return o.FoundOrganization, nil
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
	page, next = cut(page, func(a Account) string { return a.ID })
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
	LimitsLastDay          time.Time   // of the exception that holds, zero without one
	Other                  plan.Change // what that exception names, and nothing else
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
		o, err := m.oneFound(organization)
		if err == nil {
			err = o.broken
		}
		if err != nil {
			return err
		}
		is.FoundOrganization = o.FoundOrganization
		if is.Owners, err = dbconn.All(m.db, func(sc dbconn.RowScanner) (o OwnerOf, err error) { return o, sc.Scan(&o.ID, &o.Email) },
			"SELECT u.id, u.username FROM members f JOIN users u ON u.id = f.user_id WHERE f.organization_id = ? AND f.role = ? "+
				"ORDER BY "+"lower(u.username), u.id LIMIT ?", organization, Owner, mostOwners); err != nil {
			return err
		}
		is.Forms = o.used.Forms
		if err := m.db.QueryRow(formsThere, organization, AWaitlist).Scan(&is.Waitlists); err != nil {
			return err
		}
		is.Messages, is.Held, is.Emails = o.used.Messages+o.used.Held, o.used.Held, o.used.Emails
		is.Limits = o.of.with(o.of.plan.Plan).Plan
		if o.of.exception.Holds(o.of.now) {
			is.LimitsLastDay, is.Other = o.of.exception.LastDay, o.of.exception.Change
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
