package hosted_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A smaller plan, which begins on the 1st, and keeping the plan after all (T24 of phase 3). The
// driver is in changer_test.go.

// TestASmallerPlanIsNotedForThe1st, with nothing paid for it. The page says until when all is as
// before, what is every month then, and what is less.
func TestASmallerPlanIsNotedForThe1st(t *testing.T) { // PAY-AC14, PAY-R8, PAY-R9, PAY-AC6, plan.pay.down
	t.Parallel()
	for what, one := range map[string]struct {
		has, to string
		page    []string
		noted   string
		name    string
		then    string
		april   int
	}{
		"to one that costs less": {"big", "small", []string{"Now Big, until March 31", "From April 1 Small, $11.00 every month, tax included",
			"Fewer submissions 170 submissions a month instead of 710.", "Spam is held for less long Held for 19 days instead of 29.", "Fewer emails 40 emails a month instead of 410.", "not: Agents stop"},
			"big; then small", "Small", onSmall, 1100},
		"to the one that costs nothing": {"big", "start", []string{"Now Big, until March 31", "From April 1 Start, $0 every month", "Emails stop No emails are sent any more, about new messages or to your waitlists.",
			"Agents stop Agents can no longer connect.", "not: tax included"}, "big; then nothing", "Start", onStart, 0},
		"and its extra stays": {"big mail", "small", []string{"Now Big and Email, until March 31", "From April 1 Small and Email, $18.00 every month, tax included", "Fewer emails 470 emails a month instead of 840."},
			"big mail; then small mail", "Small", "Small with 470 emails", 1800},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			whoPays(t, one.has, func(t *testing.T, b *buyer) {
				b.startHasRoom()
				had, was := b.paid(), b.gets(0)
				page, form, button := b.offered(ada, one.to)
				b.reads("plan.pay.down", page, append(one.page, "Go down to the "+one.name+" plan", "Nothing is paid today, and nothing is deleted.", keepMine)...)
				b.is("plan.pay.down the button says", button, "Go down on April 1")
				noted := "Until March 31 you keep the Big plan. From April 1 it is the " + one.name + " plan."
				b.reads("PAY-AC14", b.sends(ada, one.to, form), noted, keepMine, "is on the Big plan.", "not: "+notDone, "not: "+stillAsked)
				b.is("PAY-AC14 Stripe has", b.stripeHas(), one.noted)

				writes := b.asks("POST ")
				if g := b.sends(mia, one.to, form); g.to != thePlan {
					t.Errorf("PAY-AC14 chosen again it leads to %d, %q", g.code, g.to)
				}
				if n := b.asks("POST ") - writes; n != 0 {
					t.Errorf("PAY-AC14 chosen again Stripe is asked to change something %d times", n)
				}
				b.reads("plan.usage.admin an admin", b.opens(omar, thePlan), "is on the Big plan.", "not: "+keepMine, "not: "+noted)

				b.goes(time.Until(marchThe(31, 23, 59)))
				b.is("PAY-AC14 a minute before midnight it has", b.gets(0), was)
				b.goes(time.Minute)
				b.is("PAY-AC14 at midnight it has", b.gets(0), one.then)
				if n := b.paid() - had; n != 0 {
					t.Errorf("PAY-AC14 until the 1st taken is %d", n)
				}
				b.itIs(aprilThe(1, 13, 0))
				b.is("PAY-AC14 in the new month it has", b.gets(0), one.then)
				if n := b.paid() - had; n != one.april {
					t.Errorf("PAY-AC14 on the 1st taken is %d, want %d", n, one.april)
				}
			})
		})
	}
}

// TestKeepingThePlan leaves it as if nothing had been chosen, but for a stop of an extra that was
// chosen before, which stays.
func TestKeepingThePlan(t *testing.T) { // PAY-AC14, design E9, E30
	t.Parallel()
	for what, one := range map[string]struct{ has, noted, then string }{
		"a smaller one was noted":                {"big", "small", "big"},
		"the first one was noted":                {"big", "nothing", "big"},
		"with an extra that goes on":             {"big mail", "small mail", "big mail"},
		"with an extra that was to stop":         {"big mail", "small", "big mail; then big"},
		"with an extra, and all was to end":      {"big mail", "nothing", "big mail"},
		"the first one, and its extra stays":     {"big mail", "mail", "big mail"},
		"only the extra was to stop, not a plan": {"big mail", "big", "big mail; then big"},
		"nothing was noted":                      {"big", "", "big"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			whoPays(t, one.has, func(t *testing.T, b *buyer) {
				if one.noted != "" {
					b.hasNoted(one.noted)
				}
				had := b.paid()
				b.reads("design E9 kept", b.keeps(mia), "is on the Big plan.", "not: "+keepMine, "not: you keep the", "not: "+notDone, "not: "+stillAsked)
				b.is("design E9 kept, Stripe has", b.stripeHas(), one.then)
				if n := b.paid() - had; n != 0 {
					t.Errorf("design E9 taken is %d", n)
				}
			})
		})
	}
}

// TestThePageNamesWhatIsNotedBesideAChoice: a plan that was noted is taken back by another choice, a
// stop of an extra stays, and where all was to end the extra goes on.
func TestThePageNamesWhatIsNotedBesideAChoice(t *testing.T) { // PAY-AC14, PAY-R9, design E30
	t.Parallel()
	for what, one := range map[string]struct {
		has, noted, to string
		says           []string
		then           string
	}{
		"all was to end, and a smaller plan": {"big mail", "nothing", "small", []string{"Your change to the Start plan on April 1 is taken back.", "With this choice Email goes on.", "Small and Email, $18.00 every month"}, "big mail; then small mail"},
		"an extra was to stop":               {"big mail", "big", "small", []string{"Email stops after March 31, as you chose before.", "Small, $11.00 every month", "not: taken back"}, "big mail; then small"},
		"all was to end, and a bigger plan":  {"small mail", "nothing", "big", []string{"Your change to the Start plan on April 1 is taken back.", "With this choice Email goes on.", "Every month $40.00"}, "big mail"},
		"a stop beside a bigger plan":        {"small mail", "small", "big", []string{"Email stops after March 31, as you chose before.", "Every month $33.00"}, "big mail; then big"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			whoPays(t, one.has, func(t *testing.T, b *buyer) {
				b.hasNoted(one.noted)
				page, form, _ := b.offered(ada, one.to)
				b.reads("design E30", page, one.says...)
				b.sends(ada, one.to, form)
				b.is("design E30 Stripe has", b.stripeHas(), one.then)
			})
		})
	}
}

// TestASmallerPlanHasToHoldWhatIsThere: the page says how much is to go, and what is sent all the
// same changes nothing. Exactly as much as it allows fits.
func TestASmallerPlanHasToHoldWhatIsThere(t *testing.T) { // PAY-AC6, PAY-R10, design E14, plan.choose.unfit
	t.Parallel()
	whoPays(t, "big", func(t *testing.T, b *buyer) {
		b.startHasRoom()
		_, form, _ := b.offered(ada, "start")
		b.sets("start", "forms=3|users=3") // there are three people, and one form
		b.hearsAll()
		b.offered(ada, "start")

		b.by(func(m *service.Main) error {
			for n := range 3 {
				b.must(m.AddAddress(b.ids[0], service.AForm, fmt.Sprint("zz-more-", n)))
			}
			return nil
		})
		few := []string{"This does not fit in the Start plan yet.", "4 forms, Start has 3", "Delete 1 form. Export their messages first if you need them.", "Open forms"}
		b.reads("PAY-AC6 a form too many", b.opens(ada, b.payFor("start")), append(few, "not: users, Start has", keepMine)...)
		b.by(func(m *service.Main) error {
			_, _, err := m.CreateInvite(service.Invite{Organization: b.ids[0], Email: "zz-new@people.example", Role: service.Member, By: b.people[ada].ID, Until: b.now().Add(100 * time.Hour)})
			return err
		})
		few = append(few, "4 users, Start has 3", "Remove 1 person, or take back an invite.", "Open members")
		b.reads("PAY-AC6 and an invite", b.opens(ada, b.payFor("start")), few...)
		if g := b.asksAt(0, ada, "POST", b.payFor("start"), form); g.code != http.StatusOK {
			t.Errorf("PAY-AC6 sent all the same it is answered %d, to %q", g.code, g.to)
		} else {
			b.reads("PAY-AC6 sent all the same", g, few...)
		}
		b.is("PAY-AC6 Stripe has", b.stripeHas(), "big")
		b.is("PAY-AC6 left to be done is", b.changing().Kind, "")
	})
}

// TestStripeIsAwayForASmallerPlan, or for keeping the plan: what was chosen counts, the page says
// that it is being confirmed, and it is noted there once Stripe is back, with no page open.
func TestStripeIsAwayForASmallerPlan(t *testing.T) { // PAY-AC10, PAY-AC14, design E2, E5, E7
	t.Parallel()
	for what, match := range map[string]string{"it can't be reached": "* *", "it changes nothing": "POST *"} {
		for _, keeps := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, the plan is kept %v", what, keeps), func(t *testing.T) {
				t.Parallel()
				whoPays(t, "big", func(t *testing.T, b *buyer) {
					const noted = "From April 1 it is the Small plan."
					want, says := "big; then small", []string{stillAsked, "you can leave this page", noted, "not: " + notDone}
					if keeps {
						b.hasNoted("small")
						want, says = "big", []string{stillAsked, "not: " + noted, "not: " + notDone}
						mended := b.stripe.Breaks(match, stripetest.Away)
						defer mended()
						b.reads("design E7", b.keeps(ada), says...)
						b.reads("design E7 the other owner", b.opens(mia, thePlan), says...)
						mended()
					} else {
						_, form, _ := b.offered(ada, "small")
						mended := b.stripe.Breaks(match, stripetest.Away)
						defer mended()
						b.reads("design E7", b.sends(ada, "small", form), says...)
						b.reads("design E7 the other owner", b.opens(mia, thePlan), says...)
						mended()
					}
					b.lastsUntilDone()
					b.is("PAY-AC10 with Stripe back it has", b.stripeHas(), want)
					b.is("PAY-AC10 left to be done is", b.changing().Kind, "")
					b.reads("PAY-AC10 with Stripe back", b.opens(ada, thePlan), "not: "+stillAsked)
				})
			})
		}
	}
}

// TestStripeWillNotNoteIt: it refuses, or says that it is noted and it isn't. That is said once, it
// isn't asked for again, and what was noted before still is.
func TestStripeWillNotNoteIt(t *testing.T) { // PAY-AC14, PAY-R16, design E7
	t.Parallel()
	for how, says := range map[string]error{"it refuses": pay.ErrRequest, "something else holds there": pay.ErrChanged, "it says that it is noted": nil} {
		for _, keeps := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, the plan is kept %v", how, keeps), func(t *testing.T) {
				t.Parallel()
				whoPaysOtherwise(t, "big", func(t *testing.T, b *buyer, o *otherwise) {
					was, does := "big", func() got { return b.chooses(ada, "small") }
					if keeps {
						b.hasNoted("small")
						was, does = "big; then small", func() got { return b.keeps(ada) }
					}
					o.is(says, says == nil)
					b.reads("design E7", does(), notDone, "is on the Big plan.", "not: "+stillAsked)
					b.is("design E7 Stripe has", b.stripeHas(), was)
					b.reads("design E7 it was said", b.opens(ada, thePlan), "not: "+notDone)
					asked := o.times()
					b.itIs(b.now().Add(day))
					if n := o.times() - asked; n != 0 {
						t.Errorf("design E7 it is asked for %d times more", n)
					}
					o.is(nil, false)
					does()
					if b.stripeHas() == was {
						t.Errorf("design E7 chosen again Stripe still has %q", was)
					}
				})
			})
		}
	}
}

// TestARefusalThatComesLater, once Stripe is back, waits for the first owner who comes, and whoever
// runs the service has one email.
func TestARefusalThatComesLater(t *testing.T) { // PAY-AC14, PAY-R16, design E7
	t.Parallel()
	whoPaysOtherwise(t, "big", func(t *testing.T, b *buyer, o *otherwise) {
		o.is(pay.ErrAway, false)
		b.reads("design E2", b.chooses(ada, "small"), stillAsked)
		o.is(pay.ErrRequest, false)
		b.lastsUntilDone()
		asked := o.times()
		b.itIs(b.now().Add(day))
		if n := o.times() - asked; n != 0 {
			t.Errorf("design E7 it is asked for %d times more", n)
		}
		b.reads("PAY-R5 an admin", b.opens(omar, thePlan), "not: "+notDone)
		b.reads("design E7", b.opens(mia, thePlan), notDone, "is on the Big plan.", "not: "+stillAsked)
		b.reads("design E7 it was said", b.opens(ada, thePlan), "not: "+notDone)
		b.hasOneLetter("PAY-R16", runner, "A change could not be made", b.ids[0])
	})
}

// stillNoted is what whoever runs the service reads of a note that should have gone with a purchase.
const stillNoted = "What was noted could not be replaced"

// TestWhatWasNotedCanNotBeTakenAway after a bigger plan was paid: it is tried each night, whoever runs the service has one
// email, no page says that the plan ends, and it is gone once Stripe takes that.
func TestWhatWasNotedCanNotBeTakenAway(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-R16, design E30
	t.Parallel()
	for how, says := range map[string]error{"it refuses": pay.ErrRequest, "it says that it is gone": nil} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			whoPaysOtherwise(t, "small", func(t *testing.T, b *buyer, o *otherwise) {
				b.hasNoted("nothing")
				_, form, _ := b.offered(ada, "big")
				o.is(says, says == nil)
				b.reads("PAY-AC13", b.sends(ada, "big", form), "not: "+notDone)
				b.lastsUntilDone()
				b.is("design E30 Stripe has", b.stripeHas(), "big; then nothing")
				b.reads("design E30 what was bought counts", b.opens(ada, thePlan), "is on the Big plan.", "not: From April 1", "not: ntil March 31")
				asked := o.times()
				b.theNight()
				b.theNight()
				if o.times() == asked {
					t.Error("design E30 it isn't tried again")
				}
				b.hasOneLetter("PAY-R16", runner, stillNoted, b.ids[0])
				o.is(nil, false)
				b.theNight()
				b.is("design E30 Stripe has by then", b.stripeHas(), "big")
				b.is("design E30 left to be done is", b.changing().Kind, "")
			})
		})
	}
}

// TestAChoiceWithNothingToChangeAnyMore is forgotten: the subscription has ended since, or never
// was there.
func TestAChoiceWithNothingToChangeAnyMore(t *testing.T) { // PAY-AC14, design E24, E30
	t.Parallel()
	whoPays(t, "big", func(t *testing.T, b *buyer) {
		mended := b.stripe.Breaks("POST *", stripetest.Away)
		b.reads("design E7", b.chooses(ada, "small"), stillAsked)
		b.stripe.Does("DELETE", "subscriptions/"+b.standing(0).Subscription)
		mended()
		b.hearsAll()
		b.lastsUntilDone()
		b.is("design E24 left to be done is", b.changing().Kind, "")
		b.is("design E24 it has", b.gets(0), onStart)
		g := b.opens(ada, thePlan)
		if strings.Contains(g.body, keepIt) || g.says(stillAsked) {
			t.Errorf("design E24 the page reads %s", g.words)
		}
	})
}

// TestAPageOfASmallerPlanThatIsTooOld asks again, with the day on which it begins now: it is over an
// hour old, or the month has turned at Stripe since.
func TestAPageOfASmallerPlanThatIsTooOld(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-R9, design E26, E30
	t.Parallel()
	for what, one := range map[string]struct {
		opened, sent time.Time
		away         bool   // Stripe is, from the opening on
		first, then  string // the button's words
	}{
		"an hour and a minute":               {marchThe(24, 16, 0), marchThe(24, 17, 1), false, "Go down on April 1", "Go down on April 1"},
		"over the turn at Stripe":            {aprilThe(1, 9, 50), aprilThe(1, 10, 5), false, "Go down now", "Go down on May 1"},
		"over that turn, and Stripe is away": {aprilThe(1, 9, 50), aprilThe(1, 10, 5), true, "Go down now", "Go down on May 1"},
		"a minute less than an hour ago":     {marchThe(24, 16, 0), marchThe(24, 16, 59), false, "Go down on April 1", ""},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "big", func(t *testing.T, b *buyer) {
				b.itIs(one.opened)
				_, form, button := b.offered(ada, "small")
				b.is("PAY-R9 the button says", button, one.first)
				if one.away {
					defer b.stripe.Breaks("* *", stripetest.Away)()
				}
				b.itIs(one.sent)
				g := b.asksAt(0, ada, "POST", b.payFor("small"), form)
				if one.then == "" {
					b.is("PAY-AC14 it is noted", b.stripeHas(), "big; then small")
					return
				}
				if b.changing().Key != "" || !one.away && b.stripeHas() != "big" {
					t.Errorf("PAY-AC13 kept to be done is %+v", b.changing())
				}
				m := anOffer.FindStringSubmatch(g.body)
				if g.code != http.StatusOK || m == nil || m[3] != one.then {
					t.Errorf("PAY-AC13 it is answered %d, to %q, want the page with %q: %s", g.code, g.to, one.then, g.words)
				}
			})
		})
	}
}
