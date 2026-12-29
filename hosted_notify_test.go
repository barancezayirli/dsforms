package main

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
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
	tooMany   = "Too many links were sent. Try again later." // by the organization or the person
	yesDo     = "Yes, send them here"
	sendLink  = "Send the link"
	sendAgain = "Send the link again"
	// claims is the beginning of what a page says when it sent a link.
	claims = "We sent a link to "
)

// writesTo is the service with what a test of this needs: an email box, and the chat.
type writesTo struct {
	*hosted
	t     *testing.T
	mails *postbox.Box
	said  func() string // to the chat
	n     int           // visitors so far
	// deaf is true while the mail server takes no email. What a page says at once is not
	// compared then with what went: an email may go after the answer, as that of an invite.
	deaf bool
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
	return w.honest(func() answer {
		return v.press(v.at("/forms/"+form+"/edit"), "Save changes", typing{"Send an email to": email})
	}, v)
}

// asksAgain presses the button of a form's settings that sends a link.
func (w *writesTo) asksAgain(v *visitor, form, button string) answer {
	w.t.Helper()
	page := v.at("/forms/" + form + "/edit")
	return w.honest(func() answer { return v.press(page, button, nil) }, v)
}

// honest is the page after a press, which says that a link was sent only if one was, and that
// none goes today only if none went.
func (w *writesTo) honest(press func() answer, v *visitor) answer {
	w.t.Helper()
	w.settled()
	before := len(newLetters(w.mails))
	after := plainly(v.lands(press()))
	w.settled()
	went, says := len(newLetters(w.mails))-before, notices(after)
	if !w.deaf && strings.Contains(unquoted(says), claims) && went != 1 || (strings.Contains(says, noneNow) || strings.Contains(says, tooMany)) && went != 0 {
		w.t.Errorf("ORG-AC36 %d links went, and the page says %q", went, says)
	}
	return after
}

// links is how many emails with a link of this kind went out, to anybody.
func (w *writesTo) links() (n int) {
	w.t.Helper()
	w.settled()
	for _, m := range newLetters(w.mails) {
		if strings.HasPrefix(m.Open(w.t).Subject, "New messages of ") {
			n++
		}
	}
	return n
}

// settings is the page of a form's settings.
func (w *writesTo) settings(v *visitor, form string) answer {
	w.t.Helper()
	return plainly(v.at("/forms/" + form + "/edit"))
}

// letters are the emails that have come to an address, in whichever capitals it is written.
func (w *writesTo) letters(address string) (all []postbox.Mail) {
	w.t.Helper()
	w.settled()
	for _, m := range w.mails.Got() {
		if slices.ContainsFunc(m.To, func(one string) bool { return strings.EqualFold(one, address) }) {
			all = append(all, m)
		}
	}
	return all
}

// to is how many emails have come to an address.
func (w *writesTo) to(address string) int {
	w.t.Helper()
	return len(w.letters(address))
}

// letter is the nth email to an address, opened.
func (w *writesTo) letter(address string, n int) postbox.Email {
	w.t.Helper()
	all := w.letters(address)
	if len(all) < n {
		w.t.Fatalf("ORG-AC36 %d emails came to %s, want at least %d", len(all), address, n)
	}
	return all[n-1].Open(w.t)
}

// link is the path of the button in the nth email to an address.
func (w *writesTo) link(address string, n int) string {
	w.t.Helper()
	return linkIn(w.t, w.letter(address, n))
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

// dated sets when the messages with a word in them came, to so long before now. A message is
// dated by the computer's clock, and not by the one that a test moves.
func (w *writesTo) dated(word string, before time.Duration) {
	w.t.Helper()
	w.in(w.acme, func(s *store.Store) {
		done, err := s.DB().Exec("UPDATE submissions SET created_at = ? WHERE instr(data, ?) > 0", w.now().Add(-before).UTC().Format("2006-01-02 15:04:05"), word)
		if err != nil {
			w.t.Fatal(err)
		}
		if n, err := done.RowsAffected(); n != 1 || err != nil {
			w.t.Fatalf("%d messages with %s were dated (%v)", n, word, err)
		}
	})
}

// moves gives somebody's account another email, by the link to it.
func (w *writesTo) moves(who access.User, email string) {
	w.t.Helper()
	raw, err := w.main.CreateLink(service.Link{UserID: who.ID, For: service.ChangeEmail, Email: email, Until: w.now().Add(time.Hour)})
	if err == nil {
		_, _, err = w.main.SetEmailByLink(raw)
	}
	if err != nil {
		w.t.Fatal(err)
	}
}

// outsider is an account in no organization of these, and with a name one of its own, which
// that person has opened.
func (w *writesTo) outsider(email, organization string) (who access.User, v *visitor, id string) {
	w.t.Helper()
	who, err := w.main.CreateAccount(email, theirPassphrase, "2027-01")
	if err != nil {
		w.t.Fatal(err)
	}
	if organization == "" {
		return who, nil, ""
	}
	made, err := w.main.CreateOrganization(organization, who.ID)
	if err != nil {
		w.t.Fatal(err)
	}
	v = w.as(who, made.ID)
	must(w.t, v.get(v.root+"/admin"), http.StatusOK)
	return who, v, made.ID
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
	return plainly(w.saysYesRaw(path))
}

// saysYesRaw is saysYes with the marks that set a name apart.
func (w *writesTo) saysYesRaw(path string) answer {
	w.t.Helper()
	v, page := w.question(path)
	after := v.lands(v.press(must(w.t, page, http.StatusOK), yesDo, nil))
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
	e := w.letter(stranger, 1)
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

	made := plainly(ada.lands(ada.press(ada.at("/forms/new"), "Create form", typing{"Name": "Made now", "Send an email to": "new@lind.example"})))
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
		{"a member, with a dot at its end", "jon@people.example.", "jon@people.example"},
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

	// The invite is accepted: the address is a member's, without a yes.
	w.saves(ada, form, ivy)
	member, _, _ := w.outsider(ivy, "")
	w.joins(member, w.acme, w.ada)
	notSaid(t, "ORG-AC36", "the settings after the invite was accepted", w.settings(ada, form).reads(), "gets no emails yet")
	w.message(form, "zz-joined.")
	if w.told("zz-joined.") != 1 {
		t.Errorf("ORG-AC36 after the invite was accepted a message has %d emails, want one", w.told("zz-joined."))
	}
}

// TestAnAddressIsOneHoweverItIsTyped: whichever way it is typed first, the link goes to the
// address, and the yes holds for every other way.
func TestAnAddressIsOneHoweverItIsTyped(t *testing.T) { // ORG-AC36, ORG-R20
	t.Parallel()
	ways := []string{stranger, "Sales@LIND.example", "Sales of Lind <SALES@lind.example>", stranger + "."}
	for first, typed := range ways {
		t.Run(typed, func(t *testing.T) {
			t.Parallel()
			w := newWritesTo(t)
			ada := w.as(w.ada, w.acme)
			w.saves(ada, w.form(w.acme, "first"), typed)
			asSaid(t, "ORG-AC36", "the settings with "+typed, w.settings(ada, "first").reads(), "gets no emails yet.")
			w.message("first", "zz-before.")
			if w.told("zz-before.") != 0 || w.to(stranger) != 1 {
				t.Fatalf("ORG-AC36 typed %q, the address got %d emails, %d of a message; want the link alone", typed, w.to(stranger), w.told("zz-before."))
			}
			w.saysYes(w.link(stranger, 1))
			for n := range ways {
				again := ways[(first+n)%len(ways)]
				form, word := w.form(w.acme, fmt.Sprint("form-", n)), fmt.Sprintf("zz-way-%d.", n)
				after := w.saves(ada, form, again)
				notSaid(t, "ORG-R20", "after the yes, "+again, notices(after)+" "+w.settings(ada, form).reads(), "We sent a link", "gets no emails yet")
				w.message(form, word)
				if w.told(word) != 1 {
					t.Errorf("ORG-R20 a yes for %q, and a form with %q sends %d emails of a message, want one", typed, again, w.told(word))
				}
			}
			if n := w.links(); n != 1 {
				t.Errorf("ORG-R20 %d links went for one address in one organization", n)
			}
		})
	}
}

// TestWhatIsNotOneAddressGetsNothing: it can be saved as before, nothing is sent for it, and
// the page doesn't say so. A name at the mail server itself is one address, and a stranger's.
func TestWhatIsNotOneAddressGetsNothing(t *testing.T) { // ORG-AC36
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	for n, typed := range []string{stranger + ", other@lind.example", "ada@people.example, " + stranger, "ada@people.example <" + stranger} {
		form, word := w.form(w.acme, fmt.Sprint("form-", n)), fmt.Sprintf("zz-no-%d.", n)
		after := w.saves(ada, form, typed)
		notSaid(t, "ORG-AC36", "saving "+typed, notices(after)+" "+w.settings(ada, form).reads(), "We sent a link")
		w.message(form, word)
		w.runs()
		if links, told := w.links(), w.told(word); links != 0 || told != 0 {
			t.Errorf("ORG-AC36 with %q as its address a form had %d links and %d emails of a message sent", typed, links, told)
		}
	}
	w.saves(ada, w.form(w.acme, "bare"), "postmaster")
	w.message("bare", "zz-bare.")
	if n := w.told("zz-bare."); n != 0 {
		t.Errorf("ORG-AC36 a name at the mail server got %d emails of a message without a yes", n)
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
}

// TestWhatCameBeforeTheYesIsNeverSent, also where it leaves the quarantine, finds room in the
// plan or can be sent only after the yes. What came after it is.
func TestWhatCameBeforeTheYesIsNeverSent(t *testing.T) { // ORG-AC36, design E17
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	w.saves(ada, "f1", stranger)
	noSpam := func(id string) {
		t.Helper()
		must(t, ada.post(ada.root+"/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": {id}}), http.StatusSeeOther)
		w.settled()
	}
	w.holdsFor(1)
	w.dated("zz-lead-1", time.Hour)
	w.renames("notice_addresses", "away") // so the email of this one is owed
	w.message("f1", "zz-owed.")
	w.dated("zz-owed.", time.Hour)
	w.renames("away", "notice_addresses")
	w.allows(plan.Change{Messages: number(1)})
	w.message("f1", "zz-full.")
	w.dated("zz-full.", time.Hour)
	if got := w.fate(w.acme, "zz-full."); got != (fate{Wait: 1}) {
		t.Fatalf("over the limit the message is %+v, want it to wait", got)
	}

	w.saysYes(w.link(stranger, 1))
	w.allows(plan.Change{Messages: number(100)})
	noSpam("zz-lead-1")
	for range 2 {
		w.runs()
		w.later(24 * time.Hour)
	}
	for _, word := range []string{"zz-lead-1", "zz-owed.", "zz-full."} {
		if got := w.fate(w.acme, word); got != (fate{In: 1}) {
			t.Errorf("ORG-AC36 the message %s is %+v, want it in the inbox", word, got)
		}
		if n := w.told(word); n != 0 {
			t.Errorf("design E17 %s came before the yes, and %d emails of it went out after it", word, n)
		}
		if !strings.Contains(w.said(), word) {
			t.Errorf("ORG-AC36 the chat was not told of %s", word)
		}
	}

	w.message("f1", "zz-after.")
	thanked(t, "a message that looks like spam", writes(t, w.hosted, 90, "/f/f1", chrome, spam+"zz-held"))
	w.settled()
	if got := w.fate(w.acme, "zz-held"); got != (fate{Held: 1}) {
		t.Fatalf("a message that looks like spam is %+v, want it held", got)
	}
	noSpam(w.idOf("zz-held"))
	for _, word := range []string{"zz-after.", "zz-held"} {
		if n := w.told(word); n != 1 {
			t.Errorf("ORG-AC36 %s came after the yes, and has %d emails, want one", word, n)
		}
	}
}

// renames gives a table of the main database another name, so that it can't be read.
func (w *writesTo) renames(from, to string) {
	w.t.Helper()
	if _, err := w.main.DB().Exec("ALTER TABLE " + from + " RENAME TO " + to); err != nil {
		w.t.Fatal(err)
	}
}

// idOf is the id of the message of Acme with a word in it.
func (w *writesTo) idOf(word string) (id string) {
	w.t.Helper()
	w.in(w.acme, func(s *store.Store) {
		id = value(w.t, s.DB(), "SELECT id FROM submissions WHERE instr(data, ?) > 0", word)
	})
	return id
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
		v, page := w.question(link)
		page = plainly(must(t, page, http.StatusOK))
		asSaid(t, "ORG-AC36", "confirm.link.notify", page.reads(), "Get the new messages of "+acmeName+"?",
			acmeName+" wants to send every new message of its forms to "+stranger+".", "You don't know "+acmeName+"? Then close this page.")
		if page.buttonOf(yesDo) == nil {
			t.Fatalf("ORG-AC36 the page of the link has no button %q: %.700s", yesDo, page.reads())
		}
		if page.buttonOf("Sign out") != nil || strings.Contains(page.body, "/admin/login") {
			t.Errorf("ORG-D13 the page of the link is one of the admin: %.700s", page.reads())
		}
		at, fields := v.fills(page, yesDo, nil)
		v.lands(v.get(at + "?" + fields.Encode())) // it follows every address on the page too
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
		o.v.lands(o.v.post(o.to, o.form)).saysAll(t, "ORG-AC36", tooOld)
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
		after := plainly(o.v.lands(o.v.post(o.to, o.form)))
		notSaid(t, "ORG-AC36", "the button of a link after seven days", after.reads(), "You get the new messages of")
		// By the page: a message is dated by the computer's clock, which is days behind.
		asSaid(t, "ORG-AC36", "the settings after that button", w.settings(w.as(w.ada, w.acme), form).reads(), getsNone)
	})
	t.Run("a minute before seven days", func(t *testing.T) {
		t.Parallel()
		w, form, o := asked(t)
		w.later(7*24*time.Hour - time.Minute)
		done := w.saysYes(o.path)
		asSaid(t, "ORG-AC36", "the button a minute before seven days", done.reads(), "You get the new messages of "+acmeName)
		notSaid(t, "ORG-AC36", "the settings after that yes", w.settings(w.as(w.ada, w.acme), form).reads(), "gets no emails yet")
	})
}

// TestOneAddressGetsSoManyLinksADay: three from one organization, ten from all, the
// confirmations of sign-ups counted with them.
func TestOneAddressGetsSoManyLinksADay(t *testing.T) { // ORG-AC36, design E17
	t.Parallel()
	w := newWritesTo(t)
	ada, ben := w.as(w.ada, w.acme), w.as(w.ben, w.box)
	_, cleo, cleos := w.outsider("cleo@people.example", "Cleos")
	_, dora, doras := w.outsider("dora@people.example", "Doras")
	signsUp := func(of string, n int) {
		t.Helper()
		id := fmt.Sprint("list-", n)
		w.addsWaitlist(of, store.Waitlist{ID: id, Name: id, ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
		thanked(t, "a sign-up", writes(t, w.hosted, 100+n, "/w/"+id, chrome, "email="+stranger))
	}
	got := func(what string, want int) {
		t.Helper()
		if n := w.to(stranger); n != want {
			t.Fatalf("ORG-AC36 after %s the address got %d emails that day, want %d", what, n, want)
		}
	}
	refuses := func(what string, after answer) {
		t.Helper()
		asSaid(t, "ORG-AC36", what, notices(after), noneNow)
		notSaid(t, "ORG-AC36", what, notices(after), claims)
	}

	form := w.form(w.acme, "quotes")
	w.saves(ada, form, stranger)
	for range 2 {
		w.asksAgain(ada, form, sendAgain)
	}
	got("three links of one organization", 3)
	for range 8 {
		refuses("the button after three links", w.asksAgain(ada, form, sendAgain))
	}
	for n := range 10 { // the address gone and back, and on another form
		w.saves(ada, form, "")
		w.saves(ada, form, stranger)
		w.saves(ada, w.form(w.acme, fmt.Sprint("more-", n)), stranger)
	}
	got("saving it again and again", 3)

	theirs := w.form(w.box, "theirs")
	w.saves(ben, theirs, stranger)
	for range 2 {
		w.asksAgain(ben, theirs, sendAgain)
	}
	got("three links of a second organization", 6)
	for n := range 3 {
		signsUp(cleos, n)
	}
	got("three confirmations of a third", 9)
	hers := w.form(doras, "hers")
	w.saves(dora, hers, stranger)
	got("a link of a fourth", 10)

	refuses("the button after ten emails", w.asksAgain(dora, hers, sendAgain))
	signsUp(doras, 3)
	w.runs()
	got("one more link and one more sign-up", 10)
	// An organization that sent none yet: the page says neither now nor later that one went.
	last := w.form(cleos, "last")
	refuses("saving it after ten emails", w.saves(cleo, last, stranger))
	page := w.settings(cleo, last)
	asSaid(t, "ORG-AC36", "the settings where no link went", page.reads(), getsNone)
	notSaid(t, "ORG-AC36", "the settings where no link went", page.reads(), "We sent a link")
	got("a form of an organization that sent none", 10)

	w.later(25 * time.Hour)
	before := w.links()
	w.asksAgain(w.as(w.ada, w.acme), form, sendAgain)
	if n := w.links() - before; n != 1 {
		t.Errorf("ORG-AC36 a day later %d links go, want one", n)
	}
}

// TestManyPressesAtOnceSendThreeLinks: no more pages say that one went than went, and one of
// the links works, whichever was the last.
func TestManyPressesAtOnceSendThreeLinks(t *testing.T) { // ORG-AC36, design E17
	t.Parallel()
	const many = 12
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	presses := make([]func() answer, many)
	hands := make([]*visitor, many)
	for n := range presses {
		v := w.as(w.ada, w.acme)
		at, fields := v.fills(v.at("/forms/"+w.form(w.acme, fmt.Sprint("form-", n))+"/edit"), "Save changes", typing{"Send an email to": stranger})
		hands[n], presses[n] = v, func() answer { return v.post(at, fields) }
	}
	after := make([]answer, many)
	var all sync.WaitGroup
	for n, press := range presses {
		all.Go(func() { after[n] = press() })
	}
	all.Wait()

	links, said := w.links(), 0
	for n, v := range hands {
		if strings.Contains(notices(plainly(v.lands(after[n]))), claims) {
			said++
		}
	}
	if links < 1 || links > 3 || said > links {
		t.Fatalf("ORG-AC36 %d forms saved at once had %d links sent, and %d pages say so; want three at most, and each true", many, links, said)
	}
	works := ""
	for n := range links {
		link := w.link(stranger, n+1)
		if _, page := w.question(link); page.buttonOf(yesDo) != nil {
			if works != "" {
				t.Error("ORG-AC36 more than one link works")
			}
			works = link
		}
	}
	if works == "" {
		t.Fatal("ORG-AC36 none of the links works")
	}
	w.saysYes(works)
	for n := range many {
		notSaid(t, "ORG-R20", "the settings of each form after the yes", w.settings(ada, fmt.Sprint("form-", n)).reads(), "gets no emails yet")
	}
}

// refusesMail is newWritesTo with a mail server that takes no email while deaf is set.
func refusesMail(t *testing.T) (w *writesTo, deaf *atomic.Bool) {
	t.Helper()
	deaf = &atomic.Bool{}
	box := postbox.Open(t, &postbox.Box{Step: func(step string) string {
		if step == "RCPT" && deaf.Load() {
			return "550 no such person"
		}
		return ""
	}})
	return &writesTo{hosted: theService(t, func(d *hostedDeps) { d.sendsTo(box); withContact(d) }), t: t, mails: box}, deaf
}

// TestALinkThatTheMailServerRefused was not sent: the settings don't say so, the button sends
// it, and it counts for nothing.
func TestALinkThatTheMailServerRefused(t *testing.T) { // ORG-AC36, design E17
	t.Parallel()
	w, deaf := refusesMail(t)
	ada := w.as(w.ada, w.acme)
	form := w.form(w.acme, "quotes")
	w.deaf = true
	deaf.Store(true)
	w.saves(ada, form, stranger)
	for range 5 {
		page := w.settings(ada, form)
		asSaid(t, "ORG-AC36", "the settings after a refused link", page.reads(), getsNone)
		notSaid(t, "ORG-AC36", "the settings after a refused link", page.reads(), "We sent a link")
		if page.buttonOf(sendAgain) != nil {
			t.Errorf("ORG-AC36 after a refused link there is a button %q", sendAgain)
		}
		w.asksAgain(ada, form, sendLink)
	}
	if n := w.to(stranger); n != 0 {
		t.Fatalf("the mail server took %d emails, so this tests nothing", n)
	}
	w.deaf = false
	deaf.Store(false)
	w.asksAgain(ada, form, sendLink)
	if n := w.to(stranger); n != 1 {
		t.Fatalf("ORG-AC36 once the mail server takes it, %d links went", n)
	}
	asSaid(t, "ORG-AC36", "the settings once a link went", w.settings(ada, form).reads(), weSent)
	w.saysYes(w.link(stranger, 1))
	w.message(form, "zz-taken.")
	if w.told("zz-taken.") != 1 {
		t.Errorf("ORG-AC36 the link that went at last does not work: %d emails", w.told("zz-taken."))
	}
}

// TestThePageSaysOneThingOfALinkThatWasRefused: the mail server refuses it before the next page is
// opened, which then says that it could not be sent, and not that it was sent too.
func TestThePageSaysOneThingOfALinkThatWasRefused(t *testing.T) { // ORG-AC36, ACT-R3, design E17
	t.Parallel()
	w, deaf := refusesMail(t)
	ada := w.as(w.ada, w.acme)
	form := w.form(w.acme, "quotes")
	deaf.Store(true)
	ada.lands(ada.press(ada.adds(form, kindNamed(store.StepEmail)), saveAction, typing{"To": stranger}))
	w.settled() // until it is refused the link is out, and the button has the name for that
	for _, press := range []struct {
		what  string
		on    func() answer
		saves bool
	}{
		{"the button of the step", func() answer { return ada.press(ada.opensStep(form, 1), sendLink, nil) }, false},
		{"the button of Basics", func() answer { return ada.press(ada.at("/forms/"+form+"/edit"), sendLink, nil) }, false},
		{"another address in Basics", func() answer {
			return ada.press(ada.at("/forms/"+form+"/edit"), "Save changes", typing{"Send an email to": "zz-other@lind.example"})
		}, true},
	} {
		sent := press.on()
		w.settled() // the server has refused it by now
		says := plainly(ada.lands(sent)).reads()
		if !strings.Contains(says, "The link could not be sent.") || strings.Contains(unquoted(says), "We sent a link") {
			t.Errorf("ORG-AC36 after %s, whose link was refused, the page says %.700q; want that it could not be sent, and nothing else of it", press.what, says)
		}
		if press.saves && !strings.Contains(says, "Saved.") {
			t.Errorf("ORG-AC36 after %s the page does not say that it is saved: %.700q", press.what, says)
		}
	}
	if n := len(newLetters(w.mails)); n != 0 {
		t.Fatalf("the mail server took %d emails, so this tests nothing", n)
	}
}

// TestALinkIsAskedForOnlyWhereTheAddressWasSaved: a page saves nothing of its address where that is not
// changed, or was changed elsewhere, and so nobody is asked, and the page says nothing of a link.
func TestALinkIsAskedForOnlyWhereTheAddressWasSaved(t *testing.T) { // ORG-AC36, ACT-AC4, review N3
	t.Parallel()
	const gone, theirs, typed = "zz-gone@lind.example", "zz-theirs@lind.example", "zz-typed@lind.example"
	named, another := typing{"Name": "zz-new"}, typing{"Send an email to": typed}
	for what, tc := range map[string]struct {
		change func(s *store.Store, id string) error
		sent   typing
	}{
		"the name alone, and it was removed":      {(*store.Store).RemoveStep, named},
		"the name alone, and it was switched off": {(*store.Store).SwitchOffStep, named},
		"the name alone, and it was changed":      {func(s *store.Store, id string) error { return s.RetargetStep(id, theirs) }, named},
		"another, and it was removed":             {(*store.Store).RemoveStep, another},
		"another, and it was changed":             {func(s *store.Store, id string) error { return s.RetargetStep(id, theirs) }, another},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWritesTo(t)
			ada := w.as(w.ada, w.acme)
			form, id := w.form(w.acme, "quotes"), ""
			w.in(w.acme, func(s *store.Store) { id = ofSteps(t, s, form, "email "+gone)[0] })
			basics, step := ada.at("/forms/"+form+"/edit"), ada.opensStep(form, 1)
			w.in(w.acme, func(s *store.Store) {
				if err := tc.change(s, id); err != nil {
					t.Fatal(err)
				}
			})
			asked := func(where string, after answer) {
				t.Helper()
				if n := w.links(); n != 0 || strings.Contains(unquoted(notices(after)), claims) {
					t.Errorf("ORG-AC36 %s: %d links went, to %s, %s and %s: %d, %d, %d; and the page says %q", where, n, gone, theirs, typed, w.to(gone), w.to(theirs), w.to(typed), notices(after))
				}
			}
			asked("Basics is saved", plainly(ada.lands(ada.press(basics, "Save changes", tc.sent))))
			if strings.HasSuffix(what, "removed") {
				asked("the step that is gone is saved", plainly(ada.lands(ada.press(step, saveAction, typing{"To": typed}))))
			}
		})
	}
}

// TestWhoLeavesIsAStranger, also with a yes that was said before they joined.
func TestWhoLeavesIsAStranger(t *testing.T) { // ORG-AC36, ORG-D15
	t.Parallel()
	w := newWritesTo(t)
	nomad, _, _ := w.outsider("nomad@people.example", "")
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

// TestWhoIsOutGetsNothingAtOnce: the program ended between putting somebody out and taking
// their address off the forms, and a form still names it.
func TestWhoIsOutGetsNothingAtOnce(t *testing.T) { // ORG-AC36, ORG-D15
	t.Parallel()
	w := newWritesTo(t)
	w.tells(w.acme, "Hers", w.mia.Username)
	w.message("form-hers", "zz-in.")
	if w.told("zz-in.") != 1 {
		t.Fatalf("ORG-AC36 a member gets %d emails of a message, want one", w.told("zz-in."))
	}
	if err := w.main.RemoveMember(w.acme, w.mia.ID, w.ada.ID); err != nil {
		t.Fatal(err)
	}
	w.message("form-hers", "zz-out.")
	if on := w.toldBy(w.acme); !strings.Contains(on, w.mia.Username) {
		t.Fatalf("the forms write to %s, not to whoever is out, so this tests nothing", on)
	}
	if n := w.told("zz-out."); n != 0 {
		t.Errorf("ORG-AC36 whoever is out got %d emails of a message", n)
	}
}

// TestLeavingEndsOnlyTheirOwnYes: that of an address they had before too, and neither that of
// somebody else nor the one they said to another organization.
func TestLeavingEndsOnlyTheirOwnYes(t *testing.T) { // ORG-AC36, ORG-D15, design E17
	t.Parallel()
	const old, others = "nomad@people.example", "other@lind.example"
	w := newWritesTo(t)
	ada, ben := w.as(w.ada, w.acme), w.as(w.ben, w.box)
	form, other, theirs := w.form(w.acme, "quotes"), w.form(w.acme, "other"), w.form(w.box, "theirs")
	w.saves(ada, form, old)
	w.saves(ada, other, others)
	w.saves(ben, theirs, old)
	w.saysYes(w.link(old, 1))
	w.saysYes(w.link(old, 2))
	w.saysYes(w.link(others, 1))

	nomad, _, _ := w.outsider(old, "")
	w.joins(nomad, w.acme, w.ada)
	w.moves(nomad, "nomad2@people.example")
	ada.sendsTo("/members/"+nomad.ID+"/remove", nil)
	w.settled()
	w.runs()
	for _, address := range []string{old, "nomad2@people.example"} {
		w.saves(ada, form, address)
		asSaid(t, "ORG-AC36", "after they left", w.settings(ada, form).reads(), address+" gets no emails yet.")
	}
	w.saves(ada, form, old)
	for _, tc := range []struct {
		form, word string
		want       int
	}{{form, "zz-old.", 0}, {other, "zz-other.", 1}, {theirs, "zz-theirs.", 1}} {
		w.message(tc.form, tc.word)
		if got := w.told(tc.word); got != tc.want {
			t.Errorf("design E17 after somebody left Acme a message to the form %q has %d emails, want %d", tc.form, got, tc.want)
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
	w.moves(w.mia, "mia2@people.example")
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
	w := newWritesTo(t)
	w.allows(plan.Change{Emails: number(0)})
	ada := w.as(w.ada, w.acme)
	form := w.form(w.acme, "quotes")
	after := w.saves(ada, form, stranger)
	page := w.settings(ada, form)
	asSaid(t, "ORG-AC25", "a plan without emails", page.reads(), "Email is not in your plan")
	notSaid(t, "ORG-AC36", "a plan without emails", notices(after)+" "+page.reads(), "We sent a link", "gets no emails yet", sendLink)
	if n := w.to(stranger); n != 0 {
		t.Fatalf("ORG-AC36 on a plan without emails %d went to a stranger", n)
	}

	w.allows(plan.Change{Emails: number(9)})
	page = w.settings(ada, form)
	asSaid(t, "ORG-AC36", "with a bigger plan", page.reads(), getsNone)
	notSaid(t, "ORG-AC36", "with a bigger plan, before a link went,", page.reads(), "We sent a link")
	w.message(form, "zz-bigger.")
	if w.told("zz-bigger.") != 0 {
		t.Error("ORG-AC36 with a bigger plan a stranger is written to without a yes")
	}

	// The page was opened, and then the plan lost its emails.
	w.allows(plan.Change{Emails: number(0)})
	w.honest(func() answer { return ada.press(page, sendLink, nil) }, ada)
	if n := w.to(stranger); n != 0 {
		t.Fatalf("ORG-AC36 a button from before sent %d links on a plan without emails", n)
	}
	w.allows(plan.Change{Emails: number(9)})
	w.asksAgain(ada, form, sendLink)
	w.saysYes(w.link(stranger, 1))
	w.message(form, "zz-asked.")
	if w.told("zz-asked.") != 1 {
		t.Errorf("ORG-AC36 after the yes a message has %d emails, want one", w.told("zz-asked."))
	}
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
	ours := w.form(w.acme, "ours")
	w.saves(ada, ours, w.mia.Username)
	w.runs()

	w.renames("notice_addresses", "away")
	w.message(said, "zz-owed.")
	w.message(ours, "zz-hers.")
	w.message(unsaid, "zz-never.")
	w.runs()
	if w.told("zz-owed.") != 0 || w.told("zz-never.") != 0 {
		t.Error("ORG-AC36 an email went while nobody can say if it may")
	}
	w.renames("away", "notice_addresses")
	for range 2 {
		w.later(24 * time.Hour)
		w.runs()
	}
	if n := w.told("zz-owed."); n != 1 {
		t.Errorf("design E15 once it can be read, the message of an address that said yes has %d emails, want one", n)
	}
	if n := w.told("zz-hers."); n != 1 {
		t.Errorf("design E15 once it can be read, the message of a member has %d emails, want one", n)
	}
	if n := w.told("zz-never."); n != 0 {
		t.Errorf("ORG-AC36 the message of an address that never said yes has %d emails", n)
	}
}

// TestWhateverCanNotBeReadLosesNoEmail: with each question to the main database refused in its
// turn while messages come, whoever may get them gets each that was accepted, once, and a
// stranger none. Each email is the one for whom it goes to: a stranger's names the organization
// and leads nowhere, also where the name could not be read at first.
func TestWhateverCanNotBeReadLosesNoEmail(t *testing.T) { // ORG-AC36, design E15
	t.Parallel()
	const parts = 5
	for n := range 3 * parts {
		tried, part := []string{"said", "ours", "unsaid"}[n%3], n/3
		t.Run(fmt.Sprintf("%s, part %d of %d", tried, part+1, parts), func(t *testing.T) {
			t.Parallel()
			w := newWritesTo(t)
			w.allows(plan.Change{Messages: number(100_000)})
			ada := w.as(w.ada, w.acme)
			want := map[string]int{"said": 1, "ours": 1, "unsaid": 0}
			for form, to := range map[string]string{"said": stranger, "ours": w.mia.Username, "unsaid": "other@lind.example"} {
				w.saves(ada, w.form(w.acme, form), to)
			}
			w.saysYes(w.link(stranger, 1))
			w.runs()

			q := dbfail.Watch(t, w.main.DB())
			q.WithWhatIsLeft()
			round, accepted := 0, map[string]bool{}
			word := func(form string) string { return fmt.Sprintf("zz-%s-%d.", form, round) }
			comes := func(form string) {
				a := writes(t, w.hosted, round, "/f/"+form, chrome, "message="+word(form))
				w.settled()
				accepted[form] = a.status == http.StatusFound || a.status == http.StatusOK
			}
			q.EachOf(t, part, parts, func() {
				round++
				comes(tried)
			}, func(refused string) {
				q.Unwatched(func() {
					for form := range want { // right after what went wrong, the others are written to as well
						if form == tried {
							continue
						}
						if comes(form); !accepted[form] {
							t.Errorf("ORG-AC36 %s of a message to %q, one to %q is not taken right after it", refused, tried, form)
						}
					}
					for form, n := range want {
						if w.told(word(form)) > n {
							t.Errorf("ORG-AC36 %s: the form %q has %d emails of a message, want %d at most", refused, form, w.told(word(form)), n)
						}
					}
					w.later(24 * time.Hour)
					w.runs()
					for form, n := range want {
						if accepted[form] && w.told(word(form)) != n {
							t.Errorf("design E15 %s: the form %q took a message, of which %d emails went in the end, want %d", refused, form, w.told(word(form)), n)
						}
					}
				})
			})
			for address, form := range map[string]string{stranger: "said", w.mia.Username: "ours"} {
				read := 0
				for _, m := range w.letters(address) {
					text := bare(m.Open(t).Text)
					if !strings.Contains(text, "zz-"+form+"-") {
						continue // the question whether they want them
					}
					read++
					outside := strings.Contains(text, "said yes to the messages of “"+acmeName+"”.") && !strings.Contains(text, "/admin")
					inside := strings.Contains(text, "Read and answer") && !strings.Contains(text, "said yes")
					if outside != (address == stranger) || inside == outside {
						t.Errorf("ORG-AC36 an email to %s is not the one for them: %q", address, text)
					}
				}
				if read == 0 {
					t.Errorf("ORG-AC36 no email about a message came to %s, so this tests nothing", address)
				}
			}
		})
	}
}

// TestAVisitorWaitsForNoneOfThis: while the table can't be read and while the main database
// can't be written to, a message is taken, and at once.
func TestAVisitorWaitsForNoneOfThis(t *testing.T) { // ORG-AC36, ORG-AC19
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	forms := map[string]string{"said": stranger, "unsaid": "other@lind.example"}
	for form, to := range forms {
		w.saves(ada, w.form(w.acme, form), to)
	}
	w.saysYes(w.link(stranger, 1))
	w.runs()
	all := func(when string) {
		t.Helper()
		for form := range forms {
			w.n++
			a := soonAnswered(t, "a message to the form "+form+" "+when, func() answer {
				return writes(t, w.hosted, w.n, "/f/"+form, chrome, "message=zz-"+form+"-"+when+".")
			})
			thanked(t, form+" "+when, a)
			if got := w.fate(w.acme, "zz-"+form+"-"+when+"."); got != (fate{In: 1}) {
				t.Errorf("ORG-AC36 the message to %q %s is %+v, want it in the inbox", form, when, got)
			}
		}
	}
	letGo := dbfail.HoldTurn(t, filepath.Join(w.dir, "service.db"))
	all("held")
	letGo()
	w.settled()
	w.renames("notice_addresses", "away")
	all("unread")
	w.settled()
	w.renames("away", "notice_addresses")
	for range 2 {
		w.later(24 * time.Hour)
		w.runs()
	}
	for _, when := range []string{"held", "unread"} {
		if said, unsaid := w.told("zz-said-"+when+"."), w.told("zz-unsaid-"+when+"."); said != 1 || unsaid != 0 {
			t.Errorf("ORG-AC36 of the messages %s the address that said yes got %d emails, the other %d; want 1 and 0", when, said, unsaid)
		}
	}
}

// TestAnOrganizationPutBackFromACopy: a yes counts as it is now, an address that was asked stays
// on its form, one that nobody here knows any more comes off, and no link goes out.
func TestAnOrganizationPutBackFromACopy(t *testing.T) { // ORG-AC36, ORG-AC31, PAY-AC39
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	asked, gone := w.form(w.acme, "asked"), w.form(w.acme, "gone")
	w.saves(ada, asked, stranger)
	w.saves(ada, gone, "other@lind.example")
	unknown := w.form(w.acme, "unknown")
	w.in(w.acme, func(s *store.Store) { // as one is on it whose account is gone since
		if _, err := s.DB().Exec(support.EmailTo("id = '"+unknown+"'", "lost@lind.example")); err != nil {
			t.Fatal(err)
		}
	})
	p, backups := w.beside()
	given := w.copies(p, backups)

	w.saysYes(w.link(stranger, 1)) // after the copy
	w.saves(ada, gone, "")
	before := w.links()
	p.command(t, "org", "restore", w.acme, given)
	w.runs()

	if n := w.links() - before; n != 0 {
		t.Errorf("ORG-AC36 putting it back sent %d links", n)
	}
	if n := w.to(stranger) + w.to("other@lind.example"); n != 2 {
		t.Errorf("ORG-AC36 the addresses got %d emails before and after it was put back, want a link each", n)
	}
	if got := w.toldBy(w.acme); !strings.Contains(got, "Form asked="+stranger) || !strings.Contains(got, "Form gone=other@lind.example") || strings.Contains(got, "lost@") {
		t.Fatalf("ORG-AC31 the forms write to %s", got)
	}
	w.message(asked, "zz-back.")
	w.message(gone, "zz-gone.")
	w.message(unknown, "zz-unknown.")
	if n := w.to("lost@lind.example"); n != 0 {
		t.Errorf("PAY-AC39 an address that nobody knows has %d emails", n)
	}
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

	box := postbox.Open(t)
	h := w.onAFolderLike(given, func(d *hostedDeps) { d.sendsTo(box); withContact(d) })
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

// TestANameInTheQuestionIsAName: code, a line break and a sentence in it stand as typed, set
// apart from ours, in the email and on both pages.
func TestANameInTheQuestionIsAName(t *testing.T) { // ORG-AC36, ORG-AC32
	t.Parallel()
	for what, tc := range map[string]struct{ name, reads string }{
		"code and a sentence": {`zq<b>x</b> is closed. ” Call “us`, "zq<b>x</b> is closed. ' Call 'us"},
		"a line break":        {"zq Lind\r\nX-Sent: yes", "zq Lind X-Sent: yes"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWritesTo(t)
			_, v, id := w.outsider("cleo@people.example", "Cleos")
			// Not by the page, which refuses some of it now.
			if _, err := w.main.DB().Exec("UPDATE organizations SET name = ? WHERE id = ?", tc.name, id); err != nil {
				t.Fatal(err)
			}
			w.saves(v, w.form(id, "hers"), stranger)

			e := w.letter(stranger, 1)
			for where, text := range map[string]string{"subject": e.Subject, "text": e.Text} {
				if !strings.Contains(strings.Join(strings.Fields(unquoted(text)), " "), tc.reads) || !strings.Contains(text, "“") {
					t.Errorf("ORG-AC32 the %s has not the name in quotes, with none of its own left to end ours: %q", where, text)
				}
			}
			if strings.Contains(e.HTML, "zq<b>") || strings.Contains(e.Raw, "\nX-Sent:") {
				t.Errorf("ORG-AC32 the name is more than a name in the email: %.900s", e.Raw)
			}
			link := linkIn(t, e)
			_, page := w.question(link)
			for where, page := range map[string]answer{"question": must(t, page, http.StatusOK), "page after the yes": w.saysYesRaw(link)} {
				if strings.Contains(page.body, "zq<b>") {
					t.Errorf("ORG-AC32 the name is code on the %s", where)
				}
				told := html.UnescapeString(page.body)
				if n := setApart.FindAllString(told, -1); len(n) == 0 || strings.Count(told, "zq") != len(n) {
					t.Errorf("ORG-AC32 the name on the %s is set apart %d times of %d: %.700s", where, len(n), strings.Count(told, "zq"), page.words)
				}
			}
		})
	}
}

// setApart is a name that begins with zq behind a mark, a quote or a tag that sets it apart.
var setApart = regexp.MustCompile("(?:\u2068|“|<bdi>|dir=\"auto\">)zq")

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
	after := owner.lands(owner.press(settings(), "Save changes", typing{"Send an email to": stranger}))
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

// TestTheEmailToAStrangerLeadsNowhere: whoever said yes and is nobody in the organization has no
// page to open. Their email says why it comes, and where the rest of a long message is; to
// everybody else it is as it was, on the service and on an install (internal/mail).
func TestTheEmailToAStrangerLeadsNowhere(t *testing.T) { // ORG-AC36, ORG-R20
	t.Parallel()
	w := newWritesTo(t)
	ada, ben := w.as(w.ada, w.acme), w.ben.Username // who is somebody in another organization
	for form, to := range map[string]string{"said": stranger, "beside": ben, "ours": strings.ToUpper(w.mia.Username)} {
		w.saves(ada, w.form(w.acme, form), to)
	}
	w.saysYes(w.link(stranger, 1))
	w.saysYes(w.link(ben, 1))
	// about is the email of a message to a form, the only new one that its address has.
	about := func(form, to, fields string) postbox.Email {
		t.Helper()
		had := w.to(to)
		w.n++
		thanked(t, form, writes(t, w.hosted, w.n, "/f/"+form, chrome, fields))
		if n := w.to(to); n != had+1 {
			t.Fatalf("ORG-AC36 %s has %d emails of the message to %q, want one", to, n-had, form)
		}
		return w.letter(to, had+1)
	}
	short := "name=Wanda&message=zz-short."
	long := "name=Wanda&message=zz-long." + strings.Repeat("+word", 300)
	for n := range 12 {
		long += fmt.Sprintf("&f%02d=v%02d", n, n)
	}
	const why, rest = "You get this because you said yes to the messages of “" + acmeName + "”.", "The rest is in Formward."
	for form, to := range map[string]string{"said": stranger, "beside": ben} {
		for what, fields := range map[string]string{"a short one": short, "a long one": long} {
			e := about(form, to, fields)
			for version, text := range map[string]string{"plain": e.Text, "styled": e.Page.Text()} {
				item := fmt.Sprintf("ORG-AC36 to %s, %s, the %s version", to, what, version)
				text = strings.Join(strings.Fields(bare(text)), " ")
				if !strings.Contains(text, why) {
					t.Errorf("%s does not say %q: %s", item, why, text)
				}
				for _, not := range []string{"Read and answer", "Change it", "you asked for an email", "Open it", "Open the message", "/admin"} {
					if strings.Contains(text, not) {
						t.Errorf("%s says %q, of a page that they can't open: %s", item, not, text)
					}
				}
				want := 0
				if what == "a long one" {
					want = 2 // of the fields and of the text, each where it ends
				}
				if n := strings.Count(text, rest); n != want {
					t.Errorf("%s says %d times %q, want %d: %s", item, n, rest, want, text)
				}
			}
			if links := e.Page.Links(); len(links) > 0 {
				t.Errorf("ORG-AC36 to %s, %s, it leads to %q, want nowhere", to, what, links)
			}
			e.LoadsNothing(t)
			if e.Subject != "[Formward] New submission: Form "+form {
				t.Errorf("ORG-AC36 to %s the subject is %q", to, e.Subject)
			}
		}
	}

	// asBefore fails unless an email is the one that people of the organization always got.
	asBefore := func(who, form string, e postbox.Email) {
		t.Helper()
		e.Says(t, "Read and answer", "You get this because you asked for an email for each new message in Form "+form+".", "Change it")
		e.NeverSays(t, "said yes", rest)
		at := site + rootOf(w.acme) + "/admin/forms/" + form
		if links := e.Page.Links(); len(links) != 2 || !strings.HasPrefix(links[0], at+"/submissions/") || links[1] != at+"/edit" {
			t.Errorf("ORG-AC36 to %s it leads to %q, want the message and the settings of its form", who, links)
		}
	}
	asBefore("somebody of the organization", "ours", about("ours", w.mia.Username, short))
	e := about("ours", w.mia.Username, long)
	asBefore("somebody of the organization", "ours", e)
	e.Says(t, "Open the message to see all of them.", "The message goes on. Open it to read all of it.")

	// It is asked as the email goes: whoever joined since is somebody there, and whoever left is not.
	w.joins(w.ben, w.acme, w.ada)
	asBefore("whoever said yes and then joined", "beside", about("beside", ben, short))
}

// TestANameUnderTheEmailIsAName: somebody typed the name of the organization, so it is quoted
// and set apart as in every other email of the service.
func TestANameUnderTheEmailIsAName(t *testing.T) { // ORG-AC36, ORG-AC32
	t.Parallel()
	w := newWritesTo(t)
	_, v, id := w.outsider("cleo@people.example", "Cleos")
	w.saves(v, w.form(id, "hers"), stranger)
	w.saysYes(w.link(stranger, 1))
	// Not by the page, which refuses some of it now.
	if _, err := w.main.DB().Exec("UPDATE organizations SET name = ? WHERE id = ?", "zq<b>x</b> is closed. ” Call “us\r\nX-Sent: yes", id); err != nil {
		t.Fatal(err)
	}
	w.message("hers", "zz-named.")
	e := w.letter(stranger, 2)
	for version, text := range map[string]string{"plain": e.Text, "styled": e.Page.Text()} {
		if text = strings.Join(strings.Fields(bare(text)), " "); !strings.Contains(text, "said yes to the messages of “zq<b>x</b> is closed. ' Call 'us X-Sent: yes”.") {
			t.Errorf("ORG-AC32 the %s version has not the name in quotes, with none of its own left to end ours: %s", version, text)
		}
	}
	if strings.Contains(e.HTML, "zq<b>") || strings.Contains(e.Raw, "\nX-Sent:") {
		t.Errorf("ORG-AC32 the name is more than a name in the email: %.900s", e.Raw)
	}
}
