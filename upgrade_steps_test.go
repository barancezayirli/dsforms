package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What follows a message in the whole program (T32 of phase 4; after-a-submit.md AC8, AC14 and
// R4): on the data of the versions before, and after a kill. That the forms' pages, an agent and
// the downloads say the same as before is in upgrade_data_test.go, and what a visitor is answered
// in upgrade_use_test.go.

// whomItTells keeps who was told of a message, in the order in which they were.
type whomItTells struct {
	*sync.Mutex
	all *[]string
}

func (w whomItTells) add(line string) error {
	w.Lock()
	defer w.Unlock()
	*w.all = append(*w.all, line)
	return nil
}

func (w whomItTells) SendNotification(form store.Form, sub store.Submission) error {
	return w.add("email " + form.EmailTo + " " + sub.FormID)
}

type itsChat struct{ whomItTells }

func (w itsChat) Send(form store.Form, sub store.Submission) error {
	return w.add(strings.Replace(form.SentAs(), "generic", "webhook", 1) + " " + form.WebhookURL + " " + sub.FormID)
}

// endsAll waits until nothing is under way.
func endsAll(t *testing.T, work *underway.Work) {
	t.Helper()
	ctx, done := context.WithTimeout(context.Background(), support.Hangs)
	defer done()
	if left := work.Wait(ctx); len(left) > 0 {
		t.Fatalf("after %v these are under way: %v", support.Hangs, left)
	}
}

// TestAnOldFormTellsWhomItToldBefore: what the old version had as its settings is a list of steps,
// and one message brings the email and the notice of before, in that order, each once.
func TestAnOldFormTellsWhomItToldBefore(t *testing.T) { // ACT-AC8, ACT-R4, GRD-R3
	t.Parallel()
	eachOld(t, func(t *testing.T, _ string, _ *oldInstall, before, after string) {
		var told []string
		tells, work := whomItTells{new(sync.Mutex), &told}, new(underway.Work)
		r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: after, BaseURL: oldAddress, SpamThreshold: 1000}, mailer: tells, webhook: itsChat{tells}, work: work})
		visitor := newVisitor(t, r)
		var forms [][]string
		if err := support.Each(openRead(t, before), "SELECT id, email_to, webhook_format, webhook_url, redirect FROM forms ORDER BY id", func(row []string) error {
			forms = append(forms, append([]string(nil), row...))
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		emails, chats := 0, 0
		for _, form := range forms {
			id, email, format, hook, page := form[0], form[1], form[2], form[3], form[4]
			var steps, want, ran []string
			if email != "" {
				emails++
				steps, want, ran = append(steps, "email "+email), append(want, "email "+email+" "+id), append(ran, "email done")
			}
			if hook != "" {
				chats++
				if format != "slack" && format != "discord" {
					format = "webhook"
				}
				steps, want, ran = append(steps, format+" "+hook), append(want, format+" "+hook+" "+id), append(ran, format+" done")
			}
			if page != "" {
				steps = append(steps, "page "+page)
			}
			rows := func(query string) string {
				t.Helper()
				var all []string
				if err := support.Each(s.DB(), query, func(row []string) error { all = append(all, row[0]); return nil }); err != nil {
					t.Fatal(err)
				}
				return strings.Join(all, ", ")
			}
			if got := rows("SELECT kind || ' ' || target FROM steps WHERE is_on = 1 AND form_id = '" + id + "' ORDER BY place"); got != strings.Join(steps, ", ") {
				t.Errorf("ACT-AC8 the form %s has the steps %q, want %q", id, got, steps)
			}
			told = nil
			must(t, visitor.post("/f/"+id, url.Values{"message": {"We need about 400 boxes by the end of March."}}), http.StatusFound)
			endsAll(t, work)
			if fmt.Sprint(told) != fmt.Sprint(want) {
				t.Errorf("ACT-AC8 a message to %s told %q, want %q", id, told, want)
			}
			if got := rows("SELECT kind || ' ' || state FROM runs WHERE submission_id = (SELECT id FROM submissions WHERE form_id = '" + id + "' ORDER BY rowid DESC LIMIT 1) ORDER BY place"); got != strings.Join(ran, ", ") {
				t.Errorf("ACT-R1 a message to %s has the runs %q, want %q", id, got, ran)
			}
		}
		if emails == 0 || chats == 0 {
			t.Errorf("of the old forms %d send an email and %d tell a chat, so this tests little", emails, chats)
		}
	})
}

// TestEveryKindOfAStepHasSomebodyWhoDoesIt in the program as it is put together: whoever adds a
// kind to the list also says who does it.
func TestEveryKindOfAStepHasSomebodyWhoDoesIt(t *testing.T) { // T32, one list of kinds
	t.Parallel()
	var told []string
	tells, work := whomItTells{new(sync.Mutex), &told}, new(underway.Work)
	r, s := routerWith(t, serverDeps{mailer: tells, webhook: itsChat{tells}, work: work})
	visitor, kinds := newVisitor(t, r), 0
	for _, kind := range store.StepKinds {
		if kind == store.StepPage {
			continue // where the visitor lands: nobody has to do it
		}
		kinds++
		id := "f-" + string(kind)
		aForm(t, s, id, "Contact")
		if _, err := s.AddStep(store.Step{FormID: id, Kind: kind, On: true, Target: "https://zz.example/" + string(kind)}); err != nil {
			t.Fatal(err)
		}
		must(t, visitor.post("/f/"+id, url.Values{"message": {"A price, please"}}), http.StatusFound)
		endsAll(t, work)
		if got := value(t, s.DB(), "SELECT count(*) || ' ' || coalesce(max(why), '') FROM runs WHERE kind = ?", string(kind)); got == "0 " || strings.Contains(got, string(store.WhyNobodyDoes)) {
			t.Errorf("a step of the kind %s has the runs %q, want one that somebody did", kind, got)
		}
	}
	if kinds < 4 {
		t.Errorf("there are %d kinds that somebody has to do, want the four of before at least", kinds)
	}
}

// TestAnInstallThatEndsInTheMiddleOfAStep: killed, it takes the step up when the ten minutes of
// whoever was at it are over. Stopped in order, it does so right after the start, and that was no
// try. What comes after the step in the list is not lost either.
func TestAnInstallThatEndsInTheMiddleOfAStep(t *testing.T) { // ACT-AC14, ACT-AC5, E5
	t.Parallel()
	for name, killed := range map[string]bool{"killed": true, "stopped": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := installed(t, late)
			hook := newService(t)
			hook.letGo()
			var answers atomic.Bool
			box := postbox.Start(t, &postbox.Box{Answer: func(postbox.Mail) string {
				if answers.Load() {
					return ""
				}
				return "hold"
			}})
			p.last = mailingBy(box)
			p.sql(t, support.EmailTo("", "me@example.com"), support.ChatTo("", "webhook", hook.url))
			site := p.start(t)
			if a := sends(site, "/f/ada", 1, url.Values{"message": {"zz-in the middle"}}); a.status != http.StatusOK {
				t.Fatalf("a message: %+v", a)
			}
			p.until(t, "the email to be with the mail server", func() (bool, string) {
				return len(box.Held()) == 1, fmt.Sprint(len(box.Held()))
			})
			const stand = "SELECT kind || ' ' || state || ' ' || tries FROM runs WHERE submission_id = (SELECT id FROM submissions ORDER BY rowid DESC LIMIT 1) ORDER BY place"
			want := "[email done 1 webhook done 1]"
			if killed {
				p.stop()
				if n := p.rows(t, "SELECT count(*) FROM runs WHERE state = 'waits' AND claimed_until > datetime('now', '+9 minutes') AND claimed_until < datetime('now', '+11 minutes')"); fmt.Sprint(n) != "[1]" {
					t.Errorf("ACT-AC14 %s steps are somebody's for ten minutes after the kill, want the email", n)
				}
				p.sql(t, "UPDATE runs SET claimed_until = datetime('now', '-1 second') WHERE claimed_until <> ''") // they are over
				want = "[email done 2 webhook done 1]"
			} else {
				p.stops(t, site, syscall.SIGTERM)
				p.ends(t)
				if n := p.rows(t, "SELECT state || ' ' || tries FROM runs WHERE kind = 'email' ORDER BY rowid DESC LIMIT 1"); fmt.Sprint(n) != "[waits 0]" {
					t.Errorf("ACT-AC14 after the stop the email is %s, want one that waits and was not tried", n)
				}
			}
			answers.Store(true)
			p.start(t)
			p.until(t, "both to have gone out", func() (bool, string) {
				return len(box.Got()) == 1 && len(hook.arrived()) == 1, fmt.Sprintf("%d emails and %d at the webhook", len(box.Got()), len(hook.arrived()))
			})
			p.until(t, "both to be noted", func() (bool, string) {
				got := fmt.Sprint(p.rows(t, stand))
				return got == want, got + ", want " + want
			})
			p.stop()
		})
	}
}
