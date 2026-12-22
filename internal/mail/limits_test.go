package mail_test

import (
	"crypto/tls"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
)

// never is a limit no test reaches: one that ends in time went by the other.
const never = time.Hour

const maybeArrived = "The mail server did not confirm this email, so it may have arrived."

// ends sends an email with a login and these limits, and returns the reason. A
// send that never ends fails.
func ends(t *testing.T, box *postbox.Box, limits mail.Limits, text string) error {
	t.Helper()
	return sending(t, &mail.Mailer{Host: box.Host, Port: box.Port, User: "login@acme.example", Pass: "secret", From: sender, Limits: limits}, text)
}

// sending is ends for a mailer of one's own.
func sending(t *testing.T, m *mail.Mailer, text string) error {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		done <- m.SendLetter("me@example.com", "Hello", letter.Letter{Title: "Hello", Body: []letter.Span{{Text: text}}})
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(20 * time.Second):
		t.Fatalf("T10-N2 waited 20 seconds for a send with the limits %+v to end, and it had not", m.Limits)
		return nil
	}
}

// at is a server that does this at one step, and else what every server does.
func at(step, does string) func(string) string {
	return func(asked string) string {
		if asked == step {
			return does
		}
		return ""
	}
}

// T10-N2: at every step before the server has the email, and for each way it can
// stop there, the send ends as a failed try. Nothing was handed over, so nothing
// may have arrived.
func TestAServerThatStopsBeforeItHasTheEmailIsAFailedTry(t *testing.T) {
	t.Parallel()
	for _, step := range []string{"", "EHLO", "STARTTLS", "TLS", "AUTH", "MAIL", "RCPT", "DATA", "TEXT"} {
		for _, does := range []string{"hold", "endless", "end"} {
			t.Run(step+" "+does, func(t *testing.T) {
				t.Parallel()
				box := &postbox.Box{Step: at(step, does)}
				if step == "STARTTLS" || step == "TLS" {
					box.Cert = certificate(t)
				}
				text := "Hello"
				if step == "TEXT" {
					text = strings.Repeat("a", 6<<20) // 13 MB of email: more than fits on the way to a server that reads nothing
				}
				err := ends(t, postbox.Start(t, box), mail.Limits{Step: 100 * time.Millisecond, Confirm: never}, text)
				if err == nil || strings.Contains(err.Error(), maybeArrived) {
					t.Errorf("T10-N2 the send ended with %v, want a failed try", err)
				}
				if n := len(box.Got()) + len(box.Held()); n != 0 {
					t.Errorf("T10-N2 the server has %d emails", n)
				}
			})
		}
	}
}

// T10-N2: the server has the whole email, and its answer never comes. The email
// may have gone out, and whoever sent it is told so.
func TestAnEmailTheServerDoesNotConfirmMayHaveArrived(t *testing.T) {
	t.Parallel()
	for _, does := range []string{"hold", "endless", "end"} {
		t.Run(does, func(t *testing.T) {
			t.Parallel()
			box := postbox.Start(t, &postbox.Box{Answer: func(postbox.Mail) string { return does }})
			err := ends(t, box, mail.Limits{Step: never, Confirm: 100 * time.Millisecond}, "Hello")
			if err == nil || !strings.Contains(err.Error(), maybeArrived) {
				t.Errorf("T10-N2 the send ended with %v, want %q", err, maybeArrived)
			}
			if n := len(box.Held()); n != 1 {
				t.Errorf("T10-N2 the server has %d emails, want 1", n)
			}
		})
	}
}

// T10-N2: an email the server says no to has not arrived.
func TestAnEmailTheServerRefusesHasNotArrived(t *testing.T) {
	t.Parallel()
	for _, answer := range []string{"451 try later", "554 not wanted", "354 go on", "199 wait"} {
		box := postbox.Start(t, &postbox.Box{Answer: func(postbox.Mail) string { return answer }})
		err := ends(t, box, mail.Limits{}, "Hello")
		if err == nil || !strings.Contains(err.Error(), answer[4:]) || strings.Contains(err.Error(), maybeArrived) {
			t.Errorf("T10-N2 after %q the send ended with %v", answer, err)
		}
	}
}

// T10-10: every answer from 200 to 299 is a yes.
func TestAnyYesAfterTheTextMeansSent(t *testing.T) {
	t.Parallel()
	for _, answer := range []string{"250 taken", "200 ok", "251 will forward", "252 will try", "299 fine", "250-taken\r\n250 as number 7", "200-ok\r\n200 as number 7"} {
		box := postbox.Start(t, &postbox.Box{Answer: func(postbox.Mail) string { return answer }})
		if err := ends(t, box, mail.Limits{}, "Hello"); err != nil {
			t.Errorf("T10-10 after %q the send ended with %v, want it sent", answer, err)
		}
	}
}

// T10-N2: a server that looks an email over before it answers has longer for that
// than for a step.
func TestAServerHasLongerToConfirmThanForAStep(t *testing.T) {
	t.Parallel()
	const step = 2 * time.Second
	box := postbox.Start(t, &postbox.Box{Answer: func(postbox.Mail) string {
		<-time.After(step + step/4)
		return ""
	}})
	if err := ends(t, box, mail.Limits{Step: step, Confirm: never}, "Hello"); err != nil {
		t.Errorf("T10-N2 an email confirmed after more than a step was taken for %v", err)
	}
}

// T10-N2: once it is confirmed it is sent, however the talk ends.
func TestAConfirmedEmailIsSentHoweverTheTalkEnds(t *testing.T) {
	t.Parallel()
	for _, does := range []string{"hold", "endless", "end", "421 too many visitors"} {
		t.Run(does, func(t *testing.T) {
			t.Parallel()
			box := postbox.Start(t, &postbox.Box{Step: at("QUIT", does)})
			if err := ends(t, box, mail.Limits{Step: 2 * time.Second, Confirm: never}, "Hello"); err != nil || len(box.Got()) != 1 {
				t.Errorf("T10-N2 the server has %d emails, and the send ended with %v", len(box.Got()), err)
			}
		})
	}
}

// certificate is one nobody vouches for.
func certificate(t *testing.T) *tls.Certificate {
	t.Helper()
	s := httptest.NewTLSServer(nil)
	t.Cleanup(s.Close)
	return &s.TLS.Certificates[0]
}

// The login goes to the server the settings name, and in private when that server
// offers it: as Go's own smtp.SendMail does.
func TestTheLoginGoesOnlyToTheServerThatWasNamed(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var steps []string
	box := postbox.Start(t, &postbox.Box{Cert: certificate(t), Step: func(step string) string {
		mu.Lock()
		defer mu.Unlock()
		steps = append(steps, step)
		return ""
	}})
	err := ends(t, box, mail.Limits{}, "Hello")
	mu.Lock()
	defer mu.Unlock()
	if err == nil || len(box.Got()) != 0 || slices.Contains(steps, "AUTH") || !slices.Contains(steps, "TLS") {
		t.Errorf("the talk went %q and ended with %v, want it to end at the certificate", steps, err)
	}
}
