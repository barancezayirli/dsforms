package hosted_test

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A bigger or a smaller plan for whoever pays already (T24 and T25 of phase 3), with the shop of
// buyer_test.go. What each sum is, who may, and each order of several choices is asked by
// hosted_change*_test.go.

// chooses opens the page of a plan and presses its button.
func (b *buyer) choosesPlan(short string) got {
	b.t.Helper()
	g := b.opens(ada, b.payFor(short))
	m := offered.FindStringSubmatch(g.body)
	if m == nil {
		b.t.Fatalf("the page of %s has nothing to choose: %d %q %s", short, g.code, g.to, g.words)
	}
	return b.presses1(b.payFor(short), url.Values{"offer": {m[1]}})
}

func (b *buyer) keepsPlan() got { b.t.Helper(); return b.presses1("/plan/keep", nil) }

func TestAPlanIsChangedAndKept(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-R8, PAY-R9
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		b.leaves(omar) // or the first plan is too small
		b.buysMail("small")
		b.says1("bigger", b.opens(ada, b.payFor("big")), "Upgrade to the Big plan", "$40.00", "Email", "Visa ending in 4242")
		if g := b.presses1(b.payFor("big")+"/card", nil); g.code != http.StatusSeeOther || g.to == thePlan {
			t.Errorf("PAY-AC13 another card is answered %d, to %q", g.code, g.to)
		}
		b.says1("an offer that is none", b.presses1(b.payFor("big"), url.Values{"offer": {"zz"}}), "Upgrade and pay $")
		b.stands("PAY-R9 nothing was paid", "mail+small")
		if g := b.choosesPlan("big"); g.to != thePlan {
			t.Errorf("PAY-AC13 it is answered %d, to %q: %s", g.code, g.to, g.words)
		}
		b.stands("PAY-AC13 bigger", "big+mail")
		b.says1("bigger", b.opens(ada, thePlan), "Big plan now")

		b.says1("smaller", b.opens(ada, b.payFor("small")), "Go down to the Small plan", "Big and Email, until March 31", "From April 1",
			"Small and Email, $18.00 every month", "170 submissions a month instead of 710", "19 days instead of 29", "470 emails a month instead of 840")
		b.choosesPlan("small")
		b.stands("PAY-AC14 smaller", "big+mail, then mail+small")
		b.is("PAY-R8 until then it has", b.gets(0), "Big with 840 emails")
		b.says1("the first plan", b.opens(ada, b.payFor("start")), "Your change to the Small plan on April 1 is taken back.", "Agents can no longer connect.")
		b.choosesPlan("start")
		b.stands("PAY-AC14 the first plan, beside an extra", "big+mail, then mail")
		b.keepsPlan()
		b.stands("PAY-AC14 kept", "big+mail")
		if g := b.keepsPlan(); g.to != thePlan {
			t.Errorf("PAY-AC14 kept again it is answered %d, to %q", g.code, g.to)
		}
	})
}

func TestAPlanIsChangedWithStripeAwayOrRefusing(t *testing.T) { // PAY-AC10, PAY-AC14, PAY-R16, design E7
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		b.paidFor("big")
		small := b.opens(ada, b.payFor("small"))
		m := offered.FindStringSubmatch(small.body)
		if m == nil {
			t.Fatalf("PAY-AC14 nothing to choose: %s", small.words)
		}
		mended := b.stripe.Breaks("* *", stripetest.Away)
		b.presses1(b.payFor("small"), url.Values{"offer": {m[1]}})
		b.says1("PAY-AC10", b.opens(ada, thePlan), beingConfirmed)
		mended()
		b.settles()
		b.stands("PAY-AC10 in the end", "big, then small")

		b.till.no.Store(true)
		_ = b.keepsPlan() // what it says is read on the page after it
		b.till.no.Store(false)
		b.says1("design E7", b.opens(ada, thePlan), "That could not be done.")
		b.settles()
		b.stands("design E7 refused", "big, then small")
		mended = b.stripe.Breaks("* *", stripetest.Away)
		b.keepsPlan()
		mended()
		b.settles()
		b.stands("PAY-AC10 kept", "big")

		// A bigger one needs a sum of Stripe.
		b.choosesPlan("small")
		b.goesTo(inApril(1, 12))
		b.hears(b.r)
		b.settles()
		mended = b.stripe.Breaks("* *", stripetest.Away)
		b.says1("design E7 what it costs", b.opens(ada, b.payFor("big")), "Upgrade to the Big plan", "right now")
		mended()
	})
}

func TestABankThatSaysNoToABiggerPlan(t *testing.T) { // PAY-AC13, PAY-AC14, design E8, E33
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		b.buysMail("small")
		b.stopsMail()
		b.paysWith(b.standing(0).Customer, stripetest.Refused)
		b.says1("the bank says no", b.choosesPlan("big"), "The bank said no to")
		b.settles()
		b.stands("PAY-AC13 what was noted before is noted still", "mail+small, then small")

		b.paysWith(b.standing(0).Customer, stripetest.Asks)
		if g := b.choosesPlan("big"); g.code != http.StatusSeeOther || g.to == thePlan {
			t.Fatalf("design E33 the bank wants it confirmed, and it is answered %d, to %q: %s", g.code, g.to, g.words)
		}
		b.says1("design E33", b.opens(ada, b.payFor("big")), "Confirm the payment")
		b.is("design E33 until then it has", b.gets(0), mailInSmall)
		b.goes(24 * time.Hour) // and nobody does
		b.settles()
		b.stands("design E33 it runs out", "mail+small, then small")
	})
}

// TestARefusalIsSaidOnThePageThatCanSayIt: where Stripe can't say the price, the page that answers the
// press doesn't have what the bank said. That is kept until the page of the plan says it, once.
func TestARefusalIsSaidOnThePageThatCanSayIt(t *testing.T) { // PAY-AC13, PAY-AC16, design E8
	t.Parallel()
	const no, thePrice = "The bank said no to", "POST /v1/invoices/create_preview"
	for what, at := range map[string]func(b *buyer) string{
		"a bigger plan": func(b *buyer) string { return b.payFor("big") },
		"an extra":      (*buyer).extraPage,
	} {
		for how, breaks := range map[string]func(b *buyer) (mended func()){
			"the price is there": func(*buyer) func() { return func() {} },
			"Stripe is away":     func(b *buyer) func() { return b.stripe.Breaks(thePrice, stripetest.Away) },
			"it can't be read":   func(b *buyer) func() { return b.stripe.Breaks(thePrice, stripetest.Garbled) },
		} {
			t.Run(what+", and "+how, func(t *testing.T) {
				t.Parallel()
				atTheTill(t, func(t *testing.T, b *buyer) {
					b.paidFor("small")
					b.paysWith(b.standing(0).Customer, stripetest.Refused)
					m := offered.FindStringSubmatch(b.opens(ada, at(b)).body)
					if m == nil {
						t.Fatal("the page has nothing to choose")
					}
					mended := breaks(b)
					answer, next := b.presses1(at(b), url.Values{"offer": {m[1]}}), b.opens(ada, at(b))
					if how == "the price is there" {
						b.reads("design E8 the answer", answer, no, "You keep the Small plan.")
						b.reads("design E8 the page of the plan then", b.opens(ada, thePlan), "not: "+no)
						return
					}
					b.reads("design E8 the answer", answer, noSumNow, "not: "+no)
					b.reads("design E8 the same page again", next, noSumNow, "not: "+no)
					mended()
					b.settles()
					b.reads("design E8 the page of the plan", b.opens(ada, thePlan), no, "You keep the Small plan.")
					b.reads("design E8 the page of the plan again", b.opens(ada, thePlan), "not: "+no)
					b.stands("PAY-AC13 nothing changed", "small")
				})
			})
		}
	}
}

// leaves takes somebody out of the first organization.
func (b *buyer) leaves(who string) {
	b.t.Helper()
	b.by(func(m *service.Main) error { return m.RemoveMember(b.ids[0], b.people[who].ID, b.people[ada].ID) })
}

const mailInSmall = "Small with 470 emails"

func TestWhatDoesNotFitInASmallerPlan(t *testing.T) { // PAY-AC14, design E10
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		b.paidFor("small")
		b.leaves(mia)
		b.leaves(omar)
		_, before, _ := b.offered(ada, "start") // which fits with ada alone
		b.by(func(m *service.Main) error {      // ada, mia and omar are three, and the first plan has two
			for who, role := range map[string]service.Role{mia: service.Owner, omar: service.Admin} {
				raw, _, err := m.CreateInvite(service.Invite{Organization: b.ids[0], Email: who, Role: role, By: b.people[ada].ID, Until: b.now().Add(time.Hour)})
				b.must(err)
				_, err = m.Join(raw, b.people[who].ID)
				b.must(err)
			}
			_, _, err := m.CreateInvite(service.Invite{Organization: b.ids[0], Email: "zz-ivy@people.example", Role: service.Member, By: b.people[ada].ID, Until: b.now().Add(24 * time.Hour)})
			return err
		})
		g := b.opens(ada, b.payFor("start"))
		b.says1("design E10", g, "This does not fit in the Start plan yet.", "4 users, Start has 2", "Remove 2 people, or take back an invite.", "Open members")
		if offered.MatchString(g.body) {
			t.Error("design E10 it can be chosen all the same")
		}
		b.says1("design E10 sent by the page from before", b.sends(ada, "start", before), "This does not fit in the Start plan yet.")
		b.stands("design E10", "small")
	})
}

// TestAPlanThatIsKeptTooLate: the one that was noted holds, and each owner is told once.
func TestAPlanThatIsKeptTooLateWithAnExtra(t *testing.T) { // PAY-AC14, design E22
	t.Parallel()
	for noted, one := range map[string]struct{ then, has, told string }{
		"small": {"small", onSmall, "it is on the Small plan now"},
		"start": {"", "Start with 0 emails", "your plan has ended"},
	} {
		t.Run(noted, func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				b.leaves(omar) // or it does not fit
				b.leaves(mia)
				b.paidFor("big")
				b.choosesPlan(noted)
				b.goesTo(theLastHour)
				mended := b.stripe.Breaks("* *", stripetest.Away)
				b.keepsPlan()
				b.goesTo(inApril(1, 12))
				mended()
				b.settles()
				b.settles()
				b.is("design E22 it has", b.gets(0), one.has)
				all := b.toldOf(ada, "Your plan could not be kept")
				if len(all) != 1 {
					t.Fatalf("design E22 ada has %d emails, want one", len(all))
				}
				b.names("design E22", all[0], "April 1", one.told)
				b.names("design E22", b.hasWritten("design E22 kept too late", 1), b.ids[0])
			})
		})
	}
}

func TestAPlanInTheFirstHoursOfAMonth(t *testing.T) { // PAY-AC14, design E22
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		b.paidFor("big")
		b.choosesPlan("small")
		b.goesTo(inApril(1, 5))
		b.is("design E22 at 05:00 it has", b.gets(0), onSmall)
		b.says1("design E22 at 05:00", b.opens(ada, b.payFor("big")), "Your new month")
		_ = b.keepsPlan()
		b.says1("design E22 too late", b.opens(ada, thePlan), "Your new month has begun.")
		b.stands("design E22 too late", "big, then small")
	})
}
