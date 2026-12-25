package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/broadcaster"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
	"github.com/go-chi/chi/v5"
)

// mailRouter is the whole program with its email set up, to a mail server on
// this computer, which says what as says. The worker sends when a test runs it.
func mailRouter(t *testing.T, as ...*postbox.Box) (*chi.Mux, *store.Store, *postbox.Box, *broadcaster.Worker) {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	templates := shippedTemplates(t)
	box := postbox.Open(t, as...)
	m := &mail.Mailer{Host: box.Host, Port: box.Port, From: "Boxworks <hello@boxworks.example>", BaseURL: site}
	worker := &broadcaster.Worker{Store: s, Mailer: m, BatchSize: 10, MaxAttempts: 3}
	return routes(serverDeps{
		store: s, templates: templates, mailer: m, sendMailer: m, worker: worker, everyone: roles.Everything(), limits: handler.NoLimits{},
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

// A name of nothing but a byte order mark, which nobody can see, is no name: not in
// the email about a message, not for the reply, and not on a waitlist.
func TestANameThatNobodyCanSeeIsNoName(t *testing.T) { // S3
	t.Parallel()
	r, s, box, _ := mailRouter(t)
	if err := errors.Join(s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"}), s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Places"})); err != nil {
		t.Fatal(err)
	}
	typed := url.Values{"name": {"\uFEFF"}, "email": {"ada@example.com"}, "message": {"The one I mean"}}
	must(t, newVisitor(t, r).post("/f/f1", typed), http.StatusFound)
	must(t, newVisitor(t, r).post("/w/wl", typed), http.StatusFound)
	e := box.Wait(t, 1)[0].Open(t)
	if !strings.Contains(e.Text, "A new message in Contact") || strings.Contains(e.Text, "wrote to you") {
		t.Errorf("S3 the email names somebody without a name: %.300q", e.Text)
	}
	page := mainOf(pressed(t, r, e, 0))
	if got := sender(page); got != "ada@example.com" {
		t.Errorf("S3 the message is from %q, want ada@example.com", got)
	}
	if to := hrefs(page, "Reply"); !slices.Equal(to, []string{"mailto:ada@example.com"}) {
		t.Errorf("S3 the way to reply is %q, and the page is %.600q", to, page.words)
	}
	people := mainOf(must(t, admin(t, r).get("/admin/waitlists/wl"), http.StatusOK))
	if got := sender(people); got != "ada@example.com" {
		t.Errorf("S3 the person on the waitlist is %q, want ada@example.com", got)
	}
}

// GRD-AC36: a message that was held first is told about when it is let through.
func TestTheButtonOpensAMessageThatWasHeld(t *testing.T) {
	t.Parallel()
	r, s, box, _ := mailRouter(t)
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TakeHeldSubmission(store.Submission{ID: "h1", FormID: "f1", Data: map[string]string{"name": "Ada", "message": "A real one"}, CreatedAt: time.Now()}, 6, 6, nil, store.NoLimit()); err != nil {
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
		if _, err := s.TakeEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "first@example.com"}, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
		fields.Set("email", "hannah@example.com")
		must(t, newVisitor(t, r).post("/w/wl", fields), http.StatusFound)
		confirmation := box.Wait(t, 1)[0].Open(t)

		owner := admin(t, r)
		must(t, sendsLetter(t, owner, owner.get("/admin/waitlists/wl/broadcast"), url.Values{"subject": {subject}, "body": {body}}), http.StatusFound)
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

// T10-N1: only the email leaves a name with a web address out. The owner reads what
// was typed.
func TestTheOwnerReadsANameAsItWasTyped(t *testing.T) {
	t.Parallel()
	r, s, box, _ := mailRouter(t)
	if err := s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Places", ConfirmSubject: "Hi {{name}}", ConfirmBody: "Hi {{name}}"}); err != nil {
		t.Fatal(err)
	}
	typed := []string{"Ada, claim it at evil.example", strings.Repeat("ğ", 120), "Ada\nLovelace"}
	for i, name := range typed {
		must(t, newVisitor(t, r).post("/w/wl", url.Values{"email": {fmt.Sprintf("p%d@example.com", i)}, "name": {name}}), http.StatusFound)
	}
	export := must(t, admin(t, r).get("/admin/waitlists/wl/export"), http.StatusOK)
	people, err := s.ListEntries("wl")
	if err != nil || len(people) != len(typed) {
		t.Fatalf("T10-N1 %d people are on the list (%v)", len(people), err)
	}
	for i, name := range typed {
		if !slices.ContainsFunc(people, func(e store.WaitlistEntry) bool {
			return e.Email == fmt.Sprintf("p%d@example.com", i) && e.Data["name"] == name
		}) || !strings.Contains(export.body, name) {
			t.Errorf("T10-N1 the name %q is not kept as it was typed: %+v, and the export is\n%s", name, people, export.body)
		}
	}
	for _, m := range box.Wait(t, len(typed)) {
		if e := m.Open(t); e.To.Address == "p0@example.com" && e.Subject != "Hi" {
			t.Errorf("T10-N1 the subject for the first is %q", e.Subject)
		}
	}
}

// T10-N4: the pages show the address that gets the email: of a person on a waitlist,
// for the confirmation and an email to everyone, and of a form, about a new message.
func TestAnEmailGoesToTheAddressOnThePage(t *testing.T) {
	t.Parallel()
	r, s, box, worker := mailRouter(t)
	owner := admin(t, r)
	if err := s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Places", ConfirmSubject: "Joined", ConfirmBody: "Hi"}); err != nil {
		t.Fatal(err)
	}
	typed := map[string]int{
		`hannah@example.com`:         http.StatusFound,
		`"john doe"@example.com`:     http.StatusFound,
		`"\"hannah\""@example.com`:   http.StatusBadRequest,
		`"\"john doe\""@example.com`: http.StatusBadRequest,
	}
	for address, status := range typed {
		a := newVisitor(t, r).post("/w/wl", url.Values{"email": {address}})
		if a.status != status || status == http.StatusBadRequest && !strings.Contains(a.words, "email address") {
			t.Errorf("T10-N4 joining as %q answers %d %q, want %d", address, a.status, a.body, status)
		}
	}
	want := []string{"hannah@example.com", "john doe@example.com"}
	list := must(t, owner.get("/admin/waitlists/wl"), http.StatusOK)
	for _, address := range want {
		if strings.Count(list.words, address) != 1 {
			t.Errorf("T10-N4 the page has %q %d times, want once:\n%s", address, strings.Count(list.words, address), list.words)
		}
	}
	if strings.Contains(list.words, `"@example.com`) {
		t.Errorf("T10-N4 the page shows an address in quotes:\n%s", list.words)
	}
	reached := func(subject string) (to []string) {
		for _, m := range box.Got() {
			if e := m.Open(t); e.Subject == subject {
				to = append(to, e.To.Address)
			}
		}
		slices.Sort(to)
		return to
	}
	box.Wait(t, len(want))
	must(t, sendsLetter(t, owner, owner.get("/admin/waitlists/wl/broadcast"), url.Values{"subject": {"News"}, "body": {"Hi"}}), http.StatusFound)
	if _, err := worker.RunOnce(); err != nil {
		t.Fatal(err)
	}
	for _, subject := range []string{"Joined", "News"} {
		if to := reached(subject); !slices.Equal(to, want) {
			t.Errorf("T10-N4 %q went to %q, want %q", subject, to, want)
		}
	}

	for typed, want := range map[string]string{
		`"john doe"@example.com`: "john doe@example.com", `"\"me\""@example.com`: `"me"@example.com`,
	} {
		// An older version kept it as it was typed. Saved again, it stays.
		if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: typed}); err != nil {
			t.Fatal(err)
		}
		must(t, owner.post("/admin/forms/f1/edit", url.Values{"name": {"Contact"}, "email_to": {typed}}), http.StatusFound)
		shown := ""
		for _, el := range must(t, owner.get("/admin/forms/f1/edit"), http.StatusOK).elements {
			if el.name == "input" && el.attr("name") == "email_to" {
				shown = el.attr("value")
			}
		}
		if shown != typed {
			t.Errorf("T10-N4 the form's page shows %q, want %q", shown, typed)
		}
		n := len(box.Got())
		must(t, newVisitor(t, r).post("/f/f1", url.Values{"name": {"Ada"}, "message": {"Hello"}}), http.StatusFound)
		if to := box.Wait(t, n+1)[n].Open(t).To.Address; to != want {
			t.Errorf("T10-N4 the form's page shows %q, and the email goes to %q", shown, to)
		}
		if err := s.DeleteForm("f1"); err != nil {
			t.Fatal(err)
		}
	}
}

// F4-1: the dot at the end of a whole domain name is no part of the address that a
// form tells of its messages: not where it is saved, on no page, and not for the mail
// server. An older version saved it as it was typed, also with a name or in quotes; what is
// typed today is the address alone, as at the sign-up.
func TestAFormKeepsItsAddressWithoutTheDotAtTheEnd(t *testing.T) {
	t.Parallel()
	for typed, want := range map[string]struct{ text, address string }{
		`me@example.com.`:           {`me@example.com`, `me@example.com`},
		`Ops <me@example.com.>`:     {`Ops <me@example.com>`, `me@example.com`},
		`"john doe"@example.com.`:   {`"john doe"@example.com`, `john doe@example.com`},
		`Ops, too <me@example.com>`: {`Ops, too <me@example.com>`, `me@example.com`},
		`me@example.com .`:          {`me@example.com`, `me@example.com`},
		`Ops <me@example.com. >`:    {`Ops <me@example.com>`, `me@example.com`},
		`me@example.com. (Ada)`:     {`me@example.com (Ada)`, `me@example.com`},
	} {
		for how, save := range map[string]func(t *testing.T, owner *visitor, s *store.Store){
			"a new form": func(t *testing.T, owner *visitor, s *store.Store) {
				must(t, owner.post("/admin/forms/new", url.Values{"name": {"Contact"}, "email_to": {typed}}), http.StatusFound)
			},
			"a changed form": func(t *testing.T, owner *visitor, s *store.Store) {
				aForm(t, s, "f1", "Contact")
				must(t, owner.post("/admin/forms/f1/edit", url.Values{"name": {"Contact"}, "email_to": {typed}}), http.StatusFound)
			},
			"a form of an older version": func(t *testing.T, _ *visitor, s *store.Store) {
				aForm(t, s, "f1", "Contact")
				if _, err := s.DB().Exec("UPDATE forms SET email_to = ?", typed); err != nil {
					t.Fatal(err)
				}
			},
		} {
			older := how == "a form of an older version"
			if !older && strings.HasPrefix(typed, `"`) {
				continue // which nobody can type today, see TestAFormWritesToOneAddressOrToNobody
			}
			t.Run(how+" "+typed, func(t *testing.T) {
				t.Parallel()
				want := want
				if !older {
					want.text = want.address
				}
				r, s, box, _ := mailRouter(t)
				owner := admin(t, r)
				save(t, owner, s)
				f := onlyForm(t, s)
				if f.EmailTo != want.text {
					t.Errorf("F4-1 %q is saved as %q, want %q", typed, f.EmailTo, want.text)
				}
				edit := "/admin/forms/" + f.ID + "/edit"
				if shown := filled(t, must(t, owner.get(edit), http.StatusOK), edit).Get("email_to"); shown != want.text {
					t.Errorf("F4-1 the settings show %q for %q, want %q", shown, typed, want.text)
				}
				if all := must(t, owner.get("/admin/forms"), http.StatusOK).words; !strings.Contains(all, want.text) || strings.Contains(all, "example.com.") {
					t.Errorf("F4-1 the list of the forms does not show %q as %q: %q", typed, want.text, all)
				}
				must(t, newVisitor(t, r).post("/f/"+f.ID, url.Values{"name": {"Ada"}, "message": {"Hello"}}), http.StatusFound)
				got := box.Wait(t, 1)[0]
				if to := got.Open(t).To.Address; to != want.address {
					t.Errorf("F4-1 for %q the email is to %q, want %q", typed, to, want.address)
				}
				if len(got.To) != 1 || strings.HasSuffix(got.To[0], ".") {
					t.Errorf("F4-1 for %q the server was told %q", typed, got.To)
				}
			})
		}
	}
}

// T10-N2, F7: the program ends when it is asked to, also while a mail server keeps an
// email without an answer and a visitor stops in the middle of a message. Docker
// waits ten seconds before it ends it by force, and the program takes eight
// (TestHowLongThingsMayTake). What fails here is eight for each of the two, which is
// far enough from eight for a busy computer.
func TestSlow_ClosingTheAppDoesNotWaitForAMailServer(t *testing.T) {
	t.Parallel()
	p := newProgram(t, forAnyFolder(t))
	box := postbox.Start(t, &postbox.Box{Answer: func(postbox.Mail) string { return "hold" }})
	p.last = mailingBy(box)
	s := openData(t, p.data(newData), "ada")
	aWaitlist(t, s, "wl", "Places", 2)
	_, err := s.BroadcastToWaitlist(store.Broadcast{ID: "b1", WaitlistID: "wl", Subject: "Hi", Body: "Hi"}, nil)
	if err := errors.Join(err, s.Close()); err != nil {
		t.Fatal(err)
	}
	kind, body := asAlways(text("message", "never whole"))
	begins(t, p.start(t), "/f/ada", kind, body)
	if err := support.Until("the mail server to have an email it doesn't answer", func() (bool, string, error) {
		return len(box.Held()) > 0, fmt.Sprintf("%d emails", len(box.Held())), nil
	}); err != nil {
		t.Fatalf("%v\n%s", err, p.logged())
	}
	if err := p.close(15 * time.Second); err != nil {
		t.Errorf("T10-N2 %v", err)
	} else if code, _ := p.ended(0); code != 0 {
		t.Errorf("F7 it ended with %d, want 0", code)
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
