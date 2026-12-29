package main

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/webhook"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// How the tests of the freebie's email (T42 of phase 4) ask for a freebie, read what came by email, and
// read who got it. What is expected comes from the cases of T42 in planning/epics/phase-4-after-a-submit.md,
// its design (E1, E7 to E13, E29 to E33, E44, E69, E71) and the pictures email.freebie.* and
// form.recipients.* in planning/design/batch-3.

const (
	whoGotIt    = itsFreebie + "/recipients"
	sendItAgain = "Send again"
	// theSubject and theText are what the owner wrote, as the picture has it.
	theSubject = "Your price list for 2027"
	theText    = "Hi {{name}},\n\nhere is the price list you asked for. Write back if you have a question.\n\nAda, Boxworks"
)

var priceList = []byte("%PDF-1.7 the prices of 2027")

// giving is an install whose form f1, "Quote request", gives a file, and whose emails go to a mail
// server of the test. Nothing looks for what is due until it starts again.
type giving struct {
	*followed
	visitors int // who filled in the form so far, each from a computer of their own
}

func newGiving(t *testing.T) *giving {
	t.Helper()
	g := &giving{followed: newFollowed(t)}
	g.gives(store.Freebie{Name: "Price list 2027.pdf"}, priceList)
	return g
}

// gives has the form give this from now on. What it leaves out of the email is as the picture has it.
func (g *giving) gives(f store.Freebie, content []byte) {
	g.t.Helper()
	f.FormID, f.Since = "f1", time.Now()
	if f.Subject == "" {
		f.Subject = theSubject
	}
	if f.Text == "" {
		f.Text = theText
	}
	var err error
	if f.Link != "" {
		err = g.s.SaveFreebie(f, nil)
	} else {
		err = g.s.SaveFreebie(f, strings.NewReader(string(content)))
	}
	if err != nil {
		g.t.Fatal(err)
	}
}

func typedBy(name, address string) url.Values {
	return url.Values{"name": {name}, "email": {address}, "message": {"the price list, please"}}
}

// asks fills in the form as somebody new, waits until the email was tried or is not to be, and gives
// the message.
func (g *giving) asks(name, address string) (message string) {
	g.t.Helper()
	return g.sends(typedBy(name, address))
}

func (g *giving) sends(fields url.Values) (message string) {
	g.t.Helper()
	g.visitors++
	_, a := fillsIn(g.t, g.r, 1000+g.visitors, "f1", chrome, fields.Encode())
	if a.status != http.StatusFound {
		g.t.Fatalf("the form answers %d to %q: %q", a.status, a.to, a.words)
	}
	message = value(g.t, g.s.DB(), "SELECT id FROM submissions ORDER BY rowid DESC LIMIT 1")
	if value(g.t, g.s.DB(), "SELECT is_held FROM submissions WHERE id = ?", message) != "0" {
		g.t.Fatalf("the message %v is held", fields)
	}
	support.Comes(g.t, "the message's steps to have been tried", func() (any, bool) {
		left := value(g.t, g.s.DB(), "SELECT count(*) FROM runs WHERE submission_id = ? AND state = 'waits' AND (tries = 0 OR claimed_until <> '')", message)
		return left + " not yet", left == "0"
	})
	return message
}

// startsAgain is the program started once more on the same data, which then does what is due. Every try
// that was put off is due.
func (g *giving) startsAgain() {
	g.t.Helper()
	g.sql("UPDATE runs SET not_before = '' WHERE state = 'waits'")
	m := &mail.Mailer{Host: g.box.Host, Port: g.box.Port, From: "Boxworks <hello@boxworks.example>", BaseURL: site}
	d := depsOf(g.t, g.s)
	d.mailer, d.sendMailer = m, m
	g.r = routes(d)
	g.v = admin(g.t, g.r)
	g.settled()
}

// withoutMail is startsAgain with no mail server set.
func (g *giving) withoutMail() {
	g.t.Helper()
	g.r = routes(depsOf(g.t, g.s))
	g.v = admin(g.t, g.r)
}

// depsOf is what the program starts with on this data, but for a mail server.
func depsOf(t *testing.T, s *store.Store) serverDeps {
	return serverDeps{
		store: s, templates: shippedTemplates(t), webhook: webhook.NewSender(), everyone: roles.Everything(), limits: handler.NoLimits{}, work: untilTheEnd(t),
		cfg: config.Config{BaseURL: site, SecretKey: strings.Repeat("a", 32), RateBurst: 200, RatePerMinute: 600},
	}
}

// settled waits until no email of a freebie waits any more, but for one that a try put off.
func (g *giving) settled() {
	g.t.Helper()
	support.Comes(g.t, "the emails of the freebies to be dealt with", func() (any, bool) {
		n := value(g.t, g.s.DB(), "SELECT count(*) FROM runs WHERE kind = 'freebie' AND state = 'waits' AND (not_before = '' OR claimed_until <> '')")
		return n + " wait", n == "0"
	})
}

// got are the emails that somebody has, of whichever spelling of the address, once there are so many.
// It fails where there are others.
func (g *giving) got(item, address string, want int) (all []postbox.Email) {
	g.t.Helper()
	return gotBy(g.t, g.box, item, address, want)
}

func gotBy(t *testing.T, box *postbox.Box, item, address string, want int) (all []postbox.Email) {
	t.Helper()
	for _, m := range box.Got() {
		if len(m.To) != 1 {
			t.Errorf("%s an email goes to %q, want one person", item, m.To)
		}
		if slices.ContainsFunc(m.To, func(to string) bool { return strings.EqualFold(to, address) }) {
			all = append(all, m.Open(t))
		}
	}
	if len(all) != want {
		t.Fatalf("%s %s has %d emails, want %d", item, address, len(all), want)
	}
	return all
}

// aGift is the address in an email that gives a freebie: our own, with a key.
var aGift = regexp.MustCompile(`^` + regexp.QuoteMeta(site) + `(/f/[^/]+/thanks/([A-Za-z0-9_-]{22,64}))(/file)?$`)

// giftIn is where the one button of an email leads, at our own address, with its words and its key.
// The plain version has the same address.
func giftIn(t *testing.T, item string, e postbox.Email) (path, key, button string) {
	t.Helper()
	links := e.Page.Links()
	if len(links) != 1 {
		t.Fatalf("%s the email has the links %q, want one", item, links)
	}
	m := aGift.FindStringSubmatch(links[0])
	if m == nil {
		t.Fatalf("%s the button leads to %q, want our own address with a key", item, links[0])
	}
	if !strings.Contains(e.Text, links[0]) || strings.Count(e.Text, "://") != 1 {
		t.Errorf("%s the plain version has not the address of the button alone:\n%s", item, e.Text)
	}
	for _, a := range e.Page.All("a") {
		button = strings.Join(strings.Fields(a.Text()), " ")
	}
	return m[1], m[2], button
}

// opensGift opens what an email gives, in a browser that was never here: the page with the freebie.
func opensGift(t *testing.T, r http.Handler, item string, e postbox.Email) answer {
	t.Helper()
	path, _, _ := giftIn(t, item, e)
	return newVisitor(t, r).get(path)
}

// gives fails unless the button of an email gives this file.
func givesTheFile(t *testing.T, r http.Handler, item string, e postbox.Email, name string, content []byte) {
	t.Helper()
	path, _, _ := giftIn(t, item, e)
	isDownload(t, item, newVisitor(t, r).get(path+"/file"), name, content)
}

// says is what the page of a message says of its freebie, "" for nothing.
func (g *giving) says(message string) string {
	g.t.Helper()
	for _, line := range g.opens(message).lines {
		if strings.Contains(strings.ToLower(line.words), "freebie") {
			return line.words
		}
	}
	return ""
}

// ---- who got it ----

// aLine is one line of "Who got it": the person, the latest time and how it went.
type aLine struct {
	answer
	person, when, how string
	again             *formOn // what "Send again" sends, or nil
}

// linesOn are the lines of that page, from top to bottom. Its columns are Person, When and How.
func linesOn(a answer) (all []aLine) {
	_, text, _ := strings.Cut(mainOf(a).body, "<tbody")
	text, _, _ = strings.Cut(text, "</tbody>")
	for n, row := range strings.Split(text, "<tr")[1:] {
		one := aLine{answer: piece(a, fmt.Sprint("line ", n+1), "<tr"+row)}
		one.again = one.buttonOf(sendItAgain)
		for i, cell := range strings.Split(row, "<td")[1:] {
			cell, _, _ = strings.Cut("<td"+cell, "<form")
			switch words := piece(a, "", cell).words; i {
			case 0:
				one.person = words
			case 1:
				one.when = words
			default:
				one.how = strings.TrimSpace(one.how + " " + words)
			}
		}
		all = append(all, one)
	}
	return all
}

// whoGot opens the page as whoever is signed in.
func (g *giving) whoGot() (page answer, lines []aLine) {
	g.t.Helper()
	page = must(g.t, g.v.get(whoGotIt), http.StatusOK)
	return page, linesOn(page)
}

// lineFor is the one line of a person.
func lineFor(t *testing.T, item string, lines []aLine, who string) (line aLine) {
	t.Helper()
	n := 0
	for _, one := range lines {
		if strings.Contains(one.person, who) {
			line, n = one, n+1
		}
	}
	if n != 1 {
		t.Fatalf("%s %d lines name %s, want one, of %d", item, n, who, len(lines))
	}
	return line
}

// sendsAgain presses "Send again" for a person, waits until that is over, and gives the page after it.
func (g *giving) sendsAgain(item, who string) answer {
	g.t.Helper()
	_, lines := g.whoGot()
	to := lineFor(g.t, item, lines, who).again
	if to == nil {
		g.t.Fatalf("%s the line of %s has no %q: %q", item, who, sendItAgain, lineFor(g.t, item, lines, who).words)
	}
	a := g.v.lands(g.v.post(to.action, to.values))
	g.settled()
	return a
}

// gotByEmail says that a line has the tag of an email that was sent, and notSent that it has none.
func (l aLine) gotByEmail() bool { return l.again == nil && strings.HasSuffix(l.how, "email") }

var notSentWords = regexp.MustCompile(`(?i)\bemail (?:failed|not sent)\b`)

func (l aLine) isNotSent(t *testing.T, item string, why *regexp.Regexp) {
	t.Helper()
	if !notSentWords.MatchString(l.how) || !why.MatchString(l.how) || l.again == nil {
		t.Errorf("%s the line reads %q (a button: %v), want that the email failed or was not sent, %v, and %q", item, l.how, l.again != nil, why, sendItAgain)
	}
}
