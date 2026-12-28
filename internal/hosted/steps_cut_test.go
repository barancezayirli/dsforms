package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What ends a step that is under way, and what ends those that wait behind it (T32 of phase 4;
// after-a-submit.md R2, design E4 and E5).

// TestAnEmailEndsWhenItsStepDoes, on the hosted service as on an install: the server holds it
// for good, and nothing but the end of the try ends it. How long a try has is tested in
// internal/steps.
func TestAnEmailEndsWhenItsStepDoes(t *testing.T) { // ACT-AC5, ACT-AC14, ORG-R16, E4, E5
	t.Parallel()
	for name, tc := range map[string]struct {
		notifier func(r *running, m *mail.Mailer) handler.Notifier
		hosted   bool
	}{
		"on an install":         {func(_ *running, m *mail.Mailer) handler.Notifier { return m }, false},
		"on the hosted service": {func(r *running, m *mail.Mailer) handler.Notifier { return r.Mail(r.ids[0], m) }, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 1)
			r := f.starts(setup{})
			asked := make(chan struct{}, 9)
			box := postbox.Start(t, &postbox.Box{Step: func(step string) string {
				if step != "RCPT" {
					return ""
				}
				asked <- struct{}{}
				return "hold"
			}})
			m := &mail.Mailer{Host: box.Host, Port: box.Port, From: "forms@forms.example", BaseURL: "https://forms.example",
				Limits: mail.Limits{Step: time.Hour, Confirm: time.Hour}}
			r.must(r.orgs.Use(context.Background(), r.ids[0], func(o *orgs.Org) error {
				form, err := o.Store.GetForm("f0")
				if err != nil {
					return err
				}
				does := handler.NewRunner(tc.notifier(r, m), nil, o.Store, r.Limits(o), o.Work, tc.hosted).Do["email"]
				ctx, ends := context.WithCancel(context.Background())
				defer ends()
				came := make(chan steps.Outcome, 1)
				go func() {
					came <- does.Do(ctx, store.Run{ID: "r1", Kind: store.StepEmail, Target: "0@people.example"},
						steps.Message{Form: form, Submission: message(0, "m1", f.now())})
				}()
				support.Within(t, support.Hangs, asked, "the server to be asked")
				ends()
				select {
				case out := <-came:
					if out.Is != steps.Failed || !errors.Is(out.Err, context.Canceled) {
						t.Errorf("ACT-AC14 it ends as %+v, want failed, and that it was cut off", out)
					}
				case <-time.After(support.Hangs):
					t.Error("ACT-AC14 the try is over, and its email goes on")
				}
				return nil
			}))
			if tc.hosted && !t.Failed() {
				r.settled()
				f.is("ORG-R16 emails of the month once it was cut off", f.list(-1, "SELECT coalesce(sum(emails), 0) FROM emails_used"), "0")
			}
		})
	}
}

// queued is organization 0 with so many messages whose steps were all asked for. Whoever is told
// takes the time until goesOn, and by then so many of them are being told.
func queued(t *testing.T, without string, messages, underWay int) (f *folder, r *running, begun func() int, goesOn func()) {
	t.Helper()
	f = newFolder(t, 1)
	if without != "" {
		f.sql(0, without)
	}
	f.allows(0, messages)
	r = f.starts(setup{})
	goOn := make(chan struct{})
	goesOn = sync.OnceFunc(func() { close(goOn) })
	t.Cleanup(goesOn)
	var mu sync.Mutex
	all := 0
	f.answers(func(string) error {
		mu.Lock()
		all++
		mu.Unlock()
		<-goOn
		return nil
	})
	begun = func() int {
		mu.Lock()
		defer mu.Unlock()
		return all
	}
	r.must(r.orgs.Use(context.Background(), r.ids[0], func(o *orgs.Org) error {
		limits := r.Limits(o)
		defer limits.Coming(f.now().Add(time.Minute))()
		run := handler.NewRunner(emails{r.outside}, chats{r.outside}, o.Store, limits, o.Work, true)
		for _, id := range many(messages) {
			if _, err := o.Store.TakeSubmission(message(0, id, f.now()), store.Allow(f.now(), messages, 9, theirDays)); err != nil {
				return err
			}
			run.Message(id)
		}
		return nil
	}))
	support.Comes(t, fmt.Sprint(underWay, " to be told"), func() (any, bool) { n := begun(); return n, n == underWay })
	return f, r, begun, goesOn
}

func many(messages int) (ids []string) {
	for n := range messages {
		ids = append(ids, fmt.Sprintf("m%02d", n))
	}
	return ids
}

// TestAnOrganizationThatIsDeletedTellsNobodyMore: what is on its way is waited for, and whatever
// waits behind that is not begun, or a deletion lasts as long as all of it.
func TestAnOrganizationThatIsDeletedTellsNobodyMore(t *testing.T) { // PAY-AC37, ACT-R2, E5
	t.Parallel()
	for name, tc := range map[string]struct {
		without            string
		messages, underWay int
	}{
		"80 to one hook":                  {support.NoEmail, 80, 8},
		"80 to one mailbox":               {support.NoChat, 80, 8},
		"the next step of the same":       {"", 1, 1},
		"many, each with a step after it": {"", 20, 8},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, r, begun, goesOn := queued(t, tc.without, tc.messages, tc.underWay)
			var stopping <-chan struct{}
			r.must(r.orgs.Use(context.Background(), r.ids[0], func(o *orgs.Org) error { stopping = o.Work.Stopping(); return nil }))
			var err error
			over := begins(func() { err = r.orgs.Remove(r.ids[0]) })
			support.Within(t, support.Hangs, stopping, "its work to be told to stop")
			onTheirWay := begun()
			goesOn()
			support.Within(t, support.Hangs, over, "the end of the deletion")
			f.must(err)
			f.is("PAY-AC37 told once it is deleted, with what was on its way", fmt.Sprint(begun()), fmt.Sprint(onTheirWay))
			f.is("PAY-AC37 of what was on its way arrived", fmt.Sprint(len(f.all())), fmt.Sprint(onTheirWay))
		})
	}
}

// TestAStopLosesNothingOfAQueue: what is on its way at a stop ends as it would, and all the rest
// is told by the end of the stop or after the start, each once.
func TestAStopLosesNothingOfAQueue(t *testing.T) { // ACT-AC14, ACT-R2, E5
	t.Parallel()
	const messages = 40
	f, r, begun, goesOn := queued(t, support.NoEmail, messages, 8)
	r.work.Stop()
	onTheirWay := begun()
	goesOn()
	r.stops()
	if told := len(f.all()); told < onTheirWay {
		t.Errorf("ACT-AC14 %d arrived of the %d that were on their way at the stop", told, onTheirWay)
	}
	f.is("ACT-AC14 runs that somebody still has", f.list(0, "SELECT count(*) FROM runs WHERE claimed_until != ''"), "0")
	f.answers(nil)
	f.later(night.Add(2 * time.Minute))
	r = f.starts(setup{})
	r.SendMail(context.Background())
	r.settled()
	told := f.all()
	want := byChat(0, many(messages)...)
	slices.Sort(want)
	if !slices.Equal(told, want) {
		t.Errorf("ACT-AC14 after the start %d were told, want each of %d once:\n%v", len(told), messages, told)
	}
}
