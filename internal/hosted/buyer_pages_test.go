package hosted_test

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/service"
)

// The pages before the payment page, as they are read (T22 of phase 3). The driver is in
// buyer_test.go.

// isWithdrawn is a plan or an extra that is not sold any more, once the service has heard of it.
func (b *buyer) isWithdrawn(short string) {
	b.t.Helper()
	b.changes(short, "active", "false")
	b.hears(b.r)
	b.r.catchesUp()
}

// TestAPlanStaysInItsPlaceThoughItIsNotSold any more, for whoever has it, and nobody pays for it
// anew. The others lead to the page of their own payment, but for the one that costs nothing.
func TestAPlanStaysInItsPlaceThoughItIsNotSold(t *testing.T) { // PAY-R3, PAY-AC4, PAY-R1, plan.choose.three
	t.Parallel()
	for theirs, want := range map[string]string{
		"Start": "Start, Small to pay, Big to pay",
		"Small": "Start, Small, Big to pay",
		"Big":   "Start, Small to pay, Big",
		// One of before Stripe, which never had a price.
		"The one": "The one, Start, Small to pay, Big to pay",
	} {
		t.Run(theirs, func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				if theirs == "The one" {
					b.by(func(m *service.Main) error { return m.PutOnPlan(b.ids[0], "theirs") })
				} else {
					b.pays(0, theirs)
					if short := strings.ToLower(theirs); short != "start" { // without which nothing is sold at all
						b.isWithdrawn(short)
					}
				}
				var are []string
				for _, one := range cardsOf(b.opens(ada, thePlans)) {
					at := slices.IndexFunc([]string{"The one", "Start", "Small", "Big"}, func(name string) bool { return strings.HasPrefix(one.reads, name+" ") })
					if at < 0 {
						t.Fatalf("PAY-R1 a card reads %q", one.reads)
					}
					name := []string{"The one", "Start", "Small", "Big"}[at]
					if is := strings.Contains(one.reads, "your plan"); is != (name == theirs) {
						t.Errorf("PAY-AC4 the card of %s says that it is their plan: %v", name, is)
					}
					// That of one that isn't sold any more is asked for below.
					if priced := strings.Contains(one.reads, "$"); priced != (name != "The one") && (name != theirs || name == "Start") {
						t.Errorf("PAY-R1 the card of %s has a price: %v: %q", name, priced, one.reads)
					}
					if one.leads != "" {
						if to := "/o/" + b.ids[0] + "/admin" + b.payFor(strings.ToLower(name)); one.leads != to {
							t.Errorf("PAY-R1 the card of %s leads to %q, want %q", name, one.leads, to)
						}
						name += " to pay"
					}
					are = append(are, name)
				}
				b.is("PAY-R3 the plans are", strings.Join(are, ", "), want)
			})
		})
	}
}

// TestAPlanThatIsPaidHasItsPrice on its card, also once it isn't sold any more: it goes on being
// charged each month.
func TestAPlanThatIsPaidHasItsPrice(t *testing.T) { // PAY-AC7, PAY-AC4, PAY-R3
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		p := b.ofStripe("PAY-AC7", b.goesOn(ada, "small"))
		b.paysOn(p)
		b.follows(ada, p.back)
		hers := func() string {
			for _, one := range cardsOf(b.opens(ada, thePlans)) {
				if one.id == b.product["small"] {
					return one.reads
				}
			}
			return "no card"
		}
		if reads := hers(); !strings.HasPrefix(reads, "Small your plan $11.00 a month 13 forms") {
			t.Fatalf("PAY-AC7 the card of the plan that is paid reads %q", reads)
		}
		b.isWithdrawn("small")
		if reads := hers(); !strings.HasPrefix(reads, "Small your plan $11.00 a month 13 forms") {
			t.Errorf("PAY-AC7 once it isn't sold any more the card of the plan that is paid reads %q", reads)
		}
	})
}

// TestNobodyComesToPayForWhatIsNotSold: the plan they have, the one that costs nothing, an extra by
// itself, one that was withdrawn since, one that never was. Stripe isn't asked for any.
func TestNobodyComesToPayForWhatIsNotSold(t *testing.T) { // PAY-AC4, PAY-R9
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		b.opens(ada, b.payFor("big"))
		b.isWithdrawn("big")
		asked := b.askedOfStripe()
		for _, id := range []string{b.product["start"], b.product["mail"], b.product["big"], b.price["small"], "theirs", "prod_never", "%27%20OR%201=1"} {
			for _, method := range []string{"GET", "POST"} {
				if g := b.asksAt(0, ada, method, thePlans+"/"+id, b.ticked("mail")); g.code != http.StatusSeeOther || g.to != thePlans {
					t.Errorf("PAY-AC4 %s of %q is answered %d, to %q, want to the plans", method, id, g.code, g.to)
				}
			}
		}
		if n := b.askedOfStripe() - asked; n != 0 {
			t.Errorf("PAY-R9 for what is not sold Stripe is asked %d times", n)
		}
		// Whoever pays for a plan has nothing to begin: a change is no first payment.
		p := b.ofStripe("PAY-AC15", b.goesOn(ada, "small"))
		b.paysOn(p)
		b.follows(ada, p.back)
		for _, method := range []string{"GET", "POST"} {
			if g := b.asksAt(0, mia, method, b.payFor("small"), nil); g.code != http.StatusSeeOther || g.to != thePlan {
				t.Errorf("PAY-AC15 %s of the first payment of a plan that is paid is answered %d, to %q, want to the plan", method, g.code, g.to)
			}
		}
		b.onlyOpen("beside a plan that is paid", "")
	})
}

// TestAPageOfPayingIsWholeOrSaysThatItIsNot, whichever question the main database refuses: a plan
// that is left out, or a sum that is, would be taken for the truth. What the page of the plan
// can't read it says so of.
func TestAPageOfPayingIsWholeOrSaysThatItIsNot(t *testing.T) { // E15, PAY-R1, PAY-R9, PAY-AC8, PAY-AC9
	t.Parallel()
	const unsure = "Some data could not be loaded"
	for what, tt := range map[string]struct {
		who  string
		path func(b *buyer) string
		has  string
		// may is what the page may leave out in silence, since it claims something then.
		may string
	}{
		"the plans": {who: ada, path: func(*buyer) string { return thePlans }, has: "Big $33.00 a month"},
		"the plans, of one that pays": {who: ada, path: func(b *buyer) string {
			p := b.ofStripe("PAY-AC7", b.goesOn(ada, "small"))
			b.paysOn(p)
			b.follows(ada, p.back)
			return thePlans
		}, has: "Small your plan $11.00 a month"},
		"the page before paying": {who: ada, path: func(b *buyer) string { return b.payFor("small") }, has: "$7.00 a month"},
		"the plan":               {who: ada, path: func(*buyer) string { return thePlan }, has: "See plans"},
		"the plan, of an admin":  {who: omar, path: func(*buyer) string { return thePlan }, has: "can change the plan."},
		"the plans, back from a page that was left": {who: ada, path: func(b *buyer) string {
			p := b.ofStripe("PAY-AC9", b.goesOn(ada, "small"))
			at, _ := url.Parse(p.left)
			return thePlans + "?" + at.RawQuery
		}, has: "Nothing was paid, and nothing changed.", may: "Nothing was paid, and nothing changed. "},
		"a bigger plan":  {who: ada, path: func(b *buyer) string { b.hasPaid("small"); return b.payFor("big") }, has: "Upgrade and pay $"},
		"a smaller plan": {who: ada, path: func(b *buyer) string { b.hasPaid("big mail"); return b.payFor("small") }, has: "Fewer emails"},
		"the plan, with another one noted": {who: ada, path: func(b *buyer) string {
			b.hasPaid("big")
			b.hasNoted("small")
			return thePlan
		}, has: "From April 1 it is the Small plan."},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				path := tt.path(b)
				db := b.r.base.DB()
				kept := dbfail.Keep(t, db)
				whole := b.opens(tt.who, path)
				if whole.code != http.StatusOK || !whole.says(tt.has) || whole.says(unsure) {
					t.Fatalf("with nothing refused it is answered %d without %q: %s", whole.code, tt.has, whole.words)
				}
				kept.Back()
				q := dbfail.Watch(t, db)
				var g got
				q.EachAloneOf(t, 0, 1, func() { g = b.opens(tt.who, path) }, func(refused string) {
					switch {
					case strings.Contains(g.body, dbfail.Word):
						t.Errorf("E15 %s the page names the database's words", refused)
					case g.code >= 500, g.code == http.StatusOK && (strings.Contains(g.body, unsure) || g.says(noSumNow)):
					case g.code != http.StatusOK || g.words != whole.words && (tt.may == "" || g.words != strings.Replace(whole.words, tt.may, "", 1)):
						t.Errorf("E15 %s it is answered %d and says nothing of it: %q, want %q", refused, g.code, g.words, whole.words)
					}
					q.Unwatched(kept.Back)
				})
			})
		})
	}
}
