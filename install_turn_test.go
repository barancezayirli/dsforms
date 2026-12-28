package main

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestSlow_AnInstallLivesThroughTheTurnOfAMonth: it runs from the evening of the last day to the
// 2nd, hour by hour by a clock of the test, with both settings of Stripe and without them. Its own
// work is done by that clock: what is held for 30 days on the 1st goes that day. Stripe is never
// asked, in the log is no word of it, no table comes, the addresses of paying are none, and a
// message of a visitor is taken and told of. The service, the same program over the same hours,
// asks Stripe in the night between.
func TestSlow_AnInstallLivesThroughTheTurnOfAMonth(t *testing.T) { // PAY-AC42, PAY-R24, design §2
	t.Parallel()
	stripe, _ := aStripe(t)
	stripe.Serve()
	asked := len(stripe.Asked())
	lives := &build{name: "on-a-held-clock", clocked: true, set: map[string]string{"stripeAt": stripe.URL}}
	settings := []string{"STRIPE_KEY=" + stripetest.Key, "STRIPE_WEBHOOK_SECRET=" + stripetest.Secret}
	paying := addressesOnlyTheServiceHas(t)
	today := time.Now().UTC()
	evening := time.Date(today.Year(), today.Month()+2, 1, 0, 0, 0, 0, time.UTC).Add(-2 * time.Hour)
	const hours = 28

	old, before, after := upgraded(t)
	moveDates(t, before, time.Until(evening).Truncate(time.Second))
	db := openOld(t, before)
	signsIn(t, db)
	due, kept := old.ID["held 29 days"], old.ID["held by word"]
	for id, held := range map[string]time.Time{due: evening.Add(12*time.Hour - 30*24*time.Hour), kept: evening.Add(3*24*time.Hour - 30*24*time.Hour)} {
		if _, err := db.Exec("UPDATE submissions SET held_at = ? WHERE id = ?", held.Format(time.DateTime), id); err != nil {
			t.Fatal(err)
		}
	}
	inOneFile(t, db)
	tables := allRows(t, after)

	t.Run("installs", func(t *testing.T) {
		for what, set := range map[string][]string{"without the settings": nil, "with both settings": settings} {
			t.Run(what, func(t *testing.T) {
				t.Parallel()
				p := newProgram(t, lives.path(t))
				box := postbox.Open(t)
				as := asOwned(t, box)
				clock, setting := clockAt(t, evening)
				p.env, p.last = as.env, append(append(as.last, set...), setting)
				if err := os.WriteFile(p.data(oldData), []byte(contentOf(t, before)), 0o600); err != nil {
					t.Fatal(err)
				}
				addr := p.startOld(t, old)
				v, is := signedInAt(t, addr), openRead(t, p.data(oldData))
				holds := func(id string) string {
					return value(t, is, "SELECT count(*) FROM submissions WHERE id = ?", id)
				}
				for hour := 1; hour <= hours; hour++ {
					if hour == 24 && holds(due) != "1" {
						t.Error("PAY-AC42 what is held for 30 days on the 1st went before the work of that day")
					}
					clock.passes(t, time.Hour)
					if a := v.get("/admin"); a.status != http.StatusOK {
						t.Fatalf("PAY-AC42 at %v the first page answers %d, to %q", clock.at, a.status, a.to)
					}
				}
				if err := support.Until("what was held for 30 days on the 1st to be deleted", func() (bool, string, error) {
					return holds(due) == "0", "it is still there", nil
				}); err != nil {
					t.Errorf("PAY-AC42 %v", err)
				}
				if holds(kept) != "1" {
					t.Error("PAY-AC42 what is held for 30 days on the 3rd is gone on the 2nd")
				}
				told := len(box.Got())
				if a := v.post("/f/"+old.ID["careers"], url.Values{"email": {"mia@example.com"}, "message": {"A question about the garden"}}); a.status >= 400 {
					t.Errorf("PAY-AC42 on the 2nd a message of a visitor is answered %d", a.status)
				}
				got := box.Wait(t, told+1)
				if mail := string(got[len(got)-1].Raw); !strings.Contains(mail, "garden") {
					t.Errorf("PAY-AC42 the email about it is\n%s", mail)
				}
				noneAnswer(t, "on the 2nd an install "+what, v, paying)
				saysNothingOfStripe(t, "an install "+what, p.logged())
				for table := range allRows(t, p.data(oldData)) {
					if _, was := tables[table]; !was {
						t.Errorf("PAY-AC42 on the 2nd there is a table %s", table)
					}
				}
			})
		}
	})
	if n := stripe.Asked()[asked:]; len(n) != 0 {
		t.Errorf("PAY-AC42 an install asked Stripe %d times, first %+v", len(n), n[0])
	}

	p := newProgram(t, lives.path(t))
	clock, setting := clockAt(t, evening)
	p.last = append(append(p.hosting(), settings...), setting)
	p.start(t)
	beside, err := service.Open(p.data())
	if err != nil {
		t.Fatal(err)
	}
	defer beside.Close()
	asks := func(what string, more int, since time.Time) {
		t.Helper()
		if err := support.Until(what, func() (bool, string, error) {
			plans, _, err := beside.OnSale()
			if err != nil {
				return false, "", err
			}
			round, err := beside.LastRound()
			n := len(stripe.Asked())
			return n > more && len(plans) > 0 && !round.Before(since), fmt.Sprintf("asked %d times, the last round at %v", n, round), err
		}); err != nil {
			t.Fatalf("so nothing here shows that an install doesn't ask: %v\n%s", err, p.logged())
		}
	}
	asks("the service to have looked at Stripe at its start", asked, evening)
	began := len(stripe.Asked())
	for range hours {
		clock.passes(t, time.Hour)
	}
	asks("the service to have asked Stripe in the night of the 1st", began, evening.Add(2*time.Hour))
}
