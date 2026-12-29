package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/savedform"
)

// What a page and the log say of an address that said yes, or did not (T17 of phase 2).

// promised is a form that writes to somebody, and how it came that messages of it wait or are
// held: old ones, then maybe a yes, then new ones.
type promised struct {
	*writesTo
	v        *visitor
	form     string
	old, new int
	putIn    int
}

// ofThePromises are the cases of what a page may say of emails that are sent later: only an
// email that does go out, to a member or to who said yes before the oldest message it speaks of.
var ofThePromises = map[string]struct {
	to       string
	yes      bool
	old, new int // so many before the yes, and after it
	want     bool
}{
	"a stranger":                         {stranger, false, 0, 2, false},
	"an address no email goes to":        {"sales@lind", false, 0, 2, false},
	"a yes after the oldest message":     {stranger, true, 1, 1, false},
	"a yes after all of them":            {stranger, true, 2, 0, false},
	"a yes before all of them":           {stranger, true, 0, 2, true},
	"a member, whom nobody has to ask":   {"mia@people.example", false, 0, 2, true},
	"a member, with a name and capitals": {"Mia Berg <MIA@people.example>", false, 1, 1, true},
}

// newPromised is the form of such a case, with the messages put in by put, an hour apart. The
// time is the middle of a month, so that all of it is in one.
func newPromised(t *testing.T, to string, yes bool, old, new int, put func(p *promised, id string)) *promised {
	t.Helper()
	w := newWritesTo(t)
	now := w.now().UTC()
	w.clock.Store(time.Date(now.Year(), now.Month()+1, 15, 12, 0, 0, 0, time.UTC).UnixNano())
	p := &promised{writesTo: w, v: w.as(w.ada, w.acme), form: w.form(w.acme, "zz-mails"), old: old, new: new}
	w.saves(p.v, p.form, to)
	several := func(n int) {
		for range n {
			p.putIn++
			put(p, fmt.Sprintf("zz-%d", p.putIn))
			w.later(time.Hour)
		}
	}
	several(old)
	if yes {
		w.saysYes(w.link(stranger, 1))
		w.later(time.Hour)
	}
	several(new)
	return p
}

// waits has a message come that finds no room.
func (p *promised) waits(id string) {
	p.t.Helper()
	at := p.now()
	p.in(p.acme, func(s *store.Store) {
		if _, err := s.TakeSubmission(store.Submission{ID: id, FormID: p.form, CreatedAt: at, RawData: `{"name":"qq-wanda"}`}, store.Allow(at, 0, 0, 14)); err != nil {
			p.t.Fatal(err)
		}
	})
}

// holds has a message come that looks like spam.
func (p *promised) holds(id string) {
	p.t.Helper()
	at := p.now()
	p.in(p.acme, func(s *store.Store) {
		out, err := s.TakeHeldSubmission(store.Submission{ID: id, FormID: p.form, CreatedAt: at, Data: map[string]string{"message": id}}, 7, 5, nil, store.Allow(at, 0, 9, 14))
		if err != nil || out != store.Held {
			p.t.Fatalf("%s is %q: %v", id, out, err)
		}
	})
}

// TestNoEmailIsPromisedThatDoesNotGo, over messages that wait, and once they are let in.
func TestNoEmailIsPromisedThatDoesNotGo(t *testing.T) { // ORG-AC36, ORG-R16
	t.Parallel()
	for what, c := range ofThePromises {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			p := newPromised(t, c.to, c.yes, c.old, c.new, (*promised).waits)
			box := notice(t, p.v.at("/forms/"+p.form), waitFor(2, "message"))
			if says := strings.Contains(box.words, "the emails you missed are sent"); says != c.want {
				t.Errorf("ORG-R16 the box over waiting messages promises the emails: %v, want %v: %q", says, c.want, box.words)
			}
			p.letsIn(2)
			page := p.v.at("/forms/" + p.form)
			if is := movedOn(page); is != "2 messages moved to your inbox." {
				t.Fatalf("ORG-AC20 once they are let in the page says %q", is)
			}
			if says := strings.Contains(page.reads(), missed); says != c.want {
				t.Errorf("ORG-R16 the page says that the missed emails go out: %v, want %v", says, c.want)
			}
		})
	}
}

// TestEachPromiseIsOfTheMessagesItSpeaksOf: the older one was let in and told of; of what comes
// in after it, all came after the yes.
func TestEachPromiseIsOfTheMessagesItSpeaksOf(t *testing.T) { // ORG-AC36, ORG-R16
	t.Parallel()
	p := newPromised(t, stranger, true, 1, 2, (*promised).waits)
	form := "/forms/" + p.form
	says := func(when string, moved, box, email string) {
		t.Helper()
		page := p.v.at(form)
		if is := movedOn(page); is != moved {
			t.Errorf("ORG-AC20 %s the page says %q, want %q", when, is, moved)
		}
		if has := strings.Contains(page.reads(), "on its way") || strings.Contains(page.reads(), missed); has != (email != "") || !strings.Contains(page.reads(), email) {
			t.Errorf("ORG-R16 %s the page says %q, want of the emails %q", when, notices(page), email)
		}
		if has := strings.Contains(page.reads(), "are sent."); has != (box != "") {
			t.Errorf("ORG-R16 %s the box over what waits promises the emails: %v, want %v: %q", when, has, box != "", notices(page))
		}
	}
	says("while all three wait", "", "", "")
	p.letsIn(1)
	says("once the one from before the yes is in", "1 message moved to your inbox.", "the two", "")
	p.later(time.Hour)
	p.letsIn(2)
	says("once the two from after it are in", "2 messages moved to your inbox.", "", missed)
}

// TestWhatCantBeReadPromisesNoEmail: each question that the page of a form with waiting messages
// asks is refused in its turn. No email is promised that does not go, and where one is not
// promised that does, the page says that something is missing.
func TestWhatCantBeReadPromisesNoEmail(t *testing.T) { // ORG-AC36, ORG-R16, E15
	t.Parallel()
	for what, goes := range map[string]bool{"a yes before all of them": true, "a yes after the oldest message": false} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := ofThePromises[what]
			p := newPromised(t, c.to, c.yes, c.old, c.new, (*promised).waits)
			p.settled()
			p.in(p.acme, func(s *store.Store) {
				var a answer
				ask := func() { a = p.v.get(p.v.root + "/admin/forms/" + p.form) }
				says := func() bool { return strings.Contains(a.words, "the emails you missed are sent") }
				if ask(); says() != goes {
					t.Fatalf("ORG-R16 with nothing refused the emails are promised: %v, want %v", !goes, goes)
				}
				ownRefused := 0
				dbfail.Watch(t, s.DB()).Each(t, ask, func(refused string) {
					ownRefused++
					if says() && !goes || !says() && goes && a.status == http.StatusOK && !strings.Contains(a.words, notAll) {
						t.Errorf("E15 %s the page promises the emails: %v, and doesn't say that something is missing: %q", refused, says(), mainOf(a).words)
					}
				})
				if ownRefused < 5 {
					t.Errorf("%d questions were refused, so this tests little", ownRefused)
				}
				if goes {
					return
				}
				dbfail.Watch(t, p.main.DB()).Each(t, ask, func(refused string) {
					if says() {
						t.Errorf("E15 of the main database, %s the page promises emails that don't go", refused)
					}
				})
			})
		})
	}
}

// TestNotSpamPromisesNoEmailThatDoesNotGo: beside the button, after it, for several at once, and
// where some of them find no room.
func TestNotSpamPromisesNoEmailThatDoesNotGo(t *testing.T) { // ORG-AC36, ORG-R16, GRD-D18
	t.Parallel()
	const chat = "http://hook.example/x"
	picked := func(p *promised, ids ...string) string {
		return notices(p.v.sendsTo("/quarantine/picked", url.Values{"do": {"restore"}, "ids": ids}))
	}
	for what, c := range ofThePromises {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			for how, press := range map[string]func(p *promised) string{
				"several": func(p *promised) string { return picked(p, "zz-1", "zz-2") },
				"several, with room for the oldest alone": func(p *promised) string {
					p.in(p.acme, func(s *store.Store) { p.allows(plan.Change{Messages: number(tallyNow(p.t, s) + 1)}) })
					return picked(p, "zz-1", "zz-2")
				},
			} {
				p := newPromised(t, c.to, c.yes, c.old, c.new, (*promised).holds)
				says := press(p)
				// With room for one, it speaks of that one: the oldest, so the answer is the same.
				if got := onItsWay.MatchString(says); got != c.want {
					t.Errorf("ORG-R16 after \"Not spam\" for %s it says %q; want an email promised: %v", how, says, c.want)
				}
				p.settled()
				if went := p.told("zz-1"); (went > 0) != c.want {
					t.Errorf("ORG-AC36 %s: %d emails of the oldest go out, want one: %v", how, went, c.want)
				}
			}
			p := newPromised(t, c.to, c.yes, c.old, c.new, (*promised).holds)
			for id, late := range map[string]bool{"zz-1": c.old == 0, "zz-2": c.old < 2} {
				want := c.want || c.yes && late // of this one alone
				panel := heldPanel(t, p.v.at("/quarantine?sel="+id))
				if got := strings.Contains(panel.words, "notification"); got != want {
					t.Errorf("ORG-R16 beside \"Not spam\" of %s an email is promised: %v, want %v: %q", id, got, want, panel.words)
				}
				if says := notices(p.v.sendsTo("/quarantine/"+id+"/restore", nil)); onItsWay.MatchString(says) != want {
					t.Errorf("ORG-R16 after \"Not spam\" of %s it says %q; want an email promised: %v", id, says, want)
				}
			}
		})
	}
	// The chat is told of each, whatever is so of the email.
	t.Run("a stranger, and a chat", func(t *testing.T) {
		t.Parallel()
		p := newPromised(t, stranger, false, 0, 2, (*promised).holds)
		p.in(p.acme, func(s *store.Store) {
			f, err := s.GetForm(p.form)
			if err == nil {
				f.WebhookURL, f.WebhookFormat = chat, "slack"
				err = savedform.Save(s, f)
			}
			if err != nil {
				t.Fatal(err)
			}
		})
		if panel := heldPanel(t, p.v.at("/quarantine?sel=zz-1")); !strings.Contains(panel.words, "notification") {
			t.Errorf("GRD-D18 the chat is told, and the panel does not say so: %q", panel.words)
		}
		if says := picked(p, "zz-1", "zz-2"); !onItsWay.MatchString(says) {
			t.Errorf("GRD-D18 the chat is told, and it says %q", says)
		}
		p.settled()
		if n := p.told("zz-1"); n != 0 || !strings.Contains(p.said(), "zz-1") {
			t.Errorf("ORG-AC36 %d emails went to a stranger, and the chat was told %q", n, p.said())
		}
	})
}

// TestNoLineNamesWhoALinkWasFor: not the one that says why it was not sent.
func TestNoLineNamesWhoALinkWasFor(t *testing.T) { // ORG-AC34
	if !ownprocess.Is(t) {
		return
	}
	said := ownprocess.LogOf(t)
	w := newWritesTo(t)
	w.mails.Close()
	w.deaf = true
	ada := w.as(w.ada, w.acme)
	form := w.form(w.acme, "quotes")
	w.saves(ada, form, stranger)
	if !strings.Contains(said.String(), "was not sent") {
		t.Fatalf("nothing says that no link went: %.500q", said)
	}
	name, _, _ := strings.Cut(stranger, "@")
	if strings.Contains(said.String(), name) {
		t.Errorf("ORG-AC34 the log names who a link was for: %.800q", said)
	}
}
