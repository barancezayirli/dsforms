package hosted_test

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What Stripe's tax makes of a product (Q7 of the QA of phase 3). Stripe is the seller, and sells nothing
// without a tax code, nor what has one that Managed Payments doesn't take. The first is a mistake like the
// others. The second can't be seen before somebody wants to pay. What Stripe answers to each was tried
// (planning/research/phase-3-stripe.md, 2026-12-28), and it says the same again to the same key for a day.

// wrongTax is what a product can be to Stripe's tax, so that nobody can pay for it. The first says nothing of
// itself, and the service sold it before it asked for one.
var wrongTax = map[string]func(s *shop, short string){
	"it has no tax code":                   func(s *shop, short string) { s.stripe.NeverTaxed(s.product[short]) },
	"its tax code isn't one that is taken": func(s *shop, short string) { s.changes(short, "tax_code", stripetest.Untaxed); s.unheard() },
}

// mendsTax sets the right one, and nobody here hears of it.
func (s *shop) mendsTax(short string) {
	s.t.Helper()
	s.changes(short, "tax_code", stripetest.Taxed)
	s.unheard()
}

// noneIsSold is what a customer reads then.
func (b *buyer) noneIsSold(what string, g got) {
	b.t.Helper()
	if g.code != http.StatusOK || g.to != "" {
		b.t.Fatalf("Q7 %s it is answered %d, to %q, want the page itself", what, g.code, g.to)
	}
	b.reads("Q7 "+what, g, noPageNow+" "+nothingWasPaid+". Try again in a few minutes.", "not: tax code", "not: Stripe")
	b.onlyOpen(what, "")
}

// TestWhatHasNoTaxCodeHoldsUpTheList: it is one email that names it and what to set, and nothing that is sold is
// changed until it is mended.
func TestWhatHasNoTaxCodeHoldsUpTheList(t *testing.T) { // PAY-AC3, PAY-R2, design E13, Q7
	t.Parallel()
	const right = "Start 3 for 0, Small 14 for 1100, Big 31 for 3300, "
	for what, one := range map[string]struct{ name, settings, then string }{
		"a plan":   {"Harbour", "formward=plan place=4 forms=40 users=30 submissions=900 held_days=30 emails=500 agents=no", right + "Harbour 40 for 4400, Email 430 for 700"},
		"an extra": {"Reports", "formward=extra place=2 emails=90", right + "Email 430 for 700, Reports 90 for 4400"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s := newShop(t, 0)
			r := s.opens()
			r.catchesUp()
			s.sells("new", one.name, 4400, one.settings)
			s.stripe.NeverTaxed(s.product["new"])
			s.sets("small", "forms=14")
			s.hears(r)
			r.catchesUp()
			s.is("Q7 without a tax code on sale are", s.sold(), asSetUp)
			s.hasWritten("at the first look at it", 0) // it may be half of a change
			for range 5 {
				r.catchesUp()
			}
			r.round()
			s.names("the email about it:", s.hasWritten("without a tax code", 1), "Something to mend in Stripe", one.name, "tax code")
			s.is("Q7 after the night on sale are", s.sold(), asSetUp)
			r.stops()
			r = s.opens()
			r.catchesUp()
			r.catchesUp()
			s.hasWritten("after a restart", 1)

			s.changes("new", "tax_code", stripetest.Taxed)
			s.hears(r)
			r.catchesUp()
			s.is("Q7 with it mended on sale are", s.sold(), one.then)
			s.hasWritten("with it mended", 1)
		})
	}
}

// TestWhatWasSoldWithoutATaxCodeStaysAsItWas: a service that sold it before it asked for one goes on, and
// whoever runs it is told.
func TestWhatWasSoldWithoutATaxCodeStaysAsItWas(t *testing.T) { // PAY-AC3, PAY-R2, design E13, Q7
	t.Parallel()
	s := newShop(t, 1)
	r := s.opens()
	r.catchesUp()
	s.pays(0, "Small")
	was := s.sold()
	s.stripe.NeverTaxed(s.product["big"]) // nobody can have bought them
	s.stripe.NeverTaxed(s.product["mail"])
	r.stops()
	r = s.opens()
	r.catchesUp()
	r.catchesUp()
	r.round()
	s.is("Q7 on sale are", s.sold(), was)
	s.names("the email about both:", s.hasWritten("with two that have none", 1), "Big", "Email", "tax code")
	s.by(func(m *service.Main) error {
		p, err := m.InForce(s.ids[0])
		s.is("Q7 whoever has Small may have", fmt.Sprint(p.Forms, p.Users, p.Messages), "13 12 170")
		return err
	})
}

// TestWhatStripeSellsToNobodyIsToldOnce to whoever runs the service, for each product and with nothing of a
// customer in it, whoever wants to pay for it and however often. The customer reads that it can't be paid now.
func TestWhatStripeSellsToNobodyIsToldOnce(t *testing.T) { // PAY-R9, PAY-AC3, PAY-AC10, PAY-R15, Q7
	t.Parallel()
	for what, breaks := range wrongTax {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				breaks(b.shop, "small")
				b.noneIsSold("at the first press", b.goesOn(ada, "small"))
				b.goes(2 * time.Minute)
				b.r.catchesUp()
				b.r.catchesUp()
				said := b.hasWritten(what+", after the first press", 1)
				b.names("the email about it:", said, "Small", "tax code")
				b.saysNothingOfACustomer(said)
				for range 2 {
					b.noneIsSold("pressed again", b.presses(ada, "small"))
					b.noneIsSold("pressed by another owner", b.goesOn(mia, "small"))
					b.asksAt(1, ada, "GET", b.payFor("small"), nil)
					if g := b.asksAt(1, ada, "POST", b.payFor("small"), nil); g.code != http.StatusOK || !g.says(noPageNow) {
						t.Errorf("Q7 another organization is answered %d, to %q: %s", g.code, g.to, g.words)
					}
					b.goes(time.Hour)
					b.r.catchesUp()
				}
				b.theNight()
				b.startsAgainAt(b.now().Add(time.Hour))
				b.noneIsSold("pressed after a restart", b.goesOn(ada, "small"))
				b.goes(time.Minute)
				b.r.catchesUp()
				b.r.catchesUp()
				b.hasWritten(what+", after all of them", 1)

				breaks(b.shop, "big")
				b.noneIsSold("another plan", b.goesOn(ada, "big"))
				b.goes(2 * time.Minute)
				b.r.catchesUp()
				b.r.catchesUp()
				b.names("the email about another:", b.hasWritten(what+", of another plan too", 2), "Big", "tax code")
			})
		})
	}
}

// saysNothingOfACustomer fails where an email about a product has something of whoever wanted it.
func (b *buyer) saysNothingOfACustomer(said string) {
	b.t.Helper()
	theirs := []string{ada, mia, omar, "cus_", "sub_", "sub_sched_", stripetest.Key, stripetest.Secret}
	b.by(func(m *service.Main) error {
		for _, id := range b.ids {
			is, err := m.Organization(id)
			if err != nil {
				return err
			}
			theirs = append(theirs, id, is.Name)
		}
		return nil
	})
	for _, one := range theirs {
		if strings.Contains(said, one) {
			b.t.Errorf("Q7 the email about a product has %q in it: %s", one, said)
		}
	}
}

// TestNobodyIsToldOfWhatPasses: Stripe is away, or what is sold was changed there a moment ago.
func TestNobodyIsToldOfWhatPasses(t *testing.T) { // PAY-R16, PAY-AC10, design E7, Q7
	t.Parallel()
	pages := func(how stripetest.Trouble) func(b *buyer) {
		return func(b *buyer) { b.stripe.Breaks("POST /v1/checkout/sessions", how) }
	}
	for what, one := range map[string]struct {
		does  func(b *buyer)
		leads string // to where the press leads, "" for the page again
		says  string // what they read there
	}{
		"Stripe can't be reached":              {pages(stripetest.Away), "", noPageNow},
		"Stripe fails":                         {pages(stripetest.Fails), "", noPageNow},
		"Stripe has too much to do":            {pages(stripetest.Busy), "", noPageNow},
		"the answer is lost":                   {pages(stripetest.Lost), "", noPageNow},
		"it has another price since a moment":  {func(b *buyer) { b.changesPrice("small", 1950)(); b.unheard() }, "", "$19.50"},
		"it is not sold any more since then":   {func(b *buyer) { b.isWithdrawnQuietly("small") }, thePlans, ""},
		"its customer was deleted, and is new": {func(b *buyer) { b.ofStripe("before", b.goesOn(ada, "small")); b.stripe.Deletes(b.standing(0).Customer) }, "https://", ""},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				b.opens(ada, b.payFor("small"))
				one.does(b)
				if g := b.presses(ada, "small"); (g.to == "") != (one.leads == "") || !strings.HasPrefix(g.to, one.leads) || !g.says(one.says) {
					t.Errorf("PAY-AC10 it is answered %d, to %q, want to %q, with %q: %s", g.code, g.to, one.leads, one.says, g.words)
				}
				b.goes(2 * time.Minute)
				b.r.catchesUp()
				b.r.catchesUp()
				b.hasWritten("Q7 "+what, 0)
			})
		})
	}
}

// TestAMendedProductSellsAtTheNextPress: what Stripe refused is asked under a new key then. It repeats the
// refusal to the old one for a day.
func TestAMendedProductSellsAtTheNextPress(t *testing.T) { // PAY-R9, PAY-AC10, PAY-AC15, design E5, Q7
	t.Parallel()
	for what, breaks := range wrongTax {
		for with, one := range map[string]struct {
			wrong  string
			extras []string
			again  string // who presses then
			paid   int    // for the 19 days that are left
		}{
			"the plan":                     {"small", nil, ada, 0},
			"the plan, and another owner":  {"small", nil, mia, 0},
			"an extra beside a right plan": {"mail", []string{"mail"}, ada, 0},
		} {
			t.Run(what+", "+with, func(t *testing.T) {
				t.Parallel()
				atTheTill(t, func(t *testing.T, b *buyer) {
					breaks(b.shop, one.wrong)
					b.noneIsSold("at first", b.goesOn(ada, "small", one.extras...))
					b.goes(time.Second)
					b.noneIsSold("again", b.presses(ada, "small", one.extras...))
					b.mendsTax(one.wrong)
					b.goes(time.Second)
					page := b.opens(one.again, b.payFor("small"))
					p := b.ofStripe("Q7 mended, at the very next press", b.presses(one.again, "small", one.extras...))
					b.onlyOpen("mended", p.id)
					if one.extras == nil && p.cents != b.today(page) {
						t.Errorf("PAY-R9 our page names %d cents, and the payment page asks for %d", b.today(page), p.cents)
					}
					b.isBoughtOnce("Q7 mended", p)
				})
			})
		}
	}
}

// isBoughtOnce pays on a page, comes back and presses once more: it is one subscription, paid once.
func (b *buyer) isBoughtOnce(what string, p atStripe) {
	b.t.Helper()
	b.paysOn(p)
	b.follows(ada, p.back)
	b.hearsAll()
	b.lastsUntilDone()
	b.says1(what+" pressed once more", b.lands(ada, b.presses(ada, "small")), "already has a paid plan")
	b.onlyOpen(what+" and paid", "")
	is := b.standing(0)
	b.is(what+" it is", b.status(is.Subscription), "active")
	b.is(what+" the customer has", b.money(is.Customer), "1 taken, 0 back")
	if all, _ := b.stripe.Does("GET", "subscriptions", "limit", "100")["data"].([]any); len(all) != 1 {
		b.t.Errorf("PAY-AC15 %s there are %d subscriptions, want one", what, len(all))
	}
}

// TestALostAnswerKeepsItsKey, unlike a refusal: what was opened then is found by it, so there is one page and it is
// paid once. Where the refusal itself was lost, the mended product sells at the second press at the latest.
func TestALostAnswerKeepsItsKey(t *testing.T) { // PAY-AC10, PAY-AC15, design E5, E7, Q7
	t.Parallel()
	const asks = "POST /v1/checkout/sessions"
	for what, breaks := range wrongTax {
		t.Run(what+", mended, and the page is lost", func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				breaks(b.shop, "small")
				b.noneIsSold("at first", b.goesOn(ada, "small"))
				b.mendsTax("small")
				b.stripe.Meets(asks, stripetest.Lost)
				if g := b.presses(ada, "small"); !strings.Contains(g.to, "/c/") { // or it was asked for again at once
					b.reads("PAY-AC10 the page is lost", g, noPageNow)
				}
				there := strings.Join(b.canBePaid(), ", ")
				b.goes(time.Second)
				p := b.ofStripe("PAY-AC15 pressed again", b.goesOn(mia, "small"))
				if p.id != there {
					t.Errorf("PAY-AC15 it leads to %s, and the page that was lost is %q", p.id, there)
				}
				b.onlyOpen("after both", p.id)
				b.isBoughtOnce("Q7 after a lost answer", p)
			})
		})
		t.Run(what+", mended, and the page comes late", func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				breaks(b.shop, "small")
				b.noneIsSold("at first", b.goesOn(ada, "small"))
				b.mendsTax("small")
				lands := b.stripe.Late(asks, "mode")
				b.reads("PAY-AC10 there is no answer", b.presses(ada, "small"), noPageNow)
				lands()
				there := strings.Join(b.canBePaid(), ", ")
				p := b.ofStripe("PAY-AC15 pressed again", b.presses(ada, "small"))
				if p.id != there {
					t.Errorf("PAY-AC15 it leads to %s, and the page that came late is %q", p.id, there)
				}
				b.onlyOpen("after both", p.id)
				b.isBoughtOnce("Q7 after a late answer", p)
			})
		})
		t.Run(what+", and the refusal is lost", func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				breaks(b.shop, "small")
				b.stripe.Meets(asks, stripetest.Lost)
				b.reads("PAY-AC10 the refusal is lost", b.goesOn(ada, "small"), noPageNow)
				b.onlyOpen("with the refusal lost", "")
				b.mendsTax("small")
				g := b.presses(ada, "small")
				if g.code == http.StatusOK {
					b.goes(time.Second)
					g = b.presses(ada, "small")
				}
				p := b.ofStripe("Q7 mended, at the second press", g)
				b.onlyOpen("mended", p.id)
				b.isBoughtOnce("Q7 after a lost refusal", p)
			})
		})
	}
}

// TestSomethingBiggerIsPaidOnceAfterARefusal: Stripe refuses it, does it with its answer lost, and is pressed once
// more, on the page that was open and on the one that comes.
func TestSomethingBiggerIsPaidOnceAfterARefusal(t *testing.T) { // PAY-AC13, PAY-AC15, PAY-AC16, design E5, E7, Q7
	t.Parallel()
	const asks = "POST /v1/subscriptions/*"
	for what, one := range map[string]struct {
		path func(b *buyer) string
		has  string
	}{
		"a bigger plan": {func(b *buyer) string { return b.payFor("big") }, "big"},
		"an extra":      {func(b *buyer) string { return b.extraPage() }, "small mail"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small", func(t *testing.T, b *buyer) {
				path := one.path(b)
				had := b.money(b.standing(0).Customer)
				b.is("PAY-AC15 at first the customer has", had, "1 taken, 0 back")
				offers := func(g got) map[string][]string {
					t.Helper()
					m := offered.FindStringSubmatch(g.body)
					if m == nil {
						t.Fatalf("PAY-AC13 there is nothing to press. It is answered %d, to %q: %s", g.code, g.to, g.words)
					}
					return map[string][]string{"offer": {m[1]}}
				}
				b.stripe.Meets(asks, stripetest.Refuses)
				b.reads("Q7 refused", b.lands(ada, b.presses1(path, offers(b.opens(ada, path)))), notDone, "not: "+stillAsked)
				b.is("Q7 refused, Stripe has", b.stripeHas(), "small")
				b.is("Q7 refused, the customer has", b.money(b.standing(0).Customer), had)

				b.lastsUntilDone()
				form := offers(b.opens(ada, path))
				b.stripe.Meets(asks, stripetest.Lost)
				b.lands(ada, b.presses1(path, form))
				b.lands(ada, b.presses1(path, form))
				b.lastsUntilDone()
				b.hearsAll()
				if g := b.opens(ada, path); offered.MatchString(g.body) {
					b.lands(ada, b.presses1(path, offers(g)))
				}
				b.is("PAY-AC13 in the end Stripe has", b.stripeHas(), one.has)
				b.is("PAY-AC15 in the end the customer has", b.money(b.standing(0).Customer), "2 taken, 0 back")
			})
		})
	}
}

// What an organization that pays already chooses, and Stripe doesn't sell. The page of it has a sum all the same: a
// preview is taken, and only the change, or the note for the 1st, is refused (tried on 2026-12-28).
var choices = map[string]struct {
	has, wrong, name string // what it pays for, the product that isn't sold, and its name
	then             string // what Stripe has where it goes through
	asks             string // the request that is refused
	path             func(b *buyer) string
	bought           string // what was taken by then, where it goes through
}{
	"a smaller plan": {"big", "small", "Small", "big; then small", "POST /v1/subscription_schedules/*", func(b *buyer) string { return b.payFor("small") }, "1 taken, 0 back"},
	"a bigger plan":  {"small", "big", "Big", "big", "POST /v1/subscriptions/*", func(b *buyer) string { return b.payFor("big") }, "2 taken, 0 back"},
	"an extra":       {"small", "mail", "Email", "small mail", "POST /v1/subscriptions/*", func(b *buyer) string { return b.extraPage() }, "2 taken, 0 back"},
}

// form is what the button of a page sends.
func (b *buyer) form(who, path string) url.Values {
	b.t.Helper()
	g := b.opens(who, path)
	m := offered.FindStringSubmatch(g.body)
	if m == nil {
		b.t.Fatalf("PAY-AC13 there is nothing to press. It is answered %d, to %q: %s", g.code, g.to, g.words)
	}
	return url.Values{"offer": {m[1]}}
}

// taken is what was paid by organization 0 so far.
func (b *buyer) taken() string { b.t.Helper(); return b.money(b.standing(0).Customer) }

// TestWhatIsNotSoldIsNotPromised to whoever pays already: they read once that it could not be done. It doesn't wait,
// Stripe isn't asked for it again, whoever runs the service has one email, and the 1st goes by as if it was never chosen.
func TestWhatIsNotSoldIsNotPromised(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC16, PAY-R16, design E3, E7, Q7
	t.Parallel()
	for what, breaks := range wrongTax {
		for name, one := range choices {
			t.Run(name+", "+what, func(t *testing.T) {
				t.Parallel()
				whoPays(t, one.has, func(t *testing.T, b *buyer) {
					breaks(b.shop, one.wrong)
					path, plan := one.path(b), "is on the "+map[string]string{"big": "Big", "small": "Small"}[one.has]+" plan."
					form := b.form(ada, path)
					before := len(b.stripe.Asked())
					b.reads("Q7 refused", b.lands(ada, b.presses1(path, form)), notDone, "not: "+stillAsked, "not: tax code")
					if !slices.ContainsFunc(b.stripe.Asked()[before:], func(a stripetest.Asked) bool {
						return a.Method == "POST" && strings.HasPrefix(a.Path, strings.TrimSuffix(strings.TrimPrefix(one.asks, "POST "), "*"))
					}) {
						t.Fatalf("Stripe wasn't asked for it, so this tests nothing")
					}
					b.lastsUntilDone()
					b.hearsAll()
					stays := func(when, taken string) {
						t.Helper()
						b.is("Q7 "+when+" Stripe has", b.stripeHas(), one.has)
						b.is("Q7 "+when+" the customer has", b.taken(), taken)
						for _, who := range []string{ada, mia} {
							b.reads("Q7 "+when, b.opens(who, thePlan), plan, "not: "+stillAsked, "not: "+notDone, "not: From April 1 it is", "not: From May 1 it is")
						}
						b.is("Q7 "+when+" there waits", b.changing().Kind, "")
					}
					stays("refused,", "1 taken, 0 back")

					b.turnsFor(5*time.Minute, often, b.askedOfStripe)
					asked := b.askedOfStripe()
					b.turnsFor(time.Hour, often, b.askedOfStripe)
					if n := b.askedOfStripe() - asked; n != 0 {
						t.Errorf("design E3 the rounds of an hour send Stripe %d requests, want none", n)
					}
					tries := b.asks(one.asks[:len(one.asks)-1])
					b.theNight()
					b.theNight()
					if n := b.asks(one.asks[:len(one.asks)-1]) - tries; n != 0 {
						t.Errorf("Q7 what they read could not be done is tried %d times more by itself", n)
					}
					said := b.hasWritten("Q7 "+name+" that isn't sold,", 1)
					b.names("the email about it:", said, one.name, "tax code")
					b.saysNothingOfACustomer(said)

					b.itIs(aprilThe(1, 12, 0))
					b.lastsUntilDone()
					stays("on April 1", "2 taken, 0 back")
					b.hasWritten("Q7 "+name+" that isn't sold, on April 1", 1)
				})
			})
		}
	}
}

// TestAMendedProductGoesThroughAtTheNextPress, also of the page that was open. Stripe repeats its refusal to the key of
// the first press for a day. Where that refusal was lost, something bigger is being confirmed for a minute, then they read
// once that it could not be done, and it goes through at the next press. Something smaller does so at the second press at
// the latest.
func TestAMendedProductGoesThroughAtTheNextPress(t *testing.T) { // PAY-AC13, PAY-AC15, PAY-AC16, design E5, E7, Q7
	t.Parallel()
	for what, breaks := range wrongTax {
		for name, one := range choices {
			for how, is := range map[string]struct{ lost, samePage bool }{
				"": {}, ", on the page that was open": {samePage: true}, ", and the refusal was lost": {lost: true},
			} {
				t.Run(name+", "+what+how, func(t *testing.T) {
					t.Parallel()
					whoPays(t, one.has, func(t *testing.T, b *buyer) {
						breaks(b.shop, one.wrong)
						path := one.path(b)
						form := b.form(ada, path)
						says := notDone
						if is.lost {
							b.stripe.Meets(one.asks, stripetest.Lost)
							if says = payingYet; one.wrong == "small" { // for the 1st: it is asked until it is answered
								says = stillAsked
							}
						}
						g := b.lands(ada, b.presses1(path, form))
						if says == stillAsked && g.says(notDone) { // it was asked again already, and that answer came
							says = notDone
						}
						b.reads("Q7 refused", g, says)
						b.lastsUntilDone()
						b.is("Q7 refused, Stripe has", b.stripeHas(), one.has)
						b.mendsTax(one.wrong)
						unknown := says == payingYet
						if unknown {
							b.goes(time.Minute)
							b.hearsAll()
							b.reads("design E7 after the minute", b.opens(ada, thePlan), notDone, "not: "+payingYet)
						}
						if !is.samePage {
							form = b.form(ada, path)
						}
						if again := b.lands(ada, b.presses1(path, form)); !is.lost || unknown {
							b.reads("Q7 mended, at the press", again, "not: "+notDone, "not: "+noSumNow, "not: "+stillAsked)
						}
						b.lastsUntilDone()
						b.hearsAll()
						if is.lost && !unknown && b.stripeHas() == one.has {
							b.lands(ada, b.presses1(path, b.form(ada, path)))
							b.lastsUntilDone()
							b.hearsAll()
						}
						b.is("Q7 mended, Stripe has", b.stripeHas(), one.then)
						b.is("Q7 mended, the customer has", b.taken(), one.bought)
						b.reads("Q7 mended", b.opens(ada, thePlan), "not: "+stillAsked, "not: "+payingYet, "not: "+notDone)
						b.is("Q7 mended, there waits", b.changing().Kind, "")
					})
				})
			}
		}
	}
}

// TestAProductIsToldOnceWhoeverWantsIt: an organization that pays already, and one that would for the first time.
func TestAProductIsToldOnceWhoeverWantsIt(t *testing.T) { // PAY-R16, PAY-AC3, Q7
	t.Parallel()
	for what, breaks := range wrongTax {
		for name, one := range choices {
			t.Run(name+", "+what, func(t *testing.T) {
				t.Parallel()
				whoPays(t, one.has, func(t *testing.T, b *buyer) {
					breaks(b.shop, one.wrong)
					path := one.path(b)
					for range 2 {
						b.reads("Q7 refused", b.lands(ada, b.presses1(path, b.form(ada, path))), notDone)
						b.lastsUntilDone()
						b.asksAt(1, ada, "GET", path, nil)
						if g := b.asksAt(1, ada, "POST", path, nil); g.code != http.StatusOK || !g.says(noPageNow) {
							t.Errorf("PAY-AC10 the one that pays nothing yet is answered %d, to %q: %s", g.code, g.to, g.words)
						}
						b.goes(2 * time.Minute)
						b.r.catchesUp()
						b.r.catchesUp()
					}
					b.startsAgainAt(b.now().Add(time.Hour))
					b.reads("Q7 refused to another owner", b.lands(mia, b.asksAt(0, mia, "POST", path, b.form(mia, path))), notDone)
					b.lastsUntilDone()
					b.names("the email about it:", b.hasWritten("Q7 of one product", 1), one.name, "tax code")
				})
			})
		}
	}
}

// TestWhatWasNotedBeforeStaysNoted where what is chosen then isn't sold.
func TestWhatWasNotedBeforeStaysNoted(t *testing.T) { // PAY-AC13, PAY-AC14, design E30, Q7
	t.Parallel()
	for what, breaks := range wrongTax {
		for name, one := range map[string]struct{ has, noted, choice, is, says string }{
			"a bigger plan, and an end was noted":           {"small", "nothing", "a bigger plan", "small; then nothing", "From April 1 it is the Start plan."},
			"a smaller plan, and an end was noted":          {"big", "nothing", "a smaller plan", "big; then nothing", "From April 1 it is the Start plan."},
			"a smaller plan, and an extra was to be let go": {"big mail", "big", "a smaller plan", "big mail; then big", "until March 31"},
		} {
			t.Run(name+", "+what, func(t *testing.T) {
				t.Parallel()
				whoPays(t, one.has, func(t *testing.T, b *buyer) {
					b.startHasRoom()
					b.hasNoted(one.noted)
					b.is("at first Stripe has", b.stripeHas(), one.is)
					breaks(b.shop, choices[one.choice].wrong)
					path := choices[one.choice].path(b)
					b.reads("Q7 refused", b.lands(ada, b.presses1(path, b.form(ada, path))), notDone)
					b.lastsUntilDone()
					b.hearsAll()
					b.is("design E30 Stripe has", b.stripeHas(), one.is)
					b.reads("design E30 what was noted counts", b.opens(ada, thePlan), one.says, "not: "+stillAsked)
					b.theNight()
					b.is("design E30 after the night Stripe has", b.stripeHas(), one.is)
				})
			})
		}
	}
}

// TestATaxCodeThatIsTakenOffSinceItWasNoted: Stripe lets go of the one of a product that nobody has bought yet, though it
// is noted for the 1st. That is a mistake like the others, named before the turn, and what is sold and noted stays.
func TestATaxCodeThatIsTakenOffSinceItWasNoted(t *testing.T) { // PAY-AC3, PAY-R2, PAY-R8, design E13, Q7
	t.Parallel()
	whoPays(t, "big", func(t *testing.T, b *buyer) {
		b.hasNoted("small")
		was := b.sold()
		b.changes("small", "tax_code", "")
		b.hearsAll()
		b.r.catchesUp()
		b.r.catchesUp()
		said := b.hasWritten("Q7 with the tax code taken off", 1)
		b.names("the email about it:", said, "Something to mend in Stripe", "Small", "tax code")
		b.saysNothingOfACustomer(said)
		b.is("Q7 on sale are", b.sold(), was)
		b.is("Q7 Stripe has", b.stripeHas(), "big; then small")
		b.theNight()
		b.hasWritten("Q7 after the night", 1)

		b.changes("small", "tax_code", stripetest.Taxed)
		b.hearsAll()
		b.itIs(aprilThe(1, 12, 0))
		b.is("Q7 mended, on April 1 Stripe has", b.stripeHas(), "small")
		b.is("Q7 mended, on April 1 on sale are", b.sold(), was)
		b.hasWritten("Q7 on April 1", 1)
	})
}

// TestWhatWasNotedComesThoughItIsSoldNoMore: its product has no tax code any more by the turn, or one that isn't taken.
// Stripe begins it all the same, and so it is here.
func TestWhatWasNotedComesThoughItIsSoldNoMore(t *testing.T) { // PAY-AC14, PAY-R8, Q7
	t.Parallel()
	for _, code := range []string{"", stripetest.Untaxed} {
		t.Run("to "+code, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "big", func(t *testing.T, b *buyer) {
				b.hasNoted("small")
				b.changes("small", "tax_code", code)
				b.hearsAll()
				paid := b.paid()
				b.itIs(aprilThe(1, 12, 0))
				b.lastsUntilDone()
				b.is("PAY-AC14 on April 1 Stripe has", b.stripeHas(), "small")
				b.is("PAY-AC14 for April is taken", fmt.Sprint(b.paid()-paid), "1100")
				b.reads("PAY-AC14 on April 1", b.opens(ada, thePlan), "is on the Small plan.", "not: "+stillAsked, "not: "+notDone)
				b.theNight()
				b.is("PAY-AC14 after the night Stripe has", b.stripeHas(), "small")
			})
		})
	}
}

// TestAnExtraOverANoteThatIsNotSoldAnyMore: Small was noted, and its product went bad. Where the bank refuses the extra
// the note is untouched, and nobody is told. Where it is paid Stripe won't have it noted beside Small, and it would stop on
// the 1st: whoever runs the service hears of it, and once the product is mended the next night has it there, though Stripe
// repeats its refusal to the key of before for a day.
func TestAnExtraOverANoteThatIsNotSoldAnyMore(t *testing.T) { // PAY-AC14, PAY-AC16, PAY-R16, design E3, E30, Q7
	t.Parallel()
	whoPays(t, "big", func(t *testing.T, b *buyer) {
		b.hasNoted("small")
		b.changes("small", "tax_code", stripetest.Untaxed)
		b.unheard()
		customer := b.standing(0).Customer
		b.paysWith(customer, stripetest.Refused)
		b.reads("PAY-AC24", b.lands(ada, b.presses1(b.extraPage(), b.form(ada, b.extraPage()))), "The bank said no")
		b.lastsUntilDone()
		b.reads("design E30 what was noted counts", b.opens(ada, thePlan), "From April 1 it is the Small plan.")
		b.is("design E30 refused, Stripe has", b.stripeHas(), "big; then small")
		b.is("design E30 refused, there waits", b.changing().Kind, "")
		b.hasWritten("design E30 refused", 0)

		b.paysWith(customer, stripetest.Good)
		b.reads("PAY-AC16", b.lands(ada, b.presses1(b.extraPage(), b.form(ada, b.extraPage()))), "not: "+notDone)
		b.lastsUntilDone()
		b.is("design E30 paid, Stripe has", b.stripeHas(), "big mail; then small")
		b.reads("design E30 what was noted counts", b.opens(ada, thePlan), "From April 1 it is the Small plan.", "not: "+notDone)
		told := b.written()
		if len(told) == 0 {
			t.Error("PAY-R16 whoever runs the service isn't told")
		}
		b.mendsTax("small")
		b.theNight()
		b.is("Q7 mended, after the next night Stripe has", b.stripeHas(), "big mail; then small mail")
		b.is("Q7 mended, there waits", b.changing().Kind, "")
		b.hasWritten("Q7 after that night", len(told))
	})
}

// plainRefusals are all that whoever pays can choose, over nothing and over something noted. Stripe answers it with 400 and
// neither a code nor a field, which it says of a product that it doesn't sell, and also of much else.
var plainRefusals = map[string]struct {
	has, noted string // "" for nothing noted
	refuses    string
	path       func(b *buyer) string // where the button leads
	page       bool                  // it is on a page of its own, which names what it does
	is         string                // what Stripe has then, and still has
	april      int                   // what the 1st takes
	sells      bool                  // something new, whose product can be the reason
}{
	"cancelling":                                {"big", "", "POST /v1/subscription*/*", func(*buyer) string { return cancelling }, false, "big", 3300, false},
	"cancelling, a smaller plan was noted":      {"big", "small", "POST /v1/subscription*/*", func(*buyer) string { return cancelling }, false, "big; then small", 1100, false},
	"stopping an extra":                         {"big mail", "", "POST /v1/subscription_schedules/*", func(b *buyer) string { return b.extraPage() + "/stop" }, false, "big mail", 4000, false},
	"stopping an extra, a smaller plan noted":   {"big mail", "small mail", "POST /v1/subscription_schedules/*", func(b *buyer) string { return b.extraPage() + "/stop" }, false, "big mail; then small mail", 1800, false},
	"keeping the plan, an end was noted":        {"big", "nothing", "POST /v1/subscription*/*", func(*buyer) string { return keepIt }, false, "big; then nothing", 0, false},
	"keeping the plan, a smaller one was noted": {"big", "small", "POST /v1/subscription*/*|POST /v1/subscription_schedules/*/release", func(*buyer) string { return keepIt }, false, "big; then small", 1100, false},
	"a smaller plan":                            {"big", "", "POST /v1/subscription_schedules/*", func(b *buyer) string { return b.payFor("small") }, true, "big", 3300, true},
	"a smaller plan, an end was noted":          {"big", "nothing", "POST /v1/subscription_schedules/*", func(b *buyer) string { return b.payFor("small") }, true, "big; then nothing", 0, true},
	"a bigger plan":                             {"small", "", "POST /v1/subscriptions/*", func(b *buyer) string { return b.payFor("big") }, true, "small", 1100, true},
	"a bigger plan, an extra was to stop":       {"small mail", "small", "POST /v1/subscriptions/*", func(b *buyer) string { return b.payFor("big") }, true, "small mail; then small", 1100, true},
	"an extra":                                  {"big", "", "POST /v1/subscriptions/*", func(b *buyer) string { return b.extraPage() }, true, "big", 3300, true},
	"an extra, a smaller plan was noted":        {"big", "small", "POST /v1/subscriptions/*", func(b *buyer) string { return b.extraPage() }, true, "big; then small", 1100, true},
}

// refuses has Stripe refuse these requests until mended is called, whichever of them comes.
func (b *buyer) refuses(matches string) (mended func()) {
	b.t.Helper()
	var all []func()
	for match := range strings.SplitSeq(matches, "|") {
		all = append(all, b.stripe.Breaks(match, stripetest.Refuses))
		method, path, _ := strings.Cut(match, " ") // once here, as not each of them has to come
		r, err := http.NewRequestWithContext(b.t.Context(), method, "https://stripe.invalid"+strings.ReplaceAll(path, "*", "zz"), nil)
		b.must(err)
		r.Header.Set("Authorization", "Bearer "+stripetest.Key)
		a, err := b.stripe.Transport().RoundTrip(r)
		b.must(err)
		b.must(a.Body.Close())
		if a.StatusCode != http.StatusBadRequest {
			b.t.Fatalf("%s is answered %d, want 400", match, a.StatusCode)
		}
	}
	return func() {
		for _, one := range all {
			one()
		}
	}
}

// TestAPlainRefusalIsReadOnce, by the owner who pressed, or by the first who comes where the answer didn't get to a program
// that was stopped then, and the next one is refused. What was noted before stands, and the 1st takes what it names.
func TestAPlainRefusalIsReadOnce(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC16, PAY-R8, PAY-R16, design E7, E30, Q7
	t.Parallel()
	for name, one := range plainRefusals {
		for _, later := range []bool{false, true} {
			t.Run(name+map[bool]string{false: ", in the press", true: ", by the background"}[later], func(t *testing.T) {
				t.Parallel()
				whoPays(t, one.has, func(t *testing.T, b *buyer) {
					b.startHasRoom()
					if one.noted != "" {
						b.hasNoted(one.noted)
					}
					b.is("at first Stripe has", b.stripeHas(), one.is)
					paid, posts := b.paid(), func() int { return b.asks("POST /v1/subscription") }
					path, form := one.path(b), url.Values(nil)
					if one.page {
						form = b.form(ada, path)
					}
					asked := posts()
					if later {
						away := b.stripe.Breaks("POST *", stripetest.Away)
						b.reads("design E7 with no answer", b.lands(ada, b.presses1(path, form)), "not: "+notDone)
						if posts() == asked {
							t.Fatal("Stripe was asked for nothing, so this tests nothing")
						}
						away()
						mended := func() {}
						if !one.sells || one.refuses != "POST /v1/subscriptions/*" { // nothing is bought by itself, so nobody asks for that again
							mended = b.refuses(one.refuses)
						}
						b.startsAgainAt(b.now().Add(time.Second))
						b.turnsFor(2*time.Hour, 5*time.Minute, posts)
						b.reads("design E7 the first owner who comes", b.opens(mia, thePlan), notDone, "not: "+stillAsked)
						mended()
					} else {
						mended := b.refuses(one.refuses)
						asked = posts()
						g := b.lands(ada, b.presses1(path, form))
						b.reads("design E7", g, notDone, "not: "+stillAsked)
						b.is("design E7 one page says it", fmt.Sprint(strings.Count(g.words, notDone)), "1")
						if posts() == asked {
							t.Fatal("Stripe was asked for nothing, so this tests nothing")
						}
						b.lastsUntilDone()
						mended()
					}
					for _, who := range []string{ada, mia} {
						b.reads("design E7 it was said", b.opens(who, thePlan), "not: "+notDone, "not: "+stillAsked)
					}
					b.theNight()
					b.is("design E30 Stripe has", b.stripeHas(), one.is)
					b.is("Q7 there waits", b.changing().Kind, "")
					b.is("PAY-AC15 the customer paid", fmt.Sprint(b.paid()-paid), "0")
					if told := b.written(); !one.sells && len(told) != 1 {
						t.Errorf("PAY-R16 whoever runs the service has %d emails about it, want 1: %q", len(told), told)
					}
					for _, said := range b.written() {
						if !one.sells && (strings.Contains(said, "tax code") || strings.Contains(said, "sell")) {
							t.Errorf("Q7 nothing was to be sold, and whoever runs the service reads: %s", said)
						}
					}
					b.itIs(aprilThe(1, 12, 0))
					b.lastsUntilDone()
					b.is("PAY-R8 on April 1 is taken", fmt.Sprint(b.paid()-paid), fmt.Sprint(one.april))
				})
			})
		}
	}
}

// TestAChoiceAndTheOneBeforeItAreRefused: an extra was to stop, or the plan to end, and Stripe didn't answer. Then a
// smaller plan was chosen, and Stripe refuses both. The owner reads once that it came to nothing. Nobody chose a bigger
// plan, so whoever runs the service reads of none.
func TestAChoiceAndTheOneBeforeItAreRefused(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC16, PAY-R8, PAY-R16, design E7, E30, Q7
	t.Parallel()
	for name, before := range map[string]func(b *buyer) string{
		"an extra was to stop": func(b *buyer) string { return b.extraPage() + "/stop" },
		"the plan was to end":  func(*buyer) string { return cancelling },
	} {
		for how, later := range map[string]bool{"in the press": false, "by the background": true} {
			t.Run(name+", "+how, func(t *testing.T) {
				t.Parallel()
				whoPays(t, "big mail", func(t *testing.T, b *buyer) {
					b.startHasRoom()
					paid, path := b.paid(), b.payFor("small")
					back := b.stripe.Breaks("POST *", stripetest.Away)
					b.reads("design E7 with no answer", b.lands(ada, b.presses1(before(b), nil)), stillAsked, "not: "+notDone)
					form := b.form(ada, path)
					var mended func()
					if later {
						b.reads("design E7 with no answer", b.lands(ada, b.presses1(path, form)), stillAsked, "not: "+notDone)
						back()
						mended = b.refuses("POST /v1/subscription*/*")
						b.startsAgainAt(b.now().Add(time.Second))
						b.turnsFor(2*time.Hour, 5*time.Minute, func() int { return b.asks("POST /v1/subscription") })
						b.reads("design E7 the first owner who comes", b.opens(mia, thePlan), notDone, "not: "+stillAsked)
					} else {
						back()
						mended = b.refuses("POST /v1/subscription*/*")
						g := b.lands(ada, b.presses1(path, form))
						if !g.says(notDone) { // the one before was refused by then, so the page comes again with what holds now
							g = b.lands(ada, b.presses1(path, b.form(ada, path)))
						}
						b.reads("design E7", g, notDone, "not: "+stillAsked)
						b.lastsUntilDone()
					}
					for _, who := range []string{ada, mia} {
						b.reads("design E7 it was said", b.opens(who, thePlan), "not: "+notDone, "not: "+stillAsked)
					}
					b.is("Q7 refused, Stripe has", b.stripeHas(), "big mail")
					told := b.written()
					if len(told) == 0 {
						t.Error("PAY-R16 whoever runs the service isn't told")
					}
					for _, said := range told {
						if strings.Contains(strings.ToLower(said), "bigger plan") {
							t.Errorf("Q7 nobody chose a bigger plan, and whoever runs the service reads: %s", said)
						}
					}
					b.theNight()
					if more := b.written(); len(more) != len(told) {
						t.Errorf("PAY-R16 the night writes again: %q", more[len(told):])
					}
					mended()
					b.theNight()
					b.reads("design E7 after the nights", b.opens(ada, thePlan), "not: "+notDone, "not: "+stillAsked)
					b.is("Q7 after the nights there waits", b.changing().Kind, "")
					b.is("PAY-R8 until the 1st the customer paid", fmt.Sprint(b.paid()-paid), "0")
				})
			})
		}
	}
}

// TestWhatIsArchivedIsNamedByItsName: a product was archived in Stripe a moment ago, which refuses to sell it without a
// code. It is on no list any more, and whoever runs the service reads its name all the same, and what to look at.
func TestWhatIsArchivedIsNamedByItsName(t *testing.T) { // PAY-AC13, PAY-R16, design E7, Q7
	t.Parallel()
	for _, name := range []string{"a bigger plan", "an extra"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			one := choices[name]
			whoPays(t, one.has, func(t *testing.T, b *buyer) {
				path := one.path(b)
				form := b.form(ada, path)
				b.changes(one.wrong, "active", "false")
				b.unheard()
				b.reads("Q7 refused", b.lands(ada, b.presses1(path, form)), notDone, "not: "+stillAsked)
				b.lastsUntilDone()
				b.is("Q7 refused, Stripe has", b.stripeHas(), one.has)
				said := b.hasWritten("Q7 of what is archived", 1)
				b.names("the email about it:", said, one.name, "active", "tax code")
				if strings.Contains(said, b.product[one.wrong]) {
					t.Errorf("Q7 the email names %s by its id: %s", one.name, said)
				}
				b.saysNothingOfACustomer(said)
				b.theNight()
				b.hasWritten("Q7 after the night", 1)
			})
		})
	}
}
