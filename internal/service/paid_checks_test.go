package service_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
)

// TestWhatTheNightsKeepOfWhatWasPaid: an empty database has nothing, a database from before gets
// the tables with all it holds, what is kept goes with its organization, and of one that is not
// there nothing is kept.
func TestWhatTheNightsKeepOfWhatWasPaid(t *testing.T) { // LCH-R15
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	id := w.organization("Boxworks", ada)
	for _, table := range []string{"paid_checks", "paid_night"} { // as a version before has it
		_, err := w.DB().Exec("DROP TABLE " + table)
		w.must(err)
	}
	m, err := service.Open(w.dir)
	w.must(err)
	t.Cleanup(func() { _ = m.Close() })
	kept := func() map[string]service.PaidCheck {
		t.Helper()
		all, err := m.PaidChecks()
		w.must(err)
		return all
	}
	night, err := m.PaidNight()
	w.must(err)
	if len(kept()) != 0 || !night.IsZero() {
		t.Errorf("at first there is %v and a night of %v, want nothing", kept(), night)
	}
	at := time.Date(2027, 3, 24, 3, 30, 0, 0, time.UTC)
	want := service.PaidCheck{Looked: at, Differs: "paid Big, has Small", Month: at.Add(time.Hour), Told: true}
	w.must(m.KeepPaidCheck(id, want))
	w.must(m.KeepPaidCheck("no-such-one", want))
	if got := kept(); len(got) != 1 || got[id] != want {
		t.Errorf("kept is %+v, want %+v of the one", got, want)
	}
	for _, moment := range []time.Time{at, at.Add(24 * time.Hour)} {
		w.must(m.PaidNightDone(moment))
		night, err = m.PaidNight()
		w.must(err)
		if !night.Equal(moment) {
			t.Errorf("the last whole night is %v, want %v", night, moment)
		}
	}
	w.must(m.DeleteOrganization(id, "Boxworks", ada.ID))
	if got := kept(); len(got) != 0 {
		t.Errorf("of one that is being deleted there is %+v", got)
	}
	w.must(m.OrganizationGone(id))
	if got := kept(); len(got) != 0 {
		t.Errorf("of a deleted one there is %+v", got)
	}
}

// TestWhatThereWasInAMonthStaysAsItWasOnceItIsOver: until then it follows what is settled, and says what was to hold after
// it. In the hours in which the next month has begun here alone, it stays as well, and so it does once the subscription has
// ended. What the nights keep changes none of it.
func TestWhatThereWasInAMonthStaysAsItWasOnceItIsOver(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	w, id := soldWorld(t)
	first := time.Date(2027, 4, 1, 10, 0, 0, 0, time.UTC)
	stands := func(at time.Time, subscription string, state pay.State, until time.Time, now, next []pay.Price, nextAt time.Time) {
		t.Helper()
		w.now = at
		w.standsAs(id, pay.Standing{Subscription: subscription, Customer: "cus_1", State: state, Prices: now, Next: next, NextAt: nextAt, PaidUntil: until, Asked: at})
	}
	is := func(what string, want ...string) {
		t.Helper()
		w.must(w.KeepPaidCheck(id, service.PaidCheck{Looked: w.now}))
		all, err := w.PaidChecks()
		w.must(err)
		had, err := all[id].Had()
		w.must(err)
		var got []string
		for _, m := range had {
			got = append(got, fmt.Sprintf("%s until %s: %v then %v", m.Of, m.Until.Format("Jan"), pay.IDs(m.Prices), pay.IDs(m.Then)))
		}
		if !slices.Equal(got, want) {
			t.Errorf("LCH-R15 %s there was\n%q, want\n%q", what, got, want)
		}
	}
	const march, april = "sub_1 until Apr: [price_prod_big] then [price_prod_small]", "sub_1 until May: [price_prod_small] then [price_prod_small]"
	midnight := pay.MonthBegins(first)
	stands(first.AddDate(0, 0, -8), "sub_1", pay.Active, first, prices("small"), nil, time.Time{})
	is("in March", "sub_1 until Apr: [price_prod_small] then [price_prod_small]")
	stands(first.AddDate(0, 0, -7), "sub_1", pay.Active, first, prices("big"), prices("small"), midnight)
	is("after a bigger one until the 1st", march)
	stands(first.Add(-3*time.Hour), "sub_1", pay.Active, first, prices("small"), prices("small"), midnight)
	is("in the hours before Stripe's turn", march)
	stands(first.Add(-2*time.Hour), "sub_0", pay.Active, first, prices("small"), prices("small"), midnight)
	is("of one that was heard of only then", march)
	stands(first.Add(time.Hour), "sub_1", pay.Active, first.AddDate(0, 1, 0), prices("small"), nil, time.Time{})
	is("in April", march, april)
	stands(first.Add(48*time.Hour), "sub_1", pay.Ended, first.AddDate(0, 1, 0), nil, nil, time.Time{})
	is("once it has ended", march, april)
	stands(first.Add(50*time.Hour), "sub_2", pay.Active, first.AddDate(0, 1, 0), prices("big"), nil, time.Time{})
	is("beside another one", march, april, "sub_2 until May: [price_prod_big] then [price_prod_big]")
}
