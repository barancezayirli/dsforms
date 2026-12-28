package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The emails of a month are a number, and each one about a message or to a waitlist is counted
// before it is sent (T19 of phase 3). The driver is in background_test.go. What is expected comes
// from planning/specs/payments.md, planning/designs/phase-3-payments.md (E14 to E16) and the
// epic's T19. Every number of a plan is made up.

// hasEmails is how many emails a month organization n has from now on, by an exception, and more
// messages than any of these tests sends.
func (f *folder) hasEmails(n, emails int) {
	f.t.Helper()
	f.excepts(n, plan.Change{Messages: number(99), Emails: &emails})
}

// emailsInThePlan is the same by the plan of all of them.
func (f *folder) emailsInThePlan(emails int) {
	f.t.Helper()
	f.by(func(m *service.Main) error {
		_, err := m.SetPlan("theirs", service.PlanChange{Change: plan.Change{Messages: number(99), Emails: &emails}})
		return err
	})
}

// paysFor has organization n pay for so many emails beside its plan.
func (f *folder) paysFor(n, emails int) {
	f.t.Helper()
	f.by(func(m *service.Main) error {
		return support.HasExtra(m.DB(), f.ids[n], "email", plan.Extra{Emails: emails}, time.Time{})
	})
}

// usedUp has so many emails of organization n counted, as if they had gone out before.
func (f *folder) usedUp(n, emails int) {
	f.t.Helper()
	f.by(func(m *service.Main) error {
		for range emails {
			if _, ok, err := m.TakeEmail(f.ids[n]); err != nil || !ok {
				return errors.Join(err, fmt.Errorf("an email was left: %v", ok))
			}
		}
		return nil
	})
}

// countsEmails fails unless so many emails of this month are counted.
func (f *folder) countsEmails(what string, n, want int) {
	f.t.Helper()
	f.by(func(m *service.Main) error {
		got, err := m.EmailsUsed(f.ids[n])
		if err == nil && got != want {
			f.t.Errorf("%s: counted are %d emails, want %d", what, got, want)
		}
		return err
	})
}

// emailsOut is every email that went to somebody for an organization, in the order in which they
// went out: no chat, and no email of the service itself.
func (f *folder) emailsOut() (all []string) {
	for _, line := range f.asTold() {
		if strings.HasPrefix(line, "email ") {
			all = append(all, line)
		}
	}
	return all
}

// writesIn and signsUp are a message and a sign-up of organization n, with all that follows.
func (r *running) writesIn(n int, words string) {
	r.t.Helper()
	r.meets(n, fmt.Sprint("/f/f", n), url.Values{"message": {words}})
}

func (r *running) signsUp(n int, name string) {
	r.t.Helper()
	r.meets(n, fmt.Sprint("/w/w", n), url.Values{"email": {name + "@example.org"}})
}

// TestAnExtraSendsWhatComesFromThenOn: what came before it is in the inbox, and is not emailed
// afterwards, by no look and by no night.
func TestAnExtraSendsWhatComesFromThenOn(t *testing.T) { // PAY-AC17, PAY-D9
	t.Parallel()
	byTheClock(t, 2, func(t *testing.T, f *folder) {
		f.emailsInThePlan(0)
		r := f.starts(setup{polls: time.Hour})
		r.writesIn(0, "zz-before")
		r.signsUp(0, "zz-before")
		support.Passes(time.Hour)
		f.is("PAY-AC17 before the extra there went out", f.went(), "0 emails of messages, 1 to a chat, 0 confirmations, 0 of the waitlist")
		f.paysFor(0, 100)
		r.LookAtChanges(context.Background())
		r.SendMail(context.Background())
		support.Passes(day)
		r.Round(context.Background())
		support.Passes(time.Hour)
		f.is("PAY-D9 of what came before the extra there went out", f.went(), "0 emails of messages, 1 to a chat, 0 confirmations, 0 of the waitlist")
		r.writesIn(0, "zz-after")
		r.signsUp(0, "zz-after")
		r.writesIn(1, "zz-of another without one")
		support.Passes(time.Hour)
		f.is("PAY-AC17 after it there went out", f.went(), "1 emails of messages, 3 to a chat, 1 confirmations, 0 of the waitlist")
		f.countsEmails("PAY-AC17 of the one who pays", 0, 2)
		f.countsEmails("PAY-AC17 of the other", 1, 0)
		r.stops()
	})
}

// TestTheMessageAfterTheLastEmail is in the inbox and told to the chat, and never emailed: not
// when there are more, and not in the next month. So is a sign-up.
func TestTheMessageAfterTheLastEmail(t *testing.T) { // PAY-AC18, PAY-R18, PAY-D9, design E15
	t.Parallel()
	april := time.Date(2027, time.April, 1, 3, 30, 0, 0, time.UTC)
	byTheClock(t, 1, func(t *testing.T, f *folder) {
		support.Passes(time.Until(april.Add(-2 * day)))
		f.hasEmails(0, 3)
		f.usedUp(0, 2)
		r := f.starts(setup{polls: time.Hour})
		for _, words := range []string{"zz-last", "zz-over"} {
			r.writesIn(0, words)
			support.Passes(time.Minute)
		}
		r.signsUp(0, "zz-over")
		support.Passes(time.Hour)
		const went = "1 emails of messages, 2 to a chat, 0 confirmations, 0 of the waitlist"
		f.is("PAY-AC18 with one email left there went out", f.went(), went)
		f.is("PAY-AC18 the email was about", f.list(0, "SELECT data ->> 'message' FROM submissions WHERE id = ?", idOf(f.emailsOut())), "zz-last")
		f.is("PAY-AC18 in the inbox are", f.list(0, "SELECT data ->> 'message' FROM submissions WHERE is_held = 0 ORDER BY 1"), "zz-last, zz-over")
		f.is("PAY-AC18 on the list are", f.list(0, "SELECT count(*) FROM waitlist_entries WHERE waits_until = ''"), "1")
		f.countsEmails("PAY-AC18 with all used", 0, 3)

		f.hasEmails(0, 50)
		r.LookAtChanges(context.Background())
		support.Passes(day)
		r.Round(context.Background())
		support.Passes(time.Hour)
		f.is("PAY-D9 with more emails there went out", f.went(), went)
		support.Passes(time.Until(april))
		r.Round(context.Background())
		support.Passes(time.Hour)
		f.is("PAY-D9 in the new month there went out", f.went(), went)
		f.countsEmails("PAY-D8 in the new month", 0, 0)
		r.stops()
	})
}

// idOf is the message that the one email there is was about.
func idOf(emails []string) string {
	if len(emails) != 1 {
		return ""
	}
	return emails[0][strings.LastIndex(emails[0], " ")+1:]
}

// TestTheLastEmailIsSentOnceWhoeverAsks: a message, a sign-up and an email to a waitlist ask
// for it at the same moment.
func TestTheLastEmailIsSentOnceWhoeverAsks(t *testing.T) { // PAY-AC18, PAY-R17
	t.Parallel()
	for left := range 3 {
		t.Run(fmt.Sprint(left, " left"), func(t *testing.T) {
			t.Parallel()
			for range 5 {
				f := newFolder(t, 1)
				f.hasEmails(0, 4+left)
				f.usedUp(0, 4)
				f.writes(0, 2)
				f.due(f.now(), 0)
				r := f.starts(setup{})
				var all sync.WaitGroup
				all.Go(func() { r.writesIn(0, "zz-new") })
				all.Go(func() { r.signsUp(0, "zz-new") })
				all.Go(func() { r.SendMail(context.Background()) })
				all.Wait()
				if err := support.Until(fmt.Sprintf("%d emails", left), func() (bool, string, error) {
					got := len(f.emailsOut())
					return got >= left, fmt.Sprint(got), nil
				}); err != nil {
					t.Error(err)
				}
				r.stops() // which waits for whatever is on its way
				if got := f.emailsOut(); len(got) != left {
					t.Errorf("PAY-AC18 with %d emails left there went out %q", left, got)
				}
				f.countsEmails("PAY-AC18 then", 0, 4+left)
			}
		})
	}
}

// TestOnlyWhatWasSurelyNotSentIsGivenBack: the mail server refuses an email, takes one and never
// says so, or is cut off by a stop. The first and the last count nothing and can be tried again.
func TestOnlyWhatWasSurelyNotSentIsGivenBack(t *testing.T) { // PAY-AC18, design E15
	t.Parallel()
	ways := map[string]func(r *running){
		"a message":  func(r *running) { r.writesIn(0, "zz-new") },
		"a sign-up":  func(r *running) { r.signsUp(0, "zz-new") },
		"a waitlist": func(r *running) { r.SendMail(context.Background()) },
	}
	for way, does := range ways {
		for name, tc := range map[string]struct {
			says    error
			counted bool
		}{
			"refused":                          {errors.New("451 later"), false},
			"never confirmed":                  {unsure{}, true},
			"cut off by a stop":                {fmt.Errorf("send mail: %w", context.Canceled), false},
			"cut off after it was handed over": {errors.Join(context.Canceled, unsure{}), true},
		} {
			t.Run(way+", "+name, func(t *testing.T) {
				t.Parallel()
				byTheClock(t, 1, func(t *testing.T, f *folder) {
					f.hasEmails(0, 1)
					if way == "a waitlist" {
						f.writes(0, 1)
						f.due(f.now(), 0)
					}
					handed := 0
					f.answersInTurn(func(line string) error {
						if !strings.HasPrefix(line, "email ") {
							return nil
						}
						if handed++; handed == 1 {
							return tc.says
						}
						return nil
					})
					r := f.starts(setup{polls: 100 * day}) // it tries again when it is told to
					does(r)
					support.Passes(time.Minute)
					if handed == 0 {
						t.Fatal("no email was handed over, so this tests nothing")
					}
					sent := len(f.emailsOut())
					want := sent
					if tc.counted {
						want++
					}
					f.countsEmails("PAY-AC18 soon after", 0, want)

					// The place that was given back is there for the next.
					r.stops()
					r = f.starts(setup{polls: time.Minute})
					r.writesIn(0, "zz-next")
					support.Passes(time.Hour)
					if tc.counted && handed != 1 {
						t.Errorf("PAY-AC18 of one email that may have arrived %d were handed over", handed)
					}
					if !tc.counted && len(f.emailsOut()) != 1 {
						t.Errorf("PAY-AC18 after one that surely was not sent there went out %q, want one", f.emailsOut())
					}
					f.countsEmails("PAY-AC18 in the end", 0, 1)
					r.stops()
				})
			})
		}
	}
}

// TestWhereNobodyMayBeToldNoEmailIsCounted: the address of the form is a stranger's who said no
// yes, or names nobody; and one address has its confirmations of the day.
func TestWhereNobodyMayBeToldNoEmailIsCounted(t *testing.T) { // PAY-R17, design E15
	t.Parallel()
	byTheClock(t, 1, func(t *testing.T, f *folder) {
		f.hasEmails(0, 50)
		f.sql(0, "UPDATE forms SET email_to = 'zz-stranger@elsewhere.example'")
		r := f.starts(setup{})
		r.writesIn(0, "zz-new")
		support.Passes(time.Minute)
		f.countsEmails("PAY-R17 of a message to a stranger", 0, 0)

		f.sql(0, "UPDATE forms SET email_to = ''")
		r.writesIn(0, "zz-newer")
		support.Passes(time.Minute)
		f.countsEmails("PAY-R17 of a message to nobody", 0, 0)

		sent := 0
		for range 9 { // the same address signs up, and is taken off the list again
			r.signsUp(0, "zz-again")
			support.Passes(time.Second)
			f.sql(0, "DELETE FROM waitlist_entries")
		}
		sent = len(f.emailsOut())
		if sent == 0 || sent == 9 {
			t.Fatalf("one address had %d confirmations of 9 sign-ups in a day, so this tests nothing", sent)
		}
		f.countsEmails("PAY-R17 of 9 sign-ups with one address", 0, sent)
		r.stops()
	})
}

// TestAnEmailCountsInTheMonthInWhichItGoesOut: it could not be said in the last minute of March
// whether one is left. April begins with its full number, whatever March left.
func TestAnEmailCountsInTheMonthInWhichItGoesOut(t *testing.T) { // PAY-AC18, PAY-D8
	t.Parallel()
	for _, used := range []int{0, 1} { // of the two that March has
		t.Run(fmt.Sprint(used, " used"), func(t *testing.T) {
			t.Parallel()
			byTheClock(t, 1, func(t *testing.T, f *folder) {
				support.Passes(time.Until(time.Date(2027, time.March, 31, 23, 59, 0, 0, time.UTC)))
				f.hasEmails(0, 2)
				f.usedUp(0, used)
				r := f.starts(setup{})
				f.sql(-1, "ALTER TABLE emails_used RENAME TO away")
				r.writesIn(0, "zz-late")
				support.Passes(30 * time.Second)
				f.sql(-1, "ALTER TABLE away RENAME TO emails_used")
				f.is("design E16 in March there went out", fmt.Sprint(len(f.emailsOut())), "0")
				f.countsEmails("PAY-AC18 in March", 0, used)

				support.Passes(time.Until(time.Date(2027, time.April, 1, 0, 1, 0, 0, time.UTC)))
				f.countsEmails("PAY-D8 as April begins", 0, 0)
				r.Round(context.Background())
				support.Passes(time.Minute)
				f.is("PAY-AC18 in April there went out", fmt.Sprint(len(f.emailsOut())), "1")
				f.countsEmails("PAY-AC18 in April", 0, 1)
				for range 3 {
					r.writesIn(0, "zz-april")
					support.Passes(time.Minute)
				}
				f.is("PAY-D8 of April there went out in all", fmt.Sprint(len(f.emailsOut())), "2")
				f.countsEmails("PAY-D8 of April", 0, 2)
				r.stops()
			})
		})
	}
}

// TestWhicheverQuestionFailsAnEmailGoesOnce and is counted once: one of the questions on the main
// database is refused, each in its turn, while a message is told of. A later night sends what
// was not sent.
func TestWhicheverQuestionFailsAnEmailGoesOnce(t *testing.T) { // PAY-AC18, design E16
	t.Parallel()
	of := newFolder(t, 1)
	of.sql(0, "UPDATE forms SET webhook_url = ''") // the email alone
	of.hasEmails(0, 5)
	const atOnce = 8 // questions, side by side
	var refused atomic.Int32
	ran := support.WhenAllRan(t, atOnce, func() {
		if n := refused.Load(); n < 5 {
			t.Errorf("%d questions were refused, so this tests little", n)
		}
	})
	for part := range atOnce {
		t.Run(fmt.Sprint("part ", part+1), func(t *testing.T) {
			t.Parallel()
			ran()
			for at := part + 1; ; at += atOnce {
				f := of.copied(t)
				r := f.starts(setup{ends: -1, still: true})
				var asked int
				r.must(r.orgs.Make(r.ids[0]))
				asked = r.asks[0].During(func(n int) bool { return n == at }, func() {
					r.writesIn(0, "zz-new")
					r.settled()
				})
				if asked < at {
					r.stops()
					break
				}
				refused.Add(1)
				r.nights(2)
				if got := f.emailsOut(); len(got) != 1 {
					t.Errorf("design E16 with question %d refused there went out %q, want one email", at, got)
				}
				f.countsEmails(fmt.Sprintf("design E16 with question %d refused", at), 0, 1)
				r.stops()
			}
		})
	}
}

// TestKilledBetweenCountingAndSending: whichever step it was, no email goes out beyond the number,
// and none that did is given back.
func TestKilledBetweenCountingAndSending(t *testing.T) { // PAY-AC18, PAY-AC19, design E15
	t.Parallel()
	const has, people = 3, 4
	f := newFolder(t, 1)
	f.sql(0, "UPDATE forms SET webhook_url = ''") // one notice at a time, so that it is known which
	f.hasEmails(0, has)
	f.writes(0, people)
	f.due(f.now(), 0)
	killedAtEach(t, f, func(r *running) {
		r.writesIn(0, "zz-new")
		r.settled()
		r.sends(has)
	}, func(t *testing.T, f *left) {
		r := f.starts(setup{})
		r.SendMail(context.Background())
		r.settled()
		r.nights(2)
		out := len(f.emailsOut())
		if out > has {
			t.Errorf("PAY-AC18 killed at step %d there went out %d emails of %d: %q", f.at, out, has, f.emailsOut())
		}
		var counted int
		f.by(func(m *service.Main) (err error) { counted, err = m.EmailsUsed(f.ids[0]); return err })
		if counted < out || counted > has {
			t.Errorf("PAY-AC18 killed at step %d there are %d emails counted, and %d went out of %d", f.at, counted, out, has)
		}
		times := map[string]int{}
		for _, line := range f.emailsOut() {
			if times[line]++; times[line] > 1 && strings.HasSuffix(line, " News") {
				t.Errorf("PAY-AC19 killed at step %d somebody has the email twice: %q", f.at, line)
			}
		}
	})
}
