package handler

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/store"
)

// chatAnswers is a chat that answers a test message in one way. It keeps what
// it was sent.
type chatAnswers struct {
	sentOn bool
	err    error
	got    []webhookCall
}

func (c *chatAnswers) Send(form store.Form, sub store.Submission) error {
	c.got = append(c.got, webhookCall{Form: form, Sub: sub})
	return c.err
}

func (c *chatAnswers) Try(form store.Form, sub store.Submission) (bool, error) {
	return c.sentOn, c.Send(form, sub)
}

// "Test webhook" says how it went, to a person on the settings page and to a
// script as JSON, and it sends nothing where there is nothing to send to.
func TestATestMessageSaysHowItWent(t *testing.T) { // T15-AC2
	t.Parallel()
	in, _ := newFilled(t) // f1 has a chat address, f2 has none
	refused := errors.New("webhook returned status 410")
	for _, tt := range []struct {
		name, form string
		chat       *chatAnswers
		sent       int
		kind       string
		page, json string // the words, of which the script's have no "Failed: "
	}{
		{"it arrived", "f1", &chatAnswers{}, 1, "success", "Delivered.", "Delivered."},
		{"it was sent on", "f1", &chatAnswers{sentOn: true}, 1, "success",
			"Delivered. The address answered by sending us on, so check that the message arrived.",
			"Delivered. The address answered by sending us on, so check that the message arrived."},
		{"it was refused", "f1", &chatAnswers{err: refused}, 1, "error", "Failed: webhook returned status 410", "webhook returned status 410"},
		{"no address", "f2", &chatAnswers{}, 0, "error", "Failed: No webhook configured", "No webhook configured"},
		{"nothing to send with", "f1", nil, 0, "error", "Failed: webhook sender not configured", "webhook sender not configured"},
	} {
		in.forms.Webhook = nil
		if tt.chat != nil {
			in.forms.Webhook = tt.chat
		}
		path := "/admin/forms/" + tt.form + "/test-webhook"

		began := time.Now().Truncate(time.Second) // a message is kept with whole seconds
		asked := httptest.NewRequest("POST", path, nil)
		asked.Header.Set("Accept", "text/html,*/*;q=0.8")
		a := in.do(asked)
		if a.code != 303 || a.to != "/admin/forms/"+tt.form+"/after" || a.kind != tt.kind || a.told != tt.page {
			t.Errorf("T15-AC2 %s, in a browser: %d to %q, told %q %q; want the settings with %q %q", tt.name, a.code, a.to, a.kind, a.told, tt.kind, tt.page)
		}

		if tt.sent > 0 {
			if at := tt.chat.got[0].Sub.CreatedAt; at.Before(began) || at.After(time.Now()) {
				t.Errorf("GRD-AC26 %s: the test message was sent at %v, want the time of the test, after %v", tt.name, at, began)
			}
		}

		a = in.post(path, nil)
		var said struct {
			Success        bool
			Message, Error string
		}
		if err := json.Unmarshal([]byte(a.body), &said); err != nil {
			t.Errorf("T15-AC2 %s, in a script: no JSON: %q", tt.name, a.body)
		}
		if ok := tt.kind == "success"; a.code != 200 || said.Success != ok || said.Message+said.Error != tt.json || (said.Error == "") != ok {
			t.Errorf("T15-AC2 %s, in a script: %d %+v, want %v with %q", tt.name, a.code, said, ok, tt.json)
		}
		if tt.chat != nil && len(tt.chat.got) != 2*tt.sent {
			t.Errorf("T15-AC2 %s: %d messages were sent for 2 tries, want %d", tt.name, len(tt.chat.got), 2*tt.sent)
		}
		if tt.sent > 0 {
			if got := tt.chat.got[0]; got.Form.WebhookURL != "https://hooks.example/a" || got.Sub.Data["message"] == "" {
				t.Errorf("T15-AC2 %s: it sent %+v", tt.name, got)
			}
		}
	}
	// A form that is gone, and one that can't be read, are not the same.
	in.forms.Webhook = &chatAnswers{}
	q := dbfail.Watch(t, in.s.DB())
	for _, accept := range []string{"text/html", "application/json"} {
		for path, want := range map[string]int{"/admin/forms/never/test-webhook": 404, "/admin/forms/f1/test-webhook": 500} {
			asked := httptest.NewRequest("POST", path, nil)
			asked.Header.Set("Accept", accept)
			var a answered
			var refused func(n int) bool
			if want == 500 {
				refused = func(n int) bool { return n == 1 }
			}
			q.During(refused, func() { a = in.do(asked) })
			if a.code != want || strings.Contains(a.body, dbfail.Word) || strings.Contains(a.body, "{") != (accept == "application/json") {
				t.Errorf("T15-AC2 %s for %s: %d %q, want %d without the database's words", path, accept, a.code, a.body, want)
			}
		}
	}
	if n := len(in.forms.Webhook.(*chatAnswers).got); n != 0 {
		t.Errorf("T15-AC2 %d messages were sent for a form that was not found", n)
	}
}
