package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/broadcaster"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	runs "github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What the log has of a bug of the program (decided for T13 of phase 2). The words of a panic
// can be what somebody typed. On the hosted service the log has their type and where it broke;
// on an install, whose owner reads both, it has the words as before.

// theBug is what every panic here says, and aType all that the service may say of it.
var theBug = errors.New("zz-typed by a visitor")

const aType = "*errors.errorString"

// breakingMail is the end of the emails, which breaks each email that is begun while it is on.
type breakingMail struct {
	context.Context
	on *atomic.Bool
}

func (b breakingMail) Deadline() (time.Time, bool) {
	if b.on.Load() {
		panic(theBug)
	}
	return b.Context.Deadline()
}

// everyWayToSend is each way that the mail server's sender has to send an email.
var everyWayToSend = map[string]func(m *mail.Mailer) error{
	"SendLetter":       func(m *mail.Mailer) error { return m.SendLetter(theirForm.EmailTo, "News", aLetter) },
	"SendNotification": func(m *mail.Mailer) error { return m.SendNotification(theirForm, theirMessage) },
	"SendNotificationOutside": func(m *mail.Mailer) error {
		return m.SendNotificationOutside(theirForm, theirMessage, "Boxworks", site+"/zz-ends")
	},
	"SendingLetter": func(m *mail.Mailer) error {
		return m.SendingLetter(context.Background())(theirForm.EmailTo, "News", aLetter)
	},
	"Sending": func(m *mail.Mailer) error { return m.Sending(context.Background())(theirForm, theirMessage) },
	"SendingOutside": func(m *mail.Mailer) error {
		return m.SendingOutside(context.Background())(theirForm, theirMessage, "Boxworks", site+"/zz-ends")
	},
	"Do": func(m *mail.Mailer) error {
		return m.Do(context.Background(), store.Run{Target: theirForm.EmailTo}, runs.Message{Form: theirForm, Submission: theirMessage}).Err
	},
}

var (
	theirForm    = store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"}
	theirMessage = store.Submission{ID: "m1", FormID: "f1", RawData: `{"message":"Hello"}`, Data: map[string]string{"message": "Hello"}}
	aLetter      = letter.Letter{Title: "News"}
)

// waysOfTheSender names all that the mail server's sender can be asked for from outside.
func waysOfTheSender() (names []string) {
	of := reflect.TypeFor[*mail.Mailer]()
	for i := range of.NumMethod() {
		names = append(names, of.Method(i).Name)
	}
	return names
}

// TestAnEmailBreaksWhicheverWayItIsSent, so that no test of what breaks is passed by. A way that the
// sender is given later fails here until it is named above.
func TestAnEmailBreaksWhicheverWayItIsSent(t *testing.T) { // ORG-AC34
	t.Parallel()
	for _, way := range waysOfTheSender() {
		t.Run(way, func(t *testing.T) {
			t.Parallel()
			send, on, box := everyWayToSend[way], new(atomic.Bool), postbox.Open(t)
			if send == nil {
				t.Fatal("nobody says how this way is gone: name it in everyWayToSend")
			}
			m := &mail.Mailer{Host: box.Host, Port: box.Port, From: "Boxworks <hello@boxworks.example>", BaseURL: site, Until: breakingMail{context.Background(), on}}
			if err := send(m); err != nil || len(box.Got()) != 1 {
				t.Fatalf("with nothing that breaks %d emails went out, and it said %v; want one", len(box.Got()), err)
			}
			on.Store(true)
			defer func() {
				if broke := recover(); broke != theBug || len(box.Got()) != 1 {
					t.Errorf("it ended with %v, and %d emails had gone out; want %v, and one", broke, len(box.Got()), theBug)
				}
			}()
			_ = send(m)
		})
	}
}

// breakingChat is a chat service whose every message is a bug.
type breakingChat struct{}

func (breakingChat) Send(store.Form, store.Submission) error { panic(theBug) }

// breakingStore is what a sender of emails to waitlists reads and writes. It breaks as a round
// begins, or as what became of an email is written once more, at a stop.
type breakingStore struct {
	broadcaster.Store
	atOnce bool
	asked  *atomic.Int32
}

func (b breakingStore) SettleDeliveries() error {
	if b.atOnce {
		panic(theBug)
	}
	return b.Store.SettleDeliveries()
}

func (b breakingStore) MarkDeliverySent(string) error {
	if b.asked.Add(1) == 1 {
		return errors.New("not now")
	}
	panic(theBug)
}

// breaking is the service, in which a test has something break.
type breaking struct {
	*hosted
	box  *postbox.Box
	said *ownprocess.Said
	mail atomic.Bool
	in   atomic.Value // of the program, what breaks when it asks for the time; "" is nothing
}

func (b *breaking) clock(now func() time.Time) func() time.Time {
	return func() time.Time {
		if in, _ := b.in.Load().(string); in != "" && support.CalledBy(in) {
			panic(theBug)
		}
		return now()
	}
}

func thatBreaks(t *testing.T, as ...*postbox.Box) *breaking {
	t.Helper()
	return thatBreaksWith(t, func(*hostedDeps) {}, as...)
}

// thatBreaksWith is thatBreaks with something else changed too.
func thatBreaksWith(t *testing.T, change func(*hostedDeps), as ...*postbox.Box) *breaking {
	t.Helper()
	b := &breaking{said: ownprocess.LogOf(t), box: postbox.Open(t, as...)}
	sending, stop := context.WithCancel(context.Background())
	b.hosted = theService(t, func(d *hostedDeps) {
		d.sendsTo(b.box)
		d.sending = breakingMail{sending, &b.mail}
		d.now = b.clock(d.now)
		d.main.Now = d.now
		d.guard.Lookup = func(_ context.Context, name string) ([]netip.Addr, error) {
			return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
		}
		change(d)
	})
	t.Cleanup(stop)
	b.hosted.in(b.acme, func(*store.Store) {}) // open, and with nothing more to send
	if err := support.Until("the letter that it owes", func() (bool, string, error) {
		n := 0
		for _, m := range b.box.Got() {
			n += strings.Count(m.Raw, "Subject: News zz-acme")
		}
		return n == 2, fmt.Sprint(n), nil
	}); err != nil {
		t.Fatal(err)
	}
	b.settled()
	return b
}

// mailBreaks and clockBreaks have it begin; what was logged before is forgotten.
func (b *breaking) mailBreaks() { b.said.Reset(); b.mail.Store(true) }

func (b *breaking) clockBreaks(in string) { b.said.Reset(); b.in.Store(in) }

// chatBreaks has every webhook of Acme be a bug from now on. A real one is sent beside what
// calls it, where nothing of a test can break.
func (b *breaking) chatBreaks() {
	b.t.Helper()
	if err := b.orgs.Use(context.Background(), b.acme, func(o *orgs.Org) error {
		o.Serves = routes(serverDeps{store: o.Store, people: b.main.For(o.ID), work: o.Work, root: rootOf(o.ID), webhook: breakingChat{},
			templates: shippedTemplates(b.t), limits: handler.NoLimits{},
			cfg: config.Config{Hosted: config.Hosted{Dir: b.dir}, BaseURL: site, SecretKey: strings.Repeat("a", 32), RateBurst: 10, RatePerMinute: 60}})
		return nil
	}); err != nil {
		b.t.Fatal(err)
	}
	b.said.Reset()
}

// sends has a sender of its own for Acme, as the program makes it, read and write from data.
func (b *breaking) sends(change func(broadcaster.Store) broadcaster.Store) {
	b.t.Helper()
	if err := b.orgs.Use(context.Background(), b.acme, func(o *orgs.Org) error {
		w := newWorker(config.Config{Hosted: config.Hosted{Dir: b.dir}}, change(o.Store), o.Work,
			&mail.Mailer{Host: b.box.Host, Port: b.box.Port, From: "Formward <hello@forms.example>", BaseURL: site})
		b.behind.StartSender(o, w)
		return nil
	}); err != nil {
		b.t.Fatal(err)
	}
}

// TestTheServiceLogsNoWordsOfWhatBreaks, wherever what a visitor or a member typed is at hand:
// as a message or a sign-up is taken, in every email, and in what is done when nobody asks.
func TestTheServiceLogsNoWordsOfWhatBreaks(t *testing.T) { // ORG-AC34, decided for T13
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	posts := func(path string, answered int) func(*testing.T, *breaking) {
		return func(t *testing.T, b *breaking) {
			must(t, writes(t, b, 1, path, chrome, "email=eve@example.org&message=Hello"), answered)
		}
	}
	for _, tt := range []struct {
		name  string
		where bool // it broke, is in the log today
		do    func(*testing.T, *breaking)
	}{
		{"the email of a message", true, func(t *testing.T, b *breaking) {
			b.tells(b.acme, "Hers", b.ada.Username)
			b.mailBreaks()
			posts("/f/form-hers", http.StatusFound)(t, b)
		}},
		{"the webhook of a message", true, func(t *testing.T, b *breaking) {
			b.addsForm(b.acme, store.Form{ID: "f1", Name: "Contact", WebhookURL: "https://hook.example/x"})
			b.chatBreaks()
			posts("/f/f1", http.StatusFound)(t, b)
		}},
		{"the confirmation of a sign-up", true, func(t *testing.T, b *breaking) {
			b.addsWaitlist(b.acme, store.Waitlist{ID: "w1", Name: "Spring", ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
			b.mailBreaks()
			posts("/w/w1", http.StatusFound)(t, b)
		}},
		{"a message as it is taken", false, func(t *testing.T, b *breaking) {
			b.clockBreaks("hosted.(*Limits).Allowance")
			posts("/f/zz-acme-f", http.StatusInternalServerError)(t, b)
		}},
		{"a sign-up as it is taken", false, func(t *testing.T, b *breaking) {
			b.clockBreaks("hosted.(*Limits).Allowance")
			posts("/w/zz-acme-w", http.StatusInternalServerError)(t, b)
		}},
		{"a page of an account", false, func(t *testing.T, b *breaking) {
			page := must(t, b.browser().get("/signup"), http.StatusOK)
			b.clockBreaks("hosted.(*Accounts)")
			must(t, b.browser().press(page, "Create account", typing{"Email": "new@people.example", "Password": hers, terms: "on"}), http.StatusInternalServerError)
		}},
		{"an email to a waitlist", true, func(t *testing.T, b *breaking) {
			ada := b.as(b.ada, b.acme)
			page := ada.get(ada.root + "/admin/waitlists/zz-acme-w/broadcast")
			b.mailBreaks()
			must(t, sendsLetter(t, ada, page, url.Values{"subject": {"Doors"}, "body": {"Come in"}}), http.StatusFound)
		}},
		{"the email of a new account", true, func(t *testing.T, b *breaking) {
			b.mailBreaks()
			b.browser().signsUp("new@people.example", hers)
		}},
		{"the email of a lost password", true, func(t *testing.T, b *breaking) {
			b.mailBreaks()
			b.browser().asksForReset(b.ada.Username)
		}},
		{"the email to a new address", true, func(t *testing.T, b *breaking) {
			ada := b.as(b.ada, b.acme)
			b.mailBreaks()
			ada.asksForEmail(hersNext, theirPassphrase).saysAll(t, "ORG-AC34", "could not be sent")
		}},
		{"the email to an old address", true, func(t *testing.T, b *breaking) {
			v, link := b.aLink(b.box, service.ChangeEmail)
			b.settled()
			b.mailBreaks()
			v.uses(service.ChangeEmail, link)
		}},
		{"an invite", true, func(t *testing.T, b *breaking) {
			ada := b.as(b.ada, b.acme)
			b.mailBreaks()
			ada.invites(ivy, "member")
		}},
		{"a look at what waits", false, func(t *testing.T, b *breaking) {
			b.allows(plan.Change{Messages: number(5)})
			b.clockBreaks("hosted.(*Background).letIn")
			b.behind.LookAtChanges(context.Background())
		}},
		{"what is done each minute", true, func(t *testing.T, b *breaking) {
			b.clockBreaks("service.(*Main).MailToSend")
			b.behind.Start()
		}},
		{"a round of a sender", true, func(t *testing.T, b *breaking) {
			b.said.Reset()
			b.sends(func(s broadcaster.Store) broadcaster.Store { return breakingStore{s, true, new(atomic.Int32)} })
		}},
		{"what a sender still writes at a stop", true, func(t *testing.T, b *breaking) {
			b.hosted.in(b.acme, func(s *store.Store) {
				if _, err := s.BroadcastToWaitlist(store.Broadcast{ID: "b9", WaitlistID: "zz-acme-w", Subject: "Doors", Body: "Come in"}, nil); err != nil {
					t.Fatal(err)
				}
			})
			b.said.Reset()
			b.sends(func(s broadcaster.Store) broadcaster.Store { return breakingStore{s, false, new(atomic.Int32)} })
			if err := support.Until("an email that can't be noted", func() (bool, string, error) {
				return strings.Contains(b.said.String(), "not now"), b.said.String(), nil
			}); err != nil {
				t.Fatal(err)
			}
			b.work.Stop()
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := thatBreaks(t)
			tt.do(t, b)
			if err := support.Until("the log to say that it broke", func() (bool, string, error) {
				said := b.said.String()
				return strings.Contains(said, "panic"), said, nil
			}); err != nil {
				t.Fatal(err)
			}
			b.mail.Store(false)
			b.in.Store("")
			b.settled()
			said := b.said.String()
			if strings.Contains(said, theBug.Error()) {
				t.Errorf("ORG-AC34 the log has the words of the panic: %.300q", said[max(0, strings.Index(said, theBug.Error())-100):])
			}
			if !strings.Contains(said, aType) {
				t.Errorf("ORG-AC34 the log does not say %s of it: %.300q", aType, said)
			}
			if tt.where && !strings.Contains(said, "_test.go:") {
				t.Errorf("ORG-AC34 the log does not say where it broke: %.300q", said)
			}
		})
	}
}

// TestAnInstallLogsTheWordsOfWhatBreaks, line for line as before.
func TestAnInstallLogsTheWordsOfWhatBreaks(t *testing.T) { // decided for T13
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	said := ownprocess.LogOf(t)
	box := postbox.Open(t)
	on := new(atomic.Bool)
	on.Store(true)
	m := &mail.Mailer{Host: box.Host, Port: box.Port, From: "Boxworks <hello@boxworks.example>", BaseURL: site, Until: breakingMail{context.Background(), on}}
	work := new(underway.Work)
	r, s := testRouterWith(t, func(d *serverDeps) {
		d.mailer, d.sendMailer, d.webhook, d.work = m, m, breakingChat{}, work
	})
	r.Get("/zz-page", func(http.ResponseWriter, *http.Request) { panic(theBug) })
	if err := errors.Join(
		s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"}),
		s.CreateForm(store.Form{ID: "f2", Name: "Chat", WebhookURL: "https://hook.example/x"}),
		s.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Spring", ConfirmSubject: "You are in", ConfirmBody: "Thank you."}),
	); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		line string
		do   func()
	}{
		{"panic in email: ", func() { writes(t, r, 1, "/f/f1", chrome, "message=Hello") }},
		{"panic in webhook: ", func() { writes(t, r, 2, "/f/f2", chrome, "message=Hello") }},
		{"panic in waitlist submit: confirmation for eve@example.org: ", func() { writes(t, r, 3, "/w/w1", chrome, "email=eve@example.org") }},
		{"panic recovered: ", func() { must(t, newVisitor(t, r).get("/zz-page"), http.StatusInternalServerError) }},
		{"panic in broadcaster: send to eve@example.org: ", func() {
			if _, err := s.BroadcastToWaitlist(store.Broadcast{ID: "b1", WaitlistID: "w1", Subject: "Doors", Body: "Come in"}, nil); err != nil {
				t.Fatal(err)
			}
			if _, err := newWorker(config.Config{BroadcastMaxAttempts: 1}, s, work, m).RunOnce(); err != nil {
				t.Fatal(err)
			}
		}},
		{"panic in broadcaster: run: ", func() {
			work.Stop() // it does one round, or none
			newWorker(config.Config{}, breakingStore{s, true, nil}, nil, m).Start()
		}},
	} {
		said.Reset()
		tt.do()
		if err := support.Until("the line "+tt.line, func() (bool, string, error) {
			now := said.String()
			return strings.Contains(now, "panic"), now, nil
		}); err != nil {
			t.Fatal(err)
		}
		if now := said.String(); !strings.Contains(now, tt.line+theBug.Error()+"\n") {
			t.Errorf("the log has no line %q: %.300q", tt.line+theBug.Error(), now)
		}
	}
}
