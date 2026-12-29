package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
	"github.com/go-chi/chi/v5"
)

// cantSay is the store of a waitlist that can't be read for the row of who came back.
type cantSay struct{ *store.Store }

func (cantSay) EntryOf(string, string) (store.WaitlistEntry, error) {
	return store.WaitlistEntry{}, errors.New("zz-busy")
}

// TestAConfirmationThatCanNotBeOwedIsLogged: whose row it is can't be read, and not at the second
// time either, so nobody is owed it. The log names the list, and nobody.
func TestAConfirmationThatCanNotBeOwedIsLogged(t *testing.T) { // T40 of phase 4, D4; ACT-AC46, ACT-R20
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	const who = "hannah@example.com"
	s, id := aList(t, workshop)
	if _, err := s.TakeEntry(store.WaitlistEntry{ID: "zz-row", WaitlistID: id, Email: who, RawData: "{}"}, store.NoLimit()); err != nil {
		t.Fatal(err)
	}
	key, err := s.LeaveKey(id, who)
	if err == nil {
		err = s.Leave(id, key, time.Now())
	}
	if err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	sent, work := newMockMailer(), new(underway.Work)
	r.Post("/w/{waitlistID}", (&WaitlistSubmitHandler{Limits: NoLimits{}, Store: cantSay{s}, Mailer: sent, BaseURL: ourSite, Work: work}).Handle)
	said := ownprocess.Logged(func() {
		if w := postWaitlist(r, id, url.Values{"email": {who}}, "application/json"); w.Code != http.StatusOK {
			t.Fatalf("joining is answered %d: %s", w.Code, w.Body)
		}
		within, done := context.WithTimeout(t.Context(), support.Hangs)
		defer done()
		if left := work.Wait(within); len(left) > 0 {
			t.Errorf("under way are still %v", left)
		}
	})
	var line string
	for _, one := range strings.Split(said, "\n") {
		if strings.Contains(one, id) && strings.Contains(one, "confirmation") {
			line = one
		}
	}
	if line == "" {
		t.Errorf("D4 no line says that a confirmation of the list %s is lost:\n%s", id, said)
	}
	if n := sent.letterCount(); n != 0 {
		t.Errorf("D4 %d confirmations went out, want none without its link", n)
	}
	for _, never := range []string{who, key} {
		if strings.Contains(strings.ToLower(said), strings.ToLower(never)) {
			t.Errorf("ACT-R20 the log has %q:\n%s", never, said)
		}
	}
}

// settlesAtOnce is the store of an install that has just started: what is claimed is settled right after,
// as the first round does, which runs beside the sign-ups.
type settlesAtOnce struct{ *store.Store }

func (s settlesAtOnce) ClaimEntry(id string, now time.Time, tried int) (store.WaitlistEntry, bool, error) {
	e, mine, err := s.Store.ClaimEntry(id, now, tried)
	return e, mine, errors.Join(err, s.SettleConfirmations())
}

// TestAStartDoesNotSettleAFirstConfirmationThatWasRefusedForNow: nothing was taken, so nothing may have
// arrived. It is owed, with that one try counted.
func TestAStartDoesNotSettleAFirstConfirmationThatWasRefusedForNow(t *testing.T) { // T40 of phase 4, F1 with D1; ACT-R20
	t.Parallel()
	s, err := store.New(":memory:") // one of its own, as it settles all that is claimed there
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	const id = "w1"
	if err := s.CreateWaitlist(store.Waitlist{ID: id, Name: workshop.Name, ConfirmSubject: workshop.ConfirmSubject, ConfirmBody: workshop.ConfirmBody}); err != nil {
		t.Fatal(err)
	}
	work, sent := new(underway.Work), newFailingMockMailer(&textproto.Error{Code: 451, Msg: "zz-later"})
	r := chi.NewRouter()
	owed := &Confirmations{Store: settlesAtOnce{s}, Mail: sent, Work: work, Site: ourSite, Rounds: true}
	r.Post("/w/{waitlistID}", (&WaitlistSubmitHandler{Limits: NoLimits{}, Store: settlesAtOnce{s}, Mailer: sent, BaseURL: ourSite, Work: work, Owed: owed}).Handle)
	if w := postWaitlist(r, id, url.Values{"email": {"hannah@example.com"}}, "application/json"); w.Code != http.StatusOK {
		t.Fatalf("joining is answered %d: %s", w.Code, w.Body)
	}
	within, done := context.WithTimeout(t.Context(), support.Hangs)
	defer done()
	if left := work.Wait(within); len(left) > 0 {
		t.Errorf("under way are still %v", left)
	}
	var is, tries int
	if err := s.DB().QueryRow("SELECT confirm_owed, send_tries FROM waitlist_entries WHERE waitlist_id = ?", id).Scan(&is, &tries); err != nil {
		t.Fatal(err)
	}
	if is != 1 || tries != 1 {
		t.Errorf("F1 it is owed: %d, after %d tries, want it owed (1) after 1", is, tries)
	}
}

// withHannah is data of its own with a waitlist, w1, and Hannah on it, e1. What it says is set on her row.
func withHannah(t *testing.T, set string) *store.Store {
	t.Helper()
	s, err := store.OpenWork(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	list := workshop
	list.ID = "w1"
	err = s.CreateWaitlist(list)
	if err == nil {
		_, err = s.TakeEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "w1", Email: "hannah@example.com", RawData: "{}"}, store.NoLimit())
	}
	if err == nil {
		_, err = s.DB().Exec("UPDATE waitlist_entries SET " + set)
	}
	if err != nil {
		t.Fatal(errors.Join(err, s.Close()))
	}
	return s
}

// TestNothingIsKeptOfAConfirmationThatIsOver: one that was not taken at first is kept in memory, so that it
// is not tried again at once. However it ends then, nothing of it stays there until the program starts anew.
func TestNothingIsKeptOfAConfirmationThatIsOver(t *testing.T) { // ACT-AC12, E30
	t.Parallel()
	run := func(s *store.Store, statement string) error { _, err := s.DB().Exec(statement); return err }
	for how, ends := range map[string]func(s *store.Store, sent *mockMailer) error{
		"it goes out":              func(_ *store.Store, sent *mockMailer) error { sent.sendErr = nil; return nil },
		"it is refused for good":   func(_ *store.Store, sent *mockMailer) error { sent.sendErr = &textproto.Error{Code: 550}; return nil },
		"it is given up":           func(*store.Store, *mockMailer) error { return nil },
		"they left":                func(s *store.Store, _ *mockMailer) error { return s.Leave("w1", "zz-key", time.Now()) },
		"they were taken off":      func(s *store.Store, _ *mockMailer) error { return s.DeleteEntry("w1", "e1") },
		"the list says no more":    func(s *store.Store, _ *mockMailer) error { return run(s, "UPDATE waitlists SET confirm_subject = ''") },
		"the waitlist was deleted": func(s *store.Store, _ *mockMailer) error { return s.DeleteWaitlist("w1") },
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s := withHannah(t, "confirm_owed = 1, leave_key = 'zz-key'")
				defer s.Close()
				must := func(err error) {
					t.Helper()
					if err != nil {
						t.Fatal(err)
					}
				}
				sent := newFailingMockMailer(errors.New("connection refused"))
				owed := &Confirmations{Store: s, Mail: sent, Work: new(underway.Work), Site: ourSite, Rounds: true}
				round := func() { owed.All(func() bool { return false }) }
				round()
				if len(owed.left) != 1 {
					t.Fatalf("after the first try %d are kept, so this tests nothing", len(owed.left))
				}
				must(ends(s, sent))
				for range store.SendTries + 1 {
					time.Sleep(time.Hour)
					round()
				}
				if len(owed.left) != 0 {
					t.Errorf("ACT-AC12 once %s %d are kept in memory, want none", how, len(owed.left))
				}
			})
		})
	}
}

// silent is a mail server that says nothing any more: a send that can be ended goes on until then, and says
// that it was ended, as the program's own sender does. One that nobody can end is over at once.
type silent struct {
	*mockMailer
	whole *atomic.Int64 // counts the emails that it was handed over whole before; nil is that it has none
}

func (s silent) ends(ctx context.Context) error {
	if s.whole == nil {
		<-ctx.Done()
		return fmt.Errorf("zz-silent: %w", context.Canceled)
	}
	s.whole.Add(1)
	<-ctx.Done()
	return fmt.Errorf("%w: %w", context.Canceled, mayHaveGone{errors.New("zz-closed")})
}

func (s silent) Sending(ctx context.Context) func(store.Form, store.Submission) error {
	return func(store.Form, store.Submission) error { return s.ends(ctx) }
}

func (s silent) SendingLetter(ctx context.Context) func(to, subject string, l letter.Letter) error {
	return func(string, string, letter.Letter) error { return s.ends(ctx) }
}

// ofAPlan is a sender that says what a plan has.
type ofAPlan struct{ silent }

func (ofAPlan) MayGive() (string, error) { return "Boxworks", nil }
func (ofAPlan) Brand() (string, error)   { return "Boxworks", nil }

// TestAnOwedConfirmationHasTheTimeOfAnEmail: the mail server says nothing any more. After the eight minutes
// that every email has, which are less than the claim on it, that was a try like any other, and the next
// one follows. One that a stop ends before was none. What the program puts around its sender changes
// nothing of it.
func TestAnOwedConfirmationHasTheTimeOfAnEmail(t *testing.T) { // ACT-AC12, ACT-AC14, ACT-R2, E4, E5
	t.Parallel()
	sign, server := func(*letter.Letter) {}, silent{mockMailer: newFailingMockMailer(errors.New("zz-not-ended"))}
	for around, sends := range map[string]ConfirmationMailer{
		"nothing":                    server,
		"so few a day":               FewADay(server, ratelimit.NewDaily(9, time.Now, nil)),
		"a name":                     Signed(server, sign),
		"a name around so few a day": Signed(FewADay(server, ratelimit.NewDaily(9, time.Now, nil)), sign),
		"the name of a plan":         Signed(ofAPlan{server}, sign),
	} {
		for how, stops := range map[string]time.Duration{"its time is up": 0, "the program stops": 7 * time.Minute} {
			t.Run(around+", "+how, func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					s := withHannah(t, "confirm_owed = 1")
					defer s.Close()
					until, stop := context.WithCancel(t.Context())
					defer stop()
					lasts, want := 8*time.Minute, "owed 1, 1 tries"
					if stops > 0 {
						time.AfterFunc(stops, stop)
						lasts, want = stops, "owed 1, 0 tries"
					}
					owed, began := &Confirmations{Store: s, Mail: sends, Work: new(underway.Work), Site: ourSite, Rounds: true, Until: until}, time.Now()
					owed.All(func() bool { return until.Err() != nil })
					if took := time.Since(began); took != lasts {
						t.Errorf("ACT-R2 it went on for %v, want %v", took, lasts)
					}
					var is string
					if err := s.DB().QueryRow("SELECT 'owed ' || confirm_owed || ', ' || send_tries || ' tries' || CASE sending_until WHEN '' THEN '' ELSE ', claimed' END FROM waitlist_entries").Scan(&is); err != nil {
						t.Fatal(err)
					}
					if is != want {
						t.Errorf("ACT-AC12 then it is %q, want %q", is, want)
					}
				})
			})
		}
	}
}

// TestAnEmailThatMayHaveArrivedIsNotSentAgain: the mail server has all of it and never says so. However that
// ends, after the time of an email or by a stop, it counts as sent, and whoever it is to has it once. The
// runs of a message that a stop cut off are another matter: they are done again (design E5).
func TestAnEmailThatMayHaveArrivedIsNotSentAgain(t *testing.T) { // ACT-AC12, ACT-AC14, ACT-R2, E5, M1 of the end of phase 4
	t.Parallel()
	const owed, ofRuns = "SELECT 'owed ' || confirm_owed || CASE sending_until WHEN '' THEN '' ELSE ', claimed' END FROM waitlist_entries",
		"SELECT group_concat(kind || ' ' || state || ' ' || tries) FROM runs"
	hasStep := func(t *testing.T, s *store.Store, kind store.StepKind, target string) {
		if _, err := s.AddStep(store.Step{FormID: "f1", Kind: kind, On: true, Target: target}); err != nil {
			t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		has      func(t *testing.T, s *store.Store) // the form that is filled in; nil is a confirmation that is owed
		stops    time.Duration
		is, want string
	}{
		"a confirmation that is owed":         {is: owed, want: "owed 0"},
		"a confirmation that is owed, a stop": {stops: time.Minute, is: owed, want: "owed 0"},
		"a notice":                            {has: func(t *testing.T, s *store.Store) { hasStep(t, s, store.StepEmail, "ada@example.com") }, is: ofRuns, want: "email done 1"},
		"the confirmation of a step":          {has: func(t *testing.T, s *store.Store) { hasStep(t, s, store.StepWaitlist, "w1") }, is: ofRuns, want: "waitlist done 1"},
		"a freebie": {has: func(t *testing.T, s *store.Store) {
			if err := s.SaveFreebie(store.Freebie{FormID: "f1", Link: "https://example.com/guide", Name: "The guide", Subject: "Yours", Text: "Here", Since: time.Now()}, nil); err != nil {
				t.Fatal(err)
			}
		}, is: ofRuns, want: "freebie done 1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s := withHannah(t, "confirm_owed = 1")
				defer s.Close()
				until, stop := context.WithCancel(t.Context())
				defer stop()
				server, work := silent{newFailingMockMailer(errors.New("zz-not-ended")), new(atomic.Int64)}, new(underway.Work)
				confirms := &Confirmations{Store: s, Mail: server, Work: work, Site: ourSite, Rounds: true, Until: until}
				looks := func() { confirms.All(func() bool { return until.Err() != nil }) }
				if tc.has != nil {
					r := NewStepRunner(server, nil, Doing{Waitlists: WaitlistDoer{Store: s, Mail: server, Site: ourSite}}, s, NoLimits{}, work, false)
					SendsFreebies(r, server, s, ourSite, false)
					err := s.CreateForm(store.Form{ID: "f1", Name: "Contact"})
					if err != nil {
						t.Fatal(err)
					}
					tc.has(t, s)
					if _, err := s.TakeSubmission(store.Submission{ID: "m1", FormID: "f1", RawData: `{"email":"lin@example.com"}`, CreatedAt: time.Now()}, store.NoLimit()); err != nil {
						t.Fatal(err)
					}
					looks = func() {
						if err := r.Due(time.Now()); err != nil {
							t.Error(err)
						}
					}
				}
				if tc.stops > 0 {
					time.AfterFunc(tc.stops, stop)
				}
				go looks()
				support.Passes(8*time.Minute + time.Second)
				is := func(when string) {
					t.Helper()
					var got string
					if err := s.DB().QueryRow(tc.is).Scan(&got); err != nil {
						t.Fatal(err)
					}
					if n := server.whole.Load(); got != tc.want || n != 1 {
						t.Errorf("ACT-AC12 %s it is %q and was handed over whole %d times, want %q and once", when, got, n, tc.want)
					}
				}
				is("once its time was up")
				for range 6 {
					if tc.stops > 0 { // the next start
						confirms.Until = nil
						looks = func() { confirms.All(func() bool { return false }) }
					}
					support.Passes(time.Hour)
					go looks()
				}
				support.Passes(time.Hour)
				is("hours later")
			})
		})
	}
}

// aRoundBefore is a store in which a whole round comes right before a first confirmation is owed.
type aRoundBefore struct {
	*store.Store
	round func()
}

func (s aRoundBefore) OweTried(id string) error { s.round(); return s.Store.OweTried(id) }

// TestAFirstConfirmationThatWasNotTakenWaitsAsLongAsAnyOther, also where a round ends between the moment at
// which it was not taken and the one at which it is owed: the round knows of nobody who is owed it.
func TestAFirstConfirmationThatWasNotTakenWaitsAsLongAsAnyOther(t *testing.T) { // ACT-AC12, E4
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := withHannah(t, "confirm_owed = 0")
		defer s.Close()
		sent := newMockMailer()
		owed := &Confirmations{Mail: sent, Work: new(underway.Work), Site: ourSite, Rounds: true}
		round := func() { owed.All(func() bool { return false }) }
		owed.Store = aRoundBefore{s, round}
		if err := owed.NotTaken("e1"); err != nil {
			t.Fatal(err)
		}
		round()
		if n := sent.letterCount(); n != 0 {
			t.Errorf("ACT-AC12 it is tried %d times right after the first try, want that it waits", n)
		}
		time.Sleep(time.Hour)
		round()
		if n := sent.letterCount(); n != 1 {
			t.Errorf("ACT-AC12 after an hour it went out %d times, want once", n)
		}
	})
}
