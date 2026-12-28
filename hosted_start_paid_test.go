package main

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The program as it is built, on a folder in which somebody pays, while Stripe's two settings are
// missing (design of phase 3, E31): nobody could cancel there, end a plan or give money back. That it
// starts with both of them is held by TestTheProgramIsKilledRightAfterTheNews. Every name, number and
// price is made up.

// paysFor is how a subscription to these stands: "small" is a plan and "mail" an extra.
func paysFor(change func(*pay.Standing), products ...string) *pay.Standing {
	s := &pay.Standing{Subscription: "sub_zz", Customer: "cus_zz", State: pay.Active, PaidUntil: time.Now().AddDate(0, 0, 20).UTC(), Asked: time.Now().UTC(),
		Card: pay.Card{Kind: "card", Brand: "visa", Last4: "4242"}}
	for _, one := range products {
		s.Prices = append(s.Prices, pay.Price{ID: "price_" + one, Product: "prod_" + one, Sum: pay.Money{Amount: 1357, Currency: "usd"},
			Every: "month", Count: 1, TaxIncluded: true, Monthly: true})
	}
	if change != nil {
		change(s)
	}
	return s
}

// A subscription in each of its states.
var (
	paysNow   = paysFor(nil, "small")
	cancelled = paysFor(func(s *pay.Standing) { s.NextAt = s.PaidUntil }, "small")
	lastDay   = paysFor(func(s *pay.Standing) { s.PaidUntil = time.Now().Add(-time.Hour).UTC(); s.NextAt = s.PaidUntil }, "small")
	nowOver   = paysFor(func(s *pay.Standing) { s.State = pay.Ended })
	unpaid    = paysFor(func(s *pay.Standing) {
		s.State, s.Failed, s.Invoice, s.Owed = pay.Late, time.Now().AddDate(0, 0, -3).UTC(), "in_zz", pay.Money{Amount: 1357, Currency: "usd"}
	}, "small")
	disputed = paysFor(func(s *pay.Standing) {
		s.State, s.Failed, s.Disputed = pay.Late, time.Now().AddDate(0, 0, -3).UTC(), true
	}, "small")
)

// whoPaid fills the folder of a service that sold through Stripe with an organization for each of these,
// nil for one that never paid, and does something more to the first one. It returns their ids.
func (p *program) whoPaid(t *testing.T, all []*pay.Standing, then func(m *service.Main, id, owner string) error) (ids []string) {
	t.Helper()
	m, err := service.Open(p.data())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	offer := func(id string, cents int64, place int) pay.Offer {
		return pay.Offer{Product: "prod_" + id, Price: "price_" + id, Sum: pay.Money{Amount: cents, Currency: "usd"}, Place: place, OnSale: true}
	}
	ok(m.TakeCatalogue(pay.Catalogue{Plans: []pay.Plan{
		{Offer: offer("start", 0, 1), Name: "Start", First: true, Forms: 3, Users: 2, Submissions: 70, HeldDays: 9},
		{Offer: offer("small", 1357, 2), Name: "Zz-small", Forms: 13, Users: 12, Submissions: 170, HeldDays: 19, Emails: 40},
	}, Extras: []pay.Extra{{Offer: offer("mail", 1357, 1), Name: "Zz-email", Emails: 430}}}))
	var first string
	for n, one := range all {
		who, err := m.CreateAccount(strings.Repeat("z", n+2)+"@people.example", passphrase, "2027-01")
		ok(err)
		made, err := m.CreateOrganization("Boxworks", who.ID)
		ok(err)
		ids = append(ids, made.ID)
		if n == 0 {
			first = who.ID
		}
		if one != nil {
			is := *one
			is.Subscription += made.ID[:4]
			is.Customer += made.ID[:4]
			ok(m.Settle(made.ID, is))
		}
	}
	if then != nil {
		ok(then(m, ids[0], first))
	}
	return ids
}

// deletes is an owner who deletes an organization, and what is left of it goes, unless it is cut off.
func deletes(cutOff bool, then func(m *service.Main) error) func(m *service.Main, id, owner string) error {
	return func(m *service.Main, id, owner string) error {
		err := m.DeleteOrganization(id, "Boxworks", owner)
		if err == nil && !cutOff {
			err = m.OrganizationGone(id)
		}
		if err == nil && then != nil {
			err = then(m)
		}
		return err
	}
}

// forNobody is a payment that came once its organization was deleted, and was given back or wasn't yet.
func forNobody(back bool) func(m *service.Main) error {
	return func(m *service.Main) error {
		err := m.NoteSecond(service.Second{Subscription: "sub_zzlate", Customer: "cus_zz"})
		if err == nil && back {
			err = m.SecondPaidBack("sub_zzlate", pay.Money{Amount: 1357, Currency: "usd"})
		}
		return err
	}
}

// saysNothingOfThem fails where what is said names anybody who pays, or what and how much.
func saysNothingOfThem(t *testing.T, what, said string, ids []string) {
	t.Helper()
	for _, not := range append([]string{"sub_", "cus_", "price_", "prod_", "in_zz", "Boxworks", "people.example", "Zz-", "1357", "13.57", "usd", "4242"}, ids...) {
		if strings.Contains(said, not) {
			t.Errorf("E31 %s it says %q: %s", what, not, said)
		}
	}
}

// TestTheServiceDoesNotStartWithoutStripeWhereSomebodyPays, also where only something is still to be
// ended or paid back at Stripe. It says in one line which settings are missing, how many pay and what to
// do, and leaves the folder as it was.
func TestTheServiceDoesNotStartWithoutStripeWhereSomebodyPays(t *testing.T) { // design E31, PAY-R4
	t.Parallel()
	built := forAnyFolder(t)
	type all = []*pay.Standing
	for what, tc := range map[string]struct {
		orgs all
		then func(m *service.Main, id, owner string) error
		pay  string // how many, "" where nobody does any more
	}{
		"a plan":                                 {all{paysNow}, nil, "1 organization"},
		"an extra alone":                         {all{paysFor(nil, "mail")}, nil, "1 organization"},
		"a month that failed":                    {all{unpaid}, nil, "1 organization"},
		"a payment that is disputed":             {all{disputed}, nil, "1 organization"},
		"cancelled for the 1st":                  {all{cancelled}, nil, "1 organization"},
		"cancelled, and its last day is over":    {all{lastDay}, nil, "1 organization"},
		"three that pay, beside others":          {all{nil, nowOver, paysNow, unpaid, cancelled, nil}, nil, "3 organizations"},
		"deleted, and not ended at Stripe yet":   {all{cancelled}, deletes(true, nil), ""},
		"paid for one that was deleted":          {all{nowOver, nil}, deletes(false, forNobody(false)), ""},
		"ended for want of it, and to give back": {all{unpaid}, endsUnpaid, ""},
		"paid twice, and one is to give back": {all{nowOver}, func(m *service.Main, id, _ string) error {
			return m.NoteSecond(service.Second{Subscription: "sub_zztwo", Customer: "cus_zz", Organization: id})
		}, ""},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			ids := p.whoPaid(t, tc.orgs, tc.then)
			p.last = append(p.hosting(), "STRIPE_KEY=") // a line that is left empty is none
			why := reason(t, p.refuses(t))
			if n := strings.Count(strings.TrimSpace(why), "\n"); n != 0 {
				t.Errorf("E31 %s it says why in %d lines, want one: %q", what, n+1, why)
			}
			for _, says := range []string{"STRIPE_KEY", "STRIPE_WEBHOOK_SECRET", "docs/hosted.md"} {
				if !strings.Contains(why, says) {
					t.Errorf("E31 %s it doesn't say %q: %q", what, says, why)
				}
			}
			if tc.pay != "" && !regexp.MustCompile(`\b`+tc.pay+`\b`).MatchString(why) {
				t.Errorf("E31 %s it doesn't say that %s: %q", what, tc.pay, why)
			}
			saysNothingOfThem(t, what, why, ids)
		})
	}
}

// endsUnpaid is a plan that ended for want of a payment, while what was paid since is still to go back.
func endsUnpaid(m *service.Main, id, _ string) error {
	if err := m.MissingEnding(id); err != nil {
		return err
	}
	is, err := m.Standing(id)
	if err != nil {
		return err
	}
	over := *nowOver
	over.Subscription, over.Customer, over.Asked = is.Subscription, is.Customer, time.Now().UTC()
	return m.Settle(id, over)
}

// TestTheServiceStartsWithoutStripeOnceAllHasEnded: nothing is left to do at Stripe. That whoever runs
// the service has still to be told of something holds up nothing.
func TestTheServiceStartsWithoutStripeOnceAllHasEnded(t *testing.T) { // design E31, PAY-AC5
	t.Parallel()
	built := forAnyFolder(t)
	for what, tc := range map[string]struct {
		orgs []*pay.Standing
		then func(m *service.Main, id, owner string) error
	}{
		"all ended":                             {[]*pay.Standing{nowOver, nowOver, nil}, nil},
		"nobody ever paid":                      {[]*pay.Standing{nil}, nil},
		"deleted after it had ended":            {[]*pay.Standing{nowOver, nil}, deletes(true, nil)},
		"what came for a deleted one went back": {[]*pay.Standing{nowOver, nil}, deletes(false, forNobody(true))},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			p.whoPaid(t, tc.orgs, tc.then)
			p.last = p.hosting()
			p.start(t)
			if said := p.logged(); strings.Contains(said, "STRIPE_") {
				t.Errorf("E31 %s it asks for Stripe's settings:\n%s", what, said)
			}
		})
	}
}

// TestOneOfStripesTwoIsSaidAsSuch, also where somebody pays.
func TestOneOfStripesTwoIsSaidAsSuch(t *testing.T) { // design E31, PAY-R15
	t.Parallel()
	built := forAnyFolder(t)
	for set, missing := range map[string]string{"STRIPE_KEY=" + stripetest.Key: "STRIPE_WEBHOOK_SECRET", "STRIPE_WEBHOOK_SECRET=" + stripetest.Secret: "STRIPE_KEY"} {
		t.Run("without "+missing, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			ids := p.whoPaid(t, []*pay.Standing{paysNow}, nil)
			p.last = append(p.hosting(), set)
			why := reason(t, p.refuses(t))
			if !strings.Contains(why, missing+" is not set, and the other of Stripe's two is: set both or neither") {
				t.Errorf("E31 it says %q", why)
			}
			saysNothingOfThem(t, "without "+missing, why, ids)
		})
	}
}

// TestAnInstallIsNotAskedWhoPays, also where the main database of a service is in its folder.
func TestAnInstallIsNotAskedWhoPays(t *testing.T) { // design E31, PAY-AC42, PAY-R24
	t.Parallel()
	p := newProgram(t, forAnyFolder(t))
	p.whoPaid(t, []*pay.Standing{paysNow}, nil)
	p.last = append(p.hosting(), "HOSTED_DIR=")
	p.start(t)
	if said := p.logged(); strings.Contains(strings.ToLower(said), "stripe") {
		t.Errorf("E31 an install speaks of Stripe:\n%s", said)
	}
}

// TestTheCommandsWorkWithoutStripeWhereSomebodyPays, as they do where nobody does.
func TestTheCommandsWorkWithoutStripeWhereSomebodyPays(t *testing.T) { // design E31
	t.Parallel()
	p := newProgram(t, forAnyFolder(t))
	id := p.whoPaid(t, []*pay.Standing{paysNow}, nil)[0]
	p.last = p.hosting()
	for _, args := range [][]string{{"org", "list"}, {"plan", "list"}, {"backup", "create"},
		{"org", "exception", id, "users=9", "until=" + time.Now().AddDate(0, 1, 0).Format(time.DateOnly), "why=zz"}, {"org", "exception", id, "none"}} {
		p.command(t, args...)
	}
	const notSetUp = "Error: Stripe is not set up: STRIPE_KEY and STRIPE_WEBHOOK_SECRET are not set.\n"
	if said := p.refuses(t, "plan", "check"); said != notSetUp {
		t.Errorf(`E31 "formward plan check" says %q, want %q`, said, notSetUp)
	}
}
