package hosted_test

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The page that puts a payment right (T27 of phase 3): what it says of each kind, what its buttons
// lead to, and that nobody is thanked for what wasn't paid. The driver is in buyer_test.go. What is
// expected comes from the design's E11, E32 and E33, and what was decided for T27 on 2026-12-25.

const (
	toFix, toBills = "/plan/fix", "/plan/payment"
	thanks         = "Payment received."
	cantReach      = "We could not reach our payment provider right now. Try again in a few minutes."
)

// theAprilTry is five minutes after Stripe tried to take the payment of April 1.
var theAprilTry = time.Date(2027, time.April, 1, 11, 5, 0, 0, time.UTC)

// startsAgainAt is a later day, on which the service is started again. It doesn't run in between: weeks of
// it, minute by minute, take longer than all the rest of these tests.
func (b *buyer) startsAgainAt(at time.Time) {
	b.t.Helper()
	b.r.stops()
	b.goes(at.Sub(b.now()))
	b.r = b.starts(setup{till: b.client, polls: day, clock: time.Now})
	b.r.catchesUp()
}

// owingAt is somebody on the Small plan with the extra emails, whose payment of April 1 this card
// didn't pay.
func owingAt(t *testing.T, card stripetest.Card, do func(t *testing.T, b *buyer, customer string)) {
	t.Helper()
	atTheTill(t, func(t *testing.T, b *buyer) {
		p := b.ofStripe("PAY-AC26", b.goesOn(ada, "small", "mail"))
		b.paysOn(p)
		b.follows(ada, p.back)
		b.opens(ada, thePlan) // so that what is said once is said
		customer := b.standing(0).Customer
		b.paysWith(customer, card)
		b.startsAgainAt(theAprilTry)
		b.hears(b.r)
		b.r.catchesUp()
		b.is("PAY-R14 at first it has", b.gets(0), hadAll)
		do(t, b, customer)
	})
}

func (b *buyer) fix(who string, press string) got {
	b.t.Helper()
	return b.asksAt(0, who, "POST", toFix, url.Values{"press": {press}})
}

// TestThePageOfAPaymentThatIsMissing: each kind has its words, what is open, its days and its
// buttons, and the notice on the other pages leads to it.
func TestThePageOfAPaymentThatIsMissing(t *testing.T) { // PAY-AC26, PAY-R12, PAY-R13, design E11, E32, E33, T27 G1, G2
	t.Parallel()
	const goes = "April 15 zz-name 0 goes to the Start plan and email and agents stop. Nothing is deleted." // of each other plan: hosted_stops_test.go
	for name, tc := range map[string]struct {
		card         stripetest.Card
		notice, says []string
		none         []string
		buttons      string
	}{
		"refused": {stripetest.Refused, []string{"The payment of April 1 did not go through. Fix it before April 15.", "Fix payment"},
			[]string{"Fix your payment", "The bank said no to Visa ending in 0341 on April 1.", "$18.00", "April 1 The payment failed. Everything still works.", "April 8 We try again.", goes}, nil,
			"Pay with another card, Try this card again"},
		"refused, by Link": {stripetest.PoorLink, []string{"did not go through", "Fix payment"},
			[]string{"The bank said no", "on April 1.", "Card Link", goes}, []string{"ending in"},
			"Pay with another card, Try this card again"},
		"to be confirmed": {stripetest.Asks, []string{"Confirm the payment of April 1 before April 15.", "Fix payment"},
			[]string{"Your bank wants you to confirm the payment of April 1.", "$18.00", "April 1 The bank asks you to confirm the payment. Everything still works.", goes}, []string{"said no", "We try again", "The payment failed"},
			"Confirm the payment, Pay with another card"},
		"disputed": {stripetest.Disputed, []string{"The payment of April 1 is disputed. All works until April 15.", "See what happens"},
			[]string{"Your payment is disputed", "April 1 The payment was disputed. Everything still works.", goes}, []string{"Fix your payment", "said no", "We try again", "$18.00"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			owingAt(t, tc.card, func(t *testing.T, b *buyer, _ string) {
				g := b.opens(ada, toFix)
				for _, words := range tc.says {
					if !g.says(words) {
						t.Errorf("PAY-AC26 the page doesn't say %q: %s", words, g.words)
					}
				}
				for _, words := range tc.none {
					if g.says(words) {
						t.Errorf("PAY-AC26 the page says %q: %s", words, g.words)
					}
				}
				if got := strings.Join(pressedOn(g), ", "); got != tc.buttons {
					t.Errorf("PAY-AC26 the page has the buttons %q, want %q", got, tc.buttons)
				}
				elsewhere := b.opens(ada, thePlan)
				for _, words := range tc.notice {
					if !strings.Contains(elsewhere.all(), words) {
						t.Errorf("PAY-AC26 the page of the plan has no notice with %q", words)
					}
				}
				if strings.Contains(b.opens(omar, thePlan).all(), "April 15") {
					t.Error("PAY-AC26 an admin is told of it")
				}
			})
		})
	}
}

var aButton = regexp.MustCompile(`(?s)<button class="btn[^"]*" type="submit">(.*?)</button>`)

// pressedOn are the buttons in the middle of a page.
func pressedOn(g got) (all []string) {
	_, body, _ := strings.Cut(g.body, "<main")
	for _, one := range aButton.FindAllStringSubmatch(body, -1) {
		all = append(all, strings.TrimSpace(one[1]))
	}
	return all
}

// all is every word of the page, the notices too.
func (g got) all() string {
	return strings.Join(strings.Fields(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(g.body, " ")), " ")
}

// TestPressingAsksTheBankOnce for one page, however often it arrives, and says what came of it.
func TestPressingAsksTheBankOnce(t *testing.T) { // PAY-AC28, PAY-R14, design E11, E33
	t.Parallel()
	t.Run("refused again", func(t *testing.T) {
		t.Parallel()
		owingAt(t, stripetest.Refused, func(t *testing.T, b *buyer, customer string) {
			one := uuid.NewString()
			for range 2 {
				if g := b.fix(ada, one); g.code != http.StatusSeeOther || g.to != toFix {
					t.Fatalf("PAY-AC28 it is answered %d, to %q", g.code, g.to)
				}
			}
			b.is("PAY-R14 pressed twice on one page the cards were", b.cards(customer), "4242, 0341 no, 0341 no")
			if g := b.fix(mia, "no such name"); g.told != "The bank said no again. Nothing was charged." { // of an old page, or of nobody's
				t.Errorf("design E11 the same card refused again, she is told %q", g.told)
			}
			b.is("PAY-R14 pressed anew the cards were", b.cards(customer), "4242, 0341 no, 0341 no, 0341 no")
			if g := b.opens(ada, toFix); g.says(thanks) || !g.says("The bank said no to Visa ending in 0341") {
				t.Errorf("PAY-AC28 refused again the page reads %s", g.words)
			}
		})
	})
	t.Run("paid", func(t *testing.T) {
		t.Parallel()
		owingAt(t, stripetest.Refused, func(t *testing.T, b *buyer, customer string) {
			b.paysWith(customer, stripetest.Slow)
			b.unheard()
			if g := b.fix(ada, uuid.NewString()); g.to != toBills {
				t.Fatalf("PAY-AC28 paid, it is answered %d, to %q", g.code, g.to)
			}
			if g := b.opens(ada, toBills); !g.says(thanks) {
				t.Errorf("PAY-AC28 paid, the page reads %s", g.words)
			}
			b.is("PAY-AC28 the cards were", b.cards(customer), "4242, 0341 no, 7726")
			for _, method := range []string{"GET", "POST"} { // with nothing missing any more
				if g := b.asksAt(0, mia, method, toFix, nil); g.to != toBills {
					t.Errorf("PAY-AC28 put right, %s of the page is answered %d, to %q", method, g.code, g.to)
				}
			}
			if g := b.asksAt(0, mia, "POST", toFix+"/card", nil); g.to != toBills {
				t.Errorf("PAY-AC28 put right, another card is answered %d, to %q", g.code, g.to)
			}
		})
	})
	t.Run("to be confirmed", func(t *testing.T) {
		t.Parallel()
		owingAt(t, stripetest.Asks, func(t *testing.T, b *buyer, _ string) {
			if g := b.fix(ada, uuid.NewString()); !strings.HasPrefix(g.to, "https://invoice.example/") {
				t.Errorf("design E33 it is answered %d, to %q, want to Stripe's page of the invoice", g.code, g.to)
			}
		})
	})
	t.Run("disputed", func(t *testing.T) {
		t.Parallel()
		owingAt(t, stripetest.Disputed, func(t *testing.T, b *buyer, customer string) {
			had := b.cards(customer)
			for _, path := range []string{toFix, toFix + "/card"} {
				if g := b.asksAt(0, ada, "POST", path, nil); g.to != toFix {
					t.Errorf("design E32 of a dispute %s is answered %d, to %q", path, g.code, g.to)
				}
			}
			b.is("PAY-R14 of a dispute the cards were", b.cards(customer), had)
		})
	})
	t.Run("once it is over", func(t *testing.T) {
		t.Parallel()
		owingAt(t, stripetest.Refused, func(t *testing.T, b *buyer, _ string) {
			b.startsAgainAt(theAprilTry.Add(14*day - time.Minute))
			b.goes(time.Minute)
			if g := b.fix(ada, uuid.NewString()); g.code != http.StatusSeeOther {
				t.Fatalf("T27 H2 it is answered %d", g.code)
			} else if after := b.opens(ada, g.to); after.says(thanks) || !after.says("Your plan has ended.") {
				t.Errorf("T27 H2 after the two weeks the page reads %s", after.words)
			}
		})
	})
}

// TestStripeIsAwayAsItIsPutRight: nobody is thanked, nor told that the bank said no to it, and
// with Stripe back it is paid once.
func TestStripeIsAwayAsItIsPutRight(t *testing.T) { // PAY-R16, PAY-AC28
	t.Parallel()
	for name, match := range map[string]string{"all of it": "* *", "the try alone": theTry} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			owingAt(t, stripetest.Refused, func(t *testing.T, b *buyer, customer string) {
				b.paysWith(customer, stripetest.Slow)
				b.unheard()
				mended := b.stripe.Breaks(match, stripetest.Away)
				if g := b.fix(ada, uuid.NewString()); g.to != toFix {
					t.Fatalf("PAY-R16 it is answered %d, to %q", g.code, g.to)
				}
				if g := b.opens(ada, toFix); !g.says(cantReach) || g.says("said no to Visa ending in 7726") {
					t.Errorf("PAY-R16 the page reads %s", g.words)
				}
				mended()
				b.goes(time.Hour)
				b.fix(ada, uuid.NewString())
				b.is("PAY-R14 with Stripe back the cards were", b.cards(customer), "4242, 0341 no, 7726")
			})
		})
	}
	owingAt(t, stripetest.Refused, func(t *testing.T, b *buyer, _ string) {
		mended := b.stripe.Breaks("* *", stripetest.Away)
		defer mended()
		if g := b.asksAt(0, ada, "POST", toFix+"/card", nil); g.to != toFix {
			t.Fatalf("PAY-R16 the way to another card is answered %d, to %q", g.code, g.to)
		}
		if g := b.opens(ada, toFix); !g.says(noPageNow) {
			t.Errorf("PAY-R16 where Stripe's page doesn't open it reads %s", g.words)
		}
	})
}

// TestBackFromThePageOfTheCard: with another card it is paid, and without one nothing has changed.
func TestBackFromThePageOfTheCard(t *testing.T) { // PAY-AC28, design E11
	t.Parallel()
	goes := func(t *testing.T, b *buyer) (page, back string) {
		t.Helper()
		g := b.asksAt(0, ada, "POST", toFix+"/card", nil)
		if !strings.HasPrefix(g.to, "https://card.example/p/") {
			t.Fatalf("design E11 another card is answered %d, to %q, want to Stripe's page of it", g.code, g.to)
		}
		return g.to, b.leadsBack(g.to)
	}
	t.Run("with another card", func(t *testing.T) {
		t.Parallel()
		owingAt(t, stripetest.Refused, func(t *testing.T, b *buyer, customer string) {
			page, back := goes(t, b)
			b.stripe.Picks(page, stripetest.Slow)
			b.is("PAY-AC28 back from there it leads to", b.follows(ada, back).to, toBills)
			if g := b.opens(ada, toBills); !g.says(thanks) {
				t.Errorf("PAY-AC28 back from there it reads %s", g.words)
			}
			b.is("PAY-AC28 the cards were", b.cards(customer), "4242, 0341 no, 7726")
			b.is("PAY-AC28 it has", b.gets(0), hadAll)
			// The same address again, by whoever has it: weeks later it says nothing of it.
			b.startsAgainAt(theAprilTry.Add(20 * day))
			for _, old := range []string{back, strings.Split(back, "=")[0] + "=zz"} {
				b.is("PAY-AC28 weeks later "+old+" leads to", b.follows(mia, old).to, thePlan)
			}
		})
	})
	t.Run("with none", func(t *testing.T) {
		t.Parallel()
		owingAt(t, stripetest.Refused, func(t *testing.T, b *buyer, customer string) {
			_, back := goes(t, b)
			b.is("design E11 back without another card it leads to", b.follows(ada, back).to, toFix)
			b.is("PAY-R14 the cards were", b.cards(customer), "4242, 0341 no")
			mended := b.stripe.Breaks("* *", stripetest.Away)
			b.is("PAY-R16 back while Stripe is away it leads to", b.follows(ada, back).to, toFix)
			if g := b.opens(ada, toFix); !g.says(cantReach) {
				t.Errorf("PAY-R16 back while Stripe is away it reads %s", g.words)
			}
			mended()
			b.startsAgainAt(theAprilTry.Add(15 * day))
			b.is("PAY-AC27 back after the end it leads to", b.follows(ada, back).to, thePlan)
			b.is("PAY-AC27 it has", b.gets(0), onStart)
		})
	})
}

// leadsBack is where Stripe's page of the card leads back to.
func (b *buyer) leadsBack(page string) string {
	b.t.Helper()
	asked := b.stripe.Asked()
	for n := len(asked) - 1; n >= 0; n-- {
		if to := asked[n].Form.Get("return_url"); to != "" {
			return to
		}
	}
	b.t.Fatalf("nobody asked for %s with an address to come back to", page)
	return ""
}

// TestWhateverIsRefusedOfAPaymentThatIsMissing: with each question to the main database refused,
// each page is answered with itself or with an error. Nobody is thanked, and one press asks the
// bank once at most.
func TestWhateverIsRefusedOfAPaymentThatIsMissing(t *testing.T) { // PAY-R14, PAY-R16
	t.Parallel()
	since := time.Date(2027, time.April, 1, 11, 0, 0, 0, time.UTC).Unix()
	for name, does := range map[string]func(b *buyer) got{
		"the page":       func(b *buyer) got { return b.opens(ada, toFix) },
		"another card":   func(b *buyer) got { return b.asksAt(0, ada, "POST", toFix+"/card", nil) },
		"back":           func(b *buyer) got { return b.opens(ada, fmt.Sprintf("%s?back=%d", toFix, since)) },
		"the same again": func(b *buyer) got { return b.fix(ada, uuid.NewString()) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			owingAt(t, stripetest.Refused, func(t *testing.T, b *buyer, customer string) {
				db := b.r.base.DB()
				kept := dbfail.Keep(t, db)
				q := dbfail.Watch(t, db)
				tried := strings.Count(b.cards(customer), "0341")
				var g got
				q.EachAloneOf(t, 0, 1, func() { g = does(b) }, func(refused string) {
					q.Unwatched(func() {
						switch {
						case g.code >= 500:
						case g.code == http.StatusOK && g.says("Fix your payment"):
						case g.code == http.StatusSeeOther && (g.to == toFix || strings.HasPrefix(g.to, "https://card.example/")):
						default:
							t.Errorf("PAY-R16 %s it is answered %d, to %q: %s", refused, g.code, g.to, g.words)
						}
						now := strings.Count(b.cards(customer), "0341")
						if now > tried+1 || now > tried && name != "the same again" {
							t.Errorf("PAY-R14 %s the bank was asked %d times", refused, now-tried)
						}
						tried = now
						b.r.settled()
						kept.Back()
						clear(b.jars[ada])
						if g := b.opens(ada, toFix); g.code != http.StatusOK || g.says(thanks) || !g.says("Fix your payment") {
							t.Errorf("PAY-R16 after it went on %s the page is answered %d: %s", refused, g.code, g.words)
						}
						b.is("PAY-R14 after it went on "+refused+" it has", b.gets(0), hadAll)
						clear(b.jars[ada])
					})
				})
			})
		})
	}
	t.Run("the notice", func(t *testing.T) {
		t.Parallel()
		owingAt(t, stripetest.Refused, func(t *testing.T, b *buyer, _ string) {
			owed := b.r.Owed(b.ids[0])
			dbfail.Watch(t, b.r.base.DB()).EachAloneOf(t, 0, 1, func() {
				if says, err := owed("/o/x"); err == nil && says == nil {
					t.Error("PAY-R16 where it can't be read the notice says that nothing is missing")
				}
			}, func(string) {})
		})
	})
}
