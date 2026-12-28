package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/pay"
)

// Checkout is the one way to the payment page that is open for an organization. It is kept
// before Stripe is asked for a page, so that whoever asks again after a lost answer or a
// restart asks for the same one.
type Checkout struct {
	Key    string // of ours, with which the page is asked for
	By     string // the id of whoever asked for it
	Plan   string // the id of what is to be paid for, "" where it is extras alone
	Extras []string
	Prices []string // Stripe's, of the plan and the extras, as they were asked for
	// Page and URL are Stripe's, "" until it has answered. It can be paid until Until.
	Page, URL string
	Until     time.Time
	Since     time.Time
	// Back is when somebody first came back from it after paying, zero before.
	Back time.Time
}

// Checkout is what is kept for an organization, and the zero one where there is nothing.
func (m *Main) Checkout(organization string) (c Checkout, err error) {
	var extras, prices string
	var until, since, back int64
	err = m.db.QueryRow("SELECT key, user_id, plan, extras, prices, page, url, until, since, back FROM checkouts WHERE organization_id = ?", organization).
		Scan(&c.Key, &c.By, &c.Plan, &extras, &prices, &c.Page, &c.URL, &until, &since, &back)
	if errors.Is(err, sql.ErrNoRows) {
		return Checkout{}, nil
	}
	if err == nil {
		err = errors.Join(json.Unmarshal([]byte(extras), &c.Extras), json.Unmarshal([]byte(prices), &c.Prices))
	}
	if err != nil {
		return Checkout{}, fmt.Errorf("read the way to the payment page: %w", err)
	}
	c.Until, c.Since, c.Back = fromNanos(until), fromNanos(since), fromNanos(back)
	return c, nil
}

// KeepCheckout keeps one in the place of what was there.
func (m *Main) KeepCheckout(organization string, c Checkout) error {
	extras, err := json.Marshal(c.Extras)
	if err != nil {
		return fmt.Errorf("keep the way to the payment page: %w", err)
	}
	prices, err := json.Marshal(c.Prices)
	if err != nil {
		return fmt.Errorf("keep the way to the payment page: %w", err)
	}
	res, err := m.db.Exec("INSERT OR REPLACE INTO checkouts (organization_id, key, user_id, plan, extras, prices, page, url, until, since, back) "+
		"SELECT id, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM organizations WHERE id = ? AND leaving_at IS NULL",
		c.Key, c.By, c.Plan, string(extras), string(prices), c.Page, c.URL, inNanos(c.Until), inNanos(c.Since), inNanos(c.Back), organization)
	if err := dbconn.Reached(res, err, noOrganization(organization)); err != nil {
		return fmt.Errorf("keep the way to the payment page: %w", err)
	}
	return nil
}

// KeepPage writes down which page Stripe opened for the way with this key, and nothing else of
// it. Where another way is kept by now, or none, it does nothing.
func (m *Main) KeepPage(organization, key string, page pay.Page) error {
	if _, err := m.db.Exec("UPDATE checkouts SET page = ?, url = ?, until = ? WHERE organization_id = ? AND key = ?",
		page.ID, page.URL, inNanos(page.Until), organization, key); err != nil {
		return fmt.Errorf("keep the payment page: %w", err)
	}
	return nil
}

// CameBack writes down when somebody first came back from the page of the way with this key
// after Stripe said that it was paid, and nothing else of it. Where another way is kept by now,
// or none, it does nothing.
func (m *Main) CameBack(organization, key string, at time.Time) error {
	if _, err := m.db.Exec("UPDATE checkouts SET back = ? WHERE organization_id = ? AND key = ? AND back = 0",
		inNanos(at), organization, key); err != nil {
		return fmt.Errorf("keep that somebody came back from paying: %w", err)
	}
	return nil
}

// CheckoutOver forgets the one with this key: it was paid, ended or ran out. Another one that
// is there by now stays.
func (m *Main) CheckoutOver(organization, key string) error {
	if _, err := m.db.Exec("DELETE FROM checkouts WHERE organization_id = ? AND key = ?", organization, key); err != nil {
		return fmt.Errorf("forget the way to the payment page: %w", err)
	}
	return nil
}
