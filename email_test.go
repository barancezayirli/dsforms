package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/broadcaster"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// mailRouter is the whole program with its email set up, to a mail server on
// this computer. The worker sends when a test runs it.
func mailRouter(t *testing.T) (*chi.Mux, *store.Store, *postbox.Box, *broadcaster.Worker) {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	templates, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	box := postbox.Open(t)
	m := &mail.Mailer{Host: box.Host, Port: box.Port, From: "Boxworks <hello@boxworks.example>", BaseURL: site}
	worker := &broadcaster.Worker{Store: s, Mailer: m, BatchSize: 10, MaxAttempts: 3}
	return routes(serverDeps{
		store: s, templates: templates, mailer: m, sendMailer: m, worker: worker,
		cfg: config.Config{BaseURL: site, SecretKey: strings.Repeat("a", 32), RateBurst: 100, RatePerMinute: 600},
	}), s, box, worker
}

// pressed is the page behind the nth link of an email, the button first, for
// someone who is signed out and signs in on the way.
func pressed(t *testing.T, r http.Handler, e postbox.Email, n int) answer {
	t.Helper()
	links := e.Page.Links()
	if len(links) != 2 || !strings.HasPrefix(links[n], site+"/") {
		t.Fatalf("GRD-AC36 the email has the links %q", links)
	}
	path := strings.TrimPrefix(links[n], site)
	v := newVisitor(t, r)
	asked := must(t, v.get(path), http.StatusFound)
	in := v.signIn(must(t, v.get(asked.to), http.StatusOK), "admin", "admin")
	if in.status != http.StatusFound || in.to != path {
		t.Fatalf("GRD-AC36 after signing in the browser goes to %q (%d), want %q", in.to, in.status, path)
	}
	return must(t, v.get(in.to), http.StatusOK)
}

// GRD-AC36
func TestTheButtonOfAnEmailOpensThatMessage(t *testing.T) {
	t.Parallel()
	r, s, box, _ := mailRouter(t)
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"}); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"The one I mean", "Another one"} {
		must(t, newVisitor(t, r).post("/f/f1", url.Values{"name": {"Ada"}, "message": {text}}), http.StatusFound)
	}
	for _, m := range box.Wait(t, 2) {
		e := m.Open(t)
		if !strings.Contains(e.Text, "The one I mean") {
			continue
		}
		page := pressed(t, r, e, 0)
		if !strings.Contains(page.words, "The one I mean") {
			t.Errorf("GRD-AC36 the button opens another page: %.500s", page.words)
		}
		// "Change it" opens that form's settings, where the address is.
		if settings := pressed(t, r, e, 1); !strings.Contains(settings.body, `value="me@example.com"`) {
			t.Errorf("GRD-AC36 \"Change it\" opens another page: %.500s", settings.words)
		}
		return
	}
	t.Error("no email is about the first message")
}

// GRD-AC36: a message that was held first is told about when it is let through.
func TestTheButtonOpensAMessageThatWasHeld(t *testing.T) {
	t.Parallel()
	r, s, box, _ := mailRouter(t)
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateHeldSubmission(store.Submission{ID: "h1", FormID: "f1", Data: map[string]string{"name": "Ada", "message": "A real one"}, CreatedAt: time.Now()}, 6, 6, nil); err != nil {
		t.Fatal(err)
	}
	must(t, admin(t, r).post("/admin/quarantine/h1/restore", nil), http.StatusSeeOther)
	box.Wait(t, 1)
	e := box.Only(t)
	e.Says(t, "Ada wrote to you", "in Contact", "A real one")
	if page := pressed(t, r, e, 0); !strings.Contains(page.words, "A real one") {
		t.Errorf("GRD-AC36 the button opens another page: %.500s", page.words)
	}
}

// GRD-R21, GRD-R14: the same words in the confirmation and in an email to
// everyone give a person the same email, whatever they typed.
func TestTheConfirmationAndABroadcastFillInAlike(t *testing.T) {
	t.Parallel()
	const subject, body = "Hi {{name}}, number {{position}}", "{{name}}, {{email}}: {{position}} {{unknown}}\r\n\r\nSee https://boxworks.example/a."
	for _, fields := range []url.Values{
		{"name": {"Hannah"}}, {"Name": {"Hannah"}}, {"full_name": {"Hannah"}}, {}, {"name": {" "}},
		{"name": {"{{email}} <b>https://evil.example</b>\r\nBcc: eve@evil.example"}},
	} {
		r, s, box, worker := mailRouter(t)
		if err := s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Workshop & places", ConfirmSubject: subject, ConfirmBody: body}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.CreateEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "first@example.com"}); err != nil {
			t.Fatal(err)
		}
		fields.Set("email", "hannah@example.com")
		must(t, newVisitor(t, r).post("/w/wl", fields), http.StatusFound)
		confirmation := box.Wait(t, 1)[0].Open(t)

		must(t, admin(t, r).post("/admin/waitlists/wl/broadcast", url.Values{"subject": {subject}, "body": {body}}), http.StatusFound)
		if _, err := worker.RunOnce(); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, m := range box.Wait(t, 3)[1:] {
			e := m.Open(t)
			if e.To.Address != "hannah@example.com" {
				continue
			}
			found = true
			if e.Subject != confirmation.Subject || e.Text != confirmation.Text || e.HTML != confirmation.HTML {
				t.Errorf("GRD-R21 with %v the broadcast is\n%s\n%s\nand the confirmation\n%s\n%s", fields, e.Subject, e.Text, confirmation.Subject, confirmation.Text)
			}
		}
		if !found {
			t.Errorf("GRD-R21 with %v the broadcast did not reach the person who joined", fields)
		}
	}
}

// GRD-R14: without a mail server nothing is sent, and nothing is lost.
func TestWithoutEmailEverythingIsKept(t *testing.T) {
	t.Parallel()
	r, s := testRouter(t)
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com", SpamThreshold: 6}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Places", ConfirmSubject: "Hi", ConfirmBody: "Hi"}); err != nil {
		t.Fatal(err)
	}
	v := newVisitor(t, r)
	must(t, v.post("/f/f1", url.Values{"name": {"Ada"}, "message": {"Hello"}}), http.StatusFound)
	must(t, v.post("/f/f1", url.Values{"name": {"Bot"}, "message": {"[url=https://evil.example]x[/url] [url=https://evil.example]y[/url] <a href=x>z</a>"}}), http.StatusFound)
	must(t, v.post("/w/wl", url.Values{"email": {"hannah@example.com"}, "name": {"Hannah"}}), http.StatusFound)

	kept, err := s.ListSubmissions("f1")
	if err != nil || len(kept) != 1 || kept[0].Data["message"] != "Hello" {
		t.Errorf("GRD-R14 the messages are %+v (%v)", kept, err)
	}
	if n, err := s.HeldCount(); n != 1 || err != nil {
		t.Errorf("GRD-R14 %d messages are held (%v), want 1", n, err)
	}
	people, err := s.ListEntries("wl")
	if err != nil || len(people) != 1 || people[0].Data["name"] != "Hannah" {
		t.Errorf("GRD-R14 the signups are %+v (%v)", people, err)
	}
}
