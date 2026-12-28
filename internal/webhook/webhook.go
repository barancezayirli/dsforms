package webhook

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"syscall"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// Sender sends webhook notifications via HTTP POST.
type Sender struct {
	Client  *http.Client
	guarded bool // see NewGuardedSender
}

// limit is how long one webhook has, from the lookup of its name to the answer.
const limit = 5 * time.Second

// NewSender creates a Sender with a 5-second timeout.
func NewSender() *Sender {
	return &Sender{
		Client: &http.Client{Timeout: limit, Transport: transport()},
	}
}

// transport is a copy of the default one that keeps no connection: on a kept one,
// net/http writes what the other side sends unasked to the log, in its words.
func transport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DisableKeepAlives = true
	return t
}

var errCircles = errors.New("it was passed on to another address too many times")

// follow says which redirects are followed. 307 and 308 send the message again.
// 301, 302 and 303 only open the new address, so a chat has not got the message:
// their answer is handed back as it is. Some other targets take the message and
// then answer 302 or 303, so for a plain JSON address those two are followed,
// as 1.3.0 did, and sentOn says so. The address a message came from works like a
// password, and is not told to the next one.
func follow(chat bool, sentOn *bool) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		req.Header.Del("Referer")
		switch req.Response.StatusCode {
		case http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		case http.StatusFound, http.StatusSeeOther:
			if chat {
				return http.ErrUseLastResponse
			}
			*sentOn = true
		default:
			return http.ErrUseLastResponse
		}
		if len(via) >= 10 {
			return errCircles
		}
		return nil
	}
}

// reason says why a request failed in words of our own. A chat address works
// like a password, and the errors of net/http repeat it, its server and where it
// leads to, so none of their words are passed on.
func reason(err error) string {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var timed interface{ Timeout() bool }
	switch {
	case errors.Is(err, errRefused):
		return errRefused.Error()
	case errors.Is(err, errUnread):
		return errUnread.Error()
	case errors.Is(err, errCircles):
		return errCircles.Error()
	case errors.As(err, &timed) && timed.Timeout():
		return "it did not answer in time"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.As(err, &dns):
		return "the server's name was not found"
	case errors.As(err, &cert):
		return "its certificate is not trusted"
	}
	return "the address could not be reached"
}

// Send dispatches a webhook for the given form and submission.
// It selects the payload format based on form.WebhookFormat.
func (s *Sender) Send(form store.Form, sub store.Submission) error {
	_, err := s.Try(form, sub)
	return err
}

// Try sends a message as Send does, and says too whether it was delivered to an
// address that answered by sending us on with 302 or 303, so that nobody can
// tell for sure that the message was taken.
func (s *Sender) Try(form store.Form, sub store.Submission) (sentOn bool, err error) {
	sentOn, err = s.tryOnce(context.Background(), form, sub, "")
	if err != nil && s.guarded {
		return false, s.log(form, sub, err)
	}
	return sentOn, err
}

// log writes why a guarded sender failed, and gives what may be told of it: whoever chose the
// address would learn from the reason what stands there.
func (s *Sender) log(form store.Form, sub store.Submission, err error) error {
	log.Printf("webhook of form %s: %v (submission %s)", form.ID, err, sub.ID)
	return errUntold
}

func (s *Sender) tryOnce(ctx context.Context, form store.Form, sub store.Submission, run string) (sentOn bool, err error) {
	if form.WebhookURL == "" {
		return false, nil
	}

	var payload []byte
	as := form.SentAs()
	switch as {
	case "slack":
		payload, err = buildSlack(form, sub)
	case "discord":
		payload, err = buildDiscord(form, sub)
	default:
		payload, err = buildGeneric(form, sub)
	}
	if err != nil {
		return false, fmt.Errorf("build webhook payload: %w", err)
	}

	// A copy, so that what is followed can differ from one form to the next.
	client := *s.Client
	client.CheckRedirect = follow(as != "generic", &sentOn)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, form.WebhookURL, bytes.NewReader(payload))
	if err != nil {
		return false, fmt.Errorf("send webhook: %s", reason(err))
	}
	req.Header.Set("Content-Type", "application/json")
	if run != "" {
		req.Header.Set("Formward-Run", run)
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, fmt.Errorf("send webhook: %s", reason(err))
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusMovedPermanently, resp.StatusCode == http.StatusFound, resp.StatusCode == http.StatusSeeOther:
		return false, &statusError{resp.StatusCode, "send webhook: the address has moved; put the new one here"}
	case resp.StatusCode >= 300:
		// Not what it answered: an answer may repeat the address, written in
		// any way.
		return false, &statusError{resp.StatusCode, fmt.Sprintf("send webhook: status %d", resp.StatusCode)}
	}
	return sentOn, nil
}

// statusError is an answer that did not take the message.
type statusError struct {
	code int
	text string
}

func (e *statusError) Error() string { return e.text }

// --- Generic payload ---

type genericPayload struct {
	FormName    string            `json:"form_name"`
	FormID      string            `json:"form_id"`
	SubmittedAt string            `json:"submitted_at"`
	Fields      map[string]string `json:"fields"`
}

func buildGeneric(form store.Form, sub store.Submission) ([]byte, error) {
	p := genericPayload{
		FormName:    form.Name,
		FormID:      form.ID,
		SubmittedAt: sub.CreatedAt.UTC().Format(time.RFC3339),
		Fields:      sub.Data,
	}
	return json.Marshal(p)
}
