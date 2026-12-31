package main

import (
	"html/template"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What becomes of "Made with Formward" while things go on (T44 of phase 4): its switch is moved while a
// page is open or an email waits, it can't be read, and a copy is put back.

// eachWorld runs a test on an install and for an organization.
func eachWorld(t *testing.T, do func(t *testing.T, w *aWorld)) {
	t.Helper()
	t.Run("on an install", func(t *testing.T) { t.Parallel(); do(t, worldOfAnInstall(t)) })
	t.Run("on hosted", func(t *testing.T) {
		t.Parallel()
		w, _ := worldOnHosted(t)
		do(t, w)
	})
}

// TestAnOpenPageGoesOnWhenTheSwitchIsMoved: a ready-made form that is open can still be sent, and the page
// after it goes by the switch as it is then. So does a page of thanks that is loaded again.
func TestAnOpenPageGoesOnWhenTheSwitchIsMoved(t *testing.T) { // ACT-R19
	t.Parallel()
	eachWorld(t, func(t *testing.T, w *aWorld) {
		for _, on := range []bool{true, false} {
			w.owner.showsName("ACT-R19", !on)
			form := w.newForm(true)
			v := newVisitor(t, w.r)
			open := must(t, v.get("/f/"+form+"/form"), http.StatusOK)
			at, thanks := w.lands(form)
			saysItOnce(t, "ACT-R19 the ready-made form as it was opened", open, !on)
			saysItOnce(t, "ACT-R19 the page of thanks as it was opened", thanks, !on)
			w.owner.showsName("ACT-R19", on)
			typed := merged(filled(t, open, "/f/"+form), typedBy("Elif", w.next()))
			w.came++
			a := v.sendsFrom("2001:db8:44::1", "/f/"+form, chrome, urlencoded, strings.NewReader(typed.Encode()))
			if a.status != http.StatusFound {
				t.Fatalf("ACT-R19 the form that was open is answered %d: %.200s", a.status, a.words)
			}
			to, err := url.Parse(a.to)
			if err != nil {
				t.Fatal(err)
			}
			page := must(t, v.get(to.RequestURI()), http.StatusOK)
			page.says(t, came, "list.pdf")
			saysItOnce(t, "ACT-R19 the page after a form that was open", page, on)
			saysItOnce(t, "ACT-R19 the page of thanks, loaded again", w.looks(at, http.StatusOK), on)
		}
	})
}

// TestAnEmailThatWaitsGoesByTheSwitchOfThatMoment: a freebie and a confirmation that the mail server did
// not take at first.
func TestAnEmailThatWaitsGoesByTheSwitchOfThatMoment(t *testing.T) { // ACT-R19
	t.Parallel()
	eachWorld(t, func(t *testing.T, w *aWorld) {
		for _, on := range []bool{true, false} {
			w.owner.showsName("ACT-R19", !on)
			w.refuse(true)
			form := w.newForm(true)
			gets := w.next()
			w.fills(form, gets)
			joins := w.signsUp()
			support.Comes(t, "both emails to have been refused", func() (any, bool) {
				var stands string
				w.in(func(s *store.Store) {
					stands = value(t, s.DB(), `SELECT (SELECT count(*) FROM runs r JOIN submissions m ON m.id = r.submission_id WHERE m.form_id = ? AND r.kind = 'freebie' AND r.state = 'waits' AND r.tries > 0 AND r.claimed_until = '')
						|| ' ' || (SELECT count(*) FROM waitlist_entries WHERE email = ? AND confirm_owed = 1)`, form, joins)
				})
				return stands, stands == "1 1"
			})
			w.refuse(false)
			w.owner.showsName("ACT-R19", on)
			w.goesOn()
			writesItOnce(t, "ACT-R19 a freebie that waited", mailTo(t, w.box, gets, 1), on)
			writesItOnce(t, "ACT-R19 a confirmation that waited", mailTo(t, w.box, joins, 1), on)
		}
	})
}

// TestASendingGoesByTheSwitchAtEachEmail: the switch is moved in the middle of an email to everyone.
func TestASendingGoesByTheSwitchAtEachEmail(t *testing.T) { // ACT-R19
	t.Parallel()
	// have counts the emails of a sending that have the name, and those that have none.
	have := func(t *testing.T, box *postbox.Box, subject string) (with, without int) {
		t.Helper()
		for _, m := range box.Got() {
			if e := m.Open(t); e.Subject == subject {
				if theName.MatchString(e.Text) {
					with++
				} else {
					without++
				}
				writesItOnce(t, "ACT-R19", e, theName.MatchString(e.Text))
			}
		}
		return with, without
	}
	t.Run("on an install", func(t *testing.T) {
		t.Parallel()
		n := newNaming(t)
		n.v.showsName("ACT-R19", true)
		aWaitlist(t, n.s, "many", "Many", 5)
		first, goOn := make(chan struct{}), make(chan struct{})
		var once sync.Once
		n.mailSays(func(m postbox.Mail) string { // the emails come one after the other
			if strings.Contains(m.Raw, "Subject: News") {
				once.Do(func() {
					close(first)
					select {
					case <-goOn:
					case <-time.After(support.Hangs):
					}
				})
			}
			return ""
		})
		w := &aWorld{t: t}
		w.sendsAt(n)
		ended := make(chan struct{})
		go func() { defer close(ended); w.writes("News") }()
		select {
		case <-first:
		case <-time.After(support.Hangs):
			t.Fatal("no email is sent")
		}
		n.v.showsName("ACT-R19", false)
		close(goOn)
		<-ended
		if with, without := have(t, n.box, "News"); with != 1 || without != 4 {
			t.Errorf("ACT-R19 of five emails %d have the name and %d have none, want the one that was going out when it was switched off, and four", with, without)
		}
	})
	t.Run("on hosted", func(t *testing.T) {
		t.Parallel()
		w, g := worldOnHosted(t)
		g.addsWaitlist(g.acme, store.Waitlist{ID: "many", Name: "Many"})
		w.in(func(s *store.Store) {
			for _, who := range []string{"n1@example.org", "n2@example.org", "n3@example.org"} {
				if _, err := s.TakeEntry(store.WaitlistEntry{ID: "zz-" + who, WaitlistID: "many", Email: who, RawData: "{}", CreatedAt: g.now()}, store.NoLimit()); err != nil {
					t.Fatal(err)
				}
			}
		})
		w.list = "many"
		has := g.emailsLeft(1)
		must(t, sendsLetter(t, w.owner, w.owner.at("/waitlists/many/broadcast"), url.Values{"subject": {"News"}, "body": {"Hello"}}), http.StatusFound)
		sent := func(want int) {
			t.Helper()
			support.Comes(t, "the emails of the sending", func() (any, bool) {
				var n string
				w.in(func(s *store.Store) {
					n = value(t, s.DB(), "SELECT count(*) FROM deliveries WHERE status = 'sent' AND broadcast_id IN (SELECT id FROM broadcasts WHERE subject = 'News')")
				})
				return n, n == []string{"0", "1", "2", "3"}[want]
			})
		}
		sent(1)
		w.owner.showsName("ACT-R19", false)
		g.allows(plan.Change{Emails: number(has + 10)})
		g.behind.LookAtChanges(t.Context())
		g.behind.SendMail(t.Context())
		sent(3)
		if with, without := have(t, g.box, "News"); with != 1 || without != 2 {
			t.Errorf("ACT-R19 of three emails %d have the name and %d have none, want one and two", with, without)
		}
	})
}

// TestWhereTheSwitchCanNotBeReadNothingIsLost: the page, the form and each email come, without the name.
// An email to a waitlist waits meanwhile, and so does the confirmation of a sign-up: the postal address at their foot is with the
// settings, and none goes without knowing it (T72 and T71 of phase 6, TestAnEmailWaitsForWhatStandsAtItsFoot and
// TestAConfirmationWaitsForWhatStandsAtItsFoot).
func TestWhereTheSwitchCanNotBeReadNothingIsLost(t *testing.T) { // ACT-R19
	t.Parallel()
	eachWorld(t, func(t *testing.T, w *aWorld) {
		w.owner.showsName("ACT-R19", true)
		renames := func(from, to string) {
			t.Helper()
			w.in(func(s *store.Store) {
				if _, err := s.DB().Exec("ALTER TABLE " + from + " RENAME TO " + to); err != nil {
					t.Fatalf("the settings, as design §2 has them: %v", err)
				}
			})
		}
		renames("settings", "zz_settings")
		goesBy(t, w, "while the switch can't be read", false, toEveryone, aConfirmation)
		// Whoever has the switch is told that, and not how it might stand.
		if a := w.owner.get(w.owner.root + theBranding); a.status < 500 || strings.Contains(a.body, `role="switch"`) {
			t.Errorf("ACT-R19 the page of a switch that can't be read is answered %d", a.status)
		}
		renames("zz_settings", "settings")
		goesBy(t, w, "once it can be read", true)
	})
}

// TestAPageForVisitorsThatBreaksHasNoName: what a visitor gets where a page can't be made, with the name
// switched off.
func TestAPageForVisitorsThatBreaksHasNoName(t *testing.T) { // ACT-AC41
	t.Parallel()
	for _, file := range []string{"thanks.html", "leave.html", "public_form.html"} {
		r, s := testRouterWith(t, func(d *serverDeps) {
			d.templates = maps.Clone(d.templates)
			d.templates[file] = template.Must(template.New(file).Parse(`{{index .ZzNone 9}}`))
		})
		aForm(t, s, "f1", "Contact")
		aWaitlist(t, s, "w1", "Launch", 1)
		at := map[string]string{"thanks.html": "/f/f1/thanks", "leave.html": leaveLink(t, s, "w1", "p1@example.com"), "public_form.html": "/f/f1/form"}[file]
		page := newVisitor(t, r).get(at)
		if page.status < 500 || page.body == "" {
			t.Fatalf("ACT-AC41 where %s can't be made the visitor is answered %d: %.200s", file, page.status, page.body)
		}
		if anyName.MatchString(page.body) || itsIcon.MatchString(page.body) {
			t.Errorf("ACT-AC41 where %s can't be made the visitor sees the name: %q", file, regexp.MustCompile(`<title>[^<]*`).FindString(page.body))
		}
	}
}

// TestWhereThePlanCanNotBeReadThePagesHaveNoName: what a visitor has open works on, and the switch
// is not moved.
func TestWhereThePlanCanNotBeReadThePagesHaveNoName(t *testing.T) { // ACT-R19, E13
	t.Parallel()
	w, g := worldOnHosted(t)
	form := w.newForm(false)
	plain, _ := w.lands(form)
	gift, _ := w.lands(w.newForm(true))
	press := switchOn(t, "ACT-R19", w.owner.brandingOf()) // which says off
	links := map[string]string{}                          // by when they are looked at, and the page: each is of somebody else
	for _, when := range []string{"before", "while the plan can't be read", "once it can be read"} {
		for _, one := range pagesToLeave {
			links[when+one.name] = w.linkToLeave()
		}
	}
	plans := func(statement string) {
		t.Helper()
		if _, err := g.main.DB().Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	look := func(when string, on bool) {
		t.Helper()
		for where, at := range map[string]string{"the page of thanks": plain, "the page with a freebie": gift, "the ready-made form": "/f/" + form + "/form"} {
			saysItOnce(t, "ACT-R19 "+when+", "+where, w.looks(at, http.StatusOK), on)
		}
		for _, one := range pagesToLeave {
			hasOurMark(t, "ACT-R19 "+when+", "+one.name, one.of(w, links[when+one.name]), on)
		}
	}
	look("before", true)
	plans("ALTER TABLE plans RENAME TO zz_plans")
	look("while the plan can't be read", false)
	if a := w.owner.pressesSwitch(press); a.status < 500 {
		t.Errorf("ACT-R19 a press while the plan can't be read is answered %d", a.status)
	}
	plans("ALTER TABLE zz_plans RENAME TO plans")
	look("once it can be read", true)
	w.owner.namesIt("ACT-R19 a press while the plan can't be read", true)
}

// TestACopyBringsTheSwitchItHas, and one from before there was one leaves it as an install begins.
func TestACopyBringsTheSwitchItHas(t *testing.T) { // ACT-R19, ACT-R18
	t.Parallel()
	for _, on := range []bool{true, false} {
		from := newNaming(t)
		from.v.showsName("ACT-R19", on)
		copied := must(t, from.v.get("/admin/backups/export"), http.StatusOK)
		to := newNaming(t)
		to.v.showsName("ACT-R19", !on)
		if a := to.v.restore([]byte(copied.body)); a.status != http.StatusFound {
			t.Fatalf("the copy is answered %d: %.200s", a.status, a.words)
		}
		to.starts() // the sign-ins ended
		to.v.namesIt("ACT-R19 after a copy was put back", on)
		saysItOnce(t, "ACT-R19 after a copy was put back", to.lands("f1"), on)
	}
	older, err := os.ReadFile(filepath.Join(oldFolder, "v1.3.0-backup-page.db"))
	if err != nil {
		t.Fatal(err)
	}
	n := newNaming(t)
	n.v.showsName("ACT-R19", true)
	if a := n.v.restore(older); a.status != http.StatusFound {
		t.Fatalf("the older copy is answered %d: %.200s", a.status, a.words)
	}
	n.starts()
	n.v.namesIt("ACT-R19 after a copy from before", false)
	aForm(t, n.s, "f9", "Contact")
	saysItOnce(t, "ACT-R19 after a copy from before", n.lands("f9"), false)
}

// TestAnOrganizationPutBackHasTheSwitchOfItsCopy: one where nobody had chosen shows the name again.
func TestAnOrganizationPutBackHasTheSwitchOfItsCopy(t *testing.T) { // ACT-R19, ORG-AC31
	t.Parallel()
	w, g := worldOnHosted(t)
	g.addsForm(g.acme, store.Form{ID: "copied", Name: "Contact"})
	p, backups := g.beside()
	before := g.copies(p, backups) // nobody chose
	w.owner.showsName("ACT-R19", false)
	other, backups := g.beside() // a folder of copies has one here
	off := g.copies(other, backups)
	w.owner.showsName("ACT-R19", true)
	for when, one := range []struct {
		copied string
		on     bool
	}{{off, false}, {before, true}, {off, false}} {
		p.command(t, "org", "restore", g.acme, one.copied)
		g.as(g.ada, g.acme).namesIt("ACT-R19 put back "+[]string{"to off", "to before anybody chose", "to off again"}[when], one.on)
		saysItOnce(t, "ACT-R19 put back", g.oursOf("copied"), one.on)
	}
	g.as(g.ben, g.box2()).namesIt("ORG-AC31 the other organization", true)
}

// TestTheDocumentsSayWhereTheSwitchIs, for whoever has an install: that it is off until they switch it on.
func TestTheDocumentsSayWhereTheSwitchIs(t *testing.T) { // ACT-AC40
	t.Parallel()
	content, err := os.ReadFile("docs/configuration.md")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?s)Made with Formward.{0,400}Settings|Settings.{0,400}Made with Formward`).Match(content) {
		t.Error("ACT-AC40 docs/configuration.md does not say where “Made with Formward” is switched on")
	}
}
