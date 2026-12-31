package main

import (
	"cmp"
	"fmt"
	"go/ast"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// Where "Made with Formward" stands (T44 of phase 4). visitorsPlaces is every place that a visitor sees,
// with the name or without; the guard at the end holds it against the source, so that one that is added
// stands here too. The switch is in made_with_switch_test.go.

// aWorld is an install or an organization of the service, with what its visitors do. Everybody who does
// something is somebody new.
type aWorld struct {
	t      *testing.T
	r      http.Handler
	hosted bool
	box    *postbox.Box
	owner  *visitor
	in     func(do func(s *store.Store)) // its data
	adds   func(form string)
	writes func(subject string) // an email to everyone on the list
	fills  func(form, address string) (v *visitor, to string)
	came   int
	list   string
	top    func(form string) string // whose email a freebie's is
	refuse func(yes bool)           // the mail server says "later" to each email
	goesOn func()                   // what is due again is done
}

func (w *aWorld) next() string {
	w.came++
	return fmt.Sprintf("v%d@example.com", w.came)
}

// newForm is a form nobody filled in, which gives a file or does not.
func (w *aWorld) newForm(gives bool) (id string) {
	w.t.Helper()
	w.came++
	id = fmt.Sprintf("form-%d", w.came)
	w.adds(id)
	if gives {
		w.in(func(s *store.Store) {
			givesFile(w.t, s, id, "list.pdf", priceList)
			if _, err := s.DB().Exec("UPDATE freebies SET subject = ?, body = 'Hello {{name}}' WHERE form_id = ?", theSubject, id); err != nil {
				w.t.Fatal(err)
			}
		})
	}
	return id
}

// lands fills in a form and opens the page after it.
func (w *aWorld) lands(form string) (at string, page answer) {
	w.t.Helper()
	v, to := w.fills(form, w.next())
	if !regexp.MustCompile(`^/f/` + form + `/thanks(/|$)`).MatchString(to) {
		w.t.Fatalf("ACT-AC41 a visitor of %s lands on %q, want the form's own page", form, to)
	}
	return to, must(w.t, v.get(to), http.StatusOK)
}

// looks opens an address as somebody new.
func (w *aWorld) looks(path string, status int) answer {
	w.t.Helper()
	return must(w.t, newVisitor(w.t, w.r).get(path), status)
}

// signsUp joins the list.
func (w *aWorld) signsUp() (who string) {
	w.t.Helper()
	who = w.next()
	if a := writes(w.t, w.r, 900+w.came, "/w/"+w.list, asJSON, "email="+who); a.status != http.StatusOK {
		w.t.Fatalf("the sign-up is answered %d: %s", a.status, a.body)
	}
	return who
}

// worldOfAnInstall is one with a mail server.
func worldOfAnInstall(t *testing.T) *aWorld {
	n := newNaming(t)
	w := &aWorld{t: t, r: n.r, box: n.box, owner: n.v, list: "w1", in: func(do func(*store.Store)) { do(n.s) }}
	w.adds = func(form string) { aForm(t, n.s, form, "Quote request") }
	w.top = func(string) string { return "Quote request" }
	w.fills = func(form, address string) (*visitor, string) {
		v, a := fillsIn(t, n.r, 300+w.came, form, chrome, typedBy("Elif", address).Encode())
		return v, a.to
	}
	w.refuse = func(yes bool) {
		n.mailSays(nil)
		if yes {
			n.mailSays(func(postbox.Mail) string { return "451 try again later" })
		}
	}
	w.goesOn = func() {
		n.sql("UPDATE runs SET not_before = '' WHERE state = 'waits'")
		n.starts() // which looks at once for what is due
		w.r, w.owner = n.r, n.v
	}
	w.sendsAt(n)
	return w
}

// sendsAt has the emails to everyone sent as an install does it, beside its pages.
func (w *aWorld) sendsAt(n *naming) {
	m := &mail.Mailer{Host: n.box.Host, Port: n.box.Port, From: "Boxworks <hello@boxworks.example>", BaseURL: site}
	worker := newWorker(config.Config{BaseURL: site, BroadcastMaxAttempts: 1}, n.s, new(underway.Work), m)
	w.writes = func(subject string) {
		list := cmp.Or(w.list, "many")
		if _, err := n.s.BroadcastToWaitlist(store.Broadcast{ID: "b-" + subject, WaitlistID: list, Subject: subject, Body: "Hello"}, nil); err != nil {
			w.t.Error(err)
			return
		}
		sendsAll(w.t, worker.RunOnce)
	}
}

// sendsAll has the worker go on until it has sent what there is.
func sendsAll(t *testing.T, once func() (int, error)) {
	t.Helper()
	for range 100 {
		n, err := once()
		if err != nil {
			t.Error(err)
			return
		}
		if n == 0 {
			return
		}
	}
	t.Error("the worker still finds something to send after 100 rounds")
}

// worldOnHosted is Acme, whose plan has everything that these need.
func worldOnHosted(t *testing.T) (w *aWorld, g *gifts) {
	g = givesByEmail(t)
	yes := true
	g.allows(plan.Change{OwnName: &yes, Forms: number(100)})
	g.addsWaitlist(g.acme, store.Waitlist{ID: "w1", Name: "Launch", ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
	w = &aWorld{t: t, r: g, hosted: true, box: g.box, owner: g.as(g.ada, g.acme), list: "w1", in: func(do func(*store.Store)) { g.in(g.acme, do) }}
	w.adds = func(form string) { g.addsForm(g.acme, store.Form{ID: form, Name: "Quote request"}) }
	w.top = func(string) string { return acmeName }
	w.fills = func(form, address string) (*visitor, string) { return g.asksOn(form, "Elif", address) }
	w.refuse = func(yes bool) { g.says(map[bool]string{true: "451 try again later"}[yes]) }
	w.goesOn = func() { g.goesOn(time.Hour) }
	w.writes = func(subject string) {
		must(t, sendsLetter(t, w.owner, w.owner.at("/waitlists/w1/broadcast"), url.Values{"subject": {subject}, "body": {"Hello"}}), http.StatusFound)
	}
	return w, g
}

// aVisitorsPlace is somewhere that a visitor sees the name, or would.
type aVisitorsPlace struct {
	name string
	// from is what it is proven for: an address for visitors, a template, or a function that makes an email.
	from []string
	// look has it seen by somebody new, as a page or as an email.
	look func(w *aWorld) (page *answer, email *postbox.Email)
	// never says why it has no name, whatever the switch says. nil is that it goes by the switch.
	never func(w *aWorld) string
	// mark is a page with our mark above it and our name in the tab, and not the line "Made with Formward".
	mark bool
}

func aPageOf(a answer) (*answer, *postbox.Email)          { return &a, nil }
func anEmailOf(e postbox.Email) (*answer, *postbox.Email) { return nil, &e }

// linkToLeave is the link in the emails of somebody new on the list.
func (w *aWorld) linkToLeave() (link string) {
	w.t.Helper()
	who := w.signsUp()
	w.in(func(s *store.Store) { link = leaveLink(w.t, s, w.list, who) })
	return link
}

// pagesToLeave are the pages of such a link, each with how somebody new comes to it.
var pagesToLeave = []struct {
	name string
	of   func(w *aWorld, link string) answer
}{
	{"the page to leave a list", func(w *aWorld, link string) answer { return asksToLeave(w, newVisitor(w.t, w.r), link) }},
	{"the page of who has left", func(w *aWorld, link string) answer { return hasLeftBy(w, newVisitor(w.t, w.r), link) }},
	{"the page of who has left, opened again", func(w *aWorld, link string) answer {
		hasLeftBy(w, newVisitor(w.t, w.r), link)
		page := w.looks(link, http.StatusOK)
		page.says(w.t, hasLeft)
		return page
	}},
	{"the page of who is back on the list", func(w *aWorld, link string) answer {
		v := newVisitor(w.t, w.r)
		page := must(w.t, v.lands(v.press(hasLeftBy(w, v, link), joinAgain, nil)), http.StatusOK)
		page.says(w.t, isBack)
		return page
	}},
}

func asksToLeave(w *aWorld, v *visitor, link string) answer {
	w.t.Helper()
	page := must(w.t, v.get(link), http.StatusOK)
	page.says(w.t, leaveAsks)
	return page
}

func hasLeftBy(w *aWorld, v *visitor, link string) answer {
	w.t.Helper()
	page := must(w.t, v.lands(v.press(asksToLeave(w, v, link), leaveIt, nil)), http.StatusOK)
	page.says(w.t, hasLeft)
	return page
}

// visitorsPlaces is every place in front of a visitor.
func visitorsPlaces() []aVisitorsPlace {
	const theLeave, leaveTemplate = "/w/{waitlistID}/leave/{key}", "templates/leave.html"
	var toLeave []aVisitorsPlace
	for _, one := range pagesToLeave {
		toLeave = append(toLeave, aVisitorsPlace{name: one.name, from: []string{theLeave, leaveTemplate}, mark: true, look: func(w *aWorld) (*answer, *postbox.Email) {
			return aPageOf(one.of(w, w.linkToLeave()))
		}})
	}
	thanksTemplate := "templates/thanks.html"
	return append(toLeave, []aVisitorsPlace{
		{name: "a link to leave that is no more", mark: true, look: func(w *aWorld) (*answer, *postbox.Email) {
			page := w.looks(w.linkToLeave()+"x", http.StatusNotFound)
			page.says(w.t, noLink)
			return aPageOf(page)
		}, never: func(w *aWorld) string {
			if w.hosted {
				return "it says the same as a link of a list that never was, and nobody knows whose that is (ACT-AC43, E40)"
			}
			return ""
		}},
		{name: "the page of thanks", from: []string{"/f/{formID}/thanks", thanksTemplate}, look: func(w *aWorld) (*answer, *postbox.Email) {
			_, page := w.lands(w.newForm(false))
			page.says(w.t, came, closeIt)
			return aPageOf(page)
		}},
		{name: "the page of thanks with a freebie", from: []string{"/f/{formID}/thanks/{key}"}, look: func(w *aWorld) (*answer, *postbox.Email) {
			_, page := w.lands(w.newForm(true))
			page.says(w.t, came, hereItIs, "list.pdf")
			return aPageOf(page)
		}},
		{name: "the page of thanks after thirty days", look: func(w *aWorld) (*answer, *postbox.Email) {
			form := w.newForm(true)
			at, _ := w.lands(form)
			w.in(func(s *store.Store) {
				if _, err := s.DB().Exec("UPDATE gifts SET until = '2020-01-01 00:00:00' WHERE form_id = ?", form); err != nil {
					w.t.Fatal(err)
				}
			})
			page := newVisitor(w.t, w.r).get(at)
			page.saysNone(w.t, "ACT-R16", "list.pdf")
			return aPageOf(page)
		}},
		{name: "the page of thanks whose freebie was removed", look: func(w *aWorld) (*answer, *postbox.Email) {
			form := w.newForm(true)
			at, _ := w.lands(form)
			w.in(func(s *store.Store) {
				if err := s.RemoveFreebie(form); err != nil {
					w.t.Fatal(err)
				}
			})
			page := newVisitor(w.t, w.r).get(at)
			page.saysNone(w.t, "ACT-R16", "list.pdf")
			return aPageOf(page)
		}},
		{name: "the ready-made form", from: []string{"/f/{formID}/form", "templates/public_form.html"}, look: func(w *aWorld) (*answer, *postbox.Email) {
			page := w.looks("/f/"+w.newForm(false)+"/form", http.StatusOK)
			if page.formTo("/f/") == nil && !strings.Contains(page.body, "<form") {
				w.t.Fatalf("the ready-made form has no form: %.300s", page.words)
			}
			return aPageOf(page)
		}},
		{name: "a ready-made form that is closed", look: func(w *aWorld) (*answer, *postbox.Email) {
			page := w.looks("/f/never-was/form", http.StatusNotFound)
			page.says(w.t, "This form is closed")
			return aPageOf(page)
		}, never: func(w *aWorld) string {
			if w.hosted {
				return "nobody knows whose form it was, and its owner may have switched the name off"
			}
			return ""
		}},
		{name: "the email of a freebie", from: []string{"internal/letter/letter.go ForFreebie"}, look: func(w *aWorld) (*answer, *postbox.Email) {
			who := w.next()
			form := w.newForm(true)
			w.fills(form, who)
			e := mailTo(w.t, w.box, who, 1)
			e.Says(w.t, "Hello Elif", "Download list.pdf")
			if top := topOf(e); top != w.top(form) {
				w.t.Errorf("E71, email.freebie.nobrand at the top of the email of a freebie stands %q, want %q", top, w.top(form))
			}
			return anEmailOf(e)
		}},
		{name: `the page of "See the email"`, look: func(w *aWorld) (*answer, *postbox.Email) {
			return aPageOf(must(w.t, w.owner.get(w.owner.root+"/admin/forms/"+w.newForm(true)+"/freebie/email"), http.StatusOK))
		}},
		{name: aConfirmation, from: []string{"internal/letter/letter.go ForWaitlist"}, look: func(w *aWorld) (*answer, *postbox.Email) {
			e := mailTo(w.t, w.box, w.signsUp(), 1)
			e.Says(w.t, "You are in", "You get this because you joined Launch", leaveIt)
			return anEmailOf(e)
		}},
		{name: toEveryone, look: func(w *aWorld) (*answer, *postbox.Email) {
			who := w.signsUp()
			mailTo(w.t, w.box, who, 1)
			w.writes(fmt.Sprint("News-", w.came))
			e := mailTo(w.t, w.box, who, 2)
			e.Says(w.t, "News-", "You get this because you joined Launch", leaveIt)
			return anEmailOf(e)
		}},
		{name: "the old page of thanks", from: []string{"/success", "templates/success.html"}, look: func(w *aWorld) (*answer, *postbox.Email) {
			page := w.looks("/success", http.StatusOK)
			page.says(w.t, came)
			return aPageOf(page)
		}, never: func(*aWorld) string { return "it knows no form" }},
		{name: "a message that is not taken", from: []string{"/f/{formID}", "templates/form_gone.html"}, look: func(w *aWorld) (*answer, *postbox.Email) {
			w.came++
			return aPageOf(must(w.t, writes(w.t, w.r, 900+w.came, "/f/never-was", chrome, "message=hello"), http.StatusNotFound))
		}, never: func(*aWorld) string { return "it is none of R19's places, and names nobody" }},
		{name: "a sign-up that is not taken", from: []string{"/w/{waitlistID}"}, look: func(w *aWorld) (*answer, *postbox.Email) {
			w.came++
			return aPageOf(must(w.t, writes(w.t, w.r, 900+w.came, "/w/never-was", chrome, "email=a@example.com"), http.StatusNotFound))
		}, never: func(*aWorld) string { return "it is none of R19's places, and names nobody" }},
	}...)
}

// says is saysAll for a page of a visitor, whose words no name stands between.
func (a answer) says(t *testing.T, all ...string) {
	t.Helper()
	for _, one := range all {
		if !strings.Contains(a.words, one) {
			t.Errorf("%s does not say %q: %.300s", a.path, one, a.words)
		}
	}
}

// These two are the places of the emails to a waitlist, which wait for its postal address.
const (
	toEveryone    = "an email to everyone on a list"
	aConfirmation = "the confirmation of a sign-up"
)

// goesBy looks at every place there is, with the switch as it stands, but for those that are named.
func goesBy(t *testing.T, w *aWorld, when string, on bool, but ...string) {
	t.Helper()
	for _, place := range visitorsPlaces() {
		if slices.Contains(but, place.name) {
			continue
		}
		item, on := fmt.Sprintf("ACT-AC41 %s, %s:", when, place.name), on
		if place.never != nil && place.never(w) != "" {
			on = false
		}
		switch page, email := place.look(w); {
		case place.mark:
			hasOurMark(t, item, *page, on)
		case page != nil:
			saysItOnce(t, item, *page, on)
		default:
			writesItOnce(t, item, *email, on)
		}
	}
}

// TestTheNameStandsOnceInEveryPlaceOrInNone, on an install and for an organization, as the switch says
// and as its plan has it.
func TestTheNameStandsOnceInEveryPlaceOrInNone(t *testing.T) { // ACT-AC41, ACT-R19, public.thanks.nobrand, public.form.nobrand, email.freebie.nobrand
	t.Parallel()
	t.Run("on an install", func(t *testing.T) {
		t.Parallel()
		w := worldOfAnInstall(t)
		goesBy(t, w, "an install where nobody chose", false)
		w.owner.showsName("ACT-AC41", true)
		goesBy(t, w, "an install, switched on", true)
		w.owner.showsName("ACT-AC41", false)
		goesBy(t, w, "an install, switched off", false)
	})
	t.Run("on hosted", func(t *testing.T) {
		t.Parallel()
		w, g := worldOnHosted(t)
		no := false
		goesBy(t, w, "an organization where nobody chose", true)
		w.owner.showsName("ACT-AC41", false)
		goesBy(t, w, "an organization, switched off", false)
		g.allows(plan.Change{OwnName: &no})
		goesBy(t, w, "an organization, switched off, without it in the plan", true)
	})
}

// TestTheOwnersOwnWordsStay: the switch is about our line, and not about the word.
func TestTheOwnersOwnWordsStay(t *testing.T) { // ACT-AC41
	t.Parallel()
	const form, list, subject = "Friends of Formward", "The Formward club", "Your Formward guide"
	for _, on := range []bool{false, true} {
		t.Run(fmt.Sprint("switched on ", on), func(t *testing.T) {
			t.Parallel()
			w := worldOfAnInstall(t)
			w.owner.showsName("ACT-AC41", on)
			w.in(func(s *store.Store) {
				aForm(t, s, "ours", form)
				givesFile(t, s, "ours", "formward.pdf", priceList)
				for _, one := range []string{"UPDATE freebies SET subject = '" + subject + "', body = 'Made with Formward and love' WHERE form_id = 'ours'",
					"UPDATE waitlists SET name = '" + list + "', confirm_subject = '" + subject + "', confirm_body = 'We are made with Formward.' WHERE id = 'w1'"} {
					if _, err := s.DB().Exec(one); err != nil {
						t.Fatal(err)
					}
				}
			})
			_, page := w.lands("ours")
			saysItOnce(t, "ACT-AC41 a freebie of such a name", page, on, "formward.pdf")
			who := w.next()
			w.fills("ours", who)
			writesItOnce(t, "ACT-AC41 an email of such a form", mailTo(t, w.box, who, 1), on, form, subject, "Made with Formward and love", "formward.pdf")
			writesItOnce(t, "ACT-AC41 an email of such a list", mailTo(t, w.box, w.signsUp(), 1), on, list, subject, "We are made with Formward.")
		})
	}
}

// TestTheNameLeadsToOnePlace: our public site, in a new tab, the same from every page, form and
// organization, with nothing in it and nothing sent along that says from where.
func TestTheNameLeadsToOnePlace(t *testing.T) { // ACT-R19, E73
	t.Parallel()
	install := worldOfAnInstall(t)
	install.owner.showsName("ACT-R19", true)
	hosted, g := worldOnHosted(t)
	g.addsForm(g.box2(), store.Form{ID: "theirs", Name: "Contact"})
	leads := map[string][]string{}
	looksAt := func(where string, page answer) {
		t.Helper()
		var found []element
		for _, piece := range strings.Split(page.body, "<a ")[1:] {
			piece, _, _ = strings.Cut("<a "+piece, "</a>")
			if els, says := readHTML(piece); anyName.MatchString(says) || anyName.MatchString(els[0].attr("href")) {
				found = append(found, els[0])
			}
		}
		if len(found) != 1 {
			t.Errorf("E73 %s has %d links with the name, want one", where, len(found))
			return
		}
		one := found[0]
		leads[one.attr("href")] = append(leads[one.attr("href")], where)
		if one.attr("target") != "_blank" {
			t.Errorf("ACT-R19 on %s it opens in %q, want a new tab", where, one.attr("target"))
		}
		if !slices.Contains(strings.Fields(one.attr("rel")), "noreferrer") {
			t.Errorf("ACT-R19 on %s the site is told where they came from: rel is %q", where, one.attr("rel"))
		}
	}
	for name, w := range map[string]*aWorld{"an install": install, "an organization": hosted} {
		form := w.newForm(false)
		_, page := w.lands(form)
		looksAt("the page of thanks of "+name, page)
		_, page = w.lands(w.newForm(true))
		looksAt("the page of thanks with a freebie of "+name, page)
		looksAt("the ready-made form of "+name, w.looks("/f/"+form+"/form", http.StatusOK))
	}
	looksAt("the page of thanks of another organization", g.oursOf("theirs"))
	if len(leads) != 1 {
		t.Errorf("E73 the name leads to %d places, want one: %v", len(leads), leads)
	}
	for to := range leads {
		if at, err := url.Parse(to); err != nil || at.Scheme != "https" || at.Host == "" || at.User != nil || at.RawQuery != "" || at.Fragment != "" || at.ForceQuery {
			t.Errorf("ACT-R19 the name leads to %q, want an https address with nothing behind it", to)
		}
		if own, _ := url.Parse(site); strings.Contains(to, own.Host) || strings.Contains(to, g.acme) {
			t.Errorf("E73 the name leads to %q, which is the install's or an organization's own", to)
		}
	}
}

// TestAnEmailToAVisitorComesFromItsOrganization: the sender that a mail program shows has the organization's
// name where ours is off, at the service's address. The sender of an install is its owner's own setting.
func TestAnEmailToAVisitorComesFromItsOrganization(t *testing.T) { // ACT-AC41, E71
	t.Parallel()
	w, g := worldOnHosted(t)
	w.owner.showsName("ACT-AC41", false)
	for _, place := range visitorsPlaces() {
		if _, e := place.look(w); e != nil && (e.From.Name != acmeName || e.From.Address != "hello@forms.example") {
			t.Errorf("ACT-AC41 %s comes from %q at %s, want %q at the service's address", place.name, e.From.Name, e.From.Address, acmeName)
		}
	}
	// Those to its own people come from the service.
	form := w.newForm(false)
	w.in(func(s *store.Store) {
		if _, err := s.AddStep(store.Step{FormID: form, Kind: store.StepEmail, On: true, Target: g.ada.Username}); err != nil {
			t.Fatal(err)
		}
	})
	w.fills(form, w.next())
	if e := mailTo(t, w.box, g.ada.Username, 1); e.From.Name != "Formward" {
		t.Errorf("ACT-AC41 an email to the owner comes from %q", e.From.Name)
	}
	install := worldOfAnInstall(t)
	if e := mailTo(t, install.box, install.signsUp(), 1); e.From.Name != "Boxworks" {
		t.Errorf("ACT-AC41 an email of an install comes from %q, want what its owner set", e.From.Name)
	}
}

// TestOurOwnPeopleKeepTheName: what the switch says is for visitors. Emails to the people of an
// organization and the pages behind the sign-in have the name as before.
func TestOurOwnPeopleKeepTheName(t *testing.T) { // ACT-AC41
	t.Parallel()
	check := func(t *testing.T, w *aWorld, toOwner string) {
		t.Helper()
		var before []string
		for _, on := range []bool{true, false} {
			w.owner.showsName("ACT-AC41", on)
			form := w.newForm(false)
			w.in(func(s *store.Store) {
				if _, err := s.AddStep(store.Step{FormID: form, Kind: store.StepEmail, On: true, Target: toOwner}); err != nil {
					t.Fatal(err)
				}
			})
			w.fills(form, w.next())
			e := mailTo(t, w.box, toOwner, len(before)+1)
			before = append(before, topOf(e))
			for _, path := range []string{"", "/forms", "/forms/" + form, "/tokens"} {
				page := w.owner.at(path)
				if title := page.body[strings.Index(page.body, "<title>"):strings.Index(page.body, "</title>")]; !strings.Contains(title, "Formward") || !itsIcon.MatchString(page.body) || !strings.Contains(page.body, `class="brand"`) {
					t.Errorf("ACT-AC41 switched on: %v, the page %s lost the name", on, page.path)
				}
			}
			if page := newVisitor(t, w.r).get("/admin/login"); !strings.Contains(page.words, "Formward") {
				t.Errorf("ACT-AC41 switched on: %v, the page to sign in lost the name", on)
			}
		}
		if before[0] != "Formward" || before[1] != before[0] {
			t.Errorf("ACT-AC41 at the top of an email to the owner stands %q switched on and %q switched off, want Formward", before[0], before[1])
		}
	}
	t.Run("on an install", func(t *testing.T) {
		t.Parallel()
		check(t, worldOfAnInstall(t), "owner@people.example")
	})
	t.Run("on hosted", func(t *testing.T) {
		t.Parallel()
		w, g := worldOnHosted(t)
		check(t, w, g.ada.Username)
	})
}

// ---- the guard ----

// ownPeoples are the functions that make an email to somebody of ours, which keeps the name.
var ownPeoples = map[string]string{
	"internal/handler/digest.go letter":       "the daily summary, to whoever runs an install",
	"internal/mail/new_message.go newMessage": "a new message, to whoever has the form",
	"internal/hosted/letters.go written":      "of the service itself, to its people",
}

// otherAddresses are those for visitors that are no page with a name, each with why.
var otherAddresses = map[string]string{
	"/f/{formID}/thanks/{key}/file": "the file itself",
	"/embed.js":                     "a script, which shows nothing itself",
}

// ownPeoplesPages are the pages without the menu that are for our own people, who see the name whatever
// the switch says. Every other page without the menu is one for visitors.
var ownPeoplesPages = map[string]string{
	"templates/login.html":             "whoever signs in",
	"templates/oauth_consent.html":     "whoever is signed in, and connects a client",
	"templates/service_approve.html":   "whoever runs the service, and lets an agent help with it",
	"templates/service_delete.html":    "whoever runs the service, and says whether something is deleted",
	"templates/404.html":               "an address that nobody gave out: a visitor's link has its own page",
	"templates/500.html":               "the pages behind the sign-in; a visitor's says it without the name (TestAPageForVisitorsThatBreaksHasNoName)",
	"templates/signup.html":            "whoever opens an account of the service",
	"templates/forgot.html":            "whoever has an account of the service",
	"templates/reset.html":             "whoever has an account of the service",
	"templates/account_state.html":     "whoever has an account of the service",
	"templates/organization_name.html": "whoever has an account of the service",
	"templates/invite.html":            "whoever is invited to an organization",
	"templates/terms.html":             "whoever has an account of the service",
	"templates/web_home.html":          "whoever reads our own website",
	"templates/web_selfhost.html":      "whoever reads our own website",
	"templates/web_pricing.html":       "whoever reads our own website",
	"templates/web_legal.html":         "whoever reads our own website",
	"templates/web_dontcount.html":     "whoever reads our own website",
}

var (
	beginsAPage = regexp.MustCompile(`(?i)\{\{-?\s*template\s+"(?:bare|web)-start"|<html\b`) // it begins a page, below no menu
	noIcon      = regexp.MustCompile(`\{\{-?\s*template\s+"bare-start"\s[^}]*"NoIcon"\s+true`)
	itsMark     = regexp.MustCompile(`"Brand"`)
	asksPart    = regexp.MustCompile(`\{\{-?\s*template\s+"made-with"[\s}]`)
)

// forVisitorsIn are the addresses for visitors that a file registers, by what stands there.
func forVisitorsIn(f *ast.File, constants map[string]string) (all []string) {
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		to, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		open, ok := to.X.(*ast.CallExpr)
		if !ok || len(open.Args) != 2 {
			return true
		}
		if why, ok := open.Args[1].(*ast.Ident); !ok || why.Name != "forVisitors" {
			return true
		}
		if name, ok := call.Args[0].(*ast.Ident); ok {
			all = append(all, constants[name.Name])
			if constants[name.Name] == "" {
				all = append(all, "the address "+name.Name)
			}
		} else {
			all = append(all, astcheck.Strings(call.Args[0])...)
		}
		return true
	})
	return all
}

// makesAnEmail are the functions of a file that make an email, each a letter.Letter with something in it.
func makesAnEmail(f *ast.File) (all []string) {
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		makes := false
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if lit, ok := n.(*ast.CompositeLit); ok && len(lit.Elts) > 0 {
				switch of := lit.Type.(type) {
				case *ast.SelectorExpr:
					x, _ := of.X.(*ast.Ident)
					makes = makes || x != nil && x.Name == "letter" && of.Sel.Name == "Letter"
				case *ast.Ident:
					makes = makes || of.Name == "Letter" && f.Name.Name == "letter"
				}
			}
			return true
		})
		if makes {
			all = append(all, fn.Name.Name)
		}
	}
	return all
}

// TestEveryPlaceForVisitorsAsksTheOnePart: an address, a page or an email for visitors that is added stands
// among visitorsPlaces, where it is looked at with the name and without. A page without the menu is one for
// visitors unless it stands among ownPeoplesPages. Each has the name from the part "made-with" alone, or is
// drawn with our mark.
func TestEveryPlaceForVisitorsAsksTheOnePart(t *testing.T) { // ACT-AC41
	t.Parallel()
	// The guard sees what is added.
	added := astcheck.File(t, `package p
		func f() { handler.Open(r.With(x...), forVisitors).Get("/f/{formID}/new", page); handler.Open(r, forVisitors).Handle(known, page); handler.Open(r, signingIn).Get("/admin/login", page) }`)
	if got := forVisitorsIn(added, map[string]string{"known": "/w/known"}); !slices.Equal(got, []string{"/f/{formID}/new", "/w/known"}) {
		t.Fatalf("the addresses for visitors in the source of a try are %q", got)
	}
	if got := makesAnEmail(astcheck.File(t, `package p
		func reminder() { l := letter.Letter{Brand: name}; send(l) }
		func none() letter.Letter { return letter.Letter{} }`)); !slices.Equal(got, []string{"reminder"}) {
		t.Fatalf("the makers of an email in the source of a try are %q", got)
	}
	if !noIcon.MatchString(`{{- template "bare-start" (dict "Title" $title "AssetVer" .AssetVer "NoIcon" true "Look" .Look)}}`) || noIcon.MatchString(`{{template "bare-start" (dict "Title" "Sign in" "Brand" true)}}`) ||
		!asksPart.MatchString(`{{template "made-with" .}}`) || asksPart.MatchString(`{{template "made-without" .}}`) {
		t.Fatal("a page for visitors, or one that asks the part, is not known")
	}
	for source, is := range map[string]bool{`{{template "bare-start" (dict "Title" "New — Formward" "Brand" true)}}`: true, `{{- template "bare-start" .}}`: true, `{{template "web-start" .}}`: true, `<!doctype html><HTML lang="en">`: true, `{{define "content"}}<p>Formward</p>{{end}}`: false} {
		if beginsAPage.MatchString(source) != is {
			t.Fatalf("%s is a page without the menu: %v, want %v", source, !is, is)
		}
	}

	proven, named, marked := map[string]bool{}, map[string]bool{}, map[string]bool{} // named are those that can have the line, and marked the mark
	for _, place := range visitorsPlaces() {
		for _, one := range place.from {
			proven[one] = true
			named[one] = place.never == nil && !place.mark
			marked[one] = marked[one] || place.mark
		}
	}
	found := map[string]bool{}
	is := func(what, one string, other map[string]string) {
		t.Helper()
		found[one] = true
		if !proven[one] && other[one] == "" {
			t.Errorf("ACT-AC41 %s is %s for visitors that no place of visitorsPlaces is: have it ask the part \"made-with\", and add it there", one, what)
		}
	}
	files := everyFile(t)
	constants := map[string]string{}
	for path, f := range files {
		if !strings.Contains(path, "/") {
			maps.Copy(constants, stringsNamed(f))
		}
	}
	for path, f := range files {
		for _, address := range forVisitorsIn(f, constants) {
			is("an address", address, otherAddresses)
		}
		for _, name := range makesAnEmail(f) {
			is("an email", path+" "+name, ownPeoples)
		}
	}
	names, err := fs.Glob(templateFS, "templates/*.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		source, err := fs.ReadFile(templateFS, name)
		if err != nil {
			t.Fatal(err)
		}
		text := aComment.ReplaceAllString(string(source), "")
		shared := name == "templates/base.html" || name == "templates/parts.html" // which others are made of
		if shared || ownPeoplesPages[name] != "" || !beginsAPage.MatchString(text) {
			found[name] = !shared && beginsAPage.MatchString(text)
			if asksPart.MatchString(text) && !strings.Contains(text, `define "made-with"`) {
				t.Errorf("ACT-AC41 %s has the name of a visitor's page, and is none", name)
			}
			continue
		}
		is("a page", name, nil)
		if !noIcon.MatchString(text) {
			t.Errorf("ACT-AC41 %s, a page for visitors, has our icon in the tab", name)
		}
		if named[name] != asksPart.MatchString(text) {
			t.Errorf("ACT-AC41 %s asks the part \"made-with\": %v, want %v", name, !named[name], named[name])
		}
		if !marked[name] && itsMark.MatchString(text) {
			t.Errorf("ACT-AC41 %s has our mark, and no place of visitorsPlaces looks for it", name)
		}
		if !marked[name] && anyName.MatchString(regexp.MustCompile(`(?s)\{\{/\*.*?\*/\}\}`).ReplaceAllString(text, "")) {
			t.Errorf("ACT-AC41 %s has the name written in it, beside the one part", name)
		}
	}
	for _, all := range []map[string]string{otherAddresses, ownPeoplesPages, ownPeoples} {
		for one, why := range all {
			if !found[one] && one != "/embed.js" { // which comes with the ready-made form
				t.Errorf("%s is there no more: take it off the list (%s)", one, why)
			}
		}
	}
	for one := range proven {
		if !found[one] {
			t.Errorf("ACT-AC41 there is no %s, which a place of visitorsPlaces is for", one)
		}
	}
}

// stringsNamed are the constants of a file that are a text, by their names.
func stringsNamed(f *ast.File) map[string]string {
	all := map[string]string{}
	ast.Inspect(f, func(n ast.Node) bool {
		if spec, ok := n.(*ast.ValueSpec); ok && len(spec.Names) == len(spec.Values) {
			for i, name := range spec.Names {
				if texts := astcheck.Strings(spec.Values[i]); len(texts) == 1 {
					all[name.Name] = texts[0]
				}
			}
		}
		return true
	})
	return all
}
