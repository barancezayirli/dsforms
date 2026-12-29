package main

import (
	"html/template"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/postbox"
)

// Whoever has the key of a link can take its person off a list, so no line of the log has it,
// whatever goes wrong. On the hosted service: hosted_leave_test.go.

// quotesTheLink is a mail server that refuses every email, and says which link was in it.
func quotesTheLink() *postbox.Box {
	return &postbox.Box{Answer: func(m postbox.Mail) string {
		return "550 5.7.1 refused, for it leads to " + regexp.MustCompile(`https?://\S+?/leave/[^\s>]+`).FindString(m.Raw)
	}}
}

// keptOut fails when a key is in what was logged, or when nothing of what went wrong is.
func keptOut(t *testing.T, what, said, wrong, link string) {
	t.Helper()
	if !strings.Contains(said, wrong) {
		t.Errorf("ACT-R20 %s: the log does not say %q, so this tests something else:\n%.2000s", what, wrong, said)
	}
	if strings.Contains(said, link[strings.LastIndex(link, "/")+1:]) {
		t.Errorf("ACT-R20 %s: the log has the key of the link:\n%.2000s", what, said)
	}
}

// TestARefusedEmailLeavesNoKeyBehind: in the log, or on the page that says why it failed.
func TestARefusedEmailLeavesNoKeyBehind(t *testing.T) { // ACT-R20
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	said := ownprocess.LogOf(t)
	l := lettersAt(t, site, 1, quotesTheLink())
	if a := l.signsUp(1, "hannah@example.com", "Hannah"); a.status != http.StatusOK {
		t.Fatalf("the sign-up is answered %d", a.status)
	}
	l.settled()
	keptOut(t, "a confirmation that is refused", said.String(), "550", leaveLink(t, l.s, "w1", "hannah@example.com"))

	said.Reset()
	l.writesToAll("News")
	inARow(t, 3, l.worker(1).RunOnce)
	link := leaveLink(t, l.s, "w1", "p1@example.com")
	why := value(t, l.s.DB(), "SELECT error FROM deliveries WHERE email = 'p1@example.com'")
	keptOut(t, "why an email was refused, as the data has it", why, "550", link)
	keptOut(t, "an email to everyone that is refused", said.String()+why, "550", link)
	page := must(t, admin(t, l.r).get("/admin/waitlists/w1/broadcasts/b-News"), http.StatusOK)
	keptOut(t, "the page of the email", page.body, "550", link)
}

// TestAPageThatBreaksLeavesNoKeyBehind: one that can't be made, one that ends in a panic, a panic
// as an email is sent, and data that can't be read or written.
func TestAPageThatBreaksLeavesNoKeyBehind(t *testing.T) { // ACT-R20
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	said := ownprocess.LogOf(t)
	for name, broken := range map[string]func(name string) *template.Template{
		"a page that can't be made": func(name string) *template.Template {
			return template.Must(template.New(name).Parse(`{{define "base"}}{{index .ZzReason 9}}{{end}}{{index .ZzReason 9}}`))
		},
		"a page that ends in a panic": func(string) *template.Template { return nil },
	} {
		r, s := testRouterWith(t, func(d *serverDeps) {
			for page := range d.templates {
				d.templates[page] = broken(page)
			}
		})
		aWaitlist(t, s, "w1", "Workshop places", 1)
		link := leaveLink(t, s, "w1", "p1@example.com")
		said.Reset()
		if a := newVisitor(t, r).get(link); a.status != http.StatusInternalServerError && a.status != http.StatusOK {
			t.Errorf("ACT-R20 %s is answered %d", name, a.status)
		}
		keptOut(t, name, said.String(), "\n", link)
		_ = newVisitor(t, r).get(link + "x")
		// Where the page breaks the button of the mail program still does what it says.
		leavesByMail(t, "ACT-R20 "+name, r, link)
		keptOut(t, name+", for every way", said.String(), "\n", link)
	}

	l := lettersAt(t, site, 1)
	link := leaveLink(t, l.s, "w1", "p1@example.com")
	l.writesToAll("News")
	worker := l.worker(1)
	worker.Mailer = breaks{}
	said.Reset()
	func() {
		defer func() {
			if broke := recover(); broke != nil {
				t.Logf("the round ends with %v", broke)
			}
		}()
		inARow(t, 1, worker.RunOnce)
	}()
	keptOut(t, "a panic as an email is sent", said.String(), "panic", link)

	q := watchQueries(t, l.s)
	said.Reset()
	q.eachRefused(newVisitor(t, l.r), func() answer { return programSends(t, l.r, link, urlencoded, oneClick, nil) }, func(string, answer) {})
	keptOut(t, "data that can't be read or written", said.String(), "zz-disk", link)
}
