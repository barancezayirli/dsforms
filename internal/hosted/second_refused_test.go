package hosted_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Two subscriptions are to be ended beside the one that stands, and one of them has trouble (T31, M10).
// It holds up neither the other nor the one that stands. What is expected comes from PAY-AC32, PAY-AC37
// and PAY-R14, and the design's E6 and E18.

// secondTrouble is what Stripe does about the one with an open bill.
var secondTrouble = map[string]struct {
	at      func(subscription string) string
	how     stripetest.Trouble
	status  string // of that one, as long as it lasts
	forGood bool
}{
	"its bill is never closed":         {func(string) string { return toClose }, stripetest.Refuses, "canceled", true},
	"its bill can't be closed for now": {func(string) string { return toClose }, stripetest.Away, "canceled", false},
	"it can't be ended for now":        {func(id string) string { return "DELETE /v1/subscriptions/" + id }, stripetest.Away, "active past_due", false},
}

// TestOneSecondSubscriptionHoldsUpNoOther, in the night after Stripe ends something again, and as the
// organization is deleted. What was paid for each goes back, and whoever runs the service is told of
// each, and of a bill that stays open, once.
func TestOneSecondSubscriptionHoldsUpNoOther(t *testing.T) { // PAY-R14, PAY-R16, PAY-AC32, PAY-AC37, design E6, E18, T31 M10
	t.Parallel()
	for name, trouble := range secondTrouble {
		for _, deleted := range []bool{false, true} {
			for owes := range 2 { // which of the two was found with it
				t.Run(fmt.Sprintf("%s, deleted %v, it is number %d", name, deleted, owes), func(t *testing.T) {
					t.Parallel()
					s, r := opensAt(t, 2, march)
					customer, first := s.buys(0, "small")
					s.hears(r)
					r.catchesUp()
					s.at(march.Add(time.Hour))
					ends := s.stripe.Breaks("DELETE *", stripetest.Away)
					payers, seconds := make([]string, 2), make([]string, 2)
					for i, short := range []string{"big", "mail"} {
						payers[i], seconds[i] = s.buys(0, short)
					}
					s.paysWith(payers[owes], stripetest.Refused)
					s.hears(r)
					r.catchesUp()
					s.at(noonOfApril)
					s.hears(r)
					r.catchesUp()
					s.by(func(m *service.Main) error {
						noted, err := m.Seconds()
						if open := s.invoices(payers[owes], "open"); len(noted) != 2 || len(open) != 1 {
							t.Fatalf("noted are %+v, and %d bills are open, want two and one, or this tests nothing", noted, len(open))
						}
						return err
					})
					mended := s.stripe.Breaks(trouble.at(seconds[owes]), trouble.how)
					stands := "active"
					if deleted {
						stands = "canceled"
						s.cancels(first) // and the answer is lost
						s.by(func(m *service.Main) error {
							is, err := m.Standing(s.ids[0])
							if err != nil {
								return err
							}
							return m.KeepPaidChange(s.ids[0], service.PaidChange{Key: "zz-cancel", Kind: service.ChangeLess, After: []pay.Price{}, Held: is.Prices, Turn: is.PaidUntil, Subscription: first})
						})
						ends()
						s.at(s.now().Add(time.Minute))
						s.must(r.deletes(0))
						r.settled()
					} else {
						ends()
						s.sleeps(r)
						s.is("PAY-AC32 it has", s.gets(0), onSmall)
					}
					s.is("T31 M10 in one go the one that stands is", s.status(first), stands)
					s.is("T31 M10 in one go the other one is", s.status(seconds[1-owes]), "canceled")
					if is := s.status(seconds[owes]); !strings.Contains(trouble.status, is) {
						t.Errorf("T31 M10 the one with trouble is %s, want %s", is, trouble.status)
					}
					if !trouble.forGood {
						s.sleeps(r)
						mended()
					}
					for range 3 {
						s.sleeps(r)
					}
					bills := 0
					if trouble.forGood {
						bills = 1
					}
					said := ""
					for _, when := range []string{"nights later", "after another start"} {
						s.is("PAY-AC32 "+when+" the first one is", s.status(first), stands)
						s.is("PAY-AC32 "+when+" of the one that stood there are", s.money(customer), "2 taken, 0 back")
						s.is("PAY-AC32 "+when+" of the other one there are", s.money(payers[1-owes]), "2 taken, 2 back")
						s.is("PAY-AC32 "+when+" of the one with trouble there are", s.money(payers[owes]), "1 taken, 1 back")
						s.is("PAY-AC32 "+when+" it is", s.status(seconds[owes]), "canceled")
						if n := len(s.invoices(payers[owes], "open")); n != bills {
							t.Errorf("PAY-R14 %s %d bills are open, want %d", when, n, bills)
						}
						told, open := 0, 0
						for _, one := range s.written() {
							if strings.Contains(one, "A second subscription was ended") {
								told++
							}
							if strings.Contains(one, "open invoice") {
								open++
							}
						}
						s.is("PAY-R16 "+when+" the emails that tell of a second one, and of an open bill, are", fmt.Sprint(told, open), fmt.Sprint(2, bills))
						if all := strings.Join(s.written(), "\n"); said == "" {
							said = all
						} else if all != said {
							t.Errorf("PAY-R16 %s whoever runs the service has more to read:\n%s", when, all)
						}
						r.stops()
						r = s.opens()
						s.sleeps(r)
					}
				})
			}
		}
	}
}

// TestASecondSubscriptionOfAnotherOrganizationByNowIsLeftAlone: it was noted beside the one that stands
// and couldn't be ended. Then somebody at Stripe gave it to another organization, which stands on it.
func TestASecondSubscriptionOfAnotherOrganizationByNowIsLeftAlone(t *testing.T) { // PAY-R14, PAY-AC32, PAY-AC37, design E6, E18, T31 Q1
	t.Parallel()
	for _, deleted := range []bool{false, true} {
		t.Run(fmt.Sprint("the first one is deleted ", deleted), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 2, march)
			_, first := s.buys(0, "small")
			s.hears(r)
			r.catchesUp()
			s.at(march.Add(time.Hour))
			ends := s.stripe.Breaks("DELETE *", stripetest.Away)
			payer, second := s.buys(0, "big")
			s.hears(r)
			r.catchesUp()
			noted := func() (n int) {
				s.by(func(m *service.Main) error {
					all, err := m.Seconds()
					n = len(all)
					return err
				})
				return n
			}
			if noted() != 1 {
				t.Fatal("the second one isn't noted, so this tests nothing")
			}
			s.stripe.Does("POST", "subscriptions/"+second, "metadata[organization]", s.ids[1])
			s.customerIs(1, payer)
			s.unheard() // or the first one is looked at before it is deleted
			s.must(s.lookedAt(r, 1))
			s.is("PAY-R14 the other organization has", s.gets(1), onBig)
			stands := "active"
			if deleted {
				stands = "canceled"
				s.cancels(first) // and the answer is lost
				s.by(func(m *service.Main) error {
					is, err := m.Standing(s.ids[0])
					if err != nil {
						return err
					}
					return m.KeepPaidChange(s.ids[0], service.PaidChange{Key: "zz-cancel", Kind: service.ChangeLess, After: []pay.Price{}, Held: is.Prices, Turn: is.PaidUntil, Subscription: first})
				})
				ends()
				s.at(s.now().Add(time.Minute))
				s.must(r.deletes(0))
				r.settled()
			} else {
				ends()
			}
			for range 3 {
				s.sleeps(r)
			}
			s.is("T31 Q1 the first one is", s.status(first), stands)
			s.is("T31 Q1 the one of the other organization is", s.status(second), "active")
			s.is("T31 Q1 of the other organization there are", s.money(payer), "1 taken, 0 back")
			s.is("PAY-R14 nights later the other organization has", s.gets(1), onBig)
			if n := noted(); n != 0 {
				t.Errorf("T31 Q1 %d are still noted, want none", n)
			}
			for _, one := range s.written() {
				if strings.Contains(one, "was ended") {
					t.Errorf("T31 Q1 nothing was ended for it, and whoever runs the service reads:\n%s", one)
				}
			}
		})
	}
}
