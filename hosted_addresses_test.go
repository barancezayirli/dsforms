package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/ownnet"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Whose the emails are is not in the log of the hosted service (decided for T13 of phase 2):
// a line names the message, the sign-up, the delivery, the invite or the account by its id. It
// has why it was not sent, but for the addresses that a mail server repeats in its answer. An
// install's lines stay as they are.

const (
	vi   = "vi.visitor+spring@example.org" // who writes, and signs up
	desk = "desk+leads@people.example"     // whom a form writes to
	// What a server says that refuses an email: its code and its words are to be kept.
	unknownThere, rejected, notAnAnswer = "User unknown", "Recipient address rejected", "who knows"
)

// telltale is a mail server that says whose the email is, in each way that one does. It is asked
// for them only once a test begins.
type telltale struct {
	refuses, mutters atomic.Bool
	of               atomic.Value // []string, the addresses it refuses
}

func (r *telltale) box() *postbox.Box {
	return &postbox.Box{UTF8: true,
		Step: func(step string) string {
			if step != "RCPT" || !r.refuses.Load() {
				return ""
			}
			var lines []string
			for _, one := range r.of.Load().([]string) {
				lines = append(lines, "550-5.1.1 <"+one+">: "+rejected, "550-5.1.1 RFC822;"+strings.ToUpper(one)+", in "+one+".")
			}
			return strings.Join(append(lines, "550 5.1.1 "+unknownThere), "\r\n")
		},
		// No code: whether the email arrived is not known, and the line is all there is to say.
		Answer: func(m postbox.Mail) string {
			if !r.mutters.Load() {
				return ""
			}
			return notAnAnswer + " <" + strings.Join(m.To, ">, <") + "> or " + vi
		},
	}
}

// What goes wrong with an email.
const itBreaks, refused, noAnswer = "it breaks", "the server refuses it", "the server gives no answer"

var anyOfThese = []string{itBreaks, refused, noAnswer}

// unsent is an email that does not go out, in each of these ways.
type unsent struct {
	name  string
	whose []string // the addresses that are known where it goes wrong
	ways  []string
	do    func(t *testing.T, b *breaking, begin func())
	ids   func(*testing.T, *breaking) []string // any of them
}

func idsInAcme(query string) func(*testing.T, *breaking) []string {
	return func(t *testing.T, b *breaking) (ids []string) {
		b.hosted.in(b.acme, func(s *store.Store) { ids = strings.Fields(value(t, s.DB(), query)) })
		return ids
	}
}

func idsInMain(query string) func(*testing.T, *breaking) []string {
	return func(t *testing.T, b *breaking) []string { return strings.Fields(value(t, b.main.DB(), query)) }
}

func logNoAddress(t *testing.T, all []unsent) {
	keeps := map[string][]string{itBreaks: {aType}, refused: {"550", "5.1.1", unknownThere, rejected}, noAnswer: {notAnAnswer}}
	for _, tt := range all {
		for _, way := range tt.ways {
			t.Run(tt.name+", "+way, func(t *testing.T) {
				server := new(telltale)
				server.of.Store(tt.whose)
				b := thatBreaks(t, server.box())
				tt.do(t, b, func() {
					b.said.Reset()
					b.mail.Store(way == itBreaks)
					server.refuses.Store(way == refused)
					server.mutters.Store(way == noAnswer)
				})
				b.saysWithout(t, slices.Compact(append(slices.Clone(tt.whose), vi)), tt.ids, keeps[way]...)
			})
		}
	}
}

const triedForm = "0a0a0a0a-0a0a-4a0a-8a0a-0000000000aa" // as the program makes them, or no line names it

// triesAnEmail has Ada send a test of the email of a form, which is to the desk.
func triesAnEmail(b *breaking, begin func()) {
	b.addsForm(b.acme, store.Form{ID: triedForm, Name: "Quotes", EmailTo: desk})
	v := b.as(b.ada, b.acme)
	page := v.opensStep(triedForm, 1)
	begin()
	if a := v.press(page, sendATest, nil); a.status == http.StatusNotFound || strings.Contains(notices(plainly(a)), "was sent") {
		b.t.Errorf("a test email that does not go is answered %d: %.300s", a.status, a.reads())
	}
}

// TestTheServiceLogsNoAddress of whom an email about a message, a sign-up or a waitlist is to, or
// of who wrote, when it breaks and when it is just not sent.
func TestTheServiceLogsNoAddress(t *testing.T) { // ORG-AC34, decided for T13
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	logNoAddress(t, []unsent{
		{"the email of a message", []string{desk, vi}, anyOfThese, func(t *testing.T, b *breaking, begin func()) {
			b.tells(b.acme, "Hers", desk)
			begin()
			writes(t, b, 1, "/f/form-hers", chrome, url.Values{"email": {vi}, "message": {"Hello"}}.Encode())
		}, idsInAcme("SELECT id FROM submissions WHERE form_id = 'form-hers'")},
		{"the email of a message that is given back", []string{desk, vi}, anyOfThese, func(t *testing.T, b *breaking, begin func()) {
			b.tells(b.acme, "Hers", desk)
			b.hosted.in(b.acme, func(s *store.Store) {
				held(t, s, "form-hers", "zz-back", time.Hour, map[string]string{"email": vi, "message": "Hello"})
			})
			v := b.as(b.ada, b.acme)
			begin()
			must(t, v.post(v.root+"/admin/quarantine/zz-back/restore", nil), http.StatusSeeOther)
		}, idsInAcme("SELECT 'zz-back'")},
		{"the confirmation of a sign-up", []string{vi}, anyOfThese, func(t *testing.T, b *breaking, begin func()) {
			b.addsWaitlist(b.acme, store.Waitlist{ID: "w1", Name: "Spring", ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
			begin()
			writes(t, b, 1, "/w/w1", chrome, url.Values{"email": {vi}}.Encode())
		}, idsInAcme("SELECT id FROM waitlist_entries WHERE waitlist_id = 'w1'")},
		{"the confirmation of whom a step puts on a waitlist", []string{vi}, anyOfThese, func(t *testing.T, b *breaking, begin func()) { // T37, ACT-R11
			b.addsWaitlist(b.acme, store.Waitlist{ID: "w1", Name: "Spring", ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
			b.addsForm(b.acme, store.Form{ID: "f1", Name: "Contact"})
			b.hosted.in(b.acme, func(s *store.Store) { ofSteps(t, s, "f1", "waitlist w1") })
			begin()
			thanked(t, "a message", writes(t, b, 1, "/f/f1", chrome, url.Values{"email": {vi}, "message": {"Hello"}}.Encode()))
		}, idsInAcme("SELECT id FROM submissions WHERE form_id = 'f1'")},
		{"the confirmation of a sign-up in other letters", []string{"zoë.vàn@bücher.example"}, []string{refused}, func(t *testing.T, b *breaking, begin func()) {
			b.addsWaitlist(b.acme, store.Waitlist{ID: "w1", Name: "Spring", ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
			begin()
			thanked(t, "a sign-up", writes(t, b, 1, "/w/w1", chrome, url.Values{"email": {"zoë.vàn@bücher.example"}}.Encode()))
		}, idsInAcme("SELECT id FROM waitlist_entries WHERE waitlist_id = 'w1'")},
		{"the email of a form to an address in quotes", []string{`"desk of vi"@people.example`}, []string{refused}, func(t *testing.T, b *breaking, begin func()) {
			b.tells(b.acme, "Hers", `"desk of vi"@people.example`)
			begin()
			writes(t, b, 1, "/f/form-hers", chrome, "message=Hello")
		}, idsInAcme("SELECT id FROM submissions WHERE form_id = 'form-hers'")},
		{"a test email of a step", []string{desk}, []string{refused, noAnswer}, func(t *testing.T, b *breaking, begin func()) { // ACT-AC10
			triesAnEmail(b, begin)
		}, idsInAcme("SELECT '" + triedForm + "'")},
		{"a test email of a step that breaks", []string{desk}, []string{itBreaks}, func(t *testing.T, b *breaking, begin func()) {
			triesAnEmail(b, begin)
		}, nil},
		// One that is refused is on the page of the email, and in no line.
		{"an email to a waitlist", []string{"p1@example.com", "p2@example.com"}, []string{itBreaks, noAnswer}, func(t *testing.T, b *breaking, begin func()) {
			v := b.as(b.ada, b.acme)
			page := v.get(v.root + "/admin/waitlists/zz-acme-w/broadcast")
			begin()
			must(t, sendsLetter(t, v, page, url.Values{"subject": {"Doors"}, "body": {"Come in"}}), http.StatusFound)
		}, idsInAcme("SELECT group_concat(d.id, ' ') FROM deliveries d JOIN broadcasts b ON b.id = d.broadcast_id WHERE b.subject = 'Doors'")},
	})

	t.Run("a webhook, it breaks", func(t *testing.T) {
		b := thatBreaks(t)
		b.addsForm(b.acme, store.Form{ID: "f1", Name: "Contact", WebhookURL: aHook})
		b.chatBreaks()
		writes(t, b, 1, "/f/f1", chrome, url.Values{"email": {vi}, "message": {"Hello"}}.Encode())
		b.saysWithout(t, []string{vi, "hook.example", "zz-secret"}, idsInAcme("SELECT id FROM submissions WHERE form_id = 'f1'"), aType)
	})
	t.Run("a webhook, its server is not found", func(t *testing.T) {
		b := thatBreaks(t)
		b.addsForm(b.acme, store.Form{ID: "f1", Name: "Contact", WebhookURL: aHook})
		b.said.Reset()
		writes(t, b, 1, "/f/f1", chrome, url.Values{"email": {vi}, "message": {"Hello"}}.Encode())
		b.saysWithout(t, []string{vi, "hook.example", "zz-secret"}, idsInAcme("SELECT id FROM submissions WHERE form_id = 'f1'"), "the server's name was not found", "could not be delivered")
	})
	t.Run("a search for who wrote, the data can't be read", func(t *testing.T) {
		b := thatBreaks(t)
		v := b.as(b.ada, b.acme)
		must(t, v.get(v.root+"/admin/search?q=zz"), http.StatusOK)
		b.settled()
		var db *sql.DB
		b.hosted.in(b.acme, func(s *store.Store) { db = s.DB() })
		q := dbfail.Watch(t, db)
		b.said.Reset()
		q.During(func(int) bool { return true }, func() {
			if a := v.get(v.root + "/admin/search?q=" + url.QueryEscape(vi)); a.status != http.StatusInternalServerError {
				t.Errorf("a search that can't be done is answered %d, so this tests nothing", a.status)
			}
		})
		b.saysWithout(t, []string{vi}, nil, dbfail.Word, "search")
	})
}

// TestALookForStepsThatAreDueLogsNoAddress: whatever the mail server and the webhook answer to a
// later try, and whichever question to a database fails meanwhile, the line about it is of the data
// alone. What was answered is told by the run.
func TestALookForStepsThatAreDueLogsNoAddress(t *testing.T) { // ORG-AC34, ACT-AC12
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	const later = "it is to come later"
	whose := "<" + desk + ">, <" + vi + ">"
	for _, way := range append([]string{later}, anyOfThese...) {
		for _, of := range []string{"the organization's own database", "the main database"} {
			t.Run(way+", "+of, func(t *testing.T) {
				var is atomic.Value // the way of now
				var tried, called atomic.Int32
				is.Store("") // it takes all
				chat := ownnet.New(t)
				chat.Name("hook.example", "93.184.215.14")
				chat.Serve("93.184.215.14:80", func(w http.ResponseWriter, r *http.Request) {
					called.Add(1)
					w.Header().Set("Location", "http://hook.example/for/"+vi)
					status := http.StatusInternalServerError
					if is.Load() == refused {
						status = http.StatusFound
					}
					http.Error(w, "nobody here takes that of "+vi+" at "+r.URL.String(), status)
				})
				b := thatBreaksWith(t, func(d *hostedDeps) { d.guard.Lookup, d.guard.Connect = chat.Lookup, chat.Connect }, &postbox.Box{
					Step: func(step string) string {
						if step != "RCPT" || is.Load() == "" || is.Load() == noAnswer {
							return ""
						}
						tried.Add(1)
						if is.Load() == refused {
							return "550 5.1.1 " + whose + ": " + rejected
						}
						return "451 4.2.1 " + whose + ": " + rejected
					},
					Answer: func(m postbox.Mail) string {
						if is.Load() != noAnswer || strings.Contains(m.Raw, "News zz-") {
							return ""
						}
						tried.Add(1)
						return notAnAnswer + " " + whose
					},
				})
				b.addsForm(b.acme, store.Form{ID: "f1", Name: "Contact", EmailTo: desk, WebhookURL: "http://hook.example/T0/zz-secret"})
				b.addsWaitlist(b.acme, store.Waitlist{ID: "w1", Name: "Spring", ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
				b.allows(plan.Change{Messages: number(1000)})
				db := b.main.DB()
				if of != "the main database" {
					b.hosted.in(b.acme, func(s *store.Store) { db = s.DB() })
				}
				q := dbfail.Watch(t, db)
				q.WithWhatIsLeft() // all of a look is beside whoever asks for it
				n, said := 0, ""
				q.EachAloneOf(t, 0, 1, func() {
					q.Unwatched(func() {
						n++
						is.Store(later)
						b.mail.Store(false)
						b.hosted.in(b.acme, func(s *store.Store) { // each look has one message and one sign-up
							if _, err := s.DB().Exec("DELETE FROM runs; UPDATE waitlist_entries SET confirm_owed = 0"); err != nil {
								t.Fatal(err)
							}
						})
						thanked(t, "a message", writes(t, b, n, "/f/f1", chrome, url.Values{"email": {vi}, "message": {"Hello"}}.Encode()))
						b.hosted.in(b.acme, func(s *store.Store) {
							one := store.WaitlistEntry{ID: fmt.Sprint("zz-entry-", n), WaitlistID: "w1", Email: fmt.Sprint(n, vi), RawData: "{}", CreatedAt: b.now()}
							_, err := s.TakeEntry(one, store.NoLimit())
							if err == nil {
								err = s.OweConfirmation(one.ID)
							}
							if err != nil {
								t.Fatal(err)
							}
						})
						b.settled()
						b.hosted.later(2 * time.Minute)
						b.said.Reset()
						tried.Store(0)
						called.Store(0)
						is.Store(way)
						b.mail.Store(way == itBreaks)
					})
					b.behind.SendMail(context.Background())
					b.settled()
					said += b.said.String()
				}, func(string) {})
				// The last look had nothing refused: all of it was tried, and answered as above.
				if way == itBreaks {
					for _, one := range []string{"panic in the email of submission", "panic in the confirmation of sign-up"} {
						if !strings.Contains(said, one) {
							t.Errorf("no line begins with %q: it did not break, or that ended more than the one email; the log has %q", one, regexp.MustCompile(`panic in [^\n]*`).FindAllString(said, -1))
						}
					}
				} else if called.Load() == 0 || tried.Load() < 2 {
					t.Errorf("the last look tried %d emails and %d webhooks, want both emails and the webhook", tried.Load(), called.Load())
				}
				if !strings.Contains(said, "steps that are due: organization "+b.acme) || !strings.Contains(said, dbfail.Word) {
					t.Errorf("no line is about steps that are due, so this tests nothing: %.300q", said)
				}
				for _, one := range []string{vi, desk, "hook.example", "zz-secret", rejected, notAnAnswer} {
					for line := range strings.Lines(strings.ToLower(said)) {
						if strings.Contains(line, "steps that are due") && strings.Contains(line, strings.ToLower(one)) {
							t.Errorf("ORG-AC34 the line has %q: %.300q", one, line)
						}
					}
					if one != rejected && one != notAnAnswer && strings.Contains(strings.ToLower(said), one) {
						t.Errorf("ORG-AC34 the log of a look has %q", one)
					}
				}
			})
		}
	}
}

// TestTheServiceLogsNoAddressOfAnAccount, or of who is invited.
func TestTheServiceLogsNoAddressOfAnAccount(t *testing.T) { // ORG-AC34, decided for T13
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	ada := func(_ *testing.T, b *breaking) []string { return []string{b.ada.ID} }
	const adas = "ada@people.example"
	logNoAddress(t, []unsent{
		{"an invite", []string{ivy, adas}, anyOfThese, func(_ *testing.T, b *breaking, begin func()) {
			v := b.as(b.ada, b.acme)
			begin()
			v.invites(ivy, "member")
		}, idsInMain("SELECT id FROM invites WHERE email = '" + ivy + "'")},
		{"the email of a new account", []string{"new@people.example"}, anyOfThese, func(_ *testing.T, b *breaking, begin func()) {
			begin()
			b.browser().signsUp("new@people.example", hers)
		}, idsInMain("SELECT id FROM users WHERE username = 'new@people.example'")},
		{"the terms of somebody who came by an invite", []string{ivy}, anyOfThese, func(_ *testing.T, b *breaking, begin func()) {
			v, link := b.browser(), b.linkInto(b.acme, ivy)
			page := v.opens(link)
			begin()
			_ = v.lands(v.joinsBy(page))
		}, idsInMain("SELECT id FROM users WHERE username = '" + ivy + "'")},
		{"the email of an account that there is", []string{adas}, anyOfThese, func(_ *testing.T, b *breaking, begin func()) {
			begin()
			b.browser().signsUp(adas, hers)
		}, ada},
		{"the email of a lost password", []string{adas}, anyOfThese, func(_ *testing.T, b *breaking, begin func()) {
			begin()
			b.browser().asksForReset(adas)
		}, ada},
		{"the email to a new address", []string{hersNext, adas}, anyOfThese, func(_ *testing.T, b *breaking, begin func()) {
			v := b.as(b.ada, b.acme)
			begin()
			_ = v.asksForEmail(hersNext, theirPassphrase)
		}, ada},
		{"the email to an old address", []string{adas, hersNext}, anyOfThese, func(_ *testing.T, b *breaking, begin func()) {
			v, link := b.aLink(b.box, service.ChangeEmail)
			b.settled()
			begin()
			v.uses(service.ChangeEmail, link)
		}, ada},
	})
}

// ---- every line there is ----

const aHook = "https://hook.example/T0/zz-secret"

// saysWithout waits until the log has what it is to keep, and fails where it has one of the
// addresses, or none of the ids.
func (b *breaking) saysWithout(t *testing.T, addresses []string, ids func(*testing.T, *breaking) []string, keeps ...string) {
	t.Helper()
	if err := support.Until("the log to say why", func() (bool, string, error) {
		said := b.said.String()
		for _, one := range keeps {
			if !strings.Contains(said, one) && (one != aType || !strings.Contains(said, "panic")) {
				return false, said, nil
			}
		}
		return true, said, nil
	}); err != nil {
		t.Fatalf("ORG-AC34 %v", err)
	}
	b.mail.Store(false)
	b.settled()
	said := strings.ReplaceAll(b.said.String(), `\"`, `"`) // as a line writes an answer of the server
	for _, one := range addresses {
		if at := strings.Index(strings.ToLower(said), one); at >= 0 {
			t.Errorf("ORG-AC34 the log has the address %s: %.200q", one, said[max(0, at-120):])
		}
	}
	if ids == nil {
		return
	}
	any := ids(t, b)
	if len(any) == 0 {
		t.Fatal("there is no id to look for, so this tests nothing")
	}
	if !slices.ContainsFunc(any, func(id string) bool { return strings.Contains(said, id) }) {
		t.Errorf("ORG-AC34 the log does not say which one it was, by any of %q: %.200q", any, said)
	}
}

// TestAnInstallLogsWhomItCouldNotWriteTo, line for line as before.
func TestAnInstallLogsWhomItCouldNotWriteTo(t *testing.T) { // decided for T13
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	said := ownprocess.LogOf(t)
	server := new(telltale)
	server.of.Store([]string{vi})
	server.refuses.Store(true)
	box := postbox.Open(t, server.box())
	m := &mail.Mailer{Host: box.Host, Port: box.Port, From: "Boxworks <hello@boxworks.example>", BaseURL: site, Until: context.Background()}
	r, s := testRouterWith(t, func(d *serverDeps) { d.mailer, d.sendMailer, d.work = m, m, new(underway.Work) })
	if err := errors.Join(
		s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: desk}),
		s.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Spring", ConfirmSubject: "You are in", ConfirmBody: "Thank you."}),
	); err != nil {
		t.Fatal(err)
	}
	// What is ours of a line, and then what the server said, however this version of Go writes an
	// answer of more than one line.
	const code, answer = "RCPT: 550 ", "5.1.1 <" + vi + ">: " + rejected
	for path, line := range map[string]func() string{
		"/f/f1": func() string {
			return "submit: form f1: email failed for submission " + value(t, s.DB(), "SELECT id FROM submissions") + ": send notification: " + code
		},
		"/w/w1": func() string {
			return "waitlist submit: confirmation email to " + vi + " failed: send mail: " + code
		},
	} {
		said.Reset()
		writes(t, r, 1, path, chrome, url.Values{"email": {vi}, "message": {"Hello"}}.Encode())
		if err := support.Until("the log to say why", func() (bool, string, error) {
			return strings.Contains(said.String(), unknownThere), said.String(), nil
		}); err != nil {
			t.Fatal(err)
		}
		_, rest, there := strings.Cut(said.String(), line())
		if !there || !strings.HasPrefix(strings.TrimPrefix(rest, `"`), answer) {
			t.Errorf("the log has no line %q with %q behind it: %.400q", line(), answer, said)
		}
	}
}

// TestEveryLineThatCanHoldAnAddressIsKnown reads the whole program: each function that writes a
// line which can hold somebody's address, or which says or is there because an email was not sent,
// is here with why it may. One that is new is to be looked at, and tested above. What it goes by is in
// internal/astcheck/flow.go, with samples of each way.
func TestEveryLineThatCanHoldAnAddressIsKnown(t *testing.T) { // ORG-AC34, decided for T13
	t.Parallel()
	const (
		held    = "an install has it; TestTheServiceLogsNoAddress and the one after it have the service without"
		install = "an install alone"
		cleaned = "by ids; Accounts.mail takes the addresses out of the answer, which TestTheServiceLogsNoAddressOfAnAccount has"
		data    = "what the data could not do: that names a table and a column, and nothing that is in them"
		stripe  = "what Stripe did not do: of its answer the field and the code alone (stripepay/guard.go)"
		twentys = "what Twenty did not do, in words of our own: of its answer the status and the code alone (twenty/answer.go), TestNothingOfARefusalIsSaidAnywhere"
		toldOf  = "what the data could not do; why the email was not sent is said in warnings.go send"
		beside  = "by ids, and of a panic its type; what a mail server answered is said where it was sent"
	)
	may := map[string]string{
		"internal/broadcaster/broadcaster.go sendGuarded":      held,
		"internal/broadcaster/broadcaster.go sendOne":          held,
		"internal/handler/waitlist_submit.go sendConfirmation": held,
		"internal/handler/owed.go Do":                          held,
		"internal/handler/form_step_waitlist.go Do":            held,                                                                                  // T37
		"internal/handler/form_step_waitlist.go handOver":      held,                                                                                  // T37
		"internal/store/quarantine.go scanHeldExtra":           "by the id of the message, and what JSON says of its data; the step writes such data", // T37
		"internal/handler/confirm_owed.go Send":                "the panic alone and its type, by the id of the sign-up",
		"internal/handler/confirm_owed.go All":                 install + ", by the id of the sign-up and with what its mail server answered",
		"internal/handler/form_step_edit.go tryMail":           "by the id of the form; the service takes the addresses out of the answer, TestTheServiceLogsNoAddress",
		"internal/webhook/steps.go Do":                         held,
		"internal/mail/steps.go Do":                            held,
		"internal/steps/steps.go write":                        held,
		"internal/steps/steps.go try":                          data,
		"internal/steps/steps.go do":                           "the panic alone and its type on the service, by the id of the submission",
		"internal/handler/search.go Page":                      held,
		"internal/handler/oauth.go AuthorizeSubmit":            held + ", by loggedUser",
		"internal/handler/tokens.go Create":                    held + ", by loggedUser, and the key by its id (TestTheLogOfTheServiceHasNoNameOfAKey)",
		"internal/webhook/webhook.go Try":                      held,
		"internal/safe/safe.go Do":                             "what it is given, which whoever gives it answers for; of a panic the service has the type",
		"router.go newRouterFor":                               "a panic, of which the service has the type (underway.Said)",

		"internal/hosted/signup.go createAccount":       cleaned,
		"internal/hosted/signup.go sendAgain":           cleaned,
		"internal/hosted/reset.go forgot":               cleaned,
		"internal/hosted/links.go confirm":              cleaned,
		"internal/hosted/account.go ChangeEmail":        cleaned,
		"internal/hosted/invites.go sendInvite":         cleaned,
		"internal/hosted/letters.go mail":               "by the ids it is given, and it takes the addresses out of the answer",
		"internal/hosted/notify.go Ask":                 "by the id of the organization; Accounts.mail takes the addresses out, TestNoLineNamesWhoALinkWasFor",
		"internal/hosted/limit_mail.go tellOnce":        "by ids; Accounts.mail takes the addresses out, TestTheLogNamesAnOwnerByID and TestTheLogOfAFailedPaymentNamesNobody",
		"internal/hosted/terms_mail.go tellMany":        data + "; by the id of the person, and why an email was not sent is said by tellOnce, which TestTheLogNamesNobodyWhoIsToldOfNewTerms has",
		"internal/hosted/terms_mail.go mailTerms":       cleaned,
		"internal/hosted/limit_mail.go sendNoted":       "as tellOnce, which hands it what the data could not do",
		"internal/hosted/export.go toTell":              "by the id of the organization; Accounts.mail takes the addresses out, TestTheLogNamesNobodyWhoIsToldOfAFile",
		"internal/hosted/warnings.go send":              "why an email was not sent; Accounts.mail takes the addresses out, TestTheLogOfAnEmailToTheRunnerHasNoAddress",
		"internal/hosted/seconds.go tellSecond":         toldOf,
		"internal/hosted/nobody.go endForNobody":        toldOf,
		"internal/hosted/till.go tellMistakes":          toldOf,
		"internal/hosted/background.go Round":           beside,
		"internal/hosted/background.go say":             beside,
		"internal/hosted/background.go tell":            beside,
		"internal/hosted/background.go beginSteps":      data + ", by the ids of the organization and the submission; what was answered stays with the run (TestALookForStepsThatAreDueLogsNoAddress)",
		"internal/hosted/background.go tellLook":        beside,
		"internal/hosted/background.go tellWaiting":     beside,
		"internal/hosted/plan_mail.go tellLater":        beside,
		"internal/hosted/background.go looked":          "by the id of the organization, and of a panic its type (failures)",
		"internal/hosted/put_off.go dropPutOff":         "by the id of the organization, and of a panic its type (failures)",
		"internal/hosted/export.go make":                "by the id of the organization, and of a panic its type",
		"internal/hosted/plan_mail.go SendNotification": "what the data could not do, by the id of the organization; why it was not sent is given back, and goes to deliveries",
		"internal/hosted/plan_mail.go SendLetter":       "what the data could not do, by the id of the organization; why it was not sent is given back",

		"internal/hosted/billing.go BillCard":     stripe,
		"internal/hosted/billing.go SendReceipts": stripe,
		"internal/hosted/keep.go toCard":          stripe,
		"internal/hosted/failed_pages.go FixCard": stripe,
		"internal/hosted/failed_pages.go Press":   stripe,
		"internal/hosted/pay.go toPaymentPage":    stripe,

		"internal/handler/twenty_page.go checkTwenty":   twentys,
		"internal/handler/twenty_step.go askTwenty":     twentys,
		"internal/handler/twenty_step.go testTwenty":    twentys + "; or " + data,
		"internal/handler/twenty_step.go stepView":      data + ", by the id of the form; what Twenty did not do is said in askTwenty",
		"internal/handler/twenty_page.go TwentyPage":    data,
		"internal/handler/twenty_page.go ConnectTwenty": data + "; what Twenty did not do is said in checkTwenty",
		"internal/twenty/steps.go save":                 data + "; what Twenty answered stays with the run",

		"internal/mcpserver/actions.go addAction":    data + ", by the id of the form; what was typed is in no line",
		"internal/mcpserver/make_form.go changeForm": data + ", by the id of the form; what was typed is in no line",
		// A rule that is refused or there already, whose words hold its value, is answered before broke.
		"internal/mcpserver/tools.go registerInstanceWideTools": data,

		"internal/handler/auth.go LoginSubmit":            data + ", neither the name nor the password",
		"internal/handler/users.go CreateUser":            data,
		"internal/handler/users.go UpdatePassword":        data,
		"internal/handler/forms_notice.go yesBox":         data,
		"internal/handler/page.go Shell":                  data,
		"internal/handler/quarantine_rules.go AddRule":    data + "; a wrong value is said on the page alone",
		"internal/hosted/deleting.go Delete":              data,
		"internal/hosted/members.go SendInvite":           data + "; why the invite was not sent is said in sendInvite",
		"internal/hosted/members.go InviteAgain":          data + "; why the invite was not sent is said in sendInvite",
		"internal/service/invites.go JoinAnew":            data + ", or why a password could not be kept, without it",
		"internal/hosted/till.go TakeNews":                data + ", or that what came is not proven to be Stripe's",
		"internal/hosted/invites.go joinAnew":             data,
		"internal/hosted/links.go showsPassword":          data,
		"internal/hosted/members.go SetRole":              data,
		"internal/hosted/pressed.go provesInvited":        data,
		"internal/hosted/reset.go reset":                  data,
		"internal/hosted/reset.go usedAgain":              data,
		"internal/handler/waitlist_people.go ExportCSV":   "that the download could not be written, by the id of the waitlist",
		"internal/handler/submissions.go ExportCSV":       "that the download could not be written, by the id of the form",
		"internal/handler/submit_chosen.go refuseFields":  "no line of a log: the answer to who sent the fields, of the labels that the owner gave them",
		"internal/handler/submit.go Handle":               "what could not be read of a request or written to the data, by the id of the form",
		"internal/handler/oauth.go Register":              "the id of an app, and the name that it gives itself",
		"hosted.go apps":                                  "as Register, to which it hands how an app is kept",
		"internal/handler/quarantine.go Sender":           "an install alone, in main: a rule of its own that can match nothing",
		"internal/handler/waitlist_submit.go Handle":      "what could not be read of a request or written to the data, by the id of the waitlist",
		"internal/handler/quarantine.go Page":             "the id of a message, from the address of the page",
		"internal/handler/quarantine_actions.go Empty":    "a time that the form did not say as a time",
		"internal/handler/oauth.go AuthorizePage":         "the id of an app, from the address of the page",
		"internal/handler/oauth.go Token":                 "the id that an app gives as its own",
		"internal/usage/send.go sayLost":                  "why a count was not sent to OpenPanel, which is given no address of anybody's mailbox; TestTheLogSaysThatAnEventWasNotCounted",
		"internal/usage/send.go drain":                    "the same reason, on its way to that line",
		"internal/handler/submit.go redirectTarget":       "the origin alone of where a form leads to",
		"internal/screen/internal/rules/rules.go matches": "the kind of a rule, and not what it is for",

		"internal/config/hosted.go loadHosted":      "at a start that is refused: whoever runs it is told what they typed for themselves",
		"main.go loadConfig":                        "at a start that is refused: whoever runs it is told what they typed for themselves",
		"main.go main":                              install + ": the rules of its own that can match nothing",
		"routes.go routes":                          install + ": where the digest goes",
		"internal/handler/digest.go Start":          install + ": where the digest went",
		"internal/handler/tokens.go Delete":         install,
		"internal/handler/tokens.go disconnect":     held + ", by loggedUser, and the app by its id",
		"internal/handler/oauth.go logDecision":     held + ", by loggedUser; of an agent that runs the service the ids alone",
		"hosted_owner.go mountOwner":                data,
		"internal/ownermcp/ask.go askTools":         "names of organizations in a refusal that the agent is answered, quoted; told writes no refusal of ours into the log",
		"internal/hosted/asked_page.go delete":      data + ", or why the password could not be asked, by ids",
		"internal/hosted/account.go TellOfAgent":    "that the owner was not told of an agent, by the ids; the reason without its addresses (mail)",
		"internal/hosted/limits.go SendFailed":      data + ", by the id of the organization",
		"internal/handler/service_agents.go proved": data + ", or why the password could not be asked, by the id of the app",
	}
	program := astcheck.Whole(t, ".")
	found, addresses := program.Lines()
	for _, one := range []string{"Username", "EmailTo", "Contact", "Email"} { // among those that it is to find by itself
		if !addresses[one] {
			t.Errorf("ORG-AC34 no email is seen to go to a field %s, so this follows too little: %v", one, addresses)
		}
	}
	for where := range found {
		if may[where] == "" {
			t.Errorf("ORG-AC34 %s writes a line that can hold somebody's address, or why one was not written to, and nobody said why it may", where)
		}
	}
	for where := range may {
		if !found[where] {
			t.Errorf("ORG-AC34 %s writes no such line any more, or this no longer sees it", where)
		}
	}
}
