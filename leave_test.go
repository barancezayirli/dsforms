package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// What the link in an email to a waitlist does: for a person who opens it, for their mail program
// (RFC 8058), and for a program that looks at every link of an email before they do. The words are
// those of public.unsubscribe in planning/design.

const (
	leaveAsks = "Leave this list?"
	leaveIt   = "Leave the list" // the button, and the link in an email
	hasLeft   = "You have left the list"
	joinAgain = "Join again"
	isBack    = "You are back on the list"
	noLink    = "This link does not work"
)

// oneClick is the body of the post of a mail program, RFC 8058 §3.2.
const oneClick = "List-Unsubscribe=One-Click"

// leaveLink is where the link in the emails to one person of a waitlist leads, on this site.
func leaveLink(t *testing.T, s *store.Store, list, email string) string {
	t.Helper()
	key, err := s.LeaveKey(list, email)
	if err != nil || key == "" {
		t.Fatalf("ACT-R20 the key of %s on %s is %q, %v", email, list, key, err)
	}
	return "/w/" + list + "/leave/" + key
}

// isOut fails unless somebody is off the emails of a waitlist, or is not.
func isOut(t *testing.T, item string, s *store.Store, list, email string, want bool) {
	t.Helper()
	if got, err := s.Left(list, email); err != nil || got != want {
		t.Errorf("%s %s has left %s: %v (%v), want %v", item, email, list, got, err, want)
	}
}

// programSends is what a program sends to an address, with no cookie, and nothing but these headers.
func programSends(t *testing.T, r http.Handler, path, kind, body string, says map[string]string) answer {
	t.Helper()
	req := httptest.NewRequest("POST", site+path, strings.NewReader(body))
	if kind != "" {
		req.Header.Set("Content-Type", kind)
	}
	for name, value := range says {
		req.Header.Set(name, value)
	}
	return newVisitor(t, r).send(req)
}

// leavesByMail is the post of a mail program, which has to be answered as RFC 8058 says.
func leavesByMail(t *testing.T, item string, r http.Handler, path string) {
	t.Helper()
	didAsRFC8058(t, item, programSends(t, r, path, urlencoded, oneClick, nil))
}

// didAsRFC8058 fails unless an answer says that it is done, and asks nothing and leads nowhere.
func didAsRFC8058(t *testing.T, item string, a answer) {
	t.Helper()
	if a.status != http.StatusOK || a.to != "" || len(a.cookies) > 0 || strings.Contains(a.body, "<form") {
		t.Errorf("%s the mail program is answered %d, to %q, with the cookies %v: %.300q; want 200 and no more", item, a.status, a.to, a.cookies, a.body)
	}
}

// clicks are the ways in which the post of a mail program is written: RFC 8058 §3.2 allows both.
func clicks() map[string][2]string {
	kind, body := inParts(text("List-Unsubscribe", "One-Click"))
	return map[string][2]string{"as a form always is": {urlencoded, oneClick}, "in parts": {kind, body}}
}

func TestAMailProgramLeavesForItsPerson(t *testing.T) { // ACT-AC44, E37, RFC 8058 §3.2
	t.Parallel()
	r, s, _ := public(t, nil)
	aWaitlist(t, s, "w2", "Workshop places", 8)
	n := 0
	for way, sent := range clicks() {
		for from, says := range map[string]map[string]string{
			"no page":                 nil,
			"a webmail page":          {"Origin": "https://mail.example", "Referer": "https://mail.example/inbox", "Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "cors"},
			"a page that hides":       {"Origin": "null", "Sec-Fetch-Site": "cross-site"},
			"a program that wants js": {"Accept": asJSON},
		} {
			n++
			who := fmt.Sprintf("p%d@example.com", n)
			link := leaveLink(t, s, "w2", who)
			for _, time := range []string{"", ", once more"} {
				didAsRFC8058(t, "ACT-AC44 "+way+", from "+from+time, programSends(t, r, link, sent[0], sent[1], says))
				isOut(t, "ACT-AC44 "+way+", from "+from+time, s, "w2", who, true)
			}
		}
	}
}

// TestALeaveThatCantBeStoredIsNotSaidToBeDone: the mail program tries again later, and then it is.
func TestALeaveThatCantBeStoredIsNotSaidToBeDone(t *testing.T) { // ACT-AC44
	t.Parallel()
	r, s, _ := public(t, nil)
	aWaitlist(t, s, "w2", "Workshop places", 2)
	link := leaveLink(t, s, "w2", "p1@example.com")
	button, form := newVisitor(t, r).fills(newVisitor(t, r).get(leaveLink(t, s, "w2", "p2@example.com")), leaveIt, nil)
	v := newVisitor(t, r)
	q := watchQueries(t, s)
	for who, ask := range map[string]func() answer{
		"p1@example.com": func() answer { return programSends(t, r, link, urlencoded, oneClick, nil) },
		"p2@example.com": func() answer { return v.lands(v.post(button, form)) },
	} {
		q.eachRefused(v, ask, func(where string, a answer) {
			q.Unwatched(func() {
				out, err := s.Left("w2", who)
				if err != nil {
					t.Fatal(err)
				}
				if a.status != http.StatusServiceUnavailable && (a.status != http.StatusOK || !out) {
					t.Errorf("ACT-AC44 %s: %s is answered %d and has left: %v; want 503 where they have not", where, who, a.status, out)
				}
				if a.status != http.StatusOK && strings.Contains(a.words, hasLeft) {
					t.Errorf("ACT-AC44 %s: the page says that %s has left, with %d", where, who, a.status)
				}
			})
		})
		isOut(t, "ACT-AC44 once it can be stored", s, "w2", who, true)
	}
}

// TestAllWhomAProviderLeavesForHaveLeft: it sends for all its people from one address. Only a link
// that nobody has takes of what one address may do.
func TestAllWhomAProviderLeavesForHaveLeft(t *testing.T) { // ACT-AC44, design §3
	t.Parallel()
	r, s, _ := public(t, func(d *serverDeps) { d.cfg.RateBurst, d.cfg.RatePerMinute = 5, 5 })
	aWaitlist(t, s, "w2", "Workshop places", 201)
	from := func(path, body string) answer {
		return newVisitor(t, r).sendsFrom("203.0.113.9", path, chrome, urlencoded, strings.NewReader(body))
	}
	for n := range 200 {
		if a := from(leaveLink(t, s, "w2", fmt.Sprintf("p%d@example.com", n+1)), oneClick); a.status != http.StatusOK {
			t.Fatalf("ACT-AC44 post %d of a provider is answered %d", n+1, a.status)
		}
	}
	for n := range 200 {
		isOut(t, "ACT-AC44 after 200 posts", s, "w2", fmt.Sprintf("p%d@example.com", n+1), true)
	}
	isOut(t, "ACT-AC44 after 200 posts", s, "w2", "p201@example.com", false)

	var got []int
	for n := range 12 {
		got = append(got, from(fmt.Sprintf("/w/w2/leave/nobodyhasthislink%05d", n), oneClick).status)
	}
	if n := slices.Index(got, http.StatusTooManyRequests); got[0] != http.StatusNotFound || n < 1 || n > 6 {
		t.Errorf("ACT-AC44 twelve links that nobody has, from one address that may do five things a minute, are answered %v; want 404, and 429 from the sixth on", got)
	}
	if a := from(leaveLink(t, s, "w2", "p201@example.com"), oneClick); a.status != http.StatusOK {
		t.Errorf("ACT-AC44 after them a link that somebody has is answered %d", a.status)
	}
	isOut(t, "ACT-AC44 after links that nobody has", s, "w2", "p201@example.com", true)
}

// TestLookingAtALinkChangesNothing: what a program that checks links does with it.
func TestLookingAtALinkChangesNothing(t *testing.T) { // ACT-AC43, E37
	t.Parallel()
	r, s, _ := public(t, nil)
	aWaitlist(t, s, "w2", "Workshop places", 1)
	const who = "p1@example.com"
	link := leaveLink(t, s, "w2", who)
	for range 10 {
		a := must(t, newVisitor(t, r).get(link), http.StatusOK)
		a.saysAll(t, "ACT-AC43", leaveAsks, "You get no more emails about Workshop places.")
		if got := buttonsOf(a); strings.Contains(a.body, who) || !slices.Equal(got, []string{leaveIt}) {
			t.Errorf("ACT-AC43 the question names the person: %v, and has the buttons %q, want its own alone", strings.Contains(a.body, who), got)
		}
		if a := newVisitor(t, r).send(httptest.NewRequest("HEAD", site+link, nil)); a.status != http.StatusOK {
			t.Errorf("ACT-AC43 its head is answered %d", a.status)
		}
	}
	isOut(t, "ACT-AC43 after it is opened ten times", s, "w2", who, false)

	large := "&more=" + strings.Repeat("a", 5<<10)
	parts, unknown := inParts(text("List-Unsubscribe", "Two-Clicks"))
	_, largeParts := inParts(text("List-Unsubscribe", "One-Click"), text("more", large))
	for what, sent := range map[string][2]string{
		"nothing": {"", ""}, "an empty form": {urlencoded, ""}, "an empty form in parts": {inPartsType, ""},
		"another field": {urlencoded, "email=" + who}, "another value": {urlencoded, "List-Unsubscribe=Yes"}, "another value in parts": {parts, unknown},
		"no form":          {"application/json", `{"List-Unsubscribe": "One-Click"}`},
		"what is too long": {urlencoded, oneClick + large}, "what is too long in parts": {parts, largeParts},
	} {
		if a := programSends(t, r, link, sent[0], sent[1], nil); a.status != http.StatusBadRequest || a.to != "" {
			t.Errorf("ACT-AC43 %s is answered %d, to %q, want 400", what, a.status, a.to)
		}
		isOut(t, "ACT-AC43 after "+what, s, "w2", who, false)
	}
	// What the address itself says is no body.
	if a := programSends(t, r, link+"?"+oneClick, urlencoded, "", nil); a.status != http.StatusBadRequest {
		t.Errorf("ACT-AC43 the words of the post in the address are answered %d, want 400", a.status)
	}
	isOut(t, "ACT-AC43 after all", s, "w2", who, false)
}

func TestAPersonLeavesByTheButton(t *testing.T) { // ACT-AC43, ACT-R20, public.unsubscribe
	t.Parallel()
	r, s, _ := public(t, nil)
	aWaitlist(t, s, "w2", "Workshop places", 1)
	const who = "p1@example.com"
	link := leaveLink(t, s, "w2", who)
	v, other := newVisitor(t, r), newVisitor(t, r)
	page, inOtherTab := v.get(link), other.get(link)
	done := func(when string, a answer) {
		t.Helper()
		if a.status != http.StatusOK || a.buttonOf(joinAgain) == nil || a.buttonOf(leaveIt) != nil {
			t.Errorf("ACT-AC43 %s: %d, with %q: %v", when, a.status, joinAgain, a.buttonOf(joinAgain) != nil)
		}
		a.saysAll(t, "ACT-AC43 "+when, hasLeft, who+" gets no more emails about Workshop places.", "Left by mistake?")
		a.saysNone(t, "ACT-AC43 "+when, leaveAsks)
		isOut(t, "ACT-AC43 "+when, s, "w2", who, true)
	}
	done("pressed", v.lands(v.press(page, leaveIt, nil)))
	done("pressed twice", v.lands(v.press(page, leaveIt, nil)))
	done("in two tabs", other.lands(other.press(inOtherTab, leaveIt, nil)))
	done("opened later", newVisitor(t, r).get(link))
	leavesByMail(t, "ACT-AC43 after the button", r, link)
	done("after the button of the mail program", newVisitor(t, r).get(link))
}

func TestAPersonJoinsAgainByTheButton(t *testing.T) { // ACT-AC46, E39
	t.Parallel()
	r, s, _ := public(t, nil)
	aWaitlist(t, s, "w2", "Workshop places", 3)
	const who = "p2@example.com"
	link := leaveLink(t, s, "w2", who)
	leavesByMail(t, "ACT-AC46", r, link)
	v := newVisitor(t, r)
	var page answer
	for range 3 {
		page = must(t, v.get(link), http.StatusOK)
	}
	isOut(t, "ACT-AC46 by opening the link again", s, "w2", who, true)
	for _, when := range []string{"pressed", "pressed twice"} {
		a := v.lands(v.press(page, joinAgain, nil))
		if a.status != http.StatusOK {
			t.Errorf("ACT-AC46 %s it is answered %d", when, a.status)
		}
		a.saysAll(t, "ACT-AC46 "+when, isBack, "Workshop places")
		a.saysNone(t, "ACT-AC46 "+when, hasLeft)
		isOut(t, "ACT-AC46 "+when, s, "w2", who, false)
	}
	people, err := s.ListEntries("w2")
	if err != nil || len(people) != 3 || people[1].Email != who || people[1].Position != 2 {
		t.Errorf("ACT-AC46 the list is %+v, %v; want %s in the second place, as before", people, err, who)
	}
	// The same link leaves again, and the page asks first, as it always does.
	must(t, v.get(link), http.StatusOK).saysAll(t, "ACT-AC46 the link once they are back", leaveAsks)
	leavesByMail(t, "ACT-AC46 once they are back", r, link)
	isOut(t, "ACT-AC46 who leaves again", s, "w2", who, true)
}

// noOnesLinks are links that lead to nobody, by what is wrong with them.
func noOnesLinks(t *testing.T, s *store.Store) map[string]string {
	t.Helper()
	aWaitlist(t, s, "w2", "Workshop places", 3)
	aWaitlist(t, s, "w3", "Spring", 1)
	aWaitlist(t, s, "w4", "Deleted", 1)
	good, removed, ofDeleted := leaveLink(t, s, "w2", "p1@example.com"), leaveLink(t, s, "w2", "p2@example.com"), leaveLink(t, s, "w4", "p1@example.com")
	if err := s.DeleteEntry("w2", "w2-2"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteWaitlist("w4"); err != nil {
		t.Fatal(err)
	}
	key := good[strings.LastIndex(good, "/")+1:]
	swapped := strings.ToUpper(key)
	if swapped == key {
		swapped = strings.ToLower(key)
	}
	return map[string]string{
		"cut": good[:len(good)-1], "cut to one sign": "/w/w2/leave/" + key[:1], "one sign longer": good + "A",
		"in other capitals": "/w/w2/leave/" + swapped, "never made": "/w/w2/leave/" + strings.Repeat("A", len(key)),
		"of another list": "/w/w3/leave/" + key, "of a list that never was": "/w/zz-never/leave/" + key,
		"of somebody removed": removed, "of a deleted list": ofDeleted,
		"with an address for a key": "/w/w2/leave/p1@example.com", "with a wildcard": "/w/w2/leave/%25", "with a query": "/w/w2/leave/%27%20OR%201=1--",
		"with a zero": "/w/w2/leave/" + key + "%00", "very long": "/w/w2/leave/" + strings.Repeat("a", 4000), "with a script": "/w/w2/leave/%3Cscript%3E",
	}
}

// TestALinkOfNobodySaysTheSameWhateverIsWrong, or it would tell who is on a list.
func TestALinkOfNobodySaysTheSameWhateverIsWrong(t *testing.T) { // ACT-AC43, E40, D18
	t.Parallel()
	r, s, _ := public(t, nil)
	links := noOnesLinks(t, s)
	page := newVisitor(t, r).get(leaveLink(t, s, "w2", "p1@example.com"))
	_, byButton := newVisitor(t, r).fills(page, leaveIt, nil)
	for how, ask := range map[string]func(path string) answer{
		"opened":            func(path string) answer { return newVisitor(t, r).get(path) },
		"by a mail program": func(path string) answer { return programSends(t, r, path, urlencoded, oneClick, nil) },
		"by the button":     func(path string) answer { return newVisitor(t, r).post(path, byButton) },
	} {
		first := ask(links["never made"])
		if first.status != http.StatusNotFound || first.to != "" {
			t.Errorf("ACT-AC43 %s, a link of nobody is answered %d, to %q, want 404", how, first.status, first.to)
		}
		if got := buttonsOf(first); len(got) != 0 {
			t.Errorf("ACT-AC43 %s, a link of nobody has the buttons %q", how, got)
		}
		first.saysAll(t, "ACT-AC43 "+how, noLink, "Open it again from the newest email. If it still fails, ask the people who sent it to take you off.")
		for what, path := range links {
			if is := sameAnswer(first, ask(path)); is != "" {
				t.Errorf("ACT-AC43 %s, a link %s and one that was never made: %s", how, what, is)
			}
		}
	}
	for list, who := range map[string]string{"w2": "p1@example.com", "w3": "p1@example.com"} {
		isOut(t, "ACT-AC43 after all of them", s, list, who, false)
	}
}

// TestTheAddressOfALinkStaysWithItsPerson: every page of it, whatever it says.
func TestTheAddressOfALinkStaysWithItsPerson(t *testing.T) { // ACT-R20
	t.Parallel()
	r, s, _ := public(t, nil)
	aWaitlist(t, s, "w2", "Workshop places", 1)
	link := leaveLink(t, s, "w2", "p1@example.com")
	v := newVisitor(t, r)
	asked := v.get(link)
	left := v.press(asked, leaveIt, nil)
	done := v.get(link)
	back := v.press(done, joinAgain, nil)
	for what, a := range map[string]answer{
		"the question": asked, "the answer to the button": left, "who has left": done, "who is back": back,
		"the page after it": v.lands(back), "a link of nobody": v.get(link + "x"), "what can't be read": programSends(t, r, link, urlencoded, "", nil),
		"the answer to a mail program": programSends(t, r, link, urlencoded, oneClick, nil),
	} {
		framed(t, "ACT-R20 "+what, a, false)
		if got := a.header.Values("Cache-Control"); len(got) != 1 || !strings.Contains(got[0], "no-store") {
			t.Errorf("ACT-R20 %s: Cache-Control is %q, want that no browser keeps it", what, got)
		}
		// The last of the values that a browser knows holds; these name no full address to another site.
		if got := a.header.Get("Referrer-Policy"); !slices.Contains([]string{"no-referrer", "same-origin", "origin", "strict-origin", "origin-when-cross-origin", "strict-origin-when-cross-origin"}, got) {
			t.Errorf("ACT-R20 %s: Referrer-Policy is %q", what, got)
		}
		for _, el := range a.elements {
			for _, name := range []string{"href", "src", "action", "formaction"} {
				if to := el.attr(name); strings.Contains(to, "//") || strings.HasPrefix(to, "/admin") {
					t.Errorf("ACT-R20 %s: <%s %s=%q> leads away", what, el.name, name, to)
				}
			}
		}
	}
}

// TestNothingTypedIsPartOfAPageToLeave: the name of the list, and an address with what a page means
// something by.
func TestNothingTypedIsPartOfAPageToLeave(t *testing.T) { // ACT-R20
	t.Parallel()
	r, s, _ := public(t, nil)
	const name, who = `<script>alert(1)</script> & "Söhne"`, `o'neil&"<b>"@example.com`
	if err := s.CreateWaitlist(store.Waitlist{ID: "w2", Name: name}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TakeEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "w2", Email: who, RawData: "{}"}, store.NoLimit()); err != nil {
		t.Fatal(err)
	}
	link, v := leaveLink(t, s, "w2", who), newVisitor(t, r)
	asked := v.get(link)
	asked.saysAll(t, "ACT-R20", "You get no more emails about "+name+".")
	done := v.lands(v.press(asked, leaveIt, nil))
	done.saysAll(t, "ACT-R20", who+" gets no more emails about "+name+".")
	back := v.lands(v.press(done, joinAgain, nil))
	back.saysAll(t, "ACT-R20", name)
	for _, a := range []answer{asked, done, back} {
		if strings.Contains(a.body, "<script>alert") || strings.Contains(a.body, "<b>\"") {
			t.Errorf("ACT-R20 %s has what was typed as a part of it", a.path)
		}
	}
}

// TestManyLeaveAndComeBackAtOnce: two tabs, the mail program and a scanner beside each other end
// in one of the two states, and nobody is told that something broke.
func TestManyLeaveAndComeBackAtOnce(t *testing.T) { // ACT-AC43, ACT-AC46
	t.Parallel()
	r, s, _ := public(t, nil)
	aWaitlist(t, s, "w2", "Workshop places", 1)
	link := leaveLink(t, s, "w2", "p1@example.com")
	v := newVisitor(t, r)
	_, leave := v.fills(v.get(link), leaveIt, nil)
	leavesByMail(t, "ACT-AC46", r, link)
	again, join := v.fills(v.get(link), joinAgain, nil)
	type sent struct{ path, body string }
	all := []sent{{link, oneClick}, {link, leave.Encode()}, {again, join.Encode()}, {link, ""}}
	got := make(chan string, 8*len(all))
	for range 8 {
		for _, one := range all {
			go func() {
				method, body := "POST", io.Reader(strings.NewReader(one.body))
				if one.body == "" {
					method, body = "GET", nil
				}
				req := httptest.NewRequest(method, site+one.path, body)
				req.Header.Set("Content-Type", urlencoded)
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				got <- fmt.Sprint(w.Code)
			}()
		}
	}
	for range cap(got) {
		if code := <-got; code >= "400" {
			t.Errorf("ACT-AC43 one of many at once is answered %s", code)
		}
	}
	leavesByMail(t, "ACT-AC43 after them", r, link)
	isOut(t, "ACT-AC43 after them", s, "w2", "p1@example.com", true)
	if n := value(t, s.DB(), "SELECT count(*) FROM waitlist_entries WHERE waitlist_id = 'w2'"); n != "1" {
		t.Errorf("ACT-AC46 after them the list has %s people, want the one", n)
	}
}

// wayOut is the path of the link to leave by in an email, which has no other.
func wayOut(t *testing.T, item string, e postbox.Email) string {
	t.Helper()
	path, ok := strings.CutPrefix(e.WayOut(t, site), site)
	if !ok {
		t.Fatalf("%s the email %q has no link to leave by", item, e.Subject)
	}
	return path
}

// leavesInEveryWay asks for each answer that there is at the link of somebody, and gives them by what they are.
func leavesInEveryWay(t *testing.T, r http.Handler, link string) map[string]answer {
	t.Helper()
	list := link[:strings.LastIndex(link, "/")+1]
	posts := func(field, value string) answer {
		return newVisitor(t, r).post(link, url.Values{field: {value}})
	}
	all := map[string]answer{
		"the question":              newVisitor(t, r).get(link),
		"a link of nobody":          newVisitor(t, r).get(link + "x"),
		"a list that never was":     newVisitor(t, r).get("/w/zz-never/leave/key"),
		"a post that says nothing":  posts("zz", "x"),
		"a post that is too long":   posts("zz", strings.Repeat("x", 5<<10)),
		"who left by the button":    posts(handler.LeaveField, handler.LeaveGo),
		"a link of who has left":    newVisitor(t, r).get(link),
		"who joined again":          posts(handler.LeaveField, handler.LeaveJoin),
		"who left by their program": programSends(t, r, link, urlencoded, oneClick, nil),
	}
	for range 2000 {
		if a := newVisitor(t, r).get(list + "zz-guess"); a.status == http.StatusTooManyRequests {
			all["too many tries"] = a
			break
		}
	}
	return all
}

// TestAPageToLeaveIsFramedByNobody: a website that shows it in a frame could have its visitors press the button. So
// it is for every answer at the link, also for those whose page can't be made and are a few words.
func TestAPageToLeaveIsFramedByNobody(t *testing.T) { // T14-6, ACT-AC43
	t.Parallel()
	statuses := map[string]int{"the question": 200, "a link of nobody": 404, "a list that never was": 404, "a post that says nothing": 400, "a post that is too long": 400,
		"who left by the button": 200, "a link of who has left": 200, "who joined again": 200, "who left by their program": 200, "too many tries": 429}
	look := func(t *testing.T, where string, r http.Handler, link string, whole bool) {
		t.Helper()
		all := leavesInEveryWay(t, r, link)
		for what, want := range statuses {
			a, there := all[what]
			if !there || whole && a.status != want {
				t.Errorf("T14-6 %s: %s is answered %d, want %d", where, what, a.status, want)
				continue
			}
			framed(t, where+": "+what, a, false)
			if !whole && (strings.Contains(a.body, "/admin") || strings.Contains(strings.ToLower(a.body), "formward")) {
				t.Errorf("GRD-R17 %s: %s names the app: %.300q", where, what, a.body)
			}
		}
	}
	// What one address may try comes back more slowly than anybody could use it up, on any computer.
	const atOnce, aMinute = 5, 1
	t.Run("on hosted", func(t *testing.T) {
		t.Parallel()
		h := theService(t, func(d *hostedDeps) { d.cfg.RateBurst, d.cfg.RatePerMinute = atOnce, aMinute })
		var link string
		h.in(h.acme, func(s *store.Store) { aWaitlist(t, s, "w2", "Workshop places", 1) })
		if err := h.main.AddAddress(h.acme, service.AWaitlist, "w2"); err != nil {
			t.Fatal(err)
		}
		h.in(h.acme, func(s *store.Store) { link = leaveLink(t, s, "w2", "p1@example.com") })
		look(t, "as it is", h, link, true)
	})
	for _, gone := range [][]string{nil, {"form_gone.html"}, {"leave.html"}, {"form_gone.html", "leave.html"}, {"form_gone.html", "leave.html", "500.html"}} {
		t.Run(fmt.Sprintf("without %q", gone), func(t *testing.T) {
			t.Parallel()
			r, s, _ := public(t, func(d *serverDeps) {
				d.cfg.RateBurst, d.cfg.RatePerMinute = atOnce, aMinute
				for _, file := range gone {
					delete(d.templates, file)
				}
			})
			aWaitlist(t, s, "w2", "Workshop places", 1)
			link := leaveLink(t, s, "w2", "p1@example.com")
			look(t, "without its page", r, link, len(gone) == 0)
			if err := s.DB().Close(); err != nil {
				t.Fatal(err)
			}
			a := newVisitor(t, r).get(link)
			framed(t, "without its data", a, false)
			if a.status != http.StatusServiceUnavailable || !strings.Contains(a.body, "Nothing changed.") {
				t.Errorf("ACT-AC44 without its data the link is answered %d, %.200q", a.status, a.body)
			}
		})
	}
}
