package main

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestWhatAPersonCannotSeeChangesNoAnswer: whatever is posted, the answer is the same to
// the letter with something in the field that people don't see. Only then nothing is
// stored, counted, sent or passed on. One thing differs: who is on a list already is
// answered as anybody new, so that nobody can ask for an address and leave no trace.
func TestWhatAPersonCannotSeeChangesNoAnswer(t *testing.T) { // T14-7
	t.Parallel()
	box := postbox.Open(t)
	passedOn, work := make(chan store.Submission, 1000), new(underway.Work)
	r, s, _ := public(t, func(d *serverDeps) {
		m := &mail.Mailer{Host: box.Host, Port: box.Port, From: "hello@boxworks.example", BaseURL: site}
		d.mailer, d.sendMailer, d.webhook, d.work = m, m, noted(passedOn), work
	})
	for _, f := range []store.Form{{ID: "f2", Name: "Shop"}, {ID: "f3", Name: "Shop", Redirect: "https://shop.example/thanks?from=form"}} {
		f.EmailTo, f.WebhookURL = "owner@example.org", "https://chat.example/x"
		if err := s.CreateForm(f); err != nil {
			t.Fatal(err)
		}
	}
	for _, w := range []store.Waitlist{{ID: "w2", Name: "Launch"}, {ID: "w3", Name: "Launch", Redirect: "https://shop.example/thanks?from=form"}} {
		w.ConfirmSubject, w.ConfirmBody = "Joined", "Hi"
		if err := s.CreateWaitlist(w); err != nil {
			t.Fatal(err)
		}
	}
	owner := admin(t, r)
	for kind, value := range map[string]string{"block": "blocked@example.org", "allow": "allowed@example.org"} {
		must(t, owner.post("/admin/rules", url.Values{"kind": {kind}, "type": {"email"}, "value": {value}}), http.StatusSeeOther)
	}
	// SQLite gives another number once anybody else has written anything at all: a row, or
	// how often a rule was met.
	reader := another(t, s)
	written := func() (version int) {
		t.Helper()
		// What became of the steps of a message that was taken is written after its answer.
		ctx, cancel := context.WithTimeout(t.Context(), support.Hangs)
		defer cancel()
		if left := work.Wait(ctx); len(left) > 0 {
			t.Fatalf("after %v there is still under way: %v", support.Hangs, left)
		}
		if err := reader.QueryRowContext(t.Context(), "PRAGMA data_version").Scan(&version); err != nil {
			t.Fatal(err)
		}
		return version
	}

	parts, inOne := inParts(text("message", "hello"))
	_, signUp := inParts(text("email", "NEW"), text("name", "Ada"), chosen("cv", "cv.pdf", "%PDF"))
	_, wrong := inParts(text("email", "ada"), text("message", "hello"))
	n := 0
	// Who is not to be taken has an address of its own, by which it would be known later.
	from := func(ip, path, accept, kind, body string) answer {
		t.Helper()
		req := httptest.NewRequest("POST", site+path, strings.NewReader(body))
		req.Header.Set("Content-Type", kind)
		req.Header.Set("Accept", accept)
		req.Header.Set("X-Forwarded-For", ip)
		return newVisitor(t, r).send(req)
	}
	for _, tt := range []struct {
		what, path, kind, body string // NEW is an address nobody has used yet
		taken                  bool
	}{
		{"a message", "/f/f2", urlencoded, "email=NEW&message=hello", true},
		{"one with a page to go to", "/f/f2", urlencoded, "message=hello&_redirect=/other", true},
		{"one with another site to go to", "/f/f3", urlencoded, "message=hello&_redirect=https://else.example/", true},
		{"one that is held", "/f/f2", urlencoded, "message=" + url.QueryEscape(`<a href="http://example.org/offer">look</a>`), true},
		{"one of somebody blocked", "/f/f2", urlencoded, "email=blocked@example.org&message=hello", true},
		{"one of somebody let in", "/f/f3", urlencoded, "email=allowed@example.org&message=hello", true},
		{"a message with a wrong address", "/f/f2", urlencoded, "email=ada&message=hello", false},
		{"a message with two addresses", "/f/f2", urlencoded, "email=ada@example.org&Email=ada@example.org", false},
		{"no message at all", "/f/f2", urlencoded, "", false},
		{"a message with only what is for us", "/f/f2", urlencoded, "_redirect=/other&_subject=x", false},
		{"a message that can't be read", "/f/f2", urlencoded, "message=%zz", false},
		{"a message that is too long", "/f/f2", urlencoded, "message=" + strings.Repeat("a", 70<<10), false},
		{"a message as text", "/f/f2", "text/plain", "message=hello", false},
		{"a message in parts", "/f/f2", parts, inOne, true},
		{"a message in parts with a wrong address", "/f/f2", parts, wrong, false},
		{"a message in parts that breaks off", "/f/f2", parts, inOne[:len(inOne)-9], false},
		{"a message to a form that is gone", "/f/gone", urlencoded, "message=hello", false},
		{"a sign-up", "/w/w2", urlencoded, "email=NEW&name=Ada", true},
		{"one with a page to go to", "/w/w2", urlencoded, "email=NEW&_redirect=/other", true},
		{"one with another site to go to", "/w/w3", urlencoded, "email=NEW&_redirect=https://else.example/", true},
		{"a sign-up without an address", "/w/w2", urlencoded, "name=Ada", false},
		{"a sign-up with an address of spaces", "/w/w2", urlencoded, "email=++", false},
		{"a sign-up with the address in a field Email", "/w/w2", urlencoded, "Email=ada@example.org", false},
		{"a sign-up with a wrong address", "/w/w2", urlencoded, "email=ada", false},
		{"no sign-up at all", "/w/w2", urlencoded, "", false},
		{"a sign-up that can't be read", "/w/w2", urlencoded, "email=%zz", false},
		{"a sign-up that is too long", "/w/w2", urlencoded, "email=ada@example.org&name=" + strings.Repeat("a", 70<<10), false},
		{"a sign-up as text", "/w/w2", "text/plain", "email=ada@example.org", false},
		{"a sign-up in parts, with a file", "/w/w2", parts, signUp, true},
		{"a sign-up to a list that is gone", "/w/gone", urlencoded, "email=ada@example.org", false},
	} {
		// It is there and empty when a person sends the example code, and not there at all
		// when the owner left it out.
		for _, as := range []struct{ without, accept string }{{"", chrome}, {"_honeypot=", chrome}, {"", asJSON}} {
			without, accept := as.without, as.accept
			where := fmt.Sprintf("T14-7 %s, to %s, Accept %.20s", tt.what, tt.path, accept)
			send := func(who, field, query string) answer {
				t.Helper()
				n++
				body := strings.ReplaceAll(tt.body, "NEW", fmt.Sprintf("%s%d@example.org", who, n))
				switch {
				case field == "":
				case tt.kind == urlencoded:
					body = strings.TrimSuffix(field+"&"+body, "&")
				case tt.kind == parts:
					_, value, _ := strings.Cut(field, "=")
					_, first := inParts(text("_honeypot", strings.ReplaceAll(value, "+", " ")))
					body = strings.TrimSuffix(first, "--"+boundary+"--\r\n") + body
				}
				return from(fmt.Sprintf("2001:db8:%s::%x", map[string]string{"is": "1", "not": "bad"}[who], n), tt.path+query, accept, tt.kind, body)
			}
			before := written()
			filled := map[string]answer{
				"filled in":          send("not", "_honeypot=x", ""),
				"with a space in it": send("not", "_honeypot=+", ""),
				"in the address":     send("not", "", "?_honeypot=x"),
			}
			if written() != before {
				t.Fatalf("%s: with the field filled in something is kept", where)
			}
			a := send("is", without, "")
			if kept := written() != before; kept != tt.taken {
				t.Fatalf("%s: without it something is kept: %v, want %v, so this tests nothing", where, kept, tt.taken)
			}
			for how, b := range filled {
				if b.status != a.status || b.body != a.body || !maps.EqualFunc(b.header, a.header, slices.Equal) {
					t.Errorf("%s, %s: %d %v %.300q, and without it %d %v %.300q", where, how, b.status, b.header, b.body, a.status, a.header, a.body)
				}
			}
		}
	}

	// Whether an address is on the list: the first of it, one in the middle and the last.
	people := []string{"first@example.org", "middle@example.org", "last@example.org"}
	for _, list := range []struct{ id, to string }{{"w4", "/success?position=4"}, {"w5", "https://shop.example/thanks?from=form&position=4"}} {
		if err := s.CreateWaitlist(store.Waitlist{ID: list.id, Name: "Launch", ConfirmSubject: "Joined", ConfirmBody: "Hi",
			Redirect: map[string]string{"w5": "https://shop.example/thanks?from=form"}[list.id]}); err != nil {
			t.Fatal(err)
		}
		for _, email := range people {
			must(t, from("2001:db8:1::1", "/w/"+list.id, chrome, urlencoded, "email="+email), http.StatusFound)
		}
		before := written()
		for _, accept := range []string{chrome, asJSON} {
			ask := func(email, more, query string) answer {
				return from("2001:db8:bad::2", "/w/"+list.id+query, accept, urlencoded, "email="+url.QueryEscape(email)+more)
			}
			fresh := ask("nobody@example.org", "&_honeypot=x", "")
			to, body := list.to, ""
			if accept == asJSON {
				to, body = "", `{"already_joined":false,"position":4,"success":true}`+"\n"
			}
			if fresh.to != to || accept == asJSON && fresh.body != body {
				t.Errorf("T14-7 somebody new, to %s, Accept %.20s: %d, to %q, %q, want to %q, %q", list.id, accept, fresh.status, fresh.to, fresh.body, to, body)
			}
			for _, email := range people {
				name, _, _ := strings.Cut(email, "@")
				for _, typed := range []string{email, strings.ToUpper(email), name + "@Example.Org", "  " + email + " ", email + ".", "<" + email + ">", "Ada <" + email + ">", `"` + name + `"@example.org`} {
					for how, a := range map[string]answer{"": ask(typed, "&_honeypot=x", ""), "with a name": ask(typed, "&name=Ada&_honeypot=x", ""), "in the address": ask(typed, "", "?_honeypot=x")} {
						if a.status != fresh.status || a.body != fresh.body || !maps.EqualFunc(a.header, fresh.header, slices.Equal) {
							t.Errorf("T14-7 %q is on the list %s, Accept %.20s, %s: %d, to %q, %q, and somebody new %d, to %q, %q",
								typed, list.id, accept, how, a.status, a.to, a.body, fresh.status, fresh.to, fresh.body)
						}
					}
				}
			}
		}
		if written() != before {
			t.Fatalf("T14-7 on the list %s something is kept", list.id)
		}
	}

	// Too many from one computer are held: these are not among them.
	const one = "2001:db8:bad::1"
	for range 5 {
		from(one, "/f/f2", chrome, urlencoded, "message=hello&_honeypot=x")
	}
	from(one, "/f/f2", chrome, urlencoded, "message=mine")
	var held bool
	if err := s.DB().QueryRow("SELECT is_held FROM submissions WHERE ip = ?", one).Scan(&held); err != nil || held {
		t.Errorf("T14-7 the first message of one computer that is taken: held %v, %v; the ones with the field filled in were counted", held, err)
	}

	var messages, signups int
	if err := s.DB().QueryRow("SELECT (SELECT count(*) FROM submissions WHERE is_held = 0), (SELECT count(*) FROM waitlist_entries)").Scan(&messages, &signups); err != nil {
		t.Fatal(err)
	}
	for range messages { // those that are taken were posted after the others
		select {
		case sub := <-passedOn:
			if strings.HasPrefix(sub.IP, "2001:db8:bad:") && sub.Data["message"] != "mine" {
				t.Errorf("T14-7 with the field filled in it is passed on: %+v", sub)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("T14-7 of %d messages that were taken, one was not passed on in 30 seconds", messages)
		}
	}
	for _, m := range box.Wait(t, messages+signups) {
		if e := m.Open(t); strings.HasPrefix(e.To.Address, "not") {
			t.Errorf("T14-7 an email went to %s, who was not taken", e.To.Address)
		}
	}
	if n, m := len(passedOn), len(box.Got())-messages-signups; n != 0 || m != 0 {
		t.Errorf("T14-7 %d messages more were passed on, and %d emails more were sent, than were taken", n, m)
	}
}
