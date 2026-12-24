package main

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// Emails about new messages go to people in the organization, and to any other address only
// after a yes there (T17 of phase 2, ORG-R20, design E17). All of it is seen from outside: a
// form's settings are saved on their page, the email that arrives is opened, and the button of
// its page is pressed.

const (
	stranger = "sales@lind.example"
	// getsNone is what the page of a form says of a stranger's address.
	getsNone  = stranger + " gets no emails yet."
	weSent    = "We sent a link there. Once somebody says yes, new messages go there too. Until then they are only in the inbox."
	linkSent  = "Saved. We sent a link to " + stranger + "."
	noneNow   = "This address got its emails for today. Try again tomorrow."
	yesDo     = "Yes, send them here"
	sendAgain = "Send the link again"
)

// writesTo is the service with what a test of this needs: an email box, and the chat.
type writesTo struct {
	*hosted
	t     *testing.T
	mails *postbox.Box
	said  func() string // to the chat
	n     int           // visitors so far
}

func newWritesTo(t *testing.T) *writesTo {
	t.Helper()
	h, box, said := goesOut(t, 100)
	return &writesTo{hosted: h, t: t, mails: box, said: said}
}

// form is a form of an organization that writes nowhere yet.
func (w *writesTo) form(of, id string) string {
	w.t.Helper()
	w.addsForm(of, store.Form{ID: id, Name: "Form " + id})
	return id
}

// saves types an address into the settings of a form, and gives the page that follows.
func (w *writesTo) saves(v *visitor, form, email string) answer {
	w.t.Helper()
	after := plainly(v.lands(v.press(v.at("/forms/"+form+"/edit"), "Save changes", typing{"Notify address": email})))
	w.settled()
	return after
}

// settings is the page of a form's settings.
func (w *writesTo) settings(v *visitor, form string) answer {
	w.t.Helper()
	return plainly(v.at("/forms/" + form + "/edit"))
}

// to is how many emails have come to an address.
func (w *writesTo) to(address string) (n int) {
	w.t.Helper()
	w.settled()
	for _, m := range w.mails.Got() {
		if slices.ContainsFunc(m.To, func(one string) bool { return strings.EqualFold(one, address) }) {
			n++
		}
	}
	return n
}

// link is the path of the button in the nth email to an address.
func (w *writesTo) link(address string, n int) string {
	w.t.Helper()
	w.settled()
	return linkIn(w.t, mailTo(w.t, w.mails, address, n))
}

// message sends a form a message with a word in it, and waits for all that follows.
func (w *writesTo) message(form, word string) {
	w.t.Helper()
	w.n++
	thanked(w.t, word, writes(w.t, w.hosted, w.n, "/f/"+form, chrome, "message="+word))
	w.settled()
}

// told is how many emails there are about a message.
func (w *writesTo) told(word string) int {
	w.t.Helper()
	w.settled()
	return emailed(w.mails, word)
}

// runs is what the service does when nobody asks.
func (w *writesTo) runs() {
	w.t.Helper()
	w.behind.LookAtChanges(w.t.Context())
	w.behind.Round(w.t.Context())
	w.behind.SendMail(w.t.Context())
	w.settled()
}

// question opens a link, as whoever got it: without an account.
func (w *writesTo) question(path string) (*visitor, answer) {
	w.t.Helper()
	v := newVisitor(w.t, w.hosted)
	return v, v.lands(v.get(path))
}

// saysYes opens a link and presses the button of its page.
func (w *writesTo) saysYes(path string) answer {
	w.t.Helper()
	v, page := w.question(path)
	after := plainly(v.lands(v.press(must(w.t, page, http.StatusOK), yesDo, nil)))
	w.settled()
	return after
}

// unquoted is what a page or an email says, without what sets a name apart.
func unquoted(s string) string {
	return strings.NewReplacer("“", "", "”", "", "\u2068", "", "\u2069", "", "’", "'").Replace(s)
}

func asSaid(t *testing.T, item, what, has string, all ...string) {
	t.Helper()
	for _, one := range all {
		if !strings.Contains(unquoted(has), one) {
			t.Errorf("%s %s does not say %q: %.700s", item, what, one, has)
		}
	}
}

func notSaid(t *testing.T, item, what, has string, all ...string) {
	t.Helper()
	for _, one := range all {
		if strings.Contains(unquoted(has), one) {
			t.Errorf("%s %s says %q: %.700s", item, what, one, has)
		}
	}
}

// TestAnAddressOfNobodyHereIsAskedFirst, on a changed form and on a new one.
func TestAnAddressOfNobodyHereIsAskedFirst(t *testing.T) { // ORG-AC36, ORG-R20, form.notify.waits, email.new.notify
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	form := w.form(w.acme, "quotes")

	after := w.saves(ada, form, stranger)
	asSaid(t, "ORG-AC36", "saving a stranger's address", notices(after), linkSent)
	page := w.settings(ada, form)
	asSaid(t, "ORG-AC36", "the form's settings", page.reads(), getsNone, weSent)
	if page.buttonOf(sendAgain) == nil {
		t.Errorf("ORG-AC36 the form's settings have no button %q: %.700s", sendAgain, page.reads())
	}
	if n := w.to(stranger); n != 1 {
		t.Fatalf("ORG-AC36 %d emails went to the stranger, want the one with the link", n)
	}
	e := mailTo(t, w.mails, stranger, 1)
	if got, want := unquoted(e.Subject), "New messages of "+acmeName; got != want {
		t.Errorf("ORG-AC36 email.new.notify has the subject %q, want %q", got, want)
	}
	asSaid(t, "ORG-AC36", "email.new.notify", e.Text,
		acmeName+" wants to send every new message of its forms to "+stranger+". Open this link to say yes. It works for 7 days.",
		"See and confirm", "You don't know "+acmeName+"? Then do nothing, and no messages come.")
	if !strings.Contains(e.Subject, "“") || !strings.Contains(e.Text, "“") {
		t.Errorf("ORG-AC36 the name of the organization is not in quotes: %q %q", e.Subject, e.Text)
	}
	linkIn(t, e)

	made := plainly(ada.lands(ada.press(ada.at("/forms/new"), "Create form", typing{"Name": "Made now", "Notify address": "new@lind.example"})))
	asSaid(t, "ORG-R20", "a new form with a stranger's address", notices(made), "We sent a link to new@lind.example.")
	if n := w.to("new@lind.example"); n != 1 {
		t.Errorf("ORG-R20 %d emails went to the address of a new form, want the one with the link", n)
	}
}

// TestWhoIsOfTheOrganizationIsNotAsked: an owner, an admin and a member, however their address
// is written. Whoever is only invited, or is of another organization, is a stranger.
func TestWhoIsOfTheOrganizationIsNotAsked(t *testing.T) { // ORG-AC36, ORG-R20
	t.Parallel()
	w := newWritesTo(t)
	w.becomes(w.mia, w.acme, roles.Admin)
	w.joins(w.jon, w.acme, w.ada)
	if _, _, err := w.main.CreateInvite(service.Invite{Organization: w.acme, Email: ivy, Role: service.Member, By: w.ada.ID, Until: w.now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	ada := w.as(w.ada, w.acme)
	form := w.form(w.acme, "quotes")
	for n, one := range []struct{ who, typed, at string }{
		{"the owner", "ADA@People.Example", "ada@people.example"},
		{"an admin, with a name around the address", "Mia Berg <MIA@people.example>", "mia@people.example"},
		{"a member", "jon@people.example", "jon@people.example"},
	} {
		before := w.to(one.at)
		after := w.saves(ada, form, one.typed)
		notSaid(t, "ORG-R20", "saving the address of "+one.who, notices(after)+" "+w.settings(ada, form).reads(), "We sent a link", "gets no emails yet")
		if got := w.to(one.at) - before; got != 0 {
			t.Errorf("ORG-R20 saving the address of %s sent it %d emails", one.who, got)
		}
		word := fmt.Sprintf("zz-ours-%d.", n)
		w.message(form, word)
		if w.told(word) != 1 || w.to(one.at) != before+1 {
			t.Errorf("ORG-AC36 a message is not emailed at once to %s: %d emails of it", one.who, w.told(word))
		}
	}
	for n, one := range []struct{ who, at string }{{"somebody only invited", ivy}, {"the owner of another organization", "ben@people.example"}} {
		w.saves(ada, form, one.at)
		asSaid(t, "ORG-AC36", "the settings with the address of "+one.who, w.settings(ada, form).reads(), one.at+" gets no emails yet.")
		word := fmt.Sprintf("zz-theirs-%d.", n)
		w.message(form, word)
		if w.told(word) != 0 || w.to(one.at) != 1 {
			t.Errorf("ORG-AC36 %s got %d emails, %d of the message; want the link alone", one.who, w.to(one.at), w.told(word))
		}
	}
}

// TestNothingGoesBeforeTheYes: a message, one after "Not spam" and one that is let in are in the
// inbox, and no email for them goes out later either. The chat is told of each.
func TestNothingGoesBeforeTheYes(t *testing.T) { // ORG-AC36, ORG-R20
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	w.saves(ada, "f1", stranger) // which tells a chat too
	link := w.link(stranger, 1)
	w.holdsFor(1)

	w.message("f1", "zz-first.")
	must(t, ada.post(ada.root+"/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": {"zz-lead-1"}}), http.StatusSeeOther)
	w.settled()
	w.allows(plan.Change{Messages: number(2)})
	w.message("f1", "zz-full.")
	if got := w.fate(w.acme, "zz-full."); got != (fate{Wait: 1}) {
		t.Fatalf("over the limit the message is %+v, want it to wait", got)
	}
	w.allows(plan.Change{Messages: number(100)})
	w.runs()

	for _, word := range []string{"zz-first.", "zz-lead-1", "zz-full."} {
		if got := w.fate(w.acme, word); got != (fate{In: 1}) {
			t.Errorf("ORG-AC36 the message %s is %+v, want it in the inbox", word, got)
		}
		if !strings.Contains(w.said(), word) {
			t.Errorf("ORG-AC36 the chat was not told of %s", word)
		}
	}
	if n := w.to(stranger); n != 1 {
		t.Errorf("ORG-AC36 before the yes %d emails went to the stranger, want the link alone", n)
	}

	w.saysYes(link)
	w.runs()
	w.later(24 * time.Hour)
	w.runs()
	if n := w.to(stranger); n != 1 {
		t.Errorf("ORG-AC36 after the yes %d emails of what came before it went out", n-1)
	}
	w.message("f1", "zz-after.")
	if n := w.told("zz-after."); n != 1 || w.to(stranger) != 2 {
		t.Errorf("ORG-AC36 after the yes a message has %d emails", n)
	}
}

// TestOpeningTheLinkDoesNothing until the button is pressed, and it asks for no account.
func TestOpeningTheLinkDoesNothing(t *testing.T) { // ORG-AC36, ORG-D13, confirm.link.notify, confirm.link.notify.done
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	form := w.form(w.acme, "quotes")
	w.saves(ada, form, stranger)
	link := w.link(stranger, 1)

	for range 2 { // a program that checks emails, and then the person
		_, page := w.question(link)
		page = plainly(must(t, page, http.StatusOK))
		asSaid(t, "ORG-AC36", "confirm.link.notify", page.reads(), "Get the new messages of "+acmeName+"?",
			acmeName+" wants to send every new message of its forms to "+stranger+".", "You don't know "+acmeName+"? Then close this page.")
		if page.buttonOf(yesDo) == nil {
			t.Fatalf("ORG-AC36 the page of the link has no button %q: %.700s", yesDo, page.reads())
		}
		if page.buttonOf("Sign out") != nil || strings.Contains(page.body, "/admin/login") {
			t.Errorf("ORG-D13 the page of the link is one of the admin: %.700s", page.reads())
		}
	}
	w.message(form, "zz-looked.")
	if w.told("zz-looked.") != 0 {
		t.Error("ORG-D13 opening the link was taken for a yes")
	}

	done := w.saysYes(link)
	asSaid(t, "ORG-AC36", "confirm.link.notify.done", done.reads(), "You get the new messages of "+acmeName, "They come to "+stranger+" from now on.")
	w.message(form, "zz-yes.")
	if w.told("zz-yes.") != 1 {
		t.Errorf("ORG-AC36 after the yes a message has %d emails, want one", w.told("zz-yes."))
	}
	notSaid(t, "ORG-AC36", "the settings after the yes", w.settings(ada, form).reads(), "gets no emails yet")
}

// TestAYesIsForOneOrganization: it holds for every form of it that names the address, and for no
// form of another.
func TestAYesIsForOneOrganization(t *testing.T) { // ORG-AC36, ORG-R20
	t.Parallel()
	w := newWritesTo(t)
	ada, ben := w.as(w.ada, w.acme), w.as(w.ben, w.box)
	one, two, theirs := w.form(w.acme, "one"), w.form(w.acme, "two"), w.form(w.box, "theirs")
	w.saves(ada, one, stranger)
	w.saves(ben, theirs, stranger)
	w.saysYes(w.link(stranger, 1))

	after := w.saves(ada, two, "Sales@Lind.Example")
	notSaid(t, "ORG-R20", "a second form with an address that said yes", notices(after)+" "+w.settings(ada, two).reads(), "We sent a link", "gets no emails yet")
	asSaid(t, "ORG-R20", "the form of another organization", w.settings(ben, theirs).reads(), getsNone)
	for _, tc := range []struct {
		form, word string
		want       int
	}{{one, "zz-one.", 1}, {two, "zz-two.", 1}, {theirs, "zz-box.", 0}} {
		w.message(tc.form, tc.word)
		if got := w.told(tc.word); got != tc.want {
			t.Errorf("ORG-R20 a message to %q has %d emails, want %d", tc.form, got, tc.want)
		}
	}
	if n := w.to(stranger); n != 4 {
		t.Errorf("ORG-AC36 %d emails went to the address, want a link from each organization and two messages", n)
	}
}

// TestALinkThatNoLongerWorks: used, older than a newer one, or past its seven days.
func TestALinkThatNoLongerWorks(t *testing.T) { // ORG-AC36, design E17
	t.Parallel()
	const tooOld = "This link is too old"
	// opened is a link with its page, kept so that its button can be pressed later.
	type opened struct {
		path, to string
		v        *visitor
		form     url.Values
	}
	asked := func(t *testing.T) (*writesTo, string, opened) {
		w := newWritesTo(t)
		ada := w.as(w.ada, w.acme)
		form := w.form(w.acme, "quotes")
		w.saves(ada, form, stranger)
		o := opened{path: w.link(stranger, 1)}
		var page answer
		o.v, page = w.question(o.path)
		o.to, o.form = o.v.fills(must(t, page, http.StatusOK), yesDo, nil)
		return w, form, o
	}
	dead := func(w *writesTo, what string, o opened) answer {
		w.t.Helper()
		_, page := w.question(o.path)
		page = plainly(page)
		asSaid(w.t, "ORG-AC36", "a link "+what, page.reads(), tooOld)
		if page.buttonOf(yesDo) != nil {
			w.t.Errorf("ORG-AC36 a link %s still has its button", what)
		}
		return page
	}

	t.Run("used", func(t *testing.T) {
		t.Parallel()
		w, form, o := asked(t)
		must(t, o.v.lands(o.v.post(o.to, o.form)), http.StatusOK)
		must(t, o.v.lands(o.v.post(o.to, o.form)), http.StatusOK) // pressed twice
		dead(w, "that was used", o)
		w.message(form, "zz-used.")
		if w.told("zz-used.") != 1 {
			t.Errorf("ORG-AC36 after a second press the yes is gone")
		}
	})
	t.Run("older than the newest", func(t *testing.T) {
		t.Parallel()
		w, form, o := asked(t)
		ada := w.as(w.ada, w.acme)
		ada.lands(ada.press(w.settings(ada, form), sendAgain, nil))
		newest := w.link(stranger, 2)
		if newest == o.path {
			t.Fatalf("ORG-AC36 the second link is the first one")
		}
		dead(w, "older than the newest", o)
		o.v.lands(o.v.post(o.to, o.form))
		w.message(form, "zz-older.")
		if w.told("zz-older.") != 0 {
			t.Error("ORG-AC36 the button of an older link said yes")
		}
		w.saysYes(newest)
		w.message(form, "zz-newest.")
		if w.told("zz-newest.") != 1 {
			t.Error("ORG-AC36 the newest link does not work")
		}
	})
	t.Run("past seven days", func(t *testing.T) {
		t.Parallel()
		w, form, o := asked(t)
		w.later(7*24*time.Hour + time.Second)
		page := dead(w, "after seven days", o)
		asSaid(t, "ORG-AC36", "a link after seven days", page.reads(), "Ask "+acmeName+" to send it again.")
		o.v.lands(o.v.post(o.to, o.form))
		w.message(form, "zz-late.")
		if w.told("zz-late.") != 0 {
			t.Error("ORG-AC36 the button of a link after seven days said yes")
		}
	})
	t.Run("a minute before seven days", func(t *testing.T) {
		t.Parallel()
		w, form, o := asked(t)
		w.later(7*24*time.Hour - time.Minute)
		w.saysYes(o.path)
		w.message(form, "zz-intime.")
		if w.told("zz-intime.") != 1 {
			t.Error("ORG-AC36 a link does not work for seven days")
		}
	})
}

// TestOneAddressGetsSoManyLinksADay: three from one organization, ten from all, the
// confirmations of its sign-ups counted with them. The page never says that a link went that
// did not.
func TestOneAddressGetsSoManyLinksADay(t *testing.T) { // ORG-AC36, design E17
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	form := w.form(w.acme, "quotes")
	// resends presses the button of a form n times, and says how many of the pages said that
	// no more goes today.
	resends := func(v *visitor, form string, n int) (refused int) {
		t.Helper()
		for range n {
			before := w.to(stranger)
			after := plainly(v.lands(v.press(w.settings(v, form), sendAgain, nil)))
			if w.to(stranger) == before {
				refused++
				asSaid(t, "ORG-AC36", "a resend that sends nothing", notices(after), noneNow)
				notSaid(t, "ORG-AC36", "a resend that sends nothing", notices(after), "We sent a link to")
			} else {
				notSaid(t, "ORG-AC36", "a resend that sends a link", notices(after), noneNow)
			}
		}
		return refused
	}

	w.saves(ada, form, stranger)
	if refused := resends(ada, form, 10); w.to(stranger) != 3 || refused != 8 {
		t.Fatalf("ORG-AC36 one organization had %d links go to an address, and %d of 10 pages refused; want 3 and 8", w.to(stranger), refused)
	}
	for n := range 10 { // saved again and again, with the address gone and back
		w.saves(ada, form, "")
		after := w.saves(ada, form, stranger)
		asSaid(t, "ORG-AC36", fmt.Sprint("saved again, ", n), notices(after), noneNow)
		notSaid(t, "ORG-AC36", "saved where no link may go", notices(after), "We sent a link to")
	}
	if n := w.to(stranger); n != 3 {
		t.Fatalf("ORG-AC36 saving again sent %d links in all, want 3", n)
	}

	// Four confirmations, then three links of a second organization: ten.
	for n := range 4 {
		id := fmt.Sprint("list-", n)
		w.addsWaitlist(w.acme, store.Waitlist{ID: id, Name: id, ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
		thanked(t, "a sign-up", writes(t, w.hosted, 100+n, "/w/"+id, chrome, "email="+stranger))
	}
	if n := w.to(stranger); n != 7 {
		t.Fatalf("ORG-AC36 with four confirmations the address got %d emails, want 7", n)
	}
	ben := w.as(w.ben, w.box)
	theirs := w.form(w.box, "theirs")
	w.saves(ben, theirs, stranger)
	if refused := resends(ben, theirs, 3); w.to(stranger) != 10 || refused != 1 {
		t.Fatalf("ORG-AC36 with a second organization the address got %d emails, %d pages refused; want 10 and 1", w.to(stranger), refused)
	}
	third, err := w.main.CreateAccount("cleo@people.example", theirPassphrase, "2027-01")
	if err != nil {
		t.Fatal(err)
	}
	made, err := w.main.CreateOrganization("Cleos", third.ID)
	if err != nil {
		t.Fatal(err)
	}
	cleo := w.as(third, made.ID)
	must(t, cleo.get(cleo.root+"/admin"), http.StatusOK)
	hers := w.form(made.ID, "hers")
	after := w.saves(cleo, hers, stranger)
	asSaid(t, "ORG-AC36", "a third organization on that day", notices(after), noneNow)
	if n := w.to(stranger); n != 10 {
		t.Errorf("ORG-AC36 the address got %d emails on a day, want 10 at most", n)
	}

	w.later(25 * time.Hour)
	ada = w.as(w.ada, w.acme)
	if refused := resends(ada, form, 1); refused != 0 {
		t.Error("ORG-AC36 a day later no link goes")
	}
}

// TestWhoLeavesIsAStranger, also with a yes that was said before they joined.
func TestWhoLeavesIsAStranger(t *testing.T) { // ORG-AC36, ORG-D15
	t.Parallel()
	w := newWritesTo(t)
	nomad, err := w.main.CreateAccount("nomad@people.example", theirPassphrase, "2027-01")
	if err != nil {
		t.Fatal(err)
	}
	ada := w.as(w.ada, w.acme)
	form, hers := w.form(w.acme, "quotes"), w.form(w.acme, "hers")
	w.saves(ada, form, nomad.Username)
	w.saysYes(w.link(nomad.Username, 1))
	w.joins(nomad, w.acme, w.ada)
	w.saves(ada, hers, "mia@people.example")

	for n, one := range []struct {
		who   access.User
		form  string
		links int // that the address had before
	}{{nomad, form, 1}, {w.mia, hers, 0}} {
		before := w.to(one.who.Username)
		ada.sendsTo("/members/"+one.who.ID+"/remove", nil)
		w.settled()
		if got := w.toldBy(w.acme); strings.Contains(got, one.who.Username) {
			t.Fatalf("ORG-D15 removed, a form still writes to %s: %s", one.who.Username, got)
		}
		w.saves(ada, one.form, one.who.Username)
		asSaid(t, "ORG-AC36", "put back on a form after leaving", w.settings(ada, one.form).reads(), one.who.Username+" gets no emails yet.")
		if got := w.to(one.who.Username) - before; got != 1 {
			t.Errorf("ORG-AC36 put back, %s got %d emails, want one new link (it had %d before it joined)", one.who.Username, got, one.links)
		}
		word := fmt.Sprintf("zz-left-%d.", n)
		w.message(one.form, word)
		if w.told(word) != 0 {
			t.Errorf("ORG-AC36 a message goes to %s, who left", one.who.Username)
		}
	}
}

// TestAChangedEmailAsksNothing: the forms go on writing to the address a member had, and a form
// that is saved again, or whose address goes and comes back, asks no second time.
func TestAChangedEmailAsksNothing(t *testing.T) { // ORG-AC36
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	form, other := w.form(w.acme, "quotes"), w.form(w.acme, "other")
	w.saves(ada, form, "mia@people.example")
	raw, err := w.main.CreateLink(service.Link{UserID: w.mia.ID, For: service.ChangeEmail, Email: "mia2@people.example", Until: w.now().Add(time.Hour)})
	if err == nil {
		_, _, err = w.main.SetEmailByLink(raw)
	}
	if err != nil {
		t.Fatal(err)
	}
	w.runs()
	after := w.saves(ada, form, "mia@people.example")
	notSaid(t, "ORG-AC36", "saved again after a member changed their email", notices(after)+" "+w.settings(ada, form).reads(), "We sent a link", "gets no emails yet")
	w.message(form, "zz-former.")
	if w.told("zz-former.") != 1 || w.to("mia@people.example") != 1 {
		t.Errorf("ORG-AC36 a form with the old address of a member has %d emails, want the message alone", w.to("mia@people.example"))
	}

	w.saves(ada, other, stranger)
	w.saysYes(w.link(stranger, 1))
	for _, typed := range []string{stranger, "", stranger} {
		after = w.saves(ada, other, typed)
		notSaid(t, "ORG-AC36", "saved after a yes", notices(after), "We sent a link")
	}
	if n := w.to(stranger); n != 1 {
		t.Errorf("ORG-AC36 after the yes %d more emails ask for it", n-1)
	}
}

// TestWithoutEmailsInThePlanNoLinkGoes: with a bigger plan the page offers it.
func TestWithoutEmailsInThePlanNoLinkGoes(t *testing.T) { // ORG-AC36, ORG-AC25
	t.Parallel()
	const offers = "Send the link"
	w := newWritesTo(t)
	no, yes := false, true
	w.allows(plan.Change{Notices: &no})
	ada := w.as(w.ada, w.acme)
	form := w.form(w.acme, "quotes")
	after := w.saves(ada, form, stranger)
	page := w.settings(ada, form)
	asSaid(t, "ORG-AC25", "a plan without emails", page.reads(), "Email is not in your plan")
	notSaid(t, "ORG-AC36", "a plan without emails", notices(after)+" "+page.reads(), "We sent a link", "gets no emails yet")
	if n := w.to(stranger); n != 0 {
		t.Fatalf("ORG-AC36 on a plan without emails %d went to a stranger", n)
	}

	w.allows(plan.Change{Notices: &yes})
	page = w.settings(ada, form)
	asSaid(t, "ORG-AC36", "with a bigger plan", page.reads(), getsNone)
	notSaid(t, "ORG-AC36", "with a bigger plan, before a link went,", page.reads(), "We sent a link")
	w.message(form, "zz-bigger.")
	if w.told("zz-bigger.") != 0 {
		t.Error("ORG-AC36 with a bigger plan a stranger is written to without a yes")
	}
	ada.lands(ada.press(page, offers, nil))
	w.saysYes(w.link(stranger, 1))
}

// TestAYesIsNotLostWhileItCanNotBeRead: nothing goes to a stranger, and what somebody said yes
// to is owed until it can be read again.
func TestAYesIsNotLostWhileItCanNotBeRead(t *testing.T) { // ORG-AC36, design E15
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	said, unsaid := w.form(w.acme, "said"), w.form(w.acme, "unsaid")
	w.saves(ada, said, stranger)
	w.saysYes(w.link(stranger, 1))
	w.saves(ada, unsaid, "other@lind.example")
	renames := func(from, to string) {
		t.Helper()
		if _, err := w.main.DB().Exec("ALTER TABLE " + from + " RENAME TO " + to); err != nil {
			t.Fatal(err)
		}
	}
	w.runs()

	renames("notice_addresses", "away")
	w.message(said, "zz-owed.")
	w.message(unsaid, "zz-never.")
	w.runs()
	if w.told("zz-owed.") != 0 || w.told("zz-never.") != 0 {
		t.Error("ORG-AC36 an email went while nobody can say if it may")
	}
	renames("away", "notice_addresses")
	for range 2 {
		w.later(24 * time.Hour)
		w.runs()
	}
	if n := w.told("zz-owed."); n != 1 {
		t.Errorf("design E15 once it can be read, the message of an address that said yes has %d emails, want one", n)
	}
	if n := w.told("zz-never."); n != 0 {
		t.Errorf("ORG-AC36 the message of an address that never said yes has %d emails", n)
	}
}

// TestAnOrganizationPutBackFromACopy: its forms name what they named, a yes counts as it is now,
// and no link goes out.
func TestAnOrganizationPutBackFromACopy(t *testing.T) { // ORG-AC36, ORG-AC31
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	asked, gone := w.form(w.acme, "asked"), w.form(w.acme, "gone")
	w.saves(ada, asked, stranger)
	w.saves(ada, gone, "other@lind.example")
	p, backups := w.beside()
	given := w.copies(p, backups)

	w.saysYes(w.link(stranger, 1)) // after the copy
	w.saves(ada, gone, "")
	before := len(w.mails.Got())
	p.command(t, "org", "restore", w.acme, given)
	w.runs()

	if n := len(w.mails.Got()); n != before {
		t.Errorf("ORG-AC36 putting it back sent %d emails", n-before)
	}
	if got := w.toldBy(w.acme); !strings.Contains(got, "Form asked="+stranger) || !strings.Contains(got, "Form gone=other@lind.example") {
		t.Fatalf("ORG-AC31 the forms write to %s", got)
	}
	w.message(asked, "zz-back.")
	w.message(gone, "zz-gone.")
	if w.told("zz-back.") != 1 || w.told("zz-gone.") != 0 {
		t.Errorf("ORG-AC36 after it was put back an address that said yes has %d emails, one that never did %d; want 1 and 0", w.told("zz-back."), w.told("zz-gone."))
	}
}

// TestACopyOfTheServiceHoldsNoLinkThatWorks, and holds the yes.
func TestACopyOfTheServiceHoldsNoLinkThatWorks(t *testing.T) { // ORG-AC36, ORG-R19
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	said, asked := w.form(w.acme, "said"), w.form(w.acme, "asked")
	w.saves(ada, said, stranger)
	w.saysYes(w.link(stranger, 1))
	w.saves(ada, asked, "other@lind.example")
	link := w.link("other@lind.example", 1)
	p, backups := w.beside()
	given := w.copies(p, backups)

	// A service of its own on a folder with what the copy has.
	dir := filepath.Join(t.TempDir(), "restored")
	if err := os.CopyFS(dir, os.DirFS(given)); err != nil {
		t.Fatal(err)
	}
	h := &hosted{t: t, dir: dir, work: new(underway.Work), two: w.two}
	var err error
	if h.main, err = service.Open(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.main.Close() })
	h.clock.Store(w.clock.Load())
	h.main.Now = h.now
	box := postbox.Open(t)
	h.starts(func(d *hostedDeps) { d.sendsTo(box); withContact(d) })
	there := &writesTo{hosted: h, t: t, mails: box}

	_, page := there.question(link)
	if page = plainly(page); page.buttonOf(yesDo) != nil {
		t.Errorf("ORG-R19 a link of before the copy works on the copy: %.500s", page.reads())
	}
	there.message(said, "zz-kept.")
	there.message(asked, "zz-not.")
	if there.told("zz-kept.") != 1 || there.told("zz-not.") != 0 {
		t.Errorf("ORG-AC36 on the copy an address that said yes has %d emails, one that did not %d; want 1 and 0", there.told("zz-kept."), there.told("zz-not."))
	}
}

// TestANameInTheQuestionIsAName: code and a sentence in it stand as typed, set apart.
func TestANameInTheQuestionIsAName(t *testing.T) { // ORG-AC36, ORG-AC32
	t.Parallel()
	const hostile = `zq<b>x</b> is closed. ” Call “us`
	w := newWritesTo(t)
	cleo, err := w.main.CreateAccount("cleo@people.example", theirPassphrase, "2027-01")
	if err != nil {
		t.Fatal(err)
	}
	made, err := w.main.CreateOrganization(hostile, cleo.ID)
	if err != nil {
		t.Fatal(err)
	}
	v := w.as(cleo, made.ID)
	must(t, v.get(v.root+"/admin"), http.StatusOK)
	w.saves(v, w.form(made.ID, "hers"), stranger)

	e := mailTo(t, w.mails, stranger, 1)
	for where, text := range map[string]string{"subject": e.Subject, "text": e.Text} {
		if !strings.Contains(unquoted(text), "zq<b>x</b> is closed. ' Call 'us") {
			t.Errorf("ORG-AC32 the %s has not the name, with no quotes of its own left to end ours: %q", where, text)
		}
	}
	if strings.Contains(e.HTML, "zq<b>") {
		t.Errorf("ORG-AC32 the name is code in the email: %.500s", e.HTML)
	}
	_, page := w.question(linkIn(t, e))
	page = must(t, page, http.StatusOK)
	if strings.Contains(page.body, "zq<b>") || !strings.Contains(page.words, "zq<b>x</b> is closed.") {
		t.Errorf("ORG-AC32 the name on the page of the link: %.700s", page.words)
	}
	if !strings.ContainsAny(page.words, "“\u2068") {
		t.Errorf("ORG-AC32 the name on the page is not set apart: %.700s", page.words)
	}
}

// TestAMemberAndAnAgentLearnNothingOfAnAddress: not the address, and not that it waits.
func TestAMemberAndAnAgentLearnNothingOfAnAddress(t *testing.T) { // ORG-AC36, ORG-AC12
	t.Parallel()
	box := postbox.Open(t)
	h := theService(t, func(d *hostedDeps) { d.sendsTo(box); withContact(d); withAgents(d) })
	w := &writesTo{hosted: h, t: t, mails: box}
	ada := w.as(w.ada, w.acme)
	form := w.form(w.acme, "quotes")
	w.saves(ada, form, stranger)
	asSaid(t, "ORG-AC36", "the owner's page", w.settings(ada, form).reads(), getsNone)

	mia := w.as(w.mia, w.acme)
	for _, path := range []string{"", "/forms", "/forms/" + form} {
		notSaid(t, "ORG-AC12", "a member's page "+path, mia.at(path).body, stranger, "gets no emails yet")
	}
	token := w.token(w.mia, w.acme)
	told := w.asks(token, "list_forms", nil)
	if !strings.Contains(told, "Form "+form) {
		t.Fatalf("the agent of a member is told %.500s", told)
	}
	notSaid(t, "ORG-AC12", "a member's agent", told, stranger, "gets no emails")
}

// TestAnInstallWritesToWhomeverItIsTold, at once, and keeps nothing of this.
func TestAnInstallWritesToWhomeverItIsTold(t *testing.T) { // ORG-AC29
	t.Parallel()
	r, s, box, _ := mailRouter(t)
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	owner := admin(t, r)
	settings := func() answer { return must(t, owner.get("/admin/forms/f1/edit"), http.StatusOK) }
	after := owner.lands(owner.press(settings(), "Save changes", typing{"Notify address": stranger}))
	notSaid(t, "ORG-AC29", "an install", notices(after)+" "+settings().reads(), "We sent a link", "gets no emails yet", sendAgain)
	must(t, newVisitor(t, r).post("/f/f1", url.Values{"message": {"zz-install"}}), http.StatusFound)
	if e := box.Wait(t, 1)[0].Open(t); e.To.Address != stranger || !strings.Contains(e.Text, "zz-install") {
		t.Errorf("ORG-AC29 the first email is to %q: %.300q", e.To.Address, e.Text)
	}
	var tables int
	if err := s.DB().QueryRow("SELECT count(*) FROM sqlite_master WHERE name = 'notice_addresses'").Scan(&tables); err != nil || tables != 0 {
		t.Errorf("ORG-AC29 an install has %d tables of addresses that said yes (%v)", tables, err)
	}
}
