package webhook

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"syscall"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// Sender sends webhook notifications via HTTP POST.
type Sender struct {
	Client *http.Client
}

// NewSender creates a Sender with a 5-second timeout.
func NewSender() *Sender {
	return &Sender{
		Client: &http.Client{Timeout: 5 * time.Second},
	}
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
	if form.WebhookURL == "" {
		return false, nil
	}

	var payload []byte
	switch form.WebhookFormat {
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
	client.CheckRedirect = follow(form.WebhookFormat == "slack" || form.WebhookFormat == "discord", &sentOn)
	resp, err := client.Post(form.WebhookURL, "application/json", bytes.NewReader(payload))
	if err != nil {
		return false, fmt.Errorf("send webhook: %s", reason(err))
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusMovedPermanently, resp.StatusCode == http.StatusFound, resp.StatusCode == http.StatusSeeOther:
		return false, errors.New("send webhook: the address has moved; put the new one here")
	case resp.StatusCode >= 300:
		// Not what it answered: an answer may repeat the address, written in
		// any way.
		return false, fmt.Errorf("send webhook: status %d", resp.StatusCode)
	}
	return sentOn, nil
}

// sortedKeys returns the map keys in sorted order.
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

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
		SubmittedAt: time.Now().UTC().Format(time.RFC3339),
		Fields:      sub.Data,
	}
	return json.Marshal(p)
}

// --- Slack payload ---

type slackPayload struct {
	Text   string       `json:"text"`
	Blocks []slackBlock `json:"blocks"`
}

type slackBlock struct {
	Type     string      `json:"type"`
	Text     *slackText  `json:"text,omitempty"`
	Fields   []slackText `json:"fields,omitempty"`
	Elements []slackText `json:"elements,omitempty"`
}

type slackText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func buildSlack(form store.Form, sub store.Submission) ([]byte, error) {
	// Build header text, truncating at 150 chars.
	headerText := "New Submission: " + form.Name
	if len(headerText) > 150 {
		headerText = headerText[:147] + "..."
	}

	blocks := []slackBlock{
		{
			Type: "header",
			Text: &slackText{
				Type: "plain_text",
				Text: headerText,
			},
		},
	}

	// Separate short (<=128) and long (>128) fields.
	keys := sortedKeys(sub.Data)
	var shortPairs []slackText // pairs: label then value
	for _, k := range keys {
		v := sub.Data[k]
		if len(v) <= 128 {
			shortPairs = append(shortPairs, slackText{Type: "mrkdwn", Text: "*" + k + "*"})
			shortPairs = append(shortPairs, slackText{Type: "mrkdwn", Text: v})
		} else {
			// Long field gets its own full-width section block.
			fullText := "*" + k + "*\n" + v
			blocks = append(blocks, slackBlock{
				Type: "section",
				Text: &slackText{Type: "mrkdwn", Text: fullText},
			})
		}
	}

	// Emit short fields in groups of max 10 (5 key-value pairs).
	// Slack section fields accept up to 10 items.
	for i := 0; i < len(shortPairs); i += 10 {
		end := i + 10
		if end > len(shortPairs) {
			end = len(shortPairs)
		}
		blocks = append(blocks, slackBlock{
			Type:   "section",
			Fields: shortPairs[i:end],
		})
	}

	// Context footer.
	date := time.Now().UTC().Format("2006-01-02")
	blocks = append(blocks, slackBlock{
		Type: "context",
		Elements: []slackText{
			{Type: "mrkdwn", Text: "via Formward \u2022 " + date},
		},
	})

	p := slackPayload{
		Text:   "New submission: " + form.Name,
		Blocks: blocks,
	}
	return json.Marshal(p)
}

// --- Discord payload ---

type discordPayload struct {
	Username string         `json:"username"`
	Embeds   []discordEmbed `json:"embeds"`
}

type discordEmbed struct {
	Title     string         `json:"title"`
	Color     int            `json:"color"`
	Timestamp string         `json:"timestamp"`
	Footer    discordFooter  `json:"footer"`
	Fields    []discordField `json:"fields"`
}

type discordFooter struct {
	Text string `json:"text"`
}

type discordField struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline"`
}

func buildDiscord(form store.Form, sub store.Submission) ([]byte, error) {
	keys := sortedKeys(sub.Data)
	if len(keys) > 25 {
		keys = keys[:25]
	}

	fields := make([]discordField, 0, len(keys))
	for _, k := range keys {
		v := sub.Data[k]
		// Truncate values at 1024 chars.
		if len(v) > 1024 {
			v = v[:1021] + "..."
		}
		fields = append(fields, discordField{
			Name:   k,
			Value:  v,
			Inline: len(v) <= 64,
		})
	}

	embed := discordEmbed{
		Title:     "New Submission: " + form.Name,
		Color:     5793266,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Footer:    discordFooter{Text: "Formward"},
		Fields:    fields,
	}

	p := discordPayload{
		Username: "Formward",
		Embeds:   []discordEmbed{embed},
	}
	return json.Marshal(p)
}
