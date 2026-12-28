package main

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/ownprocess"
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
			v.asksForEmail(hersNext, theirPassphrase)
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

// mayName are the functions of a program that write a line which can hold somebody's address, or which
// says or is there because an email was not sent. It goes by no name of ours: an address is whatever comes
// to the mail server as the one to write to, or was typed into a page, a line is what comes to a log, and
// between them each value is followed from call to call.
func mayName(p *astcheck.Program) (all, addresses map[string]bool) {
	const toServer = "(*net/smtp.Client).Rcpt"
	words, answers, sent := p.Flow(astcheck.Text), p.Flow(astcheck.TextOrAnswer), p.Back(toServer)
	whom := words.Origins(p.Given(toServer))
	typed := p.Back("(*net/http.Request).FormValue", "(*net/http.Request).PostFormValue", "(*net/url.URL).Query", "(net/url.Values).Get", "net/url.ParseQuery")
	all = words.Written(append(typed, whom...))
	maps.Copy(all, answers.Written(sent))
	maps.Copy(all, answers.Decided(sent))
	return all, words.Fields(whom)
}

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

// inSmall is a program with an address, a way to write to it and a line, to which a sample adds zz.
const inSmall = `package a

import ("errors"; "fmt"; "log"; "net/http"; "net/smtp"; "os"; "strings")

type user struct{ ID, Username string }
type mailer struct { c *smtp.Client; Contact string }
type sends interface{ letter(to string) error }
type way struct{ send func(to string) error }

func (m *mailer) letter(to string) error {
	if err := m.c.Rcpt(to); err != nil {
		return fmt.Errorf("send: %w", err)
	}
	return nil
}
func (m *mailer) sent(to string) bool { return m.letter(to) == nil }
func (m *mailer) both(u user) { _, _ = m.letter(u.Username), m.letter(m.Contact) }
func broke(err error) { log.Print(err) }
func failed(err error) { if err != nil { broke(err) } }
func does(what string, do func()) { log.Print(what); do() }
var _, _, _, _ = errors.New, strings.ToLower, os.Stderr, http.Error

`

var (
	seenAsALine = map[string]string{
		"by their name":                    `func zz(u user) { log.Printf("%s", u.Username) }`,
		"put together":                     `func zz(u user) { does("send to "+strings.ToLower(u.Username), func() {}) }`,
		"all of somebody":                  `func zz(u *user) { log.Printf("%v", u) }`,
		"among others":                     `func zz(all []user) { log.Print(all) }`,
		"in what is begun":                 `func zz(u user) { go func() { log.Print(u.Username) }() }`,
		"through another that logs":        `func zz(u user) { failed(errors.New(u.Username)) }`,
		"through one that a value holds":   `func zz(u user) { say := failed; say(errors.New(u.Username)) }`,
		"kept in between":                  `type kept struct{ why string }; func set(k *kept, u user) { k.why = u.Username }; func zz(k *kept) { log.Print(k.why) }`,
		"under another name":               `func of(u user) (whom string) { whom = u.Username; return }; func zz(u user) { one := of(u); log.Print(one) }`,
		"whoever runs it":                  `func zz(m *mailer) { log.Print(m.Contact) }`,
		"to whom it is written":            `func zz(m *mailer, whom string) { _ = m.letter(whom); log.Print(whom) }`,
		"what is typed":                    `func zz(r *http.Request) { log.Print(r.FormValue("q")) }`,
		"what is thrown":                   `func throws(u user) { panic(u.Username) }; func zz() { defer func() { log.Print(recover()) }() }`,
		"where a command says it":          `func zz(u user) { fmt.Fprintln(os.Stderr, u.Username) }`,
		"why it was not sent":              `func zz(m *mailer) { log.Print(m.letter("")) }`,
		"why, handed up":                   `func up(m *mailer) error { return m.letter("") }; func zz(m *mailer) { log.Print(up(m)) }`,
		"why, handed up without its words": `type bare struct{ error }; func (bare) Error() string { return "" }; func up(m *mailer) error { if err := m.letter(""); err != nil { return bare{err} }; return nil }; func zz(m *mailer) { if up(m) != nil { log.Print("no") } }`,
		"why, by an interface":             `func zz(s sends) { failed(s.letter("")) }`,
		"why, by a way":                    `func ways(s sends) []way { return []way{{s.letter}} }; func zz(s sends) { for _, w := range ways(s) { log.Print(w.send("")) } }`,
		"that it was not sent":             `func zz(m *mailer) { if !m.sent("") { log.Print("not sent") } }`,
		"that, through another that logs":  `func zz(m *mailer) { ok := m.sent(""); switch { case !ok: failed(errors.New("not sent")) } }`,
	}
	seenAsNone = map[string]string{
		"by their id":                   `func zz(u user) { log.Print(u.ID) }`,
		"in what is done":               `func zz(m *mailer, u user) { does("send", func() { _ = m.letter(u.Username) }) }`,
		"to somebody, and in no line":   `func zz(u user) { fmt.Println(u.Username) }`,
		"whether there is one":          `func zz(u user) { log.Print(u.Username == "") }`,
		"why, and in no line":           `func zz(m *mailer) error { return m.letter("") }`,
		"what a helper gives to others": `func low(s string) string { return strings.ToLower(s) }; func lows(u user) string { return low(u.Username) }; func zz() { log.Print(low("x")) }`,
		"a page":                        `func zz(w http.ResponseWriter, u user) { http.Error(w, u.Username, 200); log.Print("done") }`,
	}
)

// TestEveryLineThatCanHoldAnAddressIsKnown reads the whole program: each function that writes a
// line which can hold somebody's address, or which says or is there because an email was not sent,
// is here with why it may. One that is new is to be looked at, and tested above.
func TestEveryLineThatCanHoldAnAddressIsKnown(t *testing.T) { // ORG-AC34, decided for T13
	t.Parallel()
	const (
		held    = "an install has it; TestTheServiceLogsNoAddress and the one after it have the service without"
		install = "an install alone"
		cleaned = "by ids; Accounts.mail takes the addresses out of the answer, which TestTheServiceLogsNoAddressOfAnAccount has"
		data    = "what the data could not do: that names a table and a column, and nothing that is in them"
		stripe  = "what Stripe did not do: of its answer the field and the code alone (stripepay/guard.go)"
		toldOf  = "what the data could not do; why the email was not sent is said in look.go send"
		beside  = "by ids, and of a panic its type; what a mail server answered is said where it was sent"
	)
	may := map[string]string{
		"internal/broadcaster/broadcaster.go sendGuarded":      held,
		"internal/broadcaster/broadcaster.go sendOne":          held,
		"internal/handler/waitlist_submit.go sendConfirmation": held,
		"internal/handler/submit.go deliveries":                held,
		"internal/handler/owed.go send":                        held,
		"internal/handler/search.go Page":                      held,
		"internal/handler/oauth.go AuthorizeSubmit":            held + ", by loggedUser",
		"internal/handler/tokens.go Create":                    held + ", by loggedUser",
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
		"internal/hosted/limit_mail.go sendNoted":       "as tellOnce, which hands it what the data could not do",
		"internal/hosted/export.go tell":                "by the id of the organization; Accounts.mail takes the addresses out, TestTheLogNamesNobodyWhoIsToldOfAFile",
		"internal/hosted/look.go send":                  "why an email was not sent; Accounts.mail takes the addresses out, TestTheLogOfAnEmailToTheRunnerHasNoAddress",
		"internal/hosted/look.go tellSecond":            toldOf,
		"internal/hosted/nobody.go endForNobody":        toldOf,
		"internal/hosted/till.go tellMistakes":          toldOf,
		"internal/hosted/background.go confirm":         "the panic alone and its type, by the id of the sign-up",
		"internal/hosted/background.go Round":           beside,
		"internal/hosted/background.go say":             beside,
		"internal/hosted/background.go tell":            beside,
		"internal/hosted/background.go tellLook":        beside,
		"internal/hosted/background.go tellWaiting":     beside,
		"internal/hosted/plan_mail.go tellLater":        beside,
		"internal/hosted/background.go lookAtChange":    "by the id of the organization, and of a panic its type (failures)",
		"internal/hosted/put_off.go dropPutOff":         "by the id of the organization, and of a panic its type (failures)",
		"internal/hosted/export.go make":                "by the id of the organization, and of a panic its type",
		"internal/hosted/plan_mail.go SendNotification": "what the data could not do, by the id of the organization; why it was not sent is given back, and goes to deliveries",
		"internal/hosted/plan_mail.go SendLetter":       "what the data could not do, by the id of the organization; why it was not sent is given back",

		"internal/hosted/billing.go BillCard":     stripe,
		"internal/hosted/billing.go SendReceipts": stripe,
		"internal/hosted/change_pages.go toCard":  stripe,
		"internal/hosted/failed_pages.go FixCard": stripe,
		"internal/hosted/failed_pages.go Press":   stripe,
		"internal/hosted/pay.go toPaymentPage":    stripe,

		"internal/handler/auth.go LoginSubmit":            data + ", neither the name nor the password",
		"internal/handler/users.go CreateUser":            data,
		"internal/handler/users.go UpdatePassword":        data,
		"internal/handler/forms_notice.go yesBox":         data,
		"internal/handler/page.go Shell":                  data,
		"internal/handler/quarantine_rules.go AddRule":    data + "; a wrong value is said on the page alone",
		"internal/hosted/deleting.go Delete":              data,
		"internal/hosted/invites.go joinAnew":             data,
		"internal/hosted/links.go showsPassword":          data,
		"internal/hosted/members.go SetRole":              data,
		"internal/hosted/pressed.go provesInvited":        data,
		"internal/hosted/reset.go reset":                  data,
		"internal/hosted/reset.go usedAgain":              data,
		"internal/handler/forms.go TestWebhook":           "that the browser has gone, or the id of the form",
		"internal/handler/waitlist_people.go ExportCSV":   "that the download could not be written, by the id of the waitlist",
		"internal/handler/waitlist_submit.go Handle":      "what could not be read of a request or written to the data, by the id of the waitlist",
		"internal/handler/quarantine.go Page":             "the id of a message, from the address of the page",
		"internal/handler/quarantine_actions.go Empty":    "a time that the form did not say as a time",
		"internal/handler/oauth.go AuthorizePage":         "the id of an app, from the address of the page",
		"internal/handler/oauth.go Token":                 "the id that an app gives as its own",
		"internal/handler/submit.go redirectTarget":       "the origin alone of where a form leads to",
		"internal/screen/internal/rules/rules.go matches": "the kind of a rule, and not what it is for",

		"internal/config/hosted.go loadHosted":   "at a start that is refused: whoever runs it is told what they typed for themselves",
		"main.go loadConfig":                     "at a start that is refused: whoever runs it is told what they typed for themselves",
		"main.go main":                           install + ": the rules of its own that can match nothing",
		"routes.go routes":                       install + ": where the digest goes",
		"internal/handler/digest.go Start":       install + ": where the digest went",
		"internal/handler/tokens.go Delete":      install,
		"internal/handler/tokens.go RevokeGrant": install,
	}
	program := astcheck.Whole(t, ".")
	for what, zz := range seenAsALine {
		if found, _ := mayName(program.Alone(t, inSmall+zz)); !found["fixture.go zz"] {
			t.Errorf("a line that has it is not seen: %s", what)
		}
	}
	for what, zz := range seenAsNone {
		if found, _ := mayName(program.Alone(t, inSmall+zz)); found["fixture.go zz"] {
			t.Errorf("this is taken for a line that has it: %s", what)
		}
	}
	found, addresses := mayName(program)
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
