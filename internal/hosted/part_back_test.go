package hosted_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
)

// Money of a purchase that is back while the service has yet to finish it: Stripe took it, and the answer was lost (T31 of
// phase 3). What is expected comes from planning/specs/payments.md (PAY-R13, PAY-AC29: a part paid back changes nothing)
// and the design's E28 and E30. The driver is in buyer_test.go, changer_test.go and refused_killed_test.go.

// aPurchase is one that is under way as some of its money goes back.
type aPurchase struct {
	has, noted string // before it
	of         string // big or mail
	is, april  string // what Stripe has once it is finished, and what April 1 takes
	was, then  string // the same where all of its money is back
	mailBack   bool   // Email was bought before it, and that money went back whole meanwhile
	fromBefore bool   // the folder is put back from before the press, so nothing of the purchase is known here
}

var purchases = map[string]aPurchase{
	"a bigger plan":                            {has: "small", of: "big", is: "big", april: "3300", was: "small", then: "1100"},
	"a bigger plan, and the end was noted":     {has: "small", noted: "nothing", of: "big", is: "big", april: "3300", was: "small; then nothing", then: "0"},
	"a bigger plan, and Email was to stop":     {has: "small mail", noted: "small", of: "big", is: "big mail; then big", april: "3300", was: "small mail; then small", then: "1100"},
	"an extra, and a smaller plan was noted":   {has: "big", noted: "small", of: "mail", is: "big mail; then small mail", april: "1800", was: "big; then small", then: "1100"},
	"a bigger plan, beside Email that is back": {has: "small", noted: "nothing", of: "big", is: "big", april: "3300", was: "small; then nothing", then: "0", mailBack: true},
	"a bigger plan, in a folder from before":   {has: "small", noted: "nothing", of: "big", is: "big", april: "3300", was: "small; then nothing", then: "0", fromBefore: true},
}

// TestAPurchaseOfWhichAPartIsBackStays, whoever gave it back and however the service hears of it: the plan, what was noted
// before it, what the owner reads, and what the 1st takes. Nothing more is moved. Where all of its money is back it is as
// if it had never been bought.
func TestAPurchaseOfWhichAPartIsBackStays(t *testing.T) { // PAY-AC29, PAY-R13, PAY-R14, design E28, E30, T31
	t.Parallel()
	const all = "all of it is back"
	for name, one := range purchases {
		for how, amounts := range map[string]map[string]int{
			"the program was stopped":    {"a cent is back": 1, "a part is back by us": 100, all: 0},
			"the owner watches the page": {"all but a cent is back": -1, all: 0},
			"the news is late":           {"a cent is back": 1, all: 0},
		} {
			for back, cents := range amounts {
				t.Run(name+", "+how+", "+back, func(t *testing.T) {
					t.Parallel()
					whoPays(t, one.has, func(t *testing.T, b *buyer) {
						b.startHasRoom()
						if one.mailBack {
							b.lands(ada, b.adds())
							b.hearsAll()
							b.goes(day)
						}
						if one.noted != "" {
							b.hasNoted(one.noted)
						}
						b.r.stops()
						direct := b.client
						way := b.goesBetween()
						b.r = b.starts(setup{till: b.client, polls: day, clock: time.Now})
						b.r.catchesUp()
						b.goes(day)
						path := b.payFor("big")
						if one.of == "mail" {
							path = b.extraPage()
						}
						customer, had, form := b.standing(0).Customer, b.paid(), b.form(ada, path)
						way.dies(1, true, func(request string) bool { return strings.HasPrefix(request, "POST /v1/subscriptions/") })
						page := b.lands(ada, b.presses1(path, form))
						took := b.paid() - had
						if c := b.changing(); took <= 100 || c.Kind != service.ChangeMore || c.Key == "" {
							t.Fatalf("%d is taken, and kept is %+v, want a purchase that is under way, or this tests nothing", took, c)
						}
						if how == "the program was stopped" {
							b.r.stops()
						}
						if one.fromBefore {
							wish := b.changing().Key
							b.by(func(m *service.Main) error { return m.WatchOver(b.ids[0], wish) })
							b.by(func(m *service.Main) error { return m.PaidChangeOver(b.ids[0], wish) })
						}
						// It goes back a minute later, while the service still can't ask: else a look may finish the purchase first.
						b.goes(time.Minute)
						if one.mailBack {
							b.paysBack(customer, 1, 0)
						}
						switch {
						case back == "a part is back by us":
							is, err := direct.Subscription(context.Background(), b.standing(0).Subscription)
							b.must(err)
							_, err = direct.PayBackPart(context.Background(), "zz-beyond", is.Payments[0].Invoice, pay.Money{Amount: int64(cents), Currency: "usd"})
							b.must(err)
						case cents < 0:
							b.paysBack(customer, 0, took-1)
						default:
							b.paysBack(customer, 0, cents)
						}
						keeps := b.paid()
						way.from(nil)
						switch how {
						case "the program was stopped":
							b.unheard()
							b.startsAgainAt(b.now().Add(2 * time.Minute))
						case "the owner watches the page":
							b.reads("design E7 without an answer", page, payingYet, "not: "+notDone)
							b.goes(2 * time.Minute)
							page = b.opens(ada, thePlan)
							b.hearsAll()
						case "the news is late":
							b.goes(2 * time.Hour)
							b.hearsAll()
						}
						b.lastsUntilDone()
						is, april := one.is, one.april
						if back == all {
							is, april = one.was, one.then
						}
						has := map[string]string{"small": onSmall, "big": onBig, "small mail": hadAll}[strings.Split(is, ";")[0]]
						stands := func(when string) {
							t.Helper()
							b.is("PAY-AC29 "+when+" Stripe has", b.stripeHas(), is)
							if has != "" {
								b.is("PAY-AC29 "+when+" they have", b.gets(0), has)
							}
							if now := b.paid(); now != keeps {
								t.Errorf("PAY-R14 %s %d is kept of what was paid, want %d", when, now, keeps)
							}
							if all := b.waitsThere(customer); len(all) != 0 {
								t.Errorf("PAY-R14 %s these wait for the next invoice: %q", when, all)
							}
						}
						// Only the night comes upon a purchase that nobody here knows of and Stripe told nothing about. And beside Email
						// the purchase is finished first: Email goes with the look after that.
						if !one.mailBack && (!one.fromBefore || how != "the program was stopped") {
							stands("once it is seen")
						}
						if back != all {
							b.reads("PAY-AC13 the page", b.opens(ada, thePlan), "not: "+notDone, "not: "+payingYet, "not: "+stillAsked)
							b.reads("PAY-AC13 the page", page, "not: "+notDone)
						}
						b.theNight()
						stands("after a night")
						if left := b.changing(); left.Key != "" {
							t.Errorf("PAY-AC32 after a night there is still to be done %+v", left)
						}
						b.itIs(aprilThe(1, 12, 0))
						b.lastsUntilDone()
						b.is("PAY-R8 on April 1 is taken", fmt.Sprint(b.paid()-keeps), april)
					})
				})
			}
		}
	}
}
