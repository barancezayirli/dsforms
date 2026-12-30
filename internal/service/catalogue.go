package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/google/uuid"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// Extra is what is paid beside a plan.
type Extra struct {
	ID, Name string
	plan.Extra
	pay.Offer
}

// offerInto is where the columns of an offer are read to: product, price, cents, currency,
// place, on_sale.
func offerInto(o *pay.Offer) []any {
	return []any{&o.Product, &o.Price, &o.Sum.Amount, &o.Sum.Currency, &o.Place, &o.OnSale}
}

// extraColumns are of a table that is named x.
const extraColumns = "x.id, x.name, x.forms, x.users, x.messages, x.emails, x.product, x.price, x.cents, x.currency, x.place, x.on_sale"

func scanExtra(sc dbconn.RowScanner) (x Extra, err error) {
	if err := sc.Scan(append([]any{&x.ID, &x.Name, &x.Forms, &x.Users, &x.Messages, &x.Emails}, offerInto(&x.Offer)...)...); err != nil {
		return Extra{}, err
	}
	if err := x.Check(); err != nil {
		return Extra{}, fmt.Errorf("extra %q as it is kept: %w", x.ID, err)
	}
	return x, nil
}

// asPlan is a plan of Stripe as one that is kept here.
func asPlan(p pay.Plan) plan.Plan {
	return plan.Plan{Name: p.Name, Forms: p.Forms, Users: p.Users, Messages: p.Submissions, HeldDays: p.HeldDays, Emails: p.Emails, Agents: p.Agents,
		Twenty: p.Twenty, Freebie: p.Freebie, OwnName: p.OwnName}
}

func asExtra(x pay.Extra) plan.Extra {
	return plan.Extra{Forms: x.Forms, Users: x.Users, Messages: x.Submissions, Emails: x.Emails}
}

// canBe refuses a list that no reading of Stripe gives: a mistake there must not empty the
// service, nor leave it without a plan for new organizations.
func canBe(c pay.Catalogue) error {
	firsts := 0
	ids := map[string]bool{}
	offered := func(kind string, o pay.Offer) error {
		switch {
		case o.Product == "":
			return errors.New(kind + " has no product id")
		case ids[o.Product]:
			return fmt.Errorf("%s %q is there twice", kind, o.Product)
		case o.OnSale && o.Price == "":
			return fmt.Errorf("%s %q is on sale without a price", kind, o.Product)
		}
		ids[o.Product] = true
		return nil
	}
	for _, p := range c.Plans {
		if err := offered("a plan", p.Offer); err != nil {
			return err
		}
		if p.First {
			if !p.OnSale {
				return fmt.Errorf("the first plan %q is not on sale", p.Product)
			}
			firsts++
		}
		n := asPlan(p)
		numbers := plan.Change{Forms: &n.Forms, Users: &n.Users, Messages: &n.Messages, HeldDays: &n.HeldDays, Emails: &n.Emails}
		if err := numbers.Check(); err != nil {
			return fmt.Errorf("plan %q: %w", p.Product, err)
		}
	}
	for _, x := range c.Extras {
		if err := offered("an extra", x.Offer); err != nil {
			return err
		}
		if err := asExtra(x).Check(); err != nil {
			return fmt.Errorf("extra %q: %w", x.Product, err)
		}
	}
	if firsts != 1 {
		return fmt.Errorf("%d plans are the first one, and one has to be", firsts)
	}
	return nil
}

// keptAs is the id that a product of Stripe has in table, "plans" or "extras": the one it was
// given before, or its own, or a new one where something else has that.
func keptAs(tx *sql.Tx, table, product string) (string, error) {
	var id string
	err := tx.QueryRow("SELECT id FROM "+table+" WHERE product = ?", product).Scan(&id)
	if !errors.Is(err, sql.ErrNoRows) {
		return id, err
	}
	var taken bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM "+table+" WHERE id = ?)", product).Scan(&taken); err != nil {
		return "", err
	}
	if taken {
		return uuid.NewString(), nil
	}
	return product, nil
}

// Turned are the products of the list that were sold here as the other kind, as mistakes in
// Stripe: a plan that is an extra there by now, or the other way round. A list with one is not
// taken over.
func (m *Main) Turned(c pay.Catalogue) ([]pay.Mistake, error) { return turned(m.db, c) }

// TurnedIn is Turned for a command: it reads the main database in dir and changes nothing. There
// is none before the first start, and then nothing has been sold.
func TurnedIn(dir string, c pay.Catalogue) (out []pay.Mistake, err error) {
	name, err := sqlfile.Clean(filepath.Join(dir, "service.db"))
	if err != nil {
		return nil, err
	}
	address := sqlfile.Address(name, "")
	made, err := isMade(name, address)
	if err != nil || !made {
		return nil, err
	}
	err = dbconn.Look(address, func(db *sql.DB, _ int32) (err error) {
		// A folder from before anything was sold through Stripe has no products.
		var sells bool
		if err := db.QueryRow("SELECT EXISTS (SELECT 1 FROM pragma_table_info('plans') WHERE name = 'product') " +
			"AND EXISTS (SELECT 1 FROM pragma_table_info('extras') WHERE name = 'product')").Scan(&sells); err != nil || !sells {
			return err
		}
		out, err = turned(db, c)
		return err
	})
	return out, err
}

func turned(db interface {
	QueryRow(query string, args ...any) *sql.Row
}, c pay.Catalogue) (out []pay.Mistake, err error) {
	// table is that of the other kind.
	sold := func(table string, o pay.Offer, name, is, was string) error {
		var there bool
		err := db.QueryRow("SELECT EXISTS (SELECT 1 FROM "+table+" WHERE product = ?)", o.Product).Scan(&there)
		if err != nil {
			return fmt.Errorf("what was sold as another kind: %w", err)
		}
		if there {
			out = append(out, pay.Mistake{Product: o.Product, Name: name, Setting: "formward", Value: is,
				Why: "it was sold as the other kind, " + was + ", which can't be changed: set it back, and make a new product for the " + is})
		}
		return nil
	}
	for _, p := range c.Plans {
		if err := sold("extras", p.Offer, p.Name, "plan", "an extra"); err != nil {
			return nil, err
		}
	}
	for _, x := range c.Extras {
		if err := sold("plans", x.Offer, x.Name, "extra", "a plan"); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// TakeCatalogue has what is sold in Stripe hold here, in one write: all of it or nothing. The
// limits change at once for whoever has a plan or an extra, and only those whose limits are
// others now are to be looked at. What the list doesn't have is no longer sold, and stays with
// whoever has it. A list that can't be, with no first plan or with a number that nobody can
// have set, is refused.
func (m *Main) TakeCatalogue(c pay.Catalogue) error {
	if err := canBe(c); err != nil {
		return fmt.Errorf("take the list that is sold: %w", err)
	}
	err := m.write(func(tx *sql.Tx) error {
		var plans, extras []string
		var first string
		for _, p := range c.Plans {
			id, err := takePlan(tx, p)
			if err != nil {
				return fmt.Errorf("plan %q: %w", p.Product, err)
			}
			plans = append(plans, id)
			if p.First {
				first = id
			}
		}
		for _, x := range c.Extras {
			id, err := takeExtra(tx, x)
			if err != nil {
				return fmt.Errorf("extra %q: %w", x.Product, err)
			}
			extras = append(extras, id)
		}
		// The one that was first gives it up before the other has it: there are never two.
		if _, err := tx.Exec("UPDATE plans SET first = 0 WHERE first = 1 AND id <> ?", first); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE plans SET first = 1 WHERE id = ? AND first = 0", first); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE plans SET on_sale = 0, price = '' WHERE on_sale = 1 AND id NOT"+dbconn.InList,
			dbconn.List(plans)); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE extras SET on_sale = 0, price = '' WHERE on_sale = 1 AND id NOT"+dbconn.InList,
			dbconn.List(extras))
		return err
	})
	if err != nil {
		return fmt.Errorf("take the list that is sold: %w", err)
	}
	return nil
}

// sumGiven says that an offer says what it costs. One that isn't sold any more says nothing,
// and the sum that is kept stays: whoever still pays it sees it.
func sumGiven(o pay.Offer) bool { return o.OnSale || o.Sum != pay.Money{} }

// takePlan writes one plan. Its limits are written only where they are others: the triggers
// that note who is to be looked at go by the columns that are named, not by what changes.
func takePlan(tx *sql.Tx, p pay.Plan) (string, error) {
	id, err := keptAs(tx, "plans", p.Product)
	if err != nil {
		return "", err
	}
	n := asPlan(p)
	if _, err := tx.Exec("INSERT INTO plans (id, product, name, forms, users, messages, held_days, emails, agents, twenty, freebie, own_name) "+
		"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING",
		id, p.Product, n.Name, n.Forms, n.Users, n.Messages, n.HeldDays, n.Emails, n.Agents, n.Twenty, n.Freebie, n.OwnName); err != nil {
		return "", err
	}
	if _, err := tx.Exec("UPDATE plans SET name = ?, price = ?, cents = IIF(?, ?, cents), currency = IIF(?, ?, currency), place = ?, on_sale = ? WHERE id = ?",
		n.Name, p.Price, sumGiven(p.Offer), p.Sum.Amount, sumGiven(p.Offer), p.Sum.Currency, p.Place, p.OnSale, id); err != nil {
		return "", err
	}
	_, err = tx.Exec("UPDATE plans SET forms = ?1, users = ?2, messages = ?3, held_days = ?4, agents = ?5, emails = ?6, twenty = ?7, freebie = ?8, own_name = ?9 "+
		"WHERE id = ?10 AND (forms, users, messages, held_days, agents, emails, twenty, freebie, own_name) IS NOT (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9)",
		n.Forms, n.Users, n.Messages, n.HeldDays, n.Agents, n.Emails, n.Twenty, n.Freebie, n.OwnName, id)
	return id, err
}

// takeExtra is takePlan for an extra.
func takeExtra(tx *sql.Tx, x pay.Extra) (string, error) {
	id, err := keptAs(tx, "extras", x.Product)
	if err != nil {
		return "", err
	}
	n := asExtra(x)
	if _, err := tx.Exec("INSERT INTO extras (id, product, name, forms, users, messages, emails) VALUES (?, ?, ?, ?, ?, ?, ?) "+
		"ON CONFLICT (id) DO NOTHING", id, x.Product, x.Name, n.Forms, n.Users, n.Messages, n.Emails); err != nil {
		return "", err
	}
	if _, err := tx.Exec("UPDATE extras SET name = ?, price = ?, cents = IIF(?, ?, cents), currency = IIF(?, ?, currency), place = ?, on_sale = ? WHERE id = ?",
		x.Name, x.Price, sumGiven(x.Offer), x.Sum.Amount, sumGiven(x.Offer), x.Sum.Currency, x.Place, x.OnSale, id); err != nil {
		return "", err
	}
	_, err = tx.Exec("UPDATE extras SET forms = ?1, users = ?2, messages = ?3, emails = ?4 "+
		"WHERE id = ?5 AND (forms, users, messages, emails) IS NOT (?1, ?2, ?3, ?4)", n.Forms, n.Users, n.Messages, n.Emails, id)
	return id, err
}

// mostSold bounds what a page or a command lists of what is sold.
const mostSold = 1000

// OnSale is what somebody can choose now, in the order it is shown. Both lists are of one
// moment, also while another is taken over, and reading them waits for no turn to write.
func (m *Main) OnSale() (plans []Plan, extras []Extra, err error) {
	moment, err := dbconn.Reading(context.Background(), m.db.DB)
	if err != nil {
		return nil, nil, fmt.Errorf("list what is on sale: %w", err)
	}
	defer func() { _ = moment.Rollback() }() // it has written nothing
	plans, err = dbconn.All(moment, scanPlan, "SELECT "+planColumns+" FROM plans p WHERE p.on_sale = 1 ORDER BY p.place, p.cents, p.id LIMIT ?", mostSold)
	if err != nil {
		return nil, nil, fmt.Errorf("list the plans on sale: %w", err)
	}
	extras, err = dbconn.All(moment, scanExtra, "SELECT "+extraColumns+" FROM extras x WHERE x.on_sale = 1 ORDER BY x.place, x.cents, x.id LIMIT ?", mostSold)
	if err != nil {
		return nil, nil, fmt.Errorf("list the extras on sale: %w", err)
	}
	return plans, extras, nil
}

// KeepMistakes keeps what is wrong in Stripe now, in the place of what was: one that is mended
// is forgotten, and is new when it is made again. It gives those that whoever runs the service
// wasn't told of yet, in the order they came.
func (m *Main) KeepMistakes(all []pay.Mistake) (untold []pay.Mistake, err error) {
	err = m.write(func(tx *sql.Tx) error {
		keys := make([]string, len(all))
		for i, one := range all {
			keys[i] = one.Product + "\n" + one.String()
		}
		if _, err := tx.Exec("DELETE FROM stripe_mistakes WHERE product || char(10) || said NOT"+dbconn.InList, dbconn.List(keys)); err != nil {
			return err
		}
		untold = nil
		for _, one := range all {
			if _, err := tx.Exec("INSERT INTO stripe_mistakes (product, said) VALUES (?, ?) ON CONFLICT (product, said) DO NOTHING",
				one.Product, one.String()); err != nil {
				return err
			}
			var told bool
			if err := tx.QueryRow("SELECT told FROM stripe_mistakes WHERE product = ? AND said = ?", one.Product, one.String()).Scan(&told); err != nil {
				return err
			}
			if !told {
				untold = append(untold, one)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("keep what is wrong in Stripe: %w", err)
	}
	return untold, nil
}

// MistakesTold says that whoever runs the service was told of these.
func (m *Main) MistakesTold(told []pay.Mistake) error {
	err := m.write(func(tx *sql.Tx) error {
		for _, one := range told {
			if _, err := tx.Exec("UPDATE stripe_mistakes SET told = 1 WHERE product = ? AND said = ?", one.Product, one.String()); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("note who was told what is wrong in Stripe: %w", err)
	}
	return nil
}
