package hosted_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// The question that is asked before an organization is deleted, its button and the page after it
// (T29 of phase 3), beside a service that runs: the shop of till_test.go with its pages open. Who
// comes that far is a matter of the front door, which hosted_removing_test.go looks at. What is
// expected comes from PAY-R21, AC36 and AC37, and from org.delete of the drawings.

const (
	removing   = "/admin/organization/delete"
	afterwards = "/organization/deleted"
	otherName  = "This is not the name of the organization."
	noWayBack  = "This can't be undone. It deletes:"
	restIsGone = "The rest of the month you paid for is not paid back."
)

// closer is a shop with its pages, and Ada in it, who owns every organization.
type closer struct {
	*shop
	r        *running
	accounts *hosted.Accounts
	jar      map[string]string
	who      access.User
}

func (s *shop) closes(r *running) *closer {
	s.t.Helper()
	c := &closer{shop: s, r: r, jar: map[string]string{}}
	c.accounts = s.accountsOf(r)
	c.isBy("zz-ada@people.example")
	return c
}

// accountsOf are the one that a running program has, as in main.go.
func (s *shop) accountsOf(r *running) *hosted.Accounts {
	r.signs.Do(func() {
		r.pages = unswept(r.work, hosted.Options{Store: r.base, Templates: hosted.Frames(s.t.(*testing.T)), SecretKey: "zz-secret", BaseURL: "https://forms.example/", Contact: s.asked, Now: s.now})
	})
	return r.pages
}

// isBy signs somebody in, in a browser of their own.
func (c *closer) isBy(email string) {
	c.t.Helper()
	who, err := c.r.base.GetUserByUsername(email)
	c.must(err)
	token, err := c.r.base.CreateSession(who, 24*time.Hour)
	c.must(err)
	c.who, c.jar = who, map[string]string{auth.CookieName: token}
}

// also is somebody else in organization n.
func (c *closer) also(n int, name string, role service.Role) (email string) {
	c.t.Helper()
	email = "zz-" + name + "@people.example"
	who, err := c.r.base.CreateAccount(email, "a long passphrase", "2027-01")
	c.must(err)
	raw, _, err := c.r.base.CreateInvite(service.Invite{Organization: c.ids[n], Email: email, Role: role, By: c.ada, Until: c.now().Add(time.Hour)})
	c.must(err)
	_, err = c.r.base.Join(raw, who.ID)
	c.must(err)
	return email
}

// told is an answer: where it leads, below its organization, and what one reads.
type told struct {
	code            int
	to, body, words string
	header          http.Header
}

func (a told) says(words string) bool { return strings.Contains(a.words, words) }

func (c *closer) asksFor(n int, method, path string, form url.Values) (a told) {
	c.t.Helper()
	root := "/o/" + c.ids[n]
	at := path
	if strings.HasPrefix(path, "/admin") {
		at = root + path
	}
	req := httptest.NewRequest(method, at, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for name, value := range c.jar {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	req = req.WithContext(roles.With(auth.WithUser(req.Context(), c.who), roles.As(roles.Owner)))
	w := httptest.NewRecorder()
	router := chi.NewRouter()
	c.accounts.Routes(router, func(next http.Handler) http.Handler { return next })
	page := func(do func(*hosted.Organization, http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// As the front door has it: a place that is gone is asked for by who pressed second.
			err := c.r.orgs.Use(r.Context(), c.ids[n], func(o *orgs.Org) error {
				base := handler.Base{SecretKey: "zz-secret", BaseURL: "https://forms.example/", Templates: hosted.Frames(c.t.(*testing.T)), Hosted: true, Root: root, Nav: o.Store,
					Plan: hosted.AgentPages{Main: c.r.base, ID: o.ID, Contact: c.asked, Clock: c.now}}
				do(&hosted.Organization{Base: base, ID: o.ID, Accounts: c.accounts, Main: c.r.base, Store: o.Store, Behind: c.r.Background}, w, r)
				return nil
			})
			if err != nil && !c.accounts.ReadsDeleted(w, r, c.ids[n], c.who.ID) {
				w.WriteHeader(http.StatusNotFound)
			}
		}
	}
	router.Get("/o/{org}"+removing, page((*hosted.Organization).Question))
	router.Post("/o/{org}"+removing, page((*hosted.Organization).Delete))
	router.ServeHTTP(w, req)
	for _, one := range w.Result().Cookies() {
		if c.jar[one.Name] = one.Value; one.MaxAge < 0 {
			delete(c.jar, one.Name)
		}
	}
	a = told{code: w.Code, to: strings.TrimPrefix(w.Header().Get("Location"), root), body: w.Body.String(), header: w.Header()}
	a.words = hosted.Reads(a.body)
	return a
}

func (c *closer) question(n int) told { c.t.Helper(); return c.asksFor(n, "GET", removing, nil) }

// presses is the button of the question's own form.
func (c *closer) presses(n int, typed string) told {
	c.t.Helper()
	return c.asksFor(n, "POST", removing, url.Values{"name": {typed}, "from": {"question"}})
}

// readsAfter follows an answer to the page that says so.
func (c *closer) readsAfter(what string, a told) told {
	c.t.Helper()
	if a.code != http.StatusFound || a.to != afterwards {
		c.t.Fatalf("PAY-AC36 %s it is answered %d, to %q, want to the page after a deletion: %s", what, a.code, a.to, a.words)
	}
	return c.asksFor(0, "GET", afterwards, nil)
}

// TestTheQuestionNamesAllThatGoes: also what waits for room and what is held, in words that fit
// one of each, and nothing of what there is none of.
func TestTheQuestionNamesAllThatGoes(t *testing.T) { // PAY-AC36, org.delete.confirm
	t.Parallel()
	s, r := opensAt(t, 3, march)
	s.comes(0, 1, march, "m1", "m2", "m3", "s1", "s2") // room for one
	s.holds(0, march, store.Allow(march, 9, 9, theirDays), "h1")
	s.comes(1, 9, march, "m1", "s1")
	for _, table := range []string{"waitlists", "forms"} {
		s.sql(2, "DELETE FROM "+table)
	}
	c := s.closes(r)
	c.also(0, "mia", service.Member)
	for n, want := range []string{
		"1 form and 4 messages 1 waitlist and 2 people on it Access for 2 members and their agents A copy",
		"1 form and 1 message 1 waitlist and 1 person on it A copy",
		"It deletes: A copy",
	} {
		a := c.question(n)
		if a.code != http.StatusOK || !a.says("Delete "+called(n)+"? "+noWayBack) || !a.says(want) || !a.says("Type "+called(n)+" to go on") || a.says(restIsGone) || a.says(otherName) {
			t.Errorf("PAY-AC36 the question of number %d is answered %d without %q: %s", n, a.code, want, a.words)
		}
	}
}

// TestWhatIsPaidIsCancelledFirst, whichever way it is sent: the question says so in the place of
// its button, and so does the answer to a press. One that was cancelled can be deleted.
func TestWhatIsPaidIsCancelledFirst(t *testing.T) { // PAY-AC36, PAY-R4, org.delete.paid, F3
	t.Parallel()
	const goes = "" // it can be deleted
	for what, tt := range map[string]struct {
		products []string
		then     func(s *shop, subscription string)
		off      bool // payments were switched off since
		nobody   bool // to write to
		says     string
		rest     bool
	}{
		"a plan":             {products: []string{"small"}, says: "Cancel the plan first zz-name 0 has a paid plan until March 31. Cancel it, then you can delete the organization at any time. Open payment"},
		"a plan and extras":  {products: []string{"small", "mail"}, says: "zz-name 0 has a paid plan until March 31."},
		"an extra alone":     {products: []string{"mail"}, says: "zz-name 0 has a paid extra until March 31."},
		"cancelled":          {products: []string{"small"}, then: (*shop).cancelsIt, says: goes, rest: true},
		"cancelled unheard":  {products: []string{"small"}, then: func(s *shop, one string) { s.cancelsIt(one); s.unheard() }, says: goes, rest: true},
		"ended":              {products: []string{"small"}, then: (*shop).endsIt, says: goes},
		"off, a plan":        {products: []string{"small"}, off: true, says: "It can't be deleted here now zz-name 0 has a paid plan, and payments are switched off here at the moment. Write to " + runner + " to have it deleted. Close"},
		"off, an extra":      {products: []string{"mail"}, off: true, says: "zz-name 0 has a paid extra, and payments are switched off here at the moment."},
		"off, and no writer": {products: []string{"small"}, off: true, nobody: true, says: "zz-name 0 has a paid plan, and payments are switched off here at the moment. Close"},
		"off, ended":         {products: []string{"small"}, then: (*shop).endsIt, off: true, says: goes},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, march)
			_, subscription := s.buys(0, tt.products...)
			s.hears(r)
			r.catchesUp()
			if tt.then != nil {
				told := s.told
				tt.then(s, subscription)
				if s.told == told {
					s.hears(r)
					r.catchesUp()
				}
			}
			if tt.off {
				r.stops()
				s.till = nil
				r = s.starts(setup{})
			}
			if tt.nobody {
				s.asked = ""
			}
			c := s.closes(r)
			question, pressed := c.question(0), c.presses(0, called(0))
			r.settled()
			_, err := r.base.Organization(s.ids[0])
			if tt.says != goes {
				for how, a := range map[string]told{"the question": question, "the button": pressed} {
					if a.code != http.StatusOK || !a.says(tt.says) || a.says(noWayBack) || a.says(otherName) || a.says("Delete everything") {
						t.Errorf("PAY-AC36 %s, %s is answered %d without %q: %s", what, how, a.code, tt.says, a.words)
					}
					if leads := strings.Contains(a.body, `/admin/plan"`) && a.says("Open payment"); leads == tt.off {
						t.Errorf("PAY-AC5 %s, %s leads to paying: %v", what, how, leads)
					}
				}
				if err != nil {
					t.Errorf("PAY-AC36 %s it is deleted: %v", what, err)
				}
				return
			}
			if question.code != http.StatusOK || !question.says(noWayBack) || question.says(restIsGone) != tt.rest || question.says("paid plan") {
				t.Errorf("PAY-AC36 %s, the question is answered %d: %s", what, question.code, question.words)
			}
			if a := c.readsAfter(what, pressed); !a.says(called(0) + " is deleted") {
				t.Errorf("PAY-AC36 %s, the page after it reads %s", what, a.words)
			}
			s.nothingButNews(what, 0)
		})
	}
}

func (s *shop) cancelsIt(subscription string) {
	s.must(s.client.CancelAtEnd(context.Background(), "", subscription))
}

func (s *shop) endsIt(subscription string) {
	s.must(s.client.EndNow(context.Background(), "", subscription))
}

// TestTheQuestionIsWholeOrSaysThatItIsNot, whichever question of its own the service refuses: what
// is left out would be deleted without a word.
func TestTheQuestionIsWholeOrSaysThatItIsNot(t *testing.T) { // PAY-AC36, E15
	t.Parallel()
	s, r := opensAt(t, 2, march)
	_, one := s.buys(0, "small")
	s.buys(1, "small")
	s.cancelsIt(one)
	s.hears(r)
	r.catchesUp()
	s.comes(0, 1, s.now(), "m1", "m2", "s1") // room for one; what waited before is let in by paying
	c := s.closes(r)
	c.also(0, "mia", service.Member)
	var own *dbfail.Queries
	s.must(r.orgs.Use(context.Background(), s.ids[0], func(o *orgs.Org) error { own = dbfail.Watch(t, o.Store.DB()); return nil }))
	const unsure = "Some data could not be loaded, so counts here may be wrong or missing. Try again in a moment. " // of the frame
	main := dbfail.Watch(t, r.base.DB())
	if a := c.question(0); !a.says("1 form and 2 messages 1 waitlist and 1 person on it Access for 2 members") {
		t.Fatalf("PAY-AC36 the question reads %s", a.words)
	}
	for n, all := range [][]*dbfail.Queries{{own, main}, {main}} {
		whole := c.question(n)
		if whole.code != http.StatusOK || !whole.says("zz-name") {
			t.Fatalf("PAY-AC36 the question of number %d is answered %d: %s", n, whole.code, whole.words)
		}
		for _, q := range all {
			var a told
			q.EachAloneOf(t, 0, 1, func() { a = c.question(n) }, func(refused string) {
				if strings.Contains(a.body, dbfail.Word) || a.code < 500 && (a.code != http.StatusOK || strings.TrimPrefix(a.words, unsure) != whole.words) {
					t.Errorf("E15 number %d, %s it is answered %d: %s\nwant %s", n, refused, a.code, a.words, whole.words)
				}
			})
		}
	}
}

// TestAButtonThatFailedDeletesNothingOrAll: with each question to the main database refused as it
// is pressed. Whoever reads that something went wrong presses again, and then it is deleted, and
// so is all that it had.
func TestAButtonThatFailedDeletesNothingOrAll(t *testing.T) { // PAY-AC36, PAY-AC37, design E18, E15
	t.Parallel()
	const parts, most = 3, 9 // each question is refused to an organization of its own
	for part := range parts {
		t.Run(fmt.Sprintf("part %d of %d", part+1, parts), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, most, march)
			c := s.closes(r)
			q := dbfail.Watch(t, r.base.DB())
			var a told
			var did []string
			makes := func() {
				q.Unwatched(func() {
					_, one := s.buys(len(did), "small")
					s.cancelsIt(one)
					s.hears(r)
					r.catchesUp()
					s.at(s.now().Add(time.Minute))
				})
			}
			makes()
			q.EachAloneOf(t, part, parts, func() {
				a = c.presses(len(did), called(len(did)))
				r.settled()
			}, func(refused string) {
				n := len(did)
				q.Unwatched(func() {
					if a.code >= 500 {
						if strings.Contains(a.body, dbfail.Word) || strings.Contains(a.words, " is deleted") {
							t.Errorf("E15 %s the page says %s", refused, a.words)
						}
						if _, err := r.base.Organization(s.ids[n]); err != nil {
							t.Errorf("PAY-AC36 %s it is answered %d, and the organization is gone: %v", refused, a.code, err)
						}
						a = c.presses(n, called(n))
						r.settled()
					}
					if page := c.readsAfter(refused, a); page.code != http.StatusOK || !page.says(called(n)+" is deleted") {
						t.Errorf("PAY-AC36 %s the page after it is answered %d: %s", refused, page.code, page.words)
					}
					r.nobodyFinds(refused, n)
				})
				if did = append(did, refused); len(did) == most {
					t.Fatalf("a deletion asks more than %d questions", parts*(most-1))
				}
				makes()
			})
			if len(did) < 3 {
				t.Errorf("%d questions were refused, so this tests little", len(did))
			}
			r.round() // what was cut off behind is made up for
			for n, refused := range did {
				s.nothingButNews("after a night, "+refused, n)
				s.is("PAY-AC37 after a night, "+refused+" at Stripe it is", s.ofThem(n), "canceled")
			}
			s.hasWritten("after all of them", 0)
		})
	}
}

// TestWhoIsToldThatItIsDeleted: its owners, for a few minutes, by the question's own button and
// once it is so. Anybody else is led on without a word.
func TestWhoIsToldThatItIsDeleted(t *testing.T) { // PAY-AC36, ORG-R6, ORG-AC11
	t.Parallel()
	question := url.Values{"from": {"question"}}
	for what, tt := range map[string]struct {
		role  service.Role
		form  url.Values
		later time.Duration
		told  bool
	}{
		"another owner":                     {service.Owner, question, 0, true},
		"another owner, four minutes later": {service.Owner, question, 4 * time.Minute, true},
		"another owner, an hour later":      {service.Owner, question, time.Hour, false},
		"an owner, by a form of their own":  {service.Owner, url.Values{"name": {called(0)}}, 0, false},
		"an owner, by a form without end":   {service.Owner, url.Values{"name": {strings.Repeat("x", 1<<20)}, "from": {"question"}}, 0, false},
		"an admin":                          {service.Admin, question, 0, false},
		"a member":                          {service.Member, question, 0, false},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 2, march)
			c := s.closes(r)
			email := c.also(0, "mia", tt.role)
			if a := c.presses(0, called(1)); a.code != http.StatusOK || !a.says(otherName) || !a.says("Delete "+called(0)+"?") {
				t.Fatalf("PAY-AC36 with another name it is answered %d: %s", a.code, a.words)
			}
			s.at(s.now().Add(4 * time.Minute)) // the minutes count from the deletion, not from a press that was refused
			if a := c.readsAfter("its owner", c.presses(0, "  "+called(0)+" ")); !a.says(called(0)+" is deleted Its forms no longer accept messages.") || !a.says("Go to "+called(1)) {
				t.Errorf("PAY-AC36 whoever deleted it reads %s", a.words)
			}
			r.settled()
			c.isBy(email)
			s.at(s.now().Add(tt.later))
			a := c.asksFor(0, "POST", removing, tt.form)
			if is := a.code == http.StatusFound && a.to == afterwards; is != tt.told {
				t.Errorf("PAY-AC36 %s is answered %d, to %q; want to be told: %v", what, a.code, a.to, tt.told)
			}
			if !tt.told {
				if a := c.asksFor(0, "GET", afterwards, nil); a.code == http.StatusOK {
					t.Errorf("ORG-R6 %s reads %s", what, a.words)
				}
				return
			}
			if a := c.readsAfter(what, a); !a.says(called(0)+" is deleted") || !a.says("Go on") || a.says("Go to") {
				t.Errorf("PAY-AC36 %s, who is in no other, reads %s", what, a.words)
			}
			if a.header.Get("Clear-Site-Data") == "" {
				t.Errorf("PAY-AC36 of %s, who is in no other, the browser keeps what it has", what)
			}
		})
	}
}

// TestNobodyReadsThatItIsDeletedBeforeItIs: another owner asks while Stripe is still thinking about
// the press of the first, which it may yet refuse.
func TestNobodyReadsThatItIsDeletedBeforeItIs(t *testing.T) { // PAY-AC36, E15
	t.Parallel()
	for _, refused := range []bool{true, false} {
		t.Run(fmt.Sprint("it is refused ", refused), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, march)
			_, one := s.buys(0, "small")
			s.hears(r)
			r.catchesUp()
			if !refused { // a moment ago, and nobody here has heard of it
				s.cancelsIt(one)
				s.unheard()
			}
			c := s.closes(r)
			email := c.also(0, "mia", service.Owner)
			mia, err := r.base.GetUserByUsername(email)
			s.must(err)
			tells := func() (told bool) {
				req := httptest.NewRequest("POST", "/o/"+s.ids[0]+removing, strings.NewReader("from=question"))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				return c.accounts.ReadsDeleted(httptest.NewRecorder(), req, s.ids[0], mia.ID)
			}
			asked, letGo := s.stripe.Holds("GET *")
			defer letGo()
			answer := make(chan told, 1)
			go func() { answer <- c.presses(0, called(0)) }()
			select {
			case <-asked:
			case a := <-answer:
				t.Fatalf("it is answered %d before Stripe is asked, so this tests nothing: %s", a.code, a.words)
			}
			if tells() {
				t.Error("PAY-AC36 another owner reads that it is deleted while it is still there")
			}
			letGo()
			if a := <-answer; (a.to == afterwards) == refused {
				t.Errorf("PAY-AC36 it is answered %d, to %q: %s", a.code, a.to, a.words)
			}
			r.settled()
			if tells() == refused {
				t.Errorf("PAY-AC36 once it is answered, another owner reads that it is deleted: %v", refused)
			}
			if !refused {
				return
			}
			s.cancelsIt(one)
			s.at(s.now().Add(4 * time.Minute))
			c.readsAfter("once it is cancelled", c.presses(0, called(0)))
			r.settled()
			if s.at(s.now().Add(4 * time.Minute)); !tells() {
				t.Error("PAY-AC36 the minutes in which another owner is told count from the press that was refused")
			}
		})
	}
}

// TestThePageAfterItSaysSoWhateverElseCanNotBeRead: it is deleted, and nobody is to think that it
// isn't, for not knowing where to go on.
func TestThePageAfterItSaysSoWhateverElseCanNotBeRead(t *testing.T) { // PAY-AC36, org.delete.done, E15
	t.Parallel()
	s, r := opensAt(t, 2, march)
	c := s.closes(r)
	a, signedIn := c.presses(0, called(0)), c.jar[auth.CookieName]
	r.settled()
	if a.header.Get("Clear-Site-Data") != "" {
		t.Error("PAY-AC36 the browser forgets what is still open to its owner")
	}
	is := called(0) + " is deleted Its forms no longer accept messages. Your own account is still here. Go "
	if a := c.readsAfter("its owner", a); !a.says(is+"to "+called(1)) || !strings.Contains(a.body, `href="/o/`+s.ids[1]+`/admin"`) {
		t.Errorf("PAY-AC36 the page after it reads %s", a.words)
	}
	q := dbfail.Watch(t, r.base.DB())
	var page told
	q.EachAloneOf(t, 0, 1, func() { page = c.asksFor(0, "GET", afterwards, nil) }, func(refused string) {
		if page.code != http.StatusOK || !page.says(is+"on") || !strings.Contains(page.body, `href="/admin"`) {
			t.Errorf("PAY-AC36 %s the page after it is answered %d: %s", refused, page.code, page.words)
		}
	})
	for what, session := range map[string]string{"signed out": "", "with a session that is over": "never-was"} {
		if c.jar[auth.CookieName] = session; session == "" {
			delete(c.jar, auth.CookieName)
		}
		if page := c.asksFor(0, "GET", afterwards, nil); page.code != http.StatusOK || !page.says(is+"on") {
			t.Errorf("PAY-AC36 %s the page after it is answered %d: %s", what, page.code, page.words)
		}
	}
	c.jar[auth.CookieName] = signedIn
	if a := c.presses(1, called(1)); a.to != afterwards || a.header.Get("Clear-Site-Data") == "" {
		t.Errorf("PAY-AC36 of whoever is in none any more the browser keeps what it has: %d, to %q", a.code, a.to)
	}
	r.settled()
	c.jar = map[string]string{}
	if page := c.asksFor(0, "GET", afterwards, nil); page.code != http.StatusFound || strings.Contains(fmt.Sprint(page), called(0)) {
		t.Errorf("ORG-R6 whoever deleted nothing is answered %d: %s", page.code, page.words)
	}
}
