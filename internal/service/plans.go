package service

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/sender"
)

// Plan is one that organizations can have. Its Name is the one people see.
type Plan struct {
	ID string
	plan.Plan
	First bool // new organizations get it; one plan is it
	// Offer is how it is sold. One that was made by command, or that Stripe has no more, is
	// not on sale.
	pay.Offer
}

// PlanChange is what is said about a plan. What is nil, or not said, stays as it is.
type PlanChange struct {
	Name *string
	plan.Change
	First bool // it becomes the first one, in place of the one that was
}

var planID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// planColumns are of a table that is named p.
const planColumns = "p.id, p.name, p.forms, p.users, p.messages, p.held_days, p.emails, p.agents, p.first, " +
	"p.product, p.price, p.cents, p.currency, p.place, p.on_sale"

// into is where planColumns are read to.
func (p *Plan) into() []any {
	return append([]any{&p.ID, &p.Name, &p.Forms, &p.Users, &p.Messages, &p.HeldDays, &p.Emails, &p.Agents, &p.First},
		offerInto(&p.Offer)...)
}

// sound refuses a plan as it was read, when a number of it is none that can be set.
func (p Plan) sound() error {
	numbers := plan.Change{Forms: &p.Forms, Users: &p.Users, Messages: &p.Messages, HeldDays: &p.HeldDays, Emails: &p.Emails}
	if err := numbers.Check(); err != nil {
		return fmt.Errorf("plan %q as it is kept: %w", p.ID, err)
	}
	return nil
}

func scanPlan(sc dbconn.RowScanner) (p Plan, err error) {
	if err := sc.Scan(p.into()...); err != nil {
		return Plan{}, err
	}
	return p, p.sound()
}

// SetPlan changes a plan, or makes one when there is none with this id: then every setting has
// to be said, and so has its name. The very first plan is the first one by itself. It holds
// from the next question on.
func (m *Main) SetPlan(id string, c PlanChange) (Plan, error) {
	var set Plan
	err := m.write(func(tx *sql.Tx) (err error) {
		set, err = changedPlan(tx, id, c)
		if err != nil {
			return err
		}
		if c.First {
			if _, err := tx.Exec("UPDATE plans SET first = 0 WHERE first = 1 AND id <> ?", id); err != nil {
				return err
			}
			set.First = true
		}
		_, err = tx.Exec("INSERT INTO plans (id, name, forms, users, messages, held_days, emails, agents, first) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO UPDATE SET name = excluded.name, forms = excluded.forms, "+
			"users = excluded.users, messages = excluded.messages, held_days = excluded.held_days, "+
			"emails = excluded.emails, agents = excluded.agents, first = excluded.first",
			set.ID, set.Name, set.Forms, set.Users, set.Messages, set.HeldDays, set.Emails, set.Agents, set.First)
		return err
	})
	if err != nil {
		return Plan{}, fmt.Errorf("plan %q: %w", id, err)
	}
	return set, nil
}

// changedPlan is the plan as it is to be: what is kept of it with what c says, or a new one.
func changedPlan(tx *sql.Tx, id string, c PlanChange) (Plan, error) {
	if !planID.MatchString(id) {
		return Plan{}, errors.New("an id has 1 to 64 letters, digits, - and _")
	}
	if c.Name != nil && sender.TrimBlank(*c.Name) == "" {
		return Plan{}, errors.New("name: left empty")
	}
	if err := c.Check(); err != nil {
		return Plan{}, err
	}
	var p Plan
	err := tx.QueryRow("SELECT "+planColumns+" FROM plans p WHERE p.id = ?", id).Scan(p.into()...)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return newPlan(tx, id, c)
	case err != nil:
		return Plan{}, err
	}
	p.Plan = c.Over(p.Plan)
	if c.Name != nil {
		p.Name = *c.Name
	}
	// A change may be what mends a number that is broken.
	return p, p.sound()
}

func newPlan(tx *sql.Tx, id string, c PlanChange) (Plan, error) {
	const all = "there is no plan with this id, and a new one needs every setting"
	name := ""
	if c.Name != nil {
		name = *c.Name
	}
	made, err := plan.New(name, c.Change)
	switch {
	case c.Name == nil && err != nil: // the name, with whatever else is left out
		return Plan{}, fmt.Errorf("%s: name, %w", all, err)
	case c.Name == nil:
		return Plan{}, errors.New(all + ": name: left out")
	case err != nil:
		return Plan{}, fmt.Errorf("%s: %w", all, err)
	}
	p := Plan{ID: id, Plan: made}
	err = tx.QueryRow("SELECT NOT EXISTS (SELECT 1 FROM plans WHERE first = 1)").Scan(&p.First)
	return p, err
}

// Plans is every plan, by id.
func (m *Main) Plans() ([]Plan, error) {
	out, err := dbconn.All(m.db, scanPlan, "SELECT "+planColumns+" FROM plans p ORDER BY p.id")
	if err != nil {
		return nil, fmt.Errorf("list plans: %w", err)
	}
	return out, nil
}

// FirstPlan is the one new organizations get, or ErrNotOpen.
func (m *Main) FirstPlan() (Plan, error) {
	p, err := scanPlan(m.db.QueryRow("SELECT " + planColumns + " FROM plans p WHERE p.first = 1"))
	if errors.Is(err, sql.ErrNoRows) {
		return Plan{}, ErrNotOpen
	}
	if err != nil {
		return Plan{}, fmt.Errorf("first plan: %w", err)
	}
	return p, nil
}

// Over is how many organizations of a plan use more forms, people or messages than is in
// force for them now.
func (m *Main) Over(planID string) (int, error) {
	var there bool
	if err := m.db.QueryRow("SELECT EXISTS (SELECT 1 FROM plans WHERE id = ?)", planID).Scan(&there); err != nil {
		return 0, fmt.Errorf("over a plan: %w", err)
	}
	if !there {
		return 0, fmt.Errorf("over a plan: %w", missing(fmt.Sprintf("no plan %q", planID)))
	}
	ids, err := dbconn.All(m.db, dbconn.Text,
		"SELECT id FROM organizations WHERE plan = ? AND leaving_at IS NULL ORDER BY id", planID)
	if err != nil {
		return 0, fmt.Errorf("over a plan: %w", err)
	}
	over := 0
	for _, id := range ids {
		may, err := m.InForce(id)
		if err != nil {
			return 0, fmt.Errorf("over a plan: %w", err)
		}
		uses, err := m.Usage(id)
		if err != nil {
			return 0, fmt.Errorf("over a plan: %w", err)
		}
		for _, limit := range []plan.Limit{plan.Forms, plan.Users, plan.Messages} {
			if room := may.Room(limit, uses); room.Used > room.Of {
				over++
				break
			}
		}
	}
	return over, nil
}

// Exception is what one organization has instead of its plan's settings, and why. The reason
// is for whoever runs the service, never for the customer.
type Exception struct {
	Organization string
	plan.Exception
	Why string
}

// SetException gives an organization an exception, in place of the one it had.
func (m *Main) SetException(e Exception) error {
	if sender.TrimBlank(e.Why) == "" {
		return errors.New("set exception: why: left out")
	}
	if e.Change == (plan.Change{}) {
		return errors.New("set exception: no setting is named")
	}
	if _, err := plan.NewException(e.Change, e.LastDay); err != nil {
		return fmt.Errorf("set exception: %w", err)
	}
	res, err := m.db.Exec("INSERT INTO exceptions (organization_id, forms, users, messages, held_days, emails, agents, why, last_day) "+
		"SELECT id, ?, ?, ?, ?, ?, ?, ?, ? FROM organizations WHERE id = ? AND leaving_at IS NULL "+
		"ON CONFLICT (organization_id) DO UPDATE SET forms = excluded.forms, users = excluded.users, messages = excluded.messages, "+
		"held_days = excluded.held_days, emails = excluded.emails, "+
		"agents = excluded.agents, why = excluded.why, last_day = excluded.last_day",
		e.Forms, e.Users, e.Messages, e.HeldDays, e.Emails, e.Agents, e.Why,
		e.LastDay.UTC().Format(time.DateOnly), e.Organization)
	if err := dbconn.Reached(res, err, noOrganization(e.Organization)); err != nil {
		return fmt.Errorf("set exception: %w", err)
	}
	return nil
}

// EndException takes it away again.
func (m *Main) EndException(organization string) error {
	res, err := m.db.Exec("DELETE FROM exceptions WHERE organization_id = ?", organization)
	if err := dbconn.Reached(res, err, missing(fmt.Sprintf("no exception for %q", organization))); err != nil {
		return fmt.Errorf("end exception: %w", err)
	}
	return nil
}

const exceptionColumns = "e.forms, e.users, e.messages, e.held_days, e.emails, e.agents, e.last_day"

// keptException is exceptionColumns as they are read.
type keptException struct {
	change  plan.Change
	lastDay sql.NullString
}

func (k *keptException) into() []any {
	c := &k.change
	return []any{&c.Forms, &c.Users, &c.Messages, &c.HeldDays, &c.Emails, &c.Agents, &k.lastDay}
}

// exception is what was read, or why it can't be one.
func (k keptException) exception(organization string) (plan.Exception, error) {
	day, err := time.Parse(time.DateOnly, k.lastDay.String)
	if err == nil {
		var e plan.Exception
		if e, err = plan.NewException(k.change, day); err == nil {
			return e, nil
		}
	}
	return plan.Exception{}, fmt.Errorf("the exception of organization %q as it is kept: %w", organization, err)
}

// Exceptions is every one that is kept, also when its last day is over.
func (m *Main) Exceptions() ([]Exception, error) {
	out, err := dbconn.All(m.db, func(sc dbconn.RowScanner) (e Exception, err error) {
		var kept keptException
		if err := sc.Scan(append(kept.into(), &e.Organization, &e.Why)...); err != nil {
			return e, err
		}
		e.Exception, err = kept.exception(e.Organization)
		return e, err
	}, "SELECT "+exceptionColumns+", e.organization_id, e.why FROM exceptions e ORDER BY e.organization_id")
	if err != nil {
		return nil, fmt.Errorf("list exceptions: %w", err)
	}
	return out, nil
}

// Agreed is what an organization's plan and extras have without its exception, and the last day of the
// exception, zero without one: what a page names of one. Its reason is not read.
func (m *Main) Agreed(organization string) (plan.Plan, time.Time, error) {
	var p Plan
	var day, had string
	now := m.now()
	err := m.db.QueryRow("SELECT "+planColumns+", COALESCE(e.last_day, ''), "+hadExtras+" FROM organizations o JOIN plans p ON p.id = o.plan "+
		"LEFT JOIN exceptions e ON e.organization_id = o.id WHERE o.id = ?",
		dbconn.Timestamp(now), organization).Scan(append(p.into(), &day, &had)...)
	if err == nil {
		err = p.sound()
	}
	var extras []plan.Extra
	if err == nil {
		extras, err = readExtras(had)
	}
	var last time.Time
	if err == nil && day != "" {
		last, err = time.Parse(time.DateOnly, day)
	}
	if err != nil {
		return plan.Plan{}, time.Time{}, fmt.Errorf("what was agreed with organization %q: %w", organization, err)
	}
	return plan.Effective(p.Plan, extras, plan.Exception{}, now).Plan, last, nil
}

// InForce is what an organization may use now: its plan and extras, with its exception. One that is
// broken in the data is an error.
func (m *Main) InForce(organization string) (plan.InForce, error) {
	return m.inForce(m.db.QueryRow, organization)
}

// inForce is InForce as row reads it.
func (m *Main) inForce(row func(string, ...any) *sql.Row, organization string) (plan.InForce, error) {
	var p Plan
	var kept keptException
	var excepted bool
	var had string
	now := m.now()
	err := row("SELECT "+planColumns+", "+hadExtras+", e.organization_id IS NOT NULL, "+exceptionColumns+
		" FROM organizations o JOIN plans p ON p.id = o.plan LEFT JOIN exceptions e ON e.organization_id = o.id WHERE o.id = ?",
		dbconn.Timestamp(now), organization).Scan(append(append(p.into(), &had, &excepted), kept.into()...)...)
	if err != nil {
		return plan.InForce{}, fmt.Errorf("what is in force for organization %q: %w", organization, err)
	}
	if err := p.sound(); err != nil {
		return plan.InForce{}, fmt.Errorf("what is in force for organization %q: %w", organization, err)
	}
	extras, err := readExtras(had)
	if err != nil {
		return plan.InForce{}, fmt.Errorf("what is in force for organization %q: %w", organization, err)
	}
	var e plan.Exception
	if excepted {
		if e, err = kept.exception(organization); err != nil {
			return plan.InForce{}, err
		}
	}
	return plan.Effective(p.Plan, extras, e, now), nil
}
