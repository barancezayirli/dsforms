package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/webhook"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// "Send a test" on the page of a step (T34 of phase 4; ACT-R3, ACT-AC3, design E14 and E64,
// form.action.worked and failed). What each failure is called is in chat_address_test.go, and on
// hosted in webhook_guard_test.go and hosted_form_steps_test.go.

const testWords = "This is a test from Formward"

var (
	tookSoLong = regexp.MustCompile(regexp.QuoteMeta(cameThrough) + ` The address answered in \d+\.\d seconds?\.`)
	isNotSaved = regexp.MustCompile(`(?i)\b(not|isn't|isn’t|hasn't) (yet )?(been )?saved\b`) // "it isn't saved yet", in whichever words
)

// triesStep opens the page of the nth step of a form, presses "Send a test", and gives the page after.
func (v *visitor) triesStep(form string, n int) answer {
	v.t.Helper()
	return plainly(v.lands(v.press(v.opensStep(form, n), sendATest, nil)))
}

// TestATestSendsWhatIsTyped, of a new step and of one that is there: to the address that stands in
// the field, in the format of its kind. Nothing is saved, all of it stays, and the page says so.
func TestATestSendsWhatIsTyped(t *testing.T) { // ACT-R3, E64, form.action.worked
	t.Parallel()
	v, s, server, at := aChat(t)
	aForm(t, s, "new", "Quote request")
	aForm(t, s, "there", "Quote request")
	body := map[store.StepKind]string{store.StepSlack: `"blocks"`, store.StepDiscord: `"embeds"`, store.StepWebhook: `"form_name"`}
	for i, kind := range typedKinds()[1:4] {
		ofSteps(t, s, "there", string(kind.kind)+" "+at+"/saved/"+string(kind.kind))
		before := flow(t, s, "there")
		for what, page := range map[string]answer{"a new step": v.adds("new", kind), "a step that is there": v.opensStep("there", i+1)} {
			where := fmt.Sprintf("ACT-R3 %s, %s", what, kind.kind)
			typed := at + "/typed/" + string(kind.kind) + "?a=1&b=2"
			a := plainly(v.lands(v.press(page, sendATest, typing{kind.field: "  " + typed + " "})))
			sent := server.got()
			if len(sent) != 1 || !strings.HasPrefix(sent[0], "/typed/"+string(kind.kind)+"?a=1&b=2 ") || !strings.Contains(sent[0], testWords) || !strings.Contains(sent[0], body[kind.kind]) {
				t.Errorf("%s: this was sent, %q; want one test message to what is typed", where, sent)
			}
			if !tookSoLong.MatchString(notices(a)) {
				t.Errorf("%s: the page says %q, want that it arrived and how long it took", where, notices(a))
			}
			if !isNotSaved.MatchString(mainOf(a).words) || strings.Contains(notices(a), "Saved.") {
				t.Errorf("%s: the page does not say that it isn't saved yet: %q", where, mainOf(a).words)
			}
			if got, wrong := stands(t, a, kind.field); strings.TrimSpace(got) != typed || wrong {
				t.Errorf("%s: in the field stands %q, marked as wrong: %v; want what was typed, %q", where, got, wrong, typed)
			}
			if !strings.Contains(a.body, `data-unsaved="changed"`) {
				t.Errorf("%s: nobody is asked before they leave the page and lose it", where)
			}
			if flow(t, s, "there") != before || flow(t, s, "new") != "" {
				t.Fatalf("%s: a test saves %q and %q", where, flow(t, s, "there"), flow(t, s, "new"))
			}
			// The page after a test is as good as the one before: it saves.
			if what == "a new step" {
				v.lands(v.press(a, saveAction, nil))
				if got := flow(t, s, "new"); got != string(kind.kind)+" "+typed {
					t.Errorf("%s: saved after the test, the steps are %q", where, got)
				}
				all, err := s.Steps("new")
				if err != nil || len(all) != 1 {
					t.Fatal(all, err)
				}
				if err := s.RemoveStep(all[0].ID); err != nil {
					t.Fatal(err)
				}
			}
		}
		a := v.triesStep("there", i+1)
		if sent := server.got(); len(sent) != 1 || !strings.HasPrefix(sent[0], "/saved/"+string(kind.kind)+" ") || !tookSoLong.MatchString(notices(a)) {
			t.Errorf("ACT-R3 the saved address is tried: %q is sent, and the page says %q", sent, notices(a))
		}
		if isNotSaved.MatchString(mainOf(a).words) || strings.Contains(a.body, `data-unsaved="changed"`) {
			t.Errorf("ACT-R3 the saved address is tried, and the page says that it isn't saved: %q", mainOf(a).words)
		}
	}
	if n, err := s.CountAllSubmissions(access.AllForms()); err != nil || n != 0 {
		t.Errorf("GRD-R13 trying it left %d messages in the inbox (%v)", n, err)
	}
	if runs := value(t, s.DB(), "SELECT count(*) FROM runs"); runs != "0" {
		t.Errorf("ACT-R3 trying it left %s runs", runs)
	}
}

// TestAStepThatIsOffCanBeTried, and stays off.
func TestAStepThatIsOffCanBeTried(t *testing.T) { // ACT-R3, E64
	t.Parallel()
	v, s, server, at := aChat(t)
	aForm(t, s, "f1", "Quote request")
	ofSteps(t, s, "f1", "-webhook "+at+"/off")
	if a := v.triesStep("f1", 1); len(server.got()) != 1 || !tookSoLong.MatchString(notices(a)) || flow(t, s, "f1") != "-webhook "+at+"/off" {
		t.Errorf("ACT-R3 a step that is off is tried: the page says %q, and the steps are %q", notices(a), flow(t, s, "f1"))
	}
}

// TestATestIsSaidOnce, not on the next page that is opened.
func TestATestIsSaidOnce(t *testing.T) { // GRD-R13
	t.Parallel()
	v, s, _, at := aChat(t)
	aForm(t, s, "f1", "Quote request")
	ofSteps(t, s, "f1", "webhook "+at+"/one")
	if a := v.triesStep("f1", 1); !strings.Contains(notices(a), cameThrough) {
		t.Fatalf("GRD-R13 the test did not arrive: %q", notices(a))
	}
	for _, page := range []answer{v.opensStep("f1", 1), v.theList("f1")} {
		if says := notices(page); says != "" {
			t.Errorf("GRD-R13 opened again, %s still says %q", page.path, says)
		}
	}
}

// TestATestEmailGoesToWhatIsTyped, on an install, to whoever that is.
func TestATestEmailGoesToWhatIsTyped(t *testing.T) { // ACT-R3, E64, form.action.email
	t.Parallel()
	r, s, box, _ := mailRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	ofSteps(t, s, "f1", "email saved@example.com")
	a := plainly(v.lands(v.press(v.opensStep("f1", 1), sendATest, typing{"To": " typed@example.com "})))
	mail := box.Only(t)
	if mail.To.Address != "typed@example.com" || !strings.Contains(mail.Text, testWords) || !strings.Contains(mail.Subject, "Quote request") {
		t.Errorf("ACT-R3 the test is to %q, with the subject %q: %.300q", mail.To.Address, mail.Subject, mail.Text)
	}
	if got, _ := stands(t, a, "To"); strings.TrimSpace(got) != "typed@example.com" || notices(a) == "" || strings.Contains(notices(a), notArrived) || !isNotSaved.MatchString(mainOf(a).words) {
		t.Errorf("ACT-R3 after a test email in the field stands %q, and the page says %q", got, mainOf(a).words)
	}
	if got := flow(t, s, "f1"); got != "email saved@example.com" {
		t.Errorf("ACT-R3 a test saves %q", got)
	}
}

// TestATestEmailThatDoesNotGo: the mail server refuses it, or there is none.
func TestATestEmailThatDoesNotGo(t *testing.T) { // ACT-AC3, E60, form.action.failed
	t.Parallel()
	refuses, _, refused, _ := mailRouter(t, &postbox.Box{Answer: func(postbox.Mail) string { return "550 zz-no such person" }})
	without, _ := testRouter(t)
	for what, r := range map[string]http.Handler{"it is refused": refuses, "there is no mail server": without} {
		v := newVisitor(t, r)
		must(t, v.signIn(v.get("/admin/login"), "admin", "admin"), http.StatusFound)
		id := madeID(v.press(v.at("/forms/new"), "Create form", typing{"Name": "Quote request"}))
		a := plainly(v.lands(v.press(v.adds(id, kindNamed(store.StepEmail)), sendATest, typing{"To": "typed@example.com"})))
		if says := notices(a); says == "" || strings.Contains(says, cameThrough) || what == "it is refused" && !strings.Contains(says, notArrived) {
			t.Errorf("ACT-AC3 %s, and the page says %q", what, says)
		}
		if got, wrong := stands(t, a, "To"); got != "typed@example.com" || wrong {
			t.Errorf("ACT-AC3 %s: in the field stands %q, marked as wrong: %v", what, got, wrong)
		}
	}
	if got := refused.Got(); len(got) != 0 {
		t.Errorf("ACT-AC3 %d emails were taken, so this tests nothing", len(got))
	}
}

// TestAnAnswerThatIsNoSuccessNamesItsNumber, in the words that are drawn.
func TestAnAnswerThatIsNoSuccessNamesItsNumber(t *testing.T) { // ACT-AC3, form.action.failed
	t.Parallel()
	net := newMemoryNetwork(t)
	sender := webhook.NewSender()
	sender.Client.Transport = net.transport()
	r, s := routerWith(t, serverDeps{webhook: sender})
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	for status, says := range map[int]string{404: "The address answered 404, not found. Check it and try again.", 410: "410", 500: "500", 429: "429"} {
		at := net.serve(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
		a := plainly(v.lands(v.press(v.adds("f1", kindNamed(store.StepWebhook)), sendATest, typing{"Address": at + "/zz"})))
		if got := notices(a); !strings.Contains(got, notArrived) || !strings.Contains(got, says) || strings.Contains(got, cameThrough) {
			t.Errorf("ACT-AC3 an answer of %d: the page says %q, want %q", status, got, notArrived+" "+says)
		}
	}
}

// TestATestThatNoPageOffersSavesNothing: a page to land on has no test, and somebody sends one.
func TestATestThatNoPageOffersSavesNothing(t *testing.T) { // ACT-R3, E64
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "new", "Quote request")
	aForm(t, s, "there", "Quote request")
	id := ofSteps(t, s, "there", "page /thanks")[0]
	for _, at := range []string{"/admin/forms/new/after/new/page", "/admin/forms/there/after/" + id} {
		a := v.lands(v.post(at, url.Values{"target": {"https://typed.example/zz"}, "show": {"own"}, "do": {"test"}}))
		if got := flow(t, s, "new") + "; " + flow(t, s, "there"); got != "; page /thanks" || strings.Contains(notices(a), "Saved.") {
			t.Errorf("ACT-R3 a test sent to %s saves %q, and the page says %q", at, got, notices(a))
		}
	}
}

// TestATestEmailEndsWithWhoeverAskedForIt, by the sender that the program really has, on an install and
// on the service: the mail server has the email and says nothing, and the one who pressed is gone. What
// ends it then is what ends it after half a minute (TestATestEmailHoldsNobodyUp). Whoever signs up to a
// waitlist is answered before any email goes.
func TestATestEmailEndsWithWhoeverAskedForIt(t *testing.T) { // ACT-R3, E60, review R4
	t.Parallel()
	for where, opens := range map[string]func(t *testing.T, box *postbox.Box) (v *visitor, to string){
		"an install": func(t *testing.T, box *postbox.Box) (*visitor, string) {
			r, s, _, _ := mailRouter(t, box)
			aForm(t, s, "f1", "Quote request")
			if err := s.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Launch", ConfirmSubject: "Hello", ConfirmBody: "You are in."}); err != nil {
				t.Fatal(err)
			}
			return admin(t, r), "one@people.example"
		},
		"the service": func(t *testing.T, box *postbox.Box) (*visitor, string) {
			h, _ := withMail(t, box)
			h.addsForm(h.acme, store.Form{ID: "f1", Name: "Quote request"})
			h.addsWaitlist(h.acme, store.Waitlist{ID: "w1", Name: "Launch", ConfirmSubject: "Hello", ConfirmBody: "You are in."})
			return h.as(h.ada, h.acme), h.ada.Username
		},
	} {
		t.Run(where, func(t *testing.T) {
			t.Parallel()
			has, free := make(chan struct{}, 9), make(chan struct{})
			v, to := opens(t, &postbox.Box{Answer: func(postbox.Mail) string {
				has <- struct{}{}
				<-free
				return ""
			}})
			waits := func(what string, on <-chan struct{}) bool {
				select {
				case <-on:
					return true
				case <-time.After(support.Hangs):
					t.Errorf("ACT-R3 %s", what)
					return false
				}
			}
			ctx, leave := context.WithCancel(t.Context())
			defer leave()
			path, form := v.fills(v.adds("f1", kindNamed(store.StepEmail)), sendATest, typing{"To": to})
			req := httptest.NewRequest(http.MethodPost, site+path, strings.NewReader(form.Encode())).WithContext(ctx)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			ended := make(chan struct{})
			var a answer
			go func() { defer close(ended); a = v.send(req) }()
			if waits("no test email comes to the mail server", has) {
				leave()
				if waits("whoever tried it is gone, and the test email goes on", ended) && strings.Contains(notices(plainly(a)), cameThrough) {
					t.Errorf("E60 a test that nobody answered is said to have arrived: %q", notices(a))
				}
			}
			joined := make(chan struct{})
			go func() {
				defer close(joined)
				newVisitor(t, v.r).post("/w/w1", url.Values{"email": {"zz@visitors.example"}})
			}()
			waits("whoever signs up waits for the mail server", joined)
			close(free)
			<-joined
			<-ended
		})
	}
}
