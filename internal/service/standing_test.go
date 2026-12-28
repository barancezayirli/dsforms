package service_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
)

// How a subscription stands, written down (T21 of phase 3). What is expected comes from
// planning/specs/payments.md, the design's §2, E4, E9, E14, E22 to E25 and D11, and the epic's
// T21. What is sold is in catalogue_test.go. Every name, number and price is made up.

// prices are those of products of the list, by their short names.
func prices(products ...string) (all []pay.Price) {
	for _, one := range products {
		cents := map[string]int64{"small": 1100, "big": 3300, "mail": 700}[one]
		all = append(all, pay.Price{ID: "price_prod_" + one, Product: "prod_" + one, Sum: pay.Money{Amount: cents, Currency: "usd"},
			Every: "month", Count: 1, TaxIncluded: true, Monthly: true})
	}
	return all
}

// paid is what somebody has by a subscription that was asked about at the world's clock.
func (w *world) paid(products ...string) pay.Standing {
	return pay.Standing{Subscription: "sub_1", Customer: "cus_1", State: pay.Active, Prices: prices(products...),
		PaidUntil: time.Date(2027, 4, 1, 10, 0, 0, 0, time.UTC), Card: pay.Card{Kind: "card", Brand: "visa", Last4: "4242"}, Asked: w.now}
}

func (w *world) standsAs(id string, s pay.Standing) {
	w.t.Helper()
	w.must(w.Settle(id, s))
}

// onPlan is the name of the plan an organization has now, which it has without an exception too.
func (w *world) onPlan(id string) string {
	w.t.Helper()
	p := w.inForce(id)
	agreed, _, err := w.Agreed(id)
	w.must(err)
	if agreed != p {
		w.t.Errorf("without an exception it was agreed on %+v, and in force is %+v", agreed, p)
	}
	return p.Name
}

// soldWorld is a service with the list of catalogue, and an organization on its first plan.
func soldWorld(t *testing.T) (w *world, id string) {
	t.Helper()
	w = bare(t)
	w.takesOver()
	id = w.organization("One", w.account("ada"))
	w.toLookAt()
	return w, id
}

func (w *world) stands(id string) pay.Standing {
	w.t.Helper()
	s, err := w.Standing(id)
	w.must(err)
	return s
}

// said is a standing in words that can be compared.
func said(s pay.Standing) string {
	var out []string
	add := func(all []pay.Price) {
		for _, one := range all {
			out = append(out, one.Product+"/"+one.ID+"/"+one.Sum.Currency+string(rune('0'+one.Sum.Amount/1100)))
		}
		out = append(out, ";")
	}
	add(s.Prices)
	add(s.Next)
	for _, one := range []time.Time{s.NextAt, s.PaidUntil, s.Failed, s.Asked} {
		out = append(out, one.UTC().Format(time.StampMilli+" 2006"))
	}
	out = append(out, s.Subscription, s.Customer, s.Card.Kind, s.Card.Brand, s.Card.Last4, map[pay.State]string{pay.Active: "active", pay.Late: "late", pay.NotBegun: "not begun", pay.Ended: "ended", pay.Unsure: "unsure"}[s.State])
	return strings.Join(out, " ")
}

func TestWhatIsPaidHoldsAtOnce(t *testing.T) { // PAY-R7, PAY-AC17, PAY-R14
	t.Parallel()
	w, id := soldWorld(t)
	other := w.organization("Other", w.account("omar"))
	w.toLookAt()
	same(t, "PAY-R7 where nothing was paid there stands", said(w.stands(id)), said(pay.Standing{}))

	s := w.paid("small", "mail")
	s.Failed, s.Next, s.NextAt = w.now.Add(-time.Hour), prices("mail"), time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
	w.standsAs(id, s)
	same(t, "PAY-R7 it has", w.inForce(id), planned("Small (made up)", 13, 14, 15, 15, 446, true))
	same(t, "PAY-R7 to be looked at are", w.toLookAt(), "One")
	same(t, "PAY-R7 the other one has", w.onPlan(other), "Start (made up)")
	same(t, "PAY-R7 kept is", said(w.stands(id)), said(s))
	program := w.opened()
	kept, err := program.Standing(id)
	w.must(err)
	same(t, "PAY-R7 a program beside it reads", said(kept), said(s))

	w.now = w.now.Add(time.Minute)
	w.standsAs(id, w.paid("mail"))
	same(t, "PAY-D6 with an extra alone it has", w.inForce(id), planned("Start (made up)", 3, 4, 5, 14, 436, false))
	w.now = w.now.Add(time.Minute)
	w.standsAs(id, w.paid("big"))
	same(t, "PAY-R7 with another plan and no extra it has", w.inForce(id), planned("Big (made up)", 33, 34, 35, 16, 36, true))
}

// TestTheSameAnswerAgainIsNoChange: each night asks about everybody, and nobody's messages are
// gone through for it.
func TestTheSameAnswerAgainIsNoChange(t *testing.T) { // PAY-AC30
	t.Parallel()
	w, id := soldWorld(t)
	w.standsAs(id, w.paid("small", "mail"))
	w.toLookAt()
	w.now = w.now.Add(time.Minute)
	again := w.paid("mail", "small") // Stripe has them in no order
	again.PaidUntil, again.Card.Last4 = again.PaidUntil.AddDate(0, 1, 0), "0005"
	w.standsAs(id, again)
	same(t, "PAY-AC30 after the same again to be looked at are", w.toLookAt(), "")
	if s := w.stands(id); !s.Asked.Equal(w.now) || !s.PaidUntil.Equal(again.PaidUntil) || s.Card.Last4 != "0005" {
		t.Errorf("PAY-AC30 what else has changed isn't kept: %+v", s)
	}
}

// TestTheLaterAskedAnswerStands, whichever comes first, and a thousandth of a second is enough.
func TestTheLaterAskedAnswerStands(t *testing.T) { // PAY-AC30, design E4
	t.Parallel()
	w, id := soldWorld(t)
	late := w.paid("big", "mail")
	w.standsAs(id, late)
	w.toLookAt()
	kept := dbfail.Keep(t, w.DB())
	for what, early := range map[string]pay.Standing{"another plan": w.paid("small"), "an end": w.paid(), "another subscription": w.paid("small")} {
		early.Asked = late.Asked.Add(-time.Millisecond)
		switch what {
		case "an end":
			early.State = pay.Ended
		case "another subscription":
			early.Subscription = "sub_0"
		}
		w.standsAs(id, early)
		if changed := kept.Changed(); changed != "" {
			t.Errorf("design E4 %s that was asked for before, and comes after, changes:\n%s", what, changed)
		}
	}
	next := w.paid("small")
	next.Asked = late.Asked.Add(time.Millisecond)
	w.now = w.now.Add(time.Second)
	w.standsAs(id, next)
	same(t, "design E4 asked a moment later it has", w.onPlan(id), "Small (made up)")
	again := w.paid("big") // in the same moment, the one that is written last
	again.Asked = next.Asked
	w.standsAs(id, again)
	same(t, "design E4 asked in the same moment it has", w.onPlan(id), "Big (made up)")
}

// TestAnAnswerFromAClockThatWasAheadGivesWay, or nothing would count for as long.
func TestAnAnswerFromAClockThatWasAheadGivesWay(t *testing.T) { // PAY-R14
	t.Parallel()
	w, id := soldWorld(t)
	now := w.now
	w.now = now.AddDate(1, 0, 0)
	w.standsAs(id, w.paid("small"))
	w.now = now
	w.standsAs(id, w.paid("big"))
	same(t, "PAY-R14 after a clock that was ahead it has", w.onPlan(id), "Big (made up)")
}

// TestTwoAnswersAtTheSameMoment, of two programs: the one asked for later stands.
func TestTwoAnswersAtTheSameMoment(t *testing.T) { // PAY-AC30, design E4
	t.Parallel()
	w, id := soldWorld(t)
	early, late := w.paid("small", "mail"), w.paid("big")
	early.Asked = late.Asked.Add(-time.Second)
	writes := func(s pay.Standing) func(m *service.Main) error {
		return func(m *service.Main) error { return m.Settle(id, s) }
	}
	for _, err := range dbfail.Together(t, w.Main, w.opened, writes(late), writes(early), writes(early)) {
		is(t, "design E4 at the same moment", err, nil)
	}
	same(t, "design E4 at the same moment it has", w.inForce(id), planned("Big (made up)", 33, 34, 35, 16, 36, true))
}

// TestWhatIsNotedBeginsByTheClockAlone: Stripe is away over the turn of the month, and nobody
// writes anything.
func TestWhatIsNotedBeginsByTheClockAlone(t *testing.T) { // PAY-R14, design E9, E22
	t.Parallel()
	for _, turn := range []time.Time{
		time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC), time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2028, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2029, 3, 1, 0, 0, 0, 0, time.UTC),
	} {
		t.Run(turn.Format(time.DateOnly), func(t *testing.T) {
			t.Parallel()
			w, _ := soldWorld(t)
			w.now = turn.AddDate(0, 0, -9)
			was := planned("Big (made up)", 33, 34, 35, 16, 466, true)
			begins := map[string]struct {
				next []pay.Price
				want plan.Plan
			}{
				"a smaller plan":                {prices("small", "mail"), planned("Small (made up)", 13, 14, 15, 15, 446, true)},
				"a smaller plan without emails": {prices("small"), planned("Small (made up)", 13, 14, 15, 15, 16, true)},
				"the same plan without emails":  {prices("big"), planned("Big (made up)", 33, 34, 35, 16, 36, true)},
				"the first plan, with emails":   {prices("mail"), planned("Start (made up)", 3, 4, 5, 14, 436, false)},
				"an end":                        {nil, planned("Start (made up)", 3, 4, 5, 14, 6, false)},
			}
			ids := map[string]string{}
			for what, one := range begins {
				id := w.organization(what, w.account(strings.NewReplacer(" ", "", ",", "").Replace(what)))
				s := w.paid("big", "mail")
				s.PaidUntil, s.Next, s.NextAt = turn.Add(10*time.Hour), one.next, turn
				w.standsAs(id, s)
				ids[what] = id
			}
			w.toLookAt()
			kept := dbfail.Keep(t, w.DB())
			for what, one := range begins {
				for now, want := range map[time.Time]plan.Plan{turn.Add(-time.Second): was, turn: one.want, turn.Add(10 * time.Hour): one.want, turn.AddDate(0, 0, 40): one.want} {
					w.now = now
					w.onPlan(ids[what])
					same(t, "design E22 with "+what+" noted, at "+now.Format(time.DateTime)+" it has", w.inForce(ids[what]), want)
				}
			}
			if changed := kept.Changed(); changed != "" {
				t.Errorf("design E22 asked what is in force, it writes:\n%s", changed)
			}
		})
	}
}

// TestWhatWasPaidGoesOnUntilStripeSaysOtherwise: the 1st comes, and Stripe charges an hour
// later or is away for days. There is no gap.
func TestWhatWasPaidGoesOnUntilStripeSaysOtherwise(t *testing.T) { // PAY-R14, design E22
	t.Parallel()
	w, id := soldWorld(t)
	s := w.paid("small", "mail")
	w.standsAs(id, s)
	for _, now := range []time.Time{s.PaidUntil.Add(-10 * time.Hour), s.PaidUntil.Add(-time.Second), s.PaidUntil, s.PaidUntil.Add(time.Hour), s.PaidUntil.AddDate(0, 0, 3)} {
		w.now = now
		w.onPlan(id)
		same(t, "design E22 at "+now.Format(time.DateTime)+" it has", w.inForce(id), planned("Small (made up)", 13, 14, 15, 15, 446, true))
	}
	// A month that isn't paid changes nothing by itself either.
	late := w.paid("small", "mail")
	late.State, late.Failed = pay.Late, s.PaidUntil.Add(time.Hour)
	w.standsAs(id, late)
	same(t, "design E11 with a month that isn't paid it has", w.inForce(id), planned("Small (made up)", 13, 14, 15, 15, 446, true))
	if s := w.stands(id); s.State != pay.Late || !s.Failed.Equal(late.Failed) {
		t.Errorf("design E11 kept is %+v", s)
	}
}

// TestWhoeverStopsPayingFallsBack to the first plan, also where whoever made the organization
// has another one there. Nothing is deleted, and a third one there is still refused.
func TestWhoeverStopsPayingFallsBack(t *testing.T) { // PAY-R14, PAY-AC30, PAY-D11, design E25
	t.Parallel()
	for _, state := range []pay.State{pay.Ended, pay.NotBegun} {
		w, id := soldWorld(t)
		ada, err := w.Organization(id)
		w.must(err)
		w.standsAs(id, w.paid("small", "mail"))
		for _, form := range []string{"f1", "f2", "f3", "f4", "f5"} { // more than the first plan has
			w.must(w.AddAddress(id, service.AForm, form))
		}
		second, err := w.CreateOrganization("Second", ada.MadeBy)
		w.must(err)
		w.toLookAt()
		w.now = w.now.Add(time.Minute)
		none := w.paid()
		none.State = state
		w.standsAs(id, none)
		same(t, "PAY-D11 it has", w.inForce(id), planned("Start (made up)", 3, 4, 5, 14, 6, false))
		same(t, "PAY-D11 the second one has", w.onPlan(second.ID), "Start (made up)")
		same(t, "PAY-D11 to be looked at are", w.toLookAt(), "One")
		used, err := w.Usage(id)
		w.must(err)
		same(t, "PAY-AC30 of its forms are left", used.Forms, 5)
		_, err = w.CreateOrganization("Third", ada.MadeBy)
		is(t, "PAY-D11 a third one on the first plan", err, service.ErrOneOnFirstPlan)
		// It pays again.
		w.now = w.now.Add(time.Minute)
		w.standsAs(id, w.paid("big"))
		same(t, "PAY-R7 paid again it has", w.onPlan(id), "Big (made up)")
	}
}

// TestWhoeverFallsBackFallsToThePlanThatIsFirstThen, also where the end was noted before.
func TestWhoeverFallsBackFallsToThePlanThatIsFirstThen(t *testing.T) { // PAY-AC4, design E22
	t.Parallel()
	w, noted := soldWorld(t)
	now := w.organization("Now", w.account("omar"))
	s := w.paid("big")
	w.standsAs(now, s)
	s.Subscription, s.NextAt = "sub_2", time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
	w.standsAs(noted, s)
	w.takesOver(func(c *pay.Catalogue) {
		c.Plans[0].First, c.Plans[0].Sum.Amount = false, 100
		c.Plans = append(c.Plans, pay.Plan{Offer: sold("prod_free", 0, 9), Name: "Free (made up)", First: true, Forms: 1})
	})
	w.now = s.NextAt
	same(t, "PAY-AC4 by the clock it falls to", w.onPlan(noted), "Free (made up)")
	ended := w.paid()
	ended.State = pay.Ended
	w.standsAs(now, ended)
	same(t, "PAY-AC4 when it ends it falls to", w.onPlan(now), "Free (made up)")
	// Once it is there it stays there, whichever is the first one later.
	w.now = w.now.Add(time.Minute)
	w.takesOver(func(c *pay.Catalogue) {
		c.Plans = append(c.Plans, pay.Plan{Offer: pay.Offer{Product: "prod_free"}, Name: "Free (made up)", Forms: 1})
	})
	same(t, "PAY-AC4 with another first plan it stays on", w.onPlan(now), "Free (made up)")
}

// TestAPlanThatNobodyPaidStays: one that was given by hand before Stripe was set up. An extra
// that is paid beside it ends without it.
func TestAPlanThatNobodyPaidStays(t *testing.T) { // PAY-AC5, PAY-R4
	t.Parallel()
	w := newWorld(t)
	id := w.organization("One", w.account("ada"))
	w.must(w.PutOnPlan(id, big))
	w.takesOver()
	given := w.inForce(id)
	step := func(what string, s pay.Standing, want plan.Plan) {
		t.Helper()
		w.now = w.now.Add(time.Minute)
		s.Asked = w.now
		w.standsAs(id, s)
		same(t, "PAY-AC5 with a plan that was given, and "+what+", it has", w.inForce(id), want)
	}
	ended, begins := w.paid(), w.paid("mail")
	ended.State, begins.State = pay.Ended, pay.NotBegun
	begins.Prices = nil
	with := given
	with.Emails += 430
	step("a payment that has not begun", begins, given)
	step("an extra", w.paid("mail"), with)
	step("the extra ended", ended, given)
	step("a plan that is paid", w.paid("small"), planned("Small (made up)", 13, 14, 15, 15, 16, true))
	step("that plan ended", ended, planned("Start (made up)", 3, 4, 5, 14, 6, false))
}

// TestWhatCanNotStandIsRefused, and changes nothing: the words and numbers come from outside.
func TestWhatCanNotStandIsRefused(t *testing.T) { // PAY-R14, PAY-R16
	t.Parallel()
	w, id := soldWorld(t)
	w.standsAs(id, w.paid("small", "mail"))
	w.now = w.now.Add(time.Minute)
	kept := dbfail.Keep(t, w.DB())
	strange := prices("small")
	strange[0].Product = "prod_strange"
	for what, tc := range map[string]struct {
		spoil func(s *pay.Standing)
		want  error
	}{
		"a state that nobody knows":           {func(s *pay.Standing) { s.State = pay.Unsure }, nil},
		"a state that nobody knows, ended":    {func(s *pay.Standing) { s.State, s.Prices = pay.Unsure, nil }, nil},
		"a state that there isn't":            {func(s *pay.Standing) { s.State = 99 }, nil},
		"a product that isn't known":          {func(s *pay.Standing) { s.Prices = append(s.Prices, strange...) }, service.ErrNotSold},
		"only a product that isn't known":     {func(s *pay.Standing) { s.Prices = strange }, service.ErrNotSold},
		"one that isn't known from the 1st":   {func(s *pay.Standing) { s.Next, s.NextAt = strange, s.PaidUntil }, service.ErrNotSold},
		"a price without a product":           {func(s *pay.Standing) { s.Prices[0].Product = "" }, service.ErrNotSold},
		"two plans":                           {func(s *pay.Standing) { s.Prices = prices("small", "big") }, nil},
		"two plans from the 1st":              {func(s *pay.Standing) { s.Next, s.NextAt = prices("small", "big"), s.PaidUntil }, nil},
		"paid, with nothing in it":            {func(s *pay.Standing) { s.Prices = nil }, nil},
		"late, with nothing in it":            {func(s *pay.Standing) { s.State, s.Prices = pay.Late, nil }, nil},
		"no subscription":                     {func(s *pay.Standing) { s.Subscription = "" }, nil},
		"no moment at which Stripe was asked": {func(s *pay.Standing) { s.Asked = time.Time{} }, nil},
	} {
		s := w.paid("big")
		tc.spoil(&s)
		err := w.Settle(id, s)
		if err == nil || tc.want != nil && !errors.Is(err, tc.want) {
			t.Errorf("PAY-R14 %s: %v, want a refusal (%v)", what, err, tc.want)
		}
		if err != nil {
			for _, word := range []string{"prod_strange", "cus_1", "sub_1", "3300", "Big"} {
				if strings.Contains(err.Error(), word) {
					t.Errorf("PAY-R15 the refusal of %s names %q: %v", what, word, err)
				}
			}
		}
		if changed := kept.Changed(); changed != "" {
			t.Fatalf("PAY-R14 %s is refused, and changes:\n%s", what, changed)
		}
	}
	is(t, "design E23 an organization that is gone", w.Settle("gone", w.paid("small")), service.ErrNotFound)
	_, err := w.Standing("gone")
	is(t, "design E23 how one stands that is gone", err, service.ErrNotFound)
	is(t, "design E23 a customer of one that is gone", w.KeepCustomer("gone", "cus_9"), service.ErrNotFound)
	if changed := kept.Changed(); changed != "" {
		t.Errorf("design E23 for an organization that is gone it writes:\n%s", changed)
	}
}

// TestWhatIsNoLongerSoldCanBePaid by whoever has it, at the price they have it for.
func TestWhatIsNoLongerSoldCanBePaid(t *testing.T) { // PAY-AC4, PAY-AC2, design E12
	t.Parallel()
	w, id := soldWorld(t)
	w.takesOver(func(c *pay.Catalogue) {
		c.Plans[1].Price, c.Plans[1].Sum.Amount, c.Plans[1].Forms = "price_new", 2200, 14
		c.Extras = nil
	})
	w.standsAs(id, w.paid("small", "mail"))
	same(t, "PAY-AC4 it has", w.inForce(id), planned("Small (made up)", 14, 14, 15, 15, 446, true))
	if s := w.stands(id); len(s.Prices) != 2 || s.Prices[0].Sum.Amount+s.Prices[1].Sum.Amount != 1800 {
		t.Errorf("design E12 it pays %+v, want what it paid before", s.Prices)
	}
	w.takesOver(func(c *pay.Catalogue) { c.Plans, c.Extras = []pay.Plan{c.Plans[0], c.Plans[2]}, nil })
	w.now = w.now.Add(time.Minute)
	w.standsAs(id, w.paid("small", "mail"))
	same(t, "PAY-AC4 with both off sale it has", w.inForce(id).Emails, 446)
}

// TestAnExceptionHoldsOverWhatIsPaid, for each number that it names.
func TestAnExceptionHoldsOverWhatIsPaid(t *testing.T) { // design E14
	t.Parallel()
	w, id := soldWorld(t)
	forms := 99
	w.must(w.SetException(service.Exception{Organization: id, Why: "by phone", Exception: plan.Exception{Change: plan.Change{Forms: &forms}, LastDay: w.now.AddDate(1, 0, 0)}}))
	w.standsAs(id, w.paid("small", "mail"))
	same(t, "design E14 it has", w.inForce(id), planned("Small (made up)", 99, 14, 15, 15, 446, true))
	ended := w.paid()
	ended.State = pay.Ended
	w.standsAs(id, ended)
	same(t, "design E14 when it ends it has", w.inForce(id), planned("Start (made up)", 99, 4, 5, 14, 6, false))
}

func TestTheCustomerIsKeptBeforeAnythingIsPaid(t *testing.T) { // PAY-AC30, design E2
	t.Parallel()
	w, id := soldWorld(t)
	before := w.inForce(id)
	for range 2 {
		w.must(w.KeepCustomer(id, "cus_1"))
	}
	same(t, "design E2 where nothing is paid there stands", said(w.stands(id)), said(pay.Standing{Customer: "cus_1"}))
	same(t, "design E2 it has", w.inForce(id), before)
	same(t, "design E2 to be looked at are", w.toLookAt(), "")
	w.standsAs(id, w.paid("small"))
	paid := said(w.stands(id))
	w.must(w.KeepCustomer(id, "cus_1"))
	same(t, "design E2 kept again there stands", said(w.stands(id)), paid)
}

// TestADatabaseFromBeforeKnowsWhatIsPaid: the one that phase 2 left.
func TestADatabaseFromBeforeKnowsWhatIsPaid(t *testing.T) { // PAY-R14, design §2
	t.Parallel()
	w := ofPhase2(t)
	w.Main = w.opened()
	w.takesOver()
	id := w.named("on both")
	w.standsAs(id, w.paid("small", "mail"))
	w.must(w.Close())
	w.Main = w.opened()
	same(t, "design §2 after a start there stands", said(w.stands(id)), said(w.paid("small", "mail")))
	agreed, _, err := w.Agreed(id)
	w.must(err)
	same(t, "design §2 after a start it has", agreed, planned("Small (made up)", 13, 14, 15, 15, 446, true))
}

// TestADisputeIsKeptAsOne: whoever reads how it stands is told what is missing, and why.
func TestADisputeIsKeptAsOne(t *testing.T) { // PAY-R13, PAY-D10, design E32
	t.Parallel()
	w, id := soldWorld(t)
	for _, is := range []struct{ late, disputed bool }{{}, {true, true}, {true, false}, {true, true}, {}} {
		w.now = w.now.Add(time.Minute)
		s := w.paid("small", "mail")
		if s.Disputed = is.disputed; is.late {
			s.State, s.Failed = pay.Late, w.now.Add(-time.Hour)
		}
		w.standsAs(id, s)
		if kept := w.stands(id); kept.Disputed != is.disputed || said(kept) != said(s) {
			t.Errorf("design E32 kept is %+v, want %+v", kept, s)
		}
		same(t, "PAY-R13 it has", w.inForce(id), planned("Small (made up)", 13, 14, 15, 15, 446, true))
	}
}
