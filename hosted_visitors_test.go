package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What a visitor of a customer's website meets (design §3 "The way in", E3): the same as on
// an install, whichever organization the form is in.

// addsForm puts a form in an organization, as its page will: the address first.
// What it writes to needs no yes (support.HadBefore): a test of that types the address on the page.
func (h *hosted) addsForm(id string, f store.Form) {
	h.t.Helper()
	if err := h.main.AddAddress(id, service.AForm, f.ID); err != nil {
		h.t.Fatal(err)
	}
	h.in(id, func(s *store.Store) {
		if err := s.CreateForm(f); err != nil {
			h.t.Fatal(err)
		}
	})
	if err := support.HadBefore(h.main.DB(), id, f.EmailTo); err != nil {
		h.t.Fatal(err)
	}
}

func (h *hosted) addsWaitlist(id string, w store.Waitlist) {
	h.t.Helper()
	if err := h.main.AddAddress(id, service.AWaitlist, w.ID); err != nil {
		h.t.Fatal(err)
	}
	h.in(id, func(s *store.Store) {
		if err := s.CreateWaitlist(w); err != nil {
			h.t.Fatal(err)
		}
	})
}

// has is how many messages or sign-ups of an organization have this in them.
func (h *hosted) has(id, table, mark string) (n int) {
	h.t.Helper()
	h.in(id, func(s *store.Store) {
		if err := s.DB().QueryRow("SELECT count(*) FROM "+table+" WHERE instr(data, ?) > 0", mark).Scan(&n); err != nil {
			h.t.Fatal(err)
		}
	})
	return n
}

// aFileIn is a post with a file of so many bytes.
func aFileIn(bytes int) (kind, body string) {
	return "multipart/form-data; boundary=zz", "--zz\r\nContent-Disposition: form-data; name=\"message\"\r\n\r\nzz-with-a-file\r\n" +
		"--zz\r\nContent-Disposition: form-data; name=\"cv\"; filename=\"cv.pdf\"\r\nContent-Type: application/pdf\r\n\r\n" + strings.Repeat("x", bytes) + "\r\n--zz--\r\n"
}

// TestAVisitorIsAnsweredAsOnAnInstall: every answer is that of an install with the same form
// and the same waitlist, here each in another organization.
func TestAVisitorIsAnsweredAsOnAnInstall(t *testing.T) { // ORG-AC19, ORG-AC29, TAG-R10
	t.Parallel()
	install, itsStore, _ := public(t, nil)
	h := theService(t, nil)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	h.addsWaitlist(h.box, store.Waitlist{ID: "w1", Name: "Launch"})
	// Two that were deleted: their addresses are kept.
	h.addsForm(h.acme, store.Form{ID: "f0", Name: "Gone zz-acme"})
	h.addsWaitlist(h.box, store.Waitlist{ID: "w0", Name: "Gone zz-box"})
	h.in(h.acme, func(s *store.Store) {
		if err := s.DeleteForm("f0"); err != nil {
			t.Fatal(err)
		}
	})
	h.in(h.box, func(s *store.Store) {
		if err := s.DeleteWaitlist("w0"); err != nil {
			t.Fatal(err)
		}
	})
	h.closesAll()

	small, withFile := aFileIn(200 << 10)
	_, tooMuch := aFileIn(40 << 20)
	posts := map[string][2]string{
		"filled in":           {urlencoded, "email=zz-one@example.org&message=zz-hello"},
		"again":               {urlencoded, "email=zz-one@example.org&message=zz-hello"},
		"to a page of theirs": {urlencoded, "email=zz-two@example.org&message=zz-hello&_redirect=/thanks"},
		"to a page elsewhere": {urlencoded, "email=zz-three@example.org&message=zz-hello&_redirect=https://evil.example/"},
		"by a robot":          {urlencoded, "email=zz-robot@example.org&_honeypot=x"},
		"empty":               {urlencoded, ""},
		"unreadable":          {urlencoded, "message=%zz"},
		"with an odd address": {urlencoded, "email=nobody"},
		"too long":            {urlencoded, "message=" + strings.Repeat("a", 70<<10)},
		"with a file":         {small, withFile},
		"with a huge file":    {small, tooMuch},
		"in JSON":             {asJSON, `{"email":"zz-four@example.org","message":"zz-hello","size":1.50}`},
		"in JSON, by a robot": {asJSON, `{"email":"zz-robot@example.org","_honeypot":"x"}`},
		"in JSON, nested":     {asJSON, `{"email":"zz-five@example.org","message":{"zz":1}}`},
		"in JSON, too long":   {asJSON, `{"message":"` + strings.Repeat("a", 70<<10) + `"}`},
	}
	order := []string{"filled in", "again", "to a page of theirs", "to a page elsewhere", "by a robot", "empty", "unreadable", "with an odd address", "too long", "with a file", "with a huge file",
		"in JSON", "in JSON, by a robot", "in JSON, nested", "in JSON, too long"}
	for _, path := range []string{"/f/f1", "/w/w1", "/f/f0", "/w/w0", "/f/never", "/w/never", "/f/w1", "/w/f1", "/f/zz-%3Cscript%3E", "/f/" + strings.Repeat("a", 3000), "/f/a%2fb", "/f/%ff%00"} {
		for _, what := range order {
			for _, accept := range []string{chrome, asJSON} {
				if what == "with a huge file" && (accept == asJSON || path != "/f/f1" && path != "/f/never") {
					continue
				}
				where := fmt.Sprintf("%.40s, %s, for %.20s", path, what, accept)
				got := newVisitor(t, h).sends(path, accept, posts[what][0], posts[what][1])
				want := newVisitor(t, install).sends(path, accept, posts[what][0], posts[what][1])
				if is := sameAnswer(got, asTheServiceGives(want)); is != "" {
					t.Errorf("ORG-AC19 %s: on the service and on an install: %s", where, is)
				}
				for _, secret := range []string{h.acme, h.box, "zz-acme", "zz-box", "Acme", "Boxworks"} {
					if strings.Contains(got.body+fmt.Sprint(got.header), secret) {
						t.Errorf("ORG-AC19 %s: the visitor is shown %q", where, secret)
					}
				}
			}
		}
		for _, method := range []string{"GET", "HEAD", "PUT", "OPTIONS"} {
			if is := sameAnswer(newVisitor(t, h).send(asBrowser(method, path)), asTheServiceGives(newVisitor(t, install).send(asBrowser(method, path)))); is != "" {
				t.Errorf("ORG-AC19 %s %.40s: on the service and on an install: %s", method, path, is)
			}
		}
	}
	// What was stored is what an install stored, each in its own organization.
	for _, tc := range []struct{ id, other, table string }{{h.acme, h.box, "submissions"}, {h.box, h.acme, "waitlist_entries"}} {
		var want int
		if err := itsStore.DB().QueryRow("SELECT count(*) FROM " + tc.table + " WHERE instr(data, 'zz-') > 0").Scan(&want); err != nil {
			t.Fatal(err)
		}
		if tc.table == "submissions" {
			want += 6 // those that were there
		}
		if got := h.has(tc.id, tc.table, "zz-"); got != want {
			t.Errorf("ORG-AC19 its organization has %d in %s, want %d", got, tc.table, want)
		}
	}
	for _, mark := range []string{"zz-hello", "zz-with-a-file"} {
		if n := h.has(h.box, "submissions", mark); n != 0 {
			t.Errorf("ORG-AC19 %d messages to one organization are in another", n)
		}
	}
}

// TestAFormThatNeverWasOpensNothing: a stranger who tries ids has no database opened.
func TestAFormThatNeverWasOpensNothing(t *testing.T) { // ORG-AC19, E12
	t.Parallel()
	h := theService(t, nil)
	if n := h.opens(func() {
		for _, path := range []string{"/f/never", "/w/never", "/f/" + h.box, "/f/..", "/f/"} {
			if a := newVisitor(t, h).sends(path, chrome, urlencoded, "message=hello"); a.status != http.StatusNotFound {
				t.Errorf("ORG-AC19 %s answers %d", path, a.status)
			}
			_ = newVisitor(t, h).get(path)
		}
		_ = newVisitor(t, h).get("/f/zz-box-f") // the address of one that is there says nothing of it
	}); n != 0 {
		t.Errorf("E12 for forms that never were %d databases were opened", n)
	}
}

// inTheServicesWords is an install's page of what is not there, with what the service says there
// (TestWhatIsNotThereOnTheService). Any other page is the same on both.
func inTheServicesWords(a answer) answer {
	if a.status == http.StatusNotFound {
		a.body = strings.NewReplacer("or the form endpoint has been deleted", "or what was there has been deleted", "Back to the admin", "Back to Home").Replace(a.body)
	}
	return a
}

// TestThePublicPagesAreThoseOfAnInstall: what stands before every organization, but for the website, which an install
// has not, and its robots.txt (hosted_website_test.go).
func TestThePublicPagesAreThoseOfAnInstall(t *testing.T) { // ORG-AC29
	t.Parallel()
	h := theService(t, nil)
	install, _ := testRouter(t)
	for _, path := range []string{"/success", "/success?position=3", "/success?already=1", "/static/app.css", "/static/app.js", "/static/", "/static/nothing.css",
		"/healthz", "/nothing", "/oauth/authorize", "/.well-known/oauth-authorization-server", "/mcp", "/f", "/o",
		"/f/nothing/thanks", "/f/nothing/thanks/zz", "/f/nothing/thanks/zz/file"} {
		for _, method := range []string{"GET", "HEAD", "POST"} {
			if is := sameAnswer(newVisitor(t, h).send(asBrowser(method, path)), asTheServiceGives(inTheServicesWords(newVisitor(t, install).send(asBrowser(method, path))))); is != "" {
				t.Errorf("ORG-AC29 %s %s: on the service and on an install: %s", method, path, is)
			}
		}
	}
	if open, _ := h.orgs.Count(); open != 0 {
		t.Errorf("E12 the public pages opened %d databases", open)
	}
}

// TestManyVisitorsOfManyFormsAtOnce, just after a start, when nothing is open.
func TestManyVisitorsOfManyFormsAtOnce(t *testing.T) { // ORG-AC19, ORG-AC30
	t.Parallel()
	h := theService(t, func(d *hostedDeps) { d.limits.Open = 1 })
	const each = 12
	var all sync.WaitGroup
	refused := make(chan string, 4*each)
	for n := range each {
		for _, to := range []string{"/f/zz-acme-f", "/f/zz-box-f", "/w/zz-acme-w", "/w/zz-box-w"} {
			all.Go(func() {
				mark := fmt.Sprintf("zz%s-%d@example.org", strings.ReplaceAll(to, "/", "-"), n)
				req := httptest.NewRequest("POST", site+to, strings.NewReader(url.Values{"email": {mark}, "message": {mark}}.Encode()))
				req.Header.Set("Content-Type", urlencoded)
				req.Header.Set("Accept", asJSON)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"success":true`) {
					refused <- fmt.Sprint(to, " ", w.Code, " ", w.Body.String())
				}
			})
		}
	}
	all.Wait()
	close(refused)
	for one := range refused {
		t.Errorf("ORG-AC30 with nothing in the way a visitor is refused: %s", one)
	}
	for id, mark := range map[string]string{h.acme: "zz-acme", h.box: "zz-box"} {
		for table, form := range map[string]string{"submissions": "zz-f-" + mark + "-f-", "waitlist_entries": "zz-w-" + mark + "-w-"} {
			if n := h.has(id, table, form); n != each {
				t.Errorf("ORG-AC19 %s has %d of %d in %s", mark, n, each, table)
			}
		}
	}
}

// TestWhoSendsAgainAndAgainIsKnownAfterTheDatabaseWasClosed, as on an install, which holds
// the third message from one place however long after. Nobody's count is another's.
func TestWhoSendsAgainAndAgainIsKnownAfterTheDatabaseWasClosed(t *testing.T) { // ORG-AC19, ORG-AC29, E12
	t.Parallel()
	h := theService(t, nil)
	install, s := testRouter(t)
	aForm(t, s, "zz-box-f", "Contact")
	const heldOf = "SELECT count(*) FROM submissions WHERE is_held = 1 AND instr(data, 'zz-again') > 0"
	in := func(id string) (n string) {
		h.in(id, func(s *store.Store) { n = value(t, s.DB(), heldOf) })
		return n
	}
	send := func(r http.Handler, form string, n int) {
		t.Helper()
		must(t, newVisitor(t, r).post("/f/"+form, url.Values{"message": {fmt.Sprintf("zz-again %d", n)}}), http.StatusFound)
	}
	for n := range 2 {
		send(h, "zz-box-f", n)
		send(install, "zz-box-f", n)
		h.closesAll()
		send(h, "zz-acme-f", n)
		h.closesAll()
	}
	if box, acme := in(h.box), in(h.acme); box != "0" || acme != "0" {
		t.Errorf("ORG-AC19 two messages to each, and %s and %s are held: one counts for the other", box, acme)
	}
	h.closesAll()
	send(h, "zz-box-f", 2)
	send(install, "zz-box-f", 2)
	if want, got := value(t, s.DB(), heldOf), in(h.box); want != "1" || got != want {
		t.Errorf("ORG-AC19 of three messages from one place, each after its database was closed, %s are held; on an install %s", got, want)
	}
	if n := in(h.acme); n != "0" {
		t.Errorf("ORG-AC19 of two to the other organization %s are held", n)
	}
}

// TestWhoSendsAgainIsForgottenADayAfterTheLastMessageToTheOrganization, whoever sent that:
// where somebody writes within the day, all who wrote before are still known.
func TestWhoSendsAgainIsForgottenADayAfterTheLastMessageToTheOrganization(t *testing.T) { // ORG-AC19, E12
	t.Parallel()
	h := theService(t, nil)
	send := func(ip, form, message string) {
		t.Helper()
		must(t, newVisitor(t, h).sendsFrom(ip, "/f/"+form, chrome, urlencoded, strings.NewReader("message="+message)), http.StatusFound)
	}
	for range 2 {
		send("198.51.100.23", "zz-box-f", "zz-first")
		send("198.51.100.23", "zz-acme-f", "zz-first")
	}
	h.clock.Add(int64(13 * time.Hour))
	send("198.51.100.77", "zz-box-f", "zz-between")
	h.clock.Add(int64(12 * time.Hour))
	h.closesAll()
	for id, tc := range map[string]struct{ form, want string }{h.box: {"zz-box-f", "1"}, h.acme: {"zz-acme-f", "0"}} {
		send("198.51.100.23", tc.form, "zz-third")
		var held string
		h.in(id, func(s *store.Store) {
			held = value(t, s.DB(), "SELECT count(*) FROM submissions WHERE is_held = 1 AND instr(data, 'zz-third') > 0")
		})
		if held != tc.want {
			t.Errorf("ORG-AC19 the third message from one place to %s, 26 hours after its first two: %s are held, want %s", tc.form, held, tc.want)
		}
	}
}

// TestAnEmailLeadsToItsOwnOrganization: the notice of a message has a link, and whoever
// presses it signs in and reads that message, whatever they looked at before.
func TestAnEmailLeadsToItsOwnOrganization(t *testing.T) { // ORG-AC10, ORG-AC19
	t.Parallel()
	box := postbox.Open(t)
	h := theService(t, func(d *hostedDeps) {
		d.sendsTo(box)
	})
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact", EmailTo: "one@people.example"})
	h.addsForm(h.box, store.Form{ID: "f2", Name: "Orders", EmailTo: "two@people.example"})
	h.addsWaitlist(h.box, store.Waitlist{ID: "w2", Name: "Spring", ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
	for form, text := range map[string]string{"/f/f1": "zz-to-the-first", "/f/f2": "zz-to-the-second"} {
		must(t, newVisitor(t, h).post(form, url.Values{"message": {text}}), http.StatusFound)
	}
	for who, of := range map[string][2]string{"one@people.example": {h.acme, "zz-to-the-first"}, "two@people.example": {h.box, "zz-to-the-second"}} {
		id, text := of[0], of[1]
		e := mailTo(t, box, who, 1)
		if !strings.Contains(e.Text, text) {
			t.Errorf("ORG-AC19 the email to %s is %q, want the message with %q", who, e.Text, text)
		}
		links := e.Page.Links()
		if len(links) == 0 {
			t.Fatalf("ORG-AC10 the email has no link: %q", e.Text)
		}
		for _, link := range links {
			if !strings.HasPrefix(link, site+rootOf(id)+"/admin") {
				t.Errorf("ORG-AC10 the email about %q leads to %q, want its own organization", text, link)
			}
		}
		v := newVisitor(t, h)
		v.root = rootOf(id)
		asked := must(t, v.get(strings.TrimPrefix(links[0], site)), http.StatusFound)
		in := must(t, v.signIn(must(t, v.get(asked.to), 200), h.mia.Username, theirPassphrase), http.StatusFound)
		if page := must(t, v.get(in.to), 200); !strings.Contains(page.words, text) {
			t.Errorf("ORG-AC10 the button of the email about %q leads to %.200q", text, page.words)
		}
	}
	// A sign-up is thanked by the waitlist's own email, also in the background.
	must(t, newVisitor(t, h).post("/w/w2", url.Values{"email": {"zz-new@example.org"}}), http.StatusFound)
	if e := mailTo(t, box, "zz-new@example.org", 1); !strings.Contains(e.Text, "Thank you.") {
		t.Errorf("ORG-AC19 the sign-up gets %q", e.Text)
	}
}

// TestAMessageInTheMomentOfClosing: what arrives while its database is closed for lack of
// use is stored, and its visitor thanked.
func TestAMessageInTheMomentOfClosing(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	h := theService(t, func(d *hostedDeps) { // each look at the clock is an hour after the last
		now, looks := d.now, new(atomic.Int64)
		d.now = func() time.Time { return now().Add(time.Duration(looks.Add(1)) * time.Hour) }
	})
	const visitors, each, enough = 4, 5, 5
	stop, closed := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(closed)
		for {
			select {
			case <-stop:
				return
			default:
				h.orgs.CloseIdle()
			}
		}
	}()
	var said sync.Map // what a visitor was told who was not thanked
	sent, opened := 0, 0
	// Each round begins as one of the two is closed: what a message leaves to do keeps both open,
	// and on a busy computer round after round would find it still under way.
	for sent < 3*visitors*each || opened < enough {
		var all sync.WaitGroup
		for v := range visitors {
			all.Go(func() {
				for i := range each {
					req := httptest.NewRequest("POST", site+"/f/"+[]string{"zz-acme-f", "zz-box-f"}[(v+i)%2], strings.NewReader("message=zz-closing"))
					req.Header.Set("Content-Type", urlencoded)
					w := httptest.NewRecorder()
					h.ServeHTTP(w, req)
					if w.Code != http.StatusFound {
						body, _ := io.ReadAll(w.Result().Body)
						said.Store(fmt.Sprintf("%d %.200q", w.Code, body), true)
					}
				}
			})
		}
		all.Wait()
		sent += visitors * each
		if err := support.Until("one of the two to be closed", func() (bool, string, error) {
			var open int
			open, opened = h.orgs.Count()
			return open < 2, fmt.Sprint(open, " are open"), nil
		}); err != nil {
			t.Error(err)
			break
		}
	}
	close(stop)
	<-closed
	for one := range said.Range {
		t.Errorf("ORG-AC30 in the moment of closing a visitor gets %s", one)
	}
	if got := h.has(h.acme, "submissions", "zz-closing") + h.has(h.box, "submissions", "zz-closing"); got != sent {
		t.Errorf("ORG-AC30 %d of %d are stored", got, sent)
	}
}

// TestAnEmailToAWaitlistReachesEverybody, also when nobody looks at a page meanwhile: with
// some of its emails still to go its organization is in use, between two of them too.
func TestAnEmailToAWaitlistReachesEverybody(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	const people = 6
	box, mails := slowToGreet(t)
	h := theService(t, func(d *hostedDeps) {
		d.sendsTo(box)
		d.cfg.BroadcastMaxAttempts, d.cfg.BroadcastThrottleMs = 3, 5
	})
	h.addsWaitlist(h.box, store.Waitlist{ID: "w2", Name: "Spring"})
	for n := range people {
		must(t, newVisitor(t, h).post("/w/w2", url.Values{"email": {fmt.Sprintf("zz-%d@example.org", n)}}), http.StatusFound)
	}
	ben := h.as(h.ben, h.box)
	must(t, sendsLetter(t, ben, ben.get(ben.root+"/admin/waitlists/w2/broadcast"), url.Values{"subject": {"News"}, "body": {"We open soon."}}), http.StatusFound)
	until := func(what string, now func() int, want int) {
		t.Helper()
		if err := support.Until(what, func() (bool, string, error) { return now() >= want, fmt.Sprint(now()), nil }); err != nil {
			t.Fatalf("E12 %v", err)
		}
	}
	until("the first email to be under way", func() int { return int(mails.came.Load()) }, 1)
	// From here on it is long ago that somebody asked, at each look.
	stop, closed := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(closed)
		for {
			select {
			case <-stop:
				return
			default:
				h.clock.Add(int64(time.Hour))
				h.orgs.CloseIdle()
			}
		}
	}()
	t.Cleanup(sync.OnceFunc(func() { mails.letGo(); close(stop); <-closed }))
	if open, _ := h.orgs.Count(); open != 1 {
		t.Errorf("E12 with an email under way %d are open, want its own", open)
	}
	mails.letGo()
	until("the emails to arrive, of which there are 6,", func() int { return len(box.Got()) }, people)
	// Once all have theirs it is closed as any other.
	until("its database to be closed", func() int { open, _ := h.orgs.Count(); return 1 - open }, 1)
	h.in(h.box, func(s *store.Store) {
		if n := value(t, s.DB(), "SELECT count(*) FROM deliveries d JOIN broadcasts b ON b.id = d.broadcast_id WHERE b.waitlist_id = 'w2' AND d.status = 'sent'"); n != fmt.Sprint(people) {
			t.Errorf("E12 %s of %d emails are written down as sent", n, people)
		}
	})
}
