package main

import (
	"context"
	"database/sql"
	"errors"
	"go/ast"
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

// somebody are the names that the program has for an address, and for what may be one.
var somebody = []string{"email", "emailto", "username", "user", "to", "before", "address", "recipient", "digestto", "query", "typed", "requested"}

// writesALine are the calls that write one, and sendsSomething those that send an email or a
// webhook, as calledAs has them.
var (
	writesALine    = []string{"log", "safe.Do", "Work.Do", "logf", "logUnsent", "Broke", "broke", "notSent", "say", "trouble", "logged", "unanswered"}
	sendsSomething = []string{"w.send", "SendLetter", "SendNotification", "Confirm", "mail", "email", "emailReset", "emailChange", "emailAgain", "sendGuarded", "try", "b.send", "toRunner"}
)

// calledAs is the name of what is called: "log" for all of that package, and with what it is
// of for a way to tell of a message, since that of a page is h.send, and for what names in the
// log the work that ended in a panic.
func calledAs(call *ast.CallExpr) string {
	switch to := call.Fun.(type) {
	case *ast.Ident:
		return to.Name
	case *ast.SelectorExpr:
		of := ""
		switch x := to.X.(type) {
		case *ast.Ident:
			of = x.Name
		case *ast.SelectorExpr:
			of = x.Sel.Name
		}
		switch whole := of + "." + to.Sel.Name; {
		case of == "log":
			return "log"
		case whole == "work.Do" || whole == "Work.Do":
			return "Work.Do"
		case whole == "safe.Do" || whole == "w.send":
			return whole
		case whole == "b.send" && !toAPage(call):
			return whole
		}
		return to.Sel.Name
	}
	return ""
}

// toAPage says that what is sent goes to whoever asked for a page, which stands first there.
func toAPage(call *ast.CallExpr) bool {
	if len(call.Args) == 0 {
		return false
	}
	first, plain := call.Args[0].(*ast.Ident)
	return plain && first.Name == "w"
}

// logging are the functions of a file that write a line which names somebody, or which has why
// something could not be sent: the server's own words, and those repeat whose it was.
func logging(f *ast.File) (naming, sending []string) {
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		names, sends, logs := false, false, false
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			called := calledAs(call)
			sends = sends || slices.Contains(sendsSomething, called)
			if !slices.Contains(writesALine, called) {
				return true
			}
			logs = true
			for _, arg := range call.Args {
				ast.Inspect(arg, func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.FuncLit:
						return false // what is done, and not what is said
					case *ast.SelectorExpr:
						names = names || slices.Contains(somebody, strings.ToLower(n.Sel.Name))
						_, plain := n.X.(*ast.Ident)
						return !plain // user.ID names nobody
					case *ast.Ident:
						names = names || slices.Contains(somebody, strings.ToLower(n.Name))
					}
					return true
				})
			}
			return true
		})
		if names {
			naming = append(naming, fn.Name.Name)
		}
		if logs && sends {
			sending = append(sending, fn.Name.Name)
		}
	}
	return naming, sending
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

var (
	namesSomebody = astcheck.Detector{
		Name:  "a line of the log that names somebody",
		Match: func(f *ast.File) bool { names, _ := logging(f); return len(names) > 0 },
		Positive: map[string]string{
			"by their name":      "package a\nfunc b() { log.Printf(\"%s\", user.Username) }\n",
			"put together":       "package a\nfunc b(to string) { safe.Do(\"send to \"+to, func() {}) }\n",
			"in an error":        "package a\nfunc b(query string) { h.Broke(w, fmt.Errorf(\"%q\", query)) }\n",
			"in one before":      "package a\nfunc b(query string) { a.broke(w, fmt.Errorf(\"%q\", query)) }\n",
			"in what is counted": "package a\nfunc b(to string) { h.Work.Do(\"send to \"+to, func() {}) }\n",
			"further inside":     "package a\nfunc b() { log.Print(sub.Form.EmailTo) }\n",
			"in what is begun":   "package a\nfunc b() { go func() { log.Print(email) }() }\n",
			"where it is asked":  "package a\nfunc b() { logUnsent(w, \"email\", err, \"%s\", email) }\n",
		},
		Negative: map[string]string{
			"by their id":          "package a\nfunc b() { log.Printf(\"%s\", user.ID) }\n",
			"in what is done":      "package a\nfunc b(to string) { safe.Do(\"send\", func() { m.Send(to) }) }\n",
			"to somebody, no line": "package a\nfunc b() { fmt.Println(email) }\n",
		},
	}
	whyNotSent = astcheck.Detector{
		Name:  "a line of the log with why an email was not sent",
		Match: func(f *ast.File) bool { _, sends := logging(f); return len(sends) > 0 },
		Positive: map[string]string{
			"a letter":      "package a\nfunc b() { if err := m.SendLetter(to, s, l); err != nil { log.Print(err) } }\n",
			"a way":         "package a\nfunc b() { if err := w.send(f, s); err != nil { log.Print(err) } }\n",
			"beside it":     "package a\nfunc b() { Work.Go(\"\", func() { log.Print(a.mail(to, e)) }) }\n",
			"what is given": "package a\nfunc b(email func() error) { log.Print(email()) }\n",
			"said once":     "package a\nfunc b() { err := b.o.Accounts.mail(to, e); b.say(\"it\", \"\", err) }\n",
			"of the runner": "package a\nfunc b() { if !b.toRunner(\"it\", e) { log.Print(err) } }\n",
			"to an owner":   "package a\nfunc b() { b.send(\"it\", to, e, \"\"); b.say(\"it\", \"\", err) }\n",
		},
		Negative: map[string]string{
			"a page":       "package a\nfunc b() { h.send(w, n, 200, d); log.Print(err) }\n",
			"a page of b":  "package a\nfunc b() { b.send(w, n, 200, d); log.Print(err) }\n",
			"without line": "package a\nfunc b() error { return m.SendLetter(to, s, l) }\n",
		},
	}
)

// TestEveryLineThatCanHoldAnAddressIsKnown reads the whole program: each function that writes a
// line which names somebody, or which has why an email or a webhook was not sent, is here with
// why it may. One that is new is to be looked at, and tested above.
func TestEveryLineThatCanHoldAnAddressIsKnown(t *testing.T) { // ORG-AC34, decided for T13
	t.Parallel()
	namesSomebody.Verify(t)
	whyNotSent.Verify(t)
	const (
		held    = "an install has the address; TestTheServiceLogsNoAddress and the one after it have the service without"
		install = "an install alone"
		toldOf  = "what the data could not do; why the email was not sent is said in warnings.go send"
	)
	may := map[string]string{
		"internal/broadcaster/broadcaster.go sendGuarded":      held,
		"internal/broadcaster/broadcaster.go sendOne":          held,
		"internal/handler/waitlist_submit.go sendConfirmation": held,
		"internal/handler/submit.go deliveries":                held,
		"internal/handler/owed.go send":                        held,
		"internal/handler/search.go Page":                      held,
		"internal/hosted/invites.go sendInvite":                held,
		"internal/hosted/signup.go send":                       held,
		"internal/hosted/reset.go forgot":                      held,
		"internal/hosted/links.go confirm":                     held,
		"internal/hosted/account.go ChangeEmail":               held,
		"internal/webhook/webhook.go Try":                      held,
		"internal/hosted/notify.go Ask":                        "by the id of the organization; Accounts.mail takes the addresses out, TestNoLineNamesWhoALinkWasFor",
		"internal/hosted/letters.go mail":                      "by the ids it is given; it takes the addresses out of the answer, and the tests above send with it",
		"internal/hosted/background.go confirm":                "the panic alone, by the id of the sign-up",
		"internal/hosted/limit_mail.go tellOnce":               "by ids; Accounts.mail takes the addresses out, TestTheLogNamesAnOwnerByID and TestTheLogOfAFailedPaymentNamesNobody",
		"internal/hosted/failed_pages.go Press":                "what the data could not do; its try is one of a payment, and no email",
		"internal/hosted/export.go tell":                       "by the id of the organization; Accounts.mail takes the addresses out, TestTheLogNamesNobodyWhoIsToldOfAFile",
		"internal/hosted/warnings.go send":                     "why an email was not sent; Accounts.mail takes the addresses out, TestTheLogOfAnEmailToTheRunnerHasNoAddress",
		"internal/hosted/till.go tellMistakes":                 toldOf,
		"internal/hosted/failed_mail.go tellByHand":            toldOf,
		"internal/hosted/seconds.go tellSecond":                toldOf,
		"internal/hosted/nobody.go endForNobody":               toldOf,
		"internal/hosted/plan_mail.go SendNotification":        "what the data could not do, by the id of the organization; why it was not sent is given back, and goes to deliveries",
		"internal/handler/limits_box.go waitsOf":               "what the data could not do; its mail is whether emails are switched on",
		"internal/handler/submit.go redirectTarget":            "the origin alone of where a form leads to",
		"internal/handler/auth.go LoginSubmit":                 "what the data could not do; neither the name nor the password",
		"internal/hosted/signup.go createAccount":              "what the data could not do; its email goes out in send",
		"routes.go routes":                                     install + ": where the digest goes",
		"internal/handler/digest.go Start":                     install + ": where the digest went",
		"internal/handler/tokens.go Delete":                    install,
		"internal/handler/tokens.go RevokeGrant":               install,
	}
	unmet := map[string]bool{} // of what this watches for
	for _, name := range slices.Concat(writesALine, sendsSomething, somebody) {
		unmet[name] = true
	}
	met := map[string]bool{}
	for _, folder := range astcheck.Folders(t, ".") {
		_, files := astcheck.Package(t, folder)
		for path, f := range files {
			if strings.HasPrefix(path, "internal/ownprocess/") { // of the tests
				continue
			}
			ast.Inspect(f, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.CallExpr:
					delete(unmet, calledAs(n))
				case *ast.Ident:
					if name := strings.ToLower(n.Name); slices.Contains(somebody, name) {
						delete(unmet, name)
					}
				}
				return true
			})
			names, sends := logging(f)
			for _, fn := range append(names, sends...) {
				where := path + " " + fn
				met[where] = true
				if may[where] == "" {
					t.Errorf("ORG-AC34 %s writes a line that can hold somebody's address, and nobody said why it may", where)
				}
			}
		}
	}
	for name := range unmet {
		t.Errorf("ORG-AC34 the program has no %s any more, so this watches for nothing. Give it the name that this has now.", name)
	}
	for where := range may {
		if !met[where] {
			t.Errorf("ORG-AC34 %s writes no such line any more, or this no longer sees it", where)
		}
	}
}
