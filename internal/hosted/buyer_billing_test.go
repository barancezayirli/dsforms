package hosted_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Payment and invoices, the card, the receipts and the way out (T26 of phase 3), by the pages alone. Each
// day, sum and state is in the tests of the whole service, hosted_billing_test.go and those beside it.
// The driver is in buyer_test.go.

const (
	billing, theCard, receipts = "/plan/payment", "/plan/card", "/plan/receipts"
	cancelling, keeping        = "/plan/cancel", "/plan/keep"

	afterTheMonth = "nothing is deleted."
)

// paying has the first organization pay for these, and the service know of it.
func (b *buyer) paying(shorts ...string) (customer, subscription string) {
	b.t.Helper()
	customer, subscription = b.buys(0, shorts...)
	b.heard()
	return customer, subscription
}

// heard has the service hear all that Stripe has to tell.
func (b *buyer) heard() {
	b.t.Helper()
	b.hears(b.r)
	b.r.catchesUp()
	b.goes(time.Second)
}

func (b *buyer) posts(who, path string) got { b.t.Helper(); return b.asksAt(0, who, "POST", path, nil) }

// backToBilling is the page of payment that a press leads back to.
func (b *buyer) backToBilling(what, who string, g got) got {
	b.t.Helper()
	if g.code != http.StatusSeeOther || g.to != billing {
		b.t.Fatalf("%s it is answered %d, to %q, want back to the page of payment: %s", what, g.code, g.to, g.words)
	}
	return b.opens(who, billing)
}

// has fails unless a page is there and says these, in one line each.
func (b *buyer) has(what string, g got, says ...string) {
	b.t.Helper()
	if g.code != http.StatusOK {
		b.t.Fatalf("%s it is answered %d", what, g.code)
	}
	for _, one := range says {
		if !g.says(one) {
			b.t.Errorf("%s it doesn't say %q: %s", what, one, g.words)
		}
	}
}

// ends is what Stripe has of the end of a subscription.
func (b *buyer) ends(subscription string) bool {
	b.t.Helper()
	return b.stripe.Does("GET", "subscriptions/"+subscription)["cancel_at"] != nil
}

// TestThePageOfPaymentHasWhatWasAskedAndPaid: from nothing at all to a plan with invoices in each state, for the owner who paid
// and for the other one.
func TestThePageOfPaymentHasWhatWasAskedAndPaid(t *testing.T) { // PAY-AC23, PAY-R11, plan.billing.free, plan.billing.extra
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		b.has("plan.billing.free", b.opens(ada, billing), "is on the Start plan.", "Nothing to pay", "See plans")

		customer, _ := b.paying("small", "mail")
		b.stripe.Does("POST", "customers/"+customer, "email", ada)
		page := b.opens(ada, billing)
		b.has("plan.billing.extra", page, "Small plan and Email, $18.00 every month.", "Visa ending in 4242", "April 1, 2027", "Receipts to zz-ada@", " paid PDF")
		if page.says("Send them to me") {
			t.Error("PAY-R11 whoever has the receipts is asked whether to send them there")
		}
		b.has("PAY-R11 for the other owner", b.opens(mia, billing), "Receipts to zz-ada@", "Send them to me")

		invoice := b.stripe.Does("GET", "invoices", "customer", customer)["data"].([]any)[0].(map[string]any)["id"].(string)
		through := b.stripe.Does("GET", "invoice_payments", "invoice", invoice)["data"].([]any)[0].(map[string]any)["payment"].(map[string]any)["payment_intent"].(string)
		b.stripe.Does("POST", "refunds", "payment_intent", through, "amount", "100")
		b.has("PAY-AC23 with a dollar given back", b.opens(ada, billing), " partly paid back PDF")
		b.stripe.Does("POST", "refunds", "payment_intent", through)
		if page := b.opens(ada, billing); !page.says(" paid back PDF") || page.says("partly") {
			t.Errorf("PAY-AC23 with all of it given back it says %s", page.words)
		}
	})
}

// TestAMonthThatWasNotPaidIsOnThePageOfPayment, and one that was closed is no debt.
func TestAMonthThatWasNotPaidIsOnThePageOfPayment(t *testing.T) { // PAY-AC23, PAY-R12
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		customer, _ := b.paying("small")
		at := b.posts(ada, theCard).to
		b.stripe.Picks(at, stripetest.Refused)
		b.goes(time.Until(time.Date(2027, time.April, 1, 12, 0, 0, 0, time.UTC)))
		b.heard()
		page := b.opens(ada, billing)
		b.has("PAY-R12 a month that is unpaid", page, "April 1, 2027 $11.00 not paid", "Small plan, $11.00 every month.")
		open := b.stripe.Does("GET", "invoices", "customer", customer, "status", "open")["data"].([]any)[0].(map[string]any)["id"].(string)
		b.stripe.Does("POST", "invoices/"+open+"/void")
		b.has("PAY-AC23 once it was closed", b.opens(ada, billing), "April 1, 2027 $11.00 closed")
	})
}

// TestAnInvoiceIsAFileOfItsOwners, by an address that no browser keeps.
func TestAnInvoiceIsAFileOfItsOwners(t *testing.T) { // PAY-AC23, PAY-R5, PAY-R16
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		if g := b.opens(ada, "/plan/invoices/in_1"); g.code != http.StatusNotFound {
			t.Errorf("PAY-AC23 whoever never paid is answered %d, to %q", g.code, g.to)
		}
		customer, _ := b.paying("small")
		theirs, _ := b.buys(1, "big")
		b.heard()
		of := func(customer string) (id, file string) {
			is := b.stripe.Does("GET", "invoices", "customer", customer)["data"].([]any)[0].(map[string]any)
			return is["id"].(string), is["invoice_pdf"].(string)
		}
		id, file := of(customer)
		if g := b.opens(mia, "/plan/invoices/"+id); g.code != http.StatusSeeOther || g.to != file {
			t.Errorf("PAY-AC23 the file is answered %d, to %q, want %q", g.code, g.to, file)
		}
		other, _ := of(theirs)
		for _, one := range []string{other, "in_none", id + "x"} {
			if g := b.opens(ada, "/plan/invoices/"+one); g.code != http.StatusNotFound || g.to != "" {
				t.Errorf("PAY-R5 the invoice %q, which isn't of them, is answered %d, to %q", one, g.code, g.to)
			}
		}
		mended := b.stripe.Breaks("* *", stripetest.Away)
		b.has("PAY-R16 while Stripe is away", b.backToBilling("PAY-R16", ada, b.opens(ada, "/plan/invoices/"+id)), "That invoice can't be had right now.", "Your invoices can't be shown now.", "Small plan, $11.00 every month.")
		mended()

		// A customer that Stripe has no more has no invoices either, and the page is there.
		b.stripe.Deletes(customer)
		b.stripe.Forgets(customer)
		if g := b.opens(ada, billing); g.code != http.StatusOK || g.says("can't be shown") {
			t.Errorf("PAY-R16 with a customer that Stripe has no more it is answered %d: %s", g.code, g.words)
		}
		if g := b.opens(ada, "/plan/invoices/"+id); g.code != http.StatusNotFound {
			t.Errorf("PAY-R16 with a customer that Stripe has no more its file is answered %d, to %q", g.code, g.to)
		}
	})
}

// TestAFileIsForWhoeverIsAnOwnerWhenItIsThere: Stripe takes its time to say which invoices there are, and
// meanwhile she is an owner no more. She is answered as the front door answers her next request.
func TestAFileIsForWhoeverIsAnOwnerWhenItIsThere(t *testing.T) { // PAY-AC23, PAY-R5
	t.Parallel()
	for what, happens := range map[string]func(m *service.Main, b *buyer, her string) error{
		"she is taken out": func(m *service.Main, b *buyer, her string) error {
			return m.RemoveMember(b.ids[0], her, b.people[ada].ID)
		},
		"she is made a plain member": func(m *service.Main, b *buyer, her string) error {
			return m.SetRole(b.ids[0], her, service.Member, b.people[ada].ID)
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				customer, _ := b.paying("small")
				id := b.stripe.Does("GET", "invoices", "customer", customer)["data"].([]any)[0].(map[string]any)["id"].(string)
				arrived, letGo := b.stripe.Holds("GET /v1/invoices")
				answers := make(chan got, 1)
				go func() { answers <- b.opens(mia, "/plan/invoices/"+id) }()
				<-arrived
				b.by(func(m *service.Main) error { return happens(m, b, b.people[mia].ID) })
				letGo()
				g := <-answers
				if next := b.opens(mia, "/plan/invoices/"+id); g.code != next.code || g.to != next.to {
					t.Errorf("PAY-R5 she is answered %d, to %q, and the next time %d, to %q", g.code, g.to, next.code, next.to)
				}
			})
		})
	}
}

// TestTheCardIsChosenAtStripeAndSeenAtOnce: the way there leads back here, and then the new one is named
// though no news of it came.
func TestTheCardIsChosenAtStripeAndSeenAtOnce(t *testing.T) { // PAY-AC24, PAY-R6, PAY-R16
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		for _, path := range []string{theCard, receipts, cancelling} {
			b.has("PAY-R5 whoever pays nothing sends "+path, b.backToBilling("PAY-R5 "+path, ada, b.posts(ada, path)), "Nothing to pay")
		}
		b.paying("small")
		at := b.posts(ada, theCard)
		if at.code != http.StatusSeeOther || !strings.HasPrefix(at.to, "https://card.example/p/") {
			t.Fatalf("PAY-AC24 it is answered %d, to %q, want to Stripe's page of the card", at.code, at.to)
		}
		asked := b.stripe.Asked()
		back := asked[len(asked)-1].Form.Get("return_url")
		b.stripe.Picks(at.to, stripetest.Asks)
		b.has("PAY-AC24 by another way than back from there", b.opens(ada, billing), "Visa ending in 4242")
		b.has("PAY-AC24 back from there", b.follows(ada, back), "Visa ending in 3184")

		// Back from there while Stripe is away what was known stays, and a press says so.
		mended := b.stripe.Breaks("* *", stripetest.Away)
		b.has("PAY-R16 back from there", b.follows(ada, back), "Visa ending in 3184", "Your invoices can't be shown now.")
		b.has("PAY-R16 to the card", b.backToBilling("PAY-R16", ada, b.posts(ada, theCard)), "The payment page does not open right now.")
		b.has("PAY-R16 the receipts", b.backToBilling("PAY-R16", mia, b.posts(mia, receipts)), "We can't reach our payment provider right now.")
		mended()
		b.has("PAY-R11 the receipts", b.backToBilling("PAY-R11", mia, b.posts(mia, receipts)), "Receipts to zz-mia@")
	})
}

// TestAPlanIsCancelledAndKept: asked first, done once, and taken back; for a plan with its extra and for an
// extra alone.
func TestAPlanIsCancelledAndKept(t *testing.T) { // PAY-AC25, PAY-R8, plan.billing.cancelled
	t.Parallel()
	for paid, says := range map[string]struct{ goesOn, ends, keeps string }{
		"small mail": {"Small plan and Email, $18.00 every month.", "Small plan until March 31, 2027.", "You keep the plan and its extras until March 31."},
		"mail":       {"Email, $7.00 every month.", "Email plan until March 31, 2027.", "You keep the plan until March 31."},
	} {
		t.Run(paid, func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				_, subscription := b.paying(strings.Fields(paid)...)
				b.has("PAY-AC25", b.opens(ada, billing), says.goesOn, says.keeps, "Cancel the plan")
				asked := b.askedOfStripe()
				b.has("PAY-AC25 asked first", b.asksAt(0, ada, "POST", cancelling, url.Values{"ask": {"first"}}), "Cancel the plan?", says.keeps, afterTheMonth, "Keep the plan")
				if n := b.askedOfStripe() - asked; n != 0 || b.ends(subscription) {
					t.Errorf("PAY-AC25 a question asks Stripe %d times, and that it ends is %v", n, b.ends(subscription))
				}
				for _, who := range []string{ada, mia} { // and once more by the other owner
					page := b.backToBilling("PAY-AC25", who, b.posts(who, cancelling))
					b.has("plan.billing.cancelled", page, says.ends, "Your plan ends on March 31.", "Next payment None", afterTheMonth)
					if page.says("Cancel the plan") || !b.ends(subscription) {
						t.Errorf("PAY-AC25 cancelled, that it ends at Stripe is %v, and it says %s", b.ends(subscription), page.words)
					}
				}
				if g := b.asksAt(0, ada, "POST", cancelling, url.Values{"ask": {"first"}}); g.to != billing {
					t.Errorf("PAY-AC25 cancelled already, the question is answered %d, to %q", g.code, g.to)
				}
				page := b.backToBilling("PAY-AC25", mia, b.asksAt(0, mia, "POST", keeping, url.Values{"from": {"payment"}}))
				b.has("PAY-AC25 kept", page, says.goesOn, says.keeps)
				if b.ends(subscription) || page.says("Your plan ends on") {
					t.Errorf("PAY-AC25 kept, that it ends at Stripe is %v, and it says %s", b.ends(subscription), page.words)
				}
			})
		})
	}
}

// TestInTheFirstHoursAPlanEndsAtOnce: the month that was paid is over here, and Stripe takes the new one at ten.
func TestInTheFirstHoursAPlanEndsAtOnce(t *testing.T) { // PAY-AC25, PAY-R9, design E22
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		customer, _ := b.paying("small")
		b.goes(time.Until(time.Date(2027, time.April, 1, 5, 0, 0, 0, time.UTC)))
		b.has("PAY-R9", b.opens(ada, billing), "If you cancel, the plan ends at once.")
		b.has("PAY-R9 the question", b.asksAt(0, ada, "POST", cancelling, url.Values{"ask": {"first"}}), "The plan ends at once.", afterTheMonth)
		b.has("PAY-AC25", b.backToBilling("PAY-AC25", ada, b.posts(ada, cancelling)), "is on the Start plan.")
		b.is("PAY-AC25 it has", b.gets(0), "Start with 0 emails")
		b.goes(12 * time.Hour)
		b.is("PAY-R14 paid is", b.money(customer), "1 taken, 0 back")
	})
}

// TestWhileStripeIsAwayACancellationIsWrittenDown: the page says that it is being confirmed and names no
// trouble that isn't there, and it is done by itself.
func TestWhileStripeIsAwayACancellationIsWrittenDown(t *testing.T) { // PAY-AC25, PAY-R16, design E7
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		_, subscription := b.paying("small")
		mended := b.stripe.Breaks("* *", stripetest.Away)
		page := b.backToBilling("PAY-R16", ada, b.posts(ada, cancelling))
		b.has("design E7", page, "We can't reach our payment provider right now.", beingConfirmed)
		if page.says("Your plan has ended") || page.says("could not be done") || b.ends(subscription) {
			t.Errorf("design E7 Stripe is away, that it ends there is %v, and it says %s", b.ends(subscription), page.words)
		}
		mended()
		b.goes(time.Minute) // and nobody opens a page
		b.has("PAY-AC25 a minute later", b.opens(ada, billing), "Your plan ends on March 31.")
		if !b.ends(subscription) {
			t.Error("PAY-AC25 a minute later Stripe has no end of it")
		}
	})
}

// TestWhateverIsRefusedThePageOfPaymentIsWhole, or it says that it is not; and what is pressed is done once, or not
// and then said.
func TestWhateverIsRefusedThePageOfPaymentIsWhole(t *testing.T) { // PAY-AC23, PAY-AC25, E15
	t.Parallel()
	for what, does := range map[string]func(b *buyer) got{
		"the page":     func(b *buyer) got { return b.opens(ada, billing) },
		"a file":       func(b *buyer) got { return b.opens(ada, "/plan/invoices/in_none") },
		"the card":     func(b *buyer) got { return b.posts(ada, theCard) },
		"the question": func(b *buyer) got { return b.asksAt(0, ada, "POST", cancelling, url.Values{"ask": {"first"}}) },
		"to cancel":    func(b *buyer) got { return b.posts(ada, cancelling) },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				_, subscription := b.paying("small")
				db := b.r.base.DB()
				kept := dbfail.Keep(t, db)
				whole := does(b)
				begins := func() {
					kept.Back()
					b.stripe.Does("POST", "subscriptions/"+subscription, "cancel_at_period_end", "false")
					clear(b.jars[ada])
				}
				begins()
				q := dbfail.Watch(t, db)
				var g got
				q.EachAloneOf(t, 0, 1, func() { g = does(b) }, func(refused string) {
					q.Unwatched(func() {
						same := g.code == whole.code && (g.words == whole.words) && strings.HasPrefix(g.to, whole.to[:min(20, len(whole.to))])
						switch {
						case strings.Contains(g.body, dbfail.Word):
							t.Errorf("E15 %s the page names the database's words", refused)
						case g.code < 500 && !same:
							t.Errorf("E15 %s it is answered %d, to %q, want %d, to %q, or that something is wrong: %s", refused, g.code, g.to, whole.code, whole.to, g.words)
						}
						if what == "to cancel" {
							is, err := b.reading().PaidChange(b.ids[0])
							b.must(err)
							if g.code < 500 && is.Key == "" && !b.ends(subscription) {
								b.has("PAY-AC25 nothing was done, as it went on "+refused, b.backToBilling("PAY-AC25 "+refused, ada, g), "could not be done")
							}
							// Written down or not, the next press does it, and the page says so.
							b.has("PAY-AC25 pressed again after it went on "+refused, b.backToBilling("PAY-AC25 "+refused, ada, b.posts(ada, cancelling)), "Your plan ends on March 31.")
							if !b.ends(subscription) {
								t.Errorf("PAY-AC25 pressed again after it went on %s, at Stripe it goes on", refused)
							}
						}
						begins()
					})
				})
			})
		})
	}
}

// TestACancellationWithoutItsTurnChangesNothing: somebody else's press waits for Stripe for as long as this one may,
// so nothing is written, and that is said.
func TestACancellationWithoutItsTurnChangesNothing(t *testing.T) { // PAY-AC25, PAY-R16, design E4
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		_, subscription := b.paying("small")
		arrived, letGo := b.stripe.Holds("GET /v1/subscriptions/*")
		done := make(chan error, 1)
		go func() { done <- b.r.Look(t.Context(), b.ids[0]) }()
		<-arrived
		began := time.Now()
		g := b.posts(ada, cancelling)
		if took := time.Since(began); took > 10*time.Second+100*time.Millisecond {
			t.Errorf("design E7 she waits for %v", took)
		}
		letGo()
		b.must(<-done)
		b.goes(time.Second)
		page := b.backToBilling("PAY-AC25", ada, g)
		b.has("PAY-AC25", page, "That could not be done. Your plan is as it was before.", "Small plan, $11.00 every month.")
		is, err := b.reading().PaidChange(b.ids[0])
		b.must(err)
		if is.Key != "" || b.ends(subscription) {
			t.Errorf("PAY-AC25 without its turn %+v is written down, and that it ends is %v", is, b.ends(subscription))
		}
	})
}
