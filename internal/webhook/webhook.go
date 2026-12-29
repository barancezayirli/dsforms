package webhook

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/store"
)

// Sender sends webhook notifications via HTTP POST.
type Sender struct {
	Client  *http.Client
	guarded bool // see NewGuardedSender
}

// NewSender creates an install's Sender, whose webhook may lead into the home network. It has
// 5 seconds for a message.
func NewSender() *Sender {
	return &Sender{Client: reach.Client(reach.Guard{Open: true})}
}

// NewGuardedSender creates a Sender that connects only to what g lets through. It gives
// one sentence for whatever went wrong, and writes to the log what it was.
func NewGuardedSender(g reach.Guard) *Sender {
	return &Sender{Client: reach.Client(g), guarded: true}
}

// errUntold is all that the guarded sender says of a failure.
var errUntold = errors.New("the message could not be delivered to this address")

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

// reason says why a request failed in words of our own, those of every call to an address
// that somebody typed.
func reason(err error) string {
	if errors.Is(err, errCircles) {
		return errCircles.Error()
	}
	return reach.Reason(err)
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
		// The number of an answer is told all the same: the guard let the address through.
		var answered *statusError
		told := s.log(form, sub, err)
		if errors.As(err, &answered) {
			told = untoldAnswer{told, answered.code}
		}
		return false, told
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
	if errors.Is(err, reach.ErrRefused) {
		return false, fmt.Errorf("send webhook: %w", reach.ErrRefused) // and nothing about what stands there
	}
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

// Answered is the number of the answer.
func (e *statusError) Answered() int { return e.code }

// untoldAnswer says what errUntold says, and still the number of the answer.
type untoldAnswer struct {
	error
	code int
}

// Answered is the number of the answer.
func (e untoldAnswer) Answered() int { return e.code }

func (e untoldAnswer) Unwrap() error { return e.error }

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
