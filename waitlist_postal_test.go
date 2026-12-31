package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/postbox"
)

// The postal address at the foot of every email to a waitlist (T72 of phase 6), on an install, where it may
// be left out. The service, which asks for one, is in hosted_postal_test.go. What is expected comes from
// LCH-R17, LCH-R16, LCH-AC16, E21, the pictures waitlist.write.address and .errors, and the cases of T72.
// Which text is an address is tested in internal/letter. Every address is made up.

const (
	aPostalAddress     = "1 Sample Street\n00000 Exampletown"
	anotherPostal      = "PO Box 12\n00000 Otherville"
	whereTheyWrite     = "Where can people write to you?"
	whyAnAddress       = "It stands at the end of every email to a waitlist, and of the one that confirms a sign-up, next to the link to leave it."
	theLawAsks         = "The law asks for it."
	aBoxIsFine         = "A PO box is fine. We keep it for the next time."
	mayStayEmpty       = "You can also leave this empty."
	aBoxOrNothing      = "A PO box is fine. " + mayStayEmpty
	addressUnread      = "The postal address can't be read right now. The one that is kept stays. Emails wait until it can be read."
	typeAnAddress      = "Type the address people can write to."
	noLinksInIt        = "Leave out links and email addresses. If there is none, put a space after each dot or colon."
	joinedWorkshop     = "You get this because you joined Workshop places"
	leavesWithNoOneNew = joinedWorkshop + "\n" + leaveIt + ": "
)

// asksForPostal says that a page to write to a waitlist can't be sent without an address, and has none yet.
func asksForPostal(a answer) bool {
	el := a.fieldNamed("postal")
	return el != nil && el.has("required") && strings.TrimSpace(el.text) == ""
}

// writtenOn is what is typed on the page to write to a waitlist.
func writtenOn(subject string, postal ...string) map[string][]string {
	letter := map[string][]string{"subject": {subject}, "body": {"Come in."}}
	if len(postal) > 0 {
		letter["postal"] = postal
	}
	return letter
}

// footOf is the last part of a plain email, but for our name, which the emails of some plans end with.
func footOf(e postbox.Email) string {
	parts := strings.Split(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(e.Text), "Made with Formward")), "\n\n")
	return parts[len(parts)-1]
}

// hasAtItsFoot fails unless an email says at its foot why it came, then these lines, and then the way out.
func hasAtItsFoot(t *testing.T, item string, e postbox.Email, why string, lines ...string) {
	t.Helper()
	got := strings.Split(footOf(e), "\n")
	want := append(append([]string{why}, lines...), leaveIt)
	got[len(got)-1], _, _ = strings.Cut(got[len(got)-1], ": ")
	if !slices.Equal(got, want) {
		t.Errorf("%s the foot of the email is %q, want %q", item, got, want)
	}
	e.Says(t, want...) // the styled one too
}

// writesOn sends an email from the page to write to w1, which gives it a field for the address, and has the worker
// send it.
func (l *withLetters) writesOn(v *visitor, subject string, postal ...string) {
	l.t.Helper()
	page := must(l.t, v.get(writeTo), 200)
	if page.fieldNamed("postal") == nil {
		l.t.Fatalf("E21 the page to write to a waitlist has no field for a postal address: %.300s", mainOf(page).words)
	}
	must(l.t, sendsLetter(l.t, v, page, writtenOn(subject, postal...)), 302)
	sendsAll(l.t, l.worker(3).RunOnce)
}

func (l *withLetters) keepsPostal(item, want string) {
	l.t.Helper()
	if got, err := l.s.Postal(); err != nil || got != want {
		l.t.Errorf("%s the address that is kept is %q (%v), want %q", item, got, err, want)
	}
}

// TestAnInstallSendsWithAnAddressOrWithout: left out, everything is as it was. Given once it stands in every email from
// then on, also after a start, until it is taken away.
func TestAnInstallSendsWithAnAddressOrWithout(t *testing.T) { // LCH-R16, LCH-R17, E21
	t.Parallel()
	l := lettersAt(t, site, 1)
	const who = "p1@example.com"
	v := admin(t, l.r)
	page := must(t, v.get(writeTo), 200)
	el := page.fieldNamed("postal")
	if el == nil || el.has("required") || el.text != "" {
		t.Fatalf("E21 the field for the address is %+v, want an empty one that may stay so", el)
	}
	page.saysAll(t, "E21", whereTheyWrite, whyAnAddress, "Postal address", aBoxOrNothing)
	page.saysNone(t, "LCH-R16", theLawAsks)
	focusOn(t, "E21 the page to write", page, "subject")

	n := 0
	next := func() postbox.Email { n++; return mailTo(t, l.box, who, n) }
	l.writesOn(v, "Left out")
	first := next()
	if got := footOf(first); !strings.HasPrefix(got, leavesWithNoOneNew) {
		t.Errorf("LCH-R16 without an address the foot is %q, want it as it was", got)
	}
	l.keepsPostal("LCH-R16 left out,", "")

	l.writesOn(v, "Given", " 1 Sample Street\r\n00000 Exampletown\r\n")
	hasAtItsFoot(t, "LCH-R17 given,", next(), joinedWorkshop, "1 Sample Street", "00000 Exampletown")
	l.keepsPostal("LCH-R17 given,", aPostalAddress)
	if el := must(t, v.get(writeTo), 200).fieldNamed("postal"); el == nil || el.text != aPostalAddress {
		t.Errorf("LCH-R17 the page shows %+v, want the address that is kept", el)
	}
	l.writesOn(v, "The next one")
	hasAtItsFoot(t, "LCH-R17 the next one,", next(), joinedWorkshop, "1 Sample Street", "00000 Exampletown")
	l.writesOn(v, "Changed", anotherPostal)
	hasAtItsFoot(t, "LCH-R17 changed,", next(), joinedWorkshop, "PO Box 12", "00000 Otherville")

	// A page from before the update has no field, and says nothing of the address.
	must(t, v.post(writeTo, merged(writtenOn("An old page"), map[string][]string{"people": {"1"}})), 302)
	sendsAll(t, l.worker(3).RunOnce)
	hasAtItsFoot(t, "LCH-R16 from an old page,", next(), joinedWorkshop, "PO Box 12", "00000 Otherville")

	for _, emptied := range []string{"", " \r\n\t"} { // blanks are nothing, as in every other field
		l.writesOn(v, "Given again", anotherPostal)
		next()
		l.keepsPostal("LCH-R17 given again,", anotherPostal)
		l.writesOn(v, "Taken away", emptied)
		last := next()
		if got := footOf(last); !strings.HasPrefix(got, leavesWithNoOneNew) {
			t.Errorf("E21 once it is taken away with %q the foot is %q, want it as it was", emptied, got)
		}
		l.keepsPostal("E21 taken away,", "")
		postbox.SameHeaders(t, last, first)
	}
}

// TestAnAddressThatIsRefusedIsSaidAtItsField: nothing is sent and nothing is kept, what was typed stays, and so does
// the address of before.
func TestAnAddressThatIsRefusedIsSaidAtItsField(t *testing.T) { // LCH-R17, waitlist.write.address.errors
	t.Parallel()
	for _, had := range []string{"", aPostalAddress} {
		l := lettersAt(t, site, 1)
		v := admin(t, l.r)
		sent := 0
		if had != "" {
			l.writesOn(v, "Before", had)
			sent = 1
		}
		for typed, says := range map[string]string{
			"1 Sample Street\nboxworks.example":        noLinksInIt,
			"1 Sample Street\n\n00000 Exampletown":     "Leave no empty line in the address.",
			"1 Sample\u202eStreet":                     "The address has a character that can't be shown. Type it again.",
			"1\n2\n3\n4\n5\n6\n7":                      "The address has too many lines: at most 6.",
			strings.Repeat("a", 500):                   "The address is too long: at most 300 characters.",
			"</textarea><b>jane@boxworks.example</b>":  noLinksInIt,
			"1 Sample Street\nBcc: eve@example.org\n.": noLinksInIt,
		} {
			for subject, wrong := range map[string]map[string]string{"News": {"postal": says}, "": {"postal": says, "subject": "Type a subject."}} {
				where := "LCH-R17 " + strings.ToValidUTF8(typed[:min(len(typed), 40)], "") + " with the subject " + subject
				a := sendsLetter(t, v, v.get(writeTo), writtenOn(subject, typed))
				if a.to != "" || a.status != 200 {
					t.Errorf("%s: it answers %d, to %q", where, a.status, a.to)
					continue
				}
				saysWhy(t, where, a, wrong)
				focus := "postal"
				if subject == "" {
					focus = "subject" // the first that is wrong
				}
				focusOn(t, where, a, focus)
				sameFields(t, where, filled(t, a, writeTo), writtenOn(subject, typed))
			}
		}
		l.keepsPostal("LCH-R17 after all that,", had)
		if got := value(t, l.s.DB(), "SELECT count(*) FROM broadcasts"); got != []string{"0", "1"}[sent] {
			t.Errorf("LCH-R17 %s emails were made, want %d", got, sent)
		}
	}
}

// TestAnAddressIsKeptWithItsEmailAlone: what sends nothing, for another reason, keeps nothing, and the page still has
// what was typed.
func TestAnAddressIsKeptWithItsEmailAlone(t *testing.T) { // LCH-R17, T72
	t.Parallel()
	for name, tt := range map[string]struct {
		status int
		letter map[string][]string
		before string
	}{
		"no subject":            {200, writtenOn("", aPostalAddress), ""},
		"other people than was": {200, merged(writtenOn("News", aPostalAddress), map[string][]string{"people": {"9"}}), ""},
		"the data refuses it":   {500, writtenOn("News", aPostalAddress), "CREATE TRIGGER no BEFORE INSERT ON broadcasts BEGIN SELECT RAISE(ABORT, 'zz-refused'); END"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			l := lettersAt(t, site, 1)
			v := admin(t, l.r)
			page := v.get(writeTo)
			if tt.before != "" {
				if _, err := l.s.DB().Exec(tt.before); err != nil {
					t.Fatal(err)
				}
			}
			a := must(t, sendsLetter(t, v, page, tt.letter), tt.status)
			if el := a.fieldNamed("postal"); el == nil || el.text != aPostalAddress {
				t.Errorf("LCH-R17 the page has %+v, want the address that was typed", el)
			}
			l.keepsPostal("LCH-R17 when nothing is sent,", "")
		})
	}
}

// TestAnAddressThatCanNotBeReadIsNotTakenAway: the page says so, and sending what it shows leaves the address.
func TestAnAddressThatCanNotBeReadIsNotTakenAway(t *testing.T) { // LCH-R17, T72
	t.Parallel()
	l := lettersAt(t, site, 1)
	v := admin(t, l.r)
	l.writesOn(v, "Before", aPostalAddress)
	name := func(from, to string) {
		t.Helper()
		if _, err := l.s.DB().Exec("ALTER TABLE " + from + " RENAME TO " + to); err != nil {
			t.Fatal(err)
		}
	}
	name("settings", "zz_settings")
	page := v.get(writeTo)
	name("zz_settings", "settings")
	must(t, page, 200).saysAll(t, "LCH-R17", addressUnread, "Some data could not be loaded")
	asked := 0
	for _, el := range page.elements {
		for _, name := range []string{"data-confirm", "data-confirm-named"} {
			if says := el.attr(name); says != "" {
				asked++
				if !strings.Contains(says, "The email waits until the postal address can be read.") || strings.Contains(says, "goes out now") {
					t.Errorf("LCH-R17 while the address can't be read it is asked %q, want that the email waits", says)
				}
			}
		}
	}
	if asked != 2 {
		t.Errorf("%d questions were found, want the one with the subject and the one without", asked)
	}
	if page.fieldNamed("postal") != nil {
		t.Error("LCH-R17 where the address can't be read there is a field, which would write over it")
	}
	must(t, sendsLetter(t, v, page, writtenOn("After")), 302)
	l.keepsPostal("LCH-R17 after a page that could not read it,", aPostalAddress)
}

// TestAnAddressMovesNothingInAnEmail: whatever may stand in one, the head of the email is the same, and what is typed in
// it is not filled in.
func TestAnAddressMovesNothingInAnEmail(t *testing.T) { // LCH-R17, T72
	t.Parallel()
	l := lettersAt(t, site, 1)
	v := admin(t, l.r)
	l.writesOn(v, "News")
	harmless := mailTo(t, l.box, "p1@example.com", 1)
	for i, typed := range []string{"Bcc: eve\nSubject: other\nContent-Type: text", "{{name}} {{email}}\n<b>1 Sample Street</b>", ".\nQUIT\n.", "--=_\nMIME-Version: 1", "Größe 1\n〒000-0000 見本市"} {
		l.writesOn(v, "News", typed)
		e := mailTo(t, l.box, "p1@example.com", i+2)
		postbox.SameHeaders(t, e, harmless)
		if e.Subject != harmless.Subject || e.To != harmless.To || e.From != harmless.From {
			t.Errorf("LCH-R17 with the address %q the email is %q from %v to %v", typed, e.Subject, e.From, e.To)
		}
		hasAtItsFoot(t, "LCH-R17", e, joinedWorkshop, strings.Split(typed, "\n")...)
	}
}

// TestAConfirmationNeedsNoAddress: it answers a sign-up and goes before there is one. Once there is, it stands at its foot too, as in an
// email to the whole list. The other ways in which a confirmation goes out are in confirm_foot_test.go.
func TestAConfirmationNeedsNoAddress(t *testing.T) { // LCH-R17, LCH-R3, T72
	t.Parallel()
	l := lettersAt(t, site, 1)
	joins := func(n int, who string) postbox.Email {
		t.Helper()
		if a := l.signsUp(n, who, ""); a.status != 200 {
			t.Fatalf("the sign-up is answered %d", a.status)
		}
		l.settled()
		return mailTo(t, l.box, who, 1)
	}
	if got := footOf(joins(1, "hannah@example.com")); !strings.HasPrefix(got, leavesWithNoOneNew) {
		t.Errorf("LCH-R17 a confirmation before there is an address ends with %q, want it as it was", got)
	}
	l.writesOn(admin(t, l.r), "News", aPostalAddress)
	hasAtItsFoot(t, "LCH-R3 a confirmation once there is an address,", joins(2, "elif@example.com"), joinedWorkshop, "1 Sample Street", "00000 Exampletown")
}

// TestABackupHasTheAddress: an install that is put back from a copy writes with the address of the copy.
func TestABackupHasTheAddress(t *testing.T) { // LCH-R17, LCH-R16
	t.Parallel()
	l := lettersAt(t, site, 1)
	v := admin(t, l.r)
	l.writesOn(v, "News", aPostalAddress)
	copied := must(t, v.get("/admin/backups/export"), 200)
	l.writesOn(v, "Later", anotherPostal)
	l.keepsPostal("LCH-R17 before the restore,", anotherPostal)
	must(t, v.restore([]byte(copied.body)), 302)
	l.keepsPostal("LCH-R17 after the restore,", aPostalAddress)
}
