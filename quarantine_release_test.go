package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/webhook"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// "Not spam" (T11): what is sent, and what is said of it.

// mailbox is a place that notifications are sent to: the message of each.
type mailbox chan string

func (m mailbox) SendNotification(_ store.Form, sub store.Submission) error {
	m <- sub.ID
	return nil
}

// Send is a chat message in place of an email.
func (m mailbox) Send(form store.Form, sub store.Submission) error {
	return m.SendNotification(form, sub)
}

// until reads the mailbox until the notification of a message is there, and
// returns how often each came by then.
func (m mailbox) until(t *testing.T, id string) map[string]int {
	t.Helper()
	got := map[string]int{}
	late := time.After(support.Hangs)
	for got[id] == 0 {
		select {
		case one := <-m:
			got[one]++
		case <-late:
			t.Fatalf("no email of %q after %v, only of %v", id, support.Hangs, got)
		}
	}
	return got
}

func TestNotSpamPressedTwiceSendsOneEmail(t *testing.T) { // GRD-AC23
	t.Parallel()
	mails := make(mailbox, 200)
	r, s := testRouterWith(t, func(d *serverDeps) { d.mailer = mails })
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"}); err != nil {
		t.Fatal(err)
	}
	windows := []*visitor{admin(t, r), admin(t, r)}
	inInbox := regexp.MustCompile(`(?i)\balready\b.*\bin the inbox\b`)
	for i := range 20 {
		id := fmt.Sprintf("f1-%d", i+1)
		held(t, s, "f1", id, time.Hour, map[string]string{"email": id + "@example.com"}) // alone, so that each page is short
		path := "/admin/quarantine/" + id + "/restore"
		var both [2]answer
		var wait sync.WaitGroup
		for w, v := range windows {
			wait.Go(func() { both[w] = v.post(path, nil) })
		}
		wait.Wait()
		already := 0
		for w, v := range windows {
			if a := said(t, v, both[w]); inInbox.MatchString(notices(a)) {
				already++
			} else if !onItsWay.MatchString(notices(a)) {
				t.Errorf("GRD-AC23 %s, pressed in two windows: one says %q", path, notices(a))
			}
		}
		if already != 1 {
			t.Errorf("GRD-AC23 %s, pressed in two windows: %d say that it is in the inbox already, want one", path, already)
		}
	}
	if a := said(t, windows[0], windows[0].post("/admin/quarantine/f1-1/restore", nil)); !inInbox.MatchString(notices(a)) {
		t.Errorf("GRD-AC23 pressed once more it says %q", notices(a))
	}
	got := map[string]int{}
	for i := range 20 {
		if id := fmt.Sprintf("f1-%d", i+1); got[id] == 0 {
			for k, n := range mails.until(t, id) {
				got[k] += n
			}
		}
	}
	held(t, s, "f1", "f1-21", time.Hour, map[string]string{"email": "f1-21@example.com"})
	must(t, windows[0].post("/admin/quarantine/f1-21/restore", nil), 303)
	for k, n := range mails.until(t, "f1-21") {
		got[k] += n
	}
	for id, n := range got {
		if n != 1 {
			t.Errorf("GRD-AC23 %d emails of %s went out, want one", n, id)
		}
	}
	if len(got) != 21 {
		t.Errorf("GRD-AC23 emails of %d messages went out, want 21", len(got))
	}
}

var onItsWay = regexp.MustCompile(`(?i)\bnotifications?\b.*\bon (?:its|their) way\b`)

func TestNotSpamSaysWhatWasDone(t *testing.T) { // GRD-D18, spam.quarantine.9
	t.Parallel()
	const chat = "https://hooks.example.com/a"
	for _, tt := range []struct {
		name            string
		mailer          bool
		to, chat        string
		alreadyNotified bool
		emails, chats   bool // what goes out
	}{
		{name: "email is set up", mailer: true, to: "me@example.com", emails: true},
		{name: "email is not set up", to: "me@example.com"},
		{name: "the form tells nobody", mailer: true},
		{name: "a chat address alone", mailer: true, chat: chat, chats: true},
		{name: "a chat address, and email is not set up", to: "me@example.com", chat: chat, chats: true},
		{name: "both", mailer: true, to: "me@example.com", chat: chat, emails: true, chats: true},
		{name: "it was in the inbox once, and all went out then", mailer: true, to: "me@example.com", chat: chat, alreadyNotified: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mails, chats := make(mailbox, 10), make(mailbox, 10)
			r, s := testRouterWith(t, func(d *serverDeps) {
				d.webhook = chats
				if tt.mailer {
					d.mailer = mails
				}
			})
			if err := s.CreateForm(store.Form{ID: "f1", Name: "Spring <b>open</b> day", EmailTo: tt.to, WebhookURL: tt.chat, WebhookFormat: "slack"}); err != nil {
				t.Fatal(err)
			}
			v := admin(t, r)
			// From where it is read, and picked in the list.
			for id, part := range map[string]*regexp.Regexp{"read": openedAt, "picked": pickedBar} {
				held(t, s, "f1", id, time.Hour, map[string]string{"name": "Ada"})
				if tt.alreadyNotified {
					if _, err := s.DB().Exec("UPDATE submissions SET notified = 1 WHERE id = ?", id); err != nil {
						t.Fatal(err)
					}
				}
				var ticked []string
				if id == "picked" {
					ticked = []string{id}
				}
				open := must(t, v.get("/admin/quarantine?sel="+id), 200)
				// The words under the buttons promise what will be done (T11's A11).
				if promises := strings.Contains(heldPanel(t, open).words, "notification"); promises != (tt.emails || tt.chats) {
					t.Errorf("GRD-D18 before it: the panel speaks of a notification: %v, and one is sent: %v", promises, tt.emails || tt.chats)
				}
				page := must(t, said(t, v, press(t, v, open, part, "Not spam", ticked...)), 200)
				says := notices(page)
				if id == "read" && !strings.Contains(says, "Spring <b>open</b> day") || !strings.Contains(says, "unread") {
					t.Errorf("GRD-D18 %s: it says %q, and not that the message is unread in its form", id, says)
				}
				if tt.emails {
					mails.until(t, id)
				}
				if tt.chats {
					chats.until(t, id)
				}
				if tt.emails || tt.chats {
					if !onItsWay.MatchString(says) {
						t.Errorf("GRD-D18 %s: it says %q, and not that the notification is on its way", id, says)
					}
				} else if regexp.MustCompile(`(?i)notif|email|chat`).MatchString(says) {
					t.Errorf("GRD-D18 %s: it says %q, and nothing is sent", id, says)
				}
				if noLongerHeld.MatchString(page.words) {
					t.Errorf("GRD-D18 the page after it says that the message is no longer held: %q", mainOf(page).words)
				}
				if got := whereIs(t, s, id); got != "inbox, unread" {
					t.Errorf("GRD-D18 the message is %s, want it unread in its form", got)
				}
			}
		})
	}
}

// TestAReleasedMessageSaysWhenItWasSent: the owner's own program is told of it by the
// real webhook, and the time is that of the message, not that of "Not spam".
func TestAReleasedMessageSaysWhenItWasSent(t *testing.T) { // GRD-AC23, fix-end R3
	t.Parallel()
	got := make(chan string, 10)
	chat := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var sent struct {
			At string `json:"submitted_at"`
		}
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			t.Error(err)
		}
		got <- sent.At
	}))
	defer chat.Close()
	r, s := testRouterWith(t, func(d *serverDeps) { d.webhook = webhook.NewSender() })
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", WebhookURL: chat.URL}); err != nil {
		t.Fatal(err)
	}
	held(t, s, "f1", "waited", 50*time.Hour, map[string]string{"name": "Ada"})
	was, err := s.GetSubmission("waited")
	if err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	must(t, said(t, v, press(t, v, must(t, v.get("/admin/quarantine?sel=waited"), 200), openedAt, "Not spam")), 200)
	at := support.Within(t, support.Hangs, got, "GRD-AC23 the webhook to be told")
	if want := was.CreatedAt.UTC().Format(time.RFC3339); at != want {
		t.Errorf("GRD-AC26 the webhook says that it was sent at %s, want %s", at, want)
	}
}
