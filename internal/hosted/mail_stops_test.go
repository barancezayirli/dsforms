package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// An email to a waitlist when the emails of the month are used up on its way: it waits where it
// is, and goes on by itself (T19 of phase 3, PAY-AC19, design E15). The driver is in
// background_test.go and mail_count_test.go.

// TestAnEmailToAWaitlistStopsAtTheLastEmailAndGoesOn: ten people and four emails. The service
// stops and starts again between them, and nobody opens the organization. The other six have it
// when there are more emails, or when the next month begins, and nobody has it twice.
func TestAnEmailToAWaitlistStopsAtTheLastEmailAndGoesOn(t *testing.T) { // PAY-AC19, PAY-R18, PAY-D8
	t.Parallel()
	const people, left = 10, 4
	april := time.Date(2027, time.April, 1, 0, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		more func(f *folder)
		by   func(f *folder) time.Time // when the rest have it
		used int                       // then, in the month of then
	}{
		"an extra":       {func(f *folder) { f.paysFor(0, 50) }, func(f *folder) time.Time { return f.now().Add(3 * time.Minute) }, 20 + people},
		"the next month": {func(*folder) {}, func(*folder) time.Time { return april.Add(3 * time.Minute) }, people - left},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			byTheClock(t, 1, func(t *testing.T, f *folder) {
				support.Passes(time.Until(april.Add(-4 * time.Hour)))
				f.emailsInThePlan(20 + left)
				f.usedUp(0, 20)
				f.writes(0, people)
				f.due(f.now(), 0)
				r := f.starts(setup{clock: time.Now, atOnce: 1})
				r.Start()
				support.Passes(time.Hour)
				if got := f.emailsOut(); len(got) != left {
					t.Errorf("PAY-AC19 with %d emails left there went out %d: %q", left, len(got), got)
				}
				f.is("PAY-AC19 waiting with no try counted are", f.waitsUntried(0), fmt.Sprint(people-left))
				f.is("PAY-AC19 noted as having some to send is", f.noted(), "0")
				r.stops()

				r = f.starts(setup{clock: time.Now, atOnce: 1})
				r.Start()
				support.Passes(time.Hour)
				if got := len(f.emailsOut()); got != left {
					t.Errorf("PAY-AC19 after a stop and a start there went out %d in all, want still %d", got, left)
				}
				f.countsEmails("PAY-AC19 while it waits", 0, 20+left)

				tc.more(f)
				at := tc.by(f)
				if early := at.Add(-4 * time.Minute); early.After(f.now()) {
					support.Passes(time.Until(early))
					if got := len(f.emailsOut()); got != left {
						t.Errorf("PAY-AC19 before there were more emails there went out %d, want still %d", got, left)
					}
				}
				support.Passes(time.Until(at))
				f.hasTold("PAY-AC19 minutes after there are more", newsOf(0, people)...)
				f.countsEmails("PAY-AC19 then", 0, tc.used)
				f.is("PAY-AC19 then noted is", f.noted(), "")
				r.stops()
			})
		})
	}
}

// TestAnEmailToAWaitlistThatIsRefusedLeavesItsPlaceToAnother: the mail server takes none for the
// person whose turn is first, which is given up after its tries. The four that are left go to four others.
func TestAnEmailToAWaitlistThatIsRefusedLeavesItsPlaceToAnother(t *testing.T) { // PAY-AC18, PAY-AC19, design E15
	t.Parallel()
	byTheClock(t, 1, func(t *testing.T, f *folder) {
		f.hasEmails(0, 4)
		f.writes(0, 10)
		f.due(f.now(), 0)
		refused, tries := "", 0
		f.answersInTurn(func(line string) error {
			if refused == "" {
				refused = line
			}
			if line != refused {
				return nil
			}
			tries++
			return errors.New("550 5.1.1 unknown")
		})
		r := f.starts(setup{clock: time.Now, atOnce: 1})
		r.Start()
		support.Passes(time.Hour)
		if tries == 0 {
			t.Fatal("none was refused, so this tests nothing")
		}
		got := f.emailsOut()
		if len(got) != 4 || slices.Contains(got, refused) {
			t.Errorf("PAY-AC19 with four emails and one address that is refused there went out %q", got)
		}
		f.countsEmails("PAY-AC18 with one refused", 0, 4)
		r.stops()
	})
}

// TestWhoeverIsOutOfEmailsHoldsUpNoOther: many have an email to a waitlist and none left, as many
// as may be open for that and more. Another's goes out all the same.
func TestWhoeverIsOutOfEmailsHoldsUpNoOther(t *testing.T) { // PAY-AC19, PAY-R18
	t.Parallel()
	const without, open = 8, 6
	byTheClock(t, without+1, func(t *testing.T, f *folder) {
		for n := range without {
			f.hasEmails(n, 1)
			f.writes(n, 2)
			f.due(f.now().Add(-time.Hour), n)
		}
		f.writes(without, 2)
		f.due(f.now(), without)
		r := f.starts(setup{clock: time.Now, open: open, atOnce: 1})
		r.Start()
		support.Passes(5 * time.Minute)
		for n := range without + 1 {
			want := 1
			if n == without {
				want = 2
			}
			if got := strings.Count(strings.Join(f.emailsOut(), "\n"), fmt.Sprintf("@%d.example.org", n)); got != want {
				t.Errorf("PAY-AC19 after five minutes %d emails of organization %d went out, want %d", got, n, want)
			}
		}
		r.stops()
	})
}

// TestTheExtraEndsWhileAnEmailGoesOut to a waitlist: from then on the plan's number holds, which
// is used. Nobody gets it beyond that, and it waits like any other.
func TestTheExtraEndsWhileAnEmailGoesOut(t *testing.T) { // PAY-AC19, PAY-R17
	t.Parallel()
	byTheClock(t, 1, func(t *testing.T, f *folder) {
		f.emailsInThePlan(1)
		f.paysFor(0, 50)
		f.writes(0, 5)
		f.due(f.now(), 0)
		out := 0
		f.answersInTurn(func(string) error {
			if out++; out == 2 {
				f.sql(-1, "DELETE FROM subscription_extras")
			}
			return nil
		})
		r := f.starts(setup{clock: time.Now, atOnce: 1})
		r.Start()
		support.Passes(time.Hour)
		if got := f.emailsOut(); len(got) != 2 {
			t.Errorf("PAY-AC19 the extra ended with the second email, and there went out %q", got)
		}
		f.is("PAY-AC19 waiting with no try counted are", f.waitsUntried(0), "3")
		r.LookAtChanges(context.Background())
		support.Passes(time.Hour)
		if got := len(f.emailsOut()); got != 2 {
			t.Errorf("PAY-AC19 two hours after the extra ended there went out %d", got)
		}
		r.stops()
	})
}
