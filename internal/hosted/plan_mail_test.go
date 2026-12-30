package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
	"github.com/go-chi/chi/v5"
)

// What a plan without emails sends, by every way there is, and an email to a waitlist that is
// on its way when they are switched off (T14 of phase 2, ORG-AC25, ORG-R16). Whether one may go
// out is decided in one place, right before each. The driver is in background_test.go, and the
// clock is synctest's.

// roomFor is the Limits of an organization with a number of messages that needs no plan to be
// read: so that a test can have the plan fail between taking one in and telling of it.
type roomFor struct {
	*hosted.Limits
	now func() time.Time
}

func (l roomFor) Allowance() store.Allowance { return store.Allow(l.now(), 99, 99, theirDays) }

// slowToOwe is the data of an organization that takes a while to note that an email stays owed.
type slowToOwe struct {
	*store.Store
	first func()
}

func (s slowToOwe) OweConfirmation(id string) error { s.first(); return s.Store.OweConfirmation(id) }

func (s slowToOwe) RunPutBack(id string, notBefore time.Time) error {
	s.first()
	return s.Store.RunPutBack(id, notBefore)
}

// saysMore is what sends the emails of an organization, with a word around each error.
type saysMore struct{ hosted.Outbox }

func (m saysMore) SendNotification(form store.Form, sub store.Submission) error {
	return around(m.Outbox.SendNotification(form, sub))
}

func (m saysMore) SendLetter(to, subject string, l letter.Letter) error {
	return around(m.Outbox.SendLetter(to, subject, l))
}

func around(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("the email: %w", err)
}

// meets sends a form as a page of organization n or a visitor of its site does: "/f/f0" is a
// message, "/w/w0" a sign-up, and "/picked" gives held messages back.
func (r *running) meets(n int, path string, form url.Values) {
	r.t.Helper()
	r.meetsWith(n, path, form, func(o *orgs.Org) handler.Limits {
		return roomFor{hosted.NewLimits(r.base, o.ID, o.Store, o.Work, r.now), r.now}
	})
}

// meetsWith is meets with these limits: r.Limits are those that the service gives its pages,
// which take a note of steps away too.
func (r *running) meetsWith(n int, path string, form url.Values, by func(*orgs.Org) handler.Limits) {
	r.t.Helper()
	r.must(r.orgs.Use(context.Background(), r.ids[n], func(o *orgs.Org) error {
		limits := by(o)
		mail, data := r.Mail(o.ID, emails{r.outside}), slowToOwe{o.Store, func() {}}
		if r.wraps {
			mail = saysMore{mail}
		}
		if r.owing != nil {
			data.first = r.owing
		}
		held := &handler.QuarantineHandler{Store: data, Notifier: mail, Webhook: chats{r.outside}, Work: o.Work, Limits: limits}
		held.Hosted = true
		// As the program has it (routes.go): one that knows each kind of step, or what a press does is left out by it while
		// the service's own does the same (nobody_does, no_server).
		does := handler.NewStepRunner(mail, chats{r.outside}, handler.Doing{Waitlists: handler.WaitlistDoer{Store: o.Store, Mail: mail, Site: "https://forms.example"}}, data, limits, o.Work, true)
		handler.SendsFreebies(does, mail, o.Store, "https://forms.example", true)
		held.Runner = does
		all := chi.NewRouter()
		all.Post("/f/{formID}", (&handler.SubmitHandler{Store: data, Notifier: mail, Webhook: chats{r.outside}, Work: o.Work, Limits: limits,
			Screener: screen.New(100), BaseURL: "https://forms.example"}).Handle)
		all.Post("/w/{waitlistID}", (&handler.WaitlistSubmitHandler{Store: data, Mailer: mail, Work: o.Work, Limits: limits, BaseURL: "https://forms.example"}).Handle)
		all.Post("/picked", held.Picked)
		read := &handler.AdminHandler{Store: data, Runner: does}
		read.Limits, read.Hosted = limits, true
		all.Post("/admin/forms/{formID}/submissions/{subID}/runs/{runID}/again", read.TryAgain)
		all.Post("/admin/submissions/{id}/tag", read.TagSubmission)
		all.Post("/admin/twenty/again", read.TryAllAgain)
		all.Post("/admin/forms/{id}/freebie/recipients/{message}/again", read.FreebieAgain)
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		all.ServeHTTP(w, req)
		if w.Code != http.StatusFound && w.Code != http.StatusSeeOther {
			return fmt.Errorf("%s is answered %d: %.200s", path, w.Code, w.Body)
		}
		return nil
	}))
}

// writesTo has organization n write to everyone on its list, as its page does.
func (r *running) writesTo(n int) {
	r.t.Helper()
	r.must(r.orgs.Use(context.Background(), r.ids[n], func(o *orgs.Org) error {
		return r.Queue(o.ID, func() error {
			_, err := o.Store.BroadcastToWaitlist(news(n), nil)
			return err
		})
	}))
}

// went counts what was told, by what it is about.
func (f *folder) went() string {
	var messages, chats, welcomes, news int
	for _, line := range f.asTold() {
		switch {
		case strings.HasPrefix(line, "chat "):
			chats++
		case strings.HasSuffix(line, " Welcome"):
			welcomes++
		case strings.HasSuffix(line, " News"):
			news++
		default:
			messages++
		}
	}
	return fmt.Sprintf("%d emails of messages, %d to a chat, %d confirmations, %d of the waitlist", messages, chats, welcomes, news)
}

// byTheClock does something in a folder whose clock goes on by itself, from the morning after a
// night that was done.
func byTheClock(t *testing.T, n int, do func(t *testing.T, f *folder)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		f := newFolder(t, n)
		f.from(night.Add(6 * time.Hour))
		f.by(func(m *service.Main) error { return m.RoundDone(f.now()) })
		do(t, f)
	})
}

// TestWhatAPlanWithoutEmailsSends, of one of each: a new message, one after "Not spam", one let
// in; a sign-up, one let in; and an email to the two on the waitlist. A chat is told of all
// three messages whatever the plan. What was left out is not sent when emails are back, but for
// the email to the waitlist.
func TestWhatAPlanWithoutEmailsSends(t *testing.T) { // ORG-AC25, ORG-R16
	t.Parallel()
	for name, tc := range map[string]struct {
		emails     int
		now, later string
	}{
		"with as many as go out": {7, "3 emails of messages, 3 to a chat, 2 confirmations, 2 of the waitlist", "3 emails of messages, 3 to a chat, 2 confirmations, 2 of the waitlist"},
		"without emails":         {0, "0 emails of messages, 3 to a chat, 0 confirmations, 0 of the waitlist", "0 emails of messages, 3 to a chat, 0 confirmations, 2 of the waitlist"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			byTheClock(t, 1, func(t *testing.T, f *folder) {
				f.comes(0, 0, f.now(), "m1", "s1")
				f.holds(0, f.now(), store.Allow(f.now(), 99, 99, theirDays), "h1")
				f.excepts(0, plan.Change{Messages: number(9), Emails: &tc.emails})
				r := f.starts(setup{})
				r.LookAtChanges(context.Background())
				r.meets(0, "/f/f0", url.Values{"message": {"zz-new"}})
				r.meets(0, "/w/w0", url.Values{"email": {"zz-new@example.org"}})
				r.meets(0, "/picked", url.Values{"do": {"restore"}, "ids": {"h1"}})
				r.writesTo(0)
				support.Passes(time.Hour)
				f.is("ORG-AC25 "+name+" there went out", f.went(), tc.now)
				r.Round(context.Background())
				support.Passes(time.Hour)
				f.is("ORG-AC25 "+name+", after the round, there went out", f.went(), tc.now)

				f.excepts(0, plan.Change{Messages: number(9)})
				r.LookAtChanges(context.Background())
				r.SendMail(context.Background())
				support.Passes(day)
				r.Round(context.Background())
				support.Passes(time.Hour)
				f.is("ORG-AC25 "+name+", with emails back, there went out", f.went(), tc.later)
				r.stops()
			})
		})
	}
}

// TestWhereThePlanCanNotBeReadAnEmailStaysOwed: nobody knows whether it may go out, so none
// does, and none is taken for sent or left out. Each goes once when the plan can be read, and
// the same holds for the count of what was sent, which has to be written too. It counts once.
func TestWhereThePlanCanNotBeReadAnEmailStaysOwed(t *testing.T) { // ORG-AC25, ORG-R16, PAY-AC18, design E16
	t.Parallel()
	broken := map[string]struct{ breaks, mends []string }{
		"a plan that can't be read":     {[]string{"ALTER TABLE exceptions RENAME TO away"}, []string{"ALTER TABLE away RENAME TO exceptions"}},
		"a count that can't be read":    {[]string{"ALTER TABLE emails_used RENAME TO away"}, []string{"ALTER TABLE away RENAME TO emails_used"}},
		"a count that can't be written": {refusesWrites("emails_used"), []string{"DROP TRIGGER zz_insert", "DROP TRIGGER zz_update"}},
	}
	for name, tc := range map[string]struct {
		does       func(r *running)
		now, later string
	}{
		"a new message": {func(r *running) { r.meets(0, "/f/f0", url.Values{"message": {"zz-new"}}) },
			"0 emails of messages, 1 to a chat, 0 confirmations, 0 of the waitlist", "1 emails of messages, 1 to a chat, 0 confirmations, 0 of the waitlist"},
		"one after \"Not spam\"": {func(r *running) { r.meets(0, "/picked", url.Values{"do": {"restore"}, "ids": {"h1"}}) },
			"0 emails of messages, 1 to a chat, 0 confirmations, 0 of the waitlist", "1 emails of messages, 1 to a chat, 0 confirmations, 0 of the waitlist"},
		"a sign-up": {func(r *running) { r.meets(0, "/w/w0", url.Values{"email": {"zz-new@example.org"}}) },
			"0 emails of messages, 0 to a chat, 0 confirmations, 0 of the waitlist", "0 emails of messages, 0 to a chat, 1 confirmations, 0 of the waitlist"},
		"an email to a waitlist": {func(r *running) { r.writesTo(0) },
			"0 emails of messages, 0 to a chat, 0 confirmations, 0 of the waitlist", "0 emails of messages, 0 to a chat, 0 confirmations, 1 of the waitlist"},
	} {
		for with, is := range broken {
			t.Run(name+", with "+with, func(t *testing.T) {
				t.Parallel()
				byTheClock(t, 1, func(t *testing.T, f *folder) {
					f.holds(0, f.now(), store.Allow(f.now(), 99, 99, theirDays), "h1")
					f.comes(0, 9, f.now(), "s1")
					f.hasEmails(0, 1)
					r := f.starts(setup{polls: time.Hour})
					f.sql(-1, is.breaks...)
					tc.does(r)
					support.Passes(time.Hour)
					f.is("E16 "+name+", with "+with+": there went out", f.went(), tc.now)
					f.sql(-1, is.mends...)
					f.countsEmails("E16 "+name+", with "+with, 0, 0)
					r.SendMail(context.Background())
					support.Passes(day)
					r.Round(context.Background())
					support.Passes(time.Hour)
					f.is("E16 "+name+", after "+with+": there went out", f.went(), tc.later)
					f.countsEmails("E16 "+name+", after "+with, 0, 1)
					r.stops()
				})
			})
		}
	}
}

// refusesWrites has a table take no new row and no change.
func refusesWrites(table string) (statements []string) {
	for _, on := range []string{"insert", "update"} {
		statements = append(statements, fmt.Sprintf("CREATE TRIGGER zz_%s BEFORE %s ON %s BEGIN SELECT RAISE(ABORT, 'zz'); END", on, on, table))
	}
	return statements
}

// waitsUntried is how many of an email to a waitlist wait with no try counted.
func (f *folder) waitsUntried(n int) string {
	f.t.Helper()
	return f.list(n, "SELECT count(*) FROM deliveries WHERE status = 'pending' AND attempts = 0")
}

// TestAnEmailToAWaitlistStopsWithEmailsAndGoesOnWithThem: they are switched off when two of
// five have it. Nobody opens the organization, the service does it all by itself. They come
// back by a change of the plan, or as an exception ends.
func TestAnEmailToAWaitlistStopsWithEmailsAndGoesOnWithThem(t *testing.T) { // ORG-AC25, ORG-AC30
	t.Parallel()
	const five = 5
	for name, tc := range map[string]struct {
		last time.Time // day of the exception that has none
		back func(f *folder)
		at   time.Time // a moment after that
	}{
		"a change of the plan": {last: night.AddDate(1, 0, 0), back: func(f *folder) {
			support.Passes(7 * time.Hour) // a night goes by, and its round
			f.by(func(m *service.Main) error { return m.EndException(f.ids[0]) })
		}, at: night.Add(day + 2*time.Hour + 2*time.Minute)},
		"the end of an exception": {last: night, back: func(*folder) {}, at: time.Date(2027, time.March, 16, 0, 2, 0, 0, time.UTC)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			byTheClock(t, 1, func(t *testing.T, f *folder) {
				support.Passes(12 * time.Hour) // until the evening, before midnight and the next night
				f.writes(0, five)
				f.due(f.now(), 0)
				out := 0
				f.answersInTurn(func(string) error {
					if out++; out == 2 {
						f.by(func(m *service.Main) error {
							return m.SetException(service.Exception{Organization: f.ids[0], Why: "zz", Exception: plan.Exception{Change: plan.Change{Emails: number(0)}, LastDay: tc.last}})
						})
					}
					return nil
				})
				r := f.starts(setup{clock: time.Now, atOnce: 1})
				r.Start()
				support.Passes(time.Hour)
				if len(f.asTold()) != 2 {
					t.Errorf("ORG-AC25 while emails are off these had it: %q, want the two from before", f.asTold())
				}
				f.is("ORG-AC25 waiting with no try counted are", f.waitsUntried(0), "3")
				f.is("ORG-AC25 noted as having some to send is", f.noted(), "0")
				tc.back(f)
				if len(f.asTold()) != 2 {
					t.Errorf("ORG-AC25 before emails were back these had it: %q", f.asTold())
				}
				support.Passes(time.Until(tc.at))
				f.hasTold("ORG-AC25 within minutes of emails being back", newsOf(0, five)...)
				f.is("ORG-AC25 then noted is", f.noted(), "")
				r.stops()
			})
		})
	}
}

// TestThoseWithoutEmailsHoldUpNoOther: many have an email to a waitlist that may not go out, as
// many as may be open for that and more. Some never could send, and for the others emails are
// switched off as the first is on its way. Another's goes out all the same.
func TestThoseWithoutEmailsHoldUpNoOther(t *testing.T) { // ORG-AC25, ORG-AC30, E12
	t.Parallel()
	const never, without, open = 4, 8, 6
	byTheClock(t, without+1, func(t *testing.T, f *folder) {
		for n := range without {
			if n < never {
				f.excepts(n, plan.Change{Emails: number(0)})
			}
			f.writes(n, 2)
			f.due(f.now().Add(-time.Hour), n)
		}
		f.writes(without, 2)
		f.due(f.now(), without)
		f.answers(func(line string) error {
			for n := never; n < without; n++ {
				if strings.Contains(line, fmt.Sprintf("@%d.example.org", n)) {
					f.excepts(n, plan.Change{Emails: number(0)})
				}
			}
			return nil
		})
		r := f.starts(setup{clock: time.Now, open: open, atOnce: 1})
		r.Start()
		support.Passes(10 * time.Minute)
		for n := range without + 1 {
			want := map[bool]int{true: 0, false: 1}[n < never]
			if n == without {
				want = 2
			}
			if got := strings.Count(strings.Join(f.asTold(), "\n"), fmt.Sprintf("@%d.example.org", n)); got != want {
				t.Errorf("ORG-AC25 after ten minutes %d emails of organization %d went out, want %d", got, n, want)
			}
		}
		r.stops()
	})
}

// TestAPlanThatCanNotBeReadIsSaidOnce: for however long, with an email to a waitlist that is due, whether
// its organization is open or not. When it can be read again and then not, that is said once more.
func TestAPlanThatCanNotBeReadIsSaidOnce(t *testing.T) { // ORG-AC25, E15
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	for name, visited := range map[string]bool{"closed": false, "open": true} {
		synctest.Test(t, func(t *testing.T) {
			f := newFolder(t, 1)
			f.from(night.Add(6 * time.Hour))
			f.by(func(m *service.Main) error { return m.RoundDone(f.now()) })
			f.writes(0, 2)
			f.due(f.now(), 0)
			r := f.starts(setup{clock: time.Now})
			spell := func() {
				for range 20 {
					if visited {
						r.must(r.orgs.Use(context.Background(), f.ids[0], func(*orgs.Org) error { return nil }))
					}
					support.Passes(time.Minute)
				}
			}
			// away has twenty minutes pass in which no plan can be read, and is what the log says of them.
			away := func(when string, begins func()) {
				t.Helper()
				f.sql(-1, "ALTER TABLE exceptions RENAME TO away")
				said := strings.TrimSpace(ownprocess.Logged(func() { begins(); spell() }))
				f.sql(-1, "ALTER TABLE away RENAME TO exceptions")
				if n := strings.Count(said, "\n") + 1; n != 1 || !strings.Contains(said, f.ids[0]) || !strings.Contains(said, "exceptions") {
					t.Errorf("E15 %s, %s, twenty minutes without a plan that can be read are %d lines of the log, want one that names the organization and why:\n%.900s", name, when, n, said)
				}
			}
			away("at first", r.Start)
			f.hasTold("E15 while it can't be read")
			spell()
			f.hasTold("E15 once it can be read", newsOf(0, 2)...)
			f.fills(0, func(s *store.Store) error {
				again := news(0)
				again.ID = "again"
				_, err := s.BroadcastToWaitlist(again, nil)
				return err
			})
			f.due(f.now(), 0)
			away("the second time", func() {})
			r.stops()
		})
	}
}

// TestOnePlaceDecidesWhoeverSends: the sender of an organization's pages gives on what the plan
// has at that moment, and what the mail server said of it.
func TestOnePlaceDecidesWhoeverSends(t *testing.T) { // ORG-AC25, ORG-R16, PAY-R17
	t.Parallel()
	f := newFolder(t, 2)
	r := f.starts(setup{})
	mail := r.Mail(f.ids[0], emails{f.outside})
	form, sub := store.Form{ID: "f0", EmailTo: "0@people.example"}, message(0, "m1", night)
	list := store.Waitlist{Name: "zz-list", ConfirmSubject: "Welcome", ConfirmBody: "Hi."}
	both := func() (error, error) {
		return mail.SendNotification(form, sub), handler.Confirm(mail, list, "s1@example.org", "", 1)
	}
	for n, step := range []struct {
		emails     int
		first, all bool // whether one is there for the first of the two, and for both
		sends      []string
	}{
		{2, true, true, append(byEmail(0, "m1"), welcomed("s1")...)},
		{3, true, false, byEmail(0, "m1")},
		{0, false, false, nil},
		{3, false, false, nil}, // which are used
		{9, true, true, append(byEmail(0, "m1"), welcomed("s1")...)},
	} {
		f.excepts(0, plan.Change{Emails: &step.emails})
		f.excepts(1, plan.Change{Emails: number(99)}) // another's changes nothing
		f.outside.mu.Lock()
		f.told = nil
		f.outside.mu.Unlock()
		one, two := both()
		f.hasTold(fmt.Sprintf("PAY-R17 in step %d, with %d emails a month", n+1, step.emails), step.sends...)
		if (one == nil) != step.first || (two == nil) != step.all {
			t.Errorf("PAY-R17 in step %d, with %d emails a month, the sender says %v and %v: nothing left out may pass for sent", n+1, step.emails, one, two)
		}
	}
	full := errors.New("452 full")
	f.answers(func(string) error { return full })
	if one, two := both(); !errors.Is(one, full) || !errors.Is(two, full) {
		t.Errorf("the mail server says %v, and whoever sends is told %v and %v", full, one, two)
	}
}
