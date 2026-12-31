package hosted_test

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A choice around the turn of a month, which is here at midnight UTC and at Stripe ten hours later
// (T24 of phase 3). The driver is in changer_test.go.

// TestInTheFirstHoursNothingElseIsChosen where something was noted: it has begun here, and Stripe
// still has the month before. That is said also while Stripe is away, by what it had noted, and also
// where the service has looked at Stripe in those hours, before that went away.
func TestInTheFirstHoursNothingElseIsChosen(t *testing.T) { // PAY-AC14, PAY-R9, design E2, E22
	t.Parallel()
	for what, one := range map[string]struct{ has, noted, to string }{
		"a smaller plan":     {"big", "small", "big"},
		"a stop of an extra": {"big mail", "big", "small"},
	} {
		for _, stripe := range []string{"is there", "is away", "is away after a look"} {
			t.Run(fmt.Sprintf("%s, Stripe %s", what, stripe), func(t *testing.T) {
				t.Parallel()
				whoPays(t, one.has, func(t *testing.T, b *buyer) {
					b.hasNoted(one.noted)
					b.itIs(aprilThe(1, 0, 10))
					if stripe == "is away after a look" {
						b.must(b.r.Look(context.Background(), b.ids[0]))
					}
					if stripe != "is there" {
						defer b.stripe.Breaks("* *", stripetest.Away)()
					}
					for _, at := range []time.Time{aprilThe(1, 0, 10), aprilThe(1, 9, 59)} {
						b.goes(time.Until(at))
						b.reads("design E22 at "+at.Format("15:04"), b.opens(ada, b.payFor(one.to)), beginning, "Back to the plan", "not: Cancel", "not: "+noSumNow, "not: Upgrade and pay", "not: Go down on", "not: Go down now")
						b.reads("design E22 sent at "+at.Format("15:04"), b.sends(ada, one.to, nil), beginning)
					}
					if g := b.opens(ada, thePlans+"/prod_never"); g.to != thePlan {
						t.Errorf("PAY-AC4 of one that never was it leads to %d, %q", g.code, g.to)
					}
				})
			})
		}
	}
}

// TestInTheFirstHoursWithNothingNoted a smaller plan is of the month that begins, and Stripe takes
// the month as that. A bigger one that Stripe can't be asked for says that, and nothing of the month.
func TestInTheFirstHoursWithNothingNoted(t *testing.T) { // PAY-AC14, PAY-R8, PAY-R9, design E2, E22
	t.Parallel()
	whoPays(t, "big", func(t *testing.T, b *buyer) {
		b.itIs(aprilThe(1, 5, 0))
		had := b.paid()
		mended := b.stripe.Breaks("* *", stripetest.Away)
		b.reads("design E2", b.opens(ada, b.payFor("small")), "Go down to the Small plan", "not: "+beginning)
		mended()
		page, form, button := b.offered(ada, "small")
		b.reads("PAY-R9", page, "Now Big", "From now Small, $11.00 every month, tax included", "not: until March 31", "not: April 30")
		b.is("PAY-R9 the button says", button, "Go down now")
		b.reads("PAY-AC14", b.sends(ada, "small", form), "is on the Small plan.", "not: "+notDone, "not: "+stillAsked, "not: "+keepMine)
		b.is("PAY-AC14 it has", b.gets(0), onSmall)
		b.itIs(aprilThe(1, 13, 0))
		b.is("PAY-AC14 in the new month Stripe has", b.stripeHas(), "small")
		if n := b.paid() - had; n != 1100 {
			t.Errorf("PAY-R8 for April taken is %d, want 1100", n)
		}
	})
}

// TestWhatHasBegunCanNotBeKept: that is said, and nothing changes.
func TestWhatHasBegunCanNotBeKept(t *testing.T) { // PAY-AC14, design E9, E22
	t.Parallel()
	for noted, one := range map[string]struct{ plan, stripe, gets string }{
		"small":   {"Small", "big; then small", onSmall},
		"nothing": {"Start", "big; then nothing", onStart},
	} {
		t.Run(noted, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "big", func(t *testing.T, b *buyer) {
				b.hasNoted(noted)
				b.itIs(aprilThe(1, 0, 1))
				b.reads("design E9", b.opens(ada, thePlan), "is on the "+one.plan+" plan.", "not: "+keepMine, "not: you keep the")
				b.reads("design E9 kept too late", b.keeps(ada), hasBegun, "is on the "+one.plan+" plan.")
				b.is("design E9 Stripe has", b.stripeHas(), one.stripe)
				b.is("design E9 it has", b.gets(0), one.gets)
			})
		})
	}
}

// TestAChoiceThatStripeHearsOfTooLate is noted for the next 1st. Each owner is told once what was
// charged and when it begins now, and so is whoever runs the service.
func TestAChoiceThatStripeHearsOfTooLate(t *testing.T) { // PAY-AC14, PAY-R16, design E7, E22
	t.Parallel()
	stops := func(b *buyer) { // no page stops an extra by itself; what does keeps this
		b.by(func(m *service.Main) error {
			return m.KeepPaidChange(b.ids[0], service.PaidChange{Key: "zz-stop", Kind: service.ChangeLess, After: b.pricesOf("big"), Held: append(b.pricesOf("big"), b.pricesOf("mail")...), Turn: aprilThe(1, 10, 0)})
		})
	}
	const late, rights = "We could not reach our payment provider in time, so April was charged as before.", "Write to " + runner + " and we will put this right."
	for what, one := range map[string]struct {
		has, to       string // to a plan, or without its extra
		owner, runner []string
		then          string
	}{
		"a smaller plan": {"big", "small", []string{"zz-name 0 was to go down to Small on April 1. " + late + " It goes down on May 1 now. " + rights}, []string{"Small from April 1", "$33.00"}, "big; then small"},
		"the first plan": {"big", "start", []string{"zz-name 0 was to go down to Start on April 1. " + late + " It goes down on May 1 now. " + rights}, []string{"Start from April 1", "$33.00"}, "big; then nothing"},
		"an extra":       {"big mail", "", []string{"Email was to stop for zz-name 0 on April 1. " + late + " It stops on May 1 now. " + rights}, []string{"Email from April 1", "$40.00"}, "big mail; then big"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			whoPays(t, one.has, func(t *testing.T, b *buyer) {
				b.startHasRoom()
				b.itIs(marchThe(31, 23, 0))
				form := url.Values(nil)
				if one.to != "" {
					_, form, _ = b.offered(ada, one.to)
				}
				mended := b.stripe.Breaks("* *", stripetest.Away)
				defer mended()
				if one.to != "" {
					b.reads("design E7", b.sends(ada, one.to, form), stillAsked)
				} else {
					stops(b)
				}
				b.goes(time.Until(aprilThe(1, 12, 0)))
				b.r.catchesUp()
				mended()
				b.hearsAll()
				b.lastsUntilDone()
				b.is("PAY-AC14 Stripe has", b.stripeHas(), one.then)
				b.itIs(b.now().Add(day))
				for _, who := range []string{ada, mia} {
					b.hasOneLetter("PAY-R16", who, append(one.owner, "Your plan changes a month later")...)
				}
				b.hasOneLetter("PAY-R16", runner, append(one.runner, "A change was noted a month late", b.ids[0])...)
				if n := len(b.lettersTo(omar)); n != 0 {
					t.Errorf("PAY-R5 an admin has %d emails", n)
				}
				b.is("PAY-AC14 left to be done is", b.changing().Kind, "")
			})
		})
	}
}

// TestTheEmailsOfAChangeThatCameTooLateRunRight where the organization has a name that is written from right to left: to its owners,
// and to whoever runs the service.
func TestTheEmailsOfAChangeThatCameTooLateRunRight(t *testing.T) { // ORG-AC32, T10-S1, PAY-R16
	t.Parallel()
	const name = "מאפייה 24!"
	for what, one := range map[string]struct {
		has   string
		early func(b *buyer) // what is noted in time
		late  func(b *buyer) // what Stripe hears of too late
	}{
		"a smaller plan": {"big", func(*buyer) {}, nil},
		"an extra that stops": {"big mail", func(*buyer) {}, func(b *buyer) {
			b.by(func(m *service.Main) error {
				return m.KeepPaidChange(b.ids[0], service.PaidChange{Key: "zz-stop", Kind: service.ChangeLess, After: b.pricesOf("big"), Held: append(b.pricesOf("big"), b.pricesOf("mail")...), Turn: aprilThe(1, 10, 0)})
			})
		}},
		"a plan that is kept":   {"big", func(b *buyer) { b.hasNoted("small") }, func(b *buyer) { b.keeps(ada) }},
		"an extra that is kept": {"big mail", func(b *buyer) { b.stopsMail() }, func(b *buyer) { b.keepsMail() }},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			whoPays(t, one.has, func(t *testing.T, b *buyer) {
				b.startHasRoom()
				b.by(func(m *service.Main) error {
					_, err := m.DB().Exec("UPDATE organizations SET name = ? WHERE id = ?", name, b.ids[0])
					return err
				})
				one.early(b)
				b.itIs(marchThe(31, 23, 0))
				late := one.late
				if late == nil { // the page is asked for while Stripe answers, and sent when it doesn't
					_, form, _ := b.offered(ada, "small")
					late = func(b *buyer) { b.sends(ada, "small", form) }
				}
				mended := b.stripe.Breaks("* *", stripetest.Away)
				defer mended()
				late(b)
				b.goes(time.Until(aprilThe(1, 12, 0)))
				b.r.catchesUp()
				mended()
				b.hearsAll()
				b.lastsUntilDone()
				b.itIs(b.now().Add(day))
				told := 0
				b.outside.mu.Lock()
				defer b.outside.mu.Unlock()
				for _, l := range b.letters {
					text, html, err := letter.Render(l.Letter)
					b.must(err)
					page, err := postbox.Parse(html)
					b.must(err)
					if strings.Contains(text, name) {
						told++
					}
					postbox.Email{Subject: l.subject, Text: text, HTML: html, Page: page}.RunsRight(t, "ORG-AC32 to "+l.to+":")
				}
				if told < 2 {
					t.Errorf("PAY-R16 %d emails say the name, want one to each owner at least", told)
				}
			})
		})
	}
}

// TestAPlanThatIsKeptTooLate: what was noted before has begun at Stripe meanwhile. Each owner is told
// once which plan it is now, and where to choose again, and so is whoever runs the service. The same
// holds for another plan that was chosen in the place of an end.
func TestAPlanThatIsKeptTooLate(t *testing.T) { // PAY-AC14, PAY-AC25, PAY-R16, design E7, E22
	t.Parallel()
	const ended, gone = "your plan has ended and it is on the Start plan now.", "Nothing is paid back by itself. The plan has ended."
	for what, one := range map[string]struct{ noted, chooses, is, stripe, runner string }{ // chooses is "" for whoever keeps it
		"small":                     {"small", "", "it is on the Small plan now.", "small", "Nothing is paid back by itself."},
		"nothing":                   {"nothing", "", ended, "nothing", gone},
		"nothing, and a new choice": {"nothing", "small", ended, "nothing", gone},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "big", func(t *testing.T, b *buyer) {
				b.hasNoted(one.noted)
				b.itIs(marchThe(31, 23, 50))
				presses := func() got { return b.keeps(ada) }
				if one.chooses != "" {
					_, form, _ := b.offered(ada, one.chooses)
					presses = func() got { return b.sends(ada, one.chooses, form) }
				}
				mended := b.stripe.Breaks("* *", stripetest.Away)
				defer mended()
				b.reads("design E7", presses(), stillAsked)
				b.goes(time.Until(aprilThe(1, 12, 0)))
				mended()
				b.hearsAll()
				b.lastsUntilDone()
				b.is("PAY-AC14 Stripe has", b.stripeHas(), one.stripe)
				b.itIs(b.now().Add(day))
				for _, who := range []string{ada, mia} {
					b.hasOneLetter("PAY-R16", who, "Your plan could not be kept",
						"zz-name 0 chose before April 1 to go on with a plan. We could not reach our payment provider in time, so "+one.is+" You can choose a plan again on the page of your plan.",
						"See your plan", "https://forms.example/o/"+b.ids[0]+"/admin/plan")
				}
				b.hasOneLetter("PAY-R16", runner, "A plan was not kept in time", b.ids[0], "April 1",
					"Stripe could not be reached before the month turned there. What had been noted before has begun, though an owner had chosen to go on. "+one.runner)
				if got := strings.Contains(strings.Join(b.lettersTo(runner), ""), "has ended"); got != (one.stripe == "nothing") {
					t.Errorf("PAY-AC25 whoever runs the service is told that the plan has ended: %v", got)
				}
				b.is("PAY-AC14 left to be done is", b.changing().Kind, "")
			})
		})
	}
}
