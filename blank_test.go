package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

func TestBlankIsTheSameWhereverSomethingIsNeeded(t *testing.T) { // GRD-AC27, GRD-AC28, decided for T13: N4
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Launch", 1)
	v := admin(t, r)
	const long = "a new long password"
	letter := func(subject, text string) url.Values {
		return merged(filled(t, v.get(writeTo), writeTo), url.Values{"subject": {subject}, "body": {text}})
	}
	// Beside what every program calls blank: a next line, which a browser's own
	// check lets through, and a mark of the byte order, which Go's does.
	for _, blank := range []string{" ", "\u0085", "\uFEFF", "\u00A0", "\u3000", "\u2028", " \uFEFF\u0085\t"} {
		for _, tt := range []struct {
			path string
			sent url.Values
			says string
		}{
			{"/admin/waitlists/new", url.Values{"name": {blank}}, "Type a name."},
			{"/admin/waitlists/w1/edit", merged(typedList(), url.Values{"name": {blank}}), "Type a name."},
			{addToken, url.Values{"name": {blank}, "scopes": {"read"}, "reach": {"all"}}, "Type a name."},
			{"/admin/users/new", url.Values{"username": {blank}, "password": {long}, "confirm_password": {long}}, "Type a user name."},
			{writeTo, letter(blank, "We open soon."), "Type a subject."},
			{writeTo, letter("News", blank), "Type a text."},
		} {
			if a := v.post(tt.path, tt.sent); a.to != "" || !strings.Contains(a.words, tt.says) {
				t.Errorf("%s with %+q where something is needed: status %d, on to %q, want %q", tt.path, blank, a.status, a.to, tt.says)
			}
		}
	}
	if all := broadcastsOf(t, s); len(all) != 0 {
		t.Errorf("GRD-AC27 %d emails were sent", len(all))
	}
}

// A name of nothing that anybody can see is no name wherever a person reads one, and
// what stands there without a name stands there then too.
func TestANameOfBlanksIsNoNameWhereverOneIsShown(t *testing.T) { // S3
	t.Parallel()
	for what, shown := range map[string]struct {
		of   func(t *testing.T, blank string) string
		want string
	}{
		"an app that registers": {func(t *testing.T, blank string) string {
			r, _ := oauthRouter(t, site, true)
			sent, err := json.Marshal(map[string]any{"client_name": blank, "redirect_uris": []string{"http://127.0.0.1:9/callback"}})
			if err != nil {
				t.Fatal(err)
			}
			a := must(t, newVisitor(t, r).send(httptest.NewRequest("POST", site+"/oauth/register", bytes.NewReader(sent))), http.StatusCreated)
			var app struct {
				Name string `json:"client_name"`
			}
			if err := json.Unmarshal([]byte(a.body), &app); err != nil {
				t.Fatal(err)
			}
			return app.Name
		}, "Unnamed client"},
		"the token of who marked a message as spam": {func(t *testing.T, blank string) string {
			r, s, _ := mcpRouter(t)
			aForm(t, s, "f1", "Contact")
			accepted(t, s, "f1", "m1", time.Hour, map[string]string{"message": "hello"})
			owner, err := s.GetUserByUsername("admin")
			if err != nil {
				t.Fatal(err)
			}
			token, _, err := s.CreateAPIToken(owner.ID, blank, []string{"read", "write"}, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			if status, _, err := support.Ask(through(r), site, token, "mark_spam", map[string]any{"submission_id": "m1"}); err != nil || status != http.StatusOK {
				t.Fatalf("mark_spam is answered %d, %v", status, err)
			}
			signals, err := s.SubmissionSignals("m1")
			if err != nil || len(signals) != 1 {
				t.Fatalf("there are %d reasons (%v), want 1", len(signals), err)
			}
			return signals[0].Match
		}, "admin"},
		"the letter in the circle beside a name":            {func(_ *testing.T, blank string) string { return handler.Initial(blank) }, "?"},
		"the letter in the circle, of a name behind blanks": {func(_ *testing.T, blank string) string { return handler.Initial(blank + "ada") }, "A"},
		"the sender of an email, from SMTP_FROM": {func(t *testing.T, blank string) string {
			box := postbox.Open(t)
			m := &mail.Mailer{Host: box.Host, Port: box.Port, From: blank + " <hello@boxworks.example>", BaseURL: site}
			if err := m.SendLetter("me@example.com", "Hello", letter.Letter{Title: "Hello"}); err != nil {
				t.Fatal(err)
			}
			from := box.Wait(t, 1)[0].Open(t).From
			if from.Address != "hello@boxworks.example" {
				t.Errorf("S3 with the name %+q the email is from %q", blank, from.Address)
			}
			return from.Name
		}, ""},
		"the title of an email to a waitlist": {func(_ *testing.T, blank string) string {
			subject, _ := letter.ForWaitlist("Places", blank+"{{name}}", "Hello", letter.Person{Email: "ada@example.com"})
			return subject
		}, "Places"},
	} {
		t.Run(what, func(t *testing.T) {
			for _, blank := range []string{" ", "\uFEFF", " \uFEFF\t"} {
				if got := shown.of(t, blank); got != shown.want {
					t.Errorf("S3 with the name %+q there stands %+q, want %q", blank, got, shown.want)
				}
			}
		})
	}
}
