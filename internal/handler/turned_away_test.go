package handler

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
)

// inTheWay is SQLite's own error for a lock that somebody else has.
type inTheWay struct{}

func (inTheWay) Error() string { return "database is locked (5) (SQLITE_BUSY)" }
func (inTheWay) Code() int     { return 5 }

// A visitor whose post is not taken is told so on a page, a program in what it can
// read, and both what to do. visitor_pages_test.go has every sentence.
func TestAVisitorIsToldWhyTheirPostWasNotTaken(t *testing.T) { // T15-AC2
	t.Parallel()
	in := newInside(t)
	const isPage, isForm = "text/html", "application/x-www-form-urlencoded"
	busy := func(sent string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			in.submit.Pages.failed(w, r, sent, inTheWay{})
		}
	}
	for _, tt := range []struct {
		name    string
		answer  http.HandlerFunc
		kind    string
		code    int
		page    string // what a person is told
		program string // the whole of what a program is told
		header  string
	}{
		{"a form too often", in.submit.TooMany, isForm, 429, "Too many tries Your message was not sent.", `{"error":"too many requests"}`, ""},
		{"a sign-up too often", in.signup.TooMany, isForm, 429, "Too many tries Your sign-up was not sent.", `{"error":"too many requests"}`, ""},
		{"the store is busy", busy(aMessage), isForm, 503, "Busy right now Your message was not sent.", `{"error":"busy, try again"}`, "30"},
		{"the store fails", func(w http.ResponseWriter, r *http.Request) {
			in.submit.Pages.failed(w, r, aSignup, errors.New("zz-disk"))
		}, isForm, 500, "Something went wrong Your sign-up was not sent.", `{"error":"internal error"}`, ""},
		{"too long", func(w http.ResponseWriter, r *http.Request) {
			in.submit.Pages.unread(w, r, aMessage, &http.MaxBytesError{Limit: 1})
		}, isForm, 400, "That was too long Your message was not sent.", "bad request", ""},
		{"not to be read", func(w http.ResponseWriter, r *http.Request) {
			in.submit.Pages.unread(w, r, aMessage, errors.New("zz-disk"))
		}, isForm, 400, "The form could not be read Your message was not sent.", "bad request", ""},
	} {
		for _, asks := range []string{isPage, "application/json"} {
			r := httptest.NewRequest("POST", "/f/f1", nil)
			r.Header.Set("Accept", asks)
			w := httptest.NewRecorder()
			w.Header().Set("X-Frame-Options", "DENY")
			tt.answer(w, r)
			said, want := shownText(w.Body.String()), tt.page
			if asks != isPage {
				said, want = strings.TrimSpace(w.Body.String()), tt.program
			}
			if w.Code != tt.code || asks == isPage && !strings.Contains(said, want) || asks != isPage && said != want {
				t.Errorf("T15-AC2 %s, asked by %s: %d %.200q, want %d %q", tt.name, asks, w.Code, said, tt.code, want)
			}
			if got := w.Header().Get("Retry-After"); got != tt.header {
				t.Errorf("T15-AC2 %s: try again after %q, want %q", tt.name, got, tt.header)
			}
			// The page may stand in a frame of the visitor's website; an answer for a
			// program needs no such thing.
			if framed := w.Header().Get("X-Frame-Options") == ""; framed != (asks == isPage) {
				t.Errorf("T15-AC2 %s, asked by %s: it may stand in a frame: %v", tt.name, asks, framed)
			}
			if strings.Contains(w.Body.String(), dbfail.Word) {
				t.Errorf("T15-AC2 %s: the reason of the program itself is shown", tt.name)
			}
		}
	}

	for _, tt := range []struct{ accept, body string }{
		{"application/json", `{"error":"too many requests"}`}, {"", "Too many requests"},
	} {
		r := httptest.NewRequest("POST", "/oauth/token", nil)
		r.Header.Set("Accept", tt.accept)
		w := httptest.NewRecorder()
		TooManyForAProgram(w, r)
		if w.Code != 429 || strings.TrimSpace(w.Body.String()) != tt.body {
			t.Errorf("T15-AC2 a program that asks too often for %q: %d %q, want 429 %q", tt.accept, w.Code, w.Body, tt.body)
		}
	}
}

// Whoever opens the address of a form in the browser is sent back to the website.
func TestTheAddressOfAFormOnlyTakesPosts(t *testing.T) { // T15-AC2
	t.Parallel()
	in := newInside(t)
	for method, page := range map[string]bool{"GET": true, "HEAD": true, "PUT": false, "DELETE": false, "OPTIONS": false} {
		a := in.do(httptest.NewRequest(method, "/f/none", nil))
		if a.code != 405 || a.header.Get("Allow") != "POST" {
			t.Errorf("T15-AC2 %s: %d, allowed %q, want 405 and POST", method, a.code, a.header.Get("Allow"))
		}
		if got := strings.Contains(a.words, "This address only takes forms"); got != page {
			t.Errorf("T15-AC2 %s: the page is sent: %v, want %v", method, got, page)
		}
	}
}

// Behind the sign-in a form that can't be read changes nothing, and says so on a page.
func TestAFormBehindTheSignInThatCantBeReadChangesNothing(t *testing.T) { // T15-AC2
	t.Parallel()
	in := newInside(t)
	in.fill()
	kept := dbfail.Keep(t, in.s.DB())
	send := func(kind, body string, limit int64) answered {
		r := httptest.NewRequest("POST", "/admin/forms/f1/edit", strings.NewReader(body))
		r.Header.Set("Content-Type", kind)
		r.Body = http.MaxBytesReader(nil, r.Body, limit)
		return in.do(r)
	}
	for _, tt := range []struct {
		name, kind, body string
		code             int
	}{
		{"typed text that is none", "application/x-www-form-urlencoded", "name=Changed&redirect=%zz", 400},
		{"too long", "application/x-www-form-urlencoded", "name=Changed&redirect=" + strings.Repeat("a", 1<<16), 413},
		{"parts that break off", "multipart/form-data; boundary=zz", "--zz\r\nContent-Disposition: form-data; name=\"name\"\r\n\r\nChang", 400},
		{"parts that are too long", "multipart/form-data; boundary=zz", parts(field(`name="name"`, strings.Repeat("a", 1<<16))), 413},
	} {
		a := send(tt.kind, tt.body, 1<<16)
		if a.code != tt.code || !strings.Contains(a.words, "Something went wrong") {
			t.Errorf("T15-AC2 %s: %d %.200q, want %d and a page", tt.name, a.code, a.words, tt.code)
		}
		if now := kept.Changed(); now != "" {
			t.Errorf("T15-AC2 %s: it changed:\n%s", tt.name, now)
		}
	}
	if a := send("multipart/form-data; boundary=zz", parts(field(`name="name"`, "Changed")), 1<<16); a.code != 303 && a.code != 302 || !strings.Contains(kept.Changed(), "Changed") {
		t.Errorf("T15-AC2 the same in parts that can be read: %d, want it saved", a.code)
	}
}

// A sign-up with nothing in it, and one with fields but no address, are two
// mistakes: the first may be the website's. A program is told what it always was.
func TestASignUpWithoutAnAddressIsRefused(t *testing.T) { // T15-AC2
	t.Parallel()
	in := newInside(t)
	in.fill()
	before, err := in.s.CountEntries("w1")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name string
		sent url.Values
		page string
	}{
		{"nothing at all", nil, "Nothing could be read"},
		{"a name alone", url.Values{"name": {"Dora"}}, "An email address is needed"},
		{"an empty address", url.Values{"email": {" "}}, "An email address is needed"},
	} {
		if a := in.post("/w/w1", tt.sent); a.code != 400 || !strings.Contains(a.words, tt.page) {
			t.Errorf("T15-AC2 %s: %d %.200q, want 400 and %q", tt.name, a.code, a.words, tt.page)
		}
		r := httptest.NewRequest("POST", "/w/w1", strings.NewReader(tt.sent.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Accept", "application/json")
		if a := in.do(r); a.code != 400 || a.body != "email is required\n" {
			t.Errorf("T15-AC2 %s, asked by a program: %d %q, want 400 and what it always was", tt.name, a.code, a.body)
		}
	}
	if a := in.postParts("/w/w1", "multipart/form-data", "none"); a.code != 400 || a.body != "bad request\n" {
		t.Errorf("T15-AC2 a sign-up that can't be read: %d %q", a.code, a.body)
	}
	if now, err := in.s.CountEntries("w1"); err != nil || now != before {
		t.Errorf("T15-AC2 %d people are on the list, want %d as before (%v)", now, before, err)
	}
}

// A program that fills in the hidden field can't tell that it was caught: with the
// data unread it gets the same answer as a person does.
func TestTheTrapAnswersAsASignUpDoes(t *testing.T) { // T15-AC2
	t.Parallel()
	in := newInside(t)
	in.fill()
	kept := dbfail.Keep(t, in.s.DB())
	q := dbfail.Watch(t, in.s.DB())
	person := url.Values{"email": {"new@example.com"}}
	robot := url.Values{"email": {"new@example.com"}, "_honeypot": {"x"}}
	for name, fail := range map[string]func(n int) bool{
		"nothing refused": nil, "everything refused": func(int) bool { return true }, "all after the waitlist refused": func(n int) bool { return n > 1 },
	} {
		var real, caught answered
		q.During(fail, func() { real = in.post("/w/w1", person) })
		q.Unwatched(kept.Back)
		q.During(fail, func() { caught = in.post("/w/w1", robot) })
		if real.code != caught.code || real.to != caught.to || real.words != caught.words {
			t.Errorf("T15-AC2 %s: a person gets %d to %q, a caught program %d to %q", name, real.code, real.to, caught.code, caught.to)
		}
		q.Unwatched(func() {
			if changed := kept.Changed(); changed != "" {
				t.Errorf("T15-AC2 %s: a caught program changed this:\n%s", name, changed)
			}
		})
	}
}
