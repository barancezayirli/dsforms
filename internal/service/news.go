package service

import (
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/pay"
)

const (
	// newsKept is how long news that was looked at is known, so that it is not taken for new.
	newsKept = 30 * 24 * time.Hour
	// mostNews is how many are looked at in one go. What is left comes with the next.
	mostNews = 1000
)

// NoteNews keeps that Stripe told something: its id, its kind and what it is about, which is a
// reason to look and nothing more. News that is known already changes nothing.
func (m *Main) NoteNews(n pay.News) error {
	_, err := m.db.Exec("INSERT INTO stripe_news (id, kind, about, organization, customer, subscription, payment, at, noted_at) "+
		"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING",
		n.ID, n.Kind, n.About, n.Organization, n.Customer, n.Subscription, n.Payment, dbconn.Timestamp(n.At), dbconn.Timestamp(m.now()))
	if err != nil {
		return fmt.Errorf("note news of Stripe: %w", err)
	}
	return nil
}

// KeepsCustomer says whether this customer at Stripe is kept for an organization, one or more.
func (m *Main) KeepsCustomer(customer string) (bool, error) {
	var kept bool
	err := m.db.QueryRow("SELECT EXISTS (SELECT 1 FROM subscriptions WHERE customer = ?)", customer).Scan(&kept)
	if err != nil {
		return false, fmt.Errorf("whether a customer is kept here: %w", err)
	}
	return kept, nil
}

// NewsToLookAt is the news about this that nobody has looked at yet, the longest noted first.
func (m *Main) NewsToLookAt(about pay.About) ([]pay.News, error) {
	out, err := dbconn.All(m.db, func(sc dbconn.RowScanner) (n pay.News, err error) {
		return n, sc.Scan(&n.ID, &n.Kind, &n.About, &n.Organization, &n.Customer, &n.Subscription, &n.Payment, &n.At)
	}, "SELECT id, kind, about, organization, customer, subscription, payment, at FROM stripe_news "+
		"WHERE about = ? AND looked = 0 ORDER BY noted_at, rowid LIMIT ?", about, mostNews)
	if err != nil {
		return nil, fmt.Errorf("list news of Stripe: %w", err)
	}
	return out, nil
}

// NamedInNews says whether there is news of a customer that nobody has looked at and that names
// the organization, its customer or its subscription, however much news there is. "" names none.
func (m *Main) NamedInNews(organization, customer, subscription string) (bool, error) {
	var named bool
	err := m.db.QueryRow("SELECT EXISTS (SELECT 1 FROM stripe_news WHERE about = ? AND looked = 0 AND "+
		"(organization = ? OR (customer <> '' AND customer = ?) OR (subscription <> '' AND subscription = ?)))",
		pay.ACustomer, organization, customer, subscription).Scan(&named)
	if err != nil {
		return false, fmt.Errorf("whether there is news of organization %q: %w", organization, err)
	}
	return named, nil
}

// NewsLookedAt says that what these gave a reason for was done.
func (m *Main) NewsLookedAt(ids ...string) error {
	if _, err := m.db.Exec("UPDATE stripe_news SET looked = 1 WHERE id"+dbconn.InList, dbconn.List(ids)); err != nil {
		return fmt.Errorf("note that news was looked at: %w", err)
	}
	return nil
}
