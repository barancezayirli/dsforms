package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A button of an invite and of a new organization that is pressed twice does what one press
// does and shows what one press shows (T9 of phase 2, M6). A browser that sends a form again
// drops the first answer, but keeps the cookies it brought, if it came at all.

// twin is a tab of the same browser as it is now: what it is sent later, the other doesn't have.
func (v *visitor) twin() *visitor {
	v.t.Helper()
	other := newVisitor(v.t, v.r)
	other.root = v.root
	for _, c := range v.jar.Cookies(&url.URL{Scheme: "https", Host: "example.com", Path: "/"}) {
		other.hold(c.Name, c.Value)
	}
	return other
}

// takes gives the browser the cookies of an answer that another tab of it got.
func (v *visitor) takes(a answer) {
	v.jar.SetCookies(&url.URL{Scheme: "https", Host: "example.com", Path: "/"}, a.cookies)
}

// aButton is one that somebody presses, before anybody has.
type aButton struct {
	begins func(h *hosted) (v *visitor, page answer) // the browser, and the page with the button
	words  string
	types  typing
	leads  func(h *hosted) string                                           // where one press leads the browser
	shows  func(t *testing.T, h *hosted, when string, v *visitor, a answer) // once it is there
	is     func(t *testing.T, h *hosted)                                    // what is kept after it, however often it was pressed
}

// inAcme fails unless a page is one of Acme, to somebody who is signed in.
func inAcme(who string) func(t *testing.T, h *hosted, when string, v *visitor, a answer) {
	return func(t *testing.T, h *hosted, when string, v *visitor, a answer) {
		t.Helper()
		if a.status != http.StatusOK || !isIn(rootOf(h.acme), a.path) {
			t.Errorf("ORG-AC11 %s the browser is at %s (%d): %.300q", when, a.path, a.status, a.reads())
		}
		if account := v.get(rootOf(h.acme) + "/admin/account"); !strings.Contains(account.body, who) {
			t.Errorf("ORG-AC11 %s it is not %s who is signed in: %d to %q", when, who, account.status, account.to)
		}
	}
}

func homeOfAcme(h *hosted) string { return rootOf(h.acme) + "/admin" }

func acmeHas(people string) func(t *testing.T, h *hosted) {
	return func(t *testing.T, h *hosted) {
		t.Helper()
		areNow(t, "ORG-AC11 the people", h.peopleOf(h.acme), people)
		areNow(t, "ORG-AC11 the invites", h.invitesOf(h.acme), "")
	}
}

// newOne is the page that asks for a name, and what comes of one that is typed there twice.
func newOne(who func(h *hosted) access.User, begins func(h *hosted) (*visitor, answer), others ...string) aButton {
	made := func(h *hosted) string { return h.organizationNamed(who(h).Username, "Twice") }
	return aButton{begins, makesOne, typing{"Name": "Twice"},
		func(h *hosted) string { return rootOf(made(h)) + "/admin" },
		func(t *testing.T, h *hosted, when string, _ *visitor, a answer) {
			t.Helper()
			if a.status != http.StatusOK || !isIn(rootOf(made(h)), a.path) {
				t.Errorf("ORG-AC8 %s the browser is at %s (%d): %.300q", when, a.path, a.status, a.reads())
			}
		},
		func(t *testing.T, h *hosted) {
			t.Helper()
			areNow(t, "ORG-AC35 what they are in", h.organizationsOf(who(h)), slices.Sorted(slices.Values(append(others, "Twice"))))
		}}
}

var pressedTwice = map[string]aButton{
	"Join": {func(h *hosted) (*visitor, answer) {
		jon := h.as(h.jon, h.acme)
		return jon, jon.opens(h.linkInto(h.acme, h.jon.Username))
	}, "Join", nil, homeOfAcme, inAcme("jon@people.example"), acmeHas("ada=owner jon=member mia=member")},
	"Join, from the menu, without the link": {func(h *hosted) (*visitor, answer) {
		h.linkInto(h.acme, h.ben.Username)
		ben := h.as(h.ben, h.box)
		return ben, must(h.t, ben.get("/invite?id="+h.inviteOf(h.acme, h.ben.Username).ID), http.StatusOK)
	}, "Join", nil, homeOfAcme, inAcme("ben@people.example"), acmeHas("ada=owner ben=member mia=member")},
	"Create account and join": {func(h *hosted) (*visitor, answer) {
		v := h.browser()
		return v, v.opens(h.linkInto(h.acme, ivy))
	}, "Create account and join", typing{"Password": hers, terms: "on"}, homeOfAcme, inAcme(ivy), acmeHas("ada=owner ivy=member mia=member")},
	"No, thanks": {func(h *hosted) (*visitor, answer) {
		ben := h.as(h.ben, h.box)
		return ben, ben.opens(h.linkInto(h.acme, h.ben.Username))
	}, "No, thanks", nil, func(*hosted) string { return "/admin" }, func(t *testing.T, h *hosted, when string, _ *visitor, a answer) {
		t.Helper()
		if a.status != http.StatusOK || !isIn(rootOf(h.box), a.path) {
			t.Errorf("ORG-AC11 %s the browser is at %s (%d): %.300q", when, a.path, a.status, a.reads())
		}
	}, acmeHas("ada=owner mia=member")},
	"No, thanks, from the menu, in no organization": {func(h *hosted) (*visitor, answer) {
		h.linkInto(h.acme, h.jon.Username)
		jon := h.as(h.jon, h.acme)
		return jon, must(h.t, jon.get("/invite?id="+h.inviteOf(h.acme, h.jon.Username).ID), http.StatusOK)
	}, "No, thanks", nil, func(*hosted) string { return "/admin" }, func(t *testing.T, _ *hosted, when string, _ *visitor, a answer) {
		t.Helper()
		a.saysAll(t, "ORG-AC11 "+when, nameIt)
	}, acmeHas("ada=owner mia=member")},
	"Create organization, the first": newOne(func(h *hosted) access.User { return h.jon }, func(h *hosted) (*visitor, answer) {
		jon := h.as(h.jon, h.acme)
		return jon, jon.lands(jon.get("/admin"))
	}),
	"Create organization, one more": newOne(func(h *hosted) access.User { return h.mia }, func(h *hosted) (*visitor, answer) {
		mia := h.as(h.mia, h.acme)
		return mia, mia.at("/organizations/new")
	}, acmeName, "Boxworks zz-box"),
}

// TestAButtonPressedTwiceIsPressedOnce: at once, sent before the first was answered, and once
// more from the page that is still there.
func TestAButtonPressedTwiceIsPressedOnce(t *testing.T) { // M6, ORG-AC11, ORG-AC8, ORG-AC35
	t.Parallel()
	for what, b := range pressedTwice {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			begins := func() (h *hosted, v *visitor, press func(v *visitor) answer, leads func(when string, v *visitor, a answer)) {
				h = theService(t, withContact)
				v, page := b.begins(h)
				at, form := v.fills(page, b.words, b.types)
				return h, v, func(v *visitor) answer { return v.post(at, form) }, func(when string, v *visitor, a answer) {
					t.Helper()
					if want := b.leads(h); a.to != want {
						t.Errorf("M6 %s it leads to %q (%d), want %q as one press does: %.300q", when, a.to, a.status, want, a.reads())
						return
					}
					b.shows(t, h, when, v, v.lands(a))
				}
			}
			t.Run("one after the other", func(t *testing.T) {
				t.Parallel()
				h, v, press, leads := begins()
				early := v.twin()
				first := press(v)
				second := press(early) // with the cookies from before the first was answered
				v.takes(second)
				leads("pressed once,", v.twin(), first)
				leads("sent before the first was answered,", v, second)
				leads("whose first answer never came,", early, second)
				leads("pressed a moment later,", v, press(v))
				h.later(5 * time.Second)
				leads("pressed five seconds later,", v, press(v))
				b.is(t, h)
			})
			t.Run("at once", func(t *testing.T) {
				t.Parallel()
				h, v, press, leads := begins()
				one, other := v.twin(), v.twin()
				first, second := both(func() answer { return press(one) }, func() answer { return press(other) })
				leads("one of two at once,", one, first)
				leads("the other of two at once,", other, second)
				b.is(t, h)
			})
		})
	}
}

// TestAnAppsQuestionIsLedToByTheSecondPressToo: the page that stays is that of the second.
func TestAnAppsQuestionIsLedToByTheSecondPressToo(t *testing.T) { // M6, ORG-AC15
	t.Parallel()
	for what, opens := range map[string]func(h *hosted, jon *visitor, naming answer) (page answer, button string, types typing){
		"Create organization": func(_ *hosted, _ *visitor, naming answer) (answer, string, typing) {
			return naming, makesOne, typing{"Name": "Twice"}
		},
		"Join": func(h *hosted, jon *visitor, _ answer) (answer, string, typing) {
			return jon.opens(h.linkInto(h.acme, h.jon.Username)), "Join", nil
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h := theService(t, withApps)
			a, jon := h.app("Assistant"), h.as(h.jon, h.acme)
			page, button, types := opens(h, jon, jon.lands(jon.get(a.question)))
			at, form := jon.fills(page, button, types)
			early := jon.twin()
			a.led(t, "pressed once", jon.post(at, form))
			second := early.post(at, form)
			a.led(t, "sent before the first was answered", second)
			jon.takes(second)
			jon.askedBy(a)
			home(t, "pressed again once it was shown", jon.post(at, form))
		})
	}
}

// TestAUsedInviteLetsNobodyElseIn: only the browser that proves whose it was is led on.
func TestAUsedInviteLetsNobodyElseIn(t *testing.T) { // M6, ORG-AC34, ORG-AC11
	t.Parallel()
	untold := func(t *testing.T, when string, h *hosted, v *visitor, a answer) {
		t.Helper()
		if strings.Contains(a.to, h.acme) {
			t.Errorf("ORG-AC34 %s, it is led to %s", when, a.to)
		}
		if page := v.lands(a); strings.Contains(page.body, "zz-acme") || page.status >= 500 {
			t.Errorf("ORG-AC34 %s, it is at %s (%d) and is told of Acme: %.300q", when, page.path, page.status, page.reads())
		}
		if reachesApp(v) {
			t.Errorf("ORG-AC34 %s, it is signed in", when)
		}
	}
	t.Run("an account that was just made", func(t *testing.T) {
		t.Parallel()
		h := theService(t, withContact)
		link := h.linkInto(h.acme, ivy)
		v, stranger, late := h.browser(), h.browser(), h.browser()
		page := v.opens(link)
		stranger.opens(link) // before it was used
		at, form := v.fills(page, "Create account and join", typing{"Password": hers, terms: "on"})
		other := url.Values{}
		for name, values := range form {
			other[name] = values
		}
		other.Set("password", theirs)
		v.lands(v.post(at, form))
		before := h.people()

		late.opens(link).saysAll(t, "ORG-AC11 opened in another browser once it was used", noMore)
		untold(t, "sent from a browser that never had the link", h, late, late.post(at, other))
		wrong := stranger.post(at, other)
		if page := stranger.twin().lands(wrong); !strings.HasPrefix(page.path, "/admin/login") {
			t.Errorf("M6 with another password it leads to %s (%d), want the sign-in: %.300q", page.path, page.status, page.reads())
		}
		untold(t, "with another password", h, stranger, wrong)
		empty := url.Values{"do": form["do"], "id": form["id"], "terms": {"on"}}
		untold(t, "with no password", h, stranger, stranger.post(at, empty))
		if h.people() != before {
			t.Error("ORG-AC34 a used invite changed the account")
		}
		areNow(t, "ORG-AC11 the people", h.peopleOf(h.acme), "ada=owner ivy=member mia=member")

		// No password is found out with it: each is a try, as at the sign-in.
		guesser := newVisitor(t, from{"198.51.100.7", h})
		guesser.hold("formward_invite", stranger.cookie("formward_invite"))
		for range 5 {
			_ = guesser.post(at, other)
		}
		untold(t, "after five wrong ones, with the right one", h, guesser, guesser.post(at, form))
		if a := guesser.signsIn(ivy, hers); a.status != http.StatusTooManyRequests {
			t.Errorf("ORG-AC7 after five wrong ones at a used invite the place signs in: %d", a.status)
		}
	})
	t.Run("Join, by somebody else in the same browser", func(t *testing.T) {
		t.Parallel()
		h := theService(t, withContact)
		jon := h.as(h.jon, h.acme)
		at, form := jon.fills(jon.opens(h.linkInto(h.acme, h.jon.Username)), "Join", nil)
		kept := jon.cookie("formward_invite")
		jon.post(at, form)
		ben, out := h.as(h.ben, h.box), h.browser()
		ben.hold("formward_invite", kept)
		out.hold("formward_invite", kept)
		sent := ben.post(at, form)
		if strings.Contains(sent.to, h.acme) {
			t.Errorf("ORG-AC34 ben sends the form of jon, and is led to %s", sent.to)
		}
		if page := ben.lands(sent); strings.Contains(page.body, "zz-acme") || page.status >= 500 {
			t.Errorf("ORG-AC34 ben sends the form of jon, and is at %s (%d): %.300q", page.path, page.status, page.reads())
		}
		untold(t, "signed out", h, out, out.post(at, form))
		areNow(t, "ORG-AC11 the people", h.peopleOf(h.acme), "ada=owner jon=member mia=member")

		// Taken out again, he is led in no more.
		h.as(h.ada, h.acme).removes(h.jon)
		if page := jon.lands(jon.post(at, form)); strings.Contains(page.body, "zz-acme") || page.status >= 500 {
			t.Errorf("ORG-AC14 he was removed, and the button leads to %s (%d): %.300q", page.path, page.status, page.reads())
		}
		areNow(t, "ORG-AC14 the people", h.peopleOf(h.acme), "ada=owner mia=member")
	})
	t.Run("the other button", func(t *testing.T) {
		t.Parallel()
		h := theService(t, withContact)
		jon, ben := h.as(h.jon, h.acme), h.as(h.ben, h.box)
		yes := jon.opens(h.linkInto(h.acme, h.jon.Username))
		no := ben.opens(h.linkInto(h.acme, h.ben.Username))
		jon.lands(jon.press(yes, "Join", nil))
		ben.lands(ben.press(no, "No, thanks", nil))
		for when, a := range map[string]answer{"No, thanks after Join": jon.lands(jon.press(yes, "No, thanks", nil)), "Join after No, thanks": ben.lands(ben.press(no, "Join", nil))} {
			if a.status >= 500 {
				t.Errorf("M6 %s is answered %d", when, a.status)
			}
		}
		areNow(t, "ORG-AC11 the people", h.peopleOf(h.acme), "ada=owner jon=member mia=member")
	})
}

// TestTheSameNameIsAskedForAgain: within ten seconds it is the button pressed twice, and later,
// or with another name, or by somebody else, it is another organization.
func TestTheSameNameIsAskedForAgain(t *testing.T) { // M6, ORG-AC35, ORG-D11
	t.Parallel()
	h := theService(t, withContact)
	jon := h.as(h.jon, h.acme)
	names := func(v *visitor, name string) answer {
		return v.post("/admin/organizations/new", url.Values{"name": {name}})
	}
	names(jon, "Twice")
	first := rootOf(h.organizationNamed(h.jon.Username, "Twice")) + "/admin"
	if a := names(jon, "  Twice "); a.to != first {
		t.Errorf("M6 with blanks around it the same name leads to %q (%d), want %q", a.to, a.status, first)
	}
	names(jon, "Another").saysAll(t, "ORG-AC35 another name at once", freeOne)
	h.later(9 * time.Second)
	if a := names(jon, "Twice"); a.to != first {
		t.Errorf("M6 nine seconds later the same name leads to %q (%d), want %q", a.to, a.status, first)
	}
	h.later(2 * time.Second)
	names(jon, "Twice").saysAll(t, "ORG-AC35 eleven seconds after it was made", freeOne)
	areNow(t, "ORG-AC35 what he is in", h.organizationsOf(h.jon), []string{"Twice"})

	mia := h.as(h.mia, h.acme)
	made := func(name string) answer {
		return mia.post(mia.root+"/admin/organizations/new", url.Values{"name": {name}})
	}
	made("Hers")
	h.joins(h.jon, h.organizationNamed(h.mia.Username, "Hers"), h.mia)
	if a := names(jon, "Hers"); a.to != "" {
		t.Errorf("M6 the name that somebody else has just used leads to %q", a.to)
	}
}

// unread is a way to the service whose answers nobody reads until read is closed: each says
// that it has begun to answer, and waits there.
type unread struct {
	to        http.Handler
	answering chan<- struct{}
	read      <-chan struct{}
}

func (u unread) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	u.to.ServeHTTP(&unheard{ResponseWriter: w, u: u}, r)
}

type unheard struct {
	http.ResponseWriter
	u     unread
	begun bool
}

func (h *unheard) WriteHeader(status int) {
	if !h.begun {
		h.begun = true
		h.u.answering <- struct{}{}
		<-h.u.read
	}
	h.ResponseWriter.WriteHeader(status)
}

func (h *unheard) Write(b []byte) (int, error) {
	if !h.begun {
		h.WriteHeader(http.StatusOK)
	}
	return h.ResponseWriter.Write(b)
}

// TestAPressThatNobodyReadsHoldsUpNobody: not another press of the same button, not one of
// another invite, and not when what was sent is no invite at all. The same for a new name.
func TestAPressThatNobodyReadsHoldsUpNobody(t *testing.T) { // M6
	t.Parallel()
	h := theService(t, withContact)
	jon, ben := h.as(h.jon, h.acme), h.as(h.ben, h.box)
	jonsAt, jons := jon.fills(jon.opens(h.linkInto(h.acme, h.jon.Username)), "Join", nil)
	bensAt, bens := ben.fills(ben.opens(h.linkInto(h.acme, h.ben.Username)), "Join", nil)

	const nobodys = 100 // more than any small number of turns that ids could share
	answering, read := make(chan struct{}, nobodys+2), make(chan struct{})
	var sent sync.WaitGroup
	t.Cleanup(sent.Wait)
	t.Cleanup(func() { close(read) }) // before the wait: the last cleanup runs first
	leave := func(v *visitor, path string, form url.Values) {
		slow := v.twin()
		slow.r = unread{v.r, answering, read}
		sent.Go(func() { _ = slow.post(path, form) })
	}
	begun := func(what string) {
		t.Helper()
		support.Within(t, answersSoon, answering, what)
	}
	soon := func(what string, v *visitor, path string, form url.Values, to string) {
		t.Helper()
		got := make(chan answer, 1)
		sent.Go(func() { got <- v.post(path, form) })
		if a := support.Within(t, answersSoon, got, what); a.to != to {
			t.Errorf("M6 %s leads to %q (%d), want %q: %.200q", what, a.to, a.status, to, a.reads())
		}
	}

	for range nobodys {
		leave(h.browser(), "/invite", url.Values{"do": {"join"}, "id": {uuid.NewString()}})
	}
	for range nobodys {
		begun("the answers about no invite, while none is read")
	}
	early := jon.twin()
	leave(jon, jonsAt, jons)
	begun("the answer to a Join that nobody reads")
	soon("the same button pressed again", early, jonsAt, jons, homeOfAcme(h))
	soon("the Join of another invite", ben, bensAt, bens, homeOfAcme(h))

	mia, name := h.as(h.mia, h.acme), url.Values{"name": {"Twice"}}
	leave(mia, mia.root+"/admin/organizations/new", name)
	begun("the answer to a new organization that nobody reads")
	soon("the same name sent again", mia, mia.root+"/admin/organizations/new", name, rootOf(h.organizationNamed(h.mia.Username, "Twice"))+"/admin")
}

// How a button is answered that is pressed once more, when what it was for is gone.
const (
	secondIsDone    = "it leads on, as the first press did"
	secondIsTold    = "it leads on, and says that it is no longer there"
	secondHasNoPage = "it is the page for an address that is not there"
)

// takesAway are the buttons after which something is no longer there, or no longer where it was, by
// what callsOf calls them, and how a second press is answered. Leaving is
// TestLeavingWhereOneIsNotLeadsWhereLeavingLeads, and deleting the whole organization is
// TestTheLastButtonIsPressedTwice.
var takesAway = map[string]string{
	"POST /admin/members/{id}/remove":                     secondIsDone,
	"POST /admin/members/invites/{id}/back":               secondIsDone,
	"POST /admin/quarantine/{id}/restore":                 secondIsDone,
	"POST /admin/quarantine/delete":                       secondIsTold,
	"POST /admin/forms/{id}/submissions/bulk-delete":      secondIsDone,
	"POST /admin/rules/{id}/delete":                       secondIsTold,
	"POST /admin/forms/{id}/delete":                       secondHasNoPage,
	"POST /admin/submissions/{id}/delete":                 secondHasNoPage,
	"POST /admin/waitlists/{id}/delete":                   secondHasNoPage,
	"POST /admin/waitlists/{id}/entries/{entryID}/delete": secondHasNoPage,
	"POST /admin/tokens/{id}/delete":                      secondHasNoPage,
	"POST /admin/tokens/grants/{id}/delete":               secondHasNoPage,
}

// TestWhatIsGoneIsAnsweredAsWhatNeverWas: what is pressed a second time says of what was there no
// more than of an id of another organization, or of one that never was.
func TestWhatIsGoneIsAnsweredAsWhatNeverWas(t *testing.T) { // E1, ORG-AC9, ORG-AC14
	t.Parallel()
	for name, want := range takesAway {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := twoApart(t, false)
			press := func(whose string) (request, outcome) {
				r := w.fill(callsOf[name][0], name, func(_ int, kind string) (string, string) {
					if kind == "form" && strings.Contains(name, "/submissions/") || kind == "waitlist" && strings.Contains(name, "/entries/") {
						return "own", "as it is" // what is pressed is in it
					}
					return whose, "as it is"
				})
				a := w.sends(http.MethodPost, r, rootOf(w.acme), "")
				w.settled()
				return r, outcome{answer: withOpenCookies(a)}
			}
			if _, first := press("own"); w.ofOwn.Changed()+w.ofMain.Changed() == "" || first.to == "" {
				t.Fatalf("E1 pressed once it does nothing (%d to %q), so this tests nothing", first.status, first.to)
			}
			_, second := press("own")
			is := secondIsDone
			switch {
			case second.status == http.StatusNotFound:
				is = secondHasNoPage
			case second.to == "":
				is = fmt.Sprintf("the page of %d", second.status)
			case strings.Contains(strings.Join(second.header["Set-Cookie"], " "), "Value:error:"):
				is = secondIsTold
			}
			if is != want {
				t.Errorf("E1 pressed twice %s (%d to %q), want that %s", is, second.status, second.to, want)
			}
			for _, whose := range []string{"other's", "never"} {
				r, theirs := press(whose)
				if strings.HasSuffix(name, "/restore") { // the message is still there, in the inbox, and it says so
					if theirs.status != second.status || theirs.to != second.to {
						t.Errorf("E1 an id that is %s is answered %d to %q, want %d to %q", whose, theirs.status, theirs.to, second.status, second.to)
					}
					continue
				}
				if is := w.differ(second, theirs, append(slices.Collect(maps.Values(w.ids["own"])), r.theirs...)); is != "" {
					t.Errorf("E1 pressed twice, and with an id that is %s: %s", whose, is)
				}
			}
			if is := w.ofOther.Changed(); is != "" {
				t.Errorf("ORG-AC9 it changed in the other organization\n%s", is)
			}
		})
	}
}
