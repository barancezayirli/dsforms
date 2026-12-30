package main

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The driver of the tests of accounts (T7 of phase 2): browsers that read a page and press its
// buttons by the words on them, and the mailbox of whoever signs up. What is expected is what
// the epic's T7 says and what is drawn (planning/design/batch-2, batch-4 and batch-7).

const (
	hers   = "a passphrase of hers"
	theirs = "a passphrase of a stranger"
)

// sendsTo has the service send its emails to the test's mail server.
func (d *hostedDeps) sendsTo(box *postbox.Box) {
	d.cfg.SMTPHost, d.cfg.SMTPPort, d.cfg.SMTPFrom = box.Host, box.Port, "Formward <hello@forms.example>"
}

// withMail is the service with a mail server of the test's, which says what as says.
func withMail(t *testing.T, as ...*postbox.Box) (*hosted, *postbox.Box) {
	t.Helper()
	return withMailAt(t, site, as...)
}

// withMailAt is withMail for a service at another address.
func withMailAt(t *testing.T, base string, as ...*postbox.Box) (*hosted, *postbox.Box) {
	t.Helper()
	box := postbox.Open(t, as...)
	return withBox(t, base, box), box
}

// withBox is a service at an address whose emails go to a box that is open.
func withBox(t *testing.T, base string, box *postbox.Box) *hosted {
	t.Helper()
	sending, stop := context.WithCancel(context.Background())
	h := theService(t, func(d *hostedDeps) {
		withApps(d)
		d.sendsTo(box)
		d.cfg.BaseURL, d.sending = base, sending
	})
	t.Cleanup(stop) // before the service waits for what is under way
	return h
}

// browser is a new one, on a computer of its own.
func (h *hosted) browser() *visitor {
	h.t.Helper()
	n := h.came.Add(1)
	return newVisitor(h.t, from{fmt.Sprintf("203.0.%d.%d", 113+n/250, 1+n%250), h})
}

// later moves the clock on.
func (h *hosted) later(d time.Duration) { h.clock.Add(int64(d)) }

// ---- a page ----

var beforeAMark = regexp.MustCompile(`\s+([.,?!:])`)

// reads is what a page says, without the blanks that a tag before a full stop leaves and without
// the marks around a typed name, which nobody sees.
func (a answer) reads() string { return beforeAMark.ReplaceAllString(bare(a.words), "$1") }

// saysAll fails unless a page says each of these.
func (a answer) saysAll(t *testing.T, item string, all ...string) {
	t.Helper()
	for _, one := range all {
		if !strings.Contains(a.reads(), one) {
			t.Errorf("%s %s (%d) does not say %q: %.600s", item, a.path, a.status, one, a.reads())
		}
	}
}

// saysNone fails when a page says one of these.
func (a answer) saysNone(t *testing.T, item string, any ...string) {
	t.Helper()
	for _, one := range any {
		if strings.Contains(a.reads(), one) {
			t.Errorf("%s %s (%d) says %q: %.600s", item, a.path, a.status, one, a.reads())
		}
	}
}

// link is where the link with these words leads.
func (a answer) link(t *testing.T, words string) string {
	t.Helper()
	for _, piece := range strings.Split(a.body, "<a ")[1:] {
		piece, _, _ = strings.Cut("<a "+piece, "</a>")
		if els, says := readHTML(piece); says == words {
			return els[0].attr("href")
		}
	}
	t.Fatalf("%s has no link %q: %.600s", a.path, words, a.reads())
	return ""
}

// formOn is one form of a page, as a person sees it.
type formOn struct {
	action, method string
	values         url.Values
	fields         map[string]string // the name of each field, by its label
	disabled       bool              // its button is
}

// buttonOf finds the form that a button with these words is in, or nil. A picture alone has a label.
func (a answer) buttonOf(words string) *formOn {
	for _, piece := range strings.Split(a.body, "<form")[1:] {
		piece, _, _ = strings.Cut("<form"+piece, "</form")
		found, button := (*formOn)(nil), element{}
		buttons := strings.Split(piece, "<button")[1:]
		// A button elsewhere that names the form sends it too.
		if opening, _ := readHTML(piece); opening[0].attr("id") != "" {
			for _, b := range strings.Split(a.body, "<button")[1:] {
				if els, _ := readHTML("<button" + strings.SplitN(b, "</button", 2)[0] + "</button>"); els[0].attr("form") == opening[0].attr("id") {
					buttons = append(buttons, b)
				}
			}
		}
		for _, b := range buttons {
			b, _, _ = strings.Cut("<button"+b, "</button")
			els, says := readHTML(b + "</button>")
			opening, _ := readHTML(piece)
			// One that names another form sends that one, wherever it stands.
			if other := els[0].attr("form"); other != "" && other != opening[0].attr("id") {
				continue
			}
			if says == words || els[0].attr("aria-label") == words {
				found, button = &formOn{disabled: els[0].has("disabled")}, els[0]
			}
		}
		if found == nil {
			continue
		}
		els, _ := readHTML(piece)
		found.action = cmp.Or(button.attr("formaction"), els[0].attr("action"))
		found.method = cmp.Or(button.attr("formmethod"), els[0].attr("method"))
		found.values, found.fields = url.Values{}, map[string]string{}
		byID := map[string]string{}
		for i, el := range els {
			if el.name != "input" && el.name != "select" || el.attr("name") == "" {
				continue
			}
			if id := el.attr("id"); id != "" {
				byID[id] = el.attr("name")
			}
			if el.name == "select" {
				if value, any := chosenIn(els[i+1:]); any {
					found.values.Set(el.attr("name"), value)
				}
				continue
			}
			if kind := el.attr("type"); kind != "checkbox" && kind != "radio" || el.has("checked") {
				found.values.Add(el.attr("name"), el.attr("value"))
			}
		}
		if button.attr("name") != "" {
			found.values.Set(button.attr("name"), button.attr("value"))
		}
		for _, l := range strings.Split(piece, "<label")[1:] {
			l, _, _ = strings.Cut("<label"+l, "</label")
			inside, says := readHTML(l + "</label>")
			name := byID[inside[0].attr("for")]
			for _, el := range inside {
				if (el.name == "input" || el.name == "select") && el.attr("name") != "" {
					name = el.attr("name")
				}
			}
			found.fields[beforeAMark.ReplaceAllString(says, "$1")] = name
		}
		return found
	}
	return nil
}

// chosenIn is what a choice sends, by the elements after it: the option that is selected, or
// the first.
func chosenIn(after []element) (value string, any bool) {
	for i, option := range after {
		if option.name != "option" {
			break
		}
		if i == 0 || option.has("selected") {
			value, any = option.attr("value"), true
		}
	}
	return value, any
}

// terms is the tick of the sign-up, as its label reads.
const terms = "I accept the terms and the privacy policy"

// typing is what somebody types, by the label of the field. "on" ticks a box.
type typing map[string]string

// press fills in the form that a button is in, as a browser without scripts does, and presses it.
func (v *visitor) press(page answer, button string, what typing) answer {
	v.t.Helper()
	return v.post(v.fills(page, button, what))
}

// fills gives what a press would send, and where to.
func (v *visitor) fills(page answer, button string, what typing) (path string, form url.Values) {
	v.t.Helper()
	f := page.buttonOf(button)
	if f == nil {
		v.t.Fatalf("%s (%d) has no button %q: %.600s", page.path, page.status, button, page.reads())
	}
	if f.disabled {
		v.t.Fatalf("the button %q of %s can't be pressed", button, page.path)
	}
	if !strings.EqualFold(f.method, "post") {
		v.t.Fatalf("the button %q of %s sends by %q", button, page.path, f.method)
	}
	for label, value := range what {
		name := f.fields[label]
		if name == "" {
			v.t.Fatalf("%s has no field %q beside the button %q, but %v", page.path, label, button, slices.Sorted(maps.Keys(f.fields)))
		}
		f.values.Set(name, value)
	}
	at, err := url.Parse(page.path)
	if err != nil {
		v.t.Fatal(err)
	}
	to, err := at.Parse(f.action)
	if err != nil {
		v.t.Fatal(err)
	}
	return to.RequestURI(), f.values
}

// lands goes where an answer sends the browser, to the page at the end.
func (v *visitor) lands(a answer) answer {
	v.t.Helper()
	wrong := a.wentWrong()
	for n := 0; a.to != ""; n++ {
		if n == 6 {
			v.t.Fatalf("the browser is sent on and on, now to %q", a.to)
		}
		if strings.HasPrefix(a.to, "//") || strings.Contains(a.to, "://") {
			v.t.Fatalf("%s sends the browser to %q", a.path, a.to)
		}
		a = v.get(a.to)
	}
	astcheck.Seen(v.t, 0, a.path, cmp.Or(wrong, a.wentWrong()))
	return a
}

// ---- a mailbox ----

// mailTo waits for the nth email to somebody, counted from 1.
func mailTo(t *testing.T, box *postbox.Box, who string, n int) postbox.Email {
	t.Helper()
	var found postbox.Mail
	if err := support.Until(fmt.Sprintf("email %d to %s", n, who), func() (bool, string, error) {
		all := lettersTo(box, who)
		if len(all) >= n {
			found = all[n-1]
		}
		return len(all) >= n, fmt.Sprintf("%d to them, %d in all", len(all), len(box.Got())), nil
	}); err != nil {
		t.Fatal(err)
	}
	return found.Open(t)
}

// lettersTo are the emails to somebody until now, the oldest first.
func lettersTo(box *postbox.Box, who string) (all []postbox.Mail) {
	for _, m := range box.Got() {
		if slices.Contains(m.To, who) {
			all = append(all, m)
		}
	}
	return all
}

// newLetters are the emails until now, but for the letter that each organization of the folder
// still owes its waitlist (fillTwo): it goes out some time after the first page of the
// organization is opened, in rounds that settled doesn't wait for.
func newLetters(box *postbox.Box) (all []postbox.Mail) {
	for _, m := range box.Got() {
		if !strings.Contains(m.Raw, "News zz-") {
			all = append(all, m)
		}
	}
	return all
}

// linkIn is the address, on this site, of the button of an email.
func linkIn(t *testing.T, e postbox.Email) string { return linkAt(t, site, e) }

// linkAt is linkIn for a service at another address.
func linkAt(t *testing.T, site string, e postbox.Email) string {
	t.Helper()
	links := e.Page.Links()
	if len(links) == 0 || !strings.HasPrefix(links[0], site+"/") {
		t.Fatalf("the email %q has the links %q, want one to this site", e.Subject, links)
	}
	if !strings.Contains(e.Text, links[0]) {
		t.Errorf("ORG-AC32 the plain text of %q has not the link %q: %q", e.Subject, links[0], e.Text)
	}
	return strings.TrimPrefix(links[0], site)
}

var longWord = regexp.MustCompile(`[A-Za-z0-9_-]{32,}`)

// secretOf is the part of a link that nobody can guess.
func secretOf(t *testing.T, link string) string {
	t.Helper()
	all := longWord.FindAllString(link, -1)
	if len(all) != 1 {
		t.Fatalf("the link %q has the secrets %q, want one", link, all)
	}
	return all[0]
}

// ---- what somebody does ----

// signsUp fills in the page for a new account, and gives the page after it.
func (v *visitor) signsUp(email, password string) answer {
	v.t.Helper()
	return v.lands(v.press(must(v.t, v.get("/signup"), http.StatusOK), "Create account", typing{"Email": email, "Password": password, terms: "on"}))
}

// signsIn fills in the sign-in page of the service, and gives the answer to it.
func (v *visitor) signsIn(email, password string) answer {
	v.t.Helper()
	return v.press(must(v.t, v.get(v.root+"/admin/login"), http.StatusOK), "Sign in", typing{"Email": email, "Password": password})
}

// getsIn says whether somebody signs in with this password, from a computer of their own, and
// reaches a page behind the sign-in.
func (h *hosted) getsIn(email, password string) bool {
	h.t.Helper()
	v := h.browser()
	_ = v.signsIn(email, password)
	return reachesApp(v)
}

// reachesApp says whether a browser reaches the pages behind the sign-in.
func reachesApp(v *visitor) bool {
	v.t.Helper()
	a := v.get("/admin/forms")
	if a.status >= 500 {
		v.t.Fatalf("whether they are signed in can't be told: %d", a.status)
	}
	return !strings.HasPrefix(a.to, "/admin/login") && !strings.Contains(v.lands(a).reads(), checkMail)
}

const (
	checkMail = "Check your email"
	// What a sign-in that lets nobody in is answered with, for every address alike.
	wrongOne, justSignedUp = "Invalid email or password.", "Just signed up? Open the link in our email first."
)

// asksForReset asks for a link to choose a new password, and gives the page after it.
func (v *visitor) asksForReset(email string) answer {
	v.t.Helper()
	return v.lands(v.press(must(v.t, v.get("/forgot"), http.StatusOK), "Send the link", typing{"Email": email}))
}

// resets chooses a new password through a link, and gives the page after it.
func (v *visitor) resets(link, password string) answer {
	v.t.Helper()
	return v.lands(v.press(must(v.t, v.get(link), http.StatusOK), "Save password", typing{"New password": password, "The same password again": password}))
}

// asksForEmail asks for another email on the page of the account.
func (v *visitor) asksForEmail(email, password string) answer {
	v.t.Helper()
	page := must(v.t, v.get(v.root+"/admin/account"), http.StatusOK)
	return v.lands(v.press(page, "Change email", typing{"Email": email, "Current password": password}))
}

// waiting is somebody who signed up in this browser and has not opened the link, which is given.
func (h *hosted) waiting(box *postbox.Box, email, password string) (v *visitor, link string) {
	h.t.Helper()
	v = h.browser()
	n := len(lettersTo(box, email))
	v.signsUp(email, password).saysAll(h.t, "ORG-AC1", checkMail)
	return v, linkAt(h.t, h.site, mailTo(h.t, box, email, n+1))
}

// confirms presses the button of a link, with the password where the page asks for it.
func (v *visitor) confirms(link, button, password string) answer {
	v.t.Helper()
	page, what := must(v.t, v.get(link), http.StatusOK), typing{}
	if f := page.buttonOf(button); f != nil && f.fields["Password"] != "" {
		what["Password"] = password
	}
	return v.lands(v.press(page, button, what))
}

// The buttons of the pages that a link opens.
var buttonFor = map[service.LinkFor]string{service.VerifyEmail: "Confirm", service.ResetPassword: "Save password", service.ChangeEmail: "Use the new address"}

// kept is all that is kept of accounts, their sessions and their links.
func (h *hosted) kept() string {
	h.t.Helper()
	out := h.people()
	for _, query := range []string{
		"SELECT purpose || ' ' || user_id || ' ' || email || ' ' || link_hash || ' ' || until FROM email_links ORDER BY 1",
		"SELECT token_hash || ' ' || user_id FROM sessions ORDER BY 1",
		"SELECT user_id || ' ' || version FROM terms_accepted ORDER BY 1",
	} {
		rows, err := h.main.DB().Query(query)
		if err != nil {
			h.t.Fatal(err)
		}
		for rows.Next() {
			var one string
			if err := rows.Scan(&one); err != nil {
				h.t.Fatal(err)
			}
			out += one + "\n"
		}
		if err := rows.Err(); err != nil {
			h.t.Fatal(err)
		}
		if err := rows.Close(); err != nil {
			h.t.Fatal(err)
		}
	}
	return out
}

// account is the one with this email, for what a page doesn't show.
func (h *hosted) account(email string) string {
	h.t.Helper()
	u, err := h.main.GetUserByUsername(email)
	if err != nil {
		h.t.Fatal(err)
	}
	return u.ID
}

// inNone fails unless a page is the one for somebody who is in no organization: a short
// sentence, and a way out. What more it says comes with the organizations (T9).
func inNone(t *testing.T, item string, a answer) {
	t.Helper()
	if a.status != http.StatusOK || !strings.Contains(strings.ToLower(a.reads()), "organization") || len(strings.Fields(a.reads())) > 30 {
		t.Errorf("%s who is in no organization gets %d at %s, %.400q; want one short sentence that says so", item, a.status, a.path, a.reads())
	}
	if a.buttonOf("Sign out") == nil {
		t.Errorf("%s who is in no organization has no way to sign out at %s", item, a.path)
	}
}
