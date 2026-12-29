package service_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What is sold in Stripe, taken over (T20 of phase 3). What is expected comes from
// planning/specs/payments.md, the design's §2 and E12, and the epic's T20. Every name, number
// and price is made up.

func sold(id string, cents int64, place int) pay.Offer {
	return pay.Offer{Product: id, Price: "price_" + id, Sum: pay.Money{Amount: cents, Currency: "usd"}, Place: place, OnSale: true}
}

// catalogue is three plans and an extra, as they are read from Stripe.
func catalogue() pay.Catalogue {
	return pay.Catalogue{
		Plans: []pay.Plan{
			{Offer: sold("prod_start", 0, 1), Name: "Start (made up)", First: true, Forms: 3, Users: 4, Submissions: 5, HeldDays: 14, Emails: 6},
			{Offer: sold("prod_small", 1100, 2), Name: "Small (made up)", Forms: 13, Users: 14, Submissions: 15, HeldDays: 15, Emails: 16, Agents: true, Twenty: true, Freebie: true, OwnName: true},
			{Offer: sold("prod_big", 3300, 3), Name: "Big (made up)", Forms: 33, Users: 34, Submissions: 35, HeldDays: 16, Emails: 36, Agents: true, Twenty: true, Freebie: true, OwnName: true},
		},
		Extras: []pay.Extra{{Offer: sold("prod_mail", 700, 1), Name: "Email (made up)", Emails: 430}},
	}
}

// takesOver takes a list over, changed or as it is.
func (w *world) takesOver(change ...func(c *pay.Catalogue)) {
	w.t.Helper()
	c := catalogue()
	for _, do := range change {
		do(&c)
	}
	w.must(w.TakeCatalogue(c))
}

// called is the plan with this name, on sale or not.
func (w *world) called(name string) service.Plan {
	w.t.Helper()
	all, err := w.Plans()
	w.must(err)
	at := slices.IndexFunc(all, func(p service.Plan) bool { return p.Name == name })
	if at < 0 {
		w.t.Fatalf("there is no plan %q among %+v", name, all)
	}
	return all[at]
}

// onSale is what can be chosen, by name and in its order.
func (w *world) onSale() string {
	w.t.Helper()
	plans, extras, err := w.OnSale()
	w.must(err)
	var out []string
	for _, p := range plans {
		out = append(out, p.Name)
	}
	out = append(out, "+")
	for _, x := range extras {
		out = append(out, x.Name)
	}
	return strings.ReplaceAll(strings.Join(out, " "), " (made up)", "")
}

// toLookAt is who was noted since it was asked last, by the name of the organization.
func (w *world) toLookAt() string {
	w.t.Helper()
	all, err := w.ToLookAt()
	w.must(err)
	var names []string
	for _, one := range all {
		o, err := w.Organization(one.Organization)
		w.must(err)
		w.must(w.LookedAt(one))
		names = append(names, o.Name)
	}
	slices.Sort(names)
	return strings.Join(names, " ")
}

// pays puts an organization on a plan, as one that has paid for it is.
func (w *world) pays(organization, name string) string {
	w.t.Helper()
	w.must(w.PutOnPlan(organization, w.called(name).ID))
	w.toLookAt()
	return organization
}

func TestWhatIsSoldIsTakenOverAsItStands(t *testing.T) { // PAY-AC1, PAY-R1
	t.Parallel()
	w := bare(t)
	plans, extras, err := w.OnSale()
	w.must(err)
	same(t, "PAY-R4 before anything is taken over on sale are", len(plans)+len(extras), 0)
	const odd = "<b>Small</b> & \"co\"\x1b[31m ñ漢ع '; --"
	w.takesOver(func(c *pay.Catalogue) { c.Plans[1].Name, c.Extras[0].Name = odd, odd })

	plans, extras, err = w.OnSale()
	w.must(err)
	if len(plans) != 3 || len(extras) != 1 {
		t.Fatalf("PAY-AC1 on sale are %d plans and %d extras, want 3 and 1", len(plans), len(extras))
	}
	for n, want := range []service.Plan{
		{ID: plans[0].ID, Plan: planned("Start (made up)", 3, 4, 5, 14, 6, false), First: true, Offer: sold("prod_start", 0, 1)},
		{ID: plans[1].ID, Plan: planned(odd, 13, 14, 15, 15, 16, true), Offer: sold("prod_small", 1100, 2)},
		{ID: plans[2].ID, Plan: planned("Big (made up)", 33, 34, 35, 16, 36, true), Offer: sold("prod_big", 3300, 3)},
	} {
		if plans[n] != want || want.ID == "" {
			t.Errorf("PAY-AC1 plan %d is\n%+v\nwant\n%+v", n+1, plans[n], want)
		}
	}
	if want := (service.Extra{ID: extras[0].ID, Name: odd, Extra: plan.Extra{Emails: 430}, Offer: sold("prod_mail", 700, 1)}); extras[0] != want || want.ID == "" {
		t.Errorf("PAY-AC1 the extra is\n%+v\nwant\n%+v", extras[0], want)
	}
	// It opens the service, and holds for a program beside this one at once.
	first, err := w.opened().FirstPlan()
	w.must(err)
	same(t, "PAY-AC1 the first plan", first, plans[0])
	id := w.organization("New", w.account("ada"))
	same(t, "PAY-AC1 a new organization has", w.inForce(id), planned("Start (made up)", 3, 4, 5, 14, 6, false))
}

// TestTheOrderOnSaleIsThatOfTheList, which has gone by place and price already.
func TestTheOrderOnSaleIsThatOfTheList(t *testing.T) { // PAY-AC1
	t.Parallel()
	w := bare(t)
	w.takesOver(func(c *pay.Catalogue) {
		more := pay.Plan{Offer: sold("prod_a", 300, 10), Name: "Ten", Forms: 1}
		dear, cheap := more, more
		dear.Offer, dear.Name = sold("prod_b", 4400, 2), "Dear"
		cheap.Offer, cheap.Name = sold("prod_z", 300, 2), "Cheap"
		c.Plans = []pay.Plan{c.Plans[0], cheap, c.Plans[1], dear, c.Plans[2], more}
		c.Extras = append(c.Extras, pay.Extra{Offer: sold("prod_c", 100, 2), Name: "Forms", Forms: 5})
	})
	same(t, "PAY-AC1 on sale are", w.onSale(), "Start Cheap Small Dear Big Ten + Email Forms")
	w.takesOver(func(c *pay.Catalogue) {
		c.Plans[1].Place, c.Plans[2].Place = 3, 2
		c.Plans[1], c.Plans[2] = c.Plans[2], c.Plans[1]
	})
	same(t, "PAY-AC1 with other places on sale are", w.onSale(), "Start Big Small + Email")
}

// TestALimitChangedInStripeHoldsForWhoeverHasIt, at once and for nobody else. What is there
// stays there, also where it is more than the plan has now.
func TestALimitChangedInStripeHoldsForWhoeverHasIt(t *testing.T) { // PAY-AC2, PAY-R1, design E12
	t.Parallel()
	w := bare(t)
	w.takesOver()
	one := w.pays(w.organization("One", w.account("ada")), "Small (made up)")
	two := w.pays(w.organization("Two", w.account("omar")), "Small (made up)")
	other := w.pays(w.organization("Other", w.account("mia")), "Big (made up)")
	mail := w.organization("Mail", w.account("eve"))
	w.must(support.HasExtra(w.DB(), mail, w.extra("Email (made up)").ID, plan.Extra{Emails: 430}, time.Time{}))
	w.toLookAt()
	for _, form := range []string{"f1", "f2", "f3"} {
		w.must(w.AddAddress(one, service.AForm, form))
	}
	now := func(change func(c *pay.Catalogue), who string) {
		t.Helper()
		w.takesOver(change)
		same(t, "PAY-AC2 to be looked at are", w.toLookAt(), who)
	}
	now(func(c *pay.Catalogue) { c.Plans[1].Submissions, c.Plans[1].Forms = 150, 2 }, "One Two")
	for _, id := range []string{one, two} {
		same(t, "PAY-AC2 whoever has it has", w.inForce(id), planned("Small (made up)", 2, 14, 150, 15, 16, true))
	}
	same(t, "PAY-AC2 on another plan there are", w.inForce(other), planned("Big (made up)", 33, 34, 35, 16, 36, true))
	used, err := w.Usage(one)
	w.must(err)
	same(t, "PAY-AC2 with fewer forms allowed there are", used.Forms, 3)
	same(t, "PAY-AC2 with an extra there are", w.inForce(mail).Emails, 436)
	now(func(c *pay.Catalogue) { c.Plans[1].Submissions, c.Plans[1].Forms, c.Extras[0].Emails = 150, 2, 500 }, "Mail")
	same(t, "PAY-AC2 with a bigger extra there are", w.inForce(mail).Emails, 506)
	// Back to where it was.
	now(func(*pay.Catalogue) {}, "Mail One Two")
	same(t, "PAY-AC2 with the forms back there are", w.inForce(one).Forms, 13)
}

// extra is the one with this name that is on sale.
func (w *world) extra(name string) service.Extra {
	w.t.Helper()
	_, extras, err := w.OnSale()
	w.must(err)
	at := slices.IndexFunc(extras, func(x service.Extra) bool { return x.Name == name })
	if at < 0 {
		w.t.Fatalf("no extra %q is on sale: %+v", name, extras)
	}
	return extras[at]
}

// TestAnotherPriceIsForWhoeverComes: the limits that came with it hold for all.
func TestAnotherPriceIsForWhoeverComes(t *testing.T) { // PAY-AC2, design E12
	t.Parallel()
	w := bare(t)
	w.takesOver()
	id := w.pays(w.organization("One", w.account("ada")), "Small (made up)")
	was := w.called("Small (made up)").ID
	w.takesOver(func(c *pay.Catalogue) {
		c.Plans[1].Price, c.Plans[1].Sum.Amount, c.Plans[1].Forms = "price_new", 1300, 14
	})
	is := w.called("Small (made up)")
	if is.ID != was || is.Price != "price_new" || is.Sum != (pay.Money{Amount: 1300, Currency: "usd"}) || !is.OnSale {
		t.Errorf("PAY-AC2 with another price the plan %s is %+v", was, is)
	}
	same(t, "PAY-AC2 whoever has it has forms", w.inForce(id).Forms, 14)
	w.takesOver(func(c *pay.Catalogue) { c.Plans[1].Name = "Little (made up)" })
	same(t, "PAY-AC1 with another name on sale are", w.onSale(), "Start Little Big + Email")
	same(t, "PAY-AC1 whoever has it reads", w.inForce(id).Name, "Little (made up)")
}

// TestTheSameListAgainChangesNothing: it is read each night and at each start, and nobody is
// looked at for it.
func TestTheSameListAgainChangesNothing(t *testing.T) { // PAY-AC1
	t.Parallel()
	w := bare(t)
	w.takesOver()
	w.pays(w.organization("One", w.account("ada")), "Small (made up)")
	id := w.organization("Mail", w.account("eve"))
	w.must(support.HasExtra(w.DB(), id, w.extra("Email (made up)").ID, plan.Extra{Emails: 430}, time.Time{}))
	w.toLookAt()
	kept := dbfail.Keep(t, w.DB())
	w.takesOver()
	if changed := kept.Changed(); changed != "" {
		t.Errorf("PAY-AC1 the same list again changes:\n%s", changed)
	}
	// Neither does what only a page shows.
	w.takesOver(func(c *pay.Catalogue) { c.Plans[1].Name, c.Plans[1].Sum.Amount, c.Plans[1].Place = "Another", 1200, 7 })
	same(t, "PAY-AC1 after another name and price to be looked at are", w.toLookAt(), "")
}

// TestWhatIsNoLongerSoldStaysWithWhoeverHasIt: taken off sale in Stripe, or not a word of it any
// more. It comes back when it is sold again.
func TestWhatIsNoLongerSoldStaysWithWhoeverHasIt(t *testing.T) { // PAY-AC4, PAY-R3
	t.Parallel()
	without := map[string]func(c *pay.Catalogue){
		"off sale": func(c *pay.Catalogue) {
			for _, o := range []*pay.Offer{&c.Plans[1].Offer, &c.Extras[0].Offer} {
				o.OnSale, o.Price, o.Sum = false, "", pay.Money{}
			}
			c.Plans[1], c.Plans[2] = c.Plans[2], c.Plans[1]
		},
		"gone": func(c *pay.Catalogue) { c.Plans, c.Extras = []pay.Plan{c.Plans[0], c.Plans[2]}, nil },
	}
	for what, change := range without {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := bare(t)
			w.takesOver()
			ids := []string{w.pays(w.organization("One", w.account("ada")), "Small (made up)"), w.pays(w.organization("Two", w.account("omar")), "Small (made up)")}
			extra := w.extra("Email (made up)").ID
			w.must(support.HasExtra(w.DB(), ids[0], extra, plan.Extra{Emails: 430}, time.Time{}))
			w.toLookAt()
			for range 2 { // and at the next look
				w.takesOver(change)
				same(t, "PAY-AC4 on sale are", w.onSale(), "Start Big +")
				same(t, "PAY-AC4 to be looked at are", w.toLookAt(), "")
				same(t, "PAY-AC4 the first of them has", w.inForce(ids[0]), planned("Small (made up)", 13, 14, 15, 15, 446, true))
				same(t, "PAY-AC4 the second of them has", w.inForce(ids[1]), planned("Small (made up)", 13, 14, 15, 15, 16, true))
				same(t, "PAY-AC4 the plan is on sale", w.called("Small (made up)").OnSale, false)
			}
			// One that left it finds it nowhere.
			w.pays(ids[1], "Big (made up)")
			same(t, "PAY-AC4 after one has left it on sale are", w.onSale(), "Start Big +")
			w.takesOver()
			same(t, "PAY-AC4 sold again on sale are", w.onSale(), "Start Small Big + Email")
			same(t, "PAY-AC4 sold again it has", w.inForce(ids[0]).Emails, 446)
		})
	}
	t.Run("its limits follow", func(t *testing.T) {
		t.Parallel()
		w := bare(t)
		w.takesOver()
		id := w.pays(w.organization("One", w.account("ada")), "Small (made up)")
		w.takesOver(func(c *pay.Catalogue) {
			c.Plans[1].Forms = 20
			without["off sale"](c)
		})
		same(t, "PAY-AC2 of a plan that isn't sold any more there are", w.inForce(id).Forms, 20)
	})
}

// TestAnotherPlanOfStripeBecomesTheFirst: who is on the old one stays there, and still has no
// second free one.
func TestAnotherPlanOfStripeBecomesTheFirst(t *testing.T) { // PAY-AC4
	t.Parallel()
	w := bare(t)
	w.takesOver()
	ada := w.account("ada")
	before := w.organization("Before", ada)
	w.toLookAt()
	w.takesOver(func(c *pay.Catalogue) {
		c.Plans[0].First, c.Plans[0].Sum.Amount = false, 100
		free := pay.Plan{Offer: sold("prod_free", 0, 1), Name: "Free (made up)", First: true, Forms: 1, Users: 1, Submissions: 1}
		c.Plans = append([]pay.Plan{free}, c.Plans...)
	})
	first, err := w.FirstPlan()
	w.must(err)
	same(t, "PAY-AC4 whoever falls back falls to", first.Name, "Free (made up)")
	same(t, "PAY-AC4 a new organization is on", w.inForce(w.organization("After", w.account("omar"))).Name, "Free (made up)")
	same(t, "PAY-AC4 one from before is on", w.inForce(before).Name, "Start (made up)")
	same(t, "PAY-AC4 to be looked at are", w.toLookAt(), "")
	_, err = w.CreateOrganization("Second", ada.ID)
	is(t, "PAY-AC4 a second free one", err, service.ErrOneOnFirstPlan)
}

// TestPlansMadeByCommandAreNotSold once Stripe has the list: who has one keeps it.
func TestPlansMadeByCommandAreNotSold(t *testing.T) { // PAY-AC5, PAY-R3, PAY-R4
	t.Parallel()
	w := newWorld(t) // small, the first one, and big
	free, paid := w.organization("Free", w.account("ada")), w.organization("Paid", w.account("omar"))
	w.must(w.PutOnPlan(paid, big))
	same(t, "PAY-R4 of plans made by command on sale are", w.onSale(), "+")
	w.toLookAt()
	w.takesOver()
	same(t, "PAY-AC5 on sale are", w.onSale(), "Start Small Big + Email")
	same(t, "PAY-AC5 who had the first one has", w.inForce(free), planned("The small one", 3, 4, 5, 14, 6, true))
	same(t, "PAY-AC5 who had another has", w.inForce(paid), planned("The big one", 30, 40, 50, 14, 60, true))
	same(t, "PAY-AC5 to be looked at are", w.toLookAt(), "")
	first, err := w.FirstPlan()
	w.must(err)
	same(t, "PAY-AC5 new organizations get", first.Name, "Start (made up)")
}

// TestAListThatCanNotBeIsRefused, and all stays as it was: the reader gives none like these,
// and a mistake in it must not empty the service.
func TestAListThatCanNotBeIsRefused(t *testing.T) { // PAY-R2, PAY-AC3
	t.Parallel()
	w := bare(t)
	w.takesOver()
	w.pays(w.organization("One", w.account("ada")), "Small (made up)")
	kept := dbfail.Keep(t, w.DB())
	for what, spoil := range map[string]func(c *pay.Catalogue){
		"nothing":                        func(c *pay.Catalogue) { *c = pay.Catalogue{} },
		"no first plan":                  func(c *pay.Catalogue) { c.Plans[0].First = false },
		"two first plans":                func(c *pay.Catalogue) { c.Plans[2].First = true },
		"a first plan that isn't sold":   func(c *pay.Catalogue) { c.Plans[0].OnSale = false },
		"a number below zero":            func(c *pay.Catalogue) { c.Plans[0].Forms, c.Plans[2].Users = 7, -1 },
		"too many days":                  func(c *pay.Catalogue) { c.Plans[0].Forms, c.Plans[2].HeldDays = 7, 3651 },
		"an extra that takes away":       func(c *pay.Catalogue) { c.Plans[0].Forms, c.Extras[0].Emails = 7, -1 },
		"a plan without an id":           func(c *pay.Catalogue) { c.Plans[0].Forms, c.Plans[2].Product = 7, "" },
		"the same plan twice":            func(c *pay.Catalogue) { c.Plans[0].Forms, c.Plans[2].Product = 7, c.Plans[1].Product },
		"a plan on sale without a price": func(c *pay.Catalogue) { c.Plans[0].Forms, c.Plans[2].Price = 7, "" },
	} {
		c := catalogue()
		spoil(&c)
		if err := w.TakeCatalogue(c); err == nil {
			t.Errorf("PAY-R2 a list with %s is taken over", what)
		}
		if changed := kept.Changed(); changed != "" {
			t.Fatalf("PAY-R2 a list with %s was refused, and changed:\n%s", what, changed)
		}
	}
}

// TestADatabaseFromBeforeTakesWhatIsSold: the one that phase 2 left, with organizations on plans.
func TestADatabaseFromBeforeTakesWhatIsSold(t *testing.T) { // PAY-AC5, design §2
	t.Parallel()
	w := ofPhase2(t)
	w.Main = w.opened()
	w.takesOver()
	same(t, "PAY-AC5 on sale are", w.onSale(), "Start Small Big + Email")
	same(t, "PAY-AC5 an organization from before has", w.inForce(w.named("on both")), but(planned("Emails for both", 9, 9, 9, 14, 1000, true), from3))
	w.must(w.NoteNews(pay.News{ID: "evt_1", Kind: "product.updated", About: pay.TheProducts, At: noon}))
	w.must(w.Close())
	w.Main = w.opened()
	same(t, "PAY-AC5 after a start on sale are", w.onSale(), "Start Small Big + Email")
	same(t, "PAY-AC5 after a start to be looked at are", w.told(pay.TheProducts), "evt_1")
}

// told is the news about something that nobody has looked at, by id.
func (w *world) told(about pay.About) string {
	w.t.Helper()
	all, err := w.NewsToLookAt(about)
	w.must(err)
	var ids []string
	for _, one := range all {
		ids = append(ids, one.ID)
	}
	return strings.Join(ids, " ")
}

// TestNewsIsNotedOnceAndUntilItWasLookedAt, however often and in whatever order it comes.
func TestNewsIsNotedOnceAndUntilItWasLookedAt(t *testing.T) { // PAY-R14, PAY-AC30, design E1, E3
	t.Parallel()
	w := newWorld(t)
	of := func(id string, about pay.About, at time.Time) pay.News {
		n := pay.News{ID: id, Kind: "product.updated", About: about, At: at}
		if about == pay.ACustomer {
			n.Kind, n.Organization, n.Customer, n.Subscription, n.Payment = "invoice.paid", "org-1", "cus_1", "sub_1", "pi_1"
		}
		return n
	}
	late, early := of("evt_late", pay.TheProducts, noon.Add(-time.Hour)), of("evt_early", pay.TheProducts, noon)
	customer := of("evt_customer", pay.ACustomer, noon)
	for _, n := range []pay.News{early, late, early, customer, late, customer} {
		w.must(w.NoteNews(n))
		w.now = w.now.Add(time.Second)
	}
	same(t, "design E1 about the products there are", w.told(pay.TheProducts), "evt_early evt_late")
	got, err := w.NewsToLookAt(pay.ACustomer)
	w.must(err)
	if len(got) != 1 || !got[0].At.Equal(customer.At) {
		t.Fatalf("design E1 about a customer there are %+v", got)
	}
	got[0].At = customer.At
	same(t, "design E1 what it is about", got[0], customer)

	w.must(w.NewsLookedAt("evt_early", "evt_customer"))
	w.must(w.NoteNews(early))
	w.must(w.NoteNews(customer))
	w.must(w.NewsLookedAt()) // of none
	same(t, "design E1 looked at and told again there are", w.told(pay.TheProducts)+", "+w.told(pay.ACustomer), "evt_late, ")
	w.must(w.NewsLookedAt("evt_late", "evt_never"))
	same(t, "design E3 all looked at there are", w.told(pay.TheProducts), "")
}

// TestTheSameNewsAtTheSameMoment, to two programs, is noted once and is no error for either.
func TestTheSameNewsAtTheSameMoment(t *testing.T) { // PAY-AC30, design E1
	t.Parallel()
	w := newWorld(t)
	notes := func(m *service.Main) error {
		return m.NoteNews(pay.News{ID: "evt_1", Kind: "price.updated", About: pay.TheProducts, At: noon})
	}
	for _, err := range dbfail.Together(t, w.Main, w.opened, notes, notes, notes) {
		is(t, "design E1 told at the same moment", err, nil)
	}
	same(t, "design E1 told at the same moment there are", w.told(pay.TheProducts), "evt_1")
}

// TestAListAndAnotherAtTheSameMoment: one of the two holds whole, and not a part of each.
func TestAListAndAnotherAtTheSameMoment(t *testing.T) { // PAY-R2, PAY-AC2
	t.Parallel()
	w := bare(t)
	w.takesOver()
	takes := func(forms int) func(m *service.Main) error {
		return func(m *service.Main) error {
			c := catalogue()
			for n := range c.Plans {
				c.Plans[n].Forms = forms
			}
			c.Extras[0].Emails = forms
			return m.TakeCatalogue(c)
		}
	}
	for _, err := range dbfail.Together(t, w.Main, w.opened, takes(71), takes(72)) {
		is(t, "PAY-R2 at the same moment", err, nil)
	}
	plans, extras, err := w.OnSale()
	w.must(err)
	for _, p := range plans {
		if p.Forms != extras[0].Emails || p.Forms != 71 && p.Forms != 72 {
			t.Errorf("PAY-R2 a plan has %d and the extra %d, want all of one list", p.Forms, extras[0].Emails)
		}
	}
}
