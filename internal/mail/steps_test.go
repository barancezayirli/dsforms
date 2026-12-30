package mail_test

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
)

// The email of a step (T32 of phase 4; ACT-AC8, ACT-AC12, E4).

func TestAStepSendsTheEmailOfBefore(t *testing.T) { // ACT-AC8, ACT-R4
	t.Parallel()
	m, box := mailer(t)
	form := store.Form{ID: "f1", Name: "Quote request", EmailTo: "me@example.com"}
	if err := m.SendNotification(form, ada); err != nil {
		t.Fatal(err)
	}
	form.EmailTo = "other@example.com" // the run alone says to whom it goes
	out := m.Do(t.Context(), store.Run{ID: "r1", Kind: store.StepEmail, Target: "me@example.com"}, steps.Message{Form: form, Submission: ada})
	if out.Is != steps.Done || out.Said == "" {
		t.Errorf("ACT-AC8 it ends as %+v, want done, with a sentence", out)
	}
	both := box.Wait(t, 2)
	was, is := both[0].Open(t), both[1].Open(t)
	if is.To != was.To || is.From != was.From || is.Subject != was.Subject || is.Text != was.Text || is.HTML != was.HTML || is.Header.Get("Date") != was.Header.Get("Date") {
		t.Errorf("ACT-AC8 it is\n%s\nand was\n%s", is.Raw, was.Raw)
	}
}

// TestWhichAnswersOfAMailServerAreTriedAgain: one that says no for good is not asked again, and an
// email that may have arrived is not sent twice.
func TestWhichAnswersOfAMailServerAreTriedAgain(t *testing.T) { // ACT-AC12, ACT-R7, E4
	t.Parallel()
	for name, tc := range map[string]struct {
		step   func(string) string
		answer string
		want   steps.Is
	}{
		"no such person":     {at("RCPT", "550 no zz-person"), "", steps.Refused},
		"not now":            {at("RCPT", "451 later, zz-person"), "", steps.Failed},
		"the box is full":    {at("RCPT", "452 full"), "", steps.Failed},
		"busy at the door":   {at("", "421 busy"), "", steps.Failed},
		"it hangs up":        {at("MAIL", "end"), "", steps.Failed},
		"it may have it":     {nil, "end", steps.Done},
		"it says no at last": {nil, "554 not wanted", steps.Refused},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			box := &postbox.Box{Step: tc.step, Answer: func(postbox.Mail) string { return tc.answer }}
			m, _ := mailer(t, box)
			out := m.Do(t.Context(), store.Run{ID: "r1", Kind: store.StepEmail, Target: "me@example.com"},
				steps.Message{Form: store.Form{ID: "f1", Name: "Quote request"}, Submission: ada})
			if out.Is != tc.want || out.Said == "" {
				t.Errorf("ACT-AC12 it ends as %+v, want %v, with a sentence", out, tc.want)
			}
			if strings.Contains(out.Said, "me@example.com") {
				t.Errorf("ACT-R5 it says %q, which has the address in it", out.Said)
			}
		})
	}
}

// refusals are the steps of the talk at which a mail server can say no, as postbox names them, and what
// a no for good to each is about. Until it was told the address it can only be about us, such as a
// password that somebody changed: that is tried again, as if the server was away.
var refusals = []struct {
	name, step string
	want       steps.Is // after a 5xx; after a 4xx all of them are tried again
}{
	{"the greeting", "", steps.Failed},
	{"the hello", "EHLO", steps.Failed}, // and HELO, which follows a no to it
	{"the start of TLS", "STARTTLS", steps.Failed},
	{"the login", "AUTH", steps.Failed},
	{"the sender", "MAIL", steps.Failed},
	{"the address", "RCPT", steps.Refused},
	{"the start of the text", "DATA", steps.Refused},
	{"the text", "TEXT", steps.Refused}, // to its last line, as Answer of a Box says it
}

// sendsWithLogin are the ways in which an email leaves, for a mailer that logs in.
var sendsWithLogin = map[string]func(t *testing.T, m *mail.Mailer) steps.Outcome{
	"a step": func(t *testing.T, m *mail.Mailer) steps.Outcome {
		return m.Do(t.Context(), store.Run{ID: "r1", Kind: store.StepEmail, Target: "me@example.com"},
			steps.Message{Form: store.Form{ID: "f1", Name: "Quote request"}, Submission: ada})
	},
	"a letter": func(_ *testing.T, m *mail.Mailer) steps.Outcome {
		return steps.Result(m.SendLetter("me@example.com", "Hello", letter.Letter{Title: "Hello"}))
	},
	"to an address outside": func(t *testing.T, m *mail.Mailer) steps.Outcome {
		return steps.Result(m.SendingOutside(t.Context())(ofContact, ada, "“Acme”", endsThem))
	},
}

func TestOnlyANoAboutTheAddressGivesAnEmailUpAtOnce(t *testing.T) { // ACT-AC12, ACT-R7, E3, E4
	t.Parallel()
	const secret = "zz-secret"
	for _, one := range refusals {
		// The link stands in it as well: what takes it out again must not take out what the no is about.
		for code, want := range map[string]steps.Is{"550": one.want, "535": one.want, "451": steps.Failed, "421": steps.Failed} {
			says := code + " no " + login + " " + secret + " " + endsThem
			for how, sends := range sendsWithLogin {
				t.Run(one.name+" "+code+" "+how, func(t *testing.T) {
					t.Parallel()
					box := &postbox.Box{Step: func(asked string) string {
						if asked == one.step && asked != "TEXT" || one.step == "EHLO" && asked == "HELO" {
							return says
						}
						return ""
					}}
					switch one.step {
					case "STARTTLS":
						box.Cert = certificate(t)
					case "TEXT":
						box.Answer = func(postbox.Mail) string { return says }
					}
					m, _ := mailer(t, box)
					m.User, m.Pass = login, secret
					out := sends(t, m)
					if out.Is != want || out.Err == nil || !strings.Contains(out.Err.Error(), code) {
						t.Errorf("ACT-AC12 it ends as %v (%v), want %v and the answer %s", out.Is, out.Err, want, code)
					}
					run := store.Run{Kind: store.StepEmail, State: store.RunFails, Why: store.WhyTries, Said: out.Said}
					here, hosted := steps.Reason(run, false), steps.Reason(run, true)
					if one.step == "AUTH" && here != "The mail server refused the login" {
						t.Errorf("ACT-AC12 the reason is %q, want %q", here, "The mail server refused the login")
					}
					if low := strings.ToLower(hosted); hosted == "" || strings.Contains(low, "server") || strings.Contains(low, "login") {
						t.Errorf("ACT-AC12 on the hosted service the reason is %q, want one that speaks of no server and no login", hosted)
					}
					for _, says := range []string{here, hosted, out.Said} {
						if says == "" || strings.Contains(says, login) || strings.Contains(says, secret) || strings.Contains(says, "/notify/") {
							t.Errorf("ACT-R5 the reason is %q, want one without the login, the password and the link", says)
						}
					}
				})
			}
		}
	}
}

// TestEveryStepOfTheTalkHasItsRefusal has the server write down what it is asked: a step that the talk
// gets one day stands in the table above too.
func TestEveryStepOfTheTalkHasItsRefusal(t *testing.T) { // ACT-AC12, E4
	t.Parallel()
	never := map[string]string{
		"TLS":  "no answer in words, only a line that ends",
		"QUIT": "the email has gone by then",
	}
	var mu sync.Mutex
	var asked []string
	for _, private := range []bool{false, true} {
		box := &postbox.Box{Step: func(step string) string {
			mu.Lock()
			defer mu.Unlock()
			asked = append(asked, step)
			return ""
		}}
		if private {
			box.Cert = certificate(t) // nobody vouches for it, so the talk ends there
		}
		m, _ := mailer(t, box)
		m.User, m.Pass = login, "zz-secret"
		if err := sending(t, m, "Hello"); (err != nil) != private {
			t.Fatalf("the send ends with %v", err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	for _, one := range refusals {
		if !slices.Contains(asked, one.step) {
			t.Errorf("ACT-AC12 the talk has no %q, which the table has: %q", one.step, asked)
		}
		never[one.step] = one.name
	}
	for _, step := range asked {
		if never[step] == "" {
			t.Errorf("ACT-AC12 at %q the server can say no, and the table doesn't say what that is about", step)
		}
	}
}
