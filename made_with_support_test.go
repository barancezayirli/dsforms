package main

import (
	"cmp"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// How the tests of "Made with Formward" (T44 of phase 4) move its switch and look for the name. What is
// expected comes from the cases of T44 in planning/epics/phase-4-after-a-submit.md, its design (E12, E42,
// E71, E73) and the pictures settings.branding.*, public.thanks.nobrand, public.form.nobrand and
// email.freebie.nobrand.

const (
	theBranding = "/admin/settings/branding"
	madeWith    = "Made with Formward"
	offIsNotIn  = "Taking the name off is not in your plan"
)

// aSwitch is the switch of the name on its page.
type aSwitch struct {
	on     bool
	locked bool    // it can't be moved
	form   *formOn // what a press sends
	where  string  // the page's address
}

// switchOn is the one switch of a page. It is called as it is drawn.
func switchOn(t *testing.T, item string, page answer) (s aSwitch) {
	t.Helper()
	return oneSwitch(t, item, page, regexp.MustCompile(`^Show .?`+madeWith+`.?$`))
}

// oneSwitch is the one switch that a page has, which is called so.
func oneSwitch(t *testing.T, item string, page answer, called *regexp.Regexp) (s aSwitch) {
	t.Helper()
	s.where = page.path
	var found []string
	for _, piece := range strings.Split(mainOf(page).body, "<button")[1:] {
		piece, _, _ = strings.Cut("<button"+piece, "</button")
		els, says := readHTML(piece + "</button>")
		if els[0].attr("role") != "switch" {
			continue
		}
		name := cmp.Or(els[0].attr("aria-label"), says)
		found = append(found, name)
		s.on, s.locked, s.form = els[0].attr("aria-checked") == "true", els[0].has("disabled"), page.buttonOf(name)
		if is := els[0].attr("aria-checked"); is != "true" && is != "false" {
			t.Errorf("%s the switch says it is %q", item, is)
		}
	}
	if len(found) != 1 || !called.MatchString(found[0]) {
		t.Fatalf("%s %s (%d) has the switches %q, want the one that is called %s: %.300s", item, page.path, page.status, found, called, mainOf(page).words)
	}
	return s
}

// brandingOf is the page of the switch, as somebody has it.
func (v *visitor) brandingOf() answer {
	v.t.Helper()
	return must(v.t, v.get(v.root+theBranding), http.StatusOK)
}

// pressesSwitch sends what the switch of a page sends, whenever that page was loaded.
func (v *visitor) pressesSwitch(s aSwitch) answer {
	v.t.Helper()
	if s.form == nil {
		v.t.Fatalf("%s has no form that moves its switch", s.where)
	}
	return v.post(cmp.Or(s.form.action, v.root+theBranding), s.form.values)
}

// showsName has the switch stand so, as a person does it, and reads it again.
func (v *visitor) showsName(item string, on bool) {
	v.t.Helper()
	if s := switchOn(v.t, item, v.brandingOf()); s.on != on {
		if a := v.lands(v.pressesSwitch(s)); a.status != http.StatusOK {
			v.t.Fatalf("%s the switch answers %d: %.300s", item, a.status, a.words)
		}
	}
	v.namesIt(item, on)
}

// namesIt fails unless the switch stands so.
func (v *visitor) namesIt(item string, on bool) {
	v.t.Helper()
	if s := switchOn(v.t, item, v.brandingOf()); s.on != on {
		v.t.Fatalf("%s the switch is on: %v, want %v", item, s.on, on)
	}
}

// ---- the name in a place ----

var (
	theName  = regexp.MustCompile(regexp.QuoteMeta(madeWith))
	anyName  = regexp.MustCompile(`(?i)formward`)
	itsIcon  = regexp.MustCompile(`(?i)<link[^>]+rel="?[^">]*icon`)
	aComment = regexp.MustCompile(`(?s)<!--.*?-->`)

	// ourLine is the name on a page, whole. Where it leads is TestTheNameLeadsToOnePlace.
	ourLine = regexp.MustCompile(`<p class="made-with">Made with <a href="[^"]+" target="_blank" rel="noopener noreferrer">Formward</a></p>`)
)

// saysItOnce fails unless a page of a visitor has the name once, or not at all. The words of the owner
// that have it too are own, which stay.
func saysItOnce(t *testing.T, item string, page answer, on bool, own ...string) {
	t.Helper()
	body := page.body
	for _, one := range own {
		if !strings.Contains(page.words, one) {
			t.Errorf("%s %s lost the owner's own words %q: %.300s", item, page.path, one, page.words)
		}
		body = strings.ReplaceAll(body, one, "")
	}
	says := page.words
	for _, one := range own {
		says = strings.ReplaceAll(says, one, "")
	}
	want := 0
	if on {
		want = 1
	}
	if got := len(theName.FindAllString(says, -1)); got != want {
		t.Errorf("%s %s says %q %d times, want %d: %.300s", item, page.path, madeWith, got, want, page.words)
	}
	if title := body[:max(0, strings.Index(body, "</title>"))]; anyName.MatchString(title[max(0, strings.Index(title, "<title>")):]) {
		t.Errorf("%s %s has the name in its title, which is the visitor's: %q", item, page.path, title[strings.Index(title, "<title>"):])
	}
	if itsIcon.MatchString(body) {
		t.Errorf("%s %s has our icon in the tab", item, page.path)
	}
	if !on && anyName.MatchString(body) {
		at := anyName.FindStringIndex(body)[0]
		t.Errorf("%s %s has the name in its source: %q", item, page.path, body[max(0, at-120):min(len(body), at+60)])
	}
}

// hasOurMark fails unless a page to leave a list has our mark above it and our name in the tab, or neither,
// and the name nowhere else in its source.
func hasOurMark(t *testing.T, item string, page answer, on bool) {
	t.Helper()
	stands := func(title string, marks, names int) string {
		return fmt.Sprintf("%q in the tab, our mark %d times and the name %d times", title, marks, names)
	}
	want := stands("Unsubscribe", 0, 0)
	if on {
		want = stands("Unsubscribe — Formward", 1, 2)
	}
	_, title, _ := strings.Cut(page.body, "<title>")
	title, _, _ = strings.Cut(title, "</title>")
	source := aComment.ReplaceAllString(page.body, "")
	if got := stands(title, strings.Count(source, `class="brand-mark"`), len(anyName.FindAllString(source, -1))); got != want {
		t.Errorf("%s %s has %s; want %s", item, page.path, got, want)
	}
	if itsIcon.MatchString(source) {
		t.Errorf("%s %s has our icon in the tab", item, page.path)
	}
}

// writesItOnce is saysItOnce for an email, in its styled version, its plain one and its head.
func writesItOnce(t *testing.T, item string, e postbox.Email, on bool, own ...string) {
	t.Helper()
	want := 0
	if on {
		want = 1
	}
	for version, text := range map[string]string{"styled": e.Page.Text(), "plain": e.Text} {
		text = strings.Join(strings.Fields(text), " ")
		for _, one := range own {
			if !strings.Contains(text, one) {
				t.Errorf("%s the %s version lost the owner's own words %q:\n%s", item, version, one, text)
			}
			text = strings.ReplaceAll(text, one, "")
		}
		if got, names := len(theName.FindAllString(text, -1)), len(anyName.FindAllString(text, -1)); got != want || names != want {
			t.Errorf("%s the %s version says %q %d times and the name %d times, want %d:\n%s", item, version, madeWith, got, names, want, text)
		}
	}
	for name, values := range e.Header {
		head := strings.Join(values, " ")
		for _, one := range own {
			head = strings.ReplaceAll(head, one, "")
		}
		if name == "Subject" || name == "From" {
			continue // the subject is read below, and whose name the sender has in TestAnEmailToAVisitorComesFromItsOrganization
		}
		if anyName.MatchString(head) {
			t.Errorf("%s the head %s has the name: %q", item, name, head)
		}
	}
	subject, source := e.Subject, aComment.ReplaceAllString(e.HTML, "")
	for _, one := range own {
		subject, source = strings.ReplaceAll(subject, one, ""), strings.ReplaceAll(source, one, "")
	}
	if anyName.MatchString(subject) {
		t.Errorf("%s the subject has the name: %q", item, e.Subject)
	}
	if got := len(anyName.FindAllString(source, -1)); got != want {
		t.Errorf("%s the source of the styled version has the name %d times, want %d", item, got, want)
	}
}

// topOf is the first line of an email: whose it is.
func topOf(e postbox.Email) string {
	top, _, _ := strings.Cut(strings.TrimSpace(e.Text), "\n")
	return strings.TrimSpace(top)
}

// ---- an install ----

// naming is an install that sends its emails, with the form f1, "Contact", the form f2, "Quote
// request", which gives a file on the page and by email, and the waitlist w1, "Launch". It can be
// started again on the same data.
type naming struct {
	*testing.T
	path string
	s    *store.Store
	box  *postbox.Box
	r    http.Handler
	v    *visitor
	came int // how many visitors have

	mail struct {
		sync.Mutex
		says func(postbox.Mail) string // what the mail server answers, nil for that it takes each
	}
}

// mailSays has the mail server answer each email so from now on.
func (n *naming) mailSays(says func(postbox.Mail) string) {
	n.mail.Lock()
	defer n.mail.Unlock()
	n.mail.says = says
}

// namingAt is one on the data at path, which is made where there is none.
func namingAt(t *testing.T, path string) *naming {
	t.Helper()
	n := &naming{T: t, path: path}
	n.box = postbox.Open(t, &postbox.Box{Answer: func(m postbox.Mail) string {
		n.mail.Lock()
		says := n.mail.says
		n.mail.Unlock()
		if says == nil {
			return ""
		}
		return says(m)
	}})
	n.s = installAt(t, oneCache(path))
	t.Cleanup(func() { closeAll(t, n.s) })
	n.starts()
	return n
}

func newNaming(t *testing.T) *naming {
	t.Helper()
	n := namingAt(t, filepath.Join(t.TempDir(), "own.db"))
	aForm(t, n.s, "f1", "Contact")
	aForm(t, n.s, "f2", "Quote request")
	givesFile(t, n.s, "f2", "list.pdf", priceList)
	n.sql("UPDATE freebies SET subject = '" + theSubject + "', body = 'Hello {{name}}'")
	if err := n.s.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Launch", ConfirmSubject: "You are in", ConfirmBody: "Thank you."}); err != nil {
		t.Fatal(err)
	}
	return n
}

// starts is the program on that data, with somebody signed in.
func (n *naming) starts() {
	n.Helper()
	d := depsOf(n.T, n.s)
	m := &mail.Mailer{Host: n.box.Host, Port: n.box.Port, From: "Boxworks <hello@boxworks.example>", BaseURL: site}
	d.mailer, d.sendMailer = m, m
	n.r = routes(d)
	n.v = as(n.T, n.r, n.s, "admin")
}

// startsAgain is a restart, or an update to a later version: the data file is closed and opened.
func (n *naming) startsAgain() {
	n.Helper()
	closeAll(n.T, n.s)
	n.s = installAt(n.T, oneCache(n.path))
	n.starts()
}

func (n *naming) sql(statement string) {
	n.Helper()
	if _, err := n.s.DB().Exec(statement); err != nil {
		n.Fatalf("%s: %v", statement, err)
	}
}

// thanksOf is where a visitor lands who fills in a form, read there.
func thanksOf(t *testing.T, r http.Handler, n int, form string) answer {
	t.Helper()
	v, a := fillsIn(t, r, n, form, chrome, typedBy("Elif", "elif@example.com").Encode())
	if a.status != http.StatusFound {
		t.Fatalf("the form %s answers %d: %.200s", form, a.status, a.words)
	}
	to, err := url.Parse(a.to)
	if err != nil {
		t.Fatal(err)
	}
	return must(t, v.get(to.RequestURI()), http.StatusOK)
}

// lands is thanksOf as the next visitor.
func (n *naming) lands(form string) answer {
	n.Helper()
	n.came++
	return thanksOf(n.T, n.r, 300+n.came, form)
}

// menuHas says whether the menu of a page has a place of this name.
func menuHas(a answer, name string) bool {
	places, _ := menu(a)
	return slices.ContainsFunc(places, func(one string) bool { return strings.HasPrefix(one, name+" ") })
}
